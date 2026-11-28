package main

import (
	"bytes"
	"net"
	"os"
	"testing"
	"time"
)

func TestMapEdgeUsesRealSizes(t *testing.T) {
	scrSet(hostName, 1000, 800)
	scrSet("S", 1000, 400)
	h := &hostState{layout: []Cell{{Name: hostName, X: 2, Y: 1}, {Name: "S", X: 3, Y: 1}}}
	if q, ok := h.mapEdge(hostName, "S", "right", 0.5); !ok || q < 0.49 || q > 0.51 {
		t.Fatalf("centre should map to centre, got %v %v", q, ok)
	}
	if q, ok := h.mapEdge(hostName, "S", "right", 0.1); ok || q != 0 {
		t.Fatalf("above the small screen: should land on its top corner, got %v %v", q, ok)
	}
	h.layout[1].Oy = -200 // slide the small screen up so its top lines up with the host's top
	if q, ok := h.mapEdge(hostName, "S", "right", 0.1); !ok || q < 0.1 || q > 0.3 {
		t.Fatalf("after aligning to top, 10%% down should be inside, got %v %v", q, ok)
	}
}

func TestFileTransfer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	data := bytes.Repeat([]byte("kmshare"), 100000)
	err := sendFile("A", "B", "note.txt", int64(len(data)), bytes.NewReader(data), false, func(m Msg) bool { m.R = "A"; fileMsg(m); return true })
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(downloadDir() + "/note.txt")
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("file mismatch: %v (%d bytes)", err, len(got))
	}
}

func TestVersionCompare(t *testing.T) {
	if !newerVer("1.10.0", "1.9.9") || newerVer("1.5.0", "1.5.0") || newerVer("1.4", "1.5.0") {
		t.Fatal("version compare wrong")
	}
}

// A dead connection must never make the keyboard/mouse hooks wait.
func TestSendNeverBlocks(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	s := &session{sc: &secureConn{c: a}, out: make(chan Msg, 4), done: make(chan struct{})} // no writer: queue fills up
	start := time.Now()
	for i := 0; i < 50; i++ {
		s.send(Msg{T: "key", C: 1, D: true})
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("send blocked for %v", time.Since(start))
	}
	select {
	case <-s.done:
	case <-time.After(time.Second):
		t.Fatal("a full queue should close the dead connection")
	}
}
