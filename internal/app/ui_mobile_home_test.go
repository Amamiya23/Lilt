package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The home shelf pages in place with a peeking next column, without arrows or stealing vertical scrolling.
func TestMobileHomeShelf(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1}
	tracks := a.artists[7].profile.Songs[:5]
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "宝藏", Tracks: tracks}}}
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(100 + i), Name: name})
	}
	tt := ui.NewTester(a.view, 390, 520)
	check := func(first int) {
		t.Helper()
		tt.Advance(time.Second)
		for i, tr := range tracks {
			r, ok := tt.Find(tr.Name)
			onPage := i >= first && i < first+3
			if onPage {
				if !ok {
					t.Fatalf("first %d, %s missing", first, tr.Name)
				}
				if r.X < 0 || r.X > 120 {
					t.Fatalf("first %d, %s at x %.0f, want the current column", first, tr.Name, r.X)
				}
			} else if ok && r.X > 0 && r.X < 300 {
				t.Fatalf("first %d, %s at x %.0f overlaps the current column", first, tr.Name, r.X)
			}
		}
		if a.route.page != pageHome || a.pl.Current() != nil || a.songSheet.Peek() != nil {
			t.Fatal("paging navigated or activated a song")
		}
	}
	check(0)
	for _, label := range []string{"上一组歌曲：宝藏", "下一组歌曲：宝藏"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("shelf still shows arrow %q", label)
		}
	}
	if peek, ok := tt.Find(tracks[3].Name); !ok || peek.X <= 300 || peek.X >= 390 {
		t.Fatalf("next column does not peek: %v, found %v", peek, ok)
	}
	drag := func(dx, dy float32) {
		t.Helper()
		r, _ := tt.Find(tracks[2].Name)
		p := r.Center()
		tt.FingerDown(p)
		for range 4 {
			p.X += dx / 4
			p.Y += dy / 4
			tt.FingerMove(p)
		}
		tt.FingerUp(p)
	}
	drag(-104, 2)
	check(2)
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if tt.Stats().Frames != before {
		t.Fatal("idle shelf kept painting")
	}
	if r, ok := tt.Find("歌曲操作"); !ok {
		t.Fatal("missing song menu")
	} else {
		tt.ClickAt(r.Center())
	}
	if a.songSheet.Peek() != &tracks[2] {
		t.Fatal("menu should target the first track of the new page")
	}
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	check(2)
	tt.SetReduceMotion(true)
	drag(104, 0)
	tt.Frame()
	if r, ok := tt.Find(tracks[0].Name); !ok || r.X > 120 {
		t.Fatalf("reduced motion did not settle at once: %v, %v", r, ok)
	}
	check(0)
	r, _ := tt.Find(tracks[2].Name)
	drag(2, -100)
	tt.Advance(time.Second)
	after, _ := tt.Find(tracks[2].Name)
	if after.Y >= r.Y {
		t.Fatal("shelf blocked home scrolling")
	}
	check(0)

	release := make(chan struct{})
	done := make(chan struct{}, 1)
	oldRead, oldPost := readSongShelves, a.postFn
	readSongShelves = func() ([]qqmusic.SongShelf, error) {
		<-release
		return a.songShelves.shelves, nil
	}
	a.postFn = func(fn func()) {
		fn()
		select {
		case done <- struct{}{}:
		default:
		}
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		readSongShelves, a.postFn = oldRead, oldPost
	}()
	if err := tt.Click("更换歌曲推荐"); err != nil {
		t.Fatal(err)
	}
	if !a.songShelves.loading {
		t.Fatal("refresh button did not start a new shelf request")
	}
	tt.Advance(time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("更新中…"); !ok {
		t.Fatal("refresh button did not show progress")
	}
	close(release)
	wait(t, done, "recommendation refresh")
	if a.songShelves.loading {
		t.Fatal("refresh did not finish")
	}
}

// Today’s recommendations form one horizontal strip of up to eight cards that open their playlists.
func TestMobileHomeRecommendations(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"} {
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(i + 1), Name: name, CoverURL: name})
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
