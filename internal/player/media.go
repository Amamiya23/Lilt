package player

import (
	"time"

	"github.com/egoist/mygo"
)

// MediaInfo is what the system's media controls show.
type MediaInfo struct {
	Title, Artist, Album string
	Artwork              []byte
	Duration             time.Duration
	Position             time.Duration
	State                mygo.PlaybackState
	Commands             mygo.MediaCommand
}

// Media receives what the player shows the system's media controls.
type Media interface {
	Show(MediaInfo)
	SetPlayback(mygo.PlaybackState, time.Duration)
	Clear()
}

// nowPlayingMedia is MyGo's cross-platform media integration, used when
// the app does not provide one of its own.
type nowPlayingMedia struct{}

func (nowPlayingMedia) Show(info MediaInfo) {
	mygo.NowPlaying.Set(mygo.NowPlayingInfo{
		Title:    info.Title,
		Artist:   info.Artist,
		Album:    info.Album,
		Artwork:  info.Artwork,
		Duration: info.Duration,
		Position: info.Position,
		State:    info.State,
		Commands: info.Commands,
	})
}

func (nowPlayingMedia) SetPlayback(state mygo.PlaybackState, position time.Duration) {
	mygo.NowPlaying.SetPlayback(state, position)
}

func (nowPlayingMedia) Clear() { mygo.NowPlaying.Clear() }

func (p *Player) media() Media {
	if p.Media != nil {
		return p.Media
	}
	return nowPlayingMedia{}
}
