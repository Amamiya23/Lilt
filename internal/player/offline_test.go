package player

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lilt/internal/qqmusic"
)

// A downloaded stream is fully written beside its destination and moved into
// place without leaving a .part file behind.
func TestDownloadFileWritesAtomically(t *testing.T) {
	payload := bytes.Repeat([]byte("audio-data-"), 512)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "1-exhigh.mp3")
	st := &qqmusic.Stream{URL: server.URL, Size: int64(len(payload)), Level: "exhigh", Type: "mp3"}
	if err := DownloadFile(t.Context(), st, path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded %d bytes, want %d", len(got), len(payload))
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) != 0 {
		t.Fatalf("download left partial files: %v", parts)
	}
}

// A truncated response is rejected and does not leave a destination or partial file.
func TestDownloadFileRejectsTruncatedResponse(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload[:len(payload)/2])
	}))
	defer server.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "1-exhigh.mp3")
	st := &qqmusic.Stream{URL: server.URL, Size: int64(len(payload)), Level: "exhigh", Type: "mp3"}
	if err := DownloadFile(t.Context(), st, path); err == nil {
		t.Fatal("truncated download succeeded")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination exists after failure: %v", err)
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) != 0 {
		t.Fatalf("failed download left partial files: %v", parts)
	}
}

// Playback opens an offline download before consulting the network.
func TestOpenTrackPrefersOfflineFile(t *testing.T) {
	data, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "1-exhigh.mp3")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	originalURL := songURL
	t.Cleanup(func() { songURL = originalURL })
	calls := 0
	songURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		calls++
		return nil, errors.New("network should not be used")
	}

	cache := NewCache(t.TempDir(), 10<<20)
	offline := func(id int64) (string, bool) {
		return path, id == 1
	}
	info, stream, _, err := openTrackWithOffline(context.Background(), cache, offline, nil, qqmusic.Track{ID: 1, Duration: 60000}, "standard", false)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if calls != 0 {
		t.Fatalf("offline playback resolved the stream %d times", calls)
	}
	if info == nil || info.Size != int64(len(data)) || info.Type != "mp3" {
		t.Fatalf("offline stream info = %+v", info)
	}
}

// Cache inventory exposes complete audio files, fires the keep callback, and
// removes one track without touching the others.
func TestCacheSongInventoryRemoveAndKeepCallback(t *testing.T) {
	cache := NewCache(t.TempDir(), 10<<20)
	var kept []int64
	cache.OnKeep = func(id int64, _ qqmusic.Stream, _ string) { kept = append(kept, id) }
	seed := func(id int64, level string, data []byte) {
		t.Helper()
		st := &qqmusic.Stream{Size: int64(len(data)), Level: level, Type: "mp3"}
		part := cache.part(st)
		if part == nil {
			t.Fatal("cache did not create a part file")
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
		part.Close()
		if _, ok := cache.keep(id, st, part.Name(), st.Size); !ok {
			t.Fatal("cache did not keep the song")
		}
	}
	seed(1, "exhigh", []byte("one"))
	seed(2, "standard", []byte("two"))
	if len(kept) != 2 || kept[0] != 1 || kept[1] != 2 {
		t.Fatalf("kept callbacks = %v", kept)
	}
	songs := cache.ListSongs()
	if len(songs) != 2 {
		t.Fatalf("ListSongs returned %d songs, want 2", len(songs))
	}
	best, ok := cache.BestSong(1)
	if !cache.HasSong(1) || !ok || best.Key != "1-exhigh" {
		t.Fatalf("best song = %+v, %v", best, ok)
	}
	if !cache.RemoveSong(1) {
		t.Fatal("RemoveSong did not remove the cached track")
	}
	if cache.HasSong(1) {
		t.Fatal("removed cached track still reported present")
	}
	if _, err := os.Stat(filepath.Join(cache.Directory(), "1-exhigh.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cache metadata survived removal: %v", err)
	}
	if !cache.HasSong(2) {
		t.Fatal("removing one track removed another")
	}
	if cache.RemoveSong(99) {
		t.Fatal("removing an absent track succeeded")
	}
	cache.Clear()
	if len(cache.ListSongs()) != 0 {
		t.Fatal("Clear left cached songs behind")
	}
}

// A downloaded track plays, shows its cover, publishes lyrics and applies
// loudness entirely from local data even with an empty playback cache.
func TestPlayerDownloadedTrackIsCompletelyOffline(t *testing.T) {
	audioData, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "1-exhigh.mp3")
	if err := os.WriteFile(path, audioData, 0o600); err != nil {
		t.Fatal(err)
	}

	originalCover, originalLyrics, originalLoudness, originalURL := fetchCover, songLyrics, songLoudness, songURL
	t.Cleanup(func() {
		fetchCover, songLyrics, songLoudness, songURL = originalCover, originalLyrics, originalLoudness, originalURL
	})
	var coverCalls, lyricCalls, loudnessCalls, urlCalls atomic.Int32
	fetchCover = func(context.Context, string) ([]byte, error) {
		coverCalls.Add(1)
		return nil, errors.New("cover network should not be used")
	}
	songLyrics = func(context.Context, int64) (string, string, string, error) {
		lyricCalls.Add(1)
		return "", "", "", errors.New("lyrics network should not be used")
	}
	songLoudness = func(context.Context, qqmusic.Track) (qqmusic.Loudness, error) {
		loudnessCalls.Add(1)
		return qqmusic.Loudness{}, errors.New("loudness network should not be used")
	}
	songURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		urlCalls.Add(1)
		return nil, errors.New("stream network should not be used")
	}

	track := qqmusic.Track{
		ID:       1,
		Name:     "离线下载歌曲",
		Duration: 5000,
		Album:    qqmusic.Album{PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000offline1.jpg"},
	}
	cover := []byte("downloaded-cover")
	loudness := qqmusic.Loudness{Gain: -7.603, Peak: 0.946}
	cache := NewCache(t.TempDir(), 10<<20)
	if !cache.KeepCover(qqmusic.Sized(track.Album.PicURL, 600), []byte("stale")) ||
		!cache.KeepLyrics(track.ID, "[00:00.00]stale", "", "") {
		t.Fatal("failed to seed playback cache")
	}
	cache.Clear()
	if _, ok := cache.LookupCover(qqmusic.Sized(track.Album.PicURL, 600)); ok {
		t.Fatal("cover cache did not clear")
	}
	if _, ok := cache.LookupLyrics(track.ID); ok {
		t.Fatal("lyrics cache did not clear")
	}

	posts := make(chan func(), 32)
	media := &recordingMedia{}
	p := New(func(fn func()) { posts <- fn })
	p.Media = media
	p.Cache = cache
	p.Normalize = func() string { return NormalizeStandard }
	p.Offline = func(id int64) (string, bool) { return path, id == track.ID }
	p.OfflineCover = func(tr qqmusic.Track) ([]byte, bool) { return cover, tr.ID == track.ID }
	p.OfflineLyrics = func(id int64) (string, string, string, bool) {
		return "[00:01.00]离线歌词", "[00:01.00]offline lyric", "", id == track.ID
	}
	p.OfflineLoudness = func(id int64) (qqmusic.Loudness, bool) { return loudness, id == track.ID }

	p.Cue([]qqmusic.Track{track})
	p.loadSkipping(0, 0, false, 0)
	defer p.stop()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	artworkShown := func() bool {
		for _, info := range media.shows {
			if bytes.Equal(info.Artwork, cover) {
				return true
			}
		}
		return false
	}
	for p.Stream() == nil || !p.lyricsLoaded || !artworkShown() {
		if p.Stream() == nil && !p.loading {
			t.Fatalf("offline track failed to load: %q", p.err)
		}
		select {
		case fn := <-posts:
			fn()
		case <-deadline.C:
			t.Fatal("timed out waiting for offline playback")
		}
	}

	info := p.Stream()
	if info.Gain != loudness.Gain || info.Peak != loudness.Peak {
		t.Fatalf("stream loudness = %v/%v, want %v/%v", info.Gain, info.Peak, loudness.Gain, loudness.Peak)
	}
	wantGain := 0.8 * 0.8 * math.Pow(10, (loudness.Gain+normPreamp(NormalizeStandard))/20)
	if got := p.out.Volume(); math.Abs(got-wantGain) > 1e-9 {
		t.Fatalf("output volume = %v, want %v", got, wantGain)
	}
	lines, loaded := p.Lyrics()
	if !loaded || len(lines) != 1 || lines[0].Text != "离线歌词" || lines[0].Translation != "offline lyric" {
		t.Fatalf("lyrics = %+v, loaded %v", lines, loaded)
	}
	if coverCalls.Load() != 0 || lyricCalls.Load() != 0 || loudnessCalls.Load() != 0 || urlCalls.Load() != 0 {
		t.Fatalf("network calls: cover=%d lyrics=%d loudness=%d url=%d", coverCalls.Load(), lyricCalls.Load(), loudnessCalls.Load(), urlCalls.Load())
	}
}

// Downloaded cover and lyrics win over stale playback-cache entries.
func TestPlayerOfflineCoverAndLyricsPrecedeCache(t *testing.T) {
	audioData, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "1-exhigh.mp3")
	if err := os.WriteFile(path, audioData, 0o600); err != nil {
		t.Fatal(err)
	}
	coverURL := "https://y.gtimg.cn/music/photo_new/T002R500x500M000cache-first.jpg"
	cache := NewCache(t.TempDir(), 10<<20)
	if !cache.KeepCover(qqmusic.Sized(coverURL, 600), []byte("stale-cover")) ||
		!cache.KeepLyrics(1, "[00:00.00]stale lyric", "", "") {
		t.Fatal("failed to seed playback cache")
	}

	originalCover, originalLyrics, originalURL := fetchCover, songLyrics, songURL
	t.Cleanup(func() { fetchCover, songLyrics, songURL = originalCover, originalLyrics, originalURL })
	var coverCalls, lyricCalls, urlCalls atomic.Int32
	fetchCover = func(context.Context, string) ([]byte, error) {
		coverCalls.Add(1)
		return nil, errors.New("cover network should not be used")
	}
	songLyrics = func(context.Context, int64) (string, string, string, error) {
		lyricCalls.Add(1)
		return "", "", "", errors.New("lyrics network should not be used")
	}
	songURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		urlCalls.Add(1)
		return nil, errors.New("stream network should not be used")
	}

	cover := []byte("offline-cover")
	posts := make(chan func(), 32)
	media := &recordingMedia{}
	p := New(func(fn func()) { posts <- fn })
	p.Media = media
	p.Cache = cache
	p.Offline = func(id int64) (string, bool) { return path, id == 1 }
	p.OfflineCover = func(track qqmusic.Track) ([]byte, bool) { return cover, track.ID == 1 }
	p.OfflineLyrics = func(id int64) (string, string, string, bool) {
		return "[00:01.00]offline lyric", "", "", id == 1
	}
	track := qqmusic.Track{ID: 1, Name: "缓存优先", Duration: 5000, Album: qqmusic.Album{PicURL: coverURL}}
	p.Cue([]qqmusic.Track{track})
	p.loadSkipping(0, 0, false, 0)
	defer p.stop()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	artworkShown := func(want []byte) bool {
		for _, info := range media.shows {
			if bytes.Equal(info.Artwork, want) {
				return true
			}
		}
		return false
	}
	for p.Stream() == nil || !p.lyricsLoaded || !artworkShown(cover) {
		if p.Stream() == nil && !p.loading {
			t.Fatalf("offline track failed to load: %q", p.err)
		}
		select {
		case fn := <-posts:
			fn()
		case <-deadline.C:
			t.Fatal("timed out waiting for offline replacements")
		}
	}
	if artworkShown([]byte("stale-cover")) {
		t.Fatal("stale cached cover was announced")
	}
	lines, loaded := p.Lyrics()
	if !loaded || len(lines) != 1 || lines[0].Text != "offline lyric" {
		t.Fatalf("lyrics = %+v, loaded %v", lines, loaded)
	}
	if coverCalls.Load() != 0 || lyricCalls.Load() != 0 || urlCalls.Load() != 0 {
		t.Fatalf("network calls: cover=%d lyrics=%d url=%d", coverCalls.Load(), lyricCalls.Load(), urlCalls.Load())
	}
}

// Local loudness from a track or the offline hook skips the QQ metadata request.
func TestOpenTrackWithOfflineUsesLocalLoudness(t *testing.T) {
	audioData, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "1-exhigh.mp3")
	if err := os.WriteFile(path, audioData, 0o600); err != nil {
		t.Fatal(err)
	}
	original := songLoudness
	t.Cleanup(func() { songLoudness = original })
	var calls atomic.Int32
	songLoudness = func(context.Context, qqmusic.Track) (qqmusic.Loudness, error) {
		calls.Add(1)
		return qqmusic.Loudness{}, errors.New("network should not be used")
	}
	for _, tc := range []struct {
		name        string
		trackVolume *qqmusic.Loudness
		offline     func(int64) (qqmusic.Loudness, bool)
		want        qqmusic.Loudness
	}{
		{
			name:        "track volume",
			trackVolume: &qqmusic.Loudness{Gain: -5, Peak: 0.8},
			want:        qqmusic.Loudness{Gain: -5, Peak: 0.8},
		},
		{
			name:    "offline hook",
			offline: func(id int64) (qqmusic.Loudness, bool) { return qqmusic.Loudness{Gain: -6, Peak: 0.9}, id == 1 },
			want:    qqmusic.Loudness{Gain: -6, Peak: 0.9},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls.Store(0)
			track := qqmusic.Track{ID: 1, Duration: 5000, Volume: tc.trackVolume}
			info, stream, late, err := openTrackWithOffline(context.Background(), nil, func(id int64) (string, bool) { return path, id == 1 }, tc.offline, track, "standard", true)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			if late != nil {
				t.Fatal("local loudness left a pending metadata channel")
			}
			if info.Gain != tc.want.Gain || info.Peak != tc.want.Peak {
				t.Fatalf("gain/peak = %v/%v, want %v/%v", info.Gain, info.Peak, tc.want.Gain, tc.want.Peak)
			}
			if calls.Load() != 0 {
				t.Fatalf("songLoudness called %d times", calls.Load())
			}
		})
	}
}
