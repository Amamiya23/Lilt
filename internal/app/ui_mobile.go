package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

const (
	mobileStatusScrimBlurRadius = float32(8)
	mobileStatusScrimFade       = float32(28)
	mobileStatusScrimHeroFade   = float32(36)
	mobileTitleBarHeight        = float32(50)
	mobileBrowseBarHeight       = float32(52)
	mobileSearchFieldHeight     = float32(60)
	mobileSearchTabsHeight      = float32(44)
)

type mobileStatusScrimOptions struct {
	scroll    *ui.ScrollState        // static scroll state (used when scrollSig == nil)
	scrollSig func() *ui.ScrollState // dynamic scroll state provider (e.g. a.pageScrollSignal().Get)
	barHeight func() float32         // floating top bar height below safe.Top (nil -> 0, status-bar-only)
	fadeDist  float32                // scroll distance in dp to reach opacity 1 (<=0 -> mobileStatusScrimFade)
	hidden    func() bool            // optional reactive hide (e.g. when selection bar overlays top)
}

var (
	setSystemBarStyle   = mygo.SystemBars.SetStyle
	mobileTabHaptic     = mygo.Haptics.Selection
	onMobileStatusScrim func(ui.Element)
)

var mobileStatusScrimBlurMask = ui.LinearGradient{
	Angle: 180,
	Stops: []ui.GradientStop{
		{Color: white.Alpha(1), At: 0},
		{Color: white.Alpha(1), At: 0.30},
		{Color: white.Alpha(1 - smoothstep(0.30, 0.86, 0.44)), At: 0.44},
		{Color: white.Alpha(1 - smoothstep(0.30, 0.86, 0.58)), At: 0.58},
		{Color: white.Alpha(1 - smoothstep(0.30, 0.86, 0.72)), At: 0.72},
		{Color: white.Alpha(1 - smoothstep(0.30, 0.86, 0.80)), At: 0.80},
		{Color: white.Alpha(0), At: 0.86},
		{Color: white.Alpha(0), At: 1},
	},
}

var mobileStatusScrimStops = [...]struct {
	at, weight float32
}{
	{0.00, 1.00},
	{0.34, 0.92},
	{0.56, 0.68},
	{0.74, 0.38},
	{0.88, 0.14},
	{0.95, 0.04},
	{1.00, 0.00},
}

func mobileSecondaryTopInset(safe ui.Insets) float32 {
	return safe.Top + mobileTitleBarHeight
}

func mobileStatusScrimHeight(safeTop float32) float32 {
	if safeTop <= 0 {
		return 0
	}
	return safeTop + min(max(0.65*safeTop, 18), 28)
}

func mobileStatusScrimHeightFor(safeTop, barHeight float32) float32 {
	if barHeight <= 0 {
		return mobileStatusScrimHeight(safeTop)
	}
	return safeTop + barHeight + min(max(0.42*barHeight, 20), 24)
}

func mobileStatusScrimBlurGradient(safeTop, barHeight float32) ui.LinearGradient {
	if barHeight <= 0 {
		return mobileStatusScrimBlurMask
	}
	h := mobileStatusScrimHeightFor(safeTop, barHeight)
	if h <= 0 {
		return mobileStatusScrimBlurMask
	}
	start := clamp01((safeTop + max(barHeight-10, 0)) / h)
	end := start + 0.78*(1-start)
	at := func(u float32) float32 { return start + (end-start)*u }
	return ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: white.Alpha(1), At: 0},
			{Color: white.Alpha(1), At: start},
			{Color: white.Alpha(1 - smoothstep(0, 1, 0.25)), At: at(0.25)},
			{Color: white.Alpha(1 - smoothstep(0, 1, 0.50)), At: at(0.50)},
			{Color: white.Alpha(1 - smoothstep(0, 1, 0.75)), At: at(0.75)},
			{Color: white.Alpha(1 - smoothstep(0, 1, 0.88)), At: at(0.88)},
			{Color: white.Alpha(0), At: end},
			{Color: white.Alpha(0), At: 1},
		},
	}
}

func mobileStatusScrimTintStops(safeTop, barHeight, maxAlpha float32, bg s.Color) [len(mobileStatusScrimStops)]ui.GradientStop {
	var stops [len(mobileStatusScrimStops)]ui.GradientStop
	if barHeight <= 0 {
		for i, st := range mobileStatusScrimStops {
			stops[i] = ui.GradientStop{Color: bg.Alpha(maxAlpha * st.weight), At: st.at}
		}
		return stops
	}
	h := mobileStatusScrimHeightFor(safeTop, barHeight)
	p := clamp01((safeTop + max(barHeight-10, 0)) / max(h, 1))
	rem := 1 - p
	profile := [len(mobileStatusScrimStops)]struct{ at, weight float32 }{
		{0.00, 1.00},
		{p, 0.94},
		{p + 0.30*rem, 0.70},
		{p + 0.56*rem, 0.38},
		{p + 0.78*rem, 0.14},
		{p + 0.91*rem, 0.04},
		{1.00, 0.00},
	}
	for i, st := range profile {
		stops[i] = ui.GradientStop{Color: bg.Alpha(maxAlpha * st.weight), At: st.at}
	}
	return stops
}

func mobileStatusScrimOpacity(scrollY float32) float32 {
	return mobileStatusScrimOpacityOver(scrollY, mobileStatusScrimFade)
}

func mobileStatusScrimOpacityOver(scrollY, dist float32) float32 {
	if dist <= 0 {
		dist = mobileStatusScrimFade
	}
	return smoothstep(0, dist, max(scrollY, 0))
}

func mobileStatusScrimMaxAlpha(dark, reduceTransparency bool) float32 {
	if reduceTransparency {
		if dark {
			return 0.92
		}
		return 0.96
	}
	if dark {
		return 0.78
	}
	return 0.88
}

// mobileStatusScrim mounts a status-bar-only soft scroll edge driven by scroll.
func (a *app) mobileStatusScrim(scroll *ui.ScrollState) ui.Element {
	return a.mobileStatusScrimWith(mobileStatusScrimOptions{scroll: scroll})
}

// mobileStatusScrimWith renders a soft scroll edge combining a 1-pass feathered
// backdrop blur with a multi-stop Oklab surface gradient. Both leaves are
// childless so LiveOpacity skips offscreen group layers and incurs zero GPU
// work while scrolled to the top or hidden.
func (a *app) mobileStatusScrimWith(opts mobileStatusScrimOptions) ui.Element {
	c := ui.Current()
	safe := c.SafeArea()
	type scrimProfile struct {
		safeTop float32
		barH    float32
	}
	readProfile := func() scrimProfile {
		var bar float32
		if opts.barHeight != nil {
			bar = opts.barHeight()
		}
		return scrimProfile{safeTop: safe.Get().Top, barH: bar}
	}
	height := func() float32 {
		pr := readProfile()
		return mobileStatusScrimHeightFor(pr.safeTop, pr.barH)
	}
	opacity := func() float32 {
		if opts.hidden != nil && opts.hidden() {
			return 0
		}
		if height() <= 0 {
			return 0
		}
		var scroll *ui.ScrollState
		if opts.scrollSig != nil {
			scroll = opts.scrollSig()
			if scroll == nil {
				return 0
			}
		} else {
			scroll = opts.scroll
		}
		if scroll == nil {
			return 1
		}
		return mobileStatusScrimOpacityOver(scroll.Y(), opts.fadeDist)
	}
	curProfile := readProfile()
	edge := ui.Box().Key("mobile-status-scrim").PassThrough(true).Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
		s.Height(func() s.Length { return s.Px(height()) }),
	)
	var blurLeaf, tintLeaf ui.Element
	edge.Children(func() {
		blurLeaf = ui.Box().Key("mobile-status-scrim-blur").IgnoreInput(true).Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
			ui.LiveOpacity(opacity),
		).MaterialFunc(func() ui.Material {
			if c.Preferences().ReduceTransparency {
				return nil
			}
			return glass.Blur{Radius: mobileStatusScrimBlurRadius}
		})
		blurLeaf.Mask(ui.Mask{Image: mobileStatusScrimBlurGradient(curProfile.safeTop, curProfile.barH)})

		tintLeaf = ui.Box().Key("mobile-status-scrim-tint").IgnoreInput(true).Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
			ui.LiveOpacity(opacity),
		).Draw(func(p *ui.Painter, r ui.Rect) {
			bg := a.pal.bg
			maxAlpha := mobileStatusScrimMaxAlpha(a.pal.dark, p.Preferences().ReduceTransparency)
			stops := mobileStatusScrimTintStops(curProfile.safeTop, curProfile.barH, maxAlpha, bg)
			p.FillGradient(r, ui.LinearGradient{Angle: 180, Oklab: true, Stops: stops[:]}, 0)
		})
	})
	ui.Watch(readProfile, func(next, _ scrimProfile) {
		curProfile = next
		blurLeaf.Mask(ui.Mask{Image: mobileStatusScrimBlurGradient(next.safeTop, next.barH)})
		tintLeaf.Repaint()
	})
	ui.Watch(func() struct{ dark, reduce bool } {
		return struct{ dark, reduce bool }{
			dark:   c.Theme().Dark,
			reduce: c.Preferences().ReduceTransparency,
		}
	}, func(_, _ struct{ dark, reduce bool }) {
		tintLeaf.Repaint()
	})
	if onMobileStatusScrim != nil {
		onMobileStatusScrim(edge)
	}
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
	a.mobileBatchPlSheet = ui.NewSignal(false)
	mode := ui.NewSignal(0)
	ui.Watch(a.mobileSystemBarStyle, func(style, _ mygo.BarStyle) { setSystemBarStyle(style) })
	ui.Watch(func() string {
		a.viewRevision()
		if a.pl.Current() == nil {
			return ""
		}
		return a.settings.backdropStyle()
	}, func(style, _ string) {
		if style == backdropStill || style == backdropFlow {
			go flowShader()
		}
	})
	ui.Show(func() bool {
		a.viewRevision()
		return a.selectionActive() || a.npOpenTarget() || len(a.history) > 0 || a.route.page == pageSearch && (a.route.query != "" || a.mobileSearchActive())
	}, func() {
		ui.Shortcut(0, ui.KeyBack, func() {
			if a.selectionConfirmOpen() {
				a.closeBatchConfirm()
				return
			}
			if a.mobileBatchPlSheet != nil && a.mobileBatchPlSheet.Peek() {
				a.mobileBatchPlSheet.Set(false)
				return
			}
			if a.selectionActivePeek() {
				a.exitSelection()
				return
			}
			if a.mobileSearchActive() {
				a.mobileCancelSearch()
				return
			}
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
					if !search {
						return
					}
					hasTabs := ui.NewMemo(func() bool {
						a.viewRevision()
						return a.route.query != "" && !a.mobileSearchSuggestionsOpen()
					})
					a.mobileStatusScrimWith(mobileStatusScrimOptions{
						scrollSig: a.pageScrollSignal().Get,
						barHeight: func() float32 {
							if hasTabs.Get() {
								return mobileSearchFieldHeight + mobileSearchTabsHeight
							}
							return mobileSearchFieldHeight
						},
						hidden: a.selectionActive,
					}).Style(s.ZIndex(1))
					ui.DynamicOn(a.selectionActive, func(selecting bool) {
						if selecting {
							a.mobileSelectionTopBar(true).Style(s.ZIndex(2))
							return
						}
						ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.ZIndex(2)).Children(func() {
							a.mobileSearchField()
							ui.DynamicOn(func() mobileSearchTabsKey {
								a.viewRevision()
								return mobileSearchTabsKey{
									shown: a.route.query != "" && !a.mobileSearchSuggestionsOpen(),
									kind:  a.route.kind,
									dark:  a.pal.dark,
								}
							}, func(key mobileSearchTabsKey) {
								if key.shown {
									a.mobileSearchTabs()
								}
							})
						})
					})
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
						page := ui.NewMemo(a.pageRevision)
						ui.Dynamic(func() {
							page.Get()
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
								fade := mobileStatusScrimFade
								barHeight := func() float32 { return mobileTitleBarHeight }
								if mobileCollectionHeroPage(a.route.page) {
									fade = mobileStatusScrimHeroFade
									barHeight = nil
								}
								ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
									ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
										a.renderContent()
									})
									a.mobileStatusScrimWith(mobileStatusScrimOptions{
										scrollSig: a.pageScrollSignal().Get,
										barHeight: barHeight,
										fadeDist:  fade,
										hidden:    a.selectionActive,
									})
									a.mobileTitle()
								})
							}
						})
					})
				})
			})
			ui.Show(func() bool {
				a.viewRevision()
				return !a.mobileHideDock()
			}, func() {
				ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) { a.mobileDock(mode) })
			})
			ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) { a.mobileSelectionActionBar() })
		})
	})
	ui.Show(func() bool { return a.npOpenTarget() || reveal.Get() > 0 }, func() {
		a.mobilePlayer(mode, reveal)
	})
	a.mobileSongSheet()
	a.mobilePlaylistSheet()
	a.mobileClearConfirmationSheet()
	a.mobileBatchPlaylistSheet()
	a.mobileBatchConfirmSheet()
	ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(bool) {
		a.mobileFMChoicesSheet()
		a.mobileUpdateSheet()
		a.loginDialog()
		a.signOutDialog()
		a.playlistNameDialog()
		a.playlistEditorDialog()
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
		ui.DynamicOn(a.selectionActive, func(selecting bool) {
			if selecting {
				a.mobileSelectionTopBar(true)
				return
			}
			ui.Column().PassThrough(true).Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
				s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, 0, 0) }),
			).Children(func() {
				ui.Row().PassThrough(true).Style(s.Align(s.Center), s.Height(mobileTitleBarHeight), s.Padding(0, 6)).Children(func() {
					a.mobileHeaderAction(iconBack, "返回", a.back)
					ui.Spacer()
					a.mobileCollectionTopAction()
				})
			})
		})
		return
	}
	title := map[pageKind]string{pageDaily: "每日推荐", pagePlaylist: "歌单", pageLikedAlbums: "收藏的专辑", pageRecent: "最近播放", pageLocal: "本地与下载", pageArtist: "歌手", pageAlbum: "专辑", pageUser: "个人主页", pagePurchased: "已购音乐", pageSongShelf: "歌曲推荐"}[a.route.page]
	if a.route.page == pagePlaylist && a.isLikedPlaylist(a.route.id) {
		title = "我喜欢"
	}
	ui.DynamicOn(a.selectionActive, func(selecting bool) {
		if selecting {
			a.mobileSelectionTopBar(true)
			return
		}
		ui.Column().PassThrough(true).Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
			s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, 0, 0) }),
		).Children(func() {
			ui.Row().PassThrough(true).Style(s.Align(s.Center), s.Height(mobileTitleBarHeight), s.Padding(0, 6)).Children(func() {
				iconButton(iconBack, 21, a.pal.text, "返回").Style(s.Width(44), s.Height(44)).OnClick(a.back)
				ui.Text(title).Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(700))
				if !a.mobileTitleTrailing() {
					ui.Box().Style(s.Width(44))
				}
			})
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

func (a *app) mobileSearchBarHeight() float32 {
	if a.route.query != "" && !a.mobileSearchSuggestionsOpen() {
		return mobileSearchFieldHeight + mobileSearchTabsHeight
	}
	return mobileSearchFieldHeight
}

func (a *app) mobileInsets() (top, bottom float32) {
	safe := ui.Current().SafeArea().Get()
	switch a.route.page {
	case pageHome, pageCharts, pageLibrary, pageSquare, pageSettings,
		pagePlaylist, pageAlbum, pageArtist, pageDaily:
		top = 0
	case pageSearch:
		top = safe.Top + a.mobileSearchBarHeight()
	default:
		top = mobileSecondaryTopInset(safe)
	}
	return top, a.mobileBottomInset() + safe.Bottom
}

func (a *app) mobileListInset() float32 {
	return 12
}

func (a *app) mobileToastInsets(npOpen bool) (left, bottom float32) {
	if !npOpen {
		if a.selectionActivePeek() {
			return 0, a.mobileSelectionBottomInset()
		}
		return 0, a.mobileBottomInset()
	}
	return 0, 80
}

func (a *app) mobileDialogBack(panel ui.Element, close func()) {
	panel.OverlayShortcut(0, ui.KeyBack, close)
}

// mobileFloatingCardStyle styles an elevated mobile card: pure white with a
// gossamer rim and diffuse shadow on the light canvas, and a raised sage
// surface in dark mode.
func mobileFloatingCardStyle(dark bool, radius float32) s.Attr {
	if dark {
		return s.Of(
			s.Radius(radius),
			s.Background(radixSage(true, 2)),
			s.BorderWidth(1), s.BorderColor(white.Alpha(0.08)),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 22, Spread: -6, Color: radixInk.Alpha(0.24)}),
		)
	}
	return s.Of(
		s.Radius(radius),
		s.Background(radixPaper),
		s.BorderWidth(1), s.BorderColor(radixInk.Alpha(0.055)),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 20, Spread: -4, Color: radixInk.Alpha(0.058)}),
	)
}

// mobileHeaderAction is the circular elevated button at the right of a root
// mobile header, shared by Library's settings and collection headers.
func (a *app) mobileHeaderAction(icon *ui.SVG, label string, onClick func(), tint ...s.Color) ui.Element {
	p := a.pal
	fill, rim := radixPaper.Alpha(0.94), radixInk.Alpha(0.06)
	shadow := s.BoxShadow{Y: 3, Blur: 12, Spread: -3, Color: radixInk.Alpha(0.08)}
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
		if a.route.tab == localDownloading {
			return false
		}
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
	emphasized := ui.NewMemo(func() int {
		if liquid {
			if i := pressed.Get(); i >= 0 {
				return i
			}
		}
		return index.Get()
	})
	lensMotion := segmentMotion
	if liquid {
		lensMotion = mobileDockLensMotion
	}
	slide := ui.AnimateTo(func() float32 { return float32(emphasized.Get()) }, lensMotion)
	var press *ui.Animated
	var iconPress []*ui.Animated
	var light *ui.Signal[ui.Point]
	if liquid {
		press = ui.NewAnimated(0, mobileDockPressMotion)
		ui.Watch(func() bool { return pressed.Get() >= 0 }, func(down, _ bool) {
			press.Set(b2f(down))
		})
		light = ui.NewSignal(ui.Point{X: .5, Y: .35})
		iconPress = make([]*ui.Animated, len(mobileTabs))
		for i := range iconPress {
			iconPress[i] = ui.NewAnimated(0, mobileDockPressMotion)
		}
	}
	navWidth := func() float32 {
		idle := min(float32(mobileIdleNavWidth), max(float32(210), c.Size().Get().Width-32))
		return lerp(idle, mobileNavWidth, morph.Get())
	}
	buttonWidth := func() float32 { return max(float32(44), (navWidth()-10)/float32(len(mobileTabs))) }
	body := func() {
		buttons := make([]ui.Element, len(mobileTabs))
		choose := func(i int, focus bool) {
			if !focus {
				mobileTabHaptic()
			}
			if focus && i < len(buttons) {
				buttons[i].Focus()
			}
			if mobileTabs[i].page == pageSearch {
				a.openSearch()
				return
			}
			a.switchRoot(route{page: mobileTabs[i].page})
		}
		track := ui.Row().Role(ui.RoleTabList).Label("底部导航").FocusGroup(ui.Horizontal).Style(s.Width(func() s.Length { return s.Px(buttonWidth() * float32(len(mobileTabs))) }), s.Height(s.Fill), s.Align(s.Stretch))
		lensPose := func() s.Transform {
			size := track.Size().Get()
			cellWidth := max(size.Width/float32(len(mobileTabs)), 1)
			x := slide.Get() * cellWidth
			if !liquid {
				return s.Transform{X: x}
			}
			k := press.Get()
			travel := clamp1(slide.Velocity() * cellWidth / mobileDockTravelSpeed)
			stretch := abs32(travel) * mobileDockTravelStretch
			return s.Transform{
				X:      x,
				ScaleX: 1 + 2*mobileDockPressGrowX/cellWidth*k + stretch,
				ScaleY: 1 + 2*mobileDockPressGrowY/max(size.Height, 1)*k - stretch*.32,
			}
		}
		var glassLevel *ui.Animated
		if liquid {
			glassLevel = ui.AnimateTo(func() float32 {
				if c.Preferences().ReduceTransparency {
					return 0
				}
				distance := abs32(slide.Get() - float32(emphasized.Get()))
				moving := clamp01(distance / .16)
				return max(clamp01(press.Get()), moving)
			}, mobileDockGlassMotion)
		}
		restOpacity := func() float32 {
			if glassLevel == nil {
				return 1
			}
			return 1 - clamp01(glassLevel.Get())
		}
		track.Children(func() {
			pill := func() s.Color {
				if p.dark {
					return radixGreen(true, 4).Alpha(.72)
				}
				return radixGreen(false, 3).Alpha(.82)
			}
			rest := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(func() s.Length { return s.Px(buttonWidth()) }), s.Radius(22), s.BorderWidth(0), ui.LivePose(lensPose), ui.LiveOpacity(restOpacity))
			if liquid {
				rest.Material(glass.Glass{Tint: greenGlassTint(p.dark)})
			} else {
				rest.Style(s.Background(pill))
			}
			for i, tab := range mobileTabs {
				selected := func() bool { return index.Get() == i }
				focused := func() bool { return emphasized.Get() == i }
				buttonStyle := []s.Attr{
					s.Width(func() s.Length { return s.Px(buttonWidth()) }), s.Height(s.Fill), s.Gap(0), s.Justify(s.Center), s.Align(s.Center),
					s.Radius(22), s.TextColor(func() s.Color {
						if focused() {
							if liquid && glassLevel.Get() > .02 {
								return radixGreen(p.dark, 12)
							}
							return radixGreen(p.dark, 11)
						}
						return p.muted
					}),
				}
				if !liquid {
					buttonStyle = append(buttonStyle, s.Pressed(s.Scale(.94)))
				}
				button := ui.ButtonBase().Label(tab.label).Role(ui.RoleTab).Checked(selected).Style(buttonStyle...)
				if liquid {
					button.OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							for j := range iconPress {
								if j != i {
									iconPress[j].Set(0)
								}
							}
							pressed.Set(i)
							iconPress[i].Set(1)
							light.Set(mobileDockPressPoint(ev, i, buttonWidth(), track.Size().Get().Height))
						case ui.PointerRelease, ui.PointerCancel:
							if pressed.Peek() == i {
								pressed.Set(-1)
								iconPress[i].Set(0)
							}
						}
					})
				}
				button.OnClick(func() {
					choose(i, false)
				}).Children(func() {
					renderIcon := func() {
						icon := ui.Icon(func() *ui.SVG {
							if focused() {
								return tab.activeIcon
							}
							return tab.icon
						}).Style(s.Width(21), s.Height(21))
						if liquid {
							icon.Style(ui.LivePose(func() s.Transform {
								return s.Transform{Scale: 1 + mobileDockIconPress*iconPress[i].Get()}
							}))
						}
					}
					if tab.page == pageLibrary {
						ui.Box().Style(s.Width(21), s.Height(21), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							renderIcon()
							ui.Show(func() bool {
								a.downloadRevision()
								return a.downloads != nil && a.downloads.ActiveTaskCount() > 0
							}, func() {
								ui.Box().IgnoreInput(true).Style(
									s.Position(s.Absolute), s.Top(-2), s.Right(-3),
									s.Width(7), s.Height(7), s.Radius(999),
									s.Background(radixGreen(p.dark, 9)),
								)
							})
						})
						return
					}
					renderIcon()
				})
				buttons[i] = button
			}
			if liquid {
				lens := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(func() s.Length { return s.Px(buttonWidth()) }), s.Radius(22), ui.LivePose(lensPose), ui.LiveOpacity(func() float32 { return clamp01(glassLevel.Get()) }))
				lens.MaterialFunc(func() ui.Material {
					at := slide.Get()
					size := track.Size().Get()
					cellWidth := max(size.Width/float32(len(mobileTabs)), 1)
					travel := clamp1(slide.Velocity() * cellWidth / mobileDockTravelSpeed)
					pressLevel := press.Get()
					return mobileLiquidLensMaterial{
						press:  pressLevel,
						travel: travel,
						light:  mobileDockLensLight(light.Get(), at, pressLevel, travel, cellWidth, size.Height),
						dark:   p.dark,
					}
				})
			}
		})
		track.OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 {
				return false
			}
			at := index.Peek()
			switch k.Key {
			case ui.KeyRight, ui.KeyDown:
				at = (at + 1) % len(mobileTabs)
			case ui.KeyLeft, ui.KeyUp:
				at = (at - 1 + len(mobileTabs)) % len(mobileTabs)
			case ui.KeyHome:
				at = 0
			case ui.KeyEnd:
				at = len(mobileTabs) - 1
			default:
				return false
			}
			choose(at, true)
			return true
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
	body := func() {
		area := ui.ButtonBase().Label("正在播放").Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Overflow(s.Clip))
		offset, areaPress := a.mobileMiniSwipe(area, func() { a.setNowPlaying(true) })
		area.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(8), ui.LivePose(func() s.Transform {
				scale := float32(1)
				if !c.Preferences().ReduceMotion {
					scale = 1 - .025*clamp01(areaPress.Get())
				}
				return s.Transform{X: offset.Get(), Scale: scale}
			}), ui.LiveOpacity(func() float32 { return 1 - .35*clamp01(abs32(offset.Get())/100) })).Children(func() {
				type miniInfo struct {
					cover, title, subtitle string
				}
				ui.DynamicOn(func() miniInfo {
					a.viewRevision()
					tr := a.pl.Current()
					if tr == nil {
						return miniInfo{}
					}
					subtitle := tr.ArtistNames()
					if a.pl.Loading() {
						subtitle = "正在缓冲…"
					} else if err := a.pl.Err(); err != "" {
						subtitle = err
					}
					return miniInfo{tr.Album.PicURL, tr.Name, subtitle}
				}, func(info miniInfo) {
					if a.pl.Current() == nil {
						return
					}
					a.cover(info.cover, 128, 38, 19)
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
						musicText(info.title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Ellipsis("…"))
						musicText(info.subtitle).Style(s.FontSize(10.5), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
					})
				})
			})
		})
		a.mobileMiniPlayButton()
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
		surfaceStyle := append([]s.Attr{s.Height(mobileBarHeight), s.Padding(0, 9, 0, 8), s.Align(s.Center), s.Radius(mobileBarHeight / 2), s.BorderWidth(1), s.BorderColor(mobileLiquidBorder(p.dark))}, miniStyle...)
		mini = ui.Row().Style(surfaceStyle...).Material(glass.Glass{})
		mini.Children(body)
	} else {
		mini = a.mobileGlass(p.dark, mobileBarHeight/2, s.Padding(0, 9, 0, 8), body)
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

func (a *app) mobileMiniSwipe(area ui.Element, tap func()) (*ui.Animated, *ui.Animated) {
	c := ui.Current()
	offset := ui.NewAnimated(0, playerSpring)
	pressed := ui.NewAnimated(0, mobileDockPressMotion)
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
	releasePress := func() {
		if c.Preferences().ReduceMotion {
			pressed.Jump(0)
		} else {
			pressed.Set(0)
		}
	}
	area.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
		dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
		switch ev.Kind {
		case ui.PointerPress:
			start, dragged = ev.Window, false
			offset.Jump(0)
			if !c.Preferences().ReduceMotion {
				pressed.Set(1)
			}
		case ui.PointerMove:
			if !dragged && (abs32(dx) < 8 || abs32(dx) <= abs32(dy)) {
				return
			}
			if !dragged {
				releasePress()
			}
			dragged = true
			limit := float32(64)
			if !canSwitch() {
				limit = 0
			}
			offset.Jump(ui.Rubberband(dx, -limit, limit, 96))
			lastMove = c.Now()
		case ui.PointerRelease:
			releasePress()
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
			releasePress()
			if dragged {
				settle()
			}
		}
	}).OnClick(func() {
		if !dragged {
			tap()
		}
	})
	return offset, pressed
}

func (a *app) mobileSearchRoute(r route) {
	a.nowPlaying = false
	if a.route.page == pageSearch {
		a.show(r)
	} else {
		a.open(r)
	}
}

// mobileJumpToPlaylistTrack opens a playlist at one of its songs while keeping
// the search page in history, so Back returns there.
func (a *app) mobileJumpToPlaylistTrack(playlistID, trackID int64) {
	a.trackLocate = &trackLocateTarget{playlistID: playlistID, trackID: trackID}
	a.open(route{page: pagePlaylist, id: playlistID})
}

type mobileSearchTabsKey struct {
	shown bool
	kind  qqmusic.SearchType
	dark  bool
}

func (a *app) mobileSearchField() {
	safe := ui.Current().SafeArea()
	if a.searchDraft == nil {
		a.searchDraft = ui.NewSignal(a.query)
	}
	draft := a.searchDraft
	ui.Column().PassThrough(true).Style(s.Width(s.Fill)).Children(func() {
		// Sibling focus target outside the field so submitting, cancelling or
		// scrolling suggestions blurs the input and closes the soft keyboard.
		ui.Box().Focusable().FocusRing(false).Ref(&a.searchFocus).Style(s.Width(0), s.Height(0))
		ui.Row().PassThrough(true).Style(
			s.Dynamic(func() s.Attr { return s.Margin(10+safe.Get().Top, 16, 6, 16) }),
			s.Height(44), s.Align(s.Center), s.Gap(10),
		).Children(func() {
			field := ui.Row().Style(
				s.Grow(1), s.MinWidth(0), s.Padding(0, 4, 0, 14), s.Height(44), s.Align(s.Center), s.Gap(8), s.Radius(22),
				s.BorderWidth(1),
				s.Background(func() s.Color {
					a.viewRevision()
					if a.mobileSuggest.focused {
						if a.pal.dark {
							return radixSage(true, 3)
						}
						return radixPaper
					}
					if a.pal.dark {
						return radixPaper.Alpha(0.06)
					}
					return a.pal.hover
				}),
				s.BorderColor(func() s.Color {
					a.viewRevision()
					if a.mobileSuggest.focused {
						return a.pal.accent.Alpha(0.45)
					}
					if a.pal.dark {
						return radixPaper.Alpha(0.08)
					}
					return radixInk.Alpha(0.05)
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true}),
			)
			field.Children(func() {
				ui.Icon(iconSearch).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color {
					a.viewRevision()
					if a.mobileSuggest.focused {
						return radixGreen(a.pal.dark, 11)
					}
					return a.pal.muted
				}))
				input := ui.TextInputBase(draft).Placeholder("搜索").ReturnKey(ui.ReturnSearch)
				// Undo can restore the draft without firing the input's OnChange.
				ui.Watch(draft.Get, func(q, _ string) {
					a.query = q
					a.mobileSuggestChanged(q)
				})
				input.OnFocus(func(on bool) { a.mobileSuggestFocus(on) })
				input.OnTextKey(a.mobileSuggestKey)
				input.OnSubmit(a.action(func() { a.mobileSearchSubmit(input) }))
				a.searchInput = input
				input.Key("search").Ref(&a.searchBox).Label("搜索输入框").Style(s.Grow(1), s.MinWidth(0), s.Height(42), s.FontSize(15.5))
				ui.Show(func() bool { return draft.Get() != "" }, func() {
					ui.ButtonBase().Label("清空搜索").KeepFocus().FocusRing(false).Style(
						s.Width(40), s.Height(40), s.NoShrink(true), s.Radius(999),
						s.Align(s.Center), s.Justify(s.Center), s.Background(s.Transparent),
						s.Pressed(s.Opacity(.72), s.Scale(.92)),
						ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
					).OnClick(a.action(func() { a.mobileClearSearch(input) })).Children(func() {
						ui.Box().Style(
							s.Width(20), s.Height(20), s.Radius(999),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(func() s.Color { a.viewRevision(); return radixSage(a.pal.dark, 6) }),
						).Children(func() {
							ui.Icon(iconX).Style(
								s.Width(11), s.Height(11),
								s.TextColor(func() s.Color { a.viewRevision(); return radixSage(a.pal.dark, 11) }),
							)
						})
					})
				})
				ui.OnCleanup(func() {
					a.mobileSuggestLeave()
					a.dismissSuggestions()
				})
			})
			ui.Show(func() bool {
				a.viewRevision()
				return a.mobileSearchActive()
			}, func() {
				ui.ButtonBase().Label("取消").FocusRing(false).Style(
					s.Height(44), s.Padding(0, 4), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Pressed(s.Opacity(.55)),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true}),
				).OnClick(a.action(a.mobileCancelSearch)).Children(func() {
					ui.Text("取消").Style(
						s.FontSize(15), s.FontWeight(500),
						s.TextColor(func() s.Color { a.viewRevision(); return radixGreen(a.pal.dark, 11) }),
					)
				})
			})
		})
	})
}

func (a *app) mobileSearchTabs() {
	if a.route.query == "" {
		return
	}
	ui.Show(func() bool { return !a.selectionActive() }, func() {
		ui.Row().PassThrough(true).Style(s.Padding(0, 10), s.Height(mobileSearchTabsHeight), s.Align(s.Center)).Children(func() {
			for _, tab := range searchKinds {
				selected := tab.kind == a.route.kind
				b := ui.ButtonBase().Label(tab.label).AccessSelected(selected).Style(s.Height(36), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Radius(18))
				if selected {
					b.Style(s.Background(radixGreen(a.pal.dark, 3)), s.TextColor(radixGreen(a.pal.dark, 11)))
				}
				b.OnClick(func() { a.searchTab(tab.kind) }).Children(func() { ui.Text(tab.label).Style(s.FontSize(13), s.FontWeight(600)) })
			}
		})
	})
}
