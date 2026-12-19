package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func formatLocalSize(n int64) string {
	switch {
	case n <= 0:
		return "0 B"
	case n < 1<<20:
		kb := float64(n) / 1024
		if kb < 10 {
			return fmt.Sprintf("%.1f KB", kb)
		}
		return fmt.Sprintf("%.0f KB", kb)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	}
}

const (
	localDownloaded = iota
	localCached
)

func (a *app) localTrackData(tab int) ([]localTrack, int64) {
	if tab == localCached {
		return a.cachedLocalTracks()
	}
	return a.downloadedLocalTracks()
}

func (a *app) localPage() {
	if a.mobile {
		a.mobileLocalPage()
		return
	}
	if a.route.tab != 1 {
		a.route.tab = 0
	}
	rows, size := a.localTrackData(a.route.tab)
	tracks := localTrackList(rows)
	a.trackRows(tracks, true, func() {
		a.localHeader(rows, size)
	})
}

func (a *app) localHeader(rows []localTrack, size int64) {
	p := a.pal
	tab := a.route.tab
	empty := "暂无下载"
	if tab == 1 {
		empty = "暂无缓存"
	}
	ui.Column().Style(s.Gap(14), s.Margin(0, 0, 18, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("本地与下载").Style(s.FontSize(30), s.FontWeight(700), s.LetterSpacing(-0.6))
				ui.Textf("%d 首 · %s", len(rows), formatLocalSize(size)).Style(s.FontSize(13), s.TextColor(p.muted))
			})
			ui.Spacer()
			segmented(&a.route.tab, a.action(func() {}), "已下载", "已缓存")
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			disabled := len(rows) == 0
			pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, false) })
			pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, true) })
			pillButton(iconTrash, "清空", p.hover.Over(p.bg), p.text).Disabled(disabled).
				OnClick(a.action(func() {
					if a.route.tab == 1 {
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

func (a *app) playLocal(rows []localTrack, shuffle bool) {
	if len(rows) == 0 || a.pl == nil {
		return
	}
	if a.pl.Shuffle() != shuffle {
		a.pl.ToggleShuffle()
	}
	a.pl.PlayQueue(localTrackList(rows), 0)
}
