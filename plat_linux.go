package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Linux: keyboard and mouse through the kernel's evdev (read /dev/input/event*, grab them while
// another computer is controlled) and uinput (virtual keyboard + absolute pointer for injection).
// This works the same on X11 and Wayland. It needs read access to /dev/input and write access
// to /dev/uinput: the installer adds a udev rule and puts the user in the "input" group.

const (
	evSyn, evKey, evRel, evAbs = 0, 1, 2, 3
	relX, relY, relHWheel      = 0, 1, 6
	relWheel                   = 8
	absX, absY                 = 0, 1
	btnLeft, btnTouch          = 0x110, 0x14a
	eviocgrab                  = 0x40044590
	uiSetEvbit, uiSetKeybit    = 0x40045564, 0x40045565
	uiSetRelbit, uiSetAbsbit   = 0x40045566, 0x40045567
	uiDevSetup, uiAbsSetup     = 0x405c5503, 0x401c5504
	uiDevCreate, uiDevDestroy  = 0x5501, 0x5502
	virtName                   = "FAI DeskLink virtual"
)

var linuxKeys = map[string]int{
	"A": 30, "B": 48, "C": 46, "D": 32, "E": 18, "F": 33, "G": 34, "H": 35, "I": 23, "J": 36, "K": 37, "L": 38, "M": 50,
	"N": 49, "O": 24, "P": 25, "Q": 16, "R": 19, "S": 31, "T": 20, "U": 22, "V": 47, "W": 17, "X": 45, "Y": 21, "Z": 44,
	"1": 2, "2": 3, "3": 4, "4": 5, "5": 6, "6": 7, "7": 8, "8": 9, "9": 10, "0": 11,
	"F01": 59, "F02": 60, "F03": 61, "F04": 62, "F05": 63, "F06": 64, "F07": 65, "F08": 66, "F09": 67, "F10": 68, "F11": 87, "F12": 88,
	"Num0": 82, "Num1": 79, "Num2": 80, "Num3": 81, "Num4": 75, "Num5": 76, "Num6": 77, "Num7": 71, "Num8": 72, "Num9": 73,
	"Enter": 28, "NumEnter": 96, "Esc": 1, "Backspace": 14, "Tab": 15, "Space": 57, "Caps": 58,
	"Minus": 12, "Equal": 13, "LBracket": 26, "RBracket": 27, "Backslash": 43, "Semicolon": 39, "Quote": 40,
	"Comma": 51, "Period": 52, "Slash": 53, "Grave": 41,
	"Left": 105, "Up": 103, "Right": 106, "Down": 108, "Insert": 110, "Delete": 111, "Home": 102, "End": 107,
	"PageUp": 104, "PageDown": 109, "LShift": 42, "RShift": 54, "LCtrl": 29, "RCtrl": 97, "LAlt": 56, "RAlt": 100,
	"LMeta": 125, "RMeta": 126, "Menu": 127, "NumMul": 55, "NumAdd": 78, "NumSub": 74, "NumDot": 83, "NumDiv": 98,
	"NumLock": 69, "PrintScr": 99, "ScrollLock": 70, "Pause": 119,
}

var toLinux = map[int]int{}   // neutral code -> evdev
var fromLinux = map[int]int{} // evdev -> neutral code

func init() {
	for i, k := range keyTable {
		if c, ok := linuxKeys[k.name]; ok {
			toLinux[i] = c
			fromLinux[c] = i
		}
	}
}

type inputEvent struct {
	Sec, Usec int64
	Type      uint16
	Code      uint16
	Value     int32
}

type evdev struct {
	f       *os.File
	path    string
	touch   bool // absolute touchpad: motion is turned into relative movement
	lastX   int32
	lastY   int32
	hasLast bool
	scale   float64
}

type linPlat struct {
	mu                     sync.Mutex
	devs                   map[string]*evdev
	kbd, ptr               *os.File
	x, y                   int
	minx, miny, maxx, maxy int
	remote                 bool
	pressed                map[int]bool // evdev keys held on the local keyboard
	wheelAcc               [2]int
	x11                    *x11
	started                bool
}

func newPlatform() Platform {
	p := &linPlat{devs: map[string]*evdev{}, pressed: map[int]bool{}}
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("XDG_SESSION_TYPE") != "wayland" {
		p.x11 = openX11()
	}
	p.minx, p.miny, p.maxx, p.maxy = screenBounds(p.x11)
	p.x, p.y = (p.minx+p.maxx)/2, (p.miny+p.maxy)/2
	return p
}

// ---------------------------------------------------------------- optional X11 (pointer position)

type x11 struct {
	d, root    uintptr
	query      func(d, w uintptr, rr, cr *uintptr, rx, ry, wx, wy *int32, mask *uint32) int32
	warp       func(d, src, dst uintptr, sx, sy int32, sw, sh uint32, dx, dy int32) int32
	flush      func(d uintptr) int32
	w, h       int
	mu         sync.Mutex
}

func openX11() *x11 {
	if os.Getenv("DISPLAY") == "" {
		return nil
	}
	lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	var initThreads func() int32
	var open func(name uintptr) uintptr
	var root func(d uintptr) uintptr
	var dw, dh func(d uintptr, s int32) int32
	x := &x11{}
	purego.RegisterLibFunc(&initThreads, lib, "XInitThreads")
	purego.RegisterLibFunc(&open, lib, "XOpenDisplay")
	purego.RegisterLibFunc(&root, lib, "XDefaultRootWindow")
	purego.RegisterLibFunc(&dw, lib, "XDisplayWidth")
	purego.RegisterLibFunc(&dh, lib, "XDisplayHeight")
	purego.RegisterLibFunc(&x.query, lib, "XQueryPointer")
	purego.RegisterLibFunc(&x.warp, lib, "XWarpPointer")
	purego.RegisterLibFunc(&x.flush, lib, "XFlush")
	initThreads()
	x.d = open(0)
	if x.d == 0 {
		return nil
	}
	x.root = root(x.d)
	x.w, x.h = int(dw(x.d, 0)), int(dh(x.d, 0))
	return x
}

func (x *x11) pos() (int, int, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	var rr, cr uintptr
	var rx, ry, wx, wy int32
	var mask uint32
	if x.query(x.d, x.root, &rr, &cr, &rx, &ry, &wx, &wy, &mask) == 0 {
		return 0, 0, false
	}
	return int(rx), int(ry), true
}

func (x *x11) set(px, py int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.warp(x.d, 0, x.root, 0, 0, 0, 0, int32(px), int32(py))
	x.flush(x.d)
}

var xrandrRe = regexp.MustCompile(`current (\d+) x (\d+)`)

// screenBounds: the whole desktop (all monitors) in pixels.
func screenBounds(x *x11) (int, int, int, int) {
	if s := os.Getenv("FAI_SCREEN"); s != "" { // manual override, e.g. 3840x1080
		var w, h int
		if _, err := fmt.Sscanf(s, "%dx%d", &w, &h); err == nil && w > 0 && h > 0 {
			return 0, 0, w, h
		}
	}
	if x != nil && x.w > 0 && x.h > 0 {
		return 0, 0, x.w, x.h
	}
	if out, err := exec.Command("xrandr", "--current").Output(); err == nil {
		if m := xrandrRe.FindSubmatch(out); m != nil {
			w, _ := strconv.Atoi(string(m[1]))
			h, _ := strconv.Atoi(string(m[2]))
			if w > 0 && h > 0 {
				return 0, 0, w, h
			}
		}
	}
	// Wayland without XWayland: add up the connected monitors' preferred modes side by side.
	w, h := 0, 0
	matches, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	for _, st := range matches {
		if b, _ := os.ReadFile(st); strings.TrimSpace(string(b)) != "connected" {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(st), "modes"))
		var mw, mh int
		if _, err := fmt.Sscanf(strings.SplitN(string(b), "\n", 2)[0], "%dx%d", &mw, &mh); err == nil {
			w += mw
			if mh > h {
				h = mh
			}
		}
	}
	if w > 0 && h > 0 {
		return 0, 0, w, h
	}
	return 0, 0, 1920, 1080
}

// ---------------------------------------------------------------- device access

func ioctl(f *os.File, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, arg); e != 0 {
		return e
	}
	return nil
}

func evioBits(f *os.File, ev, n int) []byte {
	b := make([]byte, n)
	req := uintptr(0x80000000 | n<<16 | 'E'<<8 | (0x20 + ev))
	if ev == 0 {
		req = uintptr(0x80000000 | n<<16 | 'E'<<8 | 0x20)
	}
	if ioctl(f, req, uintptr(unsafe.Pointer(&b[0]))) != nil {
		return nil
	}
	return b
}

func bit(b []byte, i int) bool { return i/8 < len(b) && b[i/8]&(1<<(i%8)) != 0 }

func devName(f *os.File) string {
	b := make([]byte, 256)
	req := uintptr(0x80000000 | 256<<16 | 'E'<<8 | 0x06) // EVIOCGNAME
	if ioctl(f, req, uintptr(unsafe.Pointer(&b[0]))) != nil {
		return ""
	}
	return string(bytes.TrimRight(b, "\x00"))
}

type absInfo struct{ Value, Min, Max, Fuzz, Flat, Res int32 }

func absRange(f *os.File, code int) absInfo {
	var a absInfo
	req := uintptr(0x80000000 | 24<<16 | 'E'<<8 | (0x40 + code)) // EVIOCGABS
	ioctl(f, req, uintptr(unsafe.Pointer(&a)))
	return a
}

// openInputs opens every keyboard, mouse and touchpad (not our own virtual devices).
func (p *linPlat) openInputs() (int, error) {
	paths, _ := filepath.Glob("/dev/input/event*")
	sort.Strings(paths)
	var lastErr error
	n := 0
	for _, path := range paths {
		p.mu.Lock()
		_, have := p.devs[path]
		p.mu.Unlock()
		if have {
			n++
			continue
		}
		f, err := os.OpenFile(path, os.O_RDONLY, 0)
		if err != nil {
			lastErr = err
			continue
		}
		if strings.HasPrefix(devName(f), virtName) {
			f.Close()
			continue
		}
		keys, rels, abs := evioBits(f, evKey, 96), evioBits(f, evRel, 2), evioBits(f, evAbs, 8)
		isKbd := bit(keys, 30) && bit(keys, 44) // has A and Z
		isMouse := bit(rels, relX) && bit(rels, relY)
		isPad := bit(abs, absX) && bit(abs, absY) && bit(keys, btnTouch)
		if !isKbd && !isMouse && !isPad {
			f.Close()
			continue
		}
		d := &evdev{f: f, path: path, touch: isPad && !isMouse}
		if d.touch {
			r := absRange(f, absX)
			d.scale = 1
			if span := float64(r.Max - r.Min); span > 0 {
				d.scale = 1.4 * float64(p.maxx-p.minx) / span
			}
		}
		p.mu.Lock()
		p.devs[path] = d
		if p.remote {
			ioctl(f, eviocgrab, 1)
		}
		p.mu.Unlock()
		go p.read(d)
		n++
	}
	if n == 0 {
		if lastErr != nil && errors.Is(lastErr, os.ErrPermission) {
			return 0, errPerm
		}
		return 0, errors.New("no keyboard or mouse found in /dev/input")
	}
	return n, nil
}

var errPerm = errors.New("FAI DeskLink needs permission to use the keyboard and mouse. Open the Setup page and press Allow next to “Keyboard & mouse”")

func (p *linPlat) CheckPermission() error {
	paths, _ := filepath.Glob("/dev/input/event*")
	readable := false
	for _, path := range paths {
		if f, err := os.OpenFile(path, os.O_RDONLY, 0); err == nil {
			f.Close()
			readable = true
			break
		}
	}
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY, 0)
	if err == nil {
		f.Close()
	}
	if !readable || err != nil {
		return errPerm
	}
	return nil
}

func (p *linPlat) Bounds() (int, int, int, int) { return p.minx, p.miny, p.maxx, p.maxy }

// ---------------------------------------------------------------- capture (host)

func (p *linPlat) StartCapture() error {
	if err := p.ensureUinput(); err != nil {
		return err
	}
	if _, err := p.openInputs(); err != nil {
		return err
	}
	p.mu.Lock()
	first := !p.started
	p.started = true
	p.mu.Unlock()
	if first {
		go func() { // pick up keyboards and mice plugged in later
			for {
				time.Sleep(3 * time.Second)
				p.openInputs()
			}
		}()
	}
	return nil
}

func (p *linPlat) read(d *evdev) {
	defer func() {
		p.mu.Lock()
		delete(p.devs, d.path)
		p.mu.Unlock()
		d.f.Close()
	}()
	buf := make([]byte, 24*64)
	var dx, dy, wx, wy int
	var touching bool
	for {
		n, err := d.f.Read(buf)
		if err != nil {
			return
		}
		for off := 0; off+24 <= n; off += 24 {
			typ := binary.LittleEndian.Uint16(buf[off+16:])
			code := binary.LittleEndian.Uint16(buf[off+18:])
			val := int32(binary.LittleEndian.Uint32(buf[off+20:]))
			switch typ {
			case evRel:
				switch code {
				case relX:
					dx += int(val)
				case relY:
					dy += int(val)
				case relWheel:
					wy += int(val) * 120
				case relHWheel:
					wx += int(val) * 120
				}
			case evAbs:
				if !d.touch || (code != absX && code != absY) {
					continue
				}
				if touching && d.hasLast {
					if code == absX {
						dx += int(float64(val-d.lastX) * d.scale)
					} else {
						dy += int(float64(val-d.lastY) * d.scale)
					}
				}
				if code == absX {
					d.lastX = val
				} else {
					d.lastY = val
				}
			case evKey:
				if code == btnTouch {
					touching = val != 0
					d.hasLast = false
					continue
				}
				if code >= btnLeft && code <= btnLeft+4 {
					b := []int{0, 1, 2, 3, 4}[code-btnLeft]
					capButton(b, val != 0)
					continue
				}
				if val == 2 { // auto-repeat: the receiving computer repeats by itself
					continue
				}
				p.mu.Lock()
				p.pressed[int(code)] = val != 0
				p.mu.Unlock()
				c, ok := fromLinux[int(code)]
				if !ok {
					c = -1
				}
				capKey(c, val != 0)
			case evSyn:
				if d.touch && touching {
					d.hasLast = true
				}
				if dx != 0 || dy != 0 {
					p.motion(dx, dy)
					dx, dy = 0, 0
				}
				if wx != 0 || wy != 0 {
					capWheel(wx, wy)
					wx, wy = 0, 0
				}
			}
		}
	}
}

func (p *linPlat) motion(dx, dy int) {
	p.mu.Lock()
	if p.remote {
		x, y := p.x, p.y
		p.mu.Unlock()
		capMove(x, y, dx, dy)
		return
	}
	if p.x11 != nil {
		if x, y, ok := p.x11.pos(); ok {
			p.x, p.y = x, y
		}
	} else { // Wayland: follow the movement ourselves (clamped like the real pointer)
		p.x = clampI(p.x+dx, p.minx, p.maxx-1)
		p.y = clampI(p.y+dy, p.miny, p.maxy-1)
	}
	x, y := p.x, p.y
	// on X11 the pointer stops at the edge: push it "past" so the edge is detected
	if p.x11 != nil {
		if x <= p.minx && dx < 0 || x >= p.maxx-1 && dx > 0 {
			x += dx
		}
		if y <= p.miny && dy < 0 || y >= p.maxy-1 && dy > 0 {
			y += dy
		}
	}
	p.mu.Unlock()
	capMove(x, y, dx, dy)
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (p *linPlat) SetRemote(on bool) {
	p.mu.Lock()
	if p.remote == on {
		p.mu.Unlock()
		return
	}
	p.remote = on
	var held []int
	for k, d := range p.pressed {
		if d {
			held = append(held, k)
		}
	}
	for _, d := range p.devs {
		if on {
			ioctl(d.f, eviocgrab, 1)
		} else {
			ioctl(d.f, eviocgrab, 0)
		}
	}
	p.mu.Unlock()
	if on { // the desktop saw these go down; let it see them go up before we take the keyboard
		for _, k := range held {
			p.emit(p.kbd, evKey, k, 0)
		}
		p.syn(p.kbd)
	}
}

func (p *linPlat) SetCursor(x, y int) {
	p.mu.Lock()
	p.x, p.y = x, y
	p.mu.Unlock()
	if p.x11 != nil {
		p.x11.set(x, y)
		return
	}
	p.absMove(x, y)
}

// ---------------------------------------------------------------- injection (client)

func (p *linPlat) ensureUinput() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.kbd != nil && p.ptr != nil {
		return nil
	}
	mk := func(name string, setup func(f *os.File)) (*os.File, error) {
		f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) {
				return nil, errPerm
			}
			return nil, err
		}
		setup(f)
		var us [92]byte
		binary.LittleEndian.PutUint16(us[0:], 0x06) // BUS_VIRTUAL
		binary.LittleEndian.PutUint16(us[2:], 0xFA1)
		binary.LittleEndian.PutUint16(us[4:], 0x1)
		copy(us[8:87], name)
		if err := ioctl(f, uiDevSetup, uintptr(unsafe.Pointer(&us[0]))); err != nil {
			f.Close()
			return nil, err
		}
		if err := ioctl(f, uiDevCreate, 0); err != nil {
			f.Close()
			return nil, err
		}
		return f, nil
	}
	kbd, err := mk(virtName+" keyboard", func(f *os.File) {
		ioctl(f, uiSetEvbit, evKey)
		for _, c := range linuxKeys {
			ioctl(f, uiSetKeybit, uintptr(c))
		}
	})
	if err != nil {
		return err
	}
	ptr, err := mk(virtName+" pointer", func(f *os.File) {
		ioctl(f, uiSetEvbit, evKey)
		for b := btnLeft; b <= btnLeft+4; b++ {
			ioctl(f, uiSetKeybit, uintptr(b))
		}
		ioctl(f, uiSetEvbit, evRel)
		ioctl(f, uiSetRelbit, relWheel)
		ioctl(f, uiSetRelbit, relHWheel)
		ioctl(f, uiSetEvbit, evAbs)
		for _, c := range []int{absX, absY} {
			ioctl(f, uiSetAbsbit, uintptr(c))
			var as [28]byte
			binary.LittleEndian.PutUint16(as[0:], uint16(c))
			hi := p.maxx - p.minx - 1
			if c == absY {
				hi = p.maxy - p.miny - 1
			}
			binary.LittleEndian.PutUint32(as[12:], uint32(hi)) // absinfo.maximum
			ioctl(f, uiAbsSetup, uintptr(unsafe.Pointer(&as[0])))
		}
	})
	if err != nil {
		ioctl(kbd, uiDevDestroy, 0)
		kbd.Close()
		return err
	}
	p.kbd, p.ptr = kbd, ptr
	time.Sleep(200 * time.Millisecond) // let the desktop notice the new devices
	return nil
}

func (p *linPlat) emit(f *os.File, typ, code, val int) {
	if f == nil {
		return
	}
	var b [24]byte
	binary.LittleEndian.PutUint16(b[16:], uint16(typ))
	binary.LittleEndian.PutUint16(b[18:], uint16(code))
	binary.LittleEndian.PutUint32(b[20:], uint32(int32(val)))
	f.Write(b[:])
}

func (p *linPlat) syn(f *os.File) { p.emit(f, evSyn, 0, 0) }

func (p *linPlat) absMove(x, y int) {
	if p.ensureUinput() != nil {
		return
	}
	p.emit(p.ptr, evAbs, absX, x-p.minx)
	p.emit(p.ptr, evAbs, absY, y-p.miny)
	p.syn(p.ptr)
}

func (p *linPlat) Move(x, y, dx, dy int) {
	p.mu.Lock()
	p.x, p.y = x, y
	p.mu.Unlock()
	p.absMove(x, y)
}

func (p *linPlat) CursorPos() (int, int) {
	if p.x11 != nil {
		if x, y, ok := p.x11.pos(); ok {
			return x, y
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.x, p.y
}

func (p *linPlat) Button(b int, down bool) {
	if b < 0 || b > 4 || p.ensureUinput() != nil {
		return
	}
	v := 0
	if down {
		v = 1
	}
	p.emit(p.ptr, evKey, btnLeft+b, v)
	p.syn(p.ptr)
}

func (p *linPlat) Wheel(dx, dy int) {
	if p.ensureUinput() != nil {
		return
	}
	p.mu.Lock()
	p.wheelAcc[0] += dx
	p.wheelAcc[1] += dy
	nx, ny := p.wheelAcc[0]/120, p.wheelAcc[1]/120
	p.wheelAcc[0] -= nx * 120
	p.wheelAcc[1] -= ny * 120
	p.mu.Unlock()
	if ny != 0 {
		p.emit(p.ptr, evRel, relWheel, ny)
	}
	if nx != 0 {
		p.emit(p.ptr, evRel, relHWheel, nx)
	}
	p.syn(p.ptr)
}

func (p *linPlat) Key(code int, down bool) {
	c, ok := toLinux[code]
	if !ok || p.ensureUinput() != nil {
		return
	}
	v := 0
	if down {
		v = 1
	}
	p.emit(p.kbd, evKey, c, v)
	p.syn(p.kbd)
}

func (p *linPlat) DragBegin()          {}
func (p *linPlat) DragFiles() []string { return nil }

// ---------------------------------------------------------------- clipboard

func clipCmds() (get, set []string) {
	have := func(n string) bool { _, err := exec.LookPath(n); return err == nil }
	// The clipboard is checked several times a second. On GNOME (and other compositors without the
	// wlr-data-control protocol) every wl-paste call opens a tiny window to get focus, which makes
	// the dock/taskbar flicker non-stop. XWayland shares the clipboard with Wayland apps, so the
	// X11 tools are used whenever an X display is there; wl-clipboard only without one.
	// With an X display but no xclip/xsel, the clipboard is not shared at all (Setup asks to
	// install xclip) rather than falling back to wl-paste and flickering.
	if os.Getenv("WAYLAND_DISPLAY") != "" && os.Getenv("DISPLAY") == "" {
		if have("wl-paste") && have("wl-copy") {
			return []string{"wl-paste", "--no-newline", "--type", "text"}, []string{"wl-copy", "--type", "text/plain"}
		}
		return nil, nil
	}
	if have("xclip") {
		return []string{"xclip", "-selection", "clipboard", "-o"}, []string{"xclip", "-selection", "clipboard", "-i"}
	}
	if have("xsel") {
		return []string{"xsel", "--clipboard", "--output"}, []string{"xsel", "--clipboard", "--input"}
	}
	return nil, nil
}

func (p *linPlat) ClipGet() string {
	get, _ := clipCmds()
	if get == nil {
		return ""
	}
	c := exec.Command(get[0], get[1:]...)
	out, err := runTimeout(c, 2*time.Second)
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(string(out), "\r\n", "\n")
}

func (p *linPlat) ClipSet(s string) {
	_, set := clipCmds()
	if set == nil {
		return
	}
	c := exec.Command(set[0], set[1:]...)
	c.Stdin = strings.NewReader(s)
	c.Start()
	go c.Wait()
}

func runTimeout(c *exec.Cmd, d time.Duration) ([]byte, error) {
	var out bytes.Buffer
	c.Stdout = &out
	if err := c.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		return out.Bytes(), err
	case <-time.After(d):
		c.Process.Kill()
		return nil, errors.New("timeout")
	}
}
