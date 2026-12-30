package app

import (
	"lilt/internal/qqmusic"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) playRecent(tracks []qqmusic.Track, shuffle bool) {
	start := a.firstPlayable(tracks)
	if start < 0 {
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
	canPlay := a.firstPlayable(tracks) >= 0
	ui.Row().Style(style.Gap(10), style.Margin(0, 0, 18, 0), style.Align(style.Center)).Children(func() {
		pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(!canPlay).
			OnClick(func() { a.playRecent(tracks, false) })
		pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).Disabled(!canPlay).
			OnClick(func() { a.playRecent(tracks, true) })
		a.batchSelectButton(tracks)
		pillButton(iconTrash, "清空历史", p.hover.Over(p.bg), p.text).
			Disabled(func() bool { return len(tracks) == 0 || a.selectionActive() || a.recentSync.deleting }).
			OnClick(a.action(func() {
				if !a.recentSync.enabled {
					a.clearRecent()
					return
				}
				st := &a.selection
				st.ensure()
				st.confirmSpec = batchRemoveSpec{kind: batchClearRecent, title: "清空最近播放", message: clearCloudRecentMessage, confirm: "确认清空"}
				st.confirmTracks = tracks
				st.confirm.Set(true)
			}))
	})
	if len(tracks) == 0 {
		a.empty("暂无最近播放")
	}
}
