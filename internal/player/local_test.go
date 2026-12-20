package player

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lilt/internal/qqmusic"
)

// Local tracks open through Offline without loudness, URL, cache, or QQ lyrics calls.
func TestOpenLocalTrackBypassesQQPaths(t *testing.T) {
	originalURL, originalLoudness := songURL, songLoudness
	t.Cleanup(func() { songURL, songLoudness = originalURL, originalLoudness })
	var urlCalls, loudnessCalls atomic.Int32
	songURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		urlCalls.Add(1)
		return nil, errors.New("network should not be used")
	}
	songLoudness = func(context.Context, qqmusic.Track) (qqmusic.Loudness, error) {
		loudnessCalls.Add(1)
		return qqmusic.Loudness{}, nil
	}

	samples := make([]int16, 160*2)
	path := filepath.Join(t.TempDir(), "local.wav")
	if err := os.WriteFile(path, testWAVFile(testWAVFormat(1, 2, 8000, 16), packSample16(samples...)), 0o600); err != nil {
		t.Fatal(err)
	}
	offline := func(id int64) (string, bool) { return path, id == -7 }
	track := qqmusic.Track{ID: -7, Duration: 20}
	info, stream, loudness, err := openTrackWithOffline(context.Background(), nil, offline, nil, track, "standard", true)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, ok := stream.(*wavStream); !ok {
		t.Fatalf("opened %T, want *wavStream", stream)
	}
	if info == nil || info.Type != "wav" || loudness != nil {
		t.Fatalf("stream info = %+v, loudness channel = %v", info, loudness)
	}
	if urlCalls.Load() != 0 || loudnessCalls.Load() != 0 {
		t.Fatalf("QQ calls: URL %d, loudness %d", urlCalls.Load(), loudnessCalls.Load())
	}

	if _, _, _, err := openTrackWithOffline(context.Background(), nil, nil, nil, track, "standard", false); err == nil || err.Error() != "找不到本地音频文件" {
		t.Fatalf("missing local track error = %v", err)
	}
	bad := filepath.Join(t.TempDir(), "broken.wav")
	if err := os.WriteFile(bad, []byte("not audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := openTrackWithOffline(context.Background(), nil, func(int64) (string, bool) { return bad, true }, nil, track, "standard", false); err == nil || err.Error() != "无法读取本地音频文件" {
		t.Fatalf("unreadable local track error = %v", err)
	}
}

// A local track loads with the LocalLyrics hook and never enters the QQ Music hooks.
func TestPlayerLocalTrackUsesLocalLyrics(t *testing.T) {
	originalURL, originalLoudness, originalLyrics := songURL, songLoudness, songLyrics
	t.Cleanup(func() { songURL, songLoudness, songLyrics = originalURL, originalLoudness, originalLyrics })
	var urlCalls, loudnessCalls, qqLyricCalls, localCalls atomic.Int32
	songURL = func(context.Context, int64, string) (*qqmusic.Stream, error) {
		urlCalls.Add(1)
		return nil, errors.New("network should not be used")
	}
	songLoudness = func(context.Context, qqmusic.Track) (qqmusic.Loudness, error) {
		loudnessCalls.Add(1)
		return qqmusic.Loudness{}, nil
	}
	songLyrics = func(context.Context, int64) (string, string, string, error) {
		qqLyricCalls.Add(1)
		return "", "", "", errors.New("QQ lyrics should not be used")
	}

	path := filepath.Join(t.TempDir(), "local.wav")
	if err := os.WriteFile(path, testWAVFile(testWAVFormat(1, 1, 8000, 16), packSample16(make([]int16, 160)...)), 0o600); err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 32)
	p := &Player{
		post:      func(fn func()) { posts <- fn },
		Media:     &recordingMedia{},
		Normalize: func() string { return NormalizeStandard },
		Offline:   func(id int64) (string, bool) { return path, id == -1 },
		LocalLyrics: func(_ context.Context, track qqmusic.Track) (string, string, string, bool) {
			localCalls.Add(1)
			if track.ID >= 0 {
				t.Errorf("LocalLyrics received track ID %d", track.ID)
			}
			return "[00:00.00]local lyric", "", "", true
		},
	}
	p.Cue([]qqmusic.Track{{ID: -1, Duration: 20}})
	p.loadSkipping(0, 0, false, 0)
	defer p.stop()
	waitLocalLoad(t, p, posts)

	if p.Stream() == nil || p.Stream().Type != "wav" {
		t.Fatalf("stream = %+v", p.Stream())
	}
	if len(p.lyrics) != 1 || p.lyrics[0].Text != "local lyric" || !p.lyricsLoaded || p.instrumental {
		t.Fatalf("lyrics = %+v, loaded %v, instrumental %v", p.lyrics, p.lyricsLoaded, p.instrumental)
	}
	if localCalls.Load() != 1 {
		t.Fatalf("LocalLyrics called %d times, want 1", localCalls.Load())
	}
	if urlCalls.Load() != 0 || loudnessCalls.Load() != 0 || qqLyricCalls.Load() != 0 {
		t.Fatalf("QQ calls: URL %d, loudness %d, lyrics %d", urlCalls.Load(), loudnessCalls.Load(), qqLyricCalls.Load())
	}
}

// A missing local lyric hook response marks lyrics loaded without calling the track instrumental.
func TestPlayerLocalLyricsFallback(t *testing.T) {
	originalLyrics := songLyrics
	t.Cleanup(func() { songLyrics = originalLyrics })
	var qqLyricCalls atomic.Int32
	songLyrics = func(context.Context, int64) (string, string, string, error) {
		qqLyricCalls.Add(1)
		return "", "", "", nil
	}
	path := filepath.Join(t.TempDir(), "local.wav")
	if err := os.WriteFile(path, testWAVFile(testWAVFormat(1, 1, 8000, 16), packSample16(make([]int16, 160)...)), 0o600); err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 32)
	p := &Player{
		post:        func(fn func()) { posts <- fn },
		Media:       &recordingMedia{},
		Offline:     func(id int64) (string, bool) { return path, id == -2 },
		LocalLyrics: func(context.Context, qqmusic.Track) (string, string, string, bool) { return "ignored", "", "", false },
	}
	p.Cue([]qqmusic.Track{{ID: -2, Duration: 20}})
	p.loadSkipping(0, 0, false, 0)
	defer p.stop()
	waitLocalLoad(t, p, posts)

	if len(p.lyrics) != 0 || !p.lyricsLoaded || p.instrumental {
		t.Fatalf("lyrics = %+v, loaded %v, instrumental %v", p.lyrics, p.lyricsLoaded, p.instrumental)
	}
	if qqLyricCalls.Load() != 0 {
		t.Fatalf("QQ lyrics called %d times", qqLyricCalls.Load())
	}
}

func waitLocalLoad(t *testing.T, p *Player, posts <-chan func()) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for p.stream == nil || !p.lyricsLoaded {
		if p.stream == nil && !p.loading {
			t.Fatalf("local track failed to load: %q", p.err)
		}
		select {
		case fn := <-posts:
			fn()
		case <-deadline.C:
			t.Fatalf("timed out waiting for local track: loading=%v lyrics=%v err=%q", p.loading, p.lyricsLoaded, p.err)
		}
	}
}
