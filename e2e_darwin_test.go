//go:build e2e

// End-to-end tests against the installed app on this Mac, using the real macOS input system.
// A fake PC runs inside the test. Run with:  go test -tags e2e -run E2E -v -count=1 .
// The mouse pointer moves by itself during the test. No clicks; the only key pressed is Pause.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

const appURL = "http://127.0.0.1:24801"

// recPlat is the fake PC: it records what it is asked to do instead of touching a real screen.
type recPlat struct {
	mu    sync.Mutex
	moves int
	keys  []int
}

func (*recPlat) CheckPermission() error       { return nil }
func (*recPlat) Bounds() (int, int, int, int) { return 0, 0, 1000, 800 }
func (*recPlat) StartCapture() error          { return nil }
func (*recPlat) SetRemote(bool)               {}
func (*recPlat) SetCursor(int, int)           {}
func (p *recPlat) Move(int, int, int, int)    { p.mu.Lock(); p.moves++; p.mu.Unlock() }
func (*recPlat) Button(int, bool)             {}
func (*recPlat) Wheel(int, int)               {}
func (p *recPlat) Key(c int, d bool) {
	if d {
		p.mu.Lock()
		p.keys = append(p.keys, c)
		p.mu.Unlock()
	}
}
func (*recPlat) DragBegin()          {}
func (*recPlat) DragFiles() []string { return nil }
func (*recPlat) ClipGet() string     { return "" }
func (*recPlat) ClipSet(string)      {}

func appCall(t *testing.T, path string, body any) []byte {
	t.Helper()
	var r io.Reader
	method := "GET"
	if body != nil {
		b, _ := json.Marshal(body)
		r, method = bytes.NewReader(b), "POST"
	}
	req, _ := http.NewRequest(method, appURL+path, r)
	req.Header.Set("X-KM", "1")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("app not reachable: %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("%s: %s", path, out)
	}
	return out
}

type appState struct {
	Status  string         `json:"status"`
	Running bool           `json:"running"`
	Peers   []string       `json:"peers"`
	Logs    []string       `json:"logs"`
	Remote  map[string]any `json:"remote"`
	Pairing []pairReq      `json:"pairing"`
	Config  Config         `json:"config"`
}

func appStateNow(t *testing.T) appState {
	var s appState
	json.Unmarshal(appCall(t, "/api/state", nil), &s)
	return s
}

func cursor() (float64, float64) {
	p := cgEventGetLocation(cgEventCreate(0))
	return p.X, p.Y
}

// e2eSetup backs up the app's settings, restores them afterwards, and isolates this test process.
func e2eSetup(t *testing.T) (realHome string, mac *macPlat) {
	realHome, _ = os.UserHomeDir()
	cfgFile := filepath.Join(realHome, "Library", "Application Support", "KMShare", "config.json")
	backup, err := os.ReadFile(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	mac = newPlatform().(*macPlat)
	uid := fmt.Sprint(os.Getuid())
	agent := filepath.Join(realHome, "Library", "LaunchAgents", "com.terafort.kmshare.plist")
	t.Cleanup(func() {
		req, _ := http.NewRequest("POST", appURL+"/api/stop", strings.NewReader("{}"))
		req.Header.Set("X-KM", "1")
		http.DefaultClient.Do(req)
		// stop launchd from restarting the app with the test settings still in memory
		exec.Command("launchctl", "bootout", "gui/"+uid+"/com.terafort.kmshare").Run()
		exec.Command("pkill", "-f", "MacOS/KMShare").Run()
		time.Sleep(time.Second)
		os.WriteFile(cfgFile, backup, 0o600)
		exec.Command("launchctl", "bootstrap", "gui/"+uid, agent).Run()
		time.Sleep(3 * time.Second)
	})
	t.Setenv("HOME", t.TempDir()) // this process must never write the real settings
	return
}

func approveOnApp(t *testing.T, name string) {
	waitFor(t, "pairing request on the Mac for "+name, func() bool {
		for _, r := range appStateNow(t).Pairing {
			if r.Name == name {
				appCall(t, "/api/pair", map[string]any{"name": name, "ok": true})
				return true
			}
		}
		return false
	})
}

func approveHere(stop chan struct{}) {
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
			for _, r := range pairList() {
				pairDecide(r.Name, true)
			}
		}
	}()
}

func slowWait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout (10s): %s", what)
}

// Your setup: the PC is the host, this Mac is the client.
func TestE2EMacAsClient(t *testing.T) {
	realHome, mac := e2eSetup(t)
	rec := &recPlat{}
	plat = rec
	stop := make(chan struct{})
	defer close(stop)
	approveHere(stop)
	macName := appStateNow(t).Config.Name

	host := &Engine{}
	if err := host.Start(Config{Role: "host", Pass: "e2e-pass", Port: 24890, Name: "FAKE-PC"}); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	appCall(t, "/api/stop", map[string]any{})
	appCall(t, "/api/start", map[string]any{"role": "client", "name": macName, "peer": "127.0.0.1", "port": 24890, "pass": "e2e-pass", "autostart": true})
	approveOnApp(t, "FAKE-PC")
	hs := curHost.Load()
	slowWait(t, "Mac ready (paired)", func() bool {
		hs.mu.Lock()
		defer hs.mu.Unlock()
		p := hs.peers[macName]
		return p != nil && p.ready
	})
	t.Logf("1. pairing + connect: OK (app status: %q)", appStateNow(t).Status)
	if s := appStateNow(t).Status; !strings.Contains(s, "FAKE-PC") {
		t.Errorf("Mac should show the host's name, status is %q", s)
	}

	// cross from the PC onto the Mac
	minx, miny, maxx, maxy := mac.Bounds()
	if !capMove(999, 400, 5, 0) {
		t.Fatal("host did not hand the cursor to the Mac")
	}
	time.Sleep(300 * time.Millisecond)
	x0, y0 := cursor()
	t.Logf("2. enter: Mac cursor at (%.0f,%.0f), Mac screen %d,%d-%d,%d", x0, y0, minx, miny, maxx, maxy)
	if x0 > float64(minx+20) {
		t.Errorf("cursor should arrive at the Mac's left edge, x=%.0f", x0)
	}
	for i := 0; i < 4; i++ {
		capMove(0, 0, 150, 40)
		time.Sleep(40 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	x1, y1 := cursor()
	t.Logf("3. mouse move: cursor moved to (%.0f,%.0f), expected about (%.0f,%.0f)", x1, y1, x0+600, y0+160)
	if x1-x0 < 550 || x1-x0 > 650 {
		t.Errorf("mouse did not move by the expected 600 px: moved %.0f", x1-x0)
	}

	// keyboard: Pause has no visible effect
	var keyState func(int32, uint16) bool
	cg, _ := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW)
	purego.RegisterLibFunc(&keyState, cg, "CGEventSourceKeyState")
	capKey(byName["Pause"], true)
	slowWait(t, "key press reaches the Mac", func() bool { return keyState(0, 113) })
	capKey(byName["Pause"], false)
	slowWait(t, "key release reaches the Mac", func() bool { return !keyState(0, 113) })
	t.Log("4. keyboard: OK (Pause pressed and released on the Mac)")

	// clipboard, then put the user's clipboard back
	old, _ := exec.Command("pbpaste").Output()
	defer func() { c := exec.Command("pbcopy"); c.Stdin = bytes.NewReader(old); c.Run() }()
	want := fmt.Sprintf("e2e clipboard %d", time.Now().UnixNano())
	hs.broadcast(Msg{T: "clip", S: want}, "")
	slowWait(t, "clipboard text on the Mac", func() bool { out, _ := exec.Command("pbpaste").Output(); return string(out) == want })
	t.Log("5. clipboard PC -> Mac: OK")

	// file transfer
	data := []byte("hello from the fake PC")
	if err := sendFileTo(macName, "e2e-test.txt", int64(len(data)), bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(realHome, "Downloads", "FAI DeskLink")
	var got string
	slowWait(t, "file arrives on the Mac", func() bool {
		m, _ := filepath.Glob(filepath.Join(dir, "e2e-test*.txt"))
		for _, p := range m {
			if b, _ := os.ReadFile(p); string(b) == string(data) {
				got = p
				return true
			}
		}
		return false
	})
	os.Remove(got)
	t.Log("6. file transfer PC -> Mac: OK")

	if appStateNow(t).Remote == nil {
		t.Error("7. the Mac should receive the screen layout from the host")
	} else {
		t.Log("7. screen layout visible on the Mac: OK")
	}

	// back to the PC across the Mac's left edge
	for i := 0; i < 6 && hs.active != hostName; i++ {
		capMove(0, 0, -400, 0)
		time.Sleep(80 * time.Millisecond)
	}
	slowWait(t, "cursor returns to the PC", func() bool { hs.mu.Lock(); defer hs.mu.Unlock(); return hs.active == hostName })
	t.Log("8. return to the PC: OK")
}

// The other direction: this Mac is the host, the PC is the client.
func TestE2EMacAsHost(t *testing.T) {
	_, mac := e2eSetup(t)
	rec := &recPlat{}
	plat = rec
	stop := make(chan struct{})
	defer close(stop)
	approveHere(stop)
	macName := appStateNow(t).Config.Name

	appCall(t, "/api/stop", map[string]any{})
	appCall(t, "/api/start", map[string]any{"role": "host", "name": macName, "port": 24891, "pass": "e2e-pass", "autostart": true})
	appCall(t, "/api/layout", map[string]any{"layout": []Cell{{Name: hostName, X: 2, Y: 1}, {Name: "FAKE-PC2", X: 3, Y: 1}}})
	cl := &Engine{}
	if err := cl.Start(Config{Role: "client", Peer: "127.0.0.1", Pass: "e2e-pass", Port: 24891, Name: "FAKE-PC2"}); err != nil {
		t.Fatal(err)
	}
	defer cl.Stop()
	approveOnApp(t, "FAKE-PC2")
	slowWait(t, "PC connected and ready", func() bool {
		for _, p := range appStateNow(t).Peers {
			if p == "FAKE-PC2" {
				return true
			}
		}
		return false
	})
	t.Log("1. pairing + connect: OK")
	{
		st := appStateNow(t)
		t.Logf("   app layout: %+v", st.Config.Layout)
		t.Cleanup(func() {
			if t.Failed() {
				for _, l := range appStateNow(t).Logs {
					t.Log("   app: " + l)
				}
			}
		})
	}

	minx, miny, maxx, maxy := mac.Bounds()
	midY := (miny + maxy) / 2
	_ = minx
	mac.Move(maxx-200, midY, 0, 0)
	time.Sleep(200 * time.Millisecond)
	for i := 0; i < 8; i++ { // push against the right edge
		mac.Move(maxx-1, midY, 25, 0)
		time.Sleep(40 * time.Millisecond)
	}
	cs := func() *clientState { return curClient.Load() }
	slowWait(t, "cursor handed to the PC", func() bool { c := cs(); return c != nil && c.active })
	t.Log("2. cross Mac -> PC at the right edge: OK")

	rec.mu.Lock()
	before := rec.moves
	rec.mu.Unlock()
	cx, cy := cursor()
	for i := 0; i < 5; i++ {
		mac.Move(int(cx), int(cy), 20, 10)
		time.Sleep(40 * time.Millisecond)
	}
	slowWait(t, "mouse movement reaches the PC", func() bool { rec.mu.Lock(); defer rec.mu.Unlock(); return rec.moves > before })
	x2, _ := cursor()
	t.Logf("3. mouse moves reach the PC: OK (Mac cursor stays at x=%.0f)", x2)

	mac.Key(byName["Pause"], true)
	mac.Key(byName["Pause"], false)
	slowWait(t, "key reaches the PC", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		for _, k := range rec.keys {
			if k == byName["Pause"] {
				return true
			}
		}
		return false
	})
	t.Log("4. keyboard Mac -> PC: OK")

	for i := 0; i < 8; i++ { // move left until the PC hands the cursor back
		mac.Move(int(cx), int(cy), -300, 0)
		time.Sleep(60 * time.Millisecond)
		if c := cs(); c != nil && !c.active {
			break
		}
	}
	slowWait(t, "cursor back on the Mac", func() bool { c := cs(); return c != nil && !c.active })
	time.Sleep(300 * time.Millisecond)
	x3, _ := cursor()
	t.Logf("5. return PC -> Mac: OK (cursor placed at x=%.0f, right edge is %d)", x3, maxx)
	if x3 < float64(maxx-60) {
		t.Errorf("cursor should come back at the Mac's right edge, x=%.0f", x3)
	}
	for _, l := range appStateNow(t).Logs {
		t.Log("   app: " + l)
	}
}
