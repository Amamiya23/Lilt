package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

func localTestApp(t *testing.T) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cache = player.NewCache(filepath.Join(dir, "cache", "songs"), 100<<20)
	a.initLocalLibrary()
	return a, dir
}

func seedAppCache(t *testing.T, cache *player.Cache, id int64, level string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(cache.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(cache.Directory(), formatCacheKey(id, level))
	if err := os.WriteFile(key+".mp3", data, 0o600); err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(qqmusic.Stream{Size: int64(len(data)), Level: level, Type: "mp3"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key+".json", meta, 0o600); err != nil {
		t.Fatal(err)
	}
}

func formatCacheKey(id int64, level string) string {
	return strconv.FormatInt(id, 10) + "-" + level
}

func formatCacheID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func runDownloadPosts(t *testing.T, a *app, posted <-chan func(), id int64) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for a.isDownloading(id) {
		select {
		case fn := <-posted:
			fn()
		case <-timer.C:
			t.Fatal("timed out waiting for download completion")
		}
	}
}

func writeDownloadFixture(t *testing.T, manager *downloadManager, id int64, data []byte) downloadedTrack {
	t.Helper()
	path := filepath.Join(manager.Directory(), formatCacheID(id)+"-exhigh.mp3")
	if err := os.MkdirAll(manager.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := downloadedTrack{
		Track:        qqmusic.Track{ID: id, Name: "下载歌曲"},
		Quality:      "exhigh",
		FilePath:     path,
		Size:         int64(len(data)),
		DownloadedAt: time.Now(),
		Format:       "mp3",
		Ext:          ".mp3",
	}
	if err := manager.Put(entry); err != nil {
		t.Fatal(err)
	}
	return entry
}

// The downloads index persists entries, keeps one entry per track, and removes
// single files and the full collection.
func TestDownloadManagerPersistsDeduplicatesAndRemoves(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	first := writeDownloadFixture(t, manager, 1, []byte("first-audio"))
	second := writeDownloadFixture(t, manager, 2, []byte("second-audio"))
	if err := manager.Put(first); err != nil {
		t.Fatal(err)
	}
	if got := manager.List(); len(got) != 2 || got[0].Track.ID != 1 || got[1].Track.ID != 2 {
		t.Fatalf("deduplicated downloads = %+v", got)
	}

	reloaded := newDownloadManager(manager.Directory())
	got := reloaded.List()
	if len(got) != 2 || got[0].Track.ID != first.Track.ID || got[1].Track.ID != second.Track.ID {
		t.Fatalf("reloaded downloads = %+v", got)
	}
	if got[0].Quality != "exhigh" || got[0].FilePath == "" || got[0].Size != int64(len("first-audio")) || got[0].DownloadedAt.IsZero() || got[0].Format != "mp3" || got[0].Ext != ".mp3" {
		t.Fatalf("persisted fields = %+v", got[0])
	}
	raw, err := os.ReadFile(filepath.Join(manager.Directory(), "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index downloadsIndex
	if err := json.Unmarshal(raw, &index); err != nil || len(index.Downloads) != 2 {
		t.Fatalf("downloads.json = %s, %v", raw, err)
	}

	removed, err := reloaded.Remove(1)
	if err != nil || !removed {
		t.Fatalf("Remove = %v, %v", removed, err)
	}
	if _, err := os.Stat(first.FilePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed download still exists: %v", err)
	}
	if got := reloaded.List(); len(got) != 1 || got[0].Track.ID != 2 {
		t.Fatalf("downloads after single delete = %+v", got)
	}
	if err := reloaded.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.List(); len(got) != 0 {
		t.Fatalf("downloads after clear = %+v", got)
	}
	if _, err := os.Stat(second.FilePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleared download still exists: %v", err)
	}
}

// Missing audio is dropped from a reloaded downloads index so no phantom
// entries survive.
func TestDownloadManagerReconcilesMissingFiles(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	entry := writeDownloadFixture(t, manager, 7, []byte("gone"))
	if err := os.Remove(entry.FilePath); err != nil {
		t.Fatal(err)
	}
	reloaded := newDownloadManager(manager.Directory())
	if got := reloaded.List(); len(got) != 0 {
		t.Fatalf("missing download remained listed: %+v", got)
	}
	if _, ok := reloaded.Get(7); ok {
		t.Fatal("missing download still resolvable")
	}
	raw, err := os.ReadFile(filepath.Join(manager.Directory(), "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index downloadsIndex
	if err := json.Unmarshal(raw, &index); err != nil || len(index.Downloads) != 0 {
		t.Fatalf("reconciled downloads.json = %s, %v", raw, err)
	}
}

// A cached song is promoted into downloads without resolving a network URL,
// and stays available after the playback cache is cleared.
func TestDownloadTrackPromotesCachedFileAndEnablesOfflineLookup(t *testing.T) {
	a, _ := localTestApp(t)
	track := qqmusic.Track{ID: 11, Name: "缓存歌曲", Artists: []qqmusic.Artist{{Name: "歌手"}}}
	audio := []byte("cached-audio")
	seedAppCache(t, a.pl.Cache, track.ID, "exhigh", audio)

	originalResolve, originalDownload := resolveDownloadURL, downloadAudio
	t.Cleanup(func() { resolveDownloadURL, downloadAudio = originalResolve, originalDownload })
	resolveCalls, downloadCalls := 0, 0
	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		resolveCalls++
		return nil, errors.New("cached promotion used the network")
	}
	downloadAudio = func(context.Context, *qqmusic.Stream, string) error {
		downloadCalls++
		return errors.New("cached promotion used the network")
	}

	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	a.downloadTrack(track)
	if a.toast != "开始下载" || !a.isDownloading(track.ID) {
		t.Fatalf("download start: toast=%q active=%v", a.toast, a.isDownloading(track.ID))
	}
	runDownloadPosts(t, a, posted, track.ID)
	if resolveCalls != 0 || downloadCalls != 0 {
		t.Fatalf("network calls = resolve %d, download %d", resolveCalls, downloadCalls)
	}
	if a.toast != "下载完成" {
		t.Fatalf("completion toast = %q", a.toast)
	}
	entry, ok := a.downloadedTrack(track.ID)
	if !ok || entry.Quality != "exhigh" || entry.Format != "mp3" || entry.Size != int64(len(audio)) {
		t.Fatalf("download entry = %+v, %v", entry, ok)
	}
	got, err := os.ReadFile(entry.FilePath)
	if err != nil || !bytes.Equal(got, audio) {
		t.Fatalf("promoted audio = %q, %v", got, err)
	}
	if parts, _ := filepath.Glob(filepath.Join(a.downloads.Directory(), "*.part")); len(parts) != 0 {
		t.Fatalf("promotion left partial files: %v", parts)
	}

	a.pl.Cache.Clear()
	path, ok := a.pl.Offline(track.ID)
	if !ok || path != entry.FilePath {
		t.Fatalf("offline lookup after cache clear = %q, %v", path, ok)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("offline download disappeared: %v", err)
	}
}

// A stream download writes the complete file and reports success, while a URL
// failure removes the active state and reports failure.
func TestDownloadTrackNetworkFlowAndFailureFeedback(t *testing.T) {
	a, _ := localTestApp(t)
	payload := bytes.Repeat([]byte("network-audio-"), 256)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	originalResolve, originalDownload := resolveDownloadURL, downloadAudio
	t.Cleanup(func() { resolveDownloadURL, downloadAudio = originalResolve, originalDownload })
	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		return &qqmusic.Stream{URL: server.URL, Size: int64(len(payload)), Level: "exhigh", Type: "mp3"}, nil
	}
	downloadAudio = originalDownload

	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	first := qqmusic.Track{ID: 12, Name: "网络歌曲"}
	a.downloadTrack(first)
	runDownloadPosts(t, a, posted, first.ID)
	entry, ok := a.downloadedTrack(first.ID)
	if !ok || a.toast != "下载完成" || entry.Size != int64(len(payload)) {
		t.Fatalf("network download: entry=%+v ok=%v toast=%q", entry, ok, a.toast)
	}
	got, err := os.ReadFile(entry.FilePath)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("network audio = %d bytes, %v", len(got), err)
	}

	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		return nil, errors.New("offline")
	}
	second := qqmusic.Track{ID: 13, Name: "失败歌曲"}
	a.downloadTrack(second)
	runDownloadPosts(t, a, posted, second.ID)
	if a.toast != "下载失败" || a.isDownloading(second.ID) {
		t.Fatalf("failure feedback: toast=%q active=%v", a.toast, a.isDownloading(second.ID))
	}
	if _, ok := a.downloadedTrack(second.ID); ok {
		t.Fatal("failed download was indexed")
	}
}

// A second request for the same track does not start another download while
// the first is still running.
func TestDownloadTrackPreventsConcurrentDuplicates(t *testing.T) {
	a, _ := localTestApp(t)
	originalResolve, originalDownload := resolveDownloadURL, downloadAudio
	t.Cleanup(func() { resolveDownloadURL, downloadAudio = originalResolve, originalDownload })
	data := []byte("blocked-audio")
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		return &qqmusic.Stream{URL: "https://audio.test/song", Size: int64(len(data)), Level: "exhigh", Type: "mp3"}, nil
	}
	downloadAudio = func(_ context.Context, _ *qqmusic.Stream, path string) error {
		calls.Add(1)
		close(started)
		<-release
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o600)
	}

	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }
	track := qqmusic.Track{ID: 14, Name: "并发歌曲"}
	a.downloadTrack(track)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	a.downloadTrack(track)
	if calls.Load() != 1 {
		t.Fatalf("duplicate started %d downloads", calls.Load())
	}
	close(release)
	runDownloadPosts(t, a, posted, track.ID)
	if a.isDownloading(track.ID) {
		t.Fatal("download remained active after completion")
	}
	if _, ok := a.downloadedTrack(track.ID); !ok {
		t.Fatal("completed download was not indexed")
	}
}

// Cached track reconciliation drops evicted files, keeps real files, persists
// the cleaned index, and removes one cached track on request.
func TestCachedTrackStoreReconcilesAndRemoves(t *testing.T) {
	a, dir := localTestApp(t)
	keep := qqmusic.Track{ID: 21, Name: "保留缓存", Artists: []qqmusic.Artist{{Name: "歌手"}}}
	evicted := qqmusic.Track{ID: 22, Name: "已淘汰缓存"}
	stale := qqmusic.Track{ID: 23, Name: "索引幽灵"}
	seedAppCache(t, a.pl.Cache, keep.ID, "exhigh", []byte("keep"))
	seedAppCache(t, a.pl.Cache, evicted.ID, "standard", []byte("evict"))
	a.cachedTracks.remember(keep)
	a.cachedTracks.remember(evicted)
	a.cachedTracks.remember(stale)
	for _, tr := range []qqmusic.Track{keep, evicted} {
		song, ok := a.pl.Cache.BestSong(tr.ID)
		if !ok {
			t.Fatal("seeded cache song missing")
		}
		a.cachedTracks.record(tr, song)
	}
	a.cachedTracks.record(stale, player.CachedSong{
		ID: stale.ID, Key: "23-standard", Stream: qqmusic.Stream{Level: "standard", Type: "mp3"}, Size: 3,
	})
	a.cachedTracks.save()
	if err := os.Remove(filepath.Join(a.pl.Cache.Directory(), "22-standard.mp3")); err != nil {
		t.Fatal(err)
	}

	rows, total := a.cachedLocalTracks()
	if len(rows) != 1 || rows[0].Track.ID != keep.ID || total != int64(len("keep")) {
		t.Fatalf("reconciled cache rows = %+v, size=%d", rows, total)
	}
	reloaded := newCachedTrackStore(filepath.Join(dir, "cached-tracks.json"))
	if len(reloaded.entries) != 1 || reloaded.entries[0].Track.ID != keep.ID {
		t.Fatalf("reconciled index on disk = %+v", reloaded.entries)
	}

	a.removeCachedTrack(keep.ID)
	if a.pl.Cache.HasSong(keep.ID) {
		t.Fatal("single cached track was not removed")
	}
	if rows, _ := a.cachedLocalTracks(); len(rows) != 0 {
		t.Fatalf("cache rows after removal = %+v", rows)
	}
}
