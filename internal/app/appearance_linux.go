package app

import (
	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

func init() {
	watchSystemAppearance = watchPortalAppearance
}

// MyGo can prefer GTK's dark setting over an explicit light preference from
// the portal. Read the portal separately and give MyGo the effective source
// while Lilt keeps the user's choice of following the system.
func watchPortalAppearance(changed func(mygo.ThemeSource)) mygo.ThemeSource {
	const (
		portalName          = "org.freedesktop.portal.Desktop"
		portalPath          = "/org/freedesktop/portal/desktop"
		portalSettings      = "org.freedesktop.portal.Settings"
		appearanceNamespace = "org.freedesktop.appearance"
		colorSchemeKey      = "color-scheme"
		sessionBus          = 2
		doNotLoadProperties = 1
		doNotAutoStart      = 4
		readTimeoutMS       = 750
	)

	// GIO is already a dependency of GTK.
	lib, err := purego.Dlopen("libgio-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return mygo.ThemeSystem
	}
	var (
		newProxy    func(int32, uint32, uintptr, string, string, string, uintptr, uintptr) uintptr
		call        func(uintptr, string, uintptr, uint32, int32, uintptr, uintptr) uintptr
		newString   func(string) uintptr
		newTuple    func(*uintptr, uintptr) uintptr
		child       func(uintptr, uintptr) uintptr
		variant     func(uintptr) uintptr
		variantType func(uintptr) string
		getString   func(uintptr, uintptr) string
		getUint32   func(uintptr) uint32
		unref       func(uintptr)
		unrefProxy  func(uintptr)
		connect     func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
		disconnect  func(uintptr, uintptr)
	)
	purego.RegisterLibFunc(&newProxy, lib, "g_dbus_proxy_new_for_bus_sync")
	purego.RegisterLibFunc(&call, lib, "g_dbus_proxy_call_sync")
	purego.RegisterLibFunc(&newString, lib, "g_variant_new_string")
	purego.RegisterLibFunc(&newTuple, lib, "g_variant_new_tuple")
	purego.RegisterLibFunc(&child, lib, "g_variant_get_child_value")
	purego.RegisterLibFunc(&variant, lib, "g_variant_get_variant")
	purego.RegisterLibFunc(&variantType, lib, "g_variant_get_type_string")
	purego.RegisterLibFunc(&getString, lib, "g_variant_get_string")
	purego.RegisterLibFunc(&getUint32, lib, "g_variant_get_uint32")
	purego.RegisterLibFunc(&unref, lib, "g_variant_unref")
	purego.RegisterLibFunc(&unrefProxy, lib, "g_object_unref")
	purego.RegisterLibFunc(&connect, lib, "g_signal_connect_data")
	purego.RegisterLibFunc(&disconnect, lib, "g_signal_handler_disconnect")

	proxy := newProxy(sessionBus, doNotLoadProperties|doNotAutoStart, 0, portalName, portalPath, portalSettings, 0, 0)
	if proxy == 0 {
		purego.Dlclose(lib)
		return mygo.ThemeSystem
	}
	sourceFrom := func(value uintptr) mygo.ThemeSource {
		// Settings.Read can wrap the value in an extra variant.
		for variantType(value) == "v" {
			inner := variant(value)
			unref(value)
			value = inner
		}
		defer unref(value)
		if variantType(value) == "u" {
			switch getUint32(value) {
			case 1:
				return mygo.ThemeDark
			case 2:
				return mygo.ThemeLight
			}
		}
		return mygo.ThemeSystem
	}
	read := func() mygo.ThemeSource {
		args := [2]uintptr{newString(appearanceNamespace), newString(colorSchemeKey)}
		params := newTuple(&args[0], uintptr(len(args)))
		reply := call(proxy, "Read", params, 0, readTimeoutMS, 0, 0)
		if reply == 0 {
			return mygo.ThemeSystem
		}
		defer unref(reply)
		if variantType(reply) != "(v)" {
			return mygo.ThemeSystem
		}
		return sourceFrom(child(reply, 0))
	}

	// The proxy delivers changes on the main loop. Install the handlers
	// before reading so the app also follows changes during startup.
	settingsChanged := connect(proxy, "g-signal::SettingChanged", purego.NewCallback(func(_, _, _, params, _ uintptr) {
		if variantType(params) != "(ssv)" {
			return
		}
		namespace, key := child(params, 0), child(params, 1)
		defer unref(namespace)
		defer unref(key)
		if getString(namespace, 0) == appearanceNamespace && getString(key, 0) == colorSchemeKey {
			changed(sourceFrom(child(params, 2)))
		}
	}), 0, 0, 0)
	ownerChanged := connect(proxy, "notify::g-name-owner", purego.NewCallback(func(_, _, _ uintptr) {
		changed(read())
	}), 0, 0, 0)
	mygo.App.OnQuit(func() {
		disconnect(proxy, settingsChanged)
		disconnect(proxy, ownerChanged)
		unrefProxy(proxy)
		purego.Dlclose(lib)
	})
	return read()
}
