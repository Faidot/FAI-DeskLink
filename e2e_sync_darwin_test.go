//go:build e2e

package main

import (
	"testing"
	"time"
)

// The Mac's own mouse is used while the PC controls it: the next PC movement must continue
// from where the pointer really is, not jump back.
func TestE2EMacClientFollowsLocalMouse(t *testing.T) {
	old := plat
	m := newPlatform()
	plat = m
	defer func() { plat = old }()
	start := m.(*macPlat).CursorPos
	sx, sy := start()
	defer m.SetCursor(sx, sy)
	c := &clientState{keys: map[int]bool{}, btns: map[int]bool{}, mask: ""}
	c.activate("right", 0.5, "")
	time.Sleep(100 * time.Millisecond)
	c.move(50, 0)
	ex, ey := c.vx, c.vy
	time.Sleep(100 * time.Millisecond)
	m.SetCursor(int(ex)+400, int(ey)+200) // "the Mac's own mouse" moved the pointer
	time.Sleep(250 * time.Millisecond)
	c.move(10, 0)
	time.Sleep(100 * time.Millisecond)
	x, y := m.(*macPlat).CursorPos()
	t.Logf("before local move (%.0f,%.0f), local move to (%.0f,%.0f), after PC move pointer at (%d,%d)", ex, ey, ex+400, ey+200, x, y)
	if abs(float64(x)-(ex+410)) > 3 || abs(float64(y)-(ey+200)) > 3 {
		t.Fatalf("pointer jumped back: at (%d,%d), want about (%.0f,%.0f)", x, y, ex+410, ey+200)
	}
}
