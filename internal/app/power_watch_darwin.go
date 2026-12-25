//go:build darwin && !ios

package app

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

const supportsDesktopKeepRunning = true

var (
	darwinPowerOnce sync.Once
	darwinPowerOK   bool

	darwinIOPSNotifyCreate func(callback, context uintptr) uintptr
	darwinCFRunLoopGetMain func() uintptr
	darwinCFRunLoopAddSrc  func(rl, src, mode uintptr)
	darwinCFRunLoopRemSrc  func(rl, src, mode uintptr)
	darwinCFRelease        func(obj uintptr)
	darwinCFCommonModes    uintptr
	darwinPowerCallback    uintptr
	darwinPowerOnChange    func()
)

func loadDarwinPowerWatch() bool {
	darwinPowerOnce.Do(func() {
		iokit, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			return
		}
		sym, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
		if err != nil {
			return
		}
		darwinCFCommonModes = **(**uintptr)(unsafe.Pointer(&sym))
		purego.RegisterLibFunc(&darwinIOPSNotifyCreate, iokit, "IOPSNotificationCreateRunLoopSource")
		purego.RegisterLibFunc(&darwinCFRunLoopGetMain, cf, "CFRunLoopGetMain")
		purego.RegisterLibFunc(&darwinCFRunLoopAddSrc, cf, "CFRunLoopAddSource")
		purego.RegisterLibFunc(&darwinCFRunLoopRemSrc, cf, "CFRunLoopRemoveSource")
		purego.RegisterLibFunc(&darwinCFRelease, cf, "CFRelease")
		darwinPowerCallback = purego.NewCallback(func(uintptr) {
			if darwinPowerOnChange != nil {
				darwinPowerOnChange()
			}
		})
		darwinPowerOK = true
	})
	return darwinPowerOK
}

func systemACPowerOnline() bool {
	return !mygo.Power.IsOnBattery()
}

// watchPowerSourceChanges installs an IOKit power-source notification source
// on macOS's main CFRunLoop so plugging or unplugging AC power updates
// KeepRunning immediately without polling.
func watchPowerSourceChanges(_ *mygo.Window, onChange func()) func() {
	if onChange == nil || !loadDarwinPowerWatch() {
		return func() {}
	}
	src := darwinIOPSNotifyCreate(darwinPowerCallback, 0)
	if src == 0 {
		return func() {}
	}
	rl := darwinCFRunLoopGetMain()
	if rl == 0 {
		darwinCFRelease(src)
		return func() {}
	}
	darwinPowerOnChange = onChange
	darwinCFRunLoopAddSrc(rl, src, darwinCFCommonModes)
	return func() {
		darwinCFRunLoopRemSrc(rl, src, darwinCFCommonModes)
		darwinCFRelease(src)
		darwinPowerOnChange = nil
	}
}
