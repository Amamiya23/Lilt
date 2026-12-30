package qqmusic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// RecentSong uses the client's playback time, independent of the server version.
type RecentSong struct {
	Track    Track     `json:"track"`
	PlayedAt time.Time `json:"playedAt"`
}

type RecentSnapshot struct {
	Version int64        `json:"version"`
	Songs   []RecentSong `json:"songs"`
}

func recentSession(ctx context.Context, uid int64) (Session, error) {
	s, err := playHistorySession(ctx)
	if err != nil {
		return Session{}, err
	}
	if uid <= 0 || s.MusicID != strconv.FormatInt(uid, 10) {
		return Session{}, ErrSessionChanged
	}
	return s, nil
}

// RecentSongsContext returns nil for an unchanged version. A changed response
// replaces the entire requested window, including removals on other devices.
func RecentSongsContext(ctx context.Context, uid, version int64, limit int) (*RecentSnapshot, error) {
	s, err := recentSession(ctx, uid)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code    *int  `json:"code"`
		Type    int   `json:"type"`
		Version int64 `json:"updateTime"`
		Data    struct {
			Songs []struct {
				LastTime int64  `json:"lastTime"`
				Track    object `json:"track"`
			} `json:"songList"`
		} `json:"data"`
	}
	param := map[string]any{"type": PlayHistoryTypeSong, "updateTime": version, "requestCnt": limit}
	if err := rpcWithSession(ctx, s, "music.musicasset.PlayRecentlyRead", "GetPlayRecentlyInfo", param, &resp, playHistoryComm(s), playHistoryHeaders(s)); err != nil {
		return nil, err
	}
	if resp.Code == nil || resp.Type != PlayHistoryTypeSong {
		return nil, errors.New("qqmusic: invalid recent songs response")
	}
	switch *resp.Code {
	case -300:
		return nil, nil // updateTime only echoes the caller's version.
	case 0:
	default:
		return nil, fmt.Errorf("qqmusic: GetPlayRecentlyInfo code %d", *resp.Code)
	}
	if resp.Data.Songs == nil || resp.Version <= 0 {
		return nil, errors.New("qqmusic: missing recent songs snapshot")
	}
	snap := &RecentSnapshot{Version: resp.Version, Songs: make([]RecentSong, 0, len(resp.Data.Songs))}
	for _, item := range resp.Data.Songs {
		tr := parseTrack(item.Track)
		if tr.ID <= 0 {
			continue
		}
		snap.Songs = append(snap.Songs, RecentSong{Track: tr, PlayedAt: time.Unix(item.LastTime, 0)})
	}
	if len(resp.Data.Songs) > 0 && len(snap.Songs) == 0 {
		return nil, errors.New("qqmusic: invalid recent tracks")
	}
	return snap, sameSession(s)
}

// DeleteRecentSongsContext clears only song history. The count map lists
// every song ID, including entries outside the bounded UI snapshot.
func DeleteRecentSongsContext(ctx context.Context, uid int64, ids []int64, all bool) error {
	s, err := recentSession(ctx, uid)
	if err != nil {
		return err
	}
	if all {
		var resp struct {
			Code   *int                       `json:"code"`
			Counts map[string]json.RawMessage `json:"counts"`
		}
		if err := rpcWithSession(ctx, s, "music.musicasset.PlayRecentlyRead", "GetPlayRecentlyCount", map[string]int{"updateTime": 0}, &resp, playHistoryComm(s), playHistoryHeaders(s)); err != nil {
			return err
		}
		if resp.Code == nil || *resp.Code != 0 || resp.Counts == nil {
			return errors.New("qqmusic: invalid recent song counts")
		}
		ids = make([]int64, 0, len(resp.Counts))
		for key := range resp.Counts {
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil || id <= 0 {
				return errors.New("qqmusic: invalid recent song ID")
			}
			ids = append(ids, id)
		}
	}
	for len(ids) > 0 {
		if err := sameSession(s); err != nil {
			return err
		}
		n := min(100, len(ids))
		rows := make([]map[string]any, 0, n)
		for _, id := range ids[:n] {
			if id <= 0 {
				return errors.New("qqmusic: invalid song ID")
			}
			rows = append(rows, map[string]any{"type": PlayHistoryTypeSong, "id": strconv.FormatInt(id, 10)})
		}
		if err := writeRecent(ctx, s, "DeletePlayRecentlyInfo", map[string]any{"data": rows}); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}
