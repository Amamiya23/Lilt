package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
		if a.profile != nil {
			hello += "，" + a.profile.Nickname
		}
		ui.Textf("%d月%d日  %s", now.Month(), now.Day(), weekday(now)).Style(s.TextColor(a.pal.muted), s.FontSize(13))
		ui.Row().Style(s.Align(s.Center), s.Height(46), s.Margin(0, 0, 14, 0)).Children(func() {
			ui.Text(hello).Style(s.FontSize(26), s.FontWeight(750), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
			if a.profile != nil {
				a.shelfAction(iconReload, "换一批").Style(s.Height(44)).Disabled(a.songShelves != nil && a.songShelves.loading).OnClick(a.action(a.loadSongShelves))
			}
		})
		if len(a.daily) > 0 && a.profile != nil {
			a.mobileDailyCard()
		}
		if d := a.songShelves; d != nil && len(d.shelves) > 0 && a.profile != nil {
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
	var viewport ui.Element
	settle := func(delta int) {
		offset.Stop()
		if pager.move(delta) {
			page.Set(pager.page)
			w := viewport.Bounds().W
			offset.Jump(max(-w, min(w, offset.Peek()+float32(delta)*w)))
		}
		if c.Preferences().ReduceMotion {
			offset.Jump(0)
		} else {
			offset.Set(0)
		}
	}
	ui.Row().Style(s.Height(50), s.Margin(8, 0, 3, 0), s.Align(s.Center)).Children(func() {
		ui.Text(shelf.Title).Style(s.FontSize(18), s.FontWeight(700), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
		if pager.pages() > 1 {
			arrow := func(icon *ui.SVG, label string, delta, edge int) {
				iconButton(icon, 18, a.pal.muted, label+shelf.Title).Style(s.Width(40), s.Height(40), s.Disabled(s.Opacity(.35))).Disabled(func() bool { return page.Get() == edge }).OnClick(func() { settle(delta) })
			}
			arrow(iconBack, "上一组歌曲：", -1, 0)
			arrow(iconForward, "下一组歌曲：", 1, pager.pages()-1)
		}
	})
	viewport = ui.Box().Style(s.Overflow(s.Clip), s.Height(float32(min(3, len(shelf.Tracks))*58)))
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
				w := viewport.Bounds().W
				lo, hi := -w, w
				if pager.page == 0 {
					hi = 0
				}
				if pager.page == pager.pages()-1 {
					lo = 0
				}
				offset.Jump(ui.Rubberband(dx, lo, hi, w))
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
		// Keep the neighboring page mounted only while it is sliding into view.
		render := func(index int, shift float32) {
			p := *pager
			p.page = index
			first := p.start()
			x := func() float32 { return offset.Get() + shift }
			ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.X(x),
				ui.LiveOpacity(func() float32 { return 1 - .24*min(1, abs32(x())/max(1, viewport.Bounds().W)) })).Children(func() {
				for i := first; i < min(first+p.size, p.total); i++ {
					tr := &shelf.Tracks[i]
					ui.Row().Key(i).Style(s.Height(58), s.Align(s.Center)).Children(func() {
						ui.ButtonBase().Label(tr.Name).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(12)).Disabled(!tr.Playable()).OnClick(func() { a.playShelfSong(shelf, i) }).Children(func() {
							a.cover(tr.Album.PicURL, 120, 44, 7)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Shrink(1), s.Gap(3)).Children(func() {
								mediumMusicText(tr.Name).Style(s.FontSize(15), s.SingleLine(true))
								musicText(tr.ArtistNames()).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(a.pal.muted))
							})
						})
						iconButton(iconMore, 18, a.pal.muted, "歌曲操作").Style(s.Width(44), s.Height(44)).OnClick(func() { a.mobileSongMenu(tr) })
					})
				}
			})
		}
		ui.DynamicOn(page.Get, func(index int) { render(index, 0) })
		ui.DynamicOn(func() int {
			index, x := page.Get(), offset.Get()
			if x < 0 && index+1 < pager.pages() {
				return index + 1
			}
			if x > 0 && index > 0 {
				return index - 1
			}
			return -1
		}, func(index int) {
			if index >= 0 {
				render(index, float32(index-page.Peek())*viewport.Bounds().W)
			}
		})
	})
}

func (a *app) mobileHomePlaylists() {
	if len(a.charts) > 0 {
		a.mobileBrowseLink("排行榜", "全部榜单", route{page: pageCharts})
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(14)).Children(func() {
			for _, pl := range previewCharts(a.charts) {
				a.mobileChartPreview(pl)
			}
		})
	}
	if n := len(a.recPlaylists); n > 0 {
		a.section("今日为你推荐").Style(s.FontSize(18))
		a.mobilePlaylistGrid(a.recPlaylists[:min(6, n)], 3)
	}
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

func (a *app) mobileDailyCard() {
	songs := a.daily
	ours, playing := a.dailyPlaying()
	ui.ButtonBase().Label("每日推荐").Style(s.Height(159), s.Padding(0, 14, 0, 17), s.Align(s.Center), s.Radius(19), s.TextColor(radixPaper),
		ui.GradientFill(ui.LinearGradient{Angle: 100, From: radixGreen(false, 12), To: radixGreen(false, 11)})).OnClick(func() { a.open(route{page: pageDaily}) }).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4), s.Align(s.Start)).Children(func() {
			ui.Text(a.dailyNote()).Style(s.FontSize(12), s.SingleLine(true))
			ui.Text("每日推荐").Style(s.FontSize(24), s.FontWeight(750))
			ui.Spans(dailyArtistSpans(songs)).Style(s.FontSize(12), s.Width(s.Fill), s.SingleLine(true), s.Margin(0, 0, 6, 0))
			a.dailyPlayButton(songs, ours, playing)
		})
		ui.Box().Style(s.Width(134), s.Height(104)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Width(104), s.Height(104), s.Radius(52), s.Background(radixInk))
			a.cover(songs[0].Album.PicURL, 300, 104, 10)
		})
	})
}

func (a *app) mobileBrowseLink(title, action string, r route) {
	if action == "" {
		action = title
	}
	ui.ButtonBase().Label(action).Style(s.Height(50), s.Margin(8, 0, 3, 0), s.Gap(4), s.Align(s.Center)).OnClick(func() { a.open(r) }).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(700), s.FontSize(18))
		if action != title {
			ui.Text(action).Style(s.FontSize(13), s.TextColor(a.pal.muted))
		}
		ui.Icon(iconForward).Style(s.Width(16), s.Height(16), s.TextColor(a.pal.muted))
	})
}

// QQ Music can change the order and names of the available charts.
func previewCharts(charts []qqmusic.Playlist) []*qqmusic.Playlist {
	var pair []*qqmusic.Playlist
	for _, name := range []string{"飙升榜", "热歌榜", ""} {
		for i := range charts {
			pl := &charts[i]
			if !strings.Contains(pl.Name, name) || len(pair) > 0 && pair[0].ID == pl.ID {
				continue
			}
			pair = append(pair, pl)
			if len(pair) == 2 {
				return pair
			}
			if name != "" {
				break
			}
		}
	}
	return pair
}

func (a *app) mobileChartPreview(pl *qqmusic.Playlist) {
	ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Padding(11), s.Gap(6), s.Radius(13), s.Background(radixSage(a.pal.dark, 3))).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(9), s.Margin(0, 0, 4, 0)).Children(func() {
			a.cover(pl.Cover(), 120, 40, 7)
			ui.Text(pl.Name).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(15), s.FontWeight(700))
		})
		for i, line := range pl.Preview[:min(3, len(pl.Preview))] {
			ink := a.pal.muted
			if i == 0 {
				ink = radixGreen(a.pal.dark, 11)
			}
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Textf("%d", i+1).Style(s.Width(16), s.TextAlign(s.Center), s.FontSize(13), s.FontWeight(600), s.TextColor(ink))
				musicText(line.First).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.SingleLine(true))
			})
		}
	})
}

func (a *app) mobilePlaylistGrid(lists []qqmusic.Playlist, cols int) {
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(14), s.GapY(16)).Children(func() {
		for i := range lists {
			pl := &lists[i]
			ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(6)).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
				ui.Box().Style(s.AspectRatio(1)).Children(func() { a.coverFill(pl.Cover(), 400, 10) })
				ui.Text(pl.Name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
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
