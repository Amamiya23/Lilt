package player

import (
	"context"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"
)

type lyricState struct {
	lyrics       []lyrics.Line
	lyricsLoaded bool
	instrumental bool
}

// A request follows its song when the next track becomes current, even
// if the network response is still pending. Only the main thread publishes it.
type lyricRequest struct {
	id     int64
	cancel context.CancelFunc
	state  lyricState
	failed bool
}

// SetLyricsPrefetch prepares one playable successor for instant display.
func (p *Player) SetLyricsPrefetch(enabled bool) {
	p.prefetchLyrics = enabled
	p.syncNextLyrics()
}

func (p *Player) syncNextLyrics() {
	var next *qqmusic.Track
	// Give the current audio and lyrics priority. A pause keeps an existing
	// request, but a paused session restore should not start one.
	if p.prefetchLyrics && p.track != nil && p.Ready() && p.lyricsLoaded && p.repeat != RepeatOne {
		at := p.playableAt(p.at+1, 1, p.repeat == RepeatAll && p.feed == nil)
		if at >= 0 && p.queue[p.order[at]].ID != p.track.ID {
			next = &p.queue[p.order[at]]
		}
	}
	if req := p.nextLyrics; req != nil {
		if next != nil && next.ID == req.id {
			return
		}
		req.cancel()
		p.nextLyrics = nil
	}
	if next != nil && p.playing {
		p.nextLyrics = p.requestLyrics(*next)
	}
}

func (p *Player) requestLyrics(t qqmusic.Track) *lyricRequest {
	ctx, cancel := context.WithCancel(context.Background())
	req := &lyricRequest{id: t.ID, cancel: cancel}
	cache, offlineLyrics := p.Cache, p.OfflineLyrics
	lyricsForTrack := songLyrics
	localLyrics := p.LocalLyrics
	go func() {
		var lrc, trans, timed string
		var err error
		offline := false
		if t.ID > 0 && offlineLyrics != nil {
			if gotLRC, gotTrans, gotTimed, ok := offlineLyrics(t.ID); ok {
				lrc, trans, timed = gotLRC, gotTrans, gotTimed
				offline = true
			}
		}
		if t.ID < 0 {
			if localLyrics != nil {
				var ok bool
				lrc, trans, timed, ok = localLyrics(ctx, t)
				if !ok {
					lrc, trans, timed = "", "", ""
				}
			}
		} else if offline {
			// Downloaded lyrics need neither the playback cache nor the network.
		} else if cached, ok := cache.LookupLyrics(t.ID); ok {
			lrc, trans, timed = cached.LRC, cached.Translation, cached.Timed
		} else {
			lrc, trans, timed, err = lyricsForTrack(ctx, t.ID)
			if err == nil && ctx.Err() == nil {
				cache.KeepLyrics(t.ID, lrc, trans, timed)
			}
		}
		if ctx.Err() != nil {
			return
		}
		var lines []lyrics.Line
		if err == nil {
			lines = lyrics.Build(lrc, trans, timed)
		}
		instrumental := err == nil && len(lines) == 0 && lyrics.IsInstrumental(lrc)
		p.post(func() {
			if ctx.Err() != nil {
				return
			}
			req.failed = err != nil
			req.state = lyricState{lyrics: lines, lyricsLoaded: true, instrumental: instrumental}
			if p.currentLyrics == req {
				p.lyricState = req.state
				p.syncNextLyrics()
			}
		})
	}()
	return req
}
