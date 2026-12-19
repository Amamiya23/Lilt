package player

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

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
	info, stream, _, err := openTrackWithOffline(context.Background(), cache, offline, qqmusic.Track{ID: 1, Duration: 60000}, "standard", false)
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
