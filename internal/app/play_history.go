package app

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/qqmusic"
)

const (
	playHistoryMaxThreshold = 10 * time.Second
	playHistoryMinThreshold = 3 * time.Second
	playHistoryJitterGrace  = 20 * time.Millisecond
	playHistoryTimeout      = 15 * time.Second
	playHistoryQueueCap     = 8
)

// Package-level hooks replaced by tests for deterministic timing and offline assertions.
var (
	reportPlayHistory = qqmusic.ReportPlayHistoryContext
	playHistoryNow    = time.Now
	playHistoryAfter  = func(d time.Duration, fn func()) func() {
		t := time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
		return func() { t.Stop() }
	}
)

// playHistoryThreshold returns how long a track must actively play before being
// reported to QQ Music: 10s for regular songs, down to half the duration for
// short tracks and interludes.
func playHistoryThreshold(duration time.Duration) time.Duration {
	if duration <= 0 {
		return playHistoryMaxThreshold
	}
	half := duration / 2
	if half <= 0 {
		return time.Second
	}
	if duration < playHistoryMinThreshold {
		return half
	}
	return min(playHistoryMaxThreshold, max(playHistoryMinThreshold, half))
}

type playHistoryJob struct {
	deletion bool
	run      func(context.Context)
}

// playHistoryWorker serializes outbound reports in a bounded background queue
// so reporting never blocks playback, leaks goroutines, or outlives logout/quit.
type playHistoryWorker struct {
	mu      sync.Mutex
	queue   []playHistoryJob
	running bool
	ctx     context.Context
	cancel  context.CancelFunc
}

func (w *playHistoryWorker) enqueue(job playHistoryJob) {
	w.mu.Lock()
	if w.ctx == nil {
		w.ctx, w.cancel = context.WithCancel(context.Background())
	}
	// Never drop a user-requested deletion behind routine reports.
	if len(w.queue) >= playHistoryQueueCap {
		for i, pending := range w.queue {
			if !pending.deletion {
				w.queue = append(w.queue[:i], w.queue[i+1:]...)
				break
			}
		}
	}
	w.queue = append(w.queue, job)
	if !w.running {
		w.running = true
		go w.run()
	}
	w.mu.Unlock()
}

func (w *playHistoryWorker) cancelAll() {
	w.mu.Lock()
	w.queue = nil
	if w.cancel != nil {
		w.cancel()
		w.ctx, w.cancel = nil, nil
	}
	w.mu.Unlock()
}

func (w *playHistoryWorker) run() {
	for {
		w.mu.Lock()
		if len(w.queue) == 0 || w.ctx == nil {
			w.running = false
			w.mu.Unlock()
			return
		}
		job := w.queue[0]
		copy(w.queue, w.queue[1:])
		w.queue[len(w.queue)-1] = playHistoryJob{}
		w.queue = w.queue[:len(w.queue)-1]
		parent := w.ctx
		w.mu.Unlock()

		if parent.Err() != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(parent, playHistoryTimeout)
		job.run(ctx)
		cancel()
	}
}

// playHistoryState tracks the current playback occurrence on the main thread
// and triggers a single cloud report once active listening crosses the threshold.
type playHistoryState struct {
	epoch       uint64
	trackID     int64
	duration    time.Duration
	startedAt   time.Time
	resumedAt   time.Time
	accumulated time.Duration
	reported    bool
	timerGen    uint64
	stopTimer   func()
	worker      playHistoryWorker
}

func (h *playHistoryState) cancelTimer() {
	h.timerGen++
	if h.stopTimer != nil {
		h.stopTimer()
		h.stopTimer = nil
	}
}

func (h *playHistoryState) clearCurrent() {
	h.cancelTimer()
	h.epoch = 0
	h.trackID = 0
	h.duration = 0
	h.startedAt = time.Time{}
	h.resumedAt = time.Time{}
	h.accumulated = 0
	h.reported = false
}

func (a *app) canReportPlayHistory(tr *qqmusic.Track) bool {
	if tr == nil || tr.ID <= 0 || tr.Unavailable {
		return false
	}
	if tr.PaidPlay && !a.canPlay(tr) {
		return false
	}
	return true
}

func (a *app) notePlayHistory() {
	h := &a.playHistory
	if a.quitting || a.pl == nil || !a.settings.reportPlayHistory() || a.profile == nil {
		h.cancelTimer()
		h.resumedAt = time.Time{}
		return
	}
	tr := a.pl.Current()
	if !a.canReportPlayHistory(tr) {
		h.clearCurrent()
		return
	}
	epoch := a.pl.PlayEpoch()
	if epoch != h.epoch || tr.ID != h.trackID {
		h.cancelTimer()
		h.epoch = epoch
		h.trackID = tr.ID
		h.duration = tr.Length()
		h.startedAt = time.Time{}
		h.resumedAt = time.Time{}
		h.accumulated = 0
		h.reported = false
	}
	if h.reported {
		h.cancelTimer()
		return
	}
	active := a.pl.Playing() && !a.pl.Loading() && a.pl.Err() == ""
	if !active {
		if !h.resumedAt.IsZero() {
			if dt := playHistoryNow().Sub(h.resumedAt); dt > 0 {
				h.accumulated += dt
			}
			h.resumedAt = time.Time{}
		}
		h.cancelTimer()
		return
	}
	now := playHistoryNow()
	if h.startedAt.IsZero() {
		h.startedAt = now
	}
	if !h.resumedAt.IsZero() {
		if dt := now.Sub(h.resumedAt); dt > 0 {
			h.accumulated += dt
		}
	}
	h.resumedAt = now
	threshold := playHistoryThreshold(h.duration)
	if h.accumulated >= threshold {
		a.dispatchPlayHistory()
		return
	}
	if h.stopTimer != nil {
		return
	}
	a.armPlayHistoryTimer(threshold - h.accumulated)
}

func (a *app) armPlayHistoryTimer(delay time.Duration) {
	h := &a.playHistory
	h.timerGen++
	gen := h.timerGen
	h.stopTimer = playHistoryAfter(delay, func() {
		a.playHistoryTimerFired(gen)
	})
}

func (a *app) playHistoryTimerFired(gen uint64) {
	h := &a.playHistory
	if gen != h.timerGen || h.reported {
		return
	}
	h.stopTimer = nil
	if a.quitting || a.pl == nil || !a.settings.reportPlayHistory() || a.profile == nil {
		h.resumedAt = time.Time{}
		return
	}
	tr := a.pl.Current()
	if !a.canReportPlayHistory(tr) || a.pl.PlayEpoch() != h.epoch || tr.ID != h.trackID {
		return
	}
	if !a.pl.Playing() || a.pl.Loading() || a.pl.Err() != "" {
		h.resumedAt = time.Time{}
		return
	}
	now := playHistoryNow()
	if !h.resumedAt.IsZero() {
		if dt := now.Sub(h.resumedAt); dt > 0 {
			h.accumulated += dt
		}
		h.resumedAt = now
	}
	threshold := playHistoryThreshold(h.duration)
	if h.accumulated+playHistoryJitterGrace < threshold {
		a.armPlayHistoryTimer(threshold - h.accumulated)
		return
	}
	a.dispatchPlayHistory()
}

func (a *app) dispatchPlayHistory() {
	h := &a.playHistory
	if h.reported || h.trackID <= 0 {
		return
	}
	h.reported = true
	h.cancelTimer()
	h.resumedAt = time.Time{}
	playedAt := h.startedAt
	if playedAt.IsZero() {
		playedAt = playHistoryNow()
	}
	id, report := h.trackID, reportPlayHistory
	h.worker.enqueue(playHistoryJob{run: func(ctx context.Context) { _ = report(ctx, id, playedAt) }})
}

func (a *app) setPlayHistorySync(enabled bool) {
	a.settings.ReportPlayHistory = &enabled
	a.selectRecentAccount()
	if enabled {
		a.refreshRecent()
		a.notePlayHistory()
	} else {
		a.resetPlayHistory()
	}
}

func (a *app) resetPlayHistory() {
	a.playHistory.clearCurrent()
	a.playHistory.worker.cancelAll()
}

func (a *app) stopPlayHistory() {
	a.resetPlayHistory()
}
