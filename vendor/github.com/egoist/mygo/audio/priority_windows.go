//go:build windows && (amd64 || arm64)

package audio

import (
	"runtime"
	"syscall"
	"unsafe"
)

// Windows WASAPI uses syscall.SyscallN and WaitForSingleObject, which already
// park via runtime.entersyscall. Calling runtime.Gosched before write would
// move the locked MMCSS audio thread onto the global run queue and stall it
// behind normal-priority goroutines under heavy CPU load.
const outputWriteNeedsGosched = false

const (
	threadPriorityAboveNormal  = 1
	threadPriorityTimeCritical = 15
	threadPriorityErrorReturn  = 0x7fffffff
	avrtPriorityHigh           = 1
)

var (
	avrtDLL                          = syscall.NewLazyDLL("avrt.dll")
	procAvSetMmThreadCharacteristics = avrtDLL.NewProc("AvSetMmThreadCharacteristicsW")
	procAvSetMmThreadPriority        = avrtDLL.NewProc("AvSetMmThreadPriority")
	procAvRevertMmThread             = avrtDLL.NewProc("AvRevertMmThreadCharacteristics")
	procGetCurrentThread             = kernel32.NewProc("GetCurrentThread")
	procGetThreadPriority            = kernel32.NewProc("GetThreadPriority")
	procSetThreadPriority            = kernel32.NewProc("SetThreadPriority")

	mmcssProAudio = mustUTF16("Pro Audio")
	mmcssAudio    = mustUTF16("Audio")
)

func mustUTF16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

func setMMCSSThread(task *uint16) uintptr {
	if procAvSetMmThreadCharacteristics.Find() != nil {
		return 0
	}
	var taskIdx uint32
	h, _, _ := procAvSetMmThreadCharacteristics.Call(uintptr(unsafe.Pointer(task)), uintptr(unsafe.Pointer(&taskIdx)))
	if h != 0 && procAvSetMmThreadPriority.Find() == nil {
		procAvSetMmThreadPriority.Call(h, avrtPriorityHigh)
	}
	return h
}

func revertMMCSSThread(h uintptr) {
	if h != 0 && procAvRevertMmThread.Find() == nil {
		procAvRevertMmThread.Call(h)
	}
}

func getCurrentThreadPriority() (int32, bool) {
	th, _, _ := procGetCurrentThread.Call()
	p, _, _ := procGetThreadPriority.Call(th)
	if uint32(p) == threadPriorityErrorReturn {
		return 0, false
	}
	return int32(uint32(p)), true
}

func setCurrentThreadPriority(prio int32) bool {
	th, _, _ := procGetCurrentThread.Call()
	r, _, _ := procSetThreadPriority.Call(th, uintptr(uint32(prio)))
	return r != 0
}

// promoteOutputThread elevates the locked WASAPI output thread using Windows
// MMCSS ("Pro Audio", falling back to "Audio", then THREAD_PRIORITY_TIME_CRITICAL)
// to protect OS thread scheduling under heavy normal-priority CPU workloads.
func promoteOutputThread() func() {
	return promoteOutputThreadWith(setMMCSSThread, revertMMCSSThread, getCurrentThreadPriority, setCurrentThreadPriority)
}

func promoteOutputThreadWith(
	setMMCSS func(*uint16) uintptr,
	revertMMCSS func(uintptr),
	getPrio func() (int32, bool),
	setPrio func(int32) bool,
) func() {
	for _, task := range []*uint16{mmcssProAudio, mmcssAudio} {
		if h := setMMCSS(task); h != 0 {
			return func() { revertMMCSS(h) }
		}
	}
	prev, ok := getPrio()
	if !ok || !setPrio(threadPriorityTimeCritical) {
		return func() {}
	}
	return func() {
		setPrio(prev)
	}
}

// promoteDecodeBurst pins the calling goroutine to an OS thread at above-normal
// priority for an active decoding burst, then restores the saved priority and
// unlocks the thread before waiting so idle/paused streams hold no OS threads.
func promoteDecodeBurst() func() {
	runtime.LockOSThread()
	prev, ok := getCurrentThreadPriority()
	changed := ok && setCurrentThreadPriority(threadPriorityAboveNormal)
	return func() {
		if changed {
			setCurrentThreadPriority(prev)
		}
		runtime.UnlockOSThread()
	}
}
