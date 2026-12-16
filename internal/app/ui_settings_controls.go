package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// segmentSlide preserves the capsule's live position across a full settings
// rebuild (for example when toggling between light and dark appearances).
type segmentSlide struct {
	from    float32
	to      int
	pending bool
}

var (
	settingSegmentMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.14}}
	settingSegmentHover  = ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
	settingSelectMotion  = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}
	settingSelectTrigger = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
		Pose:      true,
	})
	settingSelectPopup = ui.Animate(&ui.Transition{
		Animation:    settingSelectMotion,
		ExitDuration: 110 * time.Millisecond,
		Pose:         true,
		Opacity:      true,
	})

	settingCardShadowLight    = []style.BoxShadow{{Y: 1, Blur: 2, Color: radixInk.Alpha(0.03)}}
	settingControlShadowLight = []style.BoxShadow{{Y: 1, Blur: 2, Color: radixInk.Alpha(0.05)}}
	settingControlShadowDark  = []style.BoxShadow{{Y: 1, Blur: 2, Color: radixInk.Alpha(0.24)}}
	settingPopupShadowLight   = []style.BoxShadow{
		{Y: 1, Blur: 3, Color: radixInk.Alpha(0.06)},
		{Y: 8, Blur: 24, Color: radixInk.Alpha(0.10)},
	}
	settingPopupShadowDark = []style.BoxShadow{
		{Y: 2, Blur: 6, Color: radixInk.Alpha(0.32)},
		{Y: 10, Blur: 28, Color: radixInk.Alpha(0.45)},
	}
)

func settingSegments(selected *int, changed func(), labels ...string) {
	settingSegmentsSlide(selected, nil, changed, labels...)
}

func settingSegmentsSlide(selected *int, slide *segmentSlide, changed func(), labels ...string) {
	const height, inset, radius = float32(32), float32(3), float32(8)
	const innerRadius = radius - inset

	dark := ui.Current().Theme().Dark
	width := float32(56)
	for _, l := range labels {
		width = max(width, ui.ShapeText(l, style.FontSize(13), 0).Width+28)
	}

	choice := ui.NewSignal(*selected)
	hovered := ui.NewSignal(-1)
	parts := ui.SegmentedBase(choice)

	startPos := float32(*selected)
	if slide != nil && slide.pending && slide.to == *selected && slide.from >= 0 && slide.from <= float32(len(labels)-1) {
		startPos = slide.from
		slide.pending = false
	}
	position := ui.NewAnimated(startPos, settingSegmentMotion)
	if startPos != float32(*selected) {
		position.Set(float32(*selected))
	}

	n := len(labels)
	hoverAlphas := make([]*ui.Animated, n)
	for i := range labels {
		idx := i
		hoverAlphas[i] = ui.AnimateTo(func() float32 {
			if hovered.Get() == idx && choice.Get() != idx {
				return 1
			}
			return 0
		}, settingSegmentHover)
	}

	// Share the exact outer shell (surface, hairline border, light lift shadow)
	// with settingSelect and settingButton so every control on the page belongs
	// to one cohesive visual family.
	shellBg, shellBorder := radixPaper, radixSage(false, 6)
	shellShadow := settingControlShadowLight[0]
	pillBg, pillBorder := radixSage(false, 3).MixOklab(radixSage(false, 4), 0.35), radixInk.Alpha(0.06)
	hoverBg, pressBg := radixSage(false, 2), radixSage(false, 3)
	dividerBase := radixInk
	if dark {
		shellBg, shellBorder = radixSage(true, 3), radixSage(true, 6)
		shellShadow = settingControlShadowDark[0]
		pillBg, pillBorder = radixSage(true, 5), radixPaper.Alpha(0.08)
		hoverBg, pressBg = radixSage(true, 4), radixSage(true, 5)
		dividerBase = radixPaper
	}
	mutedText, activeText := radixSage(dark, 11), radixSage(dark, 12)

	parts.Group.Style(style.Height(height), style.Padding(inset), style.Radius(radius)).Draw(func(p *ui.Painter, r ui.Rect) {
		at := position.Peek()

		// Outer shell matching settingControlStyle.
		p.Shadow(r, radius, shellShadow.X, shellShadow.Y, shellShadow.Blur, shellShadow.Spread, shellShadow.Color)
		p.Fill(r, shellBg, radius)
		p.Border(r, shellBorder, 1, radius)

		// Soft dividers that melt away as the active pill or hover approaches.
		for i := 1; i < n; i++ {
			dist := min(float32(1), max(float32(0), max(float32(i-1)-at, at-float32(i))))
			hoverFade := max(hoverAlphas[i-1].Peek(), hoverAlphas[i].Peek())
			alpha := dist * (1 - 0.8*hoverFade)
			if alpha <= 0.01 {
				continue
			}
			x := r.X + inset + float32(i)*width
			p.Fill(ui.Rect{X: x - 0.5, Y: r.Y + 8, W: 1, H: r.H - 16}, dividerBase.Alpha(0.10*alpha), 0.5)
		}

		// Smooth hover highlight painted behind the sliding pill so transitions never clash.
		for i := range n {
			ha := hoverAlphas[i].Peek()
			if ha <= 0.01 {
				continue
			}
			slot := ui.Rect{X: r.X + inset + float32(i)*width, Y: r.Y + inset, W: width, H: r.H - 2*inset}
			p.Fill(slot, shellBg.MixOklab(hoverBg, ha), innerRadius)
		}

		// Sliding active indicator pill inside the matching control shell.
		pill := ui.Rect{X: r.X + inset + at*width, Y: r.Y + inset, W: width, H: r.H - 2*inset}
		p.Fill(pill, pillBg, innerRadius)
		p.Border(pill, pillBorder, 1, innerRadius)
	}).Children(func() {
		for i, l := range labels {
			idx := i
			seg := parts.Segment().FocusRingColor(radixGreen(dark, 9)).OnHover(func(in bool) {
				if in {
					hovered.Set(idx)
				} else if hovered.Peek() == idx {
					hovered.Set(-1)
				}
			}).Style(
				style.Width(width), style.Height(height-2*inset),
				style.Align(style.Center), style.Justify(style.Center), style.Radius(innerRadius),
				style.Dynamic(func() style.Attr {
					if choice.Get() == idx {
						return style.FontWeight(500)
					}
					return style.Of(style.FontWeight(400), style.Pressed(style.Background(pressBg)))
				}),
			)
			seg.Children(func() {
				ui.Text(l).Style(
					style.FontSize(13), style.SingleLine(true),
					style.TextColor(func() style.Color {
						at := position.Get()
						diff := at - float32(idx)
						if diff < 0 {
							diff = -diff
						}
						proximity := max(float32(0), 1-diff)
						emphasis := min(float32(1), max(proximity, 0.78*hoverAlphas[idx].Get()))
						return mutedText.MixOklab(activeText, emphasis)
					}),
				)
			})
		}
	})

	ui.Effect(func() {
		position.Get()
		for _, ha := range hoverAlphas {
			ha.Get()
		}
		parts.Group.Repaint()
	})
	if slide != nil {
		ui.Watch(position.Settled, func(settled, _ bool) {
			if settled {
				slide.pending = false
			}
		})
	}
	ui.Watch(choice.Get, func(value, _ int) {
		if value != *selected {
			if slide != nil {
				*slide = segmentSlide{from: position.Peek(), to: value, pending: true}
			}
			position.Set(float32(value))
			*selected = value
			changed()
		}
	})
}

func settingCardStyle(p palette) style.Attr {
	if p.dark {
		return style.Of(
			style.Radius(12), style.Background(p.bg),
			style.BorderWidth(1), style.BorderColor(radixSage(true, 5)),
			style.Padding(0, 16),
		)
	}
	return style.Of(
		style.Radius(12), style.Background(p.bg),
		style.BorderWidth(1), style.BorderColor(radixSage(false, 5)),
		style.Shadow(settingCardShadowLight),
		style.Padding(0, 16),
	)
}

func settingDividerColor(dark bool) style.Color {
	if dark {
		return radixSage(true, 3)
	}
	return radixSage(false, 4)
}

// Settings actions and select triggers share a crisp elevated surface so
// interactive controls read clearly against the settings card in both themes.
func settingControlStyle(p palette) style.Attr {
	if p.dark {
		return style.Of(
			style.Height(32), style.Radius(8), style.Align(style.Center),
			style.FontSize(13), style.TextColor(p.text), style.Background(radixSage(true, 3)),
			style.BorderWidth(1), style.BorderColor(radixSage(true, 6)),
			style.Shadow(settingControlShadowDark),
			style.Hover(style.Background(radixSage(true, 4)), style.BorderColor(radixSage(true, 7))),
			style.Pressed(style.Background(radixSage(true, 5)), style.BorderColor(radixSage(true, 7))),
		)
	}
	return style.Of(
		style.Height(32), style.Radius(8), style.Align(style.Center),
		style.FontSize(13), style.TextColor(p.text), style.Background(radixPaper),
		style.BorderWidth(1), style.BorderColor(radixSage(false, 6)),
		style.Shadow(settingControlShadowLight),
		style.Hover(style.Background(radixSage(false, 2)), style.BorderColor(radixSage(false, 7))),
		style.Pressed(style.Background(radixSage(false, 3)), style.BorderColor(radixSage(false, 7))),
	)
}

func settingButton(label string) ui.Element {
	p := paletteFor(ui.Current().Theme())
	return ui.ButtonBase().Label(label).FocusRingColor(p.accent).Style(settingControlStyle(p), style.MinWidth(80), style.Padding(0, 14)).Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
	})
}

func settingDangerButton(label string) ui.Element {
	p := paletteFor(ui.Current().Theme())
	hoverBg, pressBg := radixRed(false, 2), radixRed(false, 3)
	if p.dark {
		hoverBg, pressBg = radixRed(true, 3), radixRed(true, 4)
	}
	return ui.ButtonBase().Label(label).FocusRingColor(p.accent).Style(
		settingControlStyle(p), style.MinWidth(80), style.Padding(0, 14),
		style.TextColor(radixRed(p.dark, 11)),
		style.Hover(style.Background(hoverBg), style.BorderColor(radixRed(p.dark, 6))),
		style.Pressed(style.Background(pressBg), style.BorderColor(radixRed(p.dark, 7))),
	).Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
	})
}

func settingSelectPopupWidth(options []string, triggerWidth float32) float32 {
	// Avoid measuring hundreds of system font names.
	if len(options) > 12 {
		return min(240, max(220, triggerWidth))
	}
	width := max(float32(108), triggerWidth)
	text := style.Of(style.FontSize(13), style.FontWeight(500))
	// Panel insets, item padding, gap, checkmark and breathing room.
	const extra = 10 + 14 + 8 + 14 + 10
	for _, opt := range options {
		width = max(width, ui.ShapeText(opt, text, 0).Width+extra)
	}
	return min(width, 240)
}

func settingSelect(value *string, options []string) ui.Element {
	p := paletteFor(ui.Current().Theme())
	selected := ui.NewSignal(*value)
	open := ui.NewSignal(false)
	sel := ui.SelectBaseOpen(selected, open)

	openBg, openBorder := radixSage(false, 2), radixSage(false, 8)
	if p.dark {
		openBg, openBorder = radixSage(true, 4), radixSage(true, 8)
	}
	triggerWidth := ui.AnimateTo(func() float32 {
		// Padding, gap, chevron, border and rounding allowance.
		const extra = 12 + 10 + 8 + 14 + 2 + 2
		width := ui.ShapeText(selected.Get(), style.FontSize(13), 0).Width
		return min(180, max(88, width+extra))
	}, settingSelectMotion)
	chevronAngle := ui.AnimateTo(func() float32 {
		return 180 * b2f(open.Get())
	}, settingSelectMotion)

	sel.Trigger.Value(selected).FocusRingColor(p.accent).Style(
		settingControlStyle(p),
		style.Width(triggerWidth.Get),
		style.Direction(style.Horizontal), style.Padding(0, 10, 0, 12), style.Gap(8),
		style.Pressed(style.Scale(0.985)),
		style.When(open.Get, style.Background(openBg), style.BorderColor(openBorder)),
		settingSelectTrigger,
	).Children(func() {
		ui.Text(selected).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
		ui.Icon(iconDown).Style(
			style.Width(14), style.Height(14), style.NoShrink(true),
			style.Rotate(chevronAngle.Get),
			style.TextColor(func() style.Color {
				if open.Get() {
					return p.text
				}
				return p.muted
			}),
		)
	})

	popupBg, popupBorder, itemFocusBg, popupShadow := radixPaper, radixSage(false, 5), radixSage(false, 3), settingPopupShadowLight
	if p.dark {
		popupBg, popupBorder, itemFocusBg, popupShadow = radixSage(true, 3), radixSage(true, 6), radixSage(true, 5), settingPopupShadowDark
	}
	sel.Popup(func(panel ui.Element) {
		panel.Style(
			style.Width(settingSelectPopupWidth(options, sel.Trigger.Bounds().W)),
			style.Origin(0.85, 0),
			style.Enter(style.Y(-4), style.Scale(0.97), style.Opacity(0)),
			settingSelectPopup,
		)
		// SelectBase retires the layer's children separately. Give the surface an
		// exit so the options, scrollbar, and background dismiss together.
		surface := ui.Column().ScrollbarStyle(compactScrollbarStyle()).Style(
			style.Width(style.Fill), style.Shrink(1), style.MinHeight(0), style.Overflow(style.Scroll),
			style.Padding(4), style.Gap(2), style.Radius(10), style.Background(popupBg),
			style.BorderWidth(1), style.BorderColor(popupBorder),
			style.Shadow(popupShadow),
			style.Origin(0.85, 0),
			style.Exit(style.Y(-3), style.Scale(0.98), style.Opacity(0)),
			settingSelectPopup,
		)
		// SelectBase moves focus on both hover and keyboard navigation.
		// Observe it without replacing the option's own input handlers.
		glide := hoverGlide(surface, itemFocusBg, 6, listHoverGlideDuration, 0, 0)
		itemStyle := style.Of(
			style.Direction(style.Horizontal), style.Align(style.Center), style.Height(30), style.NoShrink(true),
			style.Radius(6), style.Padding(0, 6, 0, 8), style.Gap(8), style.FontSize(13), style.TextColor(p.text),
		)
		surface.Children(func() {
			for _, option := range options {
				isChosen := func() bool { return selected.Get() == option }
				item := sel.Item(option).Label(option).FocusRing(false).Style(itemStyle)
				ui.Watch(item.Focused, func(focused, _ bool) {
					if focused {
						glide.current.Set(hoverGlideRow{row: item, active: true})
					} else if glide.current.Peek().row == item {
						glide.current.Set(hoverGlideRow{})
					}
				})
				item.Children(func() {
					ui.Text(option).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true),
						style.FontWeight(func() style.Weight {
							if isChosen() {
								return style.Weight(500)
							}
							return style.Weight(400)
						}))
					ui.Icon(iconCheck).Style(style.Width(14), style.Height(14), style.NoShrink(true),
						style.TextColor(radixGreen(p.dark, 11)), style.Opacity(func() float32 {
							if isChosen() {
								return 1
							}
							return 0
						}))
				})
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 4})
	return sel.Trigger.OnChange(func() { *value = selected.Peek() })
}
