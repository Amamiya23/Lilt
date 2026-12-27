package qqmusic

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedPlayHistoryRPC struct {
	Comm   map[string]any
	Cookie string
	Module string
	Method string
	Param  map[string]json.RawMessage
}

func fakePlayHistoryRPC(t *testing.T, fn func(capturedPlayHistoryRPC) any) {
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
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		data := fn(capturedPlayHistoryRPC{
			Comm:   body.Comm,
			Cookie: r.Header.Get("Cookie"),
			Module: body.Req.Module,
			Method: body.Req.Method,
			Param:  body.Req.Param,
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":  0,
			"req_0": map[string]any{"code": 0, "data": data},
		})
	})
	old := httpClient
	httpClient = authHTTP
	t.Cleanup(func() { httpClient = old })
	setSession(Session{MusicID: "10001", MusicKey: "fake-key", LoginType: 2})
	t.Cleanup(func() { setSession(Session{}) })
}

// ReportPlayRecentlyContext sends the exact wk_v17 comm, o-prefixed cookie, string song ID,
// and type=2 payload, and rejects silent-success responses with empty or failing timeList.
func TestReportPlayRecentlyInfo(t *testing.T) {
	playedAt := time.Unix(1798352301, 0)
	for _, tc := range []struct {
		name string
		data any
		ok   bool
	}{
		{
			name: "success",
			data: map[string]any{
				"ret": 0,
				"timeList": []map[string]any{
					{"type": 2, "updateTime": 1798352330, "lastUpdateTime": 1798352275, "code": 0},
				},
			},
			ok: true,
		},
		{
			name: "silent empty timeList rejected",
			data: map[string]any{"ret": 0, "timeList": []map[string]any{}},
			ok:   false,
		},
		{
			name: "missing ret rejected",
			data: map[string]any{
				"timeList": []map[string]any{{"type": 2, "code": 0}},
			},
			ok: false,
		},
		{
			name: "nonzero ret rejected",
			data: map[string]any{
				"ret":      -1,
				"timeList": []map[string]any{{"type": 2, "code": 0}},
			},
			ok: false,
		},
		{
			name: "nonzero timeList code rejected",
			data: map[string]any{
				"ret":      0,
				"timeList": []map[string]any{{"type": 2, "code": -300}},
			},
			ok: false,
		},
		{
			name: "wrong type in timeList rejected",
			data: map[string]any{
				"ret":      0,
				"timeList": []map[string]any{{"type": 3, "code": 0}},
			},
			ok: false,
		},
		{
			name: "missing timeList item code rejected",
			data: map[string]any{
				"ret":      0,
				"timeList": []map[string]any{{"type": 2}},
			},
			ok: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
				calls++
				if req.Module != "music.musicasset.PlayRecentlyWrite" || req.Method != "ReportPlayRecentlyInfo" {
					t.Errorf("endpoint = %s/%s", req.Module, req.Method)
				}
				if req.Comm["ct"] != float64(20) || req.Comm["cv"] != float64(2276) || req.Comm["platform"] != "wk_v17" ||
					req.Comm["format"] != "json" || req.Comm["uin"] != "10001" {
					t.Errorf("comm = %#v", req.Comm)
				}
				if guid, _ := req.Comm["guid"].(string); guid == "" {
					t.Errorf("missing comm.guid: %#v", req.Comm)
				}
				if req.Cookie != "uin=o10001; qm_keyst=fake-key; qqmusic_key=fake-key" {
					t.Errorf("cookie = %q", req.Cookie)
				}
				var entries []struct {
					ID        json.RawMessage `json:"id"`
					LastTime  int64           `json:"lastTime"`
					ListenCnt int             `json:"listenCnt"`
					Type      int             `json:"type"`
				}
				if err := json.Unmarshal(req.Param["data"], &entries); err != nil {
					t.Errorf("unmarshal param.data: %v", err)
					return tc.data
				}
				if len(entries) != 1 || string(entries[0].ID) != `"759471669"` ||
					entries[0].LastTime != 1798352301 || entries[0].ListenCnt != 1 || entries[0].Type != 2 {
					t.Errorf("entries = %+v", entries)
				}
				return tc.data
			})
			err := ReportPlayRecentlyContext(context.Background(), 759471669, playedAt, 1)
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok=%v", err, tc.ok)
			}
			if calls != 1 {
				t.Fatalf("calls = %d, want 1", calls)
			}
		})
	}
}

// ReportListeningContext sends integer songId and songType and validates inner data.code.
func TestReportListeningMusic(t *testing.T) {
	for _, tc := range []struct {
		name string
		data any
		ok   bool
	}{
		{"success", map[string]any{"code": 0, "errmsg": "ok:1.2.3.4", "needPlayList": 1}, true},
		{"param error 404", map[string]any{"code": 404, "errmsg": "param error", "needPlayList": 0}, false},
		{"missing code", map[string]any{"errmsg": "ok"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
				if req.Module != "music.richFlag.listening" || req.Method != "ListeningMusicReport" {
					t.Errorf("endpoint = %s/%s", req.Module, req.Method)
				}
				if string(req.Param["songId"]) != "97773" || string(req.Param["songType"]) != "0" {
					t.Errorf("param = %v", req.Param)
				}
				if req.Cookie != "uin=o10001; qm_keyst=fake-key; qqmusic_key=fake-key" {
					t.Errorf("cookie = %q", req.Cookie)
				}
				return tc.data
			})
			err := ReportListeningContext(context.Background(), 97773, 0)
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

// ReportPlayHistoryContext dispatches both channels and lets one channel finish even when the other fails.
func TestReportPlayHistoryDualChannel(t *testing.T) {
	t.Run("both succeed", func(t *testing.T) {
		var (
			mu      sync.Mutex
			methods = map[string]int{}
			guids   = map[string]bool{}
		)
		fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
			mu.Lock()
			methods[req.Module+"."+req.Method]++
			if g, ok := req.Comm["guid"].(string); ok {
				guids[g] = true
			}
			mu.Unlock()
			switch req.Method {
			case "ReportPlayRecentlyInfo":
				return map[string]any{"ret": 0, "timeList": []map[string]any{{"type": 2, "code": 0}}}
			case "ListeningMusicReport":
				return map[string]any{"code": 0, "errmsg": "ok:127.0.0.1", "needPlayList": 1}
			default:
				t.Errorf("unexpected method %s", req.Method)
				return nil
			}
		})
		if err := ReportPlayHistoryContext(context.Background(), 97773, time.Unix(1798352301, 0)); err != nil {
			t.Fatalf("ReportPlayHistoryContext failed: %v", err)
		}
		if methods["music.musicasset.PlayRecentlyWrite.ReportPlayRecentlyInfo"] != 1 ||
			methods["music.richFlag.listening.ListeningMusicReport"] != 1 {
			t.Fatalf("methods = %v", methods)
		}
		if len(guids) != 1 {
			t.Fatalf("expected stable guid across both channels, got %v", guids)
		}
	})

	t.Run("partial failure still calls both channels", func(t *testing.T) {
		var (
			mu      sync.Mutex
			methods = map[string]int{}
		)
		fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
			mu.Lock()
			methods[req.Method]++
			mu.Unlock()
			if req.Method == "ReportPlayRecentlyInfo" {
				return map[string]any{"ret": 0, "timeList": []map[string]any{}}
			}
			return map[string]any{"code": 0, "errmsg": "ok"}
		})
		err := ReportPlayHistoryContext(context.Background(), 97773, time.Unix(1798352301, 0))
		if err == nil || !strings.Contains(err.Error(), "empty timeList") {
			t.Fatalf("expected empty timeList error, got %v", err)
		}
		if methods["ReportPlayRecentlyInfo"] != 1 || methods["ListeningMusicReport"] != 1 {
			t.Fatalf("methods = %v", methods)
		}
	})
}

// Invalid song IDs, logged-out sessions, and cancelled contexts never send network requests.
func TestReportPlayHistoryGuards(t *testing.T) {
	fakePlayHistoryRPC(t, func(req capturedPlayHistoryRPC) any {
		t.Errorf("unexpected RPC %s/%s", req.Module, req.Method)
		return nil
	})
	for _, id := range []int64{0, -1, -999} {
		if err := ReportPlayRecentlyContext(context.Background(), id, time.Now(), 1); err == nil {
			t.Fatalf("ReportPlayRecentlyContext accepted id %d", id)
		}
		if err := ReportListeningContext(context.Background(), id, 0); err == nil {
			t.Fatalf("ReportListeningContext accepted id %d", id)
		}
		if err := ReportPlayHistoryContext(context.Background(), id, time.Now()); err == nil {
			t.Fatalf("ReportPlayHistoryContext accepted id %d", id)
		}
	}
	if err := ReportListeningContext(context.Background(), 97773, -1); err == nil {
		t.Fatal("ReportListeningContext accepted negative songType")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ReportPlayHistoryContext(ctx, 97773, time.Now()); err == nil {
		t.Fatal("cancelled context did not fail")
	}

	setSession(Session{})
	if err := ReportPlayHistoryContext(context.Background(), 97773, time.Now()); err == nil {
		t.Fatal("logged-out session did not fail")
	}
}
