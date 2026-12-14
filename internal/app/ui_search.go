package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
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
	items   []qqmusic.HotSearchItem
	loading bool
	loaded  bool
	at      time.Time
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
	a.open(r)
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
	if a.route.page == pageSearch && a.route.query == "" {
		a.show(r)
		return
	}
	if r == a.route {
		a.nowPlaying = false
		a.loadSearch(r, true)
		return
	}
	a.open(r)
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

// searchMine finds the songs of the listener's playlists that match r's
// query, loading first those playlists not loaded yet. Matching runs off the
// UI thread so searching large cached playlists never hitches scrolling or typing.
func (a *app) searchMine(r route, d *searchData) {
	if a.profile == nil {
		d.page = paged{loaded: true}
		return
	}
	order := make([]int64, len(a.mine))
	cached := make(map[int64]*qqmusic.Playlist, len(a.mine))
	var missing []int64
	for i, pl := range a.mine {
		order[i] = pl.ID
		if p := a.playlists[pl.ID]; p != nil {
			cached[pl.ID] = p
		} else {
			missing = append(missing, pl.ID)
		}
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
	buildLists := func(extra map[int64]*qqmusic.Playlist) []*qqmusic.Playlist {
		lists := make([]*qqmusic.Playlist, 0, len(order))
		for _, id := range order {
			p := cached[id]
			if p == nil {
				p = extra[id]
			}
			if p != nil {
				lists = append(lists, p)
			}
		}
		return lists
	}
	if len(missing) == 0 && a.win == nil && a.postFn == nil {
		apply(mineMatches(buildLists(nil), r.query), 0)
		return
	}
	d.page.loading, d.page.err = true, ""
	fetch := mineDetail
	cache := a.pl.Cache
	go func() {
		var loaded []*qqmusic.Playlist
		if len(missing) > 0 {
			loaded = make([]*qqmusic.Playlist, len(missing))
			// A few at a time, so a long list of playlists doesn't flood QQ Music.
			slots := make(chan struct{}, 4)
			var wg sync.WaitGroup
			for i, id := range missing {
				wg.Add(1)
				slots <- struct{}{}
				go func() {
					defer func() { <-slots; wg.Done() }()
					if cache != nil {
						if cachedPl, _, ok := cache.LookupPlaylist(id); ok {
							qqmusic.RememberTracks(cachedPl.Tracks)
							loaded[i] = cachedPl
							return
						}
					}
					if pl, err := fetch(id); err == nil {
						if cache != nil && pl != nil {
							cache.KeepPlaylist(pl)
						}
						loaded[i] = pl
					}
				}()
			}
			wg.Wait()
		}
		failed := 0
		var extra map[int64]*qqmusic.Playlist
		if len(loaded) > 0 {
			extra = make(map[int64]*qqmusic.Playlist, len(missing))
			for i, pl := range loaded {
				if pl == nil {
					failed++
					continue
				}
				extra[missing[i]] = pl
			}
		}
		songs := mineMatches(buildLists(extra), r.query)
		a.post(func() {
			for i, pl := range loaded {
				if pl != nil && a.playlists[missing[i]] == nil && len(a.playlists) < maxCachedPlaylists {
					a.putPlaylist(pl)
				}
			}
			apply(songs, failed)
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

// Match each song once and retain all its sources in sidebar order.
func mineMatches(lists []*qqmusic.Playlist, q string) mineResult {
	words := strings.Fields(strings.ToLower(q))
	sources := map[int64][]playlistSource{}
	var songs []qqmusic.Track
	var b strings.Builder
	for _, pl := range lists {
		for _, t := range pl.Tracks {
			if prev := sources[t.ID]; len(prev) > 0 {
				if prev[len(prev)-1].id != pl.ID {
					sources[t.ID] = append(prev, playlistSource{pl.ID, pl.Name})
				}
				continue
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
			match := len(words) > 0
			for _, w := range words {
				if !strings.Contains(text, w) {
					match = false
					break
				}
			}
			if match {
				sources[t.ID] = []playlistSource{{pl.ID, pl.Name}}
				songs = append(songs, t)
			}
		}
	}
	return mineResult{songs, sources}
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
	r := a.route
	a.searchHeader()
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
		if !d.page.loaded && d.page.loading && d.pinned == nil {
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
	if d.page.loaded && d.page.err == "" && d.res.Len() == 0 && d.pinned == nil {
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
