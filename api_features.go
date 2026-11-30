package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
)

// publicConfig hides secrets (identity, trust tables) from the UI.
func publicConfig(c Config) Config {
	c.ID, c.Trusted, c.Pins, c.Profiles, c.Blocked, c.Seen = "", nil, nil, nil, nil, nil
	return c
}

func trayText() string {
	cfgMu.Lock()
	on := appCfg.TrayLatency
	cfgMu.Unlock()
	if !on {
		return ""
	}
	if w := worstLatency(); w > 0 {
		return fmt.Sprintf("%.0f ms", w)
	}
	return ""
}

func addFeatureState(st map[string]any, c Config) {
	var trusted, profiles []string
	for n := range c.Trusted {
		trusted = append(trusted, n)
	}
	for n := range c.Profiles {
		profiles = append(profiles, n)
	}
	sort.Strings(trusted)
	sort.Strings(profiles)
	st["version"] = appVersion
	st["fp"] = selfFP()
	st["pairing"] = pairList()
	st["incoming"] = inPairList()
	st["adding"] = outPairState()
	st["computers"] = computersState()
	st["transfers"] = xferList()
	st["monitor"] = monSnapshot()
	st["screens"] = scrSnapshot()
	st["trusted"] = trusted
	st["profiles"] = profiles
	st["tray"] = trayText()
	st["downloads"] = downloadDir()
	st["logfile"] = logPath()
	st["update"] = updateSnapshot()
	st["store"] = storeBuild
	st["camWanted"] = camWanted()
	st["demand"] = demandState()
	if r := routeState(); r != nil {
		st["route"] = r
	}
	if r, _ := remoteLayout.Load().(string); r != "" {
		st["remote"] = json.RawMessage(r)
	}
}

func registerFeatureAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	post := func(path string, h func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(path, guard(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				http.Error(w, "POST only", 405)
				return
			}
			h(w, r)
		}))
	}
	post("/api/pair", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		pairDecide(b.Name, b.OK)
		w.Write([]byte("ok"))
	})
	post("/api/untrust", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Name string }
		json.NewDecoder(r.Body).Decode(&b)
		trustRemove(b.Name)
		w.Write([]byte("ok"))
	})
	post("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Theme       string `json:"theme"`
			TrayLatency bool   `json:"trayLatency"`
			UpdateURL   string `json:"updateUrl"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		cfgMu.Lock()
		appCfg.Theme, appCfg.TrayLatency, appCfg.UpdateURL = b.Theme, b.TrayLatency, strings.TrimSpace(b.UpdateURL)
		saveConfig(appCfg)
		cfgMu.Unlock()
		w.Write([]byte("ok"))
	})
	post("/api/route", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			What string `json:"what"` // mouse | kbd | follow
			To   string `json:"to"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		if h := curHost.Load(); h != nil {
			h.route(b.What, b.To)
		} else if cs := curClient.Load(); cs != nil && cs.paired.Load() {
			cs.sess.send(Msg{T: "route", S: b.What, Q: b.To})
		} else {
			http.Error(w, "not linked", 400)
			return
		}
		w.Write([]byte("ok"))
	})
	post("/api/send", func(w http.ResponseWriter, r *http.Request) {
		to := r.URL.Query().Get("to")
		name, _ := url.QueryUnescape(r.URL.Query().Get("name"))
		if to == "" || name == "" {
			http.Error(w, "missing target or file name", 400)
			return
		}
		if err := sendFileTo(to, name, r.ContentLength, r.Body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Write([]byte("ok"))
	})
	post("/api/openlog", func(w http.ResponseWriter, r *http.Request) {
		revealFile(logPath())
		w.Write([]byte("ok"))
	})
	post("/api/openfolder", func(w http.ResponseWriter, r *http.Request) {
		revealFolder(downloadDir())
		w.Write([]byte("ok"))
	})
	post("/api/profile", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Action, Name string }
		json.NewDecoder(r.Body).Decode(&b)
		b.Name = strings.TrimSpace(b.Name)
		if b.Name == "" {
			http.Error(w, "give the profile a name", 400)
			return
		}
		cfgMu.Lock()
		switch b.Action {
		case "save":
			if appCfg.Profiles == nil {
				appCfg.Profiles = map[string]Profile{}
			}
			appCfg.Profiles[b.Name] = profileOf(appCfg)
			appCfg.ActiveProf = b.Name
			saveConfig(appCfg)
			cfgMu.Unlock()
		case "delete":
			delete(appCfg.Profiles, b.Name)
			if appCfg.ActiveProf == b.Name {
				appCfg.ActiveProf = ""
			}
			saveConfig(appCfg)
			cfgMu.Unlock()
		case "load":
			p, ok := appCfg.Profiles[b.Name]
			if !ok {
				cfgMu.Unlock()
				http.Error(w, "no such profile", 404)
				return
			}
			p.applyTo(&appCfg)
			appCfg.ActiveProf = b.Name
			appCfg.Layout = normalizeLayout(appCfg.Layout)
			saveConfig(appCfg)
			c := appCfg
			cfgMu.Unlock()
			eng.mu.Lock()
			was := eng.running
			eng.mu.Unlock()
			if was {
				eng.Stop()
				c.Enabled = true
				if err := eng.Start(c); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
			}
		default:
			cfgMu.Unlock()
			http.Error(w, "unknown action", 400)
			return
		}
		w.Write([]byte("ok"))
	})
	post("/api/update/check", func(w http.ResponseWriter, r *http.Request) {
		u, err := refreshUpdate()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		json.NewEncoder(w).Encode(u)
	})
	post("/api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if err := startUpdate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Write([]byte("ok"))
	})
	post("/api/update/manual", func(w http.ResponseWriter, r *http.Request) { // open the download in the browser
		if storeBuild {
			openBrowser(storeUpdatesURI)
			w.Write([]byte("ok"))
			return
		}
		u, err := refreshUpdate()
		target := u.Page
		if err == nil && strings.HasPrefix(u.URL, "https://") {
			target = u.URL
		}
		openBrowser(target)
		w.Write([]byte("ok"))
	})
	post("/api/diag", func(w http.ResponseWriter, r *http.Request) {
		cfgMu.Lock()
		c := publicConfig(appCfg)
		cfgMu.Unlock()
		path, err := diagBundle(map[string]any{"config": c, "peers": eng.peerNames()})
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		revealFolder(filepath.Dir(path))
		w.Write([]byte(path))
	})
}
