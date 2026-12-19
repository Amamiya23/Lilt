package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) mobileLocalPage() {
	if a.route.tab != localCached {
		a.route.tab = localDownloaded
	}
	rows, size := a.localTrackData(a.route.tab)
	tracks := localTrackList(rows)
	a.trackRows(tracks, true, func() {
		a.mobileLocalHeader(rows, size)
	})
}

func (a *app) mobileLocalHeader(rows []localTrack, size int64) {
	p := a.pal
	empty := "暂无下载"
	if a.route.tab == localCached {
		empty = "暂无缓存"
	}
	ui.Column().Style(s.Gap(12), s.Padding(0, 6, 12, 6)).Children(func() {
		segmented(&a.route.tab, a.action(func() {}), "已下载", "已缓存")
		ui.Textf("%d 首 · %s", len(rows), formatLocalSize(size)).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text))
		ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
			disabled := len(rows) == 0
			secondary := radixSage(p.dark, 3)
			pillButton(iconPlay, "播放", p.accent, p.onAccent).Style(s.Height(42)).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, false) })
			pillButton(iconShuffle, "随机播放", secondary, p.text).Style(s.Height(42)).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, true) })
			pillButton(iconTrash, "清空", secondary, p.text).Style(s.Height(42)).Disabled(disabled).
				OnClick(a.action(func() {
					if a.route.tab == localCached {
						a.clearCachedTracks()
					} else {
						a.clearDownloads()
					}
				}))
		})
		if len(rows) == 0 {
			a.empty(empty)
		}
	})
}
