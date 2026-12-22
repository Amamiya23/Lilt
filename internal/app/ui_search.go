package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// searchResults, searchSuggest and searchHot query QQ Music; tests replace them.
var (
	searchResults = qqmusic.SearchPageContext
	searchSuggest = qqmusic.SearchSuggestContext
	searchHot     = qqmusic.HotSearchesContext
	// mineDetail loads a playlist of the listener's for searchMine.
	mineDetail = qqmusic.PlaylistDetail
)

const hotSearchRefresh = 5 * time.Minute

type hotSearchState struct {
	items    []qqmusic.HotSearchItem
	scroll   *ui.ScrollState
	selected bool // Narrow search page tab.
	loading  bool
	loaded   bool
	at       time.Time
}

// searchMine is the kind of search that looks through the songs of the
// listener's own playlists, those the sidebar lists as 我的歌单, rather than
// asking QQ Music.
const (
	searchOverview qqmusic.SearchType = 0
	searchMine     qqmusic.SearchType = -1
)

// searchLimit is how many results load at a time.
const searchLimit = 20

// searchKinds are the kinds of search, as their tabs show them.
var searchKinds = []struct {
	kind  qqmusic.SearchType
	label string
}{
	{searchOverview, "综合"},
	{qqmusic.SearchSongs, "单曲"},
	{qqmusic.SearchArtists, "歌手"},
	{qqmusic.SearchAlbums, "专辑"},
	{qqmusic.SearchPlaylists, "歌单"},
	{searchMine, "我的歌单"},
}

// searchData is what a search found, as far as its pages have loaded.
type searchData struct {
	cancel  context.CancelFunc
	res     qqmusic.SearchResult
	page    paged
	smart   *qqmusic.Suggestions
	sources map[int64][]playlistSource
	pinned  *qqmusic.Track
}

func (a *app) openSearch() {
	r := a.searched
	r.page = pageSearch
	a.switchRoot(r)
}

func (a *app) search(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	a.searchFor(route{page: pageSearch, query: q, kind: searchOverview})
}

// searchFor opens the page of a search, remembering its query. Searched
// for again, it loads anew.
func (a *app) searchFor(r route) {
	// A canceled first page needs a fresh request on Back. Keep completed
	// pages and their pagination cursor when canceling a later page.
	for key, d := range a.searches {
		if d.cancel == nil {
			continue
		}
		d.cancel()
		d.cancel = nil
		d.page.loading = false
		if !d.page.loaded {
			delete(a.searches, key)
		}
	}
	a.rememberSearch(r.query)
	a.dismissSuggestions()
	if a.searchBox.Focused() {
		a.searchFocus.Focus()
	}
	a.query = r.query
	if a.searchDraft != nil {
		a.searchDraft.Set(r.query)
	}
	delete(a.pageStates, r)
	if r == a.route {
		a.nowPlaying = false
		a.loadSearch(r, true)
		return
	}
	if a.mobile {
		a.mobileSearchRoute(r)
		return
	}
	a.switchRoot(r)
}

// loadSearch loads the first page of a search, unless it has, or again.
func (a *app) loadSearch(r route, again bool) {
	if r.query == "" {
		a.loadHotSearches()
		return
	}
	if r.kind == searchOverview {
		r.kind = qqmusic.SearchSongs
		a.loadSearch(r, again)
		d := a.searches[r]
		if d.smart == nil {
			d.smart = &qqmusic.Suggestions{}
			fetch := searchSuggest
			go func() {
				res, _ := fetch(context.Background(), r.query)
				a.post(func() {
					d.smart = &res
					if entity, ok := directEntity(r.query, res); ok && entity.target.page == pageArtist {
						ar := a.artist(entity.target.id)
						if !ar.albumsPage.loaded && !ar.albumsPage.loading {
							a.loadAlbums(entity.target.id)
						}
					}
				})
			}()
		}
		if a.profile != nil {
			a.loadSearch(route{page: pageSearch, query: r.query, kind: searchMine}, again)
		}
		return
	}
	if d := a.searches[r]; d != nil && !again {
		a.touchSearchCache(r)
		// A failed first page is not a cached result. Reopening it retries,
		// while loaded pages (including failed pagination) and active loads stay.
		// The listener's playlists may have changed since, so their songs are
		// looked through again.
		if d.page.loading || r.kind != searchMine && (d.page.loaded || d.page.err == "") {
			return
		}
	}
	d := &searchData{}
	// Retain the local rows during a refresh so Back can restore the entire
	// overview before the worker finishes matching the current playlists.
	if old := a.searches[r]; r.kind == searchMine && old != nil && old.page.loaded && a.profile != nil {
		d.res, d.sources, d.page.loaded = old.res, old.sources, true
	}
	a.searches[r] = d
	a.touchSearchCache(r)
	a.moreResults(r, d)
}

// moreResults loads the next page of a search. A search done again has
// new data, so the last one's pages land where nothing shows them.
func (a *app) moreResults(r route, d *searchData) {
	if d.page.loading {
		return
	}
	if r.kind == searchMine {
		a.searchMine(r, d)
		return
	}
	d.page.loading, d.page.err = true, ""
	offset := d.res.NextOffset
	if offset <= 0 {
		offset = d.res.Len()
	}
	source, fetch := d.res.Source, searchResults
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() {
		res, err := fetch(ctx, r.query, r.kind, searchLimit, offset, source)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			d.finishPage(res, err)
		})
	}()
}

func (d *searchData) finishPage(res qqmusic.SearchResult, err error) {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.page.loading = false
	if err != nil {
		d.page.err = searchErrorMessage(err)
		return
	}
	before := d.res.Len()
	d.res.Append(res)
	offset := d.res.NextOffset
	if offset <= 0 {
		offset = d.res.Len()
	}
	// Playlist search has no reliable Total and can drift across pages: follow
	// upstream nextpage and stop if a page adds no unseen entries.
	if res.NextPage != 0 {
		d.page.loaded = true
		d.page.more = res.NextPage > 0 && res.Len() > 0 && d.res.Len() > before
		return
	}
	// Follow the upstream page boundary when unusable entries were filtered.
	// A server can still claim more while sending none.
	d.page.loaded, d.page.more = true, res.Len() > 0 && offset < d.res.Total
}

func (a *app) loadHotSearches() {
	h := &a.hotSearches
	if h.loading {
		return
	}
	if h.loaded && len(h.items) > 0 && time.Since(h.at) < hotSearchRefresh {
		return
	}
	h.loading = true
	fetch := searchHot
	go func() {
		items, err := fetch(context.Background())
		a.post(func() {
			h.loading = false
			if err == nil && len(items) > 0 {
				h.items = items
				h.loaded = true
				h.at = time.Now()
			}
		})
	}()
}

// Login restores the playlist index after the current page has already loaded.
func (a *app) refreshMineSearch() {
	r := a.route
	if r.page == pageSearch && r.query != "" && (r.kind == searchMine || r.kind == searchOverview) {
		r.kind = searchMine
		a.loadSearch(r, true)
	}
}

// Queries share the same playlist read until its result reaches the UI thread.
type minePlaylistLoad struct {
	id         int64
	epoch, gen int
	done       chan struct{}
	list       *qqmusic.Playlist
}

func (a *app) loadMineDetails(loads []*minePlaylistLoad) {
	if a.mineSlots == nil {
		a.mineSlots = make(chan struct{}, 4)
	}
	slots, cache, fetch := a.mineSlots, a.pl.Cache, mineDetail
	go func() {
		for _, load := range loads {
			slots <- struct{}{}
			go func() {
				defer func() { <-slots; close(load.done) }()
				if cache != nil {
					if pl, _, ok := cache.LookupPlaylist(load.id); ok {
						qqmusic.RememberTracks(pl.Tracks)
						load.list = pl
						return
					}
				}
				if pl, err := fetch(load.id); err == nil && pl != nil {
					if cache != nil {
						cache.KeepPlaylist(pl)
					}
					load.list = pl
				}
			}()
		}
	}()
}

// searchMine finds the songs of the listener's playlists that match r's
// query, loading first those playlists not loaded yet. Matching runs off the
// UI thread so searching large cached playlists never hitches scrolling or typing.
func (a *app) searchMine(r route, d *searchData) {
	if a.profile == nil {
		d.page = paged{loaded: true}
		return
	}
	epoch := a.plEpoch
	lists := make([]*qqmusic.Playlist, len(a.mine))
	pending := make([]*minePlaylistLoad, len(a.mine))
	var start []*minePlaylistLoad
	hasPending := false
	if a.mineLoads == nil {
		a.mineLoads = make(map[int64]*minePlaylistLoad)
	}
	for i, pl := range a.mine {
		if p := a.playlists[pl.ID]; p != nil {
			snapshot := *p
			lists[i] = &snapshot
			continue
		}
		load := a.mineLoads[pl.ID]
		if load == nil || !a.samePlaylistGen(pl.ID, load.epoch, load.gen) {
			load = &minePlaylistLoad{id: pl.ID, epoch: epoch, gen: a.plGen[pl.ID], done: make(chan struct{})}
			a.mineLoads[pl.ID] = load
			start = append(start, load)
		}
		pending[i] = load
		hasPending = true
	}
	apply := func(matches mineResult, failed int) {
		if cur := a.searches[r]; cur != nil && cur != d {
			return
		}
		songs := matches.songs
		d.sources = matches.sources
		d.res = qqmusic.SearchResult{Songs: songs, Total: len(songs)}
		d.page = paged{loaded: true}
		if failed > 0 {
			d.page.err = fmt.Sprintf("%d 个歌单加载失败", failed)
		}
	}
	if len(start) > 0 {
		a.loadMineDetails(start)
	} else if !hasPending && a.win == nil && a.postFn == nil {
		apply(mineMatches(lists, r.query), 0)
		return
	}
	d.page.loading, d.page.err = true, ""
	go func() {
		failed := 0
		for i, load := range pending {
			if load == nil {
				continue
			}
			<-load.done
			lists[i] = load.list
			if load.list == nil {
				failed++
			}
		}
		songs := mineMatches(lists, r.query)
		a.post(func() {
			for _, load := range pending {
				if load == nil || a.mineLoads[load.id] != load {
					continue
				}
				delete(a.mineLoads, load.id)
				if load.list != nil && a.samePlaylistGen(load.id, load.epoch, load.gen) && a.playlists[load.id] == nil && len(a.playlists) < maxCachedPlaylists {
					snapshot := *load.list
					a.putPlaylist(&snapshot)
				}
			}
			if a.plEpoch == epoch {
				apply(songs, failed)
			}
		})
	}()
}

type playlistSource struct {
	id   int64
	name string
}
type mineResult struct {
	songs   []qqmusic.Track
	sources map[int64][]playlistSource
}

// trackMatches reports whether every lowercased word of the query appears in
// the track's name, aliases, artists or album.
func trackMatches(t *qqmusic.Track, words []string, b *strings.Builder) bool {
	if len(words) == 0 {
		return false
	}
	b.Reset()
	b.WriteString(t.Name)
	for _, s := range t.Alias {
		b.WriteString("\n" + s)
	}
	for _, ar := range t.Artists {
		b.WriteString("\n" + ar.Name)
	}
	b.WriteString("\n" + t.Album.Name)
	text := strings.ToLower(b.String())
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// Match each song once and retain all its sources in sidebar order.
func mineMatches(lists []*qqmusic.Playlist, q string) mineResult {
	words := strings.Fields(strings.ToLower(q))
	sources := map[int64][]playlistSource{}
	var songs []qqmusic.Track
	var b strings.Builder
	for _, pl := range lists {
		if pl == nil {
			continue
		}
		for _, t := range pl.Tracks {
			if prev := sources[t.ID]; len(prev) > 0 {
				if prev[len(prev)-1].id != pl.ID {
					sources[t.ID] = append(prev, playlistSource{pl.ID, pl.Name})
				}
				continue
			}
			if trackMatches(&t, words, &b) {
				sources[t.ID] = []playlistSource{{pl.ID, pl.Name}}
				songs = append(songs, t)
			}
		}
	}
	return mineResult{songs, sources}
}

// playlistTrackMatch is one track in one of the listener's playlists.
type playlistTrackMatch struct {
	playlistID   int64
	playlistName string
	track        qqmusic.Track
}

// playlistTrackMatches finds every matching track in sidebar and track order,
// keeping the same song once per playlist it is in. A positive limit stops
// collecting after that many entries.
func playlistTrackMatches(lists []*qqmusic.Playlist, q string, limit int) []playlistTrackMatch {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return nil
	}
	var out []playlistTrackMatch
	var b strings.Builder
	for _, pl := range lists {
		if pl == nil {
			continue
		}
		seen := map[int64]bool{}
		for i := range pl.Tracks {
			t := &pl.Tracks[i]
			if t.ID > 0 {
				if seen[t.ID] {
					continue
				}
				seen[t.ID] = true
			}
			if !trackMatches(t, words, &b) {
				continue
			}
			out = append(out, playlistTrackMatch{playlistID: pl.ID, playlistName: pl.Name, track: *t})
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func searchErrorMessage(err error) string {
	var cooldown *qqmusic.SearchCooldownError
	var protocol *qqmusic.ProtocolError
	var filtered *qqmusic.SearchFilterError
	var networkError net.Error
	switch {
	case errors.As(err, &cooldown):
		return "搜索暂时不可用，请稍后重试"
	case errors.As(err, &protocol) && protocol.Code == 2001:
		return "QQ 音乐拒绝搜索（2001），请确认登录后重试"
	case errors.As(err, &filtered):
		return fmt.Sprintf("QQ 音乐过滤了搜索结果（%d），请稍后重试", filtered.Filter)
	case errors.As(err, &networkError) && networkError.Timeout():
		return "搜索超时，请检查网络后重试"
	default:
		return "搜索失败，请稍后再试"
	}
}

// searchHistoryLimit is how many searches the history keeps.
const searchHistoryLimit = 50

// rememberSearch puts q first in the history of searches, once.
func (a *app) rememberSearch(q string) {
	history := []string{q}
	for _, s := range a.settings.SearchHistory {
		if s != q && len(history) < searchHistoryLimit {
			history = append(history, s)
		}
	}
	a.settings.SearchHistory = history
	a.settings.save()
}

func (a *app) clearSearchHistory() {
	a.settings.SearchHistory = nil
	a.settings.save()
}

func (a *app) searchPage() {
	if a.mobile {
		a.mobileSearchTabs()
		a.searchBody()
		return
	}
	a.searchDesktopPage()
}

type searchBodyKey struct {
	rev          uint64
	query        string
	kind         qqmusic.SearchType
	size         ui.Size
	reduceMotion bool
}

const (
	searchTopScrimHeight float32 = 18
	searchTopScrimFade   float32 = 20
	searchTopScrimTint   float32 = 0.96
	searchTopScrimHold   float32 = 0
)

func searchTopScrimOpacity(scrollY float32) float32 {
	return smoothstep(0, searchTopScrimFade, scrollY)
}

// searchDesktopTopScrim fades results into the page background as they
// scroll under the fixed search header, matching the soft edge over desktop
// pages.
func (a *app) searchDesktopTopScrim() {
	scrollSig := a.pageScrollSignal()
	scrim := ui.Box().Key("search-top-scrim").PassThrough(true).Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(style.Px(searchTopScrimHeight)),
		ui.LiveOpacity(func() float32 {
			scroll := scrollSig.Get()
			if scroll == nil {
				return 0
			}
			return searchTopScrimOpacity(scroll.Y())
		}),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: softFadeStops(a.pal.bg, r.H, 0, searchTopScrimTint)}, 0)
	})
	ui.Effect(func() {
		a.viewRevision()
		scrim.Repaint()
	})
}

func (a *app) searchDesktopPage() {
	c := ui.Current()
	ui.Column().Key("search-page").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
		a.searchDesktopHeader()
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(func() searchBodyKey {
				r := a.route
				return searchBodyKey{
					rev:          a.viewRevision(),
					query:        r.query,
					kind:         r.kind,
					size:         c.Size().Get(),
					reduceMotion: c.Preferences().ReduceMotion,
				}
			}, func(searchBodyKey) { a.searchBody() })
			a.searchDesktopTopScrim()
		})
	})
}

func (a *app) searchBody() {
	a.setPageScroll(nil)
	r := a.route
	if r.query == "" {
		a.searchHistory()
		return
	}
	if r.kind == searchOverview {
		a.overview(r.query)
		return
	}
	d := a.searches[r]
	header := func() {}
	more := func() { a.moreResults(r, d) }
	if r.kind == qqmusic.SearchSongs || r.kind == searchMine {
		if !d.page.loaded && d.page.loading && !d.hasPinnedTrack() {
			a.trackSkeleton(a.pageShimmer(), true, header)
			return
		}
		a.trackRows(d.displaySongs(), true, header, func() {
			a.pageFoot(&d.page, more)
			a.searchEmpty(d)
		})
		return
	}
	a.scrollPageRows(func(allowHover func() bool, glide *hoverGlideTarget) {
		header()
		res := &d.res
		switch r.kind {
		case qqmusic.SearchArtists:
			ui.Box().Style(style.Columns(style.Repeat(a.columns(132), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range res.Artists {
					a.artistCard(&res.Artists[i])
				}
			})
		case qqmusic.SearchAlbums:
			a.albumGrid(res.Albums)
		case qqmusic.SearchPlaylists:
			ui.Box().Style(style.Columns(style.Repeat(a.columns(168), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range res.Playlists {
					a.playlistCard(&res.Playlists[i], allowHover)
				}
			})
		case qqmusic.SearchUsers:
			for i := range res.Users {
				a.userRow(&res.Users[i], allowHover, glide)
			}
		}
		if !d.page.loaded && d.page.loading {
			if r.kind == qqmusic.SearchArtists {
				s := a.pageShimmer()
				ui.Box().Style(style.Columns(style.Repeat(a.columns(132), style.Fr(1))), style.Gap(20)).Children(func() {
					for range a.columns(132) {
						s.bone(999).Style(style.AspectRatio(1))
					}
				})
				return
			}
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(156), 156, false)
			return
		}
		a.pageFoot(&d.page, more)
		a.searchEmpty(d)
	})
}

func (a *app) searchEmpty(d *searchData) {
	if d.page.loaded && d.page.err == "" && d.res.Len() == 0 && !d.hasPinnedTrack() {
		if a.route.kind == searchMine && a.profile == nil {
			pillButton(nil, "登录", a.pal.accent, radixPaper).Style(style.AlignSelf(style.Center)).OnClick(a.action(a.openLogin))
			return
		}
		a.empty("没有找到相关结果")
	}
}

// artistCard is an artist's round photo over their name, opening their page.
func (a *app) artistCard(ar *qqmusic.ArtistProfile) {
	p := a.pal
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch)).FocusRing(false).Label(ar.Name)
	hovered := ui.NewSignal(false)
	card.OnHover(hovered.Set)
	card.Children(func() {
		photo := ar.Avatar
		if photo == "" {
			photo = ar.PicURL
		}
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(999), style.Shadow(func() style.BoxShadow {
			if hovered.Get() {
				return style.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}
			}
			return style.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}
		}))
		art.Children(func() { a.coverFill(photo, 400, 999) })
		mediumMusicText(ar.Name).Style(style.FontSize(13), style.SingleLine(true), style.AlignSelf(style.Center))
	})
	card.OnClick(func() {
		a.open(route{page: pageArtist, id: ar.ID})
	})
}
