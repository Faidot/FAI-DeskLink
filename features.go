package main

import (
	"archive/zip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const appVersion = "2.2.0"

const defaultUpdateFeed = "https://raw.githubusercontent.com/Faidot/FAI-DeskLink/main/dist/latest.json"

// ---------------------------------------------------------------- profiles

// Profile is a named snapshot of the connection settings.
type Profile struct {
	Role         string `json:"role"`
	Peer         string `json:"peer"`
	Port         int    `json:"port"`
	Name         string `json:"name"`
	Layout       []Cell `json:"layout"`
	Pass         string `json:"pass"`
	Swap         bool   `json:"swap"`
	InvertScroll bool   `json:"invertScroll"`
	NoClip       bool   `json:"noClip"`
}

func profileOf(c Config) Profile {
	return Profile{c.Role, c.Peer, c.Port, c.Name, append([]Cell(nil), c.Layout...), c.Pass, c.Swap, c.InvertScroll, c.NoClip}
}

func (p Profile) applyTo(c *Config) {
	c.Role, c.Peer, c.Port, c.Name, c.Layout, c.Pass = p.Role, p.Peer, p.Port, p.Name, p.Layout, p.Pass
	c.Swap, c.InvertScroll, c.NoClip = p.Swap, p.InvertScroll, p.NoClip
}

// ---------------------------------------------------------------- monitor (latency / CPU / memory)

type series struct {
	Lat []float64 `json:"lat"`
	CPU []float64 `json:"cpu"`
	Mem []float64 `json:"mem"`
}

var mon = struct {
	sync.Mutex
	m map[string]*series
}{m: map[string]*series{}}

func monPush(name, kind string, v float64) {
	mon.Lock()
	defer mon.Unlock()
	s := mon.m[name]
	if s == nil {
		s = &series{}
		mon.m[name] = s
	}
	var dst *[]float64
	switch kind {
	case "lat":
		dst = &s.Lat
	case "cpu":
		dst = &s.CPU
	default:
		dst = &s.Mem
	}
	*dst = append(*dst, v)
	if len(*dst) > 60 {
		*dst = (*dst)[len(*dst)-60:]
	}
}

func monDrop(name string) {
	mon.Lock()
	delete(mon.m, name)
	mon.Unlock()
}

func monSnapshot() map[string]series {
	mon.Lock()
	defer mon.Unlock()
	out := map[string]series{}
	for k, s := range mon.m {
		out[k] = series{append([]float64(nil), s.Lat...), append([]float64(nil), s.CPU...), append([]float64(nil), s.Mem...)}
	}
	return out
}

// worstLatency is the slowest round trip currently measured (ms), for the tray icon.
func worstLatency() float64 {
	mon.Lock()
	defer mon.Unlock()
	w := 0.0
	for _, s := range mon.m {
		if n := len(s.Lat); n > 0 && s.Lat[n-1] > w {
			w = s.Lat[n-1]
		}
	}
	return w
}

// statLoop samples this computer's CPU/memory and shares it (clients send it to the host).
func statLoop(done <-chan struct{}, self func() string, send func(Msg)) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		cpu, mem := sysStats()
		monPush(self(), "cpu", cpu)
		monPush(self(), "mem", mem)
		if send != nil {
			send(Msg{T: "stat", P: cpu, X: int(mem * 10)})
		}
		select {
		case <-done:
			return
		case <-t.C:
		}
	}
}

// ---------------------------------------------------------------- screen sizes

var scr = struct {
	sync.Mutex
	m map[string][2]int
}{m: map[string][2]int{}}

func scrSet(name string, w, h int) {
	scr.Lock()
	scr.m[name] = [2]int{w, h}
	scr.Unlock()
}

func scrGet(name string) (int, int) {
	scr.Lock()
	defer scr.Unlock()
	s, ok := scr.m[name]
	if !ok || s[0] <= 0 || s[1] <= 0 {
		return 1920, 1080
	}
	return s[0], s[1]
}

func scrSnapshot() map[string][2]int {
	scr.Lock()
	defer scr.Unlock()
	out := map[string][2]int{}
	for k, v := range scr.m {
		out[k] = v
	}
	return out
}

// mapEdge converts a position along the edge of screen `from` (0..1) to the matching position on `to`,
// taking the real screen sizes and the alignment offsets into account. ok=false: no screen there (dead zone).
func (h *hostState) mapEdge(from, to, edge string, p float64) (float64, bool) {
	fc, ok1 := h.cell(from)
	tc, ok2 := h.cell(to)
	if !ok1 || !ok2 {
		return p, true
	}
	fw, fh := scrGet(from)
	tw, th := scrGet(to)
	var fl, tl, fo, to2 float64
	switch edge {
	case "left", "right":
		fl, tl, fo, to2 = float64(fh), float64(th), float64(fc.Oy), float64(tc.Oy)
	default:
		fl, tl, fo, to2 = float64(fw), float64(tw), float64(fc.Ox), float64(tc.Ox)
	}
	g := p*fl - fl/2 + fo // position relative to the shared centre line
	q := (g - to2 + tl/2) / tl
	if q < 0 || q > 1 {
		return min(1, max(0, q)), false
	}
	return q, true
}

// ---------------------------------------------------------------- identity & pairing

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func fpOf(id string) string {
	s := sha256.Sum256([]byte("kmshare-fp:" + id))
	h := strings.ToUpper(hex.EncodeToString(s[:8]))
	return h[0:4] + "-" + h[4:8] + "-" + h[8:12] + "-" + h[12:16]
}

func selfFP() string {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if appCfg.ID == "" {
		appCfg.ID = newID()
		saveConfig(appCfg)
	}
	return fpOf(appCfg.ID)
}

func trustedFP(name string) string {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return appCfg.Trusted[name]
}

func trustSet(name, fp string) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if appCfg.Trusted == nil {
		appCfg.Trusted = map[string]string{}
	}
	appCfg.Trusted[name] = fp
	saveConfig(appCfg)
}

func trustRemove(name string) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	delete(appCfg.Trusted, name)
	saveConfig(appCfg)
}

func pinGet(addr string) string {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return appCfg.Pins[addr]
}

func pinSet(addr, fp string) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if appCfg.Pins == nil {
		appCfg.Pins = map[string]string{}
	}
	appCfg.Pins[addr] = fp
	saveConfig(appCfg)
}

type pairReq struct {
	Name    string `json:"name"`
	FP      string `json:"fp"`
	Side    string `json:"side"` // host: a device wants to join; client: confirm the host
	Changed bool   `json:"changed"`
	ch      chan bool
}

var pairs = struct {
	sync.Mutex
	m map[string]*pairReq
}{m: map[string]*pairReq{}}

// pairAsk waits for the user to approve (true) or refuse a device whose fingerprint is not trusted yet.
func pairAsk(side, name, fp string, changed bool) bool {
	r := &pairReq{Name: name, FP: fp, Side: side, Changed: changed, ch: make(chan bool, 1)}
	pairs.Lock()
	if old := pairs.m[name]; old != nil {
		select {
		case old.ch <- false:
		default:
		}
	}
	pairs.m[name] = r
	pairs.Unlock()
	eng.logf("Pairing: waiting for you to confirm %s (fingerprint %s)", name, fp)
	var ok bool
	select {
	case ok = <-r.ch:
	case <-time.After(5 * time.Minute):
	}
	pairs.Lock()
	if pairs.m[name] == r {
		delete(pairs.m, name)
	}
	pairs.Unlock()
	return ok
}

func pairDecide(name string, ok bool) {
	pairs.Lock()
	r := pairs.m[name]
	pairs.Unlock()
	if r != nil {
		select {
		case r.ch <- ok:
		default:
		}
	}
}

func pairList() []pairReq {
	pairs.Lock()
	defer pairs.Unlock()
	out := []pairReq{}
	for _, r := range pairs.m {
		out = append(out, pairReq{Name: r.Name, FP: r.FP, Side: r.Side, Changed: r.Changed})
	}
	return out
}

// ---------------------------------------------------------------- file transfer

type xfer struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Peer   string `json:"peer"`
	Dir    string `json:"dir"` // in | out
	Size   int64  `json:"size"`
	Done   int64  `json:"done"`
	Status string `json:"status"` // sending | receiving | done | failed
	Path   string `json:"path,omitempty"`
	f      *os.File
}

var xf = struct {
	sync.Mutex
	list []*xfer
	next int
	recv map[string]*xfer
}{recv: map[string]*xfer{}}

func downloadDir() string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, "Downloads", "FAI DeskLink")
	os.MkdirAll(d, 0o755)
	return d
}

func uniquePath(dir, name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	p := filepath.Join(dir, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		if _, err := os.Stat(p); err != nil {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}

func xferAdd(x *xfer) *xfer {
	xf.Lock()
	defer xf.Unlock()
	xf.next++
	x.ID = xf.next
	xf.list = append(xf.list, x)
	if len(xf.list) > 12 {
		xf.list = xf.list[len(xf.list)-12:]
	}
	return x
}

func xferList() []xfer {
	xf.Lock()
	defer xf.Unlock()
	out := []xfer{}
	for _, x := range xf.list {
		out = append(out, xfer{ID: x.ID, Name: x.Name, Peer: x.Peer, Dir: x.Dir, Size: x.Size, Done: x.Done, Status: x.Status, Path: x.Path})
	}
	return out
}

// fileMsg handles an incoming file message (fs = start, fd = data, fe = end) addressed to this computer.
func fileMsg(m Msg) {
	key := fmt.Sprintf("%s#%d", m.R, m.I)
	switch m.T {
	case "fs":
		path := uniquePath(downloadDir(), m.S)
		f, err := os.Create(path)
		if err != nil {
			eng.logf("Cannot receive %s: %v", m.S, err)
			return
		}
		x := xferAdd(&xfer{Name: filepath.Base(path), Peer: m.R, Dir: "in", Size: m.Z, Status: "receiving", Path: path, f: f})
		xf.Lock()
		xf.recv[key] = x
		xf.Unlock()
		eng.logf("Receiving %s from %s…", x.Name, m.R)
	case "fd":
		xf.Lock()
		x := xf.recv[key]
		xf.Unlock()
		if x == nil || x.f == nil {
			return
		}
		b, err := base64.StdEncoding.DecodeString(m.S)
		if err == nil {
			_, err = x.f.Write(b)
		}
		xf.Lock()
		x.Done += int64(len(b))
		if err != nil {
			x.Status = "failed"
		}
		xf.Unlock()
	case "fe":
		xf.Lock()
		x := xf.recv[key]
		delete(xf.recv, key)
		xf.Unlock()
		if x == nil {
			return
		}
		x.f.Close()
		xf.Lock()
		if x.Status != "failed" {
			x.Status = "done"
		}
		xf.Unlock()
		eng.logf("Received %s from %s → %s", x.Name, m.R, x.Path)
		if m.B == 1 { // arrived by drag and drop: show it
			revealHook(x.Path)
		}
	}
}

// sendFile streams r to `to` using deliver (which wraps the right session / relay).
func sendFile(self, to, name string, size int64, r io.Reader, drop bool, deliver func(Msg) bool) error {
	x := xferAdd(&xfer{Name: name, Peer: to, Dir: "out", Size: size, Status: "sending"})
	fail := func(err error) error {
		xf.Lock()
		x.Status = "failed"
		xf.Unlock()
		eng.logf("Sending %s failed: %v", name, err)
		return err
	}
	if !deliver(Msg{T: "fs", Q: to, R: self, I: x.ID, S: name, Z: size}) {
		return fail(errors.New("not connected"))
	}
	buf := make([]byte, 192*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if !deliver(Msg{T: "fd", Q: to, R: self, I: x.ID, S: base64.StdEncoding.EncodeToString(buf[:n])}) {
				return fail(errors.New("connection lost"))
			}
			xf.Lock()
			x.Done += int64(n)
			xf.Unlock()
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
	}
	end := Msg{T: "fe", Q: to, R: self, I: x.ID}
	if drop {
		end.B = 1
	}
	deliver(end)
	xf.Lock()
	x.Status = "done"
	xf.Unlock()
	eng.logf("Sent %s to %s", name, to)
	return nil
}

// sendPaths sends dragged files one after another. Folders are skipped.
func sendPaths(self, to string, paths []string, deliver func(Msg) bool) {
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			eng.logf("Cannot send %s: %v", p, err)
			continue
		}
		if st.IsDir() {
			eng.logf("Folders cannot be dragged yet: %s", filepath.Base(p))
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			eng.logf("Cannot send %s: %v", p, err)
			continue
		}
		sendFile(self, to, filepath.Base(p), st.Size(), f, true, deliver)
		f.Close()
	}
}

var revealHook = revealFile

// revealFile opens the file manager with this file selected.
func revealFile(path string) {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("open", "-R", path).Start()
	case "windows":
		exec.Command("explorer", "/select,"+path).Start()
	default:
		exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

func revealFolder(path string) {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("open", path).Start()
	case "windows":
		exec.Command("explorer", path).Start()
	default:
		exec.Command("xdg-open", path).Start()
	}
}

// ---------------------------------------------------------------- updates

type updateInfo struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Notes   string `json:"notes"`
	Newer   bool   `json:"newer"`
}

func verNum(v string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimPrefix(v, "v"), ".") {
		n := 0
		fmt.Sscanf(p, "%d", &n)
		out = append(out, n)
	}
	return out
}

func newerVer(a, b string) bool { // is a newer than b
	x, y := verNum(a), verNum(b)
	for i := 0; i < 3; i++ {
		var xi, yi int
		if i < len(x) {
			xi = x[i]
		}
		if i < len(y) {
			yi = y[i]
		}
		if xi != yi {
			return xi > yi
		}
	}
	return false
}

func checkUpdate(feed string) (updateInfo, error) {
	u := updateInfo{Current: appVersion}
	if feed == "" { // default: the latest release on GitHub (dist/latest.json, written by build.sh)
		feed = defaultUpdateFeed
	}
	if !strings.HasPrefix(feed, "https://") {
		return u, errors.New("set an https:// update feed address in Settings first")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(feed)
	if err != nil {
		return u, err
	}
	defer resp.Body.Close()
	var f struct {
		Version string `json:"version"`
		Mac     string `json:"mac"`
		Win     string `json:"windows"`
		SHAMac  string `json:"sha256_mac"`
		SHAWin  string `json:"sha256_windows"`
		Notes   string `json:"notes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&f); err != nil {
		return u, errors.New("update feed is not valid JSON")
	}
	u.Latest, u.Notes = f.Version, f.Notes
	if runtime.GOOS == "darwin" {
		u.URL, u.SHA256 = f.Mac, f.SHAMac
	} else {
		u.URL, u.SHA256 = f.Win, f.SHAWin
	}
	u.Newer = newerVer(f.Version, appVersion)
	return u, nil
}

// downloadUpdate saves the installer to Downloads, verifies the checksum, and opens it.
func downloadUpdate(u updateInfo) (string, error) {
	if !strings.HasPrefix(u.URL, "https://") {
		return "", errors.New("update has no https download address")
	}
	if len(u.SHA256) != 64 {
		return "", errors.New("update feed has no SHA-256 checksum, refusing to install")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Get(u.URL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	path := uniquePath(downloadDir(), filepath.Base(strings.Split(u.URL, "?")[0]))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 500<<20))
	f.Close()
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), u.SHA256) {
		os.Remove(path)
		return "", errors.New("download failed the SHA-256 check and was deleted")
	}
	revealFolder(path)
	return path, nil
}

// ---------------------------------------------------------------- diagnostics bundle

func diagBundle(state any) (string, error) {
	path := filepath.Join(downloadDir(), "FAI-DeskLink-diagnostics-"+time.Now().Format("20060102-150405")+".zip")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name string, v any) {
		w, _ := zw.Create(name)
		b, _ := json.MarshalIndent(v, "", "  ")
		w.Write(b)
	}
	cfgMu.Lock()
	c := appCfg
	cfgMu.Unlock()
	c.Pass, c.Profiles, c.ID = "(hidden)", nil, "(hidden)"
	add("config.json", c)
	add("state.json", state)
	add("monitor.json", monSnapshot())
	add("system.json", map[string]any{"version": appVersion, "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version(), "time": time.Now().Format(time.RFC3339)})
	w, _ := zw.Create("activity.log")
	if b, err := os.ReadFile(logPath()); err == nil {
		w.Write(b)
	} else {
		eng.mu.Lock()
		w.Write([]byte(strings.Join(eng.logs, "\n")))
		eng.mu.Unlock()
	}
	return path, zw.Close()
}
