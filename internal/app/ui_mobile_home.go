package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

func (a *app) mobileBrowse(title string, body func()) {
	state := a.pageState().scroll
	if a.route.page == pageSquare {
		state = a.squareScrollState()
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		if title != "" {
			ui.Row().Style(s.Height(52), s.Padding(0, 4), s.Align(s.Center)).Children(func() {
				iconButton(iconBack, 20, a.pal.text, "返回").Style(s.Width(44), s.Height(44)).OnClick(a.action(a.back))
				ui.Text(title).Style(s.Grow(1), s.Margin(0, 44, 0, 0), s.TextAlign(s.Center), s.FontSize(18), s.FontWeight(700))
			})
		}
		ui.ScrollView().Key(a.route.page).TrackScroll(state).Style(s.Grow(1), s.MinHeight(0), s.Padding(12, 19, a.mobileBottomInset(), 19)).Children(body)
	})
}

func (a *app) mobileHome() {
	a.watchDailyRollover()
	now := ui.Current().Now()
	a.mobileBrowse("", func() {
		hello := greeting(now)
		if profile := a.homeProfile(); profile != nil {
			hello += "，" + profile.Nickname
		}
		ui.Row().Style(s.Align(s.Center), s.Height(38), s.Margin(0, 0, 12, 0)).Children(func() {
			ui.Text(hello).Style(s.FontSize(25), s.FontWeight(750), s.LetterSpacing(-0.45), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
		})
		if a.homeProfile() != nil && len(a.daily) > 0 {
			a.mobileDailyCard()
		} else if a.homeDailyPending() {
			a.mobileDailySkeleton(a.pageShimmer())
		}
		if d := a.songShelves; d != nil && len(d.shelves) > 0 && a.homeProfile() != nil {
			a.mobileSongShelf(&d.shelves[0])
		}
		a.mobileHomePlaylists()
	})
}

func (a *app) mobileSongShelf(shelf *qqmusic.SongShelf) {
	if a.shelfPagers == nil {
		a.shelfPagers = map[*qqmusic.SongShelf]*songShelfPager{}
	}
	pager := a.shelfPagers[shelf]
	if pager == nil {
		pager = &songShelfPager{}
		a.shelfPagers[shelf] = pager
	}
	pager.layout(len(shelf.Tracks), 3)
	c := ui.Current()
	page := ui.NewSignal(pager.page)
	offset := ui.NewAnimated(0, ui.Animation{Duration: 220 * time.Millisecond})
	contentW := max(float32(180), c.Size().Peek().Width-38)
	pageW := contentW * 0.88
	const gap = 14
	step := pageW + gap
	var viewport ui.Element
	settle := func(delta int) {
		offset.Stop()
		if pager.move(delta) {
			page.Set(pager.page)
			offset.Jump(max(-step, min(step, offset.Peek()+float32(delta)*step)))
		}
		if c.Preferences().ReduceMotion {
			offset.Jump(0)
		} else {
			offset.Set(0)
		}
	}
	ui.Row().Style(s.Height(44), s.Margin(8, 0, 5, 0), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(shelf.Title).Style(s.FontSize(18), s.FontWeight(750), s.LetterSpacing(-0.25), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
		busy := a.songShelves != nil && a.songShelves.loading
		label := "换一批"
		if busy {
			label = "更新中…"
		}
		ui.ButtonBase().Label("更换歌曲推荐").Disabled(busy || !a.canRefreshSongShelves()).Style(
			s.Height(30), s.Padding(0, 10), s.Gap(4), s.Radius(999), s.Align(s.Center), s.NoShrink(true),
			s.Background(radixSage(a.pal.dark, 3)), s.TextColor(a.pal.muted),
			s.Hover(s.Background(radixSage(a.pal.dark, 4))),
			s.Pressed(s.Scale(0.95)), s.Disabled(s.Opacity(0.55)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		).OnClick(a.action(a.loadSongShelves)).Children(func() {
			ui.Icon(iconReload).Style(s.Width(13), s.Height(13))
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
		})
	})
	viewport = ui.Box().Style(s.Overflow(s.Clip), s.Position(s.Relative), s.Margin(0, -19, 0, 0), s.Height(float32(min(3, len(shelf.Tracks))*56)))
	if pager.pages() > 1 {
		var start ui.Point
		var lastMove time.Time
		var dragging bool
		viewport.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				start, dragging = ev.Window, false
			case ui.PointerMove:
				dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
				if !dragging && (abs32(dx) < 8 || abs32(dx) <= abs32(dy)) {
					return
				}
				dragging = true
				lo, hi := -step, step
				if pager.page == 0 {
					hi = 0
				}
				if pager.page == pager.pages()-1 {
					lo = 0
				}
				offset.Jump(ui.Rubberband(dx, lo, hi, step))
				lastMove = c.Now()
			case ui.PointerRelease:
				if !dragging {
					return
				}
				x, v := offset.Peek(), float32(0)
				if c.Now().Sub(lastMove) < 80*time.Millisecond {
					v = offset.Velocity()
				}
				switch {
				case x < -48 || x < -12 && v < -450:
					settle(1)
				case x > 48 || x > 12 && v > 450:
					settle(-1)
				default:
					settle(0)
				}
			case ui.PointerCancel:
				settle(0)
			}
		})
	}
	viewport.Children(func() {
		render := func(index int, baseX float32) {
			p := *pager
			p.page = index
			first := p.start()
			ui.Column().Key(index).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(pageW),
				s.X(func() float32 { return offset.Get() + baseX })).Children(func() {
				for i := first; i < min(first+p.size, p.total); i++ {
					tr := &shelf.Tracks[i]
					ui.Row().Key(i).Style(s.Height(56), s.Align(s.Center)).Children(func() {
						ui.ButtonBase().Label(tr.Name).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(10)).Disabled(!tr.Playable()).OnClick(func() { a.playShelfSong(shelf, i) }).Children(func() {
							a.cover(tr.Album.PicURL, 120, 46, 9)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Shrink(1), s.Gap(2)).Children(func() {
								mediumMusicText(tr.Name).Style(s.FontSize(14.5), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"))
								musicText(tr.ArtistNames()).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(a.pal.muted), s.Ellipsis("…"))
							})
						})
						iconButton(iconMore, 18, a.pal.muted, "歌曲操作").Style(s.Width(40), s.Height(40)).OnClick(func() { a.mobileSongMenu(tr) })
					})
				}
			})
		}
		ui.DynamicOn(page.Get, func(index int) {
			render(index, 0)
			if index+1 < pager.pages() {
				render(index+1, step)
			}
			if index > 0 {
				render(index-1, -step)
			}
		})
	})
}

func (a *app) mobileHomePlaylists() {
	if n := len(a.recPlaylists); n > 0 {
		a.section("今日为你推荐").Style(s.FontSize(18), s.FontWeight(750), s.Margin(18, 0, 12, 0))
		a.mobileRecommendStrip(a.recPlaylists[:min(8, n)])
	}
	a.mobileHomeCharts()
	if n := len(a.featured); n > 0 {
		a.mobileBrowseLink("精选歌单", "歌单广场", route{page: pageSquare})
		a.mobilePlaylistGrid(a.featured[:min(6, n)], 3)
	}
	if a.homeLoading && len(a.charts)+len(a.featured) == 0 {
		a.playlistCardsSkeleton(a.pageShimmer(), 4, 150, false)
	} else if a.homeErr != "" {
		a.squareError(a.homeErr, a.loadHome)
	}
}

func (a *app) mobileRecommendStrip(lists []qqmusic.Playlist) {
	ui.Row().ScrollSnap(s.SnapMandatory).Scrollbars(false).Style(
		s.Overflow(s.ScrollX), s.Gap(12), s.Margin(0, -19, 0, -19), s.Padding(0, 19),
	).Children(func() {
		for i := range lists {
			pl := &lists[i]
			ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(
				s.Width(132), s.NoShrink(true), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(8),
				s.SnapAlign(s.Start),
			).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
				ui.Box().Style(s.Width(132), s.Height(132), s.Radius(12), s.Overflow(s.Clip)).Children(func() {
					a.coverFill(pl.Cover(), 300, 12)
				})
				ui.Text(pl.Name).Style(s.FontSize(13), s.FontWeight(550), s.MaxLines(2), s.Ellipsis("…"), s.LineHeight(1.25))
			})
		}
	})
}

func (a *app) mobileHomeCharts() {
	cards := mobileChartCards(a.charts)
	if len(cards) == 0 {
		return
	}
	a.mobileBrowseLink("排行榜", "全部榜单", route{page: pageCharts})
	fills := ui.NewMemo(func() [4]s.Color {
		a.artRevision()
		var out [4]s.Color
		for i, pl := range cards {
			out[i] = a.mobileChartFill(pl)
		}
		return out
	})
	ui.Row().ScrollSnap(s.SnapMandatory).Scrollbars(false).Style(
		s.Overflow(s.ScrollX), s.Gap(12), s.Margin(0, -19, 0, -19), s.Padding(0, 19),
	).Children(func() {
		for i, pl := range cards {
			index := i
			a.mobileChartCard(pl, func() s.Color { return fills.Get()[index] })
		}
	})
}

func (a *app) mobileChartFill(pl *qqmusic.Playlist) s.Color {
	fill := radixSage(a.pal.dark, 3)
	if pl.Cover() == "" {
		return fill
	}
	art := a.art.get(qqmusic.Sized(pl.Cover(), 120), artTint)
	if art == nil || art.failed || !art.tint.IsSet() {
		return fill
	}
	mix := float32(0.10)
	if a.pal.dark {
		mix = 0.14
	}
	return fill.Mix(art.tint, mix)
}

func mobileDailyLayout() s.Attr {
	return s.Of(s.Height(116), s.Padding(12, 14), s.Radius(20), s.Gap(10), s.Align(s.Center))
}

func (a *app) mobileDailyCard() {
	songs := a.daily
	ours, playing := a.dailyPlaying()
	now := a.dailyCardDate(ui.Current().Now())
	art := ui.NewMemo(func() [3]*artwork {
		a.artRevision()
		var result [3]*artwork
		for i := 0; i < min(3, len(songs)); i++ {
			result[i] = a.art.get(qqmusic.Sized(songs[i].Album.PicURL, 240), artTint)
		}
		return result
	})
	aura := ui.NewMemo(func() [4]s.Color {
		item := art.Get()
		base, c0, c1, c2 := dailyAuraColors(item[0], item[1], item[2])
		return [4]s.Color{base, c0, c1, c2}
	})
	ink := radixSage(false, 12)
	card := ui.ButtonBase().Key("daily").Label("每日推荐").Style(
		mobileDailyLayout(), s.TextColor(radixPaper),
		s.Background(func() s.Color { return aura.Get()[0] }), s.Overflow(s.Clip),
		s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Spread: -10, Color: radixInk.Alpha(0.28)}),
	)
	card.OnClick(func() { a.open(route{page: pageDaily}) })
	card.Children(func() {
		backdrop := ui.Box().PassThrough(true).Style(fullPlaybackLayer()).Draw(func(p *ui.Painter, r ui.Rect) {
			colors := aura.Peek()
			base, c0, c1, c2 := colors[0], colors[1], colors[2], colors[3]
			p.FillGradient(r, ui.LinearGradient{Angle: 105, Stops: []ui.GradientStop{
				{Color: base.Mix(c0, 0.16), At: 0},
				{Color: base.Mix(c1, 0.10), At: 0.36},
				{Color: base, At: 0.68},
				{Color: base.Mix(c2, 0.14), At: 1},
			}}, 20)
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.82, Y: 0.42}, Radius: 170,
				Stops: []ui.GradientStop{{Color: c0.Alpha(0.42), At: 0}, {Color: c0.Alpha(0), At: 1}},
			}, 20)
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.10, Y: 0.95}, Radius: 190,
				Stops: []ui.GradientStop{{Color: c2.Alpha(0.30), At: 0}, {Color: c2.Alpha(0), At: 1}},
			}, 20)
			p.Border(r, white.Alpha(0.14), 1, 20)
		})
		var vinyl ui.Element
		ui.Box().Style(s.Width(88), s.Height(82), s.NoShrink(true), s.Position(s.Relative)).Children(func() {
			vinyl = ui.Box().Style(s.Position(s.Absolute), s.Left(20), s.Top(7), s.Width(68), s.Height(68), s.Radius(34),
				s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Spread: -3, Color: radixInk.Alpha(0.42)}),
			).Draw(func(p *ui.Painter, r ui.Rect) {
				drawRecord(p, r, bitmap(art.Peek()[0]), 0)
			})
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(3), s.Width(76), s.Height(76), s.Radius(11), s.Overflow(s.Clip),
				s.Shadow(s.BoxShadow{Y: 5, Blur: 12, Spread: -4, Color: radixInk.Alpha(0.45)}),
			).Children(func() {
				a.coverFill(songs[0].Album.PicURL, 240, 11)
				ui.Box().PassThrough(true).Style(fullPlaybackLayer(), s.Radius(11), s.BorderWidth(1), s.BorderColor(white.Alpha(0.16)))
			})
		})
		ui.Effect(func() {
			art.Get()
			aura.Get()
			backdrop.Repaint()
			vinyl.Repaint()
		})
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(5), s.Justify(s.Center), s.Align(s.Start)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Text("每日推荐").Style(s.FontSize(19), s.FontWeight(800), s.LetterSpacing(-0.3), s.SingleLine(true), s.NoShrink(true))
				mobileDailyDateCapsule(now)
			})
			ui.Spans(dailyArtistSpans(songs)).Style(s.FontSize(12), s.TextColor(white.Alpha(0.78)), s.Width(s.Fill), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
		})
		play := ui.ButtonBase().Style(
			s.Width(38), s.Height(38), s.Radius(999), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.Background(white), s.TextColor(ink),
			s.Hover(s.Background(radixSage(false, 3))),
			s.Shadow(s.BoxShadow{Y: 5, Blur: 12, Spread: -4, Color: radixInk.Alpha(0.32)}),
			s.Pressed(s.Scale(0.92)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		)
		play.Label(func() string {
			ours, playing := a.dailyPlaying()
			switch {
			case playing:
				return "暂停播放"
			case ours:
				return "继续播放"
			}
			return "播放"
		})
		play.Children(func() {
			ui.DynamicOn(func() bool { return playing && a.pl.Playing() }, func(bars bool) {
				if bars {
					accent := a.pal.accent
					ui.Box().Style(s.Width(13), s.Height(12)).Draw(func(p *ui.Painter, r ui.Rect) {
						lv, live := a.pl.Levels()
						a.dailyBars.step(p.Now(), lv, live)
						drawBars(p, r, &a.dailyBars, 4, accent, 2.2)
						if live || a.dailyBars.group(0, player.Bands) > 0.01 {
							p.AnimationFrameRate(dailyRate)
						}
					})
					return
				}
				icon := iconPlay
				margin := s.Margin(0, 0, 0, 2)
				if playing {
					icon = iconPause
					margin = s.Margin(0, 0, 0, 0)
				}
				ui.Icon(icon).Style(s.Width(14), s.Height(14), margin)
			})
		})
		play.OnClick(func() {
			if ours {
				a.pl.TogglePlay()
			} else {
				a.pl.PlayQueue(songs, firstPlayable(songs))
			}
		})
	})
}

func mobileDailyDateCapsule(now time.Time) ui.Element {
	return ui.Row().Style(s.Height(21), s.Padding(0, 8), s.Radius(999),
		s.Background(white.Alpha(0.13)), s.BorderWidth(1), s.BorderColor(white.Alpha(0.14)),
		s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Textf("%d/%d %s", now.Month(), now.Day(), shortWeekday(now)).Style(
			s.FontSize(10.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(white.Alpha(0.86)), s.SingleLine(true))
	})
}

func (a *app) mobileBrowseLink(title, action string, r route) {
	if action == "" {
		action = title
	}
	ui.ButtonBase().Label(action).Style(s.Height(46), s.Margin(14, 0, 4, 0), s.Gap(4), s.Align(s.Center)).OnClick(func() { a.open(r) }).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(750), s.FontSize(18))
		if action != title {
			ui.Text(action).Style(s.FontSize(13), s.TextColor(a.pal.muted))
		}
		ui.Icon(iconForward).Style(s.Width(16), s.Height(16), s.TextColor(a.pal.muted))
	})
}

// QQ Music can change the order and names of the available charts.
func mobileChartCards(charts []qqmusic.Playlist) []*qqmusic.Playlist {
	picked := make([]*qqmusic.Playlist, 0, 4)
	used := map[int]bool{}
	add := func(i int) {
		picked = append(picked, &charts[i])
		used[i] = true
	}
	for _, name := range []string{"飙升榜", "热歌榜"} {
		for i := range charts {
			if len(picked) == 4 {
				break
			}
			if !used[i] && strings.Contains(charts[i].Name, name) {
				add(i)
				break
			}
		}
	}
	for i := range charts {
		if len(picked) == 4 {
			break
		}
		if !used[i] {
			add(i)
		}
	}
	return picked
}

func (a *app) mobileChartCard(pl *qqmusic.Playlist, fill func() s.Color) {
	update := pl.UpdateFreq
	if update == "" {
		update = "每日更新"
	}
	ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(
		s.Width(266), s.NoShrink(true), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(9),
		s.Padding(13, 14), s.Radius(16), s.Background(fill),
		s.BorderWidth(1), s.BorderColor(a.pal.hairline), s.SnapAlign(s.Start),
		s.Dynamic(func() s.Attr {
			return s.Hover(s.Background(fill().Mix(radixSage(a.pal.dark, 5), 0.35)))
		}),
		s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(8), s.Overflow(s.Clip)).Children(func() {
				a.coverFill(pl.Cover(), 120, 8)
			})
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(pl.Name).Style(s.FontSize(15), s.FontWeight(750), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text(update).Style(s.FontSize(11), s.TextColor(a.pal.muted), s.SingleLine(true))
			})
			ui.Icon(iconForward).Style(s.Width(14), s.Height(14), s.TextColor(a.pal.muted))
		})
		if len(pl.Preview) > 0 {
			ui.Column().Style(s.Gap(5)).Children(func() {
				for i, line := range pl.Preview[:min(3, len(pl.Preview))] {
					ink := a.pal.muted
					if i == 0 {
						ink = radixGreen(a.pal.dark, 11)
					}
					ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Height(18)).Children(func() {
						ui.Textf("%d", i+1).Style(s.Width(14), s.FontSize(12.5), s.FontWeight(700), s.FontFeatures("tnum"), s.TextColor(ink), s.TextAlign(s.Center))
						musicText(line.First).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"))
						if line.Second != "" {
							ui.Text(line.Second).Style(s.Shrink(1), s.MinWidth(0), s.MaxWidth(72), s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.TextAlign(s.End), s.TextColor(a.pal.muted))
						}
					})
				}
			})
		}
	})
}

func (a *app) mobilePlaylistGrid(lists []qqmusic.Playlist, cols int) {
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(11), s.GapY(14)).Children(func() {
		for i := range lists {
			pl := &lists[i]
			ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(6)).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
				ui.Box().Style(s.AspectRatio(1), s.Radius(10)).Children(func() { a.coverFill(pl.Cover(), 400, 10) })
				ui.Text(pl.Name).Style(s.FontSize(12.5), s.FontWeight(500), s.SingleLine(true), s.Ellipsis("…"))
			})
		}
	})
}

func (a *app) mobileCharts() {
	a.mobileBrowse("全部榜单", func() {
		if len(a.charts) > 0 {
			a.mobilePlaylistGrid(a.charts, 3)
		} else if a.homeLoading {
			a.playlistCardsSkeleton(a.pageShimmer(), 6, 150, false)
		} else {
			a.squareError(a.homeErr, a.loadHome)
		}
	})
}

func (a *app) mobileSquare() {
	a.ensureSquareInit()
	a.mobileBrowse("歌单广场", func() {
		ui.Row().Style(s.Wrap(true), s.Gap(6), s.Margin(0, 0, 18, 0)).Children(func() {
			for _, tab := range a.squareDisplayTabs() {
				a.squareTabPill(tab.Name, a.squareTabMatches(tab)).Key(tab.ID).Style(s.Height(40)).OnClick(a.action(func() { a.selectSquareCategory(tab.ID, tab.ID, tab.Name, tab.ID > 0 && tab.IsAI()) }))
			}
		})
		state := &a.square
		items, page, more := state.feedItems, &state.feedPage, a.loadMoreSquareFeed
		key := squareTabKey{id: state.activeID, ai: state.activeAI}
		if key.id == squareTabEditorialID {
			items = state.feedHead
		} else if key.id > 0 {
			cat := state.cats[key]
			if cat == nil {
				return
			}
			items, page, more = cat.items, &cat.page, func() { a.loadMoreSquareCategory(key) }
		}
		if len(items) == 0 {
			switch {
			case page.loading:
				a.playlistCardsSkeleton(a.pageShimmer(), 6, 150, false)
			case page.err != "":
				a.squareError(page.err, more)
			default:
				a.empty("暂无歌单")
			}
			return
		}
		a.mobilePlaylistGrid(items, 3)
		if key.id != squareTabEditorialID {
			a.pageFoot(page, more)
		}
	})
}
