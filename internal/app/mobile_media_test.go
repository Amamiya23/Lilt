package app

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/mobilemedia"
	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

type recordingMediaSession struct {
	infos    []mobilemedia.Info
	states   []mobilemedia.State
	cleared  int
	commands func(mobilemedia.Command, time.Duration)
}

func (s *recordingMediaSession) Show(info mobilemedia.Info) {
	s.infos = append(s.infos, info)
}

func (s *recordingMediaSession) SetPlayback(state mobilemedia.State, _ time.Duration) {
	s.states = append(s.states, state)
}

func (s *recordingMediaSession) Clear() { s.cleared++ }

func (s *recordingMediaSession) OnCommand(fn func(mobilemedia.Command, time.Duration)) {
	s.commands = fn
}

// The Android bridge maps track metadata, playback state and commands to the native media session.
func TestMobileMediaBridgeMapsPlayback(t *testing.T) {
	session := &recordingMediaSession{}
	media := &mobileMedia{session: session}
	cover := []byte{1, 2, 3}
	media.Show(player.MediaInfo{
		Title:    "Song",
		Artist:   "Artist",
		Album:    "Album",
		Artwork:  cover,
		Duration: 3 * time.Minute,
		Position: 10 * time.Second,
		State:    mygo.PlaybackPlaying,
		Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek,
	})
	if len(session.infos) != 1 {
		t.Fatalf("showed %d tracks, want 1", len(session.infos))
	}
	info := session.infos[0]
	if info.Track.Title != "Song" || info.Track.Artist != "Artist" || info.Track.Album != "Album" ||
		!bytes.Equal(info.Track.Artwork, cover) || info.State != mobilemedia.Playing ||
		info.Position != 10*time.Second || !info.CanNext || !info.CanPrevious || !info.CanSeek {
		t.Fatalf("unexpected media info: %+v", info)
	}

	media.SetPlayback(mygo.PlaybackPaused, 12*time.Second)
	if len(session.states) != 1 || session.states[0] != mobilemedia.Paused {
		t.Fatalf("playback states = %v, want paused", session.states)
	}
	media.Clear()
	if session.cleared != 1 {
		t.Fatalf("cleared %d times, want 1", session.cleared)
	}
}

// Seeking from Android's media controls clamps to the current track.
func TestMobileMediaSeekClampsToDuration(t *testing.T) {
	player := player.New(func(func()) {})
	player.Cue([]qqmusic.Track{{ID: 1, Duration: 120000}})
	media := &mobileMedia{player: player}
	media.command(mobilemedia.Seek, 30*time.Second)
	if player.Position() != 30*time.Second {
		t.Fatalf("position = %v, want 30s", player.Position())
	}
	media.command(mobilemedia.Seek, 3*time.Minute)
	if player.Position() != 2*time.Minute {
		t.Fatalf("position = %v, want 2m", player.Position())
	}
}

// Android media actions toggle shuffle through the existing player queue state.
func TestMobileMediaShuffleCommand(t *testing.T) {
	p := player.New(func(func()) {})
	p.Cue([]qqmusic.Track{{ID: 1, Duration: 120000}, {ID: 2, Duration: 120000}})
	media := &mobileMedia{player: p}
	if p.Shuffle() {
		t.Fatal("shuffle unexpectedly enabled")
	}
	media.command(mobilemedia.Shuffle, 0)
	if !p.Shuffle() {
		t.Fatal("shuffle command did not enable shuffle")
	}
	media.command(mobilemedia.Shuffle, 0)
	if p.Shuffle() {
		t.Fatal("second shuffle command did not disable shuffle")
	}
}
