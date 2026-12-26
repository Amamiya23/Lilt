package app

import (
	"fmt"
	"strings"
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

		badgeIcon := iconUpdate
		badgeBg := radixGreen(p.dark, 3)
		badgeBorder := radixGreen(p.dark, 6)
		badgeFg := radixGreen(p.dark, 11)
		heading := "发现新版本"
		switch k.state {
		case updateDownloading:
			badgeIcon = iconDownload
			heading = "正在下载更新"
		case updateInstalling:
			badgeIcon = iconDownload
			heading = "正在准备安装"
		case updateReady:
			if k.perm {
				badgeIcon = iconShield
				heading = "需要安装权限"
			} else {
				badgeIcon = iconCheck
				heading = "安装包已就绪"
			}
		case updateFailed:
			badgeIcon = iconInfo
			badgeBg = radixRed(p.dark, 3)
			badgeBorder = radixRed(p.dark, 6)
			badgeFg = radixRed(p.dark, 11)
			heading = "下载遇到问题"
		}

		var metaParts []string
		if !rel.Date.IsZero() {
			metaParts = append(metaParts, rel.Date.Format("2006-01-02"))
		}
		if k.inApp && rel.Size > 0 {
			metaParts = append(metaParts, formatMobileUpdateBytes(rel.Size))
		}
		meta := strings.Join(metaParts, " · ")

		ui.Column().Key("mobile-update-sheet").Style(s.Width(s.Fill), s.Gap(14), s.Padding(4, 20, 8, 20)).Children(func() {
			// Header: icon badge + title + version transition pill
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(13), s.MinWidth(0)).Children(func() {
				ui.Box().Style(
					s.Width(48), s.Height(48), s.Radius(15), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(badgeBg), s.BorderWidth(1), s.BorderColor(badgeBorder),
				).Children(func() {
					ui.Icon(badgeIcon).Style(s.Width(22), s.Height(22), s.TextColor(badgeFg))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(5), s.Align(s.Start)).Children(func() {
					ui.Text(heading).Style(s.FontSize(19), s.FontWeight(750), s.LetterSpacing(-0.3), s.TextColor(p.text), s.SingleLine(true))
					ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MinWidth(0)).Children(func() {
						ui.Text(currentVer).Style(s.FontSize(12.5), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(p.muted), s.SingleLine(true))
						ui.Text("→").Style(s.FontSize(12), s.TextColor(p.faint), s.SingleLine(true))
						ui.Box().Style(
							s.Padding(2, 8), s.Radius(999),
							s.Background(radixGreen(p.dark, 3)), s.BorderWidth(1), s.BorderColor(radixGreen(p.dark, 6)),
						).Children(func() {
							ui.Text(targetVer).Style(s.FontSize(12), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(radixGreen(p.dark, 11)), s.SingleLine(true))
						})
						if meta != "" {
							ui.Text(meta).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
						}
					})
				})
			})

			// Release notes card
			notesSurface := radixSage(p.dark, 3)
			if !p.dark {
				notesSurface = radixSage(false, 2)
			}
			items := mobileUpdateNotesItems(rel.Notes)
			ui.Column().Style(
				s.Width(s.Fill), s.Radius(16), s.Padding(14, 15), s.Gap(10),
				s.Background(notesSurface), s.BorderWidth(1), s.BorderColor(p.hairline),
			).Children(func() {
				ui.Text("更新内容").Style(s.FontSize(12.5), s.FontWeight(650), s.TextColor(p.muted))
				ui.ScrollView().Key("mobile-update-notes").Scrollbars(false).Style(s.Width(s.Fill), s.MaxHeight(192), s.MinHeight(0), s.Gap(8)).Children(func() {
					for i, item := range items {
						ui.Row().Key(i).Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(9), s.MinWidth(0)).Children(func() {
							ui.Box().Style(
								s.Width(5), s.Height(5), s.Radius(999), s.NoShrink(true),
								s.Margin(8, 0, 0, 0), s.Background(radixGreen(p.dark, 9)),
							)
							ui.Text(item).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(14), s.LineHeight(1.5), s.TextColor(p.text))
						})
					}
				})
			})

			// Live status area
			switch {
			case k.state == updateDownloading:
				a.mobileUpdateProgressCard()
			case k.state == updateReady && k.perm:
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(12, 14), s.Radius(14), s.Gap(10), s.Align(s.Start),
					s.Background(radixGreen(p.dark, 2)), s.BorderWidth(1), s.BorderColor(radixGreen(p.dark, 6)),
				).Children(func() {
					ui.Icon(iconShield).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Margin(1, 0, 0, 0), s.TextColor(radixGreen(p.dark, 11)))
					ui.Text("系统需要授权「安装未知应用」才能安装更新，开启后返回 Lilt 即可继续。").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(13), s.LineHeight(1.45), s.TextColor(p.text))
				})
			case k.errText != "":
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(12, 14), s.Radius(14), s.Gap(10), s.Align(s.Start),
					s.Background(radixRed(p.dark, 3)), s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6)),
				).Children(func() {
					ui.Icon(iconInfo).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Margin(1, 0, 0, 0), s.TextColor(radixRed(p.dark, 11)))
					ui.Text(k.errText).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(13), s.LineHeight(1.45), s.TextColor(radixRed(p.dark, 11)))
				})
			case !k.inApp && mobileUpdateOS() == "ios":
				ui.Text("iOS 端请前往 GitHub 发布页获取最新安装包").Style(s.Width(s.Fill), s.FontSize(12.5), s.TextAlign(s.Center), s.TextColor(p.muted))
			}

			// Action footer
			a.mobileUpdateSheetActions(open, k.state, k.perm, k.inApp, rel)
		})
	})
}

func (a *app) mobileUpdateProgressCard() {
	c := ui.Current()
	p := a.pal
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12, 14), s.Radius(14), s.Gap(9),
		s.Background(radixGreen(p.dark, 2)), s.BorderWidth(1), s.BorderColor(radixGreen(p.dark, 5)),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text("正在下载安装包").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
			ui.Text(func() string {
				a.viewRevision()
				return mobileUpdateProgressText(a.update.downloaded, a.update.total, a.update.progress)
			}).Style(s.FontSize(12.5), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(radixGreen(p.dark, 11)), s.SingleLine(true))
		})
		bar := ui.Box().Style(
			s.Width(s.Fill), s.Height(6), s.Radius(999),
			s.Background(radixSage(p.dark, 4)), s.Overflow(s.Clip),
		)
		progress := func() float32 {
			a.viewRevision()
			if a.update.total <= 0 {
				return 0
			}
			return clamp01(a.update.progress)
		}
		motion := func() bool { return !c.Preferences().ReduceMotion }
		animated := ui.AnimateTo(progress, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
		type barState struct {
			ratio    float32
			hasTotal bool
			motion   bool
		}
		ui.Watch(func() barState {
			a.viewRevision()
			st := barState{ratio: progress(), hasTotal: a.update.total > 0, motion: motion()}
			if st.motion && st.hasTotal {
				st.ratio = animated.Get()
			}
			return st
		}, func(_, _ barState) { bar.Repaint() })
		accent := p.accent
		bar.Draw(func(pt *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			hasTotal := a.update.total > 0
			moving := motion()
			pt.Clip(r, r.H/2, func() {
				if !hasTotal {
					if !moving {
						pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * 0.36, H: r.H}, accent, r.H/2)
						return
					}
					const period = 1300 * time.Millisecond
					phase := float32(pt.Now().Sub(time.Unix(0, 0))%period) / float32(period)
					segW := r.W * 0.38
					x := r.X - segW + phase*(r.W+segW)
					pt.Fill(ui.Rect{X: x, Y: r.Y, W: segW, H: r.H}, accent, r.H/2)
					pt.RepaintNext()
					return
				}
				level := progress()
				if moving {
					level = clamp01(animated.Peek())
				}
				if level <= 0.005 {
					return
				}
				pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(r.H, r.W*level), H: r.H}, accent, r.H/2)
			})
		})
	})
}

func (a *app) mobileUpdateSheetActions(open *ui.Signal[bool], state updateState, perm, inApp bool, rel *updateRelease) {
	p := a.pal
	if state == updateDownloading {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			pillButton(nil, "后台下载", radixSage(p.dark, 3), p.text).Label("后台下载").Style(
				s.Width(s.Fill), s.Height(46), s.Justify(s.Center),
				s.BorderWidth(1), s.BorderColor(p.hairline),
			).OnClick(func() { open.Set(false) })
			ui.ButtonBase().Label("取消下载").Style(
				s.Width(s.Fill), s.Height(40), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
				s.Pressed(s.Background(radixRed(p.dark, 3))),
			).OnClick(a.action(a.mobileCancelAPKDownload)).Children(func() {
				ui.Text("取消下载").Style(s.FontSize(14), s.FontWeight(500), s.TextColor(radixRed(p.dark, 11)))
			})
		})
		return
	}

	primaryLabel := "前往 GitHub 下载"
	primaryIcon := iconDownload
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
			primaryLabel = "立即下载更新"
			if rel.Size > 0 {
				primaryLabel = "立即下载 · " + formatMobileUpdateBytes(rel.Size)
			}
			primaryIcon = iconDownload
		}
	}

	laterLabel := "稍后提醒"
	if state == updateReady {
		laterLabel = "稍后安装"
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		pillButton(primaryIcon, primaryLabel, p.accent, p.onAccent).Label(primaryLabel).Style(
			s.Width(s.Fill), s.Height(48), s.Justify(s.Center),
		).OnClick(a.action(func() {
			if !inApp {
				a.mobileOpenReleasePage()
				return
			}
			a.mobileActivateUpdate()
		}))
		if inApp {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.ButtonBase().Label(laterLabel).Style(
					s.Width(0), s.Grow(1), s.Height(42), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Background(p.press)),
				).OnClick(a.action(func() {
					a.mobileDismissUpdateSheet(true)
					open.Set(false)
				})).Children(func() {
					ui.Text(laterLabel).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(p.muted))
				})
				ui.ButtonBase().Label("浏览器打开").Style(
					s.Width(0), s.Grow(1), s.Height(42), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Background(p.press)),
				).OnClick(a.action(a.mobileOpenReleasePage)).Children(func() {
					ui.Text("浏览器打开").Style(s.FontSize(14), s.FontWeight(500), s.TextColor(p.muted))
				})
			})
		} else {
			ui.ButtonBase().Label(laterLabel).Style(
				s.Width(s.Fill), s.Height(42), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
				s.Pressed(s.Background(p.press)),
			).OnClick(a.action(func() {
				a.mobileDismissUpdateSheet(true)
				open.Set(false)
			})).Children(func() {
				ui.Text(laterLabel).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(p.muted))
			})
		}
	})
}

func mobileUpdateProgressText(downloaded, total int64, progress float32) string {
	if total > 0 {
		pct := min(99, int(progress*100+0.5))
		if downloaded >= total {
			pct = 100
		}
		return fmt.Sprintf("%s / %s · %d%%", formatMobileUpdateBytes(downloaded), formatMobileUpdateBytes(total), pct)
	}
	if downloaded > 0 {
		return formatMobileUpdateBytes(downloaded)
	}
	return "连接中…"
}
