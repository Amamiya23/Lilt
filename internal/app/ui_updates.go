package app

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	updateHoverDelay   = 450 * time.Millisecond
	updateButtonWidth  = 54
	updateButtonHeight = 24
	updateButtonInset  = 5
	updateButtonRadius = 6
)

func (a *app) sidebarUpdateButton() {
	type status struct {
		state   updateState
		release *updateRelease
	}
	// Keep an opaque 54x24 slot mounted across update phase transitions so
	// swapping the inner button never leaks pointer hover onto the Settings row
	// underneath.
	ui.DynamicOn(func() bool {
		a.viewRevision()
		return a.update.state != updateIdle && a.update.release != nil
	}, func(visible bool) {
		if !visible {
			return
		}
		ui.Box().Key("sidebar-update-slot").
			Style(style.Position(style.Absolute), style.Right(updateButtonInset), style.Top(updateButtonInset),
				style.Width(updateButtonWidth), style.Height(updateButtonHeight)).
			OnPointer(func(ui.PointerEvent) {}).
			Children(func() {
				ui.DynamicOn(func() status {
					a.viewRevision()
					return status{a.update.state, a.update.release}
				}, func(st status) {
					if st.state == updateIdle || st.release == nil {
						return
					}
					a.updateButton(st.state, st.release)
				})
			})
	})
}

func (a *app) updateButton(state updateState, release *updateRelease) {
	p, c := a.pal, ui.Current()
	version := updateVersion(release.Version)
	label, hint := "更新", "点击立即更新"
	text := func() string { return label }
	tabular := false
	fg := radixGreen(p.dark, 12)
	bg := p.accent.Alpha(0.08)
	bgHover := p.accent.Alpha(0.15)
	border := p.accent.Alpha(0.24)
	borderHover := p.accent.Alpha(0.38)
	if p.dark {
		bg = p.accent.Alpha(0.11)
		bgHover = p.accent.Alpha(0.19)
		border = p.accent.Alpha(0.30)
		borderHover = radixGreen(true, 11).Alpha(0.45)
	}
	switch state {
	case updateDownloading:
		label, hint, tabular = "更新中", "正在下载更新", true
		text = func() string {
			a.viewRevision()
			if a.update.total <= 0 {
				return "更新中"
			}
			return fmt.Sprintf("%d%%", min(99, int(a.update.progress*100+0.5)))
		}
	case updateInstalling:
		label, hint = "安装中", "正在安装更新"
		if p.dark {
			bg = p.accent.Alpha(0.14)
		} else {
			bg = p.accent.Alpha(0.11)
		}
	case updateReady:
		label, hint = "重启", "点击重启完成更新"
		if p.dark {
			bg = p.accent.Alpha(0.22)
			bgHover = p.accent.Alpha(0.30)
			border = radixGreen(true, 11).Alpha(0.48)
			borderHover = radixGreen(true, 11).Alpha(0.62)
		} else {
			bg = p.accent.Alpha(0.16)
			bgHover = p.accent.Alpha(0.24)
			border = p.accent.Alpha(0.42)
			borderHover = p.accent.Alpha(0.56)
		}
	case updateFailed:
		label, hint = "重试", "点击重试"
		red := radixRed(p.dark, 11)
		fg = red
		bg = red.Alpha(0.10)
		bgHover = red.Alpha(0.16)
		border = red.Alpha(0.32)
		borderHover = red.Alpha(0.44)
	}
	b := ui.ButtonBase().Key("sidebar-update").Label(label).
		Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 6), style.Radius(updateButtonRadius),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
			style.Hover(style.Background(bgHover), style.BorderColor(borderHover)))
	a.drawUpdateWave(b, state)
	b.Children(func() {
		t := ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.TextColor(fg))
		if tabular {
			t.Style(style.FontFeatures("tnum"))
		}
	})
	notes := plainUpdateNotes(release.Notes)
	open := a.readingPopover(b, nil, updateHoverDelay, false, func(panel ui.Element) {
		const size, leading = 13, 1.55
		width := func() float32 { return min(float32(316), max(64, c.Size().Get().Width-32)) }
		a.styleReadingPopover(panel, width).Label("更新说明").Style(style.Gap(9))
		ui.Column().Style(style.Padding(0, 12, 0, 0), style.Gap(4)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text("Lilt "+version).Style(style.Grow(1), style.FontSize(15), style.FontWeight(650), style.TextColor(p.text))
				if !release.Date.IsZero() {
					ui.Text(release.Date.Format("2006-01-02")).Style(style.FontSize(11.5), style.TextColor(p.muted))
				}
			})
			ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(p.muted))
		})
		ui.ScrollView().Key("update-notes-scroll").ScrollbarStyle(compactScrollbarStyle()).Style(style.Height(func() style.Length {
			font := style.Of(style.Font(c.Theme().Font), style.FontSize(size), style.LineHeight(leading))
			height := ui.ShapeText(notes, font, width()-34).Height
			return style.Px(min(height+1, 240, max(40, c.Size().Get().Height-112)))
		}), style.Padding(0, 12, 0, 0)).Focusable().Label("更新说明内容").Children(func() {
			ui.Text(notes).Style(style.FontSize(size), style.LineHeight(leading), style.TextColor(p.text))
		})
	})
	b.OnClick(a.action(func() {
		open.Set(false)
		a.activateUpdate()
	}))
}

func (a *app) drawUpdateWave(button ui.Element, state updateState) {
	c := ui.Current()
	dark := a.pal.dark
	accent := a.pal.accent
	crest := radixGreen(dark, 11)
	if !dark {
		crest = accent
	}
	red := radixRed(dark, 11)

	switch state {
	case updateReady:
		return
	case updateFailed:
		button.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, updateButtonRadius, func() {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, red.Alpha(0.5), 0)
			})
		})
		return
	case updateAvailable:
		button.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, updateButtonRadius, func() {
				baseX := r.X + r.W*0.18
				p.FillPath(updateHorizontalWavePath(r, baseX+1.4, 1.5, 0.22, 1.3), accent.Alpha(0.08))
				p.FillPath(updateHorizontalWavePath(r, baseX, 1.8, 0.25, 0.2), crest.Alpha(0.14))
			})
		})
		return
	}

	progress := func() float32 {
		a.viewRevision()
		if state == updateInstalling {
			return 1
		}
		if a.update.total <= 0 {
			return 0.42
		}
		return clamp01(a.update.progress)
	}
	motion := func() bool { return !c.Preferences().ReduceMotion }
	animated := ui.AnimateTo(progress, ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut})
	type drawState struct {
		ratio                        float32
		motion, hasTotal, installing bool
	}
	ui.Watch(func() drawState {
		a.viewRevision()
		st := drawState{ratio: progress(), motion: motion(), hasTotal: a.update.total > 0, installing: state == updateInstalling}
		if st.motion {
			st.ratio = animated.Get()
		}
		return st
	}, func(_, _ drawState) { button.Repaint() })

	button.Draw(func(p *ui.Painter, r ui.Rect) {
		moving := motion()
		if state == updateInstalling {
			p.Clip(r, updateButtonRadius, func() {
				if !moving {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1.5, W: r.W, H: 1.5}, crest.Alpha(0.45), 0)
					return
				}
				const period = 1400 * time.Millisecond
				phase := float32(p.Now().Sub(time.Unix(0, 0))%period) / float32(period)
				width := r.W * 0.72
				sweep := ui.Rect{X: r.X - width + phase*(r.W+width), Y: r.Y, W: width, H: r.H}
				peak := float32(0.24)
				if dark {
					peak = 0.30
				}
				p.FillGradient(sweep, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{Color: crest.Alpha(0), At: 0},
					{Color: crest.Alpha(peak), At: 0.5},
					{Color: crest.Alpha(0), At: 1},
				}}, 0)
				p.FillGradient(ui.Rect{X: sweep.X, Y: r.Y + r.H - 1.5, W: sweep.W, H: 1.5}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{Color: crest.Alpha(0), At: 0},
					{Color: crest.Alpha(0.8), At: 0.5},
					{Color: crest.Alpha(0), At: 1},
				}}, 0)
			})
			if moving {
				p.RepaintNext()
			}
			return
		}

		level := progress()
		if moving {
			level = clamp01(animated.Peek())
		}
		if level <= 0.01 {
			return
		}
		phase := float32(0.45)
		if moving {
			const period = 1600 * time.Millisecond
			t := float32(p.Now().Sub(time.Unix(0, 0))%period) / float32(period)
			phase = t * 2 * math.Pi
		}
		baseX := r.X + r.W*level
		amp := float32(2.6)
		backAlpha, frontAlpha := float32(0.14), float32(0.28)
		if dark {
			backAlpha, frontAlpha = 0.18, 0.34
		}
		p.Clip(r, updateButtonRadius, func() {
			p.FillPath(updateHorizontalWavePath(r, baseX+1.6, amp*0.8, 0.22, -phase*0.85+1.1), accent.Alpha(backAlpha))
			p.FillPath(updateHorizontalWavePath(r, baseX, amp, 0.26, phase), crest.Alpha(frontAlpha))
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1.5, W: r.W * level, H: 1.5}, crest.Alpha(0.65), 0)
		})
		if moving {
			p.RepaintNext()
		}
	})
}

func updateHorizontalWavePath(r ui.Rect, baseX, amp, freq, phase float32) *ui.Path {
	path := &ui.Path{}
	path.MoveTo(r.X, r.Y)
	const step = float32(2)
	for y := float32(0); y < r.H; y += step {
		x := baseX + amp*float32(math.Sin(float64(y*freq+phase)))
		path.LineTo(x, r.Y+y)
	}
	xEnd := baseX + amp*float32(math.Sin(float64(r.H*freq+phase)))
	path.LineTo(xEnd, r.Y+r.H)
	path.LineTo(r.X, r.Y+r.H)
	path.Close()
	return path
}

func updateVersion(version string) string {
	return "v" + strings.TrimPrefix(version, "v")
}

var updateNoteLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)

func plainUpdateNotes(markdown string) string {
	lines := strings.Split(normalizeReleaseNotice(markdown), "\n")
	stripInline := strings.NewReplacer("**", "", "__", "", "`", "")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if hashes := strings.TrimLeft(line, "#"); strings.HasPrefix(hashes, " ") {
			line = strings.TrimSpace(hashes)
		}
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") {
			line = "• " + strings.TrimSpace(line[2:])
		}
		line = updateNoteLink.ReplaceAllString(line, "$1")
		lines[i] = stripInline.Replace(line)
	}
	if notes := strings.TrimSpace(strings.Join(lines, "\n")); notes != "" {
		return notes
	}
	return "包含体验优化与问题修复"
}
