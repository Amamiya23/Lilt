package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The mobile Purchased Music page switches between album and song tabs without
// repeating its nav title, plays songs, refreshes from the title action, and
// disables refresh while signed out.
func TestMobilePurchasedPageActions(t *testing.T) {
	asked := fakePurchases(t)
	a := purchasedApp()
	a.mobile = true
	a.route = route{page: pagePurchased, tab: purchasedAlbums}

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	tt.Advance(time.Second)
	tt.Frame()

	titleCount := 0
	for _, text := range tt.Texts() {
		if text == "已购音乐" {
			titleCount++
		}
	}
	if titleCount != 1 {
		t.Fatalf("mobile purchased page showed %d title copies, want 1", titleCount)
	}
	if _, ok := tt.Find("1 张专辑"); !ok {
		t.Fatal("mobile purchased album count missing")
	}
	if _, ok := tt.Find("播放"); ok {
		t.Fatal("album tab showed play")
	}
	if _, ok := tt.Find("随机播放"); ok {
		t.Fatal("album tab showed song playback controls")
	}

	if err := tt.Click("单曲"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.route.tab != purchasedSongs {
		t.Fatalf("mobile purchased tab = %d, want songs", a.route.tab)
	}
	if _, ok := tt.Find("2 首单曲"); !ok {
		t.Fatal("mobile purchased song count missing")
	}
	if _, ok := tt.Find("播放"); !ok {
		t.Fatal("purchased song tab is missing play")
	}
	if _, ok := tt.Find("随机播放"); !ok {
		t.Fatal("purchased song tab is missing playback actions")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	if len(a.pl.Queue()) != 2 || a.pl.Current() == nil || a.pl.Current().ID != 1 {
		t.Fatalf("mobile purchased play: queue=%d current=%v", len(a.pl.Queue()), a.pl.Current())
	}
	if err := tt.Click("随机播放"); err != nil {
		t.Fatal(err)
	}
	if !a.pl.Shuffle() || len(a.pl.Queue()) != 2 {
		t.Fatalf("mobile purchased shuffle: shuffle=%v queue=%d", a.pl.Shuffle(), len(a.pl.Queue()))
	}

	if err := tt.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, asked, "mobile purchase refresh"); got != (purchaseRequest{purchasedSongs, 0}) {
		t.Fatalf("mobile purchase refresh request = %+v", got)
	}

	a.profile = nil
	a.refreshView()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	refresh, ok := tt.AccessNamed("刷新")
	if !ok || !refresh.Disabled {
		t.Fatalf("signed-out refresh = %+v, present=%v", refresh, ok)
	}
	if !tt.HasText("登录后查看已购音乐") {
		t.Fatal("signed-out purchased prompt missing")
	}
}
