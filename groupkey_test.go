package main

import (
	"bytes"
	"crypto/rand"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestGroupProof(t *testing.T) {
	ch, nc := make([]byte, 16), make([]byte, 16)
	rand.Read(ch)
	rand.Read(nc)
	ans := pairMsg{FP: "AB12-CD34", Nc: nc, Mac: groupProof("our-group-key", ch, nc, "AB12-CD34")}
	if g := groupOf("our-group-key", ch, ans); g != "same" {
		t.Fatalf("same key: %s", g)
	}
	if g := groupOf("another-key!", ch, ans); g != "other" {
		t.Fatalf("other key: %s", g)
	}
	ch2 := append([]byte(nil), ch...)
	ch2[0] ^= 1
	if g := groupOf("our-group-key", ch2, ans); g != "other" {
		t.Fatal("a proof for another challenge (replay) must not match")
	}
	if g := groupOf("our-group-key", ch, pairMsg{FP: "X"}); g != "unknown" {
		t.Fatalf("older app: %s", g)
	}
	// the proof never contains the key or a fixed group id
	a := groupProof("our-group-key", ch, nc, "AB12-CD34")
	rand.Read(nc)
	b := groupProof("our-group-key", ch, nc, "AB12-CD34")
	if bytes.Equal(a, b) || bytes.Contains(a, []byte("our")) {
		t.Fatal("proofs must differ per nonce")
	}
}

func TestTypableKey(t *testing.T) {
	re := regexp.MustCompile(`^[a-hjkmnp-z2-9]{4}(-[a-hjkmnp-z2-9]{4}){3}$`)
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		k := newTypableKey()
		if !re.MatchString(k) || seen[k] {
			t.Fatalf("bad or repeated key %q", k)
		}
		seen[k] = true
		if _, err := checkKey(k); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"", "short", "       x", strings.Repeat("a", 129), "with\nbreak!"} {
		if _, err := checkKey(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if k, _ := checkKey("  spaced key  "); k != "spaced key" {
		t.Fatalf("not trimmed: %q", k)
	}
}

// Both computers of a pair must reach the same answer, or they would end up with different keys.
func TestTheyWinAgrees(t *testing.T) {
	for _, iN := range []int{0, 1, 3} {
		for _, rN := range []int{0, 1, 3} {
			for _, iKS := range []int{ksAuto, ksChosen} {
				for _, rKS := range []int{ksAuto, ksChosen} {
					initAdopts := theyWin(true, iN, rN, iKS, rKS)
					respAdopts := theyWin(false, rN, iN, rKS, iKS)
					if initAdopts == respAdopts {
						t.Fatalf("iN=%d rN=%d iKS=%d rKS=%d: both adopt=%v", iN, rN, iKS, rKS, initAdopts)
					}
					if iKS != rKS && initAdopts != (rKS == ksChosen) {
						t.Fatalf("a chosen key must win (iKS=%d rKS=%d)", iKS, rKS)
					}
				}
			}
			// against an app older than 2.6.6 (no key kind) only the old size rule counts
			if theyWin(true, iN, rN, ksChosen, 0) != (rN > iN) || theyWin(false, rN, iN, ksChosen, 0) != (iN >= rN) {
				t.Fatal("old rule broken")
			}
		}
	}
}

func TestMigrateKey(t *testing.T) {
	c := Config{Pass: "fdl-old", Trusted: map[string]string{"PC": "fp"}, SetupDone: true}
	migrateKey(&c)
	if !c.KeySet || !c.GuideDone {
		t.Fatalf("existing group: %+v", c)
	}
	c = Config{Pass: "fdl-old"}
	migrateKey(&c)
	if c.KeySet || c.GuideDone {
		t.Fatalf("fresh install must be asked: %+v", c)
	}
}

// Add computer lists only the computers with the same group key; others are marked, not mixed in.
func TestDiscoverSameGroupOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("starts three app processes")
	}
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26521", "KMSHARE_PAIRPEERS=127.0.0.1:26522,127.0.0.1:26523"}
	a := newChild(t, "Alpha", "127.0.0.1:26501", "127.0.0.1:26502", "26511", func(c *Config) { c.Pass, c.Enabled = "office-key-123", false })
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26522", "KMSHARE_PAIRPEERS=127.0.0.1:26521"}
	newChild(t, "Beta", "127.0.0.1:26502", "127.0.0.1:26501", "26512", func(c *Config) { c.Pass, c.Enabled = "office-key-123", false })
	childEnv = []string{"KMSHARE_PAIR=127.0.0.1:26523", "KMSHARE_PAIRPEERS=127.0.0.1:26521"}
	newChild(t, "Gamma", "127.0.0.1:26503", "127.0.0.1:26501", "26513", func(c *Config) { c.Pass, c.Enabled = "home-key-4567", false })

	groups := func() map[string]string {
		out := map[string]string{}
		waitLong(t, "Alpha finds both", 10*time.Second, func() bool {
			r, err := a.getAny("discover")
			l, _ := r.([]any)
			for _, x := range l {
				p := x.(map[string]any)
				out[p["name"].(string)], _ = p["group"].(string)
			}
			return err == nil && len(l) == 2
		})
		return out
	}
	if g := groups(); g["Beta"] != "same" || g["Gamma"] != "other" {
		t.Fatalf("groups %v", g)
	}
	// a key that is too short is refused; a good one switches the group
	if r, _ := a.postRaw("groupkey", `{"key":"short"}`); r == 200 {
		t.Fatal("short key accepted")
	}
	a.post(t, "groupkey", `{"key":"home-key-4567"}`)
	if g := groups(); g["Beta"] != "other" || g["Gamma"] != "same" {
		t.Fatalf("after change %v", g)
	}
	if a.state(t)["config"].(map[string]any)["keySet"] != true {
		t.Fatal("keySet not saved")
	}
}

func (c *child) postRaw(p string, body string) (int, error) {
	req, _ := http.NewRequest("POST", "http://127.0.0.1:"+c.ui+"/api/"+p, strings.NewReader(body))
	req.Header.Set("X-KM", "1")
	r, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	r.Body.Close()
	return r.StatusCode, nil
}
