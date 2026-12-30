package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Kubai Icons (line set) and its hover motion choreography,
// MIT (c) 2026 Kubai087 and the Kubai Icons contributors.
// Paths and effect timings are reproduced from the Kubai Icons line set;
// see THIRD_PARTY_NOTICES.md for the licence and Lucide/Feather notices.

type kubaiLayer struct {
	key   string
	inner string
	ghost bool
	svg   *ui.SVG
}

type kubaiFxKind uint8

const (
	kubaiFxKeys kubaiFxKind = iota
	kubaiFxWiggle
	kubaiFxBeat
	kubaiFxRotate
	kubaiFxBounce
	kubaiFxTurn
)

type kubaiFx struct {
	kind    kubaiFxKind
	targets []string // empty means every non-ghost layer ("all")
	by      bool
	stagger float64 // ms between staggered targets
	ghost   bool
	ox, oy  float64 // pivot in 0..24 viewBox units (0,0 defaults to 12,12)
	ms      float64 // explicit active duration for keys/turn
	deg     float64 // rotation amplitude or total turn degrees
	hz      float64 // wiggle frequency
	amp     float64 // beat/bounce amplitude
	x, y    []float64
	r       []float64
	s       []float64
	sx, sy  []float64
	a       []float64
	// turn (globe 3D meridians)
	at   []float64
	step float64
	edge [2]float64
}

type kubaiPose struct {
	x, y   float64
	r      float64
	sx, sy float64
	a      float64
	hasA   bool
	ox, oy float64
}

func kubaiIdentityPose(ox, oy float64) kubaiPose {
	if ox == 0 && oy == 0 {
		ox, oy = 12, 12
	}
	return kubaiPose{sx: 1, sy: 1, a: 1, ox: ox, oy: oy}
}

type kubaiIconSpec struct {
	rest   *ui.SVG
	layers []kubaiLayer
	fx     []kubaiFx
	length float64 // ms for one cycle
	loop   bool
}

const (
	kubaiKeyStepMs    = 150.0
	kubaiSettleSec    = 0.42
	kubaiColorFadeMs  = 160.0
	kubaiGlobeArcRx   = 9.75
	kubaiCircleKappa  = 0.55228475
	kubaiViewBoxUnits = 24.0
)

func kubaiStrokePath(d string, sw float32) string {
	return fmt.Sprintf(`<path d="%s" fill="none" stroke="currentColor" stroke-width="%g" stroke-linecap="round" stroke-linejoin="round"/>`, d, sw)
}

func kubaiFillPath(d string) string {
	return fmt.Sprintf(`<path d="%s" fill="currentColor"/>`, d)
}

func kubaiWrapSVG(inner string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="17" height="17" fill="none" overflow="visible">` + inner + `</svg>`))
}

func kubaiBuildIcon(layers []kubaiLayer, fx ...kubaiFx) *kubaiIconSpec {
	var restBuf strings.Builder
	built := make([]kubaiLayer, len(layers))
	for i, l := range layers {
		l.svg = kubaiWrapSVG(`<g>` + l.inner + `</g>`)
		built[i] = l
		if !l.ghost {
			restBuf.WriteString(`<g>`)
			restBuf.WriteString(l.inner)
			restBuf.WriteString(`</g>`)
		}
	}
	spec := &kubaiIconSpec{
		rest:   kubaiWrapSVG(restBuf.String()),
		layers: built,
		fx:     fx,
	}
	for _, f := range fx {
		if f.kind == kubaiFxTurn {
			spec.loop = true
		}
		if d := f.duration(); d > spec.length {
			spec.length = d
		}
	}
	return spec
}

func (f kubaiFx) origin() (float64, float64) {
	if f.ox == 0 && f.oy == 0 {
		return 12, 12
	}
	return f.ox, f.oy
}

func (f kubaiFx) targetCount() int {
	if len(f.targets) == 0 {
		return 1
	}
	return len(f.targets)
}

func (f kubaiFx) keysActiveMs() float64 {
	if f.ms > 0 {
		return f.ms
	}
	n := max(1, len(f.x), len(f.y), len(f.r), len(f.s), len(f.sx), len(f.sy), len(f.a))
	return 190 + float64(n-1)*kubaiKeyStepMs
}

func (f kubaiFx) duration() float64 {
	switch f.kind {
	case kubaiFxBounce:
		stagger := f.stagger
		if stagger == 0 {
			stagger = 90
		}
		extra := 0.0
		if f.by && f.targetCount() > 1 {
			extra = float64(f.targetCount()-1) * stagger
		}
		return 720 + extra
	case kubaiFxBeat:
		return 760
	case kubaiFxWiggle:
		return 1000
	case kubaiFxRotate:
		if math.Abs(f.deg) >= 180 {
			return 1050
		}
		return 820
	case kubaiFxTurn:
		if f.ms > 0 {
			return f.ms
		}
		return 1100
	case kubaiFxKeys:
		stagger := f.stagger
		if stagger == 0 {
			stagger = 70
		}
		extra := 0.0
		if f.by && f.targetCount() > 1 {
			extra = float64(f.targetCount()-1) * stagger
		}
		return f.keysActiveMs() + kubaiSettleSec*1000 + extra
	}
	return 0
}

func kubaiClamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// kubaiSpringImpulse matches Kubai's damped sine impulse (W1), normalized to peak 1.
func kubaiSpringImpulse(t, freq, zeta float64) float64 {
	if t <= 0 {
		return 0
	}
	w := 2 * math.Pi * freq
	wd := w * math.Sqrt(1-zeta*zeta)
	tp := math.Atan(wd/(zeta*w)) / wd
	peak := math.Exp(-zeta*w*tp) * math.Sin(wd*tp)
	return math.Exp(-zeta*w*t) * math.Sin(wd*t) / peak
}

// kubaiSpringDecay matches Kubai's damped cosine settle curve (Y1), decaying from 1 to 0.
func kubaiSpringDecay(t, freq, zeta float64) float64 {
	if t <= 0 {
		return 1
	}
	w := 2 * math.Pi * freq
	wd := w * math.Sqrt(1-zeta*zeta)
	return math.Exp(-zeta*w*t) * (math.Cos(wd*t) + (zeta*w/wd)*math.Sin(wd*t))
}

func kubaiEaseOutCubic(t float64) float64 {
	t = kubaiClamp(t, 0, 1)
	u := 1 - t
	return 1 - u*u*u
}

func kubaiEaseInOutCubic(t float64) float64 {
	t = kubaiClamp(t, 0, 1)
	if t < 0.5 {
		return 4 * t * t * t
	}
	u := -2*t + 2
	return 1 - (u*u*u)/2
}

func kubaiSign(v float64) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}

func kubaiEvalChannel(vals []float64, rest float64, e, activeMs float64, isAlpha bool) float64 {
	if len(vals) == 0 {
		return rest
	}
	if e <= 0 {
		return rest
	}
	last := vals[len(vals)-1]
	if e >= activeMs {
		if isAlpha {
			return last + (rest-last)*kubaiEaseOutCubic((e-activeMs)/(kubaiSettleSec*600))
		}
		return rest + (last-rest)*kubaiSpringDecay((e-activeMs)/1000, 2.2, 0.55)
	}
	// Prepend rest so segment 0 eases from rest to vals[0], merging consecutive
	// moves in the same direction identically to Kubai's keys engine.
	n := len(vals)
	at := func(idx int) float64 {
		if idx == 0 {
			return rest
		}
		return vals[idx-1]
	}
	dir := func(idx int) int {
		return kubaiSign(at(idx+1) - at(idx))
	}
	h := activeMs / float64(n)
	y := min(n-1, int(math.Floor(e/h)))
	w := y + 1
	if b := dir(y); b != 0 {
		for y > 0 && dir(y-1) == b {
			y--
		}
		for w < n && dir(w) == b {
			w++
		}
	}
	frac := (e - float64(y)*h) / (float64(w-y) * h)
	ease := kubaiEaseInOutCubic(frac)
	if y == 0 {
		ease = kubaiEaseOutCubic(frac)
	}
	return at(y) + (at(w)-at(y))*ease
}

func (f kubaiFx) match(key string, ghost bool) (int, bool) {
	if len(f.targets) == 0 {
		return 0, !ghost
	}
	for i, target := range f.targets {
		if target == key {
			return i, true
		}
	}
	return 0, false
}

func (f kubaiFx) eval(elapsedMs float64, idx int) kubaiPose {
	ox, oy := f.origin()
	p := kubaiIdentityPose(ox, oy)
	switch f.kind {
	case kubaiFxBounce:
		stagger := f.stagger
		if stagger == 0 {
			stagger = 90
		}
		shift := 0.0
		if f.by {
			shift = float64(idx) * stagger
		}
		a := (elapsedMs - shift) / 1000
		amp := f.amp
		if amp == 0 {
			amp = 1.6
		}
		imp := kubaiSpringImpulse(a-0.07, 1.9, 0.45)
		squash := 0.0
		if a > 0 && a < 0.07 {
			squash = math.Sin(math.Pi * a / 0.07)
		}
		ripple := kubaiSpringImpulse(a-0.07, 3.8, 0.5)
		p.y = -amp * max(imp, -0.35)
		p.sy = 1 - 0.07*squash + 0.03*max(ripple, -0.6)
		p.sx = 1 + 0.04*squash
	case kubaiFxBeat:
		amp := f.amp
		if amp == 0 {
			amp = 0.12
		}
		pulse := func(offset float64) float64 {
			t := (elapsedMs - offset) / 200
			if t > 0 && t < 1 {
				s := math.Sin(math.Pi * t)
				return s * s
			}
			return 0
		}
		tail := kubaiSpringImpulse((elapsedMs-420)/1000, 3, 0.5)
		sc := 1 + amp*pulse(0) + amp*0.7*pulse(240) + 0.015*max(0, tail)
		p.sx, p.sy = sc, sc
	case kubaiFxWiggle:
		t := elapsedMs / 1000
		if t > 0 {
			hz := f.hz
			if hz == 0 {
				hz = 3
			}
			deg := f.deg
			if deg == 0 {
				deg = 10
			}
			env := math.Exp(-t*3.6) * kubaiClamp(t/0.05, 0, 1)
			p.r = deg * env * math.Sin(2*math.Pi*hz*t)
		}
	case kubaiFxRotate:
		deg := f.deg
		if deg == 0 {
			deg = 360
		}
		big := math.Abs(deg) >= 180
		freq, zeta := 1.9, 0.5
		if big {
			freq, zeta = 1.25, 0.62
		}
		p.r = deg * (1 - kubaiSpringDecay(elapsedMs/1000, freq, zeta))
	case kubaiFxKeys:
		e := elapsedMs
		if f.by {
			stagger := f.stagger
			if stagger == 0 {
				stagger = 70
			}
			e -= float64(idx) * stagger
		}
		active := f.keysActiveMs()
		p.x = kubaiEvalChannel(f.x, 0, e, active, false)
		p.y = kubaiEvalChannel(f.y, 0, e, active, false)
		p.r = kubaiEvalChannel(f.r, 0, e, active, false)
		s := kubaiEvalChannel(f.s, 1, e, active, false)
		sx := kubaiEvalChannel(f.sx, 1, e, active, false)
		sy := kubaiEvalChannel(f.sy, 1, e, active, false)
		p.sx = s * sx
		p.sy = s * sy
		if len(f.a) > 0 {
			restA := 1.0
			if f.ghost {
				restA = 0
			}
			p.a = kubaiClamp(kubaiEvalChannel(f.a, restA, e, active, true), 0, 1)
			p.hasA = true
		}
	}
	return p
}

func (p kubaiPose) isIdentity() bool {
	return math.Abs(p.x) < 1e-4 && math.Abs(p.y) < 1e-4 && math.Abs(p.r) < 1e-4 &&
		math.Abs(p.sx-1) < 1e-4 && math.Abs(p.sy-1) < 1e-4
}

func (p kubaiPose) matrix(r ui.Rect) ui.Matrix {
	scaleX := float64(r.W) / kubaiViewBoxUnits
	scaleY := float64(r.H) / kubaiViewBoxUnits
	px := float64(r.X) + p.ox*scaleX
	py := float64(r.Y) + p.oy*scaleY
	tx := p.x * scaleX
	ty := p.y * scaleY
	rad := p.r * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	a := cos * p.sx
	b := sin * p.sx
	c := -sin * p.sy
	d := cos * p.sy
	return ui.Matrix{
		A: float32(a),
		B: float32(b),
		C: float32(c),
		D: float32(d),
		X: float32(px + tx - (a*px + c*py)),
		Y: float32(py + ty - (b*px + d*py)),
	}
}

func (spec *kubaiIconSpec) layerState(layer kubaiLayer, elapsedMs float64, r ui.Rect) (ui.Matrix, float32, bool) {
	m := ui.Identity
	alpha := 1.0
	hasAlpha := false
	transformed := false
	for _, f := range spec.fx {
		if f.kind == kubaiFxTurn {
			continue
		}
		idx, ok := f.match(layer.key, layer.ghost)
		if !ok {
			continue
		}
		pose := f.eval(elapsedMs, idx)
		if !pose.isIdentity() {
			// Apply later, more specific effects before earlier outer effects.
			m = pose.matrix(r).Then(m)
			transformed = true
		}
		if pose.hasA {
			if hasAlpha {
				alpha *= pose.a
			} else {
				alpha = pose.a
				hasAlpha = true
			}
		}
	}
	if !hasAlpha && layer.ghost {
		alpha = 0
	}
	return m, float32(kubaiClamp(alpha, 0, 1)), transformed
}

func kubaiTurnMeridian(f kubaiFx, idx int, elapsedMs float64) (lonDeg, alpha float64) {
	ms := f.ms
	if ms <= 0 {
		ms = 1100
	}
	phase := math.Mod(elapsedMs, ms)
	if phase < 0 {
		phase += ms
	}
	lonDeg = f.at[idx] + f.step*(phase/ms)
	d := math.Abs(math.Mod(lonDeg+540, 360) - 180)
	lo, hi := f.edge[0], f.edge[1]
	if hi <= lo {
		lo, hi = 70, 90
	}
	alpha = 1 - kubaiClamp((d-lo)/(hi-lo), 0, 1)
	return lonDeg, alpha
}

func drawKubaiMeridian(p *ui.Painter, r ui.Rect, lonDeg float64, c style.Color) {
	if c.A == 0 {
		return
	}
	sx := r.W / kubaiViewBoxUnits
	sy := r.H / kubaiViewBoxUnits
	cx := r.X + 12*sx
	cy := r.Y + 12*sy
	top := r.Y + 2*sy
	bot := r.Y + 22*sy
	ry := 10 * sy
	rx := float32(kubaiGlobeArcRx*math.Sin(lonDeg*math.Pi/180)) * sx
	k := float32(kubaiCircleKappa)
	path := &ui.Path{}
	path.MoveTo(cx, top)
	path.CubeTo(cx+rx*k, top, cx+rx, cy-ry*k, cx+rx, cy)
	path.CubeTo(cx+rx, cy+ry*k, cx+rx*k, bot, cx, bot)
	p.StrokePath(path, 1.85*sx, c)
}

func (spec *kubaiIconSpec) paintAt(p *ui.Painter, r ui.Rect, c style.Color, elapsedMs float64, resting bool) {
	if resting || len(spec.fx) == 0 {
		p.Icon(spec.rest, r, c)
		return
	}
	for _, f := range spec.fx {
		if f.kind == kubaiFxTurn {
			for idx := range f.at {
				lonDeg, alpha := kubaiTurnMeridian(f, idx, elapsedMs)
				if alpha > 0.005 {
					drawKubaiMeridian(p, r, lonDeg, c.Alpha(float32(alpha)))
				}
			}
		}
	}
	for _, layer := range spec.layers {
		if spec.loop && (layer.key == "west" || layer.key == "east" || layer.key == "back") {
			continue
		}
		m, alpha, transformed := spec.layerState(layer, elapsedMs, r)
		if alpha <= 0.005 {
			continue
		}
		lc := c
		if alpha < 0.999 {
			lc = c.Alpha(alpha)
		}
		if transformed {
			p.Transform(m, func() {
				p.Icon(layer.svg, r, lc)
			})
		} else {
			p.Icon(layer.svg, r, lc)
		}
	}
}

var kubaiSpecs = func() map[string]*kubaiIconSpec {
	return map[string]*kubaiIconSpec{
		"x": kubaiBuildIcon([]kubaiLayer{
			{key: "x", inner: kubaiStrokePath("M4 4L20 20M20 4L4 20", 2)},
		}),
		"radio": kubaiBuildIcon([]kubaiLayer{
			{key: "base", inner: kubaiStrokePath("M6 7L18 2.5", 1.9) +
				kubaiStrokePath("M2 12.4C2 10.171 2 8.757 2.879 7.879C3.757 7 5.171 7 7.4 7L16.6 7C18.829 7 20.243 7 21.121 7.879C22 8.757 22 10.171 22 12.4L22 14.6C22 16.829 22 18.243 21.121 19.121C20.243 20 18.829 20 16.6 20L7.4 20C5.171 20 3.757 20 2.879 19.121C2 18.243 2 16.829 2 14.6Z", 1.9) +
				kubaiStrokePath("M15 12L18 12M15 16L18 16", 1.9)},
			{key: "grille", inner: kubaiStrokePath("M6 13.5A2.5 2.5 0 1 1 11 13.5A2.5 2.5 0 1 1 6 13.5Z", 1.9)},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"grille"}, ox: 8.5, oy: 13.5, s: []float64{0.75, 1.08, 0.85}, ms: 520,
		}),
		"compass": kubaiBuildIcon([]kubaiLayer{
			{key: "face", inner: kubaiStrokePath("M2 12A10 10 0 1 1 22 12A10 10 0 1 1 2 12Z", 1.9)},
			{key: "needle", inner: kubaiStrokePath("M11.905 8.817C13.057 7.849 13.593 7.399 14.119 7.655C14.645 7.912 14.62 8.611 14.566 10.115L14.479 12.559C14.47 12.823 14.463 13.013 14.389 13.165C14.314 13.318 14.169 13.44 13.967 13.61L12.095 15.183C10.943 16.151 10.407 16.601 9.881 16.345C9.355 16.088 9.38 15.389 9.434 13.885L9.521 11.441C9.53 11.177 9.537 10.987 9.611 10.835C9.686 10.682 9.831 10.56 10.033 10.39Z", 1.9)},
		}, kubaiFx{
			kind: kubaiFxWiggle, targets: []string{"needle"}, ox: 12, oy: 12, deg: 28, hz: 2,
		}),
		"heart": kubaiBuildIcon([]kubaiLayer{
			{key: "heart", inner: kubaiStrokePath("M12 21.6L5 14.6C3.5 13.1 2 11.848 2 9.856A5.556 5.556 0 0 1 12 6.522A5.556 5.556 0 0 1 22 9.856C22 11.848 20.5 13.1 19 14.6Z", 1.9)},
		}, kubaiFx{
			kind: kubaiFxBeat, ox: 12, oy: 12.5, amp: 0.08,
		}),
		"focus": kubaiBuildIcon([]kubaiLayer{
			{key: "frame", inner: kubaiStrokePath("M3 8L3 7C3 5.939 3.421 4.922 4.172 4.172C4.922 3.421 5.939 3 7 3L8 3M16 3L17 3C18.061 3 19.078 3.421 19.828 4.172C20.579 4.922 21 5.939 21 7L21 8M21 16L21 17C21 18.061 20.579 19.078 19.828 19.828C19.078 20.579 18.061 21 17 21L16 21M8 21L7 21C5.939 21 4.922 20.579 4.172 19.828C3.421 19.078 3 18.061 3 17L3 16", 1.85)},
			{key: "point", inner: kubaiStrokePath("M9.5 12A2.5 2.5 0 1 1 14.5 12A2.5 2.5 0 1 1 9.5 12Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"frame"}, ox: 12, oy: 12, s: []float64{0.86, 1.02}, ms: 420,
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"point"}, ox: 12, oy: 12, s: []float64{1.25, 1}, ms: 420,
		}),
		"beach-umbrella": kubaiBuildIcon([]kubaiLayer{
			{key: "umbrella", inner: kubaiStrokePath("M12 10.303L12 21M4 21L20 21", 1.85) +
				kubaiStrokePath("M3 12A9 9 0 0 1 21 12A3.5 3.5 0 0 0 15 12A3.5 3.5 0 0 0 9 12A3.5 3.5 0 0 0 3 12Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxWiggle, ox: 12, oy: 22, deg: 4, hz: 1.8,
		}),
		"plane": kubaiBuildIcon([]kubaiLayer{
			{key: "plane", inner: kubaiStrokePath("M19.528 2.294C20.892 1.767 22.233 3.108 21.706 4.472L21.706 4.472C21.612 4.715 21.468 4.936 21.284 5.12L17.444 8.96L19.093 19.234C19.122 19.417 19.165 19.683 19.091 19.912C19.017 20.141 18.826 20.331 18.695 20.462L18.695 20.462C18.322 20.835 17.89 21.267 17.372 21.17C16.854 21.073 16.608 20.515 16.394 20.032L13.325 13.079L10.195 16.209L10.809 20.473C10.827 20.601 10.858 20.811 10.798 20.991C10.738 21.17 10.588 21.32 10.496 21.412L10.496 21.412C10.278 21.63 9.977 21.931 9.607 21.9C9.237 21.868 8.99 21.521 8.812 21.269L7.223 19.026C7.202 18.995 7.185 18.972 7.169 18.952C7.152 18.933 7.132 18.913 7.106 18.886L5.114 16.894C5.087 16.868 5.067 16.848 5.048 16.831C5.028 16.815 5.005 16.798 4.974 16.777L2.731 15.188C2.479 15.01 2.132 14.763 2.1 14.393C2.069 14.023 2.37 13.722 2.588 13.504L2.588 13.504C2.68 13.412 2.83 13.262 3.009 13.202C3.189 13.142 3.399 13.173 3.527 13.191L7.791 13.805L10.921 10.675L3.968 7.606C3.485 7.392 2.927 7.146 2.83 6.628C2.733 6.11 3.165 5.678 3.538 5.305L3.538 5.305C3.669 5.174 3.859 4.983 4.088 4.909C4.317 4.835 4.583 4.878 4.766 4.907L15.04 6.556L18.88 2.716C19.064 2.532 19.285 2.388 19.528 2.294Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, x: []float64{0.8, -0.3}, y: []float64{-0.8, 0.3}, ms: 340,
		}),
		"moon-star": kubaiBuildIcon([]kubaiLayer{
			{key: "moon", inner: kubaiStrokePath("M10.774 2.573A9.5 9.5 0 1 0 21.377 13.176A8.36 8.36 0 0 1 10.774 2.573Z", 1.85)},
			{key: "star", inner: kubaiFillPath("M17.82 2.974C18.059 2.407 18.168 2.149 18.4 2.149C18.632 2.149 18.741 2.407 18.98 2.974L19.531 4.277C19.555 4.333 19.572 4.373 19.599 4.401C19.627 4.428 19.667 4.445 19.723 4.469L21.026 5.02C21.593 5.259 21.851 5.368 21.851 5.6C21.851 5.832 21.593 5.941 21.026 6.18L19.723 6.731C19.667 6.755 19.627 6.772 19.599 6.799C19.572 6.827 19.555 6.867 19.531 6.923L18.98 8.226C18.741 8.793 18.632 9.051 18.4 9.051C18.168 9.051 18.059 8.793 17.82 8.226L17.269 6.923C17.245 6.867 17.228 6.827 17.201 6.799C17.173 6.772 17.133 6.755 17.077 6.731L15.774 6.18C15.207 5.941 14.949 5.832 14.949 5.6C14.949 5.368 15.207 5.259 15.774 5.02L17.077 4.469C17.133 4.445 17.173 4.428 17.201 4.401C17.228 4.373 17.245 4.333 17.269 4.277Z")},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"star"}, ox: 18.4, oy: 5.6, s: []float64{1.3, 0.6}, ms: 380,
		}, kubaiFx{
			kind: kubaiFxWiggle, targets: []string{"moon"}, ox: 12, oy: 12, deg: 6, hz: 2,
		}),
		"zap": kubaiBuildIcon([]kubaiLayer{
			{key: "bolt", inner: kubaiStrokePath("M13.388 5.509C13.583 3.256 13.66 2.361 12.994 2.077C12.328 1.793 11.736 2.467 10.243 4.166L4.226 11.012C3.142 12.245 2.633 12.824 2.899 13.412C3.165 14 3.936 14 5.578 14L11 14L10.612 18.491C10.417 20.744 10.34 21.639 11.006 21.923C11.672 22.207 12.264 21.533 13.757 19.834L19.774 12.988C20.858 11.755 21.367 11.176 21.101 10.588C20.835 10 20.064 10 18.422 10L13 10Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, ox: 12, oy: 12, a: []float64{0.15, 1, 0.15, 1}, s: []float64{1.05}, ms: 520,
		}),
		"waves": kubaiBuildIcon([]kubaiLayer{
			{key: "w0", inner: kubaiStrokePath("M3 4.75A2.438 2.438 0 0 1 7.5 4.75A2.438 2.438 0 0 0 12 4.75A2.438 2.438 0 0 1 16.5 4.75A2.438 2.438 0 0 0 21 4.75", 1.85)},
			{key: "w1", inner: kubaiStrokePath("M3 12A2.438 2.438 0 0 1 7.5 12A2.438 2.438 0 0 0 12 12A2.438 2.438 0 0 1 16.5 12A2.438 2.438 0 0 0 21 12", 1.85)},
			{key: "w2", inner: kubaiStrokePath("M3 19.25A2.438 2.438 0 0 1 7.5 19.25A2.438 2.438 0 0 0 12 19.25A2.438 2.438 0 0 1 16.5 19.25A2.438 2.438 0 0 0 21 19.25", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"w0", "w1", "w2"}, by: true, stagger: 90, x: []float64{1, -0.8, 0.2},
		}),
		"disc": kubaiBuildIcon([]kubaiLayer{
			{key: "base", inner: kubaiStrokePath("M2 12A10 10 0 1 1 22 12A10 10 0 1 1 2 12Z", 1.85) +
				kubaiStrokePath("M10.25 12A1.75 1.75 0 1 1 13.75 12A1.75 1.75 0 1 1 10.25 12Z", 1.85)},
			{key: "shine", inner: kubaiStrokePath("M6.479 9.991A5.875 5.875 0 0 1 9.991 6.479", 1.85)},
		}, kubaiFx{
			kind: kubaiFxRotate, targets: []string{"shine"}, ox: 12, oy: 12, deg: 180,
		}),
		"flame": kubaiBuildIcon([]kubaiLayer{
			{key: "outer", inner: kubaiStrokePath("M5.5 15.5A6.5 6.5 0 0 0 18.5 15.5A16.857 16.857 0 0 0 12 2.2A16.857 16.857 0 0 0 5.5 15.5Z", 1.85)},
			{key: "inner", inner: kubaiStrokePath("M10 16A2 2 0 0 0 14 16A5.623 5.623 0 0 0 12 11.7A5.623 5.623 0 0 0 10 16Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"outer", "inner"}, ox: 12, oy: 23, sy: []float64{1.04, 0.96, 1.02}, sx: []float64{0.95, 1.03}, ms: 520,
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"inner"}, ox: 12, oy: 19, sy: []float64{1.2, 0.9, 1.1}, ms: 520,
		}),
		"sparkles": kubaiBuildIcon([]kubaiLayer{
			{key: "big", inner: kubaiStrokePath("M9.344 7.244C9.986 5.021 10.223 4.2 10.9 4.2C11.577 4.2 11.814 5.021 12.456 7.244L13.282 10.103C13.339 10.3 13.379 10.439 13.47 10.53C13.561 10.621 13.7 10.661 13.897 10.718L16.756 11.544C18.979 12.186 19.8 12.423 19.8 13.1C19.8 13.777 18.979 14.014 16.756 14.656L13.897 15.482C13.7 15.539 13.561 15.579 13.47 15.67C13.379 15.761 13.339 15.9 13.282 16.097L12.456 18.956C11.814 21.179 11.577 22 10.9 22C10.223 22 9.986 21.179 9.344 18.956L8.518 16.097C8.461 15.9 8.421 15.761 8.33 15.67C8.239 15.579 8.1 15.539 7.903 15.482L5.044 14.656C2.821 14.014 2 13.777 2 13.1C2 12.423 2.821 12.186 5.044 11.544L7.903 10.718C8.1 10.661 8.239 10.621 8.33 10.53C8.421 10.439 8.461 10.3 8.518 10.103Z", 1.85)},
			{key: "small", inner: kubaiFillPath("M19.098 2.104C19.347 1.307 19.442 1 19.7 1C19.958 1 20.053 1.307 20.302 2.104L20.624 3.139C20.647 3.214 20.663 3.267 20.698 3.302C20.733 3.337 20.786 3.353 20.861 3.376L21.896 3.698C22.693 3.947 23 4.042 23 4.3C23 4.558 22.693 4.653 21.896 4.902L20.861 5.224C20.786 5.247 20.733 5.263 20.698 5.298C20.663 5.333 20.647 5.386 20.624 5.461L20.302 6.496C20.053 7.293 19.958 7.6 19.7 7.6C19.442 7.6 19.347 7.293 19.098 6.496L18.776 5.461C18.753 5.386 18.737 5.333 18.702 5.298C18.667 5.263 18.614 5.247 18.539 5.224L17.504 4.902C16.707 4.653 16.4 4.558 16.4 4.3C16.4 4.042 16.707 3.947 17.504 3.698L18.539 3.376C18.614 3.353 18.667 3.337 18.702 3.302C18.737 3.267 18.753 3.214 18.776 3.139Z")},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"big"}, ox: 10.9, oy: 13.1, s: []float64{0.82, 1.05},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"small"}, ox: 19.7, oy: 4.3, s: []float64{1.3, 0.6}, ms: 380,
		}),
		"mic": kubaiBuildIcon([]kubaiLayer{
			{key: "base", inner: kubaiStrokePath("M9 5C9 3.343 10.343 2 12 2L12 2C13.657 2 15 3.343 15 5L15 11C15 12.657 13.657 14 12 14L12 14C10.343 14 9 12.657 9 11Z", 1.85) +
				kubaiStrokePath("M19.5 11A7.5 7.5 0 0 1 4.5 11", 1.85) +
				kubaiStrokePath("M12 18.5L12 22M9 22L15 22", 1.85)},
			{key: "g1", inner: kubaiStrokePath("M10.7 6L13.3 6", 1.85), ghost: true},
			{key: "g2", inner: kubaiStrokePath("M10.7 10L13.3 10", 1.85), ghost: true},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"g1", "g2"}, by: true, stagger: 120, ghost: true, a: []float64{1, 1, 1},
		}),
		"star": kubaiBuildIcon([]kubaiLayer{
			{key: "star", inner: kubaiStrokePath("M9.511 4.745C10.539 2.981 11.08 2.051 12 2.051C12.92 2.051 13.461 2.981 14.489 4.745L15.464 6.42C15.613 6.675 15.719 6.858 15.873 6.97C16.026 7.081 16.233 7.126 16.521 7.188L18.416 7.599C20.411 8.031 21.463 8.258 21.747 9.133C22.031 10.008 21.314 10.81 19.954 12.332L18.663 13.778C18.466 13.998 18.325 14.156 18.266 14.336C18.208 14.516 18.229 14.727 18.259 15.02L18.454 16.949C18.66 18.98 18.768 20.051 18.024 20.591C17.28 21.132 16.295 20.698 14.427 19.875L12.653 19.093C12.384 18.974 12.19 18.889 12 18.889C11.81 18.889 11.616 18.974 11.347 19.093L9.573 19.875C7.705 20.698 6.72 21.132 5.976 20.591C5.232 20.051 5.34 18.98 5.546 16.949L5.741 15.02C5.771 14.727 5.792 14.516 5.734 14.336C5.675 14.156 5.534 13.998 5.337 13.778L4.046 12.332C2.686 10.81 1.969 10.008 2.253 9.133C2.537 8.258 3.589 8.031 5.584 7.599L7.479 7.188C7.767 7.126 7.974 7.081 8.127 6.97C8.281 6.858 8.387 6.675 8.536 6.42Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxRotate, ox: 12, oy: 12.3, deg: 72,
		}, kubaiFx{
			kind: kubaiFxKeys, ox: 12, oy: 12.3, s: []float64{0.84, 1.04},
		}),
		"headphones": kubaiBuildIcon([]kubaiLayer{
			{key: "headphones", inner: kubaiStrokePath("M2 16V12A10 10 0 0 1 22 12V16", 1.85) +
				kubaiStrokePath("M2 17C2 16.321 2 15.732 2.366 15.366C2.732 15 3.321 15 4 15L4 15C4.679 15 5.268 15 5.634 15.366C6 15.732 6 16.321 6 17L6 20C6 20.679 6 21.268 5.634 21.634C5.268 22 4.679 22 4 22L4 22C3.321 22 2.732 22 2.366 21.634C2 21.268 2 20.679 2 20Z", 1.85) +
				kubaiStrokePath("M18 17C18 16.321 18 15.732 18.366 15.366C18.732 15 19.321 15 20 15L20 15C20.679 15 21.268 15 21.634 15.366C22 15.732 22 16.321 22 17L22 20C22 20.679 22 21.268 21.634 21.634C21.268 22 20.679 22 20 22L20 22C19.321 22 18.732 22 18.366 21.634C18 21.268 18 20.679 18 20Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxBeat, ox: 12, oy: 14.5, amp: 0.06,
		}),
		"gem": kubaiBuildIcon([]kubaiLayer{
			{key: "gem", inner: kubaiStrokePath("M5.909 3.596C6.13 3.35 6.29 3.173 6.484 3.086C6.678 3 6.916 3 7.247 3L16.753 3C17.084 3 17.322 3 17.516 3.086C17.71 3.173 17.87 3.35 18.091 3.596L21.177 7.024C21.569 7.461 21.832 7.753 21.854 8.099C21.876 8.446 21.653 8.769 21.32 9.252L14.221 19.526C13.304 20.853 12.787 21.602 12 21.602C11.213 21.602 10.696 20.853 9.779 19.526L2.68 9.252C2.347 8.769 2.124 8.446 2.146 8.099C2.168 7.753 2.431 7.461 2.823 7.024Z", 1.85) +
				kubaiStrokePath("M2.159 8L21.841 8", 1.85) +
				kubaiStrokePath("M12 3L8 8L12 21.602M12 3L16 8L12 21.602", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, ox: 12, oy: 12, r: []float64{-8, 4}, s: []float64{1.04},
		}),
		"clock": kubaiBuildIcon([]kubaiLayer{
			{key: "base", inner: kubaiStrokePath("M2 12A10 10 0 1 1 22 12A10 10 0 1 1 2 12Z", 1.85) +
				kubaiStrokePath("M12 12L16.5 12", 1.85)},
			{key: "min", inner: kubaiStrokePath("M12 12L12 6.25", 1.85)},
		}, kubaiFx{
			kind: kubaiFxRotate, targets: []string{"min"}, ox: 12, oy: 12, deg: 360,
		}),
		"coffee": kubaiBuildIcon([]kubaiLayer{
			{key: "base", inner: kubaiStrokePath("M4 9.9C4 9.528 4 9.293 4.146 9.146C4.293 9 4.529 9 4.9 9L15.1 9C15.472 9 15.707 9 15.854 9.146C16 9.293 16 9.528 16 9.9L16 11.6C16 13.829 16 15.243 15.121 16.121C14.243 17 12.829 17 10.6 17L9.4 17C7.171 17 5.757 17 4.879 16.121C4 15.243 4 13.829 4 11.6Z", 1.85) +
				kubaiStrokePath("M16 10L18 10C19.657 10 21 11.343 21 13L21 13C21 14.657 19.657 16 18 16L16 16", 1.85) +
				kubaiStrokePath("M3 21L21 21", 1.85)},
			{key: "s1", inner: kubaiStrokePath("M8 3L8 5", 1.85)},
			{key: "s2", inner: kubaiStrokePath("M12 3L12 5", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"s1", "s2"}, by: true, stagger: 120, y: []float64{-1.2, 0.8, 0}, a: []float64{0, 0, 1},
		}),
		"wand": kubaiBuildIcon([]kubaiLayer{
			{key: "stick", inner: kubaiStrokePath("M2.35 21.65L11.55 12.45", 1.85)},
			{key: "star", inner: kubaiStrokePath("M16.027 4.638C16.594 2.847 16.814 2.151 17.4 2.151C17.986 2.151 18.206 2.847 18.773 4.638L18.915 5.085L19.362 5.227C21.153 5.794 21.849 6.014 21.849 6.6C21.849 7.186 21.153 7.406 19.362 7.973L18.915 8.115L18.773 8.562C18.206 10.353 17.986 11.049 17.4 11.049C16.814 11.049 16.594 10.353 16.027 8.562L15.885 8.115L15.438 7.973C13.647 7.406 12.951 7.186 12.951 6.6C12.951 6.014 13.647 5.794 15.438 5.227L15.885 5.085Z", 1.85)},
			{key: "d1", inner: kubaiFillPath("M4.24 6.05A1.36 1.36 0 1 1 6.96 6.05A1.36 1.36 0 1 1 4.24 6.05Z")},
			{key: "d2", inner: kubaiFillPath("M19.39 18.6A1.36 1.36 0 1 1 22.11 18.6A1.36 1.36 0 1 1 19.39 18.6Z")},
		}, kubaiFx{
			kind: kubaiFxWiggle, targets: []string{"stick", "star"}, ox: 2.35, oy: 21.65, deg: 6, hz: 2.6,
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"star"}, ox: 17.4, oy: 6.6, s: []float64{0.6, 1.1}, ms: 420,
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"d1", "d2"}, by: true, stagger: 120, a: []float64{0.2, 1},
		}),
		"history": kubaiBuildIcon([]kubaiLayer{
			{key: "outer", inner: kubaiStrokePath("M4.281 10.865A8.25 8.25 0 1 1 6.416 18.834", 1.85) +
				kubaiStrokePath("M2.93 7.26L4.281 10.865L7.886 9.514", 1.85)},
			{key: "hands", inner: kubaiStrokePath("M12 13L12 8.75", 1.85) +
				kubaiStrokePath("M12 13L15.825 13", 1.85)},
		}, kubaiFx{
			kind: kubaiFxRotate, targets: []string{"hands"}, ox: 12, oy: 13, deg: -360,
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"outer"}, ox: 12.25, oy: 13, r: []float64{-25}, s: []float64{0.94},
		}),
		"globe": kubaiBuildIcon([]kubaiLayer{
			{key: "ring", inner: kubaiStrokePath("M2 12A10 10 0 1 1 22 12A10 10 0 1 1 2 12Z", 1.85) +
				kubaiStrokePath("M2.25 12L21.75 12", 1.85)},
			{key: "west", inner: kubaiStrokePath("M12 2A4.95 10 0 0 0 12 22", 1.85)},
			{key: "east", inner: kubaiStrokePath("M12 2A4.95 10 0 0 1 12 22", 1.85)},
			{key: "back", inner: kubaiStrokePath("M12 2A9.747 10 0 0 0 12 22", 1.85), ghost: true},
		}, kubaiFx{
			kind: kubaiFxTurn, at: []float64{-30.51, 30.51, -91.53}, step: 61.02, ms: 900, edge: [2]float64{66, 90},
		}),
		"mountain": kubaiBuildIcon([]kubaiLayer{
			{key: "peaks", inner: kubaiStrokePath("M3.758 20C2.888 20 2.399 20 2.16 19.651C1.922 19.303 2.1 18.847 2.416 18.036L6.779 6.86C7.489 5.04 7.824 4.181 8.595 4.138C9.365 4.095 9.794 4.911 10.703 6.64L12.466 9.994C12.728 10.492 12.873 10.768 13.141 10.795C13.408 10.821 13.605 10.579 13.96 10.143L14.368 9.642C15.289 8.51 15.785 7.901 16.452 7.992C17.119 8.082 17.434 8.801 18.021 10.138L21.464 17.981C21.83 18.815 22.032 19.275 21.795 19.637C21.558 20 21.055 20 20.145 20Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxBounce, ox: 12, oy: 21, amp: 0.8,
		}),
		"music": kubaiBuildIcon([]kubaiLayer{
			{key: "music", inner: kubaiStrokePath("M8 18L8 5.5L20 3L20 16", 1.85) +
				kubaiStrokePath("M2 18A3 3 0 1 1 8 18A3 3 0 1 1 2 18Z", 1.85) +
				kubaiStrokePath("M14 16A3 3 0 1 1 20 16A3 3 0 1 1 14 16Z", 1.85)},
		}, kubaiFx{
			kind: kubaiFxWiggle, ox: 11, oy: 22, deg: 7, hz: 2.4,
		}),
		"audio-lines": kubaiBuildIcon([]kubaiLayer{
			{key: "b0", inner: kubaiStrokePath("M4 8L4 16", 1.85)},
			{key: "b1", inner: kubaiStrokePath("M8 5L8 19", 1.85)},
			{key: "b2", inner: kubaiStrokePath("M12 3L12 21", 1.85)},
			{key: "b3", inner: kubaiStrokePath("M16 7L16 17", 1.85)},
			{key: "b4", inner: kubaiStrokePath("M20 9L20 15", 1.85)},
		}, kubaiFx{
			kind: kubaiFxKeys, targets: []string{"b0", "b1", "b2", "b3", "b4"}, by: true, ox: 12, oy: 12, sy: []float64{0.45, 1.1}, stagger: 60,
		}),
	}
}()

func kubaiSpec(name string) *kubaiIconSpec {
	if spec, ok := kubaiSpecs[name]; ok {
		return spec
	}
	return kubaiSpecs["music"]
}

func kubaiLine(name string) *ui.SVG {
	return kubaiSpec(name).rest
}

type kubaiIconState struct {
	hovered     bool
	playing     bool
	trigger     bool
	markLeave   bool
	start       time.Time
	leaveAtMs   float64
	colorInit   bool
	curColor    style.Color
	fromColor   style.Color
	targetColor style.Color
	colorStart  time.Time
	colorFading bool
}

func (st *kubaiIconState) stepColor(now time.Time, reduceMotion bool, theme *ui.Theme) (style.Color, bool) {
	target := theme.Resolve(st.targetColor)
	if !st.colorInit || reduceMotion {
		st.colorInit = true
		st.curColor = target
		st.fromColor = target
		st.colorFading = false
		return target, false
	}
	if !st.colorFading {
		return st.curColor, false
	}
	if st.colorStart.IsZero() {
		st.colorStart = now
	}
	t := float64(now.Sub(st.colorStart)) / (kubaiColorFadeMs * float64(time.Millisecond))
	if t >= 1 {
		st.curColor = target
		st.colorFading = false
		return target, false
	}
	st.curColor = st.fromColor.MixOklab(target, float32(kubaiEaseOutCubic(t)))
	return st.curColor, true
}

func (st *kubaiIconState) stepMotion(spec *kubaiIconSpec, now time.Time, reduceMotion bool) (elapsedMs float64, resting, active bool) {
	if reduceMotion || spec.length <= 0 {
		st.playing = false
		st.trigger = false
		st.markLeave = false
		return 0, true, false
	}
	if st.trigger {
		st.trigger = false
		if !(st.playing && spec.loop) {
			st.playing = true
			st.start = now
			st.leaveAtMs = 0
		}
	}
	if !st.playing {
		st.markLeave = false
		return 0, true, false
	}
	elapsed := float64(now.Sub(st.start)) / float64(time.Millisecond)
	if elapsed < 0 {
		elapsed = 0
	}
	if st.markLeave {
		st.markLeave = false
		st.leaveAtMs = elapsed
	}
	if spec.loop {
		if !st.hovered {
			stopAt := math.Max(st.leaveAtMs, math.Ceil(math.Max(st.leaveAtMs, 1)/spec.length)*spec.length-16)
			if elapsed >= stopAt {
				st.playing = false
				return 0, true, false
			}
		}
		return elapsed, false, true
	}
	if elapsed >= spec.length {
		st.playing = false
		return 0, true, false
	}
	return elapsed, false, true
}

// kubaiAnimatedIcon paints a Kubai line icon with its original hover motion
// choreography while keeping idle rendering down to a single cached icon draw.
func kubaiAnimatedIcon(name string, size float32, colorFn func() style.Color, hover *ui.Signal[bool]) {
	spec := kubaiSpec(name)
	type watchKey struct {
		hovered bool
		color   style.Color
	}
	read := func() watchKey {
		return watchKey{
			hovered: hover != nil && hover.Get(),
			color:   colorFn(),
		}
	}
	initKey := ui.Untrack(read)
	st := &kubaiIconState{
		hovered:     initKey.hovered,
		targetColor: initKey.color,
	}
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
	ui.Watch(read, func(v, prev watchKey) {
		if v.hovered != prev.hovered {
			st.hovered = v.hovered
			if v.hovered {
				st.trigger = true
			} else {
				st.markLeave = true
			}
		}
		if v.color != prev.color {
			if st.colorInit {
				st.fromColor = st.curColor
				st.colorStart = time.Time{}
				st.colorFading = true
			}
			st.targetColor = v.color
		}
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		reduce := p.ReduceMotion()
		col, fading := st.stepColor(now, reduce, p.Theme())
		elapsedMs, resting, moving := st.stepMotion(spec, now, reduce)
		spec.paintAt(p, r, col, elapsedMs, resting)
		if fading || moving {
			p.AnimationFrame()
		}
	})
}
