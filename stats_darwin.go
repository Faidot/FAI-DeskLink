package main

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// sysStats returns whole-system CPU % and memory-in-use % (best effort).
func sysStats() (cpu, mem float64) {
	if out, err := exec.Command("ps", "-A", "-o", "%cpu=").Output(); err == nil {
		sum := 0.0
		for _, f := range strings.Fields(string(out)) {
			if v, err := strconv.ParseFloat(f, 64); err == nil {
				sum += v
			}
		}
		cpu = sum / float64(runtime.NumCPU())
		if cpu > 100 {
			cpu = 100
		}
	}
	total := 0.0
	if out, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
		total, _ = strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	}
	if out, err := exec.Command("vm_stat").Output(); err == nil && total > 0 {
		page := 4096.0
		var free float64
		for _, ln := range strings.Split(string(out), "\n") {
			if strings.Contains(ln, "page size of") {
				for _, f := range strings.Fields(ln) {
					if v, err := strconv.ParseFloat(f, 64); err == nil {
						page = v
					}
				}
			}
			if strings.HasPrefix(ln, "Pages free") || strings.HasPrefix(ln, "Pages inactive") || strings.HasPrefix(ln, "Pages speculative") {
				if i := strings.LastIndex(ln, ":"); i > 0 {
					v, _ := strconv.ParseFloat(strings.Trim(strings.TrimSpace(ln[i+1:]), "."), 64)
					free += v
				}
			}
		}
		mem = 100 * (1 - free*page/total)
		if mem < 0 {
			mem = 0
		}
	}
	return
}
