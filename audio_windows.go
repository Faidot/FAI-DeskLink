package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Windows sound: microphones and speakers through winmm (waveIn/waveOut with event
// callbacks, no cgo), and "this computer's sound" through WASAPI loopback capture.

var (
	winmm                = syscall.NewLazyDLL("winmm.dll")
	pWaveInGetNumDevs    = winmm.NewProc("waveInGetNumDevs")
	pWaveInGetDevCaps    = winmm.NewProc("waveInGetDevCapsW")
	pWaveInOpen          = winmm.NewProc("waveInOpen")
	pWaveInPrepare       = winmm.NewProc("waveInPrepareHeader")
	pWaveInUnprepare     = winmm.NewProc("waveInUnprepareHeader")
	pWaveInAddBuffer     = winmm.NewProc("waveInAddBuffer")
	pWaveInStart         = winmm.NewProc("waveInStart")
	pWaveInReset         = winmm.NewProc("waveInReset")
	pWaveInClose         = winmm.NewProc("waveInClose")
	pWaveOutGetNumDevs   = winmm.NewProc("waveOutGetNumDevs")
	pWaveOutGetDevCaps   = winmm.NewProc("waveOutGetDevCapsW")
	pWaveOutOpen         = winmm.NewProc("waveOutOpen")
	pWaveOutPrepare      = winmm.NewProc("waveOutPrepareHeader")
	pWaveOutUnprepare    = winmm.NewProc("waveOutUnprepareHeader")
	pWaveOutWrite        = winmm.NewProc("waveOutWrite")
	pWaveOutReset        = winmm.NewProc("waveOutReset")
	pWaveOutClose        = winmm.NewProc("waveOutClose")
	pCreateEvent         = kernel32.NewProc("CreateEventW")
	pWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	pCloseHandle         = kernel32.NewProc("CloseHandle")
	pGlobalFree          = kernel32.NewProc("GlobalFree")
	ole32                = syscall.NewLazyDLL("ole32.dll")
	pCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	pCoUninitialize      = ole32.NewProc("CoUninitialize")
	pCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
)

const (
	waveMapper    = 0xFFFFFFFF
	callbackEvent = 0x50000
	whdrDone      = 1
	nBufs         = 4
)

type waveFormat struct {
	Tag            uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

var pcmWF = waveFormat{1, aCh, aRate, aRate * 4, 4, 16, 0}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

// gmem returns fixed, zeroed memory outside the Go heap (the driver keeps these pointers).
func gmem(n int) uintptr {
	p, _, _ := pGlobalAlloc.Call(0x40, uintptr(n))
	return p
}

type winAudio struct{}

func newAudio() audioSys { return winAudio{} }

func (winAudio) loopbackNote() string { return "" }

func waveDevs(num, caps *syscall.LazyProc, capsSize int) []audioDev {
	n, _, _ := num.Call()
	var out []audioDev
	for i := uintptr(0); i < n; i++ {
		buf := make([]byte, capsSize)
		if r, _, _ := caps.Call(i, uintptr(unsafe.Pointer(&buf[0])), uintptr(capsSize)); r != 0 {
			continue
		}
		name := make([]uint16, 32)
		for j := range name {
			name[j] = binary.LittleEndian.Uint16(buf[8+2*j:])
		}
		out = append(out, audioDev{ID: strconv.Itoa(int(i)), Name: syscall.UTF16ToString(name)})
	}
	return out
}

func (winAudio) inputs() []audioDev  { return waveDevs(pWaveInGetNumDevs, pWaveInGetDevCaps, 80) }
func (winAudio) outputs() []audioDev { return waveDevs(pWaveOutGetNumDevs, pWaveOutGetDevCaps, 84) }

func devID(id string) uintptr {
	if n, err := strconv.Atoi(id); err == nil && n >= 0 {
		return uintptr(n)
	}
	return waveMapper
}

func (a winAudio) capture(id string, loop bool, fn func([]byte)) (func(), error) {
	if loop {
		return wasapiLoopback(fn)
	}
	ev, _, _ := pCreateEvent.Call(0, 0, 0, 0)
	var h uintptr
	if r, _, _ := pWaveInOpen.Call(uintptr(unsafe.Pointer(&h)), devID(id), uintptr(unsafe.Pointer(&pcmWF)), ev, 0, callbackEvent); r != 0 {
		pCloseHandle.Call(ev)
		return nil, fmt.Errorf("cannot open the microphone (error %d). Check Settings → Privacy & security → Microphone → Let desktop apps access your microphone", r)
	}
	var hdrs [nBufs]*waveHdr
	for i := range hdrs {
		p := gmem(int(unsafe.Sizeof(waveHdr{})))
		hd := (*waveHdr)(unsafe.Pointer(p))
		hd.Data, hd.BufferLength = gmem(aBytes), aBytes
		pWaveInPrepare.Call(h, p, unsafe.Sizeof(waveHdr{}))
		pWaveInAddBuffer.Call(h, p, unsafe.Sizeof(waveHdr{}))
		hdrs[i] = hd
	}
	pWaveInStart.Call(h)
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		fr := &framer{fn: fn}
		for !stop.Load() {
			pWaitForSingleObject.Call(ev, 100)
			for _, hd := range hdrs {
				if hd.Flags&whdrDone == 0 || stop.Load() {
					continue
				}
				if n := hd.BytesRecorded; n > 0 {
					fr.add(unsafe.Slice((*byte)(unsafe.Pointer(hd.Data)), n))
				}
				hd.Flags &^= whdrDone
				hd.BytesRecorded = 0
				pWaveInAddBuffer.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(waveHdr{}))
			}
		}
		pWaveInReset.Call(h)
		for _, hd := range hdrs {
			pWaveInUnprepare.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(waveHdr{}))
		}
		pWaveInClose.Call(h)
		pCloseHandle.Call(ev)
	}()
	return func() { stop.Store(true); <-done }, nil
}

type winOut struct {
	q    *pcmQueue
	stop atomic.Bool
}

func (o *winOut) Write(b []byte) { o.q.push(b) }
func (o *winOut) Close()         { o.stop.Store(true) }

func (winAudio) play(id string) (audioOut, error) {
	ev, _, _ := pCreateEvent.Call(0, 0, 0, 0)
	var h uintptr
	if r, _, _ := pWaveOutOpen.Call(uintptr(unsafe.Pointer(&h)), devID(id), uintptr(unsafe.Pointer(&pcmWF)), ev, 0, callbackEvent); r != 0 {
		pCloseHandle.Call(ev)
		return nil, fmt.Errorf("cannot open the speakers (error %d)", r)
	}
	o := &winOut{q: newPCMQueue(6)}
	go func() {
		var hdrs [3]*waveHdr
		for i := range hdrs {
			p := gmem(int(unsafe.Sizeof(waveHdr{})))
			hd := (*waveHdr)(unsafe.Pointer(p))
			hd.Data, hd.BufferLength = gmem(aBytes), aBytes
			pWaveOutPrepare.Call(h, p, unsafe.Sizeof(waveHdr{}))
			hd.Flags |= whdrDone // free to fill
			hdrs[i] = hd
		}
		for !o.stop.Load() {
			for _, hd := range hdrs {
				if hd.Flags&whdrDone == 0 {
					continue
				}
				o.q.fill(unsafe.Slice((*byte)(unsafe.Pointer(hd.Data)), aBytes))
				hd.Flags &^= whdrDone
				pWaveOutWrite.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(waveHdr{}))
			}
			pWaitForSingleObject.Call(ev, 100)
		}
		pWaveOutReset.Call(h)
		for _, hd := range hdrs {
			pWaveOutUnprepare.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(waveHdr{}))
		}
		pWaveOutClose.Call(h)
		pCloseHandle.Call(ev)
	}()
	return o, nil
}

// ---------------------------------------------------------------- WASAPI loopback

type guid struct {
	D1     uint32
	D2, D3 uint16
	D4     [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = guid{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioClient         = guid{0x1CB9AD4C, 0xDBFA, 0x4C32, [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidIAudioCaptureClient  = guid{0xC8ADBD64, 0xE71E, 0x48A0, [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
)

// com calls method i of a COM object.
func com(obj uintptr, i int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func release(obj uintptr) {
	if obj != 0 {
		com(obj, 2)
	}
}

func hr(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("0x%08X", uint32(r))
	}
	return nil
}

// wasapiLoopback captures what the default speakers play.
func wasapiLoopback(fn func([]byte)) (func(), error) {
	ready := make(chan error, 1)
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pCoInitializeEx.Call(0, 0)
		defer pCoUninitialize.Call()
		var enum, dev, client, capt uintptr
		defer func() { release(capt); release(client); release(dev); release(enum) }()
		fail := func(what string, r uintptr) {
			ready <- fmt.Errorf("cannot capture this computer's sound (%s %v)", what, hr(r))
		}
		if r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, 0x17,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enum))); hr(r) != nil {
			fail("device list", r)
			return
		}
		if r := com(enum, 4, 0 /* eRender */, 0 /* eConsole */, uintptr(unsafe.Pointer(&dev))); hr(r) != nil {
			fail("speakers", r)
			return
		}
		if r := com(dev, 3, uintptr(unsafe.Pointer(&iidIAudioClient)), 0x17, 0, uintptr(unsafe.Pointer(&client))); hr(r) != nil {
			fail("activate", r)
			return
		}
		// Ask Windows to convert to our format; fall back to the device's own mix format.
		const loopback, autoconvert, srcQuality = 0x00020000, 0x80000000, 0x08000000
		wf := pcmWF
		conv := false
		var rate, chans int
		if r := com(client, 3, 0, loopback|autoconvert|srcQuality, 2000000, 0, uintptr(unsafe.Pointer(&wf)), 0); hr(r) != nil {
			var mix uintptr
			if r := com(client, 8, uintptr(unsafe.Pointer(&mix))); hr(r) != nil {
				fail("format", r)
				return
			}
			m := (*waveFormat)(unsafe.Pointer(mix))
			rate, chans = int(m.SamplesPerSec), int(m.Channels)
			isFloat := m.Tag == 3 || (m.Tag == 0xFFFE && m.BitsPerSample == 32)
			r := com(client, 3, 0, loopback, 2000000, 0, mix, 0)
			pCoTaskMemFree.Call(mix)
			if hr(r) != nil || !isFloat || chans < 1 {
				fail("initialize", r)
				return
			}
			conv = true
		}
		if r := com(client, 14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&capt))); hr(r) != nil {
			fail("capture client", r)
			return
		}
		if r := com(client, 10); hr(r) != nil {
			fail("start", r)
			return
		}
		ready <- nil
		fr := &framer{fn: fn}
		rs := &resampler{from: rate}
		for !stop.Load() {
			time.Sleep(10 * time.Millisecond)
			for {
				var n uint32
				if hr(com(capt, 5, uintptr(unsafe.Pointer(&n)))) != nil || n == 0 {
					break
				}
				var data uintptr
				var frames, flags uint32
				if hr(com(capt, 3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&flags)), 0, 0)) != nil {
					break
				}
				silent := flags&2 != 0
				if !conv {
					b := make([]byte, frames*4)
					if !silent {
						copy(b, unsafe.Slice((*byte)(unsafe.Pointer(data)), frames*4))
					}
					fr.add(b)
				} else {
					var f []float32
					if !silent {
						f = unsafe.Slice((*float32)(unsafe.Pointer(data)), int(frames)*chans)
					} else {
						f = make([]float32, int(frames)*chans)
					}
					fr.add(rs.convert(f, chans))
				}
				com(capt, 4, uintptr(frames))
			}
		}
		com(client, 11)
	}()
	if err := <-ready; err != nil {
		<-done
		return nil, err
	}
	return func() { stop.Store(true); <-done }, nil
}

// resampler turns float frames at any rate/channel count into 48 kHz 16-bit stereo.
type resampler struct {
	from int
	pos  float64
	last [2]float32
}

func (r *resampler) convert(in []float32, ch int) []byte {
	n := len(in) / ch
	get := func(i, c int) float32 {
		if i < 0 {
			return r.last[c]
		}
		if c >= ch {
			c = ch - 1
		}
		return in[i*ch+c]
	}
	step := float64(r.from) / aRate
	var out []byte
	for ; r.pos < float64(n); r.pos += step {
		i := int(r.pos)
		fr := float32(r.pos - float64(i))
		for c := 0; c < 2; c++ {
			v := get(i-1, c)*(1-fr) + get(i, c)*fr
			s := int(math.Round(float64(v) * 32767))
			if s > 32767 {
				s = 32767
			} else if s < -32768 {
				s = -32768
			}
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(s)))
		}
	}
	r.pos -= float64(n)
	if n > 0 {
		r.last = [2]float32{get(n-1, 0), get(n-1, 1)}
	}
	return out
}

var _ = errors.New
