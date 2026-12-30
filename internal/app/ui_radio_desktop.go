package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// fmPage pairs a white editorial radio canvas with Kubai line icons and the
// Lilt Radix palette: a large cover hero, a compact recommended-modes rail and
// scene/genre grids that follow the radio API's groups.
func (a *app) fmPage() {
	top, bottom := a.insets()
	scroll := a.pageState().scroll
	a.setPageScroll(scroll)
	ui.ScrollView().Key("fm").TrackScroll(scroll).Style(style.Grow(1), style.Padding(func() style.Edges {
		top, bottom := a.insets()
		return style.Pad(top+pageGap, pagePad, bottom+48, pagePad)
	})).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {
		ui.Row().Style(
			style.Width(style.Fill), style.Height(36), style.Margin(0, 0, 16, 0),
			style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(12),
		).Children(func() {
			ui.Text("电台").Style(
				style.FontSize(24), style.FontWeight(700), style.LineHeight(1.2),
				style.LetterSpacing(-0.6), style.TextColor(func() style.Color { a.viewRevision(); return a.pal.text }),
			)
			ui.Show(func() bool {
				a.viewRevision()
				_, ok := a.fmActiveScene()
				return ok
			}, func() {
				a.fmExitPill()
			})
		})
		a.fmCard()
		ui.Show(func() bool {
			a.viewRevision()
			return a.profile != nil
		}, func() {
			a.fmChoices(a.chooseFM)
		})
	})
}

func (a *app) fmExitPill() {
	ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(dark bool) {
		p := a.pal
		hover := ui.NewSignal(false)
		b := ui.ButtonBase().Key("fm-exit").Label("退出电台").Style(
			style.Height(30), style.Padding(0, 12, 0, 10), style.Gap(5), style.Radius(999),
			style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.BorderWidth(1), style.BorderColor(radixSage(dark, 3)),
			style.Background(radixSage(dark, 2)), style.TextColor(p.muted),
			style.Hover(style.Background(radixSage(dark, 3)), style.BorderColor(radixSage(dark, 4)), style.TextColor(p.text)),
			style.FocusVisible(style.Background(radixSage(dark, 3)), style.BorderColor(radixSage(dark, 4)), style.TextColor(p.text)),
			style.Pressed(style.Scale(0.96)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		).OnClick(a.action(a.exitRadio))
		b.OnHover(hover.Set)
		b.Children(func() {
			ic := func() style.Color {
				if hover.Get() {
					return p.text
				}
				return p.faint
			}
			ui.Icon(kubaiLine("x")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(ic),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true}))
			ui.Text("退出电台").Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
		})
	})
}

// fmGroupKind separates the hero's mode rail from the lifestyle tiles and the
// denser music-genre grid; unknown API groups fall back to the genre grid.
type fmGroupKind uint8

const (
	fmGroupGenre fmGroupKind = iota
	fmGroupLife
)

func fmIsModeGroup(group qqmusic.FMGroup) bool {
	if group.Title == "推荐模式" {
		return true
	}
	for _, scene := range group.Scenes {
		switch scene.Mode {
		case qqmusic.FMDefault, qqmusic.FMExplore, qqmusic.FMFamiliar:
			return true
		}
	}
	return false
}

func fmModeGroup(list *qqmusic.FMSceneList) (qqmusic.FMGroup, bool) {
	if list == nil {
		return qqmusic.FMGroup{}, false
	}
	for _, group := range list.Groups {
		if len(group.Scenes) > 0 && fmIsModeGroup(group) {
			return group, true
		}
	}
	return qqmusic.FMGroup{}, false
}

func fmGroupStyle(title string) fmGroupKind {
	if strings.Contains(title, "生活") || strings.Contains(title, "场景") {
		return fmGroupLife
	}
	return fmGroupGenre
}

func fmSectionGroups(list *qqmusic.FMSceneList) []qqmusic.FMGroup {
	var life, music, other []qqmusic.FMGroup
	for _, group := range list.Groups {
		if len(group.Scenes) == 0 || fmIsModeGroup(group) {
			continue
		}
		if fmGroupStyle(group.Title) == fmGroupLife {
			life = append(life, group)
		} else if strings.Contains(group.Title, "风格") || strings.Contains(group.Title, "曲风") ||
			strings.Contains(group.Title, "音乐") {
			music = append(music, group)
		} else {
			other = append(other, group)
		}
	}
	out := append([]qqmusic.FMGroup{}, life...)
	out = append(out, music...)
	out = append(out, other...)
	return out
}

func fmInnerWidth(window float32) float32 {
	return max(float32(200), window-sidebarWidth-2*pagePad)
}

func fmGridColumns(inner float32, kind fmGroupKind) int {
	if kind == fmGroupLife {
		switch {
		case inner >= 584:
			return 6
		case inner >= 440:
			return 4
		case inner >= 300:
			return 3
		}
		return 2
	}
	switch {
	case inner >= 584:
		return 5
	case inner >= 480:
		return 4
	case inner >= 360:
		return 3
	case inner >= 240:
		return 2
	}
	return 1
}

func fmModeLabel(name string) string {
	label := strings.TrimSpace(strings.TrimSuffix(name, "模式"))
	if label == "" {
		return name
	}
	return label
}

func fmIconName(scene qqmusic.FMScene) string {
	switch scene.Mode {
	case qqmusic.FMDefault:
		return "radio"
	case qqmusic.FMExplore:
		return "compass"
	case qqmusic.FMFamiliar:
		return "heart"
	}
	name := strings.ToLower(strings.TrimSpace(scene.Name))
	has := func(keys ...string) bool {
		for _, key := range keys {
			if strings.Contains(name, key) {
				return true
			}
		}
		return false
	}
	switch {
	case has("默认", "推荐"):
		return "radio"
	case has("探索", "发现"):
		return "compass"
	case has("熟悉", "心动", "喜欢"):
		return "heart"
	case has("专注", "学习", "工作", "办公"):
		return "focus"
	case has("放假", "假期", "假日", "周末", "度假"):
		return "beach-umbrella"
	case has("旅行", "通勤", "出行", "驾驶", "开车", "旅途", "公路"):
		return "plane"
	case has("深夜", "emo", "失眠", "夜晚", "午夜", "晚安", "睡眠", "睡觉"):
		return "moon-star"
	case has("提神", "运动", "健身", "跑步", "能量", "活力", "燃"):
		return "zap"
	case has("放松", "治愈", "冥想", "休闲", "助眠", "舒缓"):
		return "waves"
	case has("咖啡", "下午茶", "茶馆", "午后"):
		return "coffee"
	case has("dj", "舞曲", "蹦迪", "动感"):
		return "disc"
	case has("热门", "热歌", "飙升", "爆款"):
		return "flame"
	case has("新歌", "新碟", "新品", "新声"):
		return "sparkles"
	case has("粤语", "港乐", "粤"):
		return "mic"
	case has("kpop", "韩流", "韩国", "韩语"):
		return "star"
	case has("r&b", "rnb", "灵魂", "蓝调"):
		return "headphones"
	case has("小众", "宝藏", "独立", "indie"):
		return "gem"
	case has("年代", "金曲", "怀旧", "复古", "老歌", "时光"):
		return "clock"
	case has("lofi", "lo-fi", "低保真"):
		return "coffee"
	case has("ai", "尝鲜", "科技", "未来", "实验"):
		return "wand"
	case has("经典", "翻唱", "再绎", "致敬"):
		return "history"
	case has("欧美", "western", "英文", "国际", "海外"):
		return "globe"
	case has("国风", "古风", "中式", "民乐", "古韵"):
		return "mountain"
	case has("古典", "classical", "钢琴", "器乐"):
		return "music"
	case has("电音", "电子", "edm", "舞池"):
		return "audio-lines"
	case has("说唱", "rap", "hiphop", "嘻哈"):
		return "mic"
	case has("摇滚", "rock", "金属", "朋克"):
		return "zap"
	case has("爵士", "jazz"):
		return "coffee"
	case has("轻音乐", "纯音乐", "轻听"):
		return "waves"
	case has("民谣", "folk"):
		return "music"
	case has("流行", "pop"):
		return "star"
	case has("acg", "二次元", "动漫", "游戏"):
		return "sparkles"
	}
	return "music"
}

func (a *app) fmChoices(choose func(qqmusic.FMScene)) {
	c := ui.Current()
	type key struct {
		loading bool
		scenes  *qqmusic.FMSceneList
		dark    bool
		width   float32
	}
	ui.DynamicOn(func() key {
		a.viewRevision()
		return key{a.fmLoading, a.fmScenes, a.pal.dark, c.Size().Get().Width}
	}, func(st key) {
		if st.loading && st.scenes == nil {
			a.fmDesktopSkeleton(fmInnerWidth(st.width))
			return
		}
		if st.scenes == nil {
			a.fmDesktopRetry(choose)
			return
		}
		groups := fmSectionGroups(st.scenes)
		if len(groups) == 0 {
			return
		}
		inner := fmInnerWidth(st.width)
		ui.Column().Key("fm-groups").Style(style.Width(style.Fill), style.Gap(23), style.NoShrink(true)).Children(func() {
			for _, group := range groups {
				kind := fmGroupStyle(group.Title)
				a.fmSection(group, kind, fmGridColumns(inner, kind), inner < 640, choose)
			}
		})
	})
}

func (a *app) fmDesktopSkeleton(inner float32) {
	lifeCols := fmGridColumns(inner, fmGroupLife)
	genreCols := fmGridColumns(inner, fmGroupGenre)
	s := a.pageShimmer()
	ui.Column().Key("fm-skeleton").Style(style.Width(style.Fill), style.Gap(23), style.NoShrink(true)).Children(func() {
		ui.Column().Key("life").Style(style.Width(style.Fill), style.Gap(11)).Children(func() {
			s.text(15, 1.25).Style(style.Width(64))
			ui.Box().Style(style.Columns(style.Repeat(lifeCols, style.Fr(1))), style.Gap(10)).Children(func() {
				for i := range 6 {
					s.bone(13).Key(i).Style(style.Height(80))
				}
			})
		})
		ui.Column().Key("genres").Style(style.Width(style.Fill), style.Gap(11)).Children(func() {
			s.text(15, 1.25).Style(style.Width(64))
			ui.Box().Style(style.Columns(style.Repeat(genreCols, style.Fr(1))), style.GapX(10), style.GapY(9)).Children(func() {
				for i := range 15 {
					s.bone(10).Key(i).Style(style.Height(42))
				}
			})
		})
	})
}

func (a *app) fmDesktopRetry(choose func(qqmusic.FMScene)) {
	p := a.pal
	ui.Row().Key("fm-retry").Style(
		style.Width(style.Fill), style.Padding(18, 0), style.Gap(14), style.Align(style.Center),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.hairline),
	).Children(func() {
		ui.Text("电台模式加载失败").Style(style.FontSize(13.5), style.FontWeight(550), style.TextColor(p.muted))
		ui.Show(func() bool {
			a.viewRevision()
			active, ok := a.fmActiveScene()
			return !ok || active.Mode != qqmusic.FMDefault
		}, func() {
			a.fmRetryDefault(choose)
		})
		b := ui.ButtonBase().Key("fm-reload").Label("重新加载电台模式").Style(
			style.Height(34), style.Padding(0, 14), style.Gap(6), style.Radius(999), style.NoShrink(true),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(radixSage(p.dark, 3)), style.TextColor(p.text),
			style.Hover(style.Background(radixSage(p.dark, 4))),
			style.FocusVisible(style.Background(radixSage(p.dark, 4))),
			style.Pressed(style.Scale(0.96)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		).OnClick(a.action(a.loadFMScenes))
		b.Children(func() {
			ui.Icon(iconReload).Style(style.Width(13), style.Height(13), style.NoShrink(true))
			ui.Text("重新加载").Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
		})
	})
}

func (a *app) fmRetryDefault(choose func(qqmusic.FMScene)) {
	scene := fmScene("")
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	hover := ui.NewSignal(false)
	p := a.pal
	b := ui.ButtonBase().Key("fm-retry-default").Label(scene.Name).Style(
		style.Height(34), style.Padding(0, 13), style.Gap(6), style.Radius(999), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(func() style.Color {
			if status.Get().current() || status.Get() == fmSceneTuning {
				return radixGreen(p.dark, 3)
			}
			if hover.Get() {
				return radixSage(p.dark, 3)
			}
			return radixSage(p.dark, 2)
		}),
		style.TextColor(func() style.Color {
			if status.Get().current() || status.Get() == fmSceneTuning {
				return radixGreen(p.dark, 12)
			}
			return p.text
		}),
		style.Pressed(style.Scale(0.97)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(a.action(func() { choose(scene) }))
	b.OnHover(hover.Set)
	b.Children(func() {
		col := func() style.Color {
			if status.Get().current() || hover.Get() {
				return radixGreen(p.dark, 11)
			}
			return p.muted
		}
		ui.Icon(kubaiLine("radio")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(col))
		ui.Text(scene.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
	})
}

func (a *app) fmSection(group qqmusic.FMGroup, kind fmGroupKind, cols int, compact bool, choose func(qqmusic.FMScene)) {
	p := a.pal
	ui.Column().Key("fm-group-"+group.Title).Style(style.Width(style.Fill), style.Gap(11), style.NoShrink(true)).Children(func() {
		ui.Text(group.Title).Style(
			style.FontSize(15), style.FontWeight(650), style.LineHeight(1.25),
			style.LetterSpacing(-0.15), style.TextColor(p.text),
		)
		if kind == fmGroupLife {
			ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(10), style.GapY(10)).Children(func() {
				for _, scene := range group.Scenes {
					a.fmSceneTile(scene, choose)
				}
			})
			return
		}
		ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(10), style.GapY(9)).Children(func() {
			for _, scene := range group.Scenes {
				a.fmGenreCell(scene, compact, choose)
			}
		})
	})
}

func (a *app) fmSceneTile(scene qqmusic.FMScene, choose func(qqmusic.FMScene)) {
	p := a.pal
	dark := p.dark
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	hover := ui.NewSignal(false)
	active := func() bool { return status.Get().current() || status.Get() == fmSceneTuning }
	b := ui.ButtonBase().Key(scene.Mode).Label(scene.Name).Style(
		style.Direction(style.Vertical), style.Height(80), style.Padding(10, 12, 11, 12),
		style.Radius(13), style.BorderWidth(1), style.Align(style.Start), style.Justify(style.SpaceBetween),
		style.Background(func() style.Color {
			st := status.Get()
			switch {
			case st.current():
				return radixGreen(dark, 3)
			case st == fmSceneTuning:
				return radixGreen(dark, 2)
			case hover.Get():
				return radixSage(dark, 3)
			}
			return radixSage(dark, 2)
		}),
		style.BorderColor(func() style.Color {
			st := status.Get()
			switch {
			case st.current():
				return radixGreen(dark, 6)
			case st == fmSceneTuning:
				return radixGreen(dark, 6).Alpha(0.65)
			case hover.Get():
				return radixSage(dark, 5)
			}
			return radixSage(dark, 4).Alpha(0.45)
		}),
		style.TextColor(func() style.Color {
			switch st := status.Get(); {
			case st.current():
				return radixGreen(dark, 12)
			case st == fmSceneTuning:
				return radixGreen(dark, 11)
			}
			return p.text
		}),
		style.Pressed(style.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Colors: true, Pose: true}),
	).OnClick(a.action(func() { choose(scene) }))
	b.OnHover(hover.Set)
	b.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Box().Style(
				style.Width(30), style.Height(30), style.Radius(8), style.NoShrink(true),
				style.Align(style.Center), style.Justify(style.Center), style.BorderWidth(1),
				style.Background(func() style.Color {
					if active() || hover.Get() {
						if dark {
							return radixSage(true, 4)
						}
						return radixPaper
					}
					if dark {
						return radixSage(true, 3)
					}
					return radixPaper.Alpha(0.88)
				}),
				style.BorderColor(func() style.Color {
					if active() || hover.Get() {
						return radixGreen(dark, 9).Alpha(0.2)
					}
					if dark {
						return radixSage(true, 6).Alpha(0.55)
					}
					return radixInk.Alpha(0.04)
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Colors: true}),
			).Children(func() {
				col := func() style.Color {
					if active() || hover.Get() {
						return radixGreen(dark, 11)
					}
					return p.muted
				}
				c := ui.Current()
				ui.Icon(kubaiLine(fmIconName(scene))).Style(
					style.Width(17), style.Height(17), style.NoShrink(true), style.TextColor(col),
					style.Y(func() float32 {
						if !c.Preferences().ReduceMotion && hover.Get() {
							return -1
						}
						return 0
					}),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Colors: true, Pose: true}),
				)
			})
			a.fmActiveDot(status, 5.5)
		})
		ui.Text(scene.Name).Style(
			style.FontSize(13.5), style.LineHeight(1.2), style.LetterSpacing(-0.14),
			style.SingleLine(true), style.Ellipsis("…"), style.Width(style.Fill),
			style.FontWeight(func() style.Weight {
				if status.Get().current() {
					return style.Weight(600)
				}
				return style.Weight(550)
			}),
		)
	})
}

func (a *app) fmGenreCell(scene qqmusic.FMScene, compact bool, choose func(qqmusic.FMScene)) {
	p := a.pal
	dark := p.dark
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	hover := ui.NewSignal(false)
	active := func() bool { return status.Get().current() || status.Get() == fmSceneTuning }
	left, right, gap := float32(13), float32(12), float32(8.5)
	if compact {
		left, right, gap = 8, 7, 6
	}
	b := ui.ButtonBase().Key(scene.Mode).Label(scene.Name).Style(
		style.Direction(style.Horizontal), style.Height(42), style.Padding(0, right, 0, left),
		style.Gap(gap), style.Radius(10), style.BorderWidth(1), style.Align(style.Center),
		style.Background(func() style.Color {
			st := status.Get()
			switch {
			case st.current():
				return radixGreen(dark, 3)
			case st == fmSceneTuning:
				return radixGreen(dark, 2)
			case hover.Get():
				return radixSage(dark, 2)
			}
			if dark {
				return radixSage(true, 2)
			}
			return radixPaper
		}),
		style.BorderColor(func() style.Color {
			st := status.Get()
			switch {
			case st.current():
				return radixGreen(dark, 6)
			case st == fmSceneTuning:
				return radixGreen(dark, 6).Alpha(0.65)
			case hover.Get():
				return radixSage(dark, 5)
			}
			if dark {
				return radixSage(true, 6).Alpha(0.55)
			}
			return radixSage(false, 4).Alpha(0.48)
		}),
		style.TextColor(func() style.Color {
			switch st := status.Get(); {
			case st.current():
				return radixGreen(dark, 12)
			case st == fmSceneTuning:
				return radixGreen(dark, 11)
			}
			return p.text
		}),
		style.Pressed(style.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true, Pose: true}),
	).OnClick(a.action(func() { choose(scene) }))
	b.OnHover(hover.Set)
	b.Children(func() {
		col := func() style.Color {
			if active() || hover.Get() {
				return radixGreen(dark, 11)
			}
			return p.muted
		}
		c := ui.Current()
		ui.Icon(kubaiLine(fmIconName(scene))).Style(
			style.Width(17), style.Height(17), style.NoShrink(true), style.TextColor(col),
			style.Y(func() float32 {
				if !c.Preferences().ReduceMotion && hover.Get() {
					return -1
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Colors: true, Pose: true}),
		)
		ui.Text(scene.Name).Style(
			style.Grow(1), style.Shrink(1), style.MinWidth(0),
			style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"),
			style.FontWeight(func() style.Weight {
				if status.Get().current() {
					return style.Weight(600)
				}
				return style.Weight(500)
			}),
		)
		a.fmActiveDot(status, 5)
	})
}

func (a *app) fmActiveDot(status *ui.Memo[fmSceneState], size float32) {
	dark := a.pal.dark
	ui.Box().Style(
		style.Width(size), style.Height(size), style.Radius(999), style.NoShrink(true),
		style.Background(radixGreen(dark, 11)),
		style.Shadow(style.BoxShadow{Spread: 2.5, Color: radixGreen(dark, 11).Alpha(0.14)}),
		style.Opacity(func() float32 {
			switch st := status.Get(); {
			case st.current():
				return 1
			case st == fmSceneTuning:
				return 0.45
			}
			return 0
		}),
		style.Scale(func() float32 {
			switch st := status.Get(); {
			case st.current():
				return 1
			case st == fmSceneTuning:
				return 0.8
			}
			return 0.5
		}),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Opacity: true, Pose: true}),
	)
}

const (
	fmHeroHeight = 148
	fmHeroRadius = 14
)

func (a *app) fmCard() {
	pl := a.pl
	track := ui.NewMemo(func() *qqmusic.Track {
		a.viewRevision()
		if _, ok := a.fmActiveScene(); ok {
			return pl.Current()
		}
		return nil
	})
	ui.Box().Key("fm-card").Style(
		style.Width(style.Fill), style.Padding(4, 0, 6, 0), style.Margin(0, 0, 27, 0),
	).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(25), style.Align(style.Start)).Children(func() {
			a.fmHeroCover(track)
			ui.Column().Style(
				style.Grow(1), style.Shrink(1), style.MinWidth(0), style.MinHeight(fmHeroHeight),
				style.Padding(7, 0, 7, 0), style.Justify(style.SpaceBetween), style.Gap(0),
			).Children(func() {
				ui.Column().Key("fm-hero-meta").Style(
					style.Width(style.Fill), style.MinWidth(0), style.Padding(0, 132, 0, 0),
				).Children(func() {
					a.fmHeroMeta(track)
				})
				ui.Show(func() bool {
					a.viewRevision()
					return a.profile != nil
				}, func() {
					a.fmModesRail()
				})
			})
		})
		a.fmHeroAction(track)
	})
}

func (a *app) fmHeroCover(track *ui.Memo[*qqmusic.Track]) {
	p := a.pal
	shadow := style.BoxShadow{Y: 10, Blur: 22, Spread: -8, Color: radixInk.Alpha(0.22)}
	if p.dark {
		shadow = style.BoxShadow{Y: 12, Blur: 26, Spread: -8, Color: radixInk.Alpha(0.55)}
	}
	box := ui.Box().Key("front").Style(
		style.Width(fmHeroHeight), style.Height(fmHeroHeight), style.NoShrink(true),
		style.Radius(fmHeroRadius), style.Align(style.Center), style.Justify(style.Center),
		style.Background(radixSage(p.dark, 3)), style.Shadow(shadow),
	)
	box.Children(func() {
		ui.DynamicOn(track.Get, func(tr *qqmusic.Track) {
			if tr == nil {
				ui.Box().Style(
					style.Width(style.Fill), style.Height(style.Fill), style.Radius(fmHeroRadius),
					style.Align(style.Center), style.Justify(style.Center),
					ui.GradientFill(ui.LinearGradient{
						Angle: 135, Oklab: true, From: radixGreen(false, 9), To: radixGreen(true, 6),
					}),
				).Children(func() {
					ui.Icon(kubaiLine("radio")).Style(style.Width(48), style.Height(48), style.TextColor(white.Alpha(0.94)))
				})
				return
			}
			ui.ButtonBase().Key(tr.ID).Label("打开正在播放").FocusRing(false).Style(
				style.Width(style.Fill), style.Height(style.Fill), style.Radius(fmHeroRadius),
				style.Cursor(style.CursorPointer), style.Enter(style.Scale(0.985)),
				style.Pressed(style.Scale(0.98)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}),
			).OnClick(a.action(func() { a.setNowPlaying(true) })).Children(func() {
				a.coverFill(tr.Album.PicURL, 400, fmHeroRadius)
			})
		})
	})
}

func (a *app) fmHeroMeta(track *ui.Memo[*qqmusic.Track]) {
	pl := a.pl
	type key struct {
		signedIn    bool
		hasTrack    bool
		track       *qqmusic.Track
		playing     bool
		loading     bool
		err         string
		hasPending  bool
		pendingName string
		hasActive   bool
		activeName  string
		dark        bool
	}
	ui.DynamicOn(func() key {
		a.viewRevision()
		tr := track.Get()
		pending, hasPending := a.fmPendingScene()
		active, hasActive := a.fmActiveScene()
		k := key{
			signedIn: a.profile != nil, playing: pl.Playing(), loading: pl.Loading(), err: pl.Err(),
			hasPending: hasPending, pendingName: pending.Name, hasActive: hasActive, activeName: active.Name,
			dark: a.pal.dark,
		}
		if tr != nil {
			k.hasTrack, k.track = true, tr
		}
		return k
	}, func(k key) {
		p := a.pal
		green := radixGreen(k.dark, 11)
		status := "未收听"
		statusCol := p.muted
		title := "私人电台"
		switch {
		case !k.hasTrack && k.hasPending:
			status = "正在调频"
			statusCol = green
			title = k.pendingName
		case !k.hasTrack:
			if !k.signedIn {
				status = "未登录"
			}
		default:
			title = k.activeName
			if title == "" {
				title = "私人电台"
			}
			switch {
			case k.hasPending:
				status = "正在切换到 · " + k.pendingName
			case k.loading:
				status = "正在缓冲"
			case k.playing:
				status = "正在收听"
			default:
				status = "已暂停"
			}
			statusCol = green
		}
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(0)).Children(func() {
			ui.Row().Style(style.Height(12), style.Margin(0, 0, 6, 0), style.Gap(6), style.Align(style.Center)).Children(func() {
				if k.hasTrack && k.playing && !k.loading {
					a.fmMiniBars(green)
				} else if k.hasTrack || k.hasPending {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.NoShrink(true), style.Background(statusCol.Alpha(0.62)))
				}
				ui.Text(status).Style(
					style.FontSize(12), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"),
					style.LetterSpacing(0.12), style.TextColor(statusCol),
				)
			})
			ui.Text(title).Style(
				style.FontSize(29), style.FontWeight(700), style.LineHeight(1.18), style.LetterSpacing(-0.72),
				style.Margin(3, 0, 8, 0), style.SingleLine(true), style.Ellipsis("…"),
				style.TextColor(p.text),
			)
			if k.hasTrack {
				if k.err != "" {
					ui.Text(k.err).Style(
						style.FontSize(14), style.SingleLine(true), style.Ellipsis("…"),
						style.TextColor(radixRed(k.dark, 11)),
					)
				} else {
					tr := k.track
					ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(5)).Children(func() {
						musicText(tr.Name).Style(
							style.FontSize(14), style.FontWeight(550), style.SingleLine(true),
							style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.text),
						)
						if len(tr.Artists) > 0 {
							ui.Text("·").Style(style.FontSize(14), style.NoShrink(true), style.TextColor(p.muted))
							a.artistLinks(tr, p.muted, p.text, false).Style(
								style.FontSize(14), style.SingleLine(true), style.Ellipsis("…"),
								style.Shrink(1), style.MinWidth(0),
							)
						}
					})
				}
				return
			}
			subtitle := "选择频道开始收听"
			if !k.signedIn {
				subtitle = "登录后按风格与场景随心调频"
			} else if k.hasPending {
				subtitle = "正在准备频道…"
			}
			ui.Text(subtitle).Style(
				style.FontSize(14), style.LineHeight(1.35), style.SingleLine(true), style.Ellipsis("…"),
				style.TextColor(p.muted),
			)
		})
	})
}

func (a *app) fmHeroAction(track *ui.Memo[*qqmusic.Track]) {
	pl := a.pl
	type actKey struct {
		signedIn bool
		hasTrack bool
		playing  bool
		starting bool
		dark     bool
	}
	ui.DynamicOn(func() actKey {
		a.viewRevision()
		_, starting := a.fmPendingScene()
		return actKey{
			signedIn: a.profile != nil,
			hasTrack: track.Get() != nil,
			playing:  pl.Playing(),
			starting: starting,
			dark:     a.pal.dark,
		}
	}, func(k actKey) {
		p := a.pal
		pill := func(key, label, accessible string, icon *ui.SVG, bg, fg, hoverBg, iconCol, iconHoverCol style.Color, hoverDX float32, click func()) ui.Element {
			hover := ui.NewSignal(false)
			b := ui.ButtonBase().Key(key).Label(accessible).Style(
				style.Height(36), style.Padding(0, 16, 0, 16), style.Gap(6), style.Radius(999),
				style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
				style.Background(bg), style.TextColor(fg),
				style.Hover(style.Background(hoverBg)),
				style.FocusVisible(style.Background(hoverBg)),
				style.Pressed(style.Scale(0.98)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).OnClick(a.action(click))
			b.OnHover(hover.Set)
			b.Children(func() {
				ic := func() style.Color {
					if hover.Get() {
						return iconHoverCol
					}
					return iconCol
				}
				c := ui.Current()
				ui.Icon(icon).Style(
					style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(ic),
					style.X(func() float32 {
						if hoverDX != 0 && !c.Preferences().ReduceMotion && hover.Get() {
							return hoverDX
						}
						return 0
					}),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true, Pose: true}),
				)
				ui.Text(label).Style(style.FontSize(13), style.FontWeight(550), style.SingleLine(true))
			})
			return b
		}
		ui.Box().Key("fm-hero-action").Style(style.Position(style.Absolute), style.Right(0), style.Top(53)).Children(func() {
			switch {
			case !k.signedIn:
				pill("fm-login", "登录后收听", "登录后收听", kubaiLine("radio"),
					p.accent, p.onAccent, radixGreen(k.dark, 10), p.onAccent, p.onAccent, 0, a.openLogin)
			case !k.hasTrack:
				label := "开始收听"
				if k.starting {
					label = "正在调频…"
				}
				pill("fm-start", label, label, iconPlay,
					radixSage(p.dark, 3), p.text, radixSage(p.dark, 4), p.muted, radixGreen(k.dark, 11), 0, a.playFM)
			case !k.playing:
				pill("fm-resume", "继续播放", "播放/暂停", iconPlay,
					radixSage(p.dark, 3), p.text, radixSage(p.dark, 4), p.muted, radixGreen(k.dark, 11), 0, pl.TogglePlay)
			default:
				pill("fm-next", "下一首", "下一首", iconNext,
					radixSage(p.dark, 3), p.text, radixSage(p.dark, 4), p.muted, radixGreen(k.dark, 11), 1.5, pl.Next)
			}
		})
	})
}

func (a *app) fmModesRail() {
	type key struct {
		loading bool
		scenes  *qqmusic.FMSceneList
		dark    bool
	}
	ui.DynamicOn(func() key {
		a.viewRevision()
		return key{a.fmLoading, a.fmScenes, a.pal.dark}
	}, func(st key) {
		if st.loading && st.scenes == nil {
			s := a.pageShimmer()
			ui.Row().Key("fm-modes-skeleton").Style(style.Width(style.Fill), style.Gap(7), style.Align(style.Center)).Children(func() {
				for i := range 3 {
					s.bone(999).Key(i).Style(style.Width(76), style.Height(34))
				}
			})
			return
		}
		group, ok := fmModeGroup(st.scenes)
		if !ok {
			return
		}
		ui.Row().Key("fm-modes").Style(style.Width(style.Fill), style.Gap(7), style.Align(style.Center), style.Wrap(true)).Children(func() {
			for _, scene := range group.Scenes {
				a.fmModeButton(scene, a.chooseFM)
			}
		})
	})
}

func (a *app) fmModeButton(scene qqmusic.FMScene, choose func(qqmusic.FMScene)) {
	p := a.pal
	dark := p.dark
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	hover := ui.NewSignal(false)
	b := ui.ButtonBase().Key(scene.Mode).Label(scene.Name).Style(
		style.Height(34), style.MinWidth(76), style.Padding(0, 12, 0, 11), style.Gap(6),
		style.Radius(999), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
		style.Background(func() style.Color {
			st := status.Get()
			if st.current() || st == fmSceneTuning {
				return radixGreen(dark, 3)
			}
			if hover.Get() {
				return radixSage(dark, 3)
			}
			return radixSage(dark, 2)
		}),
		style.TextColor(func() style.Color {
			st := status.Get()
			if st.current() || st == fmSceneTuning {
				return radixGreen(dark, 12)
			}
			return p.text
		}),
		style.Pressed(style.Scale(0.97)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(a.action(func() { choose(scene) }))
	b.OnHover(hover.Set)
	b.Children(func() {

		col := func() style.Color {
			st := status.Get()
			if st.current() || st == fmSceneTuning || hover.Get() {
				return radixGreen(dark, 11)
			}
			return p.muted
		}
		c := ui.Current()
		ui.Icon(kubaiLine(fmIconName(scene))).Style(
			style.Width(15.5), style.Height(15.5), style.NoShrink(true), style.TextColor(col),
			style.Y(func() float32 {
				if !c.Preferences().ReduceMotion && hover.Get() {
					return -1
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Colors: true, Pose: true}),
		)
		ui.Text(fmModeLabel(scene.Name)).Style(
			style.FontSize(13), style.SingleLine(true),
			style.FontWeight(func() style.Weight {
				if status.Get().current() || status.Get() == fmSceneTuning {
					return style.Weight(600)
				}
				return style.Weight(500)
			}),
		)
	})
}
