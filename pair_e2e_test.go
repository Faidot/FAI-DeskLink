package main

import (
	"fmt"
	"sort"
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

// A computer added from one that is linked to a third computer (the one with the keyboard and
// mouse) joins the whole group without any approval on the third: Fai's Mac is linked to the PC,
// Kaleem's Mac is added from Fai's Mac and must link with the PC by itself (2.6.3 hung on "Looking…").
func TestAddComputerJoinsWholeGroup(t *testing.T) {
	if testing.Short() {
		t.Skip("starts three app processes")
	}
	idPC, idMac := newID(), newID()
	sh := Shared{V: 100, KbdFrom: "PC"}
	pc := newChild(t, "PC", "127.0.0.1:26451", "127.0.0.1:26452,127.0.0.1:26453", "26461", func(c *Config) {
		c.ID, c.Pass, c.Shared, c.Trusted = idPC, "group-key-pc", sh, map[string]string{"FaiMac": fpOf(idMac)}
	})
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26472", "KMSHARE_PAIRPEERS=127.0.0.1:26473"}
	mac := newChild(t, "FaiMac", "127.0.0.1:26452", "127.0.0.1:26451,127.0.0.1:26453", "26462", func(c *Config) {
		c.ID, c.Pass, c.Shared, c.Trusted = idMac, "group-key-pc", sh, map[string]string{"PC": fpOf(idPC)}
	})
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26473", "KMSHARE_PAIRPEERS=127.0.0.1:26472"}
	kal := newChild(t, "KaleemMac", "127.0.0.1:26453", "127.0.0.1:26451,127.0.0.1:26452", "26463", func(c *Config) {
		c.Pass, c.Enabled = "kaleem-own-key", false
	})
	all := []*child{pc, mac, kal}
	defer func() {
		if t.Failed() {
			for _, c := range all {
				st := c.state(t)
				t.Logf("--- %s status=%v mode=%v", c.name, st["status"], st["mode"])
				for _, x := range st["logs"].([]any) {
					t.Logf("  %v", x)
				}
			}
		}
	}()
	waitLong(t, "PC and Fai's Mac linked", 30*time.Second, func() bool { return pc.linked(t) && mac.linked(t) })

	mac.post(t, "add", `{"addr":"127.0.0.1:26473"}`)
	var id string
	waitLong(t, "Kaleem's Mac shows the code", 10*time.Second, func() bool {
		if in, ok := kal.state(t)["incoming"].([]any); ok && len(in) == 1 {
			id, _ = in[0].(map[string]any)["id"].(string)
		}
		return id != ""
	})
	kal.post(t, "add/answer", fmt.Sprintf(`{"id":%q,"ok":true}`, id))
	waitLong(t, "adding done", 10*time.Second, func() bool {
		ad, _ := mac.state(t)["adding"].(map[string]any)
		return ad["state"] == "done"
	})
	waitLong(t, "all three linked, nobody asked again", 40*time.Second, func() bool {
		for _, c := range all {
			if n := len(c.state(t)["pairing"].([]any)); n > 0 {
				t.Fatalf("%s was asked to approve a computer", c.name)
			}
		}
		devs, _ := pc.state(t)["devices"].([]any)
		return pc.linked(t) && mac.linked(t) && kal.linked(t) && len(devs) == 3
	})
	names := func(c *child) string {
		var out []string
		for _, x := range c.state(t)["computers"].([]any) {
			out = append(out, x.(map[string]any)["name"].(string))
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	for _, c := range all { // every computer now lists the other two
		if got := names(c); got != "FaiMac,KaleemMac,PC" {
			t.Fatalf("%s lists %s", c.name, got)
		}
	}
}
