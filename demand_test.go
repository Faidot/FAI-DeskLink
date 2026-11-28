package main

import (
	"sync"
	"testing"
	"time"
)

func stubVmic(t *testing.T, inUse, known bool) {
	old := virtualMicInUse
	virtualMicInUse = func() (bool, bool) { return inUse, known }
	t.Cleanup(func() { virtualMicInUse = old })
}

func resetDemand(t *testing.T) {
	clear := func() {
		dem.Lock()
		dem.asked, dem.viewed, dem.needs = map[string]time.Time{}, map[string]time.Time{}, map[string]bool{}
		dem.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

// The computer using the shared microphone asks for it only while an app there records from the
// virtual microphone (or always, when it cannot tell or the user wants it always on).
func TestMicAskedOnlyWhileAnAppUsesIt(t *testing.T) {
	useFakeAudio(t)
	resetDemand(t)
	var mu sync.Mutex
	var sent []Msg
	oldSend := mediaSend
	mediaSend = func(m Msg) { mu.Lock(); sent = append(sent, m); mu.Unlock() }
	t.Cleanup(func() { mediaSend = oldSend })
	asks := func() int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, m := range sent {
			if m.T == "dm" && m.S == "mic" && m.Q == "MacBook" {
				n++
			}
		}
		sent = nil
		return n
	}
	sh := Shared{MicFrom: "MacBook"}

	stubVmic(t, false, true) // nothing records from CABLE Output
	demandTick(MediaCfg{}, sh, "PC", true)
	if asks() != 0 {
		t.Fatal("asked for the microphone while no app uses it")
	}
	stubVmic(t, true, true) // Meet / Camera app / OBS opened the microphone
	demandTick(MediaCfg{}, sh, "PC", true)
	if asks() != 1 || !demandState()["micNeed"].(bool) {
		t.Fatal("did not ask while an app uses the microphone")
	}
	stubVmic(t, false, false) // cannot tell (macOS): ask, as before
	demandTick(MediaCfg{}, sh, "PC", true)
	if asks() != 1 {
		t.Fatal("must ask when it cannot tell")
	}
	stubVmic(t, false, true)
	demandTick(MediaCfg{Always: true}, sh, "PC", true)
	if asks() != 1 {
		t.Fatal("Always must keep asking")
	}
	demandTick(MediaCfg{MicOut: "off"}, sh, "PC", true)
	demandTick(MediaCfg{Always: true}, Shared{MicFrom: "PC"}, "PC", true) // my own microphone
	demandTick(MediaCfg{Always: true}, sh, "PC", false)                   // not linked
	if asks() != 0 {
		t.Fatal("asked although the microphone would not be used")
	}
}

// The sharing computer opens its microphone only while asked, and closes it soon after.
func TestSharedMicOpensOnDemand(t *testing.T) {
	fa := useFakeAudio(t)
	resetDemand(t)
	link(t, 26190, "darwin", "windows")
	cs := curClient.Load()
	waitFor(t, "client paired", func() bool { return cs.paired.Load() })
	me := myName()
	cfgMu.Lock()
	oldSh := appCfg.Shared
	appCfg.Shared = Shared{V: 1, MicFrom: me}
	cfgMu.Unlock()
	t.Cleanup(func() { cfgMu.Lock(); appCfg.Shared = oldSh; cfgMu.Unlock(); mediaTick() })
	stubVmic(t, false, true)

	setMedia(MediaCfg{})
	if fa.captures.Load() != 0 {
		t.Fatal("the shared microphone opened before anybody needed it")
	}
	demandRecv(Msg{T: "dm", S: "mic", Q: "someone else"})
	mediaTick()
	if fa.captures.Load() != 0 {
		t.Fatal("an ask for another computer's microphone opened mine")
	}
	cs.sess.send(Msg{T: "dm", S: "mic", Q: me, R: "PC"}) // over the link, as the PC sends it
	waitFor(t, "host gets the ask", func() bool { return demanded("mic") })
	mediaTick()
	if fa.captures.Load() != 1 || !demandState()["micAsked"].(bool) {
		t.Fatalf("asked, but the microphone did not open: %d", fa.captures.Load())
	}
	dem.Lock()
	dem.asked["mic"] = time.Now().Add(-demandFor - time.Second) // the app stopped recording
	dem.Unlock()
	mediaTick()
	if fa.captures.Load() != 0 {
		t.Fatal("the microphone stayed on after nobody needed it")
	}
}

// The camera is wanted only while another computer shows it.
func TestCameraOnDemand(t *testing.T) {
	resetDemand(t)
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	cfgMu.Lock()
	oldSh := appCfg.Shared
	cfgMu.Unlock()
	t.Cleanup(func() { cfgMu.Lock(); appCfg.Shared = oldSh; cfgMu.Unlock() })
	me := myName()
	cfgMu.Lock()
	appCfg.Shared = Shared{V: 1, CamFrom: me}
	cfgMu.Unlock()
	if camWanted() {
		t.Fatal("camera wanted before anybody shows it")
	}
	demandRecv(Msg{T: "dm", S: "cam", Q: me})
	if !camWanted() {
		t.Fatal("camera not wanted while another computer shows it")
	}
	if camNeeded(MediaCfg{}, "MacBook") {
		t.Fatal("this window does not show that camera")
	}
	camViewed("MacBook")
	if !camNeeded(MediaCfg{}, "MacBook") || !camNeeded(MediaCfg{Always: true}, "Other") {
		t.Fatal("showing the camera (or Always) must ask for it")
	}
}

func TestVBCableZipPathsStayInside(t *testing.T) {
	for in, want := range map[string]string{"../../evil.exe": "evil.exe", `C:\x\y.sys`: "x/y.sys", "VBCABLE/Setup.exe": "VBCABLE/Setup.exe", "./a/../b": "a/b"} {
		if got := cleanRel(in); got != want {
			t.Errorf("cleanRel(%q) = %q, want %q", in, got, want)
		}
	}
}
