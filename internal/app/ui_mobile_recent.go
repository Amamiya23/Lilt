package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobileRecentPage() {
	tracks := a.recentTracks()
	if len(tracks) == 0 {
		a.trackRows(tracks, true, func() {}, func() {
			a.mobileEmptyState(iconRecent, "暂无最近播放", "听过的歌曲会记录在这里")
		})
		return
	}
	a.trackRows(tracks, true, func() { a.mobileRecentHeader(tracks) })
}

func (a *app) mobileRecentHeader(tracks []qqmusic.Track) {
	p := a.pal
	_, canPlay := recentPlayableStart(tracks)
	ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 0, 4, 0)).Children(func() {
		ui.Textf("%d 首歌曲", len(tracks)).Style(
			s.FontSize(13), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(p.muted),
		)
		a.mobilePlaybackActions(canPlay, func() {
			a.playRecent(tracks, false)
		}, func() {
			a.playRecent(tracks, true)
		})
	})
}
