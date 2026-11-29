package main

import (
	"os"
	"os/exec"

	"fyne.io/systray"
)

// startTray puts an FAI DeskLink icon in the system tray (StatusNotifierItem / AppIndicator, the
// standard on KDE, Ubuntu, Mint, Fedora with the AppIndicator extension, ...) with Open / Quit,
// so the background service is visible while no window is open. Without a tray host on the
// desktop nothing is shown and the app keeps working as before.
func startTray() {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" && os.Getenv("XDG_RUNTIME_DIR") == "" {
		return // no desktop session (e.g. started over ssh)
	}
	go func() {
		defer func() { recover() }() // a broken session bus must never take the service down
		systray.Run(trayReady, func() {})
	}()
}

func trayReady() {
	systray.SetIcon(iconPNG)
	systray.SetTitle("FAI DeskLink")
	systray.SetTooltip("FAI DeskLink")
	open := systray.AddMenuItem("Open FAI DeskLink", "Show the FAI DeskLink window")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit FAI DeskLink completely", "Stop sharing and close FAI DeskLink")
	systray.SetOnTapped(openAppWindow) // left click on the icon
	go func() {
		for {
			select {
			case <-open.ClickedCh:
				openAppWindow()
			case <-quit.ClickedCh:
				linkStop()
				systray.Quit()
				os.Exit(0)
			}
		}
	}()
}

// openAppWindow starts this program without --background: it finds the running service and
// opens (or focuses) the window.
func openAppWindow() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	c := exec.Command(exe)
	c.Stdout, c.Stderr = nil, nil
	if c.Start() == nil {
		go c.Wait()
	}
}
