package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Bottom heights reserved above Now Playing's full-width control bars so
// toasts sit clear of both their progress scrubbers and transport buttons.
const (
	stageBarHeight = 96
	wallBarHeight  = 92

	desktopToastTimeout = 2500 * time.Millisecond
	mobileToastTimeout  = 2000 * time.Millisecond
)

func (a *app) showToast(c *ui.Context, message string) {
	c.AddToast(ui.Toast{ID: message, Title: message, Timeout: a.toastTimeout()})
}

func (a *app) toastTimeout() time.Duration {
	if a.mobile {
		return mobileToastTimeout
	}
	return desktopToastTimeout
}

var toastFade = ui.Animation{Duration: 200 * time.Millisecond}

type toastStyle struct {
	fill, edge, text, muted, shadow s.Color
	action, actionHover             s.Color
	blur, borderWidth               float32
}

func toastStyleFor(t *ui.Theme, npOpen bool) toastStyle {
	if npOpen {
		fg := radixSage(true, 12)
		return toastStyle{
			fill:        radixSage(true, 2).Alpha(0.84),
			edge:        radixWhite(3),
			text:        fg,
			muted:       radixSage(true, 11),
			shadow:      radixBlack(6),
			action:      t.Accent.Mix(fg, 0.3),
			actionHover: radixWhite(2),
			blur:        16,
			borderWidth: 0.5,
		}
	}
	if t.Dark {
		fg := radixSage(true, 12)
		return toastStyle{
			fill:        radixSage(true, 2).Alpha(0.90),
			edge:        radixSage(true, 6),
			text:        fg,
			muted:       radixSage(true, 11),
			shadow:      radixBlack(6),
			action:      t.Accent.Mix(fg, 0.25),
			actionHover: radixSage(true, 4),
			blur:        14,
			borderWidth: 0.5,
		}
	}
	return toastStyle{
		fill:        radixPaper.Alpha(0.94),
		edge:        radixInk.Alpha(0.09),
		text:        radixSage(false, 12),
		muted:       radixSage(false, 11),
		shadow:      radixInk.Alpha(0.11),
		action:      t.Accent,
		actionHover: radixSage(false, 3),
		blur:        14,
		borderWidth: 1,
	}
}

// pillSurface shares the frosted outline across notifications and controls.
// Keep interactive fills on children: the blur replaces the host background.
func pillSurface(el ui.Element, radius float32, look func() toastStyle) ui.Element {
	return el.Style(s.Radius(radius),
		s.Background(func() s.Color { return look().fill }),
		s.BorderWidth(func() float32 { return look().borderWidth }),
		s.BorderColor(func() s.Color { return look().edge }),
		s.TextColor(func() s.Color { return look().text }),
	).MaterialFunc(func() ui.Material { return glass.Blur{Radius: look().blur} })
}

const pillRadius = 999

// toastViewport places and styles the app's toasts using MyGo's
// ToastViewportBase so they stay clear of playback bars across pages without
// patching the framework or jumping during Now Playing transitions.
func (a *app) toastViewport() {
	c := ui.Current()
	open := a.npOpenTarget
	placeToastViewport(open, a.mobile, func() (float32, float32) {
		a.viewRevision()
		a.selectionActive()
		return a.toastInsets(open(), c.Theme().Space(6))
	})
}

func placeToastViewport(npOpen func() bool, swipeDismiss bool, insets func() (float32, float32)) {
	c := ui.Current()
	look := ui.NewMemo(func() toastStyle { return toastStyleFor(c.Theme(), npOpen()) })
	ui.ToastViewportBase(func(viewport ui.Element) {
		viewport.Style(s.Position(s.Absolute), s.Right(0), s.Align(s.Center), s.Gap(func() float32 { return c.Theme().Space(2) }),
			s.Left(func() float32 { left, _ := insets(); return left }),
			s.Bottom(func() float32 { _, bottom := insets(); return bottom }))
	}, func(ts ui.ToastParts) {
		radius, padY := float32(pillRadius), float32(9)
		if ts.Description != "" {
			radius, padY = 12, 10
		}
		pillSurface(ts.Root, radius, look.Get).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(padY, 16),
			s.MaxWidth(func() s.Length {
				left, _ := insets()
				return s.Px(max(0, c.Size().Get().Width-left-c.Theme().Space(12)))
			}),
			s.Shadow(func() s.BoxShadow {
				if c.Theme().Dark || npOpen() {
					return s.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: look.Get().shadow}
				}
				return s.BoxShadow{Y: 5, Blur: 14, Spread: -2, Color: look.Get().shadow}
			}),
			s.Enter(s.Y(6), s.Opacity(0)), s.Exit(s.Opacity(0)),
			ui.Animate(&ui.Transition{Animation: toastFade, Position: true, Size: true, Colors: true, Shadow: true, Pose: true, Opacity: true}),
		)
		if swipeDismiss {
			attachToastLeftSwipe(ts)
		}
		ts.Root.Children(func() {
			if ts.Description == "" {
				ui.Text(ts.Title).Style(s.FontSize(13), s.FontWeight(500))
			} else {
				ui.Column().Style(s.Shrink(1), s.Gap(2)).Children(func() {
					ui.Text(ts.Title).Style(s.FontSize(13), s.FontWeight(600))
					ui.Text(ts.Description).Style(s.FontSize(12), s.TextColor(func() s.Color { return look.Get().muted }))
				})
			}
			if ts.Action != "" {
				ts.ActionButton().Style(s.Padding(4, 10), s.Radius(999), s.FontSize(12.5), s.FontWeight(600),
					s.TextColor(func() s.Color { return look.Get().action }),
					s.Dynamic(func() s.Attr { return s.Hover(s.Background(look.Get().actionHover)) }),
				).Children(func() { ui.Text(ts.Action) })
			}
		})
	})
}

func attachToastLeftSwipe(ts ui.ToastParts) {
	c := ui.Current()
	offset := ui.NewAnimated(0, playerSpring)
	var start ui.Point
	var lastMove time.Time
	var dragged, dismissed bool
	settle := func() {
		offset.Stop()
		if c.Preferences().ReduceMotion {
			offset.Jump(0)
		} else {
			offset.Set(0)
		}
	}
	ts.Root.Style(
		ui.LivePose(func() s.Transform { return s.Transform{X: offset.Get()} }),
		ui.LiveOpacity(func() float32 { return 1 - 0.65*clamp01(-offset.Get()/140) }),
	).DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
		if dismissed {
			return
		}
		dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
		switch ev.Kind {
		case ui.PointerPress:
			start, dragged = ev.Window, false
			offset.Jump(0)
		case ui.PointerMove:
			if !dragged && (abs32(dx) < 6 || abs32(dx) <= abs32(dy)) {
				return
			}
			dragged = true
			if dx < 0 {
				offset.Jump(dx)
			} else {
				offset.Jump(ui.Rubberband(dx, 0, 18, 48))
			}
			lastMove = c.Now()
		case ui.PointerRelease:
			if !dragged {
				return
			}
			v := float32(0)
			if c.Now().Sub(lastMove) < 80*time.Millisecond {
				v = offset.Velocity()
			}
			if dx < -48 || (dx < -16 && v < -320) {
				dismissed = true
				ts.Dismiss()
				return
			}
			settle()
		case ui.PointerCancel:
			if dragged {
				settle()
			}
		}
	})
}

// toastInsets returns the left and bottom safe-area insets for the toast stack
// based on the explicit view state rather than build order.
func (a *app) toastInsets(npOpen bool, defaultBottom float32) (left, bottom float32) {
	if a.mobile {
		return a.mobileToastInsets(npOpen)
	}
	if !npOpen {
		bottom = playerBarHeight + pageGap
		if a.selectionActivePeek() {
			bottom = playerBarHeight + selectionActionBarClear
		}
		return sidebarWidth, bottom
	}
	switch a.npPane {
	case paneStage:
		return 0, stageBarHeight + pageGap
	case paneWall:
		return 0, wallBarHeight + pageGap
	default:
		return 0, defaultBottom
	}
}
