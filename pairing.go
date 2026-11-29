package main

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- "Add computer"
//
// Every running FAI DeskLink answers on a small pairing port (the link port + 2, so 24802).
// It is separate from the link port because only the computer whose keyboard is used listens there.
//
//   info  - anyone on the network may ask for this computer's name, OS and fingerprint (discovery)
//   pair  - X25519 key exchange; both screens show the same 6-digit code; the user of the
//           computer being added approves it. Then both computers trust each other, agree on one
//           group key (the old "passphrase", now made and kept for the user) and link automatically
//           from then on, whenever they are on the same network.
//   forget - a paired computer says it removed this one (proved with the group key)
//
// Messages are single JSON lines. Nothing secret is ever sent in the clear: the group key travels
// encrypted with the key both sides got from the exchange, after the user compared the codes.

const pairOpTimeout = 2 * time.Minute

type pairMsg struct {
	Op   string `json:"op,omitempty"`
	App  string `json:"app,omitempty"`
	V    string `json:"v,omitempty"`
	Name string `json:"name,omitempty"`
	OS   string `json:"os,omitempty"`
	FP   string `json:"fp,omitempty"`
	Pub  []byte `json:"pub,omitempty"`
	Key  []byte `json:"key,omitempty"` // encrypted group key
	N    int    `json:"n,omitempty"`   // how many computers the sender is already paired with
	OK   bool   `json:"ok,omitempty"`
	Err  string `json:"err,omitempty"`
	Mac  []byte `json:"mac,omitempty"`
	Nc   []byte `json:"nc,omitempty"`
	Grp  []byte `json:"grp,omitempty"` // encrypted list of the computers the sender already trusts (2.6.4+)
	KS   int    `json:"ks,omitempty"`  // key kind: 1 made by the app, 2 chosen by the person (2.6.6+)
}

// Peer is one computer found on the network by "Add computer".
type Peer struct {
	Addr   string `json:"addr"`
	Name   string `json:"name"`
	OS     string `json:"os"`
	FP     string `json:"fp"`
	V      string `json:"v"`
	Paired bool   `json:"paired"`
	Group  string `json:"group,omitempty"` // same | other | unknown (2.6.6+: is its group key the same as ours?)
}

func pairPort(port int) int {
	if port <= 0 || port > 65533 {
		port = 24800
	}
	return port + 2
}

func pairListenAddr(port int) string {
	if a := os.Getenv("KMSHARE_PAIR"); a != "" {
		return a
	}
	return ":" + itoa(pairPort(port))
}

// ---------------------------------------------------------------- group key

// newGroupKey makes a random key that nobody needs to type (26 base32 characters = 130 bits).
func newGroupKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "fdl-" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// ensureGroupKey gives this computer a key when it has none yet (fresh install).
func ensureGroupKey() string {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if len(appCfg.Pass) < 4 {
		appCfg.Pass = newGroupKey()
		saveConfig(appCfg)
	}
	return appCfg.Pass
}

func trustedCount() int {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return len(appCfg.Trusted)
}

// ---------------------------------------------------------------- blocked computers

func isBlocked(fp string) bool {
	if fp == "" {
		return false
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	_, ok := appCfg.Blocked[fp]
	return ok
}

func blockSet(fp, name string, on bool) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if on {
		if appCfg.Blocked == nil {
			appCfg.Blocked = map[string]string{}
		}
		appCfg.Blocked[fp] = name
	} else {
		delete(appCfg.Blocked, fp)
	}
	saveConfig(appCfg)
}

var blockedSaid = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// blockedLog notes (at most once a minute) that a removed computer tried to connect.
func blockedLog(name string) {
	blockedSaid.Lock()
	say := time.Since(blockedSaid.m[name]) > time.Minute
	if say {
		blockedSaid.m[name] = time.Now()
	}
	blockedSaid.Unlock()
	if say {
		eng.logf("%s was removed from your computers. Add it again to connect.", name)
	}
}

// forgetLocal removes a computer from this one's trust tables (it was removed, here or there).
func forgetLocal(name string) (fp string) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	fp = appCfg.Trusted[name]
	delete(appCfg.Trusted, name)
	delete(appCfg.Seen, fp)
	for a, f := range appCfg.Pins {
		if f == fp {
			delete(appCfg.Pins, a)
		}
	}
	saveConfig(appCfg)
	return fp
}

// ---------------------------------------------------------------- crypto helpers

func pairCode(shared, pubA, pubB []byte) string {
	h := sha256.New()
	h.Write([]byte("faidesklink-pair-code"))
	h.Write(shared)
	h.Write(pubA)
	h.Write(pubB)
	n := binary.BigEndian.Uint32(h.Sum(nil)[:4]) % 1000000
	return fmt.Sprintf("%03d %03d", n/1000, n%1000)
}

func pairAEAD(shared, pubA, pubB []byte) (cipher.AEAD, error) {
	h := sha256.New()
	h.Write([]byte("faidesklink-pair-key"))
	h.Write(shared)
	h.Write(pubA)
	h.Write(pubB)
	blk, err := aes.NewCipher(h.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// seal/open use a distinct nonce per direction (1 = initiator, 2 = responder); each side sends once.
func pairSeal(a cipher.AEAD, dir byte, key string) []byte {
	nc := make([]byte, a.NonceSize())
	nc[0] = dir
	return a.Seal(nil, nc, []byte(key), []byte("group-key"))
}

func pairOpen(a cipher.AEAD, dir byte, b []byte) (string, error) {
	nc := make([]byte, a.NonceSize())
	nc[0] = dir
	p, err := a.Open(nil, nc, b, []byte("group-key"))
	if err != nil {
		return "", errors.New("the pairing message was damaged")
	}
	if len(p) < 4 || len(p) > 256 {
		return "", errors.New("bad group key")
	}
	return string(p), nil
}

func forgetMac(key, fp string, nc []byte) []byte {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte("faidesklink-forget:" + fp + ":"))
	m.Write(nc)
	return m.Sum(nil)
}

// ---------------------------------------------------------------- wire

type pairWire struct {
	c net.Conn
	r *bufio.Reader
}

func newPairWire(c net.Conn) *pairWire { return &pairWire{c: c, r: bufio.NewReaderSize(c, 4096)} }

func (w *pairWire) send(m pairMsg) error {
	b, _ := json.Marshal(m)
	_, err := w.c.Write(append(b, '\n'))
	return err
}

func (w *pairWire) recv(d time.Duration) (pairMsg, error) {
	var m pairMsg
	w.c.SetReadDeadline(time.Now().Add(d))
	line, err := w.r.ReadSlice('\n')
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(line, &m)
}

func selfInfo() pairMsg {
	cfgMu.Lock()
	c := appCfg
	cfgMu.Unlock()
	return pairMsg{App: "FAI-DeskLink", V: appVersion, Name: c.Name, OS: osOf(c), FP: selfFP()}
}

// ---------------------------------------------------------------- incoming requests (being added)

// inPair is a request from another computer to pair with this one, shown in the app with its code.
type inPair struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OS   string `json:"os"`
	FP   string `json:"fp"`
	Code string `json:"code"`
	ch   chan bool
}

var inPairs = struct {
	sync.Mutex
	m map[string]*inPair
}{m: map[string]*inPair{}}

func inPairList() []inPair {
	inPairs.Lock()
	defer inPairs.Unlock()
	out := []inPair{}
	for _, p := range inPairs.m {
		out = append(out, inPair{ID: p.ID, Name: p.Name, OS: p.OS, FP: p.FP, Code: p.Code})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func inPairDecide(id string, ok bool) bool {
	inPairs.Lock()
	p := inPairs.m[id]
	inPairs.Unlock()
	if p == nil {
		return false
	}
	select {
	case p.ch <- ok:
	default:
	}
	return true
}

// pairAutoAccept is for tests: accept every request without a person.
var pairAutoAccept = os.Getenv("KMSHARE_PAIR_AUTOACCEPT") == "1"

var pairSrv struct {
	sync.Mutex
	ln net.Listener
}

// startPairService listens for "Add computer" requests until the app quits.
func startPairService(port int) {
	ln, err := net.Listen("tcp", pairListenAddr(port))
	if err != nil {
		eng.logf("Add computer: cannot listen on port %d: %v", pairPort(port), err)
		return
	}
	pairSrv.Lock()
	pairSrv.ln = ln
	pairSrv.Unlock()
	sem := make(chan struct{}, 32)
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case sem <- struct{}{}:
			go func() { defer func() { <-sem }(); pairServe(c) }()
		default:
			c.Close()
		}
	}
}

func pairServe(c net.Conn) {
	defer c.Close()
	w := newPairWire(c)
	m, err := w.recv(5 * time.Second)
	if err != nil {
		return
	}
	c.SetWriteDeadline(time.Now().Add(pairOpTimeout + 30*time.Second))
	switch m.Op {
	case "info":
		w.send(answerInfo(m))
	case "pair":
		pairRespond(w, m)
	case "forget":
		forgetRespond(w, m)
	}
}

func pairRespond(w *pairWire, m pairMsg) {
	me := selfInfo()
	fail := func(s string) { w.send(pairMsg{Err: s}) }
	if m.FP == "" || len(m.Pub) != 32 || m.Name == "" {
		fail("bad request")
		return
	}
	if m.FP == me.FP {
		fail("that is this computer")
		return
	}
	curve := ecdh.X25519()
	theirPub, err := curve.NewPublicKey(m.Pub)
	if err != nil {
		fail("bad key")
		return
	}
	priv, _ := curve.GenerateKey(rand.Reader)
	shared, err := priv.ECDH(theirPub)
	if err != nil {
		fail("bad key")
		return
	}
	pubI, pubR := m.Pub, priv.PublicKey().Bytes()
	code := pairCode(shared, pubI, pubR)
	a, _ := pairAEAD(shared, pubI, pubR)
	name := cleanName(m.Name)
	me.Pub = pubR
	if err := w.send(me); err != nil {
		return
	}
	req := &inPair{ID: newID()[:12], Name: name, OS: m.OS, FP: m.FP, Code: code, ch: make(chan bool, 1)}
	inPairs.Lock()
	inPairs.m[req.ID] = req
	inPairs.Unlock()
	defer func() {
		inPairs.Lock()
		delete(inPairs.m, req.ID)
		inPairs.Unlock()
	}()
	eng.logf("%s wants to connect to this computer. Check the code %s on both screens.", name, code)
	ok := pairAutoAccept
	if !ok {
		// end early if the other computer cancels (it closes the connection)
		gone := make(chan struct{})
		go func() {
			w.c.SetReadDeadline(time.Time{})
			w.r.Peek(1)
			close(gone)
		}()
		select {
		case ok = <-req.ch:
		case <-gone:
			eng.logf("%s cancelled adding this computer", name)
			return
		case <-time.After(pairOpTimeout):
			eng.logf("Nobody answered %s in time", name)
		}
		w.c.SetReadDeadline(time.Now()) // stop the watcher before reading again
		<-gone
	}
	if !ok {
		fail("declined on " + me.Name)
		eng.logf("You declined %s", name)
		return
	}
	key := ensureGroupKey()
	n, ks := trustedCount(), keyKind()
	if err := w.send(pairMsg{OK: true, Key: pairSeal(a, 2, key), N: n, KS: ks, Grp: sealGroup(a, 4)}); err != nil {
		return
	}
	r, err := w.recv(20 * time.Second)
	if err != nil || len(r.Key) == 0 {
		eng.logf("Adding %s did not finish", name)
		return
	}
	theirKey, err := pairOpen(a, 1, r.Key)
	if err != nil {
		eng.logf("Adding %s failed: %v", name, err)
		return
	}
	w.send(pairMsg{OK: true})
	// a chosen key wins, then the bigger group's key; on a tie the one adding wins (see theyWin)
	addr, _, _ := net.SplitHostPort(w.c.RemoteAddr().String())
	adopt := theyWin(false, n, r.N, ks, r.KS)
	finishPair(name, m.FP, m.OS, addr, theirKey, adopt, adopt && r.KS == ksChosen, openGroup(a, 3, r.Grp))
}

func forgetRespond(w *pairWire, m pairMsg) {
	cfgMu.Lock()
	key := appCfg.Pass
	var name string
	for n, f := range appCfg.Trusted {
		if f == m.FP {
			name = n
		}
	}
	cfgMu.Unlock()
	if name == "" || len(m.Nc) < 16 || !hmac.Equal(m.Mac, forgetMac(key, m.FP, m.Nc)) {
		w.send(pairMsg{Err: "not paired"})
		return
	}
	w.send(pairMsg{OK: true})
	forgetLocal(name)
	eng.logf("%s removed this computer", name)
	if trustedCount() == 0 { // nothing left to link with: stop, and stop using the old key
		linkStop()
		cfgMu.Lock()
		appCfg.Pass, appCfg.KeySet = newGroupKey(), false // the app asks for a new group key
		appCfg.Enabled = false
		saveConfig(appCfg)
		cfgMu.Unlock()
	}
}

// finishPair trusts the other computer, adopts its key when it wins and (re)starts linking.
//
// Pairing is between two computers, but linking is with the whole group: the computer that joins
// the other's group usually links with a third computer that has the keyboard and mouse (for
// example a Mac added from a Mac that is linked to a PC). So the one joining also trusts the
// computers the other already trusts (members), and the other one tells its group about the new
// computer over its link. Without this the newcomer stays on "Looking…": it reaches the host, and
// the host waits for somebody to approve it on its own screen.
func finishPair(name, fp, osName, addr string, theirKey string, adopt, chosen bool, members map[string]string) {
	trustSet(name, fp)
	if adopt {
		trustMembers(members)
	}
	blockSet(fp, "", false)
	rememberPeers([]Peer{{Addr: addr, Name: name, FP: fp, OS: osName}})
	cfgMu.Lock()
	if adopt {
		if appCfg.Pass != theirKey {
			eng.logf("This computer now uses the group key of %s", name)
		}
		appCfg.Pass = theirKey
		appCfg.KeySet = appCfg.KeySet || chosen
	}
	appCfg.Enabled = true
	c := appCfg
	saveConfig(appCfg)
	cfgMu.Unlock()
	eng.logf("Added %s. They will connect by themselves from now on.", name)
	if !adopt && lk.running() { // same key as before: no need to drop the current links
		announceTrust(name, fp)
		lk.poke()
		return
	}
	if err := linkStart(c); err != nil {
		eng.logf("Cannot start: %v", err)
	}
}

// ---------------------------------------------------------------- the group shares who is in it

// groupList is a copy of the computers this one trusts (name -> fingerprint).
func groupList() map[string]string {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return maps.Clone(appCfg.Trusted)
}

// sealGroup encrypts groupList for the computer being paired (dir 3 = initiator, 4 = responder;
// 1 and 2 are used by the group key, so every message under the pairing key has its own nonce).
func sealGroup(a cipher.AEAD, dir byte) []byte {
	b, _ := json.Marshal(groupList())
	nc := make([]byte, a.NonceSize())
	nc[0] = dir
	return a.Seal(nil, nc, b, []byte("group-members"))
}

// openGroup decrypts a sealGroup list; nil when the other computer is older or the data is bad.
func openGroup(a cipher.AEAD, dir byte, b []byte) map[string]string {
	if len(b) == 0 || len(b) > 64<<10 {
		return nil
	}
	nc := make([]byte, a.NonceSize())
	nc[0] = dir
	p, err := a.Open(nil, nc, b, []byte("group-members"))
	if err != nil {
		return nil
	}
	var m map[string]string
	if json.Unmarshal(p, &m) != nil {
		return nil
	}
	return m
}

// trustMembers adds the computers of the group this one just joined (never replaces an entry).
func trustMembers(members map[string]string) {
	for n, fp := range members {
		trustAdd(n, fp, false)
	}
}

// trustAdd trusts a computer another member of the group vouched for. A known name keeps its
// fingerprint unless replace is set (a member just paired with it). A computer waiting on this one
// for approval with that fingerprint is let in. It reports whether anything changed.
func trustAdd(name, fp string, replace bool) bool {
	name = cleanName(name)
	if name == "device" || fp == "" || fp == selfFP() || isBlocked(fp) {
		return false
	}
	cfgMu.Lock()
	if name == appCfg.Name {
		cfgMu.Unlock()
		return false
	}
	old, known := appCfg.Trusted[name]
	changed := old != fp && (!known || replace)
	if changed {
		if appCfg.Trusted == nil {
			appCfg.Trusted = map[string]string{}
		}
		for n, f := range appCfg.Trusted { // one name per computer: it may have been renamed
			if f == fp {
				delete(appCfg.Trusted, n)
			}
		}
		appCfg.Trusted[name] = fp
		saveConfig(appCfg)
	}
	cfgMu.Unlock()
	pairs.Lock()
	r := pairs.m[name]
	pairs.Unlock()
	if r != nil && r.FP == fp {
		pairDecide(name, true)
	}
	if changed {
		eng.logf("%s joined your computers", name)
	}
	return changed
}

// trustMsgs lists this computer's trusted computers as link messages (except one name).
func trustMsgs(except string) []Msg {
	var out []Msg
	for n, fp := range groupList() {
		if n != except {
			out = append(out, Msg{T: "trust", S: n, F: fp})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].S < out[j].S })
	return out
}

// trustRecv handles a "trust" message from a linked computer (from = its name, "" on a client).
// The host passes new entries on to its other computers.
func trustRecv(from string, m Msg) {
	if !trustAdd(m.S, m.F, m.D) {
		return
	}
	if h := curHost.Load(); h != nil {
		h.broadcast(m, from)
	}
}

// announceTrust tells the linked computers that this one just added name.
func announceTrust(name, fp string) {
	m := Msg{T: "trust", S: name, F: fp, D: true}
	if h := curHost.Load(); h != nil {
		h.broadcast(m, name)
		return
	}
	if cs := curClient.Load(); cs != nil && cs.paired.Load() {
		cs.sess.send(m)
	}
}

// ---------------------------------------------------------------- outgoing (adding a computer)

type outPair struct {
	mu     sync.Mutex
	ID     string `json:"id"`
	Addr   string `json:"addr"`
	Name   string `json:"name"`
	Code   string `json:"code"`
	State  string `json:"state"` // connecting | waiting | done | failed | cancelled
	Err    string `json:"err,omitempty"`
	cancel chan struct{}
	conn   net.Conn
}

var outPairs = struct {
	sync.Mutex
	cur *outPair
}{}

func outPairState() any {
	outPairs.Lock()
	p := outPairs.cur
	outPairs.Unlock()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return map[string]string{"id": p.ID, "addr": p.Addr, "name": p.Name, "code": p.Code, "state": p.State, "err": p.Err}
}

func (p *outPair) set(f func(p *outPair)) {
	p.mu.Lock()
	f(p)
	p.mu.Unlock()
}

// pairStart begins adding the computer at addr (host or host:port of its pairing service).
func pairStart(addr string) *outPair {
	p := &outPair{ID: newID()[:12], Addr: addr, State: "connecting", cancel: make(chan struct{})}
	outPairs.Lock()
	if old := outPairs.cur; old != nil {
		old.stop()
	}
	outPairs.cur = p
	outPairs.Unlock()
	go p.run()
	return p
}

func pairCancel() {
	outPairs.Lock()
	p := outPairs.cur
	outPairs.Unlock()
	if p != nil {
		p.stop()
	}
}

func (p *outPair) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.State == "connecting" || p.State == "waiting" {
		p.State = "cancelled"
		close(p.cancel)
		if p.conn != nil {
			p.conn.Close()
		}
	}
}

func (p *outPair) fail(err string) {
	p.set(func(p *outPair) {
		if p.State != "cancelled" {
			p.State, p.Err = "failed", err
		}
	})
}

func pairTarget(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	cfgMu.Lock()
	port := appCfg.Port
	cfgMu.Unlock()
	return net.JoinHostPort(addr, itoa(pairPort(port)))
}

func (p *outPair) run() {
	c, err := net.DialTimeout("tcp", pairTarget(p.Addr), 3*time.Second)
	if err != nil {
		p.fail("Could not reach that computer. Is FAI DeskLink open on it, and is its firewall allowing it?")
		return
	}
	defer c.Close()
	p.set(func(p *outPair) { p.conn = c })
	select {
	case <-p.cancel:
		return
	default:
	}
	w := newPairWire(c)
	curve := ecdh.X25519()
	priv, _ := curve.GenerateKey(rand.Reader)
	me := selfInfo()
	me.Op, me.Pub, me.N = "pair", priv.PublicKey().Bytes(), trustedCount()
	c.SetWriteDeadline(time.Now().Add(pairOpTimeout + 30*time.Second))
	if err := w.send(me); err != nil {
		p.fail("Connection lost")
		return
	}
	r, err := w.recv(5 * time.Second)
	if err != nil || r.Err != "" || len(r.Pub) != 32 {
		p.fail(orStr(r.Err, "That computer did not answer. Update FAI DeskLink on it to 2.2 or newer."))
		return
	}
	if r.FP == me.FP {
		p.fail("That is this computer")
		return
	}
	theirPub, err := curve.NewPublicKey(r.Pub)
	if err != nil {
		p.fail("bad key")
		return
	}
	shared, err := priv.ECDH(theirPub)
	if err != nil {
		p.fail("bad key")
		return
	}
	pubI, pubR := me.Pub, r.Pub
	code := pairCode(shared, pubI, pubR)
	a, _ := pairAEAD(shared, pubI, pubR)
	name := cleanName(r.Name)
	p.set(func(p *outPair) { p.Name, p.Code, p.State = name, code, "waiting" })
	eng.logf("Adding %s: check that it shows the code %s and press Allow there", name, code)
	ans, err := w.recv(pairOpTimeout + 10*time.Second)
	if err != nil || !ans.OK || len(ans.Key) == 0 {
		select {
		case <-p.cancel:
			return
		default:
		}
		p.fail(orStr(ans.Err, "No answer from "+name))
		return
	}
	theirKey, err := pairOpen(a, 2, ans.Key)
	if err != nil {
		p.fail(err.Error())
		return
	}
	key := ensureGroupKey()
	n, ks := trustedCount(), keyKind()
	if err := w.send(pairMsg{Key: pairSeal(a, 1, key), N: n, KS: ks, Grp: sealGroup(a, 3)}); err != nil {
		p.fail("Connection lost")
		return
	}
	if fin, err := w.recv(10 * time.Second); err != nil || !fin.OK {
		p.fail("Connection lost")
		return
	}
	adopt := theyWin(true, n, ans.N, ks, ans.KS)
	finishPair(name, r.FP, r.OS, p.Addr, theirKey, adopt, adopt && ans.KS == ksChosen, openGroup(a, 4, ans.Grp))
	p.set(func(p *outPair) { p.State = "done" })
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---------------------------------------------------------------- discovery

// discover asks every address on the local network for a FAI DeskLink pairing service.
func discover() []Peer {
	cfgMu.Lock()
	port := appCfg.Port
	cfgMu.Unlock()
	var targets []string
	if s := os.Getenv("KMSHARE_PAIRPEERS"); s != "" { // tests
		targets = strings.Split(s, ",")
	} else {
		own := map[string]bool{}
		for _, ip := range localIPs() {
			own[ip] = true
		}
		for _, ip := range scanTargets() {
			if !own[ip] {
				targets = append(targets, net.JoinHostPort(ip, itoa(pairPort(port))))
			}
		}
	}
	self := selfFP()
	key := ensureGroupKey()
	discKey(key) // derive once before the many answers arrive
	cfgMu.Lock()
	trusted := map[string]bool{}
	for _, f := range appCfg.Trusted {
		trusted[f] = true
	}
	cfgMu.Unlock()
	var mu sync.Mutex
	seen := map[string]bool{}
	found := []Peer{}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 256)
	for _, t := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(t string) {
			defer wg.Done()
			defer func() { <-sem }()
			ch := make([]byte, 16)
			rand.Read(ch)
			m, err := pairInfo(t, ch)
			if err != nil || m.App != "FAI-DeskLink" || m.FP == "" || m.FP == self {
				return
			}
			host, _, _ := net.SplitHostPort(t)
			addr := host
			if os.Getenv("KMSHARE_PAIRPEERS") != "" {
				addr = t
			}
			mu.Lock()
			if !seen[m.FP] {
				seen[m.FP] = true
				found = append(found, Peer{Addr: addr, Name: cleanName(m.Name), OS: m.OS, FP: m.FP, V: m.V, Paired: trusted[m.FP], Group: groupOf(key, ch, m)})
			}
			mu.Unlock()
		}(t)
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found
}

// pairInfo asks one address for its name and, with a fresh challenge, for proof of the group key.
func pairInfo(target string, challenge []byte) (pairMsg, error) {
	c, err := net.DialTimeout("tcp", target, 600*time.Millisecond)
	if err != nil {
		return pairMsg{}, err
	}
	defer c.Close()
	w := newPairWire(c)
	c.SetWriteDeadline(time.Now().Add(time.Second))
	if err := w.send(pairMsg{Op: "info", Nc: challenge}); err != nil {
		return pairMsg{}, err
	}
	return w.recv(1500 * time.Millisecond)
}

// forgetRemote tells a removed computer to drop this one (best effort).
func forgetRemote(addr, key string) {
	if addr == "" {
		return
	}
	c, err := net.DialTimeout("tcp", pairTarget(addr), 2*time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	w := newPairWire(c)
	nc := make([]byte, 16)
	rand.Read(nc)
	fp := selfFP()
	c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	w.send(pairMsg{Op: "forget", FP: fp, Nc: nc, Mac: forgetMac(key, fp, nc)})
	w.recv(3 * time.Second)
}

// ---------------------------------------------------------------- the list of computers

// Computer is one row on the Computers page.
type Computer struct {
	Name      string `json:"name"`
	FP        string `json:"fp"`
	OS        string `json:"os,omitempty"`
	Addr      string `json:"addr,omitempty"`
	Connected bool   `json:"connected"`
	Me        bool   `json:"me,omitempty"`
}

// rememberPeers keeps where added computers were last found (shown on their cards, used by Remove).
func rememberPeers(ps []Peer) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	changed := false
	for _, p := range ps {
		if !slices.Contains(slices.Collect(maps.Values(appCfg.Trusted)), p.FP) {
			continue
		}
		if old, ok := appCfg.Seen[p.FP]; ok {
			if p.OS == "" {
				p.OS = old.OS
			}
			if old == p {
				continue
			}
		}
		if appCfg.Seen == nil {
			appCfg.Seen = map[string]Peer{}
		}
		p.Paired = false
		appCfg.Seen[p.FP] = p
		changed = true
	}
	if changed {
		saveConfig(appCfg)
	}
}

func computersState() []Computer {
	cfgMu.Lock()
	c := appCfg
	trusted := maps.Clone(c.Trusted)
	seen := maps.Clone(c.Seen)
	cfgMu.Unlock()
	linked := map[string]bool{}
	for _, d := range devicesState() {
		linked[d] = true
	}
	eng.mu.Lock()
	for _, p := range eng.peers {
		linked[p] = true
	}
	eng.mu.Unlock()
	out := []Computer{{Name: c.Name, FP: selfFP(), OS: osOf(c), Me: true, Connected: true}}
	names := make([]string, 0, len(trusted))
	for n := range trusted {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fp := trusted[n]
		r := Computer{Name: n, FP: fp, Connected: linked[n]}
		if p, ok := seen[fp]; ok {
			r.OS, r.Addr = p.OS, p.Addr
		}
		out = append(out, r)
	}
	return out
}

// ---------------------------------------------------------------- API

func registerPairAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	post := func(path string, h func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(path, guard(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				http.Error(w, "POST only", 405)
				return
			}
			h(w, r)
		}))
	}
	// GET: look for FAI DeskLink computers on the network
	mux.HandleFunc("/api/discover", guard(func(w http.ResponseWriter, r *http.Request) {
		ps := discover()
		rememberPeers(ps)
		json.NewEncoder(w).Encode(ps)
	}))
	post("/api/add", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Addr string }
		json.NewDecoder(r.Body).Decode(&b)
		b.Addr = strings.TrimSpace(b.Addr)
		if b.Addr == "" {
			http.Error(w, "choose a computer", 400)
			return
		}
		p := pairStart(b.Addr)
		w.Write([]byte(p.ID))
	})
	post("/api/add/cancel", func(w http.ResponseWriter, r *http.Request) {
		pairCancel()
		w.Write([]byte("ok"))
	})
	post("/api/add/answer", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID string
			OK bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		if !inPairDecide(b.ID, b.OK) {
			http.Error(w, "that request has ended", 404)
			return
		}
		w.Write([]byte("ok"))
	})
	post("/api/remove", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Name string }
		json.NewDecoder(r.Body).Decode(&b)
		cfgMu.Lock()
		fp, ok := appCfg.Trusted[b.Name]
		key := appCfg.Pass
		cfgMu.Unlock()
		if !ok {
			http.Error(w, "not in your computers", 404)
			return
		}
		cfgMu.Lock()
		addrs := []string{appCfg.Seen[fp].Addr}
		cfgMu.Unlock()
		var drop func()
		if h := curHost.Load(); h != nil {
			h.mu.Lock()
			if pe := h.peers[b.Name]; pe != nil {
				addrs = append(addrs, pe.ip)
				drop = pe.sess.close
			}
			h.mu.Unlock()
		} else if cs := curClient.Load(); cs != nil && cs.hostName == b.Name {
			if h, _, err := net.SplitHostPort(cs.addr); err == nil {
				addrs = append(addrs, h)
			} else {
				addrs = append(addrs, cs.addr)
			}
			drop = func() { eng.Stop(); lk.poke() }
		}
		if s := os.Getenv("KMSHARE_PAIRPEERS"); s != "" { // tests
			addrs = strings.Split(s, ",")
		}
		forgetLocal(b.Name)
		blockSet(fp, b.Name, true)
		eng.logf("Removed %s", b.Name)
		go func() {
			done := map[string]bool{}
			for _, a := range addrs {
				if a != "" && !done[a] {
					done[a] = true
					forgetRemote(a, key)
				}
			}
			if drop != nil {
				drop()
			}
		}()
		w.Write([]byte("ok"))
	})
}
