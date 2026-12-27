package app

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobilePlaylistEditorDialog() {
	c := ui.Current()
	d := &a.playlistEditor
	open := ui.NewSignal(d.open)
	ui.Watch(func() bool { a.viewRevision(); return d.open }, func(on, _ bool) {
		if open.Peek() != on {
			open.Set(on)
		}
	})
	ui.Watch(open.Get, func(on, prev bool) {
		if !on && prev && d.open {
			if !a.requestClosePlaylistEditor() {
				open.Set(true)
			}
		}
	})

	ui.DialogBase(open, func(back, panel ui.Element) {
		p := a.pal
		back.Style(s.Background(radixInk.Alpha(0.45)), s.Justify(s.End), s.Dynamic(func() s.Attr {
			if c.Preferences().ReduceMotion {
				return s.Attr{}
			}
			return s.Of(
				s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Opacity: true}),
			)
		}))
		panel.Key("mobile-playlist-editor").Style(
			s.Width(s.Fill), s.Background(p.bg), s.Radius(24, 24, 0, 0), s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				base := s.Of(
					s.MaxHeight(c.Size().Get().Height*0.88),
					s.Padding(0, 0, 8+c.SafeArea().Get().Bottom, 0),
				)
				if c.Preferences().ReduceMotion {
					return base
				}
				return s.Of(
					base,
					s.Enter(s.Y(90)), s.Exit(s.Y(90)),
					ui.Animate(&ui.Transition{Animation: playerSpring, ExitDuration: 160 * time.Millisecond, Pose: true}),
				)
			}),
		)
		panel.OverlayShortcut(0, ui.KeyBack, func() { a.requestClosePlaylistEditor() })

		nameSig := ui.NewSignal(d.name)
		descSig := ui.NewSignal(d.desc)
		ui.Watch(func() string { a.viewRevision(); return d.name }, func(next, _ string) {
			if nameSig.Peek() != next {
				nameSig.Set(next)
			}
		})
		ui.Watch(func() string { a.viewRevision(); return d.desc }, func(next, _ string) {
			if descSig.Peek() != next {
				descSig.Set(next)
			}
		})

		// Top grab indicator + sticky action bar
		ui.Box().Style(s.Width(s.Fill), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(42), s.Height(4), s.Radius(2), s.Background(p.hairline))
		})
		ui.Row().Style(
			s.Width(s.Fill), s.Height(48), s.Padding(0, 16), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline), s.NoShrink(true),
		).Children(func() {
			ui.ButtonBase().Label("取消").
				Disabled(func() bool { a.viewRevision(); return d.saving }).
				OnClick(func() { a.requestClosePlaylistEditor() }).
				Style(s.MinWidth(60), s.Height(40), s.Padding(0, 4), s.Align(s.Center), s.Justify(s.Start), s.TextColor(p.muted)).
				Children(func() {
					ui.Text("取消").Style(s.FontSize(15), s.FontWeight(500))
				})
			ui.Text("编辑歌单").Style(
				s.Grow(1), s.FontSize(16.5), s.FontWeight(700), s.TextColor(p.text), s.TextAlign(s.Center),
			)
			ui.ButtonBase().Key("mobile-playlist-edit-save").Label("保存").
				Disabled(func() bool { a.viewRevision(); return !a.playlistEditorCanSave() }).
				OnClick(a.action(a.submitPlaylistEditor)).
				Style(
					s.MinWidth(60), s.Height(36), s.Padding(0, 14), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Background(p.accent), s.TextColor(p.onAccent), s.Disabled(s.Opacity(0.4)),
				).Children(func() {
				ui.Text(func() string {
					a.viewRevision()
					if d.saving {
						return "保存中…"
					}
					return "保存"
				}).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true))
			})
		})

		// Inline discard bar or status/error strip
		ui.Show(func() bool {
			a.viewRevision()
			return d.confirmDiscard || d.errorMsg != "" || (d.saving && d.savePhase != "")
		}, func() {
			ui.DynamicOn(func() bool { a.viewRevision(); return d.confirmDiscard }, func(confirm bool) {
				if confirm {
					ui.Row().Style(
						s.Width(s.Fill), s.Padding(10, 16), s.Align(s.Center), s.Gap(8),
						s.Background(radixSage(p.dark, 3)), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline),
					).Children(func() {
						ui.Text("有未保存的修改").Style(s.Grow(1), s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.text))
						pillButton(nil, "继续编辑", p.bg, p.text).Style(s.Height(34), s.Padding(0, 12)).OnClick(a.action(func() {
							d.confirmDiscard = false
						}))
						pillButton(nil, "放弃修改", radixRed(p.dark, 3), radixRed(p.dark, 11)).
							Style(s.Height(34), s.Padding(0, 12), s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6))).
							OnClick(a.action(a.closePlaylistEditor))
					})
					return
				}
				ui.Box().Style(
					s.Width(s.Fill), s.Padding(8, 16),
					s.Background(func() s.Color {
						a.viewRevision()
						if d.errorMsg != "" {
							return radixRed(p.dark, 3)
						}
						return radixSage(p.dark, 3)
					}),
				).Children(func() {
					ui.Text(func() string {
						a.viewRevision()
						if d.errorMsg != "" {
							return d.errorMsg
						}
						return d.savePhase
					}).Style(s.FontSize(12.5), s.TextColor(func() s.Color {
						a.viewRevision()
						if d.errorMsg != "" {
							return radixRed(p.dark, 11)
						}
						return p.muted
					}), s.LineHeight(1.4))
				})
			})
		})

		// Scrollable form body
		ui.ScrollView().Key("mobile-playlist-editor-scroll").Scrollbars(false).Style(
			s.Grow(1), s.MinHeight(0), s.Padding(18, 18, 24, 18),
		).Children(func() {
			ui.Column().Style(s.Gap(18)).Children(func() {
				ui.Show(func() bool { a.viewRevision(); return d.detailErr != "" }, func() {
					a.playlistEditorErrorBanner(p, func() string { a.viewRevision(); return d.detailErr }, "重试加载歌单信息", func() {
						a.loadPlaylistEditorDetail(d.gen, d.uid, d.playlistID)
					})
				})

				// Centered cover picker
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					a.playlistEditorCoverField(p, 112, 16)
				})

				// Title input
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("歌单名称").Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(p.text))
						ui.Text(func() string {
							n := utf8.RuneCountInString(strings.TrimSpace(nameSig.Get()))
							return fmt.Sprintf("%d / %d", n, qqmusic.MaxPlaylistNameRunes)
						}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(func() s.Color {
							a.viewRevision()
							if playlistEditorNameError(nameSig.Get()) != "" && (d.nameTouched || utf8.RuneCountInString(strings.TrimSpace(nameSig.Get())) > qqmusic.MaxPlaylistNameRunes) {
								return radixRed(p.dark, 11)
							}
							return p.faint
						}))
					})
					ui.TextInput(nameSig).Placeholder("输入歌单名称").
						Key("mobile-playlist-edit-name").Label("歌单名称").
						Disabled(func() bool { a.viewRevision(); return d.saving }).
						OnChange(func() {
							d.name = nameSig.Peek()
							d.nameTouched = true
							d.errorMsg = ""
							d.confirmDiscard = false
							a.refreshView()
						}).
						Style(s.FontSize(15), s.Width(s.Fill), s.MinHeight(44))
					ui.Show(func() bool {
						a.viewRevision()
						return playlistEditorNameError(nameSig.Get()) != "" && (d.nameTouched || utf8.RuneCountInString(strings.TrimSpace(nameSig.Get())) > qqmusic.MaxPlaylistNameRunes)
					}, func() {
						ui.Text(func() string { return playlistEditorNameError(nameSig.Get()) }).
							Style(s.FontSize(12), s.TextColor(radixRed(p.dark, 11)))
					})
				})

				// Description input
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("歌单简介").Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(p.text))
						ui.Text(func() string {
							n := utf8.RuneCountInString(descSig.Get())
							return fmt.Sprintf("%d / %d", n, qqmusic.MaxPlaylistDescRunes)
						}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(func() s.Color {
							if playlistEditorDescError(descSig.Get()) != "" {
								return radixRed(p.dark, 11)
							}
							return p.faint
						}))
					})
					ui.TextArea(descSig).
						Placeholder("介绍一下这个歌单的氛围、主题或故事…").
						Lines(3, 5).
						ReadOnly(func() bool { a.viewRevision(); return d.saving }).
						Key("mobile-playlist-edit-desc").Label("歌单简介").
						OnChange(func() {
							d.desc = descSig.Peek()
							d.descTouched = true
							d.errorMsg = ""
							d.confirmDiscard = false
							a.refreshView()
						}).
						Style(s.FontSize(14.5), s.Width(s.Fill), s.MaxHeight(140))
				})

				// Categorized tags (touch-friendly height)
				a.playlistEditorTagsSection(p, true)
			})
		})
	})
}
