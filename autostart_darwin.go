package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func agentPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", "com.terafort.kmshare.plist")
}

// setAutostart installs/removes a LaunchAgent that runs the background service at login.
func setAutostart(on bool) error {
	if !on {
		os.Remove(agentPath())
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.HasPrefix(exe, "/Volumes/") {
		return errors.New("copy FAI DeskLink to Applications first")
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>com.terafort.kmshare</string>
<key>ProgramArguments</key><array><string>%s</string><string>--tray</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>ProcessType</key><string>Interactive</string>
</dict></plist>
`, exe)
	os.MkdirAll(filepath.Dir(agentPath()), 0o755)
	return os.WriteFile(agentPath(), []byte(plist), 0o644)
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

func uninstall() {
	setAutostart(false)
}

// respawnLater starts a new background service after this one has exited and freed its port.
func respawnLater() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command("/bin/sh", "-c", `sleep 2; exec "$0" --background`, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Start()
}

// showExistingTray asks an already-running menu-bar instance to show its window.
func showExistingTray(url string) bool {
	req, _ := http.NewRequest("GET", url+"/api/tray", nil)
	req.Header.Set("X-KM", "1")
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 1 || pid == os.Getpid() || syscall.Kill(pid, 0) != nil {
		return false
	}
	return syscall.Kill(pid, syscall.SIGUSR1) == nil
}
