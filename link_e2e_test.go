package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Two complete FAI DeskLink services run as separate processes on this machine (with a stand-in
// keyboard/mouse and sound), each with its own settings folder, and link up by themselves.

func TestMain(m *testing.M) {
	if os.Getenv("FAI_CHILD") == "1" {
		newPlat = func() Platform { return fakePlat{} }
		audio = &fakeAudio{played: map[string]int{}}
		os.Args = []string{os.Args[0], "--background"}
		main()
		return
	}
	os.Exit(m.Run())
}

// childEnv adds environment variables to the next newChild.
var childEnv []string

type child struct {
	name, ui string
	cmd      *exec.Cmd
	home     string
	env      []string
}

func startChild(t *testing.T, c *child) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), c.env...)
	out, _ := os.Create(filepath.Join(c.home, "out.log"))
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c.cmd = cmd
	waitFor(t, c.name+" service up", func() bool { _, err := c.get("state"); return err == nil })
}

func (c *child) stop() {
	if c.cmd != nil && c.cmd.Process != nil {
		c.cmd.Process.Kill()
		c.cmd.Wait()
		c.cmd = nil
	}
}

func newChild(t *testing.T, name string, listen, peer, ui string, edit ...func(*Config)) *child {
	home := t.TempDir()
	cfg := Config{Role: "auto", Name: name, Pass: "pw-link-test", Port: 24800, Enabled: true, SetupDone: true}
	for _, f := range edit {
		f(&cfg)
	}
	b, _ := json.Marshal(cfg)
	for _, dir := range []string{
		filepath.Join(home, "Library", "Application Support", "KMShare"), // macOS
		filepath.Join(home, ".config", "KMShare"),                        // Linux
	} {
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, "config.json"), b, 0o600)
	}
	c := &child{name: name, ui: ui, home: home, env: []string{"FAI_CHILD=1", "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"KMSHARE_UI=" + ui, "KMSHARE_LISTEN=" + listen, "KMSHARE_PEERS=" + peer, "KMSHARE_PAIR=127.0.0.1:0", "KMSHARE_NOUPDATE=1"}}
	c.env = append(c.env, childEnv...)
	childEnv = nil
	startChild(t, c)
	t.Cleanup(c.stop)
	return c
}

func (c *child) get(p string) (map[string]any, error) {
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+c.ui+"/api/"+p, nil)
	req.Header.Set("X-KM", "1")
	r, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var m map[string]any
	return m, json.NewDecoder(r.Body).Decode(&m)
}

func (c *child) post(t *testing.T, p string, body string) {
	t.Helper()
	req, _ := http.NewRequest("POST", "http://127.0.0.1:"+c.ui+"/api/"+p, strings.NewReader(body))
	req.Header.Set("X-KM", "1")
	r, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("%s %s: %d %s", c.name, p, r.StatusCode, b)
	}
}

func (c *child) state(t *testing.T) map[string]any {
	s, err := c.get("state")
	if err != nil {
		return map[string]any{}
	}
	return s
}

func (c *child) linked(t *testing.T) bool {
	st, _ := c.state(t)["status"].(string)
	return strings.HasPrefix(st, "Connected")
}

func (c *child) mode(t *testing.T) string { m, _ := c.state(t)["mode"].(string); return m }

func (c *child) approveAll(t *testing.T) int {
	n := 0
	if ps, ok := c.state(t)["pairing"].([]any); ok {
		for _, p := range ps {
			name := p.(map[string]any)["name"].(string)
			c.post(t, "pair", fmt.Sprintf(`{"name":%q,"ok":true}`, name))
			n++
		}
	}
	return n
}

func waitLong(t *testing.T, what string, d time.Duration, f func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if f() {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", what)
}

func TestLinkTwoComputersEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("starts two app processes")
	}
	a := newChild(t, "Alpha", "127.0.0.1:26201", "127.0.0.1:26202", "26301")
	b := newChild(t, "Beta", "127.0.0.1:26202", "127.0.0.1:26201", "26302")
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

	// 1. They find each other with no Host/Client choice; the first time each asks for approval.
	approvals := 0
	waitLong(t, "linked after approving once", 40*time.Second, func() bool {
		approvals += a.approveAll(t) + b.approveAll(t)
		return a.linked(t) && b.linked(t)
	})
	if approvals != 2 {
		logs()
		t.Fatalf("want one approval on each computer, got %d", approvals)
	}
	ma, mb := a.mode(t), b.mode(t)
	if !(ma == "host" && mb == "client") {
		logs()
		t.Fatalf("roles: Alpha %q Beta %q (the lower address should keep waiting, the other joins)", ma, mb)
	}
	t.Logf("step 1 ok: linked, Alpha uses its keyboard and mouse")

	// 2. A setting changed on either computer appears on the other.
	b.post(t, "shared", `{"invertScroll":true,"noAutoSwap":true}`)
	waitLong(t, "setting from Beta reaches Alpha", 5*time.Second, func() bool {
		sh, _ := a.state(t)["shared"].(map[string]any)
		return sh["invertScroll"] == true && sh["noAutoSwap"] == true
	})
	a.post(t, "shared", `{"noClip":true}`)
	waitLong(t, "setting from Alpha reaches Beta", 5*time.Second, func() bool {
		sh, _ := b.state(t)["shared"].(map[string]any)
		return sh["noClip"] == true && sh["invertScroll"] == true
	})
	t.Logf("step 2 ok: settings shared both ways")

	// 3. Use Beta's keyboard and mouse: the roles swap and they relink without asking again.
	a.post(t, "shared", `{"kbdFrom":"Beta"}`)
	extra := 0
	waitLong(t, "keyboard & mouse handed to Beta", 30*time.Second, func() bool {
		extra += a.approveAll(t) + b.approveAll(t)
		return b.mode(t) == "host" && a.mode(t) == "client" && a.linked(t) && b.linked(t)
	})
	if extra != 0 {
		t.Fatalf("handover asked for approval again (%d)", extra)
	}
	t.Logf("step 3 ok: Beta's keyboard and mouse in use, no new approval")

	// 4. Use Beta's microphone: Beta sends, Alpha plays it.
	b.post(t, "shared", `{"micFrom":"Beta"}`)
	waitLong(t, "Alpha receives Beta's microphone", 10*time.Second, func() bool {
		m, err := a.get("media")
		if err != nil {
			return false
		}
		for _, r := range m["recv"].([]any) {
			x := r.(map[string]any)
			if x["from"] == "Beta" && x["kind"] == "mic" && x["playing"] == true {
				return true
			}
		}
		return false
	})
	// 5. Beta's speakers play Alpha's sound (and the mic stops playing on Alpha).
	a.post(t, "shared", `{"micFrom":"","soundTo":"Beta"}`)
	waitLong(t, "Beta plays Alpha's computer sound", 10*time.Second, func() bool {
		m, err := b.get("media")
		if err != nil {
			return false
		}
		for _, r := range m["recv"].([]any) {
			x := r.(map[string]any)
			if x["from"] == "Alpha" && x["kind"] == "sys" && x["playing"] == true {
				return true
			}
		}
		return false
	})
	if m, _ := b.get("media"); m["mic"].(map[string]any)["on"] == true {
		t.Fatal("Beta still sends its microphone after it was switched off")
	}
	t.Logf("step 4-5 ok: microphone and speakers follow the choice")

	// 6. Alpha shares its camera. It is wanted only while Beta shows it, and then its
	// pictures appear on Beta; once Beta stops showing it, Alpha is told to switch it off.
	a.post(t, "shared", `{"camFrom":"Alpha"}`)
	view := func() { // what Beta's window does while it shows Alpha's camera
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+b.ui+"/api/cam?from=Alpha", nil)
		req.Header.Set("X-KM", "1")
		if r, err := (&http.Client{Timeout: 3 * time.Second}).Do(req); err == nil {
			r.Body.Close()
		}
	}
	camWanted := func() bool { w, _ := a.state(t)["camWanted"].(bool); return w }
	waitLong(t, "Beta's view asks for Alpha's camera", 10*time.Second, func() bool { view(); return camWanted() })
	a.post(t, "cam", "\xff\xd8\xff-test-picture")
	waitLong(t, "camera picture reaches Beta", 5*time.Second, func() bool {
		m, err := b.get("media")
		if err != nil {
			return false
		}
		cams, _ := m["cams"].([]any)
		return len(cams) == 1 && cams[0].(map[string]any)["from"] == "Alpha"
	})
	waitLong(t, "Alpha's camera switches off when Beta stops showing it", 10*time.Second, func() bool { return !camWanted() })
	t.Logf("step 6 ok: camera on demand")

	// 7. One-time setup: after a restart Alpha relinks on its own, no approval.
	a.stop()
	startChild(t, a)
	extra = 0
	waitLong(t, "Alpha relinks after restart", 30*time.Second, func() bool {
		extra += a.approveAll(t) + b.approveAll(t)
		return a.linked(t) && b.linked(t)
	})
	if extra != 0 {
		t.Fatalf("restart asked for approval again (%d)", extra)
	}
	if sh, _ := a.state(t)["shared"].(map[string]any); sh["soundTo"] != "Beta" || sh["kbdFrom"] != "Beta" {
		t.Fatalf("settings lost after restart: %v", sh)
	}
	t.Logf("step 7 ok: restart relinks by itself with the same settings")

	// 8. Disconnect stops it.
	a.post(t, "stop", "{}")
	waitLong(t, "Alpha stopped", 5*time.Second, func() bool { return a.state(t)["running"] == false })
}

// Three computers: they form one link; moving the keyboard & mouse to the third moves everyone.
func TestLinkThreeComputers(t *testing.T) {
	if testing.Short() {
		t.Skip("starts three app processes")
	}
	a := newChild(t, "Alpha", "127.0.0.1:26211", "127.0.0.1:26212,127.0.0.1:26213", "26311")
	b := newChild(t, "Beta", "127.0.0.1:26212", "127.0.0.1:26211,127.0.0.1:26213", "26312")
	c := newChild(t, "Gamma", "127.0.0.1:26213", "127.0.0.1:26211,127.0.0.1:26212", "26313")
	all := []*child{a, b, c}
	hosts := func() (n int, who string) {
		for _, x := range all {
			if x.mode(t) == "host" {
				n++
				who = x.name
			}
		}
		return
	}
	waitLong(t, "all three linked", 60*time.Second, func() bool {
		ok := true
		for _, x := range all {
			x.approveAll(t)
			ok = ok && x.linked(t)
		}
		n, _ := hosts()
		return ok && n == 1
	})
	if devs, _ := a.state(t)["devices"].([]any); len(devs) != 3 {
		t.Fatalf("Alpha sees devices %v", devs)
	}
	b.post(t, "shared", `{"kbdFrom":"Gamma"}`)
	waitLong(t, "everyone follows Gamma", 60*time.Second, func() bool {
		ok := true
		for _, x := range all {
			x.approveAll(t)
			ok = ok && x.linked(t)
		}
		n, who := hosts()
		return ok && n == 1 && who == "Gamma"
	})
}

func (c *child) getAny(p string) (any, error) {
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+c.ui+"/api/"+p, nil)
	r, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var v any
	return v, json.NewDecoder(r.Body).Decode(&v)
}
