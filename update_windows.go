package main

import (
	"os/exec"
	"syscall"
)

// installUpdate starts the downloaded FAI-DeskLink-Setup.exe in update mode. It closes every
// running copy, replaces KMShare.exe, keeps the start-with-Windows and firewall choices, and opens
// the new version. It runs detached so it outlives this process.
func installUpdate(setup string) error {
	c := exec.Command(setup, "--update")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	return c.Start()
}
