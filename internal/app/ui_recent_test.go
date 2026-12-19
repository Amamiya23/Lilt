package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The desktop sidebar opens Recent Plays; its play, shuffle and clear actions
// drive the queue and empty state.
func TestRecentDesktopPageActions(t *testing.T) {
	a, _ := recentTestApp(t)
	stubPlayerLoads(a)
	a.route = route{page: pageHome}
	first := qqmusic.Track{ID: 1, Name: "最近第一首", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}
	second := qqmusic.Track{ID: 2, Name: "最近第二首", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}
	a.recordRecent(first)
	a.recordRecent(second)

	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("最近播放"); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pageRecent || a.root().page != pageRecent || len(a.history) != 0 {
		t.Fatalf("sidebar navigation: route %+v, history %+v", a.route, a.history)
	}
	tt.Frame()
	if _, ok := tt.Find("2 首歌曲"); !ok {
		t.Fatal("track count missing")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Shuffle() || len(a.pl.Queue()) != 2 || a.pl.Current() == nil || a.pl.Current().ID != second.ID {
		t.Fatalf("play: shuffle=%v queue=%d current=%v", a.pl.Shuffle(), len(a.pl.Queue()), a.pl.Current())
	}
	if err := tt.Click("随机播放"); err != nil {
		t.Fatal(err)
	}
	if !a.pl.Shuffle() || len(a.pl.Queue()) != 2 {
		t.Fatalf("shuffle: shuffle=%v queue=%d", a.pl.Shuffle(), len(a.pl.Queue()))
	}
	if err := tt.Click("清空历史"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.recent) != 0 {
		t.Fatalf("clear kept %d tracks", len(a.recent))
	}
	if _, ok := tt.Find("暂无最近播放"); !ok {
		t.Fatal("empty state missing")
	}
	a.recentWrites.wait()
}

// The mobile Recent Plays page plays rows and clears history, and its back
// header returns to the page it opened from.
func TestRecentMobilePageActions(t *testing.T) {
	a, _ := recentTestApp(t)
	stubPlayerLoads(a)
	a.mobile = true
	a.route = route{page: pageLibrary}
	first := qqmusic.Track{ID: 1, Name: "最近第一首", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}
	second := qqmusic.Track{ID: 2, Name: "最近第二首", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}
	a.recordRecent(first)
	a.recordRecent(second)
	a.open(route{page: pageRecent})

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("最近播放"); !ok {
		t.Fatal("mobile title missing")
	}
	if _, ok := tt.Find("2 首歌曲"); !ok {
		t.Fatal("mobile track count missing")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	if len(a.pl.Queue()) != 2 || a.pl.Current() == nil || a.pl.Current().ID != second.ID {
		t.Fatalf("mobile play: queue=%d current=%v", len(a.pl.Queue()), a.pl.Current())
	}
	tt.Frame()
	if err := tt.Click("最近第一首"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Current() == nil || a.pl.Current().ID != first.ID || len(a.pl.Queue()) != 2 {
		t.Fatalf("mobile row play: current=%v", a.pl.Current())
	}
	tt.Frame()
	if err := tt.Click("清空历史"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.recent) != 0 {
		t.Fatalf("clear kept %d tracks", len(a.recent))
	}
	if _, ok := tt.Find("暂无最近播放"); !ok {
		t.Fatal("mobile empty state missing")
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.route.page != pageLibrary || len(a.history) != 0 {
		t.Fatalf("back: route %+v, history %+v", a.route, a.history)
	}
	a.recentWrites.wait()
}
