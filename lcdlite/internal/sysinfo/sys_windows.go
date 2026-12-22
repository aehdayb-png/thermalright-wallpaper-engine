//go:build windows

package sysinfo

import (
	"syscall"
	"unsafe"
)

var (
	k32                 = syscall.NewLazyDLL("kernel32.dll")
	pGetSystemTimes     = k32.NewProc("GetSystemTimes")
	pGlobalMemoryStatus = k32.NewProc("GlobalMemoryStatusEx")
)

func ft(f syscall.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }

func cpuTimes() cpuT {
	var idle, kernel, user syscall.Filetime
	r, _, _ := pGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if r == 0 {
		return cpuT{}
	}
	return cpuT{idle: ft(idle), total: ft(kernel) + ft(user)} // kernel time includes idle
}

type memStatus struct {
	Length, Load                               uint32
	TotalPhys, AvailPhys, TotalPage, AvailPage uint64
	TotalVirt, AvailVirt, AvailExt             uint64
}

func ramPercent() float64 {
	var m memStatus
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, _ := pGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return -1
	}
	return float64(m.Load)
}
