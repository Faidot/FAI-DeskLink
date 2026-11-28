package main

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pSetWindowsHookEx = user32.NewProc("SetWindowsHookExW")
	pCallNextHook     = user32.NewProc("CallNextHookEx")
	pGetMessage       = user32.NewProc("GetMessageW")
	pSetCursorPos     = user32.NewProc("SetCursorPos")
	pGetSysMetrics    = user32.NewProc("GetSystemMetrics")
	pSendInput        = user32.NewProc("SendInput")
	pMapVirtualKey    = user32.NewProc("MapVirtualKeyW")
	pSetDPIAware      = user32.NewProc("SetProcessDPIAware")
	pGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
)

type msllHook struct {
	X, Y      int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}
type kbdHook struct {
	VK, Scan, Flags, Time uint32
	Extra                 uintptr
}
type inputMouse struct {
	Typ    uint32
	_      uint32
	DX, DY int32
	Data   uint32
	Flags  uint32
	Time   uint32
	_      uint32
	Extra  uintptr
}
type inputKey struct {
	Typ   uint32
	_     uint32
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
	_     [8]byte
}

type winPlat struct {
	capMu          sync.Mutex
	capOn          bool
	remote         atomic.Bool
	cx, cy         atomic.Int32
	mouseCB, kbdCB uintptr
}

func newPlatform() Platform {
	pSetDPIAware.Call()
	w := &winPlat{}
	w.mouseCB = syscall.NewCallback(w.mouseProc)
	w.kbdCB = syscall.NewCallback(w.kbdProc)
	return w
}

func (w *winPlat) CheckPermission() error { return nil }

func (w *winPlat) Bounds() (int, int, int, int) {
	m := func(i uintptr) int { r, _, _ := pGetSysMetrics.Call(i); return int(int32(r)) }
	x, y, cx, cy := m(76), m(77), m(78), m(79)
	if cx == 0 || cy == 0 {
		return 0, 0, m(0), m(1)
	}
	return x, y, x + cx, y + cy
}

func (w *winPlat) SetCursor(x, y int) { pSetCursorPos.Call(uintptr(x), uintptr(y)) }

func (w *winPlat) SetRemote(on bool) {
	if on {
		x0, y0, x1, y1 := w.Bounds()
		w.cx.Store(int32((x0 + x1) / 2))
		w.cy.Store(int32((y0 + y1) / 2))
		w.SetCursor(int(w.cx.Load()), int(w.cy.Load()))
	}
	w.remote.Store(on)
}

func (w *winPlat) StartCapture() error {
	w.capMu.Lock()
	defer w.capMu.Unlock()
	if w.capOn {
		return nil
	}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		hmod, _, _ := pGetModuleHandle.Call(0)
		h1, _, _ := pSetWindowsHookEx.Call(14, w.mouseCB, hmod, 0) // WH_MOUSE_LL
		h2, _, _ := pSetWindowsHookEx.Call(13, w.kbdCB, hmod, 0)   // WH_KEYBOARD_LL
		if h1 == 0 || h2 == 0 {
			ready <- errors.New("cannot install input hooks")
			return
		}
		ready <- nil
		var msg [48]byte
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
		}
	}()
	if err := <-ready; err != nil {
		return err
	}
	w.capOn = true
	return nil
}

func (w *winPlat) next(n, wp, lp uintptr) uintptr {
	r, _, _ := pCallNextHook.Call(0, n, wp, lp)
	return r
}

func (w *winPlat) mouseProc(n, wp, lp uintptr) uintptr {
	if int32(n) < 0 {
		return w.next(n, wp, lp)
	}
	h := (*msllHook)(unsafe.Pointer(lp))
	if h.Flags&1 != 0 { // injected
		return w.next(n, wp, lp)
	}
	swallow := false
	hi := int(int16(h.MouseData >> 16))
	switch wp {
	case 0x200:
		dx, dy := 0, 0
		if w.remote.Load() {
			dx, dy = int(h.X-w.cx.Load()), int(h.Y-w.cy.Load())
			if dx == 0 && dy == 0 {
				return 1
			}
			swallow = capMove(int(h.X), int(h.Y), dx, dy)
			if swallow {
				pSetCursorPos.Call(uintptr(w.cx.Load()), uintptr(w.cy.Load()))
			}
		} else {
			swallow = capMove(int(h.X), int(h.Y), 0, 0)
		}
	case 0x201, 0x202:
		swallow = capButton(0, wp == 0x201)
	case 0x204, 0x205:
		swallow = capButton(1, wp == 0x204)
	case 0x207, 0x208:
		swallow = capButton(2, wp == 0x207)
	case 0x20B, 0x20C:
		swallow = capButton(2+hi, wp == 0x20B)
	case 0x20A:
		swallow = capWheel(0, hi)
	case 0x20E:
		swallow = capWheel(hi, 0)
	}
	if swallow {
		return 1
	}
	return w.next(n, wp, lp)
}

func (w *winPlat) kbdProc(n, wp, lp uintptr) uintptr {
	if int32(n) < 0 {
		return w.next(n, wp, lp)
	}
	h := (*kbdHook)(unsafe.Pointer(lp))
	if h.Flags&0x10 != 0 { // injected
		return w.next(n, wp, lp)
	}
	down := wp == 0x100 || wp == 0x104
	if capKey(keyFromVK(h.VK, h.Flags&1 != 0), down) {
		return 1
	}
	return w.next(n, wp, lp)
}

// ------------------------------------------------------------ injection

func (w *winPlat) mouseInput(flags uint32, data uint32) {
	in := inputMouse{Typ: 0, Flags: flags, Data: data}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func (w *winPlat) Move(x, y, dx, dy int) { w.SetCursor(x, y) }

func (w *winPlat) Button(b int, down bool) {
	type bf struct{ dn, up, data uint32 }
	t := []bf{{2, 4, 0}, {8, 0x10, 0}, {0x20, 0x40, 0}, {0x80, 0x100, 1}, {0x80, 0x100, 2}}
	if b < 0 || b >= len(t) {
		return
	}
	f := t[b].up
	if down {
		f = t[b].dn
	}
	w.mouseInput(f, t[b].data)
}

func (w *winPlat) Wheel(dx, dy int) {
	if dy != 0 {
		w.mouseInput(0x800, uint32(int32(dy)))
	}
	if dx != 0 {
		w.mouseInput(0x1000, uint32(int32(dx)))
	}
}

func (w *winPlat) Key(code int, down bool) {
	if code < 0 || code >= len(keyTable) || keyTable[code].vk == 0 {
		return
	}
	k := keyTable[code]
	scan, _, _ := pMapVirtualKey.Call(uintptr(k.vk), 0)
	in := inputKey{Typ: 1, VK: k.vk, Scan: uint16(scan)}
	if k.ext {
		in.Flags |= 1
	}
	if !down {
		in.Flags |= 2
	}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

var (
	pOpenClipboard  = user32.NewProc("OpenClipboard")
	pCloseClipboard = user32.NewProc("CloseClipboard")
	pEmptyClipboard = user32.NewProc("EmptyClipboard")
	pGetClipData    = user32.NewProc("GetClipboardData")
	pSetClipData    = user32.NewProc("SetClipboardData")
	pGlobalAlloc    = kernel32.NewProc("GlobalAlloc")
	pGlobalLock     = kernel32.NewProc("GlobalLock")
	pGlobalUnlock   = kernel32.NewProc("GlobalUnlock")
	pGlobalSize     = kernel32.NewProc("GlobalSize")
)

func openClip() bool {
	for i := 0; i < 10; i++ {
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (w *winPlat) ClipGet() string {
	if !openClip() {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipData.Call(13) // CF_UNICODETEXT
	if h == 0 {
		return ""
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	size, _, _ := pGlobalSize.Call(h)
	u := unsafe.Slice((*uint16)(unsafe.Pointer(p)), size/2)
	n := 0
	for n < len(u) && u[n] != 0 {
		n++
	}
	return strings.ReplaceAll(syscall.UTF16ToString(u[:n]), "\r\n", "\n")
}

func (w *winPlat) ClipSet(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	h, _, _ := pGlobalAlloc.Call(2, uintptr(len(u)*2)) // GMEM_MOVEABLE
	if h == 0 {
		return
	}
	p, _, _ := pGlobalLock.Call(h)
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
	pGlobalUnlock.Call(h)
	if !openClip() {
		return
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	pSetClipData.Call(13, h)
}

// ------------------------------------------------------------ file drag

var (
	pWindowFromPoint = user32.NewProc("WindowFromPoint")
	pGetForeground   = user32.NewProc("GetForegroundWindow")
	pGetClassName    = user32.NewProc("GetClassNameW")
	pGetCursorPos2   = user32.NewProc("GetCursorPos")
	dragPressClass   atomic.Value
)

func windowClass(h uintptr) string {
	var b [128]uint16
	n, _, _ := pGetClassName.Call(h, uintptr(unsafe.Pointer(&b[0])), 128)
	return syscall.UTF16ToString(b[:n])
}

func (w *winPlat) CursorPos() (int, int) {
	var pt [2]int32
	pGetCursorPos2.Call(uintptr(unsafe.Pointer(&pt[0])))
	return int(pt[0]), int(pt[1])
}

// DragBegin remembers what the button was pressed on: file lists, not title bars.
func (w *winPlat) DragBegin() {
	var pt [2]int32
	pGetCursorPos2.Call(uintptr(unsafe.Pointer(&pt[0])))
	h, _, _ := pWindowFromPoint.Call(uintptr(uint32(pt[0])) | uintptr(uint32(pt[1]))<<32)
	dragPressClass.Store(windowClass(h))
}

// DragFiles asks File Explorer for its selected items. Only File Explorer windows are supported.
func (w *winPlat) DragFiles() []string {
	c, _ := dragPressClass.Load().(string)
	if c != "DirectUIHWND" && c != "SysListView32" {
		return nil
	}
	fg, _, _ := pGetForeground.Call()
	if windowClass(fg) != "CabinetWClass" {
		return nil
	}
	script := fmt.Sprintf(`[Console]::OutputEncoding=[Text.Encoding]::UTF8;$s=New-Object -ComObject Shell.Application;$s.Windows()|?{$_.HWND -eq %d}|%%{$_.Document.SelectedItems()}|%%{$_.Path}`, int64(fg))
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var paths []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(l, string(rune(0xFEFF)))); l != "" {
			paths = append(paths, l)
		}
	}
	return paths
}
