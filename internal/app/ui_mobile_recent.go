package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobileRecentPage() {
	tracks := a.recentTracks()
	a.trackRows(tracks, true, func() { a.mobileRecentHeader(tracks) })
}

func (a *app) mobileRecentHeader(tracks []qqmusic.Track) {
	p := a.pal
	_, canPlay := recentPlayableStart(tracks)
	ui.Column().Style(s.Gap(12), s.Padding(0, 6, 12, 6)).Children(func() {
		ui.Textf("%d 首歌曲", len(tracks)).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text))
		ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
			secondary := radixSage(p.dark, 3)
			pillButton(iconPlay, "播放", p.accent, p.onAccent).Style(s.Height(42)).Disabled(!canPlay).
				OnClick(func() { a.playRecent(tracks, false) })
			pillButton(iconShuffle, "随机播放", secondary, p.text).Style(s.Height(42)).Disabled(!canPlay).
				OnClick(func() { a.playRecent(tracks, true) })
			pillButton(iconTrash, "清空历史", secondary, p.text).Style(s.Height(42)).Disabled(len(tracks) == 0).
				OnClick(a.action(a.clearRecent))
		})
		if len(tracks) == 0 {
			a.empty("暂无最近播放")
		}
	})
}
