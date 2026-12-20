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
	header := func() { a.mobileLocalHeader(rows, size) }
	if len(rows) == 0 {
		icon, title, subtitle := iconDownload, "暂无已下载歌曲", "在歌曲菜单中点击下载，离线也能畅听"
		if a.route.tab == localCached {
			icon, title, subtitle = iconNote, "暂无缓存歌曲", "播放过的歌曲会自动缓存在本地"
		}
		a.trackRows(tracks, true, header, func() {
			a.mobileEmptyState(icon, title, subtitle)
		})
		return
	}
	a.trackRows(tracks, true, header)
}

func (a *app) mobileLocalHeader(rows []localTrack, size int64) {
	p := a.pal
	tab := a.route.tab
	ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 0, 4, 0)).Children(func() {
		a.fillSegments(segmentMobileLocal, &tab, func() {
			r := a.route
			r.tab = tab
			a.show(r)
		}, "已下载", "已缓存")
		if len(rows) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Textf("%d 首歌曲", len(rows)).Style(
				s.FontSize(13), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(p.muted),
			)
			ui.Box().Style(
				s.Padding(5, 10), s.Radius(999), s.Background(radixSage(p.dark, 3)),
				s.BorderWidth(1), s.BorderColor(radixSage(p.dark, 6)),
			).Children(func() {
				ui.Text(formatLocalSize(size)).Style(
					s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.muted),
				)
			})
		})
		a.mobilePlaybackActions(true, func() {
			a.playLocal(rows, false)
		}, func() {
			a.playLocal(rows, true)
		})
	})
}
