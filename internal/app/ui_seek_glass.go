package app

import (
	"math"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The track owns the playhead. Only the lens trails a fast gesture.
func (f *sliderFeedback) drawGlass(p *ui.Painter, r ui.Rect, head, buffered float32, track, fill style.Color) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	press, velocity := f.press.Peek(), f.travel.Velocity()
	compact := f.surface != playbackSlider
	lift := clamp01(press)
	cy := r.Y + r.H/2
	growth, stretchGain, size := float32(2), float32(.16), min(r.H+5, 29)
	if compact {
		growth, stretchGain, size = 1, .11, 16.5
	}
	thick := 4 + growth*lift
	if f.surface == volumeSliderSurface {
		thick += .5 * clamp01(f.hot.Peek()) * (1 - lift)
	}
	bar := ui.Rect{X: r.X, Y: cy - thick/2, W: r.W, H: thick}
	p.Fill(bar, track, thick/2)
	if buffered > 0 {
		p.Fill(ui.Rect{X: r.X, Y: bar.Y, W: r.W * clamp01(buffered), H: thick}, track.Mix(fill, .28), thick/2)
	}
	if head > r.X {
		p.Fill(ui.Rect{X: r.X, Y: bar.Y, W: head - r.X, H: thick}, fill, thick/2)
	}
	if lift == 0 {
		return
	}

	// The spring's velocity is in DIPs/s. Saturate smoothly so reversals
	// change the light and lag without a jump at the limiting speed.
	if p.Preferences().ReduceMotion {
		velocity = 0
	}
	travel := float32(math.Tanh(float64(velocity)/850)) * lift
	stretch := 1 + stretchGain*travel*travel
	h := (thick + (size-thick)*press) / stretch
	w := (thick + (1.55*size-thick)*press) * stretch
	overhang := min(r.H/2, w/2)
	x := min(r.X+r.W+overhang-w, max(r.X-overhang, head-w/2-3*travel))
	knob := ui.Rect{X: x, Y: cy - h/2, W: w, H: h}
	radius := h / 2
	if compact {
		p.Shadow(knob, radius, -.5*travel, lift, 3*lift, 0, radixInk.Alpha(.13*lift))
	} else {
		p.Shadow(knob, radius, -travel, 1.5*lift, 5*lift, 0, radixInk.Alpha(.18*lift))
	}
	if p.Preferences().ReduceTransparency {
		p.Fill(knob, fill.Alpha(lift), radius)
		return
	}
	if f.surface == taskbarSlider {
		paintTaskbarLens(p, knob, lift, travel)
	} else {
		paintSeekLens(p, knob, radius, lift, travel)
	}
}

// Use the same backdrop shader as glass.Clear. Its pane preset keeps a
// 1 DIP blur and lifts black to 12.5% even at maximum Clarity on controls.
// glass.Effect takes device pixels for the bezel, displacement and rim.
// A wider curve reaches the track in the centre. Keep the displacement
// below the radius so the opposite side isn't mirrored into the rim.
func paintSeekLens(p *ui.Painter, box ui.Rect, radius, lift, travel float32) {
	scale := p.Scale()
	r := radius * scale
	rim := float32(.55)
	if p.Preferences().HighContrast {
		rim = .85
	}
	angle := .32 - .48*float64(travel)
	sin, cos := math.Sincos(angle)
	p.Effect(glass.Effect, box, [4]float32{radius, radius, radius, radius}, 0, [5][4]float32{
		0: {1.8 * r, .68 * r * lift, rim * lift, max(1, .85*scale)},
		2: {0, 1, 1, 1}, // Identity tone and saturation, no tint.
		3: {float32(sin), float32(cos)},
	})
}
