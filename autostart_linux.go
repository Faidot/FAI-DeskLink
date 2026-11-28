package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func autostartFile() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "autostart", "fai-desklink.desktop")
}

// setAutostart adds/removes an XDG autostart entry that runs the background service at login.
func setAutostart(on bool) error {
	if !on {
		os.Remove(autostartFile())
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(autostartFile()), 0o755)
	return os.WriteFile(autostartFile(), []byte("[Desktop Entry]\nType=Application\nName=FAI DeskLink\nComment=Share keyboard, mouse, clipboard, files, sound and camera\nExec=\""+exe+"\" --background\nIcon=fai-desklink\nX-GNOME-Autostart-enabled=true\nNoDisplay=true\n"), 0o644)
}

func spawnBackground() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, "--background")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Start()
}

// respawnLater starts a new background service shortly after this one exits.
func respawnLater() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command("sh", "-c", `sleep 1.5; exec "$0" --background`, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Start()
}

func showExistingTray(url string) bool { return false }

// uninstall removes the app installed by the Linux installer.
func uninstall() {
	if req, err := http.NewRequest("POST", "http://127.0.0.1:24801/api/quit", nil); err == nil {
		req.Header.Set("X-KM", "1")
		(&http.Client{Timeout: 3 * time.Second}).Do(req)
	}
	setAutostart(false)
	home, _ := os.UserHomeDir()
	os.Remove(filepath.Join(home, ".local", "share", "applications", "fai-desklink.desktop"))
	os.Remove(filepath.Join(home, ".local", "bin", "fai-desklink"))
	os.Remove(filepath.Join(home, ".local", "share", "icons", "hicolor", "256x256", "apps", "fai-desklink.png"))
	os.RemoveAll(filepath.Join(home, ".local", "share", "fai-desklink"))
}
