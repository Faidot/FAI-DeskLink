package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- automatic linking
//
// There is no Host/Client choice any more. Every computer runs the same "linker":
//   - it looks for another FAI DeskLink with the same passphrase on the network and joins it;
//   - if there is none, it waits for the others to join it.
// Underneath, the computer whose keyboard and mouse are used is the "host" of the link.
// Choosing "Use this keyboard & mouse" on another computer moves that role there.
//
// Shared settings (whose keyboard/mouse, microphone, speakers and camera are used, clipboard,
// shortcuts, scrolling) are kept the same on every linked computer: the latest change wins.

// Shared is the part of the settings every linked computer has in common.
type Shared struct {
	V            int64  `json:"v"`            // when it was last changed (unix ns); the newest wins
	KbdFrom      string `json:"kbdFrom"`      // computer whose keyboard and mouse are used ("" = any)
	MicFrom      string `json:"micFrom"`      // computer whose microphone is used ("" = none)
	SoundTo      string `json:"soundTo"`      // computer whose speakers play everybody's sound ("" = none)
	CamFrom      string `json:"camFrom"`      // computer whose camera is shown on the others ("" = none)
	NoClip       bool   `json:"noClip"`       // clipboard sharing off
	NoAutoSwap   bool   `json:"noAutoSwap"`   // Mac ↔ PC shortcuts off
	Swap         bool   `json:"swap"`         // always swap Ctrl and Cmd/Win
	InvertScroll bool   `json:"invertScroll"` // reverse scrolling
}

var sharedMu sync.Mutex

func sharedNow() Shared {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return appCfg.Shared
}

// sharedSet stores a newer shared state and applies it here. It returns false for an older one.
func sharedSet(s Shared) bool {
	ok, kbd := sharedStore(s)
	if kbd {
		lk.poke()
	}
	return ok
}

// sharedStore is sharedSet without waking the linker; kbd reports that the keyboard owner changed.
// A change made on this computer must reach the others before the linker switches roles, because
// switching stops the current connection (and with it anything still waiting to be sent).
func sharedStore(s Shared) (ok, kbd bool) {
	cfgMu.Lock()
	if s.V <= appCfg.Shared.V {
		cfgMu.Unlock()
		return false, false
	}
	old := appCfg.Shared
	appCfg.Shared = s
	saveConfig(appCfg)
	cfgMu.Unlock()
	clipOff.Store(s.NoClip)
	go mediaTick()
	return true, old.KbdFrom != s.KbdFrom
}

// flushDelay gives queued messages time to go out before a connection is closed for a role switch.
const flushDelay = 300 * time.Millisecond

func sharedMsg() Msg {
	b, _ := json.Marshal(sharedNow())
	return Msg{T: "shared", S: string(b)}
}

// sharedRecv handles shared settings from another computer (from = its name, "" on a client).
func sharedRecv(from string, m Msg) {
	var s Shared
	if json.Unmarshal([]byte(m.S), &s) != nil {
		return
	}
	if !sharedSet(s) {
		return
	}
	eng.logf("Settings updated from %s", orHost(from))
	if h := curHost.Load(); h != nil {
		h.broadcast(m, from) // pass it on to the other computers
	}
}

func orHost(n string) string {
	if n == "" {
		return "the other computer"
	}
	return n
}

// sharedBroadcast sends this computer's shared settings to every linked computer.
func sharedBroadcast() {
	m := sharedMsg()
	if h := curHost.Load(); h != nil {
		h.broadcast(m, "")
		return
	}
	if cs := curClient.Load(); cs != nil && cs.paired.Load() {
		cs.sess.send(m)
	}
}

// migrateShared moves settings that used to be per-computer into the shared block.
func migrateShared(c *Config) {
	if c.Shared.V == 0 {
		c.Shared.NoClip, c.Shared.Swap, c.Shared.NoAutoSwap, c.Shared.InvertScroll = c.NoClip, c.Swap, c.NoAutoSwap, c.InvertScroll
		if c.Media.SendMic && c.Name != "" {
			c.Shared.MicFrom = c.Name
		}
	}
	c.NoClip, c.Swap, c.NoAutoSwap, c.InvertScroll = false, false, false, false
	c.Media.SendMic, c.Media.SendSys = false, false
	if c.Role == "host" || c.Role == "client" || c.Role == "" {
		c.Role = "auto"
	}
}

// ---------------------------------------------------------------- the linker

type linker struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	wake    chan struct{}
	cfg     Config
	mode    string // "host" or "client" while the engine runs
	since   time.Time
	hint    string // address to try first (last host, or where the host moved to)
	lastErr string
}

var lk = &linker{wake: make(chan struct{}, 1)}

func (l *linker) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *linker) running() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cancel != nil
}

func (l *linker) Mode() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel == nil {
		return ""
	}
	return l.mode
}

// listenAddr: where a waiting computer listens (KMSHARE_LISTEN lets tests run several on one machine).
func listenAddr(port int) string {
	if a := os.Getenv("KMSHARE_LISTEN"); a != "" {
		return a
	}
	return ":" + itoa(port)
}

// myAddr is compared with other waiting computers' addresses to decide who joins whom.
func myAddr() string {
	if a := os.Getenv("KMSHARE_LISTEN"); a != "" {
		return a
	}
	return myIP()
}

// probe finds other computers that are waiting for links.
var probe = func(port int, hint string) []string {
	if s := os.Getenv("KMSHARE_PEERS"); s != "" { // tests: fixed list of addresses
		var out []string
		for _, a := range strings.Split(s, ",") {
			if h, p, err := net.SplitHostPort(a); err == nil && isHostPort(h, p) {
				out = append(out, a)
			}
		}
		return out
	}
	if hint != "" && isHost(hint, port) {
		return []string{hint}
	}
	return scanNetwork(port)
}

var ownIPs = localIPs

func isHost(ip string, port int) bool {
	if h, p, err := net.SplitHostPort(ip); err == nil {
		return isHostPort(h, p)
	}
	return isHostPort(ip, itoa(port))
}

func isHostPort(ip, port string) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), 700*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	buf := make([]byte, 16)
	_, err = io.ReadFull(c, buf)
	return err == nil
}

// ipLess orders addresses numerically; it decides which of two waiting computers joins the other.
func ipLess(a, b string) bool {
	x, y := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if x == nil || y == nil {
		return a < b
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return false
}

func myIP() string {
	ips := ownIPs()
	sort.Slice(ips, func(i, j int) bool { return ipLess(ips[i], ips[j]) })
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

// linkStart begins linking with cfg (the engine is started and switched by the linker).
func linkStart(cfg Config) error {
	cfg.Role = "auto"
	if cfg.Name == "" {
		cfg.Name = deviceName()
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		cfg.Port = 24800
	}
	if len(cfg.Pass) < 4 {
		return errString("passphrase must be at least 4 characters (use the same on every computer)")
	}
	if err := plat.CheckPermission(); err != nil {
		return err
	}
	linkStop()
	clipOff.Store(sharedNow().NoClip)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lk.mu.Lock()
	lk.cancel, lk.done, lk.cfg, lk.mode, lk.hint = cancel, done, cfg, "", cfg.Peer
	lk.mu.Unlock()
	go lk.run(ctx, done)
	return nil
}

func linkStop() {
	lk.mu.Lock()
	cancel, done := lk.cancel, lk.done
	lk.cancel = nil
	lk.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	eng.Stop()
}

type errString string

func (e errString) Error() string { return string(e) }

func (l *linker) set(mode, peer string) error {
	eng.Stop()
	l.mu.Lock()
	cfg := l.cfg
	l.mu.Unlock()
	cfgMu.Lock()
	cfg.Layout = appCfg.Layout // the layout may have changed since linking started
	cfgMu.Unlock()
	cfg.Role, cfg.Peer = mode, peer
	if err := eng.Start(cfg); err != nil {
		if s := err.Error(); s != l.lastErr {
			eng.logf("Cannot start: %v", err)
			l.lastErr = s
		}
		return err
	}
	l.lastErr = ""
	l.mu.Lock()
	l.mode, l.since = mode, time.Now()
	if peer != "" {
		l.hint = peer
	}
	l.mu.Unlock()
	if mode == "host" {
		eng.logf("Waiting for your other computers to connect…")
	} else {
		eng.logf("Joining %s…", peer)
	}
	return nil
}

func (l *linker) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	lastScan := time.Time{}
	for ctx.Err() == nil {
		l.step(&lastScan)
		select {
		case <-ctx.Done():
		case <-l.wake:
		case <-time.After(2 * time.Second):
		}
	}
	eng.Stop()
}

// step looks at the current link and changes it when needed.
func (l *linker) step(lastScan *time.Time) {
	l.mu.Lock()
	cfg, mode, since, hint := l.cfg, l.mode, l.since, l.hint
	l.mu.Unlock()
	me := cfg.Name
	sh := sharedNow()
	engRunning := func() bool { eng.mu.Lock(); defer eng.mu.Unlock(); return eng.running }()
	if !engRunning {
		mode = ""
	}
	find := func() []string {
		*lastScan = time.Now()
		var out []string
		own := map[string]bool{}
		for _, ip := range ownIPs() {
			own[ip] = true
		}
		for _, ip := range probe(cfg.Port, hint) {
			if !own[ip] {
				out = append(out, ip)
			}
		}
		return out
	}
	switch mode {
	case "":
		if sh.KbdFrom == me {
			l.set("host", "")
			return
		}
		if hosts := find(); len(hosts) > 0 {
			l.set("client", hosts[0])
			return
		}
		l.set("host", "")
	case "host":
		h := curHost.Load()
		if h == nil {
			return
		}
		// another computer was chosen for the keyboard and mouse: hand over to it
		if sh.KbdFrom != "" && sh.KbdFrom != me {
			h.mu.Lock()
			var ip string
			if p := h.peers[sh.KbdFrom]; p != nil && p.ready {
				ip = p.ip
			}
			h.mu.Unlock()
			if ip != "" {
				eng.logf("Handing the keyboard and mouse to %s", sh.KbdFrom)
				h.broadcast(sharedMsg(), "") // make sure everyone, the new host too, knows the choice
				h.broadcast(Msg{T: "rehost", S: ip}, sh.KbdFrom)
				time.Sleep(flushDelay) // let the messages go out
				l.set("client", ip)
				return
			}
		}
		h.mu.Lock()
		n := 0
		for _, p := range h.peers {
			if p.ready {
				n++
			}
		}
		h.mu.Unlock()
		if n > 0 || time.Since(*lastScan) < 10*time.Second || time.Since(since) < 4*time.Second {
			return
		}
		// alone: is another computer also waiting? Then one of the two joins the other.
		hosts := find()
		if len(hosts) == 0 {
			return
		}
		if sh.KbdFrom == me {
			// Normally the other computer joins this one within a few seconds. If it has not after
			// 20 s, it also believes its own keyboard is in use (a missed update): one of the two
			// joins the other so their settings meet again and the newest choice wins.
			if time.Since(since) > 20*time.Second && ipLess(hosts[0], myAddr()) {
				eng.logf("Both computers were waiting: joining %s to agree on the keyboard & mouse", hosts[0])
				l.set("client", hosts[0])
			}
			return
		}
		if sh.KbdFrom != "" || ipLess(hosts[0], myAddr()) {
			l.set("client", hosts[0])
		}
	case "client":
		if sh.KbdFrom == me { // this computer was chosen: the others will join it
			if cs := curClient.Load(); cs != nil && cs.paired.Load() {
				cs.sess.send(sharedMsg()) // tell the current host first, or it keeps waiting as host
				time.Sleep(flushDelay)
			}
			eng.logf("Using this computer's keyboard and mouse")
			l.set("host", "")
			return
		}
		if curClient.Load() != nil { // connected (or waiting for the pairing approval)
			l.mu.Lock()
			l.since = time.Now()
			l.mu.Unlock()
			return
		}
		if time.Since(since) < 8*time.Second {
			return
		}
		// the host went away: look again, or start waiting for the others
		if hosts := find(); len(hosts) > 0 {
			l.set("client", hosts[0])
			return
		}
		l.set("host", "")
	}
}

// rehost: the host says the keyboard and mouse moved to the computer at ip.
func rehostTo(ip string) {
	if ip == "" || !lk.running() {
		return
	}
	lk.mu.Lock()
	lk.hint = ip
	mode := lk.mode
	lk.mu.Unlock()
	if mode != "client" {
		return
	}
	go func() {
		time.Sleep(800 * time.Millisecond)
		lk.set("client", ip)
	}()
}

// ---------------------------------------------------------------- API

func registerLinkAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	// POST {field: value, …} changes shared settings on every linked computer.
	mux.HandleFunc("/api/shared", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<14))
			s := sharedNow()
			if err := json.Unmarshal(b, &s); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			s.V = time.Now().UnixNano()
			if old := sharedNow().V; s.V <= old {
				s.V = old + 1 // never older than what this computer already has (clocks can differ)
			}
			_, kbd := sharedStore(s)
			sharedBroadcast() // send first: a keyboard change makes the linker close this connection
			if kbd {
				go func() { time.Sleep(flushDelay); lk.poke() }()
			}
			for _, f := range []string{"kbdFrom", "micFrom", "soundTo", "camFrom"} {
				if strings.Contains(string(b), `"`+f+`"`) {
					eng.logf("Changed %s", map[string]string{"kbdFrom": "whose keyboard & mouse are used", "micFrom": "whose microphone is used", "soundTo": "which speakers play the sound", "camFrom": "whose camera is shown"}[f])
				}
			}
		}
		json.NewEncoder(w).Encode(sharedNow())
	}))
}

// devicesState lists the linked computers (this one first) for the app.
func devicesState() []string {
	me := ""
	cfgMu.Lock()
	me = appCfg.Name
	cfgMu.Unlock()
	if r := routeState(); r != nil {
		var ri routeInfo
		switch v := r.(type) {
		case routeInfo:
			ri = v
		case json.RawMessage:
			json.Unmarshal(v, &ri)
		}
		out := []string{}
		if me != "" {
			out = append(out, me)
		}
		for _, d := range ri.Devices {
			if d != me {
				out = append(out, d)
			}
		}
		return out
	}
	return nil
}
