package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// Keep the press nearly as restrained as AppKit's control. The glassy
	// read comes from refraction and surface highlights, not a button pop.
	mobileDockPressGrowX    float32 = 1.3
	mobileDockPressGrowY    float32 = .55
	mobileDockIconPress     float32 = .06
	mobileDockTravelStretch float32 = .05
	mobileDockTravelSpeed   float32 = 450
)

var (
	mobileDockLensMotion  = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: .10}}
	mobileDockPressMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: .04}}
	mobileDockGlassMotion = ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}
)

// mobileLiquidLensMaterial draws the clear traveling lens above the tabs.
// MyGo's glass shader samples the buttons and icons painted below it. The
// press light rings the touch point instead of washing the icon at its centre.
type mobileLiquidLensMaterial struct {
	press  float32
	travel float32
	light  ui.Point
	dark   bool
}

func (m mobileLiquidLensMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	k := clamp01(m.press)
	motion := min(abs32(m.travel), 1)
	glass.Paint(p, box, radii[0], glass.Glass{Style: glass.Clear})
	if p.Preferences().ReduceTransparency || k <= 0 && motion <= .01 {
		return
	}
	shine := max(k, motion)
	top := radixWhite(5)
	bottom := radixWhite(4)
	if m.dark {
		top = radixWhite(6)
		bottom = radixWhite(5)
	}
	p.FillGradient(box, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: top.Alpha(.12*k + .04*motion), At: 0},
			{Color: s.Transparent, At: .36},
			{Color: s.Transparent, At: .84},
			{Color: bottom.Alpha(.05*k + .02*motion), At: 1},
		},
	}, radii[0])
	if k > .01 {
		light := ui.Point{X: min(.86, max(.14, m.light.X)), Y: min(.86, max(.14, m.light.Y))}
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: light,
			Radius: max(box.W, box.H) * (.54 + .34*(1-k)),
			Stops: []ui.GradientStop{
				{Color: radixWhite(7).Alpha(.08 * k), At: 0},
				{Color: radixWhite(8).Alpha(.12 * k), At: .36},
				{Color: radixWhite(8).Alpha(.56 * k), At: .62},
				{Color: radixWhite(6).Alpha(.16 * k), At: .80},
				{Color: s.Transparent, At: 1},
			},
		}, radii[0])
	}
	p.Border(box, radixWhite(7).Alpha(.08+.22*shine), 1, radii[0])
}

func mobileDockRestTint(dark bool) s.Color {
	if dark {
		return radixGreen(true, 4)
	}
	return radixGreen(false, 5)
}

func mobileDockPressPoint(ev ui.PointerEvent, index int, width, height float32) ui.Point {
	w, h := max(width, 1), max(height, 1)
	return ui.Point{
		X: clamp01((float32(index)*w + ev.X) / (w * float32(len(mobileTabs)))),
		Y: clamp01(ev.Y / h),
	}
}

// mobileDockLensLight maps the track-anchored press point into the current
// lens pose so the light stays under the finger while the lens arrives.
func mobileDockLensLight(track ui.Point, at, press, travel, width, height float32) ui.Point {
	w, h := max(width, 1), max(height, 1)
	stretch := abs32(travel) * mobileDockTravelStretch
	scaleX := 1 + 2*mobileDockPressGrowX/w*press + stretch
	scaleY := 1 + 2*mobileDockPressGrowY/h*press - stretch*.32
	x := .5 + (track.X*float32(len(mobileTabs))-(at+.5))/max(scaleX, .01)
	y := .5 + (track.Y-.5)/max(scaleY, .01)
	return ui.Point{X: min(.86, max(.14, x)), Y: min(.86, max(.14, y))}
}
