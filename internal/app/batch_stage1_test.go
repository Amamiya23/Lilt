package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/localmusic"
	"lilt/internal/qqmusic"
)

func waitCond(t *testing.T, timeout time.Duration, fn func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

func writeFakeAudio(t *testing.T, dir string, id int64, data []byte) downloadedTrack {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-exhigh.mp3", id))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return downloadedTrack{
		Track:        qqmusic.Track{ID: id, Name: fmt.Sprintf("Song %d", id)},
		Quality:      "exhigh",
		FilePath:     path,
		Size:         int64(len(data)),
		DownloadedAt: time.Now(),
		Format:       "mp3",
		Ext:          ".mp3",
	}
}

// The download queue runs at most 3 downloads simultaneously and promotes queued items as slots free up.
func TestDownloadQueueConcurrencyLimit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	m := newDownloadManager(dir)
	defer m.Close()

	var current, maxSeen atomic.Int32
	gates := make(map[int64]chan struct{})
	var mu sync.Mutex
	for i := int64(1); i <= 6; i++ {
		gates[i] = make(chan struct{})
	}
	m.executor = func(ctx context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		n := current.Add(1)
		for {
			prev := maxSeen.Load()
			if n <= prev || maxSeen.CompareAndSwap(prev, n) {
				break
			}
		}
		defer current.Add(-1)
		mu.Lock()
		ch := gates[tr.ID]
		mu.Unlock()
		select {
		case <-ch:
			return writeFakeAudio(t, dir, tr.ID, []byte("ok")), nil
		case <-ctx.Done():
			return downloadedTrack{}, ctx.Err()
		}
	}

	tracks := make([]qqmusic.Track, 6)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Track %d", i+1)}
	}
	res := m.Enqueue(tracks, "exhigh", nil)
	if res.Queued != 6 {
		t.Fatalf("Queued=%d, want 6", res.Queued)
	}
	waitCond(t, 2*time.Second, func() bool { return current.Load() == 3 }, "expected 3 concurrent downloads")
	time.Sleep(30 * time.Millisecond)
	if maxSeen.Load() != 3 {
		t.Fatalf("max concurrent=%d, want 3", maxSeen.Load())
	}
	if active := m.ActiveTaskCount(); active != 6 {
		t.Fatalf("ActiveTaskCount=%d, want 6", active)
	}
	close(gates[1])
	waitCond(t, 2*time.Second, func() bool { return m.TaskCount() == 5 && current.Load() == 3 }, "expected slot refill to keep 3 active")
	for i := int64(2); i <= 6; i++ {
		close(gates[i])
	}
	waitCond(t, 2*time.Second, func() bool { return m.TaskCount() == 0 }, "expected all tasks to finish")
	if maxSeen.Load() > 3 {
		t.Fatalf("concurrency exceeded 3: %d", maxSeen.Load())
	}
}

// Per-task and global pause, resume, cancel, retry, and clear-failed controls transition tasks and cancel active contexts.
func TestDownloadQueuePauseResumeCancelRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	m := newDownloadManager(dir)
	defer m.Close()

	cancelled := make(chan int64, 8)
	var failID atomic.Int64
	failID.Store(2)
	started := make(chan int64, 8)
	release := make(chan struct{})
	m.executor = func(ctx context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		started <- tr.ID
		if failID.Load() == tr.ID {
			return downloadedTrack{}, errors.New("boom")
		}
		select {
		case <-release:
			return writeFakeAudio(t, dir, tr.ID, []byte("ok")), nil
		case <-ctx.Done():
			cancelled <- tr.ID
			return downloadedTrack{}, ctx.Err()
		}
	}

	m.Enqueue([]qqmusic.Track{{ID: 1}, {ID: 2}, {ID: 3}}, "exhigh", nil)
	waitCond(t, 2*time.Second, func() bool {
		st, ok := m.TaskStatus(2)
		return ok && st == downloadFailed
	}, "task 2 should fail")

	if !m.Pause(1) {
		t.Fatal("Pause(1) returned false")
	}
	select {
	case id := <-cancelled:
		if id != 1 {
			t.Fatalf("cancelled wrong id=%d", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Pause did not cancel running context")
	}
	if st, _ := m.TaskStatus(1); st != downloadPaused {
		t.Fatalf("task 1 status=%s, want paused", st)
	}

	if got := m.PauseAll(); got != 1 { // task 3 is running
		t.Fatalf("PauseAll=%d, want 1", got)
	}
	if !m.Resume(1) {
		t.Fatal("Resume(1) returned false")
	}
	failID.Store(0)
	if got := m.RetryFailed(); got != 1 {
		t.Fatalf("RetryFailed=%d, want 1", got)
	}
	if !m.Cancel(3) {
		t.Fatal("Cancel(3) returned false")
	}
	close(release)
	waitCond(t, 2*time.Second, func() bool { return m.TaskCount() == 0 }, "resumed tasks should finish")

	// Verify ClearFailed and CancelAll.
	failID.Store(10)
	m.Enqueue([]qqmusic.Track{{ID: 10}}, "exhigh", nil)
	waitCond(t, 2*time.Second, func() bool {
		st, ok := m.TaskStatus(10)
		return ok && st == downloadFailed
	}, "task 10 should fail")
	if got := m.ClearFailed(); got != 1 || m.HasTasks() {
		t.Fatalf("ClearFailed=%d HasTasks=%v", got, m.HasTasks())
	}
	m.Enqueue([]qqmusic.Track{{ID: 20}, {ID: 21}}, "exhigh", nil)
	if got := m.CancelAll(); got != 2 || m.HasTasks() {
		t.Fatalf("CancelAll=%d HasTasks=%v", got, m.HasTasks())
	}
}

// Unfinished tasks persist to downloads-queue.json, restore as paused on restart, keep failed status, and filter completed songs.
func TestDownloadQueuePersistsAndRestoresPaused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	m := newDownloadManager(dir)
	done := writeFakeAudio(t, dir, 1, []byte("done"))
	if err := m.Put(done); err != nil {
		t.Fatal(err)
	}
	queueFile := downloadQueueFile{
		Version: downloadQueueVersion,
		Tasks: []downloadTask{
			{Track: qqmusic.Track{ID: 1, Name: "Already Done"}, Quality: "exhigh", Status: downloadQueued},
			{Track: qqmusic.Track{ID: 2, Name: "Was Running"}, Quality: "lossless", Status: downloadRunning, BytesDone: 500},
			{Track: qqmusic.Track{ID: 3, Name: "Was Queued"}, Quality: "exhigh", Status: downloadQueued},
			{Track: qqmusic.Track{ID: 4, Name: "Was Failed"}, Quality: "exhigh", Status: downloadFailed, Err: "network"},
		},
	}
	b, _ := json.Marshal(queueFile)
	if err := os.WriteFile(filepath.Join(dir, downloadQueueFileName), b, 0o600); err != nil {
		t.Fatal(err)
	}
	m.Close()

	reloaded := newDownloadManager(dir)
	defer reloaded.Close()
	tasks := reloaded.Tasks()
	if len(tasks) != 3 {
		t.Fatalf("restored tasks=%+v, want 3", tasks)
	}
	if tasks[0].Track.ID != 2 || tasks[0].Status != downloadPaused || tasks[0].BytesDone != 0 {
		t.Fatalf("task 2=%+v, want paused with reset BytesDone", tasks[0])
	}
	if tasks[1].Track.ID != 3 || tasks[1].Status != downloadPaused {
		t.Fatalf("task 3=%+v, want paused", tasks[1])
	}
	if tasks[2].Track.ID != 4 || tasks[2].Status != downloadFailed || tasks[2].Err != "network" {
		t.Fatalf("task 4=%+v, want failed preserving Err", tasks[2])
	}
}

// Enqueue classifies local, unplayable, cached-unplayable, downloaded, queued, and paused tracks and formats a concise summary toast.
func TestDownloadQueueEnqueueClassificationAndToast(t *testing.T) {
	a, _ := localTestApp(t)
	stubDownloadCompanions(t)
	done := writeFakeAudio(t, a.downloads.Directory(), 1, []byte("done"))
	if err := a.downloads.Put(done); err != nil {
		t.Fatal(err)
	}
	seedAppCache(t, a.pl.Cache, 3, "exhigh", []byte("cached"))

	release := make(chan struct{})
	defer close(release)
	a.downloads.executor = func(ctx context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		<-ctx.Done()
		return downloadedTrack{}, ctx.Err()
	}

	local := qqmusic.Track{ID: localmusic.TrackID("local.mp3"), Name: "Local"}
	unplayable := qqmusic.Track{ID: 2, Name: "No Rights", Privilege: &qqmusic.Privilege{St: -1, Pl: 0}}
	cachedUnplayable := qqmusic.Track{ID: 3, Name: "Cached No Rights", Privilege: &qqmusic.Privilege{St: -1, Pl: 0}}
	fresh := qqmusic.Track{ID: 4, Name: "Fresh"}

	res := a.enqueueDownloads([]qqmusic.Track{
		done.Track,
		local,
		unplayable,
		cachedUnplayable,
		fresh,
		fresh, // duplicate in queue
	})
	if res.Queued != 2 || res.SkippedDownloaded != 1 || res.SkippedLocal != 1 || res.SkippedUnplayable != 1 || res.SkippedInQueue != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if a.toast == "" {
		t.Fatal("expected summary toast")
	}

	a.downloads.Pause(4)
	res2 := a.enqueueDownloads([]qqmusic.Track{fresh})
	if res2.Resumed != 1 || res2.Queued != 0 {
		t.Fatalf("expected paused track to resume: %+v", res2)
	}
	a.downloads.Close()
}

// Completing a batch uses debounced index writes rather than synchronously rewriting downloads.json per track.
func TestDownloadQueueDeferredIndexSave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	m := newDownloadManager(dir)
	m.saveDelay = 5 * time.Second
	defer m.Close()
	m.executor = func(_ context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		return writeFakeAudio(t, dir, tr.ID, []byte("audio")), nil
	}
	tracks := []qqmusic.Track{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}
	m.Enqueue(tracks, "exhigh", nil)
	waitCond(t, 2*time.Second, func() bool { return m.TaskCount() == 0 }, "batch should finish")
	if writes := m.indexWrites.Load(); writes != 0 {
		t.Fatalf("expected deferred index write before Flush, got %d writes", writes)
	}
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	if writes := m.indexWrites.Load(); writes != 1 {
		t.Fatalf("expected single flushed index write, got %d", writes)
	}
}

// Batch playlist helpers deduplicate, skip local tracks, add/remove in one RPC, and roll back removals on error.
func TestBatchPlaylistAddRemoveAndCreate(t *testing.T) {
	origAdd, origDel, origCreate := addToPlaylist, removeFromPlaylist, createPlaylist
	defer func() {
		addToPlaylist, removeFromPlaylist, createPlaylist = origAdd, origDel, origCreate
	}()
	addedCh := make(chan []int64, 4)
	addToPlaylist = func(_ int64, songs ...int64) error {
		cp := append([]int64(nil), songs...)
		addedCh <- cp
		return nil
	}
	removeErr := errors.New("denied")
	removedCh := make(chan []int64, 4)
	removeFromPlaylist = func(_ int64, songs ...int64) error {
		cp := append([]int64(nil), songs...)
		removedCh <- cp
		return removeErr
	}
	createPlaylist = func(name string) (*qqmusic.Playlist, error) {
		return &qqmusic.Playlist{ID: 55, Name: name}, nil
	}

	a := editTestApp()
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	drainUntil := func(done func() bool, msg string) {
		deadline := time.After(2 * time.Second)
		for !done() {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatal(msg)
			}
		}
	}

	local := qqmusic.Track{ID: localmusic.TrackID("a.mp3"), Name: "Local"}
	t1 := qqmusic.Track{ID: 1, Name: "One"}
	t2 := qqmusic.Track{ID: 2, Name: "Two"}
	a.addTracksToPlaylist(11, []qqmusic.Track{t1, local, t2, t1})
	drainUntil(func() bool { return a.toast == "已添加 2 首到歌单，跳过 1 首本地歌曲" }, "timed out waiting for batch add")
	if added := <-addedCh; !slices.Equal(added, []int64{1, 2}) {
		t.Fatalf("added=%v, want [1 2]", added)
	}

	// Failed removal rolls back optimistic delete.
	a.toast = ""
	a.removeTracksFromPlaylist(10, []qqmusic.Track{t1, t2})
	if len(a.playlists[10].Tracks) != 0 {
		t.Fatalf("expected optimistic removal, got %v", a.playlists[10].Tracks)
	}
	drainUntil(func() bool { return a.toast == "移除失败，请稍后再试" }, "timed out waiting for batch remove rollback")
	if removed := <-removedCh; !slices.Equal(removed, []int64{1, 2}) || len(a.playlists[10].Tracks) != 2 {
		t.Fatalf("rollback failed: removed=%v tracks=%v", removed, a.playlists[10].Tracks)
	}

	// Creating a playlist with multiple tracks adds them after creation.
	a.newPlaylistWithTracks([]qqmusic.Track{t1, t2, local})
	a.playlistEditor.name = "Batch"
	a.submitPlaylistEditor()
	deadline := time.After(2 * time.Second)
	var createdAdded []int64
waitAdd:
	for {
		select {
		case createdAdded = <-addedCh:
			break waitAdd
		case fn := <-posted:
			fn()
		case <-deadline:
			t.Fatal("timed out waiting for batch add after playlist creation")
		}
	}
	if !slices.Equal(createdAdded, []int64{1, 2}) {
		t.Fatalf("created playlist added=%v, want [1 2]", createdAdded)
	}
}

// batchLikeIntent follows the complement rule and setTracksLiked skips matching/local tracks and rolls back on failure.
func TestBatchLikeIntentAndSetTracksLiked(t *testing.T) {
	orig := likeTracks
	defer func() { likeTracks = orig }()

	a := editTestApp()
	a.liked = map[int64]bool{1: true}
	local := qqmusic.Track{ID: localmusic.TrackID("x.mp3"), Name: "Local"}
	t1 := qqmusic.Track{ID: 1, Name: "Liked"}
	t2 := qqmusic.Track{ID: 2, Name: "Unliked"}

	if n, like := a.batchLikeIntent([]qqmusic.Track{local}, false); n != 0 || !like {
		t.Fatalf("all local intent = (%d, %v), want (0, true)", n, like)
	}
	if n, like := a.batchLikeIntent([]qqmusic.Track{t1, t2, local}, false); n != 1 || !like {
		t.Fatalf("mixed intent = (%d, %v), want (1, true)", n, like)
	}
	if n, like := a.batchLikeIntent([]qqmusic.Track{t1}, false); n != 0 || !like {
		t.Fatalf("all liked non-Liked-page intent = (%d, %v), want (0, true)", n, like)
	}
	if n, like := a.batchLikeIntent([]qqmusic.Track{t1, t2}, true); n != 2 || like {
		t.Fatalf("inLikedPage intent = (%d, %v), want (2, false)", n, like)
	}

	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	var calledIDs []int64
	var calledLike bool
	retErr := errors.New("network")
	likeTracks = func(ids []int64, liked bool) error {
		calledIDs = append([]int64(nil), ids...)
		calledLike = liked
		return retErr
	}
	a.setTracksLiked([]qqmusic.Track{t1, t2, local}, true)
	if !a.liked[2] {
		t.Fatal("expected optimistic like for track 2")
	}
	fn := <-posted
	fn()
	if !slices.Equal(calledIDs, []int64{2}) || !calledLike {
		t.Fatalf("likeTracks called with (%v, %v), want ([2], true)", calledIDs, calledLike)
	}
	if a.liked[2] || !a.liked[1] {
		t.Fatalf("rollback incorrect: liked=%v", a.liked)
	}
}

// Batch removal helpers delete downloads, cache entries, list-only local tracks, and recent entries in one save each.
func TestBatchRemovals(t *testing.T) {
	a, dir := localTestApp(t)

	// Downloads.
	d1 := writeFakeAudio(t, a.downloads.Directory(), 1, []byte("1"))
	d2 := writeFakeAudio(t, a.downloads.Directory(), 2, []byte("2"))
	_ = a.downloads.Put(d1)
	_ = a.downloads.Put(d2)
	a.removeDownloads([]int64{1, 2})
	if len(a.downloads.List()) != 0 {
		t.Fatalf("downloads not removed: %v", a.downloads.List())
	}

	// Cached tracks.
	seedAppCache(t, a.pl.Cache, 11, "exhigh", []byte("a"))
	seedAppCache(t, a.pl.Cache, 12, "exhigh", []byte("b"))
	a.cachedTracks.remember(qqmusic.Track{ID: 11, Name: "C11"})
	a.cachedTracks.remember(qqmusic.Track{ID: 12, Name: "C12"})
	a.cachedTracks.reconcile(a.pl.Cache)
	a.removeCachedTracks([]int64{11, 12})
	if a.isCached(11) || a.isCached(12) {
		t.Fatal("cached tracks were not removed")
	}

	// Local music list removal preserves disk files.
	localFile := filepath.Join(dir, "keep.mp3")
	if err := os.WriteFile(localFile, []byte("local-audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	lid := localmusic.TrackID(localFile)
	_, _, err := a.localMusic.MergeScanned([]localMusicEntry{{
		Track:    qqmusic.Track{ID: lid, Name: "Keep"},
		FilePath: localFile,
		Size:     11,
		Format:   "mp3",
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.removeLocalMusicTracks([]int64{lid})
	if a.localMusic.Has(lid) {
		t.Fatal("local track remained in list")
	}
	if _, err := os.Stat(localFile); err != nil {
		t.Fatalf("local audio file on disk should be preserved: %v", err)
	}

	// Recent tracks.
	a.recentLoaded = true
	a.recent = []recentPlay{
		{Track: qqmusic.Track{ID: 1, Name: "R1"}},
		{Track: qqmusic.Track{ID: 2, Name: "R2"}},
		{Track: qqmusic.Track{ID: 3, Name: "R3"}},
	}
	a.removeRecentTracks([]qqmusic.Track{{ID: 1}, {ID: 3}})
	a.recentWrites.wait()
	if len(a.recent) != 1 || a.recent[0].Track.ID != 2 {
		t.Fatalf("recent after batch removal = %+v", a.recent)
	}
}

// Download byte progress callbacks must NOT bump viewRevision or structural downloadRevision.
func TestDownloadProgressDoesNotBumpViewRevision(t *testing.T) {
	a, _ := localTestApp(t)
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	a.viewChanges = ui.NewSignal(uint64(0))
	a.downloadChanges = ui.NewSignal(uint64(0))

	viewBefore := a.viewChanges.Peek()
	structBefore := a.downloadChanges.Peek()
	sig := a.downloadProgressSignal(501, 0, 1000)

	a.enqueueDownloadProgress(501, 250, 1000)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for progress postDownload")
	}
	if got := sig.Peek(); got.Done != 250 || got.Total != 1000 {
		t.Fatalf("progress signal = %+v, want {250 1000}", got)
	}
	if a.viewChanges.Peek() != viewBefore {
		t.Fatalf("onProgress bumped viewRevision: %d -> %d", viewBefore, a.viewChanges.Peek())
	}
	if a.downloadChanges.Peek() != structBefore {
		t.Fatalf("onProgress bumped structural downloadRevision: %d -> %d", structBefore, a.downloadChanges.Peek())
	}
}

// Cancelling or pausing a blocked download and immediately re-enqueueing/resuming
// the same track ID serializes cleanup so the old worker cannot corrupt the new task or files.
func TestDownloadCancelAndPauseRaceWithSameID(t *testing.T) {
	dir := t.TempDir()
	m := newDownloadManager(dir)
	defer m.Close()
	m.saveDelay = 10 * time.Millisecond
	m.queueSaveDelay = 10 * time.Millisecond

	attempt1Started := make(chan struct{})
	attempt1Release := make(chan struct{})
	attempt2Started := make(chan struct{})
	attempt2Done := make(chan struct{})
	var attempt atomic.Int32
	m.executor = func(ctx context.Context, tr qqmusic.Track, quality string, _ func(int64, int64)) (downloadedTrack, error) {
		n := attempt.Add(1)
		if n == 1 {
			close(attempt1Started)
			<-attempt1Release
			return writeFakeAudio(t, dir, tr.ID, []byte("old-attempt")), nil
		}
		close(attempt2Started)
		entry := writeFakeAudio(t, dir, tr.ID, []byte("new-attempt-payload"))
		return entry, nil
	}
	m.onComplete = func(id int64, err error) {
		if err == nil && attempt.Load() >= 2 {
			close(attempt2Done)
		}
	}

	tr := qqmusic.Track{ID: 77, Name: "RaceTrack"}
	m.Enqueue([]qqmusic.Track{tr}, "exhigh", nil)
	<-attempt1Started

	// Cancel and immediately re-enqueue the exact same ID while attempt 1 is still blocked.
	if !m.Cancel(77) {
		t.Fatal("Cancel(77) returned false")
	}
	m.Enqueue([]qqmusic.Track{tr}, "exhigh", nil)

	// Attempt 2 must NOT start until attempt 1 has exited and cleaned up.
	select {
	case <-attempt2Started:
		t.Fatal("attempt 2 started before blocked attempt 1 exited and cleaned up")
	case <-time.After(40 * time.Millisecond):
	}

	// Release attempt 1; attempt 1's stale cleanup must finish, then attempt 2 runs and succeeds.
	close(attempt1Release)
	select {
	case <-attempt2Done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for attempt 2 to complete after attempt 1 released")
	}
	got, ok := m.Get(77)
	if !ok {
		t.Fatal("new attempt download missing from index")
	}
	data, err := os.ReadFile(got.FilePath)
	if err != nil || string(data) != "new-attempt-payload" {
		t.Fatalf("final file corrupted: err=%v data=%q", err, string(data))
	}

	// Sub-case 2: Pause + immediate Resume while blocked must serialize cleanup too.
	dir2 := t.TempDir()
	m2 := newDownloadManager(dir2)
	defer m2.Close()
	m2.saveDelay = 10 * time.Millisecond
	m2.queueSaveDelay = 10 * time.Millisecond
	p1Started := make(chan struct{})
	p1Release := make(chan struct{})
	p2Started := make(chan struct{})
	p2Done := make(chan struct{})
	var pAttempt atomic.Int32
	m2.executor = func(_ context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		if pAttempt.Add(1) == 1 {
			close(p1Started)
			<-p1Release
			return writeFakeAudio(t, dir2, tr.ID, []byte("paused-old")), nil
		}
		close(p2Started)
		return writeFakeAudio(t, dir2, tr.ID, []byte("resumed-new")), nil
	}
	m2.onComplete = func(_ int64, err error) {
		if err == nil && pAttempt.Load() >= 2 {
			close(p2Done)
		}
	}
	m2.Enqueue([]qqmusic.Track{{ID: 78, Name: "PauseRace"}}, "exhigh", nil)
	<-p1Started
	if !m2.Pause(78) || !m2.Resume(78) {
		t.Fatal("Pause+Resume failed")
	}
	select {
	case <-p2Started:
		t.Fatal("resumed attempt started before paused attempt exited")
	case <-time.After(40 * time.Millisecond):
	}
	close(p1Release)
	select {
	case <-p2Done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for resumed attempt")
	}
	if got2, ok := m2.Get(78); !ok {
		t.Fatal("resumed download missing from index")
	} else if b, err := os.ReadFile(got2.FilePath); err != nil || string(b) != "resumed-new" {
		t.Fatalf("resumed file corrupted: err=%v data=%q", err, string(b))
	}

	// Sub-case 3: Cancel + re-enqueue while attempt 1 has returned from executor
	// and is queued in dispatchDone waiting to commit.
	dir3 := t.TempDir()
	m3 := newDownloadManager(dir3)
	defer m3.Close()
	m3.saveDelay = 10 * time.Millisecond
	m3.queueSaveDelay = 10 * time.Millisecond
	pendingDispatch := make(chan func(), 4)
	d2Started := make(chan struct{})
	d2Done := make(chan struct{})
	var dAttempt atomic.Int32
	m3.dispatchDone = func(fn func()) { pendingDispatch <- fn }
	m3.executor = func(_ context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		if dAttempt.Add(1) == 1 {
			return writeFakeAudio(t, dir3, tr.ID, []byte("dispatch-old")), nil
		}
		close(d2Started)
		return writeFakeAudio(t, dir3, tr.ID, []byte("dispatch-new")), nil
	}
	m3.onComplete = func(_ int64, err error) {
		if err == nil && dAttempt.Load() >= 2 {
			close(d2Done)
		}
	}
	tr3 := qqmusic.Track{ID: 79, Name: "DispatchRace"}
	m3.Enqueue([]qqmusic.Track{tr3}, "exhigh", nil)
	var firstCommit func()
	select {
	case firstCommit = <-pendingDispatch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for attempt 1 dispatchDone")
	}
	// Cancel and re-enqueue BEFORE firstCommit runs on UI thread.
	m3.Cancel(79)
	m3.Enqueue([]qqmusic.Track{tr3}, "exhigh", nil)
	select {
	case <-d2Started:
		t.Fatal("attempt 2 started while attempt 1 dispatchDone was still pending")
	case <-time.After(40 * time.Millisecond):
	}
	// Running stale firstCommit cleans up and releases activeID so attempt 2 runs.
	firstCommit()
	select {
	case secondCommit := <-pendingDispatch:
		secondCommit()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for attempt 2 dispatchDone")
	}
	select {
	case <-d2Done:
	case <-time.After(2 * time.Second):
		t.Fatal("attempt 2 did not complete")
	}
	if got3, ok := m3.Get(79); !ok {
		t.Fatal("attempt 2 download missing")
	} else if b, err := os.ReadFile(got3.FilePath); err != nil || string(b) != "dispatch-new" {
		t.Fatalf("dispatch-race file corrupted: err=%v data=%q", err, string(b))
	}
}

// PauseActiveIDs + ResumeIDs only pauses and resumes active tasks, leaving user-paused and failed tasks untouched.
func TestDownloadPauseActiveAndResumeIDsPreservesUserStates(t *testing.T) {
	dir := t.TempDir()
	m := newDownloadManager(dir)
	defer m.Close()

	block := make(chan struct{})
	defer close(block)
	m.executor = func(ctx context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		if tr.ID == 3 {
			return downloadedTrack{}, errors.New("boom")
		}
		select {
		case <-ctx.Done():
			return downloadedTrack{}, ctx.Err()
		case <-block:
			return writeFakeAudio(t, dir, tr.ID, []byte("ok")), nil
		}
	}
	m.Enqueue([]qqmusic.Track{{ID: 1, Name: "Active"}, {ID: 2, Name: "UserPaused"}, {ID: 3, Name: "Failed"}}, "exhigh", nil)
	waitCond(t, 2*time.Second, func() bool {
		s, ok := m.TaskStatus(3)
		return ok && s == downloadFailed
	}, "task 3 did not fail")
	m.Pause(2)

	paused := m.PauseActiveIDs()
	if !slices.Equal(paused, []int64{1}) {
		t.Fatalf("PauseActiveIDs = %v, want [1]", paused)
	}
	if s, _ := m.TaskStatus(1); s != downloadPaused {
		t.Fatalf("task 1 status = %v, want paused", s)
	}
	m.ResumeIDs(paused)
	if s, _ := m.TaskStatus(2); s != downloadPaused {
		t.Fatalf("user-paused task 2 was resumed: status=%v", s)
	}
	if s, _ := m.TaskStatus(3); s != downloadFailed {
		t.Fatalf("failed task 3 was retried: status=%v", s)
	}
	if s, _ := m.TaskStatus(1); s != downloadQueued && s != downloadRunning {
		t.Fatalf("active task 1 was not resumed: status=%v", s)
	}
}

// Persisting downloads-queue.json after task completion flushes downloads.json first,
// so a completed track is never dropped from the queue before its index is on disk.
func TestDownloadIndexPersistedBeforeQueueShrink(t *testing.T) {
	dir := t.TempDir()
	m := newDownloadManager(dir)
	defer m.Close()
	m.saveDelay = time.Hour // keep index save timer dormant to prove queue save flushes index first
	m.queueSaveDelay = 20 * time.Millisecond

	doneCh := make(chan struct{})
	m.executor = func(_ context.Context, tr qqmusic.Track, _ string, _ func(int64, int64)) (downloadedTrack, error) {
		return writeFakeAudio(t, dir, tr.ID, []byte("ordered-save")), nil
	}
	m.onComplete = func(_ int64, err error) {
		if err == nil {
			close(doneCh)
		}
	}
	m.Enqueue([]qqmusic.Track{{ID: 88, Name: "Ordered"}}, "exhigh", nil)
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for download completion")
	}
	// Wait past queueSaveDelay (20ms) while index saveDelay is 1 hour.
	time.Sleep(80 * time.Millisecond)

	reloaded := newDownloadManager(dir)
	if _, ok := reloaded.Get(88); !ok {
		t.Fatal("completed download 88 lost on reload because queue saved before downloads.json")
	}
}

// RemoveMany preserves index, cover, and lyrics for entries whose audio file fails to delete.
func TestDownloadRemoveManyPreservesFailedFileIndex(t *testing.T) {
	origRemove := removeDownloadFile
	defer func() { removeDownloadFile = origRemove }()

	a, _ := localTestApp(t)
	d1 := writeFakeAudio(t, a.downloads.Directory(), 1, []byte("keep-locked"))
	d2 := writeFakeAudio(t, a.downloads.Directory(), 2, []byte("delete-ok"))
	cover1 := filepath.Join(a.downloads.Directory(), "1-cover.img")
	if err := os.WriteFile(cover1, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	d1.CoverPath = cover1
	_ = a.downloads.Put(d1)
	_ = a.downloads.Put(d2)

	removeDownloadFile = func(path string) error {
		if path == d1.FilePath {
			return errors.New("file locked")
		}
		return os.Remove(path)
	}
	a.removeDownloads([]int64{1, 2})

	if _, ok := a.downloads.Get(1); !ok {
		t.Fatal("locked track 1 index was lost when file deletion failed")
	}
	if _, err := os.Stat(cover1); err != nil {
		t.Fatalf("locked track 1 cover was deleted despite audio delete failure: %v", err)
	}
	if _, ok := a.downloads.Get(2); ok {
		t.Fatal("track 2 should have been removed")
	}
	if a.toast != "已删除 1 首下载，1 首删除失败" {
		t.Fatalf("partial remove toast = %q", a.toast)
	}
}

// Partial BatchError in batch like and playlist remove keeps confirmed IDs, rolls back only failures,
// protects unrelated likes during uncertain server resync, and defers playlist refresh until overlapping edits settle.
func TestBatchPartialFailureKeepsConfirmedIDs(t *testing.T) {
	origLike, origDel, origDetail, origMine := likeTracks, removeFromPlaylist, playlistDetail, userPlaylists
	defer func() {
		likeTracks, removeFromPlaylist, playlistDetail, userPlaylists = origLike, origDel, origDetail, origMine
	}()

	refreshCalls := make(chan int64, 4)
	var serverTracks []qqmusic.Track
	var serverMu sync.Mutex
	playlistDetail = func(id int64) (*qqmusic.Playlist, error) {
		refreshCalls <- id
		serverMu.Lock()
		cp := slices.Clone(serverTracks)
		serverMu.Unlock()
		return &qqmusic.Playlist{ID: id, Name: "当前歌单", Tracks: cp}, nil
	}
	userPlaylists = func(int64) ([]qqmusic.Playlist, []qqmusic.Playlist, error) {
		return []qqmusic.Playlist{{ID: 1, Name: "我喜欢", SpecialType: 5}, {ID: 10, Name: "当前歌单"}}, nil, nil
	}

	a, _ := selectionTestPlaylistApp(t)
	a.pl.Cache = nil
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }
	a.liked = map[int64]bool{}

	drainUntil := func(cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !cond() {
			select {
			case fn := <-posted:
				fn()
			case <-time.After(time.Until(deadline)):
				t.Fatal("timed out draining posted callbacks")
			}
		}
	}

	likeTracks = func(ids []int64, liked bool) error {
		return &qqmusic.BatchError{Succeeded: []int64{101}, Err: errors.New("chunk 2 failed")}
	}
	a.setTracksLiked([]qqmusic.Track{{ID: 101}, {ID: 103}}, true)
	drainUntil(func() bool { return a.toast != "" })
	if !a.liked[101] || a.liked[103] {
		t.Fatalf("partial like rollback wrong: liked=%v", a.liked)
	}
	if a.toast != "已喜欢 1 首，1 首失败" {
		t.Fatalf("partial like toast = %q", a.toast)
	}

	serverMu.Lock()
	serverTracks = []qqmusic.Track{{ID: 102, Name: "VIP"}, {ID: 103, Name: "C"}, {ID: 104, Name: "D"}}
	serverMu.Unlock()
	removeFromPlaylist = func(pid int64, songs ...int64) error {
		return &qqmusic.BatchError{Succeeded: []int64{101}, Err: errors.New("chunk 2 failed")}
	}
	a.toast = ""
	a.removeTracksFromPlaylist(10, []qqmusic.Track{{ID: 101}, {ID: 103}})
	drainUntil(func() bool { return a.toast == "已移除 1 首，1 首失败" })
	var remain []int64
	for _, tr := range a.playlists[10].Tracks {
		remain = append(remain, tr.ID)
	}
	if slices.Contains(remain, 101) || !slices.Contains(remain, 103) {
		t.Fatalf("partial playlist remove wrong: remain=%v (want 101 removed, 103 restored)", remain)
	}
	select {
	case <-refreshCalls:
	case <-time.After(2 * time.Second):
		t.Fatal("expected controlled playlistDetail refresh after partial remove")
	}
	drainUntil(func() bool { return !a.refreshingPl[10] })

	// Uncertain batch like forces authoritative server reload (bypassing cache),
	// preserves newer toggles on batch targets (104), AND preserves unrelated likes outside the batch (999).
	origReadLiked := readLikedIDs
	defer func() { readLikedIDs = origReadLiked }()
	readGate := make(chan struct{})
	readStarted := make(chan struct{}, 1)
	readLikedIDs = func(uid int64) ([]int64, error) {
		readStarted <- struct{}{}
		<-readGate
		// Server snapshot does NOT contain unrelated track 999 (liked while resync was in flight),
		// and DOES contain 103 (whose batch write actually succeeded on server).
		return []int64{101, 103}, nil
	}
	likeTracks = func(ids []int64, liked bool) error {
		return &qqmusic.BatchError{Uncertain: true, Err: errors.New("verify timeout")}
	}
	a.liked = map[int64]bool{101: true}
	a.toast = ""
	a.setTracksLiked([]qqmusic.Track{{ID: 103}, {ID: 104}}, true)
	// User toggles batch track 104 after batch started.
	a.likeGen[104]++
	a.liked[104] = true
	// Pump until uncertain error handler kicks off reloadLikedFromServer.
	drainUntil(func() bool { return a.toast != "" })
	<-readStarted
	// While resync is in flight, user likes an unrelated track 999 outside the batch.
	a.liked[999] = true
	close(readGate)
	drainUntil(func() bool { return a.liked[103] })
	if !a.liked[103] {
		t.Fatal("uncertain batch like did not reload authoritative liked=true for 103 from server")
	}
	if !a.liked[104] {
		t.Fatal("uncertain batch like reload overwrote newer user likeGen toggle on 104")
	}
	if !a.liked[999] {
		t.Fatal("uncertain batch like reload erased newer unrelated like 999 outside the batch")
	}

	// Overlapping playlist removes (reverse order): removal A fails WHILE removal B is still
	// pending on the server. Refresh must defer until B settles so B is never restored.
	a.playlists[10].Tracks = []qqmusic.Track{
		{ID: 101, Name: "A"}, {ID: 102, Name: "B"}, {ID: 103, Name: "C"},
	}
	reqBFailGate := make(chan struct{})
	removeFromPlaylist = func(pid int64, songs ...int64) error {
		if len(songs) == 1 && songs[0] == 101 {
			return errors.New("reqA failed early")
		}
		<-reqBFailGate
		// B commits on the server removing 102; server now has [101, 103].
		serverMu.Lock()
		serverTracks = []qqmusic.Track{{ID: 101, Name: "A"}, {ID: 103, Name: "C"}}
		serverMu.Unlock()
		return nil
	}
	a.toast = ""
	a.removeTracksFromPlaylist(10, []qqmusic.Track{{ID: 101}}) // A
	a.removeTracksFromPlaylist(10, []qqmusic.Track{{ID: 102}}) // B (still pending)
	drainUntil(func() bool { return a.toast == "移除失败，请稍后再试" })
	// Refresh MUST NOT fire while B is still pending!
	select {
	case <-refreshCalls:
		t.Fatal("refreshPlaylist fired prematurely while removal B was still pending")
	case <-time.After(40 * time.Millisecond):
	}
	// Now let B commit and finish; deferred refresh fires once with server's [101, 103].
	close(reqBFailGate)
	drainUntil(func() bool { return a.toast == "已从歌单移除 1 首" })
	select {
	case <-refreshCalls:
	case <-time.After(2 * time.Second):
		t.Fatal("deferred refreshPlaylist did not run after overlapping edits settled")
	}
	drainUntil(func() bool { return !a.refreshingPl[10] })
	var finalIDs []int64
	for _, tr := range a.playlists[10].Tracks {
		finalIDs = append(finalIDs, tr.ID)
	}
	if !slices.Equal(finalIDs, []int64{101, 103}) {
		t.Fatalf("final tracks after deferred resync = %v, want [101 103]", finalIDs)
	}

	// Stale in-flight refresh blocked while an edit finishes: once the stale
	// refresh returns and is discarded by plGen, it must immediately fire the
	// queued authoritative resync instead of dropping it.
	staleStarted := make(chan struct{}, 1)
	staleRelease := make(chan struct{})
	freshDone := make(chan struct{}, 1)
	var detailCall atomic.Int32
	playlistDetail = func(id int64) (*qqmusic.Playlist, error) {
		if detailCall.Add(1) == 1 {
			staleStarted <- struct{}{}
			<-staleRelease
			return &qqmusic.Playlist{ID: id, Name: "当前歌单", Tracks: []qqmusic.Track{{ID: 101}, {ID: 102}, {ID: 103}}}, nil
		}
		freshDone <- struct{}{}
		return &qqmusic.Playlist{ID: id, Name: "当前歌单", Tracks: []qqmusic.Track{{ID: 103, Name: "C"}}}, nil
	}
	a.playlists[10].Tracks = []qqmusic.Track{{ID: 101}, {ID: 103}}
	a.refreshPlaylist(10) // stale refresh starts BEFORE edit
	<-staleStarted
	removeFromPlaylist = func(pid int64, songs ...int64) error {
		return &qqmusic.BatchError{Succeeded: []int64{101}, Uncertain: true, Err: errors.New("partial while refreshing")}
	}
	a.toast = ""
	a.removeTracksFromPlaylist(10, []qqmusic.Track{{ID: 101}, {ID: 103}})
	drainUntil(func() bool { return a.toast == "已移除 1 首，1 首失败" })
	if !a.plNeedsResync[10] {
		t.Fatal("plNeedsResync[10] was dropped while stale refresh was still in flight")
	}
	// Release stale refresh -> discarded by plGen -> triggers fresh resync automatically.
	close(staleRelease)
	drainUntil(func() bool {
		select {
		case <-freshDone:
			return true
		default:
			return false
		}
	})
	drainUntil(func() bool { return !a.refreshingPl[10] })
	if len(a.playlists[10].Tracks) != 1 || a.playlists[10].Tracks[0].ID != 103 {
		t.Fatalf("tracks after stale-refresh handoff = %+v, want only [103]", a.playlists[10].Tracks)
	}
}
