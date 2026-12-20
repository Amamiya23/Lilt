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
	localImported
)

func (a *app) localTrackData(tab int) ([]localTrack, int64) {
	if a.mobile && tab != localCached {
		tab = localDownloaded
	}
	if tab == localCached {
		return a.cachedLocalTracks()
	}
	if tab == localImported {
		return a.importedLocalTracks()
	}
	return a.downloadedLocalTracks()
}

func (a *app) localPage() {
	if a.mobile {
		a.mobileLocalPage()
		return
	}
	if a.route.tab < localDownloaded || a.route.tab > localImported {
		a.route.tab = localDownloaded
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
	scanning := a.localScanning.Load()
	empty := "暂无下载"
	switch tab {
	case localCached:
		empty = "暂无缓存"
	case localImported:
		empty = "暂无本地音乐"
	}
	ui.Column().Style(s.Gap(14), s.Margin(0, 0, 18, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("本地与下载").Style(s.FontSize(30), s.FontWeight(700), s.LetterSpacing(-0.6))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Textf("%d 首 · %s", len(rows), formatLocalSize(size)).Style(s.FontSize(13), s.TextColor(p.muted))
					ui.Show(func() bool { return tab == localImported && scanning }, func() {
						ui.Text("正在扫描…").Style(s.FontSize(12), s.TextColor(p.faint))
					})
				})
			})
			ui.Spacer()
			settingSegmentsSlide(&a.route.tab, &a.localTabSlide, a.action(func() {}), "已下载", "已缓存", "本地音乐")
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			disabled := len(rows) == 0
			pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, false) })
			pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, true) })
			if tab == localImported {
				pillButton(iconPlus, "导入文件", p.hover.Over(p.bg), p.text).Disabled(scanning).
					OnClick(a.action(a.importLocalFiles))
				pillButton(iconPlus, "导入文件夹", p.hover.Over(p.bg), p.text).Disabled(scanning).
					OnClick(a.action(a.importLocalFolder))
				pillButton(iconReload, "重新扫描", p.hover.Over(p.bg), p.text).Disabled(scanning || !a.localMusicCanScan()).
					OnClick(a.action(a.rescanLocalMusic))
				pillButton(iconTrash, "清空", p.hover.Over(p.bg), p.text).Disabled(disabled || scanning).
					OnClick(a.action(a.clearLocalMusic))
				return
			}
			pillButton(iconTrash, "清空", p.hover.Over(p.bg), p.text).Disabled(disabled).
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
			if tab == localImported {
				ui.Text("导入文件或文件夹开始播放").Style(s.FontSize(12.5), s.TextColor(p.faint), s.Padding(0, 0, 36, 0), s.AlignSelf(s.Center))
			}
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
