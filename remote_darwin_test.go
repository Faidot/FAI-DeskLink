package main

import (
	"testing"
	"time"
)

// The Mac host must detach and hide its own pointer while it controls another computer.
func TestMacRemoteDetachesPointer(t *testing.T) {
	m := newPlatform().(*macPlat)
	if cgDisplayHideCursor == nil || cgsSetConnProp == nil || cgsDefaultConn == nil || cfStringCreate == nil || cfBoolTrue == 0 {
		t.Fatalf("pointer hide functions missing: hide=%v prop=%v conn=%v str=%v true=%v",
			cgDisplayHideCursor != nil, cgsSetConnProp != nil, cgsDefaultConn != nil, cfStringCreate != nil, cfBoolTrue != 0)
	}
	before := macCursor()
	m.SetRemote(true)
	if !m.remote || !m.hidden {
		t.Fatalf("remote=%v hidden=%v, want both true", m.remote, m.hidden)
	}
	time.Sleep(300 * time.Millisecond)
	m.keepParked(cgPoint{before.X + 50, before.Y})
	m.SetRemote(false)
	if m.remote || m.hidden {
		t.Fatalf("after return remote=%v hidden=%v, want both false", m.remote, m.hidden)
	}
	t.Logf("parked at %.0f,%.0f, hidden and shown again", before.X, before.Y)
}
