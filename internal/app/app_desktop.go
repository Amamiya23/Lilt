package app

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func prewarmMainShaders() {
	flowShader()
	flowFieldShader()
	flowGrainShader()
	glareShader()
	dailyAuraShader()
	dailySheenShader()
}

func (a *app) prepareDesktop() {
	go prewarmMainShaders()
	a.startUpdateChecks()
	a.systemAppearance = watchSystemAppearance(a.systemAppearanceChanged)
}

func (a *app) startDesktop() {
	vibrancy := a.settings.sidebarVibrancy()
	solidSidebar := runtime.GOOS == "windows" && vibrancy == mygo.VibrancyNone
	if solidSidebar {
		// Windows needs material support at creation to switch back to a backdrop later.
		vibrancy = mygo.VibrancyAcrylic
	}
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         mygo.App.Name(),
		Width:         1180,
		Height:        780,
		MinWidth:      880,
		MinHeight:     580,
		StateKey:      "main",
		TitleBarStyle: mygo.TitleBarHidden,
		// As tall as the edge over a page (Linux, Windows).
		TitleBarHeight: buttonsHeight,
		// Inset from the corner, within the sidebar, as macOS 26's
		// apps with a sidebar place them.
		TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
		Vibrancy:             vibrancy,
		Hidden:               solidSidebar,
		BackgroundColor:      "light-dark(#ffffff, #101211)",
		Content:              ui.View(a.view),
	})
	// Register focus hooks before any win32 call (such as SetThumbBar) can
	// settle initial window show, then sync the current focus state once.
	a.win.OnFocus(func() {
		setUIThreadFocused(true)
		a.syncKeepRunning()
		a.freshenHome()
		a.resumeMainWindow()
	})
	a.win.OnBlur(func() {
		setUIThreadFocused(false)
	})
	setUIThreadFocused(a.win.IsFocused())
	a.offPowerSource = watchPowerSourceChanges(a.win, a.syncKeepRunning)
	a.offPowerResume = mygo.Power.OnResume(a.syncKeepRunning)
	a.refreshWindowChrome = styleWindowChrome(a.win)
	if runtime.GOOS == "windows" {
		a.thumbnailBar.set = a.win.SetThumbBar
		a.thumbnailBar.dark = taskbarUsesDarkTheme
		a.thumbnailBar.offTheme = mygo.Theme.OnUpdated(a.syncThumbnailTheme)
		a.syncThumbnailBar()
	}
	if solidSidebar {
		a.win.SetVibrancy(mygo.VibrancyNone)
		a.win.OnReadyToShow(a.win.Show)
	}
	a.setMenu()
	a.boot()
	a.startPendingCacheMigration()
	// The notch player is macOS's, over its menu bar: elsewhere it would
	// hang at the top of the screen as a black box.
	if runtime.GOOS == "darwin" {
		a.notch = newNotch(a)
	}
	// From the menu bar alone, the Dock icon shows while the window
	// does.
	a.syncDock()
	a.win.OnShow(a.syncDock)
	a.win.OnShow(a.resumeMainWindow)
	a.win.OnHide(a.syncDock)
	a.win.OnHide(a.suspendMainWindow)
	a.win.OnMinimize(a.suspendMainWindow)
	a.win.OnRestore(a.resumeMainWindow)
	a.applyTray()
	a.syncDesktopLyrics()
	a.syncTaskbarLyrics()
	if shotHook != nil {
		shotHook(a)
	}
	// Closing the window follows the listener's choice. Without a tray
	// or Dock to bring it back, closing it always quits.
	a.win.OnClose(func(e *mygo.CloseEvent) {
		a.mainWindowClose(e, a.win.Hide, mygo.App.Quit)
	})
}
