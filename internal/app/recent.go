package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/qqmusic"
)

// Recent plays are kept in recent.json in the user data directory, in play
// order: the most recently played track first. Full tracks are saved so the
// page needs no network request to show them.

const recentLimit = 200

type recentPlay struct {
	Track    qqmusic.Track `json:"track"`
	PlayedAt time.Time     `json:"playedAt"`
}

func recentPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "recent.json"), nil
}

// recentTrackKey identifies a track for deduplication: its ID, or its MID
// when it has no numeric ID.
func recentTrackKey(tr *qqmusic.Track) string {
	if tr.ID != 0 {
		return "id:" + strconv.FormatInt(tr.ID, 10)
	}
	if tr.MID != "" {
		return "mid:" + tr.MID
	}
	return ""
}

func normalizeRecent(entries []recentPlay) []recentPlay {
	if len(entries) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, min(len(entries), recentLimit))
	out := make([]recentPlay, 0, min(len(entries), recentLimit))
	for _, entry := range entries {
		key := recentTrackKey(&entry.Track)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, entry)
		if len(out) >= recentLimit {
			break
		}
	}
	return out
}

func mergeRecent(newer, older []recentPlay) []recentPlay {
	combined := make([]recentPlay, 0, len(newer)+len(older))
	combined = append(combined, newer...)
	combined = append(combined, older...)
	return normalizeRecent(combined)
}

func (a *app) recentTracks() []qqmusic.Track {
	tracks := make([]qqmusic.Track, len(a.recent))
	for i := range a.recent {
		tracks[i] = a.recent[i].Track
	}
	return tracks
}

// recordRecent moves tr to the front of the recent plays, removing any earlier
// entry for it and keeping at most recentLimit tracks.
func (a *app) recordRecent(tr qqmusic.Track) {
	key := recentTrackKey(&tr)
	if key == "" {
		return
	}
	next := make([]recentPlay, 0, min(len(a.recent)+1, recentLimit))
	next = append(next, recentPlay{Track: tr, PlayedAt: time.Now()})
	for _, entry := range a.recent {
		if recentTrackKey(&entry.Track) == key {
			continue
		}
		if len(next) >= recentLimit {
			break
		}
		next = append(next, entry)
	}
	a.recent = next
	// playerChanged publishes the binding update after recording the play.
	if a.route.page == pageRecent || a.route.page == pageLibrary {
		a.pageChanges++
	}
	a.saveRecent()
}

func (a *app) clearRecent() {
	a.recent = nil
	a.playedKey = ""
	if a.pl != nil {
		if cur := a.pl.Current(); cur != nil {
			a.playedKey = recentTrackKey(cur)
		}
	}
	a.saveRecent()
}

func (a *app) removeRecentTracks(tracks []qqmusic.Track) {
	if len(tracks) == 0 || len(a.recent) == 0 {
		return
	}
	drop := make(map[string]struct{}, len(tracks))
	for i := range tracks {
		if key := recentTrackKey(&tracks[i]); key != "" {
			drop[key] = struct{}{}
		}
	}
	if len(drop) == 0 {
		return
	}
	next := make([]recentPlay, 0, len(a.recent))
	removed := 0
	for _, entry := range a.recent {
		if _, ok := drop[recentTrackKey(&entry.Track)]; ok {
			removed++
			continue
		}
		next = append(next, entry)
	}
	if removed == 0 {
		return
	}
	if len(next) == 0 {
		a.recent = nil
	} else {
		a.recent = next
	}
	a.toast = fmt.Sprintf("已从最近播放移除 %d 首", removed)
	a.saveRecent()
	a.refreshView()
}

// notePlayback records the current track when playback starts or moves on,
// once per track until it changes again.
func (a *app) notePlayback() {
	if a.pl == nil {
		return
	}
	tr := a.pl.Current()
	if tr == nil || !a.pl.Playing() {
		return
	}
	key := recentTrackKey(tr)
	if key == "" || key == a.playedKey {
		return
	}
	a.playedKey = key
	a.recordRecent(*tr)
}

// loadRecent reads the saved recent plays. When there is a window the read runs
// off the main thread and applies through post; at startup before a window
// exists it finishes synchronously so the first frame has the history.
func (a *app) loadRecent() {
	if a.recentLoaded || a.recentLoading {
		return
	}
	path, err := recentPath()
	if err != nil {
		a.recentLoaded = true
		return
	}
	a.recentLoading = true
	load := func() ([]recentPlay, [sha256.Size]byte, bool) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, [sha256.Size]byte{}, false
		}
		var entries []recentPlay
		if json.Unmarshal(b, &entries) != nil {
			return nil, [sha256.Size]byte{}, false
		}
		tracks := make([]qqmusic.Track, len(entries))
		for i := range entries {
			tracks[i] = entries[i].Track
		}
		qqmusic.RememberTracks(tracks)
		return entries, sha256.Sum256(b), true
	}
	apply := func(entries []recentPlay, digest [sha256.Size]byte, ok bool) {
		a.recentLoading = false
		if a.recentLoaded {
			return
		}
		a.recentLoaded = true
		if !ok {
			return
		}
		a.recentWrites.mu.Lock()
		if a.recentWrites.saved == ([sha256.Size]byte{}) && a.recentWrites.pending == nil {
			a.recentWrites.saved = digest
		}
		a.recentWrites.mu.Unlock()
		pending := len(a.recent) > 0
		if pending {
			a.recent = mergeRecent(a.recent, entries)
		} else {
			a.recent = normalizeRecent(entries)
		}
		if pending {
			a.saveRecent()
		}
	}
	if a.win == nil && a.postFn == nil {
		entries, digest, ok := load()
		apply(entries, digest, ok)
		return
	}
	go func() {
		entries, digest, ok := load()
		a.post(func() { apply(entries, digest, ok) })
	}()
}

// saveRecent keeps the current history, if it moved on since last kept.
func (a *app) saveRecent() {
	if a.quitting {
		defer a.recentWrites.wait()
	}
	if !a.recentLoaded {
		return
	}
	path, err := recentPath()
	if err != nil {
		return
	}
	a.recentWrites.submit(path, append([]recentPlay(nil), a.recent...))
}

type recentSave struct {
	path    string
	entries []recentPlay
}

// One worker writes snapshots in order, replacing queued work with the latest
// history. Shutdown waits on done without requiring a main-thread callback.
type recentWriter struct {
	mu      sync.Mutex
	pending *recentSave
	done    chan struct{}
	saved   [sha256.Size]byte
}

func (w *recentWriter) submit(path string, entries []recentPlay) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = &recentSave{path: path, entries: append([]recentPlay(nil), entries...)}
	if w.done == nil {
		w.done = make(chan struct{})
		go w.run()
	}
	return w.done
}

func (w *recentWriter) wait() {
	w.mu.Lock()
	done := w.done
	w.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (w *recentWriter) run() {
	for {
		w.mu.Lock()
		job, saved := w.pending, w.saved
		if job == nil {
			close(w.done)
			w.done = nil
			w.mu.Unlock()
			return
		}
		w.pending = nil
		w.mu.Unlock()

		entries := job.entries
		if entries == nil {
			entries = []recentPlay{}
		}
		b, err := json.Marshal(entries)
		if err != nil {
			continue
		}
		digest := sha256.Sum256(b)
		if digest == saved {
			continue
		}
		if os.WriteFile(job.path+".part", b, 0o600) != nil || os.Rename(job.path+".part", job.path) != nil {
			continue
		}
		w.mu.Lock()
		w.saved = digest
		w.mu.Unlock()
	}
}
