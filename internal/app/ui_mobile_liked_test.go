package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// On mobile the liked playlist shows only liked songs, without the desktop
// singles/albums segmented tab.
func TestMobileLikedPlaylistHidesAlbumsTab(t *testing.T) {
	a := likedAlbumsApp()
	a.mobile = true
	pl := a.playlists[7]
	pl.Tracks = []qqmusic.Track{{ID: 101, Name: "喜欢的单曲", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}}
	pl.TrackCount = len(pl.Tracks)
	a.route = route{page: pageLibrary}
	a.open(route{page: pagePlaylist, id: 7})

	tt := ui.NewTester(a.view, 390, 800)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("单曲"); ok {
		t.Fatal("mobile liked playlist showed the singles tab")
	}
	if _, ok := tt.Find("专辑"); ok {
		t.Fatal("mobile liked playlist showed the albums tab")
	}
	if _, ok := tt.Find("喜欢的单曲"); !ok {
		t.Fatal("liked song row missing")
	}
	if _, ok := tt.Find("播放全部"); !ok {
		t.Fatal("play action missing")
	}
	if _, ok := tt.Find("随机播放"); !ok {
		t.Fatal("shuffle action missing")
	}
}

// The mobile liked albums page loads through the shared liked album state,
// renders albums, refreshes from zero, and shows its empty state.
func TestMobileLikedAlbumsPageLoadsRendersAndRefreshes(t *testing.T) {
	old := readLikedAlbums
	defer func() { readLikedAlbums = old }()

	type request struct{ limit, offset int }
	asks := make(chan request, 8)
	first := qqmusic.AlbumProfile{Album: qqmusic.Album{ID: 8, MID: "album-8", Name: "迷跡波"}, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}
	second := qqmusic.AlbumProfile{Album: qqmusic.Album{ID: 9, MID: "album-9", Name: "春日影专辑"}, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}
	readLikedAlbums = func(limit, offset int) ([]qqmusic.AlbumProfile, bool, error) {
		asks <- request{limit, offset}
		if offset == 0 {
			return []qqmusic.AlbumProfile{first}, false, nil
		}
		return nil, false, nil
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 42, Nickname: "小明"}
	a.mine = []qqmusic.Playlist{{ID: 7, Name: "我喜欢", SpecialType: 5}}
	a.route = route{page: pageLibrary}
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }
	a.open(route{page: pageLikedAlbums})
	if got := wait(t, asks, "first liked albums page"); got.limit != likedAlbumsLimit || got.offset != 0 {
		t.Fatalf("first request = %+v", got)
	}

	tt := ui.NewTester(a.view, 390, 800)
	defer tt.Close()
	tt.Frame()
	if _, ok := tt.Find("收藏的专辑"); !ok {
		t.Fatal("mobile title missing")
	}
	if _, ok := tt.Find("正在加载专辑"); !ok {
		t.Fatal("loading state missing")
	}
	wait(t, posts, "first liked albums result")()
	tt.Frame()
	if _, ok := tt.Find("迷跡波"); !ok {
		t.Fatal("liked album not rendered")
	}
	if _, ok := tt.Find("1 张专辑"); !ok {
		t.Fatal("album count missing")
	}

	readLikedAlbums = func(limit, offset int) ([]qqmusic.AlbumProfile, bool, error) {
		asks <- request{limit, offset}
		if offset == 0 {
			return []qqmusic.AlbumProfile{second}, false, nil
		}
		return nil, false, nil
	}
	if err := tt.Click("刷新收藏专辑"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, asks, "refresh liked albums"); got.offset != 0 {
		t.Fatalf("refresh request = %+v", got)
	}
	wait(t, posts, "refresh liked albums result")()
	tt.Frame()
	if _, ok := tt.Find("春日影专辑"); !ok {
		t.Fatal("refreshed liked album not rendered")
	}

	readLikedAlbums = func(limit, offset int) ([]qqmusic.AlbumProfile, bool, error) {
		asks <- request{limit, offset}
		return nil, false, nil
	}
	if err := tt.Click("刷新收藏专辑"); err != nil {
		t.Fatal(err)
	}
	wait(t, asks, "empty liked albums refresh")
	wait(t, posts, "empty liked albums result")()
	tt.Frame()
	if _, ok := tt.Find("暂无收藏专辑"); !ok {
		t.Fatal("empty state missing")
	}
}
