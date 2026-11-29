package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Config struct {
	Role         string             `json:"role"` // host | client
	Peer         string             `json:"peer"`
	Port         int                `json:"port"`
	Name         string             `json:"name"`   // this device's name
	Layout       []Cell             `json:"layout"` // host: how the screens are arranged
	Pass         string             `json:"pass"`
	Swap         bool               `json:"swap"`
	InvertScroll bool               `json:"invertScroll"`
	Autostart    bool               `json:"autostart"`         // run in background at login
	ID           string             `json:"id"`                // random device identity (fingerprint is derived from it)
	Trusted      map[string]string  `json:"trusted,omitempty"` // host: device name -> approved fingerprint
	Pins         map[string]string  `json:"pins,omitempty"`    // client: host address -> approved fingerprint
	Blocked      map[string]string  `json:"blocked,omitempty"` // removed computers: fingerprint -> name
	Seen         map[string]Peer    `json:"seen,omitempty"`    // added computers: fingerprint -> where it was last found
	Profiles     map[string]Profile `json:"profiles,omitempty"`
	ActiveProf   string             `json:"activeProfile,omitempty"`
	Theme        string             `json:"theme,omitempty"` // system | light | dark
	TrayLatency  bool               `json:"trayLatency,omitempty"`
	UpdateURL    string             `json:"updateUrl,omitempty"`
	NoClip       bool               `json:"noClip"`     // clipboard sharing switched off
	Enabled      bool               `json:"enabled"`    // was sharing when last used; resumes on login
	NoAutoSwap   bool               `json:"noAutoSwap"` // keep Ctrl as Ctrl between Mac and Windows
	Media        MediaCfg           `json:"media"`      // sound, microphone and camera sharing
	SetupDone    bool               `json:"setupDone,omitempty"`
	KeySet       bool               `json:"keySet,omitempty"`    // the person set (or confirmed) the group key (2.6.6+)
	GuideDone    bool               `json:"guideDone,omitempty"` // the welcome guide was shown
	Shared       Shared             `json:"shared"`              // the same on every linked computer
	OS           string             `json:"-"`                   // tests only: pretend to be this OS
}

// Cell places one screen on the layout grid ("@host" is the host computer itself).
type Cell struct {
	Name string `json:"name"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Ox   int    `json:"ox,omitempty"` // fine alignment (screen px) when neighbours above/below differ in width
	Oy   int    `json:"oy,omitempty"` // fine alignment (screen px) when neighbours left/right differ in height
}

const (
	hostName     = "@host"
	gridW, gridH = 5, 3
)

var dirs = map[string][2]int{"right": {1, 0}, "left": {-1, 0}, "top": {0, -1}, "bottom": {0, 1}}
var opposite = map[string]string{"right": "left", "left": "right", "top": "bottom", "bottom": "top"}
var edgeChar = map[string]byte{"left": 'l', "right": 'r', "top": 't', "bottom": 'b'}

func normalizeLayout(in []Cell) []Cell {
	var out []Cell
	taken := map[[2]int]bool{}
	hasHost := false
	for _, c := range in {
		if c.X < 0 || c.X >= gridW || c.Y < 0 || c.Y >= gridH || c.Name == "" || taken[[2]int{c.X, c.Y}] {
			continue
		}
		if c.Name == hostName {
			hasHost = true
		}
		taken[[2]int{c.X, c.Y}] = true
		out = append(out, c)
	}
	if !hasHost {
		for _, p := range [][2]int{{2, 1}, {1, 1}, {3, 1}, {2, 0}, {2, 2}} {
			if !taken[p] {
				out = append(out, Cell{Name: hostName, X: p[0], Y: p[1]})
				break
			}
		}
	}
	return out
}

// autoPlace puts a newly seen device in the free cell nearest the host (right side first).
func autoPlace(l []Cell, name string) []Cell {
	var hx, hy int
	taken := map[[2]int]bool{}
	for _, c := range l {
		taken[[2]int{c.X, c.Y}] = true
		if c.Name == hostName {
			hx, hy = c.X, c.Y
		}
	}
	type cand struct{ x, y, score int }
	var cs []cand
	for y := 0; y < gridH; y++ {
		for x := 0; x < gridW; x++ {
			if taken[[2]int{x, y}] {
				continue
			}
			dx, dy := x-hx, y-hy
			d := max(dx, -dx) + max(dy, -dy)
			pref := 4
			switch {
			case dy == 0 && dx > 0:
				pref = 0
			case dy == 0 && dx < 0:
				pref = 1
			case dx == 0 && dy > 0:
				pref = 2
			case dx == 0 && dy < 0:
				pref = 3
			}
			cs = append(cs, cand{x, y, d*10 + pref})
		}
	}
	if len(cs) == 0 {
		return l
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].score < cs[j].score })
	return append(l, Cell{Name: name, X: cs[0].x, Y: cs[0].y})
}

func deviceName() string {
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local")
	if h == "" {
		h = "device"
	}
	return h
}

type Engine struct {
	peers []string

	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	done    chan struct{}
	status  string
	logs    []string
}

var eng = &Engine{status: "Stopped"}

func (e *Engine) logf(f string, a ...any) {
	line := fmt.Sprintf(f, a...)
	logToFile(line)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.logs = append(e.logs, time.Now().Format("15:04:05 ")+line)
	if len(e.logs) > 60 {
		e.logs = e.logs[len(e.logs)-60:]
	}
}

func (e *Engine) peerNames() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.peers...)
}

func (e *Engine) setStatus(s string) {
	e.mu.Lock()
	e.status = s
	e.mu.Unlock()
}

var clipOff atomic.Bool

func (e *Engine) Start(cfg Config) error {
	clipOff.Store(cfg.NoClip)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return errors.New("already running")
	}
	if len(cfg.Pass) < 4 {
		return errors.New("passphrase must be at least 4 characters (use the same on both computers)")
	}
	if cfg.Name == "" {
		cfg.Name = deviceName()
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		cfg.Port = 24800
	}
	if cfg.Role != "host" && cfg.Role != "client" {
		return errors.New("choose a role")
	}
	if cfg.Role == "client" && cfg.Peer == "" {
		return errors.New("enter the IP address of the host computer")
	}
	if err := plat.CheckPermission(); err != nil {
		return err
	}
	base, err := deriveBase(cfg.Pass)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	if cfg.Role == "host" {
		if err := plat.StartCapture(); err != nil {
			cancel()
			return err
		}
		ln, err := net.Listen("tcp", listenAddr(cfg.Port))
		if err != nil {
			cancel()
			return err
		}
		curHost.Store(newHostState(cfg))
		go e.runHost(ctx, cfg, base, ln, done)
	} else {
		go e.runClient(ctx, cfg, base, done)
	}
	e.running, e.cancel, e.done = true, cancel, done
	return nil
}

func (e *Engine) Stop() {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return
	}
	cancel, done := e.cancel, e.done
	e.running = false
	e.mu.Unlock()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	e.setStatus("Stopped")
}

// ---------------------------------------------------------------- clipboard

const maxClip = 1 << 20

type clipSync struct {
	mu   sync.Mutex
	last string
}

// run watches the local clipboard and calls send on changes until done is closed.
func (c *clipSync) run(done <-chan struct{}, send func(Msg)) {
	c.mu.Lock()
	c.last = plat.ClipGet()
	c.mu.Unlock()
	t := time.NewTicker(400 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		s := plat.ClipGet()
		c.mu.Lock()
		changed := !clipOff.Load() && s != "" && s != c.last && len(s) <= maxClip
		if changed {
			c.last = s
		}
		c.mu.Unlock()
		if changed {
			send(Msg{T: "clip", S: s})
		}
	}
}

func (c *clipSync) apply(s string) {
	if s == "" || len(s) > maxClip || clipOff.Load() {
		return
	}
	c.mu.Lock()
	c.last = s
	c.mu.Unlock()
	plat.ClipSet(s)
}

// ---------------------------------------------------------------- host

type peer struct {
	name     string
	ip       string // address it connected from (for handing over the keyboard and mouse)
	sess     *session
	ready    bool         // the client confirmed this host and will act on input
	lastSeen atomic.Int64 // unix nanoseconds of the last message from this computer
}

type hostState struct {
	mu                     sync.Mutex
	cfg                    Config
	layout                 []Cell
	peers                  map[string]*peer
	active                 string // hostName = this computer has the keyboard/mouse
	lastRet                time.Time
	pressed                map[int]bool
	locked                 bool         // Scroll Lock: cursor stays on the current screen
	eaten                  map[int]bool // hotkey keys whose release must also be swallowed
	leftDown               bool         // left mouse button is held
	drag                   *dragState   // files being dragged across screens
	clip                   *clipSync
	minx, miny, maxx, maxy int
	kbdTo                  string // "" = keyboard follows the mouse, else the computer that gets typing
}

var curHost atomic.Pointer[hostState]

func frac(v, lo, hi int) float64 {
	if hi <= lo {
		return 0.5
	}
	f := float64(v-lo) / float64(hi-lo)
	return min(1, max(0, f))
}

func (h *hostState) cell(name string) (Cell, bool) {
	for _, c := range h.layout {
		if c.Name == name {
			return c, true
		}
	}
	return Cell{}, false
}

// reachable returns the connected screen next to `name` in direction edge.
func (h *hostState) reachable(name, edge string) (string, bool) {
	c, ok := h.cell(name)
	if !ok {
		return "", false
	}
	d := dirs[edge]
	for _, o := range h.layout {
		if o.X == c.X+d[0] && o.Y == c.Y+d[1] {
			if o.Name == hostName {
				return o.Name, true
			}
			if p, on := h.peers[o.Name]; on && p.ready {
				return o.Name, true
			}
		}
	}
	return "", false
}

func (h *hostState) mask(name string) string {
	var b []byte
	for e, ch := range edgeChar {
		if _, ok := h.reachable(name, e); ok {
			b = append(b, ch)
		}
	}
	return string(b)
}

func (h *hostState) activePeer() *peer {
	if h.active == hostName {
		return nil
	}
	return h.peers[h.active]
}

func (h *hostState) placeAtEdge(edge string, p float64) {
	w, ht := float64(h.maxx-h.minx), float64(h.maxy-h.miny)
	x, y := h.minx+int(p*w), h.miny+int(p*ht)
	const inset = 12
	switch edge {
	case "right":
		x = h.maxx - 1 - inset
	case "left":
		x = h.minx + inset
	case "top":
		y = h.miny + inset
	case "bottom":
		y = h.maxy - 1 - inset
	}
	plat.SetCursor(x, y)
}

// callers hold h.mu
func (h *hostState) goLocalCenter() {
	if h.active == hostName {
		return
	}
	h.active = hostName
	h.lastRet = time.Now()
	plat.SetRemote(false)
	plat.SetCursor((h.minx+h.maxx)/2, (h.miny+h.maxy)/2)
	h.pushRouteLocked()
}

// switchTo moves control to `target`, having left the current screen through `edge`.
func (h *hostState) switchTo(target, edge string, p float64) {
	if target == hostName {
		h.active = hostName
		h.lastRet = time.Now()
		plat.SetRemote(false)
		h.placeAtEdge(opposite[edge], p)
		h.pushRouteLocked()
		return
	}
	pe := h.peers[target]
	if pe == nil {
		h.goLocalCenter()
		return
	}
	if h.active == hostName {
		plat.SetRemote(true)
	}
	h.active = target
	pe.sess.send(Msg{T: "enter", E: edge, P: p, N: h.mask(target)})
	if h.kbdTo == "" {
		for k, d := range h.pressed { // carry held modifiers (Shift, Ctrl…) across
			if d {
				pe.sess.send(Msg{T: "key", C: k, D: true})
			}
		}
	}
	h.pushRouteLocked()
}

func (h *hostState) broadcast(m Msg, except string) {
	h.mu.Lock()
	var ss []*session
	for n, p := range h.peers {
		if n != except {
			ss = append(ss, p.sess)
		}
	}
	h.mu.Unlock()
	for _, s := range ss {
		s.send(m)
	}
}

func capMove(x, y, dx, dy int) bool {
	h := curHost.Load()
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active != hostName {
		pe := h.activePeer()
		if pe == nil {
			h.goLocalCenter()
			return false
		}
		pe.sess.send(Msg{T: "mv", X: dx, Y: dy})
		return true
	}
	if len(h.peers) == 0 || h.locked || time.Since(h.lastRet) < 400*time.Millisecond {
		return false
	}
	type hit struct {
		edge string
		on   bool
		p    float64
	}
	for _, c := range []hit{
		{"right", x >= h.maxx-1, frac(y, h.miny, h.maxy)},
		{"left", x <= h.minx, frac(y, h.miny, h.maxy)},
		{"top", y <= h.miny, frac(x, h.minx, h.maxx)},
		{"bottom", y >= h.maxy-1, frac(x, h.minx, h.maxx)},
	} {
		if !c.on {
			continue
		}
		if n, ok := h.reachable(hostName, c.edge); ok && n != hostName {
			q, _ := h.mapEdge(hostName, n, c.edge, c.p)
			if h.leftDown && h.drag == nil {
				go h.detectDrag()
			}
			h.switchTo(n, c.edge, q)
			return true
		}
	}
	return false
}

func capButton(b int, down bool) bool {
	h := curHost.Load()
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	pe := h.activePeer()
	if b == 0 {
		h.leftDown = down
		if down && pe == nil {
			go plat.DragBegin()
		}
		if !down && h.drag != nil { // dropped: the screen under the cursor receives the files
			d := h.drag
			h.drag = nil
			h.finishDrag(d)
			return pe != nil
		}
	}
	if pe == nil {
		return false
	}
	pe.sess.send(Msg{T: "btn", B: b, D: down})
	return true
}

func capWheel(dx, dy int) bool {
	h := curHost.Load()
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	pe := h.activePeer()
	if pe == nil {
		return false
	}
	if h.cfg.InvertScroll || sharedNow().InvertScroll {
		dx, dy = -dx, -dy
	}
	pe.sess.send(Msg{T: "wh", X: dx, Y: dy})
	return true
}

// capKey: code -1 = unknown key (swallowed while remote, never forwarded).
// Emergency exit: Ctrl+Alt+Shift+Esc returns control to this computer.
var keysSent, keysGot atomic.Int64

// hotkey handles host-level shortcuts (work wherever the cursor is):
//
//	Scroll Lock            lock / unlock the cursor to the current screen
//	Ctrl+Alt+Shift+0       jump to this computer
//	Ctrl+Alt+Shift+1..9    jump to the 1st..9th other computer (alphabetical)
//	Ctrl+Alt+Shift+M       meeting microphone, speakers and camera on / off
func (h *hostState) hotkey(code int, down bool) bool {
	if h.eaten == nil {
		h.eaten = map[int]bool{}
	}
	if !down {
		if h.eaten[code] {
			delete(h.eaten, code)
			return true
		}
		return false
	}
	if code == byName["ScrollLock"] {
		h.eaten[code] = true
		h.locked = !h.locked
		if h.locked {
			eng.logf("Cursor locked to the current screen (Scroll Lock to unlock)")
		} else {
			eng.logf("Cursor unlocked")
		}
		return true
	}
	if !(h.pressed[byName["LCtrl"]] && h.pressed[byName["LAlt"]] && h.pressed[byName["LShift"]]) {
		return false
	}
	if code == byName["M"] { // meeting microphone, speakers and camera on/off
		h.eaten[code] = true
		go meetingToggle()
		return true
	}
	for n := 0; n <= 9; n++ {
		if code != byName[string(rune('0'+n))] {
			continue
		}
		h.eaten[code] = true
		var names []string
		for name := range h.peers {
			names = append(names, name)
		}
		sort.Strings(names)
		if n == 0 {
			if old := h.activePeer(); old != nil {
				old.sess.send(Msg{T: "leave"})
			}
			h.goLocalCenter()
			return true
		}
		if n > len(names) {
			return true
		}
		if old := h.activePeer(); old != nil {
			old.sess.send(Msg{T: "leave"})
		}
		h.switchTo(names[n-1], "left", 0.5)
		eng.logf("Hotkey: switched to %s", names[n-1])
		return true
	}
	return false
}

func capKey(code int, down bool) bool {
	h := curHost.Load()
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if code >= 0 {
		h.pressed[code] = down
	}
	if code >= 0 && h.hotkey(code, down) {
		return true
	}
	if code == byName["Esc"] && down && h.pressed[byName["LCtrl"]] && h.pressed[byName["LAlt"]] && h.pressed[byName["LShift"]] {
		if mp := h.activePeer(); mp != nil || h.kbdTo != "" { // emergency: mouse and keyboard back here
			if mp != nil {
				mp.sess.send(Msg{T: "leave"})
			}
			h.goLocalCenter()
			if h.kbdTo != "" {
				h.setKeyboard("")
			}
			return true
		}
	}
	pe, local := h.keyTarget()
	if local {
		return false
	}
	if code >= 0 {
		if down && keysSent.Add(1) <= 3 {
			eng.logf("Keyboard: sending %s to %s", keyTable[code].name, h.active)
		}
		pe.sess.send(Msg{T: "key", C: code, D: down})
	}
	return true
}

func (e *Engine) refreshPeers(hs *hostState) {
	hs.mu.Lock()
	var names, waiting []string
	for n, p := range hs.peers {
		if p.ready {
			names = append(names, n)
		} else {
			waiting = append(waiting, n)
		}
	}
	hs.mu.Unlock()
	sort.Strings(names)
	sort.Strings(waiting)
	hs.broadcast(Msg{T: "plist", S: strings.Join(append([]string{hs.cfg.Name}, names...), "\n")}, "")
	hs.pushLayout()
	hs.mu.Lock()
	hs.pushRouteLocked()
	hs.mu.Unlock()
	e.mu.Lock()
	e.peers = names
	if len(names) == 0 && len(waiting) > 0 {
		e.status = "Approve this computer on " + strings.Join(waiting, ", ") + " to finish connecting"
	} else if len(names) == 0 {
		e.status = fmt.Sprintf("Waiting for other computers (port %d)…", hs.cfg.Port)
	} else {
		e.status = fmt.Sprintf("Connected: %s — move the mouse off a screen edge to cross", strings.Join(names, ", "))
	}
	e.mu.Unlock()
}

func newHostState(cfg Config) *hostState {
	hs := &hostState{cfg: cfg, layout: normalizeLayout(cfg.Layout), peers: map[string]*peer{},
		active: hostName, pressed: map[int]bool{}, clip: &clipSync{}}
	hs.minx, hs.miny, hs.maxx, hs.maxy = plat.Bounds()
	scrSet(hostName, hs.maxx-hs.minx, hs.maxy-hs.miny)
	return hs
}

func (e *Engine) runHost(ctx context.Context, cfg Config, base []byte, ln net.Listener, done chan struct{}) {
	defer close(done)
	hs := curHost.Load() // created by Start, so layout changes made right after Start are kept
	go statLoop(ctx.Done(), func() string { return cfg.Name }, nil)
	go hs.watchdog(ctx.Done())
	go hs.clip.run(ctx.Done(), func(m Msg) { hs.broadcast(m, "") })
	go func() { <-ctx.Done(); ln.Close() }()
	e.refreshPeers(hs)
	e.logf("Host started on port %d.", cfg.Port)
	for {
		c, err := ln.Accept()
		if err != nil {
			break
		}
		if tc, ok := c.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		go e.hostConn(hs, c, base)
	}
	hs.mu.Lock()
	hs.goLocalCenter()
	var all []*session
	for _, p := range hs.peers {
		all = append(all, p.sess)
	}
	hs.peers = map[string]*peer{}
	hs.mu.Unlock()
	for _, s := range all {
		s.close()
	}
	curHost.Store(nil)
	e.mu.Lock()
	e.peers = nil
	e.mu.Unlock()
}

func cleanName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == hostName {
		s = "device"
	}
	if r := []rune(s); len(r) > 32 {
		s = string(r[:32])
	}
	return s
}

func (e *Engine) hostConn(hs *hostState, c net.Conn, base []byte) {
	sc, err := handshake(c, base, true)
	if err != nil {
		c.Close()
		return
	}
	hello, err := sc.read()
	if err != nil || hello.T != "hello" {
		if errors.Is(err, errAuth) {
			e.logf("%s: %v", c.RemoteAddr(), err)
		}
		c.Close()
		return
	}
	name := cleanName(hello.S)
	sess := newSession(sc)
	if hello.F == "" {
		e.logf("%s (%s) is an old version of the app - update it", name, c.RemoteAddr())
		sess.close()
		return
	}
	if isBlocked(hello.F) {
		blockedLog(name)
		sess.close()
		return
	}
	if t := trustedFP(name); t != hello.F {
		if !pairAsk("host", name, hello.F, t != "") {
			e.logf("Pairing refused or timed out: %s", name)
			sess.close()
			return
		}
		trustSet(name, hello.F)
	}
	sess.send(Msg{T: "hello", S: hs.cfg.Name, F: selfFP(), O: osOf(hs.cfg)})
	if ip, _, err := net.SplitHostPort(c.RemoteAddr().String()); err == nil {
		go rememberPeers([]Peer{{Addr: ip, Name: name, FP: hello.F, OS: hello.O}})
	}
	if hello.W > 0 && hello.H > 0 {
		scrSet(name, hello.W, hello.H)
	}
	hs.mu.Lock()
	old := hs.peers[name]
	if hs.active == name {
		hs.goLocalCenter()
	}
	placed := false
	if _, ok := hs.cell(name); !ok {
		hs.layout = autoPlace(hs.layout, name)
		placed = true
	}
	layout := append([]Cell(nil), hs.layout...)
	ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	if hello.Q != "" { // tests: the address this computer listens on
		ip = hello.Q
	}
	np := &peer{name: name, sess: sess, ip: ip}
	np.lastSeen.Store(time.Now().UnixNano())
	hs.peers[name] = np
	hs.mu.Unlock()
	if old != nil {
		old.sess.close()
	}
	if placed {
		persistLayout(layout)
	}
	e.logf("Connected: %s (%s)", name, c.RemoteAddr())
	e.refreshPeers(hs)
	hs.mu.Lock()
	me := hs.peers[name]
	hs.mu.Unlock()
	for {
		m, err := sc.read()
		if err != nil {
			if errors.Is(err, errAuth) {
				e.logf("%s: %v", name, err)
			}
			break
		}
		if me != nil {
			me.lastSeen.Store(time.Now().UnixNano())
		}
		switch m.T {
		case "ping":
			sess.send(Msg{T: "pong", Z: m.Z})
		case "pong":
			monPush(name, "lat", float64(time.Now().UnixNano()-m.Z)/1e6)
		case "ready":
			hs.mu.Lock()
			if p := hs.peers[name]; p != nil && p.sess == sess {
				p.ready = true
			}
			hs.mu.Unlock()
			e.logf("%s is ready", name)
			sess.send(sharedMsg())
			for _, t := range trustMsgs(name) { // so it knows everybody it may meet in the group
				sess.send(t)
			}
			e.refreshPeers(hs)
		case "route": // a client chose where the mouse or keyboard goes
			hs.route(m.S, m.Q)
		case "lost": // the client is not active but is receiving input: take the cursor back
			hs.mu.Lock()
			if hs.active == name {
				hs.goLocalCenter()
				e.logf("Cursor brought back from %s", name)
			}
			hs.mu.Unlock()
		case "setlayout": // a client rearranged the screens
			var l []Cell
			if json.Unmarshal([]byte(m.S), &l) == nil {
				l = normalizeLayout(l)
				hs.mu.Lock()
				hs.layout = l
				hs.mu.Unlock()
				persistLayout(l)
				hs.pushLayout()
			}
		case "stat":
			monPush(name, "cpu", m.P)
			monPush(name, "mem", float64(m.X)/10)
		case "fs", "fd", "fe":
			hs.routeFile(name, m)
		case "clip":
			hs.clip.apply(m.S)
			hs.broadcast(m, name)
		case "au", "cam":
			mediaRecv(name, m)
		case "dm":
			demandRecv(m)
		case "shared":
			sharedRecv(name, m)
		case "trust":
			trustRecv(name, m)
		case "ret":
			hs.mu.Lock()
			if hs.active == name {
				target, ok := hs.reachable(name, m.E)
				if !ok {
					target = hostName
				}
				q, _ := hs.mapEdge(name, target, m.E, m.P)
				if m.B == 1 && hs.leftDown {
					hs.drag = &dragState{from: name}
				}
				hs.switchTo(target, m.E, q)
			}
			hs.mu.Unlock()
		}
	}
	sess.close()
	hs.mu.Lock()
	gone := false
	if p := hs.peers[name]; p != nil && p.sess == sess {
		delete(hs.peers, name)
		if hs.active == name {
			hs.goLocalCenter()
		}
		if hs.kbdTo == name {
			hs.kbdTo = ""
		}
		gone = true
	}
	hs.mu.Unlock()
	if gone {
		monDrop(name)
		e.logf("Disconnected: %s", name)
		e.refreshPeers(hs)
	}
}

// ---------------------------------------------------------------- client

type clientState struct {
	cfg                    Config
	sess                   *session
	active                 bool
	entry                  string // client edge through which the cursor entered
	mask                   string // edges that lead to another screen (l r t b)
	vx, vy                 float64
	minx, miny, maxx, maxy int
	addr                   string
	dragPaths              []string
	hostName               string
	lastDeact, lastLost    time.Time
	paired                 atomic.Bool // host fingerprint confirmed
	keys                   map[int]bool
	btns                   map[int]bool
	clip                   *clipSync
	hostOS                 string    // operating system of the host
	kbdOn                  bool      // host sends typing here even while the mouse is elsewhere
	lastPost               time.Time // last pointer move this client made
}

func (c *clientState) activate(hostEdge string, p float64, mask string) {
	c.mask = mask
	c.minx, c.miny, c.maxx, c.maxy = plat.Bounds()
	w, h := float64(c.maxx-c.minx), float64(c.maxy-c.miny)
	c.vx, c.vy = float64(c.minx)+p*w, float64(c.miny)+p*h
	const inset = 3
	switch hostEdge {
	case "right":
		c.entry, c.vx = "left", float64(c.minx+inset)
	case "left":
		c.entry, c.vx = "right", float64(c.maxx-1-inset)
	case "top":
		c.entry, c.vy = "bottom", float64(c.maxy-1-inset)
	default:
		c.entry, c.vy = "top", float64(c.miny+inset)
	}
	c.active = true
	plat.Move(int(c.vx), int(c.vy), 0, 0)
	c.lastPost = time.Now()
}

func (c *clientState) deactivate() {
	if !c.active {
		return
	}
	c.active = false
	c.lastDeact = time.Now()
	for k, d := range c.keys {
		if d {
			plat.Key(k, false)
		}
	}
	for b, d := range c.btns {
		if d {
			plat.Button(b, false)
		}
	}
	c.keys, c.btns = map[int]bool{}, map[int]bool{}
}

func (c *clientState) move(dx, dy int) {
	c.syncCursor()
	nx, ny := c.vx+float64(dx), c.vy+float64(dy)
	pv := min(1, max(0, (c.vy-float64(c.miny))/float64(c.maxy-c.miny)))
	ph := min(1, max(0, (c.vx-float64(c.minx))/float64(c.maxx-c.minx)))
	for _, h := range []struct {
		edge string
		out  bool
		p    float64
	}{
		{"left", nx < float64(c.minx) && dx < 0, pv},
		{"right", nx > float64(c.maxx-1) && dx > 0, pv},
		{"top", ny < float64(c.miny) && dy < 0, ph},
		{"bottom", ny > float64(c.maxy-1) && dy > 0, ph},
	} {
		if h.out && strings.IndexByte(c.mask, edgeChar[h.edge]) >= 0 {
			dragging := 0
			if c.btns[0] {
				if paths := plat.DragFiles(); len(paths) > 0 {
					c.dragPaths = paths
					dragging = 1
					cancelLocalDrag(false) // Esc first, so releasing the button below cannot drop the file here
				}
			}
			c.deactivate()
			c.sess.send(Msg{T: "ret", E: h.edge, P: h.p, B: dragging})
			return
		}
	}
	c.vx = min(float64(c.maxx-1), max(float64(c.minx), nx))
	c.vy = min(float64(c.maxy-1), max(float64(c.miny), ny))
	plat.Move(int(c.vx), int(c.vy), dx, dy)
	c.lastPost = time.Now()
}

func (c *clientState) handle(m Msg) {
	switch m.T {
	case "ping":
		c.sess.send(Msg{T: "pong", Z: m.Z})
		return
	case "pong":
		monPush(c.hostLabel(), "lat", float64(time.Now().UnixNano()-m.Z)/1e6)
		return
	case "hello":
		c.hostName = m.S
		c.hostOS = m.O
		go c.pair(m)
		return
	case "plist":
		var others []string
		for _, n := range strings.Split(m.S, "\n") {
			if n != "" && n != c.cfg.Name {
				others = append(others, n)
			}
		}
		eng.mu.Lock()
		eng.peers = others
		eng.mu.Unlock()
		return
	}
	if !c.paired.Load() {
		return
	}
	switch m.T {
	case "layout":
		remoteLayout.Store(m.S)
	case "route":
		clientRoute.Store(m.S)
	case "kbd":
		c.kbdOn = m.B == 1
		if !c.kbdOn && !c.active {
			for k, d := range c.keys {
				if d {
					plat.Key(k, false)
				}
			}
			c.keys = map[int]bool{}
		}
	case "dgsend":
		paths := c.dragPaths
		c.dragPaths = nil
		go sendPaths(c.cfg.Name, m.Q, paths, c.sess.sendBlock)
	case "fs", "fd", "fe":
		fileMsg(m)
	case "clip":
		c.clip.apply(m.S)
	case "au", "cam":
		mediaRecv(m.R, m)
	case "dm":
		demandRecv(m)
	case "shared":
		sharedRecv("", m)
	case "trust":
		trustRecv("", m)
	case "rehost":
		rehostTo(m.S)
	case "enter":
		c.activate(m.E, m.P, m.N)
	case "leave":
		c.deactivate()
	case "mv":
		if c.active {
			c.move(m.X, m.Y)
		} else {
			c.noteLost()
		}
	case "btn":
		if c.active {
			c.btns[m.B] = m.D
			if m.B == 0 && m.D {
				plat.DragBegin()
			}
			plat.Button(m.B, m.D)
		}
	case "wh":
		if c.active {
			plat.Wheel(m.X, m.Y)
		}
	case "key":
		if m.D && keysGot.Add(1) <= 3 {
			eng.logf("Keyboard: received key code %d (active=%v)", m.C, c.active)
		}
		if (c.active || c.kbdOn) && m.C >= 0 && m.C < len(keyTable) {
			k := m.C
			if c.swapKeys() {
				k = swapCtrlMeta(k)
			}
			c.keys[k] = m.D
			plat.Key(k, m.D)
		}
	}
}

func (e *Engine) runClient(ctx context.Context, cfg Config, base []byte, done chan struct{}) {
	defer close(done)
	addr := net.JoinHostPort(cfg.Peer, fmt.Sprint(cfg.Port))
	if _, _, err := net.SplitHostPort(cfg.Peer); err == nil { // address with its own port
		addr = cfg.Peer
	}
	e.logf("Client started. Connecting to %s", addr)
	lastErr := ""
	for ctx.Err() == nil {
		e.setStatus("Connecting to " + addr + "…")
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			if s := err.Error(); s != lastErr && ctx.Err() == nil {
				e.logf("Cannot connect: %v (retrying)", err)
				lastErr = s
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		lastErr = ""
		if tc, ok := conn.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		sc, err := handshake(conn, base, false)
		if err != nil {
			conn.Close()
			continue
		}
		sess := newSession(sc)
		go func() { <-ctx.Done(); sess.close() }()
		cs := &clientState{cfg: cfg, sess: sess, keys: map[int]bool{}, btns: map[int]bool{}, clip: &clipSync{}}
		bw, bh := 0, 0
		{
			x0, y0, x1, y1 := plat.Bounds()
			bw, bh = x1-x0, y1-y0
		}
		sess.send(Msg{T: "hello", S: cfg.Name, F: selfFP(), W: bw, H: bh, O: osOf(cfg), Q: os.Getenv("KMSHARE_LISTEN")})
		cs.addr = addr
		curClient.Store(cs)
		go cs.clip.run(sess.done, sess.send)
		go statLoop(sess.done, func() string { return cfg.Name }, sess.send)
		e.logf("Reached the host at %s", addr)
		e.setStatus("Reached the host. Waiting for approval…")
		for {
			m, err := sc.read()
			if err != nil {
				if errors.Is(err, errAuth) {
					e.logf("%v", err)
				}
				break
			}
			cs.handle(m)
		}
		cs.deactivate()
		curClient.Store(nil)
		monDrop(cs.hostLabel())
		remoteLayout.Store("")
		clientRoute.Store("")
		e.mu.Lock()
		e.peers = nil
		e.mu.Unlock()
		sess.close()
		if ctx.Err() == nil {
			e.logf("Disconnected, reconnecting…")
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

// routeFile delivers a file message from `from` to its target: this computer or another client.
func (h *hostState) routeFile(from string, m Msg) {
	if m.Q == "" || m.Q == h.cfg.Name || m.Q == hostName {
		m.R = from
		fileMsg(m)
		return
	}
	h.mu.Lock()
	pe := h.peers[m.Q]
	h.mu.Unlock()
	if pe != nil {
		m.R = from
		pe.sess.sendBlock(m)
	}
}

var curClient atomic.Pointer[clientState]

// sendFileTo sends a file to another computer (host: directly or via itself; client: through the host).
func sendFileTo(to, name string, size int64, r io.Reader) error {
	if h := curHost.Load(); h != nil {
		h.mu.Lock()
		pe := h.peers[to]
		h.mu.Unlock()
		if pe == nil {
			return errors.New(to + " is not connected")
		}
		return sendFile(h.cfg.Name, to, name, size, r, false, pe.sess.sendBlock)
	}
	if cs := curClient.Load(); cs != nil && cs.paired.Load() {
		return sendFile(cs.cfg.Name, to, name, size, r, false, cs.sess.sendBlock)
	}
	return errors.New("not connected")
}

// pair confirms the host's fingerprint (first time: the user must approve it).
func (c *clientState) pair(m Msg) {
	defer func() {
		if c.paired.Load() {
			ip := c.addr
			if h, _, err := net.SplitHostPort(ip); err == nil {
				ip = h
			}
			go rememberPeers([]Peer{{Addr: ip, Name: m.S, FP: m.F, OS: m.O}})
		}
	}()
	if m.F != "" && (pinGet(c.addr) == m.F || trustedFP(m.S) == m.F) { // approved before (also as a client of this computer)
		if trustedFP(m.S) != m.F {
			trustSet(m.S, m.F)
		}
		c.markPaired(m.S)
		return
	}
	if isBlocked(m.F) {
		blockedLog(m.S)
		go eng.Stop()
		return
	}
	if m.F == "" {
		eng.logf("Host is an old version of the app - update it")
		c.sess.close()
		return
	}
	if pairAsk("client", m.S, m.F, pinGet(c.addr) != "") {
		pinSet(c.addr, m.F)
		trustSet(m.S, m.F) // no second approval when the keyboard and mouse move to that computer
		eng.logf("Paired with %s", m.S)
		c.markPaired(m.S)
		return
	}
	eng.logf("You refused the host. Sharing stopped.")
	go eng.Stop()
}

// ---------------------------------------------------------------- file drag across screens

type dragState struct {
	from  string   // device the files are on (hostName = this computer)
	paths []string // host only; a client keeps its own paths
}

// cancelLocalDrag aborts the drag on this computer. Esc comes before the button release,
// otherwise the release would drop the file wherever the cursor stopped.
func cancelLocalDrag(release bool) {
	esc := byName["Esc"]
	plat.Key(esc, true)
	plat.Key(esc, false)
	time.Sleep(40 * time.Millisecond)
	if release {
		plat.Button(0, false)
	}
}

// detectDrag runs when the cursor leaves the host with the left button held.
func (h *hostState) detectDrag() {
	paths := plat.DragFiles()
	if len(paths) == 0 {
		return
	}
	h.mu.Lock()
	held := h.leftDown
	if held {
		h.drag = &dragState{from: hostName, paths: paths}
	}
	h.mu.Unlock()
	if held {
		eng.logf("Dragging %d file(s): let go on the other screen to send", len(paths))
		cancelLocalDrag(true)
	}
}

// finishDrag sends the dragged files to the screen under the cursor. h.mu is held.
func (h *hostState) finishDrag(d *dragState) {
	target := h.active
	if target == d.from {
		eng.logf("File drag cancelled: dropped back on the same computer")
		return
	}
	if d.from == hostName {
		pe := h.peers[target]
		if pe != nil {
			go sendPaths(h.cfg.Name, target, d.paths, pe.sess.sendBlock)
		}
		return
	}
	src := h.peers[d.from]
	if src == nil {
		eng.logf("File drag failed: %s disconnected", d.from)
		return
	}
	to := target
	if to == hostName {
		to = h.cfg.Name
	}
	go src.sess.send(Msg{T: "dgsend", Q: to})
}

func (c *clientState) hostLabel() string {
	if c.hostName != "" {
		return c.hostName
	}
	return "Host"
}

// markPaired: from now on this client acts on input, and the host may send the cursor here.
func (c *clientState) markPaired(host string) {
	c.paired.Store(true)
	c.sess.send(Msg{T: "ready"})
	c.sess.send(sharedMsg())
	for _, t := range trustMsgs(host) {
		c.sess.send(t)
	}
	eng.setStatus("Connected to " + host + " (" + c.addr + ")")
	eng.logf("Connected to %s", host)
}

// noteLost tells the host when input arrives while this computer is not active, so the cursor can never stay stuck.
func (c *clientState) noteLost() {
	if time.Since(c.lastDeact) > 500*time.Millisecond && time.Since(c.lastLost) > time.Second {
		c.lastLost = time.Now()
		c.sess.send(Msg{T: "lost"})
	}
}

var remoteLayout atomic.Value // client: the layout last received from the host (JSON)

func init() { remoteLayout.Store("") }

// pushLayout shares the screen arrangement with every client, so it can be seen and adjusted anywhere.
func (h *hostState) pushLayout() {
	h.mu.Lock()
	on := []string{}
	for n, p := range h.peers {
		if p.ready {
			on = append(on, n)
		}
	}
	b, err := json.Marshal(map[string]any{"layout": h.layout, "screens": scrSnapshot(), "peers": on, "host": h.cfg.Name})
	h.mu.Unlock()
	if err == nil {
		h.broadcast(Msg{T: "layout", S: string(b)}, "")
	}
}

// watchdog brings the cursor home as soon as the computer it is on stops answering,
// instead of leaving the mouse stuck until the connection times out.
func (h *hostState) watchdog(done <-chan struct{}) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		h.mu.Lock()
		if pe := h.activePeer(); pe != nil && time.Since(time.Unix(0, pe.lastSeen.Load())) > 2*time.Second {
			name := pe.name
			h.goLocalCenter()
			h.mu.Unlock()
			eng.logf("%s stopped answering: cursor brought back here", name)
			continue
		}
		h.mu.Unlock()
	}
}
