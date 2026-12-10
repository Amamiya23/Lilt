package app

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Where playback was left is kept in session.json in the user data
// directory: on quitting, and every little while as it plays, in case the
// app does not get to quit.

func sessionPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// saveSession keeps where playback is, if it moved on since last kept.
func (a *app) saveSession() {
	if a.quitting {
		defer a.sessionWrites.wait()
	}
	s, ok := a.pl.Session()
	if !ok {
		return
	}
	path, err := sessionPath()
	if err != nil {
		return
	}
	a.sessionWrites.submit(path, s)
}

type sessionSave struct {
	path  string
	state player.Session
}

// One worker writes snapshots in order, replacing queued work with the latest
// snapshot. Shutdown waits on done without requiring a main-thread callback.
type sessionWriter struct {
	mu      sync.Mutex
	pending *sessionSave
	done    chan struct{}
	saved   [sha256.Size]byte // digest of the last saved JSON
}

func (w *sessionWriter) submit(path string, s player.Session) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = &sessionSave{path, s}
	if w.done == nil {
		w.done = make(chan struct{})
		go w.run()
	}
	return w.done
}

func (w *sessionWriter) wait() {
	w.mu.Lock()
	done := w.done
	w.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (w *sessionWriter) run() {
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

		b, err := json.Marshal(job.state)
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

// sessionEvery is how long after playback changed, and how often as it
// plays, the session is kept.
const sessionEvery = 30 * time.Second

// keepSession saves the session a while after playback changed, and every
// while again as it plays. Paused, nothing is due, and the app sleeps.
func (a *app) keepSession() {
	if a.sessionDue {
		return
	}
	a.sessionDue = true
	sessionAfter(sessionEvery, func() {
		a.sessionDue = false
		a.saveSession()
		if a.pl.Playing() {
			a.keepSession()
		}
	})
}

// sessionAfter runs fn on the main thread after d, without redrawing a
// window as Update would.
var sessionAfter = func(d time.Duration, fn func()) {
	time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
}

// restoreSession picks up playback where it was left, paused, once the
// listener's session is back: the songs they may play depend on it.
// File read, JSON decode, and hashing run off the UI thread so startup
// stays responsive even with a large saved queue.
func (a *app) restoreSession() {
	if a.restored {
		return
	}
	a.restored = true
	path, err := sessionPath()
	if err != nil {
		return
	}
	apply := func(s player.Session, digest [sha256.Size]byte) {
		if a.pl == nil || a.pl.Current() != nil {
			return
		}
		a.sessionWrites.mu.Lock()
		if a.sessionWrites.saved == ([sha256.Size]byte{}) && a.sessionWrites.pending == nil {
			a.sessionWrites.saved = digest
		}
		a.sessionWrites.mu.Unlock()
		a.pl.Restore(s)
		if s.Radio != "" && a.pl.Current() != nil {
			a.pl.AttachRadio(s.Radio, a.radioFeed(s.Radio))
		}
	}
	load := func() (player.Session, [sha256.Size]byte, bool) {
		b, err := os.ReadFile(path)
		if err != nil {
			return player.Session{}, [sha256.Size]byte{}, false
		}
		var s player.Session
		if json.Unmarshal(b, &s) != nil {
			return player.Session{}, [sha256.Size]byte{}, false
		}
		digest := sha256.Sum256(b)
		qqmusic.RememberTracks(s.Queue)
		return s, digest, true
	}
	if a.win == nil && a.postFn == nil {
		if s, digest, ok := load(); ok {
			apply(s, digest)
		}
		return
	}
	go func() {
		s, digest, ok := load()
		if !ok {
			return
		}
		a.post(func() { apply(s, digest) })
	}()
}
