package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// Msg is the single wire message. t: enter|leave|mv|btn|wh|key|ret|ping
type Msg struct {
	T string  `json:"t"`
	E string  `json:"e,omitempty"` // host edge on enter
	P float64 `json:"p,omitempty"` // position along the edge, 0..1
	X int     `json:"x,omitempty"`
	Y int     `json:"y,omitempty"`
	B int     `json:"b,omitempty"`
	C int     `json:"c,omitempty"`
	D bool    `json:"d,omitempty"`
	S string  `json:"s,omitempty"` // clipboard text / device name
	N string  `json:"n,omitempty"` // edges with a neighbouring screen
	Z int64   `json:"z,omitempty"` // timestamp (ping/pong) or file size
	F string  `json:"f,omitempty"` // device fingerprint
	Q string  `json:"q,omitempty"` // file target device
	R string  `json:"r,omitempty"` // file origin device
	I int     `json:"i,omitempty"` // file transfer id
	W int     `json:"w,omitempty"` // screen width
	H int     `json:"h,omitempty"` // screen height
	O string  `json:"o,omitempty"` // operating system (hello)
	A []byte  `json:"a,omitempty"` // media payload (audio frame / camera jpeg)
}

var errAuth = errors.New("authentication failed (wrong passphrase?)")

type secureConn struct {
	c                net.Conn
	aead             cipher.AEAD
	sendPre, recvPre byte
	sendN, recvN     uint64
	wmu              sync.Mutex
}

func deriveBase(pass string) ([]byte, error) {
	return pbkdf2.Key(sha256.New, pass, []byte("kmshare-v1"), 100000, 32)
}

func handshake(c net.Conn, base []byte, isHost bool) (*secureConn, error) {
	c.SetDeadline(time.Now().Add(5 * time.Second))
	defer c.SetDeadline(time.Time{})
	mine := make([]byte, 16)
	rand.Read(mine)
	theirs := make([]byte, 16)
	if isHost {
		if _, err := c.Write(mine); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(c, theirs); err != nil {
			return nil, err
		}
	} else {
		if _, err := io.ReadFull(c, theirs); err != nil {
			return nil, err
		}
		if _, err := c.Write(mine); err != nil {
			return nil, err
		}
	}
	saltH, saltC := theirs, mine
	if isHost {
		saltH, saltC = mine, theirs
	}
	h := sha256.New()
	h.Write(base)
	h.Write(saltH)
	h.Write(saltC)
	blk, err := aes.NewCipher(h.Sum(nil))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	sc := &secureConn{c: c, aead: aead, sendPre: 2, recvPre: 1}
	if isHost {
		sc.sendPre, sc.recvPre = 1, 2
	}
	return sc, nil
}

func nonce(pre byte, n uint64) []byte {
	b := make([]byte, 12)
	b[0] = pre
	binary.BigEndian.PutUint64(b[4:], n)
	return b
}

func (s *secureConn) write(m Msg) error {
	pt, _ := json.Marshal(m)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	ct := s.aead.Seal(nil, nonce(s.sendPre, s.sendN), pt, nil)
	s.sendN++
	buf := make([]byte, 4+len(ct))
	binary.BigEndian.PutUint32(buf, uint32(len(ct)))
	copy(buf[4:], ct)
	s.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := s.c.Write(buf)
	return err
}

func (s *secureConn) read() (Msg, error) {
	var m Msg
	s.c.SetReadDeadline(time.Now().Add(4 * time.Second)) // pings arrive every second
	var hdr [4]byte
	if _, err := io.ReadFull(s.c, hdr[:]); err != nil {
		return m, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > 4<<20 {
		return m, errors.New("frame too large")
	}
	ct := make([]byte, n)
	if _, err := io.ReadFull(s.c, ct); err != nil {
		return m, err
	}
	pt, err := s.aead.Open(nil, nonce(s.recvPre, s.recvN), ct, nil)
	if err != nil {
		return m, errAuth
	}
	s.recvN++
	return m, json.Unmarshal(pt, &m)
}

// session wraps a connection with an async, mouse-coalescing writer and heartbeat.
type session struct {
	sc   *secureConn
	out  chan Msg
	done chan struct{}
	once sync.Once
}

func newSession(sc *secureConn) *session {
	s := &session{sc: sc, out: make(chan Msg, 2048), done: make(chan struct{})}
	go s.writer()
	return s
}

// send never blocks: it is called from the keyboard/mouse hooks, and a slow hook freezes
// all input on macOS and gets the hook removed on Windows. A full queue means the connection is dead.
func (s *session) send(m Msg) {
	select {
	case s.out <- m:
	case <-s.done:
	default:
		if m.T != "mv" && m.T != "au" && m.T != "cam" && m.T != "dm" { // media is dropped, never fatal
			go s.close()
		}
	}
}

// sendBlock queues a bulk message (file chunk) and waits instead of dropping when the queue is busy.
func (s *session) sendBlock(m Msg) bool {
	for len(s.out) > 8 {
		select {
		case <-s.done:
			return false
		case <-time.After(4 * time.Millisecond):
		}
	}
	select {
	case s.out <- m:
		return true
	case <-s.done:
		return false
	}
}

func (s *session) close() {
	s.once.Do(func() {
		close(s.done)
		s.sc.c.Close()
	})
}

func (s *session) writer() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var m Msg
		select {
		case <-s.done:
			return
		case <-tick.C:
			m = Msg{T: "ping", Z: time.Now().UnixNano()}
		case m = <-s.out:
		}
		batch := []Msg{m}
	drain:
		for len(batch) < 64 {
			select {
			case n := <-s.out:
				last := &batch[len(batch)-1]
				if n.T == "mv" && last.T == "mv" {
					last.X += n.X
					last.Y += n.Y
				} else {
					batch = append(batch, n)
				}
			default:
				break drain
			}
		}
		for _, b := range batch {
			if err := s.sc.write(b); err != nil {
				s.close()
				return
			}
		}
	}
}
