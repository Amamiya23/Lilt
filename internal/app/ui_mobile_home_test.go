package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The home shelf pages in place without playing songs or stealing vertical scrolling.
func TestMobileHomeShelf(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1}
	tracks := a.artists[7].profile.Songs[:5]
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "宝藏", Tracks: tracks}}}
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(i + 1), Name: name})
	}
	tt := ui.NewTester(a.view, 390, 520)
	check := func(first int) {
		t.Helper()
		tt.Advance(time.Second)
		for i, tr := range tracks {
			if _, ok := tt.Find(tr.Name); ok != (i >= first && i < first+3) {
				t.Fatalf("first %d, %s visible %v", first, tr.Name, ok)
			}
		}
		if a.route.page != pageHome || a.pl.Current() != nil || a.songSheet.Peek() != nil {
			t.Fatal("paging navigated or activated a song")
		}
	}
	check(0)
	prev, next := "上一组歌曲：宝藏", "下一组歌曲：宝藏"
	tap := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal(label)
		}
		tt.FingerDown(r.Center())
		tt.FingerUp(r.Center())
	}
	tap(prev)
	check(0)
	tap(next)
	check(2)
	tap(next)
	check(2)
	tap(prev)
	check(0)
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
	tap("歌曲操作")
	if a.songSheet.Peek() != &tracks[2] {
		t.Fatal("menu should target the first track of the new page")
	}
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	check(2)
	tt.SetReduceMotion(true)
	drag(104, 0)
	if _, ok := tt.Find(tracks[4].Name); ok {
		t.Fatal("reduced motion left the outgoing page mounted")
	}
	check(0)
	r, _ := tt.Find(tracks[0].Name)
	drag(2, -100)
	tt.Advance(time.Second)
	after, _ := tt.Find(tracks[0].Name)
	if after.Y >= r.Y {
		t.Fatal("shelf blocked home scrolling")
	}
	check(0)
}

// Today’s recommendations fill two rows of three and stop at six cards.
func TestMobileHomeRecommendations(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(i + 1), Name: name})
	}
	tt := ui.NewTester(a.view, 390, 844)
	var pts [6]ui.Point
	for i, pl := range a.recPlaylists {
		r, ok := tt.Find(pl.Name)
		if ok != (i < 6) {
			t.Fatalf("card %d visible %v", i, ok)
		}
		if ok {
			pts[i] = r.Center()
		}
	}
	for i := range 3 {
		if pts[i].X != pts[i+3].X || pts[i].Y != pts[0].Y || pts[i+3].Y != pts[3].Y || pts[i].Y >= pts[i+3].Y || i > 0 && pts[i].X <= pts[i-1].X {
			t.Fatalf("grid %v", pts)
		}
	}
}

// A listener can leave the home preview, open all charts and return to home.
func TestMobileChartNavigation(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.charts = []qqmusic.Playlist{{ID: 1, Name: "新歌榜"}, {ID: 2, Name: "热歌榜"}, {ID: 3, Name: "飙升榜"}}
	tt := ui.NewTester(a.view, 390, 844)
	if err := tt.Click("全部榜单"); err != nil || a.route.page != pageCharts {
		t.Fatalf("open charts: %v, route %v", err, a.route)
	}
	if err := tt.Click("返回"); err != nil || a.route.page != pageHome {
		t.Fatalf("return: %v, route %v", err, a.route)
	}
}
