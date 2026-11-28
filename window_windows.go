package main

import (
	"os"
	"path/filepath"

	"github.com/jchv/go-webview2"
)

// runWindow shows the UI in a native window (Edge WebView2, built into Windows 10/11).
func runWindow(url string) {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus:     true,
		DataPath:      filepath.Join(os.Getenv("LOCALAPPDATA"), "KMShare", "webview"),
		WindowOptions: webview2.WindowOptions{IconId: 1, Title: "FAI DeskLink", Width: 1180, Height: 760, Center: true},
	})
	if w == nil { // WebView2 runtime missing: fall back to the browser
		openBrowser(url)
		select {}
	}
	defer w.Destroy()
	w.Navigate(url)
	w.Run()
}
