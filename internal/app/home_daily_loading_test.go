package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The mobile daily slot keeps the next section in place while account restore and daily loading replace the skeleton with the real card.
func TestMobileHomeDailyLoadingKeepsLayout(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)
	dailyTracks := func(a *app) []qqmusic.Track { return a.artists[7].profile.Songs }

	t.Run("restore with public cache", func(t *testing.T) {
		a := catalogApp()
		a.mobile = true
		a.homeLoading = true
		a.accountRestore = accountRestoreState{boot: true, loading: true}
		a.charts = []qqmusic.Playlist{{ID: 1, Name: "热歌榜"}}
		a.featured = []qqmusic.Playlist{{ID: 2, Name: "精选一"}}
		tt := ui.NewTesterWith(a.view, 390, 844, ui.TesterOptions{Now: now})
		defer tt.Close()

		before, ok := tt.Find("全部榜单")
		if !ok {
			t.Fatal("public cache section missing during account restore")
		}
		if _, ok := tt.Find("每日推荐"); ok {
			t.Fatal("daily card appeared before its songs were ready")
		}
		tt.ClickAt(ui.Point{X: 195, Y: before.Y - 72})
		tt.Frame()
		if a.route.page != pageHome {
			t.Fatal("daily skeleton reacted to a click")
		}

		a.accountRestore = accountRestoreState{}
		a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
		a.daily = dailyTracks(a)
		a.homeLoading = false
		a.refreshView()
		tt.Frame()

		after, ok := tt.Find("全部榜单")
		if !ok || after.Y != before.Y {
			t.Fatalf("next section moved from %.1f to %.1f when the daily card arrived", before.Y, after.Y)
		}
		card, ok := tt.Find("每日推荐")
		if !ok {
			t.Fatal("real daily card did not replace the skeleton")
		}
		if card.H != mobileHeroHeight {
			t.Fatalf("daily card height is %.1f, want %d", card.H, mobileHeroHeight)
		}
	})

	t.Run("signed in while other sections load", func(t *testing.T) {
		a := catalogApp()
		a.mobile = true
		a.profile = &qqmusic.Profile{UserID: 1}
		a.homeLoading = true
		a.featured = []qqmusic.Playlist{{ID: 2, Name: "精选一"}}
		a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{
			Title: "宝藏", Tracks: a.artists[7].profile.Songs[:3],
		}}}
		tt := ui.NewTesterWith(a.view, 390, 844, ui.TesterOptions{Now: now})
		defer tt.Close()

		before, ok := tt.Find("宝藏")
		if !ok {
			t.Fatal("section after the daily card is missing while loading")
		}
		if _, ok := tt.Find("每日推荐"); ok {
			t.Fatal("daily card appeared before its songs were ready")
		}

		a.daily = dailyTracks(a)
		a.refreshView()
		tt.Frame()

		after, ok := tt.Find("宝藏")
		if !ok || after.Y != before.Y {
			t.Fatalf("next section moved from %.1f to %.1f when cached songs arrived", before.Y, after.Y)
		}
		if _, ok := tt.Find("每日推荐"); !ok {
			t.Fatal("daily card was hidden while other sections were still loading")
		}
	})
}

// Mobile Daily placeholder disappears for confirmed guests and after an empty or failed signed-in load.
func TestMobileHomeDailyPlaceholderOnlyWhilePending(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)

	t.Run("confirmed guest", func(t *testing.T) {
		a := catalogApp()
		a.mobile = true
		a.homeLoading = true
		a.accountRestore = accountRestoreState{boot: true, loading: true}
		a.charts = []qqmusic.Playlist{{ID: 1, Name: "热歌榜"}}
		tt := ui.NewTesterWith(a.view, 390, 844, ui.TesterOptions{Now: now})
		defer tt.Close()

		pending, ok := tt.Find("全部榜单")
		if !ok {
			t.Fatal("section after the daily slot is missing while restoring")
		}
		a.accountRestore = accountRestoreState{}
		a.refreshView()
		tt.Frame()

		guest, ok := tt.Find("全部榜单")
		if !ok {
			t.Fatal("section after the daily slot disappeared for a guest")
		}
		if pending.Y-guest.Y != mobileHeroHeight {
			t.Fatalf("guest transition removed %.1f DIPs, want %d", pending.Y-guest.Y, mobileHeroHeight)
		}
		if _, ok := tt.Find("每日推荐"); ok {
			t.Fatal("guest saw a daily card")
		}
	})

	t.Run("finished without songs", func(t *testing.T) {
		a := catalogApp()
		a.mobile = true
		a.profile = &qqmusic.Profile{UserID: 1}
		a.homeLoading = true
		a.charts = []qqmusic.Playlist{{ID: 1, Name: "热歌榜"}}
		tt := ui.NewTesterWith(a.view, 390, 844, ui.TesterOptions{Now: now})
		defer tt.Close()

		pending, ok := tt.Find("全部榜单")
		if !ok {
			t.Fatal("section after the daily slot is missing while loading")
		}
		a.homeLoading = false
		a.homeErr = "无法连接 QQ 音乐，请检查网络"
		a.refreshView()
		tt.Frame()

		ended, ok := tt.Find("全部榜单")
		if !ok {
			t.Fatal("section after the daily slot disappeared after loading")
		}
		if pending.Y-ended.Y != mobileHeroHeight {
			t.Fatalf("empty or failed load removed %.1f DIPs, want %d", pending.Y-ended.Y, mobileHeroHeight)
		}
		if _, ok := tt.Find("每日推荐"); ok {
			t.Fatal("empty or failed load showed a daily card")
		}
	})
}

// Desktop home renders the daily card once in its slot without duplicating skeletons or hiding available songs.
func TestDesktopHomeDailySlot(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)

	t.Run("public cache stays in place through account restore", func(t *testing.T) {
		a := catalogApp()
		a.accountRestore = accountRestoreState{boot: true}
		a.homeLoading = true
		a.featured = []qqmusic.Playlist{{ID: 2, Name: "精选一"}}
		tt := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{Now: now})
		defer tt.Close()

		before, ok := tt.Find("精选歌单")
		if !ok {
			t.Fatal("public section missing during account restore")
		}
		// The guest login prompt used to appear briefly and push the section down.
		a.accountRestore = accountRestoreState{}
		a.profile = &qqmusic.Profile{UserID: 1}
		a.refreshView()
		tt.Frame()
		pending, ok := tt.Find("精选歌单")
		if !ok || pending.Y != before.Y {
			t.Fatalf("public section moved from %.1f to %.1f after account restore", before.Y, pending.Y)
		}

		a.daily = a.artists[7].profile.Songs
		a.refreshView()
		tt.Frame()

		after, ok := tt.Find("精选歌单")
		if !ok || after.Y != before.Y {
			t.Fatalf("next section moved from %.1f to %.1f when the daily card arrived", before.Y, after.Y)
		}
		card, ok := tt.Find("每日推荐")
		if !ok {
			t.Fatal("real daily card did not replace the skeleton")
		}
		if card.H != dailyHeight {
			t.Fatalf("daily card height is %.1f, want %d", card.H, dailyHeight)
		}
	})

	t.Run("public requests do not cover cached personal shelves", func(t *testing.T) {
		a := songShelfApp()
		a.homeAccount, a.profile = a.profile, nil
		a.featured, a.charts, a.daily, a.recPlaylists = nil, nil, nil, nil
		a.homeLoading = true
		tt := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{Now: now})
		defer tt.Close()
		label := a.songShelves.shelves[0].Tracks[0].Name
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal("public loading hid the cached personal shelf")
		}
		a.homeLoading = false
		a.homeErr = "offline"
		a.refreshView()
		tt.Frame()
		if after, ok := tt.Find(label); !ok || after.Y != before.Y {
			t.Fatal("failed public requests covered or moved the cached personal shelf")
		}
	})

	t.Run("available songs stay visible during full page load", func(t *testing.T) {
		a := catalogApp()
		a.profile = &qqmusic.Profile{UserID: 1}
		a.homeLoading = true
		a.daily = a.artists[7].profile.Songs
		tt := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{Now: now})
		defer tt.Close()

		card, ok := tt.Find("每日推荐")
		if !ok {
			t.Fatal("full page skeleton hid the ready daily card")
		}
		if card.H != dailyHeight {
			t.Fatalf("daily card height is %.1f, want %d", card.H, dailyHeight)
		}
	})
}
