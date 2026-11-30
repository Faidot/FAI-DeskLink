package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

// setAutostart adds/removes the per-user Run entry that starts the service at login.
// The Microsoft Store copy starts at sign-in through the startup task in its manifest instead
// (Settings > Apps > Startup turns it on or off), because its registry writes stay inside the package.
func setAutostart(on bool) error {
	if storeBuild {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue("KMShare", `"`+exe+`" --background`)
	}
	k.DeleteValue("KMShare")
	return nil
}

func spawnBackground() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, "--background")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200}
	cmd.Start()
}

// uninstall is run from Settings > Apps: stops the service and removes everything.
func uninstall() {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	if req, err := http.NewRequest("POST", "http://127.0.0.1:24801/api/quit", nil); err == nil {
		req.Header.Set("X-KM", "1")
		(&http.Client{Timeout: 3 * time.Second}).Do(req)
	}
	time.Sleep(time.Second)
	uninstallVcam() // the camera lives in Program Files: Windows asks for administrator approval
	setAutostart(false)
	registry.DeleteKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\KMShare`)
	os.Remove(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\KMShare.lnk`))
	os.Remove(filepath.Join(os.Getenv("USERPROFILE"), `Desktop\KMShare.lnk`))
	os.Remove(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\FAI DeskLink.lnk`))
	os.Remove(filepath.Join(os.Getenv("USERPROFILE"), `Desktop\FAI DeskLink.lnk`))
	hidden("cmd", "/c", `ping -n 3 127.0.0.1 >nul & rmdir /s /q "`+dir+`"`).Start()
}

func respawnLater()                    {}
func showExistingTray(url string) bool { return false }
