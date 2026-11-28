package main

import (
	"fmt"
	"testing"
	"time"
)

// Switching whose keyboard & mouse are used, again and again, from either computer, must never
// leave the computers unlinked: they stay connected until Disconnect is pressed.
func TestLinkSwitchKeyboardBackAndForth(t *testing.T) {
	if testing.Short() {
		t.Skip("starts two app processes")
	}
	a := newChild(t, "Alpha", "127.0.0.1:26211", "127.0.0.1:26212", "26311")
	b := newChild(t, "Beta", "127.0.0.1:26212", "127.0.0.1:26211", "26312")
	logs := func() {
		for _, c := range []*child{a, b} {
			if l, ok := c.state(t)["logs"].([]any); ok {
				t.Logf("--- %s", c.name)
				for _, x := range l {
					t.Logf("  %v", x)
				}
			}
		}
	}
	waitLong(t, "first link", 40*time.Second, func() bool {
		a.approveAll(t)
		b.approveAll(t)
		return a.linked(t) && b.linked(t)
	})
	byName := map[string]*child{"Alpha": a, "Beta": b}
	// who clicks, and whose keyboard they choose. Clicking on the client for itself is the case
	// that used to leave both computers waiting as hosts.
	steps := [][2]string{
		{"Alpha", "Beta"},  // host gives it away
		{"Alpha", "Alpha"}, // client takes it back
		{"Alpha", "Beta"},
		{"Beta", "Alpha"}, // host (Beta) gives it away
		{"Beta", "Beta"},  // client takes it back
		{"Beta", "Alpha"},
		{"Alpha", "Beta"},
		{"Alpha", "Alpha"},
	}
	for i, s := range steps {
		clicker, kbd := byName[s[0]], byName[s[1]]
		other := a
		if kbd == a {
			other = b
		}
		clicker.post(t, "shared", fmt.Sprintf(`{"kbdFrom":%q}`, s[1]))
		end := time.Now().Add(20 * time.Second)
		for !(kbd.mode(t) == "host" && other.mode(t) == "client" && a.linked(t) && b.linked(t)) {
			if time.Now().After(end) {
				logs()
				t.Fatalf("switch %d (%s chose %s): not linked again; Alpha %q Beta %q", i+1, s[0], s[1], a.mode(t), b.mode(t))
			}
			if a.approveAll(t)+b.approveAll(t) > 0 {
				t.Fatalf("switch %d asked for approval again", i+1)
			}
			time.Sleep(150 * time.Millisecond)
		}
		t.Logf("switch %d ok: %s chose %s", i+1, s[0], s[1])
	}
}

// Two computers that each believe their own keyboard is in use (an update was missed, as in
// 2.1.0) must still find each other and agree, instead of both waiting forever.
func TestLinkRecoversWhenBothThinkTheyLead(t *testing.T) {
	if testing.Short() {
		t.Skip("starts two app processes")
	}
	trust := func(own string, v int64) func(*Config) {
		return func(c *Config) { c.Shared = Shared{V: v, KbdFrom: own} }
	}
	a := newChild(t, "Alpha", "127.0.0.1:26221", "127.0.0.1:26222", "26321", trust("Alpha", 100))
	b := newChild(t, "Beta", "127.0.0.1:26222", "127.0.0.1:26221", "26322", trust("Beta", 200))
	waitLong(t, "linked although both thought they lead", 60*time.Second, func() bool {
		a.approveAll(t)
		b.approveAll(t)
		return a.linked(t) && b.linked(t)
	})
	// Beta's choice is newer, so Beta's keyboard wins.
	waitLong(t, "newest choice wins", 30*time.Second, func() bool {
		return b.mode(t) == "host" && a.mode(t) == "client" && a.linked(t) && b.linked(t)
	})
}
