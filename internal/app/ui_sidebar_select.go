package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	sidebarSelectGlideDuration = 220 * time.Millisecond
	sidebarSelectFadeRate      = 28.0
	sidebarSelectAlphaEpsilon  = 0.004
)

// sidebarPick is the sidebar row the selection highlight should cover: the row,
// the scroll viewport clipping it (zero for footer items) and whether a
// selection is showing at all.
type sidebarPick struct {
	row    ui.Element
	clip   ui.Element
	active bool
}

// sidebarSelection glides the sidebar's selected-item background between rows
// and fades it when the selection leaves or returns.
type sidebarSelection struct {
	current *ui.Signal[sidebarPick]

	shown     bool
	row       ui.Element
	rowRect   ui.Rect
	clipEl    ui.Element
	hasClip   bool
	x, y      hoverGlideAxis
	w, h      hoverGlideAxis
	to        ui.Rect
	alpha     float32
	goal      float32
	outActive bool
	outRect   ui.Rect
	outClipEl ui.Element
	outAlpha  float32
	animating bool
	lastPaint time.Time
}

// sidebarPickTarget points a sidebar row's selection binding at the highlight,
// clipped to its scroll viewport.
type sidebarPickTarget struct {
	sel  *sidebarSelection
	clip ui.Element
}

func (a *app) sidebarSelection() *sidebarSelection {
	if a.sidebarSel == nil {
		a.sidebarSel = &sidebarSelection{current: ui.NewSignal(sidebarPick{})}
	}
	return a.sidebarSel
}

func (s *sidebarSelection) within(clip ui.Element) sidebarPickTarget {
	return sidebarPickTarget{sel: s, clip: clip}
}

// unclipped targets a sidebar row outside the scrolling playlist list.
func (s *sidebarSelection) unclipped() sidebarPickTarget {
	return sidebarPickTarget{sel: s}
}

// bind points the highlight at row while selected reports true.
func (t sidebarPickTarget) bind(row ui.Element, selected func() bool) {
	s := t.sel
	ui.Watch(selected, func(on, _ bool) {
		cur := s.current.Peek()
		if on {
			next := sidebarPick{row: row, clip: t.clip, active: true}
			if cur != next {
				s.current.Set(next)
			}
			return
		}
		if cur.row == row && cur.active {
			cur.active = false
			s.current.Set(cur)
		}
	})
	ui.OnCleanup(func() {
		cur := s.current.Peek()
		if cur.row == row && cur.active {
			cur.active = false
			s.current.Set(cur)
		}
	})
}

func (s *sidebarSelection) setRect(r ui.Rect) {
	s.x.set(r.X)
	s.y.set(r.Y)
	s.w.set(r.W)
	s.h.set(r.H)
	s.to = r
}

func (s *sidebarSelection) posRect() ui.Rect {
	return ui.Rect{
		X: float32(s.x.pos),
		Y: float32(s.y.pos),
		W: float32(s.w.pos),
		H: float32(s.h.pos),
	}
}

func (s *sidebarSelection) step(omega, dt float64) bool {
	mx := s.x.step(s.to.X, omega, dt)
	my := s.y.step(s.to.Y, omega, dt)
	mw := s.w.step(s.to.W, omega, dt)
	mh := s.h.step(s.to.H, omega, dt)
	return mx || my || mw || mh
}

// paint draws the selection highlight in container's coordinates, before its
// children so item text and icons stay above it.
func (s *sidebarSelection) paint(p *ui.Painter, r ui.Rect, container ui.Element, fill s.Color, radius float32) {
	bounds := container.LayoutBounds()
	reduceMotion := p.ReduceMotion()
	now := p.Now()
	dt := 0.0
	if s.animating && !s.lastPaint.IsZero() {
		dt = min(0.05, max(0, now.Sub(s.lastPaint).Seconds()))
	}
	s.lastPaint = now
	omega := 6.64 / sidebarSelectGlideDuration.Seconds()
	target := s.current.Peek()

	hasRow := false
	var rect ui.Rect
	if target.active && target.row.Valid() {
		rect = target.row.LayoutBounds()
		rect.X -= bounds.X
		rect.Y -= bounds.Y
		hasRow = rect.W > 0 && rect.H > 0
	}

	if target.active && hasRow {
		clipOn := target.clip != (ui.Element{})
		clipChanged := s.shown && clipOn != s.hasClip
		switch {
		case !s.shown || reduceMotion:
			s.outActive, s.outAlpha = false, 0
			s.setRect(rect)
			s.alpha, s.goal = 1, 1
		case s.alpha == 0 || clipChanged:
			// A clip change cannot glide between viewports; crossfade the old
			// pill into the new one in place instead.
			if clipChanged && s.alpha > sidebarSelectAlphaEpsilon {
				s.outRect = s.posRect()
				s.outClipEl = s.clipEl
				s.outAlpha = s.alpha
				s.outActive = true
			}
			s.setRect(rect)
			s.alpha = 0
			s.goal = 1
		default:
			if target.row == s.row && rect != s.rowRect {
				// Follow scroll and layout shifts on the same row 1:1.
				s.x.pos += float64(rect.X - s.rowRect.X)
				s.y.pos += float64(rect.Y - s.rowRect.Y)
				s.to = rect
				if s.w.vel == 0 && math.Abs(s.w.pos-float64(s.rowRect.W)) <= glidePosEpsilon {
					s.w.set(rect.W)
				}
				if s.h.vel == 0 && math.Abs(s.h.pos-float64(s.rowRect.H)) <= glidePosEpsilon {
					s.h.set(rect.H)
				}
			} else {
				s.to = rect
			}
			s.goal = 1
		}
		s.shown = true
		s.row = target.row
		s.rowRect = rect
		s.clipEl = target.clip
		s.hasClip = clipOn
	} else {
		s.goal = 0
	}

	// Advance the old pill fading out after a clip change.
	if s.outActive {
		if reduceMotion {
			s.outActive, s.outAlpha = false, 0
		} else if dt > 0 {
			s.outAlpha *= float32(math.Exp(-sidebarSelectFadeRate * dt))
			if s.outAlpha <= sidebarSelectAlphaEpsilon {
				s.outActive, s.outAlpha = false, 0
			}
		}
	}
	// Advance the pill's opacity toward its goal.
	if reduceMotion {
		s.alpha = s.goal
	} else if s.goal > 0 || s.alpha > 0 {
		if dt > 0 {
			s.alpha += (s.goal - s.alpha) * float32(1-math.Exp(-sidebarSelectFadeRate*dt))
			if math.Abs(float64(s.alpha-s.goal)) <= sidebarSelectAlphaEpsilon {
				s.alpha = s.goal
			}
		}
	}
	moving := false
	if s.shown && (s.alpha > 0 || s.goal > 0) {
		moving = s.step(omega, dt)
	}
	if !target.active && s.alpha == 0 {
		s.setRect(s.to)
		moving = false
	}
	needFrame := s.alpha != s.goal || s.outActive || moving
	s.animating = needFrame
	if needFrame {
		p.AnimationFrame()
	}

	drawPill := func(rect ui.Rect, clipEl ui.Element, alpha float32) {
		if alpha <= sidebarSelectAlphaEpsilon {
			return
		}
		clip, ok := sidebarPillClip(r, bounds, clipEl)
		if !ok {
			return
		}
		p.Clip(clip, 0, func() {
			p.Fill(ui.Rect{X: r.X + rect.X, Y: r.Y + rect.Y, W: rect.W, H: rect.H}, fill.Alpha(alpha), radius)
		})
	}
	if s.outActive {
		drawPill(s.outRect, s.outClipEl, s.outAlpha)
	}
	if s.alpha > sidebarSelectAlphaEpsilon {
		pill := s.posRect()
		if clip, ok := sidebarPillClip(r, bounds, s.clipEl); ok {
			color := fill.Alpha(s.alpha)
			p.Clip(clip, 0, func() {
				dx, dy := pill.X-s.to.X, pill.Y-s.to.Y
				if dx != 0 || dy != 0 {
					// Translate a target-aligned box in subpixels as the glide
					// capsule does, avoiding whole-pixel stepping.
					base := ui.Rect{X: r.X + s.to.X, Y: r.Y + s.to.Y, W: pill.W, H: pill.H}
					p.Transform(ui.Matrix{A: 1, D: 1, X: dx, Y: dy}, func() {
						p.Fill(base, color, radius)
					})
					return
				}
				p.Fill(ui.Rect{X: r.X + pill.X, Y: r.Y + pill.Y, W: pill.W, H: pill.H}, color, radius)
			})
		}
	}
}

// sidebarPillClip clips the pill to the sidebar item viewport inside r.
func sidebarPillClip(r, bounds ui.Rect, clipEl ui.Element) (ui.Rect, bool) {
	clip := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	if clipEl.Valid() {
		cb := clipEl.LayoutBounds()
		if cb.W <= 0 || cb.H <= 0 {
			return clip, false
		}
		x := max(clip.X, r.X+cb.X-bounds.X)
		y := max(clip.Y, r.Y+cb.Y-bounds.Y)
		right := min(clip.X+clip.W, r.X+cb.X-bounds.X+cb.W)
		bottom := min(clip.Y+clip.H, r.Y+cb.Y-bounds.Y+cb.H)
		clip = ui.Rect{X: x, Y: y, W: right - x, H: bottom - y}
	}
	return clip, clip.W > 0 && clip.H > 0
}
