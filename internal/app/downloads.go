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
	return e, true
}

func sameDownloadedTrack(a, b downloadedTrack) bool {
	return a.Track.ID == b.Track.ID &&
		a.Quality == b.Quality &&
		a.FilePath == b.FilePath &&
		a.Size == b.Size &&
		a.DownloadedAt.Equal(b.DownloadedAt) &&
		a.Format == b.Format &&
		a.Ext == b.Ext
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

func (m *downloadManager) Put(entry downloadedTrack) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	clean, ok := m.cleanLocked(entry)
	if !ok {
		return errors.New("app: downloaded audio is missing or invalid")
	}
	var oldPath string
	out := make([]downloadedTrack, 0, len(m.entries)+1)
	out = append(out, clean)
	for _, existing := range m.entries {
		if existing.Track.ID == clean.Track.ID {
			if existing.FilePath != clean.FilePath {
				oldPath = existing.FilePath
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
		}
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
		a.pl.LocalLyrics = a.localTrackLyrics
	}
}

func (a *app) downloadedPath(id int64) (string, bool) {
	if a.downloads == nil {
		return "", false
	}
	return a.downloads.Lookup(id)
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
	resolveDownloadURL = qqmusic.SongURLContext
	downloadAudio      = player.DownloadFile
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
	if _, err := tmp.Write(b); err != nil {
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
