package player

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"lilt/internal/qqmusic"
)

// Use local audio and a controlled lyric response so both orders of arrival
// exercise real track changes without calling a music service.
func TestLyricsPrefetchSwitch(t *testing.T) {
	for _, mode := range []string{"ready", "pending", "failed"} {
		t.Run(mode, func(t *testing.T) {
			original := songLyrics
			t.Cleanup(func() { songLyrics = original })
			var calls atomic.Int32
			songLyrics = func(ctx context.Context, id int64) (string, string, string, error) {
				if id != 3 {
					t.Errorf("unexpected lyrics request for %d", id)
				}
				if calls.Add(1) == 1 && mode == "failed" {
					return "", "", "", errors.New("temporary failure")
				}
				return "[00:03]下一首", "[00:03]译文", "", nil
			}
			posts := make(chan func(), 16)
			p := New(func(fn func()) { posts <- fn })
			defer p.stop()
			p.SetVolume(0)
			p.Cache = NewCache(t.TempDir(), 10<<20)
			p.Offline = func(int64) (string, bool) { return "testdata/seek.flac", true }
			p.OfflineLyrics = func(id int64) (string, string, string, bool) {
				return "[00:00]当前歌曲", "", "", id == 1
			}
			p.CanPlay = func(tr *qqmusic.Track) bool { return tr.Playable() }
			p.SetLyricsPrefetch(true)
			p.PlayQueue([]qqmusic.Track{{ID: 1}, {ID: 2, Unavailable: true}, {ID: 3}}, 0)
			for !p.Ready() || !p.lyricsLoaded {
				next(t, posts)
			}
			if p.nextLyrics == nil || p.nextLyrics.id != 3 {
				t.Fatal("did not prepare the next playable song")
			}
			if mode != "pending" {
				next(t, posts)
			}
			if len(p.lyrics) != 1 || p.lyrics[0].Text != "当前歌曲" {
				t.Fatal("prefetch replaced the currently playing song's lyrics")
			}
			request := p.nextLyrics
			p.Next()
			if mode == "ready" && (!p.lyricsLoaded || len(p.lyrics) != 1 || p.lyrics[0].Text != "下一首") {
				t.Fatal("ready lyrics were missing on the first playback update")
			}
			if mode == "pending" && (p.currentLyrics != request || p.lyricsLoaded || len(p.lyrics) != 0) {
				t.Fatal("switch did not adopt the pending request cleanly")
			}
			for !p.Ready() || !p.lyricsLoaded {
				next(t, posts)
			}
			wantCalls := int32(1)
			if mode == "failed" {
				wantCalls++
			}
			if calls.Load() != wantCalls || len(p.lyrics) != 1 || p.lyrics[0].Translation != "译文" || p.nextLyrics != nil {
				t.Fatalf("requests=%d, lyrics=%+v, next=%v", calls.Load(), p.lyrics, p.nextLyrics)
			}
			if _, ok := p.Cache.LookupLyrics(3); !ok {
				t.Fatal("network lyrics were not cached")
			}
		})
	}
}

func TestLyricsPrefetchQueueChanges(t *testing.T) {
	posts, p := posted()
	defer p.stop()
	p.Cue([]qqmusic.Track{{ID: 1}, {ID: 2}, {ID: 3}})
	p.order = []int{0, 2, 1}
	p.SetLyrics(nil)
	started := make(chan context.Context, 2)
	original := songLyrics
	t.Cleanup(func() { songLyrics = original })
	songLyrics = func(ctx context.Context, id int64) (string, string, string, error) {
		started <- ctx
		<-ctx.Done()
		return "", "", "", ctx.Err()
	}
	p.sync()
	if p.nextLyrics != nil {
		t.Fatal("prefetched while disabled")
	}
	p.SetLyricsPrefetch(true)
	if p.nextLyrics == nil || p.nextLyrics.id != 3 {
		t.Fatal("ignored shuffled playback order")
	}
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("prefetch did not start")
	}
	p.OfflineLyrics = func(id int64) (string, string, string, bool) {
		return "[00:00]插队", "", "", id == 4
	}
	p.PlayNext(qqmusic.Track{ID: 4})
	if ctx.Err() == nil || p.nextLyrics == nil || p.nextLyrics.id != 4 {
		t.Fatal("inserting a track did not replace the old request")
	}
	next(t, posts)
	if !p.nextLyrics.state.lyricsLoaded || len(p.nextLyrics.state.lyrics) != 1 || p.nextLyrics.state.lyrics[0].Text != "插队" {
		t.Fatal("did not use downloaded lyrics for the new successor")
	}
	p.SetLyricsPrefetch(false)
	if p.nextLyrics != nil {
		t.Fatal("disabling prefetch retained the next request")
	}
}
