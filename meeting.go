package main

import (
	"net/http"
	"time"
)

// ---------------------------------------------------------------- meeting shortcut
//
// Ctrl+Alt+Shift+M (or the button in Sound & Camera) switches "use that computer's microphone,
// speakers and camera" off, and the next press switches the same choice back on. Off means
// nobody's microphone or camera is sent and every computer plays its own sound, so the
// microphone and camera are not in use between meetings.

// meetingOn reports whether any shared microphone, speakers or camera is in use.
func meetingOn(sh Shared) bool { return sh.MicFrom != "" || sh.SoundTo != "" || sh.CamFrom != "" }

// meetingToggle flips the meeting devices and tells every linked computer. It returns the new state.
func meetingToggle() bool {
	sh := sharedNow()
	on := meetingOn(sh)
	cfgMu.Lock()
	if on {
		appCfg.Media.Meet = Meeting{MicFrom: sh.MicFrom, SoundTo: sh.SoundTo, CamFrom: sh.CamFrom}
		sh.MicFrom, sh.SoundTo, sh.CamFrom = "", "", ""
	} else {
		m := appCfg.Media.Meet
		sh.MicFrom, sh.SoundTo, sh.CamFrom = m.MicFrom, m.SoundTo, m.CamFrom
	}
	saveConfig(appCfg)
	cfgMu.Unlock()
	if !on && !meetingOn(sh) {
		eng.logf("Meeting shortcut: choose whose microphone, speakers or camera to use in Sound & Camera first")
		return false
	}
	sh.V = time.Now().UnixNano()
	if old := sharedNow().V; sh.V <= old {
		sh.V = old + 1
	}
	sharedStore(sh)
	sharedBroadcast()
	go mediaTick()
	if on {
		eng.logf("Meeting devices off: microphone, speakers and camera are back on each computer")
	} else {
		eng.logf("Meeting devices on: microphone %s, speakers %s, camera %s", orNone(sh.MicFrom), orNone(sh.SoundTo), orNone(sh.CamFrom))
	}
	return !on
}

func orNone(s string) string {
	if s == "" {
		return "not shared"
	}
	return s
}

func registerMeetingAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/meeting", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST only", 405)
			return
		}
		if meetingToggle() {
			w.Write([]byte("on"))
		} else {
			w.Write([]byte("off"))
		}
	}))
}
