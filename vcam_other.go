//go:build !windows

package main

import "errors"

// The FAI DeskLink Camera is a Windows 11 camera. macOS and Linux show the other computer's
// camera in the app window only.

func vcamPlatformState() map[string]any {
	return map[string]any{"supported": false, "why": "The FAI DeskLink Camera is for Windows 11."}
}
func vcamSync(MediaCfg)     {}
func startVcamInstall()     {}
func installVcam() error    { return errors.New("the FAI DeskLink Camera is for Windows 11") }
func uninstallVcam() error  { return nil }
func vcamInstalled() string { return "" }
