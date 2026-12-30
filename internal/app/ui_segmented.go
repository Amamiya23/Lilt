package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// segmentSlide preserves the capsule's live position across a full rebuild,
// such as when choosing a segment refreshes the page.
type segmentSlide struct {
	from    float32
	to      int
	pending bool
}

// segmentKey identifies one segmented control across rebuilds. Keep keys stable
// and unique: a key is what lets the capsule continue from its live position.
type segmentKey uint8

const (
	segmentAppearance segmentKey = iota
	segmentSidebarMaterial
	segmentLyricsMode
	segmentDesktopLyricsLines
	segmentTaskbarMaterial
	segmentTrackPlay
	segmentLocal
	segmentArtist
	segmentFMMode
	segmentLoginChannel
	segmentLiked
	segmentPurchased
	segmentMobileLocal
	segmentMobilePurchased
)

type segmentOptions struct {
	slide *segmentSlide
	fill  bool
}

var (
	segmentMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.14}}
	segmentHover  = ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
)

// segments draws the app's inline segmented control and preserves its capsule
// across rebuilds. Pages use this instead of styling SegmentedBase themselves.
func (a *app) segments(key segmentKey, selected *int, changed func(), labels ...string) {
	segmentControl(segmentOptions{slide: a.segmentSlide(key)}, selected, changed, labels...)
}

// fillSegments is the touch-first full-width form of the same control.
func (a *app) fillSegments(key segmentKey, selected *int, changed func(), labels ...string) {
	segmentControl(segmentOptions{slide: a.segmentSlide(key), fill: true}, selected, changed, labels...)
}

func (a *app) segmentSlide(key segmentKey) *segmentSlide {
	if a.segmentSlides == nil {
		a.segmentSlides = map[segmentKey]*segmentSlide{}
	}
	s := a.segmentSlides[key]
	if s == nil {
		s = &segmentSlide{}
		a.segmentSlides[key] = s
	}
	return s
}

func segmentControl(opt segmentOptions, selected *int, changed func(), labels ...string) {
	const (
		inlineHeight = float32(32)
		fillHeight   = float32(42)
		inset        = float32(3)
		inlineRadius = float32(8)
		fillRadius   = float32(13)
		inlineFont   = float32(13)
		fillFont     = float32(14)
		minWidth     = float32(56)
	)
	height, radius, fontSize := inlineHeight, inlineRadius, inlineFont
	selectedWeight, unselectedWeight := 500, 400
	if opt.fill {
		height, radius, fontSize = fillHeight, fillRadius, fillFont
		selectedWeight, unselectedWeight = 600, 500
	}
	innerRadius := radius - inset

	dark := ui.Current().Theme().Dark
	width := minWidth
	if !opt.fill {
		for _, l := range labels {
			width = max(width, ui.ShapeText(l, style.FontSize(fontSize), 0).Width+28)
		}
	}

	choice := ui.NewSignal(*selected)
	hovered := ui.NewSignal(-1)
	parts := ui.SegmentedBase(choice)

	slide := opt.slide
	if slide == nil {
		slide = &segmentSlide{}
	}
	startPos := float32(*selected)
	if slide.pending && slide.to == *selected && slide.from >= 0 && slide.from <= float32(len(labels)-1) {
		startPos = slide.from
	} else {
		slide.pending = false
	}
	position := ui.NewAnimated(startPos, segmentMotion)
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
		}, segmentHover)
	}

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

	group := parts.Group.Style(style.Height(height), style.Padding(inset), style.Radius(radius))
	if opt.fill {
		group = group.Style(style.Width(style.Fill), style.NoShrink(true))
	}
	group.Draw(func(p *ui.Painter, r ui.Rect) {
		at := position.Peek()
		slotW := width
		if opt.fill {
			slotW = (r.W - 2*inset) / float32(n)
		}

		p.Shadow(r, radius, shellShadow.X, shellShadow.Y, shellShadow.Blur, shellShadow.Spread, shellShadow.Color)
		p.Fill(r, shellBg, radius)
		p.Border(r, shellBorder, 1, radius)

		dividerInset := height * 0.25
		for i := 1; i < n; i++ {
			dist := min(float32(1), max(float32(0), max(float32(i-1)-at, at-float32(i))))
			hoverFade := max(hoverAlphas[i-1].Peek(), hoverAlphas[i].Peek())
			alpha := dist * (1 - 0.8*hoverFade)
			if alpha <= 0.01 {
				continue
			}
			x := r.X + inset + float32(i)*slotW
			p.Fill(ui.Rect{X: x - 0.5, Y: r.Y + dividerInset, W: 1, H: r.H - 2*dividerInset}, dividerBase.Alpha(0.10*alpha), 0.5)
		}

		for i := range n {
			ha := hoverAlphas[i].Peek()
			if ha <= 0.01 {
				continue
			}
			slot := ui.Rect{X: r.X + inset + float32(i)*slotW, Y: r.Y + inset, W: slotW, H: r.H - 2*inset}
			p.Fill(slot, shellBg.MixOklab(hoverBg, ha), innerRadius)
		}

		pill := ui.Rect{X: r.X + inset + at*slotW, Y: r.Y + inset, W: slotW, H: r.H - 2*inset}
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
			})
			segStyle := []style.Attr{
				style.Height(height - 2*inset),
				style.Align(style.Center), style.Justify(style.Center), style.Radius(innerRadius),
				style.Dynamic(func() style.Attr {
					if choice.Get() == idx {
						return style.FontWeight(selectedWeight)
					}
					return style.Of(style.FontWeight(unselectedWeight), style.Pressed(style.Background(pressBg)))
				}),
			}
			if opt.fill {
				segStyle = append(segStyle, style.Grow(1), style.Basis(0), style.MinWidth(0))
			} else {
				segStyle = append(segStyle, style.Width(width))
			}
			seg.Style(segStyle...)
			seg.Children(func() {
				ui.Text(l).Style(
					style.FontSize(fontSize), style.SingleLine(true),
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
		at := position.Get()
		slide.from = at
		for _, ha := range hoverAlphas {
			ha.Get()
		}
		parts.Group.Repaint()
	})
	ui.Watch(position.Settled, func(settled, _ bool) {
		if settled {
			slide.from = float32(*selected)
			slide.pending = false
		}
	})
	ui.Watch(choice.Get, func(value, _ int) {
		if value == *selected {
			return
		}
		*slide = segmentSlide{from: position.Peek(), to: value, pending: true}
		if position.Target() != float32(value) {
			position.Set(float32(value))
		}
		*selected = value
		if changed != nil {
			changed()
		}
	})
}
