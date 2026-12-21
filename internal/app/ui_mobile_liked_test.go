package app

import (
	"fmt"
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

// The mobile liked list locates a distant current song and hides the button once the row is visible.
func TestMobileLikedLocateCurrentTrack(t *testing.T) {
	a := likedAlbumsApp()
	a.mobile = true
	pl := a.playlists[7]
	tracks := make([]qqmusic.Track, 100)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(100 + i), Name: fmt.Sprintf("喜欢的单曲%02d", i+1), Duration: 200000}
	}
	pl.Tracks = tracks
	pl.TrackCount = len(tracks)
	a.route = route{page: pageLibrary}
	a.open(route{page: pagePlaylist, id: 7})
	a.pl.Cue([]qqmusic.Track{tracks[45], {ID: 999, Name: "下一首", Duration: 200000}})
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	state := &a.likedScroll.songs
	if first, last := state.Visible(); 46 >= first && 46 <= last {
		t.Fatalf("current track was already in the visible rows %d-%d", first, last)
	}
	locate, ok := tt.Find("定位当前歌曲")
	if !ok {
		t.Fatal("mobile liked list did not show the locate button")
	}
	home, ok := tt.Find("首页")
	if !ok {
		t.Fatal("bottom dock missing")
	}
	if locate.Y+locate.H > home.Y {
		t.Fatalf("locate button overlaps the dock: %v vs %v", locate, home)
	}
	if err := tt.Click("定位当前歌曲"); err != nil {
		t.Fatal(err)
	}
	prev := state.scroll.Y()
	var travel float32
	quiet := 0
	for range 90 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		y := state.scroll.Y()
		dy := y - prev
		if abs32(dy) <= 0.5 {
			quiet++
			continue
		}
		if quiet >= 6 && abs32(dy) > 1 {
			t.Fatalf("mobile locating settled then jumped %v px", dy)
		}
		quiet = 0
		if abs32(dy) > 1 {
			if travel == 0 {
				travel = dy
			} else if travel > 0 && dy < -1 || travel < 0 && dy > 1 {
				t.Fatalf("mobile locating reversed direction mid-scroll: moved %v then %v", travel, dy)
			}
			prev = y
		}
	}
	row, ok := tt.Find(tracks[45].Name)
	if !ok || row.Y < 0 || row.Y+row.H > 844-80 {
		t.Fatalf("current track not visible after locating: %+v (found %v)", row, ok)
	}
	if first, last := state.Visible(); 46 < first || 46 > last {
		t.Fatalf("current row not in the visible range %d-%d", first, last)
	}
	if _, ok := tt.Find("定位当前歌曲"); ok {
		t.Fatal("locate button stayed visible after current track entered view")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[45].ID {
		t.Fatalf("locating changed current track: %v", cur)
	}
	state.scroll.ScrollTo(0, state.scroll.Y()+row.Y+80)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("定位当前歌曲"); !ok {
		t.Fatal("locate button did not return after current track left the viewport")
	}
	if err := tt.Click("定位当前歌曲"); err != nil {
		t.Fatal(err)
	}
	for range 90 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if _, ok := tt.Find("定位当前歌曲"); ok {
		t.Fatal("locate button stayed visible after current track returned to view")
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
