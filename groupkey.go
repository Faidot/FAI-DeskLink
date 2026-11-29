package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"
)

// ---------------------------------------------------------------- the group key (2.6.6+)
//
// The person sets one group key, the same on every computer they want together. "Add computer"
// then lists only the computers that have the same key.
//
// Nothing about the key is ever sent in the clear, and nothing on the network identifies a group
// (no fixed group ID that would let someone track or list groups). The computer that searches sends
// a fresh random challenge with each "info" request; a computer that has the key answers with
//
//	proof = HMAC-SHA256(discKey, "faidesklink-group-v1" | challenge | its own random nonce | its fingerprint)
//
// where discKey comes from the key through PBKDF2 (100,000 rounds, the same cost as the link
// itself). Only a computer that knows the key can check the proof. Someone on the network who
// collects proofs can only guess keys offline at the PBKDF2 cost, which is no more than the link
// port already allowed before 2.6.6, so this adds no new weakness. A long key (the Generate button
// makes an 80-bit one) makes guessing hopeless.

const (
	minKeyLen = 8
	maxKeyLen = 128
)

// Key kinds sent while pairing (pairMsg.KS), so both computers agree which key the pair keeps.
const (
	ksAuto   = 1 // made by the app, the person never chose it
	ksChosen = 2 // set or confirmed by the person
)

var discCache = struct {
	sync.Mutex
	key string
	dk  []byte
}{}

// discKey derives the discovery key from the group key (cached: PBKDF2 is slow on purpose).
func discKey(key string) []byte {
	discCache.Lock()
	defer discCache.Unlock()
	if discCache.dk != nil && discCache.key == key {
		return discCache.dk
	}
	base, err := deriveBase(key)
	if err != nil {
		return nil
	}
	h := sha256.New()
	h.Write([]byte("faidesklink-discover-v1"))
	h.Write(base)
	discCache.key, discCache.dk = key, h.Sum(nil)
	return discCache.dk
}

// groupProof proves knowledge of key for one challenge (16 bytes are plenty for a yes/no check).
func groupProof(key string, challenge, nonce []byte, fp string) []byte {
	dk := discKey(key)
	if dk == nil {
		return nil
	}
	m := hmac.New(sha256.New, dk)
	m.Write([]byte("faidesklink-group-v1"))
	m.Write(challenge)
	m.Write(nonce)
	m.Write([]byte(fp))
	return m.Sum(nil)[:16]
}

// answerInfo adds the group proof to an "info" answer when the request carried a challenge.
func answerInfo(req pairMsg) pairMsg {
	me := selfInfo()
	if len(req.Nc) != 16 {
		return me // an older computer is searching: answer as before
	}
	cfgMu.Lock()
	key := appCfg.Pass
	cfgMu.Unlock()
	if len(key) < 4 {
		return me
	}
	nc := make([]byte, 16)
	rand.Read(nc)
	me.Nc, me.Mac = nc, groupProof(key, req.Nc, nc, me.FP)
	return me
}

// groupOf says whether an "info" answer proves the same key: same | other | unknown (older app).
func groupOf(key string, challenge []byte, ans pairMsg) string {
	if len(ans.Nc) != 16 || len(ans.Mac) != 16 {
		return "unknown"
	}
	if hmac.Equal(ans.Mac, groupProof(key, challenge, ans.Nc, ans.FP)) {
		return "same"
	}
	return "other"
}

// checkKey tidies a key the person typed and says what is wrong with it.
func checkKey(k string) (string, error) {
	k = strings.TrimSpace(k)
	n := utf8.RuneCountInString(k)
	switch {
	case n < minKeyLen:
		return "", errors.New("Use at least 8 characters. Longer is safer: press Generate for a strong one.")
	case n > maxKeyLen:
		return "", errors.New("That key is too long (128 characters at most).")
	case strings.ContainsAny(k, "\r\n\t"):
		return "", errors.New("The key cannot contain line breaks or tabs.")
	}
	return k, nil
}

// newTypableKey makes a strong key that is easy to read out and type on another computer:
// 16 characters without look-alikes (no 0/o, 1/l/i), about 79 bits, e.g. "k7m2-q9xp-4hta-wz3e".
func newTypableKey() string {
	const abc = "abcdefghjkmnpqrstuvwxyz23456789"
	var b [16]byte
	out := make([]byte, 0, 19)
	for i := 0; i < 16; {
		rand.Read(b[:1])
		if int(b[0]) >= 256-256%len(abc) { // no modulo bias
			continue
		}
		if i > 0 && i%4 == 0 {
			out = append(out, '-')
		}
		out = append(out, abc[int(b[0])%len(abc)])
		i++
	}
	return string(out)
}

// keyKind is what this computer tells the other one while pairing.
func keyKind() int {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if appCfg.KeySet {
		return ksChosen
	}
	return ksAuto
}

// theyWin decides, the same way on both computers, whether the pair keeps the OTHER computer's key.
// A key the person chose beats one the app made; then the bigger group keeps its key; on a tie the
// computer doing the adding (the initiator) wins. When the other computer is older than 2.6.6 it
// does not send its key kind, so only the old size rule is used (both sides must agree).
func theyWin(meInit bool, myN, theirN, myKS, theirKS int) bool {
	if theirKS != 0 && myKS != theirKS {
		return theirKS > myKS
	}
	if meInit {
		return theirN > myN
	}
	return theirN >= myN
}

// migrateKey runs when the config is loaded. A computer that already has added computers keeps
// its key (the group already shares it), so it counts as set. A brand-new or never-paired
// computer is asked to set one. Someone who finished setup before 2.6.6 already knows the app,
// so the welcome guide is not forced on them (it stays one click away).
func migrateKey(c *Config) {
	if !c.KeySet && len(c.Trusted) > 0 && len(c.Pass) >= 4 {
		c.KeySet = true
	}
	if c.SetupDone {
		c.GuideDone = true
	}
}

// setGroupKey changes this computer's key and restarts linking with it when it was running.
func setGroupKey(k string) error {
	cfgMu.Lock()
	changed := appCfg.Pass != k
	appCfg.Pass, appCfg.KeySet = k, true
	c := appCfg
	saveConfig(appCfg)
	cfgMu.Unlock()
	if changed {
		eng.logf("Group key changed. Only computers with the same key are shown in Add computer and can link.")
		if lk.running() {
			if err := linkStart(c); err != nil {
				eng.logf("Cannot start: %v", err)
			}
		}
	}
	return nil
}

func registerGroupKeyAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	// GET: is the key set, how many computers are added; POST {key} sets it, {generate:true} makes one
	mux.HandleFunc("/api/groupkey", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var b struct {
				Key      string `json:"key"`
				Generate bool   `json:"generate"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b); err != nil {
				http.Error(w, "bad request", 400)
				return
			}
			if b.Generate {
				json.NewEncoder(w).Encode(map[string]string{"key": newTypableKey()})
				return
			}
			k, err := checkKey(b.Key)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			setGroupKey(k)
		}
		cfgMu.Lock()
		st := map[string]any{"set": appCfg.KeySet, "computers": len(appCfg.Trusted)}
		cfgMu.Unlock()
		json.NewEncoder(w).Encode(st)
	}))
	mux.HandleFunc("/api/guide", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST only", 405)
			return
		}
		cfgMu.Lock()
		appCfg.GuideDone = true
		saveConfig(appCfg)
		cfgMu.Unlock()
		w.Write([]byte("ok"))
	}))
}
