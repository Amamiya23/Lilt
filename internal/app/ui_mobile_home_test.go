package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Decorative emoji and symbols are stripped from shelf headings before they are shown.
// Shelf titles strip emoji and replace nickname-based marketing copy while keeping contextual reasons.
func TestCleanShelfTitle(t *testing.T) {
	for _, tc := range []struct {
		in, nick, want string
	}{
		{"💎 值得红心的宝藏歌曲", "Amamiya", "值得红心的宝藏歌曲"},
		{"✨晚安歌单🌙", "Amamiya", "晚安歌单"},
		{"❤️ 收藏", "Amamiya", "收藏"},
		{"  纯文字推荐  ", "Amamiya", "纯文字推荐"},
		{"「Amamiya」，这是你的幸运好歌", "Amamiya", "猜你喜欢"},
		{"「Amamiya」，这是你的宝藏好歌💎", "Amamiya", "猜你喜欢"},
		{"这是你的专属好歌", "", "猜你喜欢"},
		{"听「马頔」的也在听", "Amamiya", "听马頔的也在听"},
		{"听「春日影」也会喜欢💗", "Amamiya", "听春日影也会喜欢"},
		{"听《春日影》的也会听", "Amamiya", "听《春日影》的也会听"},
		{"听陈奕迅的也会听", "Amamiya", "听陈奕迅的也会听"},
	} {
		if got := cleanShelfTitle(tc.in, tc.nick); got != tc.want {
			t.Fatalf("cleanShelfTitle(%q, %q) = %q, want %q", tc.in, tc.nick, got, tc.want)
		}
	}
}

// The home song shelf is a horizontal card strip above recommendations, and tapping a card plays that song.
func TestMobileHomeShelf(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	tracks := a.artists[7].profile.Songs[:5]
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "宝藏", Tracks: tracks}}}
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(100 + i), Name: name})
	}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)

	header, okHeader := tt.Find("宝藏")
	recommend, okRecommend := tt.Find("推荐歌单")
	if !okHeader || !okRecommend {
		t.Fatalf("missing headings: shelf %v, recommendations %v", okHeader, okRecommend)
	}
	if header.Y >= recommend.Y {
		t.Fatalf("shelf heading at y %.0f is not above 推荐歌单 at y %.0f", header.Y, recommend.Y)
	}
	first, okFirst := tt.Find(tracks[0].Name)
	second, okSecond := tt.Find(tracks[1].Name)
	if !okFirst || !okSecond {
		t.Fatalf("missing song cards: first %v, second %v", okFirst, okSecond)
	}
	if first.Y != second.Y || second.X <= first.X {
		t.Fatalf("songs are not one horizontal row: first %v, second %v", first, second)
	}
	if first.X > 100 || second.X >= 390 || first.Y >= recommend.Y {
		t.Fatalf("card strip layout: first %v, second %v, recommend %v", first, second, recommend)
	}
	if _, ok := tt.Find("歌曲操作"); ok {
		t.Fatal("card strip should not include row menu buttons")
	}
	if err := tt.Click(tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[1].ID {
		t.Fatalf("playing %+v, want song %s", cur, tracks[1].Name)
	}
	if !reflect.DeepEqual(a.pl.Queue(), tracks) {
		t.Fatal("playing a card did not queue the whole shelf in order")
	}
	playing := a.pl.Playing()
	if err := tt.Click(tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	if a.pl.Playing() == playing {
		t.Fatal("tapping the current song card did not toggle playback")
	}
}

// The second official song shelf sits below featured playlists and plays its own queue.
func TestMobileHomeSecondShelf(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	tracks := a.artists[7].profile.Songs
	first, second := tracks[:3], tracks[3:]
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{
		{Title: "第一组推荐", Tracks: first},
		{Title: "第二组推荐", Tracks: second},
	}}
	a.featured = []qqmusic.Playlist{{ID: 400, Name: "精选歌单卡片"}}
	tt := ui.NewTester(a.view, 390, 1400)
	defer tt.Close()
	tt.Advance(time.Second)

	firstHead, okFirst := tt.Find("第一组推荐")
	featured, okFeatured := tt.Find("精选歌单")
	secondHead, okSecond := tt.Find("第二组推荐")
	if !okFirst || !okFeatured || !okSecond {
		t.Fatalf("missing sections: first %v, featured %v, second %v", okFirst, okFeatured, okSecond)
	}
	if !(firstHead.Y < featured.Y && featured.Y < secondHead.Y) {
		t.Fatalf("shelf order: first %.0f, featured %.0f, second %.0f", firstHead.Y, featured.Y, secondHead.Y)
	}
	if err := tt.Click(second[1].Name); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != second[1].ID || !reflect.DeepEqual(a.pl.Queue(), second) {
		t.Fatalf("playing second shelf song: current %v, queue %v", cur, a.pl.Queue())
	}
}

// Pulling down at the top of mobile Home refreshes song shelves and the home catalog even when the cache is fresh.
func TestMobileHomePullToRefresh(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	now := time.Now()
	a.homeCache = homeCacheState{hydrated: true, uid: 1, featuredAt: now, chartsAt: now, dailyAt: now, playlistsAt: now, shelvesAt: now}

	oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves := homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves
	t.Cleanup(func() {
		homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves = oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves
	})
	requested := make(chan string, 8)
	homeFeatured = func(int) ([]qqmusic.Playlist, error) {
		requested <- "featured"
		return []qqmusic.Playlist{{ID: 501, Name: "刷新精选"}}, nil
	}
	homeCharts = func() ([]qqmusic.Playlist, error) {
		requested <- "charts"
		return []qqmusic.Playlist{{ID: 502, Name: "刷新榜单"}}, nil
	}
	homeDaily = func() ([]qqmusic.Track, time.Time, error) {
		requested <- "daily"
		return nil, time.Time{}, nil
	}
	homeRecommended = func() ([]qqmusic.Playlist, error) {
		requested <- "recommended"
		return []qqmusic.Playlist{{ID: 503, Name: "刷新推荐歌单"}}, nil
	}
	readSongShelves = func() ([]qqmusic.SongShelf, error) {
		requested <- "shelves"
		return []qqmusic.SongShelf{{Title: "刷新歌曲推荐", Tracks: []qqmusic.Track{{ID: 504, Name: "刷新歌曲"}}}}, nil
	}
	posts := make(chan func(), 16)
	a.postFn = func(fn func()) { posts <- fn }

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	a.refreshMobileHome()
	a.refreshView()
	tt.Frame()
	if !a.mobileRefreshing {
		t.Fatal("mobile home refresh did not start")
	}
	seen := map[string]bool{}
	for range 4 {
		seen[wait(t, requested, "mobile home refresh request")] = true
	}
	for _, name := range []string{"featured", "charts", "recommended", "shelves"} {
		if !seen[name] {
			t.Fatalf("pull-to-refresh missed %q: %v", name, seen)
		}
	}
	if seen["daily"] {
		t.Fatal("pull-to-refresh refetched daily songs")
	}
	if a.recPlaylists[0].Name != "春日来信" || a.songShelves.shelves[0].Title != "值得红心的宝藏歌曲" {
		t.Fatal("refresh cleared visible content while loading")
	}
	for range 4 {
		wait(t, posts, "mobile home refresh answer")()
	}
	tt.Frame()
	if a.mobileRefreshing || a.recPlaylists[0].Name != "刷新推荐歌单" || a.charts[0].Name != "刷新榜单" ||
		a.featured[0].Name != "刷新精选" || a.songShelves.shelves[0].Title != "刷新歌曲推荐" {
		t.Fatalf("refresh did not settle with fresh content: refreshing=%v rec=%q charts=%q featured=%q shelves=%q",
			a.mobileRefreshing, a.recPlaylists[0].Name, a.charts[0].Name, a.featured[0].Name, a.songShelves.shelves[0].Title)
	}
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if tt.Stats().Frames != before {
		t.Fatal("idle home kept painting after refresh")
	}
}

// Today’s recommendations form one horizontal strip of up to eight cards that open their playlists.
func TestMobileHomeRecommendations(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"} {
		pl := qqmusic.Playlist{ID: int64(i + 1), Name: name, CoverURL: name}
		if i == 0 {
			pl.PlayCount = 32000
		}
		a.recPlaylists = append(a.recPlaylists, pl)
	}
	for i, name := range []string{"推荐一", "推荐二", "推荐三", "推荐四", "推荐五", "推荐六"} {
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(300 + i), Name: name})
	}
	a.playlists[1] = &qqmusic.Playlist{ID: 1, Name: "A"}
	tt := ui.NewTester(a.view, 390, 520)
	var pts [8]ui.Point
	for i, pl := range a.recPlaylists {
		r, ok := tt.Find(pl.Name)
		if ok != (i < 8) {
			t.Fatalf("card %d visible %v", i, ok)
		}
		if ok {
			pts[i] = r.Center()
		}
	}
	for i := 1; i < 8; i++ {
		if pts[i].Y != pts[0].Y || pts[i].X <= pts[i-1].X {
			t.Fatalf("strip %v", pts)
		}
	}
	if pts[0].X > 100 || pts[3].X < 390 {
		t.Fatalf("strip cards are not one horizontal row: %v", pts[:4])
	}
	if !tt.HasText("3万") {
		t.Fatal("home playlist card did not show its play count")
	}
	r, _ := tt.Find("A")
	p := r.Center()
	tt.FingerDown(p)
	for range 4 {
		p.Y -= 25
		tt.FingerMove(p)
	}
	tt.FingerUp(p)
	tt.Advance(time.Second)
	after, _ := tt.Find("A")
	if after.Y >= r.Y {
		t.Fatal("recommendation strip blocked vertical scrolling")
	}
	if err := tt.Click("A"); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pagePlaylist || a.route.id != 1 {
		t.Fatalf("recommendation card opened %v", a.route)
	}
}

// Holding a recommended song opens its action sheet without starting playback.
func TestMobileHomeShelfLongPressMenu(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	tracks := a.artists[7].profile.Songs[:5]
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "宝藏", Tracks: tracks}}}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)

	r, ok := tt.Find(tracks[0].Name)
	if !ok {
		t.Fatal("recommended song card missing")
	}
	p := r.Center()
	tt.FingerDown(p)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(p)
	tt.Frame()
	if a.songSheet.Peek() == nil || a.songSheet.Peek().ID != tracks[0].ID {
		t.Fatal("long press did not open the song sheet")
	}
	if a.pl.Current() != nil {
		t.Fatal("long press started playback")
	}
}

// The mobile daily hero plays the day's queue without navigating, and the card itself opens the daily page.
func TestMobileHomeDailyHero(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	a.daily = a.artists[7].profile.Songs
	tt := ui.NewTester(a.view, 390, 844)
	if err := tt.Click("播放"); err != nil {
		t.Fatalf("play: %v", err)
	}
	if a.route.page != pageHome {
		t.Fatalf("daily play navigated to %v", a.route)
	}
	if ours, _ := a.dailyPlaying(); !ours {
		t.Fatal("daily play did not start the day's queue")
	}
	if err := tt.Click("每日推荐"); err != nil {
		t.Fatalf("open daily: %v", err)
	}
	if a.route.page != pageDaily {
		t.Fatalf("daily card opened %v", a.route)
	}
}

// The mobile Radio card starts FM, resumes paused FM, and opens Now Playing while FM plays.
func TestMobileHomeRadioCard(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	a.daily = a.artists[7].profile.Songs
	tracks := a.artists[7].profile.Songs[:3]
	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldFM := personalFM
	personalFM = func(string, bool) ([]qqmusic.Track, error) { return tracks, nil }
	defer func() { personalFM = oldFM }()
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()

	daily, okDaily := tt.Find("每日推荐")
	radio, okRadio := tt.Find("电台")
	if !okDaily || !okRadio || radio.X <= daily.X || radio.X >= 390 || radio.H != mobileHeroHeight || daily.H != mobileHeroHeight {
		t.Fatalf("hero strip layout: daily %v %v, radio %v %v", daily, okDaily, radio, okRadio)
	}
	if !tt.HasText("听见更多好音乐") {
		t.Fatal("idle radio card missing subtitle")
	}
	clickRadio := func() {
		t.Helper()
		r, ok := tt.Find("电台")
		if !ok {
			t.Fatal("missing radio card")
		}
		tt.ClickAt(ui.Point{X: r.X + 44, Y: r.Y + r.H/2})
	}

	clickRadio()
	if a.radioStarting() != fmRadio(qqmusic.FMDefault) {
		t.Fatalf("radio card did not start FM: %q", a.radioStarting())
	}
	if !tt.HasText("正在调频…") {
		t.Fatal("radio card did not show tuning state")
	}
	wait(t, posts, "FM feed")()
	tt.Frame()
	if a.pl.Radio() != fmRadio(qqmusic.FMDefault) || a.pl.Current() == nil {
		t.Fatalf("FM did not start: radio %q, current %v", a.pl.Radio(), a.pl.Current())
	}
	tr := a.pl.Current()
	if want := tr.Name + " · " + tr.ArtistNames(); !tt.HasText(want) {
		t.Fatalf("playing radio card missing %q", want)
	}

	if a.pl.Playing() {
		a.pl.TogglePlay()
	}
	a.refreshView()
	tt.Frame()
	if a.pl.Playing() {
		t.Fatal("FM did not pause")
	}
	clickRadio()
	if !a.pl.Playing() {
		t.Fatal("clicking paused radio card did not resume FM")
	}
	if a.nowPlaying {
		t.Fatal("resuming FM opened Now Playing")
	}
	clickRadio()
	if !a.nowPlaying {
		t.Fatal("clicking playing radio card did not open Now Playing")
	}
}

// Opening the mode picker must not resume the card's paused radio, and selecting a scene replaces its queue.
func TestMobileHomeRadioMode(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1}
	tracks := a.artists[7].profile.Songs
	a.daily = tracks
	a.pl.Cue(tracks[:3])
	a.pl.AttachRadio(fmRadio(qqmusic.FMDefault), func(func([]qqmusic.Track)) {})
	scene := qqmusic.FMScene{Mode: "6097", Name: "国风"}
	oldScenes := fetchFMScenes
	defer func() { fetchFMScenes = oldScenes }()
	fetchFMScenes = func() (*qqmusic.FMSceneList, error) {
		group := qqmusic.FMGroup{Title: "音乐风格", Scenes: []qqmusic.FMScene{scene}}
		return &qqmusic.FMSceneList{Groups: []qqmusic.FMGroup{group}}, nil
	}
	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldFM := personalFM
	personalFM = func(mode string, refill bool) ([]qqmusic.Track, error) {
		if mode != scene.Mode || refill {
			t.Errorf("unexpected FM request: mode=%q refill=%v", mode, refill)
		}
		return tracks[3:], nil
	}
	defer func() { personalFM = oldFM }()
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	picker, ok := tt.Find("切换电台模式")
	if !ok || picker.Center().X >= 390 {
		t.Fatalf("mode picker is out of reach on the initial strip: %v", picker)
	}
	tt.FingerDown(picker.Center())
	tt.FingerUp(picker.Center())
	tt.Advance(time.Second)
	if !a.fmSheetOpen || a.pl.Playing() || a.radioStarting() != "" || a.nowPlaying {
		t.Fatalf("opening picker affected playback: open=%v playing=%v starting=%q player=%v", a.fmSheetOpen, a.pl.Playing(), a.radioStarting(), a.nowPlaying)
	}
	wait(t, posts, "FM picker")()
	tt.Frame()
	if err := tt.Click(scene.Name); err != nil {
		t.Fatal(err)
	}
	wait(t, posts, "FM scene")()
	tt.Advance(time.Second)
	if a.fmSheetOpen || a.fmDisplayScene().Mode != scene.Mode || a.pl.Current() == nil || a.pl.Current().ID != tracks[3].ID {
		t.Fatalf("scene switch: open=%v radio=%q track=%v", a.fmSheetOpen, a.pl.Radio(), a.pl.Current())
	}
}

// Tapping the mobile radio card's play/pause button used to trigger a full page rebuild and snap the hero strip back to the start.
func TestMobileHomeRadioPlayToggleKeepsStripScroll(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1}
	tracks := a.artists[7].profile.Songs
	a.daily = tracks
	a.pl.Cue(tracks[:3])
	a.pl.AttachRadio(fmRadio(qqmusic.FMDefault), func(func([]qqmusic.Track)) {})
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()

	before, ok := tt.Find("电台")
	if !ok {
		t.Fatal("missing radio card")
	}
	// Swipe the hero strip left so the radio card sits fully in view.
	y := before.Center().Y
	tt.FingerDown(ui.Point{X: 340, Y: y})
	tt.FingerMove(ui.Point{X: 120, Y: y})
	tt.FingerUp(ui.Point{X: 120, Y: y})
	tt.Advance(600 * time.Millisecond)

	scrolled, ok := tt.Find("电台")
	if !ok || scrolled.X >= before.X-40 {
		t.Fatalf("hero strip did not scroll to radio card: before=%v after=%v", before, scrolled)
	}
	playBtn, ok := tt.Find("播放电台")
	if !ok {
		t.Fatal("missing radio play button")
	}
	pagesBefore := a.pageChanges
	tt.FingerDown(playBtn.Center())
	tt.FingerUp(playBtn.Center())
	tt.Advance(200 * time.Millisecond)

	after, ok := tt.Find("电台")
	if !ok {
		t.Fatal("missing radio card after play toggle")
	}
	if a.pageChanges != pagesBefore {
		t.Fatalf("radio play toggle rebuilt mobile home page: pageChanges %d -> %d", pagesBefore, a.pageChanges)
	}
	if abs32(after.X-scrolled.X) > 1 {
		t.Fatalf("hero strip jumped after tapping play: X %.1f -> %.1f", scrolled.X, after.X)
	}
	if !a.pl.Playing() || a.nowPlaying {
		t.Fatalf("unexpected playback state after toggle: playing=%v nowPlaying=%v", a.pl.Playing(), a.nowPlaying)
	}
}

// A listener can leave the home chart strip, open all charts and return to home.
func TestMobileChartNavigation(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.charts = []qqmusic.Playlist{
		{ID: 1, Name: "新歌榜"}, {ID: 2, Name: "热歌榜"}, {ID: 3, Name: "飙升榜"},
		{ID: 4, Name: "流行指数榜"}, {ID: 5, Name: "摇滚榜"},
	}
	a.playlists[3] = &qqmusic.Playlist{ID: 3, Name: "飙升榜"}
	tt := ui.NewTester(a.view, 390, 844)
	if _, ok := tt.Find("摇滚榜"); ok {
		t.Fatal("home chart strip rendered more than four charts")
	}
	riser, okRiser := tt.Find("飙升榜")
	hot, okHot := tt.Find("热歌榜")
	if !okRiser || !okHot || riser.Y != hot.Y || riser.X >= hot.X {
		t.Fatalf("chart strip order: riser %v %v, hot %v %v", riser, okRiser, hot, okHot)
	}
	if err := tt.Click("飙升榜"); err != nil || a.route.page != pagePlaylist || a.route.id != 3 {
		t.Fatalf("open chart: %v, route %v", err, a.route)
	}
	if err := tt.Click("返回"); err != nil || a.route.page != pageHome {
		t.Fatalf("return from chart: %v, route %v", err, a.route)
	}
	if err := tt.Click("全部榜单"); err != nil || a.route.page != pageCharts {
		t.Fatalf("open charts: %v, route %v", err, a.route)
	}
	if err := tt.Click("返回"); err != nil || a.route.page != pageHome {
		t.Fatalf("return: %v, route %v", err, a.route)
	}
}
