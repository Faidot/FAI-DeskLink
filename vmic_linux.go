package main

import (
	"os/exec"
	"strings"
)

// vmicInUse reports whether an app records from the FAI DeskLink virtual microphone. The device
// is created here (not only when sound arrives), so apps can pick it before anything plays.
func vmicInUse() (inUse, known bool) {
	if !have("pactl") || ensureVirtualMic() != nil {
		return false, false
	}
	src, err := exec.Command("pactl", "list", "short", "sources").Output()
	if err != nil {
		return false, false
	}
	idx := ""
	for _, l := range strings.Split(string(src), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[1] == virtualMic+"-in" {
			idx = f[0]
		}
	}
	if idx == "" {
		return false, false
	}
	outs, err := exec.Command("pactl", "list", "short", "source-outputs").Output()
	if err != nil {
		return false, false
	}
	for _, l := range strings.Split(string(outs), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[1] == idx {
			return true, true
		}
	}
	return false, true
}
