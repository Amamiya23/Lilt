//go:build (darwin && !ios) || (((linux && !android) || windows) && (amd64 || arm64))

package audio

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Position and Playing read atomic snapshots without blocking on audio.mu, preventing UI-thread priority inversion.
func TestPositionAndPlayingAreLockFree(t *testing.T) {
	resetOutputTest(t)
	p := testSong(48000).SetPreRoll(false)
	p.Play()
	mixTest(make([]float32, 480*channels))

	mu.Lock()
	done := make(chan struct{})
	var pos time.Duration
	var playing bool
	go func() {
		pos = p.Position()
		playing = p.Playing()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		mu.Unlock()
		t.Fatal("Position() or Playing() blocked on audio.mu")
	}
	mu.Unlock()
	if !playing || pos != 10*time.Millisecond {
		t.Fatalf("playing=%v pos=%v, want true / 10ms", playing, pos)
	}
}

// Pausing with Playback latency keeps advancing atomic Position() until queued audio has been heard (regression for H2).
func TestPausedPositionAdvancesThroughQueuedLatency(t *testing.T) {
	resetOutputTest(t)
	const rate = 48000
	p := NewSound(rate, channels, make([]float32, 2*rate*channels)).NewPlayer().SetPreRoll(false)
	p.Play()
	mu.Lock()
	held = int64(LatencyPlayback.ahead()) * rate / int64(time.Second) // 12000 frames = 250 ms
	mu.Unlock()

	chunk := make([]float32, (rate/100)*channels) // 10 ms = 480 frames
	// Mix 500 ms so 250 ms is heard and 250 ms is queued in the device.
	for range 50 {
		mixTest(chunk)
	}
	if got := p.Position(); got != 250*time.Millisecond {
		t.Fatalf("before pause: pos = %v, want 250ms", got)
	}
	p.Pause()
	// Mix 300 ms more so the 5 ms fade-out completes and all 250 ms of queued audio is heard.
	for range 30 {
		mixTest(chunk)
	}
	// Expected final audible position: 500ms already mixed + 5ms pause ramp = 505ms.
	if got, want := p.Position(), 505*time.Millisecond; got != want {
		t.Fatalf("after queued audio played out: pos = %v, want %v", got, want)
	}
	if len(trailing) != 0 {
		t.Fatalf("trailing voices not pruned after draining: %d", len(trailing))
	}
}

// Creating players concurrently while mix advances the output clock does not touch global mixed/unheard without mu (regression for H1).
func TestConcurrentNewPlayerDuringMix(t *testing.T) {
	resetOutputTest(t)
	s := NewSound(48000, channels, make([]float32, 48000*channels))
	active := s.NewPlayer().SetPreRoll(false)
	active.Play()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			p := s.NewPlayer()
			if p.Position() != 0 {
				t.Errorf("new player initial position = %v, want 0", p.Position())
			}
		}
	}()
	buf := make([]float32, 480*channels)
	for range 100 {
		mixTest(buf)
	}
	wg.Wait()
}

// Natural EOF keeps Playing() true continuously until the queued tail is heard without exposing a transient false (regression for M2).
func TestNaturalEOFPlayingNeverFlickersFalse(t *testing.T) {
	resetOutputTest(t)
	const rate = 48000
	p := NewSound(rate, channels, make([]float32, 480*channels)).NewPlayer().SetPreRoll(false)
	p.Play()
	mu.Lock()
	held = 4800 // 100 ms look-ahead
	mu.Unlock()

	buf := make([]float32, 960*channels) // 20 ms: reaches natural EOF inside playFrames() while tail is still queued
	var sawFalseWhileFinishing bool
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if !p.Playing() {
					sawFalseWhileFinishing = true
				}
			}
		}
	}()
	mixTest(buf)
	close(stop)
	wg.Wait()
	if sawFalseWhileFinishing || !p.Playing() {
		t.Fatalf("Playing() flickered false before queued EOF tail was heard (sawFalse=%v playing=%v)", sawFalseWhileFinishing, p.Playing())
	}
}

// Seeking to EOF at 192 kHz with 512-frame buffers spans multiple buffers for the 5 ms seek ramp and must keep Playing() true throughout.
func TestSeekToEOFMultiBufferRampKeepsPlayingTrue(t *testing.T) {
	resetOutputTest(t)
	const rate = 192000
	samples := make([]float32, rate*channels)
	for i := range samples {
		samples[i] = 0.25
	}
	p := NewSound(rate, channels, samples).NewPlayer().SetPreRoll(false)
	p.Play()
	mu.Lock()
	held = rate / 4 // 250 ms look-ahead (48000 frames)
	mu.Unlock()

	buf := make([]float32, 512*channels)
	mixTest(buf)
	// Seek directly to EOF: 5 ms ramp at 192 kHz is 960 frames (> 512).
	p.Seek(time.Second)
	for block := 1; block <= 3; block++ {
		mixTest(buf)
		if !p.Playing() {
			t.Fatalf("block %d: Playing() returned false while seek ramp / EOF tail was still queued (finishing=%v rampLeft=%d)",
				block, p.v.finishing, p.v.seekRampLeft)
		}
	}
	if !p.v.finishing || p.v.seekRampLeft != 0 {
		t.Fatalf("after 3 blocks: finishing=%v seekRampLeft=%d, want true / 0", p.v.finishing, p.v.seekRampLeft)
	}
}

// Shutdown with zero fade drains queued playback and updates Position() to the final drained position.
func TestShutdownWithoutFadeSyncsPosition(t *testing.T) {
	resetOutputTest(t)
	SetLatency(LatencyPlayback)
	const rate = 48000
	p := testSong(rate).SetPreRoll(false).SetPrimary(true)
	p.Play()
	runOnce.Do(func() {})
	testMode = false

	d := &rateTestDevice{}
	writes := 0
	var shutdownDone chan error
	openOutput = func(_ time.Duration, r int) (device, int, int, error) {
		return d, r / 100, r, nil
	}
	d.writeFn = func([]float32) error {
		writes++
		if writes == 50 {
			// After mixing 500 ms (with 250 ms still queued in device), trigger zero-fade Shutdown.
			shutdownDone = make(chan error, 1)
			go func() {
				shutdownDone <- Shutdown(context.Background(), 0)
			}()
			for {
				mu.Lock()
				started := shuttingDown != nil
				mu.Unlock()
				if started {
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
		return nil
	}
	playOutput()
	if err := <-shutdownDone; err != nil {
		t.Fatalf("Shutdown(0) error = %v", err)
	}
	if got, want := p.Position(), 500*time.Millisecond; got != want {
		t.Fatalf("after zero-fade Shutdown: Position() = %v, want %v", got, want)
	}
}
