package app

import (
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

func (a *app) mobileBrowse(title string, body func()) {
	safe := ui.Current().SafeArea()
	state := a.pageState().scroll
	if a.route.page == pageSquare {
		state = a.squareScrollState()
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.ScrollView().Key(a.route.page).TrackScroll(state).Style(
			s.Grow(1), s.MinHeight(0),
			s.Dynamic(func() s.Attr {
				in := safe.Get()
				top := float32(12)
				if title == "" {
					top += in.Top
				} else {
					top += in.Top + 52
				}
				return s.Padding(top, 19, a.mobileBottomInset()+in.Bottom, 19)
			}),
		).Children(body)
		a.mobileStatusScrim(nil)
		if title != "" {
			ui.Column().PassThrough(true).Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
				s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, 0, 0) }),
			).Children(func() {
				ui.Row().PassThrough(true).Style(s.Height(52), s.Padding(0, 4), s.Align(s.Center)).Children(func() {
					iconButton(iconBack, 20, a.pal.text, "返回").Style(s.Width(44), s.Height(44)).OnClick(a.action(a.back))
					ui.Text(title).Style(s.Grow(1), s.Margin(0, 44, 0, 0), s.TextAlign(s.Center), s.FontSize(18), s.FontWeight(700))
				})
			})
		}
	})
}

func (a *app) mobileHome() {
	a.watchDailyRollover()
	c := ui.Current()
	safe := c.SafeArea()
	now := c.Now()
	state := a.pageState().scroll
	refreshing := ui.NewSignal(a.mobileRefreshing)
	ui.Watch(func() bool { a.viewRevision(); return a.mobileRefreshing }, func(on, _ bool) {
		refreshing.Set(on)
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.ScrollView().Key(a.route.page).TrackScroll(state).Scrollbars(false).
			PullToRefresh(refreshing, func() {
				a.refreshMobileHome()
				a.refreshView()
			}).
			Style(
				s.Grow(1), s.MinHeight(0),
				s.Dynamic(func() s.Attr {
					in := safe.Get()
					return s.Padding(28+in.Top, 19, a.mobileBottomInset()+in.Bottom, 19)
				}),
			).Children(func() {
			hello := greeting(now)
			if profile := a.homeProfile(); profile != nil {
				hello += "，" + profile.Nickname
			}
			ui.Row().Style(s.Align(s.Center), s.Height(40), s.Margin(0, 0, 17, 0), s.Gap(10)).Children(func() {
				ui.Text(hello).Style(s.FontSize(27), s.FontWeight(700), s.LetterSpacing(-0.5), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
			})
			if a.homeProfile() != nil && len(a.daily) > 0 {
				a.mobileHeroStrip()
			} else if a.homeDailyPending() {
				a.mobileDailySkeleton(a.pageShimmer())
			}
			if d := a.songShelves; d != nil && len(d.shelves) > 0 && a.homeProfile() != nil {
				a.mobileSongShelf(&d.shelves[0])
			}
			if n := len(a.recPlaylists); n > 0 {
				a.section("推荐歌单").Style(s.FontSize(18), s.FontWeight(650), s.Margin(24, 0, 13, 0))
				a.mobileRecommendStrip(a.recPlaylists[:min(8, n)])
			}
			if n := len(a.featured); n > 0 {
				a.mobileBrowseLink("精选歌单", "歌单广场", route{page: pageSquare})
				a.mobileRecommendStrip(a.featured[:min(8, n)])
			}
			if d := a.songShelves; d != nil && a.homeProfile() != nil {
				for i := 1; i < min(3, len(d.shelves)); i++ {
					a.mobileSongShelf(&d.shelves[i])
				}
			}
			a.mobileHomePlaylists()
		})
		a.mobileStatusScrim(state)
	})
}

// cleanShelfTitle strips emoji and decorative symbols, and replaces chatty
// nickname-based marketing templates with a calm fallback while keeping
// contextual titles such as "听XX的也会听".
func cleanShelfTitle(title, nickname string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case r == '\uFE0F' || r == '\u200D' || r == '\u20E3' || unicode.Is(unicode.Cf, r):
			continue
		case unicode.Is(unicode.So, r), unicode.Is(unicode.Sk, r):
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" {
		return "猜你喜欢"
	}
	if nickname != "" && strings.Contains(cleaned, nickname) {
		return "猜你喜欢"
	}
	if strings.Contains(cleaned, "这是你的") {
		return "猜你喜欢"
	}
	return cleaned
}

func (a *app) mobileSongShelf(shelf *qqmusic.SongShelf) {
	nickname := ""
	if profile := a.homeProfile(); profile != nil {
		nickname = profile.Nickname
	}
	ui.Text(cleanShelfTitle(shelf.Title, nickname)).Style(
		s.FontSize(18), s.FontWeight(650), s.LetterSpacing(-0.25), s.Margin(24, 0, 13, 0),
		s.SingleLine(true), s.Ellipsis("…"),
	)
	ui.Row().ScrollSnap(s.SnapMandatory).Scrollbars(false).Style(
		s.Overflow(s.ScrollX), s.Gap(12), s.Margin(0, -19, 0, -19), s.Padding(0, 19),
	).Children(func() {
		for i := range shelf.Tracks {
			tr := &shelf.Tracks[i]
			card := ui.ButtonBase().Key(tr.ID).Label(tr.Name).Style(
				s.Width(132), s.NoShrink(true), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(3),
				s.SnapAlign(s.Start),
			).Disabled(!tr.Playable()).OnClick(func() { a.playShelfSong(shelf, i) }).OnLongPress(func() {
				a.mobileSongMenu(tr)
			})
			if !tr.Playable() {
				card.Style(ui.LiveOpacity(0.42))
			}
			card.Children(func() {
				ui.Box().Style(s.Width(132), s.Height(132), s.Radius(12), s.Overflow(s.Clip)).Children(func() {
					a.coverFill(tr.Album.PicURL, 300, 12)
				})
				mediumMusicText(tr.Name).Style(
					s.FontSize(13.5), s.FontWeight(500),
					s.TextColor(func() s.Color {
						a.viewRevision()
						if cur := a.pl.Current(); cur != nil && cur.ID == tr.ID {
							return radixGreen(a.pal.dark, 11)
						}
						return a.pal.text
					}),
					s.SingleLine(true), s.Ellipsis("…"), s.LineHeight(1.25),
				)
				musicText(tr.ArtistNames()).Style(
					s.FontSize(12), s.TextColor(a.pal.muted),
					s.SingleLine(true), s.Ellipsis("…"), s.LineHeight(1.25),
				)
			})
		}
	})
}

func (a *app) mobileHomePlaylists() {
	a.mobileHomeCharts()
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
					if pl.PlayCount > 0 {
						ui.Row().Style(s.Position(s.Absolute), s.Top(8), s.Right(8), s.Padding(2, 7), s.Radius(999),
							s.Gap(3), s.Align(s.Center), s.Background(radixInk.Alpha(0.38)), s.TextColor(radixPaper)).Children(func() {
							ui.Icon(iconHeadset).Style(s.Width(10), s.Height(10))
							ui.Text(plays(pl.PlayCount)).Style(s.FontSize(10.5), s.FontWeight(600), s.FontFeatures("tnum"))
						})
					}
				})
				ui.Text(pl.Name).Style(s.FontSize(13), s.FontWeight(450), s.SingleLine(true), s.Ellipsis("…"), s.LineHeight(1.25))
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
	ui.Row().ScrollSnap(s.SnapMandatory).Scrollbars(false).Style(
		s.Overflow(s.ScrollX), s.Gap(12), s.Margin(0, -19, 0, -19), s.Padding(0, 19),
	).Children(func() {
		for _, pl := range cards {
			a.mobileChartCard(pl)
		}
	})
}

const (
	mobileHeroHeight = 140
	mobileHeroRadius = 20
	mobileHeroGap    = 12
)

// mobileHeroWidth sizes a hero card to about two thirds of the content width,
// so the next card peeks on the right edge on typical phone screens.
func mobileHeroWidth(windowWidth float32) float32 {
	return max(220, (windowWidth-38)*0.68)
}

func (a *app) mobileHeroStrip() {
	width := mobileHeroWidth(ui.Current().Size().Peek().Width)
	ui.Row().ScrollSnap(s.SnapMandatory).Scrollbars(false).Style(
		s.Overflow(s.ScrollX), s.Gap(mobileHeroGap), s.Margin(0, -19, 0, -19), s.Padding(0, 19),
	).Children(func() {
		a.mobileDailyCard(width)
		a.mobileRadioCard(width)
	})
}

func (a *app) mobileDailyCard(width float32) {
	songs := a.daily
	art := ui.NewMemo(func() [3]*artwork {
		a.artRevision()
		var result [3]*artwork
		if len(songs) > 0 {
			result[0] = a.art.get(qqmusic.Sized(songs[0].Album.PicURL, 240), artBackdrop)
			for i := 1; i < min(3, len(songs)); i++ {
				result[i] = a.art.get(qqmusic.Sized(songs[i].Album.PicURL, 240), artTint)
			}
		}
		return result
	})
	aura := ui.NewMemo(func() [4]s.Color {
		item := art.Get()
		base, c0, c1, c2 := dailyAuraColors(item[0], item[1], item[2])
		return [4]s.Color{base, c0, c1, c2}
	})
	card := ui.ButtonBase().Key("daily").Label("每日推荐").Style(
		s.Width(width), s.Height(mobileHeroHeight), s.NoShrink(true), s.SnapAlign(s.Start),
		s.Padding(15, 16), s.Radius(mobileHeroRadius), s.Direction(s.Vertical),
		s.Align(s.Stretch), s.Justify(s.SpaceBetween), s.TextColor(radixPaper), s.Overflow(s.Clip),
		s.Background(func() s.Color { return aura.Get()[0] }),
	)
	card.OnClick(func() { a.open(route{page: pageDaily}) })
	card.Children(func() {
		backdrop := ui.Box().PassThrough(true).Style(fullPlaybackLayer()).Draw(func(p *ui.Painter, r ui.Rect) {
			colors := aura.Peek()
			base, c0, c1, c2 := colors[0], colors[1], colors[2], colors[3]
			cover := art.Peek()[0]
			if bmp := backdrop(cover); bmp != nil && !cover.failed {
				w, h := bmp.Size()
				p.Clip(r, mobileHeroRadius, func() {
					p.Image(bmp, coverRect(r, float32(w), float32(h)), ui.FillBox)
					p.FillGradient(r, ui.LinearGradient{Angle: 225, Stops: []ui.GradientStop{
						{Color: radixInk.Alpha(0.14), At: 0},
						{Color: radixInk.Alpha(0.58), At: 1},
					}}, 0)
				})
				p.Border(r, white.Alpha(0.14), 1, mobileHeroRadius)
				return
			}
			p.FillGradient(r, ui.LinearGradient{Angle: 105, Stops: []ui.GradientStop{
				{Color: base.Mix(c0, 0.16), At: 0},
				{Color: base.Mix(c1, 0.10), At: 0.36},
				{Color: base, At: 0.68},
				{Color: base.Mix(c2, 0.14), At: 1},
			}}, mobileHeroRadius)
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.82, Y: 0.42}, Radius: 170,
				Stops: []ui.GradientStop{{Color: c0.Alpha(0.42), At: 0}, {Color: c0.Alpha(0), At: 1}},
			}, mobileHeroRadius)
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.10, Y: 0.95}, Radius: 190,
				Stops: []ui.GradientStop{{Color: c2.Alpha(0.30), At: 0}, {Color: c2.Alpha(0), At: 1}},
			}, mobileHeroRadius)
			p.Border(r, white.Alpha(0.14), 1, mobileHeroRadius)
		})
		ui.Effect(func() {
			art.Get()
			aura.Get()
			backdrop.Repaint()
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Height(36), s.MinWidth(0)).Children(func() {
			ui.Icon(iconCalendar).Style(s.Width(20), s.Height(20), s.TextColor(white.Alpha(0.92)))
			ui.Box().Style(s.Grow(1))
			play := ui.ButtonBase().Style(
				s.Width(34), s.Height(34), s.Radius(999), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.Background(white.Alpha(0.18)), s.BorderWidth(1), s.BorderColor(white.Alpha(0.16)),
				s.Hover(s.Background(white.Alpha(0.28))),
				s.Pressed(s.Scale(0.92)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			)
			play.Label(func() string {
				a.viewRevision()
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
				ui.DynamicOn(func() bool {
					a.viewRevision()
					_, playing := a.dailyPlaying()
					return playing
				}, func(bars bool) {
					if bars {
						ui.Box().Style(s.Width(13), s.Height(12)).Draw(func(p *ui.Painter, r ui.Rect) {
							lv, live := a.pl.Levels()
							a.dailyBars.step(p.Now(), lv, live)
							drawBars(p, r, &a.dailyBars, 4, white, 2.2)
							if live || a.dailyBars.group(0, player.Bands) > 0.01 {
								p.AnimationFrameRate(dailyRate)
							}
						})
						return
					}
					ui.Icon(iconPlay).Style(s.Width(13), s.Height(13), s.Margin(0, 0, 0, 2))
				})
			})
			play.OnClick(func() {
				if ours, _ := a.dailyPlaying(); ours {
					a.pl.TogglePlay()
				} else {
					a.pl.PlayQueue(songs, firstPlayable(songs))
				}
			})
		})
		ui.Column().Style(s.Gap(4), s.Align(s.Start), s.MinWidth(0)).Children(func() {
			ui.Text("每日推荐").Style(s.FontSize(19), s.FontWeight(800), s.LetterSpacing(-0.3), s.SingleLine(true), s.NoShrink(true))
			ui.Spans(dailyArtistSpans(songs)).Style(s.FontSize(12), s.TextColor(white.Alpha(0.78)), s.Width(s.Fill), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
		})
	})
}

func (a *app) mobileRadioCard(width float32) {
	pl := a.pl
	base := radixRed(false, 9).Mix(radixOrange9, 0.42).Mix(radixInk, 0.22)
	card := ui.ButtonBase().Key("radio").Label("电台").Style(
		s.Width(width), s.Height(mobileHeroHeight), s.NoShrink(true), s.SnapAlign(s.Start),
		s.Padding(15, 16), s.Radius(mobileHeroRadius), s.Direction(s.Vertical),
		s.Align(s.Stretch), s.Justify(s.SpaceBetween), s.TextColor(radixPaper), s.Overflow(s.Clip),
		s.Background(base),
	)
	tint := ui.NewMemo(func() s.Color {
		a.viewRevision()
		a.artRevision()
		if !strings.HasPrefix(pl.Radio(), "fm:") {
			return s.Color{}
		}
		tr := pl.Current()
		if tr == nil {
			return s.Color{}
		}
		art := a.art.get(qqmusic.Sized(tr.Album.PicURL, 240), artTint)
		if art == nil || art.failed || !art.tint.IsSet() {
			return s.Color{}
		}
		return art.tint
	})
	card.OnClick(a.action(func() {
		switch {
		case !strings.HasPrefix(pl.Radio(), "fm:"):
			a.playFM()
		case !pl.Playing():
			pl.TogglePlay()
		default:
			a.setNowPlaying(true)
		}
	}))
	card.Children(func() {
		backdrop := ui.Box().PassThrough(true).Style(fullPlaybackLayer()).Draw(func(p *ui.Painter, r ui.Rect) {
			warm := radixAmber(false, 9).Mix(radixOrange9, 0.55)
			rose := radixRed(false, 10).Mix(radixInk, 0.18)
			ground := base
			if t := tint.Peek(); t.IsSet() {
				ground = ground.Mix(t, 0.16)
				warm = warm.Mix(t, 0.14)
			}
			p.FillGradient(r, ui.LinearGradient{Angle: 112, Stops: []ui.GradientStop{
				{Color: ground.Mix(warm, 0.26), At: 0},
				{Color: ground, At: 0.55},
				{Color: ground.Mix(rose, 0.42), At: 1},
			}}, mobileHeroRadius)
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.84, Y: 0.16}, Radius: 160,
				Stops: []ui.GradientStop{{Color: warm.Alpha(0.50), At: 0}, {Color: warm.Alpha(0), At: 1}},
			}, mobileHeroRadius)
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.08, Y: 0.96}, Radius: 180,
				Stops: []ui.GradientStop{{Color: rose.Alpha(0.36), At: 0}, {Color: rose.Alpha(0), At: 1}},
			}, mobileHeroRadius)
			p.Border(r, white.Alpha(0.16), 1, mobileHeroRadius)
		})
		ui.Effect(func() {
			tint.Get()
			backdrop.Repaint()
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Height(36), s.MinWidth(0)).Children(func() {
			ui.Icon(iconRadio).Style(s.Width(19), s.Height(19), s.TextColor(white.Alpha(0.92)))
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(s.Width(34), s.Height(34), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
				s.Background(white.Alpha(0.18)), s.BorderWidth(1), s.BorderColor(white.Alpha(0.16))).Children(func() {
				ui.DynamicOn(func() int {
					a.viewRevision()
					if strings.HasPrefix(pl.Radio(), "fm:") && pl.Playing() && pl.Current() != nil {
						return 1
					}
					return 0
				}, func(state int) {
					if state == 1 {
						ui.Box().Style(s.Width(13), s.Height(12)).Draw(func(p *ui.Painter, r ui.Rect) {
							lv, live := pl.Levels()
							a.radioBars.step(p.Now(), lv, live)
							drawBars(p, r, &a.radioBars, 4, white, 2.2)
							if live || a.radioBars.group(0, player.Bands) > 0.01 {
								p.AnimationFrameRate(dailyRate)
							}
						})
						return
					}
					ui.Icon(iconPlay).Style(s.Width(13), s.Height(13), s.Margin(0, 0, 0, 2))
				})
			})
		})
		ui.Column().Style(s.Gap(4), s.Align(s.Start), s.MinWidth(0)).Children(func() {
			ui.Text("电台").Style(s.FontSize(19), s.FontWeight(800), s.LetterSpacing(-0.3), s.SingleLine(true), s.NoShrink(true))
			ui.Text(func() string {
				a.viewRevision()
				switch {
				case strings.HasPrefix(a.radioStarting, "fm:"):
					return "正在调频…"
				case strings.HasPrefix(pl.Radio(), "fm:") && pl.Current() != nil:
					tr := pl.Current()
					return tr.Name + " · " + tr.ArtistNames()
				default:
					return "根据你的口味随心听"
				}
			}).Style(s.FontSize(12), s.TextColor(white.Alpha(0.78)), s.Width(s.Fill), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
		})
	})
}

func (a *app) mobileBrowseLink(title, action string, r route) {
	if action == "" {
		action = title
	}
	ui.Row().Style(s.Height(44), s.Margin(24, 0, 6, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(650), s.FontSize(18))
		ui.ButtonBase().Label(action).Style(
			s.Height(36), s.Padding(0, 6, 0, 10), s.Margin(0, -6, 0, 0), s.Radius(10),
			s.Gap(2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Pressed(s.Background(a.pal.press), s.Scale(0.96)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		).OnClick(func() { a.open(r) }).Children(func() {
			if action != title {
				ui.Text(action).Style(s.FontSize(13), s.TextColor(a.pal.muted), s.SingleLine(true))
			}
			ui.Icon(iconForward).Style(s.Width(16), s.Height(16), s.TextColor(a.pal.muted))
		})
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

func (a *app) mobileChartCard(pl *qqmusic.Playlist) {
	update := pl.UpdateFreq
	if update == "" {
		update = "每日更新"
	}
	dark := a.pal.dark
	surface, hover, hairline := radixPaper, radixSage(false, 2), radixSage(false, 4)
	if dark {
		surface, hover, hairline = radixSage(true, 2), radixSage(true, 3), radixPaper.Alpha(0.07)
	}
	ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(
		s.Width(266), s.NoShrink(true), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(10),
		s.Padding(14, 15), s.Radius(18), s.Background(surface),
		s.BorderWidth(1), s.BorderColor(hairline), s.SnapAlign(s.Start),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(8), s.Overflow(s.Clip)).Children(func() {
				a.coverFill(pl.Cover(), 120, 8)
			})
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(pl.Name).Style(s.FontSize(15), s.FontWeight(650), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text(update).Style(s.FontSize(11), s.TextColor(a.pal.muted), s.SingleLine(true))
			})
			ui.Icon(iconForward).Style(s.Width(14), s.Height(14), s.TextColor(a.pal.muted))
		})
		if len(pl.Preview) > 0 {
			ui.Column().Style(s.Gap(6)).Children(func() {
				for i, line := range pl.Preview[:min(3, len(pl.Preview))] {
					ink := a.pal.muted
					if i == 0 {
						ink = radixGreen(dark, 11)
					}
					ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Height(20)).Children(func() {
						ui.Textf("%d", i+1).Style(s.Width(14), s.FontSize(12.5), s.FontWeight(700), s.FontFeatures("tnum"), s.TextAlign(s.Center), s.TextColor(ink))
						musicText(line.First).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…"))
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
