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

	"lilt/internal/localmusic"
	"lilt/internal/qqmusic"
)

func selectionTestPlaylistApp(t *testing.T) (*app, []qqmusic.Track) {
	t.Helper()
	a, _ := localTestApp(t)
	stubPlayerLoads(a)
	a.profile = &qqmusic.Profile{UserID: 7, Nickname: "听众"}
	tracks := []qqmusic.Track{
		{ID: 101, Name: "第一首", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手A"}}},
		{ID: 102, Name: "第二首VIP", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手B"}}, Privilege: &qqmusic.Privilege{St: -1, Pl: 0}},
		{ID: 103, Name: "第三首", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手C"}}},
		{ID: 104, Name: "第四首", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手D"}}},
	}
	a.mine = []qqmusic.Playlist{
		{ID: 1, Name: "我喜欢", SpecialType: 5, TrackCount: 0},
		{ID: 10, Name: "当前歌单", TrackCount: len(tracks)},
		{ID: 20, Name: "目标歌单", TrackCount: 0},
	}
	a.playlists[10] = &qqmusic.Playlist{ID: 10, Name: "当前歌单", Tracks: tracks}
	a.playlists[1] = &qqmusic.Playlist{ID: 1, Name: "我喜欢", SpecialType: 5, Tracks: []qqmusic.Track{tracks[0], tracks[2]}}
	a.liked = map[int64]bool{101: true, 103: true}
	a.route = route{page: pagePlaylist, id: 10}
	return a, tracks
}

func modClickRow(t *testing.T, tt *ui.Tester, label string, mods ui.Modifiers) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("row %q not found", label)
	}
	center := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(center, mods)
	tt.Release(center)
}

// Entering desktop multi-select via the batch button, Cmd/Ctrl+Click, and Shift+Click
// activates selection without starting playback, and Esc or Cancel exits cleanly.
func TestSelectionEnterAndExit(t *testing.T) {
	a, _ := selectionTestPlaylistApp(t)
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	// Entry via "批量" button.
	if err := tt.Click("批量"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.selectionActivePeek() || a.selectionCount() != 0 {
		t.Fatalf("batch button did not enter empty selection: active=%v count=%d", a.selectionActivePeek(), a.selectionCount())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("cancel button did not exit selection")
	}

	// Entry via Cmd/Ctrl+Click must NOT play.
	modClickRow(t, tt, "第一首", ui.Cmd)
	if a.pl.Current() != nil {
		t.Fatalf("Cmd/Ctrl+Click started playback: %+v", a.pl.Current())
	}
	if !a.selectionActivePeek() || !a.isTrackSelectedPeek(&qqmusic.Track{ID: 101}) || a.selectionCount() != 1 {
		t.Fatalf("Cmd/Ctrl+Click did not select row 101: active=%v count=%d", a.selectionActivePeek(), a.selectionCount())
	}

	// Esc exits multi-select first.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.selectionActivePeek() || a.selectionCount() != 0 {
		t.Fatal("Esc did not exit selection")
	}

	// Entry via Shift+Click must NOT play.
	modClickRow(t, tt, "第三首", ui.Shift)
	if a.pl.Current() != nil {
		t.Fatalf("Shift+Click started playback: %+v", a.pl.Current())
	}
	if !a.selectionActivePeek() || !a.isTrackSelectedPeek(&qqmusic.Track{ID: 103}) || a.selectionCount() != 1 {
		t.Fatalf("Shift+Click did not select row 103: active=%v count=%d", a.selectionActivePeek(), a.selectionCount())
	}
}

// Plain click toggles (including VIP rows), Shift+Click selects a range, Ctrl/Cmd+A selects
// all loaded rows without breaking text input, and route/tab changes clear selection.
func TestSelectionToggleRangeSelectAllAndTextInput(t *testing.T) {
	a, _ := selectionTestPlaylistApp(t)
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	// Cmd+Click row 1 (index 0), Shift+Click row 3 (index 2) selects 1..3 including VIP row 2.
	modClickRow(t, tt, "第一首", ui.Cmd)
	modClickRow(t, tt, "第三首", ui.Shift)
	if got := a.selectionCount(); got != 3 {
		t.Fatalf("range select count = %d, want 3", got)
	}
	if !a.isTrackSelectedPeek(&qqmusic.Track{ID: 101}) || !a.isTrackSelectedPeek(&qqmusic.Track{ID: 102}) || !a.isTrackSelectedPeek(&qqmusic.Track{ID: 103}) {
		t.Fatal("range select missed tracks 101..103 including VIP")
	}

	// Plain click toggles off the VIP row without starting playback or rebuilding the page.
	revBefore := a.viewChanges.Peek()
	if err := tt.Click("第二首VIP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.viewChanges.Peek() != revBefore {
		t.Fatalf("toggling selection bumped viewRevision: %d -> %d", revBefore, a.viewChanges.Peek())
	}
	if a.isTrackSelectedPeek(&qqmusic.Track{ID: 102}) || a.selectionCount() != 2 || a.pl.Current() != nil {
		t.Fatalf("plain click did not toggle VIP row: selected102=%v count=%d cur=%v", a.isTrackSelectedPeek(&qqmusic.Track{ID: 102}), a.selectionCount(), a.pl.Current())
	}

	// Plain click toggles the VIP row back on.
	if err := tt.Click("第二首VIP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.isTrackSelectedPeek(&qqmusic.Track{ID: 102}) || a.selectionCount() != 3 {
		t.Fatal("plain click did not re-select VIP row")
	}

	// Top bar "全选" and "取消全选".
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionCount() != 4 {
		t.Fatalf("select all count = %d, want 4", a.selectionCount())
	}
	if err := tt.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionCount() != 0 {
		t.Fatalf("deselect all count = %d, want 0", a.selectionCount())
	}

	// Cmd/Ctrl+A selects all loaded tracks when no text input is focused.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if !a.selectionActivePeek() || a.selectionCount() != 4 {
		t.Fatalf("Cmd/Ctrl+A did not select all 4 loaded tracks: active=%v count=%d", a.selectionActivePeek(), a.selectionCount())
	}

	// Navigating to another page clears and exits selection.
	if err := tt.Click("首页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() || a.selectionCount() != 0 {
		t.Fatal("route change did not clear selection")
	}

	// Cmd/Ctrl+A inside desktop search input must NOT enter selection mode.
	a.searches[route{page: pageSearch, query: "周杰伦", kind: qqmusic.SearchSongs}] = &searchData{
		res:  qqmusic.SearchResult{Songs: []qqmusic.Track{{ID: 301, Name: "晴天"}}},
		page: paged{loaded: true},
	}
	a.show(route{page: pageSearch, query: "周杰伦", kind: qqmusic.SearchSongs})
	tt.Frame()
	a.searchBox.Focus()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("Cmd/Ctrl+A inside search text input entered multi-select mode")
	}
}

// Floating capsule and right-click batch menu execute PlayNext in list order, PlayNow,
// Download enqueue, AddToPlaylist/NewPlaylist, Like/Unlike complement rule, and auto-exit selection.
func TestSelectionBatchActionsAndRightClickMenu(t *testing.T) {
	origAdd, origLike := addToPlaylist, likeTracks
	defer func() { addToPlaylist, likeTracks = origAdd, origLike }()

	addedCh := make(chan []int64, 4)
	addToPlaylist = func(pid int64, songs ...int64) error {
		cp := append([]int64{pid}, songs...)
		addedCh <- cp
		return nil
	}
	likedCh := make(chan bool, 4)
	likeTracks = func(_ []int64, liked bool) error {
		likedCh <- liked
		return nil
	}

	a, tracks := selectionTestPlaylistApp(t)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }
	a.downloads.executor = func(ctx context.Context, _ qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		<-ctx.Done()
		return downloadedTrack{}, ctx.Err()
	}

	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	// Normal right-click keeps single-track menu (no "立即播放所选").
	if err := tt.RightClick("第一首"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("立即播放所选"); ok {
		t.Fatal("normal right-click showed batch menu item")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// PlayNext preserves current list order even when selected in reverse order, skipping VIP.
	a.pl.Cue([]qqmusic.Track{{ID: 999, Name: "当前播放"}})
	modClickRow(t, tt, "第四首", ui.Cmd)
	modClickRow(t, tt, "第二首VIP", ui.Cmd)
	modClickRow(t, tt, "第一首", ui.Cmd)
	if err := tt.Click("下一首播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("PlayNext did not auto-exit selection")
	}
	q := a.pl.Queue()
	if len(q) != 3 || q[1].ID != tracks[0].ID || q[2].ID != tracks[3].ID {
		t.Fatalf("PlayNextBatch order wrong: %+v", q)
	}

	// Right-click on a selected row opens batch menu with "立即播放所选".
	modClickRow(t, tt, "第三首", ui.Cmd)
	modClickRow(t, tt, "第四首", ui.Cmd)
	if err := tt.RightClick("第三首"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("立即播放所选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("PlayNow did not auto-exit selection")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != 103 || len(a.pl.Queue()) != 2 {
		t.Fatalf("batch PlayNow failed: cur=%v queue=%d", cur, len(a.pl.Queue()))
	}

	// Download enqueues online playable tracks and skips VIP.
	modClickRow(t, tt, "第一首", ui.Cmd)
	modClickRow(t, tt, "第二首VIP", ui.Cmd)
	if err := tt.Click("下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("Download did not auto-exit selection")
	}
	if a.downloads.TaskCount() != 1 {
		t.Fatalf("queued download count = %d, want 1", a.downloads.TaskCount())
	}
	a.downloads.CancelAll()
	tt.Frame()

	// AddToPlaylist via right-click batch menu submenu.
	modClickRow(t, tt, "第一首", ui.Cmd)
	modClickRow(t, tt, "第四首", ui.Cmd)
	if err := tt.RightClick("第一首"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("添加到歌单", "目标歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("AddToPlaylist did not auto-exit selection")
	}
	select {
	case got := <-addedCh:
		if !slices.Equal(got, []int64{20, 101, 104}) {
			t.Fatalf("addToPlaylist got %v, want [20 101 104]", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for addToPlaylist")
	}

	// NewPlaylist via floating capsule menu opens playlist editor with selected tracks.
	modClickRow(t, tt, "第一首", ui.Cmd)
	if err := tt.Click("添加到歌单"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("新建歌单…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() || !a.playlistEditor.open || len(a.playlistEditor.addTracks) != 1 {
		t.Fatalf("new playlist failed: active=%v open=%v tracks=%d", a.selectionActivePeek(), a.playlistEditor.open, len(a.playlistEditor.addTracks))
	}
	a.closePlaylistEditor()
	a.refreshView()
	tt.Frame()

	// Complement rule for Like/Unlike: selecting liked(101) + unliked(104) offers "喜欢".
	modClickRow(t, tt, "第一首", ui.Cmd)
	modClickRow(t, tt, "第四首", ui.Cmd)
	if err := tt.Click("喜欢"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() {
		t.Fatal("Like did not auto-exit selection")
	}
	select {
	case got := <-likedCh:
		if !got {
			t.Fatal("expected batch like=true for mixed selection")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for batch like")
	}
	pumpPosts(t, posted, func() bool { return a.liked[104] })

	// Non-Liked page never shows "取消喜欢" in batch bar or menu: selecting all-liked tracks keeps "喜欢" disabled.
	modClickRow(t, tt, "第一首", ui.Cmd)
	modClickRow(t, tt, "第四首", ui.Cmd)
	tt.Frame()
	caps := a.currentBatchCapabilities()
	if !caps.showLike || caps.canLike || caps.likeLabel != "喜欢" || caps.remove.kind == batchRemoveUnlike {
		t.Fatalf("all-liked selection on non-Liked page caps = %+v, want disabled 喜欢 without unlike", caps)
	}
	if err := tt.RightClick("第一首"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("取消喜欢"); err == nil {
		t.Fatal("non-Liked page batch right-click menu must not include 取消喜欢")
	}
	a.exitSelection()
	tt.Frame()
}

// Loading pages must not let Ctrl/Cmd+A select the previous page's tracks,
// pagination appends refresh the top bar's select-all state, and MID-only recent
// tracks are selectable and removable.
func TestSelectionLoadingCtrlAPaginationAndMIDOnlyRecent(t *testing.T) {
	a, tracks := selectionTestPlaylistApp(t)
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	// Select all on playlist 10, then navigate to an unloaded playlist 999.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if a.selectionCount() != 4 {
		t.Fatalf("initial select-all count = %d, want 4", a.selectionCount())
	}
	a.loadingPl[999] = true
	a.show(route{page: pagePlaylist, id: 999})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if a.selectionActivePeek() || a.selectionCount() != 0 {
		t.Fatalf("Ctrl+A on loading page selected previous page tracks: active=%v count=%d", a.selectionActivePeek(), a.selectionCount())
	}

	// Pagination append while all-selected refreshes top bar from 取消全选 back to 全选.
	a.show(route{page: pagePlaylist, id: 10})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if _, ok := tt.Find("取消全选"); !ok {
		t.Fatal("expected 取消全选 when all 4 tracks selected")
	}
	a.playlists[10].Tracks = append(slices.Clone(tracks), qqmusic.Track{ID: 105, MID: "m105", Name: "第五首", Artists: []qqmusic.Artist{{Name: "E"}}, Duration: 180000})
	a.refreshView()
	tt.Frame()
	if _, ok := tt.Find("全选"); !ok {
		t.Fatal("top bar stayed stale after appending paginated track")
	}
	a.exitSelection()

	// Recent plays with ID==0 && MID!="" can be selected and batch-removed.
	a.recentLoaded = true
	a.recent = []recentPlay{
		{Track: qqmusic.Track{ID: 0, MID: "mid-only-1", Name: "纯MID曲目", Artists: []qqmusic.Artist{{Name: "M"}}, Duration: 180000}},
		{Track: qqmusic.Track{ID: 201, MID: "m201", Name: "普通曲目", Artists: []qqmusic.Artist{{Name: "N"}}, Duration: 180000}},
	}
	a.show(route{page: pageRecent})
	tt.Frame()
	modClickRow(t, tt, "纯MID曲目", ui.Cmd)
	if a.selectionCount() != 1 || !a.isTrackSelectedPeek(&a.recent[0].Track) {
		t.Fatalf("MID-only recent track not selectable: count=%d", a.selectionCount())
	}
	// Clicking 清空历史 while in multi-select must be disabled and NOT clear history.
	_ = tt.Click("清空历史")
	tt.Frame()
	if len(a.recent) != 2 {
		t.Fatalf("清空历史 cleared history during multi-select: len=%d", len(a.recent))
	}
	if err := tt.Click("移除记录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.selectionConfirmOpen() {
		t.Fatal("recent remove did not open confirm dialog")
	}
	a.confirmBatchRemove()
	a.recentWrites.wait()
	if len(a.recent) != 1 || a.recent[0].Track.ID != 201 {
		t.Fatalf("MID-only recent track not removed: %+v", a.recent)
	}
}

// Destructive batch actions always require confirmation, Esc closes only the dialog,
// Liked Songs exposes only one unlike action, and local imported removal preserves disk files.
func TestSelectionDestructiveConfirmDialogs(t *testing.T) {
	origDel, origLike := removeFromPlaylist, likeTracks
	defer func() { removeFromPlaylist, likeTracks = origDel, origLike }()

	removedPl := make(chan []int64, 4)
	removeFromPlaylist = func(_ int64, songs ...int64) error {
		removedPl <- append([]int64(nil), songs...)
		return nil
	}
	unlikeCh := make(chan []int64, 4)
	likeTracks = func(ids []int64, liked bool) error {
		if !liked {
			unlikeCh <- append([]int64(nil), ids...)
		}
		return nil
	}

	a, _ := selectionTestPlaylistApp(t)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	// Editable playlist: confirm dialog appears, Esc cancels ONLY the dialog.
	modClickRow(t, tt, "第一首", ui.Cmd)
	if err := tt.Click("从歌单移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.selectionConfirmOpen() || len(a.playlists[10].Tracks) != 4 {
		t.Fatal("playlist remove did not wait for confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.selectionConfirmOpen() || !a.selectionActivePeek() {
		t.Fatal("Esc on confirm dialog should close dialog while keeping selection active")
	}
	if err := tt.Click("从歌单移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectionActivePeek() || len(a.playlists[10].Tracks) != 3 {
		t.Fatalf("confirmed playlist remove failed: active=%v tracks=%d", a.selectionActivePeek(), len(a.playlists[10].Tracks))
	}

	// Liked songs: only one "取消喜欢" destructive action (no duplicate like button).
	a.show(route{page: pagePlaylist, id: 1})
	tt.Frame()
	modClickRow(t, tt, "第一首", ui.Cmd)
	caps := a.currentBatchCapabilities()
	if caps.showLike || !caps.showRemove || caps.remove.label != "取消喜欢" {
		t.Fatalf("liked songs should show only destructive unlike: %+v", caps)
	}
	if err := tt.Click("取消喜欢"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.selectionConfirmOpen() {
		t.Fatal("liked unlike did not show confirm dialog")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.liked[101] || !a.selectionActivePeek() {
		t.Fatal("cancelling unlike modified liked state or exited selection")
	}
	a.exitSelection()

	// Local downloaded: confirms deleting audio file from disk.
	dl := addLocalDownload(t, a, 501, "待删下载", []byte("audio-bytes"))
	a.show(route{page: pageLocal, tab: localDownloaded})
	tt.Frame()
	modClickRow(t, tt, "待删下载", ui.Cmd)
	if err := tt.Click("删除下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(dl.FilePath); err != nil {
		t.Fatal("file deleted before confirmation")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(dl.FilePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed download delete left file: %v", err)
	}

	// Local cached: confirms removing cached audio.
	addLocalCache(t, a, qqmusic.Track{ID: 601, Name: "待删缓存", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手"}}}, []byte("cache-bytes"))
	a.show(route{page: pageLocal, tab: localCached})
	tt.Frame()
	modClickRow(t, tt, "待删缓存", ui.Cmd)
	if err := tt.Click("移除缓存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.isCached(601) || !a.selectionConfirmOpen() {
		t.Fatal("cache remove did not wait for confirmation")
	}
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.isCached(601) {
		t.Fatal("confirmed cache remove left cached file")
	}

	// Local imported: confirms list-only removal preserving disk file.
	dir := t.TempDir()
	localPath := filepath.Join(dir, "preserve.wav")
	writeLocalTestWAV(t, localPath, "本地保留歌", "歌手", 1, true, true)
	lid := localmusic.TrackID(localPath)
	if _, _, err := a.localMusic.MergeScanned([]localMusicEntry{{
		Track:    qqmusic.Track{ID: lid, Name: "本地保留歌"},
		FilePath: localPath,
		Size:     100,
		Format:   "wav",
	}}); err != nil {
		t.Fatal(err)
	}
	a.show(route{page: pageLocal, tab: localImported})
	tt.Frame()
	modClickRow(t, tt, "本地保留歌", ui.Cmd)
	if err := tt.Click("从列表移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.selectionConfirmOpen() {
		t.Fatal("local imported removal did not open confirm dialog")
	}
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.localMusic.Has(lid) {
		t.Fatal("local track remained in list after confirm")
	}
	if _, err := os.Stat(localPath); err != nil {
		t.Fatalf("local imported removal deleted disk file: %v", err)
	}

	// Recent plays: confirms removing entries.
	a.recordRecent(qqmusic.Track{ID: 701, Name: "最近歌曲"})
	a.show(route{page: pageRecent})
	tt.Frame()
	modClickRow(t, tt, "最近歌曲", ui.Cmd)
	if err := tt.Click("移除记录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.recent) != 0 {
		t.Fatalf("recent remove left entries: %+v", a.recent)
	}
}

// Dynamic "下载中" tab appears only with queued tasks, sidebar badge jumps to it,
// queue controls pause/resume/retry/cancel, and draining returns smoothly to "已下载".
func TestDownloadQueueDesktopUIAndSidebarBadge(t *testing.T) {
	a, _ := localTestApp(t)
	stubPlayerLoads(a)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }

	var failNext atomic.Bool
	failNext.Store(true)
	a.downloads.executor = func(ctx context.Context, tr qqmusic.Track, _ string, onProgress func(int64, int64)) (downloadedTrack, error) {
		onProgress(50, 100)
		if tr.ID == 2 && failNext.Load() {
			return downloadedTrack{}, errors.New("network")
		}
		<-ctx.Done()
		return downloadedTrack{}, ctx.Err()
	}

	a.route = route{page: pageHome}
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	// No tasks: "下载中" tab is absent on Local & Downloads.
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("下载中 1") || tt.HasText("下载中 2") {
		t.Fatal("downloading tab appeared with no tasks")
	}

	// Go home, enqueue 2 tasks (task 2 fails immediately), verify sidebar jumps straight to "下载中".
	a.switchRoot(route{page: pageHome})
	tt.Frame()
	a.enqueueDownloads([]qqmusic.Track{
		{ID: 1, Name: "下载任务一", Artists: []qqmusic.Artist{{Name: "歌手"}}},
		{ID: 2, Name: "下载任务二", Artists: []qqmusic.Artist{{Name: "歌手"}}},
	})
	pumpPosts(t, posted, func() bool {
		st, ok := a.downloads.TaskStatus(2)
		return ok && st == downloadFailed
	})
	tt.Frame()
	if err := tt.Click("本地与下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.page != pageLocal || a.route.tab != localDownloading {
		t.Fatalf("sidebar with tasks did not jump to localDownloading: %+v", a.route)
	}
	if !tt.HasText("下载任务一") || !tt.HasText("下载任务二") {
		t.Fatal("download queue rows missing")
	}
	if _, ok := tt.Find("重试失败"); !ok {
		t.Fatal("retry failed button missing when a task failed")
	}

	// Pause all -> Resume all -> Retry failed -> Cancel all drains back to localDownloaded.
	if err := tt.Click("全部暂停"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st, _ := a.downloads.TaskStatus(1); st != downloadPaused {
		t.Fatalf("task 1 status = %s, want paused", st)
	}
	failNext.Store(false)
	if err := tt.Click("重试失败"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st, _ := a.downloads.TaskStatus(2); st != downloadQueued && st != downloadRunning {
		t.Fatalf("task 2 status after retry = %s", st)
	}
	if err := tt.Click("取消全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.downloads.HasTasks() {
		t.Fatal("cancel all left tasks")
	}
	if a.route.page != pageLocal || a.route.tab != localDownloaded {
		t.Fatalf("draining queue did not return to localDownloaded: %+v", a.route)
	}
}
