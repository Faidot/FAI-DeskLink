package main

// In-app updates. dist/latest.json (written by build.sh, published on GitHub and read by the website)
// says which version is newest and gives each platform's installer with its SHA-256. The service
// checks it at start and every few hours; the window shows a popup when a newer version exists.
// "Update now" downloads the installer for this OS and CPU, refuses it unless the SHA-256 matches,
// then hands over to the platform installer (installUpdate in update_<os>.go), which replaces the
// app, keeps settings and added computers (they live in the config folder, not the app) and
// starts the new version.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var defaultUpdateFeed = "https://raw.githubusercontent.com/Faidot/FAI-DeskLink/main/dist/latest.json"
const defaultUpdatePage = "https://github.com/Faidot/FAI-DeskLink"

// tests replace these
var (
	feedClient      = &http.Client{Timeout: 15 * time.Second}
	downloadClient  = &http.Client{Timeout: 20 * time.Minute}
	installUpdateFn = installUpdate
	exitForUpdate   = func() { linkStop(); time.Sleep(300 * time.Millisecond); os.Exit(0) }
	// GitHub's download servers keep each file for up to 5 minutes, separately. Right after a
	// release the feed can already be new while the installer is still the old one (or the other
	// way round), so a checksum mismatch is tried again a few times before it counts as a failure.
	mismatchRetries  = 6
	mismatchWait     = time.Minute
	updateCheckEvery = 6 * time.Hour
)

type updateInfo struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
	Page    string `json:"page"` // where to download by hand if the automatic install fails
	Newer   bool   `json:"newer"`
}

func verNum(v string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".") {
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

// platformKey is this computer's entry in latest.json "files".
func platformKey(goos, goarch string) string {
	arch := "x64"
	if goarch == "arm64" {
		arch = "arm64"
	}
	switch goos {
	case "darwin":
		return "mac" // one universal DMG
	case "windows":
		return "windows_" + arch
	default:
		return "linux_" + arch
	}
}

func feedURL(feed string) string {
	if strings.TrimSpace(feed) == "" {
		return defaultUpdateFeed
	}
	return strings.TrimSpace(feed)
}

// checkUpdate reads the feed. A custom feed that fails (for example an old test branch that was
// deleted, so GitHub answers 404) falls back to the normal feed, so the app can always update.
func checkUpdate(feed string) (updateInfo, error) {
	feed = feedURL(feed)
	u, err := checkFeed(feed)
	if err != nil && feed != defaultUpdateFeed {
		if d, derr := checkFeed(defaultUpdateFeed); derr == nil {
			return d, nil
		}
	}
	return u, err
}

func checkFeed(feed string) (updateInfo, error) {
	u := updateInfo{Current: appVersion, Page: defaultUpdatePage}
	if !strings.HasPrefix(feed, "https://") {
		return u, errors.New("the update feed address must start with https://")
	}
	resp, err := feedClient.Get(feed)
	if err != nil {
		return u, fmt.Errorf("cannot reach the update server: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return u, fmt.Errorf("the update server answered %s", resp.Status)
	}
	type file struct {
		Name   string `json:"name"`
		URL    string `json:"url"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	var f struct {
		Version string          `json:"version"`
		Notes   string          `json:"notes"`
		Repo    string          `json:"repo"`
		Files   map[string]file `json:"files"`
		Mac     string          `json:"mac"` // older feeds: only Mac and Windows x64
		Win     string          `json:"windows"`
		SHAMac  string          `json:"sha256_mac"`
		SHAWin  string          `json:"sha256_windows"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&f); err != nil {
		return u, errors.New("the update feed is not valid JSON")
	}
	u.Latest, u.Notes = strings.TrimSpace(f.Version), f.Notes
	if strings.HasPrefix(f.Repo, "https://") {
		u.Page = f.Repo
	}
	key := platformKey(runtime.GOOS, runtime.GOARCH)
	if x, ok := f.Files[key]; ok {
		u.Name, u.URL, u.Size, u.SHA256 = x.Name, x.URL, x.Size, x.SHA256
	} else if key == "mac" {
		u.URL, u.SHA256 = f.Mac, f.SHAMac
	} else if key == "windows_x64" {
		u.URL, u.SHA256 = f.Win, f.SHAWin
	}
	if u.Name == "" && u.URL != "" {
		u.Name = filepath.Base(strings.Split(u.URL, "?")[0])
	}
	u.Newer = u.URL != "" && newerVer(u.Latest, appVersion)
	return u, nil
}

// ---------------------------------------------------------------- state shown in the window

type updStatus struct {
	mu      sync.Mutex
	avail   *updateInfo // set when a newer version is known
	stage   string      // "" | download | verify | install | restart | failed
	got     int64
	total   int64
	err     string
	checked time.Time
}

var upd updStatus

func updateSnapshot() map[string]any {
	upd.mu.Lock()
	defer upd.mu.Unlock()
	m := map[string]any{"current": appVersion}
	if upd.avail != nil {
		m["available"] = *upd.avail
	}
	if upd.stage != "" {
		m["stage"] = upd.stage
		if upd.total > 0 {
			m["pct"] = int(upd.got * 100 / upd.total)
		}
	}
	if upd.err != "" {
		m["error"] = upd.err
	}
	if !upd.checked.IsZero() {
		m["checked"] = upd.checked.Format("15:04")
	}
	return m
}

func currentFeed() string {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return appCfg.UpdateURL
}

// refreshUpdate checks the feed and remembers the result for the window.
func refreshUpdate() (updateInfo, error) {
	if storeBuild { // the Microsoft Store updates this copy
		return updateInfo{Current: appVersion, Page: storeUpdatesURI}, nil
	}
	u, err := checkUpdate(currentFeed())
	upd.mu.Lock()
	defer upd.mu.Unlock()
	if err != nil {
		return u, err
	}
	upd.checked = time.Now()
	if u.Newer {
		x := u
		upd.avail = &x
	} else {
		upd.avail = nil
	}
	return u, nil
}

// updateLoop checks shortly after start and then every few hours.
func updateLoop() {
	if os.Getenv("KMSHARE_NOUPDATE") != "" || storeBuild { // tests; the Microsoft Store updates its copy
		return
	}
	time.Sleep(20 * time.Second)
	for {
		if u, err := refreshUpdate(); err == nil && u.Newer {
			eng.logf("Update available: version %s", u.Latest)
		}
		time.Sleep(updateCheckEvery)
	}
}

// ---------------------------------------------------------------- download + install

type progressWriter struct{}

func (progressWriter) Write(p []byte) (int, error) {
	upd.mu.Lock()
	upd.got += int64(len(p))
	upd.mu.Unlock()
	return len(p), nil
}

func setStage(stage, err string) {
	upd.mu.Lock()
	upd.stage, upd.err = stage, err
	upd.mu.Unlock()
}

// startUpdate begins download + install in the background. The window follows it through state.
func startUpdate() error {
	if storeBuild {
		return errStoreUpdates
	}
	upd.mu.Lock()
	if s := upd.stage; s != "" && s != "failed" {
		upd.mu.Unlock()
		return errors.New("an update is already running")
	}
	upd.stage, upd.err, upd.got, upd.total = "download", "", 0, 0
	upd.mu.Unlock()
	go func() {
		// re-read the feed here: the window never supplies the download address or checksum
		u, err := refreshUpdate()
		if err == nil && !u.Newer {
			err = errors.New("you already have the newest version")
		}
		var path string
		if err == nil {
			path, err = downloadUpdate(u)
		}
		for i := 0; i < mismatchRetries && errors.Is(err, errChecksum); i++ {
			eng.logf("Update: the download did not match yet (the new version is still reaching the download servers). Trying again in %v", mismatchWait)
			time.Sleep(mismatchWait)
			setStage("download", "")
			if u, err = refreshUpdate(); err == nil && !u.Newer {
				err = errors.New("you already have the newest version")
			}
			if err == nil {
				path, err = downloadUpdate(u)
			}
		}
		if err == nil {
			setStage("install", "")
			eng.logf("Installing version %s", u.Latest)
			err = installUpdateFn(path)
		}
		if err != nil {
			eng.logf("Update failed: %v", err)
			setStage("failed", err.Error())
			return
		}
		setStage("restart", "")
		eng.logf("Restarting with version %s", u.Latest)
		exitForUpdate()
	}()
	return nil
}

var errChecksum = errors.New("the download did not match its SHA-256 checksum, so it was deleted and not installed")

// downloadUpdate saves the installer to a private folder and keeps it only if its SHA-256 matches.
func downloadUpdate(u updateInfo) (string, error) {
	if !strings.HasPrefix(u.URL, "https://") {
		return "", errors.New("the update has no https download address")
	}
	if len(u.SHA256) != 64 {
		return "", errors.New("the update feed has no SHA-256 checksum, so it will not be installed")
	}
	name := filepath.Base(u.Name)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "FAI-DeskLink-update"
	}
	dir := filepath.Join(os.TempDir(), "fai-desklink-update")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	resp, err := downloadClient.Get(u.URL)
	if err != nil {
		return "", fmt.Errorf("download failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download failed: the server answered %s", resp.Status)
	}
	upd.mu.Lock()
	upd.total = u.Size
	if upd.total <= 0 {
		upd.total = resp.ContentLength
	}
	upd.mu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h, progressWriter{}), io.LimitReader(resp.Body, 500<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return "", fmt.Errorf("download failed: %v", err)
	}
	setStage("verify", "")
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), u.SHA256) {
		os.Remove(path)
		return "", errChecksum
	}
	return path, nil
}
