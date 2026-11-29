package main

import (
	"sync"
	"time"
)

// ---------------------------------------------------------------- on-demand microphone and camera
//
// The computer whose microphone or camera is shared keeps it switched off until another computer
// actually needs it, like a plug-in webcam: its light and the microphone indicator stay off
// between uses. Each computer that uses the shared microphone or camera sends a small "dm"
// (demand) message every second while something there is using it:
//
//   - microphone: an app (Meet, Zoom, Discord, OBS, a recorder…) is recording from the virtual
//     microphone that the shared microphone plays into (VB-CABLE "CABLE Output" on Windows, the
//     FAI DeskLink virtual microphone on Linux). Where that cannot be seen (macOS, or a device
//     picked by hand) it is always asked for, as before.
//   - camera: this window is showing that computer's camera, or an app on this PC is streaming
//     from the FAI DeskLink Camera (Windows 11, see vcam.go).
//
// MediaCfg.Always asks all the time instead (quicker to start, but the light stays on).
// The sharing computer switches the device on while asks keep coming, and off a few seconds
// after they stop.

const demandFor = 4 * time.Second

var dem = struct {
	sync.Mutex
	asked  map[string]time.Time // kind ("mic"/"cam") -> last time another computer asked for mine
	viewed map[string]time.Time // computer -> last time this window showed its camera
	needs  map[string]bool      // kind -> this computer asked for it on the last tick (for the window)
}{asked: map[string]time.Time{}, viewed: map[string]time.Time{}, needs: map[string]bool{}}

// virtualMicInUse reports whether some app records from the virtual microphone right now.
// known=false: this computer cannot tell (then the microphone is always asked for).
var virtualMicInUse = vmicInUse

// demandRecv stores an ask from another computer.
func demandRecv(m Msg) {
	if m.S != "mic" && m.S != "cam" {
		return
	}
	if m.Q != "" && m.Q != myName() {
		return
	}
	dem.Lock()
	dem.asked[m.S] = time.Now()
	dem.Unlock()
}

// demanded: does another computer need my microphone / camera now?
func demanded(kind string) bool {
	dem.Lock()
	defer dem.Unlock()
	return time.Since(dem.asked[kind]) < demandFor
}

// camViewed is called while this window shows the camera of computer from.
func camViewed(from string) {
	dem.Lock()
	dem.viewed[from] = time.Now()
	dem.Unlock()
}

// micNeeded: should this computer ask for the shared microphone now?
func micNeeded(cfg MediaCfg) bool {
	_, outs := devices()
	if _, _, ok := micSink(cfg, outs); !ok {
		return false // it would not be played anywhere
	}
	if cfg.Always || cfg.MicOut != "" { // "speakers" or a device picked by hand: cannot tell
		return true
	}
	inUse, known := virtualMicInUse()
	return inUse || !known
}

func camNeeded(cfg MediaCfg, from string) bool {
	if cfg.Always || vcamInUse() {
		return true
	}
	dem.Lock()
	defer dem.Unlock()
	return time.Since(dem.viewed[from]) < demandFor
}

// demandTick asks for the shared microphone and camera when something here uses them.
func demandTick(cfg MediaCfg, sh Shared, me string, linked bool) {
	mic := linked && sh.MicFrom != "" && sh.MicFrom != me && micNeeded(cfg)
	cam := linked && sh.CamFrom != "" && sh.CamFrom != me && camNeeded(cfg, sh.CamFrom)
	if mic {
		mediaSend(Msg{T: "dm", S: "mic", Q: sh.MicFrom, R: me})
	}
	if cam {
		mediaSend(Msg{T: "dm", S: "cam", Q: sh.CamFrom, R: me})
	}
	asked := sh.CamFrom != "" && sh.CamFrom == me && demanded("cam")
	dem.Lock()
	if asked != dem.needs["camAsked"] {
		if asked {
			eng.logf("Another computer is using this computer's camera: it switches on")
		} else if sh.CamFrom == me {
			eng.logf("No other computer uses this computer's camera now: it switches off")
		}
		dem.needs["camAsked"] = asked
	}
	if mic != dem.needs["mic"] {
		if mic {
			eng.logf("An app here is using the microphone of %s: asking for it", sh.MicFrom)
		} else if sh.MicFrom != "" && sh.MicFrom != me {
			eng.logf("Nothing here uses the microphone of %s now: it switches off", sh.MicFrom)
		}
	}
	dem.needs["mic"], dem.needs["cam"] = mic, cam
	dem.Unlock()
}

// camWanted tells the window whether to switch this computer's camera on.
func camWanted() bool {
	sh := sharedNow()
	return sh.CamFrom != "" && sh.CamFrom == myName() && demanded("cam")
}

// demandState is shown in the window.
func demandState() map[string]any {
	sh, me := sharedNow(), myName()
	dem.Lock()
	defer dem.Unlock()
	return map[string]any{
		"micAsked": sh.MicFrom == me && time.Since(dem.asked["mic"]) < demandFor, // someone uses my mic
		"camAsked": sh.CamFrom == me && time.Since(dem.asked["cam"]) < demandFor,
		"micNeed":  dem.needs["mic"], // something here uses the other computer's mic
		"camNeed":  dem.needs["cam"],
	}
}
