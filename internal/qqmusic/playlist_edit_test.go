package qqmusic

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

type capturedWK17Request struct {
	Comm   map[string]any             `json:"comm"`
	Module string                     `json:"-"`
	Method string                     `json:"-"`
	Param  map[string]json.RawMessage `json:"-"`
	Cookie string                     `json:"-"`
}

func fakePlaylistEditServer(t *testing.T, handler func(req capturedWK17Request) (reqCode int, data any)) {
	t.Helper()
	fakeAuthServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Comm map[string]any `json:"comm"`
			Req  struct {
				Module string                     `json:"module"`
				Method string                     `json:"method"`
				Param  map[string]json.RawMessage `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		code, data := handler(capturedWK17Request{
			Comm:   body.Comm,
			Module: body.Req.Module,
			Method: body.Req.Method,
			Param:  body.Req.Param,
			Cookie: r.Header.Get("Cookie"),
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"req_0": map[string]any{
				"code": code,
				"data": data,
			},
		})
	})
	old := httpClient
	httpClient = authHTTP
	t.Cleanup(func() {
		httpClient = old
		resetPlaylistTagsCache()
	})
	resetPlaylistTagsCache()
	setSession(Session{MusicID: "2592993327", MusicKey: "fake-key", LoginType: 2, EncryptUin: "enc-uin"})
}

func assertWK17Auth(t *testing.T, req capturedWK17Request) {
	t.Helper()
	if req.Comm["ct"] != float64(20) || req.Comm["cv"] != float64(2276) || req.Comm["platform"] != "wk_v17" || req.Comm["uin"] != "2592993327" {
		t.Errorf("wrong wk_v17 comm: %+v", req.Comm)
	}
	if guid, _ := req.Comm["guid"].(string); guid == "" {
		t.Errorf("missing guid in wk_v17 comm: %+v", req.Comm)
	}
	wantCookie := "uin=o2592993327; qm_keyst=fake-key; qqmusic_key=fake-key"
	if req.Cookie != wantCookie {
		t.Errorf("cookie = %q, want %q", req.Cookie, wantCookie)
	}
}

// PlaylistTags filters to usable==1 items, drops empty groups, and caches the result.
func TestPlaylistTagsFiltersUsableAndCaches(t *testing.T) {
	calls := 0
	fakePlaylistEditServer(t, func(req capturedWK17Request) (int, any) {
		calls++
		assertWK17Auth(t, req)
		if req.Module != "music.musicasset.PlaylistTag" || req.Method != "getPlaylistTag" {
			t.Errorf("unexpected endpoint %s/%s", req.Module, req.Method)
		}
		return 0, map[string]any{
			"categories": []any{
				map[string]any{
					"categoryGroupName": "热门",
					"items": []any{
						map[string]any{"categoryId": 10000000, "categoryName": "全部", "usable": 0},
					},
				},
				map[string]any{
					"categoryGroupName": "语种",
					"items": []any{
						map[string]any{"categoryId": 165, "categoryName": "国语", "usable": 1},
						map[string]any{"categoryId": 165, "categoryName": "国语重复", "usable": 1},
						map[string]any{"categoryId": 167, "categoryName": "英语", "usable": 1},
						map[string]any{"categoryId": 999, "categoryName": "不可用", "usable": 0},
					},
				},
				map[string]any{
					"categoryGroupName": "流派",
					"items": []any{
						map[string]any{"categoryId": 6, "categoryName": "流行", "usable": 1},
					},
				},
			},
		}
	})

	groups, err := PlaylistTags()
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Name != "语种" || len(groups[0].Tags) != 2 || groups[0].Tags[0].ID != 165 || groups[1].Tags[0].ID != 6 {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	// Second call hits cache without another RPC.
	groups2, err := PlaylistTags()
	if err != nil || len(groups2) != 2 || calls != 1 {
		t.Fatalf("cache miss or bad clone: calls=%d err=%v groups=%+v", calls, err, groups2)
	}
}

// PlaylistEditDetail resolves dirId from tid and reads empty or populated dirinfo via optype=3.
func TestPlaylistEditDetail(t *testing.T) {
	fakePlaylistEditServer(t, func(req capturedWK17Request) (int, any) {
		assertWK17Auth(t, req)
		switch req.Method {
		case "GetPlaylistByUin":
			return 0, map[string]any{
				"v_playlist": []any{
					map[string]any{"dirId": 201, "tid": 90001, "dirName": "我喜欢", "dirType": 0, "uin": "2592993327"},
					map[string]any{"dirId": 3, "tid": 9828862698, "dirName": "夜间通勤", "dirType": 0, "uin": "2592993327", "strTagIdList": "165,6"},
					map[string]any{"dirId": 4, "tid": 9828862699, "dirName": "新建空歌单", "dirType": 0, "uin": "2592993327"},
				},
			}
		case "uniform_get_Dissinfo":
			if string(req.Param["optype"]) != "3" {
				t.Errorf("optype = %s, want 3", req.Param["optype"])
			}
			if string(req.Param["dirid"]) == "4" {
				return 0, map[string]any{
					"code":    0,
					"dirinfo": map[string]any{"dirid": 4, "title": "", "desc": "", "picurl": "", "tag": nil},
				}
			}
			return 0, map[string]any{
				"code": 0,
				"dirinfo": map[string]any{
					"dirid":  3,
					"title":  "夜间通勤",
					"desc":   "适合晚风",
					"picurl": "https://music-file.y.qq.com/songlist/user/a.jpg?imageView2/4/w/300/h/300",
					"tag": []any{
						map[string]any{"id": 165, "name": "国语"},
						map[string]any{"id": 6, "name": "流行"},
					},
				},
			}
		default:
			t.Errorf("unexpected method %s", req.Method)
			return 0, nil
		}
	})

	info, err := PlaylistEditDetail(9828862698)
	if err != nil {
		t.Fatal(err)
	}
	if info.DirID != 3 || info.Name != "夜间通勤" || info.Description != "适合晚风" || len(info.Tags) != 2 || info.Tags[0].ID != 165 || info.Tags[1].Name != "流行" {
		t.Fatalf("unexpected edit detail: %+v", info)
	}

	emptyInfo, err := PlaylistEditDetail(9828862699)
	if err != nil {
		t.Fatal(err)
	}
	if emptyInfo.DirID != 4 || emptyInfo.Name != "新建空歌单" || emptyInfo.Description != "" || len(emptyInfo.Tags) != 0 {
		t.Fatalf("unexpected empty playlist detail: %+v", emptyInfo)
	}

	// Liked songs (dirId=201) cannot be edited.
	if _, err := PlaylistEditDetail(90001); err == nil {
		t.Fatal("allowed editing liked songs playlist")
	}
}

// UploadPlaylistCover sends PutImage with ct=20, songlist BusID, data URL, and returns the raw URL.
func TestUploadPlaylistCover(t *testing.T) {
	oldNow := playlistEditNow
	playlistEditNow = func() time.Time { return time.UnixMilli(1798349415971) }
	t.Cleanup(func() { playlistEditNow = oldNow })

	const wantURL = "https://music-file.y.qq.com/songlist/user/abc/cover.jpg"
	fakePlaylistEditServer(t, func(req capturedWK17Request) (int, any) {
		assertWK17Auth(t, req)
		if req.Module != "music.filesys.FileSystem" || req.Method != "PutImage" {
			t.Errorf("unexpected endpoint %s/%s", req.Module, req.Method)
		}
		var bus, fileName, dataURL string
		_ = json.Unmarshal(req.Param["BusID"], &bus)
		_ = json.Unmarshal(req.Param["FileName"], &fileName)
		_ = json.Unmarshal(req.Param["Data"], &dataURL)
		if bus != "songlist" || fileName != "2592993327_1798349415971.jpg" || !strings.HasPrefix(dataURL, "data:image/jpeg;base64,") {
			t.Errorf("unexpected PutImage params: bus=%q file=%q data=%q", bus, fileName, dataURL)
		}
		return 0, map[string]any{"ErrCode": 0, "ErrMsg": "", "URL": wantURL}
	})

	got, err := UploadPlaylistCover("photo.jpg", "image/jpeg", []byte{0xff, 0xd8, 0xff, 0xd9})
	if err != nil || got != wantURL {
		t.Fatalf("UploadPlaylistCover = %q, %v; want %q", got, err, wantURL)
	}

	if _, err := UploadPlaylistCover("a.gif", "image/gif", []byte("GIF89a")); err == nil {
		t.Fatal("accepted unsupported image MIME")
	}
}

// EditPlaylist sends exact mask bits, rejects invalid masks/fields, verifies resultMask, and surfaces safety flags.
func TestEditPlaylistMasksAndValidation(t *testing.T) {
	var lastParam map[string]json.RawMessage
	fakePlaylistEditServer(t, func(req capturedWK17Request) (int, any) {
		assertWK17Auth(t, req)
		switch req.Method {
		case "GetPlaylistByUin":
			return 0, map[string]any{
				"v_playlist": []any{
					map[string]any{"dirId": 3, "tid": 9828862698, "dirName": "旧名称", "dirType": 0, "uin": "2592993327"},
				},
			}
		case "EditPlaylist":
			lastParam = req.Param
			var mask int
			_ = json.Unmarshal(req.Param["mask"], &mask)
			return 0, map[string]any{
				"retCode": 0,
				"result": map[string]any{
					"tid":            9828862698,
					"dirId":          3,
					"dirName":        "新标题",
					"dirDesc":        "新简介",
					"dirPicUrl":      "https://music-file.y.qq.com/songlist/user/new.jpg",
					"resultMask":     4096 | mask,
					"bSafetyHitName": false,
					"bSafetyHitDesc": true,
					"updateTime":     1798349395,
				},
			}
		default:
			t.Errorf("unexpected method %s", req.Method)
			return 0, nil
		}
	})

	res, err := EditPlaylist(9828862698, PlaylistEditRequest{
		Mask:        PlaylistEditAll,
		Name:        "新标题",
		Description: "新简介",
		CoverURL:    "https://music-file.y.qq.com/songlist/user/new.jpg",
		TagIDs:      []int64{165, 6, 165},
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(lastParam["dirId"]) != "3" || string(lastParam["mask"]) != "15" || string(lastParam["dirNewtaglist"]) != `"165,6"` {
		t.Fatalf("unexpected EditPlaylist param: %+v", lastParam)
	}
	if _, hasDirShow := lastParam["dirShow"]; hasDirShow {
		t.Fatal("EditPlaylist unexpectedly sent dirShow")
	}
	if !res.SafetyHitDesc || res.SafetyHitName || res.ResultMask != 4111 {
		t.Fatalf("unexpected edit result: %+v", res)
	}

	// RenamePlaylist uses mask=1 only and does not touch cover/tags/desc.
	if err := RenamePlaylist(9828862698, "仅改名"); err != nil {
		t.Fatal(err)
	}
	if string(lastParam["mask"]) != "1" || string(lastParam["dirNewName"]) != `"仅改名"` || string(lastParam["dirNewPicUrl"]) != `""` {
		t.Fatalf("RenamePlaylist sent wrong param: %+v", lastParam)
	}

	// Client-side validation rejects invalid masks, >20 rune names, >10000 rune desc, >3 tags, and ?imageView2 URLs.
	invalid := []PlaylistEditRequest{
		{Mask: 0},
		{Mask: PlaylistEditMask(16)},
		{Mask: PlaylistEditName, Name: "   "},
		{Mask: PlaylistEditName, Name: strings.Repeat("歌", 21)},
		{Mask: PlaylistEditDesc, Description: strings.Repeat("字", 10001)},
		{Mask: PlaylistEditTags, TagIDs: []int64{1, 2, 3, 4}},
		{Mask: PlaylistEditCover, CoverURL: "https://music-file.y.qq.com/songlist/a.jpg?imageView2/4/w/300/h/300"},
	}
	for i, tc := range invalid {
		if _, err := EditPlaylist(9828862698, tc); err == nil {
			t.Errorf("invalid case %d (%+v) unexpectedly succeeded", i, tc)
		}
	}
}

// Server error codes map to clear user-facing Chinese messages.
func TestEditPlaylistErrorMapping(t *testing.T) {
	cases := []struct {
		code int
		want string
	}{
		{80080, "上限"},
		{80081, "已存在"},
		{80082, "系统"},
		{80083, "不存在"},
		{80084, "频繁"},
		{80085, "地区"},
		{80086, "实名"},
		{1101, "参数"},
		{1000, "登录"},
	}
	for _, tc := range cases {
		fakePlaylistEditServer(t, func(req capturedWK17Request) (int, any) {
			if req.Method == "GetPlaylistByUin" {
				return 0, map[string]any{
					"v_playlist": []any{map[string]any{"dirId": 3, "tid": 9828862698, "dirName": "旧名称", "dirType": 0, "uin": "2592993327"}},
				}
			}
			return tc.code, map[string]any{"msg": "server raw"}
		})
		_, err := EditPlaylist(9828862698, PlaylistEditRequest{Mask: PlaylistEditName, Name: "测试"})
		var editErr *PlaylistEditError
		if !errors.As(err, &editErr) || editErr.Code != tc.code || !strings.Contains(editErr.Error(), tc.want) {
			t.Fatalf("code %d -> err=%v, want substring %q", tc.code, err, tc.want)
		}
	}
}

// Account switch between GetPlaylistByUin and EditPlaylist aborts the write via sameSession.
func TestEditPlaylistAbortsOnSessionSwitch(t *testing.T) {
	writes := 0
	fakePlaylistEditServer(t, func(req capturedWK17Request) (int, any) {
		if req.Method == "GetPlaylistByUin" {
			setSession(Session{MusicID: "999999", MusicKey: "other-key", LoginType: 2})
			return 0, map[string]any{
				"v_playlist": []any{map[string]any{"dirId": 3, "tid": 9828862698, "dirName": "旧名称", "dirType": 0, "uin": "2592993327"}},
			}
		}
		writes++
		return 0, map[string]any{"retCode": 0}
	})
	_, err := EditPlaylist(9828862698, PlaylistEditRequest{Mask: PlaylistEditName, Name: "新名"})
	if !errors.Is(err, ErrSessionChanged) || writes != 0 {
		t.Fatalf("err=%v writes=%d; want ErrSessionChanged with 0 writes", err, writes)
	}
}
