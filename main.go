package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed ui.html
var uiHTML []byte

//go:embed icon.png
var iconPNG []byte

//go:embed assets/fonts/*.woff2
var fontFS embed.FS

func cfgPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "KMShare", "config.json")
}

func loadConfig() Config {
	c := Config{Port: 24800, Autostart: true, Name: deviceName()}
	if b, err := os.ReadFile(cfgPath()); err == nil {
		json.Unmarshal(b, &c)
	}
	migrateShared(&c)
	migrateKey(&c)
	return c
}

var (
	cfgMu  sync.Mutex
	appCfg Config
)

// persistLayout stores a layout the host changed on its own (auto-placing a new device).
func persistLayout(l []Cell) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	appCfg.Layout = l
	saveConfig(appCfg)
}

func saveConfig(c Config) {
	os.MkdirAll(filepath.Dir(cfgPath()), 0o700)
	b, _ := json.Marshal(c)
	os.WriteFile(cfgPath(), b, 0o600)
}

func localIPs() []string {
	var ips []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
			ips = append(ips, n.IP.String())
		}
	}
	return ips
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("open", url).Start()
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		exec.Command("xdg-open", url).Start()
	}
}

func init() { runtime.LockOSThread() } // GUI toolkits need the main thread

func hasFlag(f string) bool { return slices.Contains(os.Args[1:], f) }

func serviceUp(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// ensureService starts the headless background service if it is not already running.
func ensureService(addr string) {
	if serviceUp(addr) {
		return
	}
	spawnBackground()
	for i := 0; i < 40 && !serviceUp(addr); i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

// autoStartEngine resumes sharing after login / reboot if it was running before.
// Computers that were added once always link again by themselves: Pause only lasts until the
// app or the computer restarts.
func autoStartEngine(cfg Config) {
	if !cfg.Enabled && len(cfg.Trusted) == 0 {
		return
	}
	if !cfg.Enabled {
		eng.logf("Connecting to your computers automatically")
	}
	wait := 5 * time.Second
	for i := 0; ; i++ {
		if paused.Load() || lk.running() { // the user paused or started it meanwhile
			return
		}
		err := startLink(cfg)
		if err == nil {
			return
		}
		if i < 3 || i%10 == 0 {
			eng.logf("Auto-start: %v", err)
		}
		time.Sleep(wait) // e.g. a permission not granted yet: keep trying until it is
		if wait < 30*time.Second {
			wait *= 2
		}
	}
}

// paused: the user pressed Pause in this run of the app.
var paused atomic.Bool

var trayPID atomic.Int64

// keepPersistent copies settings the UI does not send on /api/start so they are not lost.
func keepPersistent(c *Config, old Config) {
	c.Layout = old.Layout
	c.ID, c.Trusted, c.Pins, c.Profiles, c.ActiveProf, c.Blocked, c.Seen = old.ID, old.Trusted, old.Pins, old.Profiles, old.ActiveProf, old.Blocked, old.Seen
	c.Theme, c.TrayLatency, c.UpdateURL = old.Theme, old.TrayLatency, old.UpdateURL
	c.Media, c.SetupDone, c.Shared = old.Media, old.SetupDone, old.Shared
	c.KeySet, c.GuideDone = old.KeySet, old.GuideDone
}

func freshProcessHasPermission() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return exec.Command(exe, "--checkperm").Run() == nil
}

func main() {
	if hasFlag("--checkperm") {
		plat = newPlatform()
		if plat.CheckPermission() != nil {
			os.Exit(1)
		}
		return
	}
	if hasFlag("--check-mic") { // support: can this computer see apps using the virtual microphone?
		inUse, known := virtualMicInUse()
		fmt.Printf("virtual microphone found=%v in use=%v\n", known, inUse)
		return
	}
	if hasFlag("--has-vbcable") { // used by the Windows setup
		if !vbCablePresent() {
			os.Exit(1)
		}
		return
	}
	if hasFlag("--install-vbcable") { // used by the Windows setup; asks for administrator approval
		if err := installVBCable(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	if hasFlag("--can-vcam") { // used by the Windows setup: can this PC have the FAI DeskLink Camera?
		if st := vcamPlatformState(); st["supported"] != true {
			fmt.Println(st["why"])
			os.Exit(1)
		}
		return
	}
	if hasFlag("--has-vcam") { // used by the Windows setup: is the FAI DeskLink Camera installed and current?
		if p := vcamInstalled(); p == "" {
			os.Exit(1)
		}
		return
	}
	if hasFlag("--install-vcam") { // used by the Windows setup; asks for administrator approval
		if err := installVcam(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	if hasFlag("--uninstall") {
		uninstall()
		return
	}
	port := os.Getenv("KMSHARE_UI")
	if port == "" {
		port = "24801"
	}
	addr := "127.0.0.1:" + port
	url := "http://" + addr
	if !hasFlag("--background") {
		// Window launch: make sure the background service runs, then show the window.
		go startupNetCheck(false)
		ensureService(addr)
		if !hasFlag("--tray") && showExistingTray(url) {
			return
		}
		runWindow(url)
		return
	}
	plat = newPlat()
	ln, err := net.Listen("tcp", addr)
	if err != nil { // service already running
		return
	}
	appCfg = loadConfig()
	appCfg.Layout = normalizeLayout(appCfg.Layout)
	go removeOldApp()
	go startupNetCheck(true)
	if appCfg.Autostart {
		setAutostart(true)
	}
	mux := http.NewServeMux()
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// block DNS-rebinding and cross-site calls
			if r.Host != addr && r.Host != "localhost:"+port {
				http.Error(w, "forbidden", 403)
				return
			}
			if r.Method == "POST" && r.Header.Get("X-KM") != "1" {
				http.Error(w, "forbidden", 403)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(uiHTML)
	}))
	mux.HandleFunc("/api/state", guard(func(w http.ResponseWriter, r *http.Request) {
		cfgMu.Lock()
		c := appCfg
		cfgMu.Unlock()
		eng.mu.Lock()
		st := map[string]any{"running": eng.running || lk.running(), "status": eng.status, "logs": eng.logs,
			"ips": localIPs(), "os": runtime.GOOS, "config": publicConfig(c), "peers": eng.peers}
		eng.mu.Unlock()
		addFeatureState(st, c)
		st["mode"], st["shared"], st["devices"] = lk.Mode(), c.Shared, devicesState()
		json.NewEncoder(w).Encode(st)
	}))
	mux.HandleFunc("/api/start", guard(func(w http.ResponseWriter, r *http.Request) {
		var c Config
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		c.Peer = strings.TrimSpace(c.Peer)
		c.Enabled = true
		paused.Store(false)
		cfgMu.Lock()
		keepPersistent(&c, appCfg)
		if len(strings.TrimSpace(c.Pass)) < 4 { // no key typed: keep this computer's key, or make one
			c.Pass = appCfg.Pass
			if len(c.Pass) < 4 {
				c.Pass = newGroupKey()
			}
		} else if c.Pass = strings.TrimSpace(c.Pass); c.Pass != appCfg.Pass {
			c.KeySet = true // typed in Settings
		}
		cfgMu.Unlock()
		if err := startLink(c); err != nil {
			// A long-running process can keep a stale "no permission" answer from macOS even after
			// the user granted it. If a fresh process is allowed, restart this service.
			if strings.Contains(err.Error(), "permission") && freshProcessHasPermission() {
				eng.logf("Permission granted — restarting background service…")
				respawnLater()
				go func() { time.Sleep(600 * time.Millisecond); os.Exit(0) }()
				http.Error(w, "Permission granted — restarting, one moment…", 503)
				return
			}
			eng.logf("Error: %v", err)
			http.Error(w, err.Error(), 400)
			return
		}
		cfgMu.Lock()
		appCfg = c
		saveConfig(c)
		cfgMu.Unlock()
		if err := setAutostart(c.Autostart); err != nil {
			eng.logf("Auto-start at login: %v", err)
		}
		w.Write([]byte("ok"))
	}))
	mux.HandleFunc("/api/stop", guard(func(w http.ResponseWriter, r *http.Request) {
		paused.Store(true)
		linkStop()
		cfgMu.Lock()
		appCfg.Enabled = false
		saveConfig(appCfg)
		cfgMu.Unlock()
		w.Write([]byte("ok"))
	}))
	registerFeatureAPI(mux, guard)
	registerMediaAPI(mux, guard)
	registerMeetingAPI(mux, guard)
	registerVBCableAPI(mux, guard)
	registerVcamAPI(mux, guard)
	registerLinkAPI(mux, guard)
	registerPairAPI(mux, guard)
	registerGroupKeyAPI(mux, guard)
	go startPairService(appCfg.Port)
	go mediaLoop()
	mux.HandleFunc("/fonts/", func(w http.ResponseWriter, r *http.Request) {
		b, err := fontFS.ReadFile("assets/fonts/" + filepath.Base(r.URL.Path))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "font/woff2")
		w.Header().Set("Cache-Control", "max-age=31536000")
		w.Write(b)
	})
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconPNG)
	})
	mux.HandleFunc("/api/tray", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 16))
			n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			trayPID.Store(int64(n))
			w.Write([]byte("ok"))
			return
		}
		w.Write([]byte(strconv.FormatInt(trayPID.Load(), 10)))
	}))
	mux.HandleFunc("/api/scan", guard(func(w http.ResponseWriter, r *http.Request) {
		port, _ := strconv.Atoi(r.URL.Query().Get("port"))
		if port <= 0 || port > 65535 {
			port = 24800
		}
		hosts := scanNetwork(port)
		if hosts == nil {
			hosts = []string{}
		}
		json.NewEncoder(w).Encode(hosts)
	}))
	mux.HandleFunc("/api/layout", guard(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Layout []Cell `json:"layout"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		l := normalizeLayout(body.Layout)
		if cs := curClient.Load(); cs != nil && cs.paired.Load() { // the host owns the layout
			b, _ := json.Marshal(l)
			cs.sess.send(Msg{T: "setlayout", S: string(b)})
			w.Write([]byte("ok"))
			return
		}
		persistLayout(l)
		if hs := curHost.Load(); hs != nil {
			hs.mu.Lock()
			hs.layout = l
			hs.mu.Unlock()
			hs.pushLayout()
		}
		w.Write([]byte("ok"))
	}))
	mux.HandleFunc("/api/quit", guard(func(w http.ResponseWriter, r *http.Request) {
		linkStop()
		w.Write([]byte("bye"))
		go func() { time.Sleep(200 * time.Millisecond); os.Exit(0) }()
	}))
	startTray()
	go autoStartEngine(appCfg)
	go updateLoop()
	http.Serve(ln, mux)
}

// startLink starts linking: automatically for "auto" (the default), or with a fixed role.
func startLink(c Config) error {
	if c.Role == "host" || c.Role == "client" {
		return eng.Start(c)
	}
	return linkStart(c)
}

// newPlat creates the keyboard/mouse platform (tests replace it).
var newPlat = newPlatform
