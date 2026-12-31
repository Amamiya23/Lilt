package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const pagePad = 40

// columns returns how many cards of at least min DIPs fit across the page.
func (a *app) columns(min float32) int {
	c := ui.Current()
	w := c.Size().Peek().Width
	inner := w - sidebarWidth - 2*pagePad
	return max(2, int((inner+20)/(min+20)))
}

func (a *app) heading(title, sub string) {
	ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
		if sub != "" {
			ui.Text(sub).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(a.pal.muted), style.LetterSpacing(0.4))
		}
		headingTitle(title)
	})
}

func headingTitle(title string) {
	ui.Text(title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
}

func (a *app) section(title string) ui.Element {
	return ui.Text(title).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.Margin(34, 0, 14, 0))
}

func (a *app) homeDailyPending() bool {
	if a.homeProfile() == nil {
		return a.accountRestore.boot
	}
	return len(a.daily) == 0 && (a.homeCache.fetchingDaily || !a.homeCache.hydrated && a.homeLoading ||
		a.profile == nil && a.accountRestore.loading)
}

func (a *app) homePage() {
	a.watchDailyRollover()
	c := ui.Current()
	hasShelves := a.songShelves != nil && len(a.songShelves.shelves) > 0
	// Public sections can be ready while the daily card is still loading.
	loading := len(a.featured) == 0 && len(a.charts) == 0 && !hasShelves && len(a.daily) == 0 && len(a.recPlaylists) == 0
	if loading && !a.homeLoading {
		a.centered(a.homeErr, a.loadHome)
		return
	}
	now := c.Now()
	top, bottom := a.insets()
	state := a.pageState().scroll
	a.setPageScroll(state)
	scroll := ui.ScrollView().Key("home").TrackScroll(state).Style(style.Grow(1), style.Padding(top+pageGap, pagePad, bottom+48, pagePad)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	allowHover := scrollHoverAllowed(scroll, state.Y)
	scroll.Children(func() {
		hello := greeting(now)
		if profile := a.homeProfile(); profile != nil {
			hello += "，" + profile.Nickname
		}
		ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Margin(0, 0, 20, 0)).Children(func() {
			ui.Text(hello).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6),
				style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
			if a.homeProfile() != nil {
				busy := a.songShelves != nil && a.songShelves.loading
				label := "换一批"
				if busy {
					label = "更新中…"
				}
				a.shelfAction(iconReload, label).Label("更换歌曲推荐").Disabled(busy || !a.canRefreshSongShelves()).OnClick(a.action(a.loadSongShelves))
			}
		})
		if a.homeDailyPending() {
			a.pageShimmer().bone(dailyRadius).Style(style.Height(dailyHeight))
		} else {
			a.dailyCard(a.dailyCardDate(now), allowHover)
		}
		if loading {
			a.homeSkeleton(a.pageShimmer())
			return
		}
		a.songShelfSection(0, 1, allowHover)

		if len(a.recPlaylists) > 0 {
			a.section("今日为你推荐")
			ui.Box().Style(style.Columns(style.Repeat(a.columns(168), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range a.recPlaylists[:min(len(a.recPlaylists), a.columns(168)*2)] {
					a.playlistCard(&a.recPlaylists[i], allowHover)
				}
			})
		}

		a.songShelfSection(1, 3, allowHover)

		ui.Row().Style(style.Margin(34, 0, 14, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text("精选歌单").Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.Grow(1))
			a.squareEntry()
		})
		ui.Box().Style(style.Columns(style.Repeat(a.columns(168), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
			for i := range a.featured {
				a.playlistCard(&a.featured[i], allowHover)
			}
		})
	})
}

func weekday(t time.Time) string {
	return [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}[t.Weekday()]
}

func (a *app) chartsPage() {
	loading := len(a.charts) == 0
	if loading && !a.homeLoading {
		a.centered(a.homeErr, a.loadHome)
		return
	}
	top, bottom := a.insets()
	state := a.pageState().scroll
	a.setPageScroll(state)
	scroll := ui.ScrollView().Key("charts").TrackScroll(state).Style(style.Grow(1), style.Padding(top+pageGap, pagePad, bottom+48, pagePad)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	allowHover := scrollHoverAllowed(scroll, state.Y)
	scroll.Children(func() {
		a.heading("排行榜", "每日更新")
		if loading {
			s := a.pageShimmer()
			a.chartCardsSkeleton(s)
			a.section("全部榜单")
			a.playlistCardsSkeleton(s, a.columns(150)*2, 150, true)
			return
		}
		official := a.charts[:min(4, len(a.charts))]
		cols := min(4, max(2, a.columns(260)))
		ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(20)).Children(func() {
			for i := range official {
				a.chartCard(&official[i])
			}
		})
		if len(a.charts) > 4 {
			a.section("全部榜单")
			rest := a.charts[4:]
			ui.Box().Style(style.Columns(style.Repeat(a.columns(150), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range rest {
					a.playlistCard(&rest[i], allowHover)
				}
			})
		}
	})
}

// playlistCard is a square cover with the playlist's name below: it lifts
// under the pointer, where a play button shows on it.
func (a *app) playlistCard(pl *qqmusic.Playlist, allowHover ...func() bool) {
	p := a.pal
	hover := ui.NewSignal(false)
	var allow func() bool
	if len(allowHover) > 0 {
		allow = allowHover[0]
	}
	hovered := func() bool {
		if !hover.Get() {
			return false
		}
		return allow == nil || allow()
	}
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch), style.Justify(style.Start)).
		FocusRing(false).Label(pl.Name).OnHover(hover.Set)
	card.Children(func() {
		art := a.liftingCover(hovered)
		art.Children(func() {
			a.coverFill(pl.Cover(), 400, 10)
			coverPlayCount(pl.PlayCount, 10)
			a.coverPlayButton(hovered, func() { a.loadPlaylist(pl.ID, true) })
		})
		ui.Text(pl.Name).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35))
		if pl.UpdateFreq != "" {
			ui.Text(pl.UpdateFreq).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0))
		}
	})
	card.OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) })
}

// coverPlayCount overlays a playlist's play count in the top-right corner of
// its cover over a feathered corner vignette, avoiding a boxy pill sticker.
func coverPlayCount(count float64, radius float32) {
	if count <= 0 {
		return
	}
	ui.Box().Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Radius(radius),
		ui.GradientFill(ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: radixInk.Alpha(0.36), At: 0},
				{Color: radixInk.Alpha(0.18), At: 0.12},
				{Color: radixInk.Alpha(0.04), At: 0.24},
				{Color: radixInk.Alpha(0), At: 0.34},
			},
		}),
	)
	ui.Row().Style(
		style.Position(style.Absolute), style.Top(7), style.Right(9),
		style.Gap(3), style.Align(style.Center),
		style.TextColor(radixPaper.Alpha(0.95)),
	).Children(func() {
		ui.Icon(iconPlay).Style(style.Width(8.5), style.Height(8.5), style.TextColor(radixPaper.Alpha(0.88)))
		ui.Text(plays(count)).Style(style.FontSize(10.5), style.FontWeight(600), style.FontFeatures("tnum"), style.LetterSpacing(0.1), style.LineHeight(1))
	})
}

// coverFill fills its parent with a cover, its corners rounded by radius.
// The cover rounds itself rather than its parent clipping it: a clip moved
// by a transform, as a card lifting under the pointer, is drawn on the CPU.
func (a *app) coverFill(url string, px int, radius float32) {
	bmp := a.coverBitmap(url, px)
	in := ui.AnimateTo(func() float32 { return b2f(bmp.Get() != nil) }, artFade)
	ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Radius(radius), style.Background(func() style.Color { return a.pal.hover.Alpha(1 - in.Get()) })).Children(func() {
		ui.Image(func() ui.ImageSource { return bmp.Get() }).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(radius), ui.LiveOpacity(in))
		coverRim(a.pal.dark, radius, in)
	})
}

// coverPlayButton plays a collection directly from its cover.
func (a *app) coverPlayButton(shown func() bool, play func()) {
	ui.Show(shown, func() {
		button := ui.ButtonBase().Key("play").Style(style.Position(style.Absolute), style.Bottom(10), style.Right(10),
			style.Width(38), style.Height(38), style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
			style.Background(a.pal.accent), style.TextColor(radixPaper),
			style.Shadow(style.BoxShadow{Y: 4, Blur: 12, Color: radixInk.Alpha(0.3)}),
			style.Hover(style.Scale(1.08)), style.Enter(style.Y(6), style.Scale(0.8)), style.Exit(style.Y(6), style.Scale(0.8)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true})).Label("播放").FocusRing(false)
		button.Children(func() { ui.Icon(iconPlay).Style(style.Width(15), style.Height(15), style.Margin(0, 0, 0, 2)) })
		button.OnClick(a.action(play))
	})
}

// chartCard shows a chart with its top three songs beside its cover.
func (a *app) chartCard(pl *qqmusic.Playlist) {
	p := a.pal
	card := ui.ButtonBase().Style(style.Gap(14), style.Padding(12), style.Radius(14), style.Align(style.Center)).FocusRing(false).Label(pl.Name)
	card.Style(style.Background(p.hover), style.Hover(style.Background(p.press)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true}))
	card.Children(func() {
		ui.Box().Style(style.Width(84), style.Height(84)).Style(style.Radius(9), style.Shadow(style.BoxShadow{X: 0, Y: 3, Blur: 10, Spread: -2, Color: p.cardShade})).Children(func() {
			a.coverFill(pl.Cover(), 200, 9)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(5)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Baseline)).Children(func() {
				ui.Text(pl.Name).Style(style.FontSize(14), style.FontWeight(700), style.SingleLine(true))
				ui.Text(pl.UpdateFreq).Style(style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true))
			})
			for i, line := range pl.Preview {
				ui.Row().Style(style.Gap(7)).Children(func() {
					ui.Textf("%d", i+1).Style(style.FontSize(12), style.FontWeight(700), style.Width(10), style.FontFeatures("tnum"), style.TextColor(p.muted))
					ui.RichText(func() {
						ui.Text(line.First).Style(style.FontWeight(500))
						ui.Text("  " + line.Second).Style(style.TextColor(p.muted))
					}).Style(style.FontSize(12), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
			}
		})
	})
	card.OnClick(func() {
		a.open(route{page: pagePlaylist, id: pl.ID})
	})
}

func (a *app) playlistPage() {
	id := a.route.id
	if a.isLikedPlaylist(id) {
		a.likedPlaylistPage(id)
		return
	}
	pl := a.playlists[id]
	if pl == nil {
		if !a.loadingPl[id] {
			a.centered(a.plErr[id], func() { a.loadPlaylist(id, false) })
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.playlistHeaderSkeleton(s) })
		return
	}
	a.trackRows(pl.Tracks, true, func() { a.playlistHeader(pl) })
}

func (a *app) playlistHeader(pl *qqmusic.Playlist) {
	if a.mobile {
		a.mobilePlaylistHeader(pl)
		return
	}
	p := a.pal
	kind := "歌单"
	if pl.UpdateFreq != "" {
		kind = "榜单 · " + pl.UpdateFreq
	}
	var meta []string
	if pl.Creator.Nickname != "" {
		meta = append(meta, pl.Creator.Nickname)
	}
	meta = append(meta, fmt.Sprintf("%d 首", len(pl.Tracks)))
	if pl.PlayCount > 0 {
		meta = append(meta, plays(pl.PlayCount)+" 次播放")
	}
	a.collectionHeader(pl, kind, strings.Join(meta, " · "), func() {
		pillButton(iconPlay, "播放", p.accent, p.onAccent).OnClick(func() {
			if a.pl.Shuffle() {
				a.pl.ToggleShuffle()
			}
			a.pl.PlayQueue(pl.Tracks, 0)
		})
		pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).OnClick(func() {
			if !a.pl.Shuffle() {
				a.pl.ToggleShuffle()
			}
			a.pl.PlayQueue(pl.Tracks, 0)
		})
		if mine := a.editable(pl.ID); mine != nil {
			a.batchSelectButton(pl.Tracks)
			more := iconButton(iconMore, 18, p.muted, "更多")
			more.Menu(func(m *ui.Menu) {
				m.Item("编辑歌单…").OnClick(a.action(func() {
					a.startEditPlaylist(mine)
				}))
				m.Item("重命名…").OnClick(a.action(func() {
					a.startRename(mine)
				}))
				m.Separator()
				m.Item("删除歌单…").OnClick(a.action(func() {
					a.confirmDelete(mine)
				}))
			})
		} else if !a.isLikedPlaylist(pl.ID) {
			a.batchSelectButton(pl.Tracks)
			a.playlistFavoriteButton(pl)
		}
	})
}

func (a *app) playlistFavoriteButton(pl *qqmusic.Playlist) {
	p := a.pal
	icon, label, color := iconHeart, "收藏歌单", p.muted
	if a.playlistFavorited(pl.ID) {
		icon, label, color = iconHeartFill, "取消收藏歌单", radixRed(p.dark, 9)
	}
	iconButton(icon, 20, color, label).Disabled(a.playlistFavoritePending(pl.ID)).
		OnClick(a.action(func() { a.togglePlaylistFavorite(pl) }))
}

// collectionHeader keeps collection artwork, metadata and actions aligned across content types.
func (a *app) collectionHeader(pl *qqmusic.Playlist, kind, meta string, actions func()) {
	p := a.pal
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
		ui.Box().Style(style.Width(212), style.Height(212)).Style(style.Radius(14), style.Shadow(heroCoverShadow(p))).Children(func() {
			a.coverFill(pl.Cover(), 600, 14)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			ui.Text(kind).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			ui.Text(pl.Name).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			ui.Text(meta).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
			a.collectionDescription(pl.Description)
			ui.Row().Style(style.Height(36), style.Gap(10), style.Margin(10, 0, 0, 0)).Children(actions)
		})
	})
}

// trackRows lists tracks under a header, which scrolls with them; a click
// plays the list from the track clicked.
func (a *app) trackRows(tracks []qqmusic.Track, covers bool, header func(), footer ...func()) {
	a.trackRowsWithState(&a.pageState().tracks, tracks, covers, header, footer...)
}

func (a *app) trackRowsWithState(state *listScrollState, tracks []qqmusic.Track, covers bool, header func(), footer ...func()) {
	a.trackRowsWithKey(a.route, state, tracks, covers, header, footer...)
}

func (a *app) trackRowsWithKey(key any, state *listScrollState, tracks []qqmusic.Track, covers bool, header func(), footer ...func()) {
	c := ui.Current()
	p := a.pal
	a.syncSelectionTracks(tracks)
	// Only rescan the list when the track changes, never on a seek.
	track := ui.NewMemo(func() *qqmusic.Track {
		a.viewRevision()
		return a.pl.Current()
	})
	current := ui.NewMemo(func() int {
		if cur := track.Get(); cur != nil {
			for i := range tracks {
				if tracks[i].ID == cur.ID {
					return i
				}
			}
		}
		return -1
	})
	var pid int64
	if a.route.page == pagePlaylist {
		pid = a.route.id
	}
	wide := c.Size().Peek().Width-sidebarWidth > 820 && a.route.page != pageAlbum
	top, bottom := a.insets()
	locateRow := -1
	if pid != 0 {
		locateRow = a.takeTrackLocate(c, pid, tracks)
		if locateRow >= 0 {
			// A fresh state keeps TrackScroll from restoring the old row over the jump.
			state.scroll = ui.NewScrollState()
		}
	}
	scroll := state.scrollState()
	a.setPageScroll(scroll)
	rowHeight := float32(trackRowHeight)
	if a.mobile {
		rowHeight = a.mobileTrackHeight()
	}
	items := make([]int, 2+len(tracks)+len(footer))
	for i := range items {
		items[i] = i
	}
	var glide *hoverGlideTarget
	var allowHover func() bool
	headerHeight := ui.NewSignal(state.headerHeight)
	currentRow := ui.NewSignal(ui.Element{})
	list := ui.List(items, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		switch {
		case i == 0:
			heading := ui.Column().Style(style.Padding(pageGap, 0, 0, 0)).Children(header)
			ui.Watch(heading.Size().Get, func(size, _ ui.Size) {
				if size.Height > 0 {
					state.headerHeight = size.Height
					headerHeight.Set(size.Height)
				}
			})
		case i == len(items)-1:
			ui.Box().Style(style.Height(32))
		case i > len(tracks):
			footer[i-len(tracks)-1]()
		default:
			ui.DynamicOn(func() bool { return current.Get() == i-1 }, func(active bool) {
				row := a.trackRow(tracks, i-1, pid, active, covers, wide, glide, allowHover)
				if active {
					ui.Watch(row.Size().Get, func(size, _ ui.Size) {
						if size.Height > 0 {
							currentRow.Set(row)
						}
					})
					ui.OnCleanup(func() {
						if currentRow.Peek() == row {
							currentRow.Set(ui.Element{})
						}
					})
				}
			})
		}
	}).EstimatedRowHeight(rowHeight).Style(style.Grow(1), style.Padding(top, a.listInset(), bottom, a.listInset()))
	view := list.Element.Key(key).TrackScroll(scroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	state.mount++
	mount := state.mount
	state.visible = list.Visible
	state.bounds = view.Bounds
	state.scrollTo = list.ScrollTo
	ui.OnCleanup(func() {
		if state.mount == mount {
			state.visible, state.bounds, state.scrollTo = nil, nil, nil
		}
	})
	allowHover = scrollHoverAllowed(view, scroll.Y)
	glide = hoverGlide(view, quietHoverTint(p), 10, listHoverGlideDuration, top, bottom)
	if locateRow >= 0 {
		list.ScrollTo(locateRow+1, style.Center, ui.Smooth)
	}
	ui.DynamicOn(current.Get, func(current int) {
		if current < 0 {
			return
		}
		if a.mobile {
			a.mobileLocateTrackButton(state, current, headerHeight, currentRow, list.ScrollTo)
		} else {
			a.locateTrackButton(state, current, headerHeight, currentRow, list.ScrollTo)
		}
	})
}

// nowPlayingBars dance in the row of the track playing.
func (a *app) nowPlayingBars(color style.Color) {
	meter := ui.Box().Style(style.Width(16), style.Height(14))
	ui.Watch(func() bool {
		a.viewRevision()
		return a.pl.Playing() && a.pl.Ready()
	}, func(_, _ bool) { meter.Repaint() })
	meter.Draw(func(p *ui.Painter, r ui.Rect) {
		lv, live := a.pl.Levels()
		a.rowBars.step(p.Now(), lv, live)
		drawBars(p, r, &a.rowBars, 4, color, 2.5)
		if live || a.rowBars.group(0, player.Bands) > 0.01 {
			p.AnimationFrameRate(60)
		}
	})
}

func (a *app) trackRow(tracks []qqmusic.Track, i int, pid int64, playing, covers, wide bool, glide *hoverGlideTarget, allowHover func() bool) ui.Element {
	return a.trackRowWithSource(tracks, i, pid, playing, covers, wide, glide, allowHover, a.route.page == pageSearch && a.route.kind == searchMine)
}

func (a *app) trackRowWithSource(tracks []qqmusic.Track, i int, pid int64, playing, covers, wide bool, glide *hoverGlideTarget, allowHover func() bool, local bool) ui.Element {
	if a.mobile {
		return a.mobileTrack(tracks, i, playing)
	}
	search := a.route.page == pageSearch
	selectable := a.isCurrentListSelectable()
	tr := &tracks[i]
	p := a.pal
	selected := func() bool {
		return selectable && a.isTrackSelected(tr)
	}
	row := ui.ButtonBase().Style(style.Height(trackRowHeight), style.Padding(0, 12, 0, 12), style.Gap(14), style.Radius(10), style.Align(style.Center)).
		FocusRing(false).Label(tr.Name).ContextMenu(func(m *ui.Menu) {
		if selectable && a.selectionActivePeek() && a.isTrackSelectedPeek(tr) {
			a.batchSongItems(tracks, pid)(m)
			return
		}
		a.songItems(tr, pid)(m)
	})
	flash := a.locateFlash
	hasFlash := pid != 0 && flash.playlistID == pid && flash.trackID == tr.ID && flash.duration > 0
	if selectable || hasFlash {
		if selectable {
			ui.Watch(selected, func(_, _ bool) { row.Repaint() })
		}
		row.Draw(func(painter *ui.Painter, r ui.Rect) {
			if selectable && a.isTrackSelectedPeek(tr) {
				painter.Fill(r, p.accent.Alpha(0.10), 10)
			}
			if !hasFlash {
				return
			}
			elapsed := painter.Now().Sub(flash.start)
			if elapsed < 0 {
				elapsed = 0
			}
			if elapsed >= flash.duration {
				return
			}
			fade := 1 - float32(elapsed)/float32(flash.duration)
			if painter.ReduceMotion() {
				fade = 1
				painter.RepaintAfter(flash.duration - elapsed)
			} else {
				painter.AnimationFrame()
			}
			painter.Fill(r, p.accent.Alpha(0.16*fade), 10)
		})
	}
	hovered := glide.background(row, p, func() bool { return playing }, allowHover)
	revealed := rowHoverReveal(row, hovered)
	if !a.canPlay(tr) {
		if selectable {
			row.Style(ui.LiveOpacity(func() float32 {
				if a.selectionActive() {
					if a.isTrackSelected(tr) {
						return 0.88
					}
					return 0.62
				}
				return 0.42
			}))
		} else {
			row.Style(ui.LiveOpacity(0.42))
		}
	}
	handleSelectionClick := func() bool {
		if !selectable {
			return false
		}
		mods := ui.Current().Modifiers()
		if mods&ui.Shift != 0 {
			a.selectRangeTo(tracks, i)
			return true
		}
		if mods&ui.Cmd != 0 {
			a.toggleSelectIndex(tracks, i)
			return true
		}
		if a.selectionActivePeek() {
			a.toggleSelectIndex(tracks, i)
			return true
		}
		return false
	}
	playTrack := func() {
		if a.canPlay(tr) {
			if playing {
				a.pl.TogglePlay()
			} else if search {
				a.pl.PlayNow(*tr)
			} else {
				a.pl.PlayQueue(tracks, i)
			}
		}
	}
	quickPlay := func() {
		if handleSelectionClick() {
			return
		}
		playTrack()
	}
	row.Children(func() {
		if search {
			if selectable {
				ui.Show(a.selectionActive, func() {
					a.selectionCheckbox(selected)
				})
			}
			ui.Box().Style(style.Width(38), style.Height(38)).Children(func() {
				a.cover(tr.Album.PicURL, 96, 38, 6)
				ui.Show(func() bool { return !(selectable && a.selectionActive()) && (playing || revealed() && a.canPlay(tr)) }, func() {
					ui.Box().Style(style.Position(style.Absolute), style.Width(38), style.Height(38), style.Radius(6), style.Background(radixInk.Alpha(.5)), style.Align(style.Center), style.Justify(style.Center)).
						OnClick(quickPlay).Children(func() {
						ui.DynamicOn(func() *ui.SVG {
							a.viewRevision()
							if !playing || !a.pl.Playing() {
								return iconPlay
							}
							if revealed() {
								return iconPause
							}
							return nil
						}, func(icon *ui.SVG) {
							if icon == nil {
								a.nowPlayingBars(radixPaper)
								return
							}
							ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(radixPaper))
						})
					})
				})
			})
		} else {
			ui.Box().Style(style.Width(26), style.Height(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				drawIndex := func() {
					slot := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center))
					if a.canPlay(tr) || selectable {
						slot.OnClick(quickPlay)
					}
					slot.Children(func() {
						if playing {
							a.nowPlayingBars(p.accent)
							return
						}
						playAlpha := ui.AnimateTo(func() float32 {
							return b2f(revealed() && a.canPlay(tr))
						}, ui.Animation{Duration: rowHoverFadeDuration})
						ui.Textf("%d", i+1).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.faint),
							ui.LiveOpacity(func() float32 { return 1 - playAlpha.Get() })).Hidden(func() bool { return playAlpha.Get() >= 0.99 })
						ui.Box().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center),
							ui.LiveOpacity(playAlpha)).PassThrough(true).Children(func() {
							ui.Icon(iconPlay).Style(style.Width(13), style.Height(13), style.TextColor(p.text))
						})
					})
				}
				if selectable {
					ui.DynamicOn(a.selectionActive, func(active bool) {
						if active {
							a.selectionCheckbox(selected)
							return
						}
						drawIndex()
					})
				} else {
					drawIndex()
				}
			})
			if covers {
				a.cover(tr.Album.PicURL, 96, 38, 6)
			}
		}
		ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			name := p.text
			if playing {
				name = radixGreen(p.dark, 11)
			}
			spans := musicSpans(tr.Name, true)
			if len(tr.Alias) > 0 {
				alias := musicSpans("（"+tr.Alias[0]+"）", false)
				for i := range alias {
					alias[i].Style = style.Of(alias[i].Style, style.FontWeight(400), style.TextColor(p.faint))
				}
				spans = append(spans, alias...)
			}
			ui.Spans(spans).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(name), style.SingleLine(true))
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				if !search && tr.Reason != "" {
					ui.Text(tr.Reason).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.accent),
						style.Padding(1, 6), style.Radius(999), style.Background(p.accent.Alpha(0.1)), style.SingleLine(true))
				}
			})
		})
		if wide || search && !local {
			ui.RichText(func() {
				if tr.Album.ID == 0 {
					musicText(tr.Album.Name)
				} else {
					a.link(tr.Album.Name, p.muted, p.text, route{page: pageAlbum, id: tr.Album.ID})
				}
			}).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
		}
		if local {
			ui.Row().Style(style.Width(156), style.Shrink(1), style.MinWidth(0), style.Justify(style.End)).Children(func() { a.sourceLabel(tr) })
		}
		if selectable {
			ui.DynamicOn(a.selectionActive, func(active bool) {
				if !active {
					a.rowLikeButton(tr, 15, p.muted, revealed)
					return
				}
				ui.Box().Style(style.Width(32), style.Height(32), style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).Children(func() {
					if a.isLiked(tr) {
						ui.Icon(iconHeartFill).Style(style.Width(15), style.Height(15), style.TextColor(radixRed(p.dark, 9)))
					}
				})
			})
		} else {
			a.rowLikeButton(tr, 15, p.muted, revealed)
		}
		ui.Text(clock(tr.Length())).Style(style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(44), style.TextAlign(style.End))
	})
	a.bindTrackPlay(row, handleSelectionClick, playTrack)
	return row
}

// bindTrackPlay wires a desktop track row to play on single or double click
// according to a.settings.DoubleClickPlay. Keyboard activation (Enter/Space)
// and touch taps always activate immediately, and onBeforeClick (if non-nil)
// runs first so multi-select clicks are never gated by double-click mode.
func (a *app) bindTrackPlay(row ui.Element, onBeforeClick func() bool, onPlay func()) {
	var (
		pointerClick  bool
		pointerClicks int
		pointerKind   ui.PointerType
	)
	row.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress, ui.PointerRelease:
			if ev.Button == 0 {
				pointerClick = true
				pointerClicks = ev.Clicks
				pointerKind = ev.Pointer
			}
		case ui.PointerCancel:
			pointerClick = false
			pointerClicks = 0
		}
	})
	row.OnKey(func(ui.KeyEvent) bool {
		pointerClick = false
		return false
	})
	row.OnClick(func() {
		fromPointer := pointerClick
		clicks := pointerClicks
		kind := pointerKind
		pointerClick = false
		pointerClicks = 0
		if onBeforeClick != nil && onBeforeClick() {
			return
		}
		if a.settings.DoubleClickPlay && fromPointer && kind != ui.PointerTouch && (clicks < 2 || clicks%2 != 0) {
			return
		}
		onPlay()
	})
}

func (a *app) liftingCover(hovered func() bool) ui.Element {
	shade := a.pal.cardShade
	return ui.Box().Style(style.AspectRatio(1), style.Radius(10), style.Shadow(style.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: shade}),
		style.Dynamic(func() style.Attr {
			if hovered() {
				return style.Of(style.Y(-3), style.Shadow(style.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: shade}))
			}
			return style.Attr{}
		}), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Shadow: true}))
}
