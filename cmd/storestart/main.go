//go:build windows

// DeskLinkStart.exe: used only in the Microsoft Store (MSIX) package. Windows' startup task
// cannot pass arguments, so it starts this helper at sign-in, which starts KMShare.exe
// --background (tray only, no window) from the same package folder and exits.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func main() {
	self, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	c := exec.Command(filepath.Join(filepath.Dir(self), "KMShare.exe"), "--background")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	if c.Start() != nil {
		os.Exit(1)
	}
}
