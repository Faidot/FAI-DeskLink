package main

// One-click VB-CABLE install (Windows). VB-CABLE (www.vb-cable.com, by VB-Audio) is the virtual
// microphone cable a shared microphone plays into, so any app on this PC can use it. It is not
// shipped inside FAI DeskLink: with the user's OK it is downloaded from VB-Audio's own site, its
// setup is checked to be signed by VB-Audio, and Windows asks for administrator approval to
// install the driver. VB-CABLE is a donationware, all participations are welcome.

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

const vbCableCredit = "VB-CABLE is made by VB-Audio (www.vb-cable.com). VB-CABLE is a donationware, all participations are welcome."
const vbCablePage = "https://vb-audio.com/Cable/"

// newest first; VB-Audio keeps older packs online
var vbCablePacks = []string{
	"https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack46.zip",
	"https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack45.zip",
}

var vbc struct {
	sync.Mutex
	stage string // "" | download | install | done | failed
	err   string
}

func vbCableSet(stage, err string) {
	vbc.Lock()
	vbc.stage, vbc.err = stage, err
	vbc.Unlock()
}

func vbCableState() map[string]any {
	vbc.Lock()
	defer vbc.Unlock()
	return map[string]any{"store": storeBuild, "supported": vbCableSupported, "present": vbCablePresent(), "stage": vbc.stage, "err": vbc.err, "credit": vbCableCredit}
}

// vbCablePresent: is a VB-CABLE playback side ("CABLE Input") there to play the shared mic into?
func vbCablePresent() bool {
	_, outs := devices()
	for _, d := range outs {
		if containsFold(d.Name, "CABLE Input") || containsFold(d.Name, "VB-Audio") {
			return true
		}
	}
	return false
}

// startVBCableInstall runs the install in the background; the window follows vbCableState.
func startVBCableInstall() {
	vbc.Lock()
	if vbc.stage == "download" || vbc.stage == "install" {
		vbc.Unlock()
		return
	}
	vbc.stage, vbc.err = "download", ""
	vbc.Unlock()
	go func() {
		if err := installVBCable(); err != nil {
			eng.logf("VB-CABLE was not installed: %v", err)
			vbCableSet("failed", err.Error())
			return
		}
		devCache.Lock()
		devCache.at = time.Time{} // list the new devices now
		devCache.Unlock()
		restartPlayers()
		eng.logf("VB-CABLE installed. " + vbCableCredit)
		vbCableSet("done", "")
	}()
}

func registerVBCableAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/vbcable", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			switch r.URL.Query().Get("do") {
			case "install":
				if !vbCableSupported {
					http.Error(w, "VB-CABLE is for Windows", 400)
					return
				}
				if storeBuild { // the Store copy does not install other software: the user gets it from VB-Audio
					openBrowser(vbCablePage)
					break
				}
				startVBCableInstall()
			case "page":
				openBrowser(vbCablePage)
			}
		}
		json.NewEncoder(w).Encode(vbCableState())
	}))
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// cleanRel keeps a zip entry's folders relative and inside the extraction folder.
func cleanRel(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	var parts []string
	for _, p := range strings.Split(n, "/") {
		if p == "" || p == "." || p == ".." || strings.Contains(p, ":") {
			continue
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "/")
}
