package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobileOpenFMChoices() {
	if a.profile == nil {
		a.openLogin()
		return
	}
	a.loadFMScenes()
	a.fmSheetOpen = true
}

func (a *app) mobileFMChoicesSheet() {
	open := a.viewToggle(&a.fmSheetOpen)
	a.mobileBottomSheet(open, func() {
		p := a.pal
		ui.Column().Key("mobile-fm-sheet").Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
			a.mobileFMSheetHeader(open)
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.hairline))
			ui.ScrollView().Key("mobile-fm-scroll").Scrollbars(false).Style(
				s.Width(s.Fill), s.Shrink(1), s.MinHeight(0), s.Padding(16, 20, 20, 20),
			).Children(func() {
				a.mobileFMChoices(func(scene qqmusic.FMScene) {
					a.chooseFMWith(scene, func() { open.Set(false) })
				})
			})
		})
	})
}

func (a *app) mobileFMSheetHeader(open *ui.Signal[bool]) {
	p := a.pal
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 20, 14, 20), s.Gap(12), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text("切换电台").Style(s.FontSize(20), s.FontWeight(750), s.LetterSpacing(-0.3), s.TextColor(p.text), s.SingleLine(true))
			ui.Show(func() bool {
				a.viewRevision()
				_, active := a.fmActiveScene()
				_, pending := a.fmPendingScene()
				return active || pending
			}, func() {
				ui.Text(func() string {
					a.viewRevision()
					if pending, ok := a.fmPendingScene(); ok {
						return "正在调频 · " + pending.Name
					}
					if active, ok := a.fmActiveScene(); ok {
						return "正在收听 · " + active.Name
					}
					return ""
				}).Style(
					s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…"),
					s.TextColor(radixGreen(p.dark, 11)),
				)
			})
		})
		ui.Show(func() bool {
			a.viewRevision()
			_, ok := a.fmActiveScene()
			return ok
		}, func() {
			b := ui.ButtonBase().Key("mobile-fm-exit").Label("退出电台").Style(
				s.Height(34), s.Padding(0, 12, 0, 10), s.Gap(5), s.Radius(999), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(radixSage(p.dark, 3)), s.TextColor(p.text),
				s.Pressed(s.Scale(0.95), s.Background(radixSage(p.dark, 4))),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).OnClick(a.playbackAction(func() {
				open.Set(false)
				a.exitRadio()
			}))
			b.Children(func() {
				ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(p.muted))
				ui.Text("退出电台").Style(s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true))
			})
		})
	})
}

func (a *app) mobileFMChoices(choose func(qqmusic.FMScene)) {
	c := ui.Current()
	type key struct {
		loading bool
		scenes  *qqmusic.FMSceneList
		dark    bool
		cols    int
	}
	ui.DynamicOn(func() key {
		a.viewRevision()
		cols := 3
		if c.Size().Get().Width < 360 {
			cols = 2
		}
		return key{a.fmLoading, a.fmScenes, a.pal.dark, cols}
	}, func(st key) {
		if st.loading && st.scenes == nil {
			a.mobileFMSkeleton(st.cols)
			return
		}
		if st.scenes == nil {
			a.mobileFMRetry(choose)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(20), s.NoShrink(true)).Children(func() {
			for _, group := range st.scenes.Groups {
				if len(group.Scenes) == 0 {
					continue
				}
				a.mobileFMGroupSection(group, st.cols, choose)
			}
		})
	})
}

func (a *app) mobileFMSkeleton(cols int) {
	sh := a.pageShimmer()
	ui.Column().Key("mobile-fm-skeleton").Style(s.Width(s.Fill), s.Gap(20), s.NoShrink(true)).Children(func() {
		for g, count := range []int{3, 6, 6} {
			rowCols := min(cols, count)
			ui.Column().Key(g).Style(s.Gap(10)).Children(func() {
				sh.text(13, 1.3).Style(s.Width(64))
				ui.Box().Style(s.Columns(s.Repeat(rowCols, s.Fr(1))), s.Gap(8)).Children(func() {
					for i := range count {
						sh.bone(12).Key(i).Style(s.Height(44))
					}
				})
			})
		}
	})
}

func (a *app) mobileFMRetry(choose func(qqmusic.FMScene)) {
	p := a.pal
	ui.Column().Key("mobile-fm-retry").Style(
		s.Width(s.Fill), s.Padding(24, 16), s.Gap(12), s.Radius(16),
		s.Align(s.Center), s.Background(radixSage(p.dark, 2)),
	).Children(func() {
		ui.Text("电台模式加载失败").Style(s.FontSize(14.5), s.FontWeight(650), s.TextColor(p.text))
		ui.Text("请检查网络连接后重试").Style(s.FontSize(12.5), s.TextColor(p.muted))
		ui.Row().Style(s.Gap(10), s.Margin(4, 0, 0, 0)).Children(func() {
			ui.Show(func() bool {
				a.viewRevision()
				active, ok := a.fmActiveScene()
				return !ok || active.Mode != qqmusic.FMDefault
			}, func() {
				a.mobileFMSceneCell(fmScene(""), choose)
			})
			pillButton(iconReload, "重新加载", radixGreen(p.dark, 3), radixGreen(p.dark, 11)).
				Label("重新加载电台模式").Style(s.Height(40), s.Padding(0, 16)).
				OnClick(a.playbackAction(a.loadFMScenes))
		})
	})
}

func (a *app) mobileFMGroupSection(group qqmusic.FMGroup, maxCols int, choose func(qqmusic.FMScene)) {
	p := a.pal
	cols := min(maxCols, len(group.Scenes))
	ui.Column().Key("mobile-group-"+group.Title).Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text(group.Title).Style(s.FontSize(13), s.FontWeight(650), s.TextColor(p.muted))
		ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(8)).Children(func() {
			for _, scene := range group.Scenes {
				a.mobileFMSceneCell(scene, choose)
			}
		})
	})
}

func (a *app) mobileFMSceneCell(scene qqmusic.FMScene, choose func(qqmusic.FMScene)) {
	p := a.pal
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	baseBg := radixSage(p.dark, 2)
	if p.dark {
		baseBg = radixSage(true, 3)
	}
	activeBg := radixGreen(p.dark, 9)
	pendingBg := radixGreen(p.dark, 3)

	b := ui.ButtonBase().Key(scene.Mode).Label(scene.Name).Style(
		s.Height(44), s.Padding(0, 10), s.Gap(6),
		s.Align(s.Center), s.Radius(12),
		s.Background(func() s.Color {
			switch st := status.Get(); {
			case st.current():
				return activeBg
			case st == fmSceneTuning:
				return pendingBg
			default:
				return baseBg
			}
		}),
		s.TextColor(func() s.Color {
			switch st := status.Get(); {
			case st.current():
				return white
			case st == fmSceneTuning:
				return radixGreen(p.dark, 11)
			default:
				return p.text
			}
		}),
		s.Pressed(s.Scale(0.96)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(a.playbackAction(func() { choose(scene) }))

	b.Children(func() {
		ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.DynamicOn(status.Get, func(st fmSceneState) {
				switch st {
				case fmSceneIdle:
					ui.Icon(kubaiLine(fmIconName(scene))).Style(s.Width(16), s.Height(16))
				case fmScenePlaying:
					a.fmMiniBars(white)
				case fmSceneBuffering:
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(white.Alpha(0.8)))
				case fmScenePaused:
					ui.Icon(iconPause).Style(s.Width(12), s.Height(12))
				case fmSceneTuning:
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(radixGreen(p.dark, 9)))
				}
			})
		})
		ui.Text(scene.Name).Style(
			s.Grow(1), s.Shrink(1), s.MinWidth(0),
			s.FontSize(13.5), s.SingleLine(true), s.Ellipsis("…"),
			s.Dynamic(func() s.Attr {
				if status.Get().current() {
					return s.FontWeight(650)
				}
				return s.FontWeight(550)
			}),
		)
	})
}
