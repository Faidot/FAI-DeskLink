package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	fakeMoves  atomic.Int64
	fakeKeysMu sync.Mutex
	fakeKeys   [][2]int
)

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func takeKeys() [][2]int {
	fakeKeysMu.Lock()
	defer fakeKeysMu.Unlock()
	k := fakeKeys
	fakeKeys = nil
	return k
}

func autoApprove(t *testing.T) {
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
			for _, r := range pairList() {
				pairDecide(r.Name, true)
			}
		}
	}()
}

// link starts a host and one client that pretend to run the given operating systems.
func link(t *testing.T, port int, hostOS, clientOS string) *hostState {
	t.Setenv("HOME", t.TempDir())
	resetMemory()
	autoApprove(t)
	host, cl := &Engine{}, &Engine{}
	if err := host.Start(Config{Role: "host", Name: "H-" + hostOS, Pass: "pw-test", Port: port, OS: hostOS}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Stop)
	if err := cl.Start(Config{Role: "client", Peer: "127.0.0.1", Name: "C", Pass: "pw-test", Port: port, OS: clientOS}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Stop)
	hs := curHost.Load()
	waitFor(t, "client ready", func() bool {
		hs.mu.Lock()
		defer hs.mu.Unlock()
		return hs.peers["C"] != nil && hs.peers["C"].ready
	})
	return hs
}

// Every host/client combination: cross, move, type (with the right Ctrl/Cmd mapping), come back.
func TestAllPairings(t *testing.T) {
	ctrl, cmd := byName["LCtrl"], byName["LMeta"]
	for i, tc := range []struct {
		host, client string
		ctrlBecomes  int
	}{
		{"windows", "darwin", cmd},   // PC Ctrl+C acts as Cmd+C on the Mac
		{"darwin", "windows", cmd},   // the key the Mac sends as Ctrl becomes Win; Cmd becomes Ctrl (checked below)
		{"windows", "windows", ctrl}, // same OS: unchanged
		{"darwin", "darwin", ctrl},
	} {
		t.Run(tc.host+"-host_"+tc.client+"-client", func(t *testing.T) {
			hs := link(t, 24830+i, tc.host, tc.client)
			active := func() string { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active }
			takeKeys()
			m0 := fakeMoves.Load()
			if !capMove(999, 400, 5, 0) {
				t.Fatal("crossing to the client was not taken")
			}
			waitFor(t, "pointer placed on the client", func() bool { return fakeMoves.Load() > m0 })
			before := fakeMoves.Load()
			for j := 0; j < 5; j++ {
				capMove(500, 400, 10, 0)
			}
			waitFor(t, "pointer moves reach the client", func() bool { return fakeMoves.Load() > before })
			capKey(ctrl, true)
			capKey(byName["C"], true)
			capKey(byName["C"], false)
			capKey(ctrl, false)
			capKey(cmd, true)
			capKey(cmd, false)
			var got [][2]int
			waitFor(t, "keys reach the client", func() bool { got = append(got, takeKeys()...); return len(got) >= 6 })
			want := []int{tc.ctrlBecomes, byName["C"], byName["C"], tc.ctrlBecomes}
			for j, w := range want {
				if got[j][0] != w {
					t.Fatalf("key %d: got %s, want %s (all: %v)", j, keyTable[got[j][0]].name, keyTable[w].name, got)
				}
			}
			if wantCmd := map[bool]int{true: ctrl, false: cmd}[tc.host != tc.client]; got[4][0] != wantCmd {
				t.Fatalf("Cmd/Win key: got %s, want %s", keyTable[got[4][0]].name, keyTable[wantCmd].name)
			}
			for j := 0; j < 200 && active() != hostName; j++ { // push left on the client -> back home
				capMove(0, 0, -20, 0)
				time.Sleep(5 * time.Millisecond)
			}
			waitFor(t, "back on the host", func() bool { return active() == hostName })
			t.Logf("crossed, %d moves, keys %v, returned", fakeMoves.Load()-before, names(got))
		})
	}
}

func names(k [][2]int) string {
	s := ""
	for _, x := range k {
		s += fmt.Sprintf("%s%s ", keyTable[x[0]].name, map[int]string{1: "↓", 0: "↑"}[x[1]])
	}
	return s
}

// "Keyboard here": typing goes to the chosen computer wherever the pointer is.
func TestKeyboardRouting(t *testing.T) {
	hs := link(t, 24840, "windows", "darwin")
	a := byName["A"]
	takeKeys()
	// mouse on the host, keyboard sent to the Mac
	hs.route("kbd", "C")
	time.Sleep(150 * time.Millisecond)
	if !capKey(a, true) || !capKey(a, false) {
		t.Fatal("host kept the key although the keyboard is on the Mac")
	}
	waitFor(t, "key on the Mac", func() bool { return len(fakeKeysSnapshot()) >= 2 })
	takeKeys()
	r := routeState().(routeInfo)
	if r.Kbd != "C" || r.Mouse != "H-windows" || r.Follow {
		t.Fatalf("route state %+v", r)
	}
	// mouse on the Mac, keyboard kept on the host
	m0 := fakeMoves.Load()
	capMove(999, 400, 5, 0)
	waitFor(t, "pointer on the Mac", func() bool { return fakeMoves.Load() > m0 })
	hs.route("kbd", "H-windows")
	if capKey(a, true) {
		t.Fatal("key left the host although the keyboard is set to the host")
	}
	capKey(a, false)
	// back to following the mouse: the Mac (where the pointer is) gets typing again
	hs.route("follow", "")
	if !capKey(a, true) {
		t.Fatal("key did not follow the mouse")
	}
	capKey(a, false)
	// "Mouse here" from the app
	hs.route("mouse", "H-windows")
	waitFor(t, "mouse back home", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active == hostName })
	m0 = fakeMoves.Load()
	hs.route("mouse", "C")
	waitFor(t, "mouse on the Mac", func() bool { return fakeMoves.Load() > m0 })
	// the client sees the same routing information
	waitFor(t, "client route info", func() bool { s, _ := clientRoute.Load().(string); return s != "" && contains(s, `"mouse":"C"`) })
}

func fakeKeysSnapshot() [][2]int {
	fakeKeysMu.Lock()
	defer fakeKeysMu.Unlock()
	return append([][2]int(nil), fakeKeys...)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
