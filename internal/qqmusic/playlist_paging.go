package qqmusic

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

const playlistPageSize = 100

type playlistPage[T any] struct {
	items    []T
	rawCount int
	total    int64
	more     bool
	hasMore  bool // whether hasmore was present, even if false
}

type playlistPageResult[T any] struct {
	playlistPage[T]
	err error
}

type likedSongsPage struct{ playlistPage[int64] }

func (p *likedSongsPage) UnmarshalJSON(raw []byte) error {
	var data struct {
		Code    json.RawMessage `json:"code"`
		Subcode json.RawMessage `json:"subcode"`
		Total   json.RawMessage `json:"total_song_num"`
		More    json.RawMessage `json:"hasmore"`
		Songs   json.RawMessage `json:"songlist"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	for _, code := range []json.RawMessage{data.Code, data.Subcode} {
		if len(code) != 0 && string(code) != "0" {
			return fmt.Errorf("qqmusic: liked songs code %s", code)
		}
	}
	var songs []likedSongIdentity
	if json.Unmarshal(data.Songs, &songs) != nil {
		// Keep the previous empty-page behavior. Paging decides whether a
		// lack of rows is a valid end or an incomplete read.
		songs = nil
	}
	p.playlistPage = playlistPage[int64]{
		items: make([]int64, 0, len(songs)), rawCount: len(songs),
		total: rawNumber(data.Total), more: rawNumber(data.More) == 1 || string(data.More) == "true",
	}
	for _, song := range songs {
		if id := song.trackID(); id > 0 {
			p.items = append(p.items, id)
		}
	}
	return nil
}

type likedSongIdentity struct {
	ID        json.RawMessage `json:"id"`
	SongID    json.RawMessage `json:"songid"`
	SongIDAlt json.RawMessage `json:"songId"`
	MID       json.RawMessage `json:"mid"`
	SongMID   json.RawMessage `json:"songmid"`
	SongMid   json.RawMessage `json:"songMid"`
	MusicData json.RawMessage `json:"musicData"`
	SongInfo  json.RawMessage `json:"songInfo"`
	TrackInfo json.RawMessage `json:"track_info"`
}

func (s likedSongIdentity) trackID() int64 {
	// Match parseTrack's wrapper precedence and require an ID and a MID,
	// as convertTracks does when filtering playlist rows.
	s.unwrap(s.MusicData)
	s.unwrap(s.SongInfo)
	s.unwrap(s.TrackInfo)
	for _, raw := range []json.RawMessage{s.MID, s.SongMID, s.SongMid} {
		var mid string
		if len(raw) > 0 && json.Unmarshal(raw, &mid) == nil && mid != "" {
			return rawNumber(s.ID, s.SongID, s.SongIDAlt)
		}
	}
	return 0
}

func (s *likedSongIdentity) unwrap(raw json.RawMessage) {
	if hasRaw(raw) {
		var song likedSongIdentity
		if json.Unmarshal(raw, &song) == nil {
			*s = song
		}
	}
}

// prefetchPlaylistPages fetches fixed-offset pages after page zero. It returns
// results in offset order through the first error, short page, or final page.
func prefetchPlaylistPages[T any](pages int, fetch func(context.Context, int) (playlistPage[T], error)) []playlistPageResult[T] {
	results := make([]playlistPageResult[T], pages)
	workers := min(pages, 4)
	inFlight := make(map[int]context.CancelFunc, workers)
	nextPage, stopPage := 0, pages
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				mu.Lock()
				if nextPage >= stopPage {
					mu.Unlock()
					return
				}
				idx := nextPage
				nextPage++
				ctx, cancel := context.WithCancel(context.Background())
				inFlight[idx] = cancel
				mu.Unlock()

				page, err := fetch(ctx, (idx+1)*playlistPageSize)
				cancel()
				results[idx] = playlistPageResult[T]{playlistPage: page, err: err}
				stop := err != nil || page.rawCount < playlistPageSize || !page.more

				mu.Lock()
				delete(inFlight, idx)
				if stop && idx+1 < stopPage {
					stopPage = idx + 1
					for later, cancel := range inFlight {
						if later > idx {
							cancel()
						}
					}
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return results[:stopPage]
}
