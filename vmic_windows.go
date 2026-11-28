package main

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// vmicInUse looks at the virtual microphone's recording endpoint (VB-CABLE "CABLE Output", or the
// same device after it was renamed, e.g. to "FAI DeskLink Microphone") and reports whether any
// app has an active recording session on it. Windows keeps one audio session per app and device,
// and marks it active while the app's stream runs, so this is exactly "some app uses this mic".
func vmicInUse() (inUse, known bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pCoInitializeEx.Call(0, 0)
	defer pCoUninitialize.Call()
	var enum, coll uintptr
	if r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, 0x17,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enum))); hr(r) != nil {
		return false, false
	}
	defer release(enum)
	const eCapture, deviceStateActive = 1, 1
	if r := com(enum, 3, eCapture, deviceStateActive, uintptr(unsafe.Pointer(&coll))); hr(r) != nil {
		return false, false
	}
	defer release(coll)
	var n uint32
	if hr(com(coll, 3, uintptr(unsafe.Pointer(&n)))) != nil {
		return false, false
	}
	for i := uint32(0); i < n; i++ {
		var dev uintptr
		if hr(com(coll, 4, uintptr(i), uintptr(unsafe.Pointer(&dev)))) != nil {
			continue
		}
		if isVirtualMicEndpoint(endpointName(dev)) {
			known = true
			if endpointBusy(dev) {
				inUse = true
			}
		}
		release(dev)
		if inUse {
			break
		}
	}
	return inUse, known
}

// virtualMicEndpoints are recording devices that carry the shared microphone to other apps.
var virtualMicEndpoints = []string{"FAI DeskLink", "CABLE Output", "VB-Audio", "VoiceMeeter Output"}

func isVirtualMicEndpoint(name string) bool {
	l := strings.ToLower(name)
	for _, v := range virtualMicEndpoints {
		if strings.Contains(l, strings.ToLower(v)) {
			return true
		}
	}
	return false
}

var (
	pkeyDeviceFriendlyName = struct {
		g   guid
		pid uint32
	}{guid{0xA45C254E, 0xDF1C, 0x4EFD, [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}}, 14}
	iidIAudioSessionManager2 = guid{0x77AA99A0, 0x1BD6, 0x484F, [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	pPropVariantClear        = ole32.NewProc("PropVariantClear")
)

// endpointName is the device's name as Sound settings shows it.
func endpointName(dev uintptr) string {
	var store uintptr
	if hr(com(dev, 4, 0 /* STGM_READ */, uintptr(unsafe.Pointer(&store)))) != nil {
		return ""
	}
	defer release(store)
	var pv [4]uint64 // PROPVARIANT (24 bytes on 64-bit, 16 on 32-bit)
	if hr(com(store, 5, uintptr(unsafe.Pointer(&pkeyDeviceFriendlyName)), uintptr(unsafe.Pointer(&pv[0])))) != nil {
		return ""
	}
	defer pPropVariantClear.Call(uintptr(unsafe.Pointer(&pv[0])))
	const vtLPWSTR = 31
	if uint16(pv[0]) != vtLPWSTR || pv[1] == 0 {
		return ""
	}
	return wideString(uintptr(pv[1]))
}

func wideString(p uintptr) string {
	var u []uint16
	for i := uintptr(0); i < 1024; i++ {
		c := *(*uint16)(unsafe.Pointer(p + i*2))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return syscall.UTF16ToString(u)
}

// endpointBusy: does any app have an active audio session on this device?
func endpointBusy(dev uintptr) bool {
	var mgr, list uintptr
	if hr(com(dev, 3, uintptr(unsafe.Pointer(&iidIAudioSessionManager2)), 0x17, 0, uintptr(unsafe.Pointer(&mgr)))) != nil {
		return false
	}
	defer release(mgr)
	if hr(com(mgr, 5, uintptr(unsafe.Pointer(&list)))) != nil {
		return false
	}
	defer release(list)
	var n int32
	if hr(com(list, 3, uintptr(unsafe.Pointer(&n)))) != nil {
		return false
	}
	for i := int32(0); i < n; i++ {
		var ctl uintptr
		if hr(com(list, 4, uintptr(i), uintptr(unsafe.Pointer(&ctl)))) != nil {
			continue
		}
		var state int32
		ok := hr(com(ctl, 3, uintptr(unsafe.Pointer(&state)))) == nil && state == 1 // AudioSessionStateActive
		release(ctl)
		if ok {
			return true
		}
	}
	return false
}
