//go:build !windows && !(darwin && !ios)

package app

import "github.com/egoist/mygo"

// Linux desktops do not throttle background audio processes (MyGo KeepRunning
// is a no-op there), and mobile manages background audio via mobilemedia.
const supportsDesktopKeepRunning = false

func systemACPowerOnline() bool { return false }

func watchPowerSourceChanges(*mygo.Window, func()) func() { return func() {} }
