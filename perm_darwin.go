package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var avOnce sync.Once
var avOK bool

func avLoad() bool {
	avOnce.Do(func() {
		_, err := purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		avOK = err == nil && objc.GetClass("AVCaptureDevice") != 0
	})
	return avOK
}

func nsString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}

// avStatus: 0 not asked yet, 1 restricted, 2 denied, 3 allowed, -1 unknown
func avStatus(media string) int {
	if !avLoad() {
		return -1
	}
	return int(objc.ID(objc.GetClass("AVCaptureDevice")).Send(objc.RegisterName("authorizationStatusForMediaType:"), nsString(media)))
}

func avRequest(media string) {
	if !avLoad() {
		return
	}
	blk := objc.NewBlock(func(_ objc.Block, granted bool) {})
	objc.ID(objc.GetClass("AVCaptureDevice")).Send(objc.RegisterName("requestAccessForMediaType:completionHandler:"), nsString(media), blk)
}

func openPrivacy(pane string) {
	exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?"+pane).Start()
}

func avPerm(id, name, why, media string) perm {
	p := perm{ID: id, Name: name, Why: why}
	switch avStatus(media) {
	case 3:
		p.Status = "ok"
	case 0:
		p.Status, p.Button = "needed", "Allow"
	case -1:
		p.Status = "info"
	default:
		p.Status, p.Button = "denied", "Open Settings"
		p.Note = "Switch FAI DeskLink on in System Settings → Privacy & Security → " + name + "."
	}
	return p
}

func permList() []perm {
	var out []perm
	ax := axIsProcessTrusted != nil && axIsProcessTrusted()
	p := perm{ID: "access", Name: "Accessibility", Why: "Lets FAI DeskLink move the pointer and type on this Mac when another computer controls it."}
	if ax {
		p.Status = "ok"
	} else {
		p.Status, p.Button = "needed", "Allow"
		p.Note = "Press Allow, then switch FAI DeskLink on in the list that opens."
	}
	out = append(out, p)
	listen := cgPreflightListen == nil || cgPreflightListen()
	p = perm{ID: "input", Name: "Input Monitoring", Why: "Lets this Mac's keyboard and mouse control your other computers."}
	if listen {
		p.Status = "ok"
	} else {
		p.Status, p.Button = "needed", "Allow"
		p.Note = "Press Allow, then switch FAI DeskLink on in the list that opens."
	}
	out = append(out, p)
	out = append(out, avPerm("mic", "Microphone", "Lets you use this Mac's microphone on another computer.", "soun"))
	out = append(out, avPerm("cam", "Camera", "Lets you show this Mac's camera on another computer.", "vide"))
	out = append(out, perm{ID: "net", Name: "Local Network", Status: "info",
		Why:  "Lets your computers find and reach each other.",
		Note: "macOS asks the first time computers connect: choose Allow. If you chose Don't Allow: System Settings → Privacy & Security → Local Network."})
	cfgMu.Lock()
	auto := appCfg.Autostart
	cfgMu.Unlock()
	p = perm{ID: "login", Name: "Open at login", Why: "Starts FAI DeskLink in the menu bar when you log in, so your computers reconnect by themselves."}
	if auto {
		p.Status = "ok"
	} else {
		p.Status, p.Button = "needed", "Turn on"
	}
	out = append(out, p)
	return out
}

func permAsk(id string) error {
	switch id {
	case "access":
		if !axPrompt() {
			openPrivacy("Privacy_Accessibility")
		}
	case "input":
		if cgRequestListen != nil && cgRequestListen() {
			return nil
		}
		openPrivacy("Privacy_ListenEvent")
	case "mic", "cam":
		media, pane := "soun", "Privacy_Microphone"
		if id == "cam" {
			media, pane = "vide", "Privacy_Camera"
		}
		if avStatus(media) == 0 {
			avRequest(media)
		} else {
			openPrivacy(pane)
		}
	case "net":
		openPrivacy("Privacy_LocalNetwork")
	case "login":
		cfgMu.Lock()
		appCfg.Autostart = true
		saveConfig(appCfg)
		cfgMu.Unlock()
		return setAutostart(true)
	}
	return nil
}

// removeOldApp moves the app's previous name out of Applications after an upgrade.
func removeOldApp() {
	exe, err := os.Executable()
	if err != nil || !strings.Contains(exe, "/FAI DeskLink.app/") {
		return
	}
	old := "/Applications/FAI KM Share.app"
	if _, err := os.Stat(old); err != nil {
		return
	}
	home, _ := os.UserHomeDir()
	trash := filepath.Join(home, ".Trash", "FAI KM Share.app")
	os.RemoveAll(trash)
	if os.Rename(old, trash) == nil {
		eng.logf("Moved the old “FAI KM Share” app to the Trash")
	}
}
