package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func playlistFavoriteTestApp() *app {
	a := editTestApp()
	rec := qqmusic.Playlist{
		ID:         30,
		Name:       "推荐歌单",
		CoverURL:   "https://example.com/30.jpg",
		TrackCount: 2,
		Tracks:     a.playlists[10].Tracks,
	}
	rec.Creator.Nickname = "推荐君"
	rec.Creator.UserID = 99
	a.playlists[rec.ID] = &rec
	a.route = route{page: pagePlaylist, id: rec.ID}
	return a
}

// A non-owned playlist's detail heart saves and unsaves it, updates the saved list and ignores a second click while writing.
func TestPlaylistFavoriteDetail(t *testing.T) {
	oldFav, oldUnfav := favoritePlaylist, unfavoritePlaylist
	t.Cleanup(func() { favoritePlaylist, unfavoritePlaylist = oldFav, oldUnfav })

	favCalls := make(chan int64, 2)
	unfavCalls := make(chan int64, 2)
	favoritePlaylist = func(id int64) error { favCalls <- id; return nil }
	unfavoritePlaylist = func(id int64) error { unfavCalls <- id; return nil }

	a := playlistFavoriteTestApp()
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if _, ok := tt.Find("收藏歌单"); !ok {
		t.Fatal("non-owned playlist detail has no favorite button")
	}
	if err := tt.Click("收藏歌单"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, favCalls, "favorite request"); id != 30 {
		t.Fatalf("favorited playlist %d, want 30", id)
	}
	// A second click while the request is in flight must not send another write.
	a.togglePlaylistFavorite(a.playlists[30])
	if len(favCalls) != 0 || len(unfavCalls) != 0 {
		t.Fatal("sent a second write while the first was pending")
	}
	wait(t, posted, "favorite result")()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	toastBounds(t, tt, "已收藏歌单")

	saved := a.savedPlaylist(30)
	if saved == nil || saved.Name != "推荐歌单" || saved.CoverURL != "https://example.com/30.jpg" || saved.TrackCount != 2 || saved.Creator.Nickname != "推荐君" || saved.Creator.UserID != 99 {
		t.Fatalf("saved playlist summary = %+v", saved)
	}
	if a.saved[0].ID != 30 {
		t.Fatalf("saved playlist was not prepended: %+v", a.saved)
	}
	if _, ok := tt.Find("取消收藏歌单"); !ok {
		t.Fatal("heart did not flip to collected after saving")
	}

	if err := tt.Click("取消收藏歌单"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, unfavCalls, "unfavorite request"); id != 30 {
		t.Fatalf("unfavorited playlist %d, want 30", id)
	}
	wait(t, posted, "unfavorite result")()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	toastBounds(t, tt, "已取消收藏")
	if a.savedPlaylist(30) != nil {
		t.Fatal("unfavorited playlist remained in the saved list")
	}
	if _, ok := tt.Find("收藏歌单"); !ok {
		t.Fatal("heart did not flip back to uncollected")
	}
}

// Failed playlist favorite writes report a toast and preserve the previous membership and heart state.
func TestPlaylistFavoriteFailurePreservesState(t *testing.T) {
	oldFav, oldUnfav := favoritePlaylist, unfavoritePlaylist
	t.Cleanup(func() { favoritePlaylist, unfavoritePlaylist = oldFav, oldUnfav })

	offline := errors.New("offline")
	a := playlistFavoriteTestApp()
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	favoritePlaylist = func(int64) error { return offline }
	unfavoritePlaylist = func(int64) error { return offline }

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("收藏歌单"); err != nil {
		t.Fatal(err)
	}
	wait(t, posted, "failed favorite result")()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	toastBounds(t, tt, "收藏歌单失败，请稍后再试")
	if a.savedPlaylist(30) != nil {
		t.Fatal("failed favorite changed the saved list")
	}
	if a.playlistFavoritePending(30) {
		t.Fatal("failed favorite left the request pending")
	}
	if _, ok := tt.Find("收藏歌单"); !ok {
		t.Fatal("failed favorite did not restore the uncollected heart")
	}

	// Start from a saved playlist to test a refused unfavorite.
	a.saved = append([]qqmusic.Playlist{{ID: 30, Name: "推荐歌单"}}, a.saved...)
	a.refreshView()
	tt.Frame()
	if err := tt.Click("取消收藏歌单"); err != nil {
		t.Fatal(err)
	}
	wait(t, posted, "failed unfavorite result")()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	toastBounds(t, tt, "取消收藏失败，请稍后再试")
	if a.savedPlaylist(30) == nil {
		t.Fatal("failed unfavorite lost the saved playlist")
	}
	if _, ok := tt.Find("取消收藏歌单"); !ok {
		t.Fatal("failed unfavorite did not restore the collected heart")
	}
}

// A favorite reply for a previous account must not change the new account's library or pending state.
func TestPlaylistFavoriteIgnoresPreviousAccount(t *testing.T) {
	oldFav := favoritePlaylist
	t.Cleanup(func() { favoritePlaylist = oldFav })
	release := make(chan struct{})
	favoritePlaylist = func(int64) error { <-release; return nil }

	a := playlistFavoriteTestApp()
	posted := make(chan func(), 4)
	a.postFn = func(fn func()) { posted <- fn }
	a.togglePlaylistFavorite(a.playlists[30])
	close(release)
	reply := wait(t, posted, "favorite reply")
	a.profile = &qqmusic.Profile{UserID: 2}
	a.playlistFavs = nil
	reply()
	if len(a.saved) != 1 || a.savedPlaylist(30) != nil || a.playlistFavoritePending(30) {
		t.Fatal("stale callback changed the new account's library or pending state")
	}
}

// Opening a playlist that is not in the saved list reads its real collection status and reconciles it.
func TestPlaylistFavoriteStatusReconcilesSaved(t *testing.T) {
	oldRead := readPlaylistFavorited
	t.Cleanup(func() { readPlaylistFavorited = oldRead })
	reads := make(chan int64, 2)
	readPlaylistFavorited = func(id int64) (bool, error) { reads <- id; return true, nil }

	a := playlistFavoriteTestApp()
	a.route = route{page: pageHome}
	posted := make(chan func(), 4)
	a.postFn = func(fn func()) { posted <- fn }
	a.open(route{page: pagePlaylist, id: 30})
	if id := wait(t, reads, "playlist favorite status"); id != 30 {
		t.Fatalf("read status for playlist %d, want 30", id)
	}
	wait(t, posted, "favorite status result")()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if a.playlistFavoritePending(30) {
		t.Fatal("playlist favorite status stayed pending after answer")
	}
	saved := a.savedPlaylist(30)
	if saved == nil || saved.Name != "推荐歌单" || saved.TrackCount != 2 || saved.Creator.Nickname != "推荐君" {
		t.Fatalf("reconciled saved playlist = %+v", saved)
	}
	if _, ok := tt.Find("取消收藏歌单"); !ok {
		t.Fatal("reconciled playlist did not show the collected heart")
	}
}

// Signed-out playlist details offer the empty heart and open login, while owned and liked playlists offer no favorite action.
func TestPlaylistFavoriteEligibility(t *testing.T) {
	oldQR := beginLoginQR
	beginLoginQR = func() (string, error) { return "", errors.New("offline") }
	t.Cleanup(func() { beginLoginQR = oldQR })

	a := playlistFavoriteTestApp()
	a.profile = nil
	a.mine, a.saved = nil, nil
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find("收藏歌单"); !ok {
		t.Fatal("signed-out playlist detail has no favorite button")
	}
	if err := tt.Click("收藏歌单"); err != nil {
		t.Fatal(err)
	}
	if !a.login.open {
		t.Fatal("signed-out favorite click did not open login")
	}

	owned := editTestApp()
	to := ui.NewTester(owned.view, 1200, 800)
	to.Frame()
	if _, ok := to.Find("收藏歌单"); ok {
		t.Fatal("owned playlist detail offered favorite")
	}
	if _, ok := to.Find("取消收藏歌单"); ok {
		t.Fatal("owned playlist detail offered favorite")
	}
	if _, ok := to.Find("更多"); !ok {
		t.Fatal("owned playlist detail lost its more menu")
	}

	liked := editTestApp()
	liked.playlists[5] = &qqmusic.Playlist{ID: 5, Name: "小明喜欢的音乐", Tracks: liked.playlists[10].Tracks}
	liked.route = route{page: pagePlaylist, id: 5}
	tl := ui.NewTester(liked.view, 1200, 800)
	tl.Frame()
	if _, ok := tl.Find("收藏歌单"); ok {
		t.Fatal("liked playlist detail offered favorite")
	}
}
