package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/qqmusic"
)

func recentTestApp(t *testing.T) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	a := newTestApp()
	a.settings = defaultSettings()
	a.loadRecent()
	return a, dir
}

// stubPlayerLoads keeps UI tests from starting network streams when they play a queue.
func stubPlayerLoads(a *app) {
	a.pl.Changed = func() {
		a.refreshView()
		if a.pl.Loading() {
			a.pl.SuspendForCacheMove()
		}
	}
}

// Recent plays deduplicate by ID or MID and move a replayed track to the front.
func TestRecentStoreDedupAndRecency(t *testing.T) {
	a, _ := recentTestApp(t)
	a.recordRecent(qqmusic.Track{ID: 1, Name: "一"})
	a.recordRecent(qqmusic.Track{ID: 2, Name: "二"})
	a.recordRecent(qqmusic.Track{ID: 1, Name: "一（重播）"})
	if len(a.recent) != 2 || a.recent[0].Track.ID != 1 || a.recent[0].Track.Name != "一（重播）" || a.recent[1].Track.ID != 2 {
		t.Fatalf("recency order = %+v", a.recent)
	}
	if a.recent[0].PlayedAt.IsZero() || a.recent[1].PlayedAt.IsZero() || a.recent[0].PlayedAt.Before(a.recent[1].PlayedAt) {
		t.Fatalf("played times = %v, %v", a.recent[0].PlayedAt, a.recent[1].PlayedAt)
	}

	a.recordRecent(qqmusic.Track{MID: "mid-1", Name: "匿名一"})
	a.recordRecent(qqmusic.Track{ID: 3, Name: "三"})
	a.recordRecent(qqmusic.Track{MID: "mid-1", Name: "匿名一（重播）"})
	if len(a.recent) != 4 || a.recent[0].Track.MID != "mid-1" || a.recent[0].Track.Name != "匿名一（重播）" {
		t.Fatalf("MID dedup = %+v", a.recent)
	}
	a.recentWrites.wait()
}

// Recent plays keep at most 200 tracks, dropping the oldest.
func TestRecentStoreCap(t *testing.T) {
	a, _ := recentTestApp(t)
	for i := range recentLimit + 25 {
		a.recordRecent(qqmusic.Track{ID: int64(i + 1), Name: "歌曲"})
	}
	if len(a.recent) != recentLimit {
		t.Fatalf("len = %d, want %d", len(a.recent), recentLimit)
	}
	if a.recent[0].Track.ID != recentLimit+25 || a.recent[recentLimit-1].Track.ID != 26 {
		t.Fatalf("capped order starts %d ends %d", a.recent[0].Track.ID, a.recent[recentLimit-1].Track.ID)
	}
	a.recentWrites.wait()
}

// Recent plays clear to an empty history both in memory and on disk.
func TestRecentStoreClear(t *testing.T) {
	a, dir := recentTestApp(t)
	a.recordRecent(qqmusic.Track{ID: 1, Name: "一"})
	a.recentWrites.wait()
	a.clearRecent()
	if len(a.recent) != 0 {
		t.Fatalf("clear kept %d tracks", len(a.recent))
	}
	a.recentWrites.wait()
	b, err := os.ReadFile(filepath.Join(dir, "recent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("saved cleared history = %s", b)
	}
	restored := newTestApp()
	restored.loadRecent()
	if len(restored.recent) != 0 {
		t.Fatalf("loaded cleared history = %+v", restored.recent)
	}
}

// A saved track keeps every field and its timestamp across a disk round trip,
// with no temporary file left behind.
func TestRecentStoreDiskRoundTrip(t *testing.T) {
	a, dir := recentTestApp(t)
	want := qqmusic.Track{
		ID: 42, MID: "mid-42", MediaMID: "media-42", Name: "春日影", Duration: 253000,
		Artists: []qqmusic.Artist{{ID: 7, MID: "artist-7", Name: "MyGO!!!!!"}},
		Album:   qqmusic.Album{ID: 8, MID: "album-8", Name: "迷跡波", PicURL: "cover"},
	}
	a.recordRecent(want)
	playedAt := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	a.recent[0].PlayedAt = playedAt
	a.saveRecent()
	a.recentWrites.wait()

	path := filepath.Join(dir, "recent.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"name":"春日影"`, `"name":"迷跡波"`, `"mid":"mid-42"`, `"playedAt"`} {
		if !strings.Contains(string(raw), field) {
			t.Fatalf("saved recent.json missing %s: %s", field, raw)
		}
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatalf("temporary recent file remains: %v", err)
	}

	restored := newTestApp()
	restored.loadRecent()
	if len(restored.recent) != 1 {
		t.Fatalf("loaded %d tracks", len(restored.recent))
	}
	got := restored.recent[0]
	if got.Track.ID != want.ID || got.Track.MID != want.MID || got.Track.MediaMID != want.MediaMID ||
		got.Track.Name != want.Name || got.Track.Duration != want.Duration ||
		len(got.Track.Artists) != 1 || got.Track.Artists[0].Name != "MyGO!!!!!" ||
		got.Track.Album.ID != want.Album.ID || got.Track.Album.Name != want.Album.Name || got.Track.Album.PicURL != want.Album.PicURL {
		t.Fatalf("restored track = %+v", got.Track)
	}
	if !got.PlayedAt.Equal(playedAt) {
		t.Fatalf("playedAt = %v, want %v", got.PlayedAt, playedAt)
	}
}

// Playing a track records it once; pausing and seeking do not duplicate it, and
// a track change moves the new track to the front.
func TestRecentRecordsPlaybackChanges(t *testing.T) {
	a, _ := recentTestApp(t)
	a.pl.Changed = a.notePlayback
	tracks := []qqmusic.Track{{ID: 1, Name: "一"}, {ID: 2, Name: "二"}}
	a.pl.Cue(tracks)
	a.pl.Seek(0) // paused: nothing has played yet
	if len(a.recent) != 0 {
		t.Fatalf("paused track was recorded: %+v", a.recent)
	}
	a.pl.Hold(0)
	a.pl.Seek(time.Second)
	a.pl.Seek(2 * time.Second)
	if len(a.recent) != 1 || a.recent[0].Track.ID != 1 {
		t.Fatalf("playing track recorded %+v", a.recent)
	}
	a.pl.Cue(tracks[1:])
	a.pl.Seek(0)
	if len(a.recent) != 2 || a.recent[0].Track.ID != 2 || a.recent[1].Track.ID != 1 {
		t.Fatalf("track change order = %+v", a.recent)
	}
	a.pl.Cue(tracks[:1])
	a.pl.Seek(0)
	if len(a.recent) != 2 || a.recent[0].Track.ID != 1 || a.recent[1].Track.ID != 2 {
		t.Fatalf("replayed track order = %+v", a.recent)
	}
	a.recentWrites.wait()
}
