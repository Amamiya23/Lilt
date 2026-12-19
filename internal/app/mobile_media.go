package app

import (
	"errors"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/mobilemedia"
	"lilt/internal/player"
)

type mobileMedia struct {
	session mobilemedia.Session
	player  *player.Player
	app     *app
	last    player.MediaInfo
	showing bool
}

func (a *app) initMobileMedia() {
	if runtime.GOOS != "android" && runtime.GOOS != "ios" {
		return
	}
	session, err := mobilemedia.NewSession()
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			log.Printf("%s media session: %v", runtime.GOOS, err)
		}
		return
	}
	media := &mobileMedia{session: session, player: a.pl, app: a}
	session.OnCommand(media.command)
	a.media = media
	a.pl.Media = media
}

func mobileMediaState(state mygo.PlaybackState) mobilemedia.State {
	switch state {
	case mygo.PlaybackPlaying:
		return mobilemedia.Playing
	case mygo.PlaybackStopped:
		return mobilemedia.Stopped
	default:
		return mobilemedia.Paused
	}
}

func (m *mobileMedia) Show(info player.MediaInfo) {
	m.last = info
	m.showing = true
	m.session.Show(m.info(info))
}

func (m *mobileMedia) info(info player.MediaInfo) mobilemedia.Info {
	result := mobilemedia.Info{
		Track: mobilemedia.Track{
			Title:    info.Title,
			Artist:   info.Artist,
			Album:    info.Album,
			Artwork:  info.Artwork,
			Duration: info.Duration,
		},
		State:       mobileMediaState(info.State),
		Position:    info.Position,
		CanNext:     info.Commands&mygo.MediaNext != 0,
		CanPrevious: info.Commands&mygo.MediaPrevious != 0,
		CanSeek:     info.Commands&mygo.MediaSeek != 0,
		CanLike:     m.player != nil && m.player.Current() != nil,
	}
	if m.player != nil {
		result.CanShuffle = len(m.player.Queue()) > 1
		result.Shuffle = m.player.Shuffle()
		if tr := m.player.Current(); tr != nil && m.app != nil {
			result.Liked = m.app.isLiked(tr)
		}
	}
	return result
}

func (m *mobileMedia) SetPlayback(state mygo.PlaybackState, position time.Duration) {
	m.last.State, m.last.Position = state, position
	m.session.SetPlayback(mobileMediaState(state), position)
}

func (m *mobileMedia) Clear() {
	m.showing = false
	m.last = player.MediaInfo{}
	m.session.Clear()
}

func (m *mobileMedia) refresh() {
	if !m.showing {
		return
	}
	m.session.Show(m.info(m.last))
}

func (m *mobileMedia) command(cmd mobilemedia.Command, position time.Duration) {
	p := m.player
	if p == nil {
		return
	}
	switch cmd {
	case mobilemedia.Play:
		if !p.Playing() {
			p.TogglePlay()
		}
	case mobilemedia.Pause:
		if p.Playing() {
			p.TogglePlay()
		}
	case mobilemedia.Next:
		p.Next()
	case mobilemedia.Previous:
		p.Prev()
	case mobilemedia.Shuffle:
		p.ToggleShuffle()
	case mobilemedia.Like:
		if m.app != nil {
			m.app.likeCurrent()
			m.refresh()
		}
	case mobilemedia.Seek:
		if position < 0 {
			position = 0
		}
		if duration := p.Duration(); duration > 0 && position > duration {
			position = duration
		}
		p.Seek(position)
	}
}
