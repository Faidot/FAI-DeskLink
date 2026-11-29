package main

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var appBrowsers = []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"}

// appBrowser is the Chrome-type browser that shows the DeskLink window ("" = none, the default
// browser is used).
func appBrowser() string {
	for _, b := range appBrowsers {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

// browserProfile is DeskLink's own browser profile, so the camera and microphone choice for the
// DeskLink page is ours and is never mixed up with the person's normal browsing. A Snap browser
// (Ubuntu's Chromium) may only write under ~/snap/<name>/.
func browserProfile(browser string) string {
	if strings.HasPrefix(browser, "/snap/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, "snap", filepath.Base(browser), "common", "fai-desklink-window")
		}
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "KMShare", "window")
}

// allowMedia marks camera and microphone as allowed for the DeskLink page (and only that page) in
// the profile, so pressing "Share my camera" never stops at a permission bubble that was missed
// or answered "Block" once. Chrome reads this when it starts.
func allowMedia(profile, page string) error {
	u, err := url.Parse(page)
	if err != nil || u.Host == "" {
		return err
	}
	origin := u.Scheme + "://" + u.Host + ",*"
	p := filepath.Join(profile, "Default", "Preferences")
	prefs := map[string]any{}
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &prefs)
	}
	obj := func(m map[string]any, k string) map[string]any {
		if v, ok := m[k].(map[string]any); ok {
			return v
		}
		v := map[string]any{}
		m[k] = v
		return v
	}
	ex := obj(obj(obj(prefs, "profile"), "content_settings"), "exceptions")
	changed := false
	for _, kind := range []string{"media_stream_camera", "media_stream_mic"} {
		k := obj(ex, kind)
		if e, ok := k[origin].(map[string]any); ok && e["setting"] == float64(1) {
			continue
		}
		k[origin] = map[string]any{"setting": 1}
		changed = true
	}
	if !changed {
		return nil
	}
	b, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".fai-tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// runWindow opens the UI as an app window in Chrome/Chromium/Edge when available, otherwise in
// the default browser. (The page runs on 127.0.0.1, so camera access works there.)
func runWindow(page string) {
	if b := appBrowser(); b != "" {
		args := []string{"--app=" + page, "--window-size=1180,760"}
		if prof := browserProfile(b); prof != "" && allowMedia(prof, page) == nil {
			args = append(args, "--user-data-dir="+prof, "--no-first-run", "--no-default-browser-check")
		}
		if exec.Command(b, args...).Start() == nil {
			return
		}
	}
	openBrowser(page)
}
