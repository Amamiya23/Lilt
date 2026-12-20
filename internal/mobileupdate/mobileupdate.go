// Package mobileupdate handles Android APK installation via FileProvider and
// unknown-sources permission handoff through the Kotlin module in kotlin/.
package mobileupdate

import "github.com/egoist/mygo/native"

// ErrInstallPermission is returned by InstallAPK when Android requires the
// user to allow installing packages from this app first.
var ErrInstallPermission = native.NewError("install_permission")

// Installer launches Android's package installer for downloaded APK updates.
//
//mygo:native
//mygo:mainthread
type Installer interface {
	// CanInstall reports whether this app may request package installations.
	CanInstall() bool
	// OpenInstallPermission opens Android's "Install unknown apps" settings screen for this app.
	OpenInstallPermission() error
	// InstallAPK opens Android's system installer for the APK at path.
	// It returns ErrInstallPermission when installation from this app is not allowed yet.
	InstallAPK(path string) error
}
