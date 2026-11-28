package main

import (
	"errors"
	"github.com/ebitengine/purego/objc"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

type cgPoint struct{ X, Y float64 }
type cgRect struct{ X, Y, W, H float64 }

var (
	cgGetActiveDisplayList     func(max uint32, ids *uint32, n *uint32) int32
	cgDisplayBounds            func(id uint32) cgRect
	cgEventCreate              func(src uintptr) uintptr
	cgEventGetLocation         func(ev uintptr) cgPoint
	cfRelease                  func(ref uintptr)
	cgWarpMouseCursorPosition  func(p cgPoint) int32
	cgAssociateMouse           func(on bool) int32
	cgEventCreateMouseEvent    func(src uintptr, typ uint32, p cgPoint, btn uint32) uintptr
	cgEventSetIntegerValue     func(ev uintptr, field uint32, v int64)
	cgEventGetIntegerValue     func(ev uintptr, field uint32) int64
	cgEventGetFlags            func(ev uintptr) uint64
	cgEventSetFlags            func(ev uintptr, f uint64)
	cgEventPost                func(tap uint32, ev uintptr)
	cgEventCreateKeyboardEvent func(src uintptr, key uint16, down bool) uintptr
	cgEventCreateScroll2       func(src uintptr, units uint32, count uint32, w1, w2, w3 int32) uintptr
	cgEventTapCreate           func(tap, place, opts uint32, mask uint64, cb uintptr, info uintptr) uintptr
	cgEventTapEnable           func(tap uintptr, on bool)
	cfMachPortRunLoopSource    func(alloc uintptr, port uintptr, order int64) uintptr
	cfRunLoopGetCurrent        func() uintptr
	cfRunLoopAddSource         func(rl, src, mode uintptr)
	cfRunLoopRun               func()
	axIsProcessTrusted         func() bool
	cgRequestPost              func() bool
	cgRequestListen            func() bool
	cgPreflightListen          func() bool
	cgPreflightPost            func() bool
	axTrustedWithOptions       func(opts uintptr) bool
	cfDictionaryCreate         func(alloc uintptr, keys, vals *uintptr, n int64, kcb, vcb uintptr) uintptr
	commonModes                uintptr
)

const (
	flagShift = 0x20000
	flagCtrl  = 0x40000
	flagAlt   = 0x80000
	flagCmd   = 0x100000
	flagCaps  = 0x10000
)

// device-dependent modifier masks by macOS keycode
var modMask = map[int]uint64{56: 0x2, 60: 0x4, 59: 0x1, 62: 0x2000, 58: 0x20, 61: 0x40, 55: 0x8, 54: 0x10, 57: flagCaps}

type macPlat struct {
	capMu   sync.Mutex
	capOn   bool
	tap     uintptr
	tapCB   uintptr
	pressed map[int]bool
	btns    uint32 // bitmask of buttons held (client side)
	lastDn  [5]time.Time
	clicks  [5]int
	scrollX int
	scrollY int
	remMu   sync.Mutex
	remote  bool
	hidden  bool
	park    cgPoint
}

func newPlatform() Platform {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m := &macPlat{pressed: map[int]bool{}}
	cg, err1 := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	cf, err2 := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	as, err3 := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err1 != nil || err2 != nil || err3 != nil {
		panic("cannot load macOS frameworks")
	}
	reg := func(fn any, lib uintptr, name string) { purego.RegisterLibFunc(fn, lib, name) }
	reg(&cgGetActiveDisplayList, cg, "CGGetActiveDisplayList")
	reg(&cgDisplayBounds, cg, "CGDisplayBounds")
	reg(&cgEventCreate, cg, "CGEventCreate")
	reg(&cgEventGetLocation, cg, "CGEventGetLocation")
	reg(&cfRelease, cf, "CFRelease")
	reg(&cgWarpMouseCursorPosition, cg, "CGWarpMouseCursorPosition")
	reg(&cgAssociateMouse, cg, "CGAssociateMouseAndMouseCursorPosition")
	reg(&cgEventCreateMouseEvent, cg, "CGEventCreateMouseEvent")
	reg(&cgEventSetIntegerValue, cg, "CGEventSetIntegerValueField")
	reg(&cgEventGetIntegerValue, cg, "CGEventGetIntegerValueField")
	reg(&cgEventGetFlags, cg, "CGEventGetFlags")
	reg(&cgEventSetFlags, cg, "CGEventSetFlags")
	reg(&cgEventPost, cg, "CGEventPost")
	reg(&cgEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent")
	reg(&cgEventCreateScroll2, cg, "CGEventCreateScrollWheelEvent2")
	reg(&cgEventTapCreate, cg, "CGEventTapCreate")
	reg(&cgEventTapEnable, cg, "CGEventTapEnable")
	reg(&cfMachPortRunLoopSource, cf, "CFMachPortCreateRunLoopSource")
	reg(&cfRunLoopGetCurrent, cf, "CFRunLoopGetCurrent")
	reg(&cfRunLoopAddSource, cf, "CFRunLoopAddSource")
	reg(&cfRunLoopRun, cf, "CFRunLoopRun")
	reg(&axIsProcessTrusted, as, "AXIsProcessTrusted")
	func() {
		defer func() { recover() }()
		reg(&cgRequestPost, cg, "CGRequestPostEventAccess")
		reg(&cgRequestListen, cg, "CGRequestListenEventAccess")
		reg(&cgPreflightListen, cg, "CGPreflightListenEventAccess")
		reg(&cgPreflightPost, cg, "CGPreflightPostEventAccess")
	}()
	func() {
		defer func() { recover() }()
		reg(&axTrustedWithOptions, as, "AXIsProcessTrustedWithOptions")
		reg(&cfDictionaryCreate, cf, "CFDictionaryCreate")
	}()
	func() {
		defer func() { recover() }()
		reg(&cgDisplayHideCursor, cg, "CGDisplayHideCursor")
		reg(&cgDisplayShowCursor, cg, "CGDisplayShowCursor")
		reg(&cfStringCreate, cf, "CFStringCreateWithCString")
		if t, err := purego.Dlsym(cf, "kCFBooleanTrue"); err == nil {
			cfBoolTrue = *(*uintptr)(unsafe.Pointer(t))
		}
		reg(&cgsDefaultConn, cg, "_CGSDefaultConnection")
		reg(&cgsSetConnProp, cg, "CGSSetConnectionProperty")
	}()
	sym, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
	if err == nil {
		commonModes = *(*uintptr)(unsafe.Pointer(sym))
	}
	m.tapCB = purego.NewCallback(m.onTap)
	return m
}

// axPrompt asks macOS to show its "KMShare would like to control this computer" dialog,
// which also adds KMShare to the Accessibility list.
func axPrompt() bool {
	if axTrustedWithOptions == nil || cfDictionaryCreate == nil {
		return axIsProcessTrusted()
	}
	sym := func(lib, name string) uintptr {
		h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return 0
		}
		p, err := purego.Dlsym(h, name)
		if err != nil {
			return 0
		}
		return p
	}
	as := "/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices"
	cf := "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	kp, kt := sym(as, "kAXTrustedCheckOptionPrompt"), sym(cf, "kCFBooleanTrue")
	kcb, vcb := sym(cf, "kCFTypeDictionaryKeyCallBacks"), sym(cf, "kCFTypeDictionaryValueCallBacks")
	if kp == 0 || kt == 0 {
		return axIsProcessTrusted()
	}
	key, val := *(*uintptr)(unsafe.Pointer(kp)), *(*uintptr)(unsafe.Pointer(kt))
	d := cfDictionaryCreate(0, &key, &val, 1, kcb, vcb)
	ok := axTrustedWithOptions(d)
	if d != 0 {
		cfRelease(d)
	}
	return ok
}

func (m *macPlat) CheckPermission() error {
	ax := axIsProcessTrusted()
	listen := cgPreflightListen == nil || cgPreflightListen()
	if ax && listen {
		return nil
	}
	// The preflight calls can be stale; the real test is whether an event tap can be created.
	if ax && cgEventTapCreate != nil {
		var mask uint64 = 1<<5 | 1<<10
		if t := cgEventTapCreate(0, 0, 0, mask, m.tapCB, 0); t != 0 {
			cgEventTapEnable(t, false)
			return nil
		}
	}
	var missing []string
	pane := "Privacy_Accessibility"
	if !ax {
		missing = append(missing, "Accessibility")
		axPrompt()
	}
	if !listen {
		missing = append(missing, "Input Monitoring")
		if cgRequestListen != nil {
			cgRequestListen()
		}
		if ax {
			pane = "Privacy_ListenEvent"
		}
	}
	exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?"+pane).Start()
	return errors.New("FAI DeskLink still needs permission for: " + strings.Join(missing, " and ") +
		". In System Settings → Privacy & Security, switch FAI DeskLink ON in that list (use + if it is missing, pick it from Applications). Then press Start. If it still fails, press Quit completely and open the app again.")
}

func (m *macPlat) Bounds() (minx, miny, maxx, maxy int) {
	var ids [16]uint32
	var n uint32
	cgGetActiveDisplayList(16, &ids[0], &n)
	first := true
	for i := uint32(0); i < n; i++ {
		r := cgDisplayBounds(ids[i])
		x0, y0, x1, y1 := int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H)
		if first || x0 < minx {
			minx = x0
		}
		if first || y0 < miny {
			miny = y0
		}
		if first || x1 > maxx {
			maxx = x1
		}
		if first || y1 > maxy {
			maxy = y1
		}
		first = false
	}
	if first {
		return 0, 0, 1440, 900
	}
	return
}

func (m *macPlat) SetCursor(x, y int) {
	cgAssociateMouse(true)
	cgWarpMouseCursorPosition(cgPoint{float64(x), float64(y)})
}

// SetRemote detaches the physical mouse from the Mac pointer while the pointer
// is on another computer. Swallowing mouse-moved events in the tap does NOT
// stop macOS from moving the pointer, so without this both screens' pointers move.
// Mouse deltas keep arriving in the tap and are forwarded to the other computer.
func (m *macPlat) SetRemote(on bool) {
	m.remMu.Lock()
	defer m.remMu.Unlock()
	if on == m.remote {
		return
	}
	m.remote = on
	if on {
		p := macCursor()
		m.park = p
		cgAssociateMouse(false)
		cgWarpMouseCursorPosition(p)
		if !m.hidden && cursorHide() {
			m.hidden = true
		}
	} else {
		cgAssociateMouse(true)
		if m.hidden {
			cursorShow()
			m.hidden = false
		}
	}
}

// keepParked re-applies the detach if macOS re-attached the mouse (it can
// after sleep, a display change or Mission Control) and puts the pointer back.
func (m *macPlat) keepParked(p cgPoint) {
	m.remMu.Lock()
	defer m.remMu.Unlock()
	if !m.remote {
		return
	}
	if math.Abs(p.X-m.park.X) > 1 || math.Abs(p.Y-m.park.Y) > 1 {
		cgAssociateMouse(false)
		cgWarpMouseCursorPosition(m.park)
	}
}

var (
	cgDisplayHideCursor func(id uint32) int32
	cgDisplayShowCursor func(id uint32) int32
	cgsDefaultConn      func() int32
	cgsSetConnProp      func(cid, target int32, key, val uintptr) int32
	cfStringCreate      func(alloc uintptr, s string, enc uint32) uintptr
	cursorBgOK          bool
)

// cursorHide hides the pointer even though this app is in the background
// (the same private "SetsCursorInBackground" switch other KVM apps use).
// If any of it is unavailable the pointer simply stays visible but still.
func cursorHide() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if cgDisplayHideCursor == nil {
		return false
	}
	if !cursorBgOK && cgsSetConnProp != nil && cfStringCreate != nil && cfBoolTrue != 0 {
		cid := cgsDefaultConn()
		key := cfStringCreate(0, "SetsCursorInBackground", 0x08000100)
		if key != 0 {
			cgsSetConnProp(cid, cid, key, cfBoolTrue)
			cursorBgOK = true
		}
	}
	return cgDisplayHideCursor(0) == 0
}

func cursorShow() {
	defer func() { recover() }()
	if cgDisplayShowCursor != nil {
		cgDisplayShowCursor(0)
	}
}

var cfBoolTrue uintptr

// ------------------------------------------------------------ capture

func (m *macPlat) StartCapture() error {
	m.capMu.Lock()
	defer m.capMu.Unlock()
	if m.capOn {
		return nil
	}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		var mask uint64
		for _, t := range []uint{1, 2, 3, 4, 5, 6, 7, 10, 11, 12, 22, 25, 26, 27} {
			mask |= 1 << t
		}
		tap := cgEventTapCreate(0, 0, 0, mask, m.tapCB, 0)
		if tap == 0 {
			ready <- errors.New("cannot capture input: enable FAI DeskLink in System Settings → Privacy & Security → Accessibility and Input Monitoring, then press Start again")
			return
		}
		m.tap = tap
		src := cfMachPortRunLoopSource(0, tap, 0)
		cfRunLoopAddSource(cfRunLoopGetCurrent(), src, commonModes)
		cgEventTapEnable(tap, true)
		ready <- nil
		cfRunLoopRun()
	}()
	if err := <-ready; err != nil {
		return err
	}
	m.capOn = true
	return nil
}

func (m *macPlat) onTap(proxy uintptr, typ uint32, ev uintptr, info uintptr) uintptr {
	if typ == 0xFFFFFFFE || typ == 0xFFFFFFFF { // disabled by timeout/user input
		cgEventTapEnable(m.tap, true)
		return ev
	}
	if cgEventGetIntegerValue(ev, 41) == int64(os.Getpid()) { // our own injected event (kCGEventSourceUnixProcessID)
		return ev
	}
	swallow := false
	switch typ {
	case 5, 6, 7, 27: // moved / dragged
		p := cgEventGetLocation(ev)
		m.keepParked(p)
		swallow = capMove(int(p.X), int(p.Y), int(cgEventGetIntegerValue(ev, 4)), int(cgEventGetIntegerValue(ev, 5)))
	case 1, 2, 3, 4, 25, 26:
		b := 0
		switch typ {
		case 3, 4:
			b = 1
		case 25, 26:
			b = int(cgEventGetIntegerValue(ev, 3))
		}
		swallow = capButton(b, typ == 1 || typ == 3 || typ == 25)
	case 22:
		swallow = capWheel(int(cgEventGetIntegerValue(ev, 97))*3, int(cgEventGetIntegerValue(ev, 96))*3)
	case 10, 11:
		code := -1
		if c, ok := byMac[int(cgEventGetIntegerValue(ev, 9))]; ok {
			code = c
		}
		swallow = capKey(code, typ == 10)
	case 12:
		kc := int(cgEventGetIntegerValue(ev, 9))
		code := -1
		if c, ok := byMac[kc]; ok {
			code = c
		}
		mask := modMask[kc]
		if kc == 57 { // caps lock toggles: send a full press
			swallow = capKey(code, true)
			capKey(code, false)
		} else {
			swallow = capKey(code, mask != 0 && cgEventGetFlags(ev)&mask != 0)
		}
	}
	if swallow {
		return 0
	}
	return ev
}

// ------------------------------------------------------------ injection

func (m *macPlat) flags() uint64 {
	var f uint64
	has := func(names ...string) bool {
		for _, n := range names {
			if m.pressed[byName[n]] {
				return true
			}
		}
		return false
	}
	if has("LShift", "RShift") {
		f |= flagShift
	}
	if has("LCtrl", "RCtrl") {
		f |= flagCtrl
	}
	if has("LAlt", "RAlt") {
		f |= flagAlt
	}
	if has("LMeta", "RMeta") {
		f |= flagCmd
	}
	return f
}

func (m *macPlat) post(ev uintptr) {
	if ev == 0 {
		return
	}
	cgEventSetFlags(ev, m.flags())
	cgEventPost(0, ev)
	cfRelease(ev)
}

func (m *macPlat) Move(x, y, dx, dy int) {
	typ, btn := uint32(5), uint32(0)
	switch {
	case m.btns&1 != 0:
		typ = 6
	case m.btns&2 != 0:
		typ, btn = 7, 1
	case m.btns&^3 != 0:
		typ, btn = 27, 2
	}
	ev := cgEventCreateMouseEvent(0, typ, cgPoint{float64(x), float64(y)}, btn)
	if ev == 0 {
		return
	}
	cgEventSetIntegerValue(ev, 4, int64(dx))
	cgEventSetIntegerValue(ev, 5, int64(dy))
	m.post(ev)
}

func (m *macPlat) Button(b int, down bool) {
	if b < 0 || b > 4 {
		return
	}
	p := macCursor()
	var typ, btn uint32
	switch b {
	case 0:
		typ, btn = 2, 0
		if down {
			typ = 1
		}
	case 1:
		typ, btn = 4, 1
		if down {
			typ = 3
		}
	default:
		typ, btn = 26, uint32(b-0)
		if b == 2 {
			btn = 2
		}
		if down {
			typ = 25
		}
	}
	if down {
		m.btns |= 1 << uint(b)
		if time.Since(m.lastDn[b]) < 500*time.Millisecond {
			m.clicks[b]++
		} else {
			m.clicks[b] = 1
		}
		m.lastDn[b] = time.Now()
	} else {
		m.btns &^= 1 << uint(b)
	}
	ev := cgEventCreateMouseEvent(0, typ, p, btn)
	if ev == 0 {
		return
	}
	cgEventSetIntegerValue(ev, 1, int64(max(1, m.clicks[b])))
	if b > 1 {
		cgEventSetIntegerValue(ev, 3, int64(btn))
	}
	m.post(ev)
}

func (m *macPlat) CursorPos() (int, int) {
	p := macCursor()
	return int(p.X), int(p.Y)
}

func macCursor() cgPoint {
	ev := cgEventCreate(0)
	p := cgEventGetLocation(ev)
	cfRelease(ev)
	return p
}

func (m *macPlat) Wheel(dx, dy int) {
	// 120 units per notch -> 40 pixels
	m.scrollX += dx
	m.scrollY += dy
	px, py := m.scrollX/3, m.scrollY/3
	m.scrollX -= px * 3
	m.scrollY -= py * 3
	if px == 0 && py == 0 {
		return
	}
	m.post(cgEventCreateScroll2(0, 0, 2, int32(py), int32(px), 0))
}

func (m *macPlat) Key(code int, down bool) {
	if code < 0 || code >= len(keyTable) || keyTable[code].mac < 0 {
		return
	}
	m.pressed[code] = down
	m.post(cgEventCreateKeyboardEvent(0, uint16(keyTable[code].mac), down))
}

func (m *macPlat) ClipGet() string {
	cmd := exec.Command("pbpaste")
	cmd.Env = []string{"LC_ALL=en_US.UTF-8"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func (m *macPlat) ClipSet(s string) {
	cmd := exec.Command("pbcopy")
	cmd.Env = []string{"LC_ALL=en_US.UTF-8"}
	cmd.Stdin = strings.NewReader(s)
	cmd.Run()
}

// ------------------------------------------------------------ file drag

var (
	dragCC   atomic.Int64
	dragOnce sync.Once
)

// dragBoard is the system pasteboard that holds the data of the drag in progress.
func dragBoard() objc.ID {
	dragOnce.Do(func() {
		purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	})
	name := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "Apple CFPasteboard drag")
	return objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("pasteboardWithName:"), name)
}

func objcPool() (drain func()) {
	runtime.LockOSThread()
	p := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	return func() {
		p.Send(objc.RegisterName("drain"))
		runtime.UnlockOSThread()
	}
}

func (m *macPlat) DragBegin() {
	defer objcPool()()
	dragCC.Store(int64(dragBoard().Send(objc.RegisterName("changeCount"))))
}

// DragFiles returns local files on the drag pasteboard, only if a new drag started since DragBegin.
func (m *macPlat) DragFiles() []string {
	defer objcPool()()
	sel := objc.RegisterName
	pb := dragBoard()
	if int64(pb.Send(sel("changeCount"))) == dragCC.Load() {
		return nil
	}
	str := func(s string) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), s)
	}
	goStr := func(s objc.ID) string {
		p := s.Send(sel("UTF8String"))
		if p == 0 {
			return ""
		}
		var b []byte
		for i := uintptr(0); ; i++ {
			c := *(*byte)(unsafe.Add(unsafe.Pointer(uintptr(p)), i))
			if c == 0 {
				return string(b)
			}
			b = append(b, c)
		}
	}
	items := pb.Send(sel("pasteboardItems"))
	if items == 0 {
		return nil
	}
	var out []string
	n := int(items.Send(sel("count")))
	for i := 0; i < n; i++ {
		s := items.Send(sel("objectAtIndex:"), uint64(i)).Send(sel("stringForType:"), str("public.file-url"))
		if s == 0 {
			continue
		}
		u := objc.ID(objc.GetClass("NSURL")).Send(sel("URLWithString:"), s)
		if u == 0 {
			continue
		}
		if fp := u.Send(sel("filePathURL")); fp != 0 { // resolves file-reference URLs from Finder
			if p := fp.Send(sel("path")); p != 0 {
				out = append(out, goStr(p))
			}
		}
	}
	return out
}
