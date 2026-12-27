package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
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

	// Compact contact shadow avoids wide 8-bit gray banding on pure white desktop monitors.
	settingCardShadowLight    = []style.BoxShadow{{Y: 1, Blur: 3, Color: radixInk.Alpha(0.045)}}
	settingControlShadowLight = []style.BoxShadow{{Y: 1, Blur: 2, Color: radixInk.Alpha(0.05)}}
	settingControlShadowDark  = []style.BoxShadow{{Y: 1, Blur: 2, Color: radixInk.Alpha(0.24)}}
	settingPopupShadowLight   = []style.BoxShadow{
		{Y: 1, Blur: 2, Color: radixInk.Alpha(0.06)},
		{Y: 6, Blur: 14, Spread: -2, Color: radixInk.Alpha(0.10)},
	}
	settingPopupShadowDark = []style.BoxShadow{
		{Y: 2, Blur: 6, Color: radixInk.Alpha(0.32)},
		{Y: 10, Blur: 28, Color: radixInk.Alpha(0.45)},
	}
)

func settingCardStyle(p palette) style.Attr {
	if p.dark {
		return style.Of(
			style.Radius(12), style.Background(p.bg),
			style.BorderWidth(1), style.BorderColor(radixSage(true, 5)),
			style.Padding(0, 16),
		)
	}
	return style.Of(
		style.Radius(14), style.Background(radixPaper),
		style.BorderWidth(1), style.BorderColor(radixInk.Alpha(0.085)),
		style.Shadow(settingCardShadowLight),
		style.Padding(0, 16),
	)
}

func settingDividerColor(dark bool) style.Color {
	if dark {
		return radixSage(true, 3)
	}
	return radixInk.Alpha(0.06)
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
		style.BorderWidth(1), style.BorderColor(radixInk.Alpha(0.10)),
		style.Shadow(settingControlShadowLight),
		style.Hover(style.Background(radixInk.Alpha(0.03)), style.BorderColor(radixInk.Alpha(0.16))),
		style.Pressed(style.Background(radixInk.Alpha(0.06)), style.BorderColor(radixInk.Alpha(0.16))),
	)
}

func settingButton(label string) ui.Element {
	p := paletteFor(ui.Current().Theme())
	return ui.ButtonBase().Label(label).FocusRingColor(p.accent).Style(settingControlStyle(p), style.MinWidth(80), style.Padding(0, 14)).Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
	})
}

func settingLinkButton(label string) ui.Element {
	p := paletteFor(ui.Current().Theme())
	return ui.ButtonBase().Label(label).FocusRingColor(p.accent).Style(
		settingControlStyle(p), style.MinWidth(80), style.Padding(0, 12), style.Gap(4),
	).Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
		ui.Icon(iconArrowUpRight).Style(style.Width(13), style.Height(13), style.TextColor(p.muted))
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

	popupBg, popupBorder, itemFocusBg, popupShadow := radixPaper, radixInk.Alpha(0.09), radixSage(false, 3), settingPopupShadowLight
	if p.dark {
		popupBg, popupBorder, itemFocusBg, popupShadow = radixSage(true, 3), radixSage(true, 6), radixSage(true, 5), settingPopupShadowDark
	}
	const gap = 4
	sel.Popup(func(panel ui.Element) {
		// EdgeMargin would also push the menu away from the trigger's right edge.
		// Limit its height to the larger usable side and let SelectBase flip it.
		if runtime.GOOS != "darwin" {
			c := ui.Current()
			panel.Style(style.MaxHeight(func() style.Length {
				r := sel.Trigger.Bounds()
				above := r.Y - topBarFor(c)
				below := c.Size().Get().Height - r.Y - r.H
				return style.Px(max(above, below) - 2*gap)
			}))
		}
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
	}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: gap})
	return sel.Trigger.OnChange(func() { *value = selected.Peek() })
}
