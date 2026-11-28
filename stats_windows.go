package main

import (
	"syscall"
	"unsafe"
)

var (
	pGetSystemTimes     = kernel32.NewProc("GetSystemTimes")
	pGlobalMemory       = kernel32.NewProc("GlobalMemoryStatusEx")
	lastIdle, lastTotal uint64
)

func ft(b [2]uint32) uint64 { return uint64(b[1])<<32 | uint64(b[0]) }

// sysStats returns whole-system CPU % and memory-in-use %.
func sysStats() (cpu, mem float64) {
	var idle, kern, user [2]uint32
	if r, _, _ := pGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&user))); r != 0 {
		i, t := ft(idle), ft(kern)+ft(user)
		if lastTotal != 0 && t > lastTotal {
			cpu = 100 * (1 - float64(i-lastIdle)/float64(t-lastTotal))
		}
		lastIdle, lastTotal = i, t
	}
	var ms struct {
		Len, Load                           uint32
		TotalPhys, AvailPhys, a, b, c, d, e uint64
	}
	ms.Len = uint32(unsafe.Sizeof(ms))
	if r, _, _ := pGlobalMemory.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		mem = float64(ms.Load)
	}
	_ = syscall.Errno(0)
	return
}
