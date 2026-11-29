package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

// fakeFeed serves latest.json and one installer over TLS, like GitHub does.
func fakeFeed(t *testing.T, version string, payload []byte, sum string, legacy bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			f := map[string]any{"app": "FAI DeskLink", "version": version, "notes": "test notes", "repo": "https://example.invalid/repo"}
			if legacy {
				f["mac"], f["sha256_mac"], f["windows"], f["sha256_windows"] = srv.URL+"/pkg", sum, srv.URL+"/pkg", sum
			} else {
				f["files"] = map[string]any{
					platformKey(runtime.GOOS, runtime.GOARCH): map[string]any{"name": "FAI-DeskLink-test.pkg", "url": srv.URL + "/pkg", "size": len(payload), "sha256": sum},
					"other_os": map[string]any{"name": "wrong", "url": srv.URL + "/wrong", "size": 1, "sha256": sum},
				}
			}
			json.NewEncoder(w).Encode(f)
		case "/pkg":
			w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldF, oldD := feedClient, downloadClient
	feedClient, downloadClient = srv.Client(), srv.Client()
	t.Cleanup(func() { feedClient, downloadClient = oldF, oldD })
	return srv
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestPlatformKey(t *testing.T) {
	for _, c := range [][3]string{{"darwin", "arm64", "mac"}, {"darwin", "amd64", "mac"}, {"windows", "amd64", "windows_x64"},
		{"windows", "arm64", "windows_arm64"}, {"linux", "amd64", "linux_x64"}, {"linux", "arm64", "linux_arm64"}} {
		if got := platformKey(c[0], c[1]); got != c[2] {
			t.Errorf("platformKey(%s,%s) = %s, want %s", c[0], c[1], got, c[2])
		}
	}
	if !newerVer("2.3.0", "2.2.0") || !newerVer("2.10.0", "2.9.9") || newerVer("2.2.0", "2.2.0") || newerVer("v2.1.9", "2.2.0") {
		t.Error("newerVer is wrong")
	}
}

func TestCheckUpdatePicksThisPlatform(t *testing.T) {
	p := []byte("installer bytes")
	srv := fakeFeed(t, "99.0.0", p, sum(p), false)
	u, err := checkUpdate(srv.URL + "/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	if !u.Newer || u.Latest != "99.0.0" || u.URL != srv.URL+"/pkg" || u.Name != "FAI-DeskLink-test.pkg" || u.Size != int64(len(p)) || u.Page != "https://example.invalid/repo" {
		t.Fatalf("unexpected %+v", u)
	}
	if _, err := checkUpdate("http://plain.invalid/latest.json"); err == nil {
		t.Fatal("plain http feed accepted")
	}
}

func TestCheckUpdateSameVersionIsNotNewer(t *testing.T) {
	p := []byte("x")
	srv := fakeFeed(t, appVersion, p, sum(p), false)
	if u, err := checkUpdate(srv.URL + "/latest.json"); err != nil || u.Newer {
		t.Fatalf("same version reported as newer: %+v %v", u, err)
	}
}

func TestCheckUpdateLegacyFeed(t *testing.T) {
	if runtime.GOOS != "darwin" && !(runtime.GOOS == "windows" && runtime.GOARCH == "amd64") {
		p := []byte("x")
		srv := fakeFeed(t, "99.0.0", p, sum(p), true)
		if u, _ := checkUpdate(srv.URL + "/latest.json"); u.Newer {
			t.Fatal("a feed without this platform's file must not offer an update")
		}
		return
	}
	p := []byte("x")
	srv := fakeFeed(t, "99.0.0", p, sum(p), true)
	if u, err := checkUpdate(srv.URL + "/latest.json"); err != nil || !u.Newer || u.URL != srv.URL+"/pkg" {
		t.Fatalf("legacy feed: %+v %v", u, err)
	}
}

// runUpdate drives startUpdate with the installer and exit stubbed, and returns the final stage.
func runUpdate(t *testing.T, feed string) (stage, errText, installed string, exited bool) {
	t.Helper()
	cfgMu.Lock()
	old := appCfg.UpdateURL
	appCfg.UpdateURL = feed
	cfgMu.Unlock()
	oldI, oldE := installUpdateFn, exitForUpdate
	t.Cleanup(func() {
		installUpdateFn, exitForUpdate = oldI, oldE
		cfgMu.Lock()
		appCfg.UpdateURL = old
		cfgMu.Unlock()
		upd.mu.Lock()
		upd.stage, upd.err, upd.avail = "", "", nil
		upd.mu.Unlock()
	})
	done := make(chan struct{})
	installUpdateFn = func(path string) error {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		installed = string(b)
		return nil
	}
	exitForUpdate = func() { exited = true; close(done) }
	if err := startUpdate(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s := updateSnapshot()
		if st, _ := s["stage"].(string); st == "failed" {
			e, _ := s["error"].(string)
			return st, e, installed, exited
		}
		select {
		case <-done:
			st, _ := updateSnapshot()["stage"].(string)
			return st, "", installed, exited
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("update did not finish")
	return
}

func TestUpdateDownloadsVerifiesInstallsAndRestarts(t *testing.T) {
	p := []byte("the new FAI DeskLink installer")
	srv := fakeFeed(t, "99.0.0", p, sum(p), false)
	st, e, got, exited := runUpdate(t, srv.URL+"/latest.json")
	if st != "restart" || e != "" || got != string(p) || !exited {
		t.Fatalf("stage=%q err=%q installed=%q exited=%v", st, e, got, exited)
	}
	if s := updateSnapshot(); s["available"] == nil {
		t.Fatal("state should still describe the available version while restarting")
	}
}

func fastMismatchRetry(t *testing.T) {
	oldN, oldW := mismatchRetries, mismatchWait
	mismatchRetries, mismatchWait = 2, 10*time.Millisecond
	t.Cleanup(func() { mismatchRetries, mismatchWait = oldN, oldW })
}

func TestUpdateRefusesWrongChecksum(t *testing.T) {
	fastMismatchRetry(t)
	p := []byte("tampered installer")
	srv := fakeFeed(t, "99.0.0", p, sum([]byte("the real one")), false)
	st, e, got, exited := runUpdate(t, srv.URL+"/latest.json")
	if st != "failed" || got != "" || exited || e == "" {
		t.Fatalf("stage=%q err=%q installed=%q exited=%v", st, e, got, exited)
	}
	if m, _ := os.ReadDir(os.TempDir() + "/fai-desklink-update"); len(m) != 0 {
		t.Fatalf("a download that failed its checksum was kept: %v", m)
	}
}

func TestUpdateNotOfferedWhenUpToDate(t *testing.T) {
	p := []byte("x")
	srv := fakeFeed(t, appVersion, p, sum(p), false)
	st, e, got, _ := runUpdate(t, srv.URL+"/latest.json")
	if st != "failed" || got != "" || e == "" {
		t.Fatalf("stage=%q err=%q installed=%q", st, e, got)
	}
}

// Right after a release GitHub can serve the new feed with the old installer for a few minutes:
// the update waits and tries again instead of failing.
func TestUpdateRetriesWhileDownloadServersCatchUp(t *testing.T) {
	fastMismatchRetry(t)
	p := []byte("the new installer")
	var mu sync.Mutex
	served := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			json.NewEncoder(w).Encode(map[string]any{"version": "99.0.0", "files": map[string]any{
				platformKey(runtime.GOOS, runtime.GOARCH): map[string]any{"name": "x.pkg", "url": "https://" + r.Host + "/pkg", "size": len(p), "sha256": sum(p)}}})
		case "/pkg":
			mu.Lock()
			served++
			old := served == 1
			mu.Unlock()
			if old {
				w.Write([]byte("the old installer, still cached"))
				return
			}
			w.Write(p)
		}
	}))
	t.Cleanup(srv.Close)
	oldF, oldD := feedClient, downloadClient
	feedClient, downloadClient = srv.Client(), srv.Client()
	t.Cleanup(func() { feedClient, downloadClient = oldF, oldD })
	st, e, got, exited := runUpdate(t, srv.URL+"/latest.json")
	if st != "restart" || e != "" || got != string(p) || !exited {
		t.Fatalf("stage=%q err=%q installed=%q exited=%v", st, e, got, exited)
	}
}

// A custom feed on a branch that was deleted (GitHub answers 404) falls back to the normal feed.
func TestCheckUpdateDeadFeedFallsBack(t *testing.T) {
	p := []byte("installer bytes")
	srv := fakeFeed(t, "99.0.0", p, sum(p), false)
	old := defaultUpdateFeed
	defaultUpdateFeed = srv.URL + "/latest.json"
	t.Cleanup(func() { defaultUpdateFeed = old })
	u, err := checkUpdate(srv.URL + "/feat/auto-update/dist/latest.json")
	if err != nil || !u.Newer || u.Latest != "99.0.0" {
		t.Fatalf("no fallback: %+v %v", u, err)
	}
}
