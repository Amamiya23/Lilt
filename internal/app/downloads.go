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
	downloadQueueFileName  = "downloads-queue.json"
	downloadQueueVersion   = 1
	downloadConcurrency    = 3
	defaultIndexSaveDelay  = 800 * time.Millisecond
	defaultQueueSaveDelay  = 400 * time.Millisecond
)

type downloadStatus string

const (
	downloadQueued  downloadStatus = "queued"
	downloadRunning downloadStatus = "running"
	downloadPaused  downloadStatus = "paused"
	downloadFailed  downloadStatus = "failed"
)

type downloadTask struct {
	Track      qqmusic.Track  `json:"track"`
	Quality    string         `json:"quality"`
	Status     downloadStatus `json:"status"`
	BytesDone  int64          `json:"bytesDone,omitempty"`
	BytesTotal int64          `json:"bytesTotal,omitempty"`
	Err        string         `json:"err,omitempty"`
	AddedAt    time.Time      `json:"addedAt"`
}

type downloadQueueFile struct {
	Version int            `json:"version"`
	Tasks   []downloadTask `json:"tasks"`
}

type downloadEntry struct {
	task   downloadTask
	cancel context.CancelFunc
	gen    uint64
}

type downloadEnqueueResult struct {
	Queued            int
	Resumed           int
	SkippedDownloaded int
	SkippedInQueue    int
	SkippedUnplayable int
	SkippedLocal      int
}

func (r downloadEnqueueResult) Added() int {
	return r.Queued + r.Resumed
}

type downloadExecFunc func(ctx context.Context, tr qqmusic.Track, quality string, onProgress func(done, total int64)) (downloadedTrack, error)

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

// downloadManager owns manually downloaded audio, its index, and the
// concurrency-bounded persistent download queue. Its map is shared with the
// player's offline lookup goroutine.
type downloadManager struct {
	mu            sync.RWMutex
	dir           string
	indexPath     string
	queuePath     string
	entries       []downloadedTrack
	byID          map[int64]int
	byCoverURL    map[string]int
	byCoverKey    map[string]int
	byCoverURLAll map[string][]int
	byCoverKeyAll map[string][]int

	tasks          []*downloadEntry
	taskByID       map[int64]*downloadEntry
	activeID       map[int64]bool
	nextGen        uint64
	workers        int
	closed         bool
	executor       downloadExecFunc
	dispatchDone   func(func())
	onChange       func()
	onProgress     func(id int64, done, total int64)
	onComplete     func(id int64, err error)
	queueSaveDelay time.Duration
	queueSaveTimer *time.Timer
	queueDirty     bool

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
		dir:            dir,
		indexPath:      filepath.Join(dir, "downloads.json"),
		queuePath:      filepath.Join(dir, downloadQueueFileName),
		byID:           map[int64]int{},
		byCoverURL:     map[string]int{},
		byCoverKey:     map[string]int{},
		byCoverURLAll:  map[string][]int{},
		byCoverKeyAll:  map[string][]int{},
		taskByID:       map[int64]*downloadEntry{},
		activeID:       map[int64]bool{},
		saveDelay:      defaultIndexSaveDelay,
		queueSaveDelay: defaultQueueSaveDelay,
	}
	m.load()
	m.loadQueue()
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
	m.stopQueueSaveTimerLocked()
	var firstErr error
	if m.dirty {
		if err := m.persistLocked(); err == nil {
			m.dirty = false
		} else {
			firstErr = err
		}
	}
	if m.queueDirty && !m.dirty {
		if err := m.persistQueueLocked(); err == nil {
			m.queueDirty = false
		} else if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *downloadManager) loadQueue() {
	b, err := os.ReadFile(m.queuePath)
	if err != nil {
		return
	}
	var file downloadQueueFile
	if json.Unmarshal(b, &file) != nil || file.Version < 1 || file.Version > downloadQueueVersion {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := false
	for _, task := range file.Tasks {
		id := task.Track.ID
		if id <= 0 {
			changed = true
			continue
		}
		if _, done := m.byID[id]; done {
			changed = true
			continue
		}
		if _, dup := m.taskByID[id]; dup {
			changed = true
			continue
		}
		if task.Quality == "" || !slices.Contains(qqmusic.Levels, task.Quality) {
			task.Quality = "exhigh"
		}
		if task.AddedAt.IsZero() {
			task.AddedAt = time.Now()
		}
		if task.Status == downloadFailed {
			task.BytesDone = 0
		} else {
			// Never auto-consume bandwidth on restart; unfinished tasks restore paused.
			if task.Status != downloadPaused {
				changed = true
			}
			task.Status = downloadPaused
			task.BytesDone = 0
			task.Err = ""
		}
		entry := &downloadEntry{task: task}
		m.tasks = append(m.tasks, entry)
		m.taskByID[id] = entry
	}
	if changed {
		_ = m.persistQueueLocked()
		m.queueDirty = false
	}
}

func (m *downloadManager) stopQueueSaveTimerLocked() {
	if m.queueSaveTimer != nil {
		m.queueSaveTimer.Stop()
		m.queueSaveTimer = nil
	}
}

func (m *downloadManager) persistQueueLocked() error {
	// Always persist any dirty downloads index BEFORE removing completed entries
	// from downloads-queue.json so a crash or mobile suspend never orphans a
	// completed download outside both stores.
	if m.dirty {
		if err := m.persistLocked(); err != nil {
			return err
		}
		m.dirty = false
		m.stopSaveTimerLocked()
	}
	tasks := make([]downloadTask, len(m.tasks))
	for i, entry := range m.tasks {
		tasks[i] = entry.task
	}
	return writeJSONAtomic(m.queuePath, downloadQueueFile{
		Version: downloadQueueVersion,
		Tasks:   tasks,
	})
}

func (m *downloadManager) allocGenLocked() uint64 {
	m.nextGen++
	return m.nextGen
}

func (m *downloadManager) scheduleQueueSaveLocked() {
	m.queueDirty = true
	if m.queueSaveTimer != nil {
		return
	}
	delay := m.queueSaveDelay
	if delay <= 0 {
		delay = defaultQueueSaveDelay
	}
	m.queueSaveTimer = time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.stopQueueSaveTimerLocked()
		if !m.queueDirty {
			return
		}
		if m.persistQueueLocked() == nil {
			m.queueDirty = false
		}
	})
}

func (m *downloadManager) notifyChange(fn func()) {
	if fn != nil {
		fn()
	}
}

// Close cancels all running downloads and synchronously flushes both the
// downloads index and the persisted download queue.
func (m *downloadManager) Close() {
	m.mu.Lock()
	m.closed = true
	var cancels []context.CancelFunc
	for _, entry := range m.tasks {
		if entry.cancel != nil {
			cancels = append(cancels, entry.cancel)
			entry.cancel = nil
		}
		if entry.task.Status == downloadRunning || entry.task.Status == downloadQueued {
			entry.gen = m.allocGenLocked()
			entry.task.Status = downloadPaused
			entry.task.BytesDone = 0
			m.queueDirty = true
		}
	}
	m.stopSaveTimerLocked()
	m.stopQueueSaveTimerLocked()
	if m.dirty {
		if m.persistLocked() == nil {
			m.dirty = false
		}
	}
	if m.queueDirty {
		if m.persistQueueLocked() == nil {
			m.queueDirty = false
		}
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (m *downloadManager) Tasks() []downloadTask {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]downloadTask, len(m.tasks))
	for i, entry := range m.tasks {
		out[i] = entry.task
	}
	return out
}

func (m *downloadManager) TaskCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.tasks)
}

func (m *downloadManager) ActiveTaskCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, entry := range m.tasks {
		if entry.task.Status == downloadQueued || entry.task.Status == downloadRunning {
			count++
		}
	}
	return count
}

func (m *downloadManager) HasTasks() bool {
	return m.TaskCount() > 0
}

func (m *downloadManager) TaskStatus(id int64) (downloadStatus, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.taskByID[id]
	if !ok {
		return "", false
	}
	return entry.task.Status, true
}

func (m *downloadManager) removeTaskLocked(id int64) (context.CancelFunc, bool) {
	entry, ok := m.taskByID[id]
	if !ok {
		return nil, false
	}
	entry.gen = m.allocGenLocked()
	cancel := entry.cancel
	entry.cancel = nil
	delete(m.taskByID, id)
	m.tasks = slices.DeleteFunc(m.tasks, func(e *downloadEntry) bool { return e == entry })
	m.scheduleQueueSaveLocked()
	return cancel, true
}

func (m *downloadManager) startNextLocked() {
	if m.closed {
		return
	}
	for m.workers < downloadConcurrency {
		var next *downloadEntry
		for _, entry := range m.tasks {
			if entry.task.Status == downloadQueued && entry.cancel == nil && !m.activeID[entry.task.Track.ID] {
				next = entry
				break
			}
		}
		if next == nil {
			return
		}
		exec := m.executor
		if exec == nil {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		gen := m.allocGenLocked()
		next.gen = gen
		next.cancel = cancel
		next.task.Status = downloadRunning
		next.task.BytesDone = 0
		next.task.Err = ""
		tr := next.task.Track
		quality := next.task.Quality
		id := tr.ID
		m.activeID[id] = true
		m.workers++
		m.scheduleQueueSaveLocked()
		go m.runWorker(ctx, exec, id, gen, tr, quality)
	}
}

func (m *downloadManager) runWorker(ctx context.Context, exec downloadExecFunc, id int64, gen uint64, tr qqmusic.Track, quality string) {
	onProgress := func(done, total int64) {
		m.mu.Lock()
		entry, ok := m.taskByID[id]
		if !ok || entry.gen != gen || entry.task.Status != downloadRunning {
			m.mu.Unlock()
			return
		}
		entry.task.BytesDone = done
		if total > 0 || entry.task.BytesTotal <= 0 {
			entry.task.BytesTotal = total
		}
		totalVal := entry.task.BytesTotal
		cb := m.onProgress
		m.mu.Unlock()
		if cb != nil {
			cb(id, done, totalVal)
		}
	}
	dlEntry, err := exec(ctx, tr, quality, onProgress)
	m.mu.Lock()
	entry, ok := m.taskByID[id]
	stale := !ok || entry.gen != gen || entry.task.Status != downloadRunning
	dispatch := m.dispatchDone
	if stale {
		// Clean up unindexed files BEFORE releasing activeID[id] so a newly
		// queued attempt for the same track ID cannot collide on canonical paths.
		if err == nil {
			m.cleanupUnindexedDownloadLocked(dlEntry)
		}
		delete(m.activeID, id)
		m.workers--
		m.startNextLocked()
		cb := m.onChange
		m.mu.Unlock()
		m.notifyChange(cb)
		return
	}
	m.workers--
	m.mu.Unlock()

	if dispatch != nil {
		dispatch(func() {
			m.completeTask(id, gen, dlEntry, err)
		})
		return
	}
	m.completeTask(id, gen, dlEntry, err)
}

func (m *downloadManager) cleanupUnindexedDownloadLocked(entry downloadedTrack) {
	var indexed *downloadedTrack
	if i, ok := m.byID[entry.Track.ID]; ok && i >= 0 && i < len(m.entries) {
		indexed = &m.entries[i]
	}
	if entry.FilePath != "" && (indexed == nil || indexed.FilePath != entry.FilePath) {
		if path, ok := m.inside(entry.FilePath); ok {
			_ = os.Remove(path)
		}
	}
	if entry.CoverPath != "" && (indexed == nil || indexed.CoverPath != entry.CoverPath) {
		m.removeCoverLocked(entry.CoverPath)
	}
	if entry.LyricsPath != "" && (indexed == nil || indexed.LyricsPath != entry.LyricsPath) {
		m.removeLyricsLocked(entry.LyricsPath)
	}
}

func (m *downloadManager) completeTask(id int64, gen uint64, dlEntry downloadedTrack, err error) {
	m.mu.Lock()
	entry, ok := m.taskByID[id]
	if !ok || entry.gen != gen {
		if err == nil {
			m.cleanupUnindexedDownloadLocked(dlEntry)
		}
		delete(m.activeID, id)
		m.startNextLocked()
		cb := m.onChange
		m.mu.Unlock()
		m.notifyChange(cb)
		return
	}
	entry.cancel = nil
	if err == nil {
		if putErr := m.putLocked(dlEntry, false); putErr != nil {
			err = putErr
		}
	}
	if err != nil {
		entry.task.Status = downloadFailed
		entry.task.BytesDone = 0
		entry.task.Err = err.Error()
		m.scheduleQueueSaveLocked()
	} else {
		delete(m.taskByID, id)
		m.tasks = slices.DeleteFunc(m.tasks, func(e *downloadEntry) bool { return e == entry })
		m.scheduleQueueSaveLocked()
	}
	delete(m.activeID, id)
	m.startNextLocked()
	onChange := m.onChange
	onComplete := m.onComplete
	m.mu.Unlock()
	if onComplete != nil {
		onComplete(id, err)
	}
	m.notifyChange(onChange)
}

func (m *downloadManager) Enqueue(tracks []qqmusic.Track, quality string, isCached func(int64) bool) downloadEnqueueResult {
	var res downloadEnqueueResult
	quality = downloadQuality(quality)
	m.mu.Lock()
	changed := false
	for _, tr := range tracks {
		if isLocalTrack(tr) {
			res.SkippedLocal++
			continue
		}
		if tr.ID <= 0 {
			res.SkippedUnplayable++
			continue
		}
		if !tr.Playable() && (isCached == nil || !isCached(tr.ID)) {
			res.SkippedUnplayable++
			continue
		}
		if _, ok := m.byID[tr.ID]; ok {
			if _, ok := m.cleanLocked(m.entries[m.byID[tr.ID]]); ok {
				res.SkippedDownloaded++
				continue
			}
		}
		if existing, ok := m.taskByID[tr.ID]; ok {
			switch existing.task.Status {
			case downloadQueued, downloadRunning:
				res.SkippedInQueue++
			case downloadPaused, downloadFailed:
				existing.task.Track = tr
				existing.task.Quality = quality
				existing.task.Status = downloadQueued
				existing.task.BytesDone = 0
				existing.task.Err = ""
				existing.gen = m.allocGenLocked()
				existing.cancel = nil
				res.Resumed++
				changed = true
			}
			continue
		}
		entry := &downloadEntry{
			gen: m.allocGenLocked(),
			task: downloadTask{
				Track:   tr,
				Quality: quality,
				Status:  downloadQueued,
				AddedAt: time.Now(),
			},
		}
		m.tasks = append(m.tasks, entry)
		m.taskByID[tr.ID] = entry
		res.Queued++
		changed = true
	}
	if changed {
		m.scheduleQueueSaveLocked()
		m.startNextLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	if changed {
		m.notifyChange(cb)
	}
	return res
}

func (m *downloadManager) Pause(id int64) bool {
	m.mu.Lock()
	entry, ok := m.taskByID[id]
	if !ok || (entry.task.Status != downloadQueued && entry.task.Status != downloadRunning) {
		m.mu.Unlock()
		return false
	}
	entry.gen = m.allocGenLocked()
	cancel := entry.cancel
	entry.cancel = nil
	entry.task.Status = downloadPaused
	entry.task.BytesDone = 0
	entry.task.Err = ""
	m.scheduleQueueSaveLocked()
	cb := m.onChange
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.notifyChange(cb)
	return true
}

func (m *downloadManager) Resume(id int64) bool {
	m.mu.Lock()
	entry, ok := m.taskByID[id]
	if !ok || (entry.task.Status != downloadPaused && entry.task.Status != downloadFailed) {
		m.mu.Unlock()
		return false
	}
	entry.gen = m.allocGenLocked()
	entry.cancel = nil
	entry.task.Status = downloadQueued
	entry.task.BytesDone = 0
	entry.task.Err = ""
	m.scheduleQueueSaveLocked()
	m.startNextLocked()
	cb := m.onChange
	m.mu.Unlock()
	m.notifyChange(cb)
	return true
}

func (m *downloadManager) Cancel(id int64) bool {
	m.mu.Lock()
	cancel, ok := m.removeTaskLocked(id)
	cb := m.onChange
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if ok {
		m.notifyChange(cb)
	}
	return ok
}

func (m *downloadManager) Retry(id int64) bool {
	return m.Resume(id)
}

func (m *downloadManager) PauseAll() int {
	return len(m.PauseActiveIDs())
}

// PauseActiveIDs pauses only currently queued or running tasks and returns
// their exact track IDs so callers such as cache migration can resume only
// the tasks they paused without disturbing user-paused or failed tasks.
func (m *downloadManager) PauseActiveIDs() []int64 {
	m.mu.Lock()
	var cancels []context.CancelFunc
	var pausedIDs []int64
	for _, entry := range m.tasks {
		if entry.task.Status != downloadQueued && entry.task.Status != downloadRunning {
			continue
		}
		entry.gen = m.allocGenLocked()
		if entry.cancel != nil {
			cancels = append(cancels, entry.cancel)
			entry.cancel = nil
		}
		entry.task.Status = downloadPaused
		entry.task.BytesDone = 0
		entry.task.Err = ""
		pausedIDs = append(pausedIDs, entry.task.Track.ID)
	}
	if len(pausedIDs) > 0 {
		m.scheduleQueueSaveLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if len(pausedIDs) > 0 {
		m.notifyChange(cb)
	}
	return pausedIDs
}

// ResumeIDs resumes only the specified track IDs if they are still paused.
func (m *downloadManager) ResumeIDs(ids []int64) int {
	if len(ids) == 0 {
		return 0
	}
	m.mu.Lock()
	count := 0
	for _, id := range ids {
		entry, ok := m.taskByID[id]
		if !ok || entry.task.Status != downloadPaused {
			continue
		}
		entry.gen = m.allocGenLocked()
		entry.cancel = nil
		entry.task.Status = downloadQueued
		entry.task.BytesDone = 0
		entry.task.Err = ""
		count++
	}
	if count > 0 {
		m.scheduleQueueSaveLocked()
		m.startNextLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	if count > 0 {
		m.notifyChange(cb)
	}
	return count
}

func (m *downloadManager) ResumeAll() int {
	m.mu.Lock()
	count := 0
	for _, entry := range m.tasks {
		if entry.task.Status != downloadPaused && entry.task.Status != downloadFailed {
			continue
		}
		entry.gen = m.allocGenLocked()
		entry.cancel = nil
		entry.task.Status = downloadQueued
		entry.task.BytesDone = 0
		entry.task.Err = ""
		count++
	}
	if count > 0 {
		m.scheduleQueueSaveLocked()
		m.startNextLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	if count > 0 {
		m.notifyChange(cb)
	}
	return count
}

func (m *downloadManager) CancelAll() int {
	m.mu.Lock()
	count := len(m.tasks)
	var cancels []context.CancelFunc
	for _, entry := range m.tasks {
		entry.gen = m.allocGenLocked()
		if entry.cancel != nil {
			cancels = append(cancels, entry.cancel)
			entry.cancel = nil
		}
	}
	m.tasks = nil
	m.taskByID = map[int64]*downloadEntry{}
	if count > 0 {
		m.scheduleQueueSaveLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if count > 0 {
		m.notifyChange(cb)
	}
	return count
}

func (m *downloadManager) RetryFailed() int {
	m.mu.Lock()
	count := 0
	for _, entry := range m.tasks {
		if entry.task.Status != downloadFailed {
			continue
		}
		entry.gen = m.allocGenLocked()
		entry.cancel = nil
		entry.task.Status = downloadQueued
		entry.task.BytesDone = 0
		entry.task.Err = ""
		count++
	}
	if count > 0 {
		m.scheduleQueueSaveLocked()
		m.startNextLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	if count > 0 {
		m.notifyChange(cb)
	}
	return count
}

func (m *downloadManager) ClearFailed() int {
	m.mu.Lock()
	out := make([]*downloadEntry, 0, len(m.tasks))
	count := 0
	for _, entry := range m.tasks {
		if entry.task.Status == downloadFailed {
			entry.gen = m.allocGenLocked()
			delete(m.taskByID, entry.task.Track.ID)
			count++
			continue
		}
		out = append(out, entry)
	}
	if count > 0 {
		m.tasks = out
		m.scheduleQueueSaveLocked()
	}
	cb := m.onChange
	m.mu.Unlock()
	if count > 0 {
		m.notifyChange(cb)
	}
	return count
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
	return m.putLocked(entry, true)
}

func (m *downloadManager) PutDeferred(entry downloadedTrack) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putLocked(entry, false)
}

func (m *downloadManager) putLocked(entry downloadedTrack, immediate bool) error {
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
	var err error
	if immediate {
		err = m.saveLocked()
	} else {
		m.dirty = true
		m.armSaveTimerLocked()
	}
	if err == nil {
		if oldPath != "" {
			_ = os.Remove(oldPath)
		}
		m.removeCoverLocked(oldCoverPath)
		m.removeLyricsLocked(oldLyricsPath)
	}
	return err
}

var removeDownloadFile = os.Remove

func (m *downloadManager) RemoveMany(ids []int64) (removedCount int, failedCount int, firstErr error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	idSet := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			idSet[id] = true
		}
	}
	if len(idSet) == 0 {
		return 0, 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.entries
	var deleted []downloadedTrack
	next := make([]downloadedTrack, 0, len(prev))
	for _, entry := range prev {
		if !idSet[entry.Track.ID] {
			next = append(next, entry)
			continue
		}
		if err := removeDownloadFile(entry.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			failedCount++
			if firstErr == nil {
				firstErr = err
			}
			// Keep index and companion assets intact when the audio file could not be deleted.
			next = append(next, entry)
			continue
		}
		deleted = append(deleted, entry)
	}
	if len(deleted) == 0 {
		return 0, failedCount, firstErr
	}
	m.entries = next
	m.rebuildIndexLocked()
	if err := m.saveLocked(); err != nil {
		if firstErr == nil {
			firstErr = err
		}
	}
	for _, entry := range deleted {
		m.removeCoverLocked(entry.CoverPath)
		m.removeLyricsLocked(entry.LyricsPath)
	}
	return len(deleted), failedCount, firstErr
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

func (m *downloadManager) Downloading(id int64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.taskByID[id]
	return ok && (entry.task.Status == downloadQueued || entry.task.Status == downloadRunning)
}

func (a *app) initLocalLibrary() {
	base, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return
	}
	a.downloads = newDownloadManager(filepath.Join(base, downloadsDirName))
	a.wireDownloadManager()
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

func (a *app) wireDownloadManager() {
	if a.downloads == nil {
		return
	}
	m := a.downloads
	dir := m.Directory()
	m.executor = func(ctx context.Context, tr qqmusic.Track, quality string, onProgress func(done, total int64)) (downloadedTrack, error) {
		cache := a.playerCache()
		return fetchDownloadWithProgress(ctx, dir, cache, tr, quality, onProgress)
	}
	m.dispatchDone = func(fn func()) {
		if a.postFn == nil && a.win == nil {
			fn()
			return
		}
		a.post(fn)
	}
	m.onChange = func() {
		a.postDownload(func() {
			a.pruneDownloadProgressSignals()
			a.refreshDownloads()
		})
	}
	m.onProgress = func(id, done, total int64) {
		a.enqueueDownloadProgress(id, done, total)
	}
	m.onComplete = func(_ int64, err error) {
		if err != nil {
			a.toast = "下载失败"
		} else {
			a.toast = "下载完成"
		}
		a.refreshView()
	}
}

var (
	resolveDownloadURL        = qqmusic.SongURLContext
	downloadAudio             func(context.Context, *qqmusic.Stream, string) error
	downloadAudioWithProgress = player.DownloadFileWithProgress
	fetchDownloadCover        = qqmusic.FetchContext
	fetchDownloadLyrics       = qqmusic.LyricsContext
	fetchDownloadLoudness     = qqmusic.SongLoudnessContext
)

func downloadQuality(level string) string {
	if slices.Contains(qqmusic.Levels, level) {
		return level
	}
	return "exhigh"
}

func formatDownloadEnqueueToast(res downloadEnqueueResult) string {
	var added string
	switch {
	case res.Queued > 0 && res.Resumed > 0:
		added = fmt.Sprintf("已加入 %d 首下载（继续 %d 首）", res.Queued, res.Resumed)
	case res.Queued > 0:
		added = fmt.Sprintf("已加入 %d 首下载", res.Queued)
	case res.Resumed > 0:
		added = fmt.Sprintf("已继续 %d 首下载", res.Resumed)
	}
	var skipped []string
	if res.SkippedDownloaded > 0 {
		skipped = append(skipped, fmt.Sprintf("%d 首已下载", res.SkippedDownloaded))
	}
	if res.SkippedInQueue > 0 {
		skipped = append(skipped, fmt.Sprintf("%d 首已在队列", res.SkippedInQueue))
	}
	if res.SkippedUnplayable > 0 {
		skipped = append(skipped, fmt.Sprintf("%d 首无版权", res.SkippedUnplayable))
	}
	if res.SkippedLocal > 0 {
		skipped = append(skipped, fmt.Sprintf("%d 首本地歌曲", res.SkippedLocal))
	}
	switch {
	case added != "" && len(skipped) > 0:
		return added + "，跳过 " + strings.Join(skipped, "、")
	case added != "":
		return added
	case len(skipped) > 0:
		return "未加入下载，跳过 " + strings.Join(skipped, "、")
	default:
		return ""
	}
}

// enqueueDownloads classifies and enqueues tracks into the persistent download queue.
func (a *app) enqueueDownloads(tracks []qqmusic.Track) downloadEnqueueResult {
	if a.downloads == nil {
		return downloadEnqueueResult{}
	}
	res := a.downloads.Enqueue(tracks, a.settings.downloadQuality(), a.isCached)
	if msg := formatDownloadEnqueueToast(res); msg != "" {
		a.toast = msg
	}
	a.refreshDownloads()
	a.refreshView()
	return res
}

// downloadTrack saves tr into the persistent downloads directory through the
// concurrency-bounded download queue, preferring a complete cached file.
func (a *app) downloadTrack(tr qqmusic.Track) {
	if a.downloads == nil || tr.ID <= 0 {
		return
	}
	res := a.downloads.Enqueue([]qqmusic.Track{tr}, a.settings.downloadQuality(), a.isCached)
	if res.Queued > 0 {
		a.toast = "开始下载"
		a.refreshView()
	} else if res.Resumed > 0 {
		a.toast = "已继续下载"
		a.refreshView()
	}
}

func (a *app) pauseDownload(id int64) {
	if a.downloads != nil && a.downloads.Pause(id) {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) resumeDownload(id int64) {
	if a.downloads != nil && a.downloads.Resume(id) {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) cancelDownload(id int64) {
	if a.downloads != nil && a.downloads.Cancel(id) {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) retryDownload(id int64) {
	if a.downloads != nil && a.downloads.Retry(id) {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) pauseAllDownloads() {
	if a.downloads != nil && a.downloads.PauseAll() > 0 {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) resumeAllDownloads() {
	if a.downloads != nil && a.downloads.ResumeAll() > 0 {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) cancelAllDownloads() {
	if a.downloads != nil && a.downloads.CancelAll() > 0 {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) retryFailedDownloads() {
	if a.downloads != nil && a.downloads.RetryFailed() > 0 {
		a.refreshDownloads()
		a.refreshView()
	}
}

func (a *app) clearFailedDownloads() {
	if a.downloads != nil && a.downloads.ClearFailed() > 0 {
		a.refreshDownloads()
		a.refreshView()
	}
}

func fetchDownload(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, quality string) (downloadedTrack, error) {
	return fetchDownloadWithProgress(ctx, dir, cache, tr, quality, nil)
}

func fetchDownloadWithProgress(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, quality string, onProgress func(done, total int64)) (downloadedTrack, error) {
	entry, err := obtainDownloadAudioWithProgress(ctx, dir, cache, tr, quality, onProgress)
	if err != nil {
		return downloadedTrack{}, err
	}
	saveDownloadCompanions(ctx, dir, cache, tr, &entry)
	return entry, nil
}

func obtainDownloadAudio(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, quality string) (downloadedTrack, error) {
	return obtainDownloadAudioWithProgress(ctx, dir, cache, tr, quality, nil)
}

func obtainDownloadAudioWithProgress(ctx context.Context, dir string, cache *player.Cache, tr qqmusic.Track, quality string, onProgress func(done, total int64)) (downloadedTrack, error) {
	if cache != nil {
		if song, f, ok := cache.OpenSong(tr.ID, quality); ok {
			defer f.Close()
			if onProgress != nil {
				onProgress(0, song.Size)
			}
			entry, err := saveCachedDownload(dir, tr, song, f)
			if err == nil && onProgress != nil {
				onProgress(entry.Size, entry.Size)
			}
			return entry, err
		}
	}
	st, err := resolveDownloadURL(ctx, tr.ID, quality)
	if err != nil {
		return downloadedTrack{}, err
	}
	return saveStreamDownloadWithProgress(ctx, dir, tr, quality, st, onProgress)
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
	return saveStreamDownloadWithProgress(ctx, dir, tr, requested, st, nil)
}

func saveStreamDownloadWithProgress(ctx context.Context, dir string, tr qqmusic.Track, requested string, st *qqmusic.Stream, onProgress func(done, total int64)) (downloadedTrack, error) {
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
	var err error
	if downloadAudio != nil {
		err = downloadAudio(ctx, st, path)
	} else {
		err = downloadAudioWithProgress(ctx, st, path, onProgress)
	}
	if err != nil {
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

func (a *app) removeDownloads(ids []int64) {
	if a.downloads == nil || len(ids) == 0 {
		return
	}
	removed, failed, err := a.downloads.RemoveMany(ids)
	switch {
	case removed > 0 && failed > 0:
		a.toast = fmt.Sprintf("已删除 %d 首下载，%d 首删除失败", removed, failed)
	case err != nil && removed == 0:
		a.toast = "删除失败"
	case removed > 0:
		a.toast = fmt.Sprintf("已删除 %d 首下载", removed)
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
