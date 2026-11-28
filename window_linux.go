package main

import "os/exec"

// runWindow opens the UI as an app window in Chrome/Chromium/Edge when available, otherwise in
// the default browser. (The page runs on 127.0.0.1, so camera access works there.)
func runWindow(url string) {
	for _, b := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
		if p, err := exec.LookPath(b); err == nil {
			if exec.Command(p, "--app="+url, "--window-size=1060,820").Start() == nil {
				return
			}
		}
	}
	openBrowser(url)
}
