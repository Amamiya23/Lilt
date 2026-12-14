package qqmusic

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// Playlist search sends integer search_type=3, avoids comm.ct=24, normalizes covers, and deduplicates across pages.
func TestSearchPlaylistsProtocolAndPaging(t *testing.T) {
	var seenCT []float64
	var seenType []float64
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Comm map[string]any `json:"comm"`
			Req0 struct {
				Method string         `json:"method"`
				Param  map[string]any `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Req0.Method != "DoSearchForQQMusicDesktop" {
			t.Fatalf("method = %q, want DoSearchForQQMusicDesktop", body.Req0.Method)
		}
		if ct, ok := body.Comm["ct"].(float64); ok {
			seenCT = append(seenCT, ct)
		}
		if st, ok := body.Req0.Param["search_type"].(float64); ok {
			seenType = append(seenType, st)
		}
		page, _ := body.Req0.Param["page_num"].(float64)
		if page == 1 {
			rpcReply(w, map[string]any{
				"meta": map[string]any{"sum": 300, "nextpage": 2},
				"body": map[string]any{
					"songlist": map[string]any{
						"list": []map[string]any{
							{
								"dissid":       "7039749142",
								"dissname":     "百听不厌的周杰伦",
								"song_count":   99,
								"listennum":    421930811,
								"imgurl":       "http://qpic.y.qq.com/music_cover/abc/300?n=1",
								"introduction": "精选歌单",
								"creator":      map[string]any{"name": "今晚月色很美"},
							},
							{
								"dissid":     "8523075134",
								"dissname":   "深夜纯音乐",
								"song_count": 42,
								"listennum":  120000,
								"imgurl":     "http://qpic.y.qq.com/music_cover/def/300",
								"creator":    map[string]any{"name": "夜听"},
							},
						},
					},
				},
			})
			return
		}
		rpcReply(w, map[string]any{
			"meta": map[string]any{"sum": 300, "nextpage": -1},
			"body": map[string]any{
				"songlist": map[string]any{
					"list": []map[string]any{
						{
							"dissid":     "8523075134",
							"dissname":   "深夜纯音乐（重复漂移）",
							"song_count": 42,
						},
						{
							"dissid":     "9692387749",
							"dissname":   "演唱会歌单",
							"song_count": 53,
						},
					},
				},
			},
		})
	})

	// Signed-in desktop playlist search must still override comm.ct away from 24.
	setSession(Session{MusicID: "12345", MusicKey: "secret", LoginType: 2})
	first, err := SearchPage("周杰伦", SearchPlaylists, 20, 0)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if len(first.Playlists) != 2 || first.NextPage != 2 {
		t.Fatalf("first page = %+v", first)
	}
	if first.Playlists[0].ID != 7039749142 || first.Playlists[0].Creator.Nickname != "今晚月色很美" || first.Playlists[0].TrackCount != 99 {
		t.Fatalf("first playlist = %+v", first.Playlists[0])
	}
	if first.Playlists[0].Cover() != "https://qpic.y.qq.com/music_cover/abc/600?n=1" {
		t.Fatalf("cover = %q", first.Playlists[0].Cover())
	}
	if first.Playlists[1].Cover() != "https://qpic.y.qq.com/music_cover/def/600" {
		t.Fatalf("second cover = %q", first.Playlists[1].Cover())
	}

	second, err := SearchPageSource("周杰伦", SearchPlaylists, 20, first.NextOffset, first.Source)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if second.NextPage != -1 {
		t.Fatalf("second NextPage = %d, want -1", second.NextPage)
	}
	first.Append(second)
	if len(first.Playlists) != 3 || first.Playlists[2].ID != 9692387749 {
		t.Fatalf("deduplicated playlists = %+v", first.Playlists)
	}
	for i, ct := range seenCT {
		if ct == 24 {
			t.Fatalf("request %d sent comm.ct=24", i)
		}
	}
	for i, st := range seenType {
		if st != 3 {
			t.Fatalf("request %d sent search_type=%v, want 3", i, st)
		}
	}
	if _, err := SearchPageSource("周杰伦", SearchPlaylists, 20, 0, SearchLegacy); err != ErrUnsupported {
		t.Fatalf("legacy playlist search err = %v, want ErrUnsupported", err)
	}
}

// HotSearchesContext fetches GetHotkeyForQQMusicPC without login, deduplicates queries, and caches results.
func TestHotSearchesDecodeAndCache(t *testing.T) {
	oldHot := hotSearches
	hotSearches = &hotSearchService{}
	t.Cleanup(func() { hotSearches = oldHot })

	calls := 0
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Cookie") != "" {
			t.Error("hot search inherited the account cookie")
		}
		var body struct {
			Req0 struct {
				Module string `json:"module"`
				Method string `json:"method"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Req0.Module != hotSearchModule || body.Req0.Method != hotSearchMethod {
			t.Fatalf("unexpected rpc %+v", body.Req0)
		}
		rpcReply(w, map[string]any{
			"ret_code": 0,
			"vec_hotkey": []map[string]any{
				{"query": "发如雪", "title": "发如雪", "score": "1503832", "direct_id": 718475, "description": "正在热搜", "kind": 2, "cover_pic_url": "http://y.gtimg.cn/a.jpg"},
				{"query": "燃 容祖儿", "title": "燃 容祖儿", "score": "545733", "direct_id": 740302469, "description": "新歌", "kind": 1},
				{"query": "发如雪", "title": "发如雪", "score": "100"},
			},
		})
	})

	setSession(Session{MusicID: "12345", MusicKey: "fixture-key", LoginType: 2})
	items, err := HotSearchesContext(context.Background())
	if err != nil {
		t.Fatalf("HotSearchesContext: %v", err)
	}
	if len(items) != 2 || items[0].Query != "发如雪" || items[0].DirectID != 718475 || items[0].Score != 1503832 || items[0].CoverURL != "https://y.gtimg.cn/a.jpg" {
		t.Fatalf("items = %+v", items)
	}
	if items[1].Query != "燃 容祖儿" || items[1].Description != "新歌" {
		t.Fatalf("second item = %+v", items[1])
	}
	cached, err := HotSearchesContext(context.Background())
	if err != nil || len(cached) != 2 || calls != 1 {
		t.Fatalf("cache miss: len=%d calls=%d err=%v", len(cached), calls, err)
	}
}
