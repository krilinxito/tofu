//go:build windows

package sysinfo

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
)

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

type cpuState struct {
	prevIdle   uint64
	prevKernel uint64
	prevUser   uint64
	have       bool
}

func (c *cpuState) sample() (cpuPct float64, ramUsedMB, ramTotalMB uint64) {
	ramUsedMB, ramTotalMB = sampleRAMWindows()
	cpuPct = c.sampleCPUWindows()
	return cpuPct, ramUsedMB, ramTotalMB
}

func sampleRAMWindows() (usedMB, totalMB uint64) {
	ms := memoryStatusEx{
		dwLength: uint32(unsafe.Sizeof(memoryStatusEx{})),
	}
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return 0, 0
	}
	const mb = 1024 * 1024
	totalMB = ms.ullTotalPhys / mb
	if ms.ullTotalPhys >= ms.ullAvailPhys {
		usedMB = (ms.ullTotalPhys - ms.ullAvailPhys) / mb
	}
	return usedMB, totalMB
}

func (c *cpuState) sampleCPUWindows() float64 {
	var idle, kernel, user syscall.Filetime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r1 == 0 {
		return 0
	}
	idleNow := filetimeToUint64(idle)
	kernelNow := filetimeToUint64(kernel)
	userNow := filetimeToUint64(user)

	var pct float64
	if c.have && kernelNow >= c.prevKernel && userNow >= c.prevUser && idleNow >= c.prevIdle {
		dIdle := idleNow - c.prevIdle
		dKernel := kernelNow - c.prevKernel
		dUser := userNow - c.prevUser
		// On Windows, kernel time includes idle time.
		total := dKernel + dUser
		if total > 0 && total >= dIdle {
			pct = float64(total-dIdle) * 100.0 / float64(total)
		}
	}
	c.prevIdle = idleNow
	c.prevKernel = kernelNow
	c.prevUser = userNow
	c.have = true
	return pct
}

func filetimeToUint64(ft syscall.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}
