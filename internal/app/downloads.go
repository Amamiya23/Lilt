package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const (
	downloadsVersion = 1
	downloadsDirName = "downloads"
)

type downloadedTrack struct {
	Track        qqmusic.Track `json:"track"`
	Quality      string        `json:"quality"`
	FilePath     string        `json:"filePath"`
	Size         int64         `json:"size"`
	DownloadedAt time.Time     `json:"downloadedAt"`
	Format       string        `json:"format"`
	Ext          string        `json:"ext"`

	CoverPath   string            `json:"coverPath,omitempty"`
	CoverURL    string            `json:"coverUrl,omitempty"`
	LyricsSaved bool              `json:"lyricsSaved,omitempty"`
	LyricsLRC   string            `json:"lyricsLrc,omitempty"`
	LyricsTrans string            `json:"lyricsTrans,omitempty"`
	LyricsTimed string            `json:"lyricsTimed,omitempty"`
	Loudness    *qqmusic.Loudness `json:"loudness,omitempty"`
}

type downloadsIndex struct {
	Version   int               `json:"version"`
	Downloads []downloadedTrack `json:"downloads"`
}

// downloadManager owns manually downloaded audio and its index. Its map is
// shared with the player's offline lookup goroutine.
type downloadManager struct {
	mu        sync.RWMutex
	dir       string
	indexPath string
	entries   []downloadedTrack
	active    map[int64]bool
}

func newDownloadManager(dir string) *downloadManager {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	m := &downloadManager{
		dir:       dir,
		indexPath: filepath.Join(dir, "downloads.json"),
		active:    map[int64]bool{},
	}
	m.load()
	return m
}

func (m *downloadManager) Directory() string { return m.dir }

func (m *downloadManager) load() {
	b, err := os.ReadFile(m.indexPath)
	if err != nil {
		return
	}
	var index downloadsIndex
	if json.Unmarshal(b, &index) != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = index.Downloads
	if m.reconcileLocked() {
		_ = m.saveLocked()
	}
}

func (m *downloadManager) inside(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.dir, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(m.dir, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return abs, true
}

func (m *downloadManager) cleanLocked(e downloadedTrack) (downloadedTrack, bool) {
	if e.Track.ID <= 0 {
		return downloadedTrack{}, false
	}
	path, ok := m.inside(e.FilePath)
	if !ok {
		path, ok = m.inside(filepath.Base(e.FilePath))
	}
	if !ok {
		return downloadedTrack{}, false
	}
	ext := strings.ToLower(filepath.Ext(path))
	format := strings.TrimPrefix(ext, ".")
	if format != "mp3" && format != "flac" {
		return downloadedTrack{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return downloadedTrack{}, false
	}
	e.FilePath = path
	e.Size = info.Size()
	e.Format = format
	e.Ext = ext
	if e.CoverPath != "" {
		coverPath, ok := m.inside(e.CoverPath)
		if !ok {
			e.CoverPath = ""
		} else if cover, err := os.Stat(coverPath); err != nil || !cover.Mode().IsRegular() || cover.Size() <= 0 {
			e.CoverPath = ""
		} else {
			e.CoverPath = coverPath
		}
	}
	return e, true
}

func sameDownloadedTrack(a, b downloadedTrack) bool {
	return a.Track.ID == b.Track.ID &&
		a.Quality == b.Quality &&
		a.FilePath == b.FilePath &&
		a.Size == b.Size &&
		a.DownloadedAt.Equal(b.DownloadedAt) &&
		a.Format == b.Format &&
		a.Ext == b.Ext &&
		a.CoverPath == b.CoverPath &&
		a.CoverURL == b.CoverURL &&
		a.LyricsSaved == b.LyricsSaved &&
		a.LyricsLRC == b.LyricsLRC &&
		a.LyricsTrans == b.LyricsTrans &&
		a.LyricsTimed == b.LyricsTimed &&
		sameLoudness(a.Loudness, b.Loudness)
}

func sameLoudness(a, b *qqmusic.Loudness) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (m *downloadManager) reconcileLocked() bool {
	if len(m.entries) == 0 {
		return false
	}
	out := make([]downloadedTrack, 0, len(m.entries))
	seen := make(map[int64]bool, len(m.entries))
	changed := false
	for _, entry := range m.entries {
		clean, ok := m.cleanLocked(entry)
		if !ok || seen[clean.Track.ID] {
			changed = true
			continue
		}
		seen[clean.Track.ID] = true
		if !sameDownloadedTrack(clean, entry) {
			changed = true
		}
		out = append(out, clean)
	}
	if changed {
		m.entries = out
	}
	return changed
}

func (m *downloadManager) saveLocked() error {
	entries := m.entries
	if entries == nil {
		entries = []downloadedTrack{}
	}
	return writeJSONAtomic(m.indexPath, downloadsIndex{Version: downloadsVersion, Downloads: entries})
}

func (m *downloadManager) List() []downloadedTrack {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reconcileLocked() {
		_ = m.saveLocked()
	}
	return append([]downloadedTrack(nil), m.entries...)
}

func (m *downloadManager) Get(id int64) (downloadedTrack, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, entry := range m.entries {
		if entry.Track.ID != id {
			continue
		}
		clean, ok := m.cleanLocked(entry)
		return clean, ok
	}
	return downloadedTrack{}, false
}

func (m *downloadManager) Lookup(id int64) (string, bool) {
	entry, ok := m.Get(id)
	if !ok {
		return "", false
	}
	return entry.FilePath, true
}

func (m *downloadManager) LookupCoverByID(id int64) ([]byte, bool) {
	entry, ok := m.Get(id)
	if !ok || entry.CoverPath == "" {
		return nil, false
	}
	path, ok := m.inside(entry.CoverPath)
	if !ok {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func (m *downloadManager) LookupCoverByURL(url string) ([]byte, bool) {
	if m == nil || url == "" {
		return nil, false
	}
	key := coverURLKey(url)
	m.mu.RLock()
	var exact, variant string
	for _, entry := range m.entries {
		if entry.CoverPath == "" {
			continue
		}
		entryURL := entry.CoverURL
		if entryURL == "" {
			entryURL = entry.Track.Album.PicURL
		}
		if entryURL == "" {
			continue
		}
		if exact == "" && entryURL == url {
			exact = entry.CoverPath
		}
		if variant == "" && key != "" && coverURLKey(entryURL) == key {
			variant = entry.CoverPath
		}
		if exact != "" && variant != "" {
			break
		}
	}
	m.mu.RUnlock()
	for _, candidate := range [2]string{exact, variant} {
		if candidate == "" {
			continue
		}
		path, ok := m.inside(candidate)
		if !ok {
			continue
		}
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return data, true
		}
	}
	return nil, false
}

func (m *downloadManager) LookupLyrics(id int64) (lrc, trans, timed string, ok bool) {
	entry, ok := m.Get(id)
	if !ok || !entry.LyricsSaved {
		return "", "", "", false
	}
	return entry.LyricsLRC, entry.LyricsTrans, entry.LyricsTimed, true
}

func (m *downloadManager) LookupLoudness(id int64) (qqmusic.Loudness, bool) {
	entry, ok := m.Get(id)
	if !ok || entry.Loudness == nil {
		return qqmusic.Loudness{}, false
	}
	return *entry.Loudness, true
}

func (m *downloadManager) removeCoverLocked(coverPath string) {
	if coverPath == "" {
		return
	}
	if path, ok := m.inside(coverPath); ok {
		_ = os.Remove(path)
	}
}

func (m *downloadManager) Put(entry downloadedTrack) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	clean, ok := m.cleanLocked(entry)
	if !ok {
		return errors.New("app: downloaded audio is missing or invalid")
	}
	var oldPath, oldCoverPath string
	out := make([]downloadedTrack, 0, len(m.entries)+1)
	out = append(out, clean)
	for _, existing := range m.entries {
		if existing.Track.ID == clean.Track.ID {
			if existing.FilePath != clean.FilePath {
				oldPath = existing.FilePath
			}
			if existing.CoverPath != clean.CoverPath {
				oldCoverPath = existing.CoverPath
			}
			continue
		}
		out = append(out, existing)
	}
	m.entries = out
	err := m.saveLocked()
	if oldPath != "" {
		_ = os.Remove(oldPath)
	}
	m.removeCoverLocked(oldCoverPath)
	return err
}

func (m *downloadManager) Remove(id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, entry := range m.entries {
		if entry.Track.ID != id {
			continue
		}
		if err := os.Remove(entry.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		m.removeCoverLocked(entry.CoverPath)
		m.entries = slices.Delete(m.entries, i, i+1)
		return true, m.saveLocked()
	}
	return false, nil
}

func (m *downloadManager) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	remaining := make([]downloadedTrack, 0, len(m.entries))
	var firstErr error
	for _, entry := range m.entries {
		if err := os.Remove(entry.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			remaining = append(remaining, entry)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		m.removeCoverLocked(entry.CoverPath)
	}
	m.entries = remaining
	if err := m.saveLocked(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func (m *downloadManager) start(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active[id] {
		return false
	}
	m.active[id] = true
	return true
}

func (m *downloadManager) finish(id int64) {
	m.mu.Lock()
	delete(m.active, id)
	m.mu.Unlock()
}

func (m *downloadManager) Downloading(id int64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active[id]
}

func (a *app) initLocalLibrary() {
	base, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return
	}
	a.downloads = newDownloadManager(filepath.Join(base, downloadsDirName))
	a.localMusic = newLocalMusicLibrary(filepath.Join(base, localMusicIndexName))
	a.cachedTracks = newCachedTrackStore(filepath.Join(base, "cached-tracks.json"))
	if a.downloads != nil {
		entries := a.downloads.List()
		tracks := make([]qqmusic.Track, len(entries))
		for i := range entries {
			tracks[i] = entries[i].Track
		}
		qqmusic.RememberTracks(tracks)
	}
	if a.pl != nil {
		if a.pl.Cache != nil {
			a.pl.Cache.OnKeep = a.cachedSongKept
		}
		a.pl.Offline = a.offlinePath
		a.pl.OfflineCover = a.offlineTrackCover
		a.pl.OfflineLyrics = a.offlineTrackLyrics
		a.pl.OfflineLoudness = a.offlineTrackLoudness
		a.pl.LocalLyrics = a.localTrackLyrics
	}
	if a.art != nil {
		a.art.offlineCover = a.offlineCoverURL
	}
}

func (a *app) downloadedPath(id int64) (string, bool) {
	if a.downloads == nil {
		return "", false
	}
	return a.downloads.Lookup(id)
}

func (a *app) offlineTrackCover(t qqmusic.Track) ([]byte, bool) {
	if a.downloads == nil || t.ID <= 0 {
		return nil, false
	}
	return a.downloads.LookupCoverByID(t.ID)
}

func (a *app) offlineTrackLyrics(id int64) (lrc, trans, timed string, ok bool) {
	if a.downloads == nil || id <= 0 {
		return "", "", "", false
	}
	return a.downloads.LookupLyrics(id)
}

func (a *app) offlineTrackLoudness(id int64) (qqmusic.Loudness, bool) {
	if a.downloads == nil || id <= 0 {
		return qqmusic.Loudness{}, false
	}
	return a.downloads.LookupLoudness(id)
}

func (a *app) offlineCoverURL(url string) ([]byte, bool) {
	if a.downloads == nil || url == "" {
		return nil, false
	}
	return a.downloads.LookupCoverByURL(url)
}

func (a *app) downloadedTrack(id int64) (downloadedTrack, bool) {
	if a.downloads == nil {
		return downloadedTrack{}, false
	}
	return a.downloads.Get(id)
}

func (a *app) isDownloading(id int64) bool {
	return a.downloads != nil && a.downloads.Downloading(id)
}

var (
	resolveDownloadURL    = qqmusic.SongURLContext
	downloadAudio         = player.DownloadFile
	fetchDownloadCover    = qqmusic.FetchContext
	fetchDownloadLyrics   = qqmusic.LyricsContext
	fetchDownloadLoudness = qqmusic.SongLoudnessContext
)

func downloadQuality(level string) string {
	if slices.Contains(qqmusic.Levels, level) {
		return level
	}
	return "exhigh"
}

// downloadTrack saves tr into the persistent downloads directory, preferring
// a complete file already held by the playback cache.
func (a *app) downloadTrack(tr qqmusic.Track) {
	if a.downloads == nil || tr.ID <= 0 {
		return
	}
	if _, ok := a.downloadedTrack(tr.ID); ok {
		return
	}
	if !a.downloads.start(tr.ID) {
		return
	}
	a.toast = "开始下载"
	a.refreshView()

	quality := downloadQuality(a.settings.Quality)
	dir := a.downloads.Directory()
	var cache *player.Cache
	if a.pl != nil {
		cache = a.pl.Cache
	}
	track := tr
	go func() {
		entry, err := fetchDownload(context.Background(), dir, cache, track, quality)
		a.post(func() {
			a.downloads.finish(tr.ID)
			if err == nil {
				err = a.downloads.Put(entry)
			}
			if err != nil {
				a.toast = "下载失败"
			} else {
				a.toast = "下载完成"
			}
			a.refreshView()
		})
	}()
}

func fetchDownload(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, quality string) (downloadedTrack, error) {
	entry, err := obtainDownloadAudio(ctx, dir, cache, tr, quality)
	if err != nil {
		return downloadedTrack{}, err
	}
	saveDownloadCompanions(ctx, dir, cache, tr, &entry)
	return entry, nil
}

func obtainDownloadAudio(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, quality string) (downloadedTrack, error) {
	if cache != nil {
		if song, f, ok := cache.OpenSong(tr.ID, quality); ok {
			defer f.Close()
			return saveCachedDownload(dir, tr, song, f)
		}
	}
	st, err := resolveDownloadURL(ctx, tr.ID, quality)
	if err != nil {
		return downloadedTrack{}, err
	}
	return saveStreamDownload(ctx, dir, tr, quality, st)
}

// saveDownloadCompanions keeps the cover, lyrics and loudness beside the
// audio so a downloaded track plays without the playback cache or network.
// Each asset is best effort and never fails the audio download.
func saveDownloadCompanions(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, entry *downloadedTrack) {
	coverURL := qqmusic.Sized(tr.Album.PicURL, 600)
	if coverURL != "" {
		var cover []byte
		var ok bool
		if cache != nil {
			cover, ok = cache.LookupCover(coverURL)
		}
		if !ok {
			cover, _ = fetchDownloadCover(ctx, coverURL)
		}
		if len(cover) > 0 {
			if path, err := saveDownloadCover(dir, tr.ID, cover); err == nil {
				entry.CoverPath = path
				entry.CoverURL = coverURL
			}
		}
	}

	var lrc, trans, timed string
	lyricsSaved := false
	if cache != nil {
		if cached, ok := cache.LookupLyrics(tr.ID); ok {
			lrc, trans, timed = cached.LRC, cached.Translation, cached.Timed
			lyricsSaved = true
		}
	}
	if !lyricsSaved {
		if gotLRC, gotTrans, gotTimed, err := fetchDownloadLyrics(ctx, tr.ID); err == nil {
			lrc, trans, timed = gotLRC, gotTrans, gotTimed
			lyricsSaved = true
		}
	}
	if lyricsSaved {
		entry.LyricsSaved = true
		entry.LyricsLRC = lrc
		entry.LyricsTrans = trans
		entry.LyricsTimed = timed
	}

	if tr.Volume != nil {
		v := *tr.Volume
		entry.Loudness = &v
	} else if v, err := fetchDownloadLoudness(ctx, tr); err == nil {
		entry.Loudness = &v
	}
}

func saveDownloadCover(dir string, id int64, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("app: download cover is empty")
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-cover.img", id))
	if err := writeFileAtomic(path, data); err != nil {
		return "", err
	}
	return path, nil
}

func saveCachedDownload(dir string, tr qqmusic.Track, song player.CachedSong, src *os.File) (downloadedTrack, error) {
	quality := song.Stream.Level
	if !slices.Contains(qqmusic.Levels, quality) {
		quality = "exhigh"
	}
	format := strings.ToLower(song.Stream.Type)
	if format != "mp3" && format != "flac" {
		format = "mp3"
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%s.%s", tr.ID, quality, format))
	if err := copyFileAtomic(src, path, dir, song.Size); err != nil {
		return downloadedTrack{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return downloadedTrack{}, err
	}
	return downloadedTrack{
		Track:        tr,
		Quality:      quality,
		FilePath:     path,
		Size:         info.Size(),
		DownloadedAt: time.Now(),
		Format:       format,
		Ext:          "." + format,
	}, nil
}

func saveStreamDownload(ctx context.Context, dir string, tr qqmusic.Track, requested string, st *qqmusic.Stream) (downloadedTrack, error) {
	if st == nil {
		return downloadedTrack{}, errors.New("app: download has no stream")
	}
	quality := st.Level
	if !slices.Contains(qqmusic.Levels, quality) {
		quality = downloadQuality(requested)
	}
	format := strings.ToLower(st.Type)
	if format != "mp3" && format != "flac" {
		format = "mp3"
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%s.%s", tr.ID, quality, format))
	if err := downloadAudio(ctx, st, path); err != nil {
		return downloadedTrack{}, err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || st.Size > 0 && info.Size() != st.Size {
		if err == nil {
			err = errors.New("app: downloaded audio is incomplete")
		}
		return downloadedTrack{}, err
	}
	return downloadedTrack{
		Track:        tr,
		Quality:      quality,
		FilePath:     path,
		Size:         info.Size(),
		DownloadedAt: time.Now(),
		Format:       format,
		Ext:          "." + format,
	}, nil
}

func copyFileAtomic(src io.Reader, path, dir string, want int64) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	n, err := io.Copy(tmp, src)
	if err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if n <= 0 || want > 0 && n != want {
		return errors.New("app: copied audio is incomplete")
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeJSONAtomic(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// coverURLKey identifies a QQ cover independently of its resizable
// R<w>x<h>M000 segment and cache-busting query, so playlist thumbnails,
// Now Playing and system media controls all find a downloaded cover.
func coverURLKey(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "http://") {
		s = "https://" + s[len("http://"):]
	}
	var out strings.Builder
	scan, copied := 0, 0
	found := false
	for {
		idx := strings.Index(s[scan:], "T00")
		if idx < 0 {
			break
		}
		i := scan + idx
		if i+5 >= len(s) || s[i+3] < '0' || s[i+3] > '9' || s[i+4] != 'R' {
			scan = i + 3
			continue
		}
		j := i + 5
		first := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == first || j >= len(s) || s[j] != 'x' {
			scan = i + 4
			continue
		}
		j++
		second := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == second || j+4 > len(s) || s[j:j+4] != "M000" {
			scan = i + 4
			continue
		}
		end := j + 4
		if !found {
			out.Grow(len(s))
			found = true
		}
		out.WriteString(s[copied : i+4])
		out.WriteString("R0x0M000")
		scan, copied = end, end
	}
	if !found {
		return s
	}
	out.WriteString(s[copied:])
	key := out.String()
	if i := strings.IndexAny(key, "?#"); i >= 0 {
		key = key[:i]
	}
	return key
}

func (a *app) removeDownload(id int64) {
	if a.downloads == nil {
		return
	}
	removed, err := a.downloads.Remove(id)
	if err != nil {
		a.toast = "删除失败"
	} else if removed {
		a.toast = "已删除下载"
	}
	a.refreshView()
}

func (a *app) clearDownloads() {
	if a.downloads == nil {
		return
	}
	if err := a.downloads.Clear(); err != nil {
		a.toast = "删除失败"
	}
	a.refreshView()
}

// songDownloadAction describes the download entry in a song menu.
func (a *app) songDownloadAction(tr *qqmusic.Track) (label string, disabled bool, run func()) {
	if tr == nil || tr.ID <= 0 {
		return "下载歌曲", true, nil
	}
	switch {
	case a.isDownloading(tr.ID):
		return "正在下载…", true, nil
	case a.downloads != nil:
		if _, ok := a.downloadedTrack(tr.ID); ok {
			return "删除下载", false, func() { a.removeDownload(tr.ID) }
		}
	}
	if tr.Playable() || a.isCached(tr.ID) {
		return "下载歌曲", false, func() { a.downloadTrack(*tr) }
	}
	return "下载歌曲", true, nil
}
