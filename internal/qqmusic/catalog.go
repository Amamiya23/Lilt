package qqmusic

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const chartIDBase int64 = 1 << 60
const songChartType int64 = 10005

// IsChartID identifies a chart before its playlist details have loaded.
func IsChartID(id int64) bool { return id >= chartIDBase }

var ErrUnsupported = errors.New("QQ 音乐暂不支持此功能")

func FeaturedPlaylists(limit int) ([]Playlist, error) {
	var data object
	if err := rpc("music.playlist.PlaylistSquare", "GetRecommendFeed", map[string]any{"From": 0, "Size": min(max(limit, 1), 60)}, &data); err != nil {
		return nil, err
	}
	var out []Playlist
	for _, entry := range objects(data, "List") {
		basic := obj(obj(entry["Playlist"])["basic"])
		p := Playlist{ID: number(basic, "tid"), Name: text(basic, "title"), Description: text(basic, "desc"), TrackCount: int(number(basic, "song_cnt")), PlayCount: float64(number(basic, "play_cnt"))}
		p.CoverURL = text(obj(basic["cover"]), "default_url", "big_url", "medium_url", "small_url")
		p.Creator.Nickname = text(obj(basic["creator"]), "nick")
		if p.ID > 0 {
			out = append(out, p)
		}
	}
	return out, nil
}

func Charts() ([]Playlist, error) {
	var data object
	// The mobile identity also exposes album, MV and native-only chart pages.
	comm := map[string]any{"ct": 24, "cv": 0}
	if err := rpcWithComm("musicToplist.ToplistInfoServer", "GetAll", map[string]any{}, &data, comm, nil); err != nil {
		return nil, err
	}
	var out []Playlist
	for _, group := range objects(data, "group") {
		for _, entry := range objects(group, "toplist") {
			id := number(entry, "topId")
			if id <= 0 || number(entry, "recType") != songChartType {
				continue
			}
			p := Playlist{ID: chartIDBase + id, Name: text(entry, "title"), CoverURL: text(entry, "headPicUrl", "frontPicUrl", "musichallPicUrl"), Description: text(entry, "intro"), TrackCount: int(number(entry, "totalNum")), PlayCount: float64(number(entry, "listenNum")), UpdateFreq: text(entry, "updateTime")}
			for _, song := range objects(entry, "song") {
				p.Preview = append(p.Preview, ChartLine{First: text(song, "title"), Second: text(song, "singerName")})
			}
			out = append(out, p)
		}
	}
	return out, nil
}

func PlaylistDetail(id int64) (*Playlist, error) {
	if IsChartID(id) {
		var data object
		comm := map[string]any{"ct": 24, "cv": 0}
		if err := rpcWithComm("musicToplist.ToplistInfoServer", "GetDetail", map[string]any{"topid": id - chartIDBase, "offset": 0, "num": 100, "period": ""}, &data, comm, nil); err != nil {
			return nil, err
		}
		info := obj(data["data"])
		if number(info, "recType") != songChartType {
			return nil, ErrUnsupported
		}
		tracks := convertTracks(objects(data, "songInfoList"))
		if len(tracks) == 0 {
			return nil, fmt.Errorf("qqmusic: chart %d has no songs", id-chartIDBase)
		}
		p := &Playlist{ID: id, Name: text(info, "title"), CoverURL: text(info, "headPicUrl", "frontPicUrl"), Description: text(info, "intro"), TrackCount: int(number(info, "totalNum")), UpdateFreq: text(info, "updateTime"), Tracks: tracks}
		return p, nil
	}
	if isOwnedPlaylist(id) {
		return ownedPlaylist(id)
	}
	var data object
	publicErr := cgi("/qzone/fcg-bin/fcg_ucc_getcdinfo_byids_cp.fcg", url.Values{"disstid": {strconv.FormatInt(id, 10)}, "type": {"1"}, "json": {"1"}, "utf8": {"1"}, "onlysong": {"0"}, "new_format": {"1"}}, &data)
	publicCode10 := false
	if publicErr != nil {
		var protocol *ProtocolError
		if !errors.As(publicErr, &protocol) {
			return nil, publicErr
		}
		publicCode10 = protocol.Code == 10
	} else if p := parsePublicPlaylist(id, data); p != nil {
		return p, nil
	}

	// The public CGI rejects some algorithmic or privacy-restricted lists even
	// though uniform_get_Dissinfo can still serve them anonymously.
	fallback, fallbackErr := dissInfoPlaylist(id)
	if fallbackErr == nil && validPlaylistDetail(fallback) {
		return fallback, nil
	}
	fallbackEmpty := fallbackErr == nil
	if fallbackEmpty {
		fallbackErr = fmt.Errorf("qqmusic: playlist %d returned empty detail", id)
	}

	if s := sessionSnapshot(); s.MusicKey != "" && s.EncryptUin != "" {
		owned, ownedErr := ownedPlaylist(id)
		if ownedErr == nil && validPlaylistDetail(owned) {
			return owned, nil
		}
		if ownedErr != nil {
			fallbackErr = ownedErr
		}
	}

	loginRequired := isPlaylistAuthError(fallbackErr) ||
		publicCode10 && sessionSnapshot().MusicKey == "" && (fallbackEmpty || isPlaylistAuthError(fallbackErr))
	if loginRequired {
		cause := fallbackErr
		if cause == nil {
			cause = publicErr
		}
		if cause != nil {
			return nil, fmt.Errorf("%w: %w", ErrLoginRequired, cause)
		}
		return nil, ErrLoginRequired
	}
	if fallbackErr != nil {
		return nil, fallbackErr
	}
	if publicErr != nil {
		return nil, publicErr
	}
	return nil, fmt.Errorf("qqmusic: playlist %d not found", id)
}

// IsLoginRequired reports whether an error means the resource needs a signed-in account.
func IsLoginRequired(err error) bool {
	return errors.Is(err, ErrLoginRequired)
}

func isPlaylistAuthError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrLoginRequired) {
		return true
	}
	var protocol *ProtocolError
	if !errors.As(err, &protocol) {
		return false
	}
	return protocol.Code == 80120 || isCredentialRejection(err)
}

func parsePublicPlaylist(id int64, data object) *Playlist {
	entries := objects(data, "cdlist")
	if len(entries) == 0 {
		return nil
	}
	info := entries[0]
	p := &Playlist{
		ID: id, Name: text(info, "dissname", "title"), CoverURL: text(info, "logo", "picurl"),
		Description: text(info, "desc"), TrackCount: int(number(info, "total_song_num", "songnum")),
		PlayCount: float64(number(info, "visitnum", "listennum")), Tracks: convertTracks(objects(info, "songlist")),
	}
	p.Creator.Nickname = text(info, "nickname", "nick")
	p.Creator.UserID = number(info, "uin")
	if !validPlaylistDetail(p) {
		return nil
	}
	if p.TrackCount == 0 {
		p.TrackCount = len(p.Tracks)
	}
	return p
}

// validPlaylistDetail rejects blank shells such as an empty dirinfo or a total
// without any parsed tracks.
func validPlaylistDetail(p *Playlist) bool {
	if p == nil || (p.Name == "" && len(p.Tracks) == 0) {
		return false
	}
	return p.TrackCount == 0 || len(p.Tracks) > 0
}

// Private owned playlists can return a successful empty shell from the public CGI.
func ownedPlaylist(id int64) (*Playlist, error) {
	s := sessionSnapshot()
	p := &Playlist{ID: id}
	fetchPage := func(ctx context.Context, begin int) (playlistPage[Track], error) {
		var data object
		if err := rpcWithCommContext(ctx, "music.srfDissInfo.DissInfo", "CgiGetDiss", map[string]any{"disstid": id, "dirid": 0, "tag": true, "song_begin": begin, "song_num": playlistPageSize, "userinfo": true, "orderlist": true, "enc_host_uin": s.EncryptUin}, &data, nil, nil); err != nil {
			return playlistPage[Track]{}, err
		}
		entries, err := playlistSongEntries(data, "music.srfDissInfo.DissInfo", "CgiGetDiss")
		if err != nil {
			return playlistPage[Track]{}, err
		}
		if begin == 0 {
			setPlaylistInfo(p, obj(data["dirinfo"]))
		}
		return playlistPage[Track]{items: convertTracks(entries), rawCount: len(entries), total: number(data, "total_song_num"), more: playlistHasMore(data), hasMore: data["hasmore"] != nil}, nil
	}
	first, err := fetchPage(context.Background(), 0)
	if err != nil {
		return nil, err
	}
	total := int(first.total)
	capHint := len(first.items)
	if total > capHint && total <= 10000 {
		capHint = total
	}
	tracks := append(make([]Track, 0, capHint), first.items...)
	endsPlaylist := func(page playlistPage[Track]) bool {
		// A full page can still have successors when the server omits hasmore.
		return page.rawCount == 0 || !page.more && (page.rawCount < playlistPageSize || page.hasMore)
	}
	offset := first.rawCount
	done := endsPlaylist(first) || total > 0 && offset >= total
	nextPage := 1
	if !done && first.rawCount == playlistPageSize && total > playlistPageSize {
		pages := min((total-1)/playlistPageSize, 99)
		for _, res := range prefetchPlaylistPages(pages, fetchPage) {
			if res.err != nil {
				return nil, res.err
			}
			nextPage++
			tracks = append(tracks, res.items...)
			offset += res.rawCount
			done = endsPlaylist(res.playlistPage) || total > 0 && offset >= total
			if done || res.rawCount < playlistPageSize {
				break
			}
		}
	}
	for page := nextPage; !done && page < 100; page++ {
		next, err := fetchPage(context.Background(), offset)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, next.items...)
		offset += next.rawCount
		done = endsPlaylist(next) || total > 0 && offset >= total
	}
	p.TrackCount, p.Tracks = total, tracks
	if p.TrackCount == 0 {
		p.TrackCount = len(tracks)
	}
	return p, nil
}

func setPlaylistInfo(p *Playlist, info object) {
	p.Name = text(info, "title")
	p.CoverURL = text(info, "picurl")
	p.Description = text(info, "desc")
	p.Creator.Nickname = text(info, "host_nick")
}

func playlistHasMore(data object) bool {
	var more bool
	_ = json.Unmarshal(data["hasmore"], &more)
	return more || number(data, "hasmore") == 1
}

// These RPCs can reject inside a successful musicu envelope; an absent list is not an empty library.
func playlistSongEntries(data object, module, method string) ([]object, error) {
	for _, key := range []string{"code", "subcode"} {
		if raw, ok := data[key]; ok && hasRaw(raw) {
			code, ok := parseNumber(raw)
			if !ok {
				return nil, fmt.Errorf("qqmusic: invalid playlist %s", key)
			}
			if code != 0 {
				return nil, &ProtocolError{GlobalCode: 0, Code: int(code), Module: module, Method: method}
			}
		}
	}
	var entries []object
	raw, ok := data["songlist"]
	if !ok || string(raw) == "null" || json.Unmarshal(raw, &entries) != nil {
		return nil, fmt.Errorf("qqmusic: missing playlist song list")
	}
	return entries, nil
}

// dissInfoPlaylist reads a playlist through uniform_get_Dissinfo, which works
// both anonymously and with a signed-in session.
func dissInfoPlaylist(id int64) (*Playlist, error) {
	p := &Playlist{ID: id}
	var tracks []Track
	var total int
	for page := 0; page < 10; page++ {
		var data object
		if err := rpc("music.srfDissInfo.aiDissInfo", "uniform_get_Dissinfo", map[string]any{"disstid": id, "userinfo": 1, "tag": 1, "orderlist": 1, "song_begin": len(tracks), "song_num": 1000, "onlysonglist": 0, "enc_host_uin": ""}, &data); err != nil {
			return nil, err
		}
		entries, err := playlistSongEntries(data, "music.srfDissInfo.aiDissInfo", "uniform_get_Dissinfo")
		if err != nil {
			return nil, err
		}
		if page == 0 {
			setPlaylistInfo(p, obj(data["dirinfo"]))
			total = int(number(data, "total_song_num"))
		}
		next := convertTracks(entries)
		if len(next) == 0 {
			break
		}
		if len(tracks) > 0 && next[0].ID == tracks[0].ID {
			break
		}
		tracks = append(tracks, next...)
		if !playlistHasMore(data) || total > 0 && len(tracks) >= total {
			break
		}
	}
	p.TrackCount, p.Tracks = total, tracks
	if p.TrackCount == 0 {
		p.TrackCount = len(tracks)
	}
	return p, nil
}

func SongDetails(ids []int64) ([]Track, error) {
	return SongDetailsContext(context.Background(), ids)
}

// SongDetailsContext resolves song metadata with the caller's cancellation scope.
func SongDetailsContext(ctx context.Context, ids []int64) ([]Track, error) {
	return songDetails(ctx, ids)
}

func songDetails(ctx context.Context, ids []int64) ([]Track, error) {
	out := make([]Track, 0, len(ids))
	for _, id := range ids {
		track, err := songDetail(ctx, id)
		if err != nil {
			return out, err
		}
		out = append(out, track)
	}
	return out, nil
}

func songDetailsBound(ctx context.Context, initSess Session, ids []int64) ([]Track, error) {
	out := make([]Track, 0, len(ids))
	for _, id := range ids {
		if err := sameSession(initSess); err != nil {
			return out, err
		}
		track, err := songDetailWithSession(ctx, initSess, id)
		if err != nil {
			return out, err
		}
		out = append(out, track)
	}
	return out, nil
}

var songDetailRequests requestGroup[Track]

func songDetail(ctx context.Context, id int64) (Track, error) {
	session, err := activeSessionContext(ctx)
	if err != nil {
		return Track{}, err
	}
	return songDetailWithSession(ctx, session, id)
}

func songDetailWithSession(ctx context.Context, session Session, id int64) (Track, error) {
	numericID := strconv.FormatInt(id, 10)
	key := strconv.Itoa(session.LoginType) + ":" + session.MusicID + ":" + numericID
	track, err := songDetailRequests.do(ctx, key, func(ctx context.Context) (Track, error) {
		var data object
		t, _ := knownTrack(id)
		// QQ returns 404 for a string song_id when song_mid is absent, as for a
		// Smartbox candidate that never appeared in formal search results.
		param := map[string]any{"song_type": 0, "song_mid": t.MID, "song_id": id}
		if err := rpcWithSession(ctx, session, "music.pf_song_detail_svr", "get_song_detail_yqq", param, &data, nil, nil); err != nil {
			return Track{}, err
		}
		track := convertTrack(obj(data["track_info"]))
		if track.ID <= 0 || track.MID == "" {
			return Track{}, fmt.Errorf("qqmusic: song %d not found", id)
		}
		if track.Volume != nil {
			songLoudnessCache.put(map[string]Loudness{track.MID: *track.Volume}, time.Now())
		}
		return track, nil
	})
	track.Artists = slices.Clone(track.Artists)
	if track.Volume != nil {
		volume := *track.Volume
		track.Volume = &volume
	}
	return track, err
}

func artistSongs(id int64, sort, limit int) (object, []Track, error) {
	mid := artistMID(id)
	if mid == "" {
		return nil, nil, fmt.Errorf("qqmusic: artist MID missing for %d", id)
	}
	var data object
	err := rpc("music.web_singer_info_svr", "get_singer_detail_info", map[string]any{"sort": sort, "singermid": mid, "sin": 0, "num": limit}, &data)
	return data, convertTracks(objects(data, "songlist")), err
}
func ArtistDetail(id int64) (*ArtistProfile, error) {
	data, songs, err := artistSongs(id, 5, 50)
	if err != nil {
		return nil, err
	}
	info := obj(data["singer_info"])
	a := convertArtist(info)
	if a.ID == 0 {
		a = knownArtist(id)
	}
	p := &ArtistProfile{Artist: a, Avatar: artistCover(a.MID), PicURL: artistCover(a.MID), BriefDesc: text(info, "desc", "description"), MusicSize: int(number(data, "total_song")), AlbumSize: int(number(data, "total_album")), Songs: songs}
	return p, nil
}
func ArtistLatestSongs(id int64, limit int) ([]Track, error) {
	_, tracks, err := artistSongs(id, 2, limit)
	return tracks, err
}

func AlbumDetail(id int64) (*AlbumProfile, error) {
	q := url.Values{}
	if mid := albumMID(id); mid != "" {
		q.Set("albummid", mid)
	} else {
		q.Set("albumid", strconv.FormatInt(id, 10))
	}
	var body object
	if err := cgi("/v8/fcg-bin/fcg_v8_album_info_cp.fcg", q, &body); err != nil {
		return nil, err
	}
	data := obj(body["data"])
	a := convertAlbum(data)
	if a.ID == 0 {
		a.ID = id
	}
	p := &AlbumProfile{Album: a, Size: int(number(data, "total", "songnum")), Description: text(data, "desc"), Songs: convertTracks(objects(data, "list", "songlist"))}
	p.Company = albumCompany(data)
	if p.Size == 0 {
		p.Size = len(p.Songs)
	}
	for _, s := range objects(data, "singer") {
		p.Artists = append(p.Artists, convertArtist(s))
	}
	if len(p.Artists) == 0 && len(p.Songs) > 0 {
		p.Artists = p.Songs[0].Artists
	}
	if date := text(data, "aDate", "time_public"); date != "" {
		if t, err := time.Parse("2006-01-02", date); err == nil {
			p.PublishTime = t.UnixMilli()
		}
	}
	return p, nil
}

func albumCompany(data object) string {
	for _, company := range []string{text(data, "company"), text(obj(data["company_new"]), "name")} {
		company = strings.TrimSpace(strings.ReplaceAll(company, "\r\n", "\n"))
		switch company {
		case "", "未确定", "未確定":
			continue
		default:
			return company
		}
	}
	return ""
}

func ArtistAlbums(id int64, limit, offset int) ([]AlbumProfile, bool, error) {
	var data object
	// This web catalog RPC rejects the logged-in mobile client identity with 104403.
	comm := map[string]any{"ct": 24, "cv": 0}
	if err := rpcWithComm("music.musichallAlbum.AlbumListServer", "GetAlbumList", map[string]any{"sort": 5, "singermid": artistMID(id), "begin": offset, "num": limit}, &data, comm, nil); err != nil {
		return nil, false, err
	}
	entries := objects(data, "albumList", "albumlist")
	out := make([]AlbumProfile, 0, len(entries))
	for _, o := range entries {
		a := AlbumProfile{Album: convertAlbum(o), Size: int(number(o, "song_count", "songnum", "totalNum"))}
		if date := text(o, "pub_time", "time_public", "publishDate"); date != "" {
			if t, err := time.Parse("2006-01-02", date); err == nil {
				a.PublishTime = t.UnixMilli()
			}
		}
		out = append(out, a)
	}
	return out, offset+len(out) < int(number(data, "total")), nil
}

func searchID() string {
	var b [18]byte
	_, _ = rand.Read(b[:])
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	if b[0] == '0' {
		b[0] = '1'
	}
	return string(b[:])
}

// SearchFilterError distinguishes a suppressed response from a genuine empty search.
type SearchFilterError struct{ Filter int }

func (e *SearchFilterError) Error() string {
	return fmt.Sprintf("qqmusic: empty search response filtered (is_filter=%d)", e.Filter)
}

func searchMusicu(ctx context.Context, source SearchSource, query string, kind SearchType, limit, offset int, s Session) (SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return SearchResult{}, nil
	}
	if len([]rune(query)) > 60 {
		return SearchResult{}, fmt.Errorf("qqmusic: search exceeds 60 characters")
	}
	limit = min(max(limit, 1), 20)
	offset = max(offset, 0)
	code, key := 7, "item_song"
	switch kind {
	case SearchSongs:
	case SearchAlbums:
		code, key = 2, "item_album"
	case SearchArtists:
		code, key = 1, "singer"
	case SearchPlaylists:
		code, key = 3, "item_songlist"
	default:
		return SearchResult{}, ErrUnsupported
	}
	// Anonymous Lite search remains available without a session, but QQ can
	// reject it with 2001. Signed-in search needs PC comm: Android comm can
	// instead return success with is_filter=-9 and an empty list.
	comm := map[string]any{"ct": 11, "cv": "1003006", "v": "1003006", "tmeAppID": "qqmusiclight", "nettype": "NETWORK_WIFI", "udid": "0", "uid": "0"}
	headers := map[string]string{"Cookie": "tmeLoginType=-1", "User-Agent": "okhttp/3.14.9"}
	method := "DoSearchForQQMusicLite"
	if source == SearchDesktop {
		method = "DoSearchForQQMusicDesktop"
		comm = map[string]any{"ct": 11, "cv": 0, "uin": "0", "format": "json"}
		headers["User-Agent"] = "Mozilla/5.0"
		if kind == SearchSongs {
			code = 0
		}
	}
	if s.valid() {
		comm = map[string]any{"ct": 24, "cv": 0, "uin": s.MusicID, "qq": s.MusicID, "authst": s.MusicKey, "tmeLoginType": s.LoginType, "format": "json"}
		if source == SearchDesktop || kind == SearchPlaylists {
			// Playlist search silently returns empty when comm.ct == 24.
			comm["ct"] = 11
		}
		headers = map[string]string{"Cookie": searchCookie(s)}
		if kind == SearchSongs {
			code = 0
		}
	}
	param := map[string]any{"query": query, "search_type": code, "num_per_page": limit, "page_num": offset/limit + 1}
	if source != SearchDesktop {
		param["search_id"], param["remoteplace"] = searchID(), "search.android.keyboard"
		param["highlight"], param["nqc_flag"], param["page_id"], param["grp"] = 0, 0, 1, 1
	}
	var data object
	err := rpcWithCommContext(ctx, "music.search.SearchCgiService", method, param, &data, comm, headers)
	if err != nil {
		return SearchResult{}, err
	}
	if raw, ok := data["code"]; ok {
		var code int
		if json.Unmarshal(raw, &code) != nil {
			return SearchResult{}, fmt.Errorf("qqmusic: invalid search status")
		}
		if code != 0 {
			return SearchResult{}, &ProtocolError{GlobalCode: 0, Code: code, Module: "music.search.SearchCgiService", Method: method}
		}
	}
	body := obj(data["body"])
	meta := obj(data["meta"])
	if source == SearchDesktop {
		switch kind {
		case SearchSongs:
			key = "song"
		case SearchArtists:
			key = "singer"
		case SearchAlbums:
			key = "album"
		case SearchPlaylists:
			key = "songlist"
		}
	}
	rawEntries := body[key]
	if source == SearchDesktop {
		rawEntries = obj(rawEntries)["list"]
	}
	var entries []object
	if body == nil || meta == nil || json.Unmarshal(rawEntries, &entries) != nil || entries == nil {
		return SearchResult{}, fmt.Errorf("qqmusic: malformed search response")
	}
	for _, entry := range entries {
		if entry == nil {
			return SearchResult{}, fmt.Errorf("qqmusic: malformed search entry")
		}
	}
	if filter := int(number(meta, "is_filter")); len(entries) == 0 && filter < 0 {
		return SearchResult{}, &SearchFilterError{Filter: filter}
	}
	res := decodeSearchEntries(entries, kind, int(number(meta, "sum")), source, limit, offset)
	if kind == SearchPlaylists {
		nextPage := int(number(meta, "nextpage"))
		if len(entries) == 0 || nextPage <= 0 {
			nextPage = -1
		}
		res.NextPage = nextPage
	}
	return res, nil
}

func decodeSearchEntries(entries []object, kind SearchType, total int, source SearchSource, limit, offset int) SearchResult {
	result := SearchResult{Total: total, Source: source, NextOffset: offset}
	if len(entries) > 0 {
		result.NextOffset = offset + limit
	}
	switch kind {
	case SearchSongs:
		result.Songs = searchTracks(entries)
	case SearchAlbums:
		for _, o := range entries {
			p := AlbumProfile{Album: convertAlbum(o), Size: int(number(o, "song_count"))}
			if p.ID <= 0 || p.MID == "" {
				continue
			}
			if pic := text(o, "albumPic"); pic != "" {
				p.PicURL = pic
			}
			if date, err := time.Parse("2006-01-02", text(o, "publicTime")); err == nil {
				p.PublishTime = date.UnixMilli()
			}
			for _, a := range objects(o, "singer", "singer_list") {
				p.Artists = append(p.Artists, convertArtist(a))
			}
			result.Albums = append(result.Albums, p)
		}
	case SearchArtists:
		for _, o := range entries {
			a := convertArtist(o)
			if a.ID <= 0 || a.MID == "" {
				continue
			}
			pic := text(o, "singerPic")
			if pic == "" {
				pic = artistCover(a.MID)
			}
			result.Artists = append(result.Artists, ArtistProfile{Artist: a, Avatar: pic, PicURL: pic, MusicSize: int(number(o, "songNum")), AlbumSize: int(number(o, "albumNum"))})
		}
	case SearchPlaylists:
		seen := make(map[int64]bool, len(entries))
		for _, o := range entries {
			id := number(o, "dissid", "docid")
			name := strings.TrimSpace(text(o, "dissname", "name"))
			if id <= 0 || name == "" || seen[id] {
				continue
			}
			seen[id] = true
			cover := normalizePlaylistCover(text(o, "imgurl", "picurl", "logo"))
			pl := Playlist{
				ID:          id,
				Name:        name,
				CoverURL:    cover,
				PicURL:      cover,
				Description: strings.TrimSpace(text(o, "introduction")),
				PlayCount:   float64(number(o, "listennum")),
				TrackCount:  int(number(o, "song_count")),
			}
			if creator := obj(o["creator"]); creator != nil {
				pl.Creator.Nickname = strings.TrimSpace(text(creator, "name"))
			}
			result.Playlists = append(result.Playlists, pl)
		}
	}
	return result
}

func normalizePlaylistCover(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") {
		raw = "https://" + raw[len("http://"):]
	}
	if idx := strings.Index(raw, "/300?"); idx >= 0 {
		return raw[:idx] + "/600?" + raw[idx+len("/300?"):]
	}
	if strings.HasSuffix(raw, "/300") {
		return raw[:len(raw)-len("/300")] + "/600"
	}
	return raw
}
func Search(query string, limit int) ([]Track, error) {
	r, err := SearchPage(query, SearchSongs, limit, 0)
	return r.Songs, err
}
