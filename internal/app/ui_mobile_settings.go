package app

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

const (
	mobileCardPadding = 16
	mobileCardBorder  = 1
)

var (
	mobileSelectTrigger = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 130 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
		Pose:      true,
	})
	mobileSelectChevron = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
		Pose:      true,
	})
	mobileSelectPopup = ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut},
		ExitDuration: 130 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Flip:         true,
		Pose:         true,
		Opacity:      true,
	})
	mobileSelectItem = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
		Pose:      true,
	})
)

// Only the trailing control handles taps. Leave the label and gutter free for scrolling.
func mobileSettingRow(p palette, label string, trailing func()) {
	mobileSettingRowText(p, label, func() string { return label }, trailing)
}

func mobileSettingRowText(p palette, key string, label func() string, trailing func()) {
	ui.Row().Key(key).Style(s.Height(56), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.NoShrink(true), s.Grow(1), s.FontSize(15), s.FontWeight(500), s.TextColor(p.text))
		trailing()
	})
}

func mobileSettingRowDesc(p palette, label, desc string, trailing func()) {
	ui.Row().Key(label).Style(s.MinHeight(64), s.Padding(10, 0), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(label).Style(s.FontSize(15), s.FontWeight(500), s.TextColor(p.text))
			if desc != "" {
				ui.Text(desc).Style(s.FontSize(12.5), s.TextColor(p.muted), s.LineHeight(1.35))
			}
		})
		trailing()
	})
}

func (a *app) mobileEnterSettings() {
	a.ensureMembership()
}

func (a *app) mobileSelect(label string, options []string, index int, choose func(int)) ui.Element {
	p := a.pal
	var trigger ui.Element
	mobileSettingRow(p, label, func() {
		selected := ui.NewSignal(options[index])
		open := ui.NewSignal(false)
		sel := ui.SelectBaseOpen(selected, open)
		// Anchor the menu at the card edge while keeping the chevron inset.
		const inset = mobileCardPadding + mobileCardBorder
		trigger = sel.Trigger.Label("选择"+label).Value(selected).Style(
			s.Height(48), s.MinWidth(0), s.Shrink(1), s.Direction(s.Horizontal),
			s.Align(s.Center), s.Gap(6), s.Padding(0, inset, 0, 6), s.Margin(0, -inset, 0, 0),
			s.Radius(12), s.TextColor(p.muted),
			s.Pressed(s.Background(p.press), s.Scale(0.975)),
			mobileSelectTrigger,
		).Children(func() {
			ui.Text(selected).Style(s.FontSize(14), s.FontWeight(400), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…"))
			ui.Icon(iconDown).Style(
				s.Width(16), s.Height(16), s.NoShrink(true),
				s.Rotate(func() float32 {
					if open.Get() {
						return 180
					}
					return 0
				}),
				mobileSelectChevron,
			)
		})
		sel.Popup(func(panel ui.Element) {
			width := max(float32(160), settingSelectPopupWidth(options, 0)+22)
			panel.OverlayShortcut(0, ui.KeyBack, func() { open.Set(false) }).Style(
				s.Width(width), s.MinWidth(0), s.Origin(1, 0),
				s.Enter(s.Y(-8), s.Scale(0.96), s.Opacity(0)),
				mobileSelectPopup,
			)
			const height = 48
			scroll := ui.NewScrollState()
			for i, v := range options {
				if v == selected.Peek() {
					scroll.ScrollTo(0, float32(max(0, i-2)*height))
					break
				}
			}
			// SelectBase retires the layer's children separately. Keep the
			// surface intact through its exit so its contents and shadow
			// settle back into the trigger together.
			surface := ui.Column().TrackScroll(scroll).Style(
				s.Width(s.Fill), s.MaxHeight(6*height), s.Shrink(1), s.MinHeight(0), s.Overflow(s.Scroll),
				s.Padding(7), s.Radius(20), s.Background(mobileSettingsSurface(p)),
				s.BorderWidth(1), s.BorderColor(p.hairline),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 24, Color: radixInk.Alpha(.14)}),
				s.Origin(1, 0),
				s.Exit(s.Y(-4), s.Scale(0.975), s.Opacity(0)),
				mobileSelectPopup,
			)
			surface.Children(func() {
				for _, v := range options {
					sel.Item(v).Label(v).FocusRing(false).Style(
						s.Direction(s.Horizontal), s.Height(height), s.NoShrink(true), s.Align(s.Center),
						s.Padding(0, 12), s.Gap(8), s.Radius(13),
						s.Pressed(s.Background(p.press), s.Scale(0.985)),
						mobileSelectItem,
					).Children(func() {
						ui.Text(v).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(15), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(p.text))
						if v == selected.Peek() {
							ui.Icon(iconCheck).Style(s.Width(18), s.Height(18), s.TextColor(radixGreen(p.dark, 11)))
						}
					})
				}
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.End})
		trigger.OnChange(func() {
			for i, v := range options {
				if selected.Peek() == v {
					choose(i)
					return
				}
			}
		})
	})
	return trigger
}

func mobileSettingsSurface(p palette) s.Color {
	if p.dark {
		return radixSage(true, 3)
	}
	return radixPaper
}

func (a *app) mobileSettings() {
	p, cfg := a.pal, &a.settings
	safe := ui.Current().SafeArea()
	state := a.pageState().scroll
	a.setPageScroll(state)
	confirmClear := ui.NewSignal(false)
	ui.DialogBase(confirmClear, func(backdrop, panel ui.Element) {
		closeDialog := func() { confirmClear.Set(false) }
		backdrop.Style(s.Background(radixInk.Alpha(.35)))
		styleDialogPanel(panel.Key("clear-cache"), p, 22)
		panel.OverlayShortcut(0, ui.KeyBack, closeDialog).Style(s.Width(300), s.Padding(26, 20, 20, 20), s.Align(s.Center))
		ui.Text("清除歌曲缓存？").Style(s.FontSize(18), s.FontWeight(700))
		ui.Text(a.cacheUsage()+"，不影响歌单与收藏").Style(s.FontSize(14), s.TextColor(p.muted), s.TextAlign(s.Center))
		ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			pillButton(nil, "取消", radixSage(p.dark, 3), p.text).Style(s.Width(0), s.Grow(1), s.Height(42), s.Justify(s.Center)).AutoFocus().OnClick(closeDialog)
			pillButton(nil, "确认清除", radixRed(p.dark, 3), radixRed(p.dark, 11)).Style(s.Width(0), s.Grow(1), s.Height(42), s.Justify(s.Center), s.Pressed(s.Background(radixRed(p.dark, 4)))).OnClick(a.action(func() { closeDialog(); a.clearCache() }))
		})
	})
	group := func(title string, body func()) {
		cardStyle := s.Of(s.Radius(22), s.Padding(0, mobileCardPadding), s.Background(mobileSettingsSurface(p)), s.BorderWidth(mobileCardBorder), s.BorderColor(p.hairline))
		titleColor := p.muted
		if !p.dark {
			cardStyle = s.Of(s.Padding(0, mobileCardPadding), mobileFloatingCardStyle(false, 20))
			titleColor = p.faint
		}
		ui.Column().Key(title).Style(s.Gap(8)).Children(func() {
			ui.Text(title).Style(s.Margin(0, 16), s.FontSize(13.5), s.FontWeight(600), s.TextColor(titleColor))
			ui.Column().Style(cardStyle).Dividers(s.Rule{Width: 1, Color: p.hairline}).Children(body)
		})
	}
	save := func() { cfg.save(); a.redraw() }
	choice := func(label, current string, options []struct{ id, label string }, set func(string)) {
		names := make([]string, len(options))
		at := 0
		for i, o := range options {
			names[i] = o.label
			if o.id == current {
				at = i
			}
		}
		a.mobileSelect(label, names, at, func(i int) { set(options[i].id); save() })
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.ScrollView().Key("mobile-settings").TrackScroll(state).Scrollbars(false).Style(s.Grow(1), s.MinHeight(0), s.Padding(func() s.Edges {
			a.viewRevision()
			in := safe.Get()
			return s.Pad(28+in.Top, 19, a.mobileBottomInset()+in.Bottom, 19)
		}), s.Gap(16)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Height(40), s.Margin(0, 0, 1, 0), s.Gap(10)).Children(func() {
				a.mobileHeaderAction(iconBack, "返回", a.back)
				ui.Text("设置").Style(s.FontSize(27), s.FontWeight(750), s.LetterSpacing(-0.5), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			})
			group("账号", func() {
				ui.DynamicOn(func() *qqmusic.Profile { a.viewRevision(); return a.profile }, func(profile *qqmusic.Profile) {
					ui.Row().Style(s.MinHeight(64), s.Padding(10, 0), s.Align(s.Center), s.Gap(10)).Children(func() {
						if profile == nil {
							ui.Text("QQ 音乐").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(15), s.FontWeight(500), s.TextColor(p.text))
							ui.ButtonBase().Label("登录").Style(s.Height(48), s.MinWidth(48), s.NoShrink(true), s.Padding(0, 8), s.Margin(0, -8, 0, 0), s.Align(s.Center), s.Justify(s.Center), s.Radius(12), s.Pressed(s.Background(p.press))).OnClick(a.action(a.openLogin)).Children(func() {
								ui.Text("登录").Style(s.FontSize(15), s.FontWeight(500), s.TextColor(radixGreen(p.dark, 11)))
							})
							return
						}
						a.avatar(profile.AvatarURL, 36, p.press)
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Start), s.Gap(4)).Children(func() {
							ui.Text(a.profileName()).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(15), s.FontWeight(500), s.TextColor(p.text))
							ui.DynamicOn(a.membershipRevision, func(uint64) {
								a.membershipMetaLine()
							})
						})
						ui.ButtonBase().Label("退出登录").Style(s.Height(48), s.MinWidth(48), s.NoShrink(true), s.Padding(0, 8), s.Margin(0, -8, 0, 0), s.Align(s.Center), s.Justify(s.Center), s.Radius(12), s.Pressed(s.Background(p.press))).OnClick(a.action(func() { a.signOutOpen = true })).Children(func() {
							ui.Text("退出登录").Style(s.FontSize(15), s.FontWeight(500), s.TextColor(radixRed(p.dark, 11)))
						})
					})
				})
			})
			group("外观", func() {
				modes := []string{"system", "light", "dark"}
				at := 0
				for i, id := range modes {
					if cfg.Appearance == id {
						at = i
					}
				}
				a.mobileSelect("主题模式", []string{"跟随系统", "浅色", "深色"}, at, func(i int) { cfg.Appearance = modes[i]; a.changed() })
				choice("底部玻璃", cfg.mobileGlassStyle(), mobileGlassStyles, cfg.setMobileGlassStyle)
				mobileSettingRow(p, "播放页动态背景", func() {
					flow := ui.NewSignal(cfg.backdropStyle() == backdropFlow)
					ui.SwitchBase(flow).Label("切换播放页动态背景").Style(s.Width(48), s.Height(48), s.Align(s.Center), s.Justify(s.Center)).OnChange(func() {
						if flow.Peek() {
							cfg.setBackdropStyle(backdropFlow)
						} else {
							cfg.setBackdropStyle(backdropStill)
						}
						save()
					}).Children(func() {
						ui.Row().Style(s.Width(48), s.Height(28), s.Padding(2), s.Radius(14), s.Background(radixSage(p.dark, 8)), s.When(flow, s.Background(radixGreen(p.dark, 9))), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true})).Children(func() {
							ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(radixPaper), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true}), s.When(flow, s.X(20)))
						})
					})
				})
				choice("进度条样式", cfg.progressEffect(), progressEffects, cfg.setProgressEffect)
			})
			group("播放与音质", func() {
				levels, selected := qualityOptions(cfg.Quality)
				a.mobileSelect("播放音质", levels, selected, func(i int) { cfg.Quality = qualityLevels[i].level; save() })
				levels, selected = qualityOptions(cfg.downloadQuality())
				a.mobileSelect("下载音质", levels, selected, func(i int) { cfg.DownloadQuality = qualityLevels[i].level; save() })
				choice("音量平衡", cfg.volumeBalance(), volumeBalances, func(id string) { cfg.setVolumeBalance(id); a.pl.RefreshGain() })
				mobileSettingRow(p, "播放操作淡入淡出", func() {
					fade := ui.NewSignal(cfg.PlaybackFade)
					ui.SwitchBase(fade).Label("切换播放操作淡入淡出").Style(s.Width(48), s.Height(48), s.Align(s.Center), s.Justify(s.Center)).OnChange(func() { cfg.PlaybackFade = fade.Peek(); save() }).Children(func() {
						ui.Row().Style(s.Width(48), s.Height(28), s.Padding(2), s.Radius(14), s.Background(radixSage(p.dark, 8)), s.When(fade, s.Background(radixGreen(p.dark, 9))), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true})).Children(func() {
							ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(radixPaper), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true}), s.When(fade, s.X(20)))
						})
					})
				})
				mobileSettingRowDesc(p, "同步播放记录到 QQ 音乐", "用于官方「最近播放」与年度听歌报告", func() {
					report := ui.NewSignal(cfg.reportPlayHistory())
					ui.SwitchBase(report).Label("切换同步播放记录到 QQ 音乐").Style(s.Width(48), s.Height(48), s.Align(s.Center), s.Justify(s.Center)).OnChange(func() {
						v := report.Peek()
						cfg.ReportPlayHistory = &v
						if v {
							a.notePlayHistory()
						} else {
							a.resetPlayHistory()
						}
						save()
					}).Children(func() {
						ui.Row().Style(s.Width(48), s.Height(28), s.Padding(2), s.Radius(14), s.Background(radixSage(p.dark, 8)), s.When(report, s.Background(radixGreen(p.dark, 9))), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true})).Children(func() {
							ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(radixPaper), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true}), s.When(report, s.X(20)))
						})
					})
				})
			})
			group("存储与缓存", func() {
				sizes := make([]string, len(cacheLimits))
				selected := 2
				for i, l := range cacheLimits {
					sizes[i] = l.label
					if l.mb == cfg.CacheMB {
						selected = i
					}
				}
				a.mobileSelect("缓存上限", sizes, selected, func(i int) { cfg.CacheMB = cacheLimits[i].mb; save(); a.applyCacheLimit() }).Disabled(func() bool { a.viewRevision(); return a.cacheMoving })
				if a.pl.Cache != nil {
					mobileSettingRow(p, "歌曲缓存", func() {
						ui.Text(func() string { a.viewRevision(); return a.cacheUsage() }).Style(s.FontSize(14), s.TextColor(p.muted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…"))
						ui.ButtonBase().Label("清除缓存").Disabled(func() bool { a.viewRevision(); return a.cacheMoving || a.cacheUsed <= 0 }).Style(s.Width(48), s.Height(48), s.Align(s.Center), s.Justify(s.Center), s.Radius(12), s.Pressed(s.Background(p.press))).OnClick(func() { confirmClear.Set(true) }).Children(func() {
							ui.Text("清除").Style(s.FontSize(14), s.TextColor(radixRed(p.dark, 11)))
						})
					})
				}
			})
			group("应用与更新", func() {
				a.mobileSettingsUpdateRow(p)
				mobileSettingRow(p, "自动检查更新", func() {
					auto := ui.NewSignal(cfg.autoCheckUpdates())
					ui.SwitchBase(auto).Label("切换自动检查更新").Style(s.Width(48), s.Height(48), s.Align(s.Center), s.Justify(s.Center)).OnChange(func() {
						v := auto.Peek()
						cfg.AutoCheckUpdates = &v
						save()
					}).Children(func() {
						ui.Row().Style(s.Width(48), s.Height(28), s.Padding(2), s.Radius(14), s.Background(radixSage(p.dark, 8)), s.When(auto, s.Background(radixGreen(p.dark, 9))), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true})).Children(func() {
							ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(radixPaper), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true}), s.When(auto, s.X(20)))
						})
					})
				})
				mobileSettingRow(p, "问题反馈", func() {
					ui.ButtonBase().Label("打开问题反馈").Style(
						s.Height(48), s.NoShrink(true), s.Padding(0, 8), s.Margin(0, -8, 0, 0),
						s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Radius(12),
						s.Pressed(s.Background(p.press), s.Scale(0.975)),
					).OnClick(func() {
						ui.Current().OpenURL("https://github.com/Amamiya23/Lilt/issues")
					}).Children(func() {
						ui.Text("GitHub").Style(s.FontSize(14), s.FontWeight(400), s.TextColor(p.muted), s.SingleLine(true))
						ui.Icon(iconArrowUpRight).Style(s.Width(15), s.Height(15), s.TextColor(p.muted), s.Opacity(0.8))
					})
				})
			})
		})
		a.mobileStatusScrim(state)
	})
}

func (a *app) mobileSettingsUpdateRow(p palette) {
	ui.Row().Key("update").Style(s.MinHeight(68), s.Padding(12, 0), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3), s.Align(s.Start)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(7), s.MinWidth(0)).Children(func() {
				ui.Text("软件更新").Style(s.FontSize(15), s.FontWeight(500), s.TextColor(p.text), s.SingleLine(true))
				ui.Show(func() bool {
					a.viewRevision()
					return a.update.state != updateIdle && a.update.release != nil
				}, func() {
					badgeBg := func() s.Color {
						a.viewRevision()
						if a.update.state == updateFailed {
							return radixRed(p.dark, 3)
						}
						return radixGreen(p.dark, 3)
					}
					badgeFg := func() s.Color {
						a.viewRevision()
						if a.update.state == updateFailed {
							return radixRed(p.dark, 11)
						}
						return radixGreen(p.dark, 11)
					}
					ui.Box().Style(s.Padding(2, 7), s.Radius(999), s.Background(badgeBg)).Children(func() {
						ui.Text(func() string {
							a.viewRevision()
							if a.update.release == nil {
								return ""
							}
							return updateVersion(a.update.release.Version)
						}).Style(s.FontSize(11.5), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(badgeFg), s.SingleLine(true))
					})
				})
			})
			ui.Text(func() string { a.viewRevision(); return mobileUpdateSubtitle(a) }).Style(
				s.Width(s.Fill), s.FontSize(12.5), s.FontFeatures("tnum"), s.TextColor(p.muted),
				s.SingleLine(true), s.Ellipsis("…"),
			)
		})
		ui.ButtonBase().Label(func() string { a.viewRevision(); return mobileUpdateAction(a) }).Disabled(func() bool {
			a.viewRevision()
			return a.update.checking && a.update.state == updateIdle
		}).Style(
			s.Height(32), s.MinWidth(60), s.NoShrink(true), s.Padding(0, 13),
			s.Align(s.Center), s.Justify(s.Center), s.Radius(999),
			s.Dynamic(func() s.Attr {
				a.viewRevision()
				switch a.update.state {
				case updateAvailable, updateDownloading, updateInstalling:
					return s.Of(s.Background(radixGreen(p.dark, 3)), s.BorderWidth(1), s.BorderColor(radixGreen(p.dark, 6)))
				case updateReady:
					return s.Of(s.Background(radixGreen(p.dark, 9)), s.BorderWidth(1), s.BorderColor(s.Transparent))
				case updateFailed:
					return s.Of(s.Background(radixRed(p.dark, 3)), s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6)))
				default:
					bg := radixSage(false, 3)
					if p.dark {
						bg = radixSage(true, 4)
					}
					return s.Of(s.Background(bg), s.BorderWidth(1), s.BorderColor(p.hairline))
				}
			}),
			s.Disabled(s.Opacity(0.55)),
			s.Pressed(s.Background(p.press), s.Scale(0.96)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		).OnClick(a.action(a.mobileUpdateActionClick)).Children(func() {
			ui.Text(func() string { a.viewRevision(); return mobileUpdateAction(a) }).Style(
				s.FontSize(13), s.FontWeight(600), s.FontFeatures("tnum"), s.SingleLine(true),
				s.TextColor(func() s.Color {
					a.viewRevision()
					switch a.update.state {
					case updateReady:
						return radixPaper
					case updateFailed:
						return radixRed(p.dark, 11)
					case updateAvailable, updateDownloading, updateInstalling:
						return radixGreen(p.dark, 11)
					default:
						return p.text
					}
				}),
			)
		})
	})
}

func mobileUpdateSubtitle(a *app) string {
	switch a.update.state {
	case updateAvailable:
		return "发现新版本，点击查看更新内容"
	case updateDownloading:
		if a.update.total > 0 {
			return "正在下载 " + mobileUpdateProgressText(a.update.downloaded, a.update.total, a.update.progress)
		}
		return "正在下载安装包…"
	case updateInstalling:
		return "正在准备安装更新…"
	case updateReady:
		if a.update.needsInstallPermission {
			return "已下载，需开启安装未知应用权限"
		}
		return "安装包已就绪，点击立即安装"
	case updateFailed:
		if a.update.errorText != "" {
			return a.update.errorText
		}
		return "下载失败，点击重试"
	}
	if a.update.checking {
		return "正在检查新版本…"
	}
	return "当前版本 " + updateVersion(mobileUpdateVersion())
}

func mobileUpdateAction(a *app) string {
	switch a.update.state {
	case updateAvailable:
		return "查看"
	case updateDownloading:
		if a.update.total > 0 {
			return fmt.Sprintf("%d%%", min(99, int(a.update.progress*100+0.5)))
		}
		return "下载中"
	case updateInstalling:
		return "准备中"
	case updateReady:
		if a.update.needsInstallPermission {
			return "去授权"
		}
		return "安装"
	case updateFailed:
		return "重试"
	}
	if a.update.checking {
		return "检查中"
	}
	return "检查更新"
}

func (a *app) mobileUpdateActionClick() {
	switch a.update.state {
	case updateIdle:
		a.checkForUpdates(true)
	default:
		a.mobileOpenUpdateSheet()
	}
}
