package app

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func mobileLibraryTestApp(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	a.settings = defaultSettings()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "Amamiya"}
	a.membership = membershipState{userID: 9, gen: 1, level: qqmusic.MembershipGreen, loaded: true, expiry: "2027-06-30"}
	a.likedAlbums = &likedAlbumData{page: paged{loaded: true}}
	a.mine = []qqmusic.Playlist{
		{ID: 7, Name: "我喜欢", SpecialType: 5, TrackCount: 12},
		{ID: 10, Name: "通勤", TrackCount: 18},
		{ID: 11, Name: "睡前", TrackCount: 7},
	}
	a.saved = []qqmusic.Playlist{
		{ID: 20, Name: "飙升榜", TrackCount: 50},
	}
	return a
}

// The liked hero plays liked songs directly, opens the liked playlist, and
// keeps the SpecialType 5 playlist out of created playlists.
func TestMobileLibraryLikedHero(t *testing.T) {
	a := mobileLibraryTestApp(t)
	a.playlists[7] = &qqmusic.Playlist{ID: 7, Name: "我喜欢", Tracks: []qqmusic.Track{
		{ID: 101, Name: "春日影", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
		{ID: 102, Name: "迷星叫", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
	}}
	a.switchRoot(route{page: pageLibrary})
	tt := ui.NewTester(a.view, 390, 900)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("2 首单曲") {
		t.Fatal("liked hero did not show the loaded liked track count")
	}
	if err := tt.Click("播放我喜欢"); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pageLibrary {
		t.Fatalf("liked play navigated to %+v", a.route)
	}
	if a.pl.Current() == nil || a.pl.Current().ID != 101 || len(a.pl.Queue()) != 2 {
		t.Fatal("liked play button did not start the liked queue")
	}
	tt.Frame()
	if err := tt.Click("我喜欢"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pagePlaylist, id: 7}) {
		t.Fatalf("liked hero opened %+v", a.route)
	}

	b := mobileLibraryTestApp(t)
	b.mine = []qqmusic.Playlist{{ID: 7, Name: "我喜欢", SpecialType: 5, TrackCount: 12}}
	b.saved = nil
	b.switchRoot(route{page: pageLibrary})
	tb := ui.NewTester(b.view, 390, 900)
	defer tb.Close()
	tb.Frame()
	if !tb.HasText("暂无歌单") || !tb.HasText("新建歌单") {
		t.Fatal("liked playlist leaked into created playlists")
	}
}

// Pressing play on an unloaded liked playlist loads it first and then plays it.
func TestMobileLibraryLikedLoadsAndPlays(t *testing.T) {
	old := playlistDetail
	t.Cleanup(func() { playlistDetail = old })
	asked := make(chan int64, 1)
	playlistDetail = func(id int64) (*qqmusic.Playlist, error) {
		asked <- id
		return &qqmusic.Playlist{ID: id, Name: "我喜欢", TrackCount: 1, Tracks: []qqmusic.Track{
			{ID: 201, Name: "未加载的红心", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
		}}, nil
	}
	a := mobileLibraryTestApp(t)
	a.playlists = map[int64]*qqmusic.Playlist{}
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }
	a.switchRoot(route{page: pageLibrary})
	tt := ui.NewTester(a.view, 390, 900)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("播放我喜欢"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, asked, "liked playlist detail"); id != 7 {
		t.Fatalf("loaded playlist %d, want 7", id)
	}
	wait(t, posts, "liked playlist result")()
	if a.pl.Current() == nil || a.pl.Current().ID != 201 || len(a.pl.Queue()) != 1 {
		t.Fatal("loading and playing liked songs did not start playback")
	}
}

// Every hub entry opens its route from the library.
func TestMobileLibraryHubRoutes(t *testing.T) {
	a := mobileLibraryTestApp(t)
	a.recent = []recentPlay{{Track: qqmusic.Track{ID: 301, Name: "最近一首"}}}
	a.likedAlbums = &likedAlbumData{
		albums: []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}}},
		page:   paged{loaded: true, more: true},
	}
	a.purchased[purchasedAlbums] = &purchasedData{
		albums: []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}}},
		page:   paged{loaded: true},
	}
	a.purchased[purchasedSongs] = &purchasedData{
		songs: []qqmusic.Track{{ID: 401, Name: "已购单曲"}},
		page:  paged{loaded: true},
	}
	a.switchRoot(route{page: pageLibrary})
	tt := ui.NewTester(a.view, 390, 940)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("1 首曲目") || !tt.HasText("1+ 张") || !tt.HasText("1 张 · 1 首") || !tt.HasText("暂无离线") {
		t.Fatal("hub subtitles did not reflect loaded counts")
	}
	for _, step := range []struct {
		label string
		want  route
	}{
		{"我喜欢", route{page: pagePlaylist, id: 7}},
		{"最近播放", route{page: pageRecent}},
		{"收藏的专辑", route{page: pageLikedAlbums}},
		{"已购音乐", route{page: pagePurchased, tab: purchasedAlbums}},
		{"本地与下载", route{page: pageLocal, tab: localDownloaded}},
	} {
		if err := tt.Click(step.label); err != nil {
			t.Fatalf("%s: %v", step.label, err)
		}
		if a.route != step.want {
			t.Fatalf("%s opened %+v, want %+v", step.label, a.route, step.want)
		}
		a.switchRoot(route{page: pageLibrary})
		tt.Frame()
	}
}

// The recent card keeps only the first three distinct album covers.
func TestMobileRecentCovers(t *testing.T) {
	recent := []recentPlay{
		{Track: qqmusic.Track{Album: qqmusic.Album{ID: 1, PicURL: "first"}}},
		{Track: qqmusic.Track{Album: qqmusic.Album{ID: 1, PicURL: "first"}}},
		{Track: qqmusic.Track{Album: qqmusic.Album{ID: 2, PicURL: ""}}},
		{Track: qqmusic.Track{Album: qqmusic.Album{MID: "album-3", PicURL: "third"}}},
		{Track: qqmusic.Track{Album: qqmusic.Album{ID: 4, PicURL: "fourth"}}},
		{Track: qqmusic.Track{Album: qqmusic.Album{ID: 5, PicURL: "fifth"}}},
	}
	got := mobileRecentCovers(recent, 3)
	want := []string{"first", "third", "fourth"}
	if len(got) != len(want) {
		t.Fatalf("recent covers = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("recent covers = %v, want %v", got, want)
		}
	}
}

// Signed out shows the login card and only the two offline-capable entries.
func TestMobileLibrarySignedOut(t *testing.T) {
	oldQR := beginLoginQR
	beginLoginQR = func() (string, error) { return "", errors.New("offline") }
	t.Cleanup(func() { beginLoginQR = oldQR })

	a, _ := localTestApp(t)
	a.mobile = true
	addLocalDownload(t, a, 401, "下载歌曲", []byte("download-audio"))
	addLocalCache(t, a, qqmusic.Track{ID: 402, Name: "缓存歌曲", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}, []byte("cache-audio"))
	a.recent = []recentPlay{{Track: qqmusic.Track{ID: 403, Name: "最近歌曲"}}}
	a.switchRoot(route{page: pageLibrary})

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("登录 QQ 音乐") || !tt.HasText("最近播放") || !tt.HasText("本地与下载") {
		t.Fatal("signed-out library is missing the login card or offline entries")
	}
	for _, absent := range []string{"我喜欢", "收藏的专辑", "已购音乐", "创建的歌单", "收藏的歌单"} {
		if tt.HasText(absent) {
			t.Fatalf("signed-out library showed %q", absent)
		}
	}
	if !tt.HasText("1 首曲目") || !tt.HasText("2 首离线") {
		t.Fatal("signed-out library did not summarize recent and offline counts")
	}
	if err := tt.Click("最近播放"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageRecent}) {
		t.Fatalf("recent opened %+v", a.route)
	}
	a.switchRoot(route{page: pageLibrary})
	tt.Frame()
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageLocal, tab: localDownloaded}) {
		t.Fatalf("local opened %+v", a.route)
	}
	a.switchRoot(route{page: pageLibrary})
	tt.Frame()
	if err := tt.Click("登录 QQ 音乐"); err != nil {
		t.Fatal(err)
	}
	if !a.login.open {
		t.Fatal("login button did not open the login dialog")
	}
}

// Created and saved playlist strips render, open playlists, and expose their
// management menus without putting the liked playlist in created playlists.
func TestMobileLibraryPlaylists(t *testing.T) {
	t.Run("created strip and menu", func(t *testing.T) {
		a := mobileLibraryTestApp(t)
		a.saved = nil
		a.playlists[10] = &qqmusic.Playlist{ID: 10, Name: "通勤", Tracks: []qqmusic.Track{
			{ID: 501, Name: "一首歌", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}},
		}}
		a.switchRoot(route{page: pageLibrary})
		tt := ui.NewTester(a.view, 390, 1200)
		defer tt.Close()
		tt.Frame()
		if !tt.HasText("创建的歌单") || !tt.HasText("通勤") || !tt.HasText("睡前") {
			t.Fatal("created playlist strip did not render")
		}
		if tt.HasText("暂无歌单") {
			t.Fatal("created strip showed the empty card with playlists present")
		}
		if _, ok := tt.Find("歌单操作"); ok {
			t.Fatal("created playlist card kept the dots menu")
		}
		if err := tt.Click("通勤"); err != nil {
			t.Fatal(err)
		}
		if a.route != (route{page: pagePlaylist, id: 10}) {
			t.Fatalf("playlist opened %+v", a.route)
		}
		a.switchRoot(route{page: pageLibrary})
		tt.Frame()

		longPress := func(label string) {
			t.Helper()
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("missing %s", label)
			}
			p := r.Center()
			tt.FingerDown(p)
			tt.Advance(650 * time.Millisecond)
			tt.FingerUp(p)
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
		}
		longPress("通勤")
		if !tt.HasText("重命名") || !tt.HasText("删除歌单") || !tt.HasText("18 首") {
			t.Fatal("playlist bottom sheet missing its header or actions")
		}
		if os.Getenv("NM_FRAMES") != "" {
			saveSettingsFrame(t, "mobile-playlist-sheet.png", tt)
		}
		if err := tt.Click("重命名"); err != nil {
			t.Fatalf("rename: %v", err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if !a.naming.open || a.naming.rename != 10 {
			t.Fatalf("rename dialog = %+v", a.naming)
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if a.naming.open {
			t.Fatal("cancel did not close the rename dialog")
		}

		longPress("通勤")
		if err := tt.Click("删除歌单"); err != nil {
			t.Fatalf("delete: %v", err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if !a.deleting.open || a.deleting.id != 10 || a.deleting.saved {
			t.Fatalf("delete dialog = %+v", a.deleting)
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()

		if err := tt.Click("新建歌单"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if !a.playlistEditor.open || a.playlistEditor.playlistID != 0 {
			t.Fatalf("new playlist dialog = %+v", a.playlistEditor)
		}
	})

	t.Run("saved strip and unfavorite", func(t *testing.T) {
		old := unfavoritePlaylist
		removed := make(chan int64, 1)
		unfavoritePlaylist = func(id int64) error { removed <- id; return nil }
		t.Cleanup(func() { unfavoritePlaylist = old })

		a := mobileLibraryTestApp(t)
		a.mine = []qqmusic.Playlist{{ID: 7, Name: "我喜欢", SpecialType: 5, TrackCount: 12}}
		a.saved = []qqmusic.Playlist{{ID: 20, Name: "飙升榜", TrackCount: 50}}
		a.switchRoot(route{page: pageLibrary})
		tt := ui.NewTester(a.view, 390, 1200)
		defer tt.Close()
		tt.Frame()
		if !tt.HasText("收藏的歌单") || !tt.HasText("飙升榜") {
			t.Fatal("saved playlist strip did not render")
		}
		if _, ok := tt.Find("歌单操作"); ok {
			t.Fatal("saved playlist card kept the dots menu")
		}
		if err := tt.Click("飙升榜"); err != nil {
			t.Fatal(err)
		}
		if a.route != (route{page: pagePlaylist, id: 20}) {
			t.Fatalf("saved playlist opened %+v", a.route)
		}
		a.switchRoot(route{page: pageLibrary})
		tt.Frame()
		r, ok := tt.Find("飙升榜")
		if !ok {
			t.Fatal("saved playlist card missing")
		}
		p := r.Center()
		tt.FingerDown(p)
		tt.Advance(650 * time.Millisecond)
		tt.FingerUp(p)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if err := tt.Click("取消收藏"); err != nil {
			t.Fatalf("unfavorite: %v", err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if !a.deleting.open || !a.deleting.saved || a.deleting.id != 20 {
			t.Fatalf("unfavorite dialog = %+v", a.deleting)
		}
		if err := tt.Click("取消收藏"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if len(a.saved) != 0 {
			t.Fatalf("saved playlists after unfavorite = %+v", a.saved)
		}
		if id := wait(t, removed, "unfavorite request"); id != 20 {
			t.Fatalf("unfavorited %d, want 20", id)
		}
	})
}

// Tapping the mobile playlist heart saves and unsaves a non-owned playlist and updates the saved list.
func TestMobilePlaylistFavoriteDetail(t *testing.T) {
	oldFav, oldUnfav := favoritePlaylist, unfavoritePlaylist
	t.Cleanup(func() { favoritePlaylist, unfavoritePlaylist = oldFav, oldUnfav })
	favCalls := make(chan int64, 2)
	unfavCalls := make(chan int64, 2)
	favoritePlaylist = func(id int64) error { favCalls <- id; return nil }
	unfavoritePlaylist = func(id int64) error { unfavCalls <- id; return nil }

	a := mobileLibraryTestApp(t)
	tracks := []qqmusic.Track{{ID: 601, Name: "一首歌", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}}
	rec := qqmusic.Playlist{ID: 30, Name: "推荐歌单", CoverURL: "cover-30", TrackCount: 1, Tracks: tracks}
	rec.Creator.Nickname = "推荐君"
	a.playlists[rec.ID] = &rec
	a.route = route{page: pagePlaylist, id: rec.ID}
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("收藏歌单"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, favCalls, "mobile favorite request"); id != 30 {
		t.Fatalf("favorited playlist %d, want 30", id)
	}
	wait(t, posted, "mobile favorite result")()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	toastBounds(t, tt, "已收藏歌单")
	if a.savedPlaylist(30) == nil {
		t.Fatal("mobile favorite did not add the playlist to saved")
	}
	if _, ok := tt.Find("取消收藏歌单"); !ok {
		t.Fatal("mobile heart did not flip to collected")
	}

	if err := tt.Click("取消收藏歌单"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, unfavCalls, "mobile unfavorite request"); id != 30 {
		t.Fatalf("unfavorited playlist %d, want 30", id)
	}
	wait(t, posted, "mobile unfavorite result")()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	toastBounds(t, tt, "已取消收藏")
	if a.savedPlaylist(30) != nil {
		t.Fatal("mobile unfavorite did not remove the playlist from saved")
	}
	if _, ok := tt.Find("收藏歌单"); !ok {
		t.Fatal("mobile heart did not flip back to uncollected")
	}

	// A saved playlist keeps the collected heart instead of the old single-item menu.
	saved := mobileLibraryTestApp(t)
	saved.playlists[20] = &qqmusic.Playlist{ID: 20, Name: "飙升榜", TrackCount: 1, Tracks: tracks}
	saved.route = route{page: pagePlaylist, id: 20}
	tf := ui.NewTester(saved.view, 390, 844)
	defer tf.Close()
	tf.Frame()
	if _, ok := tf.Find("取消收藏歌单"); !ok {
		t.Fatal("saved mobile playlist detail did not show the collected heart")
	}
	if _, ok := tf.Find("更多"); ok {
		t.Fatal("saved mobile playlist detail kept the header more menu")
	}

	// Owned playlists keep their management menu instead of a favorite heart.
	owned := mobileLibraryTestApp(t)
	owned.playlists[10] = &qqmusic.Playlist{ID: 10, Name: "通勤", TrackCount: 1, Tracks: tracks}
	owned.route = route{page: pagePlaylist, id: 10}
	to := ui.NewTester(owned.view, 390, 844)
	defer to.Close()
	to.Frame()
	if _, ok := to.Find("更多"); !ok {
		t.Fatal("owned mobile playlist lost its more menu")
	}
	if _, ok := to.Find("收藏歌单"); ok {
		t.Fatal("owned mobile playlist offered favorite")
	}
}

// Renders the library in light, dark, and signed-out states for visual review.
func TestMobileLibraryFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scene := range []struct {
		name     string
		dark     bool
		signedIn bool
	}{
		{"light", false, true},
		{"dark", true, true},
		{"logged_out", false, false},
	} {
		a := mobileLibraryFrameApp(t, scene.signedIn)
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetDark(scene.dark)
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "mobile-library-"+scene.name+".png", tt)
		tt.Close()

		full := mobileLibraryFrameApp(t, scene.signedIn)
		tf := ui.NewTester(full.view, 390, 1500)
		tf.SetDark(scene.dark)
		tf.Advance(time.Second)
		tf.Frame()
		saveSettingsFrame(t, "mobile-library-"+scene.name+"-full.png", tf)
		tf.Close()
	}
}

func mobileLibraryFrameApp(t *testing.T, signedIn bool) *app {
	t.Helper()
	a, _ := localTestApp(t)
	a.mobile = true
	a.recent = []recentPlay{
		{Track: qqmusic.Track{ID: 901, Name: "迷星叫", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Album: qqmusic.Album{ID: 81, Name: "迷跡波", PicURL: "recent-1"}}},
		{Track: qqmusic.Track{ID: 902, Name: "春日影", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Album: qqmusic.Album{ID: 82, Name: "春日影", PicURL: "recent-2"}}},
		{Track: qqmusic.Track{ID: 903, Name: "碧天伴走", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Album: qqmusic.Album{ID: 83, Name: "碧天伴走", PicURL: "recent-3"}}},
	}
	seedMobileCover(a, "recent-1", radixRed(false, 6))
	seedMobileCover(a, "recent-2", radixGreen(false, 7))
	seedMobileCover(a, "recent-3", radixAmber(false, 7))
	addLocalDownload(t, a, 904, "下载歌曲", []byte("frame-download"))
	addLocalCache(t, a, qqmusic.Track{ID: 905, Name: "缓存歌曲", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}, []byte("frame-cache"))
	a.likedAlbums = &likedAlbumData{
		albums: []qqmusic.AlbumProfile{
			{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}},
			{Album: qqmusic.Album{ID: 9, Name: "跡暖空"}},
		},
		page: paged{loaded: true, more: true},
	}
	if signedIn {
		a.profile = &qqmusic.Profile{UserID: 9, Nickname: "Amamiya", AvatarURL: "profile-avatar"}
		a.membership = membershipState{userID: 9, gen: 1, level: qqmusic.MembershipGreen, loaded: true, expiry: "2027-06-30"}
		a.mine = []qqmusic.Playlist{
			{ID: 7, Name: "我喜欢", SpecialType: 5, TrackCount: 42},
			{ID: 10, Name: "通勤路上", TrackCount: 18, CoverURL: "created-1"},
			{ID: 11, Name: "深夜循环", TrackCount: 9, CoverURL: "created-2"},
		}
		a.playlists[7] = &qqmusic.Playlist{ID: 7, Name: "我喜欢", TrackCount: 3, Tracks: []qqmusic.Track{
			{ID: 101, Name: "春日影", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
			{ID: 102, Name: "迷星叫", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
			{ID: 103, Name: "碧天伴走", Duration: 200000, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
		}}
		a.saved = []qqmusic.Playlist{
			{ID: 20, Name: "日系摇滚精选", TrackCount: 36, CoverURL: "saved-1"},
			{ID: 21, Name: "深夜电台", TrackCount: 24, CoverURL: "saved-2"},
			{ID: 22, Name: "雨天散步", TrackCount: 15, CoverURL: "saved-3"},
		}
		seedMobileCover(a, "profile-avatar", radixGreen(false, 7))
		seedMobileCover(a, "created-1", radixGreen(false, 7))
		seedMobileCover(a, "created-2", radixAmber(false, 7))
		seedMobileCover(a, "saved-1", radixRed(false, 6))
		seedMobileCover(a, "saved-2", radixGreen(false, 8))
		seedMobileCover(a, "saved-3", radixAmber(false, 8))
	}
	a.switchRoot(route{page: pageLibrary})
	return a
}
