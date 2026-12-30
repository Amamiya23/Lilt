package app

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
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

type recentPlay = qqmusic.RecentSong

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
	a.setLocalRecent(mergeRecent([]recentPlay{{Track: tr, PlayedAt: time.Now()}}, a.localRecent()))
	// playerChanged publishes the binding update after recording the play.
	if a.route.page == pageRecent || a.route.page == pageLibrary {
		a.pageChanges++
	}
	a.saveRecent()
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

// loadRecent runs before the first window opens. Older versions wrote a
// single array. Keep it visible until the saved account is restored.
func (a *app) loadRecent() {
	if a.recentLoaded {
		return
	}
	a.recentLoaded = true
	path, err := recentPath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var accounts map[int64]recentHistory
	if json.Unmarshal(b, &accounts) == nil && accounts != nil {
		a.recentSync.accounts = accounts
		a.recent = accounts[0].Local
	} else {
		var entries []recentPlay
		if json.Unmarshal(b, &entries) != nil {
			return
		}
		a.recent = normalizeRecent(entries)
		a.recentSync.legacy = true
	}
	a.recentWrites.saved = sha256.Sum256(b)
	qqmusic.RememberTracks(a.recentTracks())
}

// History slices are replaced, never edited by the UI after submission.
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
	st := &a.recentSync
	var data any
	if st.accounts != nil {
		if !st.enabled {
			st.accounts[st.uid] = recentHistory{Local: a.recent}
		}
		data = maps.Clone(st.accounts)
	} else {
		data = append([]recentPlay{}, a.recent...)
	}
	a.recentWrites.submit(path, data)
}

type recentSave struct {
	path string
	data any
}

// One worker writes snapshots in order, replacing queued work with the latest
// history. Shutdown waits on done without requiring a main-thread callback.
type recentWriter struct {
	mu      sync.Mutex
	pending *recentSave
	done    chan struct{}
	saved   [sha256.Size]byte
}

func (w *recentWriter) submit(path string, data any) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = &recentSave{path: path, data: data}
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

		b, err := json.Marshal(job.data)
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
