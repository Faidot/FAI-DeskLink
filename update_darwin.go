package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// installUpdate copies the new app out of the downloaded DMG next to the installed one, checks its
// signature, and then (in a small detached script, after this process has quit) swaps the two
// and opens the new version. If the swap fails the old app is put back and opened again.
func installUpdate(dmg string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	i := strings.Index(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return errors.New("this copy is not running from an app bundle; open the downloaded DMG and drag FAI DeskLink to Applications")
	}
	app := exe[:i+4]
	mnt, err := os.MkdirTemp("", "fdl-mnt")
	if err != nil {
		return err
	}
	defer os.Remove(mnt)
	if out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", mnt, dmg).CombinedOutput(); err != nil {
		return fmt.Errorf("cannot open the downloaded DMG: %s", strings.TrimSpace(string(out)))
	}
	defer exec.Command("hdiutil", "detach", mnt, "-force").Run()
	src := filepath.Join(mnt, "FAI DeskLink.app")
	if _, err := os.Stat(src); err != nil {
		m, _ := filepath.Glob(filepath.Join(mnt, "*.app"))
		if len(m) == 0 {
			return errors.New("the DMG has no app inside")
		}
		src = m[0]
	}
	next := filepath.Join(filepath.Dir(app), "."+filepath.Base(app)+".new")
	os.RemoveAll(next)
	if out, err := exec.Command("ditto", src, next).CombinedOutput(); err != nil {
		os.RemoveAll(next)
		return fmt.Errorf("cannot write next to %s (%s); open the downloaded DMG and drag FAI DeskLink to Applications", app, strings.TrimSpace(string(out)))
	}
	exec.Command("xattr", "-dr", "com.apple.quarantine", next).Run()
	if out, err := exec.Command("codesign", "--verify", "--deep", next).CombinedOutput(); err != nil {
		os.RemoveAll(next)
		return fmt.Errorf("the new app failed its signature check: %s", strings.TrimSpace(string(out)))
	}
	// $1 = installed app, $2 = new copy. The pkill pattern is built inside the script, so it never
	// matches this script's own command line.
	script := `sleep 1; pkill -f "$1/Contents/MacOS/"; sleep 1; rm -rf "$1.old"
if mv "$1" "$1.old"; then if mv "$2" "$1"; then rm -rf "$1.old"; else mv "$1.old" "$1"; fi; else rm -rf "$2"; fi
open "$1"`
	c := exec.Command("/bin/sh", "-c", script, "fdl-update", app, next)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c.Start()
}
