package main

import "sync"

// pcmQueue buffers received sound for a player. It keeps latency low: when more than
// maxQ frames are waiting (the network delivered a burst) the oldest are dropped.
type pcmQueue struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func newPCMQueue(frames int) *pcmQueue { return &pcmQueue{max: frames * aBytes} }

func (q *pcmQueue) push(b []byte) {
	q.mu.Lock()
	q.buf = append(q.buf, b...)
	if over := len(q.buf) - q.max; over > 0 {
		over = (over + 3) &^ 3
		if over > len(q.buf) {
			over = len(q.buf)
		}
		q.buf = append(q.buf[:0], q.buf[over:]...)
	}
	q.mu.Unlock()
}

// fill copies up to len(dst) bytes into dst and pads the rest with silence.
func (q *pcmQueue) fill(dst []byte) int {
	q.mu.Lock()
	n := copy(dst, q.buf)
	q.buf = append(q.buf[:0], q.buf[n:]...)
	q.mu.Unlock()
	for i := n; i < len(dst); i++ {
		dst[i] = 0
	}
	return n
}

func (q *pcmQueue) size() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.buf)
}

// framer cuts a byte stream into aBytes-sized frames.
type framer struct {
	buf []byte
	fn  func([]byte)
}

func (f *framer) add(b []byte) {
	f.buf = append(f.buf, b...)
	for len(f.buf) >= aBytes {
		f.fn(f.buf[:aBytes])
		f.buf = f.buf[aBytes:]
	}
	if cap(f.buf) > 8*aBytes && len(f.buf) < aBytes {
		f.buf = append([]byte(nil), f.buf...)
	}
}
