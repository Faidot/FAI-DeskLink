package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

func testJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func near(a, b byte, d int) bool { v := int(a) - int(b); return v <= d && v >= -d }

// A 640x360 picture fills the whole 1280x720 frame with the right studio-level colours.
func TestJPEGToNV12Fills(t *testing.T) {
	out := make([]byte, vcamFrameBytes)
	// pure red: BT.601 studio Y≈81, Cb≈90, Cr≈240
	if err := jpegToNV12(testJPEG(t, 640, 360, color.RGBA{255, 0, 0, 255}), out); err != nil {
		t.Fatal(err)
	}
	y, uv := out[:vcamW*vcamH], out[vcamW*vcamH:]
	for _, p := range [][2]int{{0, 0}, {640, 360}, {1279, 719}} {
		if v := y[p[1]*vcamW+p[0]]; !near(v, 81, 4) {
			t.Fatalf("Y at %v = %d, want about 81", p, v)
		}
	}
	if !near(uv[0], 90, 5) || !near(uv[1], 240, 5) {
		t.Fatalf("colour = %d,%d, want about 90,240", uv[0], uv[1])
	}
}

// A 4:3 picture gets black bars left and right, centred.
func TestJPEGToNV12Letterbox(t *testing.T) {
	out := make([]byte, vcamFrameBytes)
	if err := jpegToNV12(testJPEG(t, 640, 480, color.RGBA{255, 255, 255, 255}), out); err != nil {
		t.Fatal(err)
	}
	y := out[:vcamW*vcamH]
	if y[360*vcamW+10] != 16 || y[360*vcamW+1270] != 16 {
		t.Fatalf("bars are not black: %d %d", y[360*vcamW+10], y[360*vcamW+1270])
	}
	if v := y[360*vcamW+640]; !near(v, 235, 3) {
		t.Fatalf("middle = %d, want about 235 (white)", v)
	}
	if err := jpegToNV12([]byte("not a picture"), out); err == nil {
		t.Fatal("bad JPEG accepted")
	}
}

func TestWaitingPicture(t *testing.T) {
	w := waitingNV12()
	if len(w) != vcamFrameBytes {
		t.Fatal(len(w))
	}
	if v := w[10*vcamW+10]; !near(v, 37, 4) { // dark background
		t.Fatalf("background Y = %d", v)
	}
	if v := w[360*vcamW+620]; v < 100 { // orange camera symbol in the middle
		t.Fatalf("symbol Y = %d", v)
	}
}

// The camera's connection: while it is open the app asks for the other computer's camera and
// sends pictures; when it closes, it stops asking.
func TestVcamConnectionDrivesDemand(t *testing.T) {
	useFakeAudio(t)
	resetDemand(t)
	cfgMu.Lock()
	oldCfg := appCfg
	appCfg.Name = "PC"
	appCfg.Shared = Shared{CamFrom: "MacBook"}
	cfgMu.Unlock()
	t.Cleanup(func() { cfgMu.Lock(); appCfg = oldCfg; cfgMu.Unlock() })
	var mu sync.Mutex
	var sent []Msg
	oldSend := mediaSend
	mediaSend = func(m Msg) { mu.Lock(); sent = append(sent, m); mu.Unlock() }
	t.Cleanup(func() { mediaSend = oldSend })
	asks := func() int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, m := range sent {
			if m.T == "dm" && m.S == "cam" && m.Q == "MacBook" {
				n++
			}
		}
		sent = nil
		return n
	}
	sh := Shared{CamFrom: "MacBook"}

	demandTick(MediaCfg{}, sh, "PC", true)
	if asks() != 0 {
		t.Fatal("asked for the camera while nothing uses it")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go vcamServe(ln)
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("FAIVCAM1 1234\n"))
	r := bufio.NewReader(c)
	readFrame := func() []byte {
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		hdr := make([]byte, 16)
		if _, err := io.ReadFull(r, hdr); err != nil {
			t.Fatal(err)
		}
		if binary.LittleEndian.Uint32(hdr) != vcamMagic || binary.LittleEndian.Uint32(hdr[4:]) != vcamW ||
			binary.LittleEndian.Uint32(hdr[8:]) != vcamH || binary.LittleEndian.Uint32(hdr[12:]) != vcamFrameBytes {
			t.Fatalf("bad header % x", hdr)
		}
		f := make([]byte, vcamFrameBytes)
		if _, err := io.ReadFull(r, f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := readFrame() // no picture yet: the waiting picture
	if !bytes.Equal(f, vcamPicture(nil)) {
		t.Fatal("first frame is not the waiting picture")
	}
	if !vcamInUse() {
		t.Fatal("connection not counted as in use")
	}
	demandTick(MediaCfg{}, sh, "PC", true)
	if asks() != 1 {
		t.Fatal("did not ask for the camera while an app uses it")
	}

	med.Lock()
	med.cams["MacBook"] = &camFrame{jpg: testJPEG(t, 640, 360, color.RGBA{255, 0, 0, 255}), at: time.Now(), from: "MacBook"}
	med.Unlock()
	t.Cleanup(func() { med.Lock(); delete(med.cams, "MacBook"); med.Unlock() })
	for i := 0; i < 5; i++ {
		if f = readFrame(); near(f[0], 81, 4) {
			break
		}
	}
	if !near(f[0], 81, 4) {
		t.Fatalf("the camera picture did not arrive (Y=%d)", f[0])
	}

	c.Close()
	for i := 0; i < 50 && vcamInUse(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if vcamInUse() {
		t.Fatal("still in use after the camera hung up")
	}
	demandTick(MediaCfg{}, sh, "PC", true)
	if asks() != 0 {
		t.Fatal("kept asking after the app stopped")
	}

	// anything that does not say hello is not a camera
	c2, _ := net.Dial("tcp", ln.Addr().String())
	c2.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
	time.Sleep(100 * time.Millisecond)
	if vcamInUse() {
		t.Fatal("a random connection counted as the camera")
	}
	c2.Close()
}

func BenchmarkJPEGToNV12(b *testing.B) {
	t := &testing.T{}
	j := testJPEG(t, 640, 360, color.RGBA{30, 120, 200, 255})
	out := make([]byte, vcamFrameBytes)
	for i := 0; i < b.N; i++ {
		jpegToNV12(j, out)
	}
}
