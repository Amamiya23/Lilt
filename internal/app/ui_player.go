package app

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

type scrubState struct {
	held    bool // pointer remains captured even outside the thin bar
	active  bool
	surface sliderSurface
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

type sliderSurface uint8

const (
	playbackSlider sliderSurface = iota
	volumeSliderSurface
	taskbarSlider
)

// Reserve room for the full wave even while paused, so playback never moves the controls.
func (a *app) wavyProgress() bool {
	a.viewRevision()
	return a.settings.progressEffect() == progressSquiggly
}

// Horizontal sliders share pointer feedback, but only playback previews a
// value before committing it. Each mounted slider has its own motion.
type sliderFeedback struct {
	effect             *ui.Memo[string]
	dragging, hover    *ui.Signal[bool]
	hot, press, travel *ui.Animated
	surface            sliderSurface
	waveform           seekWave
}

func (a *app) sliderFeedback(s ui.Element, surface sliderSurface) *sliderFeedback {
	dragging, hover := ui.NewSignal(false), ui.NewSignal(false)
	effect := ui.NewMemo(func() string {
		a.viewRevision()
		return a.settings.progressEffect()
	})
	// Only lens deformation follows the spring. Values follow the pointer directly.
	travel := ui.NewAnimated(0, ui.Animation{Spring: ui.SpringOptions{Duration: 185 * time.Millisecond, Bounce: .14}})
	s.OnHover(hover.Set).OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				if effect.Peek() == progressGlass {
					travel.Jump(ev.X)
					travel.Stop()
				}
				dragging.Set(true)
			}
		case ui.PointerMove:
			if dragging.Peek() && effect.Peek() == progressGlass {
				travel.Set(ev.X)
			}
		case ui.PointerRelease, ui.PointerCancel:
			dragging.Set(false)
		}
	})
	hot := ui.AnimateTo(func() float32 {
		return b2f((surface == volumeSliderSurface || effect.Get() == progressSquiggly) && (hover.Get() || dragging.Get() || s.FocusVisible()))
	}, ui.Snappy)
	press := ui.AnimateTo(func() float32 {
		return b2f(dragging.Get())
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 290 * time.Millisecond, Bounce: .28}})
	ui.Effect(func() {
		effect.Get()
		hot.Get()
		press.Get()
		travel.Get()
		s.Repaint()
	})
	return &sliderFeedback{effect: effect, dragging: dragging, hover: hover, hot: hot, press: press, travel: travel,
		surface: surface, waveform: seekWave{origin: ui.Current().Now()}}
}

func (f *sliderFeedback) draw(p *ui.Painter, r ui.Rect, fraction, amplitude, buffered float32, track, fill style.Color) bool {
	head := r.X + r.W*clamp01(fraction)
	if f.effect.Peek() == progressSquiggly {
		if f.surface == volumeSliderSurface {
			// A shorter handle inside the full hit area. Only playback flows.
			r.Y += (r.H - 17) / 2
			r.H = 17
		}
		return f.waveform.draw(p, r, head, f.hot.Peek(), amplitude, f.press.Peek(), track, fill)
	}
	f.drawGlass(p, r, head, buffered, track, fill)
	return false
}

func (a *app) scrubber(st *scrubState, track, fill style.Color, height float32) ui.Element {
	slider, _ := a.scrubberWithPosition(st, track, fill, height)
	return slider
}

func (a *app) scrubberWithPosition(st *scrubState, track, fill style.Color, height float32) (ui.Element, func() time.Duration) {
	s, pos, _ := a.scrubberWithClock(st, track, fill, height, nil)
	return s, pos
}

func (a *app) scrubberWithClock(st *scrubState, track, fill style.Color, height float32, position *ui.Signal[time.Duration]) (ui.Element, func() time.Duration, func() bool) {
	c := ui.Current()
	pl := a.pl
	value := ui.NewSignal(pl.Position().Seconds())
	s := ui.SliderBase(value, 0, func() float64 {
		a.viewRevision()
		return max(1, pl.Duration().Seconds())
	}).Style(style.Height(height), style.Radius(5), style.Cursor(style.CursorPointer)).
		FocusRingOffset(0).FocusRingColor(fill).Label("播放进度")
	feedback := a.sliderFeedback(s, st.surface)
	hoverFrac := ui.NewSignal[float32](-1)
	var hoverPoint ui.Point
	var hoverBounds ui.Rect
	updateHover := func(x, y float32) {
		r := s.LayoutBounds()
		if pl.Duration() <= 0 || y < 0 || y > r.H || x < 0 || x > r.W {
			hoverFrac.Set(-1)
			return
		}
		hoverBounds = s.Bounds()
		hoverPoint.X, hoverPoint.Y = s.LocalToWindow(x, y)
		hoverFrac.Set(clamp01(x / max(r.W, 1)))
	}
	s.OnPointerMove(updateHover)
	// Layout can move the bar under a stationary pointer without a move event.
	ui.AfterFrame(func() {
		if hoverFrac.Peek() < 0 || s.Bounds() == hoverBounds {
			return
		}
		if x, y, ok := s.WindowToLocal(hoverPoint.X, hoverPoint.Y); ok {
			updateHover(x, y)
		} else {
			hoverFrac.Set(-1)
		}
	})
	ui.Watch(feedback.hover.Get, func(in, _ bool) {
		if !in {
			hoverFrac.Set(-1)
		}
	})
	// Preview the same target we can commit without advancing to the next track.
	target := func(seconds float64) time.Duration {
		return secs(min(seconds, max(0, pl.Duration().Seconds()-1)))
	}
	seek := func() { pl.Seek(target(value.Peek())) }
	s.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				st.active, st.held = true, true
				if ev.Pointer != ui.PointerTouch {
					updateHover(ev.X, ev.Y)
				}
			}
		case ui.PointerMove:
			if st.held && ev.Pointer != ui.PointerTouch {
				updateHover(ev.X, ev.Y)
			}
		case ui.PointerRelease:
			if st.held {
				st.active, st.held = false, false
				if !feedback.hover.Peek() {
					hoverFrac.Set(-1)
				}
				seek()
			}
		case ui.PointerCancel:
			st.active, st.held = false, false
			hoverFrac.Set(-1)
			value.Set(pl.Position().Seconds())
		}
	})
	s.OnChange(func() {
		if !feedback.dragging.Peek() {
			// Keyboard seeks take precedence until the pointer moves again.
			hoverFrac.Set(-1)
			seek()
		}
	})
	ui.OnCleanup(func() { st.active, st.held = false, false })
	wave := a.playbackWave()
	if position == nil {
		position = a.playbackPosition()
	}
	type playhead struct {
		seconds  float64
		dragging bool
	}
	ui.Watch(func() playhead {
		position.Get()
		a.viewRevision()
		return playhead{pl.Position().Seconds(), feedback.dragging.Get()}
	}, func(head, _ playhead) {
		if !head.dragging {
			value.Set(head.seconds)
		}
	})
	ui.Effect(func() {
		a.viewRevision()
		value.Get()
		wave.Get()
		s.Repaint()
	})
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		dur := pl.Duration().Seconds()
		at := value.Peek()
		if !feedback.dragging.Peek() {
			at = pl.Position().Seconds()
		}
		var frac, buffered float32
		if dur > 0 {
			frac = float32(at / dur)
		}
		if feedback.effect.Peek() == progressGlass {
			if got, ok := pl.Downloaded(); ok && got < 1 {
				buffered = float32(got)
			}
		}
		if feedback.draw(p, r, frac, wave.Peek(), buffered, track, fill) {
			p.RepaintNext()
		} else if pl.Playing() && !st.active && dur > 0 && !c.Preferences().ReduceMotion {
			// A straight fill only needs repainting when it moves a pixel.
			perPixel := dur / float64(r.W*p.Scale())
			p.RepaintAfter(max(16*time.Millisecond, secs(perPixel)))
		}
	})
	shown := func() time.Duration {
		if feedback.dragging.Get() {
			a.viewRevision()
			return target(value.Get())
		}
		if feedback.hover.Get() {
			if frac := hoverFrac.Get(); frac >= 0 {
				a.viewRevision()
				if dur := pl.Duration().Seconds(); dur > 0 {
					return target(float64(frac) * dur)
				}
			}
		}
		return position.Get()
	}
	previewing := func() bool {
		if feedback.dragging.Get() {
			return true
		}
		if feedback.hover.Get() && hoverFrac.Get() >= 0 {
			a.viewRevision()
			return pl.Duration() > 0
		}
		return false
	}
	return s, shown, previewing
}

// tickTimes redraws the view as the next second of the track begins, for
// the times shown.
func (a *app) playbackPosition() *ui.Signal[time.Duration] {
	c := ui.Current()
	position := ui.NewSignal(a.pl.Position())
	var cancel func()
	var tick func()
	tick = func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		pos := a.pl.Position()
		position.Set(pos)
		if !a.mainHidden && a.pl.Playing() && a.pl.Ready() {
			delay := time.Second - pos%time.Second + 10*time.Millisecond
			cancel = c.After(delay, tick)
		}
	}
	ui.Watch(a.viewRevision, func(_, _ uint64) { tick() })
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return position
}

// volumeButton is the speaker, which opens the volume in a popover above
// it, as an AppKit popover: a native slider standing up, the volume in
// percent over it. The wheel over the speaker turns it up and down
// without opening it.
func (a *app) volumeButton(color style.Color) {
	open := ui.NewSignal(a.volumeOpen)
	ui.Watch(open.Get, func(now, _ bool) { a.volumeOpen = now })
	vol := a.volumeSignal()
	b := roundButton(16, color, "音量", playerSurface)
	b.Children(func() {
		ui.Icon(func() *ui.SVG { return volumeIcon(vol.Get()) }).
			Style(style.Width(18), style.Height(18))
	})
	b.OnClick(func() { open.Set(!open.Peek()) }).OnScroll(a.scrollVolume)
	pop := popoverColors(a.pal.dark)
	const arrow = 7
	ui.PopoverBase(b, open, func(panel ui.Element) {
		panel.Style(style.Width(52), style.Padding(11, 0, 12, 0), style.Radius(12),
			style.Background(pop.fill), style.BorderWidth(pop.border), style.BorderColor(pop.edge),
			style.Shadow(pop.shadow),
			style.Align(style.Center), style.Gap(8)).Label("音量")
		panel.Draw(func(p *ui.Painter, r ui.Rect) {
			// The arrow pointing at the speaker, its sides edged as the
			// panel is, over the panel's border.
			cx, foot := r.X+r.W/2, r.Y+r.H
			tip := (&ui.Path{}).MoveTo(cx-arrow-1, foot-0.75).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot-0.75).Close()
			p.FillPath(tip, pop.fill)
			edge := (&ui.Path{}).MoveTo(cx-arrow-1, foot).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot)
			p.StrokePath(edge, pop.border, pop.edge)
		})
		ui.Text(func() string { return strconv.Itoa(int(vol.Get()*100+0.5)) + "%" }).
			Style(style.FontSize(11), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(a.pal.muted))
		a.nativeVolumeSlider(pop)
	}, ui.Placement{Side: ui.SideTop, Align: style.Center, Offset: arrow + 3})
}

// popover holds the surface colors, border weight and shadow of a floating popover panel.
type popover struct {
	fill, edge, track, knob style.Color
	border                  float32
	shadow                  []style.BoxShadow
}

func popoverColors(dark bool) popover {
	if !dark {
		// On a pure white desktop canvas, pair a crisp 1px neutral border with a
		// compact dual-layer shadow so 8-bit displays avoid wide banding halos.
		return popover{
			fill:   radixPaper,
			edge:   radixInk.Alpha(0.09),
			track:  radixInk.Alpha(0.10),
			knob:   radixPaper,
			border: 1,
			shadow: []style.BoxShadow{
				{Y: 1, Blur: 2, Color: radixInk.Alpha(0.06)},
				{Y: 6, Blur: 14, Spread: -2, Color: radixInk.Alpha(0.10)},
			},
		}
	}
	return popover{
		fill:   radixSage(true, 2),
		edge:   radixSage(true, 6),
		track:  radixSage(true, 5),
		knob:   radixPaper,
		border: 0.5,
		shadow: []style.BoxShadow{{Y: 8, Blur: 24, Spread: -4, Color: radixInk.Alpha(0.2)}},
	}
}

// nativeVolumeSlider is a vertical slider as AppKit draws one: a thin
// track, filled with the accent from the foot to a round knob.
func (a *app) nativeVolumeSlider(pop popover) {
	const knob, track = 20, 4
	value := a.volumeValue()
	s := ui.SliderBase(value, 0, 1, ui.SliderOptions{Orientation: ui.Vertical, Step: 0.01}).Key("volume").
		Style(style.Width(knob+8), style.Height(124), style.Padding(knob/2, 0, knob/2, 0)).
		AutoFocus().FocusRing(false).Label("音量")
	pressed := ui.NewSignal(false)
	s.OnChange(func() { a.setVolume(value.Peek()) }).OnScroll(a.scrollVolume).OnPress(pressed.Set)
	ui.Effect(func() { value.Get(); pressed.Get(); s.Repaint() })
	accent := a.pal.accent
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		top, foot := r.Y+knob/2, r.Y+r.H-knob/2
		x := r.X + (r.W-track)/2
		y := foot - (foot-top)*float32(value.Peek())
		p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, pop.track, track/2)
		p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, accent, track/2)
		k := ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}
		p.Shadow(k, knob/2, 0, 0.5, 1.5, 0, radixInk.Alpha(0.3))
		p.Shadow(k, knob/2, 0, 1, 4, 0, radixInk.Alpha(0.12))
		fill := pop.knob
		if pressed.Peek() {
			fill = fill.Mix(radixInk, 0.06)
		}
		p.Fill(k, fill, knob/2)
		p.Border(k, radixInk.Alpha(0.08), 0.5, knob/2)
	})
}

// scrollVolume turns the volume up as the wheel or the fingers scroll up.
func (a *app) scrollVolume(ev ui.ScrollEvent) bool {
	if ev.DY == 0 {
		return false
	}
	delta := -float64(ev.DY) / 400
	if !ev.Precise {
		// Wheel distances reflect the platform and system scroll settings;
		// use a small volume step rather than a fraction of that distance.
		delta = math.Copysign(0.05, delta)
	}
	a.setVolume(min(1, max(0, a.volume+delta)))
	return true
}

func (a *app) setVolume(value float64) {
	a.volume = value
	a.pl.SetVolume(value)
	a.volumeSignal().Set(value)
}

func (a *app) volumeValue() *ui.Signal[float64] {
	vol := a.volumeSignal()
	v := ui.NewSignal(vol.Peek())
	ui.Watch(vol.Get, func(volume, _ float64) { v.Set(volume) })
	return v
}

// volumeIcon is the speaker for volume v: silent, or with one or two waves.
func volumeIcon(v float64) *ui.SVG {
	switch {
	case v == 0:
		return iconMute
	case v < 0.4:
		return iconVolumeLow
	default:
		return iconVolume
	}
}

// muteButton is the speaker, which mutes and unmutes.
func (a *app) muteButton(color style.Color, surface ...buttonSurface) {
	vol := a.volumeSignal()
	b := roundButton(16, color, "静音", surface...)
	b.Children(func() {
		ui.Icon(func() *ui.SVG { return volumeIcon(vol.Get()) }).Style(style.Width(18), style.Height(18))
	})
	b.OnScroll(a.scrollVolume).OnClick(func() {
		if a.volume > 0 {
			a.mutedFrom = a.volume
			a.setVolume(0)
		} else {
			a.setVolume(max(a.mutedFrom, 0.5))
		}
	})
}

// volumeSlider is a slim slider with the speaker before it, which mutes.
func (a *app) volumeSlider(color, track style.Color, width float32, surface ...buttonSurface) {
	ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
		a.muteButton(color, surface...)
		value := a.volumeValue()
		s := ui.SliderBase(value, 0, 1).Key("volume").Style(style.Width(width), style.Height(24), style.Radius(5), style.Cursor(style.CursorPointer)).
			FocusRingOffset(0).FocusRingColor(color).Label("音量")
		feedback := a.sliderFeedback(s, volumeSliderSurface)
		s.OnChange(func() { a.setVolume(value.Peek()) }).OnScroll(a.scrollVolume)
		ui.Effect(func() { value.Get(); s.Repaint() })
		s.Draw(func(p *ui.Painter, r ui.Rect) {
			feedback.draw(p, r, float32(value.Peek()), 0, 0, track, color)
		})
	})
}

// transport is the row of controls: shuffle, previous, play, next, repeat.
func (a *app) transport(color, dim, on style.Color, size float32, surface ...buttonSurface) {
	pl := a.pl
	showDot := len(surface) > 0 && surface[0] == mediaSurface
	modeSize := max(float32(15), size*0.72)
	shuffle, repeat, repeatOne := iconShuffle, iconRepeat, iconRepeat1
	// Keep the outer controls lighter than the track buttons in the desktop bar.
	if len(surface) > 0 && surface[0] == playerSurface {
		modeSize = size * 0.62
		shuffle, repeat, repeatOne = iconBarShuffle, iconBarRepeat, iconBarRepeat1
	}
	bind := func(b ui.Element, click func()) ui.Element {
		return b.OnClick(click).OnKey(func(ev ui.KeyEvent) bool {
			// Mouse focus keeps Space as playback control; Tab focus keeps
			// the standard keyboard activation for the focused button.
			if ev.Key != ui.KeySpace || ev.Mods != 0 || b.FocusVisible() {
				return false
			}
			if !ev.Repeat && !a.cacheMoving {
				pl.TogglePlay()
			}
			return true
		})
	}
	ui.Row().Style(style.Gap(size*0.5), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		mode := func(label string, icon func() *ui.SVG, active func() bool, click func()) {
			// Both mode changes already notify the player bindings.
			b := bind(roundButton(size*0.62, dim, label, surface...), func() {
				if !a.cacheMoving {
					click()
				}
			})
			b.Children(func() {
				ui.Icon(icon).Style(style.Width(modeSize), style.Height(modeSize), style.Dynamic(func() style.Attr {
					if active() {
						return style.TextColor(on)
					}
					return style.Attr{}
				}))
			})
			if showDot {
				drawActiveDot(b, active, on, size)
			}
		}
		mode("随机播放", func() *ui.SVG { a.viewRevision(); return shuffle }, func() bool {
			a.viewRevision()
			return pl.Shuffle()
		}, pl.ToggleShuffle)
		bind(iconButton(iconPrev, size*0.85, color, "上一首", surface...), pl.Prev)
		play := bind(roundButton(size*1.25, color, "播放/暂停", surface...), pl.TogglePlay)
		play.Children(func() {
			playPauseState(func() bool { a.viewRevision(); return pl.Playing() }, size*1.25)
		})
		bind(iconButton(iconNext, size*0.85, color, "下一首", surface...), pl.Next)
		mode("循环", func() *ui.SVG {
			a.viewRevision()
			if pl.Repeat() == player.RepeatOne {
				return repeatOne
			}
			return repeat
		}, func() bool { a.viewRevision(); return pl.Repeat() != player.RepeatOff }, pl.CycleRepeat)
	})
}

// drawActiveDot marks an active media mode button with a small dot beneath its
// icon so the state stays legible over low-saturation or monochrome backdrops.
func drawActiveDot(b ui.Element, active func() bool, color style.Color, size float32) {
	fade := ui.AnimateTo(func() float32 { return b2f(active()) }, ui.Animation{Duration: 160 * time.Millisecond, NonMotion: true})
	ui.Effect(func() { fade.Get(); b.Repaint() })
	dot := min(float32(4), max(float32(3), size*0.14))
	b.DrawOver(func(p *ui.Painter, r ui.Rect) {
		shown := fade.Peek()
		if shown <= 0.01 {
			return
		}
		rad := dot * 0.5 * (0.5 + 0.5*shown)
		cx := r.X + r.W/2
		cy := r.Y + r.H - dot*0.5 - 1.5
		p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, color.Alpha(shown), rad)
	})
}

// playerBar runs along the foot of the content: what plays, its controls
// and its progress, and the volume.
func (a *app) playerBar() {
	p := a.pal
	pl := a.pl
	position := a.playbackPosition()
	ui.Effect(func() {
		a.viewRevision()
		tr := pl.Current()
		if a.picked.id != 0 && (tr == nil || tr.ID != a.picked.id || pl.Playing()) {
			a.picked = pickedUp{}
		}
	})
	// Over the foot of the page: while content is under it, its edge frosts
	// it, with a hairline along the top.
	edge := ui.Box().Key("bottom-edge").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(playerBarHeight)).
		Material(glass.ScrollEdge{Hard: true, Bottom: true, Background: p.bg})
	edge.Style(ui.LiveOpacity(edgeShown(a.bottomEdge)))
	// The controls keep the middle, between sides that share what is left:
	// narrower, the middle gives up to 140 DIPs, and what plays keeps room
	// for its cover, some of its title and its heart.
	controls := float32(2*32 + 4) // queue and the speaker
	if supportsDesktopLyrics() {
		controls += 32 + 4
	}
	// Take pointer hits in the gaps; the controls still get first pick.
	ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(playerBarHeight), style.Padding(0, 20, 0, 20), style.Gap(20), style.Align(style.Center)).
		OnPointer(func(ui.PointerEvent) {}).Children(func() {
		// What plays.
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(150)).Children(func() {
			ui.DynamicOn(func() *qqmusic.Track { a.viewRevision(); return pl.Current() }, func(tr *qqmusic.Track) {
				if tr == nil {
					ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(48), style.Height(48), style.Radius(8), style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Icon(iconNote).Style(style.Width(18), style.Height(18), style.TextColor(p.faint))
						})
						ui.Text("未在播放").Style(style.FontSize(13), style.TextColor(p.muted))
					})
					return
				}
				info := ui.ButtonBase().Key("info").Style(style.Gap(12), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).FocusRing(false).Label("打开正在播放")
				hover := ui.NewSignal(false)
				info.OnHover(hover.Set)
				reveal := ui.AnimateTo(func() float32 { return b2f(hover.Get() || info.FocusVisible()) }, ui.Animation{Duration: 160 * time.Millisecond})
				var cover ui.Element
				info.Children(func() {
					cover = ui.Box().Style(style.Width(48), style.Height(48), style.NoShrink(true),
						style.Y(func() float32 { return -reveal.Get() }),
						style.Invisible(func() bool { return a.npProgress() > 0 && !a.npStill }))
					cover.Children(func() {
						a.cover(tr.Album.PicURL, 120, 48, npFromRadius).Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: p.cardShade}))
						ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), ui.LiveOpacity(reveal), style.Background(radixBlack(5)), style.TextColor(radixPaper)).PassThrough(true).
							Children(func() {
								ui.Icon(iconDown).Style(style.Width(18), style.Height(18), style.Rotate(180), style.Y(func() float32 { return 3 * (1 - reveal.Get()) }))
							})
					})
					ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						musicText(tr.Name).Style(style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true))
						subtitle := ui.NewMemo(func() string {
							a.viewRevision()
							switch {
							case a.picked.id == tr.ID:
								return a.picked.heard
							case pl.Loading():
								return "正在缓冲…"
							default:
								return pl.Err()
							}
						})
						ui.DynamicOn(func() bool { return subtitle.Get() == "" }, func(artists bool) {
							if artists {
								a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12), style.SingleLine(true))
								return
							}
							ui.Text(subtitle).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(func() style.Color {
								a.viewRevision()
								if pl.Err() != "" {
									return p.accent
								}
								return p.muted
							}))
						})
					})
				})
				info.OnClick(func() {
					a.npFrom = cover.LayoutBounds()
					a.setNowPlaying(true)
				})
				a.likeButton(tr, 16, p.muted, playerSurface).Style(style.Margin(0, 0, 0, 4), style.NoShrink(true))
			})
		})

		// Controls over the progress.
		ui.Column().Style(style.Width(440), style.Shrink(1), style.MinWidth(300), style.Gap(0), style.Align(style.Stretch)).Children(func() {
			a.transport(p.text, p.muted, p.accent, 18, playerSurface)
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Margin(-4, 0, 0, 0),
				style.When(a.wavyProgress, style.Margin(2, 0, 4, 0))).Children(func() {
				shown := ui.NewSignal(position.Peek())
				previewing := ui.NewSignal(false)
				ui.Text(func() string { return clock(shown.Get()) }).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(func() style.Color {
					if previewing.Get() {
						return p.text.Alpha(0.75)
					}
					return p.faint
				}), style.Width(34), style.TextAlign(style.End))
				bar, preview, isPreview := a.scrubberWithClock(&a.barScrub, p.press, p.text.Alpha(0.75), 14, position)
				bar.Style(style.Grow(1))
				ui.Watch(preview, func(now, _ time.Duration) { shown.Set(now) })
				ui.Watch(isPreview, func(on, _ bool) { previewing.Set(on) })
				ui.Text(func() string { a.viewRevision(); return clock(pl.Duration()) }).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(34))
			})
		})

		// Queue, volume and the switch for the selected external lyrics mode.
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(controls), style.Justify(style.End), style.Align(style.Center), style.Gap(4)).Children(func() {
			a.queueButton()
			a.volumeButton(p.text.Alpha(0.75))
			if supportsDesktopLyrics() {
				ui.DynamicOn(func() [3]bool {
					a.viewRevision()
					return [3]bool{a.settings.lyricsMode() == lyricsTaskbar, a.settings.lyricsEnabled(), a.settings.DesktopLyricsLocked}
				}, func([3]bool) { a.externalLyricsPlayerButton(p) })
			}
		})
	})
}

func (a *app) externalLyricsPlayerButton(p palette) {
	mode := a.settings.lyricsMode()
	label, icon := "桌面歌词", iconDesktopLyrics
	if mode == lyricsTaskbar {
		label, icon = "任务栏歌词", iconTaskbarLyrics
	}
	color, hint := p.muted, "开启"+label
	if a.settings.lyricsEnabled() {
		color, hint = p.accent, "关闭"+label
		if mode == lyricsTaskbar {
			icon = iconTaskbarLyricsActive
		} else {
			icon = iconDesktopLyricsActive
			hint += " · 右键锁定"
			if a.settings.DesktopLyricsLocked {
				hint, icon = "关闭桌面歌词 · 右键解锁", iconDesktopLyricsLocked
			}
		}
	}
	button := iconButton(icon, 18, color, label, playerSurface).Style(style.Width(32), style.Height(32)).Tooltip(hint)
	button.OnClick(func() { a.setLyricsEnabled(!a.settings.lyricsEnabled()) })
	button.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerRelease && ev.Button == 1 && mode == lyricsDesktop && a.settings.DesktopLyrics {
			a.setDesktopLyricsLocked(!a.settings.DesktopLyricsLocked)
		}
	})
}
