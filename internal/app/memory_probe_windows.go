//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

type processMemoryCountersEx struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
	privateUsage               uintptr
}

var (
	probePsapi                = syscall.NewLazyDLL("psapi.dll")
	probeGetProcessMemoryInfo = probePsapi.NewProc("GetProcessMemoryInfo")
	probeKernel32             = syscall.NewLazyDLL("kernel32.dll")
	probeGetCurrentProcess    = probeKernel32.NewProc("GetCurrentProcess")
)

func processMemoryMB() (workingSetMB, privateMB float64, ok bool) {
	var pmc processMemoryCountersEx
	pmc.cb = uint32(unsafe.Sizeof(pmc))
	h, _, _ := probeGetCurrentProcess.Call()
	r, _, _ := probeGetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb))
	if r == 0 {
		return 0, 0, false
	}
	const mb = 1024 * 1024
	return float64(pmc.workingSetSize) / mb, float64(pmc.privateUsage) / mb, true
}
