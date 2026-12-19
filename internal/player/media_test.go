package player

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/qqmusic"
)

type recordingMedia struct {
	shows   []MediaInfo
	states  []mygo.PlaybackState
	cleared int
}

func (m *recordingMedia) Show(info MediaInfo) { m.shows = append(m.shows, info) }

func (m *recordingMedia) SetPlayback(state mygo.PlaybackState, _ time.Duration) {
	m.states = append(m.states, state)
}

func (m *recordingMedia) Clear() { m.cleared++ }

// An injected media sink receives track artwork, playback changes, and a clear at the end of the queue.
func TestMediaSinkTracksPlayback(t *testing.T) {
	media := &recordingMedia{}
	p := &Player{Media: media, at: -1, post: func(func()) {}}
	track := qqmusic.Track{
		ID:       1,
		Name:     "Song",
		Artists:  []qqmusic.Artist{{Name: "Artist"}},
		Album:    qqmusic.Album{Name: "Album"},
		Duration: 180000,
	}
	p.Cue([]qqmusic.Track{track})
	p.playing = true
	cover := []byte("cover")
	p.announce(p.Current(), cover)
	if len(media.shows) != 1 {
		t.Fatalf("showed %d tracks, want 1", len(media.shows))
	}
	got := media.shows[0]
	if got.Title != track.Name || got.Artist != "Artist" || got.Album != track.Album.Name ||
		!bytes.Equal(got.Artwork, cover) || got.Duration != track.Length() || got.State != mygo.PlaybackPlaying {
		t.Fatalf("unexpected media info: %+v", got)
	}

	p.playing = false
	p.sync()
	if len(media.states) == 0 || media.states[len(media.states)-1] != mygo.PlaybackPaused {
		t.Fatalf("playback states = %v, want paused", media.states)
	}

	p.Remove(0)
	if media.cleared != 1 {
		t.Fatalf("cleared %d times, want 1", media.cleared)
	}
}
