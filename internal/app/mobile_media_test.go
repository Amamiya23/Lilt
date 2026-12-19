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
	infos     []mobilemedia.Info
	states    []mobilemedia.State
	positions []time.Duration
	cleared   int
	commands  func(mobilemedia.Command, time.Duration)
}

func (s *recordingMediaSession) Show(info mobilemedia.Info) {
	s.infos = append(s.infos, info)
}

func (s *recordingMediaSession) SetPlayback(state mobilemedia.State, position time.Duration) {
	s.states = append(s.states, state)
	s.positions = append(s.positions, position)
}

func (s *recordingMediaSession) Clear() { s.cleared++ }

func (s *recordingMediaSession) OnCommand(fn func(mobilemedia.Command, time.Duration)) {
	s.commands = fn
}

// The mobile bridge maps track metadata, playback state and commands to the native media session.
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
	if len(session.positions) != 1 || session.positions[0] != 12*time.Second {
		t.Fatalf("playback positions = %v, want 12s", session.positions)
	}
	media.Clear()
	if session.cleared != 1 {
		t.Fatalf("cleared %d times, want 1", session.cleared)
	}
	if media.showing || media.last.Title != "" || media.last.Artist != "" || media.last.Album != "" ||
		len(media.last.Artwork) != 0 || media.last.Duration != 0 || media.last.Position != 0 ||
		media.last.State != 0 || media.last.Commands != 0 {
		t.Fatalf("clear left stale media state: showing=%v last=%+v", media.showing, media.last)
	}
}

// The bridge maps the player's queue shuffle and liked state into the Info the system receives.
func TestMobileMediaBridgeMapsCapabilities(t *testing.T) {
	p := player.New(func(func()) {})
	p.Cue([]qqmusic.Track{{ID: 1, Duration: 120000}, {ID: 2, Duration: 120000}})
	p.ToggleShuffle()

	a := newTestApp()
	a.pl = p
	a.profile = &qqmusic.Profile{UserID: 1}
	a.liked = map[int64]bool{1: true}
	session := &recordingMediaSession{}
	media := &mobileMedia{session: session, player: p, app: a}
	media.Show(player.MediaInfo{
		Title:    "Song",
		Artist:   "Artist",
		Album:    "Album",
		State:    mygo.PlaybackPlaying,
		Commands: mygo.MediaNext | mygo.MediaSeek,
	})
	if len(session.infos) != 1 {
		t.Fatalf("showed %d tracks, want 1", len(session.infos))
	}
	info := session.infos[0]
	if !info.CanNext || info.CanPrevious || !info.CanSeek {
		t.Fatalf("command capabilities = next:%v previous:%v seek:%v, want true/false/true", info.CanNext, info.CanPrevious, info.CanSeek)
	}
	if !info.CanShuffle || !info.Shuffle {
		t.Fatalf("shuffle capabilities = can:%v on:%v, want true/true", info.CanShuffle, info.Shuffle)
	}
	if !info.CanLike || !info.Liked {
		t.Fatalf("like capabilities = can:%v liked:%v, want true/true", info.CanLike, info.Liked)
	}
}

// Seeking from the system's media controls clamps to the current track.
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

// Media actions toggle shuffle through the existing player queue state.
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

// A like command toggles the current track and refreshes the session with the new state.
func TestMobileMediaLikeCommand(t *testing.T) {
	posts := make(chan func(), 1)
	likeSong = func(int64, bool) error { return nil }
	defer func() { likeSong = qqmusic.Like }()

	p := player.New(func(func()) {})
	p.Cue([]qqmusic.Track{{ID: 7, Name: "Song", Duration: 120000}})
	a := newTestApp()
	a.pl = p
	a.profile = &qqmusic.Profile{UserID: 1}
	a.liked = map[int64]bool{}
	a.postFn = func(fn func()) { posts <- fn }

	session := &recordingMediaSession{}
	media := &mobileMedia{session: session, player: p, app: a}
	media.Show(player.MediaInfo{Title: "Song", State: mygo.PlaybackPlaying, Commands: mygo.MediaPlay | mygo.MediaPause})
	media.command(mobilemedia.Like, 0)
	if !a.isLiked(p.Current()) {
		t.Fatal("like command did not like the current track")
	}
	if len(session.infos) < 2 {
		t.Fatalf("showed %d times, want a refresh after like", len(session.infos))
	}
	last := session.infos[len(session.infos)-1]
	if !last.CanLike || !last.Liked {
		t.Fatalf("refreshed info = canLike:%v liked:%v, want true/true", last.CanLike, last.Liked)
	}
	<-posts
}
