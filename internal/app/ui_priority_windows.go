//go:build windows

package app

import "syscall"

const (
	uiThreadPriorityNormal      = 0
	uiThreadPriorityAboveNormal = 1
	uiThreadPriorityError       = 0x7fffffff
)

var (
	uiPriorityKernel32         = syscall.NewLazyDLL("kernel32.dll")
	uiProcGetCurrentThread     = uiPriorityKernel32.NewProc("GetCurrentThread")
	uiProcGetThreadPriority    = uiPriorityKernel32.NewProc("GetThreadPriority")
	uiProcSetThreadPriority    = uiPriorityKernel32.NewProc("SetThreadPriority")
	uiThreadBoosted            bool
	uiThreadPrevPriority       int32
	getUIThreadPriorityForTest = func() (int32, bool) {
		th, _, _ := uiProcGetCurrentThread.Call()
		p, _, _ := uiProcGetThreadPriority.Call(th)
		if uint32(p) == uiThreadPriorityError {
			return 0, false
		}
		return int32(uint32(p)), true
	}
	setUIThreadPriorityForTest = func(prio int32) bool {
		th, _, _ := uiProcGetCurrentThread.Call()
		r, _, _ := uiProcSetThreadPriority.Call(th, uintptr(uint32(prio)))
		return r != 0
	}
)

// setUIThreadFocused raises the main UI thread to above-normal priority only
// while the main window has focus so hover and transition animations stay
// responsive when compilers saturate normal-priority cores, without stealing
// CPU priority from other foreground apps once Lilt loses focus.
func setUIThreadFocused(focused bool) {
	if focused {
		if uiThreadBoosted {
			return
		}
		prev, ok := getUIThreadPriorityForTest()
		if !ok {
			return
		}
		if setUIThreadPriorityForTest(uiThreadPriorityAboveNormal) {
			uiThreadBoosted = true
			uiThreadPrevPriority = prev
		}
		return
	}
	if !uiThreadBoosted {
		return
	}
	if setUIThreadPriorityForTest(uiThreadPrevPriority) {
		uiThreadBoosted = false
		uiThreadPrevPriority = 0
	}
}
