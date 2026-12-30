package qqmusic

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
)

// A version hit echoes the requested timestamp and must not clear the cached snapshot.
func TestRecentSongsSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, data      string
		unchanged, fail bool
	}{
		{"full", `{"code":0,"type":2,"updateTime":102,"data":{"songList":[{"lastTime":98,"track":{"id":33,"mid":"song","title":"曲目","interval":21,"singer":[{"name":"歌手"}]}}]}}`, false, false},
		{"unchanged", `{"code":-300,"type":2,"updateTime":999,"data":{"songList":[]}}`, true, false},
		{"malformed", `{"code":0,"type":2,"updateTime":102,"data":{}}`, false, true},
		{"rejected", `{"code":-1,"type":2}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
				if req.Module != "music.musicasset.PlayRecentlyRead" || req.Method != "GetPlayRecentlyInfo" || string(req.Param["type"]) != "2" || string(req.Param["updateTime"]) != "101" || string(req.Param["requestCnt"]) != "200" {
					t.Errorf("wrong request: %+v", req)
				}
				return json.RawMessage(tc.data)
			})
			got, err := RecentSongsContext(context.Background(), 10001, 101, 200)
			if (err != nil) != tc.fail || (got == nil) != (tc.fail || tc.unchanged) {
				t.Fatalf("snapshot=%+v err=%v", got, err)
			}
			if got != nil && (got.Version != 102 || len(got.Songs) != 1 || got.Songs[0].PlayedAt.Unix() != 98 || got.Songs[0].Track.ID != 33 || got.Songs[0].Track.Duration != 21000 || len(got.Songs[0].Track.Artists) != 1) {
				t.Fatalf("bad song: %+v", got)
			}
		})
	}
}

// Clearing uses the entire song count map, not just the 200 visible entries.
func TestDeleteRecentSongsAll(t *testing.T) {
	seen := map[string]bool{}
	fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
		if req.Method == "GetPlayRecentlyCount" {
			counts := map[string]any{}
			for i := 1; i <= 213; i++ {
				counts[strconv.Itoa(i)] = map[string]int{"count": 1}
			}
			return map[string]any{"code": 0, "counts": counts}
		}
		var rows []struct {
			ID   string
			Type int
		}
		if req.Module != "music.musicasset.PlayRecentlyWrite" || req.Method != "DeletePlayRecentlyInfo" || json.Unmarshal(req.Param["data"], &rows) != nil || len(rows) == 0 || len(rows) > 100 {
			t.Errorf("bad deletion: %+v", req)
		}
		for _, row := range rows {
			if row.Type != 2 || seen[row.ID] {
				t.Errorf("invalid or duplicate row: %+v", row)
			}
			seen[row.ID] = true
		}
		return json.RawMessage(`{"ret":0,"timeList":[{"type":2,"code":0}]}`)
	})
	if err := DeleteRecentSongsContext(context.Background(), 10001, nil, true); err != nil || len(seen) != 213 {
		t.Fatalf("deleted %d: %v", len(seen), err)
	}
}

// A changed session and an empty acknowledgement must not count as successful deletions.
func TestDeleteRecentSongsRejectsWrongAccountAndSilentFailure(t *testing.T) {
	fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any { return json.RawMessage(`{"ret":0,"timeList":[]}`) })
	if err := DeleteRecentSongsContext(context.Background(), 42, []int64{3}, false); !errors.Is(err, ErrSessionChanged) {
		t.Fatalf("account mismatch: %v", err)
	}
	if err := DeleteRecentSongsContext(context.Background(), 10001, []int64{3}, false); err == nil {
		t.Fatal("missing acknowledgement")
	}
}
