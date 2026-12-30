package player

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"

	"lilt/internal/localmusic"
	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"
)

type RepeatMode int

const (
	RepeatOff RepeatMode = iota
	RepeatAll
	RepeatOne
)

const (
	NormalizeOff      = "off"
	NormalizeQuiet    = "quiet"
	NormalizeStandard = "standard"
	NormalizeHigh     = "high"
)

// Player plays a queue of tracks. Its methods run on the main thread;
// loading happens on goroutines, whose results post brings back there.
type Player struct {
	// CanPlay checks current account access on the main thread without changing queue order.
	CanPlay func(*qqmusic.Track) bool
	post    func(func())
	// Quality returns the stream level to load, as the settings say.
	Quality func() string
	// Normalize returns the volume-balance mode, as the settings say.
	Normalize func() string
	// PlaybackFade reports whether playback operations should fade.
	PlaybackFade func() bool
	// Media receives what the system's media controls show. Nil uses
	// MyGo's cross-platform integration.
	Media Media
	// Cache keeps the songs played, if set.
	Cache *Cache
	// Offline returns a downloaded file for a track, preferred over the
	// song cache and network stream.
	Offline func(id int64) (path string, ok bool)
	// OfflineCover returns a downloaded cover for a track, preferred over
	// the cover cache and network.
	OfflineCover func(t qqmusic.Track) (cover []byte, ok bool)
	// OfflineLyrics returns downloaded lyrics for a track, preferred over
	// the lyrics cache and network.
	OfflineLyrics func(id int64) (lrc, trans, timed string, ok bool)
	// OfflineLoudness returns downloaded loudness for a track, preferred
	// over the network.
	OfflineLoudness func(id int64) (qqmusic.Loudness, bool)
	// LocalLyrics returns lyrics for an imported local track.
	LocalLyrics func(ctx context.Context, t qqmusic.Track) (lrc, trans, timed string, ok bool)
	// Changed, if set, hears that what plays, where it is or whether it
	// plays changed.
	Changed func()

	queue   []qqmusic.Track
	order   []int // the queue's indices in play order: shuffled or not
	at      int   // where in order the current track is, -1 for none
	shuffle bool
	repeat  RepeatMode
	volume  float64

	queueVersion     uint64
	queueSession     uint64 // changes only when replacing the queue, invalidating pending undos
	sessionSnapVer   uint64
	sessionSnapQueue []qqmusic.Track
	sessionSnapOrder []int

	// A radio goes on with the tracks its feed gives, as the queue nears
	// its end, for as long as nothing else is played.
	radio    string
	feed     func(got func([]qqmusic.Track))
	radioGen int           // counts radios, to drop what an old one gives
	feeding  bool          // the feed is asked
	awaiting bool          // at the queue's end, for what the feed gives
	radioIDs map[int64]int // queue membership, including manually queued duplicates

	track       *qqmusic.Track
	out         *audio.Player
	stream      stream
	info        *qqmusic.Stream // what the current track streams
	fade        fader
	loading     bool
	playing     bool // what the listener wants: false while paused
	err         string
	gen           int    // counts loads, to drop the results of stale ones
	playEpoch     uint64 // counts distinct play occurrences (loads, repeat-one loops, restarts)
	keepPlayEpoch bool
	playRequest   uint64 // pending queue selection, independent of the current stream
	trackCtx    context.Context
	cancelTrack context.CancelFunc

	lyrics       []lyrics.Line
	lyricsLoaded bool
	instrumental bool

	// pending holds a seek asked for while the track loads.
	pending time.Duration
	// A seek playing fades out, then lands, then fades in: meanwhile the
	// position is where it goes.
	seeking bool
	seekTo  time.Duration
	seekGen int
}

func New(post func(func())) *Player {
	p := &Player{post: post, at: -1, volume: 0.8}
	// Music, mixed far enough ahead to play on while macOS keeps the app
	// waiting, as it does while its appearance changes.
	audio.SetLatency(audio.LatencyPlayback)
	// The media keys, and the controls of Control Center.
	mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, pos time.Duration) {
		switch cmd {
		case mygo.MediaPlay, mygo.MediaPause:
			if (cmd == mygo.MediaPlay) != p.playing {
				p.TogglePlay()
			}
		case mygo.MediaNext:
			p.Next()
		case mygo.MediaPrevious:
			p.Prev()
		case mygo.MediaSeek:
			p.Seek(pos)
		}
		p.post(func() {})
	})
	return p
}

// ActiveCachePath returns the file currently used by the playback stream.
func (p *Player) ActiveCachePath() string {
	if p == nil || p.stream == nil {
		return ""
	}
	d, _ := p.stream.source()
	if d == nil {
		return ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file == nil {
		return ""
	}
	return d.file.Name()
}

// SuspendForCacheMove detaches the active playback stream so open cache files
// can be moved cleanly on Windows. wait closes the output and blocks until the
// underlying file handle is released; resume reloads the suspended track from
// the current cache at its previous position and play state.
func (p *Player) SuspendForCacheMove() (wait func(context.Context), resume func()) {
	noopWait := func(context.Context) {}
	noopResume := func() {}
	if p == nil {
		return noopWait, noopResume
	}
	sess, hasSession := p.Session()
	p.playRequest++
	wasPlaying := p.playing
	wasLoading := p.loading
	p.cancelTrackTasks()
	p.loading = false
	out, st := p.out, p.stream
	var dl *download
	if st != nil {
		dl, _ = st.source()
		if dl != nil {
			dl.abort()
		}
	}
	p.out, p.stream, p.info = nil, nil, nil
	p.playing, p.seeking = false, false
	p.fade.attach(nil, 1)
	if out != nil || st != nil || wasPlaying || wasLoading {
		p.gen++
		p.sync()
	}
	wait = func(ctx context.Context) {
		if out != nil {
			out.Pause()
			out.Close()
		} else if st != nil {
			st.Close()
		}
		if dl != nil {
			dl.waitReleased(ctx)
		}
	}
	if !hasSession {
		return wait, noopResume
	}
	return wait, func() {
		p.queueSession++
		p.queue, p.order = slices.Clone(sess.Queue), slices.Clone(sess.Order)
		p.markQueueChanged()
		if p.radioIDs != nil {
			p.indexRadioQueue()
		}
		p.shuffle, p.repeat = sess.Shuffle, sess.Repeat%3
		p.radio = sess.Radio
		p.keepPlayEpoch = true
		p.loadSkipping(sess.At, 0, wasPlaying, time.Duration(sess.Position)*time.Millisecond)
	}
}

// sync shows the system, and Changed, where playback is.
func (p *Player) sync() {
	if p.Changed != nil {
		defer p.Changed()
	}
	if p.track == nil {
		p.media().Clear()
		return
	}
	state := mygo.PlaybackPaused
	if p.playing {
		state = mygo.PlaybackPlaying
	}
	p.media().SetPlayback(state, p.Position())
}

// announce shows the system the track, and its cover once loaded.
func (p *Player) announce(t *qqmusic.Track, artwork []byte) {
	state := mygo.PlaybackPaused
	if p.playing {
		state = mygo.PlaybackPlaying
	}
	p.media().Show(MediaInfo{
		Title:    t.Name,
		Artist:   t.ArtistNames(),
		Album:    t.Album.Name,
		Artwork:  artwork,
		Duration: t.Length(),
		Position: p.Position(),
		State:    state,
		Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek,
	})
}

func (p *Player) ended() {
	if !p.playing {
		if p.out != nil {
			p.out.Pause()
		}
		p.sync()
		return
	}
	if p.repeat == RepeatOne {
		p.playEpoch++
		p.out.Seek(0)
		p.out.Play()
		p.sync()
		return
	}
	// Natural progression leaves a pending album or playlist selection intact.
	p.advance(p.repeat != RepeatOff)
}

// BeginQueueRequest lets an asynchronous selection check that it is still
// wanted on the main thread without interrupting the current stream.
func (p *Player) BeginQueueRequest() func() bool {
	p.playRequest++
	request := p.playRequest
	return func() bool { return request == p.playRequest }
}

// PlayQueue replaces the queue with tracks and plays the one at start.
func (p *Player) PlayQueue(tracks []qqmusic.Track, start int) {
	if len(tracks) == 0 {
		return
	}
	start = min(max(start, 0), len(tracks)-1)
	if p.CanPlay != nil {
		for start < len(tracks) && !p.CanPlay(&tracks[start]) {
			start++
		}
		if start == len(tracks) {
			return
		}
	}
	p.playRequest++
	p.endRadio()
	p.queueSession++
	p.queue = append([]qqmusic.Track(nil), tracks...)
	p.order = make([]int, len(p.queue))
	for i := range p.order {
		p.order[i] = i
	}
	if p.shuffle {
		p.shuffleOrder(start)
		p.markQueueChanged()
		p.load(0)
		return
	}
	p.markQueueChanged()
	p.load(start)
}

// PlayNext inserts t after the current track in play order without changing
// playback. With nothing playing, it queues t for when playback starts.
func (p *Player) PlayNext(t qqmusic.Track) {
	p.insertNext(t)
	p.sync()
}

// PlayNextBatch inserts all playable tracks after the current track in play
// order in a single queue update. With nothing playing, it queues them for
// when playback starts.
func (p *Player) PlayNextBatch(tracks []qqmusic.Track) {
	playable := make([]qqmusic.Track, 0, len(tracks))
	for _, t := range tracks {
		if t.Playable() {
			playable = append(playable, t)
		}
	}
	if len(playable) == 0 {
		return
	}
	start := len(p.queue)
	p.queue = append(p.queue, playable...)
	indices := make([]int, len(playable))
	for i, t := range playable {
		indices[i] = start + i
		if p.radioIDs != nil {
			p.radioIDs[t.ID]++
		}
	}
	// A menu can insert while the queue view is being built. Keep its copy
	// of the old order intact until the next build.
	p.order = slices.Insert(slices.Clone(p.order), p.at+1, indices...)
	p.markQueueChanged()
	p.sync()
}

// PlayNow starts a track without replacing the current queue or radio.
func (p *Player) PlayNow(t qqmusic.Track) {
	p.playRequest++
	p.insertNext(t)
	p.load(p.at + 1)
}

func (p *Player) insertNext(t qqmusic.Track) {
	i := len(p.queue)
	p.queue = append(p.queue, t)
	if p.radioIDs != nil {
		p.radioIDs[t.ID]++
	}
	// A menu can insert while the queue view is being built. Keep its copy
	// of the old order intact until the next build.
	p.order = slices.Insert(slices.Clone(p.order), p.at+1, i)
	p.markQueueChanged()
}

// Remove deletes the queue's track i without mutating previously returned
// slices so an in-progress queue build finishes cleanly.
func (p *Player) Remove(i int) {
	if i < 0 || i >= len(p.queue) {
		return
	}
	pos := -1
	for k, v := range p.order {
		if v == i {
			pos = k
			break
		}
	}
	if pos < 0 {
		return
	}
	if pos == p.at || len(p.queue) == 1 {
		p.playRequest++
	}
	if p.radioIDs != nil {
		id := p.queue[i].ID
		p.radioIDs[id]--
		if p.radioIDs[id] == 0 {
			delete(p.radioIDs, id)
		}
	}
	newQueue := slices.Delete(slices.Clone(p.queue), i, i+1)
	newOrder := make([]int, 0, len(p.order)-1)
	for k, v := range p.order {
		if k == pos {
			continue
		}
		if v > i {
			v--
		}
		newOrder = append(newOrder, v)
	}
	p.queue, p.order = newQueue, newOrder
	p.markQueueChanged()
	if len(p.queue) == 0 {
		p.queueSession++
		p.stop()
		p.gen++
		p.endRadio()
		p.at = -1
		p.track = nil
		p.loading, p.playing, p.err = false, false, ""
		p.lyrics, p.lyricsLoaded, p.instrumental = nil, false, false
		p.pending = 0
		p.sync()
		return
	}
	if p.at < 0 {
		p.sync()
		return
	}
	switch {
	case pos < p.at:
		p.at--
		p.sync()
	case pos > p.at:
		p.refill()
		p.sync()
	default:
		wasPlaying := p.playing
		nextAt := pos
		if nextAt >= len(p.order) {
			nextAt = 0
		}
		p.loadSkipping(nextAt, 0, wasPlaying, 0)
	}
}

// PlayRadio plays tracks in their order, then goes on with those feed
// gives as the queue nears its end, until something else is played. The
// radio's name says which it is. feed calls got on the main thread.
func (p *Player) PlayRadio(name string, tracks []qqmusic.Track, feed func(got func([]qqmusic.Track))) {
	if len(tracks) == 0 {
		return
	}
	shuffle := p.shuffle
	p.shuffle = false
	p.PlayQueue(tracks, 0)
	p.shuffle = shuffle
	p.AttachRadio(name, feed)
}

// RadioFrom makes the track playing the first of a radio's queue, which
// goes on with tracks, then with those feed gives: without starting it
// over.
func (p *Player) RadioFrom(name string, tracks []qqmusic.Track, feed func(got func([]qqmusic.Track))) {
	if p.track == nil {
		return
	}
	p.playRequest++
	p.endRadio()
	p.queueSession++
	p.queue, p.order, p.at = []qqmusic.Track{*p.track}, []int{0}, 0
	p.markQueueChanged()
	p.indexRadioQueue()
	p.appendTracks(tracks)
	p.radio, p.feed = name, feed
	p.refill()
}

// AttachRadio makes the queue the radio name's, which feed goes on with,
// as after restoring a session that played it.
func (p *Player) AttachRadio(name string, feed func(got func([]qqmusic.Track))) {
	p.endRadio()
	p.indexRadioQueue()
	p.radio, p.feed = name, feed
	p.refill()
}

// EndRadio stops the radio playing: the song playing plays on, but the
// songs the radio queued after it go, and it adds no more.
func (p *Player) EndRadio() {
	if p.radio == "" && p.feed == nil {
		return
	}
	awaiting := p.awaiting
	p.endRadio()
	p.queueSession++
	if p.at >= 0 && p.at+1 < len(p.order) {
		kept := make([]qqmusic.Track, p.at+1)
		for i, k := range p.order[:p.at+1] {
			kept[i] = p.queue[k]
		}
		p.queue, p.order = kept, make([]int, len(kept))
		for i := range p.order {
			p.order[i] = i
		}
		p.markQueueChanged()
	}
	if awaiting {
		// At its end, waiting for more: nothing plays on.
		p.playing = false
	}
	p.sync()
}

func (p *Player) endRadio() {
	p.radioGen++
	p.radio, p.feed, p.feeding, p.awaiting = "", nil, false, false
	p.radioIDs = nil
}

// Radio returns the name of the radio playing, or "".
func (p *Player) Radio() string { return p.radio }

// RadioContains reports whether a refill would skip this song as a duplicate.
func (p *Player) RadioContains(id int64) bool { return p.radioIDs[id] != 0 }

// refill asks the radio for more once the queue is near its end.
func (p *Player) refill() {
	if p.feed == nil || p.feeding || !p.awaiting && p.at < len(p.order)-2 {
		return
	}
	p.feeding = true
	gen := p.radioGen
	p.feed(func(more []qqmusic.Track) {
		if gen != p.radioGen {
			return
		}
		p.feeding = false
		p.appendTracks(more)
		if !p.awaiting {
			return
		}
		if at := p.playableAt(p.at+1, 1, false); at >= 0 {
			p.awaiting = false
			p.load(at)
		} else {
			// The radio has nothing more: it stops at its end.
			p.awaiting, p.playing = false, false
			p.err = "电台暂时没有更多歌曲"
			p.sync()
		}
	})
}

// awaitFeed waits at the end of a radio's queue for what its feed gives.
func (p *Player) awaitFeed() {
	p.awaiting = true
	p.refill()
}

func (p *Player) indexRadioQueue() {
	p.radioIDs = make(map[int64]int, len(p.queue))
	for _, t := range p.queue {
		p.radioIDs[t.ID]++
	}
}

// appendTracks adds new radio tracks in feed order.
func (p *Player) appendTracks(tracks []qqmusic.Track) {
	added := false
	for _, t := range tracks {
		if !p.RadioContains(t.ID) {
			p.radioIDs[t.ID] = 1
			p.order = append(p.order, len(p.queue))
			p.queue = append(p.queue, t)
			added = true
		}
	}
	if added {
		p.markQueueChanged()
	}
}

// shuffleOrder shuffles the order, with first first.
func (p *Player) shuffleOrder(first int) {
	rand.Shuffle(len(p.order), func(i, j int) { p.order[i], p.order[j] = p.order[j], p.order[i] })
	for i, v := range p.order {
		if v == first {
			p.order[0], p.order[i] = p.order[i], p.order[0]
		}
	}
}

func (p *Player) ToggleShuffle() {
	p.shuffle = !p.shuffle
	if len(p.order) > 0 {
		cur := p.order[max(p.at, 0)]
		if p.shuffle {
			p.shuffleOrder(cur)
			p.at = 0
		} else {
			for i := range p.order {
				p.order[i] = i
			}
			p.at = cur
		}
		p.markQueueChanged()
	}
	if p.Changed != nil {
		p.Changed()
	}
}

func (p *Player) CycleRepeat() {
	p.repeat = (p.repeat + 1) % 3
	if p.Changed != nil {
		p.Changed()
	}
}

// Current returns the track playing or loading, or nil.
func (p *Player) Current() *qqmusic.Track { return p.track }

// Queue returns the tracks queued, in the order they were given.
func (p *Player) Queue() []qqmusic.Track { return p.queue }

// QueueVersion increments whenever the queue contents or play order change.
func (p *Player) QueueVersion() uint64 { return p.queueVersion }

// PlayEpoch increments whenever a distinct playback occurrence begins,
// including new loads, repeat-one loops, and restarts from the end of a track.
func (p *Player) PlayEpoch() uint64 { return p.playEpoch }

func (p *Player) markQueueChanged() {
	p.queueVersion++
	p.sessionSnapQueue = nil
	p.sessionSnapOrder = nil
}

// Playing reports what the listener wants: false while paused.
func (p *Player) Playing() bool { return p.playing }

// ActiveAudio reports whether audio is actively playing, loading, or still
// completing a pause fade-out and should stay opted out of background CPU throttling.
func (p *Player) ActiveAudio() bool { return p.playing || p.loading || p.fade.fadingOut() }

// Loading reports whether the current track is still loading.
func (p *Player) Loading() bool { return p.loading || p.awaiting }

// Ready reports whether the current track has loaded, to play.
func (p *Player) Ready() bool { return p.out != nil }

// Err returns why the current track did not play, or "".
func (p *Player) Err() string { return p.err }

// ClearErr clears a pending playback error, as when account recovery succeeds.
func (p *Player) ClearErr() {
	if p.err == "" {
		return
	}
	p.err = ""
	p.sync()
}

// Stream returns what the current track streams, once loaded, or nil.
func (p *Player) Stream() *qqmusic.Stream { return p.info }

func (p *Player) Shuffle() bool      { return p.shuffle }
func (p *Player) Repeat() RepeatMode { return p.repeat }

// Lyrics returns the current track's lyrics, and whether they have loaded.
// Published lines are read-only; loading another result replaces the slice.
func (p *Player) Lyrics() ([]lyrics.Line, bool) { return p.lyrics, p.lyricsLoaded }

// Instrumental reports an explicit instrumental response for the current track.
func (p *Player) Instrumental() bool { return p.instrumental }

// Downloaded returns the share of the current track downloaded so far, or
// false before it has started to.
func (p *Player) Downloaded() (float64, bool) {
	if p.stream == nil {
		return 0, false
	}
	dl, _ := p.stream.source()
	return dl.Progress(), true
}

// PlayOrder returns the queue's indices in play order, and where the
// current track is among them, -1 for none.
func (p *Player) PlayOrder() ([]int, int) { return p.order, p.at }

func (p *Player) Next() {
	if len(p.order) == 0 {
		return
	}
	p.playRequest++
	p.advance(true)
}

// playableAt walks the current play order, including shuffle, at most once.
func (p *Player) playableAt(at, step int, wrap bool) int {
	for range p.order {
		if at < 0 || at >= len(p.order) {
			if !wrap {
				return -1
			}
			at = (at + len(p.order)) % len(p.order)
		}
		if p.CanPlay == nil || p.CanPlay(&p.queue[p.order[at]]) {
			return at
		}
		at += step
	}
	return -1
}

func (p *Player) advance(wrap bool) {
	if at := p.playableAt(p.at+1, 1, wrap && p.feed == nil); at >= 0 {
		p.load(at)
	} else if p.feed != nil {
		if wrap {
			p.stop()
		}
		p.awaitFeed()
	} else {
		p.playing = false
		p.sync()
	}
}

// Prev plays the track before this one, however far this one has played:
// once a few seconds in, going back to its start only kept the listener
// pressing twice.
func (p *Player) Prev() {
	if len(p.order) == 0 {
		return
	}
	p.playRequest++
	if at := p.playableAt(p.at-1, -1, true); at >= 0 {
		p.load(at)
	}
}

// Jump plays the queue's track i.
func (p *Player) Jump(i int) {
	for k, v := range p.order {
		if v == i && (p.CanPlay == nil || p.CanPlay(&p.queue[i])) {
			p.playRequest++
			p.load(k)
			return
		}
	}
}

// TogglePlay pauses, fading out, or plays, fading in.
func (p *Player) TogglePlay() {
	p.playRequest++
	if p.out == nil {
		switch {
		case p.loading:
			// It plays once loaded, or not.
			p.playing = !p.playing
			p.sync()
		case len(p.order) > 0:
			p.loadSkipping(max(p.at, 0), 0, true, p.pending)
		}
		return
	}
	out := p.out
	if p.PlaybackFade != nil && !p.PlaybackFade() {
		p.fade.attach(out, 1)
		if p.playing {
			p.playing = false
			out.Pause()
		} else {
			p.playing = true
			if !p.seeking && !out.Playing() {
				if out.Position() >= out.Duration()-time.Second {
					p.playEpoch++
					out.Seek(0)
				}
				out.Play()
			}
		}
		p.sync()
		return
	}
	if p.playing {
		p.playing = false
		p.fade.fade(0, FadeOutDuration, func() {
			p.post(func() {
				if p.out == out && !p.playing {
					out.Pause()
					p.sync()
				}
			})
		})
		p.sync()
		return
	}
	p.playing = true
	if !p.seeking && !out.Playing() {
		if out.Position() >= out.Duration()-time.Second {
			p.playEpoch++
			out.Seek(0)
		}
		out.Play()
	}
	p.fade.fade(1, fadeIn, nil)
	p.sync()
}

// seekGap is how long a seek waits for what plays to fade out, which the
// audio player does over 5 ms, as it pauses: within the next buffer or
// two it sends the system.
const seekGap = 30 * time.Millisecond

// Seek moves to t. Playing, it pauses and plays again around the jump,
// which the audio player fades over a few milliseconds, rather than
// cutting from one sound to the other with a click.
func (p *Player) Seek(t time.Duration) {
	if p.out == nil {
		p.pending = t
		p.sync()
		return
	}
	out := p.out
	// Paused, it jumps at once; but a seek on its way paused it only for
	// the jump, and this one takes its place, playing on from there.
	if !out.Playing() && !p.seeking {
		out.Seek(t)
		p.sync()
		return
	}
	p.seekGen++
	gen := p.seekGen
	p.seeking, p.seekTo = true, t
	out.Pause()
	time.AfterFunc(seekGap, func() {
		p.post(func() {
			if gen != p.seekGen || p.out != out {
				return
			}
			p.seeking = false
			out.Seek(t)
			if p.playing || p.fade.fadingOut() {
				out.Play()
			}
			p.sync()
		})
	})
	p.sync()
}

func (p *Player) SetVolume(v float64) {
	p.volume = v
	p.applyGain()
}

// RefreshGain applies a changed normalization setting to the current song.
func (p *Player) RefreshGain() {
	p.applyGain()
	if p.Normalize == nil || p.Normalize() == NormalizeOff || p.info == nil || p.track == nil || p.track.ID < 0 {
		return
	}
	if t := p.track; t.ID > 0 {
		if t.Volume != nil {
			p.info = withLoudness(p.info, *t.Volume)
			p.applyGain()
			return
		}
		if p.OfflineLoudness != nil {
			if v, ok := p.OfflineLoudness(t.ID); ok {
				p.info = withLoudness(p.info, v)
				p.applyGain()
				return
			}
		}
	}
	// Enabling mid-song fetches measurements without restarting playback.
	t, gen := *p.track, p.gen
	ctx := p.trackCtx
	if ctx == nil {
		ctx = context.Background()
	}
	fetch := songLoudness
	go func() {
		v, err := fetch(ctx, t)
		if err != nil {
			return
		}
		p.post(func() {
			if ctx.Err() == nil && gen == p.gen && p.info != nil {
				p.info = withLoudness(p.info, v)
				p.applyGain()
			}
		})
	}()
}

// applyGain sets the volume of what plays: the listener's, which the ear
// hears in powers, and the track's gain, if normalizing.
func (p *Player) applyGain() {
	p.fade.setGain(p.gain())
}

func (p *Player) gain() float64 {
	g := p.volume * p.volume
	if p.Normalize != nil {
		if mode := p.Normalize(); mode != NormalizeOff {
			g *= normGain(p.info, mode)
		}
	}
	return g
}

func (p *Player) applyLateLoudness(gen int, v qqmusic.Loudness) {
	if gen != p.gen || p.info == nil {
		return
	}
	p.info = withLoudness(p.info, v)
	p.fade.rampGain(p.gain(), 200*time.Millisecond)
}

// normPreamp lifts balanced playback before peak protection.
func normPreamp(mode string) float64 {
	switch mode {
	case NormalizeQuiet:
		return 1
	case NormalizeStandard:
		return 4
	case NormalizeHigh:
		return 7
	}
	return 0
}

// normGain adds the mode's preamp to QQ's measured gain, limiting it so peaks
// cannot clip.
func normGain(st *qqmusic.Stream, mode string) float64 {
	if st == nil || st.Gain == 0 && st.Peak == 0 {
		return 1
	}
	g := math.Pow(10, (st.Gain+normPreamp(mode))/20)
	if st.Peak > 0 {
		g = min(g, 1/st.Peak)
	}
	return g
}

func (p *Player) Position() time.Duration {
	switch {
	case p.out == nil:
		return p.pending
	case p.seeking:
		return p.seekTo
	}
	return p.out.Position()
}

func (p *Player) Duration() time.Duration {
	if p.track == nil {
		return 0
	}
	return p.track.Length()
}

// Levels returns the spectrum of what plays now.
func (p *Player) Levels() ([Bands]float32, bool) {
	if p.stream == nil || p.out == nil || !p.playing {
		return [Bands]float32{}, false
	}
	_, spec := p.stream.source()
	frame := int64(p.Position().Seconds() * float64(p.stream.SampleRate()))
	bands, _ := spec.at(frame)
	// An uncached chunk is measured asynchronously. Keep the visualizer live
	// while it warms up so its next frame can pick up that result.
	return bands, spec != nil
}

func (p *Player) stop() {
	p.cancelTrackTasks()
	p.loading = false
	if st := p.stream; st != nil {
		if dl, _ := st.source(); dl != nil {
			dl.abort()
		}
	}
	if out := p.out; out != nil {
		// Paused first, it fades out over a few milliseconds, rather than
		// stopping with a click.
		out.Pause()
		time.AfterFunc(100*time.Millisecond, out.Close)
	}
	p.out, p.stream, p.info = nil, nil, nil
	p.seeking = false
	p.fade.attach(nil, 1)
}

func (p *Player) cancelTrackTasks() {
	if p.cancelTrack != nil {
		p.cancelTrack()
		p.cancelTrack, p.trackCtx = nil, nil
	}
}

// load plays the track at order[at], skipping those that cannot play.
func (p *Player) load(at int) {
	p.loadSkipping(at, 0, true, 0)
}

// loadSkipping loads the track at order[at], to play or not, from from,
// skipping those that cannot play: skipped of them so far.
func (p *Player) loadSkipping(at, skipped int, play bool, from time.Duration) {
	p.stop()
	trackCtx, cancelTrack := context.WithCancel(context.Background())
	p.trackCtx, p.cancelTrack = trackCtx, cancelTrack
	p.gen++
	if !p.keepPlayEpoch {
		p.playEpoch++
	}
	p.keepPlayEpoch = false
	gen := p.gen
	p.at = at
	t := p.queue[p.order[at]]
	p.track = &t
	p.loading, p.playing, p.err = true, play, ""
	p.awaiting = false
	p.lyrics, p.lyricsLoaded = nil, false
	p.instrumental = false
	p.pending = from
	p.announce(&t, nil)
	// Surface the playback intent while the stream is still loading.
	if p.Changed != nil {
		p.Changed()
	}
	p.refill()
	if trackCtx.Err() != nil {
		return
	}

	cache := p.Cache
	offlineCover := p.OfflineCover
	offlineLyrics := p.OfflineLyrics
	coverURL := qqmusic.Sized(t.Album.PicURL, 600)
	if coverURL != "" {
		if _, _, local := localmusic.ParseLocalCoverURL(coverURL); local {
			go func() {
				cover, err := localmusic.ReadLocalCoverURL(coverURL)
				if err == nil && len(cover) > 0 {
					p.post(func() {
						if trackCtx.Err() == nil && gen == p.gen {
							p.announce(&t, cover)
						}
					})
				}
			}()
		} else if t.ID > 0 || strings.HasPrefix(coverURL, "http://") || strings.HasPrefix(coverURL, "https://") {
			fetch := fetchCover
			go func() {
				var cover []byte
				var err error
				if t.ID > 0 && offlineCover != nil {
					if saved, ok := offlineCover(t); ok && len(saved) > 0 {
						cover = saved
					}
				}
				if len(cover) == 0 {
					if cache != nil {
						if cached, ok := cache.LookupCover(coverURL); ok {
							cover = cached
						} else {
							cover, err = fetch(trackCtx, coverURL)
							if err == nil && trackCtx.Err() == nil {
								cache.KeepCover(coverURL, cover)
							}
						}
					} else {
						cover, err = fetch(trackCtx, coverURL)
					}
				}
				if err == nil && len(cover) > 0 {
					p.post(func() {
						if trackCtx.Err() == nil && gen == p.gen {
							p.announce(&t, cover)
						}
					})
				}
			}()
		}
	} else if t.ID > 0 && offlineCover != nil {
		go func() {
			if cover, ok := offlineCover(t); ok && len(cover) > 0 {
				p.post(func() {
					if trackCtx.Err() == nil && gen == p.gen {
						p.announce(&t, cover)
					}
				})
			}
		}()
	}

	lyricsForTrack := songLyrics
	localLyrics := p.LocalLyrics
	go func() {
		var lrc, trans, timed string
		var err error
		offline := false
		if t.ID > 0 && offlineLyrics != nil {
			if gotLRC, gotTrans, gotTimed, ok := offlineLyrics(t.ID); ok {
				lrc, trans, timed = gotLRC, gotTrans, gotTimed
				offline = true
			}
		}
		if t.ID < 0 {
			if localLyrics != nil {
				var ok bool
				lrc, trans, timed, ok = localLyrics(trackCtx, t)
				if !ok {
					lrc, trans, timed = "", "", ""
				}
			}
		} else if offline {
			// Downloaded lyrics need neither the playback cache nor the network.
		} else if cached, ok := cache.LookupLyrics(t.ID); ok {
			lrc, trans, timed = cached.LRC, cached.Translation, cached.Timed
		} else {
			lrc, trans, timed, err = lyricsForTrack(trackCtx, t.ID)
			if err == nil && trackCtx.Err() == nil {
				cache.KeepLyrics(t.ID, lrc, trans, timed)
			}
		}
		if trackCtx.Err() != nil {
			return
		}
		var lines []lyrics.Line
		if err == nil {
			lines = lyrics.Build(lrc, trans, timed)
		}
		instrumental := err == nil && len(lines) == 0 && lyrics.IsInstrumental(lrc)
		p.post(func() {
			if trackCtx.Err() == nil && gen == p.gen {
				p.lyrics = lines
				p.lyricsLoaded = true
				p.instrumental = instrumental
			}
		})
	}()
	level := "exhigh"
	if p.Quality != nil {
		level = p.Quality()
	}
	normalize := p.Normalize != nil && p.Normalize() != NormalizeOff
	ctx, cancel := context.WithCancel(trackCtx)
	go func() {
		info, s, loudness, err := openTrackWithOffline(ctx, cache, p.Offline, p.OfflineLoudness, t, level, normalize)
		p.post(func() {
			if ctx.Err() != nil {
				if s != nil {
					s.Close()
				}
				return
			}
			p.loading = false
			if err != nil {
				cancel()
				p.err = err.Error()
				unavailable := errors.Is(err, qqmusic.ErrUnavailable)
				if unavailable {
					p.err = "这首歌暂时无法播放，可能需要购买单曲或开通会员"
				}
				// Skip only per-track unplayable errors while actively trying to play.
				if p.playing && unavailable {
					for skipped++; skipped < len(p.order); skipped++ {
						at = (at + 1) % len(p.order)
						if p.CanPlay == nil || p.CanPlay(&p.queue[p.order[at]]) {
							p.loadSkipping(at, skipped, true, 0)
							return
						}
					}
				}
				p.playing = false
				p.sync()
				return
			}
			p.stream, p.info = s, info
			p.out = audio.NewPlayer(s).SetPrimary(true).SetPreRoll(true)
			// From its middle, as a session picked up again, it fades in.
			level := 1.0
			if p.pending > 0 && (p.PlaybackFade == nil || p.PlaybackFade()) {
				level = 0
			}
			p.fade.attach(p.out, level)
			if normalize {
				p.applyGain()
			} else {
				p.RefreshGain()
			}
			p.out.OnEnd(func() {
				p.post(func() {
					if ctx.Err() == nil {
						p.ended()
					}
				})
			})
			if p.pending > 0 {
				p.out.Seek(p.pending)
				p.pending = 0
			}
			if p.playing {
				p.out.Play()
				p.fade.fade(1, fadeIn, nil)
			}
			p.sync()
		})
		if loudness != nil {
			select {
			case v := <-loudness:
				if v != nil {
					p.post(func() {
						if ctx.Err() == nil {
							p.applyLateLoudness(gen, *v)
						}
					})
				}
			case <-ctx.Done():
			}
		}
	}()
}

const loudnessWait = 50 * time.Millisecond

// openTrack opens track t's audio at level: kept in the cache, or else
// streamed into it, and kept once it has all come in.
func openTrack(ctx context.Context, cache *Cache, t qqmusic.Track, level string, normalize bool) (*qqmusic.Stream, stream, <-chan *qqmusic.Loudness, error) {
	return openTrackWithOffline(ctx, cache, nil, nil, t, level, normalize)
}

func openTrackWithOffline(ctx context.Context, cache *Cache, offline func(int64) (string, bool), offlineLoudness func(int64) (qqmusic.Loudness, bool), t qqmusic.Track, level string, normalize bool) (*qqmusic.Stream, stream, <-chan *qqmusic.Loudness, error) {
	if t.ID < 0 {
		return openLocalTrack(ctx, offline, t, level)
	}
	// Resolve loudness while the audio opens, including for songs already on
	// disk. Downloaded measurements avoid the metadata request; a failed
	// metadata request leaves the stream's gain unchanged.
	var localLoudness *qqmusic.Loudness
	var loudness <-chan *qqmusic.Loudness
	if normalize {
		if t.ID > 0 {
			if t.Volume != nil {
				v := *t.Volume
				localLoudness = &v
			} else if offlineLoudness != nil {
				if v, ok := offlineLoudness(t.ID); ok {
					localLoudness = &v
				}
			}
		}
		if localLoudness == nil {
			result := make(chan *qqmusic.Loudness, 1)
			loudness = result
			fetch := songLoudness
			go func() {
				v, err := fetch(ctx, t)
				if err != nil {
					result <- nil
					return
				}
				result <- &v
			}()
		}
	}
	finish := func(dl *download, info *qqmusic.Stream) (*qqmusic.Stream, stream, <-chan *qqmusic.Loudness, error) {
		if localLoudness != nil {
			info = withLoudness(info, *localLoudness)
		}
		s, err := openStream(dl, t.Duration)
		if err != nil {
			dl.Close()
			return nil, nil, nil, err
		}
		if loudness != nil {
			timer := time.NewTimer(loudnessWait)
			defer timer.Stop()
			select {
			case v := <-loudness:
				if v != nil {
					info = withLoudness(info, *v)
				}
				loudness = nil
			case <-timer.C:
			case <-ctx.Done():
				s.Close()
				return nil, nil, nil, ctx.Err()
			}
		}
		return info, s, loudness, nil
	}
	if offline != nil {
		if path, ok := offline(t.ID); ok {
			if f, err := os.Open(path); err == nil {
				stat, statErr := f.Stat()
				if statErr == nil && stat.Mode().IsRegular() && stat.Size() > 0 {
					ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
					info := &qqmusic.Stream{Size: stat.Size(), Type: ext, Level: level}
					dl := opened(f, stat.Size())
					if got, s, late, err := finish(dl, info); err == nil {
						return got, s, late, nil
					}
					// A damaged download falls through to the cache or network.
				} else {
					f.Close()
				}
			}
		}
	}
	dl, info, ok := cache.lookup(t.ID, level)
	if !ok {
		var err error
		info, err = songURL(ctx, t.ID, level)
		if err != nil {
			return nil, nil, nil, err
		}
		dl = cache.download(ctx, t.ID, info)
	}
	return finish(dl, info)
}

var (
	errLocalAudioNotFound   = errors.New("找不到本地音频文件")
	errLocalAudioUnreadable = errors.New("无法读取本地音频文件")
)

func openLocalTrack(ctx context.Context, offline func(int64) (string, bool), t qqmusic.Track, level string) (*qqmusic.Stream, stream, <-chan *qqmusic.Loudness, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	if offline == nil {
		return nil, nil, nil, errLocalAudioNotFound
	}
	path, ok := offline(t.ID)
	if !ok || path == "" {
		return nil, nil, nil, errLocalAudioNotFound
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil, errLocalAudioNotFound
		}
		return nil, nil, nil, errLocalAudioUnreadable
	}
	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, nil, errLocalAudioUnreadable
	}
	if !stat.Mode().IsRegular() {
		file.Close()
		return nil, nil, nil, errLocalAudioNotFound
	}
	if stat.Size() <= 0 {
		file.Close()
		return nil, nil, nil, errLocalAudioUnreadable
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext != "flac" && ext != "mp3" && ext != "wav" {
		file.Close()
		return nil, nil, nil, errLocalAudioUnreadable
	}
	dl := opened(file, stat.Size())
	info := &qqmusic.Stream{Size: stat.Size(), Type: ext, Level: level}
	s, err := openStream(dl, t.Duration)
	if err != nil {
		dl.Close()
		return nil, nil, nil, errLocalAudioUnreadable
	}
	return info, s, nil, nil
}

var (
	fetchCover   = qqmusic.FetchContext
	songLyrics   = qqmusic.LyricsContext
	songLoudness = qqmusic.SongLoudnessContext
	songURL      = qqmusic.SongURLContext
)

func withLoudness(info *qqmusic.Stream, v qqmusic.Loudness) *qqmusic.Stream {
	// Downloads keep their own metadata on completion; do not mutate the
	// Stream they may still be reading on their goroutine.
	st := *info
	st.Gain, st.Peak = v.Gain, v.Peak
	return &st
}

// Session is where playback was left, to pick up again.
type Session struct {
	Queue    []qqmusic.Track `json:"queue"`
	Order    []int           `json:"order"`
	At       int             `json:"at"`
	Shuffle  bool            `json:"shuffle"`
	Repeat   RepeatMode      `json:"repeat"`
	Position int64           `json:"position"` // milliseconds
	Radio    string          `json:"radio,omitempty"`
}

// Session returns an independent snapshot, or false with nothing queued.
// Its slices and metadata may be encoded while the queue changes.
func (p *Player) Session() (Session, bool) {
	if p.track == nil || p.at < 0 {
		return Session{}, false
	}
	if p.sessionSnapQueue == nil || p.sessionSnapVer != p.queueVersion {
		queue := slices.Clone(p.queue)
		for i := range queue {
			t := &queue[i]
			t.Artists = slices.Clip(slices.Clone(t.Artists))
			t.Alias = slices.Clip(slices.Clone(t.Alias))
			if t.Privilege != nil {
				privilege := *t.Privilege
				t.Privilege = &privilege
			}
			if t.Volume != nil {
				volume := *t.Volume
				t.Volume = &volume
			}
		}
		p.sessionSnapQueue = slices.Clip(queue)
		p.sessionSnapOrder = slices.Clip(slices.Clone(p.order))
		p.sessionSnapVer = p.queueVersion
	}
	return Session{
		Queue:    p.sessionSnapQueue,
		Order:    p.sessionSnapOrder,
		At:       p.at,
		Shuffle:  p.shuffle,
		Repeat:   p.repeat,
		Position: p.Position().Milliseconds(),
		Radio:    p.radio,
	}, true
}

// Restore picks up a session where it was left, paused, and loads its
// track to play at once when asked.
func (p *Player) Restore(s Session) {
	n := len(s.Queue)
	if n == 0 || len(s.Order) != n || s.At < 0 || s.At >= n {
		return
	}
	seen := make([]bool, n)
	for _, i := range s.Order {
		if i < 0 || i >= n || seen[i] {
			return
		}
		seen[i] = true
	}
	p.queueSession++
	p.queue, p.order = s.Queue, s.Order
	p.markQueueChanged()
	if p.radioIDs != nil {
		p.indexRadioQueue()
	}
	p.shuffle, p.repeat = s.Shuffle, s.Repeat%3
	p.loadSkipping(s.At, 0, false, time.Duration(s.Position)*time.Millisecond)
}
