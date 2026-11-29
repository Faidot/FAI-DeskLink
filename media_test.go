package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAudio stands in for the sound hardware: capture produces a tone, play counts what arrives.
type fakeAudio struct {
	mu       sync.Mutex
	played   map[string]int // output device -> bytes played
	captures atomic.Int64   // running captures
	loops    atomic.Int64   // loopback captures started
}

func (f *fakeAudio) inputs() []audioDev  { return []audioDev{{"mic1", "Test mic"}} }
func (f *fakeAudio) outputs() []audioDev {
	return []audioDev{{"spk1", "Test speakers"}, {"vcab", "CABLE Input (VB-Audio Virtual Cable)"}}
}
func (f *fakeAudio) loopbackNote() string { return "" }

func (f *fakeAudio) capture(id string, loop bool, fn func([]byte)) (func(), error) {
	if loop {
		f.loops.Add(1)
	}
	f.captures.Add(1)
	stop := make(chan struct{})
	go func() {
		fr := make([]byte, aBytes)
		for i := range fr {
			fr[i] = byte(i * 7)
		}
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				fn(fr)
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(stop); f.captures.Add(-1) }) }, nil
}

type fakeOut struct {
	f  *fakeAudio
	id string
}

func (o fakeOut) Write(b []byte) {
	o.f.mu.Lock()
	o.f.played[o.id] += len(b)
	o.f.mu.Unlock()
}
func (o fakeOut) Close() {}

func (f *fakeAudio) play(id string) (audioOut, error) { return fakeOut{f, id}, nil }

func (f *fakeAudio) bytes(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.played[id]
}

func useFakeAudio(t *testing.T) *fakeAudio {
	f := &fakeAudio{played: map[string]int{}}
	old := audio
	audio = f
	devCache.Lock()
	devCache.at = time.Time{} // forget devices listed by an earlier audio system
	devCache.Unlock()
	t.Cleanup(func() {
		cfgMu.Lock()
		appCfg.Media = MediaCfg{}
		cfgMu.Unlock()
		mediaTick() // stops any capture
		audio = old
		med.Lock()
		med.in, med.cams = map[string]*mediaIn{}, map[string]*camFrame{}
		med.Unlock()
	})
	return f
}

func setMedia(c MediaCfg) {
	cfgMu.Lock()
	appCfg.Media = c
	cfgMu.Unlock()
	mediaTick()
}

// Microphone and computer sound flow host → client and client → host for every OS pairing,
// play on the chosen speaker, and stop when switched off.
func TestMediaAllPairings(t *testing.T) {
	for i, tc := range [][2]string{{"windows", "darwin"}, {"darwin", "windows"}, {"windows", "windows"}, {"darwin", "darwin"}, {"linux", "windows"}, {"darwin", "linux"}} {
		t.Run(tc[0]+"-host_"+tc[1]+"-client", func(t *testing.T) {
			fa := useFakeAudio(t)
			link(t, 26100+i, tc[0], tc[1])
			cs := curClient.Load()
			waitFor(t, "client paired", func() bool { return cs.paired.Load() })

			// host shares its microphone; the client's speakers ("spk1") play it
			setMedia(MediaCfg{SendMic: true, OutDev: "spk1"})
			if fa.captures.Load() != 1 {
				t.Fatalf("microphone capture not started: %d", fa.captures.Load())
			}
			// the microphone goes to the virtual microphone, never to the speakers (that echoes in calls)
			waitFor(t, "client sends host microphone to the virtual mic", func() bool { return fa.bytes("vcab") >= 5*aBytes })
			if fa.bytes("spk1") != 0 {
				t.Fatal("a received microphone played on the speakers")
			}
			med.Lock()
			_, ok := med.in["H-"+tc[0]+"/mic"]
			med.Unlock()
			if !ok {
				t.Fatal("received stream not labelled with the host's name")
			}

			// computer sound (loopback) as well
			setMedia(MediaCfg{SendMic: true, SendSys: true, OutDev: "spk1"})
			if fa.captures.Load() != 2 || fa.loops.Load() != 1 {
				t.Fatalf("want mic + loopback capture, got %d captures, %d loopback", fa.captures.Load(), fa.loops.Load())
			}

			// switching both off stops capturing
			setMedia(MediaCfg{OutDev: "spk1"})
			if fa.captures.Load() != 0 {
				t.Fatalf("capture still running: %d", fa.captures.Load())
			}

			// client → host: the host plays what the client sends, labelled with the client's name
			before := fa.bytes("vcab")
			for j := 0; j < 5; j++ {
				cs.sess.send(Msg{T: "au", S: "mic", R: "C", A: make([]byte, aBytes)})
			}
			waitFor(t, "host gets client microphone", func() bool { return fa.bytes("vcab") >= before+5*aBytes })
			med.Lock()
			_, ok = med.in["C/mic"]
			med.Unlock()
			if !ok {
				t.Fatal("host did not label the client's sound")
			}

			// computer sound plays on the speakers
			before = fa.bytes("spk1")
			for j := 0; j < 5; j++ {
				cs.sess.send(Msg{T: "au", S: "sys", R: "C", A: make([]byte, aBytes)})
			}
			waitFor(t, "host plays client sound", func() bool { return fa.bytes("spk1") >= before+5*aBytes })

			// muted: no more sound plays
			setMedia(MediaCfg{OutDev: "spk1", Mute: true})
			before = fa.bytes("spk1")
			cs.sess.send(Msg{T: "au", S: "sys", R: "C", A: make([]byte, aBytes)})
			time.Sleep(150 * time.Millisecond)
			if fa.bytes("spk1") != before {
				t.Fatal("muted but sound still played")
			}

			// received microphone switched off: it goes nowhere
			setMedia(MediaCfg{OutDev: "spk1", MicOut: "off"})
			restartPlayers()
			v, sp := fa.bytes("vcab"), fa.bytes("spk1")
			cs.sess.send(Msg{T: "au", S: "mic", R: "C", A: make([]byte, aBytes)})
			time.Sleep(150 * time.Millisecond)
			if fa.bytes("vcab") != v || fa.bytes("spk1") != sp {
				t.Fatal("microphone set to nowhere still played")
			}
		})
	}
}

// Camera pictures posted by the window reach the other computer and can be fetched there.
func TestCameraFrames(t *testing.T) {
	useFakeAudio(t)
	link(t, 26150, "darwin", "windows")
	cs := curClient.Load()
	waitFor(t, "client paired", func() bool { return cs.paired.Load() })
	mux := http.NewServeMux()
	registerMediaAPI(mux, func(h http.HandlerFunc) http.HandlerFunc { return h })

	jpg := append([]byte{0xFF, 0xD8, 0xFF}, []byte(strings.Repeat("x", 5000))...)
	// nobody asked for this camera yet: the picture is not sent and the window is told to stop
	resetDemand(t)
	cfgMu.Lock()
	oldSh := appCfg.Shared
	appCfg.Shared = Shared{V: 1, CamFrom: myName()}
	cfgMu.Unlock()
	t.Cleanup(func() { cfgMu.Lock(); appCfg.Shared = oldSh; cfgMu.Unlock() })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/cam", strings.NewReader(string(jpg))))
	if rec.Code != 200 || rec.Header().Get("X-Cam-Stop") != "1" {
		t.Fatalf("picture nobody needs: %d, stop=%q", rec.Code, rec.Header().Get("X-Cam-Stop"))
	}
	time.Sleep(200 * time.Millisecond)
	med.Lock()
	sentAnyway := med.cams["H-darwin"] != nil
	med.Unlock()
	if sentAnyway {
		t.Fatal("a picture nobody asked for was sent")
	}
	demandRecv(Msg{T: "dm", S: "cam", Q: myName()})
	req := httptest.NewRequest("POST", "/api/cam", strings.NewReader(string(jpg)))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Cam-Stop") != "" {
		t.Fatalf("post picture: %d %s", rec.Code, rec.Body.String())
	}
	// the host broadcast it; the client (same process here) stored it under the host's name
	waitFor(t, "picture arrives", func() bool {
		med.Lock()
		defer med.Unlock()
		return med.cams["H-darwin"] != nil
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/cam?from=H-darwin", nil))
	if rec.Code != 200 || rec.Body.Len() != len(jpg) || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("get picture: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	st := mediaSnapshot()
	if len(st.Cams) != 1 || st.Cams[0]["from"] != "H-darwin" {
		t.Fatalf("state cams: %v", st.Cams)
	}
	// client → host
	cs.sess.send(Msg{T: "cam", R: "C", A: jpg})
	waitFor(t, "client picture at host", func() bool {
		med.Lock()
		defer med.Unlock()
		return med.cams["C"] != nil
	})
	// oversized pictures are refused
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/cam", strings.NewReader(strings.Repeat("x", camMax+10))))
	if rec.Code != 400 {
		t.Fatalf("oversized picture accepted: %d", rec.Code)
	}
}

// Audio frames are dropped, never fatal, when a connection is busy.
func TestMediaDropsWhenBusy(t *testing.T) {
	s := &session{out: make(chan Msg, 1), done: make(chan struct{})}
	s.out <- Msg{T: "x"}
	s.send(Msg{T: "au", A: []byte{1, 2, 3, 4}})
	s.send(Msg{T: "cam", A: []byte{1}})
	select {
	case <-s.done:
		t.Fatal("a full queue closed the connection for a media frame")
	default:
	}
}

func TestPCMQueueBoundsLatency(t *testing.T) {
	q := newPCMQueue(3)
	for i := 0; i < 10; i++ {
		q.push(make([]byte, aBytes))
	}
	if q.size() != 3*aBytes {
		t.Fatalf("queue keeps %d bytes, want %d", q.size(), 3*aBytes)
	}
	buf := make([]byte, aBytes)
	for i := 0; i < 4; i++ {
		q.fill(buf)
	}
	if q.size() != 0 {
		t.Fatal("queue not drained")
	}
	var got [][]byte
	f := &framer{fn: func(b []byte) { got = append(got, append([]byte(nil), b...)) }}
	f.add(make([]byte, aBytes/2))
	f.add(make([]byte, aBytes))
	if len(got) != 1 || len(got[0]) != aBytes {
		t.Fatalf("framer produced %d frames", len(got))
	}
}
