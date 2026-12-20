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
	"github.com/egoist/mygo/ui"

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
	t.Cleanup(a.flushLocalStores)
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

func writeDownloadCover(t *testing.T, manager *downloadManager, id int64, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(manager.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(manager.Directory(), formatCacheID(id)+"-cover.img")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func stubDownloadCompanions(t *testing.T) {
	t.Helper()
	originalCover, originalLyrics, originalLoudness := fetchDownloadCover, fetchDownloadLyrics, fetchDownloadLoudness
	t.Cleanup(func() {
		fetchDownloadCover, fetchDownloadLyrics, fetchDownloadLoudness = originalCover, originalLyrics, originalLoudness
	})
	fetchDownloadCover = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("unexpected cover request")
	}
	fetchDownloadLyrics = func(context.Context, int64) (string, string, string, error) {
		return "", "", "", errors.New("unexpected lyrics request")
	}
	fetchDownloadLoudness = func(context.Context, qqmusic.Track) (qqmusic.Loudness, error) {
		return qqmusic.Loudness{}, errors.New("unexpected loudness request")
	}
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
	stubDownloadCompanions(t)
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

// Downloads follow the dedicated download quality and inherit playback quality only until chosen.
func TestDownloadTrackUsesDownloadQuality(t *testing.T) {
	for _, tc := range []struct {
		name, playback, download, want string
	}{
		{"configured", "standard", "lossless", "lossless"},
		{"inherited", "hires", "", "hires"},
		{"fallback", "unknown", "", "exhigh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := localTestApp(t)
			stubDownloadCompanions(t)
			a.settings.Quality = tc.playback
			a.settings.DownloadQuality = tc.download

			originalResolve, originalDownload := resolveDownloadURL, downloadAudio
			t.Cleanup(func() { resolveDownloadURL, downloadAudio = originalResolve, originalDownload })
			audio := []byte("download-audio")
			var requested []string
			resolveDownloadURL = func(_ context.Context, _ int64, quality string) (*qqmusic.Stream, error) {
				requested = append(requested, quality)
				return &qqmusic.Stream{Level: quality, Type: "mp3", Size: int64(len(audio))}, nil
			}
			downloadAudio = func(_ context.Context, _ *qqmusic.Stream, path string) error {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					return err
				}
				return os.WriteFile(path, audio, 0o600)
			}

			posted := make(chan func(), 16)
			a.postFn = func(fn func()) { posted <- fn }
			track := qqmusic.Track{ID: 15, Name: "下载音质"}
			a.downloadTrack(track)
			runDownloadPosts(t, a, posted, track.ID)
			if len(requested) != 1 || requested[0] != tc.want {
				t.Fatalf("requested qualities = %v, want [%s]", requested, tc.want)
			}
			entry, ok := a.downloadedTrack(track.ID)
			if !ok || entry.Quality != tc.want {
				t.Fatalf("download entry = %+v, ok = %v, want quality %q", entry, ok, tc.want)
			}
			if a.settings.Quality != tc.playback || a.settings.DownloadQuality != tc.download {
				t.Fatalf("download changed settings: playback=%q download=%q", a.settings.Quality, a.settings.DownloadQuality)
			}
		})
	}
}

// A stream download writes the complete file and reports success, while a URL
// failure removes the active state and reports failure.
func TestDownloadTrackNetworkFlowAndFailureFeedback(t *testing.T) {
	a, _ := localTestApp(t)
	stubDownloadCompanions(t)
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
	stubDownloadCompanions(t)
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

// A downloaded track persists its audio, cover, lyrics and loudness so the
// complete entry survives reloads and cleared playback caches.
func TestFetchDownloadPersistsCompanionsAndReloads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	manager := newDownloadManager(dir)
	audio := []byte("companion-audio")
	cover := coverData(t)
	track := qqmusic.Track{
		ID:       71,
		Name:     "离线下载",
		Duration: 240000,
		Album:    qqmusic.Album{PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000offline71.jpg?max_age=2592000"},
	}

	originalResolve, originalDownload := resolveDownloadURL, downloadAudio
	originalCover, originalLyrics, originalLoudness := fetchDownloadCover, fetchDownloadLyrics, fetchDownloadLoudness
	t.Cleanup(func() {
		resolveDownloadURL, downloadAudio = originalResolve, originalDownload
		fetchDownloadCover, fetchDownloadLyrics, fetchDownloadLoudness = originalCover, originalLyrics, originalLoudness
	})
	resolveDownloadURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		return &qqmusic.Stream{URL: "https://audio.test/song", Size: int64(len(audio)), Level: "exhigh", Type: "mp3"}, nil
	}
	downloadAudio = func(_ context.Context, _ *qqmusic.Stream, path string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, audio, 0o600)
	}
	coverURL := qqmusic.Sized(track.Album.PicURL, 600)
	fetchDownloadCover = func(_ context.Context, url string) ([]byte, error) {
		if url != coverURL {
			t.Errorf("cover request = %q, want %q", url, coverURL)
		}
		return cover, nil
	}
	fetchDownloadLyrics = func(_ context.Context, id int64) (string, string, string, error) {
		if id != track.ID {
			t.Errorf("lyrics request ID = %d, want %d", id, track.ID)
		}
		return "[00:01.00]离线歌词", "[00:01.00]offline lyric", "timed-offline", nil
	}
	wantLoudness := qqmusic.Loudness{Gain: -7.603, Peak: 0.946, LRA: 6.2}
	fetchDownloadLoudness = func(_ context.Context, tr qqmusic.Track) (qqmusic.Loudness, error) {
		if tr.ID != track.ID {
			t.Errorf("loudness request ID = %d, want %d", tr.ID, track.ID)
		}
		return wantLoudness, nil
	}

	entry, err := fetchDownload(context.Background(), dir, nil, track, "exhigh")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Put(entry); err != nil {
		t.Fatal(err)
	}
	if entry.CoverPath != filepath.Join(dir, "71-cover.img") || entry.CoverURL != coverURL {
		t.Fatalf("cover fields = %q, %q, want %q", entry.CoverPath, entry.CoverURL, coverURL)
	}
	if got, err := os.ReadFile(entry.CoverPath); err != nil || !bytes.Equal(got, cover) {
		t.Fatalf("saved cover = %d bytes, %v", len(got), err)
	}
	if !entry.LyricsSaved || entry.LyricsPath == "" {
		t.Fatalf("saved lyrics = %+v", entry)
	}
	if lrc, trans, timed, ok := manager.LookupLyrics(track.ID); !ok || lrc != "[00:01.00]离线歌词" || trans != "[00:01.00]offline lyric" || timed != "timed-offline" {
		t.Fatalf("saved lyrics lookup = %q, %q, %q, %v", lrc, trans, timed, ok)
	}
	if entry.Loudness == nil || *entry.Loudness != wantLoudness {
		t.Fatalf("saved loudness = %+v", entry.Loudness)
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) != 0 {
		t.Fatalf("download left partial files: %v", parts)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index downloadsIndex
	if err := json.Unmarshal(raw, &index); err != nil || len(index.Downloads) != 1 {
		t.Fatalf("downloads.json = %s, %v", raw, err)
	}
	persisted := index.Downloads[0]
	if persisted.CoverPath != entry.CoverPath || persisted.CoverURL != entry.CoverURL || !persisted.LyricsSaved || persisted.LyricsPath != entry.LyricsPath || persisted.Loudness == nil || *persisted.Loudness != wantLoudness {
		t.Fatalf("persisted entry = %+v", persisted)
	}
	if bytes.Contains(raw, []byte("离线歌词")) || bytes.Contains(raw, []byte("offline lyric")) {
		t.Fatalf("downloads.json still contains inline lyrics: %s", raw)
	}

	// A fresh manager and an empty playback cache see everything from downloads/.
	reloaded := newDownloadManager(dir)
	got, ok := reloaded.Get(track.ID)
	if !ok || got.CoverPath != entry.CoverPath || got.CoverURL != entry.CoverURL || !got.LyricsSaved || got.LyricsPath != entry.LyricsPath || got.Loudness == nil || *got.Loudness != wantLoudness {
		t.Fatalf("reloaded entry = %+v, %v", got, ok)
	}
	if gotCover, ok := reloaded.LookupCoverByID(track.ID); !ok || !bytes.Equal(gotCover, cover) {
		t.Fatalf("reloaded cover lookup = %d bytes, %v", len(gotCover), ok)
	}
	for _, size := range []int{120, 300, 500, 800} {
		url := qqmusic.Sized(track.Album.PicURL, size)
		if gotCover, ok := reloaded.LookupCoverByURL(url); !ok || !bytes.Equal(gotCover, cover) {
			t.Fatalf("cover lookup for %q = %d bytes, %v", url, len(gotCover), ok)
		}
	}
	if lrc, trans, timed, ok := reloaded.LookupLyrics(track.ID); !ok || lrc != "[00:01.00]离线歌词" || trans != "[00:01.00]offline lyric" || timed != "timed-offline" {
		t.Fatalf("reloaded lyrics = %q, %q, %q, %v", lrc, trans, timed, ok)
	}
	if gotLoudness, ok := reloaded.LookupLoudness(track.ID); !ok || gotLoudness != wantLoudness {
		t.Fatalf("reloaded loudness = %+v, %v", gotLoudness, ok)
	}
}

// Downloading reuses the cache's cover and lyrics and a track's own loudness
// instead of requesting them over the network.
func TestFetchDownloadReusesCachedCompanions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	cache := player.NewCache(filepath.Join(t.TempDir(), "cache"), 10<<20)
	cover := coverData(t)
	track := qqmusic.Track{
		ID:     72,
		Name:   "缓存伴随",
		Album:  qqmusic.Album{PicURL: "https://y.gtimg.cn/music/photo_new/T002R300x300M000cached72.jpg"},
		Volume: &qqmusic.Loudness{Gain: -4.5, Peak: 0.8},
	}
	audio := []byte("cached-companion-audio")
	seedAppCache(t, cache, track.ID, "exhigh", audio)
	coverURL := qqmusic.Sized(track.Album.PicURL, 600)
	if !cache.KeepCover(coverURL, cover) || !cache.KeepLyrics(track.ID, "[00:02.00]缓存歌词", "[00:02.00]cached lyric", "") {
		t.Fatal("failed to seed companion cache")
	}

	originalCover, originalLyrics, originalLoudness := fetchDownloadCover, fetchDownloadLyrics, fetchDownloadLoudness
	t.Cleanup(func() {
		fetchDownloadCover, fetchDownloadLyrics, fetchDownloadLoudness = originalCover, originalLyrics, originalLoudness
	})
	fetchDownloadCover = func(context.Context, string) ([]byte, error) {
		t.Error("cover should come from the cache")
		return nil, errors.New("unexpected cover request")
	}
	fetchDownloadLyrics = func(context.Context, int64) (string, string, string, error) {
		t.Error("lyrics should come from the cache")
		return "", "", "", errors.New("unexpected lyrics request")
	}
	fetchDownloadLoudness = func(context.Context, qqmusic.Track) (qqmusic.Loudness, error) {
		t.Error("loudness should come from the track")
		return qqmusic.Loudness{}, errors.New("unexpected loudness request")
	}

	entry, err := fetchDownload(context.Background(), dir, cache, track, "exhigh")
	if err != nil {
		t.Fatal(err)
	}
	if entry.CoverPath == "" || !entry.LyricsSaved || entry.Loudness == nil || *entry.Loudness != *track.Volume {
		t.Fatalf("cached companions = %+v", entry)
	}
	if got, err := os.ReadFile(entry.CoverPath); err != nil || !bytes.Equal(got, cover) {
		t.Fatalf("promoted cover = %d bytes, %v", len(got), err)
	}
	lyrics, err := readSavedLyrics(entry.LyricsPath)
	if err != nil || lyrics.LRC != "[00:02.00]缓存歌词" || lyrics.Translation != "[00:02.00]cached lyric" || lyrics.Timed != "" {
		t.Fatalf("promoted lyrics = %+v, %v", lyrics, err)
	}
}

// Cover lookups match the same QQ album across the thumbnail sizes used by
// playlists, Now Playing, the player bar and system media controls.
func TestDownloadLookupCoverByURLMatchesQQSizeVariants(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	cover := coverData(t)
	entry := writeDownloadFixture(t, manager, 73, []byte("size-audio"))
	entry.CoverPath = writeDownloadCover(t, manager, 73, cover)
	entry.CoverURL = "https://y.gtimg.cn/music/photo_new/T002R800x800M000variant73.jpg?max_age=2592000"
	if err := manager.Put(entry); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{
		"https://y.gtimg.cn/music/photo_new/T002R800x800M000variant73.jpg?max_age=2592000",
		"https://y.gtimg.cn/music/photo_new/T002R300x300M000variant73.jpg?max_age=2592000",
		"https://y.gtimg.cn/music/photo_new/T002R500x500M000variant73.jpg?max_age=2592000",
		"https://y.gtimg.cn/music/photo_new/T002R120x120M000variant73.jpg",
		"http://y.gtimg.cn/music/photo_new/T002R300x300M000variant73.jpg",
	} {
		if got, ok := manager.LookupCoverByURL(url); !ok || !bytes.Equal(got, cover) {
			t.Errorf("LookupCoverByURL(%q) = %d bytes, %v", url, len(got), ok)
		}
	}
	if _, ok := manager.LookupCoverByURL("https://y.gtimg.cn/music/photo_new/T002R300x300M000other.jpg"); ok {
		t.Error("a different QQ cover matched the downloaded album")
	}
}

// Legacy downloads.json entries without companion metadata remain valid, and a
// stale cover path is cleared without dropping the audio download.
func TestDownloadManagerKeepsLegacyEntriesAndClearsMissingCovers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyAudio := filepath.Join(dir, "74-exhigh.mp3")
	missingCoverAudio := filepath.Join(dir, "75-exhigh.mp3")
	if err := os.WriteFile(legacyAudio, []byte("legacy-audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(missingCoverAudio, []byte("missing-cover-audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingCover := filepath.Join(dir, "75-cover.img")
	type legacyEntry struct {
		Track        qqmusic.Track `json:"track"`
		Quality      string        `json:"quality"`
		FilePath     string        `json:"filePath"`
		Size         int64         `json:"size"`
		DownloadedAt time.Time     `json:"downloadedAt"`
		Format       string        `json:"format"`
		Ext          string        `json:"ext"`
		CoverPath    string        `json:"coverPath,omitempty"`
	}
	raw, err := json.Marshal(struct {
		Version   int           `json:"version"`
		Downloads []legacyEntry `json:"downloads"`
	}{
		Version: 1,
		Downloads: []legacyEntry{
			{
				Track:        qqmusic.Track{ID: 74, Name: "旧下载"},
				Quality:      "exhigh",
				FilePath:     legacyAudio,
				Size:         int64(len("legacy-audio")),
				DownloadedAt: time.Now(),
				Format:       "mp3",
				Ext:          ".mp3",
			},
			{
				Track:        qqmusic.Track{ID: 75, Name: "封面缺失"},
				Quality:      "exhigh",
				FilePath:     missingCoverAudio,
				Size:         int64(len("missing-cover-audio")),
				DownloadedAt: time.Now(),
				Format:       "mp3",
				Ext:          ".mp3",
				CoverPath:    missingCover,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "downloads.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	manager := newDownloadManager(dir)
	entries := manager.List()
	if len(entries) != 2 || entries[0].Track.ID != 74 || entries[1].Track.ID != 75 {
		t.Fatalf("legacy entries = %+v", entries)
	}
	if entries[0].CoverPath != "" || entries[0].CoverURL != "" || entries[0].LyricsSaved || entries[0].Loudness != nil {
		t.Fatalf("legacy entry gained companions: %+v", entries[0])
	}
	if entries[1].CoverPath != "" || entries[1].LyricsSaved || entries[1].Loudness != nil {
		t.Fatalf("missing cover was not cleared: %+v", entries[1])
	}
	if _, ok := manager.LookupCoverByID(74); ok {
		t.Fatal("legacy entry resolved a cover")
	}
	if _, _, _, ok := manager.LookupLyrics(74); ok {
		t.Fatal("legacy entry resolved lyrics")
	}
	if _, ok := manager.LookupLoudness(74); ok {
		t.Fatal("legacy entry resolved loudness")
	}
	if path, ok := manager.Lookup(75); !ok || path != missingCoverAudio {
		t.Fatalf("download with missing cover = %q, %v", path, ok)
	}
	if _, ok := manager.LookupCoverByID(75); ok {
		t.Fatal("entry with missing cover resolved one")
	}

	persisted, err := os.ReadFile(filepath.Join(dir, "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index downloadsIndex
	if err := json.Unmarshal(persisted, &index); err != nil || len(index.Downloads) != 2 {
		t.Fatalf("reconciled downloads.json = %s, %v", persisted, err)
	}
	if index.Downloads[1].CoverPath != "" {
		t.Fatalf("missing cover path was not persisted as cleared: %+v", index.Downloads[1])
	}
}

// Replacing, removing and clearing downloads deletes their cover files inside
// downloads/, while cover paths pointing outside are never read or removed.
func TestDownloadManagerCleansUpCoverFiles(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	coverOne, coverTwo := coverData(t), coverData(t)
	first := writeDownloadFixture(t, manager, 76, []byte("audio-one"))
	first.CoverPath = writeDownloadCover(t, manager, 76, coverOne)
	first.CoverURL = "https://y.gtimg.cn/music/photo_new/T002R300x300M000cover76.jpg"
	if err := manager.Put(first); err != nil {
		t.Fatal(err)
	}

	replacementAudio := filepath.Join(manager.Directory(), "76-standard.flac")
	if err := os.WriteFile(replacementAudio, []byte("audio-one-new"), 0o600); err != nil {
		t.Fatal(err)
	}
	replacementCover := filepath.Join(manager.Directory(), "76-cover-new.img")
	if err := os.WriteFile(replacementCover, coverTwo, 0o600); err != nil {
		t.Fatal(err)
	}
	replacement := first
	replacement.FilePath = replacementAudio
	replacement.Size = int64(len("audio-one-new"))
	replacement.Format = "flac"
	replacement.Ext = ".flac"
	replacement.CoverPath = replacementCover
	if err := manager.Put(replacement); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{first.FilePath, first.CoverPath} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("replaced file still exists: %s, %v", path, err)
		}
	}
	if removed, err := manager.Remove(76); err != nil || !removed {
		t.Fatalf("Remove(76) = %v, %v", removed, err)
	}
	for _, path := range []string{replacementAudio, replacementCover} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("removed file still exists: %s, %v", path, err)
		}
	}

	second := writeDownloadFixture(t, manager, 77, []byte("audio-two"))
	second.CoverPath = writeDownloadCover(t, manager, 77, coverOne)
	if err := manager.Put(second); err != nil {
		t.Fatal(err)
	}
	third := writeDownloadFixture(t, manager, 78, []byte("audio-three"))
	third.CoverPath = writeDownloadCover(t, manager, 78, coverTwo)
	if err := manager.Put(third); err != nil {
		t.Fatal(err)
	}
	if err := manager.Clear(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{second.FilePath, second.CoverPath, third.FilePath, third.CoverPath} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cleared file still exists: %s, %v", path, err)
		}
	}

	outside := filepath.Join(t.TempDir(), "outside.img")
	if err := os.WriteFile(outside, coverOne, 0o600); err != nil {
		t.Fatal(err)
	}
	escape := writeDownloadFixture(t, manager, 79, []byte("escape-audio"))
	escape.CoverPath = outside
	escape.CoverURL = "https://example.test/outside.jpg"
	if err := manager.Put(escape); err != nil {
		t.Fatal(err)
	}
	if got, ok := manager.LookupCoverByID(79); ok || len(got) != 0 {
		t.Fatalf("outside cover was read: %d bytes, %v", len(got), ok)
	}
	if removed, err := manager.Remove(79); err != nil || !removed {
		t.Fatalf("Remove(79) = %v, %v", removed, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside cover was removed: %v", err)
	}
}

type countingCoverDisk struct {
	lookups int
	keeps   int
}

func (d *countingCoverDisk) LookupCover(string) ([]byte, bool) {
	d.lookups++
	return nil, false
}

func (d *countingCoverDisk) KeepCover(string, []byte) bool {
	d.keeps++
	return false
}

func (d *countingCoverDisk) DropCover(string) {}

// A cleared cover cache still draws a downloaded cover without HTTP requests
// or writing the downloaded image back to the cache.
func TestArtCacheServesDownloadedCoverWithoutNetworkOrDisk(t *testing.T) {
	a, _ := localTestApp(t)
	track := qqmusic.Track{
		ID:    80,
		Name:  "封面离线",
		Album: qqmusic.Album{PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000art80.jpg?max_age=2592000"},
	}
	cover := coverData(t)
	entry := writeDownloadFixture(t, a.downloads, track.ID, []byte("art-audio"))
	entry.Track = track
	entry.CoverPath = writeDownloadCover(t, a.downloads, track.ID, cover)
	entry.CoverURL = qqmusic.Sized(track.Album.PicURL, 600)
	if err := a.downloads.Put(entry); err != nil {
		t.Fatal(err)
	}
	if a.art.offlineCover == nil || a.pl.OfflineCover == nil || a.pl.OfflineLyrics == nil || a.pl.OfflineLoudness == nil {
		t.Fatal("downloads offline hooks were not wired")
	}

	posted := make(chan func(), 1)
	a.art.post = func(fn func()) { posted <- fn }
	a.art.release = func(*ui.Bitmap) {}
	disk := &countingCoverDisk{}
	a.art.disk = disk
	fetches := 0
	a.art.fetch = func(string) ([]byte, error) {
		fetches++
		return nil, errors.New("downloaded cover requested HTTP")
	}

	url := qqmusic.Sized(track.Album.PicURL, 300)
	a.art.get(url, artCover)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("artwork worker did not publish the downloaded cover")
	}
	art := a.art.get(url, artCover)
	if art == nil || art.failed || art.bmp == nil {
		t.Fatalf("offline cover artwork = %+v", art)
	}
	if fetches != 0 || disk.lookups != 0 || disk.keeps != 0 {
		t.Fatalf("offline cover touched network or cache: fetches=%d lookups=%d keeps=%d", fetches, disk.lookups, disk.keeps)
	}
}

// Version 1 downloads migrate inline lyrics into external JSON files and
// future lookups read the external file instead of an in-memory copy.
func TestDownloadManagerMigratesInlineLyricsToExternalFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	audioPath := filepath.Join(dir, "90-exhigh.mp3")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(audioPath, []byte("migration-audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := legacyDownloadsIndex{
		Version: 1,
		Downloads: []legacyDownloadedTrack{{
			downloadedTrack: downloadedTrack{
				Track:        qqmusic.Track{ID: 90, Name: "迁移下载"},
				Quality:      "exhigh",
				FilePath:     audioPath,
				Size:         int64(len("migration-audio")),
				DownloadedAt: time.Now(),
				Format:       "mp3",
				Ext:          ".mp3",
				LyricsSaved:  true,
			},
			LyricsLRC:   "[00:01.00]迁移歌词",
			LyricsTrans: "[00:01.00]migrated translation",
			LyricsTimed: "migrated-timed",
		}},
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "downloads.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	manager := newDownloadManager(dir)
	entry, ok := manager.Get(90)
	if !ok || !entry.LyricsSaved || entry.LyricsPath != downloadLyricsPath(dir, 90) {
		t.Fatalf("migrated entry = %+v, ok=%v", entry, ok)
	}
	persisted, err := os.ReadFile(filepath.Join(dir, "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(persisted, []byte("迁移歌词")) || bytes.Contains(persisted, []byte("lyricsLrc")) {
		t.Fatalf("migrated downloads.json contains inline lyrics: %s", persisted)
	}
	var index downloadsIndex
	if err := json.Unmarshal(persisted, &index); err != nil || index.Version != downloadsVersion {
		t.Fatalf("migrated downloads.json = %s, %v", persisted, err)
	}
	if lrc, trans, timed, ok := manager.LookupLyrics(90); !ok || lrc != "[00:01.00]迁移歌词" || trans != "[00:01.00]migrated translation" || timed != "migrated-timed" {
		t.Fatalf("migrated lyrics = %q, %q, %q, %v", lrc, trans, timed, ok)
	}

	if err := writeSavedLyrics(entry.LyricsPath, savedLyrics{LRC: "[00:09.00]磁盘歌词", Translation: "[00:09.00]disk lyrics"}); err != nil {
		t.Fatal(err)
	}
	if lrc, trans, _, ok := manager.LookupLyrics(90); !ok || lrc != "[00:09.00]磁盘歌词" || trans != "[00:09.00]disk lyrics" {
		t.Fatalf("lazy lyrics lookup = %q, %q, %v", lrc, trans, ok)
	}
}

// A failed lyrics migration keeps the v1 index and inline lyrics available so
// a later save cannot silently discard data that still exists on disk.
func TestDownloadManagerPreservesLyricsWhenMigrationFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(dir, "96-exhigh.mp3")
	if err := os.WriteFile(audioPath, []byte("migration-failure-audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, downloadsLyricsDirName), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := legacyDownloadsIndex{
		Version: 1,
		Downloads: []legacyDownloadedTrack{{
			downloadedTrack: downloadedTrack{Track: qqmusic.Track{ID: 96}, FilePath: audioPath},
			LyricsLRC:       "[00:01.00]保留下载歌词",
		}},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "downloads.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	manager := newDownloadManager(dir)
	if lrc, _, _, ok := manager.LookupLyrics(96); !ok || lrc != "[00:01.00]保留下载歌词" {
		t.Fatalf("lyrics after failed migration = %q, %v", lrc, ok)
	}
	var before legacyDownloadsIndex
	persisted, err := os.ReadFile(filepath.Join(dir, "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(persisted, &before); err != nil || before.Version != 1 {
		t.Fatalf("failed migration rewrote index = %s, %v", persisted, err)
	}
	entry, ok := manager.Get(96)
	if !ok {
		t.Fatal("entry disappeared after failed migration")
	}
	if err := manager.Put(entry); err != nil {
		t.Fatal(err)
	}
	persisted, err = os.ReadFile(filepath.Join(dir, "downloads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var after legacyDownloadsIndex
	if err := json.Unmarshal(persisted, &after); err != nil || after.Version != 1 || after.Downloads[0].LyricsLRC != before.Downloads[0].LyricsLRC {
		t.Fatalf("later save discarded failed migration lyrics = %s, %v", persisted, err)
	}
}

// External lyrics are deleted with their track on replacement, removal and
// clearing, while paths outside the lyrics directory are never touched.
func TestDownloadManagerCleansExternalLyrics(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))

	replaced := writeDownloadFixture(t, manager, 91, []byte("replace-audio"))
	replacedPath := downloadLyricsPath(manager.Directory(), 91)
	if err := writeSavedLyrics(replacedPath, savedLyrics{LRC: "[00:01.00]replace"}); err != nil {
		t.Fatal(err)
	}
	replaced.LyricsPath = replacedPath
	replaced.LyricsSaved = true
	if err := manager.Put(replaced); err != nil {
		t.Fatal(err)
	}
	replacement := replaced
	replacement.LyricsPath = ""
	replacement.LyricsSaved = false
	if err := manager.Put(replacement); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(replacedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replaced lyrics still exist: %v", err)
	}

	removed := writeDownloadFixture(t, manager, 92, []byte("remove-audio"))
	removedPath := downloadLyricsPath(manager.Directory(), 92)
	if err := writeSavedLyrics(removedPath, savedLyrics{LRC: "[00:02.00]remove"}); err != nil {
		t.Fatal(err)
	}
	removed.LyricsPath = removedPath
	removed.LyricsSaved = true
	if err := manager.Put(removed); err != nil {
		t.Fatal(err)
	}
	if ok, err := manager.Remove(92); err != nil || !ok {
		t.Fatalf("Remove(92) = %v, %v", ok, err)
	}
	if _, err := os.Stat(removedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed lyrics still exist: %v", err)
	}

	cleared := writeDownloadFixture(t, manager, 93, []byte("clear-audio"))
	clearedPath := downloadLyricsPath(manager.Directory(), 93)
	if err := writeSavedLyrics(clearedPath, savedLyrics{LRC: "[00:03.00]clear"}); err != nil {
		t.Fatal(err)
	}
	cleared.LyricsPath = clearedPath
	cleared.LyricsSaved = true
	if err := manager.Put(cleared); err != nil {
		t.Fatal(err)
	}
	if err := manager.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(clearedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleared lyrics still exist: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := writeSavedLyrics(outside, savedLyrics{LRC: "[00:04.00]outside"}); err != nil {
		t.Fatal(err)
	}
	escape := writeDownloadFixture(t, manager, 94, []byte("escape-audio"))
	escape.LyricsPath = outside
	escape.LyricsSaved = true
	if err := manager.Put(escape); err != nil {
		t.Fatal(err)
	}
	if got, ok := manager.Get(94); !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("outside lyrics path was kept: %+v, %v", got, ok)
	}
	if _, _, _, ok := manager.LookupLyrics(94); ok {
		t.Fatal("outside lyrics were read")
	}
	if ok, err := manager.Remove(94); err != nil || !ok {
		t.Fatalf("Remove(94) = %v, %v", ok, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside lyrics were removed: %v", err)
	}
}

// Lyrics paths through a symlink are rejected when the target leaves the
// managed downloads directory.
func TestDownloadManagerRejectsSymlinkedLyricsOutside(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "downloads")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, downloadsLyricsDirName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	manager := newDownloadManager(dir)
	entry := writeDownloadFixture(t, manager, 97, []byte("symlink-audio"))
	entry.LyricsPath = filepath.Join(dir, downloadsLyricsDirName, "97.json")
	entry.LyricsSaved = true
	if err := manager.Put(entry); err != nil {
		t.Fatal(err)
	}
	if got, ok := manager.Get(97); !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("symlinked lyrics path was kept: %+v, %v", got, ok)
	}
}

// A failed replacement save keeps the old audio and companion files because
// the old index still points at them.
func TestDownloadManagerPreservesOldFilesWhenSaveFails(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	old := writeDownloadFixture(t, manager, 98, []byte("old-audio"))
	old.CoverPath = writeDownloadCover(t, manager, 98, []byte("old-cover"))
	old.CoverURL = "https://cover.test/old.jpg"
	old.LyricsPath = downloadLyricsPath(manager.Directory(), 98)
	old.LyricsSaved = true
	if err := writeSavedLyrics(old.LyricsPath, savedLyrics{LRC: "old-lyrics"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Put(old); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(manager.Directory(), "98-new.mp3")
	if err := os.WriteFile(newPath, []byte("new-audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	replacement := old
	replacement.FilePath = newPath
	replacement.Size = int64(len("new-audio"))
	replacement.CoverPath = ""
	replacement.CoverURL = ""
	replacement.LyricsPath = ""
	replacement.LyricsSaved = false
	blocked := filepath.Join(manager.Directory(), "blocked-index")
	if err := os.MkdirAll(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	manager.indexPath = blocked
	if err := manager.Put(replacement); err == nil {
		t.Fatal("replacement unexpectedly saved")
	}
	for _, path := range []string{old.FilePath, old.CoverPath, old.LyricsPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("old companion %q was removed after failed save: %v", path, err)
		}
	}
}

// A missing or corrupt external lyrics file never removes the audio entry.
func TestDownloadManagerClearsMissingOrCorruptLyrics(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	entry := writeDownloadFixture(t, manager, 95, []byte("lyrics-audio"))
	path := downloadLyricsPath(manager.Directory(), 95)
	if err := writeSavedLyrics(path, savedLyrics{LRC: "[00:05.00]lyrics"}); err != nil {
		t.Fatal(err)
	}
	entry.LyricsPath = path
	entry.LyricsSaved = true
	if err := manager.Put(entry); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	reloaded := newDownloadManager(manager.Directory())
	got, ok := reloaded.Get(95)
	if !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("entry after missing lyrics = %+v, %v", got, ok)
	}
	if _, _, _, ok := reloaded.LookupLyrics(95); ok {
		t.Fatal("missing lyrics resolved")
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got.LyricsPath = path
	got.LyricsSaved = true
	if err := reloaded.Put(got); err != nil {
		t.Fatal(err)
	}
	reloaded = newDownloadManager(manager.Directory())
	if got, ok := reloaded.Get(95); !ok || !got.LyricsSaved {
		t.Fatalf("entry with corrupt lyrics was dropped: %+v, %v", got, ok)
	}
	if _, _, _, ok := reloaded.LookupLyrics(95); ok {
		t.Fatal("corrupt lyrics resolved")
	}
	if got, ok := reloaded.Get(95); !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("corrupt lyrics metadata was not cleared: %+v, %v", got, ok)
	}
}

// Lookup indexes stay aligned after inserts, removals, reload reconciliation
// and clearing.
func TestDownloadManagerRebuildsLookupIndexes(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	entries := make([]downloadedTrack, 0, 3)
	for _, id := range []int64{110, 111, 112} {
		entry := writeDownloadFixture(t, manager, id, []byte("indexed-audio"))
		entry.CoverPath = writeDownloadCover(t, manager, id, coverData(t))
		entry.CoverURL = "https://y.gtimg.cn/music/photo_new/T002R300x300M000index" + strconv.FormatInt(id, 10) + ".jpg?max_age=1"
		if err := manager.Put(entry); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
	}
	for i, entry := range manager.List() {
		if manager.byID[entry.Track.ID] != i {
			t.Fatalf("byID[%d] = %d, want %d", entry.Track.ID, manager.byID[entry.Track.ID], i)
		}
	}
	last := entries[2]
	if manager.byCoverURL[last.CoverURL] != manager.byID[last.Track.ID] {
		t.Fatalf("exact cover index = %d, want %d", manager.byCoverURL[last.CoverURL], manager.byID[last.Track.ID])
	}
	if manager.byCoverKey[coverURLKey(last.CoverURL)] != manager.byID[last.Track.ID] {
		t.Fatalf("normalized cover index = %d, want %d", manager.byCoverKey[coverURLKey(last.CoverURL)], manager.byID[last.Track.ID])
	}
	variant := "https://y.gtimg.cn/music/photo_new/T002R600x600M000index112.jpg"
	if got, ok := manager.LookupCoverByURL(variant); !ok || len(got) == 0 {
		t.Fatalf("variant cover lookup = %d bytes, %v", len(got), ok)
	}

	if ok, err := manager.Remove(111); err != nil || !ok {
		t.Fatalf("Remove(111) = %v, %v", ok, err)
	}
	if _, exists := manager.byID[111]; exists {
		t.Fatal("removed ID remains in byID")
	}
	for i, entry := range manager.List() {
		if manager.byID[entry.Track.ID] != i {
			t.Fatalf("byID after remove = %d, want %d", manager.byID[entry.Track.ID], i)
		}
	}
	remaining := entries[0]
	if got, ok := manager.LookupCoverByURL("https://y.gtimg.cn/music/photo_new/T002R500x500M000index110.jpg"); !ok || len(got) == 0 {
		t.Fatalf("cover lookup after rebuild = %d bytes, %v", len(got), ok)
	}

	if err := os.Remove(last.FilePath); err != nil {
		t.Fatal(err)
	}
	reloaded := newDownloadManager(manager.Directory())
	if _, exists := reloaded.byID[last.Track.ID]; exists {
		t.Fatal("reload kept an index entry for missing audio")
	}
	if i, ok := reloaded.byID[remaining.Track.ID]; !ok || i != 0 {
		t.Fatalf("reload index for remaining track = %d, %v", i, ok)
	}
	if err := reloaded.Clear(); err != nil {
		t.Fatal(err)
	}
	if len(reloaded.byID) != 0 || len(reloaded.byCoverURL) != 0 || len(reloaded.byCoverKey) != 0 {
		t.Fatalf("clear left lookup indexes: %d, %d, %d", len(reloaded.byID), len(reloaded.byCoverURL), len(reloaded.byCoverKey))
	}
}

// Cover lookup tries the remaining duplicate URL entries when an earlier
// cached cover disappears outside the manager.
func TestDownloadManagerLookupCoverWithDuplicateURLs(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	url := "https://y.gtimg.cn/music/photo_new/T002R300x300M000duplicate.jpg"
	first := writeDownloadFixture(t, manager, 113, []byte("first-audio"))
	first.CoverPath = writeDownloadCover(t, manager, 113, []byte("first-cover"))
	first.CoverURL = url
	if err := manager.Put(first); err != nil {
		t.Fatal(err)
	}
	second := writeDownloadFixture(t, manager, 114, []byte("second-audio"))
	second.CoverPath = writeDownloadCover(t, manager, 114, []byte("second-cover"))
	second.CoverURL = url
	if err := manager.Put(second); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(first.CoverPath); err != nil {
		t.Fatal(err)
	}
	got, ok := manager.LookupCoverByURL(url)
	if !ok || string(got) != "second-cover" {
		t.Fatalf("duplicate cover lookup = %q, %v", got, ok)
	}
}

// Multiple scheduled download saves collapse into one atomic index write.
func TestDownloadManagerCoalescesScheduledSaves(t *testing.T) {
	manager := newDownloadManager(filepath.Join(t.TempDir(), "downloads"))
	writeDownloadFixture(t, manager, 120, []byte("scheduled-audio"))
	manager.saveDelay = time.Hour
	before := manager.indexWrites.Load()
	for i := 0; i < 6; i++ {
		manager.ScheduleSave()
	}
	if got := manager.indexWrites.Load(); got != before {
		t.Fatalf("scheduled saves wrote %d times before flush", got-before)
	}
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := manager.indexWrites.Load(); got != before+1 {
		t.Fatalf("flushed scheduled saves wrote %d times, want 1", got-before)
	}
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := manager.indexWrites.Load(); got != before+1 {
		t.Fatalf("clean flush wrote again: %d", got-before)
	}
}
