package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- sound, microphone and camera sharing
//
// Audio travels as 20 ms frames of 48 kHz, 16-bit, stereo PCM ("au" messages, S = "mic" or "sys").
// Camera pictures travel as JPEG frames ("cam" messages) captured by the app window.
// A host sends to every linked computer; a client sends to its host.

const (
	aRate   = 48000
	aCh     = 2
	aFrame  = aRate / 50 // samples per channel in 20 ms
	aBytes  = aFrame * aCh * 2
	camMax  = 1 << 20
	staleAt = 3 * time.Second
)

// MediaCfg is what this computer shares and where received sound plays.
type MediaCfg struct {
	SendMic bool   `json:"sendMic"` // send my microphone to the other computers
	SendSys bool   `json:"sendSys"` // send the sound my computer plays
	MicDev  string `json:"micDev"`  // microphone ("" = system default)
	SysDev  string `json:"sysDev"`  // sound source ("" = this computer's output, where supported)
	OutDev  string `json:"outDev"`  // where received sound plays ("" = default speakers)
	Mute    bool   `json:"mute"`    // do not play received sound
	Vol     int    `json:"vol"`     // 0..150 %, 0 means 100
	// MicOut is where a microphone received from another computer goes: "" = the virtual
	// microphone cable if one is installed (VB-CABLE, BlackHole…), "speakers" = the speakers
	// (only for listening; it echoes in calls), "off", or an output device ID.
	MicOut string  `json:"micOut"`
	Meet   Meeting `json:"meet"` // what Ctrl+Alt+Shift+M turns back on
	// Always keeps asking for the other computer's shared microphone and camera, even when no
	// app here uses them (quicker to start, but that computer's camera light stays on).
	Always bool `json:"always"`
	// NoVcam hides the FAI DeskLink Camera from apps on this PC (Windows 11).
	NoVcam bool `json:"noVcam"`
}

// Meeting remembers whose microphone, speakers and camera the meeting shortcut switches to.
type Meeting struct {
	MicFrom string `json:"micFrom"`
	SoundTo string `json:"soundTo"`
	CamFrom string `json:"camFrom"`
}

// virtualMicNames are output devices that apps such as Google Meet see as a microphone.
var virtualMicNames = []string{"FAI DeskLink virtual microphone", "CABLE Input", "VB-Audio", "BlackHole", "Loopback Audio", "Soundflower", "VoiceMeeter Input"}

// micSink picks where a received microphone plays. ok=false: nowhere (no virtual mic, or off).
// Never the speakers unless chosen: a remote microphone played on speakers is heard again by
// that computer's microphone or sound capture, which is the echo users hear in calls.
func micSink(cfg MediaCfg, outs []audioDev) (id, name string, ok bool) {
	switch cfg.MicOut {
	case "off":
		return "", "", false
	case "speakers":
		return cfg.OutDev, "speakers", true
	case "":
		for _, d := range outs {
			for _, v := range virtualMicNames {
				if strings.Contains(strings.ToLower(d.Name), strings.ToLower(v)) {
					return d.ID, d.Name, true
				}
			}
		}
		return "", "", false
	}
	for _, d := range outs {
		if d.ID == cfg.MicOut {
			return d.ID, d.Name, true
		}
	}
	return "", "", false
}

type audioDev struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type audioOut interface {
	Write(b []byte) // one or more whole frames
	Close()
}

// audioSys is implemented per OS (audio_darwin.go, audio_windows.go, audio_linux.go).
type audioSys interface {
	inputs() []audioDev
	outputs() []audioDev
	// capture delivers aBytes-sized frames until stop is called. loop=true captures what the
	// computer plays (id "" = default output) instead of a microphone.
	capture(id string, loop bool, fn func([]byte)) (stop func(), err error)
	play(id string) (audioOut, error)
	loopbackNote() string // "" when this computer's own sound can be captured directly
}

var audio audioSys = newAudio()

type mediaIn struct {
	from, kind string
	out        audioOut
	last, fail time.Time
	level      float64
}

type camFrame struct {
	jpg  []byte
	at   time.Time
	from string
}

var med = struct {
	sync.Mutex
	in              map[string]*mediaIn // from+"/"+kind
	cams            map[string]*camFrame
	stopMic, stopSy func()
	micOn, sysOn    string // device the running capture uses
	micLvl, sysLvl  float64
	micErr, sysErr  string
	sent            int64
	camSent         time.Time
}{in: map[string]*mediaIn{}, cams: map[string]*camFrame{}}

func mediaCfg() MediaCfg {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return appCfg.Media
}

// mediaLinked: is there anybody to send to?
func mediaLinked() bool {
	if h := curHost.Load(); h != nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, p := range h.peers {
			if p.ready {
				return true
			}
		}
		return false
	}
	cs := curClient.Load()
	return cs != nil && cs.paired.Load()
}

func myName() string {
	if h := curHost.Load(); h != nil {
		return h.disp(hostName)
	}
	if cs := curClient.Load(); cs != nil && cs.cfg.Name != "" {
		return cs.cfg.Name
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if appCfg.Name != "" {
		return appCfg.Name
	}
	return deviceName()
}

// mediaSend delivers a media message to every linked computer (never blocks; drops when busy).
var mediaSend = func(m Msg) {
	if h := curHost.Load(); h != nil {
		h.mu.Lock()
		var ss []*session
		for _, p := range h.peers {
			if p.ready {
				ss = append(ss, p.sess)
			}
		}
		h.mu.Unlock()
		for _, s := range ss {
			s.send(m)
		}
		return
	}
	if cs := curClient.Load(); cs != nil && cs.paired.Load() {
		cs.sess.send(m)
	}
}

func peak(b []byte) float64 {
	var p int
	for i := 0; i+1 < len(b); i += 2 {
		v := int(int16(binary.LittleEndian.Uint16(b[i:])))
		if v < 0 {
			v = -v
		}
		if v > p {
			p = v
		}
	}
	return float64(p) / 32768
}

func scale(b []byte, vol int) {
	if vol == 100 {
		return
	}
	for i := 0; i+1 < len(b); i += 2 {
		v := int(int16(binary.LittleEndian.Uint16(b[i:]))) * vol / 100
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		binary.LittleEndian.PutUint16(b[i:], uint16(int16(v)))
	}
}

// mediaRecv handles an audio frame or camera picture from another computer.
func mediaRecv(from string, m Msg) {
	if from == "" {
		from = "Host"
	}
	if m.T == "cam" {
		if len(m.A) == 0 || len(m.A) > camMax {
			return
		}
		med.Lock()
		med.cams[from] = &camFrame{jpg: m.A, at: time.Now(), from: from}
		med.Unlock()
		return
	}
	if len(m.A) == 0 || len(m.A)%4 != 0 {
		return
	}
	cfg := mediaCfg()
	key := from + "/" + m.S
	med.Lock()
	in := med.in[key]
	if in == nil {
		in = &mediaIn{from: from, kind: m.S}
		med.in[key] = in
	}
	in.last = time.Now()
	in.level = peak(m.A)
	out := in.out
	failed := time.Since(in.fail) < 10*time.Second
	med.Unlock()
	dev := cfg.OutDev
	if m.S == "mic" {
		_, outs := devices()
		id, _, ok := micSink(cfg, outs)
		if !ok {
			return // shown in the window: install a virtual microphone to use it in apps
		}
		dev = id
	} else if cfg.Mute || !playsHere(from, m.S) {
		return
	}
	if out == nil && failed {
		return
	}
	if out == nil {
		o, err := audio.play(dev)
		if err != nil {
			eng.logf("Cannot play sound from %s: %v", from, err)
			med.Lock()
			in.fail = time.Now() // retry in a while, not for every frame
			med.Unlock()
			return
		}
		med.Lock()
		if in.out == nil {
			in.out = o
			eng.logf("Playing %s from %s", kindName(m.S), from)
		} else {
			o.Close()
		}
		out = in.out
		med.Unlock()
	}
	vol := cfg.Vol
	if vol <= 0 {
		vol = 100
	}
	b := append([]byte(nil), m.A...)
	scale(b, vol)
	out.Write(b)
}

func kindName(k string) string {
	if k == "sys" {
		return "computer sound"
	}
	return "microphone"
}

// mediaLoop starts and stops capture as links and settings change, and closes idle players.
func mediaLoop() {
	for {
		mediaTick()
		time.Sleep(time.Second)
	}
}

func mediaTick() {
	cfg := mediaCfg()
	linked := mediaLinked()
	reconcile := func(want bool, dev string, loop bool, stop *func(), on *string, lvl *float64, errS *string, kind string) {
		med.Lock()
		running := *stop != nil
		same := *on == dev
		med.Unlock()
		if running && (!want || !same) {
			med.Lock()
			s := *stop
			*stop, *on, *lvl = nil, "", 0
			med.Unlock()
			s()
			eng.logf("Stopped sending %s", kindName(kind))
			running = false
		}
		if want && !running {
			name := myName()
			st, err := audio.capture(dev, loop, func(b []byte) {
				l := peak(b)
				med.Lock()
				*lvl = l
				med.sent++
				med.Unlock()
				mediaSend(Msg{T: "au", S: kind, R: name, A: append([]byte(nil), b...)})
			})
			med.Lock()
			if err != nil {
				if *errS != err.Error() {
					eng.logf("Cannot send %s: %v", kindName(kind), err)
				}
				*errS = err.Error()
			} else {
				*errS = ""
				*stop, *on = st, dev
				eng.logf("Sending %s", kindName(kind))
			}
			med.Unlock()
		}
		if !want {
			med.Lock()
			*errS = ""
			med.Unlock()
		}
	}
	vcamSync(cfg)
	sh, me := sharedNow(), myName()
	demandTick(cfg, sh, me, linked)
	// the shared microphone is only opened while another computer uses it (see demand.go)
	wantMic := cfg.SendMic || (sh.MicFrom != "" && sh.MicFrom == me && demanded("mic"))
	wantSys := cfg.SendSys || (sh.SoundTo != "" && sh.SoundTo != me)
	reconcile(wantMic && linked, cfg.MicDev, false, &med.stopMic, &med.micOn, &med.micLvl, &med.micErr, "mic")
	reconcile(wantSys && linked, cfg.SysDev, cfg.SysDev == "", &med.stopSy, &med.sysOn, &med.sysLvl, &med.sysErr, "sys")

	med.Lock()
	var idle []audioOut
	for k, in := range med.in {
		if time.Since(in.last) > staleAt || (cfg.Mute && in.kind != "mic" && in.out != nil) {
			if in.out != nil {
				idle = append(idle, in.out)
				in.out = nil
			}
			if time.Since(in.last) > staleAt {
				delete(med.in, k)
			}
		}
	}
	for k, c := range med.cams {
		if time.Since(c.at) > 10*time.Second {
			delete(med.cams, k)
		}
	}
	med.Unlock()
	for _, o := range idle {
		o.Close()
	}
}

// restartPlayers makes received sound move to a newly chosen speaker.
func restartPlayers() {
	med.Lock()
	var old []audioOut
	for _, in := range med.in {
		if in.out != nil {
			old = append(old, in.out)
			in.out = nil
		}
	}
	med.Unlock()
	for _, o := range old {
		o.Close()
	}
}

type mediaState struct {
	Cfg     MediaCfg       `json:"cfg"`
	Inputs  []audioDev     `json:"inputs"`
	Outputs []audioDev     `json:"outputs"`
	Linked  bool           `json:"linked"`
	Mic     map[string]any `json:"mic"`
	Sys     map[string]any `json:"sys"`
	Recv    []map[string]any `json:"recv"`
	Cams    []map[string]any `json:"cams"`
	LoopNote string        `json:"loopNote"`
	MicSink  string        `json:"micSink"` // where a received microphone goes now ("" = nowhere)
	VBCable  map[string]any `json:"vbcable"` // one-click VB-CABLE install (Windows)
	VCam     map[string]any `json:"vcam"`    // FAI DeskLink Camera (Windows 11)
}

var devCache struct {
	sync.Mutex
	at      time.Time
	in, out []audioDev
}

func devices() (in, out []audioDev) {
	devCache.Lock()
	defer devCache.Unlock()
	if time.Since(devCache.at) > 5*time.Second {
		devCache.in, devCache.out, devCache.at = audio.inputs(), audio.outputs(), time.Now()
	}
	return devCache.in, devCache.out
}

func mediaSnapshot() mediaState {
	in, out := devices()
	st := mediaState{Cfg: mediaCfg(), Inputs: in, Outputs: out, Linked: mediaLinked(), LoopNote: audio.loopbackNote()}
	if _, n, ok := micSink(st.Cfg, out); ok {
		st.MicSink = n
	}
	st.VBCable = vbCableState()
	st.VCam = vcamStateMap(st.Cfg)
	if st.Inputs == nil {
		st.Inputs = []audioDev{}
	}
	if st.Outputs == nil {
		st.Outputs = []audioDev{}
	}
	med.Lock()
	defer med.Unlock()
	st.Mic = map[string]any{"on": med.stopMic != nil, "level": med.micLvl, "err": med.micErr}
	st.Sys = map[string]any{"on": med.stopSy != nil, "level": med.sysLvl, "err": med.sysErr}
	st.Recv = []map[string]any{}
	for _, r := range med.in {
		st.Recv = append(st.Recv, map[string]any{"from": r.from, "kind": r.kind, "level": r.level, "playing": r.out != nil})
	}
	sort.Slice(st.Recv, func(i, j int) bool { return st.Recv[i]["from"].(string)+st.Recv[i]["kind"].(string) < st.Recv[j]["from"].(string)+st.Recv[j]["kind"].(string) })
	st.Cams = []map[string]any{}
	for _, c := range med.cams {
		if time.Since(c.at) < staleAt {
			st.Cams = append(st.Cams, map[string]any{"from": c.from, "at": c.at.UnixMilli()})
		}
	}
	sort.Slice(st.Cams, func(i, j int) bool { return st.Cams[i]["from"].(string) < st.Cams[j]["from"].(string) })
	return st
}

func registerMediaAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/media", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var c MediaCfg
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&c); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if c.Vol < 0 || c.Vol > 150 {
				c.Vol = 100
			}
			cfgMu.Lock()
			old := appCfg.Media
			c.Meet = old.Meet // only the meeting shortcut changes this
			appCfg.Media = c
			saveConfig(appCfg)
			cfgMu.Unlock()
			if old.OutDev != c.OutDev || old.MicOut != c.MicOut {
				restartPlayers()
			}
			go mediaTick()
		}
		json.NewEncoder(w).Encode(mediaSnapshot())
	}))
	// The window posts camera pictures here; GET ?from=NAME returns the latest picture from that computer.
	mux.HandleFunc("/api/cam", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, err := io.ReadAll(io.LimitReader(r.Body, camMax+1))
			if err != nil || len(b) == 0 || len(b) > camMax {
				http.Error(w, "bad picture", 400)
				return
			}
			if !mediaLinked() {
				http.Error(w, "not linked to another computer", 409)
				return
			}
			if !camWanted() {
				// no other computer needs this camera now: tell the window to switch it off
				w.Header().Set("X-Cam-Stop", "1")
				w.Write([]byte("not needed now"))
				return
			}
			med.Lock()
			med.camSent = time.Now()
			med.Unlock()
			mediaSend(Msg{T: "cam", R: myName(), A: b})
			w.Write([]byte("ok"))
			return
		}
		from := r.URL.Query().Get("from")
		camViewed(from) // the window shows it: ask that computer to keep its camera on
		med.Lock()
		c := med.cams[from]
		med.Unlock()
		if c == nil {
			http.Error(w, "no picture", 404)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(c.jpg)
	}))
	mux.HandleFunc("/api/perms", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var b struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			}
			json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
			if b.Action == "done" {
				cfgMu.Lock()
				appCfg.SetupDone = true
				saveConfig(appCfg)
				cfgMu.Unlock()
			} else if err := permAsk(b.ID); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		cfgMu.Lock()
		done := appCfg.SetupDone
		cfgMu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"perms": permList(), "done": done})
	}))
}

// perm is one thing the app needs the user (or the system) to allow.
type perm struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Why    string `json:"why"`
	Status string `json:"status"` // ok | needed | denied | info
	Note   string `json:"note,omitempty"`
	Button string `json:"button,omitempty"` // label of the action button ("" = none)
}

// playsHere: sound from another computer plays on the computer chosen for the speakers; with
// none chosen (or when that computer is the one sending), it plays on every other computer.
func playsHere(from, kind string) bool {
	sh := sharedNow()
	if sh.SoundTo == "" || sh.SoundTo == from {
		return true
	}
	return sh.SoundTo == myName()
}
