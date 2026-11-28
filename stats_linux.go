package main

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

var lastIdleL, lastTotalL uint64

// sysStats returns whole-system CPU % and memory-in-use %.
func sysStats() (cpu, mem float64) {
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
		var total, idle uint64
		for i, v := range f[1:] {
			n, _ := strconv.ParseUint(v, 10, 64)
			total += n
			if i == 3 || i == 4 {
				idle += n
			}
		}
		if lastTotalL != 0 && total > lastTotalL {
			cpu = 100 * (1 - float64(idle-lastIdleL)/float64(total-lastTotalL))
		}
		lastIdleL, lastTotalL = idle, total
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		var tot, avail float64
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) < 2 {
				continue
			}
			v, _ := strconv.ParseFloat(fs[1], 64)
			switch fs[0] {
			case "MemTotal:":
				tot = v
			case "MemAvailable:":
				avail = v
			}
		}
		if tot > 0 {
			mem = 100 * (1 - avail/tot)
		}
	}
	return
}
