package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// The activity log is also kept on disk, so it survives restarts and can be sent for support.
// Writes happen on a background goroutine: logf is called from the input hooks and must not wait for the disk.

var (
	logCh   = make(chan string, 512)
	logOnce sync.Once
)

func logPath() string {
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "Library", "Logs", "FAI DeskLink", "activity.log")
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "KMShare", "activity.log")
}

func logToFile(line string) {
	logOnce.Do(func() { go logWriter() })
	select {
	case logCh <- time.Now().Format("2006-01-02 15:04:05 ") + line + "\n":
	default: // never block
	}
}

func logWriter() {
	p := logPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	for line := range logCh {
		if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
			os.Rename(p, p+".old")
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			continue
		}
		f.WriteString(line)
		for more := true; more; { // write whatever else is queued in one go
			select {
			case l := <-logCh:
				f.WriteString(l)
			default:
				more = false
			}
		}
		f.Close()
	}
}
