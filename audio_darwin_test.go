package main

import (
	"testing"
	"time"
)

// Real CoreAudio on this Mac: lists devices and plays silence (nothing audible).
// The microphone is only opened when this process is already allowed to use it.
func TestMacAudioDevicesAndSilentPlayback(t *testing.T) {
	if audioErr != nil {
		t.Fatal(audioErr)
	}
	ins, outs := audio.inputs(), audio.outputs()
	t.Logf("inputs: %v", ins)
	t.Logf("outputs: %v", outs)
	if len(outs) == 0 {
		t.Fatal("no output devices found")
	}
	o, err := audio.play("")
	if err != nil {
		t.Fatal(err)
	}
	q := o.(macOut).s.queue
	for i := 0; i < 10; i++ {
		o.Write(make([]byte, aBytes))
	}
	deadline := time.Now().Add(2 * time.Second)
	for q.size() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if q.size() > 0 {
		t.Fatalf("speaker did not consume sound: %d bytes left", q.size())
	}
	o.Close()
	// chosen device by id
	o2, err := audio.play(outs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	o2.Close()
	if _, err := audio.capture("", true, func([]byte) {}); err == nil {
		t.Fatal("Mac should ask for a loopback device for computer sound")
	}
	if avStatus("soun") != 3 {
		t.Log("microphone not allowed for this test process: skipping capture")
		return
	}
	got := make(chan int, 100)
	stop, err := audio.capture("", false, func(b []byte) { got <- len(b) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	select {
	case n := <-got:
		if n != aBytes {
			t.Fatalf("frame size %d", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no microphone frames")
	}
}
