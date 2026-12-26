package qqmusic

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"lilt/internal/network"
)

const UserAgent = "QQMusic 14090008(android 10)"
const musicuURL = "https://u.y.qq.com/cgi-bin/musicu.fcg"

var httpClient = &http.Client{Transport: network.DefaultTransport(), Timeout: 25 * time.Second}

// rememberedTrack keeps the fields needed to resolve playback and fill gaps
// in sparse search results after the original page or queue has gone away.
type rememberedTrack struct {
	MID, MediaMID, Name                   string
	Artists                               []Artist
	Album                                 Album
	Duration                              int64
	Size128, Size320, SizeHiRes, SizeFLAC int64
	Volume                                *Loudness
	NeedsDetails                          bool
}

const (
	rememberedTrackLimit  = 20000
	rememberedAlbumLimit  = 10000
	rememberedArtistLimit = 5000
	registrationBatch     = 256
)

type mediaLRU[T any] struct {
	limit   int
	entries map[int64]*list.Element
	order   list.List
}

type mediaEntry[T any] struct {
	id    int64
	value T
}

func (c *mediaLRU[T]) put(id int64, value T) {
	if c.entries == nil {
		c.entries = make(map[int64]*list.Element)
	}
	if elem := c.entries[id]; elem != nil {
		elem.Value.(*mediaEntry[T]).value = value
		c.order.MoveToFront(elem)
		return
	}
	if c.order.Len() == c.limit {
		elem := c.order.Back()
		entry := elem.Value.(*mediaEntry[T])
		delete(c.entries, entry.id)
		*entry = mediaEntry[T]{id, value}
		c.entries[id] = elem
		c.order.MoveToFront(elem)
		return
	}
	c.entries[id] = c.order.PushFront(&mediaEntry[T]{id, value})
}

func (c *mediaLRU[T]) get(id int64) (T, bool) {
	if elem := c.entries[id]; elem != nil {
		c.order.MoveToFront(elem)
		return elem.Value.(*mediaEntry[T]).value, true
	}
	var zero T
	return zero, false
}

type registry struct {
	sync.Mutex
	tracks         mediaLRU[rememberedTrack]
	artists        mediaLRU[Artist]
	albums         mediaLRU[Album]
	ownedMu        sync.RWMutex
	ownedPlaylists map[int64]string
}

var mediaRegistry = &registry{
	tracks:         mediaLRU[rememberedTrack]{limit: rememberedTrackLimit},
	artists:        mediaLRU[Artist]{limit: rememberedArtistLimit},
	albums:         mediaLRU[Album]{limit: rememberedAlbumLimit},
	ownedPlaylists: make(map[int64]string),
}

// RememberOwnedPlaylist routes the account's private lists through QQ's owner API.
func RememberOwnedPlaylist(id int64) {
	s := sessionSnapshot()
	if id <= 0 || s.MusicID == "" {
		return
	}
	mediaRegistry.ownedMu.Lock()
	mediaRegistry.ownedPlaylists[id] = s.MusicID
	mediaRegistry.ownedMu.Unlock()
}
func isOwnedPlaylist(id int64) bool {
	s := sessionSnapshot()
	if s.MusicKey == "" || s.EncryptUin == "" {
		return false
	}
	mediaRegistry.ownedMu.RLock()
	defer mediaRegistry.ownedMu.RUnlock()
	return mediaRegistry.ownedPlaylists[id] == s.MusicID
}

// RememberTracks restores QQ's MID values alongside the numeric IDs used by the player.
func RememberTracks(tracks []Track) {
	for batch := range slices.Chunk(tracks, registrationBatch) {
		rememberTracks(batch)
	}
}

func rememberTracks(tracks []Track) {
	mediaRegistry.Lock()
	defer mediaRegistry.Unlock()
	for _, t := range tracks {
		if t.ID > 0 && t.MID != "" {
			mediaRegistry.tracks.put(t.ID, rememberedTrack{
				MID: t.MID, MediaMID: t.MediaMID, Name: t.Name, Artists: t.Artists, Album: t.Album,
				Duration: t.Duration, Size128: t.Size128, Size320: t.Size320,
				SizeHiRes: t.SizeHiRes, SizeFLAC: t.SizeFLAC, Volume: t.Volume, NeedsDetails: t.NeedsDetails,
			})
		}
		if t.Album.ID > 0 && t.Album.MID != "" {
			mediaRegistry.albums.put(t.Album.ID, t.Album)
		}
		for _, a := range t.Artists {
			if a.ID > 0 && a.MID != "" {
				mediaRegistry.artists.put(a.ID, a)
			}
		}
	}
}

// RememberAlbums restores QQ's album and artist MIDs when loading cached album lists.
func RememberAlbums(albums []AlbumProfile) {
	for batch := range slices.Chunk(albums, registrationBatch) {
		rememberAlbums(batch)
	}
}

func rememberAlbums(albums []AlbumProfile) {
	mediaRegistry.Lock()
	defer mediaRegistry.Unlock()
	for _, al := range albums {
		if al.ID > 0 && al.MID != "" {
			mediaRegistry.albums.put(al.ID, al.Album)
		}
		for _, a := range al.Artists {
			if a.ID > 0 && a.MID != "" {
				mediaRegistry.artists.put(a.ID, a)
			}
		}
	}
}

// knownTrack returns the subset of Track fields remembered for playback
// resolution and sparse search completion, omitting fields such as Fee,
// Privilege, and Alias.
func knownTrack(id int64) (Track, bool) {
	mediaRegistry.Lock()
	t, ok := mediaRegistry.tracks.get(id)
	mediaRegistry.Unlock()
	if !ok {
		return Track{}, false
	}
	return Track{
		ID: id, MID: t.MID, MediaMID: t.MediaMID, Name: t.Name, Artists: t.Artists, Album: t.Album,
		Duration: t.Duration, Size128: t.Size128, Size320: t.Size320,
		SizeHiRes: t.SizeHiRes, SizeFLAC: t.SizeFLAC, Volume: t.Volume, NeedsDetails: t.NeedsDetails,
	}, true
}
func artistMID(id int64) string {
	return knownArtist(id).MID
}
func knownArtist(id int64) Artist {
	mediaRegistry.Lock()
	defer mediaRegistry.Unlock()
	a, _ := mediaRegistry.artists.get(id)
	return a
}
func albumMID(id int64) string {
	mediaRegistry.Lock()
	defer mediaRegistry.Unlock()
	a, _ := mediaRegistry.albums.get(id)
	return a.MID
}

type ProtocolError struct {
	GlobalCode int
	Code       int
	Module     string
	Method     string
	Data       map[string]any
}

func (e *ProtocolError) Error() string {
	return fmt.Sprintf("qqmusic: %s/%s: gateway=%d code=%d", e.Module, e.Method, e.GlobalCode, e.Code)
}

func rpc(module, method string, param any, out any) error {
	return rpcWithComm(module, method, param, out, nil, nil)
}
func rpcWithComm(module, method string, param any, out any, comm map[string]any, headers map[string]string) error {
	return rpcWithCommContext(context.Background(), module, method, param, out, comm, headers)
}

func rpcWithCommContext(ctx context.Context, module, method string, param any, out any, comm map[string]any, headers map[string]string) error {
	s := sessionSnapshot()
	if comm == nil {
		var err error
		s, err = activeSessionContext(ctx)
		if err != nil {
			return err
		}
	}
	return rpcWithSession(ctx, s, module, method, param, out, comm, headers)
}

func rpcWithSession(ctx context.Context, s Session, module, method string, param any, out any, comm map[string]any, headers map[string]string) error {
	if comm == nil {
		comm = map[string]any{"ct": 24, "cv": 0}
		if s.MusicKey != "" {
			comm = authenticatedComm(s)
		}
	}
	b, err := json.Marshal(map[string]any{"comm": comm, "req_0": map[string]any{"module": module, "method": method, "param": param}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, musicuURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Referer", "https://y.qq.com/")
	if s.MusicKey != "" {
		req.Header.Set("Cookie", "uin="+s.MusicID+"; qqmusic_uin="+s.MusicID+"; qm_keyst="+s.MusicKey+"; qqmusic_key="+s.MusicKey)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	b, err = readHTTP(req)
	if err != nil {
		return err
	}
	var body struct {
		Code json.RawMessage `json:"code"`
		Req  *struct {
			Code    json.RawMessage `json:"code"`
			Subcode json.RawMessage `json:"subcode"`
			Data    json.RawMessage `json:"data"`
		} `json:"req_0"`
	}
	if err = json.Unmarshal(b, &body); err != nil {
		return fmt.Errorf("qqmusic: malformed RPC response: %w", err)
	}
	if !hasRaw(body.Code) || body.Req == nil || !hasRaw(body.Req.Code) {
		return fmt.Errorf("qqmusic: missing RPC status")
	}
	gateway, ok := parseNumber(body.Code)
	if !ok {
		return fmt.Errorf("qqmusic: invalid RPC status")
	}
	code, ok := parseNumber(body.Req.Code)
	if !ok {
		return fmt.Errorf("qqmusic: invalid RPC status")
	}
	var subcode int64
	if hasRaw(body.Req.Subcode) {
		subcode, ok = parseNumber(body.Req.Subcode)
		if !ok {
			return fmt.Errorf("qqmusic: invalid RPC status")
		}
	}
	if gateway != 0 || code != 0 || subcode != 0 {
		if code == 0 {
			code = subcode
		}
		var data map[string]any
		if len(body.Req.Data) > 0 {
			_ = json.Unmarshal(body.Req.Data, &data)
		}
		return &ProtocolError{GlobalCode: int(gateway), Code: int(code), Module: module, Method: method, Data: data}
	}
	if out == nil {
		return nil
	}
	if len(body.Req.Data) == 0 {
		return fmt.Errorf("qqmusic: missing RPC data")
	}
	return json.Unmarshal(body.Req.Data, out)
}

func readHTTP(req *http.Request) ([]byte, error) {
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("qqmusic: HTTP %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 32<<20))
}

var jsonpPattern = regexp.MustCompile(`(?s)^\w+\((.*)\);?\s*$`)

func cgi(path string, q url.Values, out any) error {
	return cgiContext(context.Background(), path, q, out)
}

func cgiContext(ctx context.Context, path string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("format", "json")
	q.Set("outCharset", "utf-8")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://c.y.qq.com"+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", UserAgent)
	s, err := activeSessionContext(ctx)
	if err != nil {
		return err
	}
	if s.MusicKey != "" {
		req.Header.Set("Cookie", "uin="+s.MusicID+"; qqmusic_uin="+s.MusicID+"; qm_keyst="+s.MusicKey+"; qqmusic_key="+s.MusicKey)
	}
	b, err := readHTTP(req)
	if err != nil {
		return err
	}
	if !utf8.Valid(b) {
		b, err = simplifiedchinese.GB18030.NewDecoder().Bytes(b)
		if err != nil {
			return err
		}
	}
	b = bytes.TrimSpace(b)
	if match := jsonpPattern.FindSubmatch(b); match != nil {
		b = match[1]
	}
	var status object
	if err = json.Unmarshal(b, &status); err != nil {
		return err
	}
	rawCode, ok := status["code"]
	if !ok || !hasRaw(rawCode) {
		return fmt.Errorf("qqmusic: missing CGI status")
	}
	code, ok := parseNumber(rawCode)
	if !ok {
		return fmt.Errorf("qqmusic: invalid CGI status")
	}
	var subcode int64
	if raw, ok := status["subcode"]; ok && hasRaw(raw) {
		subcode, ok = parseNumber(raw)
		if !ok {
			return fmt.Errorf("qqmusic: invalid CGI status")
		}
	}
	if code != 0 || subcode != 0 {
		if code == 0 {
			code = subcode
		}
		return &ProtocolError{GlobalCode: 0, Code: int(code), Module: "cgi", Method: path}
	}
	return json.Unmarshal(b, out)
}

func Fetch(rawURL string) ([]byte, error) {
	return FetchContext(context.Background(), rawURL)
}

// FetchContext requests an asset with the caller's cancellation scope.
func FetchContext(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	return readHTTP(req)
}

var imageSizeBuckets = [...]struct {
	max    int
	suffix string
}{
	{90, "R90x90M000"},
	{120, "R120x120M000"},
	{150, "R150x150M000"},
	{180, "R180x180M000"},
	{300, "R300x300M000"},
	{500, "R500x500M000"},
	{800, "R800x800M000"},
}

func Sized(pic string, n int) string {
	if pic == "" {
		return ""
	}
	if strings.HasPrefix(pic, "local-embedded://") || strings.HasPrefix(pic, "local-file://") {
		return pic
	}
	// QQ serves fixed thumbnail sizes; arbitrary UI sizes such as 96 or 600
	// return 404. Round up to retain detail, capped at the largest supported size.
	want := "R800x800M000"
	for _, b := range imageSizeBuckets {
		if n <= b.max {
			want = b.suffix
			break
		}
	}
	s := pic
	if strings.Contains(s, "http://") {
		s = strings.Replace(s, "http://", "https://", 1)
	}
	// Artist, album and song artwork use T001, T002 and T062 respectively.
	var out strings.Builder
	scan, copied := 0, 0
	for {
		idx := strings.Index(s[scan:], "T0")
		if idx < 0 {
			break
		}
		i := scan + idx
		if i+5 >= len(s) || (s[i+2:i+4] != "01" && s[i+2:i+4] != "02" && s[i+2:i+4] != "62") || s[i+4] != 'R' {
			scan = i + 2
			continue
		}
		j := i + 5
		d1 := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == d1 || j >= len(s) || s[j] != 'x' {
			scan = i + 4
			continue
		}
		j++
		d2 := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == d2 || j+4 > len(s) || s[j:j+4] != "M000" {
			scan = i + 4
			continue
		}
		end := j + 4
		if s[i+4:end] == want {
			scan = end
			continue
		}
		if out.Len() == 0 {
			out.Grow(len(s) + 8)
		}
		out.WriteString(s[copied : i+4])
		out.WriteString(want)
		scan, copied = end, end
	}
	if out.Len() == 0 {
		return s
	}
	out.WriteString(s[copied:])
	return out.String()
}
func albumCover(mid string) string {
	if mid == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T002R500x500M000" + mid + ".jpg?max_age=2592000"
}

// Cover returns the portrait used by artist detail and Smartbox.
func (ar Artist) Cover() string { return artistCover(ar.MID) }

func artistCover(mid string) string {
	if mid == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T001R500x500M000" + mid + ".jpg?max_age=2592000"
}

type object map[string]json.RawMessage

var nullRaw = []byte("null")

func hasRaw(raw json.RawMessage) bool {
	return len(raw) > 0 && !bytes.Equal(raw, nullRaw)
}

func obj(raw json.RawMessage) object {
	if !hasRaw(raw) {
		return nil
	}
	var o object
	_ = json.Unmarshal(raw, &o)
	return o
}
func text(o object, keys ...string) string {
	for _, k := range keys {
		raw := o[k]
		if !hasRaw(raw) {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			return s
		}
	}
	return ""
}
func number(o object, keys ...string) int64 {
	for _, k := range keys {
		if n, ok := parseNumber(o[k]); ok {
			return n
		}
	}
	return 0
}

func rawNumber(values ...json.RawMessage) int64 {
	for _, raw := range values {
		if n, ok := parseNumber(raw); ok {
			return n
		}
	}
	return 0
}

func parseNumber(raw json.RawMessage) (int64, bool) {
	if !hasRaw(raw) {
		return 0, false
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return i, true
		}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}
func objects(o object, keys ...string) []object {
	for _, k := range keys {
		raw := o[k]
		if !hasRaw(raw) {
			continue
		}
		var out []object
		if json.Unmarshal(raw, &out) == nil && out != nil {
			return out
		}
	}
	return nil
}
func parseArtist(o object) Artist {
	return Artist{ID: number(o, "id", "singerid", "singer_id", "singerID"), MID: text(o, "mid", "singermid", "singer_mid", "singerMid", "singerMID"), Name: text(o, "name", "singername", "singer_name", "singerName")}
}
func convertArtist(o object) Artist {
	a := parseArtist(o)
	if a.ID > 0 && a.MID != "" {
		mediaRegistry.Lock()
		mediaRegistry.artists.put(a.ID, a)
		mediaRegistry.Unlock()
	}
	return a
}
func parseAlbum(o object) Album {
	a := Album{ID: number(o, "id", "albumid", "albumID", "album_id"), MID: text(o, "mid", "albummid", "albumMID", "albumMid", "album_mid"), Name: text(o, "name", "title", "albumname", "albumName", "album_name")}
	a.PicURL = albumCover(a.MID)
	return a
}
func convertAlbum(o object) Album {
	a := parseAlbum(o)
	if a.ID > 0 && a.MID != "" {
		mediaRegistry.Lock()
		mediaRegistry.albums.put(a.ID, a)
		mediaRegistry.Unlock()
	}
	return a
}
func convertTrack(o object) Track {
	t := parseTrack(o)
	RememberTracks([]Track{t})
	return t
}

// parseTrack decodes a song without replacing the playback registry entry.
func parseTrack(o object) Track {
	if nested := obj(o["musicData"]); nested != nil {
		o = nested
	}
	if nested := obj(o["songInfo"]); nested != nil {
		o = nested
	}
	if nested := obj(o["track_info"]); nested != nil {
		o = nested
	}
	t := Track{ID: number(o, "id", "songid", "songId"), MID: text(o, "mid", "songmid", "songMid"), Name: text(o, "title", "name", "songname", "songName"), Duration: number(o, "interval") * 1000}
	pay := obj(o["pay"])
	payPlay := number(pay, "pay_play", "payplay") == 1
	payDown := number(pay, "pay_down", "paydownload") == 1
	timeFree := number(pay, "time_free", "timefree") == 1
	action := obj(o["action"])
	sw, hasSwitch := parseNumber(action["switch"])
	const (
		actionSwitchPlayMask = 1<<1 | 1<<2 | 1<<3 | 1<<17 // play_lq, play_hq, play_sq, play_5_1
		actionSwitchTryMask  = 1 << 14                    // try
	)
	actionPlay := hasSwitch && sw > 0 && sw&actionSwitchPlayMask != 0
	actionTry := hasSwitch && sw > 0 && sw&actionSwitchTryMask != 0
	t.PaidPlay = payPlay && !timeFree && !actionPlay
	t.Unavailable = hasSwitch && sw > 0 && pay != nil && !actionPlay && !actionTry && !payPlay && !payDown
	if raw := o["volume"]; hasRaw(raw) {
		var volume *Loudness
		if json.Unmarshal(raw, &volume) == nil && volume != nil && volume.Peak >= 0 {
			t.Volume = volume
		}
	}
	for _, a := range objects(o, "singer", "singers") {
		t.Artists = append(t.Artists, parseArtist(a))
	}
	album := obj(o["album"])
	t.Album = parseAlbum(album)
	if t.Album.ID == 0 && t.Album.MID == "" {
		t.Album = Album{ID: number(o, "albumid", "album_id"), MID: text(o, "albummid", "album_mid"), Name: text(o, "albumname", "album_name")}
		t.Album.PicURL = albumCover(t.Album.MID)
	}
	// QQ stores the recording's own picture MID separately from its song MID.
	var vs [2]string
	if raw := o["vs"]; len(raw) > 0 && json.Unmarshal(raw, &vs) == nil && vs[1] != "" {
		t.Album.PicURL = "https://y.gtimg.cn/music/photo_new/T062R500x500M000" + vs[1] + ".jpg?max_age=2592000"
	} else if t.Album.PicURL == "" {
		t.Album.PicURL = albumCover(text(album, "pmid"))
	}
	file := obj(o["file"])
	t.MediaMID = text(file, "media_mid")
	t.Size128 = number(file, "size_128mp3")
	t.Size320 = number(file, "size_320mp3")
	t.SizeFLAC = number(file, "size_flac")
	t.SizeHiRes = number(file, "size_hires")
	if t.Size128 == 0 {
		t.Size128 = number(o, "size128")
	}
	if t.Size320 == 0 {
		t.Size320 = number(o, "size320")
	}
	if t.SizeFLAC == 0 {
		t.SizeFLAC = number(o, "sizeflac")
	}
	if t.MediaMID == "" {
		t.MediaMID = text(o, "strMediaMid", "media_mid")
	}
	return t
}
func convertTracks(entries []object) []Track {
	tracks := make([]Track, 0, len(entries))
	for _, o := range entries {
		t := parseTrack(o)
		if t.ID > 0 && t.MID != "" {
			tracks = append(tracks, t)
		}
	}
	if len(tracks) > 0 {
		RememberTracks(tracks)
	}
	return tracks
}
