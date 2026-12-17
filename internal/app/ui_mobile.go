package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

func (a *app) mobileView() {
	c := ui.Current()
	a.songSheet = ui.NewSignal[*qqmusic.Track](nil)
	mode := ui.NewSignal(0)
	a.collectionTabs = ui.NewAnimated(float32(a.route.tab), segmentMotion)
	ui.Watch(func() route { a.viewRevision(); return a.route }, func(r, _ route) { a.collectionTabs.Jump(float32(r.tab)) })
	ui.Watch(func() bool { a.viewRevision(); return a.pl.Current() != nil }, func(ready, _ bool) {
		if ready {
			go mobileBackdropShader()
		}
	})
	ui.Show(func() bool {
		a.viewRevision()
		return a.npOpenTarget() || len(a.history) > 0 || a.route.page == pageSearch && a.route.query != ""
	}, func() {
		ui.Shortcut(0, ui.KeyBack, func() {
			if a.nowPlaying || len(a.history) > 0 {
				a.back()
			} else {
				a.show(route{page: pageSearch})
			}
		})
	})
	// Keep the page behind the player only while it is actually visible.
	reveal := ui.NewAnimated(b2f(a.npOpenTarget()), playerSpring)
	ui.Watch(a.npOpenTarget, func(open, _ bool) { reveal.Set(b2f(open)) })
	ui.Show(func() bool { return !a.npOpenTarget() || reveal.Get() < 1 }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { a.viewRevision(); return a.pal.bg })).Children(func() {
			a.mobilePageShell().Children(func() {
				ui.DynamicOn(func() bool { a.viewRevision(); return a.route.page == pageSearch }, func(search bool) {
					if search {
						a.phoneSearchField()
					}
				})
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
					// Keep settings controls mounted when playback or cache usage changes.
					ui.DynamicOn(func() bool { a.viewRevision(); return a.route.page == pageSettings }, func(settings bool) {
						if settings {
							ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) {
								a.setPageScroll(nil)
								a.phoneTitle()
								a.mobileSettings()
							})
							return
						}
						ui.Dynamic(func() {
							a.viewRevision()
							c.Size().Get()
							a.setPageScroll(nil)
							switch a.route.page {
							case pageHome:
								a.mobileHome()
							case pageCharts:
								a.mobileCharts()
							case pageLibrary:
								a.mobileLibrary()
							case pageSquare:
								a.mobileSquare()
							case pageSearch:
								a.searchPage()
							default:
								a.phoneTitle()
								a.renderContent()
							}
						})
					})
				})
			})
			ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) { a.phoneDock(mode) })
		})
	})
	ui.Show(func() bool { return a.npOpenTarget() || reveal.Get() > 0 }, func() {
		a.mobilePlayer(mode, reveal)
	})
	a.phoneSheet()
	ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) {
		a.loginDialog()
		a.signOutDialog()
		a.playlistNameDialog()
		a.deletePlaylistDialog()
	})
	ui.Watch(a.viewRevision, func(_, _ uint64) {
		if a.toast != "" {
			c.Toast(a.toast)
			a.toast = ""
		}
	})
	a.toastViewport()
}

// Keep the motion outside the revision-driven page content. Search edits and
// collection filters stay on the same screen, as does a remounted player underlay.
func (a *app) mobilePageShell() ui.Element {
	c := ui.Current()
	type location struct {
		page  pageKind
		depth int
	}
	current := func() location { a.viewRevision(); return location{a.route.page, len(a.history)} }
	mounted := false
	progress := ui.NewAnimated(1, ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut})
	offset := ui.NewSignal(float32(0))
	ui.Watch(current, func(next, prev location) {
		if !mounted {
			mounted = true
			return
		}
		if c.Preferences().ReduceMotion {
			progress.Jump(1)
			return
		}
		duration := 200 * time.Millisecond
		var x float32
		switch {
		case next.depth > prev.depth:
			x, duration = 32, 220*time.Millisecond
		case next.depth < prev.depth:
			x = -22
		case next.depth == 0 && phoneTabIndex(next.page) > phoneTabIndex(prev.page):
			x = 18
		case next.depth == 0 && phoneTabIndex(next.page) < phoneTabIndex(prev.page):
			x = -18
		default:
			return
		}
		offset.Set(x)
		progress.Jump(0)
		progress.Animate(1, ui.Animation{Duration: duration, Ease: ui.EaseOut})
	})
	return ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), ui.LiveOpacity(progress.Get),
		ui.LivePose(func() s.Transform { return s.Transform{X: offset.Get() * (1 - progress.Get())} }))
}

func (a *app) phoneTitle() {
	title := map[pageKind]string{pageSettings: "设置", pageDaily: "每日推荐", pagePlaylist: "歌单", pageArtist: "歌手", pageAlbum: "专辑", pageUser: "个人主页", pagePurchased: "已购音乐", pageSongShelf: "歌曲推荐"}[a.route.page]
	if a.route.page == pagePlaylist && a.isLikedPlaylist(a.route.id) {
		title = "我喜欢"
	}
	ui.Row().Style(s.Align(s.Center), s.Height(50), s.Padding(0, 6)).Children(func() {
		iconButton(iconBack, 21, a.pal.text, "返回").Style(s.Width(44), s.Height(44)).OnClick(a.back)
		ui.Text(title).Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(700))
		ui.Box().Style(s.Width(44))
	})
}

const (
	phoneBarHeight = 58
	phoneBottom    = 10
	phoneBarGap    = 8
)

func (a *app) mobileBottomInset() float32 {
	inset := float32(phoneBarHeight + phoneBottom + 12)
	if a.pl.Current() != nil {
		inset += phoneBarHeight + phoneBarGap
	}
	return inset
}

func (a *app) phoneDock(mode *ui.Signal[int]) {
	ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0)).Children(func() {
		ui.Show(func() bool { a.viewRevision(); return a.pl.Current() != nil }, func() { a.phoneMini(mode) })
		a.phoneNav()
	})
}

func phoneGlass(dark bool, radius float32, margin, padding s.Attr, body func()) {
	fill, rim := radixPaper.Alpha(.78), radixPaper.Alpha(.65)
	shadow := s.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: radixInk.Alpha(.13)}
	if dark {
		fill, rim = radixSage(true, 2).Alpha(.76), radixPaper.Alpha(.14)
		shadow = s.BoxShadow{Y: 10, Blur: 28, Spread: -4, Color: radixInk.Alpha(.42)}
	}
	ui.Row().Style(s.Height(phoneBarHeight), margin, padding, s.Align(s.Center), s.Radius(radius), s.Shadow(shadow)).Material(glass.Blur{Radius: 20}).Children(func() {
		ui.Box().IgnoreInput(true).Style(fullPlaybackLayer(), s.Radius(radius), s.Background(fill), s.BorderWidth(1), s.BorderColor(rim))
		body()
	})
}

var phoneTabs = [...]struct {
	label      string
	icon       *ui.SVG
	activeIcon *ui.SVG
	page       pageKind
}{
	{"首页", iconHome, iconHomeActive, pageHome},
	{"搜索", iconSearch, iconSearchActive, pageSearch},
	{"我的", iconLibrary, iconLibraryActive, pageLibrary},
}

func phoneTabIndex(root pageKind) int {
	for i, tab := range phoneTabs {
		if root == tab.page {
			return i
		}
	}
	return 0
}

func (a *app) phoneNav() {
	c, p := ui.Current(), a.pal
	index := ui.NewMemo(func() int { a.viewRevision(); return phoneTabIndex(a.root().page) })
	slide := ui.NewAnimated(float32(index.Peek()), segmentMotion)
	ui.Watch(index.Get, func(i, _ int) {
		if c.Preferences().ReduceMotion {
			slide.Jump(float32(i))
		} else {
			slide.Set(float32(i))
		}
	})
	phoneGlass(p.dark, 29, s.Margin(0, 18, phoneBottom, 18), s.Padding(5), func() {
		track := ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Stretch))
		track.Children(func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(s.Percent(100.0/3)), s.Radius(24), s.Background(radixGreen(p.dark, 3)), ui.LivePose(func() s.Transform {
				return s.Transform{X: slide.Get() * track.Size().Get().Width / 3}
			}))
			for i, tab := range phoneTabs {
				active := func() bool { return index.Get() == i }
				ui.ButtonBase().Label(tab.label).AccessSelected(active).Style(s.Direction(s.Vertical), s.Grow(1), s.Basis(0), s.Gap(2), s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Scale(.94)), s.TextColor(func() s.Color {
					if active() {
						return radixGreen(p.dark, 11)
					}
					return p.muted
				})).OnClick(func() {
					if tab.page == pageSearch {
						a.openSearch()
					} else {
						a.switchRoot(route{page: tab.page})
					}
				}).Children(func() {
					ui.Icon(func() *ui.SVG {
						if active() {
							return tab.activeIcon
						}
						return tab.icon
					}).Style(s.Width(21), s.Height(21))
					ui.Text(tab.label).Style(s.FontSize(12), s.Dynamic(func() s.Attr {
						if active() {
							return s.FontWeight(600)
						}
						return s.FontWeight(500)
					}))
				})
			}
		})
	})
}

func (a *app) phoneMini(mode *ui.Signal[int]) {
	p := a.pal
	phoneGlass(p.dark, 20, s.Margin(0, 12, phoneBarGap, 12), s.Padding(0, 9), func() {
		area := ui.ButtonBase().Label("正在播放").Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Overflow(s.Clip))
		offset := a.phoneMiniSwipe(area, func() { mode.Set(0); a.setNowPlaying(true) })
		area.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(10), ui.LivePose(func() s.Transform { return s.Transform{X: offset.Get()} }), ui.LiveOpacity(func() float32 { return 1 - .35*clamp01(abs32(offset.Get())/100) })).Children(func() {
				ui.Dynamic(func() {
					a.viewRevision()
					tr := a.pl.Current()
					if tr == nil {
						return
					}
					subtitle := tr.ArtistNames()
					if a.pl.Loading() {
						subtitle = "正在缓冲…"
					} else if err := a.pl.Err(); err != "" {
						subtitle = err
					}
					a.cover(tr.Album.PicURL, 128, 42, 9)
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
						musicText(tr.Name).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Ellipsis("…"))
						musicText(subtitle).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
					})
				})
			})
		})
		button := func(icon *ui.SVG, label string, fn func()) {
			iconButton(icon, 20, p.text, label).Style(s.Width(42), s.Height(42), s.Radius(21), s.Pressed(s.Scale(.94))).OnClick(a.action(fn))
		}
		ui.DynamicOn(func() bool { a.viewRevision(); return a.pl.Playing() }, func(playing bool) {
			if playing {
				button(iconPause, "暂停", a.pl.TogglePlay)
			} else {
				button(iconPlay, "播放", a.pl.TogglePlay)
			}
		})
		button(iconNext, "下一首", a.pl.Next)
		pos := a.playbackPosition()
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(3), s.Height(2.5), s.Radius(2), s.Background(p.muted.Alpha(.16))).Children(func() {
			ui.Box().Style(s.Height(s.Fill), s.Radius(2), s.Background(p.accent), s.Width(func() s.Length {
				a.viewRevision()
				return s.Percent(100 * clamp01(float32(pos.Get())/float32(max(1, a.pl.Duration()))))
			}))
		})
	})
}

func (a *app) phoneMiniSwipe(area ui.Element, tap func()) *ui.Animated {
	c := ui.Current()
	offset := ui.NewAnimated(0, playerSpring)
	var start ui.Point
	var lastMove time.Time
	var dragged bool
	canSwitch := func() bool { return !a.cacheMoving && len(a.pl.Queue()) > 1 }
	settle := func() {
		// Discard the jump velocity when placing the incoming song on the opposite side.
		offset.Stop()
		if c.Preferences().ReduceMotion {
			offset.Jump(0)
		} else {
			offset.Set(0)
		}
	}
	area.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
		dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
		switch ev.Kind {
		case ui.PointerPress:
			start, dragged = ev.Window, false
			offset.Jump(0)
		case ui.PointerMove:
			if !dragged && (abs32(dx) < 8 || abs32(dx) <= abs32(dy)) {
				return
			}
			dragged = true
			limit := float32(64)
			if !canSwitch() {
				limit = 0
			}
			offset.Jump(ui.Rubberband(dx, -limit, limit, 96))
			lastMove = c.Now()
		case ui.PointerRelease:
			if !dragged {
				return
			}
			v := float32(0)
			if c.Now().Sub(lastMove) < 80*time.Millisecond {
				v = offset.Velocity()
			}
			if canSwitch() {
				switch {
				case dx < -48 || dx < -12 && v < -420:
					a.pl.Next()
					offset.Jump(64)
				case dx > 48 || dx > 12 && v > 420:
					a.pl.Prev()
					offset.Jump(-64)
				}
			}
			settle()
		case ui.PointerCancel:
			if dragged {
				settle()
			}
		}
	}).OnClick(func() {
		if !dragged {
			tap()
		}
	})
	return offset
}

func (a *app) phoneSearchField() {
	if a.searchDraft == nil {
		a.searchDraft = ui.NewSignal(a.query)
	}
	draft := a.searchDraft
	field := ui.Row().Style(s.Margin(10, 16), s.Padding(0, 6, 0, 16), s.Height(46), s.Align(s.Center), s.Gap(10), s.Radius(24), s.Background(func() s.Color { a.viewRevision(); return radixSage(a.pal.dark, 3) }))
	field.Children(func() {
		ui.Icon(iconSearch).Style(s.Width(17), s.Height(17))
		input := ui.TextInputBase(draft).Placeholder("搜索").ReturnKey(ui.ReturnSearch)
		input.Style(s.Grow(1), s.MinWidth(0), s.Height(44), s.FontSize(16))
		input.OnSubmit(a.action(func() { field.Focus(); a.search(draft.Peek()) }))
		ui.Show(func() bool { return draft.Get() != "" }, func() {
			ui.ButtonBase().Label("清空搜索").Style(s.Width(44), s.Height(44), s.Align(s.Center), s.Justify(s.Center)).OnClick(func() { a.show(route{page: pageSearch}); input.Focus() }).Children(func() { ui.Text("⊗").Style(s.FontSize(19)) })
		})
	})
}

func (a *app) phoneSearchTabs() {
	if a.route.query == "" {
		return
	}
	ui.Row().Style(s.Padding(0, 10), s.Height(44), s.Align(s.Center)).Children(func() {
		for _, tab := range searchKinds {
			selected := tab.kind == a.route.kind
			b := ui.ButtonBase().Label(tab.label).AccessSelected(selected).Style(s.Height(36), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Radius(18))
			if selected {
				b.Style(s.Background(radixGreen(a.pal.dark, 3)), s.TextColor(radixGreen(a.pal.dark, 11)))
			}
			b.OnClick(func() { a.searchTab(tab.kind) }).Children(func() { ui.Text(tab.label).Style(s.FontSize(13), s.FontWeight(600)) })
		}
	})
}
