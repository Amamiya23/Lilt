package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

const (
	mobileStatusScrimFeather float32 = 32
	mobileStatusScrimFade    float32 = 44
	mobileStatusScrimTint    float32 = 0.16
)

var (
	setSystemBarStyle = mygo.SystemBars.SetStyle
	mobileTabHaptic   = mygo.Haptics.Selection
)

func mobileStatusScrimHeight(top float32) float32 {
	return top + mobileStatusScrimFeather
}

func mobileStatusScrimOpacity(scrollY float32) float32 {
	return smoothstep(0, mobileStatusScrimFade, scrollY)
}

// mobileStatusScrim is the masked blur across the top edge, as on a page
// whose content scrolls under the status bar: the page's own color at 16%
// over content blurred by 8 and faded to nothing below the status area.
// Pages whose header scrolls with the content keep it off at rest and ease
// it in, so the untouched header stays crisp; pages with a fixed header pass
// nil and keep it on beneath their controls.
func (a *app) mobileStatusScrim(scroll *ui.ScrollState) ui.Element {
	safe := ui.Current().SafeArea()
	edge := ui.Box().Key("mobile-status-scrim").PassThrough(true).Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
		s.Dynamic(func() s.Attr { return s.Height(mobileStatusScrimHeight(safe.Get().Top)) }),
		ui.LiveOpacity(func() float32 {
			if scroll == nil {
				return 1
			}
			return mobileStatusScrimOpacity(scroll.Y())
		}),
	).Material(glass.Blur{
		Radius: 8,
		Mask:   &ui.LinearGradient{From: radixInk, To: s.Transparent, Angle: 180},
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		bg := a.pal.bg
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: bg.Alpha(mobileStatusScrimTint), At: 0},
			{Color: bg.Alpha(mobileStatusScrimTint * 0.75), At: 0.25},
			{Color: bg.Alpha(mobileStatusScrimTint * 0.5), At: 0.5},
			{Color: bg.Alpha(mobileStatusScrimTint * 0.25), At: 0.75},
			{Color: bg.Alpha(0), At: 1},
		}}, 0)
	})
	ui.Effect(func() {
		a.viewRevision()
		edge.Repaint()
	})
	return edge
}

// mobileEdgeFadeMask fades an interactive container into the backdrop at both
// vertical edges. Masking the container, not its rows, keeps overlays such as
// the lifted queue row and swipe-to-remove action inside the same fade while
// leaving hit-testing untouched.
func mobileEdgeFadeMask(el ui.Element, topPx, bottomPx float32) {
	ui.Watch(func() float32 { return el.Size().Get().Height }, func(h, _ float32) {
		if h <= 0 {
			return
		}
		top, bottom := min(topPx/h, .25), min(bottomPx/h, .3)
		stops := make([]ui.GradientStop, 0, 18)
		for i := range 9 {
			t := float32(i) / 8
			stops = append(stops, ui.GradientStop{At: top * t, Color: white.Alpha(smoothstep(0, 1, t))})
		}
		for i := range 9 {
			t := float32(i) / 8
			stops = append(stops, ui.GradientStop{At: 1 - bottom*(1-t), Color: white.Alpha(1 - smoothstep(0, 1, t))})
		}
		el.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: stops}})
	})
}

func (a *app) mobileSystemBarStyle() mygo.BarStyle {
	a.viewRevision()
	if a.npOpenTarget() {
		return mygo.BarStyleLight
	}
	return mygo.BarStyleAuto
}

func (a *app) mobileView() {
	c := ui.Current()
	a.songSheet = ui.NewSignal[*qqmusic.Track](nil)
	a.playlistSheet = ui.NewSignal[*mobilePlaylistSheetItem](nil)
	a.mobileClearSheet = ui.NewSignal(mobileClearNone)
	mode := ui.NewSignal(0)
	a.collectionTabs = ui.NewAnimated(float32(a.route.tab), segmentMotion)
	ui.Watch(func() route { a.viewRevision(); return a.route }, func(r, prev route) {
		if r.page == prev.page && r.id == prev.id {
			if a.collectionTabs.Target() != float32(r.tab) {
				a.collectionTabs.Set(float32(r.tab))
			}
			return
		}
		a.collectionTabs.Jump(float32(r.tab))
	})
	ui.Watch(a.mobileSystemBarStyle, func(style, _ mygo.BarStyle) { setSystemBarStyle(style) })
	ui.Watch(func() string {
		a.viewRevision()
		if a.pl.Current() == nil {
			return ""
		}
		return a.settings.backdropStyle()
	}, func(style, _ string) {
		switch style {
		case "":
			return
		case backdropFlow:
			go flowShader()
		default:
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
		ui.Column().Style(fullPlaybackLayer(), s.Background(func() s.Color { a.viewRevision(); return a.pal.bg })).Children(func() {
			a.mobilePageShell().Children(func() {
				ui.DynamicOn(func() bool { a.viewRevision(); return a.route.page == pageSearch }, func(search bool) {
					if search {
						a.mobileSearchField()
					}
				})
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
					// Keep settings controls mounted when playback or cache usage changes.
					ui.DynamicOn(func() bool { a.viewRevision(); return a.route.page == pageSettings }, func(settings bool) {
						if settings {
							ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) {
								a.setPageScroll(nil)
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
								if mobileCollectionHeroPage(a.route.page) {
									ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
										ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
											a.renderContent()
										})
										a.mobileStatusScrim(nil)
										a.mobileTitle()
									})
								} else {
									a.mobileTitle()
									a.renderContent()
								}
							}
						})
					})
				})
			})
			ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) { a.mobileDock(mode) })
		})
	})
	ui.Show(func() bool { return a.npOpenTarget() || reveal.Get() > 0 }, func() {
		a.mobilePlayer(mode, reveal)
	})
	a.mobileSongSheet()
	a.mobilePlaylistSheet()
	a.mobileClearConfirmationSheet()
	ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) {
		a.loginDialog()
		a.signOutDialog()
		a.playlistNameDialog()
		a.deletePlaylistDialog()
	})
	ui.Watch(a.viewRevision, func(_, _ uint64) {
		if a.toast != "" {
			a.showToast(c, a.toast)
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
		case next.depth == 0 && mobileTabIndex(next.page) > mobileTabIndex(prev.page):
			x = 18
		case next.depth == 0 && mobileTabIndex(next.page) < mobileTabIndex(prev.page):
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

func (a *app) mobileTitle() {
	safe := ui.Current().SafeArea()
	if mobileCollectionHeroPage(a.route.page) {
		ui.Column().PassThrough(true).Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
			s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, 0, 0) }),
		).Children(func() {
			ui.Row().PassThrough(true).Style(s.Align(s.Center), s.Height(50), s.Padding(0, 6)).Children(func() {
				a.mobileHeaderAction(iconBack, "返回", a.back)
				ui.Spacer()
				a.mobileCollectionTopAction()
			})
		})
		return
	}
	title := map[pageKind]string{pageDaily: "每日推荐", pagePlaylist: "歌单", pageLikedAlbums: "收藏的专辑", pageRecent: "最近播放", pageLocal: "本地与下载", pageArtist: "歌手", pageAlbum: "专辑", pageUser: "个人主页", pagePurchased: "已购音乐", pageSongShelf: "歌曲推荐"}[a.route.page]
	if a.route.page == pagePlaylist && a.isLikedPlaylist(a.route.id) {
		title = "我喜欢"
	}
	ui.Column().Style(s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, 0, 0) })).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Height(50), s.Padding(0, 6)).Children(func() {
			iconButton(iconBack, 21, a.pal.text, "返回").Style(s.Width(44), s.Height(44)).OnClick(a.back)
			ui.Text(title).Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(700))
			if !a.mobileTitleTrailing() {
				ui.Box().Style(s.Width(44))
			}
		})
	})
}

const (
	mobileBarHeight = 54
	mobileBottom    = 12
	mobileNavWidth  = 166
	// The idle dock gives the three root destinations enough room to read as
	// the primary control on a first launch. It contracts to the compact width
	// when the mini player joins the same glass surface.
	mobileIdleNavWidth = 252
	mobileDockGap      = 10
)

func (a *app) mobileBottomInset() float32 {
	return float32(mobileBarHeight + mobileBottom + 14)
}

func (a *app) mobileInsets() (top, bottom float32) {
	return 0, a.mobileBottomInset() + ui.Current().SafeArea().Get().Bottom
}

func (a *app) mobileListInset() float32 {
	return 12
}

func (a *app) mobileToastInsets(npOpen bool) (left, bottom float32) {
	if !npOpen {
		return 0, a.mobileBottomInset()
	}
	return 0, 80
}

func (a *app) mobileDialogBack(panel ui.Element, close func()) {
	panel.OverlayShortcut(0, ui.KeyBack, close)
}

// mobileHeaderAction is the circular elevated button at the right of a root
// mobile header, shared by Library's settings and collection headers.
func (a *app) mobileHeaderAction(icon *ui.SVG, label string, onClick func(), tint ...s.Color) ui.Element {
	p := a.pal
	fill, rim := radixPaper.Alpha(0.94), radixSage(false, 5)
	shadow := s.BoxShadow{Y: 3, Blur: 10, Spread: -3, Color: radixInk.Alpha(0.10)}
	if p.dark {
		fill, rim = radixSage(true, 3).Alpha(0.92), white.Alpha(0.14)
		shadow = s.BoxShadow{Y: 4, Blur: 12, Spread: -3, Color: radixInk.Alpha(0.28)}
	}
	color := p.text
	if len(tint) > 0 {
		color = tint[0]
	}
	b := ui.ButtonBase().Label(label).Style(
		s.Width(40), s.Height(40), s.Radius(999), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(color),
		s.Background(fill), s.BorderWidth(1), s.BorderColor(rim),
		s.Shadow(shadow), s.Pressed(s.Scale(0.94)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	)
	b.Children(func() { ui.Icon(icon).Style(s.Width(18), s.Height(18)) })
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func (a *app) mobileTitleTrailing() bool {
	switch a.route.page {
	case pagePurchased:
		a.mobileTitleAction(iconReload, "刷新", a.action(func() {
			if a.profile == nil {
				return
			}
			tab := a.route.tab
			if tab != purchasedSongs {
				tab = purchasedAlbums
			}
			a.loadPurchased(tab, true)
		}), func() bool {
			a.viewRevision()
			if a.profile == nil {
				return true
			}
			tab := a.route.tab
			if tab != purchasedSongs {
				tab = purchasedAlbums
			}
			if d := a.purchased[tab]; d != nil {
				return d.page.loading || d.refreshing
			}
			return false
		})
		return true
	case pageLocal:
		rows, _ := a.localTrackData(a.route.tab)
		if len(rows) == 0 {
			return false
		}
		target := mobileClearDownloads
		if a.route.tab == localCached {
			target = mobileClearCached
		}
		a.mobileTitleAction(iconTrash, "清空", func() {
			if a.mobileClearSheet != nil {
				a.mobileClearSheet.Set(target)
			}
		}, nil)
		return true
	case pageRecent:
		if len(a.recent) == 0 {
			return false
		}
		a.mobileTitleAction(iconTrash, "清空历史", func() {
			if a.mobileClearSheet != nil {
				a.mobileClearSheet.Set(mobileClearRecent)
			}
		}, nil)
		return true
	}
	return false
}

func (a *app) mobileTitleAction(icon *ui.SVG, label string, onClick func(), disabled func() bool) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Label(label).Style(
		s.Width(44), s.Height(44), s.NoShrink(true), s.Radius(999),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(p.text),
		s.Background(s.Transparent), s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.press), s.Scale(.92)), s.Disabled(s.Opacity(.34)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	)
	if disabled != nil {
		b.Disabled(disabled)
	}
	if onClick != nil {
		b.OnClick(onClick)
	}
	b.Children(func() { ui.Icon(icon).Style(s.Width(20), s.Height(20)) })
	return b
}

// mobileSegmented fills the page width with two equal controls and a spring
// thumb, using the shared collection position so tab changes glide in place.
func (a *app) mobileSegmented(selected *int, changed func(), labels ...string) {
	const height, inset, radius = 42, 3, 13
	dark := a.pal.dark
	track, thumb, rim := radixSage(dark, 3), radixPaper, radixSage(dark, 6)
	if dark {
		thumb = radixSage(true, 4)
	}
	choice := ui.NewSignal(*selected)
	parts := ui.SegmentedBase(choice)
	position := a.collectionTabs
	if position == nil {
		position = ui.AnimateTo(func() float32 { return float32(choice.Get()) }, segmentMotion)
	}
	n := max(1, len(labels))
	parts.Group.Style(
		s.Width(s.Fill), s.Height(height), s.Padding(inset), s.Radius(radius),
		s.Background(track), s.NoShrink(true),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		at := position.Peek()
		width := (r.W - 2*inset) / float32(n)
		pill := ui.Rect{X: r.X + inset + at*width, Y: r.Y + inset, W: width, H: r.H - 2*inset}
		if dark {
			p.Shadow(pill, radius-inset, 0, 1, 4, 0, radixBlack(5))
		} else {
			p.Shadow(pill, radius-inset, 0, 0.5, 1, 0, radixBlack(3))
			p.Shadow(pill, radius-inset, 0, 1, 3, 0, radixBlack(2))
		}
		p.Fill(pill, thumb, radius-inset)
		if dark {
			edge := ui.Rect{X: pill.X + 0.5, Y: pill.Y + 0.5, W: pill.W - 1, H: pill.H - 1}
			p.StrokePath(mobileRoundedRect(edge, radius-inset-0.5), 1, rim)
		}
	}).Children(func() {
		for i, label := range labels {
			selectedNow := func() bool { return choice.Get() == i }
			seg := parts.Segment().Style(
				s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill),
				s.Align(s.Center), s.Justify(s.Center), s.Radius(radius-inset),
				s.Pressed(s.Opacity(.72)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Opacity: true}),
			)
			seg.Children(func() {
				ui.Text(label).Style(
					s.FontSize(14),
					s.FontWeight(func() s.Weight {
						if selectedNow() {
							return s.Weight(600)
						}
						return s.Weight(500)
					}),
					s.TextColor(func() s.Color {
						if selectedNow() {
							return a.pal.text
						}
						return a.pal.muted
					}),
					s.SingleLine(true),
				)
			})
		}
	})
	ui.Effect(func() {
		position.Get()
		parts.Group.Repaint()
	})
	ui.Watch(choice.Get, func(value, _ int) {
		if value == *selected {
			return
		}
		if position.Target() != float32(value) {
			position.Set(float32(value))
		}
		*selected = value
		if changed != nil {
			changed()
		}
	})
}

func mobileRoundedRect(r ui.Rect, radius float32) *ui.Path {
	rad := max(float32(0), min(radius, min(r.W, r.H)/2))
	x0, y0, x1, y1 := r.X, r.Y, r.X+r.W, r.Y+r.H
	path := &ui.Path{}
	path.MoveTo(x0+rad, y0)
	path.LineTo(x1-rad, y0)
	path.QuadTo(x1, y0, x1, y0+rad)
	path.LineTo(x1, y1-rad)
	path.QuadTo(x1, y1, x1-rad, y1)
	path.LineTo(x0+rad, y1)
	path.QuadTo(x0, y1, x0, y1-rad)
	path.LineTo(x0, y0+rad)
	path.QuadTo(x0, y0, x0+rad, y0)
	path.Close()
	return path
}

func (a *app) mobileProfileHeaderSize() (size, font float32) {
	return 88, 21
}

func (a *app) mobileDock(mode *ui.Signal[int]) {
	c := ui.Current()
	safe := c.SafeArea()
	playing := ui.NewMemo(func() bool { a.viewRevision(); return a.pl.Current() != nil })
	morph := ui.NewAnimated(b2f(playing.Peek()), playerSpring)
	ui.Watch(playing.Get, func(on, _ bool) { morph.Set(b2f(on)) })
	ui.Row().PassThrough(true).Style(
		s.Position(s.Absolute), s.Left(16), s.Right(16),
		s.Bottom(func() float32 { return mobileBottom + safe.Get().Bottom }),
		s.Align(s.Center),
	).Children(func() {
		ui.DynamicOn(func() string { a.viewRevision(); return a.settings.mobileGlassStyle() }, func(style string) {
			liquid := style == mobileGlassLiquid
			row := ui.Row().Style(s.Width(s.Fill), s.Height(mobileBarHeight), s.Align(s.Center),
				s.Justify(s.Center), s.Gap(func() float32 { return mobileDockGap * morph.Get() }))
			row.Children(func() {
				a.mobileNav(morph, liquid)
				ui.Show(playing.Get, func() { a.mobileMini(mode, morph, liquid) })
			})
		})
	})
}

func (a *app) mobileGlass(dark bool, radius float32, padding s.Attr, body func()) ui.Element {
	fill, rim := radixPaper.Alpha(.48), white.Alpha(.82)
	shadow := s.BoxShadow{Y: 6, Blur: 18, Spread: -6, Color: radixInk.Alpha(.10)}
	if dark {
		fill, rim = radixSage(true, 2).Alpha(.46), white.Alpha(.20)
		shadow = s.BoxShadow{Y: 8, Blur: 22, Spread: -6, Color: radixInk.Alpha(.34)}
	}
	el := ui.Row().Style(s.Height(mobileBarHeight), padding, s.Align(s.Center), s.Radius(radius), s.Shadow(shadow), s.Overflow(s.Clip)).Material(glass.Blur{Radius: 18})
	el.Children(func() {
		ui.Box().IgnoreInput(true).Style(fullPlaybackLayer(), s.Radius(radius), s.Background(fill), s.BorderWidth(1), s.BorderColor(rim))
		body()
	})
	return el
}

var mobileTabs = [...]struct {
	label      string
	icon       *ui.SVG
	activeIcon *ui.SVG
	page       pageKind
}{
	{"首页", iconHome, iconHomeActive, pageHome},
	{"搜索", iconSearch, iconSearchActive, pageSearch},
	{"我的", iconLibrary, iconLibraryActive, pageLibrary},
}

func mobileTabIndex(root pageKind) int {
	for i, tab := range mobileTabs {
		if root == tab.page {
			return i
		}
	}
	return 0
}

func (a *app) mobileNav(morph *ui.Animated, liquid bool) {
	c, p := ui.Current(), a.pal
	index := ui.NewMemo(func() int { a.viewRevision(); return mobileTabIndex(a.root().page) })
	pressed := ui.NewSignal(-1)
	slide := ui.NewAnimated(float32(index.Peek()), segmentMotion)
	ui.Watch(index.Get, func(i, _ int) {
		if c.Preferences().ReduceMotion {
			slide.Jump(float32(i))
		} else {
			slide.Set(float32(i))
		}
	})
	navWidth := func() float32 {
		idle := min(float32(mobileIdleNavWidth), max(float32(210), c.Size().Get().Width-32))
		return lerp(idle, mobileNavWidth, morph.Get())
	}
	buttonWidth := func() float32 { return max(float32(44), (navWidth()-10)/float32(len(mobileTabs))) }
	body := func() {
		track := ui.Row().Style(s.Width(func() s.Length { return s.Px(buttonWidth() * float32(len(mobileTabs))) }), s.Height(s.Fill), s.Align(s.Stretch))
		track.Children(func() {
			pill := func() s.Color {
				if liquid {
					return s.Transparent
				}
				if p.dark {
					return radixGreen(true, 4).Alpha(.72)
				}
				return radixGreen(false, 3).Alpha(.82)
			}
			active := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(func() s.Length { return s.Px(buttonWidth()) }), s.Radius(22), s.Background(pill), s.BorderWidth(0), ui.LivePose(func() s.Transform {
				return s.Transform{X: slide.Get() * track.Size().Get().Width / float32(len(mobileTabs))}
			}))
			if liquid {
				tint := radixGreen(p.dark, 4)
				if !p.dark {
					tint = radixGreen(false, 5)
				}
				active.Material(glass.Glass{Tint: tint})
			}
			for i, tab := range mobileTabs {
				selected := func() bool { return index.Get() == i }
				var clearPress func()
				button := ui.ButtonBase().Label(tab.label).AccessSelected(selected).Style(
					s.Width(func() s.Length { return s.Px(buttonWidth()) }), s.Height(s.Fill), s.Gap(0), s.Justify(s.Center), s.Align(s.Center),
					s.Radius(22), s.TextColor(func() s.Color {
						if selected() {
							return radixGreen(p.dark, 11)
						}
						return p.muted
					}),
				)
				if liquid {
					button.MaterialFunc(func() ui.Material {
						if pressed.Peek() != i {
							return nil
						}
						return glass.Glass{Style: glass.Clear, Interactive: true}
					})
					button.OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							if clearPress != nil {
								clearPress()
								clearPress = nil
							}
							pressed.Set(i)
						case ui.PointerRelease, ui.PointerCancel:
							if clearPress != nil {
								clearPress()
							}
							clearPress = c.After(160*time.Millisecond, func() {
								if pressed.Peek() == i {
									pressed.Set(-1)
								}
							})
						}
					})
				}
				button.OnClick(func() {
					mobileTabHaptic()
					a.switchRoot(route{page: tab.page})
				}).Children(func() {
					ui.Icon(func() *ui.SVG {
						if selected() {
							return tab.activeIcon
						}
						return tab.icon
					}).Style(s.Width(21), s.Height(21))
				})
			}
		})
	}
	if liquid {
		nav := ui.Row().Style(s.Height(mobileBarHeight), s.Padding(5), s.Align(s.Center), s.Radius(mobileBarHeight/2), s.Width(func() s.Length { return s.Px(navWidth()) }), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(mobileLiquidBorder(p.dark)))
		nav.Material(glass.Glass{}).Children(body)
		return
	}
	nav := a.mobileGlass(p.dark, mobileBarHeight/2, s.Padding(5), body)
	nav.Style(s.Width(func() s.Length { return s.Px(navWidth()) }), s.NoShrink(true))
}

func (a *app) mobileMini(mode *ui.Signal[int], morph *ui.Animated, liquid bool) {
	c, p := ui.Current(), a.pal
	pos := a.playbackPosition()
	body := func() {
		area := ui.ButtonBase().Label("正在播放").Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Overflow(s.Clip))
		offset := a.mobileMiniSwipe(area, func() { a.setNowPlaying(true) })
		area.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(8), ui.LivePose(func() s.Transform { return s.Transform{X: offset.Get()} }), ui.LiveOpacity(func() float32 { return 1 - .35*clamp01(abs32(offset.Get())/100) })).Children(func() {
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
					a.cover(tr.Album.PicURL, 128, 38, 19)
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
						musicText(tr.Name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Ellipsis("…"))
						musicText(subtitle).Style(s.FontSize(10.5), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
					})
				})
			})
		})
		play := ui.ButtonBase().Label(func() string {
			a.viewRevision()
			if a.pl.Playing() {
				return "暂停"
			}
			return "播放"
		}).Style(s.Width(36), s.Height(36), s.Radius(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Scale(.94)))
		play.OnClick(a.action(a.pl.TogglePlay))
		play.Children(func() {
			ui.DynamicOn(func() bool { a.viewRevision(); return a.pl.Playing() }, func(playing bool) {
				icon := iconPlay
				margin := s.Margin(0, 0, 0, 2)
				if playing {
					icon = iconPause
					margin = s.Margin(0, 0, 0, 0)
				}
				ui.Icon(icon).Style(s.Width(13), s.Height(13), margin)
			})
		})
		play.Draw(func(pr *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			radius := r.W/2 - 1
			pr.StrokePath((&ui.Path{}).Circle(cx, cy, radius), 2, p.muted.Alpha(.18))
			progress := clamp01(float32(pos.Peek()) / float32(max(1, a.pl.Duration())))
			if progress <= 0 {
				return
			}
			path := &ui.Path{}
			start, sweep := -math.Pi/2, float64(progress)*2*math.Pi
			const steps = 64
			for i := 0; i <= steps; i++ {
				angle := start + sweep*float64(i)/steps
				x, y := cx+radius*float32(math.Cos(angle)), cy+radius*float32(math.Sin(angle))
				if i == 0 {
					path.MoveTo(x, y)
				} else {
					path.LineTo(x, y)
				}
			}
			pr.StrokePath(path, 2, p.accent)
		})
		ui.Effect(func() {
			a.viewRevision()
			pos.Get()
			play.Repaint()
		})
	}
	miniStyle := []s.Attr{s.Gap(4), s.NoShrink(true), s.Width(func() s.Length {
		w := c.Size().Get().Width
		target := min(204, max(152, w-16*2-mobileNavWidth-14))
		return s.Px(target * morph.Get())
	}), ui.LiveOpacity(func() float32 { return morph.Get() }), ui.LivePose(func() s.Transform {
		return s.Transform{Scale: lerp(.94, 1, morph.Get())}
	}), s.Enter(s.Scale(.94), s.Opacity(0)), s.Exit(s.Scale(.94), s.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: playerSpring, Size: true, Pose: true, Opacity: true})}
	var mini ui.Element
	if liquid {
		surfaceStyle := append([]s.Attr{s.Height(mobileBarHeight), s.Padding(0, 7, 0, 8), s.Align(s.Center), s.Radius(mobileBarHeight / 2), s.BorderWidth(1), s.BorderColor(mobileLiquidBorder(p.dark))}, miniStyle...)
		mini = ui.Row().Style(surfaceStyle...)
		mini.Material(glass.Glass{Interactive: true}).Children(body)
	} else {
		mini = a.mobileGlass(p.dark, mobileBarHeight/2, s.Padding(0, 7, 0, 8), body)
		mini.Style(miniStyle...)
	}
	mini.IgnoreInput(func() bool { return morph.Get() < .98 })
}

func mobileLiquidBorder(dark bool) s.Color {
	if dark {
		return radixSage(true, 6).Alpha(.82)
	}
	return radixSage(false, 7).Alpha(.86)
}

func (a *app) mobileMiniSwipe(area ui.Element, tap func()) *ui.Animated {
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

func (a *app) mobileSearchRoute(r route) {
	a.nowPlaying = false
	if a.route.page == pageSearch {
		a.show(r)
	} else {
		a.open(r)
	}
}

func (a *app) mobileSearchHistoryBottom() float32 {
	return a.mobileBottomInset()
}

func (a *app) mobileSearchHistoryPadding() s.Attr {
	return s.Padding(8, 12)
}

func (a *app) mobileSearchField() {
	safe := ui.Current().SafeArea()
	if a.searchDraft == nil {
		a.searchDraft = ui.NewSignal(a.query)
	}
	draft := a.searchDraft
	ui.Row().Style(s.Dynamic(func() s.Attr { return s.Margin(10+safe.Get().Top, 16, 10, 16) }), s.Height(46), s.Align(s.Center), s.Gap(8)).Children(func() {
		field := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 6, 0, 16), s.Height(46), s.Align(s.Center), s.Gap(10), s.Radius(24), s.Background(func() s.Color { a.viewRevision(); return radixSage(a.pal.dark, 3) }))
		field.Children(func() {
			ui.Icon(iconSearch).Style(s.Width(17), s.Height(17))
			input := ui.TextInputBase(draft).Placeholder("搜索").ReturnKey(ui.ReturnSearch)
			input.Style(s.Grow(1), s.MinWidth(0), s.Height(44), s.FontSize(16))
			input.OnSubmit(a.action(func() { field.Focus(); a.search(draft.Peek()) }))
			ui.Show(func() bool { return draft.Get() != "" }, func() {
				ui.ButtonBase().Label("清空搜索").Style(
					s.Width(44), s.Height(44), s.NoShrink(true), s.Radius(999),
					s.Align(s.Center), s.Justify(s.Center), s.Background(s.Transparent),
					s.Pressed(s.Opacity(.72), s.Scale(.92)),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
				).OnClick(func() { a.show(route{page: pageSearch}); input.Focus() }).Children(func() {
					ui.Box().Style(
						s.Width(28), s.Height(28), s.Radius(999),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(func() s.Color { a.viewRevision(); return radixSage(a.pal.dark, 5) }),
					).Children(func() {
						ui.Icon(iconX).Style(
							s.Width(14), s.Height(14),
							s.TextColor(func() s.Color { a.viewRevision(); return radixSage(a.pal.dark, 11) }),
						)
					})
				})
			})
		})
	})
}

func (a *app) mobileSearchTabs() {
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
