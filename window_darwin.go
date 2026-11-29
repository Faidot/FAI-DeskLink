package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var trayStr atomic.Value

func init() { trayStr.Store("") }

// runWindow shows the UI in a native NSWindow containing a WKWebView.
func runWindow(url string) {
	for _, f := range []string{"AppKit.framework/AppKit", "WebKit.framework/WebKit"} {
		if _, err := purego.Dlopen("/System/Library/Frameworks/"+f, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			openBrowser(url)
			select {}
		}
	}
	lib, _ := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	var sendWin func(self objc.ID, sel objc.SEL, r cgRect, style, backing uint64, def bool) objc.ID
	var sendWeb func(self objc.ID, sel objc.SEL, r cgRect, cfg objc.ID) objc.ID
	purego.RegisterLibFunc(&sendWin, lib, "objc_msgSend")
	purego.RegisterLibFunc(&sendWeb, lib, "objc_msgSend")

	sel := objc.RegisterName
	cls := func(n string) objc.ID { return objc.ID(objc.GetClass(n)) }
	str := func(s string) objc.ID { return cls("NSString").Send(sel("stringWithUTF8String:"), s) }
	item := func(title, action, key string) objc.ID {
		return cls("NSMenuItem").Send(sel("alloc")).Send(sel("initWithTitle:action:keyEquivalent:"), str(title), sel(action), str(key))
	}

	app := cls("NSApplication").Send(sel("sharedApplication"))
	hidden := hasFlag("--tray")
	if hidden {
		app.Send(sel("setActivationPolicy:"), 1) // menu-bar only, no Dock icon
	} else {
		app.Send(sel("setActivationPolicy:"), 0)
	}
	var win, web, tray, trayBtn objc.ID
	showWin := func() {
		app.Send(sel("setActivationPolicy:"), 0)
		win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
		app.Send(sel("activateIgnoringOtherApps:"), true)
	}
	post := func(method string) {
		req, _ := http.NewRequest("POST", url+method, nil)
		req.Header.Set("X-KM", "1")
		(&http.Client{Timeout: 3 * time.Second}).Do(req)
	}

	dc, err := objc.RegisterClass("KMDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("applicationShouldTerminateAfterLastWindowClosed:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) bool { return false }},
		{Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID, vis bool) bool {
			if !vis {
				showWin()
			}
			return true
		}},
		{Cmd: sel("windowShouldClose:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) bool {
			// keep running in the menu bar
			win.Send(sel("orderOut:"), objc.ID(0))
			app.Send(sel("setActivationPolicy:"), 1)
			return false
		}},
		{Cmd: sel("refreshTray:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if trayBtn != 0 {
				trayBtn.Send(sel("setTitle:"), str(" "+trayStr.Load().(string)))
			}
		}},
		{Cmd: sel("openWin:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { showWin() }},
		{Cmd: sel("camKick:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			// The page's own timers nearly stop while the window is closed (WebKit throttles
			// hidden pages), so it would not notice that the camera is no longer needed and the
			// camera light would stay on. Running poll() now makes it switch the camera on or off.
			if web != 0 {
				web.Send(sel("evaluateJavaScript:completionHandler:"), str("typeof poll=='function'&&poll()"), objc.ID(0))
			}
		}},
		{Cmd: sel("quitAll:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			post("/api/quit")
			app.Send(sel("terminate:"), objc.ID(0))
		}},
	})
	if err == nil {
		tray = objc.ID(dc).Send(sel("alloc")).Send(sel("init"))
		app.Send(sel("setDelegate:"), tray)
	}

	// Menu bar: Quit + Edit (so Cmd+C / Cmd+V / Cmd+A work in the text fields).
	menu := cls("NSMenu").Send(sel("new"))
	appItem := cls("NSMenuItem").Send(sel("new"))
	menu.Send(sel("addItem:"), appItem)
	appMenu := cls("NSMenu").Send(sel("new"))
	appMenu.Send(sel("addItem:"), item("Quit FAI DeskLink", "terminate:", "q"))
	appItem.Send(sel("setSubmenu:"), appMenu)
	editItem := cls("NSMenuItem").Send(sel("new"))
	menu.Send(sel("addItem:"), editItem)
	editMenu := cls("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), str("Edit"))
	for _, e := range [][3]string{{"Cut", "cut:", "x"}, {"Copy", "copy:", "c"}, {"Paste", "paste:", "v"}, {"Select All", "selectAll:", "a"}} {
		editMenu.Send(sel("addItem:"), item(e[0], e[1], e[2]))
	}
	editItem.Send(sel("setSubmenu:"), editMenu)
	app.Send(sel("setMainMenu:"), menu)

	win = sendWin(cls("NSWindow").Send(sel("alloc")), sel("initWithContentRect:styleMask:backing:defer:"),
		cgRect{0, 0, 1180, 760}, 15, 2, false)
	win.Send(sel("setReleasedWhenClosed:"), false)
	win.Send(sel("setTitle:"), str("FAI DeskLink"))
	cfg := cls("WKWebViewConfiguration").Send(sel("new"))
	allowHiddenTimers(cfg)
	web = sendWeb(cls("WKWebView").Send(sel("alloc")), sel("initWithFrame:configuration:"), cgRect{0, 0, 1180, 760}, cfg)
	web.Send(sel("setAutoresizingMask:"), 18)
	// Camera / microphone for the Media tab: this page is the app's own, so allow it without
	// a second WebKit prompt (macOS itself still asks once for FAI DeskLink).
	if uc, err := objc.RegisterClass("KMUIDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("webView:requestMediaCapturePermissionForOrigin:initiatedByFrame:type:decisionHandler:"),
			Fn: func(self objc.ID, _ objc.SEL, web, origin, frame objc.ID, typ int, handler uintptr) {
				if handler != 0 {
					invoke := *(*uintptr)(unsafe.Pointer(handler + 16))
					purego.SyscallN(invoke, handler, 1) // WKPermissionDecisionGrant
				}
			}},
	}); err == nil {
		ud := objc.ID(uc).Send(sel("alloc")).Send(sel("init"))
		web.Send(sel("setUIDelegate:"), ud)
	}
	win.Send(sel("setContentView:"), web)
	req := cls("NSURLRequest").Send(sel("requestWithURL:"), cls("NSURL").Send(sel("URLWithString:"), str(url)))
	web.Send(sel("loadRequest:"), req)
	win.Send(sel("center"))
	win.Send(sel("setDelegate:"), tray)

	// Menu-bar (status bar) icon with Open / Quit.
	var setSize func(self objc.ID, sel objc.SEL, w, h float64)
	purego.RegisterLibFunc(&setSize, lib, "objc_msgSend")
	si := cls("NSStatusBar").Send(sel("systemStatusBar")).Send(sel("statusItemWithLength:"), float64(-1))
	si.Send(sel("retain"))
	btn := si.Send(sel("button"))
	trayBtn = btn
	if img := app.Send(sel("applicationIconImage")); img != 0 {
		img = img.Send(sel("copy"))
		setSize(img, sel("setSize:"), 18, 18)
		btn.Send(sel("setImage:"), img)
	} else {
		btn.Send(sel("setTitle:"), str("KM"))
	}
	sm := cls("NSMenu").Send(sel("new"))
	for _, e := range [][2]string{{"Open FAI DeskLink", "openWin:"}, {"Quit FAI DeskLink completely", "quitAll:"}} {
		it := item(e[0], e[1], "")
		it.Send(sel("setTarget:"), tray)
		sm.Send(sel("addItem:"), it)
	}
	si.Send(sel("setMenu:"), sm)

	{
		// let a second launch of the app ask this process to show its window
		sig := make(chan os.Signal, 4)
		signal.Notify(sig, syscall.SIGUSR1)
		go func() {
			for range sig {
				tray.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("openWin:"), objc.ID(0), false)
			}
		}()
		go func() {
			body := strings.NewReader(itoa(os.Getpid()))
			req, _ := http.NewRequest("POST", url+"/api/tray", body)
			req.Header.Set("X-KM", "1")
			(&http.Client{Timeout: 3 * time.Second}).Do(req)
		}()
	}
	// optional latency readout next to the menu-bar icon, and the camera: when another computer
	// starts or stops needing this camera, tell the page at once (see camKick:)
	go func() {
		cl := &http.Client{Timeout: 3 * time.Second}
		last, lastCam, n := "\x00", false, 0
		for ; ; n++ {
			s, cam, ok := "", false, false
			if req, err := http.NewRequest("GET", url+"/api/state", nil); err == nil {
				req.Header.Set("X-KM", "1")
				if resp, err := cl.Do(req); err == nil {
					var st struct {
						Tray      string `json:"tray"`
						CamWanted bool   `json:"camWanted"`
					}
					ok = json.NewDecoder(resp.Body).Decode(&st) == nil
					resp.Body.Close()
					s, cam = st.Tray, st.CamWanted
				}
			}
			if ok && (cam != lastCam || n%5 == 0) { // and every 5 s, in case a kick was missed
				lastCam = cam
				tray.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("camKick:"), objc.ID(0), false)
			}
			if s != last {
				last = s
				trayStr.Store(s)
				tray.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("refreshTray:"), objc.ID(0), false)
			}
			time.Sleep(time.Second)
		}
	}()
	if !hidden {
		showWin()
	}
	app.Send(sel("run"))
}

// allowHiddenTimers keeps the page's timers running at full speed while the window is closed
// (it only hides), so the shared camera keeps sending pictures and switches off on time.
// These WebKit preferences are not public: each one is set only if this macOS has it.
func allowHiddenTimers(cfg objc.ID) {
	prefs := cfg.Send(objc.RegisterName("preferences"))
	if prefs == 0 {
		return
	}
	for _, name := range []string{"_setHiddenPageDOMTimerThrottlingEnabled:", "_setPageVisibilityBasedProcessSuppressionEnabled:"} {
		s := objc.RegisterName(name)
		if objc.Send[bool](prefs, objc.RegisterName("respondsToSelector:"), s) {
			prefs.Send(s, false)
		}
	}
}
