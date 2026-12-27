package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

const mobileSelectionBarHeight float32 = 58

func (a *app) mobileSelectionBottomInset() float32 {
	return mobileSelectionBarHeight + mobileBottom + 14
}

func (a *app) mobileSelectionCheckbox(checked func() bool) ui.Element {
	p := a.pal
	box := ui.Box().IgnoreInput(true).Style(
		s.Width(20), s.Height(20), s.Radius(999),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.BorderWidth(1.5),
		s.Dynamic(func() s.Attr {
			if checked() {
				return s.Of(s.Background(p.accent), s.BorderColor(p.accent))
			}
			return s.Of(s.Background(s.Transparent), s.BorderColor(p.muted.Alpha(0.55)))
		}),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true}),
	)
	box.Children(func() {
		ui.Show(checked, func() {
			ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.TextColor(p.onAccent))
		})
	})
	return box
}

func (a *app) mobileSelectionTopBar(hero bool) ui.Element {
	c := ui.Current()
	safe := c.SafeArea()
	p := a.pal
	bar := ui.Column().Key("mobile-selection-top-bar").Style(
		s.Width(s.Fill),
		s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, 0, 0) }),
		s.Background(func() s.Color {
			if hero {
				return a.pal.bg.Alpha(0.92)
			}
			return a.pal.bg
		}),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline),
	)
	if hero {
		bar.Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0)).
			Material(glass.Blur{Radius: 16}).
			Draw(func(painter *ui.Painter, r ui.Rect) {
				if painter.Preferences().ReduceTransparency {
					painter.Fill(r, a.pal.bg, 0)
					return
				}
				painter.Fill(r, a.pal.bg.Alpha(0.88), 0)
			})
	}
	bar.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Height(50), s.Padding(0, 10)).Children(func() {
			ui.ButtonBase().Label("取消").FocusRing(false).Style(
				s.Height(44), s.Padding(0, 10), s.Radius(999), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center),
				s.Pressed(s.Background(p.press), s.Scale(0.94)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).OnClick(func() {
				a.exitSelection()
			}).Children(func() {
				ui.Text("取消").Style(s.FontSize(15), s.FontWeight(500), s.TextColor(p.text))
			})
			ui.Dynamic(func() {
				a.selectionRev()
				a.viewRevision()
				count := a.selectionCount()
				ui.Textf("已选 %d 首", count).Style(
					s.Grow(1), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(700),
					s.FontFeatures("tnum"), s.TextColor(p.text), s.SingleLine(true),
				)
			})
			ui.Dynamic(func() {
				a.selectionRev()
				a.viewRevision()
				tracks := a.currentSelectableTracks()
				label := "全选"
				if a.allLoadedSelected(tracks) {
					label = "取消全选"
				}
				ui.ButtonBase().Label(label).Disabled(len(tracks) == 0).FocusRing(false).Style(
					s.Height(44), s.Padding(0, 10), s.Radius(999), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Disabled(s.Opacity(0.4)),
					s.Pressed(s.Background(p.press), s.Scale(0.94)),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
				).OnClick(func() {
					a.toggleSelectAll(a.currentSelectableTracks())
				}).Children(func() {
					ui.Text(label).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.accent), s.SingleLine(true))
				})
			})
		})
	})
	return bar
}

func mobileBatchRemoveShortLabel(kind batchRemoveKind) string {
	switch kind {
	case batchRemoveUnlike:
		return "取消喜欢"
	case batchRemoveDownloaded:
		return "删除"
	default:
		return "移除"
	}
}

func (a *app) mobileSelectionActionButton(label string, icon *ui.SVG, color s.Color, disabled bool, onClick func()) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Label(label).Disabled(disabled).FocusRing(false).Style(
		s.Grow(1), s.Basis(0), s.MinWidth(44), s.Height(s.Fill),
		s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(3),
		s.Radius(18), s.TextColor(color),
		s.Pressed(s.Background(p.press), s.Scale(0.95)),
		s.Disabled(s.Opacity(0.38)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	)
	if onClick != nil {
		b.OnClick(onClick)
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(19), s.Height(19))
		ui.Text(label).Style(s.FontSize(10.5), s.FontWeight(600), s.SingleLine(true))
	})
	return b
}

func (a *app) mobileSelectionActionBar() {
	c := ui.Current()
	safe := c.SafeArea()
	ui.Show(a.selectionActive, func() {
		p := a.pal
		ui.Row().Key("mobile-selection-action-bar").PassThrough(true).Style(
			s.Position(s.Absolute), s.Left(16), s.Right(16),
			s.Bottom(func() float32 { return mobileBottom + safe.Get().Bottom }),
			s.Align(s.Center),
			s.Enter(s.Y(14), s.Opacity(0)), s.Exit(s.Y(14), s.Opacity(0)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond}, Pose: true, Opacity: true}),
		).Children(func() {
			ui.DynamicOn(func() string { a.viewRevision(); return a.settings.mobileGlassStyle() }, func(style string) {
				body := func() {
					ui.Dynamic(func() {
						a.selectionRev()
						a.viewRevision()
						tracks := a.currentSelectableTracks()
						caps := a.batchCapabilitiesFor(tracks)
						a.mobileSelectionActionButton("下一首", iconPlayNext, p.text, !caps.canPlayNext, func() {
							a.batchPlayNext(tracks)
						})
						if caps.showDownload {
							a.mobileSelectionActionButton("下载", iconDownload, p.text, !caps.canDownload, func() {
								a.batchDownload(tracks)
							})
						}
						if caps.showAddToPl {
							a.mobileSelectionActionButton("加歌单", iconPlaylistAdd, p.text, !caps.canAddToPl, func() {
								if a.profile == nil {
									a.openLogin()
									return
								}
								a.openMobileBatchPlaylistSheet(tracks)
							})
						}
						if caps.showLike {
							a.mobileSelectionActionButton(caps.likeLabel, iconHeart, p.text, !caps.canLike, func() {
								a.batchToggleLike(tracks)
							})
						}
						if caps.showRemove {
							a.mobileSelectionActionButton(mobileBatchRemoveShortLabel(caps.remove.kind), iconTrash, radixRed(p.dark, 11), !caps.canRemove, func() {
								a.requestBatchRemove(tracks)
							})
						}
					})
				}
				radius := mobileSelectionBarHeight / 2
				if style == mobileGlassLiquid {
					bar := ui.Row().Style(
						s.Width(s.Fill), s.Height(mobileSelectionBarHeight), s.Padding(4, 6),
						s.Align(s.Center), s.Justify(s.Center), s.Radius(radius),
						s.BorderWidth(1), s.BorderColor(mobileLiquidBorder(p.dark)),
					)
					bar.Material(glass.Glass{Interactive: true}).Children(body)
					return
				}
				bar := a.mobileGlass(p.dark, radius, s.Padding(4, 6), body)
				bar.Style(s.Width(s.Fill), s.Height(mobileSelectionBarHeight))
			})
		})
	})
}

func (a *app) openMobileBatchPlaylistSheet(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	if len(sel) == 0 {
		return
	}
	if a.mobileBatchPlSheet == nil {
		a.mobileBatchPlSheet = ui.NewSignal(false)
	}
	a.mobileBatchPlTracks = sel
	a.mobileBatchPlSheet.Set(true)
}

func (a *app) mobileBatchPlaylistSheet() {
	if a.mobileBatchPlSheet == nil {
		a.mobileBatchPlSheet = ui.NewSignal(false)
	}
	open := a.mobileBatchPlSheet
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.mobileBatchPlTracks = nil
		}
	})
	a.mobileBottomSheet(open, func() {
		p := a.pal
		tracks := a.mobileBatchPlTracks
		var excludeID int64
		if a.route.page == pagePlaylist {
			excludeID = a.route.id
		}
		ui.Column().Style(s.Gap(4), s.Padding(4, 0, 10, 0), s.Margin(0, 20), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline)).Children(func() {
			ui.Text("添加到歌单").Style(s.FontSize(18), s.FontWeight(700), s.TextColor(p.text))
			ui.Textf("已选 %d 首歌曲", len(tracks)).Style(s.FontSize(12.5), s.FontFeatures("tnum"), s.TextColor(p.muted))
		})
		ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Scroll), s.Shrink(1), s.MinHeight(0)).Children(func() {
			a.mobileSheetAction(iconPlus, "新建歌单…", false, func() {
				open.Set(false)
				a.batchNewPlaylist(tracks)
			})
			targets := a.ownedPlaylistTargets(excludeID)
			if len(targets) > 0 {
				ui.Box().Style(s.Width(s.Fill), s.Padding(4, 20), s.NoShrink(true)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.hairline))
				})
			}
			for _, pl := range targets {
				plID := pl.ID
				a.mobileSheetAction(iconQueue, pl.Name, false, func() {
					open.Set(false)
					a.batchAddToPlaylist(plID, tracks)
				})
			}
		})
	})
}

func (a *app) mobileBatchConfirmSheet() {
	st := &a.selection
	st.ensure()
	ui.Watch(st.confirm.Get, func(on, _ bool) {
		if !on && (st.confirmSpec.kind != batchRemoveNone || len(st.confirmTracks) > 0) {
			st.confirmSpec = batchRemoveSpec{}
			st.confirmTracks = nil
		}
	})
	a.mobileBottomSheet(st.confirm, func() {
		spec := st.confirmSpec
		if spec.kind == batchRemoveNone {
			return
		}
		p := a.pal
		ui.Column().Key("mobile-batch-confirm").Style(s.Width(s.Fill), s.Padding(8, 20, 8, 20), s.Gap(8)).Children(func() {
			ui.Text(spec.title).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(p.text))
			ui.Text(spec.message).Style(s.FontSize(14), s.TextColor(p.muted), s.LineHeight(1.5))
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Margin(18, 0, 0, 0)).Children(func() {
				pillButton(nil, "取消", radixSage(p.dark, 3), p.text).Style(
					s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
				).OnClick(func() {
					a.closeBatchConfirm()
				})
				pillButton(nil, spec.confirm, radixRed(p.dark, 3), radixRed(p.dark, 11)).Style(
					s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
					s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6)),
					s.Pressed(s.Background(radixRed(p.dark, 4))),
				).OnClick(func() {
					a.confirmBatchRemove()
				})
			})
		})
	})
}
