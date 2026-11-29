//go:build windows

// FAI-DeskLink-Setup.exe: per-user installer. It installs without admin rights and then asks,
// step by step, for each thing the app needs: start with Windows, a firewall rule (Windows
// shows its admin prompt) and microphone / camera access for desktop apps.
package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

//go:embed KMShare.exe
var payload []byte

const (
	title   = "FAI DeskLink Setup"
	version = "2.6.3"
	mbOK    = 0x40      // information icon
	mbErr   = 0x10      // error icon
	mbAsk   = 0x04 | 0x20 // Yes/No + question icon
	idYes   = 6
)

func msg(text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(title)
	r, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags|0x00010000 /* foreground */)
	return int(r)
}

func ask(text string) bool { return msg(text, mbAsk) == idYes }

func run(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c.Run()
}

func consentDenied(cap string) bool {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, sub := range []string{"", `\NonPackaged`} {
			k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`+cap+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			v, _, _ := k.GetStringValue("Value")
			k.Close()
			if v == "Deny" {
				return true
			}
		}
	}
	return false
}

func main() {
	// --update: started by the app's own updater. No questions: replace the app, keep every earlier
	// choice (start with Windows, firewall rule, permissions), and open the new version.
	update := len(os.Args) > 1 && os.Args[1] == "--update"
	if !update && !ask("Welcome to FAI DeskLink " + version + ".\n\n" +
		"Use one keyboard and mouse across your Mac, Windows and Linux computers, copy and paste between them, " +
		"send files, and share microphones, speakers and cameras.\n\n" +
		"Setup installs the app for your account (no administrator needed) and then asks you for each permission it needs.\n\nInstall now?") {
		return
	}
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "KMShare")
	exe := filepath.Join(dir, "KMShare.exe")
	// stop a running copy so the file can be replaced
	if req, err := http.NewRequest("POST", "http://127.0.0.1:24801/api/quit", nil); err == nil {
		req.Header.Set("X-KM", "1")
		(&http.Client{Timeout: 3 * time.Second}).Do(req)
	}
	time.Sleep(time.Second)
	if update { // the window and tray are separate processes that keep KMShare.exe locked
		run("taskkill", "/F", "/IM", "KMShare.exe")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		msg("Cannot create "+dir+": "+err.Error(), mbErr)
		return
	}
	var werr error
	for i := 0; i < 20; i++ { // a closing copy can hold the file for a moment
		if werr = os.WriteFile(exe, payload, 0o755); werr == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err := werr; err != nil {
		msg("Cannot write "+exe+": "+err.Error()+"\n\nClose FAI DeskLink (tray icon → Quit completely) and run Setup again.", mbErr)
		return
	}
	lnk := func(path string) {
		run("powershell", "-NoProfile", "-Command",
			`$s=(New-Object -ComObject WScript.Shell).CreateShortcut('`+path+`');$s.TargetPath='`+exe+`';$s.WorkingDirectory='`+dir+`';$s.Description='FAI DeskLink';$s.Save()`)
	}
	start := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`)
	desk := filepath.Join(os.Getenv("USERPROFILE"), "Desktop")
	for _, old := range []string{"KMShare.lnk", "FAI KM Share.lnk"} { // earlier names
		os.Remove(filepath.Join(start, old))
		os.Remove(filepath.Join(desk, old))
	}
	lnk(filepath.Join(start, "FAI DeskLink.lnk"))
	lnk(filepath.Join(desk, "FAI DeskLink.lnk"))
	setReg(`Software\Microsoft\Windows\CurrentVersion\Uninstall\KMShare`, map[string]string{
		"DisplayName": "FAI DeskLink", "DisplayVersion": version, "Publisher": "FAI",
		"InstallLocation": dir, "UninstallString": `"` + exe + `" --uninstall`, "DisplayIcon": exe})
	if update {
		exec.Command(exe).Start()
		return
	}

	// 1. start with Windows
	if ask("Step 1 of 5 — Start with Windows\n\nStart FAI DeskLink in the system tray when you sign in, so your computers reconnect by themselves?\n\n(Recommended.)") {
		setReg(`Software\Microsoft\Windows\CurrentVersion\Run`, map[string]string{"KMShare": `"` + exe + `" --background`})
	} else {
		if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE); err == nil {
			k.DeleteValue("KMShare")
			k.Close()
		}
		// tell the app too, or it would turn the setting back on when it starts
		cp := filepath.Join(os.Getenv("APPDATA"), "KMShare", "config.json")
		c := map[string]any{}
		if b, err := os.ReadFile(cp); err == nil {
			json.Unmarshal(b, &c)
		}
		c["autostart"] = false
		os.MkdirAll(filepath.Dir(cp), 0o700)
		b, _ := json.Marshal(c)
		os.WriteFile(cp, b, 0o600)
	}
	// 2. firewall
	fw := "not added"
	if ask("Step 2 of 5 — Network access\n\nAllow FAI DeskLink through Windows Firewall so your other computers can connect to this PC?\n\n" +
		"Windows will ask for administrator approval next. If you choose No, Windows asks the first time another computer connects instead.") {
		args := `advfirewall firewall add rule name="FAI DeskLink" dir=in action=allow enable=yes profile=private,domain program="` + exe + `"`
		run("netsh", "advfirewall", "firewall", "delete", "rule", "name=FAI DeskLink")
		if run("powershell", "-NoProfile", "-Command", "Start-Process netsh -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '"+args+"'") == nil &&
			run("netsh", "advfirewall", "firewall", "show", "rule", "name=FAI DeskLink") == nil {
			fw = "allowed"
		} else {
			fw = "not added (approval was cancelled)"
		}
	}
	// 3. VB-CABLE: lets every app on this PC use another computer's microphone
	vb := "already installed"
	if run(exe, "--has-vbcable") != nil {
		vb = "not installed (Sound & Camera in the app can install it later)"
		if ask("Step 3 of 5 — Use your other computer's microphone in any app\n\n" +
			"FAI DeskLink can send your Mac's (or other computer's) microphone into a free virtual microphone called VB-CABLE, so Meet, Zoom, Teams, Discord, OBS and every other app on this PC can use it.\n\n" +
			"Download VB-CABLE from vb-audio.com and install it now? Windows will ask for administrator approval.\n\n" +
			"VB-CABLE is made by VB-Audio (www.vb-cable.com). VB-CABLE is a donationware, all participations are welcome.") {
			c := exec.Command(exe, "--install-vbcable")
			c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			out, err := c.Output()
			if err == nil {
				vb = "installed"
			} else {
				vb = "not installed: " + strings.TrimSpace(string(out))
				msg("VB-CABLE was not installed.\n\n"+strings.TrimSpace(string(out))+"\n\nYou can try again later in FAI DeskLink: Sound & Camera.", mbErr)
			}
		}
	}
	// 4. FAI DeskLink Camera: lets every app on this PC use another computer's camera (Windows 11)
	cam := "already installed"
	if run(exe, "--can-vcam") != nil {
		cam = "needs Windows 11"
	} else if run(exe, "--has-vcam") != nil {
		cam = "not installed (Sound & Camera in the app can add it later)"
		if ask("Step 4 of 5 — Use your other computer's camera in any app\n\n" +
			"FAI DeskLink can add a camera called “FAI DeskLink Camera” to Windows. Meet, Zoom, Teams, the Camera app, OBS and every other app can pick it, and it shows your Mac's (or other computer's) camera.\n\n" +
			"It is free and uses no driver. The other computer's camera stays off until an app here uses it.\n\n" +
			"Add it now? Windows will ask for administrator approval.") {
			c := exec.Command(exe, "--install-vcam")
			c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			out, err := c.Output()
			if err == nil {
				cam = "added"
			} else {
				cam = "not added: " + strings.TrimSpace(string(out))
				msg("The FAI DeskLink Camera was not added.\n\n"+strings.TrimSpace(string(out))+"\n\nYou can try again later in FAI DeskLink: Sound & Camera.", mbErr)
			}
		}
	}
	// 5. microphone and camera
	mc := "allowed"
	micOff, camOff := consentDenied("microphone"), consentDenied("webcam")
	if micOff || camOff {
		what := "microphone"
		page := "ms-settings:privacy-microphone"
		if micOff && camOff {
			what = "microphone and camera"
		} else if camOff {
			what, page = "camera", "ms-settings:privacy-webcam"
		}
		mc = "blocked by Windows privacy settings"
		if ask("Step 5 of 5 — Microphone and camera\n\nWindows currently blocks desktop apps from using the " + what + ". FAI DeskLink needs it to share your " + what + " with your other computers.\n\n" +
			"Open Windows Settings now? Turn on “Let desktop apps access your " + what + "”.") {
			exec.Command("rundll32", "url.dll,FileProtocolHandler", page).Start()
			if micOff && camOff {
				time.Sleep(time.Second)
				exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:privacy-webcam").Start()
			}
			mc = "opened Windows Settings for you"
		}
	} else {
		msg("Step 5 of 5 — Microphone and camera\n\nWindows allows desktop apps to use the microphone and camera, so FAI DeskLink can share them. Nothing to do here.", mbOK)
	}
	if ask("FAI DeskLink is installed.\n\n• Network: " + fw + "\n• VB-CABLE virtual microphone: " + vb + "\n• FAI DeskLink Camera: " + cam + "\n• Microphone & camera: " + mc + "\n\n" +
		"It lives in the system tray. The Permissions page inside the app shows every permission and lets you change them later.\n\nOpen FAI DeskLink now?") {
		exec.Command(exe).Start()
	}
}

func setReg(path string, vals map[string]string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	for n, v := range vals {
		k.SetStringValue(n, v)
	}
}
