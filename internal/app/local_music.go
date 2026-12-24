package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/egoist/mygo"

	"lilt/internal/localmusic"
	"lilt/internal/qqmusic"
)

const (
	localMusicVersion       = 2
	localMusicIndexName     = "local_music.json"
	localMusicLyricsDirName = "local_music_lyrics"
	localMatchWorkers       = 2
)

type localMusicEntry struct {
	Track            qqmusic.Track `json:"track"`
	FilePath         string        `json:"filePath"`
	Size             int64         `json:"size"`
	ModTime          time.Time     `json:"modTime"`
	Format           string        `json:"format"`
	ImportedAt       time.Time     `json:"importedAt"`
	HasEmbeddedCover bool          `json:"hasEmbeddedCover"`
	SidecarCoverPath string        `json:"sidecarCoverPath,omitempty"`
	HasLocalLyrics   bool          `json:"hasLocalLyrics"`
	MatchAttempted   bool          `json:"matchAttempted"`
	MatchedSongID    int64         `json:"matchedSongID,omitempty"`
	MatchedCoverURL  string        `json:"matchedCoverURL,omitempty"`
	LyricsPath       string        `json:"lyricsPath,omitempty"`
	LyricsSaved      bool          `json:"lyricsSaved,omitempty"`
	legacyLyrics     *savedLyrics
}

type localMusicIndex struct {
	Version int               `json:"version"`
	Folders []string          `json:"folders"`
	Tracks  []localMusicEntry `json:"tracks"`
}

type legacyLocalMusicEntry struct {
	localMusicEntry
	MatchedLRC   string `json:"matchedLRC,omitempty"`
	MatchedTrans string `json:"matchedTrans,omitempty"`
	MatchedTimed string `json:"matchedTimed,omitempty"`
}

type legacyLocalMusicIndex struct {
	Version int                     `json:"version"`
	Folders []string                `json:"folders"`
	Tracks  []legacyLocalMusicEntry `json:"tracks"`
}

type localMusicLibrary struct {
	mu        sync.RWMutex
	indexPath string
	folders   []string
	entries   []localMusicEntry
	byID      map[int64]int

	saveDelay   time.Duration
	saveTimer   *time.Timer
	dirty       bool
	indexWrites atomic.Int64

	matchMu   sync.Mutex
	matching  map[int64]chan struct{}
	matchSlot chan struct{}
}

func newLocalMusicLibrary(indexPath string) *localMusicLibrary {
	if abs, err := filepath.Abs(indexPath); err == nil {
		indexPath = abs
	}
	m := &localMusicLibrary{
		indexPath: indexPath,
		byID:      map[int64]int{},
		saveDelay: defaultIndexSaveDelay,
		matching:  map[int64]chan struct{}{},
		matchSlot: make(chan struct{}, localMatchWorkers),
	}
	m.load()
	return m
}

func canonicalLocalPath(path string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", false
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	return filepath.Clean(absolute), true
}

func localFolderKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func normalizeLocalFolders(folders []string) ([]string, bool) {
	out := make([]string, 0, len(folders))
	seen := make(map[string]bool, len(folders))
	changed := false
	for _, folder := range folders {
		clean, ok := canonicalLocalPath(folder)
		if !ok {
			changed = true
			continue
		}
		key := localFolderKey(clean)
		if seen[key] {
			changed = true
			continue
		}
		seen[key] = true
		if clean != folder {
			changed = true
		}
		out = append(out, clean)
	}
	return out, changed
}

func hasLocalCover(entry localMusicEntry) bool {
	return entry.HasEmbeddedCover || entry.SidecarCoverPath != ""
}

func hasMatchedLyrics(entry localMusicEntry) bool {
	return entry.LyricsSaved && entry.LyricsPath != ""
}

func applyEntryCover(entry *localMusicEntry) {
	var pic string
	switch {
	case entry.HasEmbeddedCover && entry.FilePath != "":
		pic = localmusic.EmbeddedCoverURL(entry.FilePath)
	case entry.SidecarCoverPath != "":
		pic = localmusic.FileCoverURL(entry.SidecarCoverPath)
	case entry.MatchedCoverURL != "":
		pic = entry.MatchedCoverURL
	}
	entry.Track.Album.PicURL = pic
}

func cloneLocalMusicEntry(entry localMusicEntry) localMusicEntry {
	out := entry
	out.Track.Artists = slices.Clone(entry.Track.Artists)
	out.Track.Alias = slices.Clone(entry.Track.Alias)
	if entry.Track.Privilege != nil {
		privilege := *entry.Track.Privilege
		out.Track.Privilege = &privilege
	}
	if entry.Track.Volume != nil {
		volume := *entry.Track.Volume
		out.Track.Volume = &volume
	}
	return out
}

func reconcileLocalEntries(entries []localMusicEntry) ([]localMusicEntry, bool) {
	out := make([]localMusicEntry, 0, len(entries))
	seen := make(map[int64]bool, len(entries))
	changed := false
	for _, entry := range entries {
		path, ok := canonicalLocalPath(entry.FilePath)
		if !ok || !localmusic.Supported(path) {
			changed = true
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			changed = true
			continue
		}
		id := localmusic.TrackID(path)
		if seen[id] {
			changed = true
			continue
		}
		seen[id] = true
		if path != entry.FilePath || id != entry.Track.ID {
			changed = true
		}
		entry.FilePath = path
		entry.Track.ID = id
		if entry.Format == "" {
			entry.Format = strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
			changed = true
		}
		if sidecar, ok := canonicalLocalPath(entry.SidecarCoverPath); ok {
			if sidecar != entry.SidecarCoverPath {
				entry.SidecarCoverPath = sidecar
				changed = true
			}
		} else if entry.SidecarCoverPath != "" {
			entry.SidecarCoverPath = ""
			changed = true
		}
		before := entry.Track.Album.PicURL
		applyEntryCover(&entry)
		if before != entry.Track.Album.PicURL {
			changed = true
		}
		out = append(out, entry)
	}
	return out, changed
}

func (m *localMusicLibrary) lyricsDir() string {
	return filepath.Join(filepath.Dir(m.indexPath), localMusicLyricsDirName)
}

func (m *localMusicLibrary) lyricsPathForID(id int64) string {
	return filepath.Join(m.lyricsDir(), strconv.FormatUint(uint64(id), 16)+".json")
}

func (m *localMusicLibrary) insideLyricsDir(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	lyricsDir := m.lyricsDir()
	if !filepath.IsAbs(path) {
		path = filepath.Join(lyricsDir, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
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

func (m *localMusicLibrary) validateLyricsEntry(entry *localMusicEntry) bool {
	if entry.LyricsPath == "" {
		if entry.LyricsSaved {
			entry.LyricsSaved = false
			return true
		}
		return false
	}
	path, ok := m.insideLyricsDir(entry.LyricsPath)
	if !ok || !regularNonEmptyFile(path) {
		entry.LyricsPath = ""
		entry.LyricsSaved = false
		return true
	}
	changed := false
	if path != entry.LyricsPath {
		entry.LyricsPath = path
		changed = true
	}
	if !entry.LyricsSaved {
		entry.LyricsSaved = true
		changed = true
	}
	return changed
}

func (m *localMusicLibrary) load() {
	b, err := os.ReadFile(m.indexPath)
	if err != nil {
		return
	}
	var index legacyLocalMusicIndex
	if json.Unmarshal(b, &index) != nil || index.Version < 1 || index.Version > localMusicVersion {
		return
	}
	folders, foldersChanged := normalizeLocalFolders(index.Folders)
	rawEntries := make([]localMusicEntry, len(index.Tracks))
	pending := make(map[string]savedLyrics)
	for i, legacy := range index.Tracks {
		rawEntries[i] = legacy.localMusicEntry
		lyrics := savedLyrics{LRC: legacy.MatchedLRC, Translation: legacy.MatchedTrans, Timed: legacy.MatchedTimed}
		if !lyrics.empty() {
			rawEntries[i].legacyLyrics = &lyrics
			if path, ok := canonicalLocalPath(legacy.FilePath); ok {
				if _, exists := pending[path]; !exists {
					pending[path] = lyrics
				}
			}
		}
	}
	entries, entriesChanged := reconcileLocalEntries(rawEntries)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.folders, m.entries = folders, entries
	changed := foldersChanged || entriesChanged
	migrationFailed := false
	for i := range m.entries {
		entry := &m.entries[i]
		if index.Version < localMusicVersion {
			lyrics, ok := pending[entry.FilePath]
			if !ok {
				if entry.LyricsSaved {
					entry.LyricsSaved = false
					changed = true
				}
				entry.LyricsPath = ""
				continue
			}
			path := m.lyricsPathForID(entry.Track.ID)
			if err := writeSavedLyrics(path, lyrics); err != nil {
				migrationFailed = true
				continue
			}
			entry.LyricsPath = path
			entry.LyricsSaved = true
			changed = true
			continue
		}
		if m.validateLyricsEntry(entry) {
			changed = true
		}
	}
	m.rebuildIndexLocked()
	if index.Version < localMusicVersion && migrationFailed {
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
	if index.Version != localMusicVersion || changed {
		_ = m.saveLocked()
	}
}

func (m *localMusicLibrary) rebuildIndexLocked() {
	m.byID = make(map[int64]int, len(m.entries))
	for i := range m.entries {
		m.byID[m.entries[i].Track.ID] = i
	}
}

func (m *localMusicLibrary) persistLocked() error {
	folders := m.folders
	if folders == nil {
		folders = []string{}
	}
	tracks := m.entries
	if tracks == nil {
		tracks = []localMusicEntry{}
	}
	var value any = localMusicIndex{
		Version: localMusicVersion,
		Folders: folders,
		Tracks:  tracks,
	}
	for _, entry := range tracks {
		if entry.legacyLyrics == nil {
			continue
		}
		legacy := make([]legacyLocalMusicEntry, len(tracks))
		for i, current := range tracks {
			legacy[i].localMusicEntry = current
			if current.legacyLyrics != nil {
				legacy[i].MatchedLRC = current.legacyLyrics.LRC
				legacy[i].MatchedTrans = current.legacyLyrics.Translation
				legacy[i].MatchedTimed = current.legacyLyrics.Timed
			}
			legacy[i].LyricsPath = ""
			legacy[i].LyricsSaved = false
		}
		value = legacyLocalMusicIndex{Version: 1, Folders: folders, Tracks: legacy}
		break
	}
	err := writeJSONAtomic(m.indexPath, value)
	if err == nil {
		m.indexWrites.Add(1)
	}
	return err
}

func (m *localMusicLibrary) stopSaveTimerLocked() {
	if m.saveTimer != nil {
		m.saveTimer.Stop()
		m.saveTimer = nil
	}
}

func (m *localMusicLibrary) saveLocked() error {
	m.stopSaveTimerLocked()
	err := m.persistLocked()
	if err == nil {
		m.dirty = false
	} else {
		m.dirty = true
	}
	return err
}

func (m *localMusicLibrary) armSaveTimerLocked() {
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

func (m *localMusicLibrary) ScheduleSave() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dirty = true
	m.armSaveTimerLocked()
}

func (m *localMusicLibrary) Flush() error {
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

func (m *localMusicLibrary) List() []localMusicEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]localMusicEntry, len(m.entries))
	for i := range m.entries {
		out[i] = cloneLocalMusicEntry(m.entries[i])
	}
	return out
}

func (m *localMusicLibrary) Folders() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.folders)
}

func (m *localMusicLibrary) snapshotMap() map[int64]localMusicEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[int64]localMusicEntry, len(m.entries))
	for i := range m.entries {
		entry := cloneLocalMusicEntry(m.entries[i])
		out[entry.Track.ID] = entry
	}
	return out
}

func (m *localMusicLibrary) Get(id int64) (localMusicEntry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	i, ok := m.byID[id]
	if !ok {
		return localMusicEntry{}, false
	}
	return cloneLocalMusicEntry(m.entries[i]), true
}

func (m *localMusicLibrary) Has(id int64) bool {
	_, ok := m.Get(id)
	return ok
}

func (m *localMusicLibrary) Path(id int64) (string, bool) {
	entry, ok := m.Get(id)
	return entry.FilePath, ok
}

func (m *localMusicLibrary) CanScan() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.folders) > 0 || len(m.entries) > 0
}

func (m *localMusicLibrary) AddFolder(folder string) error {
	folder, ok := canonicalLocalPath(folder)
	if !ok {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := localFolderKey(folder)
	for _, existing := range m.folders {
		if localFolderKey(existing) == key {
			return nil
		}
	}
	m.folders = append(m.folders, folder)
	return m.saveLocked()
}

func (m *localMusicLibrary) MergeScanned(entries []localMusicEntry) (int, int, error) {
	if len(entries) == 0 {
		return 0, 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index := make(map[int64]int, len(m.byID)+len(entries))
	for id, i := range m.byID {
		index[id] = i
	}
	added, updated := 0, 0
	var replacedLyrics []string
	for _, entry := range entries {
		clean := cloneLocalMusicEntry(entry)
		m.validateLyricsEntry(&clean)
		if i, ok := index[entry.Track.ID]; ok {
			if clean.legacyLyrics == nil && m.entries[i].legacyLyrics != nil && m.entries[i].FilePath == clean.FilePath {
				clean.legacyLyrics = m.entries[i].legacyLyrics
			}
			if m.entries[i].LyricsPath != "" && m.entries[i].LyricsPath != clean.LyricsPath {
				replacedLyrics = append(replacedLyrics, m.entries[i].LyricsPath)
			}
			m.entries[i] = clean
			updated++
			continue
		}
		index[entry.Track.ID] = len(m.entries)
		m.entries = append(m.entries, clean)
		added++
	}
	m.rebuildIndexLocked()
	err := m.saveLocked()
	if err == nil {
		for _, path := range replacedLyrics {
			m.removeLyricsLocked(path)
		}
	}
	return added, updated, err
}

func (m *localMusicLibrary) ReplaceTracks(entries []localMusicEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	oldPaths := make(map[string]bool)
	oldEntries := make(map[int64]localMusicEntry, len(m.entries))
	for i := range m.entries {
		oldEntries[m.entries[i].Track.ID] = m.entries[i]
		if m.entries[i].LyricsPath != "" {
			oldPaths[m.entries[i].LyricsPath] = true
		}
	}
	next := make([]localMusicEntry, len(entries))
	for i := range entries {
		next[i] = cloneLocalMusicEntry(entries[i])
		m.validateLyricsEntry(&next[i])
		if next[i].legacyLyrics == nil {
			if old, ok := oldEntries[next[i].Track.ID]; ok && old.legacyLyrics != nil && old.FilePath == next[i].FilePath {
				next[i].legacyLyrics = old.legacyLyrics
			}
		}
		delete(oldPaths, next[i].LyricsPath)
	}
	m.entries = next
	m.rebuildIndexLocked()
	err := m.saveLocked()
	if err == nil {
		for path := range oldPaths {
			m.removeLyricsLocked(path)
		}
	}
	return err
}

func (m *localMusicLibrary) Remove(id int64) (bool, error) {
	n, err := m.RemoveMany([]int64{id})
	return n > 0, err
}

func (m *localMusicLibrary) RemoveMany(ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	idSet := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id != 0 {
			idSet[id] = true
		}
	}
	if len(idSet) == 0 {
		return 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.entries
	var lyricsPaths []string
	next := make([]localMusicEntry, 0, len(prev))
	removed := 0
	for _, entry := range prev {
		if idSet[entry.Track.ID] {
			if entry.LyricsPath != "" {
				lyricsPaths = append(lyricsPaths, entry.LyricsPath)
			}
			removed++
			continue
		}
		next = append(next, entry)
	}
	if removed == 0 {
		return 0, nil
	}
	m.entries = next
	m.rebuildIndexLocked()
	err := m.saveLocked()
	if err != nil {
		m.entries = prev
		m.rebuildIndexLocked()
		return 0, err
	}
	for _, path := range lyricsPaths {
		m.removeLyricsLocked(path)
	}
	return removed, nil
}

func (m *localMusicLibrary) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var lyricsPaths []string
	for i := range m.entries {
		if m.entries[i].LyricsPath != "" {
			lyricsPaths = append(lyricsPaths, m.entries[i].LyricsPath)
		}
	}
	m.folders = nil
	m.entries = nil
	m.rebuildIndexLocked()
	err := m.saveLocked()
	if err == nil {
		for _, path := range lyricsPaths {
			m.removeLyricsLocked(path)
		}
	}
	return err
}

func (m *localMusicLibrary) removeLyricsLocked(lyricsPath string) {
	if lyricsPath == "" {
		return
	}
	if path, ok := m.insideLyricsDir(lyricsPath); ok {
		_ = os.Remove(path)
	}
}

func (m *localMusicLibrary) clearLyricsMetadata(id int64, path string) {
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

func (m *localMusicLibrary) localMusicLyrics(id int64) (lrc, trans, timed string, ok bool) {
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

func (m *localMusicLibrary) LookupLyrics(id int64) (lrc, trans, timed string, ok bool) {
	return m.localMusicLyrics(id)
}

func entryNeedsOnlineMatch(entry localMusicEntry) bool {
	return strings.TrimSpace(entry.Track.Name) != "" &&
		!entry.MatchAttempted &&
		(!hasLocalCover(entry) || (!entry.HasLocalLyrics && !hasMatchedLyrics(entry)))
}

func (m *localMusicLibrary) EnrichmentIDs() []int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var ids []int64
	for _, entry := range m.entries {
		if entryNeedsOnlineMatch(entry) {
			ids = append(ids, entry.Track.ID)
		}
	}
	return ids
}

func (m *localMusicLibrary) beginMatch(id int64) (bool, <-chan struct{}) {
	m.matchMu.Lock()
	defer m.matchMu.Unlock()
	if m.matching == nil {
		m.matching = map[int64]chan struct{}{}
	}
	if done := m.matching[id]; done != nil {
		return false, done
	}
	done := make(chan struct{})
	m.matching[id] = done
	return true, done
}

func (m *localMusicLibrary) finishMatch(id int64) {
	m.matchMu.Lock()
	defer m.matchMu.Unlock()
	if done := m.matching[id]; done != nil {
		close(done)
		delete(m.matching, id)
	}
}

type localMatchUpdate struct {
	Attempted bool
	SongID    int64
	CoverURL  string
	LRC       string
	Trans     string
	Timed     string
}

func (m *localMusicLibrary) UpdateMatch(id int64, update localMatchUpdate) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.byID[id]
	if !ok {
		return false
	}
	entry := &m.entries[i]
	if update.Attempted {
		entry.MatchAttempted = true
	}
	if update.SongID != 0 {
		entry.MatchedSongID = update.SongID
	}
	if !hasLocalCover(*entry) && update.CoverURL != "" {
		entry.MatchedCoverURL = update.CoverURL
	}
	if !entry.HasLocalLyrics && (update.LRC != "" || update.Trans != "" || update.Timed != "") {
		path := m.lyricsPathForID(id)
		lyrics := savedLyrics{}
		if entry.LyricsSaved && entry.LyricsPath != "" {
			if existingPath, valid := m.insideLyricsDir(entry.LyricsPath); valid {
				if existing, err := readSavedLyrics(existingPath); err == nil {
					lyrics = existing
				}
			}
		}
		if update.LRC != "" {
			lyrics.LRC = update.LRC
		}
		if update.Trans != "" {
			lyrics.Translation = update.Trans
		}
		if update.Timed != "" {
			lyrics.Timed = update.Timed
		}
		if err := writeSavedLyrics(path, lyrics); err == nil {
			if entry.LyricsPath != "" && entry.LyricsPath != path {
				m.removeLyricsLocked(entry.LyricsPath)
			}
			entry.LyricsPath = path
			entry.LyricsSaved = true
			if entry.legacyLyrics != nil {
				legacy := lyrics
				entry.legacyLyrics = &legacy
			}
		}
	}
	applyEntryCover(entry)
	m.dirty = true
	m.armSaveTimerLocked()
	return true
}

func (m *localMusicLibrary) ResetMatch(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.byID[id]
	if !ok {
		return false
	}
	entry := &m.entries[i]
	lyricsPath := entry.LyricsPath
	entry.MatchAttempted = false
	entry.MatchedSongID = 0
	entry.MatchedCoverURL = ""
	entry.LyricsPath = ""
	entry.LyricsSaved = false
	applyEntryCover(entry)
	if err := m.saveLocked(); err == nil {
		m.removeLyricsLocked(lyricsPath)
	}
	return true
}

func localMusicEntryFromProbe(path string, meta localmusic.Metadata, importedAt, now time.Time) localMusicEntry {
	if importedAt.IsZero() {
		importedAt = now
	}
	artists := make([]qqmusic.Artist, len(meta.Artists))
	for i, name := range meta.Artists {
		artists[i] = qqmusic.Artist{Name: name}
	}
	entry := localMusicEntry{
		Track: qqmusic.Track{
			ID:       localmusic.TrackID(path),
			Name:     meta.Title,
			Artists:  artists,
			Album:    qqmusic.Album{Name: meta.Album},
			Duration: meta.DurationMs,
		},
		FilePath:         path,
		Size:             meta.Size,
		ModTime:          meta.ModTime,
		Format:           meta.Format,
		ImportedAt:       importedAt,
		HasEmbeddedCover: meta.HasEmbeddedCover,
		SidecarCoverPath: meta.SidecarCoverPath,
		HasLocalLyrics:   meta.EmbeddedLyrics != "" || localmusic.HasSidecarLyrics(path),
	}
	if sidecar, ok := canonicalLocalPath(entry.SidecarCoverPath); ok {
		entry.SidecarCoverPath = sidecar
	}
	applyEntryCover(&entry)
	return entry
}

type localScanResult struct {
	seen    map[int64]bool
	entries []localMusicEntry
}

func scanLocalPaths(paths []string, existing map[int64]localMusicEntry) localScanResult {
	result := localScanResult{seen: map[int64]bool{}}
	visited := map[int64]bool{}
	now := time.Now()
	for _, rawPath := range paths {
		path, ok := canonicalLocalPath(rawPath)
		if !ok || !localmusic.Supported(path) {
			continue
		}
		id := localmusic.TrackID(path)
		if visited[id] {
			continue
		}
		visited[id] = true
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			continue
		}
		old, hadOld := existing[id]
		if hadOld && old.FilePath == path && old.Size == info.Size() && old.ModTime.Equal(info.ModTime()) {
			result.seen[id] = true
			continue
		}
		meta, err := localmusic.Probe(path)
		if err != nil {
			if hadOld {
				result.seen[id] = true
			}
			continue
		}
		var importedAt time.Time
		if hadOld {
			importedAt = old.ImportedAt
			result.seen[id] = true
		}
		result.entries = append(result.entries, localMusicEntryFromProbe(path, meta, importedAt, now))
	}
	return result
}

func localAudioFilesInFolder(folder string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(folder, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !localmusic.Supported(path) {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	slices.Sort(paths)
	return paths, err
}

var (
	pickLocalAudio   = mygo.Dialog.Open
	searchLocalMatch = qqmusic.SearchContext
	lyricsLocalMatch = qqmusic.LyricsContext
	revealLocalFile  = revealInFileManager
)

func revealInFileManager(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", "/select,"+path).Start()
	case "darwin":
		return exec.Command("open", "-R", path).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

func (a *app) importLocalFiles() {
	if a.localMusic == nil || a.localScanning.Load() {
		return
	}
	paths, err := pickLocalAudio(mygo.OpenDialogOptions{
		Parent:      a.win,
		Title:       "导入本地音乐",
		ButtonLabel: "导入",
		Multiple:    true,
		Filters: []mygo.FileFilter{{
			Name:       "音频文件",
			Extensions: []string{"flac", "mp3", "wav"},
		}},
	})
	if err != nil {
		a.toast = "无法打开文件选择器"
		a.refreshView()
		return
	}
	if len(paths) == 0 || !a.localScanning.CompareAndSwap(false, true) {
		return
	}
	a.refreshView()
	go func() {
		result := scanLocalPaths(paths, a.localMusic.snapshotMap())
		added, _, err := a.localMusic.MergeScanned(result.entries)
		a.startLocalEnrichment()
		toast := "未发现新的本地音乐"
		if added > 0 {
			toast = fmt.Sprintf("已导入 %d 首本地音乐", added)
		}
		a.finishLocalScan(toast, err)
	}()
}

func (a *app) importLocalFolder() {
	if a.localMusic == nil || a.localScanning.Load() {
		return
	}
	paths, err := pickLocalAudio(mygo.OpenDialogOptions{
		Parent:      a.win,
		Title:       "导入本地音乐文件夹",
		ButtonLabel: "导入",
		Directory:   true,
	})
	if err != nil {
		a.toast = "无法打开文件夹选择器"
		a.refreshView()
		return
	}
	if len(paths) == 0 {
		return
	}
	folder, ok := canonicalLocalPath(paths[0])
	if !ok || !a.localScanning.CompareAndSwap(false, true) {
		return
	}
	_ = a.localMusic.AddFolder(folder)
	a.refreshView()
	go func() {
		files, walkErr := localAudioFilesInFolder(folder)
		result := scanLocalPaths(files, a.localMusic.snapshotMap())
		added, _, mergeErr := a.localMusic.MergeScanned(result.entries)
		if walkErr == nil {
			walkErr = mergeErr
		}
		a.startLocalEnrichment()
		toast := "未发现新的本地音乐"
		if added > 0 {
			toast = fmt.Sprintf("已导入 %d 首本地音乐", added)
		}
		a.finishLocalScan(toast, walkErr)
	}()
}

func (a *app) rescanLocalMusic() {
	if a.localMusic == nil || a.localScanning.Load() {
		return
	}
	if !a.localScanning.CompareAndSwap(false, true) {
		return
	}
	a.refreshView()
	go func() {
		folders := a.localMusic.Folders()
		existingList := a.localMusic.List()
		existing := make(map[int64]localMusicEntry, len(existingList))
		existingIDs := make(map[int64]bool, len(existingList))
		candidates := make([]string, 0, len(existingList))
		seenPaths := map[string]bool{}
		addCandidate := func(path string) {
			clean, ok := canonicalLocalPath(path)
			if !ok {
				return
			}
			key := localFolderKey(clean)
			if seenPaths[key] {
				return
			}
			seenPaths[key] = true
			candidates = append(candidates, clean)
		}
		for _, entry := range existingList {
			existing[entry.Track.ID] = entry
			existingIDs[entry.Track.ID] = true
			addCandidate(entry.FilePath)
		}
		var walkErr error
		for _, folder := range folders {
			files, err := localAudioFilesInFolder(folder)
			if err != nil && walkErr == nil {
				walkErr = err
			}
			for _, file := range files {
				addCandidate(file)
			}
		}
		result := scanLocalPaths(candidates, existing)
		replacements := make(map[int64]localMusicEntry, len(result.entries))
		for _, entry := range result.entries {
			replacements[entry.Track.ID] = entry
		}
		final := make([]localMusicEntry, 0, len(existingList)+len(result.entries))
		removed := 0
		for _, old := range existingList {
			if !result.seen[old.Track.ID] {
				removed++
				continue
			}
			if replacement, ok := replacements[old.Track.ID]; ok {
				final = append(final, replacement)
			} else {
				applyEntryCover(&old)
				final = append(final, old)
			}
		}
		added, updated := 0, 0
		for _, entry := range result.entries {
			if existingIDs[entry.Track.ID] {
				updated++
			} else {
				added++
				final = append(final, entry)
			}
		}
		replaceErr := a.localMusic.ReplaceTracks(final)
		if walkErr == nil {
			walkErr = replaceErr
		}
		a.startLocalEnrichment()
		toast := "未发现新的本地音乐"
		if added > 0 || updated > 0 || removed > 0 {
			toast = "本地音乐已更新"
		}
		a.finishLocalScan(toast, walkErr)
	}()
}

func (a *app) finishLocalScan(toast string, scanErr error) {
	if scanErr != nil {
		toast = "扫描本地音乐失败"
	}
	done := func() {
		a.localScanning.Store(false)
		a.toast = toast
	}
	if a.postFn != nil || a.win != nil {
		a.post(done)
		return
	}
	done()
}

func (a *app) removeLocalMusic(id int64) {
	if a.localMusic == nil {
		return
	}
	removed, err := a.localMusic.Remove(id)
	switch {
	case err != nil:
		a.toast = "移出列表失败"
	case removed:
		a.toast = "已从列表移除"
	}
	a.refreshView()
}

func (a *app) removeLocalMusicTracks(ids []int64) {
	if a.localMusic == nil || len(ids) == 0 {
		return
	}
	removed, err := a.localMusic.RemoveMany(ids)
	switch {
	case err != nil:
		a.toast = "移出列表失败"
	case removed > 0:
		a.toast = fmt.Sprintf("已从列表移除 %d 首", removed)
	}
	a.refreshView()
}

func (a *app) clearLocalMusic() {
	if a.localMusic == nil {
		return
	}
	if err := a.localMusic.Clear(); err != nil {
		a.toast = "清空失败"
	} else {
		a.toast = "已清空本地音乐"
	}
	a.refreshView()
}

func (a *app) rematchLocalTrack(id int64) {
	if a.localMusic == nil || !a.localMusic.ResetMatch(id) {
		return
	}
	a.toast = "正在重新匹配封面与歌词"
	a.refreshView()
	go func() {
		a.enrichLocalTrack(context.Background(), id, true, true)
	}()
}

func (a *app) startLocalEnrichment() {
	if a.localMusic == nil {
		return
	}
	ids := a.localMusic.EnrichmentIDs()
	if len(ids) == 0 {
		return
	}
	go func() {
		jobs := make(chan int64)
		var workers sync.WaitGroup
		workers.Add(min(localMatchWorkers, len(ids)))
		for range min(localMatchWorkers, len(ids)) {
			go func() {
				defer workers.Done()
				for id := range jobs {
					a.enrichLocalTrack(context.Background(), id, false, false)
				}
			}()
		}
		for _, id := range ids {
			jobs <- id
		}
		close(jobs)
		workers.Wait()
		_ = a.localMusic.Flush()
	}()
}

func (a *app) enrichLocalTrack(ctx context.Context, id int64, force, wait bool) bool {
	m := a.localMusic
	if m == nil {
		return false
	}
	started, done := m.beginMatch(id)
	if !started {
		if !wait {
			return false
		}
		select {
		case <-done:
		case <-ctx.Done():
			return false
		}
		if !force {
			return false
		}
		return a.enrichLocalTrack(ctx, id, force, false)
	}
	defer m.finishMatch(id)

	select {
	case m.matchSlot <- struct{}{}:
		defer func() { <-m.matchSlot }()
	case <-ctx.Done():
		return false
	}
	entry, ok := m.Get(id)
	if !ok {
		return false
	}
	if !force && !entryNeedsOnlineMatch(entry) {
		return false
	}
	query := localMatchQuery(entry.Track)
	if query == "" {
		m.UpdateMatch(id, localMatchUpdate{Attempted: true})
		a.post(func() { a.refreshView() })
		return false
	}
	candidates, err := searchLocalMatch(ctx, query, 8)
	if err != nil || ctx.Err() != nil {
		return false
	}
	update := localMatchUpdate{Attempted: true}
	candidate, found := bestLocalMatch(entry.Track, candidates)
	if found {
		update.SongID = candidate.ID
		if !hasLocalCover(entry) && entry.MatchedCoverURL == "" {
			update.CoverURL = candidate.Album.PicURL
		}
		if !entry.HasLocalLyrics && !hasMatchedLyrics(entry) && candidate.ID > 0 {
			lrc, trans, timed, lyricsErr := lyricsLocalMatch(ctx, candidate.ID)
			if lyricsErr == nil && ctx.Err() == nil {
				update.LRC, update.Trans, update.Timed = lrc, trans, timed
			}
		}
	}
	if ctx.Err() != nil {
		return false
	}
	if !m.UpdateMatch(id, update) {
		return false
	}
	a.post(func() { a.refreshView() })
	return found
}

func (a *app) localTrackLyrics(ctx context.Context, tr qqmusic.Track) (lrc, trans, timed string, ok bool) {
	if !isLocalTrack(tr) || a.localMusic == nil {
		return "", "", "", false
	}
	entry, exists := a.localMusic.Get(tr.ID)
	if !exists {
		return "", "", "", false
	}
	if localLRC, local := localmusic.LoadLocalLyrics(entry.FilePath); local {
		return localLRC, "", "", true
	}
	if lrc, trans, timed, ok := a.localMusic.localMusicLyrics(tr.ID); ok {
		return lrc, trans, timed, true
	}
	if entry.MatchAttempted {
		return "", "", "", false
	}
	a.enrichLocalTrack(ctx, tr.ID, false, true)
	if lrc, trans, timed, ok := a.localMusic.localMusicLyrics(tr.ID); ok {
		return lrc, trans, timed, true
	}
	return "", "", "", false
}

func (a *app) localMusicPath(id int64) (string, bool) {
	if a.localMusic == nil || id >= 0 {
		return "", false
	}
	return a.localMusic.Path(id)
}

func (a *app) offlinePath(id int64) (string, bool) {
	switch {
	case id < 0:
		return a.localMusicPath(id)
	case id > 0:
		return a.downloadedPath(id)
	default:
		return "", false
	}
}

func (a *app) localMusicCanScan() bool {
	return a.localMusic != nil && a.localMusic.CanScan()
}

func (a *app) importedLocalTracks() ([]localTrack, int64) {
	if a.localMusic == nil {
		return nil, 0
	}
	entries := a.localMusic.List()
	rows := make([]localTrack, 0, len(entries))
	var total int64
	for _, entry := range entries {
		total += entry.Size
		rows = append(rows, localTrack{
			Track:  entry.Track,
			Format: entry.Format,
			Size:   entry.Size,
		})
	}
	return rows, total
}

func localMatchQuery(tr qqmusic.Track) string {
	title := strings.TrimSpace(tr.Name)
	if title == "" {
		return ""
	}
	artist := ""
	for _, credit := range tr.Artists {
		name := strings.TrimSpace(credit.Name)
		if name == "" || isUnknownArtist(name) {
			continue
		}
		artist = name
		break
	}
	query := title
	if artist != "" {
		query += " " + artist
	}
	if len([]rune(query)) > 60 {
		query = title
	}
	if runes := []rune(query); len(runes) > 60 {
		query = string(runes[:60])
	}
	return strings.TrimSpace(query)
}

func isUnknownArtist(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name == "unknown" || name == "unknown artist" ||
		name == "未知" || name == "未知歌手" || name == "未知艺术家"
}

const localMatchThreshold = 62

func scoreLocalMatch(local, candidate qqmusic.Track) int {
	return localCandidateTitleScore(local, candidate) +
		localCandidateArtistScore(local, candidate) +
		localCandidateDurationScore(local.Duration, candidate.Duration)
}

func bestLocalMatch(local qqmusic.Track, candidates []qqmusic.Track) (qqmusic.Track, bool) {
	best := localMatchThreshold - 1
	bestIndex := -1
	bestDelta := int64(1<<63 - 1)
	for i, candidate := range candidates {
		if candidate.ID <= 0 {
			continue
		}
		score := scoreLocalMatch(local, candidate)
		if score < localMatchThreshold {
			continue
		}
		delta := durationDelta(local.Duration, candidate.Duration)
		if score > best || score == best && delta < bestDelta {
			best, bestIndex, bestDelta = score, i, delta
		}
	}
	if bestIndex < 0 {
		return qqmusic.Track{}, false
	}
	return candidates[bestIndex], true
}

func localCandidateTitleScore(local, candidate qqmusic.Track) int {
	want := normalizeMatchText(local.Name)
	if want == "" {
		return 0
	}
	names := make([]string, 0, len(candidate.Alias)+1)
	names = append(names, candidate.Name)
	names = append(names, candidate.Alias...)
	best := 0
	for _, name := range names {
		got := normalizeMatchText(name)
		if got == "" {
			continue
		}
		if got == want {
			return 45
		}
		if textContainsMatch(got, want) {
			best = max(best, 34)
			continue
		}
		if ratio := runeLCSRatio(got, want); ratio >= 0.55 {
			best = max(best, int(float64(30)*ratio))
		}
	}
	return best
}

func localCandidateArtistScore(local, candidate qqmusic.Track) int {
	want := normalizedArtistNames(local.Artists)
	if len(want) == 0 {
		return 0
	}
	got := normalizedArtistNames(candidate.Artists)
	if len(got) == 0 {
		return -20
	}
	best := 0
	for _, left := range want {
		for _, right := range got {
			if left == right {
				return 30
			}
			if len([]rune(left)) >= 2 && textContainsMatch(left, right) {
				best = max(best, 22)
			}
		}
	}
	if best == 0 {
		return -30
	}
	return best
}

func normalizedArtistNames(artists []qqmusic.Artist) []string {
	var names []string
	for _, artist := range artists {
		name := strings.TrimSpace(artist.Name)
		if name == "" || isUnknownArtist(name) {
			continue
		}
		if normalized := normalizeMatchText(name); normalized != "" {
			names = append(names, normalized)
		}
	}
	return names
}

func localCandidateDurationScore(localMs, candidateMs int64) int {
	if localMs <= 0 || candidateMs <= 0 {
		return 0
	}
	delta := durationDelta(localMs, candidateMs)
	switch {
	case delta <= 3000:
		return 30
	case delta <= 5000:
		return 24
	case delta <= 12000:
		return 8
	default:
		return -35
	}
}

func durationDelta(left, right int64) int64 {
	if left <= 0 || right <= 0 {
		return 1<<63 - 1
	}
	delta := left - right
	if delta < 0 {
		delta = -delta
	}
	return delta
}

func textContainsMatch(left, right string) bool {
	if len([]rune(left)) < 2 || len([]rune(right)) < 2 {
		return false
	}
	return strings.Contains(left, right) || strings.Contains(right, left)
}

func runeLCSRatio(left, right string) float64 {
	a, b := []rune(left), []rune(right)
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for _, x := range a {
		for j, y := range b {
			if x == y {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(prev[j+1], cur[j])
			}
		}
		prev, cur = cur, prev
	}
	return float64(prev[len(b)]) / float64(max(len(a), len(b)))
}

func normalizeMatchText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var out strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			out.WriteRune(r)
		}
	}
	return cjkVariants.Replace(out.String())
}

var cjkVariants = strings.NewReplacer(
	"陰", "阴", "陽", "阳", "時", "时", "間", "间", "問", "问",
	"開", "开", "關", "关", "門", "门", "風", "风", "雲", "云",
	"電", "电", "聲", "声", "樂", "乐", "聽", "听", "說", "说",
	"話", "话", "語", "语", "讀", "读", "書", "书", "寫", "写",
	"愛", "爱", "夢", "梦", "這", "这", "個", "个", "們", "们",
	"嗎", "吗", "為", "为", "與", "与", "裡", "里", "裏", "里",
	"見", "见", "過", "过", "還", "还", "來", "来", "後", "后",
	"從", "从", "對", "对", "於", "于", "無", "无", "長", "长",
	"會", "会", "學", "学", "國", "国", "歲", "岁", "際", "际",
	"東", "东", "車", "车", "馬", "马", "鳥", "鸟", "魚", "鱼",
	"龍", "龙", "鳳", "凤", "飛", "飞", "機", "机", "腦", "脑",
	"網", "网", "頁", "页", "團", "团", "園", "园", "遠", "远",
	"進", "进", "運", "运", "達", "达", "選", "选", "擇", "择",
	"邊", "边", "頭", "头", "臉", "脸", "願", "愿", "歡", "欢",
	"憂", "忧", "傷", "伤", "淚", "泪", "憶", "忆", "記", "记",
	"誰", "谁", "讓", "让", "請", "请", "謝", "谢", "認", "认",
	"識", "识", "覺", "觉", "親", "亲", "熱", "热", "燈", "灯",
	"煙", "烟", "蠟", "蜡", "藍", "蓝", "綠", "绿", "紅", "红",
	"黃", "黄", "銀", "银", "鐵", "铁", "錢", "钱", "鐘", "钟",
	"寶", "宝", "貴", "贵", "買", "买", "賣", "卖", "貨", "货",
	"質", "质", "輕", "轻", "難", "难", "雙", "双", "單", "单",
	"萬", "万", "億", "亿", "兩", "两", "幾", "几", "號", "号",
	"點", "点", "線", "线", "畫", "画", "圖", "图", "戀", "恋",
	"獨", "独", "處", "处", "場", "场", "報", "报", "紙", "纸",
	"筆", "笔", "題", "题", "響", "响", "廣", "广", "廠", "厂",
	"廳", "厅", "樓", "楼", "層", "层", "級", "级", "給", "给",
	"終", "终", "經", "经", "結", "结", "絕", "绝", "統", "统",
	"繼", "继", "續", "续", "練", "练", "習", "习", "課", "课",
	"測", "测", "試", "试", "驗", "验", "證", "证", "據", "据",
	"傳", "传", "遞", "递", "輸", "输", "轉", "转", "換", "换",
	"變", "变", "動", "动", "態", "态", "勢", "势", "勝", "胜",
	"負", "负", "戰", "战", "爭", "争", "擊", "击", "殺", "杀",
	"護", "护", "衛", "卫", "醫", "医", "藥", "药", "療", "疗",
	"復", "复", "興", "兴", "舉", "举", "辦", "办", "勞", "劳",
	"務", "务", "員", "员", "師", "师", "隊", "队", "軍", "军",
	"將", "将", "帥", "帅", "幫", "帮", "歷", "历", "紀", "纪",
	"緣", "缘", "約", "约", "絲", "丝", "維", "维", "純", "纯",
	"細", "细", "組", "组", "織", "织", "編", "编", "羅", "罗",
	"龜", "龟", "麼", "么", "應", "应", "該", "该", "樣", "样",
	"種", "种", "類", "类", "數", "数", "體", "体", "麗", "丽",
	"華", "华", "漢", "汉", "譯", "译", "詞", "词", "詩", "诗",
	"韻", "韵", "調", "调", "節", "节", "彈", "弹", "嘆", "叹",
	"氣", "气", "溫", "温", "涼", "凉",
)

func isLocalTrack(t qqmusic.Track) bool {
	return t.ID < 0
}
