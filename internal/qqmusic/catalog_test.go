package qqmusic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

type redirectTransport struct {
	target string
	base   http.RoundTripper
}

func (r redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	destination := *req.URL
	target, _ := http.NewRequest(http.MethodGet, r.target, nil)
	destination.Scheme = target.URL.Scheme
	destination.Host = target.URL.Host
	cloned.URL = &destination
	return r.base.RoundTrip(cloned)
}
func withQQServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	old := httpClient
	oldSession := sessionSnapshot()
	oldSearches := searches
	searches = newSearchEngine()
	searches.interval = 0
	setSession(Session{})
	httpClient = &http.Client{Transport: redirectTransport{server.URL, http.DefaultTransport}}
	t.Cleanup(func() { httpClient = old; searches = oldSearches; setSession(oldSession); server.Close() })
}
func rpcReply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "req_0": map[string]any{"code": 0, "data": data}})
}

// Playback resolution and direct detail lookups share a request only when they use the same account.
func TestSongDetailsCoalesceByAccount(t *testing.T) {
	previous, session := httpClient, sessionSnapshot()
	t.Cleanup(func() { httpClient = previous; setSession(session) })
	const id = 935712
	mediaRegistry.Lock()
	forgetTestTrack(id)
	mediaRegistry.Unlock()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan string, 4)
		release := make(chan struct{})
		releaseRequests := sync.OnceFunc(func() { close(release) })
		defer releaseRequests()
		httpClient = &http.Client{Transport: authRoundTripper(func(r *http.Request) (*http.Response, error) {
			cookie, err := r.Cookie("uin")
			if err != nil {
				return nil, err
			}
			calls <- cookie.Value
			<-release
			body := fmt.Sprintf(`{"code":0,"req_0":{"code":0,"data":{"track_info":{"id":%d,"mid":"song-%s"}}}}`, id, cookie.Value)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		setSession(Session{MusicID: "10001", MusicKey: "first", LoginType: 2})
		first, cancelFirst := context.WithCancel(t.Context())
		defer cancelFirst()
		canceled := make(chan error, 1)
		go func() {
			_, err := trackForPlayback(first, id)
			canceled <- err
		}()
		synctest.Wait()
		if len(calls) != 1 || <-calls != "10001" {
			t.Fatal("playback did not start the first account's detail request")
		}
		got := make(chan string, 2)
		lookup := func() {
			tracks, err := SongDetails([]int64{id})
			if err != nil || len(tracks) != 1 {
				t.Errorf("SongDetails() = %v, %v", tracks, err)
				got <- ""
				return
			}
			got <- tracks[0].MID
		}
		go lookup()
		synctest.Wait()
		if len(calls) != 0 {
			t.Fatal("same account and song started a duplicate request")
		}
		setSession(Session{MusicID: "10002", MusicKey: "second", LoginType: 2})
		go lookup()
		synctest.Wait()
		if len(calls) != 1 || <-calls != "10002" {
			t.Fatal("another account did not start its own detail request")
		}
		cancelFirst()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled playback returned %v", err)
		}
		releaseRequests()
		mids := map[string]bool{<-got: true, <-got: true}
		if !mids["song-10001"] || !mids["song-10002"] {
			t.Fatalf("details crossed accounts: %v", mids)
		}
	})
}

// A sparse track with no remembered MID must still resolve: QQ rejects a
// string song_id with 404 when song_mid is empty, while a numeric one works.
func TestSongDetailWithoutMIDUsesNumericID(t *testing.T) {
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Req struct {
				Method string                     `json:"method"`
				Param  map[string]json.RawMessage `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if request.Req.Method != "get_song_detail_yqq" {
			t.Errorf("unexpected method %q", request.Req.Method)
			return
		}
		if got := string(request.Req.Param["song_id"]); got != "991243" {
			t.Errorf("song_id = %s, want numeric 991243", got)
		}
		rpcReply(w, map[string]any{"track_info": map[string]any{"id": 991243, "mid": "sparse-mid", "title": "Song", "interval": 200, "file": map[string]any{"media_mid": "sparse-media", "size_128mp3": 1234}}})
	})
	const id = int64(991243)
	mediaRegistry.Lock()
	forgetTestTrack(id)
	mediaRegistry.Unlock()
	tracks, err := SongDetails([]int64{id})
	if err != nil || len(tracks) != 1 || tracks[0].MID != "sparse-mid" || tracks[0].MediaMID != "sparse-media" {
		t.Fatalf("SongDetails(%d) = %+v, %v", id, tracks, err)
	}
}

// Anonymous Lite search retains the IDs needed by later playback.
func TestAnonymousSearchKeepsMID(t *testing.T) {
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Comm map[string]any `json:"comm"`
			Req  struct {
				Module, Method string
				Param          map[string]any
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if request.Req.Method != "DoSearchForQQMusicLite" || request.Req.Param["search_type"] != float64(7) {
			t.Errorf("wrong search: %+v", request)
		}
		if request.Comm["tmeAppID"] != "qqmusiclight" || r.Header.Get("Cookie") != "tmeLoginType=-1" {
			t.Errorf("wrong anonymous identity")
		}
		id, _ := request.Req.Param["search_id"].(string)
		if len(id) != 18 || strings.ContainsAny(id, "abcdef") {
			t.Errorf("invalid search id %q", id)
		}
		rpcReply(w, map[string]any{"body": map[string]any{"item_song": []any{map[string]any{"id": 101, "mid": "songMid", "title": "Song", "interval": 180, "singer": []any{map[string]any{"id": 201, "mid": "artistMid", "name": "Artist"}}, "album": map[string]any{"id": 301, "mid": "albumMid", "name": "Album"}, "file": map[string]any{"media_mid": "mediaMid"}}}}, "meta": map[string]any{"sum": 23}})
	})
	result, err := SearchPageSource("Song", SearchSongs, 20, 0, SearchLite)
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 23 || len(result.Songs) != 1 {
		t.Fatalf("unexpected result %+v", result)
	}
	song := result.Songs[0]
	if song.MID != "songMid" || song.MediaMID != "mediaMid" || song.Duration != 180000 || song.Artists[0].MID != "artistMid" || song.Album.MID != "albumMid" {
		t.Fatalf("lost song fields: %+v", song)
	}
}

// Logged-in search needs the PC identity; Android comm returned filtered empty results and forced anonymity was rejected.
func TestSearchUsesPCIdentityWithSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind SearchType
		code int
		key  string
		item string
	}{
		{"songs", SearchSongs, 0, "item_song", `{"id":101,"mid":"songMid","title":"Song","albummid":"fixtureAlbum"}`},
		{"artists", SearchArtists, 1, "singer", `{"id":201,"mid":"artistMid","name":"Artist"}`},
		{"albums", SearchAlbums, 2, "item_album", `{"id":301,"mid":"albumMid","name":"Album"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Comm map[string]any
					Req  struct {
						Method string
						Param  map[string]any
					} `json:"req_0"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Comm["ct"] != float64(24) || request.Comm["cv"] != float64(0) || request.Comm["uin"] != "123" || request.Comm["qq"] != "123" || request.Comm["authst"] != "fixture-credential" || request.Comm["tmeLoginType"] != float64(2) || request.Comm["format"] != "json" || request.Comm["tmeAppID"] != nil || r.UserAgent() != UserAgent || !strings.Contains(r.Header.Get("Cookie"), "qm_keyst=fixture-credential") {
					t.Error("logged-in search did not use the verified PC identity")
					// The old Android identity returned success with this filtered empty body.
					rpcReply(w, map[string]any{"code": 0, "body": map[string]any{tc.key: []any{}}, "meta": map[string]any{"sum": 0, "is_filter": -9}})
					return
				}
				if request.Req.Method != "DoSearchForQQMusicLite" || request.Req.Param["search_type"] != float64(tc.code) || request.Req.Param["page_num"] != float64(2) || request.Req.Param["num_per_page"] != float64(20) || request.Req.Param["query"] != "周杰伦" {
					t.Error("wrong search kind, query or pagination")
				}
				rpcReply(w, map[string]any{"code": 0, "body": map[string]any{tc.key: []json.RawMessage{json.RawMessage(tc.item)}}, "meta": map[string]any{"sum": 45}})
			})
			setSession(Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 2})
			result, err := SearchPageSource(" 周杰伦 ", tc.kind, 20, 20, SearchLite)
			if err != nil || result.Len() != 1 || result.Total != 45 {
				t.Fatalf("search became empty: length=%d total=%d error=%v", result.Len(), result.Total, err)
			}
			if sessionSnapshot().MusicKey != "fixture-credential" {
				t.Fatal("search changed the account session")
			}
		})
	}
}

// Inner search rejections and malformed lists used to appear as successful empty searches.
func TestSearchResponseValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		ok   bool
	}{
		{"rejected", `{"code":2001,"body":{"singer":[]},"meta":{"sum":0}}`, false},
		{"invalid status", `{"code":"invalid","body":{"singer":[]},"meta":{"sum":0}}`, false},
		{"object list", `{"code":0,"body":{"singer":{}},"meta":{"sum":0}}`, false},
		{"null list", `{"code":0,"body":{"singer":null},"meta":{"sum":0}}`, false},
		{"null entry", `{"code":0,"body":{"singer":[null]},"meta":{"sum":1}}`, false},
		{"missing list", `{"code":0,"body":{},"meta":{"sum":0}}`, false},
		{"invalid meta", `{"code":0,"body":{"singer":[]},"meta":[]}`, false},
		{"filtered empty", `{"code":0,"body":{"singer":[]},"meta":{"sum":0,"is_filter":-9}}`, false},
		{"anonymous filtered empty", `{"code":0,"body":{"singer":[]},"meta":{"sum":0,"is_filter":-12}}`, false},
		{"empty search", `{"code":0,"body":{"singer":[]},"meta":{"sum":0}}`, true},
		{"unfiltered empty search", `{"code":0,"body":{"singer":[]},"meta":{"sum":0,"is_filter":0}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				rpcReply(w, json.RawMessage(tc.data))
			})
			result, err := SearchPageSource("周杰伦", SearchArtists, 20, 0, SearchLite)
			if (err == nil) != tc.ok {
				t.Fatalf("error=%v, want success=%v", err, tc.ok)
			}
			if tc.name == "rejected" {
				var protocol *ProtocolError
				if !errors.As(err, &protocol) || protocol.Code != 2001 {
					t.Fatalf("lost search rejection: %v", err)
				}
			}
			if tc.name == "filtered empty" || tc.name == "anonymous filtered empty" {
				var filtered *SearchFilterError
				if !errors.As(err, &filtered) || filtered.Filter >= 0 {
					t.Fatalf("lost server filtering: %v", err)
				}
			}
			if tc.ok && (result.Len() != 0 || result.Total != 0) {
				t.Fatalf("not an empty search: %+v", result)
			}
		})
	}
}

// A rejected RPC must be surfaced instead of turning into an empty successful search.
func TestRPCRejectsBusinessAndGatewayCodes(t *testing.T) {
	for _, body := range []string{`{"code":0,"req_0":{"code":2001,"data":{}}}`, `{"code":1000,"req_0":{"code":0,"data":{}}}`, `{"code":0,"req_0":{"code":0,"subcode":12,"data":{}}}`} {
		t.Run(body, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) })
			var out object
			err := rpc("test", "read", map[string]any{}, &out)
			var protocol *ProtocolError
			if !errors.As(err, &protocol) {
				t.Fatalf("got %v, want protocol error", err)
			}
		})
	}
}

// Legacy song album IDs must not accidentally become the song's own ID.
func TestLegacyTrackAlbum(t *testing.T) {
	track := convertTrack(obj(json.RawMessage(`{"songid":777,"songmid":"legacySong","songname":"Song","albumid":888,"albummid":"legacyAlbum","albumname":"Album","interval":1}`)))
	if track.Album.ID != 888 || track.Album.Name != "Album" || track.Album.MID != "legacyAlbum" {
		t.Fatalf("wrong legacy album: %+v", track.Album)
	}
}

// Search omitted the recording picture MID for albumless songs such as 梨花又开放.
func TestSearchRecordingCovers(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("failure=%t", fail), func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Call struct {
						Method string
						Param  struct{ IDs []int64 }
					} `json:"req_0"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				switch req.Call.Method {
				case "DoSearchForQQMusicDesktop":
					rpcReply(w, json.RawMessage(`{"body":{"song":{"list":[
						{"id":126990906,"mid":"004AbYAt4KT4Bh","album":{"id":0,"mid":""},"file":{"media_mid":"original"}},
						{"id":104364064,"mid":"live","album":{"id":1,"mid":"album"}},
						{"id":323900921,"mid":"clip"}
					]}},"meta":{"sum":3}}`))
				case "CgiGetTrackInfo":
					if ids := req.Call.Param.IDs; len(ids) != 2 || ids[0] != 126990906 || ids[1] != 323900921 {
						t.Errorf("unexpected cover batch %v", ids)
					}
					if fail {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
					rpcReply(w, json.RawMessage(`{"tracks":[{"id":323900921,"vs":["","clipPicture"]},{"id":126990906,"vs":["","002XNZrK0xHLfV","other"]}]}`))
				default:
					t.Errorf("unexpected method %s", req.Call.Method)
				}
			})
			tracks, err := Search("梨花又开放", 3)
			if err != nil || len(tracks) != 3 || tracks[0].MediaMID != "original" || tracks[1].Album.PicURL != albumCover("album") {
				t.Fatalf("search results changed: %+v %v", tracks, err)
			}
			if !fail && (tracks[0].Album.PicURL != "https://y.gtimg.cn/music/photo_new/T062R500x500M000002XNZrK0xHLfV.jpg?max_age=2592000" || !strings.Contains(tracks[2].Album.PicURL, "clipPicture")) {
				t.Fatalf("wrong recording covers: %+v", tracks)
			}
		})
	}
}

// Singer album responses use albumMid, which must survive to artwork and album navigation.
func TestSingerAlbumMID(t *testing.T) {
	album := convertAlbum(obj(json.RawMessage(`{"albumID":87495226,"albumMid":"fixtureAlbum","albumName":"Fixture"}`)))
	if album.ID != 87495226 || album.MID != "fixtureAlbum" || album.PicURL == "" {
		t.Fatalf("lost album MID: %+v", album)
	}
}

// Login used to send the mobile client identity to the web discography RPC, which rejects it with 104403.
func TestArtistAlbumsKeepsWebIdentity(t *testing.T) {
	const artistID = 62001
	convertArtist(obj(json.RawMessage(`{"id":62001,"mid":"fixtureSinger","name":"Singer"}`)))
	for _, account := range []struct {
		name    string
		session Session
	}{
		{"anonymous", Session{}},
		{"QQ", Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 2}},
		{"WeChat", Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 1}},
	} {
		t.Run(account.name, func(t *testing.T) {
			expectedOffset := 0
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Comm map[string]any
					Req  struct {
						Module, Method string
						Param          map[string]any
					} `json:"req_0"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Comm["ct"] != float64(24) || request.Comm["cv"] != float64(0) || request.Comm["qq"] != nil || request.Comm["authst"] != nil {
					_, _ = io.WriteString(w, `{"code":0,"req_0":{"code":104403,"data":{"albumList":[],"total":0}}}`)
					return
				}
				if request.Req.Module != "music.musichallAlbum.AlbumListServer" || request.Req.Method != "GetAlbumList" || request.Req.Param["singermid"] != "fixtureSinger" || request.Req.Param["num"] != float64(30) || request.Req.Param["sort"] != float64(5) {
					t.Errorf("wrong discography request: %+v", request)
				}
				if offset := request.Req.Param["begin"]; offset != float64(expectedOffset) {
					t.Errorf("offset = %v, want %d", offset, expectedOffset)
				}
				rpcReply(w, json.RawMessage(`{"albumList":[{"albumID":62002,"albumMid":"fixtureAlbum","albumName":"Album","publishDate":"2026-10-30","totalNum":8}],"total":2}`))
			})
			setSession(account.session)
			for offset := 0; offset < 2; offset++ {
				expectedOffset = offset
				albums, more, err := ArtistAlbums(artistID, 30, offset)
				if err != nil {
					t.Fatal(err)
				}
				if len(albums) != 1 || albums[0].ID != 62002 || albums[0].MID != "fixtureAlbum" || albums[0].Name != "Album" || albums[0].PicURL == "" || albums[0].Size != 8 || albums[0].PublishTime == 0 || more != (offset == 0) {
					t.Fatalf("lost album metadata or pagination: %+v, more=%v", albums, more)
				}
			}
			if sessionSnapshot().MusicKey != account.session.MusicKey {
				t.Fatal("discography changed the account session")
			}
		})
	}
}

// A private owned playlist's empty public response must fall back to the signed owner RPC.
func TestPrivatePlaylistUsesOwnerRead(t *testing.T) {
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"code":0,"cdlist":[]}`)
			return
		}
		var request struct {
			Req struct {
				Module, Method string
				Param          map[string]any
			} `json:"req_0"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Req.Method == "uniform_get_Dissinfo" {
			rpcReply(w, map[string]any{"subcode": 80120, "songlist": []any{}})
			return
		}
		if request.Req.Method != "CgiGetDiss" || request.Req.Param["disstid"] != float64(123) || request.Req.Param["enc_host_uin"] != "encrypted-owner" {
			t.Errorf("wrong owner read: %+v", request)
		}
		rpcReply(w, map[string]any{"dirinfo": map[string]any{"title": "Private"}, "total_song_num": 1, "songlist": []any{map[string]any{"id": 9, "mid": "privateSong", "title": "Track"}}, "hasmore": 0})
	})
	setSession(Session{MusicID: "123", MusicKey: "credential", LoginType: 2, EncryptUin: "encrypted-owner"})
	p, err := PlaylistDetail(123)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tracks) != 1 || p.Tracks[0].MID != "privateSong" {
		t.Fatalf("private playlist lost songs: %+v", p)
	}
}

// Inner playlist rejections and malformed lists must not appear as a successfully empty playlist.
func TestSessionPlaylistRejectsInnerStatus(t *testing.T) {
	for _, kind := range []string{"owner", "algorithmic"} {
		for _, body := range []string{`{"code":1000,"songlist":[]}`, `{"subcode":80120,"songlist":[]}`, `{"code":0}`, `{"code":0,"songlist":{}}`} {
			t.Run(kind+body, func(t *testing.T) {
				withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
					var data any
					_ = json.Unmarshal([]byte(body), &data)
					rpcReply(w, data)
				})
				setSession(Session{MusicID: "123", MusicKey: "credential", LoginType: 2, EncryptUin: "owner"})
				var err error
				if kind == "owner" {
					_, err = ownedPlaylist(123)
				} else {
					_, err = dissInfoPlaylist(123)
				}
				if err == nil {
					t.Fatal("rejected/malformed playlist accepted")
				}
			})
		}
	}
}

// A known owned list goes directly to its signed API because private public shells can omit totals.
func TestOwnedPlaylistBypassesPublicShell(t *testing.T) {
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Error("owned playlist queried through public CGI")
			_, _ = io.WriteString(w, `{"code":0,"cdlist":[{"total_song_num":0,"songlist":[]}]}`)
			return
		}
		rpcReply(w, map[string]any{"dirinfo": map[string]any{"title": "Private"}, "total_song_num": 1, "songlist": []any{map[string]any{"id": 10, "mid": "ownedSong", "title": "Track"}}, "hasmore": 0})
	})
	setSession(Session{MusicID: "456", MusicKey: "credential", LoginType: 2, EncryptUin: "encrypted-owner"})
	RememberOwnedPlaylist(124)
	p, err := PlaylistDetail(124)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tracks) != 1 {
		t.Fatal("private playlist became empty")
	}
	setSession(Session{MusicID: "789", MusicKey: "other", LoginType: 2, EncryptUin: "other-owner"})
	if isOwnedPlaylist(124) {
		t.Fatal("playlist ownership leaked between accounts")
	}
}

// Arbitrary UI sizes used to produce QQ CDN 404s: 96 and 600 failed where the player's 120 worked.
func TestSizedArtwork(t *testing.T) {
	for _, kind := range []string{"T001", "T002", "T062"} {
		for _, size := range []struct{ request, want int }{
			{38, 90}, {90, 90}, {96, 120}, {120, 120}, {150, 150},
			{160, 180}, {180, 180}, {200, 300}, {240, 300}, {300, 300},
			{320, 500}, {500, 500}, {600, 800}, {800, 800}, {1600, 800},
		} {
			t.Run(fmt.Sprintf("%s/%d", kind, size.request), func(t *testing.T) {
				pic := "http://y.gtimg.cn/music/photo_new/" + kind + "R500x500M000album.jpg?max_age=2592000"
				want := fmt.Sprintf("https://y.gtimg.cn/music/photo_new/%sR%dx%dM000album.jpg?max_age=2592000", kind, size.want, size.want)
				if got := Sized(pic, size.request); got != want {
					t.Errorf("Sized(%d) = %q, want %q", size.request, got, want)
				}
			})
		}
	}
	for _, tc := range []struct {
		name string
		pic  string
		size int
		want string
	}{
		{
			name: "multiple markers with target size second",
			pic:  "https://y.gtimg.cn/music/photo_new/T001R90x90M000_mid_T002R300x300M000.jpg",
			size: 300,
			want: "https://y.gtimg.cn/music/photo_new/T001R300x300M000_mid_T002R300x300M000.jpg",
		},
		{
			name: "trailing T00 literal in mid",
			pic:  "https://y.gtimg.cn/music/photo_new/T002R90x90M000003T00abc.jpg",
			size: 300,
			want: "https://y.gtimg.cn/music/photo_new/T002R300x300M000003T00abc.jpg",
		},
		{
			name: "multiple markers both resized",
			pic:  "https://y.gtimg.cn/music/photo_new/T001R90x90M000/T002R500x500M000.jpg",
			size: 300,
			want: "https://y.gtimg.cn/music/photo_new/T001R300x300M000/T002R300x300M000.jpg",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Sized(tc.pic, tc.size); got != tc.want {
				t.Errorf("Sized(%q, %d) = %q, want %q", tc.pic, tc.size, got, tc.want)
			}
		})
	}
}

// Login used to expose album, MV and native-only charts as song playlists that opened empty.
func TestChartsKeepsOnlySongChartsWithWebIdentity(t *testing.T) {
	for _, account := range []struct {
		name    string
		session Session
	}{
		{"anonymous", Session{}},
		{"QQ", Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 2}},
		{"WeChat", Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 1}},
	} {
		t.Run(account.name, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Comm map[string]any
					Req  struct{ Module, Method string } `json:"req_0"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Comm["ct"] != float64(24) || request.Comm["cv"] != float64(0) || request.Comm["qq"] != nil || request.Comm["authst"] != nil {
					t.Error("chart catalog inherited the account's mobile identity")
				}
				if request.Req.Module != "musicToplist.ToplistInfoServer" || request.Req.Method != "GetAll" {
					t.Errorf("wrong chart request: %+v", request)
				}
				rpcReply(w, json.RawMessage(`{"group":[{"toplist":[
					{"topId":62,"recType":10005,"title":"Song chart","totalNum":100,"song":[{"title":"Song","singerName":"Artist"}]},
					{"topId":23,"recType":10010,"title":"Album chart"},
					{"topId":506,"recType":10010,"title":"Global-K Chart"},
					{"topId":201,"recType":10010,"title":"MV chart"},
					{"topId":75,"recType":10099,"title":"Audio chart"},
					{"topId":135,"recType":10005,"title":"Weekly song chart","period":""}
				]}]}`))
			})
			setSession(account.session)
			charts, err := Charts()
			if err != nil {
				t.Fatal(err)
			}
			if len(charts) != 2 || charts[0].ID != chartIDBase+62 || charts[1].ID != chartIDBase+135 {
				t.Fatalf("non-song charts entered the playlist catalog: %+v", charts)
			}
			if charts[0].TrackCount != 100 || len(charts[0].Preview) != 1 || charts[0].Preview[0].First != "Song" {
				t.Fatalf("song chart lost metadata: %+v", charts[0])
			}
		})
	}
}

// Song charts must load the latest tracks with the web identity even when an account is present.
func TestChartDetailKeepsTracksWithSession(t *testing.T) {
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Comm map[string]any
			Req  struct {
				Module, Method string
				Param          map[string]any
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if request.Comm["ct"] != float64(24) || request.Comm["cv"] != float64(0) || request.Comm["authst"] != nil {
			t.Error("chart detail inherited the account's mobile identity")
		}
		if request.Req.Module != "musicToplist.ToplistInfoServer" || request.Req.Method != "GetDetail" || request.Req.Param["topid"] != float64(62) || request.Req.Param["period"] != "" || request.Req.Param["num"] != float64(100) {
			t.Errorf("wrong chart detail request: %+v", request)
		}
		rpcReply(w, json.RawMessage(`{"data":{"topId":62,"recType":10005,"title":"Song chart","totalNum":1,"updateTime":"Weekly"},"songInfoList":[{"id":901,"mid":"chartSong","title":"Song","singer":[{"id":902,"mid":"chartArtist","name":"Artist"}],"album":{"id":903,"mid":"chartAlbum","name":"Album"}}]}`))
	})
	setSession(Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 2})
	chart, err := PlaylistDetail(chartIDBase + 62)
	if err != nil {
		t.Fatal(err)
	}
	if len(chart.Tracks) != 1 || chart.Tracks[0].ID != 901 || chart.Tracks[0].MID != "chartSong" || chart.TrackCount != 1 || chart.UpdateFreq != "Weekly" {
		t.Fatalf("lost chart contents: %+v", chart)
	}
}

// Custom chart metadata and missing song lists used to be cached as successful zero-song playlists.
func TestChartDetailRejectsEmptyShells(t *testing.T) {
	for _, data := range []string{
		`{"data":{"topId":23,"recType":10010,"totalNum":20},"songInfoList":[]}`,
		`{"data":{"topId":506,"recType":10010,"totalNum":3},"songInfoList":[]}`,
		`{"data":{"topId":62,"recType":10005,"totalNum":100},"songInfoList":[]}`,
		`{"data":{"topId":62,"recType":10005,"totalNum":100}}`,
	} {
		t.Run(data, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				rpcReply(w, json.RawMessage(data))
			})
			chart, err := PlaylistDetail(chartIDBase + 62)
			if err == nil || chart != nil {
				t.Fatalf("accepted an empty chart shell: %+v, %v", chart, err)
			}
		})
	}
}

// Comments use anonymous ct=24 when signed out and wk_v17 with o<uin> cookies when signed in so IsPraised is accurate.
func TestCommentsWebRPCAndCursor(t *testing.T) {
	for _, account := range []Session{{}, {MusicID: "123", MusicKey: "fixture-key", LoginType: 2}, {MusicID: "456", MusicKey: "fixture-key", LoginType: 1}} {
		t.Run(map[int]string{0: "anonymous", 2: "QQ", 1: "WeChat"}[account.LoginType], func(t *testing.T) {
			newCalls, hotCalls := 0, 0
			signedIn := account.valid()
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				var request struct {
					Comm map[string]any
					Req  struct {
						Module, Method string
						Param          map[string]any
					} `json:"req_0"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				p := request.Req.Param
				if request.Req.Module != "music.globalComment.CommentRead" || p["BizId"] != "42" || p["BizType"] != float64(1) || p["PageSize"] != float64(25) {
					t.Errorf("wrong comments request: %+v", request)
				}
				if !signedIn {
					if len(request.Comm) != 2 || request.Comm["ct"] != float64(24) || request.Comm["cv"] != float64(0) || r.Header.Get("Cookie") != "" {
						t.Errorf("anonymous comments inherited account identity: comm=%+v cookie=%q", request.Comm, r.Header.Get("Cookie"))
					}
				} else {
					wantCookie := "uin=o" + account.MusicID + "; qm_keyst=" + account.MusicKey + "; qqmusic_key=" + account.MusicKey
					guid, _ := request.Comm["guid"].(string)
					if request.Comm["ct"] != float64(20) || request.Comm["cv"] != float64(2276) || request.Comm["platform"] != "wk_v17" || request.Comm["uin"] != account.MusicID || guid == "" || r.Header.Get("Cookie") != wantCookie {
						t.Errorf("authenticated comments comm/cookie mismatch: comm=%+v cookie=%q", request.Comm, r.Header.Get("Cookie"))
					}
				}
				entries := []map[string]any{}
				more := any(false)
				switch request.Req.Method {
				case "GetHotCommentList":
					hotCalls++
					if p["HotType"] != float64(1) || p["WithAirborne"] != float64(0) {
						t.Error("wrong hot comment parameters")
					}
					praised := 0
					if signedIn {
						praised = 1
					}
					entries = append(entries, map[string]any{"CmId": "hot!opaque", "Content": "hot", "PraiseNum": 99, "IsPraised": praised})
				case "GetNewCommentList":
					newCalls++
					if p["WithHot"] != float64(0) || p["FromCommentId"] != "" {
						t.Error("hot comments mixed into latest")
					}
					if newCalls == 1 {
						if p["PageNum"] != float64(0) || p["LastCommentSeqNo"] != "" {
							t.Error("first page has a stale cursor")
						}
						praised := any(0)
						if signedIn {
							praised = true
						}
						entries = append(entries, map[string]any{"CmId": "1!opaque", "SeqNo": "18446744073709551615", "Content": "one &amp; 二", "Nick": "listener", "Avatar": "https://fixture.invalid/avatar", "PubTime": 1700000000, "PraiseNum": 7, "IsPraised": praised})
						more = 1
					} else {
						if p["PageNum"] != float64(1) || p["LastCommentSeqNo"] != "18446744073709551615" || p["LastTotal"] != float64(2) || p["LastTotalVer"] != "1793343305312403406" {
							t.Errorf("lost next-page state: %+v", p)
						}
						entries = append(entries, map[string]any{"CmId": "2!opaque", "SeqNo": "last-sequence", "Content": "two", "IsPraised": 0})
					}
				default:
					t.Errorf("unexpected method %s", request.Req.Method)
				}
				rpcReply(w, map[string]any{"TotalVer": "1793343305312403406", "CommentList": map[string]any{"Comments": entries, "Total": 2, "HasMore": more}})
			})
			setSession(account)
			first, err := ThreadComments("42", 0, 30)
			if err != nil {
				t.Fatal(err)
			}
			if !first.More || first.Total != 2 || len(first.Latest) != 1 || len(first.Hot) != 1 {
				t.Fatalf("first page: %+v", first)
			}
			cm := first.Latest[0]
			if cm.ID == 0 || cm.RemoteID != "1!opaque" || cm.Content != "one & 二" || cm.Time != 1700000000000 || cm.LikedCount != 7 || cm.Liked != signedIn || cm.User.Nickname != "listener" || cm.User.AvatarURL == "" {
				t.Fatalf("lost comment metadata: %+v", cm)
			}
			if first.Hot[0].Liked != signedIn || first.Hot[0].LikedCount != 99 {
				t.Fatalf("hot comment praise state mismatch: %+v", first.Hot[0])
			}
			next, err := ThreadComments("42", 1, 30)
			if err != nil {
				t.Fatal(err)
			}
			if next.More || len(next.Latest) != 1 || next.Latest[0].Content != "two" || next.Latest[0].ID == cm.ID || next.Latest[0].Liked || len(next.Hot) != 0 || newCalls != 2 || hotCalls != 1 {
				t.Fatalf("next page: %+v; calls new=%d hot=%d", next, newCalls, hotCalls)
			}
			if sessionSnapshot() != account {
				t.Error("comment read changed the session")
			}
		})
	}
}

// Comment reads fall back to anonymous ct=24 if authenticated read hits a credential rejection.
func TestCommentsFallbackToAnonymousOnCredentialRejection(t *testing.T) {
	calls := 0
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Comm map[string]any
			Req  struct {
				Method string
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		calls++
		if request.Comm["ct"] == float64(20) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "req_0": map[string]any{"code": 1000, "data": map[string]any{}}})
			return
		}
		rpcReply(w, map[string]any{"CommentList": map[string]any{"Comments": []any{map[string]any{"CmId": "1!fallback", "Content": "ok"}}, "Total": 1, "HasMore": 0}})
	})
	setSession(Session{MusicID: "123", MusicKey: "expired-key", LoginType: 2})
	page, err := ThreadComments("44", 0, 25)
	if err != nil {
		t.Fatalf("expected anonymous fallback, got error: %v", err)
	}
	if len(page.Latest) != 1 || page.Latest[0].RemoteID != "1!fallback" || calls < 4 {
		t.Fatalf("unexpected fallback result: page=%+v calls=%d", page, calls)
	}
}

// LikeComment sends GlobalComment.GlobalCommentWriteServer.UpdateHotComment (without music. prefix)
// with verbatim CmId, type 3/4, string uin, wk_v17 comm, and o<uin> cookie, checking data.code and data.subcode.
func TestLikeComment(t *testing.T) {
	const cmID = "1!TxSkfjKt5l1lSaHqoevu1C-dPEXjaokJwlz98WSpp3k*"
	account := Session{MusicID: "2592993327", MusicKey: "fixture-key", LoginType: 2}

	for _, tc := range []struct {
		name     string
		like     bool
		wantType float64
		reply    map[string]any
		wantErr  bool
	}{
		{"like ok", true, 3, map[string]any{"code": 0, "msg": "", "subcode": 0}, false},
		{"unlike ok", false, 4, map[string]any{"code": 0, "msg": "", "subcode": 0}, false},
		{"inner code error", true, 3, map[string]any{"code": 10001, "msg": "fail", "subcode": 0}, true},
		{"inner subcode error", false, 4, map[string]any{"code": 0, "msg": "fail", "subcode": -1}, true},
		{"missing inner code", true, 3, map[string]any{"msg": "empty"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Comm map[string]any
					Req  struct {
						Module, Method string
						Param          map[string]any
					} `json:"req_0"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if request.Req.Module != "GlobalComment.GlobalCommentWriteServer" || request.Req.Method != "UpdateHotComment" {
					t.Errorf("wrong RPC target: %s.%s", request.Req.Module, request.Req.Method)
				}
				p := request.Req.Param
				if p["comment_id"] != cmID || p["type"] != tc.wantType || p["uin"] != account.MusicID {
					t.Errorf("wrong params: %+v", p)
				}
				guid, _ := request.Comm["guid"].(string)
				wantCookie := "uin=o2592993327; qm_keyst=fixture-key; qqmusic_key=fixture-key"
				if request.Comm["ct"] != float64(20) || request.Comm["cv"] != float64(2276) || request.Comm["platform"] != "wk_v17" || request.Comm["format"] != "json" || request.Comm["uin"] != account.MusicID || guid == "" || r.Header.Get("Cookie") != wantCookie {
					t.Errorf("wrong comm/cookie: comm=%+v cookie=%q", request.Comm, r.Header.Get("Cookie"))
				}
				rpcReply(w, tc.reply)
			})
			setSession(account)
			err := LikeComment(cmID, tc.like)
			if (err != nil) != tc.wantErr {
				t.Fatalf("LikeComment error=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}

	t.Run("empty comment id", func(t *testing.T) {
		setSession(account)
		if err := LikeComment("   ", true); err == nil {
			t.Fatal("expected error for empty comment id")
		}
	})

	t.Run("signed out", func(t *testing.T) {
		setSession(Session{})
		if err := LikeComment(cmID, true); err == nil {
			t.Fatal("expected error when signed out")
		}
	})
}

// An empty comment list is valid, but rejected or malformed replies must remain errors.
func TestCommentsEmptyAndMalformed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		data    any
		code    int
		wantErr bool
	}{
		{"empty", map[string]any{"CommentList": map[string]any{"Comments": []any{}, "Total": 0, "HasMore": 0}}, 0, false},
		{"missing list", map[string]any{}, 0, true},
		{"malformed list", map[string]any{"CommentList": map[string]any{"Comments": "bad"}}, 0, true},
		{"missing IDs", map[string]any{"CommentList": map[string]any{"Comments": []any{map[string]any{"Content": "bad"}}}}, 0, true},
		{"rejected", map[string]any{}, 10000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "req_0": map[string]any{"code": tc.code, "data": tc.data}})
			})
			page, err := ThreadComments("43", 0, 25)
			if (err != nil) != tc.wantErr {
				t.Fatalf("page=%+v error=%v", page, err)
			}
			if !tc.wantErr && (page.More || page.Total != 0 || len(page.Latest) != 0 || len(page.Hot) != 0) {
				t.Fatalf("empty page: %+v", page)
			}
		})
	}
}

// Personal radio must keep the QQ track MID so the existing player can resolve it.
func TestPersonalRadioTrackIdentity(t *testing.T) {
	fakeLibraryRPC(t, func(method string, param map[string]json.RawMessage) any {
		if method != "get_radio_track" || string(param["id"]) != "99" {
			t.Errorf("unexpected radio %s: %v", method, param)
		}
		return map[string]any{"tracks": []map[string]any{{"id": 42, "mid": "qqRadioMid", "title": "Radio", "interval": 120}}}
	})
	tracks, err := PersonalFM(FMDefault, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].MID != "qqRadioMid" || tracks[0].Duration != 120000 {
		t.Fatalf("radio tracks: %+v", tracks)
	}
}

// Owned playlists finish or resume at the actual offset even if a speculative page fails first.
func TestOwnedPlaylistIgnoresSpeculativePageError(t *testing.T) {
	testSpeculativePlaylistError(t, ownedPlaylistIDs)
}

// Owned playlists return a required page's error and cancel requests for later pages.
func TestOwnedPlaylistReturnsRequiredPageError(t *testing.T) {
	testRequiredPlaylistPageError(t, ownedPlaylistIDs)
}

// Owned playlists preserve repeated songs within a page and at the next page's first position.
func TestOwnedPlaylistPreservesDuplicateTracks(t *testing.T) {
	fakeLibraryRPC(t, func(method string, param map[string]json.RawMessage) any {
		if method != "CgiGetDiss" {
			t.Errorf("unexpected method %s", method)
		}
		var begin int
		_ = json.Unmarshal(param["song_begin"], &begin)
		switch begin {
		case 0:
			songs := playlistTestSongs(0, 100)
			songs[1] = songs[0]
			return map[string]any{"total_song_num": 102, "songlist": songs, "hasmore": 1}
		case 100:
			return map[string]any{"total_song_num": 102, "songlist": playlistTestSongs(0, 2), "hasmore": 0}
		default:
			t.Errorf("unexpected song_begin=%d", begin)
			return nil
		}
	})
	ids, err := ownedPlaylistIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 102 {
		t.Fatalf("tracks=%d, want 102", len(ids))
	}
	for i, id := range ids {
		want := int64(i + 1)
		switch i {
		case 1, 100:
			want = 1
		case 101:
			want = 2
		}
		if id != want {
			t.Fatalf("track[%d].ID=%d, want %d", i, id, want)
		}
	}
}

func ownedPlaylistIDs() ([]int64, error) {
	p, err := ownedPlaylist(125)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(p.Tracks))
	for i, track := range p.Tracks {
		ids[i] = track.ID
	}
	return ids, nil
}

func playlistTestSongs(begin, count int) []map[string]any {
	songs := make([]map[string]any, count)
	for i := range songs {
		id := begin + i + 1
		songs[i] = map[string]any{"id": id, "mid": fmt.Sprintf("m%d", id), "title": fmt.Sprintf("Song %d", id)}
	}
	return songs
}

func fakePlaylistPages(t *testing.T, fetch func(context.Context, int) (any, error)) {
	t.Helper()
	oldClient, oldSession := httpClient, sessionSnapshot()
	t.Cleanup(func() { httpClient = oldClient; setSession(oldSession) })
	setSession(Session{MusicID: "10001", MusicKey: "fake", LoginType: 2, EncryptUin: "fake-encrypted"})
	httpClient = &http.Client{Transport: authRoundTripper(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var req struct {
			RPC struct {
				Method string
				Param  struct {
					Begin int `json:"song_begin"`
				}
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		if req.RPC.Method != "CgiGetDiss" {
			return nil, fmt.Errorf("unexpected method %s", req.RPC.Method)
		}
		page, err := fetch(r.Context(), req.RPC.Param.Begin)
		if err != nil {
			return nil, err
		}
		response := httptest.NewRecorder()
		rpcReply(response, page)
		return response.Result(), nil
	})}
}

func testSpeculativePlaylistError(t *testing.T, read func() ([]int64, error)) {
	t.Helper()
	for _, tc := range []struct {
		name  string
		count int
		more  int
		want  int
	}{
		{name: "final full page", count: 100, want: 200},
		{name: "short page with continuation", count: 80, more: 1, want: 250},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				releaseEarlier, failLater := make(chan struct{}), make(chan struct{})
				fakePlaylistPages(t, func(ctx context.Context, begin int) (any, error) {
					count, more := 100, 1
					switch begin {
					case 0:
					case 100:
						select {
						case <-releaseEarlier:
						case <-ctx.Done():
							return nil, ctx.Err()
						}
						count, more = tc.count, tc.more
					case 180:
						count, more = 70, 0
					case 200:
						<-failLater
						return nil, errors.New("speculative page failed")
					default:
						return nil, fmt.Errorf("unexpected song_begin=%d", begin)
					}
					return map[string]any{"total_song_num": 250, "songlist": playlistTestSongs(begin, count), "hasmore": more}, nil
				})
				var ids []int64
				var err error
				go func() { ids, err = read() }()
				synctest.Wait()
				close(failLater)
				synctest.Wait()
				close(releaseEarlier)
				synctest.Wait()
				if err != nil || len(ids) != tc.want {
					t.Fatalf("got %d tracks, %v, want %d tracks", len(ids), err, tc.want)
				}
				for i, id := range ids {
					if id != int64(i+1) {
						t.Fatalf("track[%d].ID=%d, want %d", i, id, i+1)
					}
				}
			})
		})
	}
}

// Public CGI rejections, empty shells and missing tracks fall back to uniform_get_Dissinfo
// both anonymously and with a session, preserving the existing parameter shape.
func TestPlaylistDetailFallsBackToDissInfo(t *testing.T) {
	for _, publicResponse := range []string{
		`{"code":0,"subcode":4000,"msg":"check privacy error!"}`,
		`{"code":"0","subcode":"4000","msg":"check privacy error!"}`,
		`{"code":0,"cdlist":[]}`,
		`{"code":0,"cdlist":[{"dissname":"Broken","total_song_num":2,"songlist":[]}]}`,
	} {
		for _, account := range []struct {
			name    string
			session Session
		}{
			{"anonymous", Session{}},
			{"session", Session{MusicID: "123", MusicKey: "fixture-credential", LoginType: 2, EncryptUin: "encrypted"}},
		} {
			t.Run(publicResponse+"/"+account.name, func(t *testing.T) {
				dissInfoCalls := 0
				withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodGet {
						_, _ = io.WriteString(w, publicResponse)
						return
					}
					var request struct {
						Comm map[string]any
						Req  struct {
							Module, Method string
							Param          map[string]any
						} `json:"req_0"`
					}
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Error(err)
						return
					}
					if request.Req.Module != "music.srfDissInfo.aiDissInfo" || request.Req.Method != "uniform_get_Dissinfo" {
						t.Errorf("unexpected fallback RPC: %s/%s", request.Req.Module, request.Req.Method)
					}
					if account.session.MusicKey == "" {
						if r.Header.Get("Cookie") != "" || request.Comm["authst"] != nil {
							t.Error("anonymous fallback inherited credentials")
						}
					}
					dissInfoCalls++
					param := request.Req.Param
					if len(param) != 8 || param["disstid"] != float64(456) || param["userinfo"] != float64(1) ||
						param["tag"] != float64(1) || param["orderlist"] != float64(1) || param["song_begin"] != float64(0) ||
						param["song_num"] != float64(1000) || param["onlysonglist"] != float64(0) || param["enc_host_uin"] != "" {
						t.Errorf("wrong dissinfo parameters: %+v", param)
					}
					rpcReply(w, map[string]any{
						"dirinfo":        map[string]any{"title": "Fallback playlist", "picurl": "https://example.com/cover.jpg"},
						"total_song_num": 1,
						"songlist":       []any{map[string]any{"id": 9, "mid": "fallbackSong", "title": "Track"}},
						"hasmore":        0,
					})
				})
				setSession(account.session)
				p, err := PlaylistDetail(456)
				if err != nil {
					t.Fatal(err)
				}
				if dissInfoCalls != 1 || p.Name != "Fallback playlist" || len(p.Tracks) != 1 || p.Tracks[0].MID != "fallbackSong" {
					t.Fatalf("unexpected fallback playlist: calls=%d playlist=%+v", dissInfoCalls, p)
				}
			})
		}
	}
}

// A code-10 public rejection with an auth-rejected dissinfo fallback surfaces login-required.
func TestPlaylistDetailLoginRequired(t *testing.T) {
	for _, tc := range []struct {
		name, public, dissinfo string
	}{
		{"outer 80120", `{"code":10}`, `{"code":0,"req_0":{"code":80120,"data":{}}}`},
		{"inner 80120", `{"code":10}`, `{"code":0,"req_0":{"code":0,"data":{"subcode":80120,"songlist":[]}}}`},
		{"privacy 80120", `{"code":0,"subcode":4000,"msg":"check privacy error!"}`, `{"code":0,"req_0":{"code":0,"data":{"code":80120,"songlist":[]}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, tc.public)
					return
				}
				_, _ = io.WriteString(w, tc.dissinfo)
			})
			p, err := PlaylistDetail(789)
			if err == nil || p != nil || !IsLoginRequired(err) {
				t.Fatalf("PlaylistDetail() = %+v, %v; want login required", p, err)
			}
			var protocol *ProtocolError
			if !errors.As(err, &protocol) || protocol.Code != 80120 {
				t.Fatalf("login-required error lost protocol cause: %v", err)
			}
		})
	}
}

// CGI status fields may be string-encoded integers without breaking status handling.
func TestCGITolerantStringStatus(t *testing.T) {
	withQQServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = io.WriteString(w, `{"code":"0","subcode":"0","value":42}`)
		case "/privacy":
			_, _ = io.WriteString(w, `{"code":"0","subcode":"4000","msg":"check privacy error!"}`)
		case "/unreadable":
			_, _ = io.WriteString(w, `{"code":"10"}`)
		}
	})
	var data object
	if err := cgi("/ok", nil, &data); err != nil || number(data, "value") != 42 {
		t.Fatalf("tolerant success status: value=%d error=%v", number(data, "value"), err)
	}
	for path, want := range map[string]int{"/privacy": 4000, "/unreadable": 10} {
		err := cgi(path, nil, &data)
		var protocol *ProtocolError
		if !errors.As(err, &protocol) || protocol.Code != want {
			t.Fatalf("cgi(%s) error=%v, want code %d", path, err, want)
		}
	}
}

func testRequiredPlaylistPageError(t *testing.T, read func() ([]int64, error)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		failEarlier, releaseLater := make(chan struct{}), make(chan struct{})
		pageErr := errors.New("required page failed")
		var canceled bool
		fakePlaylistPages(t, func(ctx context.Context, begin int) (any, error) {
			switch begin {
			case 0:
				return map[string]any{"total_song_num": 250, "songlist": playlistTestSongs(0, 100), "hasmore": 1}, nil
			case 100:
				<-failEarlier
				return nil, pageErr
			case 200:
				select {
				case <-ctx.Done():
					canceled = true
					return nil, ctx.Err()
				case <-releaseLater:
					return nil, errors.New("later page was released without cancellation")
				}
			default:
				return nil, fmt.Errorf("unexpected song_begin=%d", begin)
			}
		})
		var err error
		go func() { _, err = read() }()
		synctest.Wait()
		close(failEarlier)
		synctest.Wait()
		close(releaseLater)
		synctest.Wait()
		if !errors.Is(err, pageErr) || !canceled {
			t.Fatalf("error=%v, later page canceled=%v, want required page error and cancellation", err, canceled)
		}
	})
}
