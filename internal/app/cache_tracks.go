package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const cachedTracksVersion = 1

type cachedTrackEntry struct {
	Track    qqmusic.Track `json:"track"`
	Key      string        `json:"key"`
	Quality  string        `json:"quality"`
	Format   string        `json:"format"`
	Ext      string        `json:"ext"`
	Size     int64         `json:"size"`
	CachedAt time.Time     `json:"cachedAt"`
}

type cachedTracksFile struct {
	Version int                `json:"version"`
	Tracks  []cachedTrackEntry `json:"tracks"`
}

// cachedTrackStore keeps track metadata for the audio files in player.Cache.
// Its catalog lets a completed cache write reach the index without asking the
// player to know app UI state.
type cachedTrackStore struct {
	path    string
	entries []cachedTrackEntry
	catalog map[int64]qqmusic.Track
}

func newCachedTrackStore(path string) *cachedTrackStore {
	s := &cachedTrackStore{path: path, catalog: map[int64]qqmusic.Track{}}
	s.load()
	return s
}

func validCachedEntry(e cachedTrackEntry) bool {
	if e.Track.ID <= 0 || e.Key == "" || e.Key == "." || e.Key == ".." || filepath.Base(e.Key) != e.Key {
		return false
	}
	return e.Format == "mp3" || e.Format == "flac"
}

func (s *cachedTrackStore) load() {
	b, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var file cachedTracksFile
	if json.Unmarshal(b, &file) != nil {
		return
	}
	tracks := make([]qqmusic.Track, 0, len(file.Tracks))
	for _, entry := range file.Tracks {
		if !validCachedEntry(entry) {
			continue
		}
		s.entries = append(s.entries, entry)
		s.catalog[entry.Track.ID] = entry.Track
		tracks = append(tracks, entry.Track)
	}
	qqmusic.RememberTracks(tracks)
}

func (s *cachedTrackStore) save() {
	if s == nil {
		return
	}
	entries := s.entries
	if entries == nil {
		entries = []cachedTrackEntry{}
	}
	_ = writeJSONAtomic(s.path, cachedTracksFile{Version: cachedTracksVersion, Tracks: entries})
}

func (s *cachedTrackStore) remember(tr qqmusic.Track) {
	if s == nil || tr.ID <= 0 {
		return
	}
	s.catalog[tr.ID] = tr
}

func (s *cachedTrackStore) record(tr qqmusic.Track, song player.CachedSong) bool {
	if s == nil || tr.ID <= 0 || song.Key == "" || filepath.Base(song.Key) != song.Key {
		return false
	}
	format := strings.ToLower(song.Stream.Type)
	if format != "mp3" && format != "flac" {
		return false
	}
	entry := cachedTrackEntry{
		Track:    tr,
		Key:      song.Key,
		Quality:  song.Stream.Level,
		Format:   format,
		Ext:      "." + format,
		Size:     song.Size,
		CachedAt: song.ModTime,
	}
	if entry.CachedAt.IsZero() {
		entry.CachedAt = time.Now()
	}
	for i := range s.entries {
		if s.entries[i].Key == entry.Key {
			s.entries[i] = entry
			s.catalog[tr.ID] = tr
			return true
		}
	}
	s.entries = append([]cachedTrackEntry{entry}, s.entries...)
	s.catalog[tr.ID] = tr
	return true
}

func sameCachedEntry(a, b cachedTrackEntry) bool {
	return a.Track.ID == b.Track.ID &&
		a.Key == b.Key &&
		a.Quality == b.Quality &&
		a.Format == b.Format &&
		a.Ext == b.Ext &&
		a.Size == b.Size &&
		a.CachedAt.Equal(b.CachedAt)
}

// reconcile drops index entries whose audio is gone and adds known tracks
// whose files are present in the cache.
func (s *cachedTrackStore) reconcile(cache *player.Cache) []cachedTrackEntry {
	if s == nil {
		return nil
	}
	var songs []player.CachedSong
	if cache != nil {
		songs = cache.ListSongs()
	}
	byKey := make(map[string]cachedTrackEntry, len(s.entries))
	for _, entry := range s.entries {
		byKey[entry.Key] = entry
	}
	out := make([]cachedTrackEntry, 0, len(songs))
	for _, song := range songs {
		entry, ok := byKey[song.Key]
		if !ok || entry.Track.ID != song.ID {
			tr, known := s.catalog[song.ID]
			if !known {
				continue
			}
			entry = cachedTrackEntry{Track: tr, Key: song.Key}
		}
		format := strings.ToLower(song.Stream.Type)
		if format != "mp3" && format != "flac" {
			continue
		}
		entry.Quality = song.Stream.Level
		entry.Format = format
		entry.Ext = "." + format
		entry.Size = song.Size
		entry.CachedAt = song.ModTime
		out = append(out, entry)
	}
	changed := len(out) != len(s.entries)
	if !changed {
		for i := range out {
			if !sameCachedEntry(out[i], s.entries[i]) {
				changed = true
				break
			}
		}
	}
	if changed {
		s.entries = out
		s.save()
	}
	return out
}

func (s *cachedTrackStore) remove(id int64) bool {
	if s == nil || id <= 0 {
		return false
	}
	out := make([]cachedTrackEntry, 0, len(s.entries))
	removed := false
	for _, entry := range s.entries {
		if entry.Track.ID == id {
			removed = true
			continue
		}
		out = append(out, entry)
	}
	if removed {
		s.entries = out
		s.save()
	}
	return removed
}

func (s *cachedTrackStore) removeMany(ids []int64) int {
	if s == nil || len(ids) == 0 {
		return 0
	}
	idSet := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			idSet[id] = true
		}
	}
	if len(idSet) == 0 {
		return 0
	}
	out := make([]cachedTrackEntry, 0, len(s.entries))
	removed := 0
	for _, entry := range s.entries {
		if idSet[entry.Track.ID] {
			removed++
			continue
		}
		out = append(out, entry)
	}
	if removed > 0 {
		s.entries = out
		s.save()
	}
	return removed
}

func (s *cachedTrackStore) clear() {
	if s == nil || len(s.entries) == 0 {
		return
	}
	s.entries = nil
	s.save()
}

func (a *app) cachedSongKept(id int64, _ qqmusic.Stream, _ string) {
	a.post(func() {
		if a.cachedTracks == nil || a.pl == nil || a.pl.Cache == nil {
			return
		}
		tr, ok := a.cachedTracks.catalog[id]
		if !ok {
			return
		}
		if song, ok := a.pl.Cache.BestSong(id); ok {
			a.cachedTracks.record(tr, song)
			a.cachedTracks.save()
			a.refreshView()
		}
	})
}

// rememberCurrentTrack keeps the metadata the cache index needs for files
// that playback has reached, including tracks restored while paused.
func (a *app) rememberCurrentTrack() {
	if a.cachedTracks == nil || a.pl == nil {
		return
	}
	tr := a.pl.Current()
	if tr == nil || tr.ID <= 0 {
		return
	}
	key := recentTrackKey(tr)
	if key == "" || key == a.cachedTrackKey {
		return
	}
	a.cachedTrackKey = key
	a.cachedTracks.remember(*tr)
	if a.pl.Cache != nil {
		if song, ok := a.pl.Cache.BestSong(tr.ID); ok {
			a.cachedTracks.record(*tr, song)
			a.cachedTracks.save()
		}
	}
}

func (a *app) isCached(id int64) bool {
	return a.pl != nil && a.pl.Cache != nil && a.pl.Cache.HasSong(id)
}

type localTrack struct {
	Track   qqmusic.Track
	Quality string
	Format  string
	Size    int64
}

func qualityRank(level string) int {
	return slices.Index(qqmusic.Levels, level)
}

func (a *app) downloadedLocalTracks() ([]localTrack, int64) {
	if a.downloads == nil {
		return nil, 0
	}
	entries := a.downloads.List()
	rows := make([]localTrack, 0, len(entries))
	var total int64
	for _, entry := range entries {
		total += entry.Size
		rows = append(rows, localTrack{
			Track:   entry.Track,
			Quality: entry.Quality,
			Format:  entry.Format,
			Size:    entry.Size,
		})
	}
	return rows, total
}

func (a *app) cachedLocalTracks() ([]localTrack, int64) {
	if a.cachedTracks == nil || a.pl == nil || a.pl.Cache == nil {
		return nil, 0
	}
	entries := a.cachedTracks.reconcile(a.pl.Cache)
	rows := make([]localTrack, 0, len(entries))
	index := make(map[int64]int, len(entries))
	var total int64
	for _, entry := range entries {
		total += entry.Size
		row := localTrack{
			Track:   entry.Track,
			Quality: entry.Quality,
			Format:  entry.Format,
			Size:    entry.Size,
		}
		if i, ok := index[entry.Track.ID]; ok {
			if qualityRank(row.Quality) > qualityRank(rows[i].Quality) {
				rows[i] = row
			}
			continue
		}
		index[entry.Track.ID] = len(rows)
		rows = append(rows, row)
	}
	return rows, total
}

func localPlayableTrack(tr qqmusic.Track) qqmusic.Track {
	tr.PaidPlay = false
	tr.Unavailable = false
	tr.Privilege = nil
	tr.Reason = ""
	return tr
}

func localTrackList(rows []localTrack) []qqmusic.Track {
	tracks := make([]qqmusic.Track, len(rows))
	for i := range rows {
		tracks[i] = localPlayableTrack(rows[i].Track)
	}
	return tracks
}

func (a *app) removeCachedTrack(id int64) {
	if a.pl == nil || a.pl.Cache == nil {
		return
	}
	if a.isCached(id) && !a.pl.Cache.RemoveSong(id) {
		a.toast = "移除失败"
		a.refreshView()
		return
	}
	if a.cachedTracks != nil {
		a.cachedTracks.remove(id)
	}
	a.refreshView()
}

func (a *app) removeCachedTracks(ids []int64) {
	if a.pl == nil || a.pl.Cache == nil || len(ids) == 0 {
		return
	}
	seen := make(map[int64]bool, len(ids))
	var removedIDs []int64
	failed := 0
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if a.isCached(id) {
			if !a.pl.Cache.RemoveSong(id) {
				failed++
				continue
			}
		}
		removedIDs = append(removedIDs, id)
	}
	if a.cachedTracks != nil && len(removedIDs) > 0 {
		a.cachedTracks.removeMany(removedIDs)
	}
	switch {
	case failed > 0 && len(removedIDs) > 0:
		a.toast = fmt.Sprintf("已清除 %d 首缓存，%d 首移除失败", len(removedIDs), failed)
	case failed > 0:
		a.toast = "移除失败"
	case len(removedIDs) > 0:
		a.toast = fmt.Sprintf("已清除 %d 首缓存", len(removedIDs))
	}
	a.refreshView()
}

func (a *app) clearCachedTracks() {
	if a.pl == nil || a.pl.Cache == nil {
		return
	}
	cache := a.pl.Cache
	go func() {
		cache.Clear()
		a.post(func() {
			if a.pl == nil || a.pl.Cache != cache {
				return
			}
			if a.cachedTracks != nil {
				a.cachedTracks.clear()
			}
			a.cacheUsed = 0
			a.refreshView()
		})
	}()
}
