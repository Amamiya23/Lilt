package app

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

type playHistoryClock struct {
	now   time.Time
	delay time.Duration
	fn    func()
	stops int
}

type playHistoryCall struct {
	songID   int64
	playedAt time.Time
}

type playHistoryHarness struct {
	app     *app
	clock   *playHistoryClock
	calls   chan playHistoryCall
	mu      sync.Mutex
	history []playHistoryCall
	errFn   func(context.Context, int64, time.Time) error
}

func newPlayHistoryHarness(t *testing.T) *playHistoryHarness {
	t.Helper()
	h := &playHistoryHarness{
		app:   newTestApp(),
		clock: &playHistoryClock{now: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)},
		calls: make(chan playHistoryCall, 16),
	}
	h.app.settings = defaultSettings()
	h.app.profile = &qqmusic.Profile{UserID: 10001, Nickname: "听众"}
	h.app.pl.Changed = h.app.playerChanged

	oldReport, oldNow, oldAfter := reportPlayHistory, playHistoryNow, playHistoryAfter
	t.Cleanup(func() {
		h.app.stopPlayHistory()
		reportPlayHistory, playHistoryNow, playHistoryAfter = oldReport, oldNow, oldAfter
	})

	playHistoryNow = func() time.Time { return h.clock.now }
	playHistoryAfter = func(d time.Duration, fn func()) func() {
		h.clock.delay = d
		h.clock.fn = fn
		active := true
		return func() {
			if active {
				active = false
				h.clock.stops++
				h.clock.fn = nil
			}
		}
	}
	reportPlayHistory = func(ctx context.Context, songID int64, playedAt time.Time) error {
		call := playHistoryCall{songID: songID, playedAt: playedAt}
		h.mu.Lock()
		h.history = append(h.history, call)
		errFn := h.errFn
		h.mu.Unlock()
		h.calls <- call
		if errFn != nil {
			return errFn(ctx, songID, playedAt)
		}
		return nil
	}
	return h
}

func (h *playHistoryHarness) advance(d time.Duration) {
	h.clock.now = h.clock.now.Add(d)
}

func (h *playHistoryHarness) fireTimer(t *testing.T) {
	t.Helper()
	if h.clock.fn == nil {
		t.Fatal("expected armed play history timer")
	}
	fn := h.clock.fn
	h.clock.fn = nil
	fn()
}

func (h *playHistoryHarness) waitCall(t *testing.T) playHistoryCall {
	t.Helper()
	select {
	case c := <-h.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for play history report")
		return playHistoryCall{}
	}
}

func (h *playHistoryHarness) expectNoCall(t *testing.T) {
	t.Helper()
	select {
	case c := <-h.calls:
		t.Fatalf("unexpected play history report: %+v", c)
	case <-time.After(30 * time.Millisecond):
	}
}

// Play history threshold caps regular songs at 10s while scaling cleanly for short interludes.
func TestPlayHistoryThreshold(t *testing.T) {
	for _, tc := range []struct {
		dur  time.Duration
		want time.Duration
	}{
		{0, 10 * time.Second},
		{240 * time.Second, 10 * time.Second},
		{20 * time.Second, 10 * time.Second},
		{16 * time.Second, 8 * time.Second},
		{6 * time.Second, 3 * time.Second},
		{4 * time.Second, 3 * time.Second},
		{2 * time.Second, 1 * time.Second},
		{1 * time.Second, 500 * time.Millisecond},
	} {
		if got := playHistoryThreshold(tc.dur); got != tc.want {
			t.Fatalf("playHistoryThreshold(%v) = %v, want %v", tc.dur, got, tc.want)
		}
	}
}

// Rapidly skipping tracks before the threshold never reports them; staying past the threshold reports once with start time.
func TestPlayHistoryThresholdAndRapidSkip(t *testing.T) {
	h := newPlayHistoryHarness(t)
	first := qqmusic.Track{ID: 101, Name: "跳过曲", Duration: 210000}
	second := qqmusic.Track{ID: 202, Name: "完整听", Duration: 180000}

	h.app.pl.Cue([]qqmusic.Track{first, second})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn == nil || h.clock.delay != 10*time.Second {
		t.Fatalf("first timer delay = %v, fn=%v", h.clock.delay, h.clock.fn != nil)
	}

	// Skip after 4 seconds: first track must not be reported.
	h.advance(4 * time.Second)
	h.app.pl.Cue([]qqmusic.Track{second})
	h.app.pl.Hold(0)
	secondStart := h.clock.now
	h.app.playerChanged()
	if h.clock.delay != 10*time.Second {
		t.Fatalf("second timer delay = %v, want 10s", h.clock.delay)
	}
	h.expectNoCall(t)

	// Listen to second track for 10 seconds -> reported once with its start timestamp.
	h.advance(10 * time.Second)
	h.fireTimer(t)
	got := h.waitCall(t)
	if got.songID != 202 || !got.playedAt.Equal(secondStart) {
		t.Fatalf("reported = %+v, want songID=202 playedAt=%v", got, secondStart)
	}
	h.expectNoCall(t)
}

// Very short interludes under 3 seconds still report once half the track has actively played.
func TestPlayHistoryShortInterlude(t *testing.T) {
	h := newPlayHistoryHarness(t)
	interlude := qqmusic.Track{ID: 303, Name: "过场", Duration: 2000}
	h.app.pl.Cue([]qqmusic.Track{interlude})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.delay != time.Second {
		t.Fatalf("interlude delay = %v, want 1s", h.clock.delay)
	}
	h.advance(time.Second)
	h.fireTimer(t)
	if got := h.waitCall(t); got.songID != 303 {
		t.Fatalf("reported = %+v, want 303", got)
	}
}

// Pausing freezes active time without firing, resuming finishes the remaining threshold, and seeks never fake or duplicate reports.
func TestPlayHistoryPauseResumeSeekDedup(t *testing.T) {
	h := newPlayHistoryHarness(t)
	h.app.pl.PlaybackFade = func() bool { return false }
	tr := qqmusic.Track{ID: 404, Name: "晴天", Duration: 269000}
	h.app.pl.Cue([]qqmusic.Track{tr})
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	defer out.Close()
	h.app.pl.Attach(out)
	start := h.clock.now
	h.app.playerChanged()

	// Seek forward to 2:00 after only 2 seconds of listening: must NOT immediately report.
	h.advance(2 * time.Second)
	h.app.pl.Seek(2 * time.Minute)
	h.expectNoCall(t)

	// Listen 4 more seconds (total 6s), then pause via real TogglePlay.
	h.advance(4 * time.Second)
	h.app.pl.TogglePlay()
	if h.clock.fn != nil {
		t.Fatal("timer remained armed while paused")
	}

	// Stay paused for 2 minutes: must not count toward active listening.
	h.advance(2 * time.Minute)
	h.expectNoCall(t)

	// Resume via real TogglePlay on the same play epoch -> remaining delay must be 4s.
	h.app.pl.TogglePlay()
	if h.clock.delay != 4*time.Second {
		t.Fatalf("remaining delay after resume = %v, want 4s", h.clock.delay)
	}

	// Finish the remaining 4 seconds -> reported once with original start time.
	h.advance(4 * time.Second)
	h.fireTimer(t)
	got := h.waitCall(t)
	if got.songID != 404 || !got.playedAt.Equal(start) {
		t.Fatalf("reported = %+v, want songID=404 playedAt=%v", got, start)
	}

	// Subsequent seeks, pauses, resumes, and change events on the same epoch never duplicate.
	h.app.pl.Seek(10 * time.Second)
	h.app.pl.TogglePlay()
	h.app.pl.TogglePlay()
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("re-armed timer for already-reported epoch")
	}
	h.expectNoCall(t)
}

// Replaying the same track on a new play epoch (such as RepeatOne or re-starting) reports again.
func TestPlayHistoryNewEpochReportsAgain(t *testing.T) {
	h := newPlayHistoryHarness(t)
	tr := qqmusic.Track{ID: 505, Name: "单曲循环", Duration: 200000}

	for attempt := 1; attempt <= 2; attempt++ {
		h.app.pl.Cue([]qqmusic.Track{tr})
		h.app.pl.Hold(0)
		h.app.playerChanged()
		h.advance(10 * time.Second)
		h.fireTimer(t)
		got := h.waitCall(t)
		if got.songID != 505 {
			t.Fatalf("attempt %d: reported = %+v, want 505", attempt, got)
		}
	}
}

// Local files, zero-ID tracks, unavailable/unplayable tracks, logged-out sessions, and errors are skipped;
// downloaded/cached positive-ID QQ tracks still report.
func TestPlayHistorySkipsIneligibleAndReportsFailuresSilently(t *testing.T) {
	h := newPlayHistoryHarness(t)

	// Local track (ID < 0)
	h.app.pl.Cue([]qqmusic.Track{{ID: -42, Name: "本地歌曲", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer for local track")
	}

	// Zero ID track
	h.app.pl.Cue([]qqmusic.Track{{ID: 0, MID: "mid-only", Name: "无 ID", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer for zero-ID track")
	}

	// Unavailable catalog track
	h.app.pl.Cue([]qqmusic.Track{{ID: 601, Name: "下架歌曲", Duration: 200000, Unavailable: true}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer for unavailable track")
	}

	// Paid-play track on a confirmed free account
	h.app.membership = membershipState{userID: 10001, level: qqmusic.MembershipFree, loaded: true}
	h.app.pl.Cue([]qqmusic.Track{{ID: 602, Name: "VIP 单曲", Duration: 200000, PaidPlay: true}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer for unplayable paid track")
	}

	// Player error state
	h.app.pl.Cue([]qqmusic.Track{{ID: 603, Name: "失败歌曲", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.pl.SetErr("网络错误")
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer while player has error")
	}
	h.app.pl.SetErr("")

	// Logged-out session
	h.app.profile = nil
	h.app.pl.Cue([]qqmusic.Track{{ID: 604, Name: "未登录", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer while logged out")
	}

	// Reporting error fails silently without showing a toast or interrupting playback.
	h.app.profile = &qqmusic.Profile{UserID: 10001}
	h.errFn = func(context.Context, int64, time.Time) error {
		return errors.New("network down")
	}
	h.app.pl.Cue([]qqmusic.Track{{ID: 605, Name: "缓存曲", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	h.advance(10 * time.Second)
	h.fireTimer(t)
	got := h.waitCall(t)
	if got.songID != 605 {
		t.Fatalf("reported = %+v, want 605", got)
	}
	if h.app.toast != "" {
		t.Fatalf("report failure leaked toast %q", h.app.toast)
	}
}

// Signing out or quitting cancels both pending timers and in-flight report contexts.
func TestPlayHistorySignOutAndQuitCancel(t *testing.T) {
	oldLogout := logout
	t.Cleanup(func() { logout = oldLogout })
	logout = func() {}

	h := newPlayHistoryHarness(t)
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	h.errFn = func(ctx context.Context, _ int64, _ time.Time) error {
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return ctx.Err()
	}

	h.app.pl.Cue([]qqmusic.Track{{ID: 707, Name: "退出取消", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	h.advance(10 * time.Second)
	h.fireTimer(t)
	<-started

	// Signing out must immediately cancel the in-flight report context.
	h.app.signOut()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("signOut did not cancel in-flight play history report")
	}

	// Quitting prevents new timers from arming.
	h.app.profile = &qqmusic.Profile{UserID: 10001}
	h.app.quitting = true
	h.app.pl.Cue([]qqmusic.Track{{ID: 708, Name: "关闭中", Duration: 200000}})
	h.app.pl.Hold(0)
	h.app.playerChanged()
	if h.clock.fn != nil {
		t.Fatal("armed timer while quitting")
	}
}

// Desktop and mobile play-history switches default ON, persist opt-out across launches,
// cancel pending reports when turned off, and settle with zero idle frames.
func TestPlayHistorySettingsToggle(t *testing.T) {
	// Legacy settings JSON without reportPlayHistory defaults ON.
	var legacy settings
	if err := json.Unmarshal([]byte(`{"quality":"exhigh"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if !legacy.reportPlayHistory() {
		t.Fatal("legacy settings without reportPlayHistory should default ON")
	}

	for _, tc := range []struct {
		name   string
		mobile bool
		width  float32
		height float32
	}{
		{"desktop", false, 560, 2000},
		{"mobile", true, 390, 1400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newPlayHistoryHarness(t)
			a := h.app
			a.mobile = tc.mobile
			a.settings.path = filepath.Join(t.TempDir(), "settings.json")

			// Start an active track so toggling OFF cancels its pending report timer.
			a.pl.Cue([]qqmusic.Track{{ID: 808, Name: "设置联动", Duration: 200000}})
			a.pl.Hold(0)
			a.playerChanged()
			if h.clock.fn == nil {
				t.Fatal("expected pending timer before toggling OFF")
			}

			view := a.settingsView
			if tc.mobile {
				a.route = route{page: pageSettings}
				view = a.mobileSettings
			}
			tt := ui.NewTester(view, tc.width, tc.height)
			defer tt.Close()
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()

			for _, want := range []bool{false, true, false} {
				if err := tt.Click("切换同步播放记录到 QQ 音乐"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(250 * time.Millisecond)
				tt.Frame()

				if got := a.settings.reportPlayHistory(); got != want {
					t.Fatalf("live reportPlayHistory = %t, want %t", got, want)
				}
				b, err := os.ReadFile(a.settings.path)
				if err != nil {
					t.Fatal(err)
				}
				var saved settings
				if err := json.Unmarshal(b, &saved); err != nil {
					t.Fatal(err)
				}
				if got := saved.reportPlayHistory(); got != want {
					t.Fatalf("saved reportPlayHistory = %t, want %t", got, want)
				}
				if !want && h.clock.fn != nil {
					t.Fatal("toggling OFF left play history timer armed")
				}
				if want && h.clock.fn == nil {
					t.Fatal("toggling ON did not resume tracking active track")
				}
			}

			// Idle frame check after animations settle.
			tt.Advance(400 * time.Millisecond)
			before := tt.Stats().Frames
			tt.Advance(400 * time.Millisecond)
			if frames := tt.Stats().Frames - before; frames != 0 {
				t.Fatalf("%s settings painted %d idle frames after settle", tc.name, frames)
			}
		})
	}
}

// With NM_FRAMES set, captures desktop and mobile Settings showing the play-history toggle.
func TestPlayHistorySettingsFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	savePNG := func(name string, tt *ui.Tester) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("write %s: %v, %v", name, err, closeErr)
		}
	}

	// Desktop Settings scrolled to 播放与音质
	a := newTestApp()
	a.settings = defaultSettings()
	a.route = route{page: pageSettings}
	ttDesktop := ui.NewTester(a.settingsView, 560, 760)
	defer ttDesktop.Close()
	ttDesktop.SetScale(2)
	ttDesktop.Frame()
	if bounds, ok := ttDesktop.Find("同步播放记录到 QQ 音乐"); ok && bounds.Y > 560 {
		ttDesktop.Wheel(ui.Point{X: 280, Y: 380}, 0, -(bounds.Y - 460), true, 0)
		ttDesktop.Frame()
	}
	ttDesktop.Advance(300 * time.Millisecond)
	savePNG("play-history-settings-desktop.png", ttDesktop)

	// Mobile Settings scrolled to 播放与音质
	am := newTestApp()
	am.mobile = true
	am.settings = defaultSettings()
	am.profile = &qqmusic.Profile{UserID: 10001, Nickname: "Amamiya"}
	am.route = route{page: pageSettings}
	ttMobile := ui.NewTester(am.mobileSettings, 390, 844)
	defer ttMobile.Close()
	ttMobile.SetScale(2)
	ttMobile.SetInsets(44, 0, 24, 0)
	ttMobile.Frame()
	if scroll := am.pageState().scroll; scroll != nil {
		scroll.ScrollTo(0, 320)
		ttMobile.Frame()
	}
	ttMobile.Advance(300 * time.Millisecond)
	savePNG("play-history-settings-mobile.png", ttMobile)
}
