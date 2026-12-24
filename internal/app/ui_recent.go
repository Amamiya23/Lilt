package app

import (
	"lilt/internal/qqmusic"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func recentPlayableStart(tracks []qqmusic.Track) (int, bool) {
	if len(tracks) == 0 {
		return 0, false
	}
	i := firstPlayable(tracks)
	return i, i >= 0 && i < len(tracks) && tracks[i].Playable()
}

func (a *app) playRecent(tracks []qqmusic.Track, shuffle bool) {
	start, ok := recentPlayableStart(tracks)
	if !ok {
		return
	}
	if a.pl.Shuffle() != shuffle {
		a.pl.ToggleShuffle()
	}
	a.pl.PlayQueue(tracks, start)
}

func (a *app) recentPage() {
	if a.mobile {
		a.mobileRecentPage()
		return
	}
	tracks := a.recentTracks()
	a.trackRows(tracks, true, func() { a.recentHeader(tracks) })
}

func (a *app) recentHeader(tracks []qqmusic.Track) {
	p := a.pal
	ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
		ui.Text("最近播放").Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
		ui.Textf("%d 首歌曲", len(tracks)).Style(style.FontSize(13), style.TextColor(p.muted))
	})
	_, canPlay := recentPlayableStart(tracks)
	ui.Row().Style(style.Gap(10), style.Margin(0, 0, 18, 0), style.Align(style.Center)).Children(func() {
		pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(!canPlay).
			OnClick(func() { a.playRecent(tracks, false) })
		pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).Disabled(!canPlay).
			OnClick(func() { a.playRecent(tracks, true) })
		a.batchSelectButton(tracks)
		pillButton(iconTrash, "清空历史", p.hover.Over(p.bg), p.text).
			Disabled(func() bool { return len(tracks) == 0 || a.selectionActive() }).
			OnClick(a.action(a.clearRecent))
	})
	if len(tracks) == 0 {
		a.empty("暂无最近播放")
	}
}
