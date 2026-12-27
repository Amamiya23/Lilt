package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func mobileLongPress(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("element %q not found", label)
	}
	pt := r.Center()
	tt.FingerDown(pt)
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(pt)
	tt.Frame()
}

// Mobile multi-select enters via the header button or long-press (including VIP rows),
// toggles without playing or bumping viewRevision, hides the nav dock, and exits on KeyBack first.
func TestMobileSelectionEnterViaButtonAndLongPress(t *testing.T) {
	a, _ := selectionTestPlaylistApp(t)
	a.mobile = true
	a.history = []route{{page: pageLibrary}}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	tt.Advance(time.Second)
	tt.Frame()

	if _, ok := tt.Find("底部导航"); !ok {
		t.Fatal("bottom dock missing before selection")
	}
	if _, ok := tt.Find("全部下载"); ok {
		t.Fatal("mobile header must not show 全部下载")
	}
	if _, ok := tt.Find("多选"); ok {
		t.Fatal("mobile header must not show explicit 多选 button")
	}

	// Long-press on a VIP/unplayable track enters selection and selects it without playing.
	mobileLongPress(t, tt, "第二首VIP")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.selectionActivePeek() || !a.isTrackSelectedPeek(&qqmusic.Track{ID: 102}) || a.selectionCount() != 1 {
		t.Fatalf("long-press on VIP track failed: active=%v sel102=%v count=%d", a.selectionActivePeek(), a.isTrackSelectedPeek(&qqmusic.Track{ID: 102}), a.selectionCount())
	}
	if _, ok := tt.Find("底部导航"); ok {
		t.Fatal("bottom dock remained visible during selection")
	}
	if _, ok := tt.Find("歌曲操作"); ok {
		t.Fatal("row more button remained visible during selection")
	}
	if !tt.HasText("已选 1 首") {
		t.Fatal("selection top bar missing count")
	}
	if a.pl.Current() != nil {
		t.Fatalf("long-press started playback: %+v", a.pl.Current())
	}

	// KeyBack exits selection BEFORE navigating back.
	tt.Key(0, ui.KeyBack)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("KeyBack did not exit selection")
	}
	if a.route.page != pagePlaylist || a.route.id != 10 {
		t.Fatalf("KeyBack navigated away instead of exiting selection: %+v", a.route)
	}
	if _, ok := tt.Find("底部导航"); !ok {
		t.Fatal("bottom dock did not return after exiting selection")
	}

	// Re-enter via long-press on VIP track to test tap toggle & select-all.
	mobileLongPress(t, tt, "第二首VIP")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// Tapping a playable row toggles it without playing or bumping viewRevision.
	revBefore := a.viewChanges.Peek()
	if err := tt.Click("第一首"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.viewChanges.Peek() != revBefore {
		t.Fatalf("row selection toggle bumped viewRevision: %d -> %d", revBefore, a.viewChanges.Peek())
	}
	if !a.isTrackSelectedPeek(&qqmusic.Track{ID: 101}) || a.selectionCount() != 2 || a.pl.Current() != nil {
		t.Fatalf("tap during selection failed: sel101=%v count=%d cur=%v", a.isTrackSelectedPeek(&qqmusic.Track{ID: 101}), a.selectionCount(), a.pl.Current())
	}
	if !tt.HasText("已选 2 首") {
		t.Fatal("top bar did not update count to 2")
	}

	// Select all / deselect all.
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionCount() != 4 || !tt.HasText("已选 4 首") {
		t.Fatalf("select all failed: count=%d", a.selectionCount())
	}
	if err := tt.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionCount() != 0 || !tt.HasText("已选 0 首") {
		t.Fatalf("deselect all failed: count=%d", a.selectionCount())
	}

	// Cancel exits, then KeyBack navigates back to Library.
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("cancel button did not exit selection")
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.route.page != pageLibrary {
		t.Fatalf("second KeyBack did not navigate back: %+v", a.route)
	}
}

func drainMobilePosts(posted <-chan func()) {
	for {
		select {
		case fn := <-posted:
			fn()
		default:
			return
		}
	}
}

// The mobile bottom batch action bar executes PlayNext, Download, AddToPlaylist/NewPlaylist
// via the mobile playlist sheet, Like/Unlike, and destructive Remove via the mobile confirmation sheet.
func TestMobileSelectionBatchActionsAndSheets(t *testing.T) {
	origAdd, origLike, origRemove, origMine := addToPlaylist, likeTracks, removeFromPlaylist, userPlaylists
	defer func() {
		addToPlaylist, likeTracks, removeFromPlaylist, userPlaylists = origAdd, origLike, origRemove, origMine
	}()
	userPlaylists = func(int64) ([]qqmusic.Playlist, []qqmusic.Playlist, error) {
		return []qqmusic.Playlist{
			{ID: 1, Name: "我喜欢", SpecialType: 5},
			{ID: 10, Name: "当前歌单"},
			{ID: 20, Name: "目标歌单"},
		}, nil, nil
	}

	addedCh := make(chan []int64, 4)
	addToPlaylist = func(pid int64, songs ...int64) error {
		addedCh <- append([]int64{pid}, songs...)
		return nil
	}
	likedCh := make(chan struct {
		ids  []int64
		like bool
	}, 4)
	likeTracks = func(ids []int64, like bool) error {
		likedCh <- struct {
			ids  []int64
			like bool
		}{slices.Clone(ids), like}
		return nil
	}
	removedCh := make(chan []int64, 4)
	removeFromPlaylist = func(pid int64, songs ...int64) error {
		removedCh <- append([]int64{pid}, songs...)
		return nil
	}

	a, tracks := selectionTestPlaylistApp(t)
	a.mobile = true
	a.pl.Cache = nil
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	a.downloads.executor = func(_ context.Context, tr qqmusic.Track, q string, _ func(done, total int64)) (downloadedTrack, error) {
		if err := os.MkdirAll(a.downloads.Directory(), 0o700); err != nil {
			return downloadedTrack{}, err
		}
		p := filepath.Join(a.downloads.Directory(), tr.Name+".mp3")
		if err := os.WriteFile(p, []byte("audio"), 0o600); err != nil {
			return downloadedTrack{}, err
		}
		return downloadedTrack{Track: tr, Quality: q, FilePath: p, Size: 5, Format: "mp3", Ext: ".mp3"}, nil
	}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	tt.Advance(time.Second)
	tt.Frame()

	// 1. PlayNext skips VIP and preserves order.
	a.toggleSelectIndex(tracks, 0)
	a.toggleSelectIndex(tracks, 1) // VIP
	a.toggleSelectIndex(tracks, 2)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("下一首"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("batch PlayNext did not exit selection")
	}
	q := a.pl.Queue()
	if len(q) != 2 || q[0].ID != 101 || q[1].ID != 103 {
		t.Fatalf("PlayNext queue = %+v, want [101 103]", q)
	}

	// 2. Download enqueues online tracks and exits.
	a.toggleSelectIndex(tracks, 0)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("batch download did not exit selection")
	}
	pumpPosts(t, posted, func() bool {
		_, ok := a.downloadedTrack(101)
		return ok
	})
	if _, ok := a.downloadedTrack(101); !ok {
		t.Fatal("batch download did not complete track 101")
	}

	// 3. Add to playlist via mobile sheet (and KeyBack closes sheet before exiting selection).
	a.toggleSelectIndex(tracks, 0)
	a.toggleSelectIndex(tracks, 3)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("加歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("已选 2 首歌曲") || !tt.HasText("目标歌单") || !tt.HasText("新建歌单…") {
		t.Fatal("mobile batch playlist sheet missing expected entries")
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.selectionActivePeek() {
		t.Fatal("KeyBack closing playlist sheet also exited selection")
	}

	// Reopen and pick target playlist.
	if err := tt.Click("加歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("目标歌单"); err != nil {
		t.Fatal(err)
	}
	gotAdd := wait(t, addedCh, "batch add to playlist")
	drainMobilePosts(posted)
	if !slices.Equal(gotAdd, []int64{20, 101, 104}) {
		t.Fatalf("batch add = %v, want [20 101 104]", gotAdd)
	}
	if a.selectionActivePeek() {
		t.Fatal("batch add did not exit selection")
	}

	// Let the confirmation toast dismiss before reopening the bottom sheet at the same vertical band.
	tt.Advance(2500 * time.Millisecond)
	tt.Frame()

	// 3b. New playlist via mobile batch playlist sheet.
	a.toggleSelectIndex(tracks, 0)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("加歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("新建歌单…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.selectionActivePeek() || !a.playlistEditor.open || len(a.playlistEditor.addTracks) != 1 || a.playlistEditor.addTracks[0].ID != 101 {
		t.Fatalf("batch new playlist failed: active=%v open=%v tracks=%+v", a.selectionActivePeek(), a.playlistEditor.open, a.playlistEditor.addTracks)
	}
	a.closePlaylistEditor()
	a.refreshView()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// 4. Like uses complement rule (101 liked, 104 not liked -> likes 104).
	a.toggleSelectIndex(tracks, 0)
	a.toggleSelectIndex(tracks, 3)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("喜欢"); err != nil {
		t.Fatal(err)
	}
	gotLike := wait(t, likedCh, "batch like")
	pumpPosts(t, posted, func() bool { return a.liked[104] })
	if !gotLike.like || !slices.Equal(gotLike.ids, []int64{104}) {
		t.Fatalf("batch like = %+v, want like [104]", gotLike)
	}
	if a.selectionActivePeek() {
		t.Fatal("batch like did not exit selection")
	}

	// 5. Destructive remove opens mobile confirmation sheet; cancel preserves selection; confirm removes and exits.
	a.toggleSelectIndex(tracks, 0)
	a.toggleSelectIndex(tracks, 2)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.selectionConfirmOpen() || !tt.HasText("从歌单移除") {
		t.Fatal("mobile batch confirm sheet did not open")
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.selectionConfirmOpen() || !a.selectionActivePeek() {
		t.Fatalf("KeyBack on confirm sheet failed: confirm=%v active=%v", a.selectionConfirmOpen(), a.selectionActivePeek())
	}

	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.selectionConfirmOpen() || !tt.HasText("从歌单移除") {
		t.Fatal("mobile batch confirm sheet did not open")
	}
	if err := tt.Click("移除"); err != nil {
		// Inside the confirmation dialog, the button text is "移除".
		t.Fatal(err)
	}
	gotRem := wait(t, removedCh, "batch remove")
	drainMobilePosts(posted)
	if !slices.Equal(gotRem, []int64{10, 101, 103}) {
		t.Fatalf("batch remove = %v, want [10 101 103]", gotRem)
	}
	if a.selectionActivePeek() || len(a.playlists[10].Tracks) != 2 {
		t.Fatalf("confirm remove failed: active=%v remaining=%d", a.selectionActivePeek(), len(a.playlists[10].Tracks))
	}

	// 6. On 「我喜欢」, bottom bar shows only destructive 取消喜欢 (no duplicate like button).
	likedTracks := []qqmusic.Track{tracks[0], tracks[2]}
	a.playlists[1] = &qqmusic.Playlist{ID: 1, Name: "我喜欢", SpecialType: 5, Tracks: likedTracks}
	a.show(route{page: pagePlaylist, id: 1})
	tt.Frame()
	a.toggleSelectIndex(likedTracks, 0)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("喜欢"); ok {
		t.Fatal("liked page mobile action bar showed duplicate 喜欢 button")
	}
	if _, ok := tt.Find("取消喜欢"); !ok {
		t.Fatal("liked page mobile action bar missing 取消喜欢 button")
	}
}

// Mobile search results show multi-select only on songs and mine tabs (not overview),
// and entering selection replaces the search field cleanly with the selection top bar.
func TestMobileSelectionSearchTabs(t *testing.T) {
	a, tracks := selectionTestPlaylistApp(t)
	a.mobile = true
	a.searches[route{page: pageSearch, query: "测试", kind: qqmusic.SearchSongs}] = &searchData{
		res:  qqmusic.SearchResult{Songs: tracks},
		page: paged{loaded: true},
	}
	a.searches[route{page: pageSearch, query: "测试", kind: searchMine}] = &searchData{
		res:  qqmusic.SearchResult{Songs: tracks[:2]},
		page: paged{loaded: true},
	}
	a.route = route{page: pageSearch, query: "测试", kind: searchOverview}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	tt.Frame()
	if a.isCurrentListSelectable() {
		t.Fatal("search overview must not be selectable")
	}

	a.show(route{page: pageSearch, query: "测试", kind: qqmusic.SearchSongs})
	tt.Frame()
	if _, ok := tt.Find("多选"); ok {
		t.Fatal("search songs must not show explicit 多选 button")
	}
	mobileLongPress(t, tt, "第一首")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.selectionActivePeek() || !tt.HasText("已选 1 首") {
		t.Fatal("search songs did not enter selection via long-press with top bar")
	}
	if _, ok := tt.Find("搜索输入框"); ok {
		t.Fatal("search input stayed visible behind selection top bar")
	}
	a.exitSelection()
	tt.Frame()

	a.show(route{page: pageSearch, query: "测试", kind: searchMine})
	tt.Frame()
	if _, ok := tt.Find("多选"); ok {
		t.Fatal("search mine must not show explicit 多选 button")
	}
	mobileLongPress(t, tt, "第一首")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.selectionActivePeek() || !tt.HasText("已选 1 首") {
		t.Fatal("search mine did not enter selection via long-press")
	}
}

// The mobile single-track song sheet offers "从歌单中移除" on editable playlists only.
func TestMobileSongSheetRemove(t *testing.T) {
	origRemove, origMine := removeFromPlaylist, userPlaylists
	defer func() { removeFromPlaylist, userPlaylists = origRemove, origMine }()
	userPlaylists = func(int64) ([]qqmusic.Playlist, []qqmusic.Playlist, error) {
		return []qqmusic.Playlist{
			{ID: 1, Name: "我喜欢", SpecialType: 5},
			{ID: 10, Name: "当前歌单"},
			{ID: 20, Name: "目标歌单"},
		}, nil, nil
	}
	removedCh := make(chan []int64, 2)
	removeFromPlaylist = func(pid int64, songs ...int64) error {
		removedCh <- append([]int64{pid}, songs...)
		return nil
	}

	a, tracks := selectionTestPlaylistApp(t)
	a.mobile = true
	a.pl.Cache = nil
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	a.playlists[99] = &qqmusic.Playlist{ID: 99, Name: "他人歌单", Tracks: slices.Clone(tracks[:1])}

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	tt.Frame()

	// Editable playlist shows "从歌单中移除".
	if err := tt.Click("歌曲操作"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("从歌单中移除"); err != nil {
		t.Fatalf("editable playlist mobile song sheet missing 从歌单中移除: %v", err)
	}
	got := wait(t, removedCh, "single remove")
	drainMobilePosts(posted)
	if !slices.Equal(got, []int64{10, 101}) {
		t.Fatalf("single remove = %v, want [10 101]", got)
	}
	if len(a.playlists[10].Tracks) != 3 {
		t.Fatalf("track 101 not removed optimistically: len=%d", len(a.playlists[10].Tracks))
	}

	// Non-editable playlist hides "从歌单中移除".
	a.show(route{page: pagePlaylist, id: 99})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("歌曲操作"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("从歌单中移除"); ok {
		t.Fatal("non-editable playlist song sheet showed 从歌单中移除")
	}

	// Opening song menu from Queue/Now Playing while underlying route is an editable
	// playlist must NOT show "从歌单中移除".
	a.songSheet.Set(nil)
	a.show(route{page: pagePlaylist, id: 10})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	a.mobileSongMenu(&tracks[0])
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("从歌单中移除"); ok {
		t.Fatal("queue/player song sheet erroneously showed 从歌单中移除 over editable playlist route")
	}
}

// Mobile Library shows a download badge and jumps to the dynamic "下载中 N" tab,
// where pause/resume/retry/cancel work and draining returns to "已下载".
func TestMobileDownloadQueueAndLibraryBadge(t *testing.T) {
	a, _ := localTestApp(t)
	a.mobile = true
	stubPlayerLoads(a)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }
	var failFirst atomic.Bool
	failFirst.Store(true)
	started := make(chan int64, 4)
	release := make(chan struct{})
	a.downloads.executor = func(ctx context.Context, tr qqmusic.Track, q string, onProgress func(done, total int64)) (downloadedTrack, error) {
		started <- tr.ID
		onProgress(50, 100)
		if failFirst.Load() && tr.ID == 202 {
			return downloadedTrack{}, errors.New("网络错误")
		}
		select {
		case <-release:
			if err := os.MkdirAll(a.downloads.Directory(), 0o700); err != nil {
				return downloadedTrack{}, err
			}
			p := filepath.Join(a.downloads.Directory(), tr.Name+".mp3")
			if err := os.WriteFile(p, []byte("audio"), 0o600); err != nil {
				return downloadedTrack{}, err
			}
			return downloadedTrack{Track: tr, Quality: q, FilePath: p, Size: 5, Format: "mp3", Ext: ".mp3"}, nil
		case <-ctx.Done():
			return downloadedTrack{}, ctx.Err()
		}
	}

	a.route = route{page: pageLibrary}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	tt.Frame()
	if tt.HasText("下载中") {
		t.Fatal("library showed download badge without tasks")
	}

	tracks := []qqmusic.Track{
		{ID: 201, Name: "队列歌曲一", Artists: []qqmusic.Artist{{Name: "歌手A"}}},
		{ID: 202, Name: "队列歌曲二", Artists: []qqmusic.Artist{{Name: "歌手B"}}},
	}
	a.enqueueDownloads(tracks)
	for range 2 {
		wait(t, started, "worker started")
	}
	pumpPosts(t, posted, func() bool {
		st, ok := a.downloads.TaskStatus(202)
		return ok && st == downloadFailed
	})
	drainMobilePosts(posted)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("下载中 2") {
		t.Fatal("library entry missing 下载中 2 badge")
	}
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.route.page != pageLocal || a.route.tab != localDownloading {
		t.Fatalf("tapping 本地与下载 with active tasks opened %+v, want localDownloading", a.route)
	}
	if _, ok := tt.Find("清空"); ok {
		t.Fatal("localDownloading header must hide 清空 trash button")
	}
	if !tt.HasText("队列歌曲一") || !tt.HasText("队列歌曲二") {
		t.Fatal("downloading queue did not show both tasks")
	}
	if !tt.HasText("重试失败") {
		t.Fatal("failed task did not surface 重试失败 control")
	}

	// Pause all -> task 201 becomes paused.
	if err := tt.Click("全部暂停"); err != nil {
		t.Fatal(err)
	}
	drainMobilePosts(posted)
	tt.Frame()
	if st, _ := a.downloads.TaskStatus(201); st != downloadPaused {
		t.Fatalf("task 201 status = %v, want paused", st)
	}

	// Cancel all drains the queue and auto-returns to localDownloaded.
	if err := tt.Click("取消全部"); err != nil {
		t.Fatal(err)
	}
	drainMobilePosts(posted)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.downloads.HasTasks() {
		t.Fatal("取消全部 left tasks in queue")
	}
	if a.route.tab != localDownloaded {
		t.Fatalf("drained queue stayed on tab %d, want localDownloaded", a.route.tab)
	}
	if tt.HasText("下载中") {
		t.Fatal("下载中 segment remained visible after queue drained")
	}
	close(release)
}
