package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const (
	downloadsVersion       = 2
	downloadsDirName       = "downloads"
	downloadsLyricsDirName = "lyrics"
	defaultIndexSaveDelay  = 800 * time.Millisecond
)

type savedLyrics struct {
	LRC         string `json:"lrc,omitempty"`
	Translation string `json:"translation,omitempty"`
	Timed       string `json:"timed,omitempty"`
}

func (s savedLyrics) empty() bool {
	return s.LRC == "" && s.Translation == "" && s.Timed == ""
}

func writeSavedLyrics(path string, lyrics savedLyrics) error {
	return writeJSONAtomic(path, lyrics)
}

func readSavedLyrics(path string) (savedLyrics, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return savedLyrics{}, err
	}
	var lyrics savedLyrics
	if err := json.Unmarshal(b, &lyrics); err != nil {
		return savedLyrics{}, err
	}
	return lyrics, nil
}

type downloadedTrack struct {
	Track        qqmusic.Track `json:"track"`
	Quality      string        `json:"quality"`
	FilePath     string        `json:"filePath"`
	Size         int64         `json:"size"`
	DownloadedAt time.Time     `json:"downloadedAt"`
	Format       string        `json:"format"`
	Ext          string        `json:"ext"`

	CoverPath    string            `json:"coverPath,omitempty"`
	CoverURL     string            `json:"coverUrl,omitempty"`
	LyricsPath   string            `json:"lyricsPath,omitempty"`
	LyricsSaved  bool              `json:"lyricsSaved,omitempty"`
	Loudness     *qqmusic.Loudness `json:"loudness,omitempty"`
	legacyLyrics *savedLyrics
}

type downloadsIndex struct {
	Version   int               `json:"version"`
	Downloads []downloadedTrack `json:"downloads"`
}

type legacyDownloadedTrack struct {
	downloadedTrack
	LyricsLRC   string `json:"lyricsLrc,omitempty"`
	LyricsTrans string `json:"lyricsTrans,omitempty"`
	LyricsTimed string `json:"lyricsTimed,omitempty"`
}

type legacyDownloadsIndex struct {
	Version   int                     `json:"version"`
	Downloads []legacyDownloadedTrack `json:"downloads"`
}

// downloadManager owns manually downloaded audio and its index. Its map is
// shared with the player's offline lookup goroutine.
type downloadManager struct {
	mu            sync.RWMutex
	dir           string
	indexPath     string
	entries       []downloadedTrack
	byID          map[int64]int
	byCoverURL    map[string]int
	byCoverKey    map[string]int
	byCoverURLAll map[string][]int
	byCoverKeyAll map[string][]int
	active        map[int64]bool

	saveDelay   time.Duration
	saveTimer   *time.Timer
	dirty       bool
	indexWrites atomic.Int64
}

func newDownloadManager(dir string) *downloadManager {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	m := &downloadManager{
		dir:           dir,
		indexPath:     filepath.Join(dir, "downloads.json"),
		byID:          map[int64]int{},
		byCoverURL:    map[string]int{},
		byCoverKey:    map[string]int{},
		byCoverURLAll: map[string][]int{},
		byCoverKeyAll: map[string][]int{},
		active:        map[int64]bool{},
		saveDelay:     defaultIndexSaveDelay,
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
	var index legacyDownloadsIndex
	if json.Unmarshal(b, &index) != nil {
		return
	}
	if index.Version < 0 || index.Version > downloadsVersion {
		return
	}
	entries := make([]downloadedTrack, len(index.Downloads))
	pending := make(map[int64]savedLyrics)
	for i, legacy := range index.Downloads {
		entries[i] = legacy.downloadedTrack
		lyrics := savedLyrics{LRC: legacy.LyricsLRC, Translation: legacy.LyricsTrans, Timed: legacy.LyricsTimed}
		if !lyrics.empty() {
			entries[i].legacyLyrics = &lyrics
			if _, exists := pending[entries[i].Track.ID]; !exists {
				pending[entries[i].Track.ID] = lyrics
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = entries
	changed := m.reconcileLocked()
	migrationFailed := false
	if index.Version < downloadsVersion {
		for i := range m.entries {
			entry := &m.entries[i]
			lyrics, ok := pending[entry.Track.ID]
			if !ok {
				if entry.LyricsSaved {
					entry.LyricsSaved = false
					changed = true
				}
				entry.LyricsPath = ""
				continue
			}
			path := downloadLyricsPath(m.dir, entry.Track.ID)
			if err := writeSavedLyrics(path, lyrics); err != nil {
				migrationFailed = true
				continue
			}
			entry.LyricsPath = path
			entry.LyricsSaved = true
			changed = true
		}
		m.rebuildIndexLocked()
	}
	if index.Version < downloadsVersion && migrationFailed {
		for i := range m.entries {
			entry := &m.entries[i]
			if entry.legacyLyrics == nil {
				continue
			}
			m.removeLyricsLocked(entry.LyricsPath)
			entry.LyricsPath = ""
			entry.LyricsSaved = false
		}
		m.rebuildIndexLocked()
		return
	}
	for i := range m.entries {
		m.entries[i].legacyLyrics = nil
	}
	if index.Version != downloadsVersion || changed {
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
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		realDir, dirErr := filepath.EvalSymlinks(m.dir)
		if dirErr == nil && !pathWithinDirectory(realDir, realPath) {
			return "", false
		}
	}
	return abs, true
}

func pathWithinDirectory(dir, path string) bool {
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
		path = strings.ToLower(path)
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func downloadLyricsPath(dir string, id int64) string {
	return filepath.Join(dir, downloadsLyricsDirName, strconv.FormatInt(id, 10)+".json")
}

func (m *downloadManager) insideLyricsDir(path string) (string, bool) {
	abs, ok := m.inside(path)
	if !ok {
		return "", false
	}
	lyricsDir := filepath.Join(m.dir, downloadsLyricsDirName)
	rel, err := filepath.Rel(lyricsDir, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", false
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		realDir, dirErr := filepath.EvalSymlinks(lyricsDir)
		if dirErr == nil && !pathWithinDirectory(realDir, realPath) {
			return "", false
		}
	}
	return abs, true
}

func regularNonEmptyFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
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

func (m *downloadManager) cleanLyricsLocked(e *downloadedTrack) bool {
	changed := false
	if e.LyricsPath == "" {
		if e.LyricsSaved {
			e.LyricsSaved = false
			changed = true
		}
		return changed
	}
	path, ok := m.insideLyricsDir(e.LyricsPath)
	if !ok || !regularNonEmptyFile(path) {
		e.LyricsPath = ""
		e.LyricsSaved = false
		return true
	}
	if path != e.LyricsPath {
		e.LyricsPath = path
		changed = true
	}
	if !e.LyricsSaved {
		e.LyricsSaved = true
		changed = true
	}
	return changed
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
		a.LyricsPath == b.LyricsPath &&
		a.LyricsSaved == b.LyricsSaved &&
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
		m.rebuildIndexLocked()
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
		if m.cleanLyricsLocked(&clean) {
			changed = true
		}
		if !sameDownloadedTrack(clean, entry) {
			changed = true
		}
		out = append(out, clean)
	}
	if changed {
		m.entries = out
	}
	m.rebuildIndexLocked()
	return changed
}

func (m *downloadManager) rebuildIndexLocked() {
	m.byID = make(map[int64]int, len(m.entries))
	m.byCoverURL = make(map[string]int)
	m.byCoverKey = make(map[string]int)
	m.byCoverURLAll = make(map[string][]int)
	m.byCoverKeyAll = make(map[string][]int)
	for i, entry := range m.entries {
		m.byID[entry.Track.ID] = i
		if entry.CoverPath == "" {
			continue
		}
		coverURL := entry.CoverURL
		if coverURL == "" {
			coverURL = entry.Track.Album.PicURL
		}
		if coverURL == "" {
			continue
		}
		if _, exists := m.byCoverURL[coverURL]; !exists {
			m.byCoverURL[coverURL] = i
		}
		m.byCoverURLAll[coverURL] = append(m.byCoverURLAll[coverURL], i)
		if key := coverURLKey(coverURL); key != "" {
			if _, exists := m.byCoverKey[key]; !exists {
				m.byCoverKey[key] = i
			}
			m.byCoverKeyAll[key] = append(m.byCoverKeyAll[key], i)
		}
	}
}

func (m *downloadManager) persistLocked() error {
	entries := m.entries
	if entries == nil {
		entries = []downloadedTrack{}
	}
	var value any = downloadsIndex{Version: downloadsVersion, Downloads: entries}
	for _, entry := range entries {
		if entry.legacyLyrics == nil {
			continue
		}
		legacy := make([]legacyDownloadedTrack, len(entries))
		for i, current := range entries {
			legacy[i].downloadedTrack = current
			if current.legacyLyrics != nil {
				legacy[i].LyricsLRC = current.legacyLyrics.LRC
				legacy[i].LyricsTrans = current.legacyLyrics.Translation
				legacy[i].LyricsTimed = current.legacyLyrics.Timed
			}
			legacy[i].LyricsPath = ""
			legacy[i].LyricsSaved = false
		}
		value = legacyDownloadsIndex{Version: 1, Downloads: legacy}
		break
	}
	err := writeJSONAtomic(m.indexPath, value)
	if err == nil {
		m.indexWrites.Add(1)
	}
	return err
}

func (m *downloadManager) stopSaveTimerLocked() {
	if m.saveTimer != nil {
		m.saveTimer.Stop()
		m.saveTimer = nil
	}
}

func (m *downloadManager) saveLocked() error {
	m.stopSaveTimerLocked()
	err := m.persistLocked()
	if err == nil {
		m.dirty = false
	} else {
		m.dirty = true
	}
	return err
}

func (m *downloadManager) armSaveTimerLocked() {
	if m.saveTimer != nil {
		return
	}
	delay := m.saveDelay
	if delay <= 0 {
		delay = defaultIndexSaveDelay
	}
	m.saveTimer = time.AfterFunc(delay, func() {
		_ = m.Flush()
	})
}

func (m *downloadManager) ScheduleSave() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dirty = true
	m.armSaveTimerLocked()
}

func (m *downloadManager) Flush() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopSaveTimerLocked()
	if !m.dirty {
		return nil
	}
	err := m.persistLocked()
	if err == nil {
		m.dirty = false
	}
	return err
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
	i, ok := m.byID[id]
	if !ok {
		return downloadedTrack{}, false
	}
	clean, ok := m.cleanLocked(m.entries[i])
	return clean, ok
}

func (m *downloadManager) Lookup(id int64) (string, bool) {
	entry, ok := m.Get(id)
	if !ok {
		return "", false
	}
	return entry.FilePath, true
}

func (m *downloadManager) LookupCoverByID(id int64) ([]byte, bool) {
	m.mu.RLock()
	i, ok := m.byID[id]
	if !ok {
		m.mu.RUnlock()
		return nil, false
	}
	entry := m.entries[i]
	m.mu.RUnlock()
	clean, ok := m.cleanLocked(entry)
	if !ok || clean.CoverPath == "" {
		return nil, false
	}
	path, ok := m.inside(clean.CoverPath)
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
	indices := append([]int(nil), m.byCoverURLAll[url]...)
	if key != "" {
		indices = append(indices, m.byCoverKeyAll[key]...)
	}
	paths := make([]string, 0, len(indices))
	seen := make(map[string]bool, len(indices))
	for _, i := range indices {
		if i < 0 || i >= len(m.entries) {
			continue
		}
		candidate := m.entries[i].CoverPath
		if candidate != "" && !seen[candidate] {
			seen[candidate] = true
			paths = append(paths, candidate)
		}
	}
	m.mu.RUnlock()
	for _, candidate := range paths {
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
	m.mu.RLock()
	i, ok := m.byID[id]
	if !ok {
		m.mu.RUnlock()
		return "", "", "", false
	}
	entry := m.entries[i]
	m.mu.RUnlock()
	if entry.legacyLyrics != nil {
		lyrics := *entry.legacyLyrics
		return lyrics.LRC, lyrics.Translation, lyrics.Timed, true
	}
	if !entry.LyricsSaved || entry.LyricsPath == "" {
		m.clearLyricsMetadata(id, entry.LyricsPath)
		return "", "", "", false
	}
	path, ok := m.insideLyricsDir(entry.LyricsPath)
	if !ok {
		m.clearLyricsMetadata(id, entry.LyricsPath)
		return "", "", "", false
	}
	lyrics, err := readSavedLyrics(path)
	if err != nil {
		m.clearLyricsMetadata(id, entry.LyricsPath)
		return "", "", "", false
	}
	return lyrics.LRC, lyrics.Translation, lyrics.Timed, true
}

func (m *downloadManager) LookupLoudness(id int64) (qqmusic.Loudness, bool) {
	m.mu.RLock()
	i, ok := m.byID[id]
	if !ok {
		m.mu.RUnlock()
		return qqmusic.Loudness{}, false
	}
	loudness := m.entries[i].Loudness
	m.mu.RUnlock()
	if loudness == nil {
		return qqmusic.Loudness{}, false
	}
	return *loudness, true
}

func (m *downloadManager) removeCoverLocked(coverPath string) {
	if coverPath == "" {
		return
	}
	if path, ok := m.inside(coverPath); ok {
		_ = os.Remove(path)
	}
}

func (m *downloadManager) removeLyricsLocked(lyricsPath string) {
	if lyricsPath == "" {
		return
	}
	if path, ok := m.insideLyricsDir(lyricsPath); ok {
		_ = os.Remove(path)
	}
}

func (m *downloadManager) clearLyricsMetadata(id int64, path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.byID[id]
	if !ok {
		return
	}
	entry := &m.entries[i]
	if path != "" && entry.LyricsPath != path {
		return
	}
	if entry.LyricsPath == "" && !entry.LyricsSaved {
		return
	}
	entry.LyricsPath = ""
	entry.LyricsSaved = false
	_ = m.saveLocked()
}

func (m *downloadManager) Put(entry downloadedTrack) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	clean, ok := m.cleanLocked(entry)
	if !ok {
		return errors.New("app: downloaded audio is missing or invalid")
	}
	m.cleanLyricsLocked(&clean)
	var oldPath, oldCoverPath, oldLyricsPath string
	oldIndex := -1
	out := make([]downloadedTrack, 0, len(m.entries)+1)
	out = append(out, clean)
	if i, exists := m.byID[clean.Track.ID]; exists {
		oldIndex = i
		existing := m.entries[i]
		if clean.legacyLyrics == nil && existing.legacyLyrics != nil && existing.FilePath == clean.FilePath {
			clean.legacyLyrics = existing.legacyLyrics
			out[0] = clean
		}
		if existing.FilePath != clean.FilePath {
			oldPath = existing.FilePath
		}
		if existing.CoverPath != clean.CoverPath {
			oldCoverPath = existing.CoverPath
		}
		if existing.LyricsPath != clean.LyricsPath {
			oldLyricsPath = existing.LyricsPath
		}
	}
	for i, existing := range m.entries {
		if i == oldIndex {
			continue
		}
		out = append(out, existing)
	}
	m.entries = out
	m.rebuildIndexLocked()
	err := m.saveLocked()
	if err == nil {
		if oldPath != "" {
			_ = os.Remove(oldPath)
		}
		m.removeCoverLocked(oldCoverPath)
		m.removeLyricsLocked(oldLyricsPath)
	}
	return err
}

func (m *downloadManager) Remove(id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.byID[id]
	if !ok {
		return false, nil
	}
	entry := m.entries[i]
	m.entries = slices.Delete(m.entries, i, i+1)
	m.rebuildIndexLocked()
	if err := m.saveLocked(); err != nil {
		restored := make([]downloadedTrack, 0, len(m.entries)+1)
		restored = append(restored, m.entries[:i]...)
		restored = append(restored, entry)
		restored = append(restored, m.entries[i:]...)
		m.entries = restored
		m.rebuildIndexLocked()
		return true, err
	}
	if err := os.Remove(entry.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return true, err
	}
	m.removeCoverLocked(entry.CoverPath)
	m.removeLyricsLocked(entry.LyricsPath)
	return true, nil
}

func (m *downloadManager) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries := m.entries
	m.entries = nil
	m.rebuildIndexLocked()
	if err := m.saveLocked(); err != nil {
		m.entries = entries
		m.rebuildIndexLocked()
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if err := os.Remove(entry.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
		m.removeCoverLocked(entry.CoverPath)
		m.removeLyricsLocked(entry.LyricsPath)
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

func (a *app) flushLocalStores() {
	if a.localMusic != nil {
		_ = a.localMusic.Flush()
	}
	if a.downloads != nil {
		_ = a.downloads.Flush()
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
		path := downloadLyricsPath(dir, tr.ID)
		if err := writeSavedLyrics(path, savedLyrics{LRC: lrc, Translation: trans, Timed: timed}); err == nil {
			entry.LyricsPath = path
			entry.LyricsSaved = true
		}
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
