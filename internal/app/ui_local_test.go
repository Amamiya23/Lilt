package app

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lilt/internal/localmusic"
	"lilt/internal/qqmusic"
)

func addLocalDownload(t *testing.T, a *app, id int64, name string, audio []byte) downloadedTrack {
	t.Helper()
	path := filepath.Join(a.downloads.Directory(), strconv.FormatInt(id, 10)+"-exhigh.mp3")
	if err := os.MkdirAll(a.downloads.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, audio, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := downloadedTrack{
		Track: qqmusic.Track{
			ID:       id,
			Name:     name,
			Duration: 200000,
			Artists:  []qqmusic.Artist{{Name: "歌手"}},
		},
		Quality:      "exhigh",
		FilePath:     path,
		Size:         int64(len(audio)),
		DownloadedAt: time.Now(),
		Format:       "mp3",
		Ext:          ".mp3",
	}
	if err := a.downloads.Put(entry); err != nil {
		t.Fatal(err)
	}
	return entry
}

func addLocalCache(t *testing.T, a *app, tr qqmusic.Track, audio []byte) {
	t.Helper()
	seedAppCache(t, a.pl.Cache, tr.ID, "exhigh", audio)
	a.cachedTracks.remember(tr)
}

func pumpPosts(t *testing.T, posted <-chan func(), done func() bool) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	first := true
	for first || !done() {
		first = false
		select {
		case fn := <-posted:
			fn()
		case <-timer.C:
			t.Fatal("timed out waiting for posted UI work")
		}
	}
}

// The desktop sidebar opens Local & Downloads; switching tabs, playing,
// deleting one download and clearing the cache all update the page state.
func TestLocalDesktopPageActions(t *testing.T) {
	a, _ := localTestApp(t)
	stubPlayerLoads(a)
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	addLocalDownload(t, a, 1, "已下载歌曲", []byte("download-one"))
	addLocalDownload(t, a, 2, "下载第二首", []byte("download-two"))
	addLocalCache(t, a, qqmusic.Track{ID: 3, Name: "已缓存歌曲", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}, []byte("cached-song"))
	a.route = route{page: pageHome}

	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.page != pageLocal || a.root().page != pageLocal || len(a.history) != 0 {
		t.Fatalf("sidebar navigation: route=%+v history=%+v", a.route, a.history)
	}
	if _, ok := tt.Find("2 首 · " + formatLocalSize(int64(len("download-one")+len("download-two")))); !ok {
		t.Fatal("download storage summary missing")
	}
	if _, ok := tt.Find("已下载歌曲"); !ok {
		t.Fatal("downloaded track row missing")
	}

	if err := tt.RightClick("已下载歌曲"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("删除下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := a.downloadedTrack(1); ok {
		t.Fatal("song menu did not delete the download")
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if rows, _ := a.downloadedLocalTracks(); len(rows) != 0 {
		t.Fatalf("clear left downloads: %+v", rows)
	}
	if _, ok := tt.Find("暂无下载"); !ok {
		t.Fatal("download empty state missing")
	}

	if err := tt.Click("已缓存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.tab != 1 {
		t.Fatalf("cache tab = %d", a.route.tab)
	}
	if err := tt.Click("已缓存歌曲"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Current() == nil || a.pl.Current().ID != 3 || len(a.pl.Queue()) != 1 {
		t.Fatalf("cached row play: current=%v queue=%d", a.pl.Current(), len(a.pl.Queue()))
	}
	tt.Frame()
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	pumpPosts(t, posted, func() bool { return !a.isCached(3) })
	tt.Frame()
	if rows, _ := a.cachedLocalTracks(); len(rows) != 0 {
		t.Fatalf("cache clear left rows: %+v", rows)
	}
	if _, ok := tt.Find("暂无缓存"); !ok {
		t.Fatal("cache empty state missing")
	}
}

// The desktop song context menu starts a download and changes to remove it
// once the file exists.
func TestLocalDesktopSongMenuDownload(t *testing.T) {
	a, _ := localTestApp(t)
	stubDownloadCompanions(t)
	stubPlayerLoads(a)
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	track := qqmusic.Track{ID: 31, Name: "菜单下载歌曲", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}
	a.recordRecent(track)
	a.route = route{page: pageRecent}

	originalResolve, originalDownload := resolveDownloadURL, downloadAudio
	t.Cleanup(func() { resolveDownloadURL, downloadAudio = originalResolve, originalDownload })
	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		return &qqmusic.Stream{URL: "https://audio.test/song", Size: 6, Level: "exhigh", Type: "mp3"}, nil
	}
	downloadAudio = func(_ context.Context, _ *qqmusic.Stream, path string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte("audio!"), 0o600)
	}

	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.RightClick(track.Name); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("下载歌曲"); err != nil {
		t.Fatal(err)
	}
	runDownloadPosts(t, a, posted, track.ID)
	if _, ok := a.downloadedTrack(track.ID); !ok {
		t.Fatal("song menu did not download the track")
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find("下载完成"); !ok {
		t.Fatal("download completion toast missing")
	}
	tt.Frame()
	if err := tt.RightClick(track.Name); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("删除下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := a.downloadedTrack(track.ID); ok {
		t.Fatal("song menu did not remove the existing download")
	}
}

// The mobile Local & Downloads page opens from My, switches tabs, confirms a
// cache clear, and returns to the previous page.
func TestLocalMobilePageActions(t *testing.T) {
	a, _ := localTestApp(t)
	a.mobile = true
	stubPlayerLoads(a)
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	addLocalCache(t, a, qqmusic.Track{ID: 41, Name: "手机缓存歌曲", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}, []byte("mobile-cache"))
	a.route = route{page: pageLibrary}

	tt := ui.NewTester(a.view, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.route.page != pageLocal || a.root().page != pageLibrary || len(a.history) != 1 {
		t.Fatalf("mobile navigation: route=%+v history=%+v", a.route, a.history)
	}
	if !tt.HasText("暂无已下载歌曲") {
		t.Fatal("mobile downloaded empty state missing")
	}
	if _, ok := tt.Find("播放"); ok {
		t.Fatal("empty local page showed play")
	}
	if _, ok := tt.Find("随机播放"); ok {
		t.Fatal("empty local page showed shuffle")
	}
	if _, ok := tt.Find("清空"); ok {
		t.Fatal("empty local page showed playback or clear actions")
	}
	if err := tt.Click("已缓存"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.route.tab != 1 {
		t.Fatalf("mobile cache tab = %d", a.route.tab)
	}
	if _, ok := tt.Find("1 首歌曲"); !ok {
		t.Fatal("mobile cached count missing")
	}
	if !tt.HasText(formatLocalSize(int64(len("mobile-cache")))) {
		t.Fatal("mobile cache footprint missing")
	}
	if err := tt.Click("手机缓存歌曲"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Current() == nil || a.pl.Current().ID != 41 || len(a.pl.Queue()) != 1 {
		t.Fatalf("mobile cached row play: current=%v queue=%d", a.pl.Current(), len(a.pl.Queue()))
	}
	tt.Frame()
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("清空已缓存") {
		t.Fatal("mobile cache clear confirmation missing")
	}
	if !a.isCached(41) {
		t.Fatal("opening cache clear confirmation removed the cache")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.isCached(41) || tt.HasText("清空已缓存") {
		t.Fatal("cancelling cache clear changed data or left the sheet open")
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("确认清空"); err != nil {
		t.Fatal(err)
	}
	pumpPosts(t, posted, func() bool { return !a.isCached(41) })
	tt.Frame()
	if _, ok := tt.Find("暂无缓存歌曲"); !ok {
		t.Fatal("mobile cache empty state missing")
	}
	if _, ok := tt.Find("随机播放"); ok {
		t.Fatal("empty cache page showed shuffle")
	}
	if _, ok := tt.Find("清空"); ok {
		t.Fatal("empty cache page showed playback or clear actions")
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.route.page != pageLibrary || len(a.history) != 0 {
		t.Fatalf("mobile back: route=%+v history=%+v", a.route, a.history)
	}
}

// Clearing downloaded tracks from the mobile title action waits for
// confirmation, preserves data on cancel, and removes it on confirm.
func TestLocalMobileDownloadClearConfirmation(t *testing.T) {
	a, _ := localTestApp(t)
	a.mobile = true
	addLocalDownload(t, a, 61, "本地下载歌曲", []byte("local-download"))
	a.route = route{page: pageLocal, tab: localDownloaded}

	tt := ui.NewTester(a.view, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("播放"); !ok {
		t.Fatal("populated local page is missing play")
	}
	if _, ok := tt.Find("随机播放"); !ok {
		t.Fatal("populated local page is missing shuffle")
	}
	if _, ok := tt.Find("清空"); !ok {
		t.Fatal("populated local page is missing playback or clear actions")
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("清空已下载") {
		t.Fatal("mobile download clear confirmation missing")
	}
	if rows, _ := a.downloadedLocalTracks(); len(rows) != 1 {
		t.Fatalf("opening clear confirmation changed downloads: %+v", rows)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if rows, _ := a.downloadedLocalTracks(); len(rows) != 1 || tt.HasText("清空已下载") {
		t.Fatal("cancelling download clear changed data or left the sheet open")
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("确认清空"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if rows, _ := a.downloadedLocalTracks(); len(rows) != 0 {
		t.Fatalf("confirmed clear left downloads: %+v", rows)
	}
	if _, ok := tt.Find("暂无已下载歌曲"); !ok {
		t.Fatal("empty download page missed its empty state")
	}
	if _, ok := tt.Find("随机播放"); ok {
		t.Fatal("empty download page showed shuffle")
	}
	if _, ok := tt.Find("清空"); ok {
		t.Fatal("empty download page kept actions or missed its empty state")
	}
}

// The mobile song sheet starts a download and closes back to the page.
func TestLocalMobileSongSheetDownload(t *testing.T) {
	a, _ := localTestApp(t)
	stubDownloadCompanions(t)
	a.mobile = true
	stubPlayerLoads(a)
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	track := qqmusic.Track{ID: 51, Name: "手机菜单下载", Duration: 200000, Artists: []qqmusic.Artist{{Name: "歌手"}}}
	a.recordRecent(track)
	a.route = route{page: pageRecent}

	originalResolve, originalDownload := resolveDownloadURL, downloadAudio
	t.Cleanup(func() { resolveDownloadURL, downloadAudio = originalResolve, originalDownload })
	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		return &qqmusic.Stream{URL: "https://audio.test/song", Size: 5, Level: "exhigh", Type: "mp3"}, nil
	}
	downloadAudio = func(_ context.Context, _ *qqmusic.Stream, path string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte("audio"), 0o600)
	}

	tt := ui.NewTester(a.view, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("歌曲操作"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("下载歌曲"); err != nil {
		t.Fatal(err)
	}
	runDownloadPosts(t, a, posted, track.ID)
	if _, ok := a.downloadedTrack(track.ID); !ok {
		t.Fatal("mobile song sheet did not download the track")
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find("下载完成"); !ok {
		t.Fatal("mobile download completion toast missing")
	}
	tt.Advance(time.Second)
	if a.songSheet.Peek() != nil {
		t.Fatal("mobile song sheet stayed open")
	}

	if err := tt.Click("歌曲操作"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("正在下载…"); ok {
		t.Fatal("completed download still shows progress label")
	}
	if _, ok := tt.Find("删除下载"); !ok {
		t.Fatal("mobile song sheet did not switch to delete download")
	}
}

// The desktop Local Music tab imports files, plays them, reveals them, and clears only the list.
func TestLocalPageImportPlayAndClear(t *testing.T) {
	a, _ := localTestApp(t)
	stubPlayerLoads(a)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }

	dir := t.TempDir()
	path := filepath.Join(dir, "imported.wav")
	writeLocalTestWAV(t, path, "导入的本地歌", "本地歌手", 1, true, true)
	id := localmusic.TrackID(path)

	originalPicker, originalReveal := pickLocalAudio, revealLocalFile
	t.Cleanup(func() { pickLocalAudio, revealLocalFile = originalPicker, originalReveal })
	pickLocalAudio = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{path}, nil
	}
	revealed := ""
	revealLocalFile = func(got string) error {
		revealed = got
		return nil
	}

	a.route = route{page: pageHome}
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("本地音乐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.tab != localImported {
		t.Fatalf("local tab = %d, want %d", a.route.tab, localImported)
	}
	if _, ok := tt.Find("暂无本地音乐"); !ok {
		t.Fatal("empty Local Music state missing")
	}

	if err := tt.Click("导入文件"); err != nil {
		t.Fatal(err)
	}
	pumpPosts(t, posted, func() bool {
		return !a.localScanning.Load() && a.localMusic.Has(id)
	})
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find("已导入 1 首本地音乐"); !ok {
		t.Fatal("local import completion toast missing")
	}
	tt.Frame()
	if _, ok := tt.Find("导入的本地歌"); !ok {
		t.Fatal("imported track row missing")
	}

	if err := tt.RightClick("导入的本地歌"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("打开文件所在位置"); err != nil {
		t.Fatal(err)
	}
	if revealed != path {
		t.Fatalf("revealed path = %q, want %q", revealed, path)
	}
	tt.Frame()

	if err := tt.Click("导入的本地歌"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Current() == nil || a.pl.Current().ID != id || len(a.pl.Queue()) != 1 {
		t.Fatalf("local playback: current=%v, queue=%d", a.pl.Current(), len(a.pl.Queue()))
	}
	if got, ok := a.pl.Offline(id); !ok || got != path {
		t.Fatalf("local offline path = %q, %v", got, ok)
	}

	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.localMusic.List()) != 0 {
		t.Fatal("clearing Local Music left entries")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("clearing Local Music deleted the source file: %v", err)
	}
	if _, ok := tt.Find("暂无本地音乐"); !ok {
		t.Fatal("empty Local Music state missing after clear")
	}
}
