package main

import "testing"

func TestMicSinkNeverDefaultsToSpeakers(t *testing.T) {
	outs := []audioDev{{ID: "spk", Name: "MacBook Pro Speakers"}, {ID: "cab", Name: "CABLE Input (VB-Audio Virtual Cable)"}}
	if id, _, ok := micSink(MediaCfg{}, outs); !ok || id != "cab" {
		t.Fatalf("auto should pick the virtual cable, got %q %v", id, ok)
	}
	if _, _, ok := micSink(MediaCfg{}, outs[:1]); ok {
		t.Fatal("without a virtual microphone the received mic must not play anywhere (it echoes on speakers)")
	}
	if id, n, ok := micSink(MediaCfg{MicOut: "speakers", OutDev: "spk"}, outs); !ok || id != "spk" || n != "speakers" {
		t.Fatalf("speakers chosen: %q %q %v", id, n, ok)
	}
	if _, _, ok := micSink(MediaCfg{MicOut: "off"}, outs); ok {
		t.Fatal("off must play nowhere")
	}
	if id, _, ok := micSink(MediaCfg{MicOut: "spk"}, outs); !ok || id != "spk" {
		t.Fatal("an explicitly chosen device must be used")
	}
	if _, _, ok := micSink(MediaCfg{MicOut: "gone"}, outs); ok {
		t.Fatal("a device that is no longer there must not fall back to the speakers")
	}
	if id, _, ok := micSink(MediaCfg{}, []audioDev{{ID: "x", Name: "BlackHole 2ch"}}); !ok || id != "x" {
		t.Fatal("BlackHole should be found on a Mac")
	}
}

func TestMeetingToggleRemembersAndRestores(t *testing.T) {
	tmp := t.TempDir() // meetingToggle saves the config: keep it away from the real one
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("APPDATA", tmp)
	cfgMu.Lock()
	oldCfg := appCfg
	appCfg.Shared = Shared{V: 1, MicFrom: "MacBook", SoundTo: "MacBook", CamFrom: "MacBook", KbdFrom: "PC"}
	appCfg.Media.Meet = Meeting{}
	cfgMu.Unlock()
	t.Cleanup(func() { cfgMu.Lock(); appCfg = oldCfg; cfgMu.Unlock() })
	if meetingToggle() {
		t.Fatal("first press should turn the meeting devices off")
	}
	sh := sharedNow()
	if meetingOn(sh) || sh.KbdFrom != "PC" {
		t.Fatalf("off: %+v", sh)
	}
	if !meetingToggle() {
		t.Fatal("second press should turn them back on")
	}
	sh = sharedNow()
	if sh.MicFrom != "MacBook" || sh.SoundTo != "MacBook" || sh.CamFrom != "MacBook" || sh.KbdFrom != "PC" {
		t.Fatalf("restored: %+v", sh)
	}
}
