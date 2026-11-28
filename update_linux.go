package main

import (
	"os"
	"os/exec"
	"syscall"
)

// installUpdate runs the downloaded .run installer with --update: it stops the running copy,
// unpacks the new one into ~/.local/share/fai-desklink, skips the questions and starts it again.
func installUpdate(run string) error {
	c := exec.Command("/bin/bash", run, "--update")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
		c.Stdin, c.Stdout, c.Stderr = null, null, null
	}
	return c.Start()
}
