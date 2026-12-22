package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const scrollHoverQuiet = 160 * time.Millisecond
const listHoverGlideDuration = 175 * time.Millisecond
const rowHoverRevealDelay = 120 * time.Millisecond
const rowHoverFadeDuration = 120 * time.Millisecond
const hoverLeaveGrace = 32 * time.Millisecond
const hoverFadeRate = 52.0
const glidePosEpsilon = 0.05
const glideVelEpsilon = 2.0

func rowHoverReveal(row ui.Element, hovered func() bool) func() bool {
	c := ui.Current()
	dwell := ui.NewSignal(false)
	var cancel func()
	ui.Watch(hovered, func(in, _ bool) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		dwell.Set(false)
		if in {
			cancel = c.After(rowHoverRevealDelay, func() { dwell.Set(true) })
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return func() bool { return row.FocusVisible() || dwell.Get() }
}

// scrollHoverAllowed keeps stationary pointers from lighting up passing rows.
func scrollHoverAllowed(container ui.Element, scrollY func() float32) func() bool {
	c := ui.Current()
	allowed := ui.NewSignal(true)
	var last, frozen ui.Point
	var cancel func()
	ui.Watch(scrollY, func(y, previous float32) {
		if math.Abs(float64(y-previous)) <= 0.5 {
			return
		}
		frozen = last
		allowed.Set(false)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(scrollHoverQuiet, func() { allowed.Set(true) })
	})
	container.OnPointerMove(func(x, y float32) {
		last = ui.Point{X: x, Y: y}
		dx, dy := x-frozen.X, y-frozen.Y
		if dx*dx+dy*dy > 6.25 {
			if cancel != nil {
				cancel()
				cancel = nil
			}
			allowed.Set(true)
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return allowed.Get
}

func quietHoverTint(p palette) s.Color {
	if p.hover.A > 0 && p.hover.A < 255 {
		return p.hover.Alpha(0.65)
	}
	return p.hover.Alpha(0.52)
}

type hoverGlideTarget struct {
	current *ui.Signal[hoverGlideRow]
	clip    ui.Element
}

type hoverGlideRow struct {
	row, clip  ui.Element
	active     bool
	suppressed bool
}

// within lets rows in a scroll view share the capsule with rows outside it.
func (t hoverGlideTarget) within(clip ui.Element) *hoverGlideTarget {
	t.clip = clip
	return &t
}

func (t *hoverGlideTarget) bind(row ui.Element, highlighted, allowHover func() bool) func() bool {
	inside := ui.NewSignal(false)
	row.OnHover(inside.Set)
	hovered := func() bool { return inside.Get() && allowHover() }
	if t != nil {
		type hoverState struct{ over, highlighted, suppressed bool }
		ui.Watch(func() hoverState {
			in := inside.Get()
			allow := allowHover()
			over := (in && allow) || row.FocusVisible()
			return hoverState{over, over && highlighted(), in && !allow}
		}, func(state, _ hoverState) {
			if state.over {
				t.current.Set(hoverGlideRow{row: row, clip: t.clip, active: !state.highlighted})
			} else if t.current.Peek().row == row {
				t.current.Set(hoverGlideRow{suppressed: state.suppressed})
			}
		})
		ui.OnCleanup(func() {
			if t.current.Peek().row == row {
				t.current.Set(hoverGlideRow{})
			}
		})
	}
	return hovered
}

// currentRowFill is the playing row's background at rest (0), under the pointer (1) and pressed (2).
func currentRowFill(p palette, level int) s.Color {
	if p.glass {
		return white.Alpha([...]float32{0.12, 0.16, 0.2}[level])
	}
	return radixGreen(p.dark, 3+level)
}

// background gives the current and pressed row its own color. The glide
// provides the hover fill when present.
func (t *hoverGlideTarget) background(row ui.Element, p palette, playing, allowHover func() bool) func() bool {
	c := ui.Current()
	hovered := t.bind(row, playing, allowHover)
	pressed := ui.NewSignal(false)
	row.OnPress(pressed.Set)
	transition := ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond}})
	instant := ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: -1}})
	row.Style(s.Background(func() s.Color {
		on, engaged := playing(), pressed.Get() || row.FocusVisible()
		switch {
		case on && engaged:
			return currentRowFill(p, 2)
		case on && hovered():
			return currentRowFill(p, 1)
		case on:
			return currentRowFill(p, 0)
		case engaged:
			return p.hover
		case t == nil && hovered():
			return quietHoverTint(p)
		default:
			return s.Transparent
		}
	}), s.Dynamic(func() s.Attr {
		if c.Preferences().ReduceMotion {
			return instant
		}
		return transition
	}))
	return hovered
}

type hoverGlideAxis struct {
	pos, vel float64
}

func (a *hoverGlideAxis) set(v float32) {
	a.pos = float64(v)
	a.vel = 0
}

// step advances a critically damped spring analytically toward target, keeping
// velocity across retargets so sweeping between rows never stalls or resets.
func (a *hoverGlideAxis) step(target float32, omega, dt float64) bool {
	t := float64(target)
	d0 := a.pos - t
	if math.Abs(d0) <= glidePosEpsilon && math.Abs(a.vel) <= glideVelEpsilon {
		a.pos = t
		a.vel = 0
		return false
	}
	if dt > 0 {
		e := math.Exp(-omega * dt)
		c2 := a.vel + omega*d0
		d := (d0 + c2*dt) * e
		v := (a.vel - omega*c2*dt) * e
		if math.Abs(d) <= glidePosEpsilon && math.Abs(v) <= glideVelEpsilon {
			a.pos = t
			a.vel = 0
			return false
		}
		a.pos = t + d
		a.vel = v
	}
	return true
}

type hoverGlideState struct {
	shown       bool
	animating   bool
	wasActive   bool
	row, clipEl ui.Element
	rowRect     ui.Rect
	x, y, w, h  hoverGlideAxis
	to          ui.Rect
	alpha, goal float32
	leaveGrace  float64
	clip        ui.Rect
	hasClip     bool
	lastPaint   time.Time
}

func (st *hoverGlideState) setRect(r ui.Rect) {
	st.x.set(r.X)
	st.y.set(r.Y)
	st.w.set(r.W)
	st.h.set(r.H)
	st.to = r
}

func (st *hoverGlideState) posRect() ui.Rect {
	return ui.Rect{
		X: float32(st.x.pos),
		Y: float32(st.y.pos),
		W: float32(st.w.pos),
		H: float32(st.h.pos),
	}
}

func (st *hoverGlideState) step(omega, dt float64) bool {
	mx := st.x.step(st.to.X, omega, dt)
	my := st.y.step(st.to.Y, omega, dt)
	mw := st.w.step(st.to.W, omega, dt)
	mh := st.h.step(st.to.H, omega, dt)
	return mx || my || mw || mh
}

// hoverGlide draws one highlight that follows the current hover target.
func hoverGlide(container ui.Element, fill s.Color, radius float32, duration time.Duration, top, bottom float32) *hoverGlideTarget {
	return hoverGlideWith(container, fill, radius, duration, top, bottom, nil)
}

// hoverGlideWith is hoverGlide with behind painted first in the same element,
// under its children, so another highlight can share the layer.
func hoverGlideWith(container ui.Element, fill s.Color, radius float32, duration time.Duration, top, bottom float32, behind func(p *ui.Painter, r ui.Rect)) *hoverGlideTarget {
	c := ui.Current()
	st := &hoverGlideState{}
	target := &hoverGlideTarget{current: ui.NewSignal(hoverGlideRow{})}
	omega := 6.64 / duration.Seconds()
	ui.Effect(func() {
		target.current.Get()
		container.Repaint()
	})
	container.Draw(func(p *ui.Painter, r ui.Rect) {
		if behind != nil {
			behind(p, r)
		}
		current := target.current.Peek()
		row, active := current.row, current.active
		anchor := !active && row.Valid()
		bounds := container.LayoutBounds()
		reduceMotion := c.Preferences().ReduceMotion
		now := p.Now()
		dt := 0.0
		if st.animating && !st.lastPaint.IsZero() {
			dt = min(0.05, max(0, now.Sub(st.lastPaint).Seconds()))
		}
		st.lastPaint = now

		hasRow := (active || anchor) && row.Valid()
		var rect ui.Rect
		if hasRow {
			rect = row.LayoutBounds()
			rect.X -= bounds.X
			rect.Y -= bounds.Y
			if rect.W <= 0 || rect.H <= 0 {
				hasRow = false
			}
		}

		if hasRow {
			clipChanged := st.shown && current.clip != st.clipEl
			jumpLimit := 7.0 * float64(rect.H)
			if clipChanged {
				jumpLimit = 4.5 * float64(rect.H)
			}
			switch {
			case !st.shown || reduceMotion || math.Abs(float64(rect.Y)-st.y.pos) > jumpLimit:
				st.setRect(rect)
			case row == st.row && rect != st.rowRect:
				// Follow scroll or layout shifts on the same row 1:1 without lagging.
				st.x.pos += float64(rect.X - st.rowRect.X)
				st.y.pos += float64(rect.Y - st.rowRect.Y)
				st.to = rect
				if st.w.vel == 0 && math.Abs(st.w.pos-float64(st.rowRect.W)) <= glidePosEpsilon {
					st.w.set(rect.W)
				}
				if st.h.vel == 0 && math.Abs(st.h.pos-float64(st.rowRect.H)) <= glidePosEpsilon {
					st.h.set(rect.H)
				}
			default:
				st.to = rect
			}
			st.shown = true
			st.row = row
			st.rowRect = rect
			st.clipEl = current.clip
			st.clip, st.hasClip = current.clip.LayoutBounds(), current.clip.Valid()
			st.clip.X -= bounds.X
			st.clip.Y -= bounds.Y
		}

		if active && hasRow {
			st.leaveGrace = 0
			st.wasActive = true
		} else if anchor || current.suppressed || reduceMotion {
			st.leaveGrace = 0
			st.wasActive = false
		} else if st.wasActive {
			st.wasActive = false
			if st.alpha > 0 {
				st.leaveGrace = hoverLeaveGrace.Seconds()
			}
		}

		fadeDt := dt
		if !(active && hasRow) && st.leaveGrace > 0 {
			if dt >= st.leaveGrace {
				fadeDt = dt - st.leaveGrace
				st.leaveGrace = 0
			} else {
				st.leaveGrace -= dt
				fadeDt = 0
			}
		}
		wantAlpha := float32(0)
		if (active && hasRow) || st.leaveGrace > 0 {
			wantAlpha = 1
		}
		if wantAlpha != st.goal {
			st.goal = wantAlpha
			if !st.animating && active && hasRow && st.alpha == 0 {
				fadeDt = 1.0 / 120
			}
		}
		if reduceMotion || (anchor && st.alpha == 0) {
			st.alpha = wantAlpha
		} else if fadeDt > 0 {
			st.alpha = wantAlpha + (st.alpha-wantAlpha)*float32(math.Exp(-hoverFadeRate*fadeDt))
		}
		if math.Abs(float64(st.alpha-wantAlpha)) <= 0.005 {
			st.alpha = wantAlpha
		}
		if st.alpha == 0 && !(active && hasRow) && st.leaveGrace == 0 {
			st.shown = anchor && hasRow
			if st.shown {
				st.setRect(st.to)
			} else {
				st.row = ui.Element{}
				st.rowRect = ui.Rect{}
				st.clipEl = ui.Element{}
			}
			st.animating = false
			return
		}

		moving := st.step(omega, dt)
		needFrame := st.alpha != wantAlpha || st.leaveGrace > 0 || moving
		st.animating = needFrame
		if needFrame {
			p.AnimationFrame()
		}

		pill := st.posRect()
		clip := ui.Rect{X: r.X, Y: r.Y + top, W: r.W, H: r.H - top - bottom}
		if st.hasClip {
			x, y := max(clip.X, r.X+st.clip.X), max(clip.Y, r.Y+st.clip.Y)
			right := min(clip.X+clip.W, r.X+st.clip.X+st.clip.W)
			bottom := min(clip.Y+clip.H, r.Y+st.clip.Y+st.clip.H)
			clip = ui.Rect{X: x, Y: y, W: right - x, H: bottom - y}
		}
		if st.alpha > 0 && clip.W > 0 && clip.H > 0 {
			color := fill.Alpha(st.alpha)
			p.Clip(clip, 0, func() {
				dx, dy := pill.X-st.to.X, pill.Y-st.to.Y
				if dx != 0 || dy != 0 {
					// Translate a target-aligned box in subpixels to avoid whole-pixel stepping
					// and fractional-DPI height wobble while gliding.
					base := ui.Rect{X: r.X + st.to.X, Y: r.Y + st.to.Y, W: pill.W, H: pill.H}
					p.Transform(ui.Matrix{A: 1, D: 1, X: dx, Y: dy}, func() {
						p.Fill(base, color, radius)
					})
					return
				}
				p.Fill(ui.Rect{X: r.X + pill.X, Y: r.Y + pill.Y, W: pill.W, H: pill.H}, color, radius)
			})
		}
	})
	return target
}
