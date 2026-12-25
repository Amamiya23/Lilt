package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Desktop playback holds Power.KeepRunning on AC power across loading, playing, pause fade-out, and shutdown fade; battery, post-quit callbacks, and mobile skip or release it.
func TestDesktopKeepRunningFollowsPlaybackLifecycle(t *testing.T) {
	if !supportsDesktopKeepRunning {
		t.Skip("KeepRunning is unused on this platform")
	}
	origAcquire := acquireKeepRunning
	origAC := acPowerOnline
	origInvalidate := invalidateWindow
	origShutdown := shutdownAudio
	defer func() {
		acquireKeepRunning = origAcquire
		acPowerOnline = origAC
		invalidateWindow = origInvalidate
		shutdownAudio = origShutdown
	}()
	invalidateWindow = func(*mygo.Window) {}
	onAC := true
	acPowerOnline = func() bool { return onAC }

	acquires, releases := 0, 0
	acquireKeepRunning = func(reason string) func() {
		if reason == "" {
			t.Fatal("expected non-empty KeepRunning reason")
		}
		acquires++
		released := false
		return func() {
			if released {
				t.Fatal("KeepRunning release called twice")
			}
			released = true
			releases++
		}
	}

	a := newTestApp()
	a.win = new(mygo.Window)
	a.pl.Changed = a.playerChanged
	a.pl.PlaybackFade = func() bool { return true }

	// Case 1: Loading on AC acquires once; SuspendForCacheMove while loading (and paused) releases it.
	a.pl.PlayQueue([]qqmusic.Track{{ID: -1, Name: "测试歌曲"}}, 0)
	if acquires != 1 || releases != 0 {
		t.Fatalf("after PlayQueue on AC: acquires=%d releases=%d, want 1/0", acquires, releases)
	}
	a.syncKeepRunning()
	if acquires != 1 || releases != 0 {
		t.Fatalf("after redundant sync: acquires=%d releases=%d, want 1/0", acquires, releases)
	}
	a.pl.TogglePlay() // pause while still loading
	wait, _ := a.pl.SuspendForCacheMove()
	wait(context.Background())
	if acquires != 1 || releases != 1 {
		t.Fatalf("after SuspendForCacheMove while loading: acquires=%d releases=%d, want 1/1", acquires, releases)
	}

	// Case 2: Battery skips KeepRunning; plugging in mid-track acquires it; unplugging releases it immediately.
	onAC = false
	a.pl.PlayQueue([]qqmusic.Track{{ID: -5, Name: "电池测试"}}, 0)
	if acquires != 1 || releases != 1 {
		t.Fatalf("on battery should not acquire KeepRunning: acquires=%d releases=%d", acquires, releases)
	}
	onAC = true
	a.syncKeepRunning()
	if acquires != 2 || releases != 1 {
		t.Fatalf("plugging in AC did not acquire KeepRunning: acquires=%d releases=%d", acquires, releases)
	}
	onAC = false
	a.syncKeepRunning()
	if acquires != 2 || releases != 2 {
		t.Fatalf("unplugging AC did not release KeepRunning: acquires=%d releases=%d", acquires, releases)
	}
	a.pl.Remove(0)
	onAC = true

	// Case 3: Quit on AC keeps KeepRunning held until finishAudio completes shutdownAudio, and post-quit callbacks never re-acquire it (regression for L1).
	a.pl.PlayQueue([]qqmusic.Track{{ID: -2, Name: "第二首"}}, 0)
	defer a.pl.Remove(0)
	if acquires != 3 || releases != 2 {
		t.Fatalf("after AC PlayQueue: acquires=%d releases=%d, want 3/2", acquires, releases)
	}
	a.quitting = true
	a.syncKeepRunning()
	if releases != 2 {
		t.Fatalf("KeepRunning released before shutdown audio fade: releases=%d", releases)
	}
	heldDuringShutdown := false
	shutdownAudio = func(context.Context, time.Duration) error {
		heldDuringShutdown = a.keepRunning != nil
		return nil
	}
	a.finishAudio()
	if !heldDuringShutdown {
		t.Fatal("KeepRunning was not held during shutdownAudio")
	}
	if acquires != 3 || releases != 3 {
		t.Fatalf("after finishAudio: acquires=%d releases=%d, want 3/3", acquires, releases)
	}
	a.playerChanged()
	if acquires != 3 || a.keepRunning != nil {
		t.Fatalf("queued callback after quit re-acquired KeepRunning: acquires=%d held=%v", acquires, a.keepRunning != nil)
	}

	// Case 4: Real pause fade-out on AC keeps KeepRunning active until the fade completes and pauses output.
	posts := make(chan func(), 16)
	b := newTestApp()
	b.win = new(mygo.Window)
	b.pl = player.New(func(fn func()) { posts <- fn })
	b.pl.Changed = b.playerChanged
	b.pl.PlaybackFade = func() bool { return true }
	b.pl.SetVolume(0)
	flacPath := filepath.Join("..", "player", "testdata", "seek.flac")
	b.pl.Offline = func(id int64) (string, bool) {
		if id == -4 {
			return flacPath, true
		}
		return "", false
	}
	b.pl.PlayQueue([]qqmusic.Track{{ID: -4, Name: "淡出测试"}}, 0)
	defer b.pl.Remove(0)
	deadline := time.After(3 * time.Second)
	for !b.pl.Ready() {
		select {
		case fn := <-posts:
			fn()
		case <-deadline:
			t.Fatal("timed out waiting for local FLAC track to load")
		}
	}
	if b.keepRunning == nil {
		t.Fatal("KeepRunning not held while local FLAC plays on AC")
	}
	b.pl.TogglePlay() // starts 750ms fade-out
	if b.pl.Playing() || !b.pl.ActiveAudio() || b.keepRunning == nil {
		t.Fatalf("KeepRunning dropped during pause fade-out: playing=%v activeAudio=%v held=%v",
			b.pl.Playing(), b.pl.ActiveAudio(), b.keepRunning != nil)
	}
	fadeDeadline := time.After(3 * time.Second)
	for b.keepRunning != nil {
		select {
		case fn := <-posts:
			fn()
		case <-fadeDeadline:
			t.Fatal("KeepRunning was not released after pause fade-out completed")
		}
	}

	// Case 5: Mobile never acquires desktop KeepRunning (it uses mobilemedia foreground service).
	m := newTestApp()
	m.mobile = true
	m.win = new(mygo.Window)
	m.pl.Changed = m.playerChanged
	m.pl.PlayQueue([]qqmusic.Track{{ID: -3, Name: "移动端歌曲"}}, 0)
	defer m.pl.Remove(0)
	if acquires != 4 || releases != 4 {
		t.Fatalf("mobile or cleanup count mismatch: acquires=%d releases=%d, want 4/4", acquires, releases)
	}
}
