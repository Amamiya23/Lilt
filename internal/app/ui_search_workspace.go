package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// A MID alone identifies a suggestion but cannot be queued by the player.
func (d *searchData) hasPinnedTrack() bool {
	return d.pinned != nil && d.pinned.ID > 0
}

// resolvePinnedTrack loads full metadata for a sparse Smartbox candidate, which
// formal search results may never repeat (for example a removed or alias release).
func (a *app) resolvePinnedTrack(d *searchData, selected *qqmusic.Track) {
	if d == nil || selected == nil || selected.ID <= 0 || selected.MediaMID != "" {
		return
	}
	// Capture the lookup before starting the goroutine so tests and cleanup
	// swaps cannot race with the request.
	detail := searchTrackDetail
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		track, err := detail(ctx, selected.ID)
		if err == nil && track.ID <= 0 {
			track.ID = selected.ID
		}
		a.post(func() {
			if err != nil || d.pinned != selected {
				return
			}
			d.pinned = &track
		})
	}()
}

// Prefer the richer record when the chosen Smartbox song arrives, in either order.
func (d *searchData) displaySongs() []qqmusic.Track {
	if d.pinned == nil {
		return d.res.Songs
	}
	t := *d.pinned
	for i, song := range d.res.Songs {
		if (t.ID > 0 && song.ID == t.ID) || (t.MID != "" && song.MID == t.MID) {
			songs := slices.Clone(d.res.Songs)
			copy(songs[1:i+1], songs[:i])
			songs[0] = richerTrack(song, t)
			return songs
		}
	}
	if !d.hasPinnedTrack() {
		return d.res.Songs
	}
	return append([]qqmusic.Track{t}, d.res.Songs...)
}

// richerTrack keeps a formal search record unless it arrived without the
// playback metadata that a resolved pinned record already carries.
func richerTrack(formal, pinned qqmusic.Track) qqmusic.Track {
	if formal.MediaMID == "" && pinned.MediaMID != "" {
		return pinned
	}
	if formal.Duration == 0 && pinned.Duration > 0 {
		return pinned
	}
	return formal
}

func (a *app) searchTab(kind qqmusic.SearchType) {
	r := a.route
	if r.kind != kind {
		r.kind = kind
		a.show(r)
	}
}

var searchHeaderMotion = ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}

type searchTabsKey struct {
	shown bool
	kind  qqmusic.SearchType
}

func (a *app) searchDesktopHeader() {
	c := ui.Current()
	p := a.pal
	fade := ui.AnimateTo(func() float32 {
		a.viewRevision()
		if a.route.query == "" {
			return 1
		}
		return 0
	}, searchHeaderMotion)
	ui.Column().Key("search-header").Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Height(func() s.Length {
			top, _ := pageInsets(c)
			return s.Px(top + pageGap)
		}))
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(0, pagePad, 0, pagePad)).Children(func() {
			ui.Box().Key("search-title").Style(
				s.AlignSelf(s.Start),
				s.Collapse(func() bool {
					a.viewRevision()
					return a.route.query != ""
				}),
				ui.Animate(&ui.Transition{Animation: searchHeaderMotion}),
				ui.LiveOpacity(fade),
			).Children(func() {
				ui.Text("搜索").Style(s.FontSize(30), s.FontWeight(700), s.LetterSpacing(-0.6), s.Padding(0, 0, 16, 0))
			})
			ui.Row().Key("search-field-row").Style(s.Width(s.Fill), s.MaxWidth(540), s.MinWidth(0), s.AlignSelf(s.Start), s.Align(s.Center)).Children(func() {
				// Sibling focus target outside search-field so submitting/Escaping clears its FocusWithin ring.
				ui.Box().Focusable().FocusRing(false).Ref(&a.searchFocus).Style(s.Width(0), s.Height(0))
				a.searchField()
			})
			ui.DynamicOn(func() searchTabsKey {
				a.viewRevision()
				r := a.route
				return searchTabsKey{shown: r.query != "", kind: r.kind}
			}, func(key searchTabsKey) {
				if !key.shown {
					return
				}
				ui.Row().Key("search-tabs").Style(s.Padding(16, 0, 12, 0), s.Align(s.Center), s.Gap(6)).Children(func() {
					for _, tab := range searchKinds {
						if tab.kind == searchMine {
							ui.Box().Style(s.Width(1), s.Height(16), s.Background(p.hairline), s.Margin(0, 6))
						}
						selected := key.kind == tab.kind
						b := ui.ButtonBase().Label(tab.label).AccessSelected(selected).FocusRing(false).Style(s.Padding(7, 13), s.Radius(16), s.Hover(s.Background(p.hover)), s.TextColor(p.muted),
							ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true}))
						if selected {
							b.Style(s.Background(p.accent.Alpha(.12)), s.TextColor(radixGreen(p.dark, 11)))
						}
						b.Children(func() { ui.Text(tab.label).Style(s.FontSize(14), s.FontWeight(600)) })
						b.OnClick(a.action(func() { a.searchTab(tab.kind) }))
					}
					if key.kind == qqmusic.SearchSongs || key.kind == searchMine {
						ui.Spacer()
						ui.DynamicOn(func() int {
							a.viewRevision()
							d := a.searches[a.route]
							if d == nil {
								return 0
							}
							return len(d.displaySongs())
						}, func(count int) {
							a.batchSelectButton(a.currentSelectableTracks()).Disabled(count == 0)
						})
					}
				})
			})
		})
		ui.Box().Style(s.Height(1), s.Background(p.hairline), ui.LiveOpacity(edgeShown(a.topEdge)))
	})
}

func (a *app) searchHistory() {
	if a.mobile {
		a.mobileSearchHistory()
		return
	}
	p := a.pal
	history := a.settings.SearchHistory
	hot := a.hotSearches.items
	if len(hot) > 20 {
		hot = hot[:20]
	}
	if len(history) == 0 && len(hot) == 0 {
		return
	}
	wide := ui.Current().Size().Peek().Width-sidebarWidth >= 720
	both := len(history) > 0 && len(hot) > 0
	tabs := both && !wide
	panel := func(isHot bool) {
		state := a.pageState().scroll
		if isHot {
			if a.hotSearches.scroll == nil {
				a.hotSearches.scroll = ui.NewScrollState()
			}
			state = a.hotSearches.scroll
		}
		ui.Column().Key(isHot).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			// Center Clear above the row action, accounting for the scrollbar gutter.
			bar := compactScrollbarStyle()
			ui.Row().Style(s.Height(46), s.Align(s.Center), s.Padding(0, bar.TrackWidth+8, 0, 12), s.Gap(6)).Children(func() {
				if tabs {
					for i, label := range []string{"最近搜索", "热门搜索"} {
						hotTab := i == 1
						selected := hotTab == isHot
						b := ui.ButtonBase().Label(label).AccessSelected(selected).Style(s.Padding(7, 13), s.Radius(16), s.TextColor(p.muted), s.Hover(s.Background(p.hover)))
						if selected {
							b.Style(s.Background(p.accent.Alpha(.12)), s.TextColor(radixGreen(p.dark, 11)))
						}
						b.OnClick(a.action(func() { a.hotSearches.selected = hotTab })).Children(func() {
							ui.Text(label).Style(s.FontSize(14), s.FontWeight(600))
						})
					}
				} else {
					title := "最近搜索"
					if isHot {
						title = "热门搜索"
					}
					ui.Text(title).Style(s.FontSize(18), s.FontWeight(600))
				}
				if !isHot {
					ui.Box().Style(s.Grow(1))
					ui.ButtonBase().Label("清空搜索历史").Style(s.Width(29), s.Height(29), s.Align(s.Center), s.Justify(s.Center)).
						OnClick(a.action(a.clearSearchHistory)).Children(func() {
						ui.Text("清空").Style(s.TextColor(p.muted), s.FontSize(13))
					})
				}
			})
			scroll := ui.ScrollView().Key(state).TrackScroll(state).ScrollbarStyle(bar).Style(s.Grow(1), s.MinHeight(0), s.Padding(0, bar.TrackWidth, 12, 0))
			allowHover := scrollHoverAllowed(scroll, state.Y)
			glide := hoverGlide(scroll, quietHoverTint(p), 10, listHoverGlideDuration, 0, 0)
			scroll.Children(func() {
				bindRow := func(row ui.Element) {
					glide.bind(row, func() bool { return false }, allowHover)
				}
				if isHot {
					a.hotSearchRows(hot, wide && !both, bindRow)
				} else {
					a.recentSearchRows(history, bindRow)
				}
			})
		})
	}
	padding := s.Padding(28, pagePad-12, playerBarHeight, pagePad-12)
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), padding, s.Gap(30)).Children(func() {
		if len(history) > 0 && (!tabs || !a.hotSearches.selected) {
			panel(false)
		}
		if len(hot) > 0 && (!tabs || a.hotSearches.selected) {
			panel(true)
		}
	})
}

func (a *app) recentSearchRows(history []string, bindRow func(ui.Element)) {
	p := a.pal
	for i, h := range history {
		row := ui.Row().Style(s.Height(42), s.Padding(0, 8), s.Align(s.Center), s.Radius(8))
		bindRow(row)
		row.Children(func() {
			ui.ButtonBase().Label(h).Style(s.Grow(1), s.MinWidth(0), s.Height(40), s.Align(s.Center), s.Justify(s.Start), s.Gap(10)).OnClick(a.action(func() { a.search(h) })).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
				musicText(h).Style(s.FontSize(14), s.SingleLine(true), s.Shrink(1))
			})
			iconButton(iconX, 13, p.muted, "删除最近搜索："+h).OnClick(a.action(func() {
				a.settings.SearchHistory = slices.Delete(a.settings.SearchHistory, i, i+1)
				a.settings.save()
			}))
		})
	}
}

func (a *app) hotSearchRows(hot []qqmusic.HotSearchItem, twoCols bool, bindRow func(ui.Element)) {
	p := a.pal
	renderHotRow := func(rank int, item qqmusic.HotSearchItem) {
		rankColor := p.faint
		rankWeight := 500
		if rank <= 3 {
			rankColor = p.accent
			rankWeight = 700
		}
		row := ui.ButtonBase().Label(item.Query).FocusRing(false).Style(
			s.Height(42), s.Padding(0, 10), s.Align(s.Center), s.Justify(s.Start), s.Gap(10), s.Radius(8),
		).OnClick(a.action(func() { a.search(item.Query) }))
		bindRow(row)
		row.Children(func() {
			ui.Textf("%d", rank).Style(s.Width(20), s.FontSize(13), s.FontWeight(rankWeight), s.FontFeatures("tnum"), s.TextColor(rankColor), s.TextAlign(s.Center))
			musicText(item.Query).Style(s.FontSize(14), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			if item.Description == "新歌" {
				ui.Text("新").Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(p.accent),
					s.Padding(1, 5), s.Radius(999), s.Background(p.accent.Alpha(0.10)))
			}
		})
	}
	if twoCols {
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(28), s.GapY(2)).Children(func() {
			for i, item := range hot {
				renderHotRow(i+1, item)
			}
		})
		return
	}
	for i, item := range hot {
		renderHotRow(i+1, item)
	}
}

func (a *app) searchSection(title string, kind qqmusic.SearchType, more bool) {
	ui.Row().Style(s.Align(s.Center), s.Padding(16, 0, 10, 0)).Children(func() {
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(600), s.Grow(1))
		if more {
			ui.ButtonBase().Label("查看全部" + title).OnClick(a.action(func() { a.searchTab(kind) })).Children(func() { ui.Text("查看全部 ›").Style(s.FontSize(13), s.TextColor(a.pal.muted)) })
		}
	})
}

func (a *app) overview(q string) {
	songs := route{page: pageSearch, query: q, kind: qqmusic.SearchSongs}
	d := a.searches[songs]
	if d == nil {
		return
	}
	local := a.searches[route{page: pageSearch, query: q, kind: searchMine}]
	a.scrollPageRows(func(allow func() bool, glide *hoverGlideTarget) {
		rows := func(tracks []qqmusic.Track, mine bool) {
			wide := ui.Current().Size().Peek().Width-sidebarWidth > 820
			for i := range tracks {
				ui.DynamicOn(func() bool {
					a.viewRevision()
					cur := a.pl.Current()
					return cur != nil && cur.ID == tracks[i].ID
				}, func(active bool) {
					a.trackRowWithSource(tracks, i, 0, active, true, wide, glide, allow, mine).Style(s.Margin(0, -trackBleed))
				})
			}
		}
		hasMore := false
		smart := d.smart
		var entity searchEntity
		var hasEntity bool
		if smart != nil {
			if entity, hasEntity = directEntity(q, *smart); hasEntity {
				hasMore = true
				a.entityStrip(entity)
			}
		}
		if len(d.res.Songs) > 0 || d.page.loading || d.page.err != "" {
			a.searchSection("单曲", qqmusic.SearchSongs, len(d.res.Songs) > 5 || d.page.more)
			rows(d.res.Songs[:min(5, len(d.res.Songs))], false)
		}
		if d.page.loading || d.page.err != "" {
			a.pageFoot(&d.page, func() { a.moreResults(songs, d) })
		}
		if albums := a.overviewAlbums(q, d, entity, hasEntity, a.columns(156)); len(albums) > 0 {
			hasMore = true
			a.searchSection("专辑", qqmusic.SearchAlbums, true)
			a.albumGrid(albums)
		}
		if a.profile != nil && local != nil && len(local.res.Songs) > 0 {
			hasMore = true
			tracks := local.res.Songs
			a.searchSection("我的歌单", searchMine, len(tracks) > 3)
			rows(tracks[:min(3, len(tracks))], true)
		}
		if !hasMore {
			a.searchEmpty(d)
		}
	})
}

// overviewAlbums fills one album row without spending extra searchGate budget:
// Smartbox returns at most ~2 albums, so top up from cached album search,
// the matched artist's discography, and distinct albums on the loaded songs.
func (a *app) overviewAlbums(q string, d *searchData, entity searchEntity, hasEntity bool, limit int) []qqmusic.AlbumProfile {
	if limit <= 0 {
		return nil
	}
	seen := make(map[int64]bool, limit)
	out := make([]qqmusic.AlbumProfile, 0, limit)
	add := func(al qqmusic.AlbumProfile) bool {
		if al.ID <= 0 || strings.TrimSpace(al.Name) == "" || seen[al.ID] {
			return false
		}
		seen[al.ID] = true
		out = append(out, al)
		return len(out) >= limit
	}
	if formal := a.searches[route{page: pageSearch, query: q, kind: qqmusic.SearchAlbums}]; formal != nil && formal.page.loaded {
		for _, al := range formal.res.Albums {
			if add(al) {
				return out
			}
		}
	}
	if d.smart != nil {
		for _, al := range d.smart.Albums {
			if add(al) {
				return out
			}
		}
	}
	if hasEntity && entity.target.page == pageArtist {
		if ar := a.artists[entity.target.id]; ar != nil {
			for _, al := range ar.albums {
				if add(al) {
					return out
				}
			}
		}
	}
	for _, tr := range d.res.Songs {
		if add(qqmusic.AlbumProfile{Album: tr.Album, Artists: tr.Artists}) {
			return out
		}
	}
	return out
}

type searchEntity struct {
	target                  route
	kind, name, photo, meta string
}

func directEntity(q string, res qqmusic.Suggestions) (searchEntity, bool) {
	for _, ar := range res.Artists {
		if ar.ID > 0 && strings.EqualFold(q, ar.Name) {
			return searchEntity{route{page: pageArtist, id: ar.ID}, "歌手", ar.Name, ar.Cover(), ""}, true
		}
	}
	for _, al := range res.Albums {
		if al.ID > 0 && strings.EqualFold(q, al.Name) {
			meta := al.ArtistNames()
			if al.PublishTime > 0 {
				meta = strings.TrimPrefix(meta+" · "+time.UnixMilli(al.PublishTime).Format("2006"), " · ")
			}
			return searchEntity{route{page: pageAlbum, id: al.ID}, "专辑", al.Name, al.PicURL, meta}, true
		}
	}
	return searchEntity{}, false
}

func (a *app) entityStrip(e searchEntity) {
	p := a.pal
	hover := ui.NewSignal(false)
	radius := float32(10)
	if e.target.page == pageArtist {
		radius = 999
	}
	ui.ButtonBase().Label("查看"+e.kind).OnHover(hover.Set).Style(s.Margin(0, -trackBleed), s.Padding(trackBleed), s.Gap(20), s.Align(s.Center), s.Radius(12), s.Hover(s.Background(p.hover))).OnClick(a.action(func() { a.open(e.target) })).Children(func() {
		a.liftingCover(hover.Get).Style(s.Width(80), s.Height(80), s.Radius(radius)).Children(func() {
			a.coverFill(e.photo, 200, radius)
			ui.Show(hover.Get, func() {
				button := ui.ButtonBase().Key("play").Style(s.Position(s.Absolute), s.Bottom(2), s.Right(2),
					s.Width(30), s.Height(30), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Background(p.accent), s.TextColor(radixPaper),
					s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Color: radixInk.Alpha(0.3)}),
					s.Hover(s.Scale(1.08)), s.Enter(s.Y(4), s.Scale(0.8)), s.Exit(s.Y(4), s.Scale(0.8)),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true})).Label("播放").FocusRing(false)
				button.Children(func() { ui.Icon(iconPlay).Style(s.Width(12), s.Height(12), s.Margin(0, 0, 0, 1.5)) })
				button.OnClick(a.action(func() { a.playEntity(e.target) }))
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(e.kind).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.accent))
			musicText(e.name).Style(s.FontSize(22), s.FontWeight(700), s.SingleLine(true))
			if e.meta != "" {
				musicText(e.meta).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			}
		})
		ui.Text("查看"+e.kind+" ›").Style(s.Background(p.hover), s.TextColor(p.muted), s.FontSize(13), s.Padding(7, 14), s.Radius(999))
	})
}

func (a *app) playEntity(r route) {
	if ar := a.artists[r.id]; r.page == pageArtist && ar != nil && ar.profile != nil && len(ar.profile.Songs) > 0 {
		a.pl.PlayQueue(ar.profile.Songs, 0)
		return
	}
	if al := a.albums[r.id]; r.page == pageAlbum && al != nil && al.album != nil && len(al.album.Songs) > 0 {
		a.pl.PlayQueue(al.album.Songs, 0)
		return
	}
	artist, album := artistDetail, albumDetail
	current := a.pl.BeginQueueRequest()
	go func() {
		var tracks []qqmusic.Track
		if r.page == pageArtist {
			if ar, err := artist(r.id); err == nil && ar != nil {
				tracks = ar.Songs
			}
		} else if al, err := album(r.id); err == nil && al != nil {
			tracks = al.Songs
		}
		a.post(func() {
			if !current() {
				return
			}
			if len(tracks) == 0 {
				a.toast = "暂无可播放的歌曲"
				return
			}
			a.pl.PlayQueue(tracks, 0)
		})
	}()
}

func (a *app) sourceLabel(tr *qqmusic.Track) {
	d := a.searches[route{page: pageSearch, query: a.route.query, kind: searchMine}]
	if d == nil {
		return
	}
	sources := d.sources[tr.ID]
	if len(sources) == 0 {
		return
	}
	first := sources[0]
	label := first.name
	if len(sources) > 1 {
		label = fmt.Sprintf("%s 等 %d 个歌单", label, len(sources))
	}
	ui.ButtonBase().Label(label).Style(s.MaxWidth(180), s.Shrink(1), s.Padding(4, 9), s.Radius(12), s.Background(a.pal.hover)).OnClick(a.action(func() { a.jumpToPlaylistTrack(first.id, tr.ID) })).Children(func() {
		musicText(label).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(a.pal.muted), s.Shrink(1))
	})
}
