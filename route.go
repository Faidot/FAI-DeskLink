package main

import (
	"encoding/json"
	"runtime"
	"sort"
	"sync/atomic"
	"time"
)

// ---------------------------------------------------------------- operating system

// osOf is the operating system a device reports to the other side ("darwin", "windows").
// Tests override it through Config.OS to simulate Mac and Windows in one process.
func osOf(c Config) string {
	if c.OS != "" {
		return c.OS
	}
	return runtime.GOOS
}

// swapKeys: Ctrl and Cmd/Win trade places when a Windows keyboard drives a Mac or a Mac
// keyboard drives Windows, so Ctrl+C on the PC is Cmd+C on the Mac (and the reverse).
// Same-OS pairs (Mac-Mac, PC-PC) keep keys as they are. "Swap" in Settings forces it on.
func (c *clientState) swapKeys() bool {
	cross := c.hostOS != "" && c.hostOS != osOf(c.cfg)
	sh := sharedNow()
	return c.cfg.Swap || sh.Swap || (cross && !c.cfg.NoAutoSwap && !sh.NoAutoSwap)
}

// ---------------------------------------------------------------- client pointer sync

// cursorReader is implemented by platforms that can read the real pointer position.
type cursorReader interface{ CursorPos() (int, int) }

// syncCursor adopts the real pointer position when it moved without us (the computer's own
// mouse or trackpad was used, or the system kept the pointer off a display gap). Without
// this the next movement from the host jumps the pointer back and edges seem stuck.
func (c *clientState) syncCursor() {
	cr, ok := plat.(cursorReader)
	if !ok || time.Since(c.lastPost) < 150*time.Millisecond {
		return
	}
	x, y := cr.CursorPos()
	if x < c.minx || x >= c.maxx || y < c.miny || y >= c.maxy {
		return
	}
	if abs(float64(x)-c.vx) > 2 || abs(float64(y)-c.vy) > 2 {
		c.vx, c.vy = float64(x), float64(y)
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// ---------------------------------------------------------------- who has the mouse / keyboard

// routeInfo tells every screen which computer has the mouse and which gets the keyboard.
type routeInfo struct {
	Mouse   string   `json:"mouse"`   // computer the pointer is on
	Kbd     string   `json:"kbd"`     // computer that receives typing
	Follow  bool     `json:"follow"`  // keyboard follows the mouse
	Devices []string `json:"devices"` // all linked computers, host first
}

var clientRoute atomic.Value // client: last routeInfo from the host (JSON string)

func init() { clientRoute.Store("") }

func (h *hostState) disp(n string) string {
	if n == hostName {
		if h.cfg.Name != "" {
			return h.cfg.Name
		}
		return "Host"
	}
	return n
}

// internal turns a display name into the host's internal one ("" stays "").
func (h *hostState) internal(n string) string {
	if n != "" && (n == h.cfg.Name || n == "Host" || n == hostName) {
		return hostName
	}
	return n
}

// keyTarget: where typing goes now. local=true means this host keeps it.
// callers hold h.mu
func (h *hostState) keyTarget() (pe *peer, local bool) {
	switch h.kbdTo {
	case "":
	case hostName:
		return nil, true
	default:
		if p := h.peers[h.kbdTo]; p != nil && p.ready {
			return p, false
		}
	}
	if p := h.activePeer(); p != nil {
		return p, false
	}
	return nil, true
}

// callers hold h.mu
func (h *hostState) routeLocked() routeInfo {
	kp, _ := h.keyTarget()
	kbd := hostName
	if kp != nil {
		kbd = kp.name
	}
	r := routeInfo{Mouse: h.disp(h.active), Kbd: h.disp(kbd), Follow: h.kbdTo == "", Devices: []string{h.disp(hostName)}}
	var names []string
	for n, p := range h.peers {
		if p.ready {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	r.Devices = append(r.Devices, names...)
	return r
}

// pushRouteLocked shares routeInfo with every client. callers hold h.mu (send never blocks).
func (h *hostState) pushRouteLocked() {
	b, _ := json.Marshal(h.routeLocked())
	for _, p := range h.peers {
		if p.ready {
			p.sess.send(Msg{T: "route", S: string(b)})
		}
	}
}

// setKeyboard sends typing to computer `to` ("" = follow the mouse). callers hold h.mu
func (h *hostState) setKeyboard(to string) {
	to = h.internal(to)
	if to != "" && to != hostName && (h.peers[to] == nil || !h.peers[to].ready) {
		return
	}
	oldPe, _ := h.keyTarget()
	h.kbdTo = to
	newPe, _ := h.keyTarget()
	if oldPe != newPe {
		if oldPe != nil { // let go of held keys there, and stop it typing unless the mouse is there
			for k, d := range h.pressed {
				if d {
					oldPe.sess.send(Msg{T: "key", C: k, D: false})
				}
			}
			oldPe.sess.send(Msg{T: "kbd"})
		}
		if newPe != nil {
			newPe.sess.send(Msg{T: "kbd", B: 1})
		}
	}
	if to == "" {
		eng.logf("Keyboard follows the mouse")
	} else {
		eng.logf("Keyboard now types on %s", h.disp(to))
	}
	h.pushRouteLocked()
}

// moveMouseTo puts the pointer on computer `to` (the centre of its screen). callers hold h.mu
func (h *hostState) moveMouseTo(to string) {
	to = h.internal(to)
	if to == h.active {
		return
	}
	if to == hostName {
		if old := h.activePeer(); old != nil {
			old.sess.send(Msg{T: "leave"})
		}
		h.goLocalCenter()
		eng.logf("Mouse moved to %s", h.disp(hostName))
		return
	}
	p := h.peers[to]
	if p == nil || !p.ready {
		return
	}
	if old := h.activePeer(); old != nil {
		old.sess.send(Msg{T: "leave"})
	}
	h.switchTo(to, "left", 0.5)
	eng.logf("Mouse moved to %s", to)
}

// route handles a change asked for in the app (on the host, or forwarded from a client).
func (h *hostState) route(what, to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch what {
	case "kbd":
		h.setKeyboard(to)
	case "follow":
		h.setKeyboard("")
	case "mouse":
		h.moveMouseTo(to)
	}
}

// routeState returns routeInfo for the app on this computer, or nil when not linked.
func routeState() any {
	if h := curHost.Load(); h != nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		r := h.routeLocked()
		if len(r.Devices) < 2 {
			return nil
		}
		return r
	}
	if cs := curClient.Load(); cs != nil && cs.paired.Load() {
		if s, _ := clientRoute.Load().(string); s != "" {
			return json.RawMessage(s)
		}
	}
	return nil
}
