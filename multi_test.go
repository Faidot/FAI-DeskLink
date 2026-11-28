package main

import (
	"bytes"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

var fakeDrag atomic.Value

func init() { fakeDrag.Store([]string(nil)); plat = fakePlat{} }

type fakePlat struct{}

func (fakePlat) CheckPermission() error       { return nil }
func (fakePlat) Bounds() (int, int, int, int) { return 0, 0, 1000, 800 }
func (fakePlat) StartCapture() error          { return nil }
func (fakePlat) SetRemote(bool)               {}
func (fakePlat) SetCursor(int, int)           {}
func (fakePlat) Move(int, int, int, int)      { fakeMoves.Add(1) }
func (fakePlat) Button(int, bool)             {}
func (fakePlat) Wheel(int, int)               {}
func (fakePlat) Key(c int, d bool) {
	fakeKeysMu.Lock()
	fakeKeys = append(fakeKeys, [2]int{c, b2i(d)})
	fakeKeysMu.Unlock()
}
func (fakePlat) DragBegin()          {}
func (fakePlat) DragFiles() []string { return fakeDrag.Load().([]string) }
func (fakePlat) ClipGet() string     { return "" }
func (fakePlat) ClipSet(string)      {}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", what)
}

func TestThreeDevices(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	stop := make(chan struct{})
	defer close(stop)
	go func() { // approve every pairing request, like the user clicking "Approve"
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
			for _, r := range pairList() {
				pairDecide(r.Name, true)
			}
		}
	}()
	host, a, b := &Engine{}, &Engine{}, &Engine{}
	cfg := Config{Role: "host", Pass: "secret", Port: 24811}
	if err := host.Start(cfg); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	for _, n := range []string{"A", "B"} {
		e := a
		if n == "B" {
			e = b
		}
		if err := e.Start(Config{Role: "client", Peer: "127.0.0.1", Pass: "secret", Port: 24811, Name: n}); err != nil {
			t.Fatal(err)
		}
		defer e.Stop()
		time.Sleep(300 * time.Millisecond)
	}
	hs := curHost.Load()
	waitFor(t, "2 peers", func() bool {
		hs.mu.Lock()
		defer hs.mu.Unlock()
		return len(hs.peers) == 2 && hs.peers["A"].ready && hs.peers["B"].ready
	})
	active := func() string { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active }
	t.Logf("layout: %+v", hs.layout) // A right of host, B left of host

	capMove(999, 400, 5, 0) // off the right edge -> A
	waitFor(t, "active A", func() bool { return active() == "A" })
	time.Sleep(200 * time.Millisecond)
	for i := 0; i < 20 && active() == "A"; i++ {
		capMove(0, 0, -10, 0) // push left on A -> back to host
		time.Sleep(50 * time.Millisecond)
	}
	if active() != hostName {
		t.Fatal("did not return to host, active=", active())
	}
	time.Sleep(500 * time.Millisecond)
	capMove(0, 400, -5, 0) // off the left edge -> B
	waitFor(t, "active B", func() bool { return active() == "B" })
	time.Sleep(200 * time.Millisecond)
	for i := 0; i < 20 && active() == "B"; i++ {
		capMove(0, 0, 10, 0) // push right on B -> back to host
		time.Sleep(50 * time.Millisecond)
	}
	if active() != hostName {
		t.Fatal("B did not return, active=", active())
	}
	// chain: move B to the right of A (host, A, B)
	hs.mu.Lock()
	for i := range hs.layout {
		if hs.layout[i].Name == "B" {
			hs.layout[i].X = 4
		}
	}
	hs.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	capMove(999, 400, 5, 0)
	waitFor(t, "active A again", func() bool { return active() == "A" })
	time.Sleep(200 * time.Millisecond)
	capMove(0, 0, 2000, 0) // cross A to the right -> B
	waitFor(t, "chain A->B", func() bool { return active() == "B" })
}

// A file really travels over the encrypted connection: host -> client, and client -> host.
func TestFileOverConnection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetMemory()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
			for _, r := range pairList() {
				pairDecide(r.Name, true)
			}
		}
	}()
	host, cl := &Engine{}, &Engine{}
	if err := host.Start(Config{Role: "host", Pass: "secret", Port: 24812, Name: "H"}); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	if err := cl.Start(Config{Role: "client", Peer: "127.0.0.1", Pass: "secret", Port: 24812, Name: "C"}); err != nil {
		t.Fatal(err)
	}
	defer cl.Stop()
	hs := curHost.Load()
	waitFor(t, "peer", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.peers["C"] != nil && hs.peers["C"].ready })
	waitFor(t, "client paired", func() bool { c := curClient.Load(); return c != nil && c.paired.Load() })
	data := bytes.Repeat([]byte("0123456789abcdef"), 60000) // ~1 MB
	check := func(name string) {
		t.Helper()
		p := filepath.Join(downloadDir(), name)
		waitFor(t, name, func() bool { b, err := os.ReadFile(p); return err == nil && bytes.Equal(b, data) })
	}
	if err := sendFileTo("C", "to-client.bin", int64(len(data)), bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	check("to-client.bin")
	// client -> host goes through the client's session
	cs := curClient.Load()
	if err := sendFile("C", "H", "to-host.bin", int64(len(data)), bytes.NewReader(data), false, cs.sess.sendBlock); err != nil {
		t.Fatal(err)
	}
	check("to-host.bin")
}

// Dragging a file off the edge and letting go on the other screen sends it, in both directions.
func TestDragFileAcrossEdge(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetMemory()
	var revealed atomic.Int32
	revealHook = func(string) { revealed.Add(1) }
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
			for _, r := range pairList() {
				pairDecide(r.Name, true)
			}
		}
	}()
	host, cl := &Engine{}, &Engine{}
	if err := host.Start(Config{Role: "host", Pass: "secret", Port: 24813, Name: "H"}); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	if err := cl.Start(Config{Role: "client", Peer: "127.0.0.1", Pass: "secret", Port: 24813, Name: "C"}); err != nil {
		t.Fatal(err)
	}
	defer cl.Stop()
	hs := curHost.Load()
	waitFor(t, "peer", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.peers["C"] != nil && hs.peers["C"].ready })
	waitFor(t, "paired", func() bool { c := curClient.Load(); return c != nil && c.paired.Load() })
	active := func() string { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active }
	src := filepath.Join(home, "report.txt")
	os.WriteFile(src, []byte("hello across screens"), 0o644)
	dst := func(n string) string { return filepath.Join(downloadDir(), n) }
	has := func(n string) func() bool {
		return func() bool { b, err := os.ReadFile(dst(n)); return err == nil && string(b) == "hello across screens" }
	}

	// host -> client
	capButton(0, true)
	fakeDrag.Store([]string{src})
	capMove(999, 400, 5, 0)
	waitFor(t, "active C", func() bool { return active() == "C" })
	waitFor(t, "drag seen", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.drag != nil })
	capButton(0, false)
	waitFor(t, "file on client", has("report.txt"))
	if revealed.Load() != 1 {
		t.Fatalf("dropped file should be revealed once, got %d", revealed.Load())
	}

	// client -> host (cursor is on the client now)
	capButton(0, true)
	time.Sleep(150 * time.Millisecond)
	capMove(0, 0, -5000, 0)
	waitFor(t, "back on host", func() bool { return active() == hostName })
	waitFor(t, "drag from client", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.drag != nil && hs.drag.from == "C" })
	capButton(0, false)
	waitFor(t, "file on host", has("report (1).txt"))

	// no file drag: nothing is sent
	fakeDrag.Store([]string(nil))
	before := len(xferList())
	capButton(0, true)
	time.Sleep(500 * time.Millisecond) // the host ignores edges just after a return
	capMove(999, 400, 5, 0)
	waitFor(t, "active C again", func() bool { return active() == "C" })
	time.Sleep(150 * time.Millisecond)
	capButton(0, false)
	time.Sleep(150 * time.Millisecond)
	if len(xferList()) != before {
		t.Fatal("a normal mouse drag must not send anything")
	}
}

// The bug from real use: the host sent the cursor to a client still waiting for approval, and the mouse got stuck.
func TestCursorWaitsForClientApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	resetMemory() // a fresh install: nothing approved yet
	stop := make(chan struct{})
	defer close(stop)
	var approveClient atomic.Bool
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
			for _, r := range pairList() {
				if r.Side == "host" || approveClient.Load() {
					pairDecide(r.Name, true)
				}
			}
		}
	}()
	host, cl := &Engine{}, &Engine{}
	if err := host.Start(Config{Role: "host", Pass: "secret", Port: 24814, Name: "H"}); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	if err := cl.Start(Config{Role: "client", Peer: "127.0.0.1", Pass: "secret", Port: 24814, Name: "C"}); err != nil {
		t.Fatal(err)
	}
	defer cl.Stop()
	hs := curHost.Load()
	active := func() string { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active }
	waitFor(t, "peer", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.peers["C"] != nil })
	time.Sleep(300 * time.Millisecond)
	if capMove(999, 400, 5, 0) || active() != hostName {
		t.Fatal("cursor must stay on the host until the client approved")
	}
	approveClient.Store(true)
	waitFor(t, "ready", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.peers["C"].ready })
	capMove(999, 400, 5, 0)
	waitFor(t, "crossed", func() bool { return active() == "C" })
	waitFor(t, "layout reaches client", func() bool { s, _ := remoteLayout.Load().(string); return s != "" })

	// If the client ever misses "enter", the host gets the cursor back instead of staying stuck.
	cs := curClient.Load()
	time.Sleep(50 * time.Millisecond)
	hs.mu.Lock()
	pe := hs.peers["C"]
	hs.mu.Unlock()
	pe.sess.send(Msg{T: "leave"})
	time.Sleep(700 * time.Millisecond)
	_ = cs
	capMove(0, 0, 1, 0)
	waitFor(t, "cursor recovered", func() bool { return active() == hostName })
}

// If the computer the cursor is on stops answering, the cursor comes home within ~2 seconds.
func TestCursorComesHomeWhenPeerGoesSilent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
			for _, r := range pairList() {
				pairDecide(r.Name, true)
			}
		}
	}()
	host, cl := &Engine{}, &Engine{}
	if err := host.Start(Config{Role: "host", Pass: "secret", Port: 24815, Name: "H"}); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	if err := cl.Start(Config{Role: "client", Peer: "127.0.0.1", Pass: "secret", Port: 24815, Name: "C"}); err != nil {
		t.Fatal(err)
	}
	hs := curHost.Load()
	active := func() string { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active }
	waitFor(t, "ready", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); p := hs.peers["C"]; return p != nil && p.ready })
	capMove(999, 400, 5, 0)
	waitFor(t, "on C", func() bool { return active() == "C" })
	// simulate the network going silent: the client stops sending anything
	hs.mu.Lock()
	hs.peers["C"].lastSeen.Store(time.Now().Add(-3 * time.Second).UnixNano())
	hs.mu.Unlock()
	cs := curClient.Load()
	cs.sess.close()
	cl.Stop()
	waitFor(t, "cursor home", func() bool { return active() == hostName })
}

// resetMemory forgets settings kept in memory by an earlier test (pairings, layout, sizes).
func resetMemory() {
	cfgMu.Lock()
	appCfg = Config{}
	cfgMu.Unlock()
	scr.Lock()
	scr.m = map[string][2]int{}
	scr.Unlock()
}
