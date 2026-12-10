package app

import (
	"log"
	"math"
	"os"
	"strings"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
)

// Keep GTK's symbolic title-button icons visible when Breeze's background
// images render blank. Breeze also disables the close icon source explicitly.
// Its 14px of extra side padding offsets the icons by 7px, so recenter the
// images without moving or resizing the buttons.
const breezeWindowButtonsCSS = `headerbar.mygo-window-controls windowcontrols button {
	background-image: none;
}
headerbar.mygo-window-controls windowcontrols button.close {
	-gtk-icon-source: initial;
}
headerbar.mygo-window-controls windowcontrols button image {
	color: inherit;
}
headerbar.mygo-window-controls windowcontrols button:dir(ltr) image {
	transform: translateX(7px);
}
headerbar.mygo-window-controls windowcontrols button:dir(rtl) image {
	transform: translateX(-7px);
}`

func init() {
	styleWindowChrome = styleBreezeWindowChrome
}

func styleBreezeWindowChrome(w *mygo.Window) func() {
	// MyGo has already loaded GTK. Its handle keeps these functions valid
	// for the lifetime of the theme listener.
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		log.Printf("reading GTK theme: %v", err)
		return nil
	}
	defer purego.Dlclose(lib)

	type gValue struct {
		gType uintptr
		data  [2]uint64
	}
	var settingsDefault func() uintptr
	var getProperty func(uintptr, string, *gValue)
	var getString func(*gValue) string
	var unsetValue func(*gValue)
	var headerBarNew func() uintptr
	var refSink func(uintptr) uintptr
	var unref func(uintptr)
	var styleContext func(uintptr) uintptr
	var lookupColor func(uintptr, string, *[4]float32) bool
	var addCSSClass func(uintptr, string)
	purego.RegisterLibFunc(&settingsDefault, lib, "gtk_settings_get_default")
	purego.RegisterLibFunc(&getProperty, lib, "g_object_get_property")
	purego.RegisterLibFunc(&getString, lib, "g_value_get_string")
	purego.RegisterLibFunc(&unsetValue, lib, "g_value_unset")
	purego.RegisterLibFunc(&headerBarNew, lib, "gtk_header_bar_new")
	purego.RegisterLibFunc(&refSink, lib, "g_object_ref_sink")
	purego.RegisterLibFunc(&unref, lib, "g_object_unref")
	purego.RegisterLibFunc(&styleContext, lib, "gtk_widget_get_style_context")
	purego.RegisterLibFunc(&lookupColor, lib, "gtk_style_context_lookup_color")
	purego.RegisterLibFunc(&addCSSClass, lib, "gtk_widget_add_css_class")
	settings := settingsDefault()
	if settings == 0 {
		return nil
	}
	if handle := w.NativeHandle(); handle != 0 {
		addCSSClass(handle, "lilt-main-window")
	}

	// A detached header bar reads Breeze's loaded colors without picking up
	// the icon overrides on MyGo's title bars.
	header := refSink(headerBarNew())
	context := styleContext(header)
	// GTK_THEME overrides the settings property and may name a variant.
	override, _, _ := strings.Cut(os.Getenv("GTK_THEME"), ":")
	var appliedCSS string
	update := func() {
		name := override
		if name == "" {
			var value gValue
			getProperty(settings, "gtk-theme-name", &value)
			name = getString(&value)
			unsetValue(&value)
		}
		css := ""
		if name == "Breeze" || name == "Breeze-Dark" {
			css = breezeWindowButtonsCSS
			dark := mygo.Theme.IsDark()
			background := radixSage(dark, 1)
			colors := &radixSageLight
			if dark {
				colors = &radixSageDark
			}
			// Plasma's old colors can remain loaded after GTK changes
			// appearance. At fractional scale the window's background
			// shows through the content's outermost pixels.
			var tint [4]float32 // GdkRGBA
			if lookupColor(context, "theme_bg_color_breeze", &tint) && windowColorsHaveContrast(tint, background) {
				css += "\nwindow.background.csd.lilt-main-window { background-color: " + colors[0] + "; }"
			}
			if lookupColor(context, "theme_titlebar_foreground_breeze", &tint) && !windowColorsHaveContrast(tint, background) {
				css += "\nheaderbar.mygo-window-controls:not(:backdrop) windowcontrols button image { color: " + colors[11] + "; }"
			}
			if lookupColor(context, "theme_titlebar_foreground_backdrop_breeze", &tint) && !windowColorsHaveContrast(tint, background) {
				css += "\nheaderbar.mygo-window-controls:backdrop windowcontrols button image { color: " + colors[10] + "; }"
			}
		}
		if css == appliedCSS {
			return
		}
		if err := mygo.Theme.SetGTKCSS(css); err != nil {
			log.Print(err)
			return
		}
		appliedCSS = css
	}
	update()
	off := mygo.Theme.OnUpdated(update)
	mygo.App.OnQuit(func() {
		off()
		unref(header)
	})
	return update
}

// windowColorsHaveContrast reports whether the colors differ by at least 3:1.
func windowColorsHaveContrast(foreground [4]float32, background style.Color) bool {
	linear := func(value float64) float64 {
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	bg := [3]float64{float64(background.R) / 255, float64(background.G) / 255, float64(background.B) / 255}
	alpha := float64(foreground[3])
	var fgLuminance, bgLuminance float64
	for i, weight := range [3]float64{0.2126, 0.7152, 0.0722} {
		fg := float64(foreground[i])*alpha + bg[i]*(1-alpha)
		fgLuminance += weight * linear(fg)
		bgLuminance += weight * linear(bg[i])
	}
	return (max(fgLuminance, bgLuminance)+0.05)/(min(fgLuminance, bgLuminance)+0.05) >= 3
}
