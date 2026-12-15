package app

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var cachedFontFamilies = sync.OnceValue(ui.FontFamilies)

func settingSwitch(value *bool) ui.Element {
	on := ui.NewSignal(*value)
	return ui.Switch(on, "").FocusRingColor(paletteFor(ui.Current().Theme()).accent).OnChange(func() { *value = on.Peek() })
}

// openSettings uses a separate window on macOS and the main navigation elsewhere.
func (a *app) openSettings() {
	if runtime.GOOS != "darwin" {
		a.showMain()
		if a.route.page == pageSettings {
			a.measureCache()
			a.refreshAudioDevices()
		}
		a.switchRoot(route{page: pageSettings})
		a.redraw()
		return
	}
	if a.settingsWin != nil {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		a.measureCache()
		return
	}
	a.measureCache()
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           "设置",
		Width:           560,
		Height:          720,
		MinWidth:        480,
		MinHeight:       420,
		StateKey:        "settings",
		DisableMaximize: true,
		DisableMinimize: true,
		AutoHideMenuBar: true,
		BackgroundColor: "light-dark(" + radixSageLight[1] + ", " + radixSageDark[1] + ")",
		Content:         ui.View(a.settingsView),
	})
	a.settingsWin.OnClosed(func() {
		a.settingsWin = nil
		a.refreshView()
		a.syncDock()
	})
	a.refreshView()
	a.syncDock()
}

// changed applies the settings everywhere and keeps them.
func (a *app) changed() {
	a.settings.save()
	a.applyAppearance()
	if a.notch != nil {
		a.notch.setEnabled(a.settings.Notch)
	}
	a.redraw()
}

func (a *app) settingsView() {
	c := ui.Current()
	c.SetThemes(applyAppTheme(ui.LightTheme()), applyAppTheme(ui.DarkTheme()))
	c.Root().Style(mygostyle.Background(func() mygostyle.Color { return paletteFor(c.Theme()).sidebar }))
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if a.settingsWin != nil {
			a.settingsWin.Close()
		}
	})
	ui.ScrollView().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(24, 28, 32, 28), mygostyle.Gap(8)).Children(func() {
		ui.DynamicOn(func() bool { return c.Theme().Dark }, a.settingsContent)
	})
	ui.Watch(a.viewRevision, func(_, _ uint64) {
		if a.update.settingsToast != "" {
			c.Toast(a.update.settingsToast)
			a.update.settingsToast = ""
		}
	})
	placeToastViewport(func() bool { return false }, func() (float32, float32) { return 0, c.Theme().Space(6) })
	a.cacheMigrationOverlay(false)
	ui.DynamicOn(func() bool { return c.Theme().Dark }, a.exclusiveConfirmDialog)
}

func (a *app) exclusiveConfirmDialog(dark bool) {
	open := a.viewToggle(&a.confirmExclusive)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		p := paletteForDark(dark)
		backdrop.Style(mygostyle.Background(radixInk.Alpha(0.35)))
		stylePlaylistDialog(panel.Key("exclusive-confirm"), p, 10)
		note := radixAmber(dark, 11)
		ui.Text("开启 WASAPI 独占模式").Style(mygostyle.FontSize(17), mygostyle.FontWeight(700))
		ui.RichText(func() {
			ui.Text("开启后音频会绕过系统混音器直接输出到设备，播放期间同一设备上的其他软件将暂时没有声音。\n\n同时会跳过应用内音量、音量平衡与淡入淡出，")
			ui.Text("按 100% 音量输出（部分设备下系统音量滑块也会失效）").Style(mygostyle.FontWeight(600), mygostyle.TextColor(note))
			ui.Text("，开启前请先")
			ui.Text("留意或调小耳机/音箱音量").Style(mygostyle.FontWeight(600), mygostyle.TextColor(note))
			ui.Text("。")
		}).Style(mygostyle.FontSize(13), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.5))
		ui.Row().Style(mygostyle.Gap(10), mygostyle.Justify(mygostyle.End), mygostyle.Margin(8, 0, 0, 0)).Children(func() {
			pillButton(nil, "取消", p.hover.Over(p.bg), p.text).OnClick(func() { open.Set(false) })
			pillButton(nil, "确认开启", p.accent, p.onAccent).OnClick(a.action(func() {
				a.confirmExclusive = false
				a.settings.ExclusiveAudio = true
				applyAudioOutput(a.settings.AudioDevice, true)
				a.pl.RefreshGain()
				a.settings.save()
				a.redraw()
			}))
		})
	})
}

// settingsPage shares the settings controls with the macOS window.
func (a *app) settingsPage() {
	c := ui.Current()
	top, bottom := a.insets()
	scroll := a.pageState().scroll
	a.setPageScroll(scroll)
	ui.ScrollView().Key("settings-page").Ref(&a.settingsPane).TrackScroll(scroll).
		Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(func() mygostyle.Color {
			return paletteFor(c.Theme()).sidebar
		}), mygostyle.Padding(top+pageGap, pagePad, bottom+48, pagePad)).
		ScrollbarInsets(mygostyle.Pad(top, 0, bottom, 0)).Children(func() {
		ui.Row().Style(mygostyle.Justify(mygostyle.Center)).Children(func() {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MaxWidth(760), mygostyle.Gap(8)).Children(func() {
				a.heading("设置", "")
				ui.DynamicOn(func() bool { return c.Theme().Dark }, a.settingsContent)
			})
		})
	})
}

func (a *app) settingsContent(dark bool) {
	c := ui.Current()
	p := paletteForDark(dark)
	s := &a.settings

	group := func(title string, rows func()) {
		ui.Text(title).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(p.muted), mygostyle.Margin(14, 4, 4, 4))
		ui.Column().Style(settingCardStyle(p)).Children(func() {
			ui.Column().Dividers(mygostyle.Rule{Width: 1, Color: settingDividerColor(dark)}).Children(rows)
		})
	}
	row := func(label, desc string, control func()) {
		ui.Row().Style(mygostyle.Padding(12, 0), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center), mygostyle.MinHeight(48)).Children(func() {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(3)).Children(func() {
				ui.Text(label).Style(mygostyle.FontSize(13.5), mygostyle.FontWeight(500))
				if desc != "" {
					ui.Text(desc).Style(mygostyle.FontSize(12), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.4))
				}
			})
			control()
		})
	}

	group("通用", func() {
		row("外观", "", func() {
			modes := []string{"system", "light", "dark"}
			i := 0
			for k, m := range modes {
				if m == s.Appearance {
					i = k
				}
			}
			settingSegmentsSlide(&i, &a.appearanceSlide, func() {
				s.Appearance = modes[i]
				a.changed()
			}, "跟随系统", "浅色", "深色")
		})
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			row("侧边栏材质", "", func() {
				modes := []string{"acrylic", "mica", "solid"}
				labels := []string{"亚克力", "Mica", "纯色"}
				if runtime.GOOS == "darwin" {
					modes = []string{"sidebar", "solid"}
					labels = []string{"系统材质", "纯色"}
				}
				i := 0
				for k, mode := range modes {
					if mode == s.SidebarMaterial {
						i = k
					}
				}
				settingSegments(&i, func() {
					s.SidebarMaterial = modes[i]
					if a.win != nil {
						a.win.SetVibrancy(s.sidebarVibrancy())
					}
					s.save()
					a.redraw()
				}, labels...)
			})
		}

		if a.canHideOnClose() {
			hideLabel := "关闭主窗口时最小化到托盘"
			switch runtime.GOOS {
			case "darwin":
				hideLabel = "关闭主窗口时保持后台运行"
			case "linux":
				hideLabel = "关闭主窗口时隐藏到托盘"
			}
			row(hideLabel, "", func() {
				hideOnClose := !s.QuitOnClose
				settingSwitch(&hideOnClose).Key("hide-on-close").Label(hideLabel).OnChange(func() {
					s.QuitOnClose = !hideOnClose
					s.save()
				})
			})
			// Only on macOS: elsewhere the icon is always in the notification
			// area.
			if runtime.GOOS == "darwin" {
				row("应用图标", "", func() {
					labels := make([]string, len(appIcons))
					chosen := appIcons[0].label
					for i, ic := range appIcons {
						labels[i] = ic.label
						if ic.id == s.AppIcon {
							chosen = ic.label
						}
					}
					settingSelect(&chosen, labels).Key("app-icon").Label("应用图标").OnChange(func() {
						for _, ic := range appIcons {
							if ic.label == chosen {
								s.AppIcon = ic.id
							}
						}
						a.changed()
						a.changeAppIcon()
					})
				})
			}
		}
	})

	// Only on macOS, the one with a notch player.
	if a.notch != nil {
		group("刘海播放器", func() {
			row("显示刘海播放器", "悬停刘海展开迷你播放器", func() {
				settingSwitch(&s.Notch).Key("notch").Label("显示刘海播放器").OnChange(func() {
					a.changed()
				})
			})
			row("播放时显示实时活动", "在刘海两侧显示封面与波形", func() {
				settingSwitch(&s.NotchActivity).Key("activity").Label("播放时显示实时活动").Disabled(func() bool {
					a.viewRevision()
					return !s.Notch
				}).OnChange(func() {
					a.changed()
				})
			})
			row("在无刘海的屏幕上常驻显示", "关闭后移至顶部中央唤出", func() {
				settingSwitch(&s.NotchVirtual).Key("virtual").Label("在无刘海的屏幕上常驻显示").Disabled(func() bool {
					a.viewRevision()
					return !s.Notch
				}).OnChange(func() {
					a.changed()
				})
			})
		})
	}

	group("播放与音质", func() {
		if runtime.GOOS == "windows" {
			if !a.audioDevicesLoaded {
				a.refreshAudioDevices()
			}
			row("输出设备", "插拔或切换设备时自动刷新", func() {
				ui.DynamicOn(func() string {
					a.viewRevision()
					return a.audioDevicesKey + "\x00" + s.AudioDevice
				}, func(string) {
					const defaultDeviceLabel = "跟随系统默认"
					type deviceOption struct {
						id, label string
					}
					devs := a.audioDevices
					options := make([]deviceOption, 1, len(devs)+2)
					options[0] = deviceOption{id: "", label: defaultDeviceLabel}
					usedLabels := map[string]int{defaultDeviceLabel: 1}
					chosen := defaultDeviceLabel
					found := s.AudioDevice == ""
					for _, d := range devs {
						label := d.Name
						if n := usedLabels[label]; n > 0 {
							usedLabels[label] = n + 1
							label = fmt.Sprintf("%s (%d)", label, n+1)
						} else {
							usedLabels[label] = 1
						}
						options = append(options, deviceOption{id: d.ID, label: label})
						if d.ID == s.AudioDevice {
							chosen, found = label, true
						}
					}
					if !found {
						missing := "已选设备（当前未连接）"
						options = append(options, deviceOption{id: s.AudioDevice, label: missing})
						chosen = missing
					}
					labels := make([]string, len(options))
					for i, opt := range options {
						labels[i] = opt.label
					}
					settingSelect(&chosen, labels).Key("audio-device").Label("选择输出设备").OnChange(func() {
						for _, opt := range options {
							if opt.label == chosen {
								s.AudioDevice = opt.id
								break
							}
						}
						applyAudioOutput(s.AudioDevice, s.ExclusiveAudio)
						s.save()
						a.redraw()
					})
				})
			})
			ui.Row().Style(mygostyle.Padding(12, 0), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center), mygostyle.MinHeight(48)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(3)).Children(func() {
					ui.Text("WASAPI 独占模式").Style(mygostyle.FontSize(13.5), mygostyle.FontWeight(500))
					ui.Text(func() string {
						a.viewRevision()
						if s.ExclusiveAudio {
							if err := audioOutputErr(); err != nil {
								return "独占打开失败：" + err.Error()
							}
							if st := audioOutputStatus(); st.Rate > 0 && st.Exclusive {
								return fmt.Sprintf("正在独占输出：%d Hz / %d-bit PCM（软件音量已锁定 100%%）", st.Rate, st.Bits)
							}
							return "已开启，播放时绕过系统混音器直接输出（软件音量锁定 100%）"
						}
						return "绕过系统混音器与重采样直接输出（播放期间其他软件无声）"
					}).Style(mygostyle.FontSize(12), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.4))
				})
				on := ui.NewSignal(s.ExclusiveAudio)
				ui.Watch(func() bool {
					a.viewRevision()
					return s.ExclusiveAudio
				}, func(now, _ bool) {
					on.Set(now)
				})
				ui.Switch(on, "").FocusRingColor(p.accent).Key("exclusive-audio").Label("切换 WASAPI 独占模式").OnChange(func() {
					want := on.Peek()
					if want == s.ExclusiveAudio {
						return
					}
					if want {
						on.Set(false)
						a.confirmExclusive = true
						a.redraw()
						return
					}
					s.ExclusiveAudio = false
					applyAudioOutput(s.AudioDevice, false)
					a.pl.RefreshGain()
					s.save()
					a.redraw()
				})
			})
		}
		row("音质", "下一首生效", func() {
			labels := make([]string, len(qualityLevels))
			chosen := qualityLevels[1].label
			for i, q := range qualityLevels {
				labels[i] = q.label
				if q.level == s.Quality {
					chosen = q.label
				}
			}
			settingSelect(&chosen, labels).Key("quality").Label("选择音质").OnChange(func() {
				for _, q := range qualityLevels {
					if q.label == chosen {
						s.Quality = q.level
					}
				}
				s.save()
				a.redraw()
			})
		})
		row("音量平衡", "", func() {
			labels := make([]string, len(volumeBalances))
			chosen := volumeBalances[2].label
			for i, balance := range volumeBalances {
				labels[i] = balance.label
				if balance.id == s.volumeBalance() {
					chosen = balance.label
				}
			}
			settingSelect(&chosen, labels).Key("volume-balance").Label("选择音量平衡").Disabled(func() bool {
				a.viewRevision()
				return runtime.GOOS == "windows" && s.ExclusiveAudio
			}).OnChange(func() {
				for _, balance := range volumeBalances {
					if balance.label == chosen {
						s.setVolumeBalance(balance.id)
					}
				}
				a.pl.RefreshGain()
				s.save()
				a.redraw()
			})
		})
		row("播放操作淡入淡出", "", func() {
			settingSwitch(&s.PlaybackFade).Key("playback-fade").Label("切换播放操作淡入淡出").Disabled(func() bool {
				a.viewRevision()
				return runtime.GOOS == "windows" && s.ExclusiveAudio
			}).OnChange(func() {
				s.save()
				a.redraw()
			})
		})
		row("进度条特效", "", func() {
			chosen := progressEffects[0].label
			labels := make([]string, len(progressEffects))
			for k, effect := range progressEffects {
				labels[k] = effect.label
				if effect.id == s.progressEffect() {
					chosen = effect.label
				}
			}
			settingSelect(&chosen, labels).Key("progress-effect").Label("选择进度条特效").OnChange(func() {
				for _, effect := range progressEffects {
					if effect.label == chosen {
						s.setProgressEffect(effect.id)
					}
				}
				s.save()
				a.redraw()
			})
		})
	})

	group("歌词", func() {
		row("歌词字体", "", func() {
			const defaultFont = "跟随默认"
			families := cachedFontFamilies()
			labels := make([]string, 1, len(families)+2)
			labels[0] = defaultFont
			chosen := defaultFont
			found := s.LyricsFont == ""
			for _, family := range families {
				labels = append(labels, family.Name)
				if family.Name == s.LyricsFont {
					chosen, found = family.Name, true
				}
			}
			if !found {
				chosen = s.LyricsFont + "（不可用）"
				labels = append(labels, chosen)
			}
			settingSelect(&chosen, labels).Key("lyrics-font").Label("选择歌词字体").OnChange(func() {
				if chosen == defaultFont {
					s.LyricsFont = ""
				} else {
					s.LyricsFont = chosen
				}
				s.save()
				a.redraw()
			})
		})
		if supportsTaskbarLyrics() {
			row("外部歌词", "", func() {
				i := 0
				if s.lyricsMode() == lyricsTaskbar {
					i = 1
				}
				settingSegments(&i, func() {
					mode := lyricsDesktop
					if i == 1 {
						mode = lyricsTaskbar
					}
					a.setLyricsMode(mode)
				}, "桌面歌词", "任务栏歌词")
			})
		}
		ui.Show(func() bool {
			a.viewRevision()
			return supportsDesktopLyrics() && s.lyricsMode() == lyricsDesktop
		}, func() {
			row("桌面歌词行数", "双行仅针对中文歌", func() {
				i := 0
				if s.DesktopLyricsDoubleLine {
					i = 1
				}
				settingSegments(&i, func() {
					s.DesktopLyricsDoubleLine = i == 1
					s.save()
					a.redraw()
				}, "单行", "双行")
			})
			row("桌面歌词颜色", "", func() {
				a.desktopLyricsColorControl()
			})
		})
		ui.Show(func() bool {
			a.viewRevision()
			return supportsTaskbarLyrics() && s.lyricsMode() == lyricsTaskbar
		}, func() {
			row("任务栏面板材质", "", func() {
				i := 0
				if s.TaskbarLyricsMaterial == taskbarMaterialWhite {
					i = 1
				}
				settingSegments(&i, func() {
					a.setTaskbarLyricsMaterial([]string{taskbarMaterialAcrylic, taskbarMaterialWhite}[i])
				}, "亚克力", "白色")
			})
			row("任务栏歌词封面", "点击封面可展开播放控制", func() {
				show := s.showTaskbarLyricsCover()
				settingSwitch(&show).Key("taskbar-lyrics-cover").Label("显示任务栏歌词封面").OnChange(func() {
					a.setTaskbarLyricsCover(show)
				})
			})
		})
	})

	group("缓存", func() {
		ui.DynamicOn(func() string { a.viewRevision(); return a.cacheUsage() }, func(usage string) {
			row("缓存上限", usage, func() {
				labels := make([]string, len(cacheLimits))
				chosen := cacheLimits[2].label
				for i, l := range cacheLimits {
					labels[i] = l.label
					if l.mb == s.CacheMB {
						chosen = l.label
					}
				}
				settingSelect(&chosen, labels).Key("cache").Label("选择缓存上限").Disabled(func() bool {
					a.viewRevision()
					return a.cacheMoving
				}).OnChange(func() {
					for _, l := range cacheLimits {
						if l.label == chosen {
							s.CacheMB = l.mb
						}
					}
					s.save()
					a.redraw()
					a.applyCacheLimit()
				})
			})
		})
		a.cacheDirectoryRow()
		row("清除缓存", "", func() {
			settingDangerButton("清除").Key("clear-cache").Disabled(func() bool {
				a.viewRevision()
				return a.cacheMoving || a.cacheUsed <= 0
			}).OnClick(a.action(a.clearCache))
		})
	})

	group("实验性功能", func() {
		row("动态背景", "播放时会增加耗电", func() {
			style := s.backdropStyle()
			chosen := backdropStyles[0].label
			labels := make([]string, len(backdropStyles))
			for i, option := range backdropStyles {
				labels[i] = option.label
				if option.id == style {
					chosen = option.label
				}
			}
			settingSelect(&chosen, labels).Key("backdrop-style").Label("选择动态背景").OnChange(func() {
				for _, option := range backdropStyles {
					if option.label == chosen {
						s.setBackdropStyle(option.id)
					}
				}
				s.save()
				a.redraw()
			})
		})
	})

	group("关于与更新", func() {
		ui.DynamicOn(func() string {
			a.viewRevision()
			switch a.update.state {
			case updateAvailable:
				return "发现新版本 " + updateVersion(a.update.release.Version)
			case updateReady:
				return "新版本已就绪"
			}
			return ""
		}, func(desc string) {
			row("当前版本 "+mygo.App.Version(), desc, func() {
				settingButton("检查更新").Key("check-updates").OnClick(a.action(func() { a.checkForUpdates(true) }))
			})
		})
		ui.DynamicOn(func() time.Time { a.viewRevision(); return s.LastUpdateCheck }, func(check time.Time) {
			last := ""
			if !check.IsZero() {
				last = "上次检查：" + commentTime(check, time.Now())
			}
			row("自动检查更新", last, func() {
				on := s.autoCheckUpdates()
				settingSwitch(&on).Key("update-checks").Label("自动检查更新").OnChange(func() {
					s.AutoCheckUpdates = &on
					s.save()
				})
			})
		})
		row("问题反馈", "", func() {
			settingButton("打开").Key("feedback").Label("打开问题反馈").OnClick(func() {
				c.OpenURL("https://github.com/Amamiya23/Lilt/issues")
			})
		})
	})
}
