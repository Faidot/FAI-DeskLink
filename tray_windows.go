package main

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	pRegisterClass  = user32.NewProc("RegisterClassExW")
	pCreateWindowEx = user32.NewProc("CreateWindowExW")
	pDefWindowProc  = user32.NewProc("DefWindowProcW")
	pDispatchMsg    = user32.NewProc("DispatchMessageW")
	pTranslateMsg   = user32.NewProc("TranslateMessage")
	pCreatePopup    = user32.NewProc("CreatePopupMenu")
	pAppendMenu     = user32.NewProc("AppendMenuW")
	pTrackPopup     = user32.NewProc("TrackPopupMenu")
	pSetForeground  = user32.NewProc("SetForegroundWindow")
	pGetCursorPos   = user32.NewProc("GetCursorPos")
	pLoadImage      = user32.NewProc("LoadImageW")
	pPostMessage    = user32.NewProc("PostMessageW")
	pShellNotify    = syscall.NewLazyDLL("shell32.dll").NewProc("Shell_NotifyIconW")
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

type notifyIcon struct {
	Size             uint32
	Wnd              uintptr
	ID, Flags        uint32
	CallbackMsg      uint32
	Icon             uintptr
	Tip              [128]uint16
	State, StateMask uint32
	Info             [256]uint16
	Version          uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	Guid             [16]byte
	BalloonIcon      uintptr
}

const trayMsg = 0x8001

func utf16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// startTray puts a KMShare icon in the notification area (system tray) with Open / Quit.
func startTray() {
	go func() {
		runtime.LockOSThread()
		hinst, _, _ := pGetModuleHandle.Call(0)
		var hwnd uintptr
		nid := &notifyIcon{}
		openUI := func() {
			exe, err := os.Executable()
			if err != nil {
				return
			}
			exec.Command(exe).Start()
		}
		wp := syscall.NewCallback(func(h, msg, wparam, lparam uintptr) uintptr {
			if msg == trayMsg {
				switch lparam & 0xFFFF {
				case 0x202, 0x203: // left click / double click
					openUI()
				case 0x205: // right click
					menu, _, _ := pCreatePopup.Call()
					pAppendMenu.Call(menu, 0, 1, uintptr(unsafe.Pointer(utf16("Open FAI DeskLink"))))
					pAppendMenu.Call(menu, 0, 2, uintptr(unsafe.Pointer(utf16("Quit FAI DeskLink completely"))))
					var pt [2]int32
					pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt[0])))
					pSetForeground.Call(h)
					cmd, _, _ := pTrackPopup.Call(menu, 0x100|0x2, uintptr(pt[0]), uintptr(pt[1]), 0, h, 0)
					pPostMessage.Call(h, 0, 0, 0)
					switch cmd {
					case 1:
						openUI()
					case 2:
						eng.Stop()
						pShellNotify.Call(2, uintptr(unsafe.Pointer(nid)))
						time.Sleep(100 * time.Millisecond)
						os.Exit(0)
					}
				}
				return 0
			}
			r, _, _ := pDefWindowProc.Call(h, msg, wparam, lparam)
			return r
		})
		cn := utf16("KMShareTray")
		wc := wndClassEx{WndProc: wp, Instance: hinst, ClassName: cn}
		wc.Size = uint32(unsafe.Sizeof(wc))
		pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
		hwnd, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cn)), 0, 0, 0, 0, 0, 0, ^uintptr(2) /*HWND_MESSAGE*/, 0, hinst, 0)
		if hwnd == 0 {
			return
		}
		icon, _, _ := pLoadImage.Call(hinst, 1, 1, 16, 16, 0)
		nid.Size = uint32(unsafe.Sizeof(*nid))
		nid.Wnd, nid.ID, nid.Flags, nid.CallbackMsg, nid.Icon = hwnd, 1, 0x7, trayMsg, icon
		copy(nid.Tip[:], syscall.StringToUTF16("FAI DeskLink"))
		pShellNotify.Call(0, uintptr(unsafe.Pointer(nid)))
		go func() { // latency in the tray tooltip
			last := "\x00"
			for {
				time.Sleep(3 * time.Second)
				s := trayText()
				if s == last {
					continue
				}
				last = s
				tip := *nid
				for i := range tip.Tip {
					tip.Tip[i] = 0
				}
				txt := "FAI DeskLink"
				if s != "" {
					txt += " - " + s
				}
				copy(tip.Tip[:], syscall.StringToUTF16(txt))
				pShellNotify.Call(1, uintptr(unsafe.Pointer(&tip)))
			}
		}()
		var msg [48]byte
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			pTranslateMsg.Call(uintptr(unsafe.Pointer(&msg[0])))
			pDispatchMsg.Call(uintptr(unsafe.Pointer(&msg[0])))
		}
	}()
}
