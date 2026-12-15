package audio

import (
	"errors"
	"runtime"
	"sync"
	"time"
)

// A device is the system's audio output, opened by openDevice to hold
// about ahead of what is heard.
type device interface {
	// write plays interleaved stereo frames after those written before,
	// waiting while the device holds enough already. An error closes the
	// device, and the output opens it again.
	write(samples []float32) error
	close()
}

// A drainingDevice waits for queued audio to be played. reopen reports that
// draining stopped the backend and a fresh session is needed before more audio.
type drainingDevice interface {
	drain() (reopen bool, err error)
}

// naturalDrain reports a primary natural EOF, or all remaining voices at EOF.
// It excludes user pauses/stops and never holds mu during a backend operation.
func naturalDrain() bool {
	mu.Lock()
	defer mu.Unlock()
	if !desktopAudioFeatures || len(voices) == 0 {
		return false
	}
	all := true
	for _, v := range voices {
		if v.closed || !v.playing || !v.finishing {
			all = false
			continue
		}
		// A primary track must keep its tail even while effects are active.
		if v.primary {
			return true
		}
	}
	return all
}

// idleClose is how long the output stays open with nothing playing.
// Exclusive sessions release faster on pause so other apps regain the device quickly.
const (
	idleClose          = 5 * time.Second
	exclusiveIdleClose = 800 * time.Millisecond
)

// Device lifecycle, guarded by mu. deviceRate describes the opened stream;
// outputRate is the requested rate and may change while a backend is opening.
type deviceState uint8

const (
	outputClosed deviceState = iota
	outputOpening
	outputReady
	outputClosing
)

var (
	outputDeviceID  string
	outputExclusive bool
	outputCfgGen    uint64

	outputState     = outputClosed
	deviceRate      int
	deviceBits      int
	deviceExclusive bool
	deviceID        string
	deviceName      string

	statusListeners []statusListener
	nextStatusID    uint64
)

type statusListener struct {
	id uint64
	fn func()
}

// OnStatusChange registers fn to run when the audio output opens, reopens,
// closes, or reports an error. off removes it.
func OnStatusChange(fn func()) (off func()) {
	ensureEndpointWatcher()
	mu.Lock()
	defer mu.Unlock()
	nextStatusID++
	id := nextStatusID
	statusListeners = append(statusListeners, statusListener{id, fn})
	return func() {
		mu.Lock()
		defer mu.Unlock()
		for i, l := range statusListeners {
			if l.id == id {
				statusListeners = append(statusListeners[:i], statusListeners[i+1:]...)
				break
			}
		}
	}
}

func notifyStatusChange() {
	mu.Lock()
	ls := append([]statusListener(nil), statusListeners...)
	mu.Unlock()
	for _, l := range ls {
		l.fn()
	}
}

// OutputDevice describes an active system audio output endpoint.
type OutputDevice struct {
	ID      string
	Name    string
	Default bool
}

// OutputStatus describes the currently active audio output session.
type OutputStatus struct {
	Rate       int
	Bits       int
	Exclusive  bool
	DeviceID   string
	DeviceName string
}

type statusDevice interface {
	status() (bits int, exclusive bool, deviceID, deviceName string)
}

type bufferedDevice interface {
	bufferFrames() int
}

// OutputDevices returns the available system audio output endpoints.
func OutputDevices() ([]OutputDevice, error) {
	return listOutputDevices()
}

// SetOutputDevice selects the preferred audio output endpoint by ID. An
// empty ID follows the system default output. An open output reopens.
func SetOutputDevice(id string) {
	mu.Lock()
	defer mu.Unlock()
	if outputDeviceID == id {
		return
	}
	outputDeviceID = id
	outputCfgGen++
	if len(voices) > 0 {
		wakeOutput()
	}
}

// OutputDeviceID returns the configured output endpoint ID, or "" for default.
func OutputDeviceID() string {
	mu.Lock()
	defer mu.Unlock()
	return outputDeviceID
}

// SetExclusive selects WASAPI exclusive mode on supported desktops. An open
// output reopens cleanly to apply the mode.
func SetExclusive(enabled bool) {
	mu.Lock()
	defer mu.Unlock()
	if outputExclusive == enabled {
		return
	}
	outputExclusive = enabled
	outputCfgGen++
	if len(voices) > 0 {
		wakeOutput()
	}
}

// Exclusive reports whether exclusive mode is configured.
func Exclusive() bool {
	mu.Lock()
	defer mu.Unlock()
	return outputExclusive
}

// Status returns the live opened output's parameters, with Rate == 0 when closed.
func Status() OutputStatus {
	mu.Lock()
	defer mu.Unlock()
	return OutputStatus{
		Rate:       deviceRate,
		Bits:       deviceBits,
		Exclusive:  deviceExclusive,
		DeviceID:   deviceID,
		DeviceName: deviceName,
	}
}

// playbackRateLocked reselects the rate from active source metadata before
// every open, including reopening after idle close, error or system wake.
// Exclude paused voices that are still fading out on the previous device.
func playbackRateLocked() int {
	if desktopAudioFeatures {
		if rate := wantedRateLocked(); rate != 0 {
			return rate
		}
	}
	return defaultOutputRate
}

// OutputRate returns the rate the output plays at, or 0 while no output
// is open.
func OutputRate() int {
	mu.Lock()
	defer mu.Unlock()
	return deviceRate
}

// preRollRequestedLocked excludes ordinary effects and platforms which do
// not support hardware pre-roll. The caller holds mu.
func preRollRequestedLocked() bool {
	if !desktopAudioFeatures {
		return false
	}
	for _, v := range voices {
		if v.playing && !v.closed && v.preRoll {
			return true
		}
	}
	return false
}

var (
	openOutput           = openDevice // tests replace it
	openOutputConfigured = openDeviceWithConfig

	wake     = make(chan struct{}, 1)
	runOnce  sync.Once
	testMode bool // tests mix by hand
)

// wakeOutput starts the output, or tells it a voice started. The caller
// holds mu.
func wakeOutput() {
	if testMode {
		return
	}
	runOnce.Do(func() { go run() })
	select {
	case wake <- struct{}{}:
	default:
	}
}

func active() bool {
	mu.Lock()
	defer mu.Unlock()
	return len(voices) > 0 && !testMode && shuttingDown == nil
}

// mixFor mixes into buf for an output open at latency lat, and reports
// whether anything plays; ok is false, and it mixes nothing, once tests
// mix by hand or the latency/rate/config changed. primary reports a primary voice
// rendering audio rather than waiting for a previously rendered natural tail.
func mixFor(buf []float32, lat Latency, want int, cfgGen uint64) (busy, ok, primary bool) {
	mu.Lock()
	defer mu.Unlock()
	if testMode || shuttingDown != nil || latency != lat || outputRate != want || outputCfgGen != cfgGen {
		return false, false, false
	}
	for _, v := range voices {
		primary = primary || v.primary && v.playing && !v.closed && !v.finishing
	}
	return mixLocked(buf, deviceRate), true, primary
}

// run opens the device while anything plays, and mixes into it.
func run() {
	for {
		for !active() {
			<-wake
		}
		playOutput()
	}
}

// playOutput owns one device session; only the output thread calls it.
func playOutput() {
	mu.Lock()
	if shuttingDown != nil {
		completeShutdownLocked(nil)
		mu.Unlock()
		return
	}
	outputRate = playbackRateLocked()
	lat, want := latency, outputRate
	wantDevice, wantExclusive, wantCfgGen := outputDeviceID, outputExclusive, outputCfgGen
	outputState = outputOpening
	mu.Unlock()
	openWith := func(ahead time.Duration, rate int) (device, int, int, error) {
		if wantDevice == "" && !wantExclusive {
			return openOutput(ahead, rate)
		}
		return openOutputConfigured(ahead, rate, wantDevice, wantExclusive)
	}
	dev, n, rate, err := openWith(lat.ahead(), want)
	if err != nil {
		if wantDevice == "" && !wantExclusive {
			if want != sampleRate {
				dev, n, rate, err = openWith(lat.ahead(), sampleRate)
			}
		} else {
			for _, candidate := range fallbackRates(want) {
				dev, n, rate, err = openWith(lat.ahead(), candidate)
				if err == nil {
					break
				}
			}
		}
	}
	if err != nil {
		setErr(err)
		dev, n, rate = newNullDevice(err != errUnsupported, want), max(want/100, 2), want
	} else {
		setErr(nil)
	}
	mu.Lock()
	outputState, deviceRate = outputReady, rate
	deviceBits, deviceExclusive, deviceID, deviceName = 0, false, "", ""
	if sd, ok := dev.(statusDevice); ok {
		deviceBits, deviceExclusive, deviceID, deviceName = sd.status()
	}
	if !testMode && shuttingDown == nil && outputRate == want && latency == lat && outputCfgGen == wantCfgGen {
		retirePausedFadesLocked()
		held, unheard = int64(lat.ahead())*int64(rate)/int64(time.Second), 0
		if bd, ok := dev.(bufferedDevice); ok {
			if bf := bd.bufferFrames(); bf > 0 {
				held = int64(bf)
			}
		}
		if err != nil {
			// Null output holds nothing.
			held = 0
		}
		warmupFrames = 0
		if preRollRequestedLocked() {
			warmupFrames = rate / 5
		}
		for _, v := range voices {
			v.marks = v.marks[:0]
			// Recalculate any running gain ramp at the new output rate.
			if v.rampLeft > 0 {
				v.rampLeft = rampFrames()
				for i := range v.step {
					v.step[i] = (v.target[i] - v.gain[i]) / float32(v.rampLeft)
				}
			}
		}
	}
	mu.Unlock()
	notifyStatusChange()
	buf := make([]float32, n*channels)
	var last [channels]float32
	naturalTailPlayed := false
	hasAudio := false
	var silentFrames int64
	var sessionErr error
	idle := time.Duration(0)
	idleLimit := idleClose
	if wantExclusive {
		idleLimit = exclusiveIdleClose
	}
	per := frames(int64(n), rate)
	for {
		busy, ok, primary := mixFor(buf, lat, want, wantCfgGen)
		if !ok {
			mu.Lock()
			quitting := shuttingDown != nil
			changing := !testMode && latency == lat && (outputRate != want || outputCfgGen != wantCfgGen)
			mu.Unlock()
			if quitting {
				sessionErr = finishShutdown(dev, rate, n, hasAudio, last)
			} else if changing && hasAudio && !naturalTailPlayed {
				if err := finishRateTransition(dev, rate, n, last); err != nil {
					setErr(err)
					sessionErr = err
				}
			}
			break
		}
		if primary {
			naturalTailPlayed = false
		}
		// Release the P before the blocking cCaller write, as upstream does.
		runtime.Gosched()
		if err := dev.write(buf); err != nil {
			// Lost, or a null device trying the real one again.
			sessionErr = err
			break
		}
		copy(last[:], buf[len(buf)-channels:])
		if !hasAudio {
			for _, s := range buf {
				if s != 0 {
					hasAudio = true
					break
				}
			}
		}
		// Once a full look-ahead of silence has passed, a paused/idle output
		// has no music left to fade or drain when the application quits.
		quiet := 0
		for i := len(buf) - channels; i >= 0; i -= channels {
			if buf[i] != 0 || buf[i+1] != 0 {
				break
			}
			quiet++
		}
		if quiet == n {
			silentFrames += int64(quiet)
		} else {
			silentFrames = int64(quiet)
		}
		if silentFrames >= max(int64(lat.ahead())*int64(rate)/int64(time.Second), 1) {
			hasAudio = false
		}
		if naturalDrain() {
			if d, ok := dev.(drainingDevice); ok {
				reopen, err := d.drain()
				if err != nil {
					setErr(err)
					sessionErr = err
					break
				}
				mu.Lock()
				unheard = 0
				// The natural tail was heard already; do not append a manual fade.
				naturalTailPlayed = true
				hasAudio = false
				if reopen {
					// Publish the heard tail before retiring the stopped backend.
					// An empty mix completes EOF without consuming the next song.
					mixLocked(nil, rate)
				}
				mu.Unlock()
				if reopen {
					break
				}
			}
		}
		if busy {
			idle = 0
		} else if idle += per; idle >= idleLimit {
			break
		}
	}
	mu.Lock()
	outputState = outputClosing
	mu.Unlock()
	dev.close()
	mu.Lock()
	outputState, deviceRate = outputClosed, 0
	deviceBits, deviceExclusive, deviceID, deviceName = 0, false, "", ""
	held, unheard = 0, 0
	completeShutdownLocked(sessionErr)
	mu.Unlock()
	notifyStatusChange()
}

// fallbackRates returns alternative sample rates in clock-family preference
// order when the target rate cannot open in exclusive or custom-device mode.
func fallbackRates(want int) []int {
	var rates []int
	add := func(r int) {
		if r == want {
			return
		}
		for _, existing := range rates {
			if existing == r {
				return
			}
		}
		rates = append(rates, r)
	}
	switch {
	case want%44100 == 0:
		for _, r := range []int{176400, 88200, 44100} {
			if r < want {
				add(r)
			}
		}
		add(44100)
		add(sampleRate)
	case want%48000 == 0:
		for _, r := range []int{192000, 96000, sampleRate} {
			if r < want {
				add(r)
			}
		}
		add(sampleRate)
		add(44100)
	default:
		add(sampleRate)
		add(44100)
	}
	return rates
}

// finishRateTransition gently brings the old output to zero before changing
// its rate. The source cursors are deliberately untouched: the old player may
// already be closed, and the new player must only run on its own output.
// This waits for the short output queue, not for the old song's natural EOF.
// Shutdown uses this only when paused audio still needs a short anti-click tail.
func finishRateTransition(dev device, rate, block int, last [channels]float32) error {
	d, canDrain := dev.(drainingDevice)
	if !desktopAudioFeatures || !canDrain {
		return nil
	}
	frames := max(rate/200, 1)
	tail := make([]float32, frames*channels)
	for i := range frames {
		gain := float32(frames-1-i) / float32(frames)
		for ch := range channels {
			tail[i*channels+ch] = last[ch] * gain
		}
	}
	// AudioQueue buffers have a fixed capacity, including at high rates.
	for len(tail) > 0 {
		n := min(len(tail), block*channels)
		if err := dev.write(tail[:n]); err != nil {
			return err
		}
		tail = tail[n:]
	}
	_, err := d.drain()
	return err
}

// A paused voice may still be fading out on the old output. That fade belongs
// to that session: replaying it after a new session's silence brings back a
// fragment of the previous song. Retire it without closing or seeking its
// source, so a later Play can still resume with the usual fade-in. Voices
// which are playing (including effects and natural EOF tails) stay intact.
// The caller holds mu; same-session pauses never pass through here.
func retirePausedFadesLocked() {
	if !desktopAudioFeatures {
		return
	}
	n := 0
	for _, v := range voices {
		if !v.playing && !v.closed {
			v.active, v.finishing = false, false
			v.gain, v.target, v.step = [4]float32{}, [4]float32{}, [4]float32{}
			v.rampLeft = 0
			if v.orphan {
				v.close()
			}
			continue
		}
		voices[n] = v
		n++
	}
	clear(voices[n:])
	voices = voices[:n]
}

var errUnsupported = errors.New("audio: no audio output on this platform")

// A nullDevice plays nothing, on time: players still end when they would
// have. One standing in for a device that failed to open fails after a
// while, so that the output tries the device again.
type nullDevice struct {
	rate  int
	next  time.Time
	retry time.Time
	// now and sleep are its clock, which tests replace.
	now   func() time.Time
	sleep func(time.Duration)
}

func newNullDevice(retry bool, rate int) *nullDevice {
	d := &nullDevice{rate: rate, next: time.Now(), now: time.Now, sleep: time.Sleep}
	if retry {
		d.retry = d.next.Add(2 * time.Second)
	}
	return d
}

var errRetry = errors.New("audio: try the device again")

func (d *nullDevice) write(samples []float32) error {
	now := d.now()
	if !d.retry.IsZero() && now.After(d.retry) {
		return errRetry
	}
	if now.Sub(d.next) > 100*time.Millisecond {
		// Behind, as after a sleep: don't hurry to catch up.
		d.next = now
	}
	d.next = d.next.Add(frames(int64(len(samples)/channels), d.rate))
	d.sleep(d.next.Sub(d.now()))
	return nil
}

func (d *nullDevice) close() {}
