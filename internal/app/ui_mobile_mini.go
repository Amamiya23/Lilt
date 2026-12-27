package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	mobileMiniPlaySize      float32 = 36
	mobileMiniPlayPress     float32 = .08
	mobileMiniWaveCount             = 8
	mobileMiniWaveAmplitude float32 = 1.1
	mobileMiniWaveStroke    float32 = 1.9
	mobileMiniWaveGap       float32 = 2.2
	mobileMiniWavePeriod            = 2.0
)

var (
	mobileMiniPlayDown    = ui.Animation{Duration: 85 * time.Millisecond, Ease: ui.EaseOut}
	mobileMiniPlayRelease = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: .16}}
)

func mobileMiniWavyTrackColor(pal palette) s.Color {
	if pal.dark {
		return pal.muted.Mix(pal.accent, .18).Alpha(.28)
	}
	return pal.muted.Mix(pal.accent, .16).Alpha(.24)
}

func (a *app) mobileMiniPlayButton() {
	c, pal := ui.Current(), a.pal
	origin, hidden := c.Now(), c.WindowHidden()
	pos, wave := a.playbackPosition(), a.playbackWave()
	press := ui.NewAnimated(0, mobileMiniPlayRelease)
	playing := func() bool { a.viewRevision(); return a.pl.Playing() }
	play := ui.ButtonBase().Label(func() string {
		if playing() {
			return "暂停"
		}
		return "播放"
	}).Style(s.Width(mobileMiniPlaySize), s.Height(mobileMiniPlaySize), s.Radius(mobileMiniPlaySize/2), s.HitSlop(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	play.OnPress(func(down bool) {
		if c.Preferences().ReduceMotion {
			press.Jump(b2f(down))
			return
		}
		if down {
			press.Animate(1, mobileMiniPlayDown)
		} else {
			press.Animate(0, mobileMiniPlayRelease)
		}
	}).OnClick(func() {
		if a.cacheMoving {
			return
		}
		mobileTabHaptic()
		a.pl.TogglePlay()
	})
	play.Children(func() {
		ui.Box().Style(ui.LivePose(func() s.Transform {
			if c.Preferences().ReduceMotion {
				return s.Transform{}
			}
			return s.Transform{Scale: 1 - mobileMiniPlayPress*clamp01(press.Get())}
		})).Children(func() { playPauseState(playing, 13) })
	})
	ui.Effect(func() {
		a.viewRevision()
		pos.Get()
		hidden.Get()
		press.Get()
		wave.Get()
		play.Repaint()
	})
	var path ui.Path
	play.Draw(func(p *ui.Painter, r ui.Rect) {
		var progress float32
		if duration := a.pl.Duration(); duration > 0 {
			progress = clamp01(float32(a.pl.Position()) / float32(duration))
		}
		lift := clamp01(press.Peek())
		if a.settings.progressEffect() == progressSquiggly {
			a.drawMobileMiniWavyRing(p, &path, r, pal, progress, lift, clamp01(wave.Peek()), hidden.Peek(), origin)
			return
		}
		radius := r.W/2 - 1
		if !p.Preferences().ReduceMotion {
			radius *= 1 - mobileMiniPlayPress*lift
		}
		// Paint only the remaining arc so there is no grey line behind the active arc.
		if progress < 1 {
			mobileMiniPlainArc(&path, r.Center(), radius, progress, 1)
			p.StrokePath(&path, 2, pal.muted.Alpha(.18))
		}
		if progress > 0 {
			mobileMiniPlainArc(&path, r.Center(), radius, 0, progress)
			p.StrokePath(&path, 2, pal.accent)
		}
	})
}

func (a *app) drawMobileMiniWavyRing(p *ui.Painter, path *ui.Path, r ui.Rect, pal palette, progress, lift, waveAmp float32, hidden bool, origin time.Time) {
	// Reserve the wave crests inside the 36dp envelope even when paused so the
	// circular track never shifts between playing and paused, nor across styles.
	stroke := mobileMiniWaveStroke
	radius := r.W/2 - stroke/2 - mobileMiniWaveAmplitude
	if !p.Preferences().ReduceMotion {
		radius *= 1 - mobileMiniPlayPress*lift
	}
	var height float32
	var phase float64
	waveGain := smoothstep(.01, .08, progress)
	if waveGain > 0 && !p.Preferences().ReduceMotion && !hidden && !a.mainHidden {
		height = mobileMiniWaveAmplitude * waveGain * waveAmp * (1 - .42*lift)
		phase = p.Now().Sub(origin).Seconds() / mobileMiniWavePeriod
		if height > .005 {
			p.RepaintNext()
		} else {
			height = 0
		}
	}
	center := r.Center()
	trackColor := mobileMiniWavyTrackColor(pal)
	if progress <= 0 {
		mobileMiniWaveArc(path, center, radius, 0, 1, 0, 0, 1, true)
		p.StrokePath(path, stroke, trackColor)
		return
	}
	circumference := float32(2 * math.Pi * float64(max(radius, 1)))
	fullGap := (stroke + mobileMiniWaveGap) / circumference
	gap := fullGap * smoothstep(0, .025, progress)
	if remaining := 1 - progress - 2*gap; remaining > 0 {
		trackAlpha := smoothstep(0, .035, remaining)
		if trackAlpha > 0 {
			mobileMiniWaveArc(path, center, radius, progress+gap, 1-gap, 0, 0, 1, false)
			p.StrokePath(path, stroke, trackColor.Alpha(trackAlpha))
		}
	}
	// Relax the seam taper as the ring approaches 100% so a full ring closes into
	// a continuous 8-cycle wave wreath instead of flattening at 12 o'clock.
	seamFade := 1 - smoothstep(.94, 1, progress)
	closed := progress >= 1
	mobileMiniWaveArc(path, center, radius, 0, progress, height, phase, seamFade, closed)
	activeAlpha := smoothstep(0, .006, progress)
	p.StrokePath(path, stroke, pal.accent.Alpha(activeAlpha))
}

// mobileMiniPlainArc draws the plain circular arc used by the non-wavy glass mode.
func mobileMiniPlainArc(path *ui.Path, center ui.Point, radius, start, end float32) {
	mobileMiniWaveArc(path, center, radius, start, end, 0, 0, 1, start == 0 && end >= 1)
}

func mobileMiniWaveRamp(dist, fade float64) (val, deriv float64) {
	if fade <= 0 || dist >= fade {
		return 1, 0
	}
	if dist <= 0 {
		return 0, 0
	}
	u := dist / fade
	return u * u * (3 - 2*u), 6 * u * (1 - u) / fade
}

// Measure in turns from twelve o'clock and emit tangent-matched cubic Beziers
// from exact polar derivatives so wave crests stay smooth and symmetric at any
// progress cutoff.
func mobileMiniWaveArc(path *ui.Path, center ui.Point, radius, start, end, height float32, phase float64, seamFade float32, closed bool) {
	const (
		waves = float64(mobileMiniWaveCount)
		fade  = .45 / waves
		tau   = 2 * math.Pi
	)
	path.Reset()
	if end <= start {
		return
	}
	step := 1.0 / 16.0
	if height > 0 {
		step = 1.0 / (waves * 6)
	}
	s0, s1 := float64(start), float64(end)
	rad, amp, sf := float64(radius), float64(height), float64(clamp01(seamFade))
	eval := func(t float64) (x, y, dx, dy float32) {
		r, dr := rad, 0.0
		if amp > 0 {
			env, denv := 1.0, 0.0
			if sf > 0 {
				a, da := mobileMiniWaveRamp(t-s0, fade)
				b, db := mobileMiniWaveRamp(s1-t, fade)
				env = (1 - sf) + sf*a*b
				denv = sf * (da*b - a*db)
			}
			sinW, cosW := math.Sincos(tau * (waves*t - phase))
			r = rad + amp*env*sinW
			dr = amp * (denv*sinW + env*tau*waves*cosW)
		}
		sinT, cosT := math.Sincos(tau * t)
		return center.X + float32(r*sinT),
			center.Y - float32(r*cosT),
			float32(dr*sinT + tau*r*cosT),
			float32(-dr*cosT + tau*r*sinT)
	}
	t0 := s0
	x0, y0, dx0, dy0 := eval(t0)
	path.MoveTo(x0, y0)
	for t0 < s1 {
		t1 := min(s1, t0+step)
		x1, y1, dx1, dy1 := eval(t1)
		k := float32((t1 - t0) / 3)
		path.CubeTo(x0+dx0*k, y0+dy0*k, x1-dx1*k, y1-dy1*k, x1, y1)
		t0, x0, y0, dx0, dy0 = t1, x1, y1, dx1, dy1
	}
	if closed {
		path.Close()
	}
}
