package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- FAI DeskLink Camera (Windows 11)
//
// On Windows 11 the other computer's shared camera also appears as a real camera called
// "FAI DeskLink Camera", which Meet, Zoom, Teams, the Camera app, OBS and every other app can
// pick. It is made by vcam/fai_camera.cpp, a Media Foundation media source that Windows' camera
// service (Frame Server) loads; no driver, so no paid certificate (see vcam/README.md).
//
// While an app streams from it, the camera connects to this app on 127.0.0.1:24803 and receives
// pictures: 1280x720 NV12, one per new camera picture from the other computer (about 10 a
// second; the camera repeats the latest one at 30 per second). That connection is also how we
// know "an app here is using the camera": camNeeded asks the other computer to switch its camera
// on while at least one connection is open, and it switches off a few seconds after the app
// stops (see demand.go).
//
// Wire format, little endian: the camera sends one line "FAIVCAM1 <pid>\n"; then the app sends
// frames of [magic "FVF1"][width][height][length] (uint32 each) followed by length bytes of NV12.

const (
	vcamName       = "FAI DeskLink Camera"
	vcamAddr       = "127.0.0.1:24803"
	vcamW, vcamH   = 1280, 720
	vcamFrameBytes = vcamW * vcamH * 3 / 2
	vcamMagic      = 0x31465646 // "FVF1"
)

var vc = struct {
	sync.Mutex
	users   int    // open camera connections = apps streaming from the camera now
	on      bool   // the camera is added to Windows right now
	err     string // why it is not on
	ln      net.Listener
	pic     *camFrame // the camera picture last converted…
	nv12    []byte    // …and the result
	waiting []byte    // "waiting for the camera" picture
}{}

// vcamInUse: is some app on this computer streaming from the FAI DeskLink Camera right now?
func vcamInUse() bool {
	vc.Lock()
	defer vc.Unlock()
	return vc.users > 0
}

// vcamServe accepts the camera's connections until ln is closed.
func vcamServe(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go vcamConn(c)
	}
}

func vcamConn(c net.Conn) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReaderSize(c, 64).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "FAIVCAM1") {
		return
	}
	c.SetReadDeadline(time.Time{})
	vc.Lock()
	vc.users++
	first := vc.users == 1
	vc.Unlock()
	if first {
		eng.logf("An app is using the %s", vcamName)
		go mediaTick() // ask for the camera now, not at the next tick
	}
	defer func() {
		vc.Lock()
		vc.users--
		last := vc.users == 0
		vc.Unlock()
		if last {
			eng.logf("No app uses the %s now: the other computer's camera switches off", vcamName)
		}
	}()
	closed := make(chan struct{})
	go func() { // the camera never sends more; a read ends when it hangs up
		var b [1]byte
		for {
			if _, err := c.Read(b[:]); err != nil {
				close(closed)
				return
			}
		}
	}()
	tick := time.NewTicker(33 * time.Millisecond)
	defer tick.Stop()
	var sentPic *camFrame
	var sentAt time.Time
	hdr := make([]byte, 16)
	binary.LittleEndian.PutUint32(hdr[0:], vcamMagic)
	binary.LittleEndian.PutUint32(hdr[4:], vcamW)
	binary.LittleEndian.PutUint32(hdr[8:], vcamH)
	binary.LittleEndian.PutUint32(hdr[12:], vcamFrameBytes)
	for {
		select {
		case <-closed:
			return
		case <-tick.C:
		}
		pic := vcamSource()
		if pic == sentPic && time.Since(sentAt) < time.Second {
			continue // nothing new; still send once a second so a hung-up camera is noticed
		}
		frame := vcamPicture(pic)
		c.SetWriteDeadline(time.Now().Add(3 * time.Second))
		if _, err := c.Write(hdr); err != nil {
			return
		}
		if _, err := c.Write(frame); err != nil {
			return
		}
		sentPic, sentAt = pic, time.Now()
	}
}

// vcamSource is the newest picture from the computer whose camera is shared (nil = none).
func vcamSource() *camFrame {
	from := sharedNow().CamFrom
	if from == "" || from == myName() {
		return nil
	}
	med.Lock()
	defer med.Unlock()
	if f := med.cams[from]; f != nil && time.Since(f.at) < staleAt {
		return f
	}
	return nil
}

// vcamPicture converts pic (nil = waiting) once and shares the result between connections.
func vcamPicture(pic *camFrame) []byte {
	vc.Lock()
	defer vc.Unlock()
	if pic == nil {
		if vc.waiting == nil {
			vc.waiting = waitingNV12()
		}
		return vc.waiting
	}
	if pic != vc.pic {
		out := make([]byte, vcamFrameBytes)
		if jpegToNV12(pic.jpg, out) != nil {
			if vc.waiting == nil {
				vc.waiting = waitingNV12()
			}
			return vc.waiting
		}
		vc.pic, vc.nv12 = pic, out
	}
	return vc.nv12
}

// ---------------------------------------------------------------- picture conversion

// Video NV12 uses "studio" levels (Y 16–235, colour 16–240); JPEG uses 0–255.
var lumaLUT, chromaLUT = func() (y, c [256]byte) {
	for i := 0; i < 256; i++ {
		y[i] = byte(16 + (i*219+127)/255)
		c[i] = byte(128 + ((i-128)*224+(sign(i-128)*127))/255)
	}
	return
}()

func sign(v int) int {
	if v < 0 {
		return -1
	}
	return 1
}

// jpegToNV12 decodes a camera picture and fits it into a 1280x720 NV12 frame (black bars if the
// shape differs), smoothing when it scales.
func jpegToNV12(jpg []byte, out []byte) error {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return err
	}
	return imageToNV12(img, out)
}

func imageToNV12(img image.Image, out []byte) error {
	yc, ok := img.(*image.YCbCr)
	if !ok { // not what browsers make; convert the slow way
		b := img.Bounds()
		yc = image.NewYCbCr(b, image.YCbCrSubsampleRatio444)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				Y, cb, cr := color.RGBToYCbCr(uint8(r>>8), uint8(g>>8), uint8(bl>>8))
				yc.Y[yc.YOffset(x, y)] = Y
				ci := yc.COffset(x, y)
				yc.Cb[ci], yc.Cr[ci] = cb, cr
			}
		}
	}
	b := yc.Rect
	sw, sh := b.Dx(), b.Dy()
	if sw < 2 || sh < 2 {
		return image.ErrFormat
	}
	// fit inside 1280x720, even sizes and offsets (NV12 colour is per 2x2 block)
	dw, dh := vcamW, sh*vcamW/sw
	if dh > vcamH {
		dw, dh = sw*vcamH/sh, vcamH
	}
	dw, dh = max(2, dw&^1), max(2, dh&^1)
	dx, dy := ((vcamW-dw)/2)&^1, ((vcamH-dh)/2)&^1
	yPlane, uv := out[:vcamW*vcamH], out[vcamW*vcamH:]
	if dw != vcamW || dh != vcamH { // black bars
		for i := range yPlane {
			yPlane[i] = 16
		}
		for i := range uv {
			uv[i] = 128
		}
	}
	ySrc := yc.Y[yc.YOffset(b.Min.X, b.Min.Y):]
	resample(yPlane[dy*vcamW+dx:], vcamW, 1, dw, dh, ySrc, yc.YStride, sw, sh, &lumaLUT)
	cw, ch := chromaSize(yc.SubsampleRatio, sw, sh)
	ci := yc.COffset(b.Min.X, b.Min.Y)
	o := (dy/2)*vcamW + dx
	resample(uv[o:], vcamW, 2, dw/2, dh/2, yc.Cb[ci:], yc.CStride, cw, ch, &chromaLUT)
	resample(uv[o+1:], vcamW, 2, dw/2, dh/2, yc.Cr[ci:], yc.CStride, cw, ch, &chromaLUT)
	return nil
}

func chromaSize(r image.YCbCrSubsampleRatio, w, h int) (int, int) {
	switch r {
	case image.YCbCrSubsampleRatio422:
		return (w + 1) / 2, h
	case image.YCbCrSubsampleRatio420:
		return (w + 1) / 2, (h + 1) / 2
	case image.YCbCrSubsampleRatio440:
		return w, (h + 1) / 2
	case image.YCbCrSubsampleRatio411:
		return (w + 3) / 4, h
	case image.YCbCrSubsampleRatio410:
		return (w + 3) / 4, (h + 1) / 2
	}
	return w, h
}

// resample scales one plane (sw x sh) to dw x dh with bilinear smoothing, writing every step-th
// byte of dst and mapping each value through lut.
func resample(dst []byte, dstStride, step, dw, dh int, src []byte, srcStride, sw, sh int, lut *[256]byte) {
	if dw <= 0 || dh <= 0 {
		return
	}
	xi := make([]int32, dw)
	xf := make([]int32, dw)
	for x := 0; x < dw; x++ {
		p := ((2*x+1)*sw*256)/(2*dw) - 128 // source position in 1/256 pixels, pixel centres aligned
		p = min(max(p, 0), (sw-1)*256)
		xi[x], xf[x] = int32(p>>8), int32(p&255)
	}
	for y := 0; y < dh; y++ {
		p := ((2*y+1)*sh*256)/(2*dh) - 128
		p = min(max(p, 0), (sh-1)*256)
		y0, fy := p>>8, int32(p&255)
		y1 := min(y0+1, sh-1)
		r0, r1 := src[y0*srcStride:], src[y1*srcStride:]
		d := dst[y*dstStride:]
		for x := 0; x < dw; x++ {
			i0 := xi[x]
			i1 := min(i0+1, int32(sw-1))
			fx := xf[x]
			top := int32(r0[i0])*(256-fx) + int32(r0[i1])*fx
			bot := int32(r1[i0])*(256-fx) + int32(r1[i1])*fx
			v := (top*(256-fy) + bot*fy + 32768) >> 16
			d[x*step] = lut[byte(v)]
		}
	}
}

// waitingNV12 is shown while the other computer's camera is not coming in: a dark picture with
// the orange camera symbol.
func waitingNV12() []byte {
	img := image.NewRGBA(image.Rect(0, 0, vcamW, vcamH))
	bg := color.RGBA{0x17, 0x18, 0x1c, 0xff}
	fg := color.RGBA{0xff, 0x6b, 0x3d, 0xff}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, 0xff
	}
	cx, cy := vcamW/2, vcamH/2
	// rounded body 180x130 and a lens "flap" on the right
	for y := cy - 65; y < cy+65; y++ {
		for x := cx - 120; x < cx+60; x++ {
			dx, dy := 0, 0
			if x < cx-100 {
				dx = cx - 100 - x
			} else if x > cx+40 {
				dx = x - (cx + 40)
			}
			if y < cy-45 {
				dy = cy - 45 - y
			} else if y > cy+45 {
				dy = y - (cy + 45)
			}
			if dx*dx+dy*dy <= 400 {
				img.Set(x, y, fg)
			}
		}
	}
	for x := cx + 70; x < cx+130; x++ {
		h := (x - (cx + 70)) * 50 / 60
		for y := cy - 15 - h; y <= cy+15+h; y++ {
			img.Set(x, y, fg)
		}
	}
	out := make([]byte, vcamFrameBytes)
	yc := image.NewYCbCr(img.Rect, image.YCbCrSubsampleRatio444)
	for y := 0; y < vcamH; y++ {
		for x := 0; x < vcamW; x++ {
			p := img.Pix[y*img.Stride+x*4:]
			Y, cb, cr := color.RGBToYCbCr(p[0], p[1], p[2])
			yc.Y[y*yc.YStride+x], yc.Cb[y*yc.CStride+x], yc.Cr[y*yc.CStride+x] = Y, cb, cr
		}
	}
	imageToNV12(yc, out)
	return out
}

// vcamStateMap is shown on the Sound & Camera page.
func vcamStateMap(cfg MediaCfg) map[string]any {
	st := vcamPlatformState()
	vc.Lock()
	defer vc.Unlock()
	st["name"], st["on"], st["inUse"], st["err"], st["off"] = vcamName, vc.on, vc.users > 0, vc.err, cfg.NoVcam
	return st
}

func registerVcamAPI(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/vcam", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Query().Get("do") == "install" {
			startVcamInstall()
		}
		json.NewEncoder(w).Encode(vcamStateMap(mediaCfg()))
	}))
}
