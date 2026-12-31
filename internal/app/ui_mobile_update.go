package app

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) mobileUpdateSheet() {
	open := ui.NewSignal(false)
	ui.Watch(func() bool {
		a.viewRevision()
		return a.update.sheetOpen && a.update.release != nil
	}, func(v, _ bool) {
		open.Set(v)
	})
	ui.Watch(open.Get, func(on, _ bool) {
		if !on && a.update.sheetOpen {
			a.mobileDismissUpdateSheet(true)
			a.refreshView()
		}
	})
	a.mobileBottomSheet(open, func() {
		a.mobileUpdateSheetBody(open)
	})
}

func (a *app) mobileUpdateSheetBody(open *ui.Signal[bool]) {
	p := a.pal
	type sheetKey struct {
		state   updateState
		version string
		perm    bool
		errText string
		inApp   bool
	}
	ui.DynamicOn(func() sheetKey {
		a.viewRevision()
		ver := ""
		if a.update.release != nil {
			ver = a.update.release.Version
		}
		return sheetKey{
			state:   a.update.state,
			version: ver,
			perm:    a.update.needsInstallPermission,
			errText: a.update.errorText,
			inApp:   a.mobileSupportsInAppInstall(),
		}
	}, func(k sheetKey) {
		rel := a.update.release
		if rel == nil {
			return
		}
		targetVer := updateVersion(rel.Version)
		currentVer := updateVersion(mobileUpdateVersion())

		verBg := radixGreen(p.dark, 3)
		verFg := radixGreen(p.dark, 11)
		if k.state == updateFailed {
			verBg = radixRed(p.dark, 3)
			verFg = radixRed(p.dark, 11)
		}

		meta := "当前 " + currentVer
		if k.inApp && rel.Size > 0 {
			meta += " · " + formatMobileUpdateBytes(rel.Size)
		}

		bulletColor := radixGreen(false, 9).Alpha(0.62)
		if p.dark {
			bulletColor = radixGreen(true, 11).Alpha(0.62)
		}

		ui.Column().Key("mobile-update-sheet").Style(s.Width(s.Fill), s.Padding(2, 20, 10, 20)).Children(func() {
			// Header: Lilt app icon + version badge + compact meta + external release link
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(2, 0, 14, 0), s.MinWidth(0)).Children(func() {
				mobileUpdateBrandIcon(p)
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3), s.Align(s.Start)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(7), s.MinWidth(0)).Children(func() {
						ui.Text("Lilt").Style(s.FontSize(18), s.FontWeight(700), s.LetterSpacing(-0.3), s.TextColor(p.text), s.SingleLine(true))
						ui.Box().Style(s.Padding(2, 7), s.Radius(999), s.Background(verBg)).Children(func() {
							ui.Text(targetVer).Style(s.FontSize(11.5), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(verFg), s.SingleLine(true))
						})
					})
					ui.Text(meta).Style(s.Width(s.Fill), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
				})
				ui.ButtonBase().Label("浏览器打开").Style(
					s.Width(34), s.Height(34), s.Radius(999), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Background(p.press), s.Scale(0.94)),
				).OnClick(a.action(a.mobileOpenReleasePage)).Children(func() {
					ui.Icon(iconArrowUpRight).Style(s.Width(17), s.Height(17), s.TextColor(p.muted))
				})
			})

			// Hairline divider
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.hairline))

			// Borderless release notes with subtle bottom scroll fade
			items := mobileUpdateNotesItems(rel.Notes)
			notesScroll := ui.NewScrollState()
			ui.Column().Style(s.Width(s.Fill), s.Padding(13, 0, 14, 0), s.Gap(9)).Children(func() {
				ui.Text("更新日志").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(p.faint))
				ui.Box().Style(s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
					ui.ScrollView().Key("mobile-update-notes").TrackScroll(notesScroll).Scrollbars(false).Style(
						s.Width(s.Fill), s.MaxHeight(200), s.MinHeight(0), s.Gap(9),
					).Children(func() {
						for i, item := range items {
							ui.Row().Key(i).Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(9), s.MinWidth(0)).Children(func() {
								ui.Box().Style(
									s.Width(5), s.Height(5), s.Radius(999), s.NoShrink(true),
									s.Margin(8, 0, 0, 0), s.Background(bulletColor),
								)
								ui.Text(item).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(13.5), s.LineHeight(1.52), s.TextColor(p.text))
							})
						}
					})
					fade := ui.Box().IgnoreInput(true).Style(
						s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(22),
					)
					ui.Watch(func() bool {
						return notesScroll.MaxY() > notesScroll.Y()+2
					}, func(_, _ bool) { fade.Repaint() })
					fadeBg := p.bg
					fade.Draw(func(pt *ui.Painter, r ui.Rect) {
						if r.W <= 0 || r.H <= 0 || notesScroll.MaxY() <= notesScroll.Y()+2 {
							return
						}
						pt.FillGradient(r, ui.LinearGradient{
							Angle: 180,
							Stops: []ui.GradientStop{
								{Color: fadeBg.Alpha(0), At: 0},
								{Color: fadeBg, At: 1},
							},
						}, 0)
					})
				})
			})

			// Contextual inline notice (only shown for permission / error / iOS hint)
			switch {
			case k.state == updateReady && k.perm:
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(10, 12), s.Margin(0, 0, 12, 0), s.Radius(12), s.Gap(8), s.Align(s.Start),
					s.Background(radixGreen(p.dark, 3)),
				).Children(func() {
					ui.Icon(iconShield).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Margin(1, 0, 0, 0), s.TextColor(radixGreen(p.dark, 11)))
					ui.Text("系统需要授权「安装未知应用」才能安装更新，开启后返回 Lilt 即可继续。").Style(
						s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(radixGreen(p.dark, 12)),
					)
				})
			case k.errText != "":
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(10, 12), s.Margin(0, 0, 12, 0), s.Radius(12), s.Gap(8), s.Align(s.Start),
					s.Background(radixRed(p.dark, 3)),
				).Children(func() {
					ui.Icon(iconInfo).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Margin(1, 0, 0, 0), s.TextColor(radixRed(p.dark, 11)))
					ui.Text(k.errText).Style(
						s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(radixRed(p.dark, 11)),
					)
				})
			case !k.inApp && mobileUpdateOS() == "ios":
				ui.Text("iOS 端请前往 GitHub 发布页获取最新安装包").Style(
					s.Width(s.Fill), s.Margin(0, 0, 10, 0), s.FontSize(12), s.TextAlign(s.Center), s.TextColor(p.muted),
				)
			}

			// Constant-height footer: in-place morphing primary pill + light secondary row
			a.mobileUpdateSheetActions(open, k.state, k.perm, k.inApp)
		})
	})
}

// mobileUpdateBrandIcon draws the Lilt app icon from the same 1024×1024 vector
// geometry as assets/icon/art so it renders razor-sharp at any DPI without
// embedding a large PNG.
func mobileUpdateBrandIcon(p palette) {
	shadow := s.BoxShadow{Y: 4, Blur: 12, Color: p.accent.Alpha(0.24)}
	if p.dark {
		shadow = s.BoxShadow{Y: 4, Blur: 14, Color: radixInk.Alpha(0.42)}
	}
	box := ui.Box().Style(s.Width(44), s.Height(44), s.Radius(11), s.NoShrink(true), s.Shadow(shadow))
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		rad := r.W * (11.0 / 44.0)
		sc := r.W / 1024.0
		pt.Clip(r, rad, func() {
			// Mint-to-emerald backdrop matching resources/icon.png
			pt.FillGradient(r, ui.LinearGradient{
				Angle: 135,
				From:  s.Hex("#d6f1df"),
				To:    s.Hex("#30a46c"),
			}, rad)

			cx, cy := r.X+410*sc, r.Y+555*sc

			// Soft vinyl drop shadow
			var recShadow ui.Path
			recShadow.Circle(cx, cy+12*sc, 363*sc)
			pt.FillPath(&recShadow, s.Hex("#193b2d").Alpha(0.18))

			// Vinyl disc with radial sheen
			var disc ui.Path
			disc.Circle(cx, cy, 363*sc)
			pt.FillPathRadialGradient(&disc, ui.RadialGradient{
				Center: ui.Point{X: 0.38, Y: 0.34},
				Stops: []ui.GradientStop{
					{Color: s.Hex("#373b39"), At: 0.35},
					{Color: s.Hex("#171918"), At: 0.92},
					{Color: s.Hex("#101211"), At: 1},
				},
			})

			// Concentric grooves
			for _, g := range []struct {
				radius float32
				color  s.Color
			}{
				{319, s.Hex("#63706b")},
				{261, s.Hex("#444947")},
				{197, s.Hex("#5b625f")},
			} {
				var ring ui.Path
				ring.Circle(cx, cy, g.radius*sc)
				pt.StrokePath(&ring, max(0.5, 8*sc), g.color)
			}

			// Specular groove highlights
			specColor := s.Hex("#adb5b2").Alpha(0.48)
			specW := max(0.8, 22*sc)
			pt.StrokePath(brandIconArc(cx, cy, 299*sc, -2.9815, -2.1388), specW, specColor)
			pt.StrokePath(brandIconArc(cx, cy, 299*sc, 0.2459, 1.0109), specW, specColor)

			// Warm yellow center label + spindle hole
			var label ui.Path
			label.Circle(cx, cy, 136*sc)
			pt.FillPathGradient(&label, ui.LinearGradient{
				Angle: 135,
				From:  s.Hex("#ffee9c"),
				To:    s.Hex("#ffc53d"),
			})
			var hole ui.Path
			hole.Circle(cx, cy, 30*sc)
			pt.FillPath(&hole, s.Hex("#1a211e"))

			// Tonearm shadow
			var armShadow ui.Path
			armShadow.Cap(ui.RoundCap).Join(ui.RoundJoin)
			armShadow.MoveTo(r.X+832*sc, r.Y+263*sc).
				LineTo(r.X+832*sc, r.Y+438*sc).
				QuadTo(r.X+832*sc, r.Y+483*sc, r.X+797*sc, r.Y+518*sc).
				LineTo(r.X+677*sc, r.Y+620*sc)
			pt.StrokePath(&armShadow, 72*sc, s.Hex("#193b2d").Alpha(0.20))

			// Tonearm shaft + pivot
			armGrad := ui.LinearGradient{
				Angle: 150,
				From:  s.Hex("#ffffff"),
				To:    s.Hex("#e6e9e8"),
			}
			var arm ui.Path
			arm.Cap(ui.RoundCap).Join(ui.RoundJoin)
			arm.MoveTo(r.X+820*sc, r.Y+245*sc).
				LineTo(r.X+820*sc, r.Y+420*sc).
				QuadTo(r.X+820*sc, r.Y+465*sc, r.X+785*sc, r.Y+500*sc).
				LineTo(r.X+665*sc, r.Y+602*sc)
			pt.StrokePathGradient(&arm, 72*sc, armGrad)

			var pivot ui.Path
			pivot.Circle(r.X+820*sc, r.Y+235*sc, 91*sc)
			pt.FillPathGradient(&pivot, armGrad)

			var pivotDot ui.Path
			pivotDot.Circle(r.X+820*sc, r.Y+235*sc, 36*sc)
			pt.FillPath(&pivotDot, s.Hex("#ffc53d"))

			// Cartridge headshell
			var head ui.Path
			head.MoveTo(r.X+660*sc, r.Y+524*sc).
				LineTo(r.X+730*sc, r.Y+594*sc).
				LineTo(r.X+655*sc, r.Y+676*sc).
				QuadTo(r.X+638*sc, r.Y+694*sc, r.X+620*sc, r.Y+676*sc).
				LineTo(r.X+588*sc, r.Y+644*sc).
				QuadTo(r.X+570*sc, r.Y+626*sc, r.X+588*sc, r.Y+608*sc).
				Close()
			pt.FillPath(&head, s.Hex("#ffc53d"))
		})
	})
}

func brandIconArc(cx, cy, radius, startAngle, endAngle float32) *ui.Path {
	const steps = 12
	var p ui.Path
	p.Cap(ui.RoundCap)
	for i := 0; i <= steps; i++ {
		t := float64(startAngle) + float64(endAngle-startAngle)*float64(i)/steps
		x := cx + radius*float32(math.Cos(t))
		y := cy + radius*float32(math.Sin(t))
		if i == 0 {
			p.MoveTo(x, y)
		} else {
			p.LineTo(x, y)
		}
	}
	return &p
}

func (a *app) mobileUpdateSheetActions(open *ui.Signal[bool], state updateState, perm, inApp bool) {
	p := a.pal
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(2, 0, 0, 0)).Children(func() {
		switch state {
		case updateDownloading, updateInstalling:
			a.mobileUpdateProgressPill(state)
			ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.ButtonBase().Label("后台下载").Style(
					s.Width(0), s.Grow(1), s.Height(36), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Background(p.press)),
				).OnClick(func() {
					open.Set(false)
					a.showToast(c, "已转为后台下载，完成后提醒安装")
				}).Children(func() {
					ui.Text("后台下载").Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.muted))
				})
				if state == updateDownloading {
					ui.Box().Style(s.Width(1), s.Height(14), s.NoShrink(true), s.Background(p.hairline))
					ui.ButtonBase().Label("取消下载").Style(
						s.Width(0), s.Grow(1), s.Height(36), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
						s.Pressed(s.Background(radixRed(p.dark, 3))),
					).OnClick(a.action(a.mobileCancelAPKDownload)).Children(func() {
						ui.Text("取消").Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(radixRed(p.dark, 11)))
					})
				}
			})
			return
		}

		primaryLabel := "前往 GitHub 下载"
		var primaryIcon *ui.SVG
		if inApp {
			switch state {
			case updateReady:
				if perm {
					primaryLabel = "前往开启安装权限"
					primaryIcon = iconShield
				} else {
					primaryLabel = "立即安装"
					primaryIcon = iconCheck
				}
			case updateFailed:
				primaryLabel = "重新下载"
				primaryIcon = iconReload
			default:
				primaryLabel = "立即更新"
			}
		}

		laterLabel := "稍后提醒"
		if state == updateReady {
			laterLabel = "稍后安装"
		}

		pillButton(primaryIcon, primaryLabel, p.accent, p.onAccent).Label(primaryLabel).Style(
			s.Width(s.Fill), s.Height(46), s.Justify(s.Center),
		).OnClick(a.action(func() {
			if !inApp {
				a.mobileOpenReleasePage()
				return
			}
			a.mobileActivateUpdate()
		}))

		if inApp && state == updateFailed {
			ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.ButtonBase().Label(laterLabel).Style(
					s.Width(0), s.Grow(1), s.Height(36), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Background(p.press)),
				).OnClick(a.action(func() {
					a.mobileDismissUpdateSheet(true)
					open.Set(false)
				})).Children(func() {
					ui.Text(laterLabel).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.muted))
				})
				ui.Box().Style(s.Width(1), s.Height(14), s.NoShrink(true), s.Background(p.hairline))
				ui.ButtonBase().Label("浏览器下载").Style(
					s.Width(0), s.Grow(1), s.Height(36), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Background(p.press)),
				).OnClick(a.action(a.mobileOpenReleasePage)).Children(func() {
					ui.Text("浏览器下载").Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.muted))
				})
			})
			return
		}

		ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.ButtonBase().Label(laterLabel).Style(
				s.Width(s.Fill), s.Height(36), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
				s.Pressed(s.Background(p.press)),
			).OnClick(a.action(func() {
				a.mobileDismissUpdateSheet(true)
				open.Set(false)
			})).Children(func() {
				ui.Text(laterLabel).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.muted))
			})
		})
	})
}

// mobileUpdateProgressPill morphs the primary 46dp pill in-place into a calm,
// translucent half-cycle wave progress indicator with zero layout shift.
func (a *app) mobileUpdateProgressPill(state updateState) {
	c := ui.Current()
	p := a.pal
	dark := p.dark
	accent := p.accent
	crest := radixGreen(dark, 11)
	if !dark {
		crest = accent
	}
	pillBg := radixGreen(false, 2)
	pillBorder := accent.Alpha(0.22)
	pillFg := radixGreen(false, 12)
	if dark {
		pillBg = radixGreen(true, 2)
		pillBorder = radixGreen(true, 11).Alpha(0.24)
		pillFg = radixGreen(true, 12)
	}

	pill := ui.Row().Key("mobile-update-progress-pill").Style(
		s.Width(s.Fill), s.Height(46), s.Radius(999), s.Overflow(s.Clip),
		s.Padding(0, 16), s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
		s.Background(pillBg), s.BorderWidth(1), s.BorderColor(pillBorder),
	)

	progress := func() float32 {
		a.viewRevision()
		if state == updateInstalling {
			return 0
		}
		if a.update.total <= 0 || a.update.downloaded <= 0 {
			return 0
		}
		return clamp01(a.update.progress)
	}
	motion := func() bool { return !c.Preferences().ReduceMotion }
	animated := ui.AnimateTo(progress, ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut})

	type drawState struct {
		ratio      float32
		hasBytes   bool
		hasTotal   bool
		motion     bool
		installing bool
	}
	ui.Watch(func() drawState {
		a.viewRevision()
		st := drawState{
			ratio:      progress(),
			hasBytes:   a.update.downloaded > 0,
			hasTotal:   a.update.total > 0,
			motion:     motion(),
			installing: state == updateInstalling,
		}
		if st.motion && st.hasTotal && st.hasBytes {
			st.ratio = animated.Get()
		}
		return st
	}, func(_, _ drawState) { pill.Repaint() })

	pill.Draw(func(pt *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		moving := motion()
		radius := r.H / 2
		hasDeterminate := state == updateDownloading && a.update.total > 0 && a.update.downloaded > 0

		pt.Clip(r, radius, func() {
			if !hasDeterminate {
				if !moving {
					pt.FillGradient(r, ui.LinearGradient{
						Angle: 90,
						Stops: []ui.GradientStop{
							{Color: crest.Alpha(0), At: 0.15},
							{Color: crest.Alpha(0.14), At: 0.5},
							{Color: crest.Alpha(0), At: 0.85},
						},
					}, 0)
					return
				}
				const period = 1400 * time.Millisecond
				phase := float32(pt.Now().Sub(time.Unix(0, 0))%period) / float32(period)
				segW := r.W * 0.52
				x := r.X - segW + phase*(r.W+segW)
				peak := float32(0.20)
				if dark {
					peak = 0.22
				}
				pt.FillGradient(ui.Rect{X: x, Y: r.Y, W: segW, H: r.H}, ui.LinearGradient{
					Angle: 90,
					Stops: []ui.GradientStop{
						{Color: crest.Alpha(0), At: 0},
						{Color: crest.Alpha(peak), At: 0.5},
						{Color: crest.Alpha(0), At: 1},
					},
				}, 0)
				pt.RepaintNext()
				return
			}

			level := progress()
			if moving {
				level = clamp01(animated.Peek())
			}
			if level < 0.01 {
				level = 0.01
			}
			baseX := r.X + r.W*level
			edgeFade := float32(math.Sin(math.Pi * float64(level)))
			ampScale := 0.35 + 0.65*edgeFade

			pBack := float32(0.6)
			pFront := float32(0.3)
			if moving {
				sec := float64(pt.Now().Sub(time.Unix(0, 0))) / float64(time.Second)
				pBack = float32(math.Mod(sec*1.55, 2*math.Pi))
				pFront = float32(math.Mod(sec*2.15, 2*math.Pi))
			}

			// Back translucent slow tide (half-cycle across 46dp pill height)
			backColor := accent.Alpha(0.12)
			if dark {
				backColor = radixGreen(true, 11).Alpha(0.13)
			}
			pt.FillPath(mobileUpdateWavePath(r, baseX+4.5*edgeFade, 2.8*ampScale, 0.062, pBack+1.4), backColor)

			// Front soft translucent wave with subtle horizontal depth gradient
			frontFrom, frontTo := accent.Alpha(0.19), accent.Alpha(0.29)
			if dark {
				frontFrom, frontTo = accent.Alpha(0.24), radixGreen(true, 11).Alpha(0.34)
			}
			pt.FillPathGradient(mobileUpdateWavePath(r, baseX, 2.2*ampScale, 0.068, pFront), ui.LinearGradient{
				Angle: 90,
				From:  frontFrom,
				To:    frontTo,
			})

			// Delicate highlight tracing only the liquid front
			crestStroke := accent.Alpha(0.26)
			if dark {
				crestStroke = radixGreen(true, 12).Alpha(0.28)
			}
			pt.StrokePath(mobileUpdateWaveCrestPath(r, baseX, 2.2*ampScale, 0.068, pFront), 1.25, crestStroke)
		})

		if moving && hasDeterminate {
			pt.RepaintNext()
		}
	})

	pill.Children(func() {
		ui.Text(func() string {
			a.viewRevision()
			if state == updateInstalling {
				return "正在准备安装…"
			}
			if a.update.downloaded <= 0 {
				return "正在连接…"
			}
			if a.update.total > 0 {
				pct := mobileUpdatePercent(a.update.downloaded, a.update.total, a.update.progress)
				return fmt.Sprintf("正在下载 · %d%%", pct)
			}
			return "正在下载"
		}).Style(s.FontSize(14.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(pillFg), s.SingleLine(true))
		ui.Show(func() bool {
			a.viewRevision()
			return state == updateDownloading && a.update.downloaded > 0
		}, func() {
			ui.Text(func() string {
				a.viewRevision()
				return mobileUpdateSizePair(a.update.downloaded, a.update.total)
			}).Style(s.FontSize(12), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(pillFg.Alpha(0.72)), s.SingleLine(true))
		})
	})
}

func mobileUpdateWavePath(r ui.Rect, baseX, amp, freq, phase float32) *ui.Path {
	var path ui.Path
	path.MoveTo(r.X, r.Y)
	const step = float32(1.5)
	for y := float32(0); y < r.H; y += step {
		x := baseX + amp*float32(math.Sin(float64(y*freq+phase)))
		path.LineTo(x, r.Y+y)
	}
	xEnd := baseX + amp*float32(math.Sin(float64(r.H*freq+phase)))
	path.LineTo(xEnd, r.Y+r.H)
	path.LineTo(r.X, r.Y+r.H)
	path.Close()
	return &path
}

func mobileUpdateWaveCrestPath(r ui.Rect, baseX, amp, freq, phase float32) *ui.Path {
	var path ui.Path
	const step = float32(1.5)
	for y := float32(0); y < r.H; y += step {
		x := baseX + amp*float32(math.Sin(float64(y*freq+phase)))
		if y == 0 {
			path.MoveTo(x, r.Y)
		} else {
			path.LineTo(x, r.Y+y)
		}
	}
	xEnd := baseX + amp*float32(math.Sin(float64(r.H*freq+phase)))
	path.LineTo(xEnd, r.Y+r.H)
	return &path
}

func mobileUpdatePercent(downloaded, total int64, progress float32) int {
	if total <= 0 || downloaded <= 0 {
		return 0
	}
	if downloaded >= total {
		return 100
	}
	return min(99, int(progress*100+0.5))
}

func mobileUpdateSizePair(downloaded, total int64) string {
	if downloaded <= 0 {
		return ""
	}
	if total <= 0 {
		return formatMobileUpdateBytes(downloaded)
	}
	const mb = 1 << 20
	if downloaded >= mb && total >= mb {
		return fmt.Sprintf("%.1f / %.1f MB", float64(downloaded)/float64(mb), float64(total)/float64(mb))
	}
	return fmt.Sprintf("%s / %s", formatMobileUpdateBytes(downloaded), formatMobileUpdateBytes(total))
}

func mobileUpdateProgressText(downloaded, total int64, progress float32) string {
	if downloaded <= 0 {
		return "连接中…"
	}
	if total > 0 {
		pct := mobileUpdatePercent(downloaded, total, progress)
		return fmt.Sprintf("%s / %s · %d%%", formatMobileUpdateBytes(downloaded), formatMobileUpdateBytes(total), pct)
	}
	return formatMobileUpdateBytes(downloaded)
}
