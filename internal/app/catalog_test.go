package app

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// searchRequest is a search asked of NetEase.
type searchRequest struct {
	query  string
	kind   qqmusic.SearchType
	offset int
}

// fakeSearch replaces searching NetEase with one that reports what it was
// asked, and finds nothing, which lands nowhere without a window.
func fakeSearch(t *testing.T) chan searchRequest {
	oldSuggest, oldHot := searchSuggest, searchHot
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	searchHot = func(context.Context) ([]qqmusic.HotSearchItem, error) { return nil, nil }
	t.Cleanup(func() { searchSuggest, searchHot = oldSuggest, oldHot })
	asked := make(chan searchRequest, 8)
	searchResults = func(_ context.Context, q string, kind qqmusic.SearchType, _, offset int, _ qqmusic.SearchSource) (qqmusic.SearchResult, error) {
		asked <- searchRequest{q, kind, offset}
		return qqmusic.SearchResult{}, errors.New("offline")
	}
	t.Cleanup(func() { searchResults = qqmusic.SearchPageContext })
	return asked
}

func wait[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Fatalf("%s wasn't asked for", what)
		panic("unreachable")
	}
}

// Returning to songs restores the scrolled list without adding tab changes to Back.
func TestSearchTabScroll(t *testing.T) {
	a := catalogApp()
	r := route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}
	d := a.searches[r]
	for i := range 55 {
		d.res.Songs = append(d.res.Songs, qqmusic.Track{ID: int64(100 + i), Name: fmt.Sprint(i)})
	}
	a.switchRoot(r)
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	tt.Wheel(ui.Point{X: 600, Y: 410}, 0, 640, false, 0)
	tt.Advance(time.Second)
	y := a.pageState().tracks.scrollState().Y()
	if y <= 0 {
		t.Fatal("songs did not scroll")
	}
	for _, label := range []string{"歌手", "单曲"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if got := a.pageState().tracks.scrollState().Y(); got != y || len(a.history) != 0 {
		t.Fatalf("scroll %v -> %v, history %v", y, got, a.history)
	}
}

// Back restores a scrolled result grid, while sidebar and Find visits reuse results at the top.
func TestSearchRootNavigation(t *testing.T) {
	a := catalogApp()
	r := route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchPlaylists}
	d := a.searches[r]
	var names []string
	for i := range 50 {
		pl := qqmusic.Playlist{ID: int64(600 + i), Name: fmt.Sprintf("搜索结果%02d", i)}
		names = append(names, pl.Name)
		a.playlists[pl.ID] = &pl
		d.res.Playlists = append(d.res.Playlists, pl)
	}
	a.switchRoot(r)
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	tt.Scroll(ui.Point{X: 800, Y: 500}, 0, 720)
	tt.Frame()
	name, at := visibleNavigationItem(t, tt, names)
	if !a.topEdge() {
		t.Fatal("results did not scroll")
	}
	clickNavigation(t, tt, name)
	if !tt.Checked("搜索") || a.route.page != pagePlaylist {
		t.Fatalf("result opened %+v", a.route)
	}
	clickNavigation(t, tt, "返回")
	assertNavigationPosition(t, tt, name, at)
	clickNavigation(t, tt, "排行榜")
	clickNavigation(t, tt, "搜索")
	assertRoot := func() {
		t.Helper()
		if _, back := tt.Find("返回"); back || a.route != r || a.query != r.query || a.searches[r] != d || a.topEdge() {
			t.Fatalf("Search did not reopen at the top: %+v, history %v", a.route, a.history)
		}
	}
	assertRoot()
	a.open(route{page: pageAlbum, id: 8})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	assertRoot()
	tt.Type("新")
	if a.query != "新" {
		t.Fatalf("Find did not select the previous query: %q", a.query)
	}
}

// The search input opens the localized native edit menu and submits text restored by Undo.
func TestSearchEditMenu(t *testing.T) {
	asked := fakeSearch(t)
	a := newTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.SetLocale(appLanguage)
	tt.SetDark(true)
	tt.SetSystemMenus(true)
	tt.SetClipboard("春日影")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	choose := func(label string) {
		t.Helper()
		if err := tt.RightClick("搜索输入框"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.SystemMenu() == nil {
			t.Fatal("search input did not open a native system edit menu")
		}
		if err := tt.ChooseMenuItem(label); err != nil {
			t.Fatalf("%v; menu shows %q", err, tt.Menu())
		}
		tt.Frame()
	}
	choose("粘贴")
	if a.query != "春日影" || !a.searchBox.Focused() {
		t.Fatalf("paste left query %q, focus %v", a.query, a.searchBox.Focused())
	}
	choose("全选")
	tt.SetClipboard("")
	choose("剪切")
	if a.query != "" || tt.Clipboard() != "春日影" {
		t.Fatalf("cut left query %q, clipboard %q", a.query, tt.Clipboard())
	}
	// MyGo follows the platform's context-menu conventions: Windows
	// includes Undo, while macOS and Linux expose it via the keyboard.
	if runtime.GOOS == "windows" {
		choose("撤销")
	} else {
		tt.Key(ui.Cmd, ui.KeyZ)
	}
	if a.query != "春日影" || !a.searchBox.Focused() {
		t.Fatalf("undo left query %q, focus %v", a.query, a.searchBox.Focused())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.route.query != "春日影" {
		t.Fatalf("submitted %q after undo", a.route.query)
	}
	if got := wait(t, asked, "songs"); got != (searchRequest{"春日影", qqmusic.SearchSongs, 0}) {
		t.Fatalf("search after undo = %+v", got)
	}
}

// Find replaces the query, Escape dismisses suggestions before reverting, and clear returns to history.
func TestSearchEditing(t *testing.T) {
	asked := fakeSearch(t)
	a := newTestApp()
	a.settings = defaultSettings()
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("春日影")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	wait(t, asked, "songs")
	if a.searchBox.Focused() || a.route.query != "春日影" {
		t.Fatalf("submit left focus or wrong query: %+v", a.route)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("迷星叫")
	tt.Frame()
	if a.query != "迷星叫" {
		t.Fatalf("Find did not replace query: %q", a.query)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "迷星叫" || !a.searchBox.Focused() || a.suggestions.query != "" {
		t.Fatal("first Escape should only close suggestions")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "春日影" || a.searchBox.Focused() {
		t.Fatal("draft was not canceled")
	}
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.query != "" || a.query != "" || len(a.history) != 0 {
		t.Fatal("clear kept the query")
	}
	if err := tt.Click("清空搜索历史"); err != nil {
		t.Fatal(err)
	}
	if len(a.settings.SearchHistory) != 0 {
		t.Fatal("history was not cleared")
	}
}

// Deleting the query and pressing Enter used to leave the old results without a clear button.
func TestSearchEmptySubmission(t *testing.T) {
	a := catalogApp()
	a.settings.SearchHistory = []string{"MyGO"}
	a.switchRoot(route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs})
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.route != (route{page: pageSearch}) || a.searched != a.route || !a.searchBox.Focused() || !slices.Equal(a.settings.SearchHistory, []string{"MyGO"}) {
		t.Fatalf("empty submission left route %+v, history %v", a.route, a.settings.SearchHistory)
	}
}

// A slow album reply used to replace the queue after a newer song had already been selected.
func TestSearchPlayEntityOrder(t *testing.T) {
	old := albumDetail
	defer func() { albumDetail = old }()
	albumDetail = func(id int64) (*qqmusic.AlbumProfile, error) {
		return &qqmusic.AlbumProfile{Songs: []qqmusic.Track{{ID: id}}}, nil
	}
	a := newTestApp()
	posts := make(chan func(), 2)
	a.postFn = func(fn func()) { posts <- fn }
	// Stop before stream and lyrics requests start.
	a.pl.Changed = func() {
		if a.pl.Loading() {
			a.pl.SuspendForCacheMove()
		}
	}
	a.pl.Cue([]qqmusic.Track{{ID: 1}, {ID: 2}})
	a.playEntity(route{page: pageAlbum, id: 8})
	first := wait(t, posts, "first album")
	a.playEntity(route{page: pageAlbum, id: 9})
	second := wait(t, posts, "second album")
	first()
	if a.pl.Current().ID != 1 {
		t.Fatal("older selection replaced the queue while the latest album was pending")
	}
	a.pl.PlayNow(qqmusic.Track{ID: 3})
	second()
	if a.pl.Current().ID != 3 || len(a.pl.Queue()) != 3 {
		t.Fatal("late album displaced the single")
	}
	a.playEntity(route{page: pageAlbum, id: 10})
	wait(t, posts, "latest album")()
	if a.pl.Current().ID != 10 || len(a.pl.Queue()) != 1 {
		t.Fatal("latest album did not play")
	}
}

// A late playlist used to displace a newer single, even when the play click joined a page load.
func TestPlaylistPlayRequestOrder(t *testing.T) {
	old := playlistDetail
	defer func() { playlistDetail = old }()
	playlistDetail = func(id int64) (*qqmusic.Playlist, error) {
		return &qqmusic.Playlist{ID: id, Tracks: []qqmusic.Track{{ID: id}}}, nil
	}
	a := newTestApp()
	posts := make(chan func(), 2)
	a.postFn = func(fn func()) { posts <- fn }
	a.pl.Changed = func() {
		if a.pl.Loading() {
			a.pl.SuspendForCacheMove()
		}
	}
	a.loadPlaylist(1, true)
	first := wait(t, posts, "first playlist")
	a.pl.PlayNow(qqmusic.Track{ID: 2})
	first()
	if a.pl.Current().ID != 2 || a.playlists[1] == nil {
		t.Fatal("late playlist should only populate the cache")
	}

	a.loadPlaylist(3, false)
	third := wait(t, posts, "playlist detail")
	a.loadPlaylist(4, true)
	fourth := wait(t, posts, "other playlist")
	a.loadPlaylist(3, true)
	fourth()
	if a.pl.Current().ID != 2 {
		t.Fatal("joining a detail load did not supersede the earlier play click")
	}
	third()
	if a.pl.Current().ID != 3 || len(a.playAfterPl) != 0 {
		t.Fatal("latest play click was not consumed")
	}
}

// Playlist detail failures distinguish a login requirement from generic load failures.
func TestPlaylistLoadErrorMessage(t *testing.T) {
	old := playlistDetail
	defer func() { playlistDetail = old }()
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"login required", fmt.Errorf("wrapped: %w", qqmusic.ErrLoginRequired), "登录后可查看此歌单"},
		{"generic", errors.New("offline"), "歌单加载失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			playlistDetail = func(int64) (*qqmusic.Playlist, error) { return nil, tc.err }
			a := newTestApp()
			posted := make(chan func(), 4)
			a.postFn = func(fn func()) { posted <- fn }
			a.loadPlaylist(7, false)
			wait(t, posted, "playlist detail")()
			if got := a.plErr[7]; got != tc.want {
				t.Fatalf("plErr[7] = %q, want %q", got, tc.want)
			}
		})
	}
}

// Overview fills a full album row beyond Smartbox's 2-album cap by merging
// artist discography and distinct albums from loaded songs without duplicates.
func TestSearchOverviewAlbumsFillsRow(t *testing.T) {
	a := newTestApp()
	a.artists[7] = &artistData{
		albums: []qqmusic.AlbumProfile{
			{Album: qqmusic.Album{ID: 2, Name: "之乎者也"}},
			{Album: qqmusic.Album{ID: 3, Name: "未来主人翁"}},
			{Album: qqmusic.Album{ID: 4, Name: "原乡"}},
		},
	}
	d := &searchData{
		smart: &qqmusic.Suggestions{
			Artists: []qqmusic.Artist{{ID: 7, Name: "罗大佑"}},
			Albums: []qqmusic.AlbumProfile{
				{Album: qqmusic.Album{ID: 1, Name: "爱人同志"}},
				{Album: qqmusic.Album{ID: 2, Name: "之乎者也"}},
			},
		},
		res: qqmusic.SearchResult{
			Songs: []qqmusic.Track{
				{ID: 101, Name: "东方之珠", Album: qqmusic.Album{ID: 5, Name: "皇后大道东"}},
				{ID: 102, Name: "恋曲1990", Album: qqmusic.Album{ID: 1, Name: "爱人同志"}},
				{ID: 103, Name: "恋曲2000", Album: qqmusic.Album{ID: 6, Name: "恋曲2000"}},
			},
		},
	}
	entity, ok := directEntity("罗大佑", *d.smart)
	if !ok {
		t.Fatal("expected artist entity")
	}
	got := a.overviewAlbums("罗大佑", d, entity, true, 5)
	var ids []int64
	for _, al := range got {
		ids = append(ids, al.ID)
	}
	if !slices.Equal(ids, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("overviewAlbums ids = %v, want [1 2 3 4 5]", ids)
	}
}

// Only exact artist and album matches open a detail page from the overview.
func TestSearchDirectEntity(t *testing.T) {
	for _, tc := range []struct {
		name, label string
		target      route
	}{
		{"MyGO", "查看歌手", route{page: pageArtist, id: 7}},
		{"迷跡波", "查看专辑", route{page: pageAlbum, id: 8}},
	} {
		a := catalogApp()
		d := a.searches[route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}]
		d.smart.Albums = []qqmusic.AlbumProfile{*a.albums[8].album}
		d.smart.Songs = d.res.Songs
		if _, ok := directEntity("春日影", *d.smart); ok {
			t.Fatal("song became a direct entity")
		}
		a.searches[route{page: pageSearch, query: tc.name, kind: qqmusic.SearchSongs}] = d
		a.switchRoot(route{page: pageSearch, query: tc.name})
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		if a.route != tc.target {
			t.Fatalf("opened %+v", a.route)
		}
		tt.Close()
	}
}

// Clicking a hot search item on the empty search page searches for its query immediately.
func TestSearchHotChoiceAndPlaylistTab(t *testing.T) {
	asked := fakeSearch(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.hotSearches = hotSearchState{
		items: []qqmusic.HotSearchItem{
			{Query: "发如雪", Description: "正在热搜"},
			{Query: "燃 容祖儿", Description: "新歌"},
		},
		loaded: true,
		at:     time.Now(),
	}
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("发如雪"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, asked, "hot search"); got != (searchRequest{"发如雪", qqmusic.SearchSongs, 0}) {
		t.Fatalf("hot search asked %+v", got)
	}
	if err := tt.Click("歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, asked, "playlist tab"); got != (searchRequest{"发如雪", qqmusic.SearchPlaylists, 0}) {
		t.Fatalf("playlist tab asked %+v", got)
	}
}

// Each submission starts on overview and switching tabs adds no history entry.
func TestSearchKinds(t *testing.T) {
	asked := fakeSearch(t)
	a := newTestApp()
	a.settings = defaultSettings()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("春日影")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := wait(t, asked, "the search"); got != (searchRequest{"春日影", qqmusic.SearchSongs, 0}) {
		t.Fatalf("searched %+v", got)
	}

	if err := tt.Click("歌手"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, asked, "the artists"); got != (searchRequest{"春日影", qqmusic.SearchArtists, 0}) {
		t.Fatalf("searched %+v", got)
	}
	a.search("迷星叫")
	if got := wait(t, asked, "the next search"); got.kind != qqmusic.SearchSongs || a.route.kind != searchOverview {
		t.Errorf("the next search looked for kind %d", got.kind)
	}
	if !slices.Equal(a.settings.SearchHistory, []string{"迷星叫", "春日影"}) {
		t.Errorf("history %q", a.settings.SearchHistory)
	}

	tt.Frame()
	tt.Key(0, ui.KeyBack)
	if a.route.page != pageSearch || a.route.query != "迷星叫" || len(a.history) != 0 {
		t.Errorf("back went to %+v", a.route)
	}
}

// The tabs over a search's songs switch it to another kind: it crashed,
// the list's state reset as the list built the tabs in its header.
func TestSearchKindFromSongs(t *testing.T) {
	asked := fakeSearch(t)
	a := catalogApp()
	a.switchRoot(route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("歌手"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.kind != qqmusic.SearchArtists {
		t.Fatalf("on %+v", a.route)
	}
	if len(asked) > 0 {
		t.Error("the artists found were searched for again")
	}
}

// A search's next page loads once its foot comes into view, from where the
// last ended, and a search done again loads from its start.
func TestSearchLoadsMore(t *testing.T) {
	asked := fakeSearch(t)
	a := newTestApp()
	a.settings = defaultSettings()
	r := route{page: pageSearch, query: "春日影", kind: qqmusic.SearchUsers}
	a.searches[r] = &searchData{
		res:  qqmusic.SearchResult{Users: []qqmusic.User{{UserID: 1, Nickname: "甲"}, {UserID: 2, Nickname: "乙"}}, Total: 5},
		page: paged{loaded: true, more: true},
	}
	a.switchRoot(r)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	if got := wait(t, asked, "the next page"); got != (searchRequest{"春日影", qqmusic.SearchUsers, 2}) {
		t.Fatalf("asked for %+v", got)
	}

	a.search("春日影")
	if got := wait(t, asked, "the search again"); got.offset != 0 {
		t.Errorf("searched again from %d", got.offset)
	}
}

// History items search immediately, including after deleting a preceding item.
func TestSearchHistoryChoice(t *testing.T) {
	for _, remove := range []bool{false, true} {
		asked := fakeSearch(t)
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.SearchHistory = []string{"春日影", "迷星叫"}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("搜索"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		want := []string{"迷星叫", "春日影"}
		if remove {
			if err := tt.Click("删除最近搜索：春日影"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			want = want[:1]
		}
		if err := tt.Click("迷星叫"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := wait(t, asked, "the search"); got.query != "迷星叫" || a.query != "迷星叫" {
			t.Fatalf("searched %+v, field %q", got, a.query)
		}
		if !slices.Equal(a.settings.SearchHistory, want) {
			t.Errorf("history %q", a.settings.SearchHistory)
		}
	}
}

// Search history retains 50 distinct searches and discards the oldest.
func TestSearchHistoryLimit(t *testing.T) {
	a := newTestApp()
	for i := range 51 {
		a.rememberSearch(fmt.Sprintf("history-%02d", i))
	}
	if len(a.settings.SearchHistory) != 50 || a.settings.SearchHistory[0] != "history-50" || a.settings.SearchHistory[49] != "history-01" {
		t.Fatalf("history after 51 searches: %q", a.settings.SearchHistory)
	}
	a.rememberSearch("history-25")
	if len(a.settings.SearchHistory) != 50 || a.settings.SearchHistory[0] != "history-25" || slices.Contains(a.settings.SearchHistory[1:], "history-25") {
		t.Fatalf("history after repeating a search: %q", a.settings.SearchHistory)
	}
}

// Scrolling either search list leaves the other list and the clear action in place, even across tab switches.
func TestSearchIndependentLists(t *testing.T) {
	fakeSearch(t)
	a := newTestApp()
	a.settings = defaultSettings()
	for i := range 20 {
		a.settings.SearchHistory = append(a.settings.SearchHistory, fmt.Sprintf("recent-%d", i))
		a.hotSearches.items = append(a.hotSearches.items, qqmusic.HotSearchItem{Query: fmt.Sprintf("hot-%d", i)})
	}
	a.hotSearches.loaded, a.hotSearches.at = true, time.Now()
	tt := ui.NewTester(a.view, 1200, 600)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r
	}
	wheel := func(label string) {
		r := find(label)
		pt := ui.Point{X: r.X + 24, Y: r.Y + 12}
		tt.MoveTo(pt)
		tt.Wheel(pt, 0, 210, false, 0)
		tt.Advance(time.Second)
	}
	click("搜索")
	clearY, hotY := find("清空搜索历史").Y, find("hot-5").Y
	wheel("recent-0")
	recentY := find("recent-5").Y
	if recentY >= hotY || find("hot-5").Y != hotY || find("清空搜索历史").Y != clearY {
		t.Fatal("history scroll moved the header or the hot list, or failed to scroll")
	}
	wheel("hot-0")
	if find("recent-5").Y != recentY || find("hot-5").Y >= hotY {
		t.Fatal("hot list did not scroll independently")
	}
	tt.Resize(850, 600)
	tt.Advance(time.Second)
	click("热门搜索")
	if _, ok := tt.Find("recent-5"); ok {
		t.Fatal("history still mounted on the hot tab")
	}
	find("hot-5")
	click("最近搜索")
	if find("recent-5").Y != recentY {
		t.Fatal("history lost its position after switching tabs")
	}
	click("清空搜索历史")
	find("hot-5")
}

// A long search history scrolls to older entries, which can still be chosen.
func TestSearchHistoryScroll(t *testing.T) {
	asked := fakeSearch(t)
	a := newTestApp()
	a.settings = defaultSettings()
	for i := range searchHistoryLimit {
		a.settings.SearchHistory = append(a.settings.SearchHistory, fmt.Sprintf("history-%02d", i))
	}
	tt := ui.NewTester(a.view, 1200, 1000)
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r, ok := tt.Find("history-00")
	if !ok {
		t.Fatal("no history")
	}
	tt.MoveTo(ui.Point{X: r.X + 20, Y: r.Y + 10})
	tt.Frame()
	tt.Wheel(ui.Point{X: r.X + 20, Y: r.Y + 10}, 0, 2000, false, 0)
	tt.Advance(time.Second)
	tt.Frame()
	if a.pageState().scroll.Y() <= 0 {
		t.Fatal("history did not scroll in a tall window")
	}
	if err := tt.Click("history-49"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, asked, "the search"); got.query != "history-49" {
		t.Fatalf("searched %+v", got)
	}
}

// Typing asks for suggestions once it pauses, and a suggested album opens
// its page, remembering the query.
func TestSuggestionOpensPage(t *testing.T) {
	asked := make(chan string, 4)
	searchSuggest = func(_ context.Context, q string) (qqmusic.Suggestions, error) {
		asked <- q
		return qqmusic.Suggestions{}, nil
	}
	defer func() { searchSuggest = qqmusic.SearchSuggestContext }()
	a := newTestApp()
	a.settings = defaultSettings()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Click("搜索")
	tt.Type("迷跡")
	tt.Frame()
	if q := wait(t, asked, "suggestions"); q != "迷跡" {
		t.Fatalf("suggestions for %q", q)
	}
	// As they land, which post drops without a window.
	a.suggestions.loading = false
	a.suggestions.items = suggestionList(qqmusic.Suggestions{
		Albums: []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}},
		Order:  []string{"albums"},
	})
	a.refreshView()
	tt.Frame()
	if err := tt.Click("专辑：迷跡波"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{page: pageAlbum, id: 8}) || !slices.Equal(a.settings.SearchHistory, []string{"迷跡"}) {
		t.Fatalf("opened %+v, history %q", a.route, a.settings.SearchHistory)
	}
}

// A sparse Smartbox song that formal search never repeats must still load its
// real duration and artwork for the pinned row.
func TestPinnedSuggestionLoadsDetails(t *testing.T) {
	old := searchTrackDetail
	t.Cleanup(func() { searchTrackDetail = old })
	asked := make(chan int64, 1)
	searchTrackDetail = func(_ context.Context, id int64) (qqmusic.Track, error) {
		asked <- id
		return qqmusic.Track{
			ID: id, MID: "shadow-mid", MediaMID: "shadow-media", Name: "明年依然好时节", Duration: 226000,
			Artists: []qqmusic.Artist{{ID: 5556, Name: "许飞"}},
			Album:   qqmusic.Album{ID: 9, Name: "许飞", PicURL: "https://example.invalid/cover.png"},
		}, nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	posted := make(chan func(), 2)
	a.postFn = func(fn func()) { posted <- fn }
	sparse := qqmusic.Track{ID: 737242047, MID: "shadow-mid", Name: "明年依然好时节", Artists: []qqmusic.Artist{{Name: "许飞"}}, NeedsDetails: true}
	d := &searchData{pinned: &sparse}
	a.resolvePinnedTrack(d, &sparse)
	if id := wait(t, asked, "pinned detail request"); id != sparse.ID {
		t.Fatalf("detail requested for %d, want %d", id, sparse.ID)
	}
	wait(t, posted, "pinned detail update")()
	if d.pinned == &sparse || d.pinned == nil {
		t.Fatal("pinned track was not replaced by details")
	}
	if d.pinned.Duration != 226000 || d.pinned.MediaMID != "shadow-media" || d.pinned.Album.PicURL == "" || len(d.pinned.Artists) != 1 || d.pinned.Artists[0].ID != 5556 {
		t.Fatalf("pinned track metadata not enriched: %+v", *d.pinned)
	}
}

// A sparse formal search record must not replace a pinned record that already
// carries resolved playback metadata, whichever response arrives first.
func TestDisplaySongsKeepsEnrichedPinnedRecord(t *testing.T) {
	enriched := qqmusic.Track{ID: 737242047, MID: "shadow-mid", MediaMID: "shadow-media", Duration: 226000, Name: "明年依然好时节"}
	sparse := qqmusic.Track{ID: 737242047, MID: "shadow-mid", Name: "明年依然好时节", NeedsDetails: true}
	t.Run("details first", func(t *testing.T) {
		d := &searchData{pinned: &enriched, res: qqmusic.SearchResult{Songs: []qqmusic.Track{sparse, {ID: 1, Name: "Other"}}}}
		songs := d.displaySongs()
		if len(songs) != 2 || songs[0].Duration != 226000 || songs[0].MediaMID != "shadow-media" || songs[1].ID != 1 {
			t.Fatalf("enriched pinned record lost: %+v", songs)
		}
	})
	t.Run("search first", func(t *testing.T) {
		d := &searchData{pinned: &sparse, res: qqmusic.SearchResult{Songs: []qqmusic.Track{enriched, {ID: 1, Name: "Other"}}}}
		songs := d.displaySongs()
		if len(songs) != 2 || songs[0].Duration != 226000 || songs[0].MediaMID != "shadow-media" || songs[1].ID != 1 {
			t.Fatalf("formal enriched record lost: %+v", songs)
		}
	})
}

// Desktop search suggestions glide one shared highlight capsule on both pointer hover and keyboard navigation.
func TestSearchSuggestionsHoverGlide(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	defer func() { searchSuggest = old }()

	a := newTestApp()
	a.settings = defaultSettings()
	a.albums[8] = &albumData{loading: true}
	a.artists[9] = &artistData{loading: true}
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	defer a.dismissSuggestions()

	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("迷跡")
	tt.Frame()
	a.suggestions.loading = false
	a.suggestions.items = suggestionList(qqmusic.Suggestions{
		Albums:  []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}}},
		Artists: []qqmusic.Artist{{ID: 9, Name: "MyGO!!!!!"}},
		Order:   []string{"albums", "artists"},
	})
	a.refreshView()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	queryRow, okQ := tt.Find("搜索“迷跡”")
	albumRow, okA := tt.Find("专辑：迷跡波")
	artistRow, okR := tt.Find("歌手：MyGO!!!!!")
	if !okQ || !okA || !okR {
		t.Fatalf("suggestion rows missing: query=%v album=%v artist=%v", okQ, okA, okR)
	}
	// Capture rest colors while queryRow holds the initial highlight; albumRow and artistRow are at rest.
	rest := tt.Image()
	tt.MoveTo(ui.Point{X: albumRow.X + 20, Y: albumRow.Y + albumRow.H/2})
	tt.Advance(400 * time.Millisecond)
	tt.MoveTo(ui.Point{X: artistRow.X + 20, Y: artistRow.Y + artistRow.H/2})
	assertHoverHidden(t, tt, rest, artistRow)
	assertHoverGlides(t, tt, rest, albumRow, artistRow)

	// Keyboard Up glides back to the album suggestion and Enter opens it.
	tt.Key(0, ui.KeyUp)
	assertHoverGlides(t, tt, rest, artistRow, albumRow)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.route != (route{page: pageAlbum, id: 8}) {
		t.Fatalf("Enter after Up opened %+v, want album 8", a.route)
	}
	_ = queryRow
}

// Choosing an artist's albums loads them, and clicking an album opens it.
func TestArtistAlbums(t *testing.T) {
	albums := make(chan int, 4)
	albumsBy = func(id int64, _, offset int) ([]qqmusic.AlbumProfile, bool, error) {
		albums <- offset
		return nil, false, errors.New("offline")
	}
	albumDetail = func(int64) (*qqmusic.AlbumProfile, error) { return nil, errors.New("offline") }
	defer func() {
		albumsBy, accountEvents, albumDetail = qqmusic.ArtistAlbums, qqmusic.Events, qqmusic.AlbumDetail
	}()
	a := newTestApp()
	a.settings = defaultSettings()
	d := &artistData{profile: &qqmusic.ArtistProfile{Artist: qqmusic.Artist{ID: 12, Name: "乙"}, AccountID: 99}}
	a.artists[12] = d
	a.open(route{page: pageArtist, id: 12})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.Click("专辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if offset := wait(t, albums, "the albums"); offset != 0 {
		t.Fatalf("albums from %d", offset)
	}
	d.albums = []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}}}
	d.albumsPage = paged{loaded: true}
	a.refreshView()
	tt.Frame()
	if err := tt.Click("迷跡波"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageAlbum, id: 8}) {
		t.Fatalf("the album opened %+v", a.route)
	}

	if len(albums) > 0 {
		t.Error("the albums were asked for again")
	}
}

// A song row's album opens its page, not playing the song as the row's
// click would.
func TestAlbumLinkInRow(t *testing.T) {
	albumDetail = func(int64) (*qqmusic.AlbumProfile, error) { return nil, errors.New("offline") }
	defer func() { albumDetail = qqmusic.AlbumDetail }()
	a := newTestApp()
	a.settings = defaultSettings()
	song := qqmusic.Track{ID: 2, Name: "起风了", Artists: []qqmusic.Artist{{ID: 13, Name: "丙"}}, Album: qqmusic.Album{ID: 8, Name: "迷跡波"}, Duration: 200000}
	a.artists[13] = &artistData{profile: &qqmusic.ArtistProfile{Artist: qqmusic.Artist{ID: 13, Name: "丙"}, Songs: []qqmusic.Track{song}}}
	a.open(route{page: pageArtist, id: 13})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	// Its name, at the start of the column it fills.
	r, ok := tt.Find("迷跡波")
	if !ok {
		t.Fatal("no album")
	}
	tt.ClickAt(ui.Point{X: r.X + 8, Y: r.Y + r.H/2})
	tt.Frame()
	if a.route != (route{page: pageAlbum, id: 8}) || a.pl.Current() != nil {
		t.Fatalf("opened %+v, playing %+v", a.route, a.pl.Current())
	}
}

// catalogApp is an app with an artist, album and user loaded, and
// searches for each kind, to look at.
func catalogApp() *app {
	a := newTestApp()
	a.settings = defaultSettings()
	day := time.Date(2026, 10, 1, 20, 0, 0, 0, time.Local).UnixMilli()
	band := qqmusic.Artist{ID: 7, Name: "MyGO!!!!!"}
	al := qqmusic.Album{ID: 8, Name: "迷跡波"}
	var songs []qqmusic.Track
	for i, name := range []string{"春日影", "迷星叫", "壱雫空", "碧天伴走", "音一会", "栞"} {
		songs = append(songs, qqmusic.Track{ID: int64(i + 1), Name: name, Artists: []qqmusic.Artist{band}, Album: al, Duration: int64(210000 + 16000*i)})
	}
	var albums []qqmusic.AlbumProfile
	for i, name := range []string{"迷跡波", "跡暖空", "壱雫空", "音一会", "迷星叫", "焚音打"} {
		albums = append(albums, qqmusic.AlbumProfile{Album: qqmusic.Album{ID: int64(20 + i), Name: name}, Artists: []qqmusic.Artist{band}, PublishTime: day})
	}
	a.artists[7] = &artistData{
		profile: &qqmusic.ArtistProfile{Artist: band, Alias: []string{"マイゴ"}, MusicSize: 38, AlbumSize: 9, BriefDesc: "迷いながらでも、前へ。", AccountID: 70, Songs: songs},
		albums:  albums, albumsPage: paged{loaded: true},
		events: []qqmusic.Event{
			{ID: 1, Time: day, User: qqmusic.User{Nickname: "MyGO!!!!!"}, Content: qqmusic.EventContent{Msg: "新专辑《迷跡波》上线了！", Album: &albums[0]}},
			{ID: 2, Time: day - 86400000, User: qqmusic.User{Nickname: "MyGO!!!!!"}, Content: qqmusic.EventContent{Msg: "谢谢大家来看演出", Forwarded: "听歌的人：现场太好了"}},
		},
		eventsPage: paged{loaded: true},
	}
	a.albums[8] = &albumData{album: &qqmusic.AlbumProfile{Album: al, Artists: []qqmusic.Artist{band}, PublishTime: day, Description: "MyGO!!!!! 的第一张专辑。", Songs: songs}}
	user := qqmusic.User{UserID: 9, Nickname: "听歌的人", Signature: "在音乐里，寻找同路的人。", Follows: 12, Followeds: 24}
	a.users[9] = &userData{user: &user, playlists: []qqmusic.Playlist{{ID: 30, Name: "通勤路上", TrackCount: 40}, {ID: 31, Name: "睡前", TrackCount: 12}}}
	for _, res := range []struct {
		kind qqmusic.SearchType
		res  qqmusic.SearchResult
	}{
		{qqmusic.SearchSongs, qqmusic.SearchResult{Songs: songs, Total: 38}},
		{qqmusic.SearchArtists, qqmusic.SearchResult{Artists: []qqmusic.ArtistProfile{*a.artists[7].profile, {Artist: qqmusic.Artist{ID: 10, Name: "Ave Mujica"}}}, Total: 2}},
		{qqmusic.SearchAlbums, qqmusic.SearchResult{Albums: albums, Total: 6}},
		{qqmusic.SearchPlaylists, qqmusic.SearchResult{Playlists: []qqmusic.Playlist{
			{ID: 501, Name: "MyGO!!!!! 全曲循环收藏", PlayCount: 480000, TrackCount: 38},
			{ID: 502, Name: "邦邦乐队燃向摇滚精选", PlayCount: 1120000, TrackCount: 52},
			{ID: 503, Name: "雨夜情绪向日系乐队", PlayCount: 290000, TrackCount: 24},
			{ID: 504, Name: "BanG Dream! 动画插曲合集", PlayCount: 850000, TrackCount: 44},
		}, NextPage: -1}},
		{qqmusic.SearchUsers, qqmusic.SearchResult{Users: []qqmusic.User{user, {UserID: 10, Nickname: "夏日来信"}}, Total: 2}},
	} {
		a.searches[route{page: pageSearch, query: "MyGO", kind: res.kind}] = &searchData{res: res.res, page: paged{loaded: true}}
	}
	a.searches[route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}].smart = &qqmusic.Suggestions{Artists: []qqmusic.Artist{{ID: 7, Name: "MyGO"}}, Albums: albums}
	a.hotSearches = hotSearchState{
		items: []qqmusic.HotSearchItem{
			{Query: "发如雪", Description: "正在热搜"},
			{Query: "隔岸", Description: "正在热搜"},
			{Query: "天龙八部之宿敌", Description: "正在热搜"},
			{Query: "燃 容祖儿", Description: "新歌"},
			{Query: "泪海", Description: "正在热搜"},
			{Query: "春日影", Description: "正在热搜"},
			{Query: "迷星叫", Description: "正在热搜"},
			{Query: "晴天", Description: "正在热搜"},
		},
		loaded: true,
		at:     time.Now(),
	}
	return a
}

// catalogScenes are the pages of catalogApp.
var catalogScenes = []struct {
	name string
	r    route
	tab  int
}{
	{"search-songs", route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}, 0},
	{"search-overview", route{page: pageSearch, query: "MyGO"}, 0},
	{"search-history", route{page: pageSearch}, 0},
	{"search-mine", route{page: pageSearch, query: "MyGO", kind: searchMine}, 0},
	{"search-artists", route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchArtists}, 0},
	{"search-albums", route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchAlbums}, 0},
	{"search-playlists", route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchPlaylists}, 0},
	{"search-users", route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchUsers}, 0},
	{"artist", route{page: pageArtist, id: 7}, artistHot},
	{"artist-albums", route{page: pageArtist, id: 7}, artistAlbums},
	{"artist-events", route{page: pageArtist, id: 7}, artistEvents},
	{"album", route{page: pageAlbum, id: 8}, 0},
	{"user", route{page: pageUser, id: 9}, 0},
}

// With NM_FRAMES set, saves search, artist, album and user pages in both themes.
func TestCatalogFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, s := range catalogScenes {
		t.Run(s.name, func(t *testing.T) {
			for _, dark := range []bool{false, true} {
				a := catalogApp()
				a.settings.SearchHistory = []string{"MyGO", "迷跡波", "春日影"}
				if s.r.kind == searchMine {
					a.profile = &qqmusic.Profile{UserID: 1, Nickname: "灯"}
					a.mine = []qqmusic.Playlist{{ID: 10, Name: "深夜循环"}, {ID: 11, Name: "练习曲"}}
					songs := a.artists[7].profile.Songs
					a.playlists[10] = &qqmusic.Playlist{ID: 10, Name: "深夜循环", Tracks: songs[:4]}
					a.playlists[11] = &qqmusic.Playlist{ID: 11, Name: "练习曲", Tracks: songs[2:]}
				}
				a.artistTab = s.tab
				a.open(s.r)
				tt := ui.NewTester(a.view, 1200, 800)
				tt.SetDark(dark)
				tt.Advance(time.Second)
				tt.Frame()
				name := s.name
				if dark {
					name += "-dark"
				}
				f, _ := os.Create(filepath.Join(dir, "catalog-"+name+".png"))
				png.Encode(f, tt.Image())
				f.Close()
			}
		})
	}
}

// Search, artist, album and user pages ask for no frames once shown.
func TestCatalogFrameBudget(t *testing.T) {
	for _, s := range catalogScenes {
		a := catalogApp()
		a.artistTab = s.tab
		a.open(s.r)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Advance(time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Errorf("%s asks for frames while idle", s.name)
		}
	}
}

// Each artist's name opens their page: from Now Playing, which closes, and
// from a song's row, which doesn't play the song as the row's click would.
func TestArtistNameOpensTheirPage(t *testing.T) {
	artistDetail = func(int64) (*qqmusic.ArtistProfile, error) { return nil, errors.New("offline") }
	defer func() { artistDetail = qqmusic.ArtistDetail }()
	a := newTestApp()
	a.settings = defaultSettings()
	duet := qqmusic.Track{ID: 1, Name: "广寒宫", Artists: []qqmusic.Artist{{ID: 11, Name: "甲"}, {ID: 12, Name: "乙"}}, Duration: 200000}
	a.pl.Cue([]qqmusic.Track{duet})
	a.pl.SetLyrics(nil)
	a.artists[12] = &artistData{profile: &qqmusic.ArtistProfile{
		Artist: qqmusic.Artist{ID: 12, Name: "乙"},
		Songs:  []qqmusic.Track{{ID: 2, Name: "起风了", Artists: []qqmusic.Artist{{ID: 13, Name: "丙"}}, Duration: 200000}},
	}}
	tt := ui.NewTester(a.view, 1200, 800)
	a.nowPlaying = true
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	// The second of two artists credited.
	if err := tt.Click("乙"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nowPlaying || a.route != (route{page: pageArtist, id: 12}) {
		t.Fatalf("after the click: Now Playing open %v, page %+v", a.nowPlaying, a.route)
	}

	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("丙"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{page: pageArtist, id: 13}) {
		t.Fatalf("a row's artist opened %+v", a.route)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != duet.ID {
		t.Errorf("a click on a row's artist played %+v", cur)
	}

	// Back goes to the artist before.
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.route.id != 12 {
		t.Errorf("back went to %+v", a.route)
	}
}

// 最新 lists an artist's newest songs, asked of NetEase once, and a click
// on one plays the list shown.
func TestArtistSongsByLatest(t *testing.T) {
	asked := make(chan int64, 4)
	artistLatestSongs = func(id int64, _ int) ([]qqmusic.Track, error) { asked <- id; return nil, errors.New("offline") }
	defer func() { artistLatestSongs = qqmusic.ArtistLatestSongs }()
	a := newTestApp()
	a.settings = defaultSettings()
	song := func(id int64, name string) qqmusic.Track {
		return qqmusic.Track{ID: id, Name: name, Artists: []qqmusic.Artist{{ID: 12, Name: "乙"}}, Duration: 200000}
	}
	d := &artistData{profile: &qqmusic.ArtistProfile{Artist: qqmusic.Artist{ID: 12, Name: "乙"}, Songs: []qqmusic.Track{song(1, "老歌")}}}
	a.artists[12] = d
	a.open(route{page: pageArtist, id: 12})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.Click("最新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case id := <-asked:
		if id != 12 {
			t.Fatalf("asked for the songs of %d", id)
		}
	case <-time.After(time.Second):
		t.Fatal("the newest songs weren't asked for")
	}
	// As the answer lands, which post drops without a window.
	d.latest, d.latestLoading = []qqmusic.Track{song(2, "新歌"), song(3, "更新的歌")}, false
	a.refreshView()
	tt.Frame()
	if err := tt.Click("新歌"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cur := a.pl.Current(); cur == nil || cur.ID != 2 || len(a.pl.Queue()) != 2 {
		t.Fatalf("playing %+v of %d", cur, len(a.pl.Queue()))
	}

	// Back and forth, the songs loaded stay.
	tt.Click("热门")
	tt.Frame()
	tt.Click("最新")
	tt.Frame()
	if len(asked) > 0 {
		t.Error("the newest songs were asked for again")
	}
}

// Switching artist tabs keeps the segmented capsule sliding after the page rebuilds.
func TestArtistTabsKeepSegmentedSlide(t *testing.T) {
	a := catalogApp()
	a.open(route{page: pageArtist, id: 7})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("专辑"); err != nil {
		t.Fatal(err)
	}
	if a.artistTab != artistAlbums {
		t.Fatalf("artist tab = %d, want albums", a.artistTab)
	}
	slide := a.segmentSlides[segmentArtist]
	if slide == nil || !slide.pending || slide.to != artistAlbums || slide.from >= float32(artistAlbums) {
		t.Fatalf("artist segmented selection did not keep sliding: %+v", slide)
	}
	if !tt.Animating() {
		t.Fatal("artist segmented selection snapped instead of sliding")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatal("artist segmented slide did not settle")
	}
}

// The count on the comments' tab holds the last song's while the next
// one's loads, for it to roll from one to the other, and goes once the
// next song turns out to have none.
func TestCommentCountHoldsWhileLoading(t *testing.T) {
	a, tt, _ := coverApp(t)
	a.comments = commentState{track: 2, loaded: true, total: 128}
	a.refreshView()
	tt.Frame()
	a.pl.Next()
	a.comments = commentState{track: 3, loading: true}
	a.refreshView()
	tt.Frame()
	if _, ok := tt.Find("评论 128"); !ok {
		t.Fatal("the count went as the next song's loads")
	}
	a.comments.loading, a.comments.loaded, a.comments.total = false, true, 96
	a.refreshView()
	tt.Frame()
	if _, ok := tt.Find("评论 96"); !ok {
		t.Error("the count did not change once loaded")
	}
	a.pl.Next()
	a.comments = commentState{track: 1, loaded: true}
	a.refreshView()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("评论"); !ok {
		t.Error("a song without comments shows a count")
	}
}
