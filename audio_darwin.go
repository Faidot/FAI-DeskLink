package main

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// macOS sound through AudioToolbox AudioQueues (no cgo). Callbacks run on a CFRunLoop owned
// by a locked Go thread, the same way the keyboard/mouse event tap does.

type asbd struct {
	SampleRate                                                float64
	FormatID, FormatFlags, BytesPerPacket, FramesPerPacket    uint32
	BytesPerFrame, ChannelsPerFrame, BitsPerChannel, Reserved uint32
}

type aoAddr struct{ Selector, Scope, Element uint32 }

var (
	aqNewInput      func(f *asbd, cb, user, rl, mode uintptr, flags uint32, q *uintptr) int32
	aqNewOutput     func(f *asbd, cb, user, rl, mode uintptr, flags uint32, q *uintptr) int32
	aqAlloc         func(q uintptr, size uint32, buf *uintptr) int32
	aqEnqueue       func(q, buf uintptr, n uint32, desc uintptr) int32
	aqStart         func(q, ts uintptr) int32
	aqStop          func(q uintptr, immediate bool) int32
	aqDispose       func(q uintptr, immediate bool) int32
	aqSetProp       func(q uintptr, id uint32, data unsafe.Pointer, size uint32) int32
	aoGetSize       func(obj uint32, a *aoAddr, qs uint32, q uintptr, size *uint32) int32
	aoGetData       func(obj uint32, a *aoAddr, qs uint32, q uintptr, size *uint32, out unsafe.Pointer) int32
	cfRunLoopGet    func() uintptr
	cfRunLoopRunIn  func(mode uintptr, sec float64, once bool) int32
	cfStrGetCString func(s uintptr, buf *byte, n int, enc uint32) bool
	cfStrCreate     func(alloc uintptr, s string, enc uint32) uintptr
	cfRel           func(uintptr)
	cfDefaultMode   uintptr
	aqInCB, aqOutCB uintptr
	audioErr        error
	aqMap           sync.Map // id -> *aqState
	aqNext          atomic.Uintptr
)

type aqState struct {
	q       uintptr
	stop    atomic.Bool
	fr      *framer
	queue   *pcmQueue
	scratch []byte
}

func init() {
	audioErr = func() error {
		at, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return err
		}
		ca, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return err
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return err
		}
		purego.RegisterLibFunc(&aqNewInput, at, "AudioQueueNewInput")
		purego.RegisterLibFunc(&aqNewOutput, at, "AudioQueueNewOutput")
		purego.RegisterLibFunc(&aqAlloc, at, "AudioQueueAllocateBuffer")
		purego.RegisterLibFunc(&aqEnqueue, at, "AudioQueueEnqueueBuffer")
		purego.RegisterLibFunc(&aqStart, at, "AudioQueueStart")
		purego.RegisterLibFunc(&aqStop, at, "AudioQueueStop")
		purego.RegisterLibFunc(&aqDispose, at, "AudioQueueDispose")
		purego.RegisterLibFunc(&aqSetProp, at, "AudioQueueSetProperty")
		purego.RegisterLibFunc(&aoGetSize, ca, "AudioObjectGetPropertyDataSize")
		purego.RegisterLibFunc(&aoGetData, ca, "AudioObjectGetPropertyData")
		purego.RegisterLibFunc(&cfRunLoopGet, cf, "CFRunLoopGetCurrent")
		purego.RegisterLibFunc(&cfRunLoopRunIn, cf, "CFRunLoopRunInMode")
		purego.RegisterLibFunc(&cfStrGetCString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&cfStrCreate, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&cfRel, cf, "CFRelease")
		sym, err := purego.Dlsym(cf, "kCFRunLoopDefaultMode")
		if err != nil {
			return err
		}
		cfDefaultMode = *(*uintptr)(unsafe.Pointer(sym))
		aqInCB = purego.NewCallback(func(user, q, buf, ts, n, desc uintptr) {
			v, ok := aqMap.Load(user)
			if !ok {
				return
			}
			s := v.(*aqState)
			size := *(*uint32)(unsafe.Pointer(buf + 16))
			data := *(*uintptr)(unsafe.Pointer(buf + 8))
			if size > 0 && data != 0 && !s.stop.Load() {
				s.fr.add(unsafe.Slice((*byte)(unsafe.Pointer(data)), size))
			}
			if !s.stop.Load() {
				aqEnqueue(q, buf, 0, 0)
			}
		})
		aqOutCB = purego.NewCallback(func(user, q, buf uintptr) {
			v, ok := aqMap.Load(user)
			if !ok {
				return
			}
			s := v.(*aqState)
			capacity := *(*uint32)(unsafe.Pointer(buf))
			data := *(*uintptr)(unsafe.Pointer(buf + 8))
			n := uint32(aBytes)
			if n > capacity {
				n = capacity
			}
			s.queue.fill(unsafe.Slice((*byte)(unsafe.Pointer(data)), n))
			*(*uint32)(unsafe.Pointer(buf + 16)) = n
			if !s.stop.Load() {
				aqEnqueue(q, buf, 0, 0)
			}
		})
		return nil
	}()
}

type macAudio struct{}

func newAudio() audioSys { return macAudio{} }

var pcmFormat = asbd{SampleRate: aRate, FormatID: 0x6c70636d /* lpcm */, FormatFlags: 4 | 8, /* signed int, packed */
	BytesPerPacket: 4, FramesPerPacket: 1, BytesPerFrame: 4, ChannelsPerFrame: 2, BitsPerChannel: 16}

func cfString(s uintptr) string {
	if s == 0 {
		return ""
	}
	buf := make([]byte, 512)
	if !cfStrGetCString(s, &buf[0], len(buf), 0x08000100) {
		return ""
	}
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

func coreAudioDevices(scope uint32) []audioDev {
	if audioErr != nil {
		return nil
	}
	a := aoAddr{0x64657623 /* dev# */, 0x676c6f62 /* glob */, 0}
	var size uint32
	if aoGetSize(1, &a, 0, 0, &size) != 0 || size == 0 {
		return nil
	}
	ids := make([]uint32, size/4)
	if aoGetData(1, &a, 0, 0, &size, unsafe.Pointer(&ids[0])) != 0 {
		return nil
	}
	var out []audioDev
	for _, id := range ids[:size/4] {
		st := aoAddr{0x73746d23 /* stm# */, scope, 0}
		var n uint32
		if aoGetSize(id, &st, 0, 0, &n) != 0 || n == 0 {
			continue
		}
		str := func(sel uint32) string {
			var s uintptr
			sz := uint32(8)
			ad := aoAddr{sel, 0x676c6f62, 0}
			if aoGetData(id, &ad, 0, 0, &sz, unsafe.Pointer(&s)) != 0 || s == 0 {
				return ""
			}
			defer cfRel(s)
			return cfString(s)
		}
		uid, name := str(0x75696420 /* uid  */), str(0x6c6e616d /* lnam */)
		if uid != "" {
			out = append(out, audioDev{ID: uid, Name: name})
		}
	}
	return out
}

func (macAudio) inputs() []audioDev  { return coreAudioDevices(0x696e7074) }
func (macAudio) outputs() []audioDev { return coreAudioDevices(0x6f757470) }

func (macAudio) loopbackNote() string {
	return "On a Mac, choose a loopback device (for example the free BlackHole) as the sound source, and set it as the Mac's output in Sound settings."
}

// runQueue creates an AudioQueue on a dedicated run-loop thread and keeps that loop running
// until the queue is stopped.
func runQueue(input bool, dev string, s *aqState) error {
	if audioErr != nil {
		return fmt.Errorf("sound is not available: %v", audioErr)
	}
	id := aqNext.Add(1)
	aqMap.Store(id, s)
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer aqMap.Delete(id)
		rl := cfRunLoopGet()
		f := pcmFormat
		var st int32
		if input {
			st = aqNewInput(&f, aqInCB, id, rl, cfDefaultMode, 0, &s.q)
		} else {
			st = aqNewOutput(&f, aqOutCB, id, rl, cfDefaultMode, 0, &s.q)
		}
		if st != 0 {
			ready <- fmt.Errorf("cannot open the sound device (error %d)", st)
			return
		}
		if dev != "" {
			if u := cfStrCreate(0, dev, 0x08000100); u != 0 {
				aqSetProp(s.q, 0x61716364 /* aqcd */, unsafe.Pointer(&u), 8)
				cfRel(u)
			}
		}
		for i := 0; i < 3; i++ {
			var b uintptr
			if aqAlloc(s.q, aBytes, &b) != 0 {
				aqDispose(s.q, true)
				ready <- errors.New("cannot allocate sound buffers")
				return
			}
			if !input { // prime with silence
				data := *(*uintptr)(unsafe.Pointer(b + 8))
				clear(unsafe.Slice((*byte)(unsafe.Pointer(data)), aBytes))
				*(*uint32)(unsafe.Pointer(b + 16)) = aBytes
			}
			aqEnqueue(s.q, b, 0, 0)
		}
		if st := aqStart(s.q, 0); st != 0 {
			aqDispose(s.q, true)
			if input {
				ready <- fmt.Errorf("cannot start the microphone (error %d). Allow FAI DeskLink under System Settings → Privacy & Security → Microphone", st)
			} else {
				ready <- fmt.Errorf("cannot start the speakers (error %d)", st)
			}
			return
		}
		ready <- nil
		for !s.stop.Load() {
			cfRunLoopRunIn(cfDefaultMode, 0.05, false)
		}
		aqStop(s.q, true)
		aqDispose(s.q, true)
	}()
	return <-ready
}

func (macAudio) capture(id string, loop bool, fn func([]byte)) (func(), error) {
	if loop && id == "" {
		return nil, errors.New("choose a sound source: a Mac cannot capture its own sound without a loopback device such as BlackHole")
	}
	s := &aqState{fr: &framer{fn: fn}}
	if err := runQueue(true, id, s); err != nil {
		return nil, err
	}
	return func() { s.stop.Store(true) }, nil
}

type macOut struct{ s *aqState }

func (o macOut) Write(b []byte) { o.s.queue.push(b) }
func (o macOut) Close()         { o.s.stop.Store(true) }

func (macAudio) play(id string) (audioOut, error) {
	s := &aqState{queue: newPCMQueue(6)}
	if err := runQueue(false, id, s); err != nil {
		return nil, err
	}
	return macOut{s}, nil
}
