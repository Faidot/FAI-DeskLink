package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllowMediaKeepsOtherPrefsAndFixesBlock(t *testing.T) {
	prof := t.TempDir()
	if d := os.Getenv("FDL_PROFILE"); d != "" { // lets a browser check reuse the written profile
		prof = d
	}
	p := filepath.Join(prof, "Default", "Preferences")
	os.MkdirAll(filepath.Dir(p), 0o700)
	// a profile where the camera was blocked once, plus an unrelated setting
	os.WriteFile(p, []byte(`{"browser":{"x":1},"profile":{"content_settings":{"exceptions":{"media_stream_camera":{"http://127.0.0.1:24801,*":{"setting":2}}}}}}`), 0o600)
	page := "http://127.0.0.1:24801/"
	if u := os.Getenv("FDL_PAGE"); u != "" {
		page = u
	}
	if err := allowMedia(prof, page); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	b, _ := os.ReadFile(p)
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["browser"].(map[string]any)["x"] != float64(1) {
		t.Fatal("lost an unrelated setting")
	}
	ex := m["profile"].(map[string]any)["content_settings"].(map[string]any)["exceptions"].(map[string]any)
	for _, k := range []string{"media_stream_camera", "media_stream_mic"} {
		origin := strings.TrimSuffix(page, "/") + ",*"
		if ex[k].(map[string]any)[origin].(map[string]any)["setting"] != float64(1) {
			t.Fatalf("%s not allowed: %v", k, ex[k])
		}
	}
}

func TestInputAccessScriptQuotesUser(t *testing.T) {
	s := inputAccessScript("o'brien")
	if want := `'o'\''brien'`; !strings.Contains(s, want) {
		t.Fatalf("user name not quoted for sh: %s", s)
	}
}

func TestClipboardAvoidsWlPasteWhenXWaylandIsThere(t *testing.T) {
	bin := t.TempDir()
	for _, n := range []string{"xclip", "wl-paste", "wl-copy"} {
		os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\n"), 0o755)
	}
	t.Setenv("PATH", bin)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", ":0")
	if g, _ := clipCmds(); g == nil || g[0] != "xclip" {
		t.Fatalf("Wayland with XWayland: want xclip, got %v", g)
	}
	os.Remove(filepath.Join(bin, "xclip"))
	if g, _ := clipCmds(); g != nil {
		t.Fatalf("XWayland without xclip must not poll wl-paste (dock flicker on GNOME), got %v", g)
	}
	t.Setenv("DISPLAY", "")
	if g, _ := clipCmds(); g == nil || g[0] != "wl-paste" {
		t.Fatalf("Wayland without X: want wl-paste, got %v", g)
	}
}
