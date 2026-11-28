package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// "Add computer": two computers that have never met (different keys) find each other, the user
// approves the code once, and they link by themselves. Removing one unlinks them for good.
func TestAddComputerPairsAndLinks(t *testing.T) {
	if testing.Short() {
		t.Skip("starts two app processes")
	}
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26421", "KMSHARE_PAIRPEERS=127.0.0.1:26422"}
	a := newChild(t, "Alpha", "127.0.0.1:26401", "127.0.0.1:26402", "26411", func(c *Config) { c.Pass = "alpha-only-key" })
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26422", "KMSHARE_PAIRPEERS=127.0.0.1:26421"}
	b := newChild(t, "Beta", "127.0.0.1:26402", "127.0.0.1:26401", "26412", func(c *Config) { c.Pass = "beta-only-key" })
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
	defer func() {
		if t.Failed() {
			logs()
		}
	}()

	// 1. Alpha looks for computers and finds Beta
	var found []any
	waitLong(t, "Alpha finds Beta", 10*time.Second, func() bool {
		r, err := a.getAny("discover")
		found, _ = r.([]any)
		return err == nil && len(found) == 1
	})
	p := found[0].(map[string]any)
	if p["name"] != "Beta" || p["paired"] != false {
		t.Fatalf("found %v", p)
	}

	// 2. Alpha adds it; both show the same code; Beta allows it
	a.post(t, "add", fmt.Sprintf(`{"addr":%q}`, p["addr"]))
	var codeA, codeB, id string
	waitLong(t, "both show a code", 10*time.Second, func() bool {
		if ad, ok := a.state(t)["adding"].(map[string]any); ok {
			codeA, _ = ad["code"].(string)
		}
		if in, ok := b.state(t)["incoming"].([]any); ok && len(in) == 1 {
			r := in[0].(map[string]any)
			codeB, _ = r["code"].(string)
			id, _ = r["id"].(string)
		}
		return codeA != "" && codeB != ""
	})
	if codeA != codeB || len(strings.ReplaceAll(codeA, " ", "")) != 6 {
		t.Fatalf("codes differ: %q vs %q", codeA, codeB)
	}
	b.post(t, "add/answer", fmt.Sprintf(`{"id":%q,"ok":true}`, id))
	waitLong(t, "adding done", 10*time.Second, func() bool {
		ad, _ := a.state(t)["adding"].(map[string]any)
		return ad["state"] == "done"
	})

	// 3. they link without any further question
	waitLong(t, "linked after pairing", 40*time.Second, func() bool {
		if n := len(a.state(t)["pairing"].([]any)) + len(b.state(t)["pairing"].([]any)); n > 0 {
			t.Fatalf("asked again to approve after pairing")
		}
		return a.linked(t) && b.linked(t)
	})
	if a.state(t)["config"].(map[string]any)["pass"] != b.state(t)["config"].(map[string]any)["pass"] {
		t.Fatal("keys differ after pairing")
	}
	comps := func(c *child) []string {
		var out []string
		for _, x := range c.state(t)["computers"].([]any) {
			m := x.(map[string]any)
			out = append(out, fmt.Sprintf("%v:%v", m["name"], m["connected"]))
		}
		return out
	}
	if got := strings.Join(comps(a), ","); got != "Alpha:true,Beta:true" {
		t.Fatalf("Alpha's computers: %s", got)
	}

	// 4. after a restart of both they find each other again by themselves
	a.stop()
	b.stop()
	startChild(t, a)
	startChild(t, b)
	waitLong(t, "relinked after restart", 40*time.Second, func() bool {
		if n := len(a.state(t)["pairing"].([]any)) + len(b.state(t)["pairing"].([]any)); n > 0 {
			t.Fatalf("asked again to approve after restart")
		}
		return a.linked(t) && b.linked(t)
	})

	// 5. removing Beta on Alpha unlinks them, and Beta forgets Alpha too
	a.post(t, "remove", `{"name":"Beta"}`)
	waitLong(t, "unlinked after remove", 30*time.Second, func() bool {
		return !a.linked(t) && !b.linked(t) && len(b.state(t)["computers"].([]any)) == 1
	})
	time.Sleep(6 * time.Second)
	if a.linked(t) || b.linked(t) {
		t.Fatal("linked again after removing")
	}
}

// Computers that were added once connect by themselves when the app starts, even after Pause.
func TestAddedComputersAutoConnectOnStart(t *testing.T) {
	if testing.Short() {
		t.Skip("starts two app processes")
	}
	idA, idB := newID(), newID()
	paired := func(me, other, otherID string) func(*Config) {
		return func(c *Config) {
			c.Enabled = false // as if Pause / Disconnect had been pressed last time
			c.ID = map[string]string{"Alpha": idA, "Beta": idB}[me]
			c.Trusted = map[string]string{other: fpOf(otherID)}
		}
	}
	a := newChild(t, "Alpha", "127.0.0.1:26431", "127.0.0.1:26432", "26441", paired("Alpha", "Beta", idB))
	b := newChild(t, "Beta", "127.0.0.1:26432", "127.0.0.1:26431", "26442", paired("Beta", "Alpha", idA))
	waitLong(t, "auto-linked on start", 40*time.Second, func() bool {
		if n := len(a.state(t)["pairing"].([]any)) + len(b.state(t)["pairing"].([]any)); n > 0 {
			t.Fatalf("asked to approve computers that were already added")
		}
		return a.linked(t) && b.linked(t)
	})
	// Pause stops it for now
	a.post(t, "stop", `{}`)
	waitLong(t, "paused", 10*time.Second, func() bool { r, _ := a.state(t)["running"].(bool); return !r })
	time.Sleep(4 * time.Second)
	if r, _ := a.state(t)["running"].(bool); r {
		t.Fatal("started again right after Pause")
	}
	// …and after a restart it connects again by itself
	a.stop()
	startChild(t, a)
	waitLong(t, "auto-linked after restart", 40*time.Second, func() bool { return a.linked(t) && b.linked(t) })
}
