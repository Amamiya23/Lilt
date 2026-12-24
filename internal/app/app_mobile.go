package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) prepareMobile() {
	if a.settings.ProgressEffect == "" && !a.settings.Smoke {
		a.settings.setProgressEffect(progressSquiggly)
	}
}

func (a *app) startMobile() {
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           mygo.App.Name(),
		BackgroundColor: "light-dark(#ffffff, #101211)",
		Content:         ui.View(a.view),
	})
	a.boot()
	a.startUpdateChecks()
	// Mobile hosts can reclaim a background process without a quit event.
	mygo.Power.OnSuspend(func() {
		a.suspendMainWindow()
		a.saveSession()
		a.saveRecent()
		a.flushLocalStores()
	})
	mygo.Power.OnResume(func() {
		a.resumeMainWindow()
		a.freshenHome()
		a.resumeMobileUpdate()
	})
}
