//go:build windows

package app

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

const (
	supportsDesktopKeepRunning = true

	wmPowerBroadcast        = 0x0218
	pbtAPMPowerStatusChange = 0x000A
	wmPowerBroadcastDestroy = 0x0082
	powerSourceSubclassID   = 2
	acLineStatusOnline      = 1
)

var (
	powerWatchKernel32          = syscall.NewLazyDLL("kernel32.dll")
	powerProcGetSystemPowerStat = powerWatchKernel32.NewProc("GetSystemPowerStatus")

	powerWatchOnce      sync.Once
	powerWatchProc      uintptr
	powerSourceOnChange func()
)

// systemACPowerOnline reports whether Windows explicitly reports AC power
// online (ACLineStatus == 1). Battery (0), unknown (255), and API failures
// return false so unknown states do not opt out of EcoQoS.
func systemACPowerOnline() bool {
	var status struct {
		acLineStatus, batteryFlag, batteryLifePercent, systemStatusFlag uint8
		batteryLifeTime, batteryFullLifeTime                            uint32
	}
	if r, _, _ := powerProcGetSystemPowerStat.Call(uintptr(unsafe.Pointer(&status))); r == 0 {
		return false
	}
	return status.acLineStatus == acLineStatusOnline
}

func powerSourceMessage(hwnd, msg, wp, lp, id, data uintptr) uintptr {
	if msg == wmPowerBroadcast && wp == pbtAPMPowerStatusChange && powerSourceOnChange != nil {
		powerSourceOnChange()
	}
	if msg == wmPowerBroadcastDestroy {
		taskbarProcRemoveWindowSubclass.Call(hwnd, powerWatchProc, id)
		powerSourceOnChange = nil
	}
	r, _, _ := taskbarProcDefSubclassProc.Call(hwnd, msg, wp, lp)
	return r
}

// watchPowerSourceChanges subscribes the main window to Windows
// PBT_APMPOWERSTATUSCHANGE broadcasts so plugging or unplugging AC power
// updates KeepRunning immediately without polling.
func watchPowerSourceChanges(w *mygo.Window, onChange func()) func() {
	if w == nil || onChange == nil {
		return func() {}
	}
	hwnd := w.NativeHandle()
	if hwnd == 0 {
		return func() {}
	}
	powerWatchOnce.Do(func() {
		powerWatchProc = syscall.NewCallback(powerSourceMessage)
	})
	powerSourceOnChange = onChange
	ok, _, _ := taskbarProcSetWindowSubclass.Call(hwnd, powerWatchProc, powerSourceSubclassID, 0)
	if ok == 0 {
		powerSourceOnChange = nil
		return func() {}
	}
	return func() {
		taskbarProcRemoveWindowSubclass.Call(hwnd, powerWatchProc, powerSourceSubclassID)
		powerSourceOnChange = nil
	}
}
