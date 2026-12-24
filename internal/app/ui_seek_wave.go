package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Independent DIPs (speed in DIPs/s). Never fit a whole number of cycles
// into the played length: moving the thumb must not retune the wave.
// The 10 DIP wave including the stroke leaves the 13 DIP desktop handle
// prominent.
const (
	seekWaveLength    = 40.0
	seekWaveAmplitude = 3.0
	seekWaveSpeed     = 30.0
	seekWaveStroke    = 4.0
)

type seekWave struct {
	origin time.Time
	path   ui.Path
}

// The dock ring and seek bars share the same playback envelope.
func (a *app) playbackWave() *ui.Animated {
	c, pl := ui.Current(), a.pl
	flowing := func() bool {
		return a.wavyProgress() && pl.Playing() && !pl.Loading() && !c.Preferences().ReduceMotion
	}
	// Opening a view mid-song should not replay the resume animation.
	wave := ui.NewAnimated(b2f(ui.Untrack(flowing)), ui.Animation{})
	ui.Watch(flowing, func(playing, _ bool) {
		if playing {
			wave.Animate(1, ui.Animation{Duration: 600 * time.Millisecond, Ease: ui.EaseInOut})
		} else {
			wave.Animate(0, ui.Animation{Duration: 500 * time.Millisecond, Ease: ui.EaseInOut})
		}
	})
	return wave
}

// The phase belongs to the mounted bar's frame clock. Playback and pointer
// changes affect only the envelope, never the origin or the sample grid.
func (w *seekWave) draw(p *ui.Painter, r ui.Rect, head, hot, amplitude, press float32, track, fill style.Color) bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	press = clamp01(press)
	cy := r.Y + r.H/2
	thick := min(r.H, float32(seekWaveStroke))
	thumbWidth := min(r.W, 4-2*press)
	thumbHeight := min(r.H, 44) - (1 - clamp01(hot))
	// Reserve the handle's width inside the track. For the first and last
	// few DIPs, split the available room between a round cap and the gap.
	// The normal 3 DIP gap returns as soon as both fit.
	played := (r.W - thumbWidth) * clamp01((head-r.X)/r.W)
	unplayed := r.W - thumbWidth - played
	handleX := r.X + played
	gap := func(space float32) float32 { return min(3, space*3/(3+thick)) }
	right := handleX + thumbWidth + gap(unplayed)
	// Shrink a short track in both dimensions so it ends in a dot, not
	// a vertical sliver. Retire the stop before it reaches the handle gap.
	line := func(x, width float32, color style.Color) {
		h := min(width, thick)
		if h > 0 {
			p.Fill(ui.Rect{X: x, Y: cy - h/2, W: width, H: h}, color, h/2)
		}
	}
	remaining := unplayed - gap(unplayed)
	line(right, remaining, track)
	if dot := min(float32(4), remaining-3); dot > 0 {
		p.Fill(ui.Rect{X: r.X + r.W - dot, Y: cy - dot/2, W: dot, H: dot}, fill, dot/2)
	}
	width := played - gap(played)
	// Round caps consume half a stroke on each side.
	span := width - thick
	height := min(float32(seekWaveAmplitude), (r.H-thick)/2) * clamp01(amplitude) * (1 - .42*press)
	flowing := span > 2 && height > .01
	if flowing {
		phase := math.Mod(p.Now().Sub(w.origin).Seconds()*seekWaveSpeed, seekWaveLength)
		w.curve(r.X+thick/2, cy, span, height, phase)
		p.StrokePath(&w.path, thick, fill)
	} else {
		line(r.X, width, fill)
	}
	p.Fill(ui.Rect{X: handleX, Y: cy - thumbHeight/2, W: thumbWidth, H: thumbHeight}, fill, thumbWidth/2)
	return flowing && seekWaveSpeed != 0
}

// A product of smooth ramps has zero slope at both caps, including when
// the ramps overlap. Return the derivative too for tangent-matched cubics.
func seekWaveRamp(x float64) (float64, float64) {
	const fade = .62 * seekWaveLength
	t := min(1, max(0, x/fade))
	return t * t * (3 - 2*t), 6 * t * (1 - t) / fade
}

func (w *seekWave) curve(start, cy, span, height float32, phase float64) {
	const k = 2 * math.Pi / seekWaveLength
	w.path.Reset().MoveTo(start, cy)
	prev, y, slope := float32(0), cy, float32(0)
	for prev < span {
		x := min(span, prev+seekWaveLength/8)
		a, da := seekWaveRamp(float64(x))
		b, db := seekWaveRamp(float64(span - x))
		s, c := math.Sincos((float64(x) + phase) * k)
		next := cy + height*float32(a*b*s)
		tangent := height * float32((da*b-a*db)*s+a*b*k*c)
		d := (x - prev) / 3
		w.path.CubeTo(start+prev+d, y+d*slope, start+x-d, next-d*tangent, start+x, next)
		prev, y, slope = x, next, tangent
	}
}
