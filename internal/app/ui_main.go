package app

import (
	"hash/fnv"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

const (
	sidebarWidth  = 232
	maxNavHistory = 64
)

func (a *app) view() {
	c := ui.Current()
	custom := func(t *ui.Theme) *ui.Theme {
		p := paletteFor(t)
		t.Accent, t.AccentText = p.accent, p.onAccent
		t.Selection = p.accent.Alpha(0.3)
		return t
	}
	c.SetThemes(custom(ui.LightTheme()), custom(ui.DarkTheme()))
	ui.Watch(func() bool { return c.Theme().Dark }, func(_, _ bool) {
		a.pal = paletteFor(c.Theme())
		a.refreshView()
	})
	c.Root().Style(s.Background(func() s.Color {
		if c.Vibrancy().Get() {
			return s.Transparent
		}
		a.viewRevision()
		return a.pal.bg
	}))
	a.mainView()
}

func (a *app) mainView() {
	c := ui.Current()
	dark := func() bool {
		a.viewRevision()
		return a.pal.dark
	}
	tabs := ui.NewAnimated(float32(a.route.tab), segmentMotion)
	a.collectionTabs = tabs
	ui.Watch(func() route {
		a.viewRevision()
		return a.route
	}, func(next, prev route) {
		if next.page == prev.page && next.id == prev.id {
			tabs.Set(float32(next.tab))
		} else {
			tabs.Jump(float32(next.tab))
		}
	})
	a.shortcuts()
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Hidden(func() bool {
			open, settled := a.npState()
			return open && settled
		}).Children(func() {
			ui.Column().Style(s.Width(sidebarWidth), s.Background(func() s.Color {
				a.viewRevision()
				p := a.pal
				switch {
				case a.settings.sidebarVibrancy() == mygo.VibrancyNone:
					return radixGray(p.dark, 3)
				case !c.Vibrancy().Get():
					return p.sidebar
				case a.acrylicSidebar(c):
					return radixGray(p.dark, 2).Alpha(0.5)
				}
				return s.Transparent
			})).Children(func() {
				ui.DynamicOn(func() sidebarPalette {
					a.viewRevision()
					return a.sidebarColors(c)
				}, func(sidebarPalette) { a.sidebar() })
			})
			ui.Box().Key("main").Style(s.Grow(1), s.Background(func() s.Color {
				a.viewRevision()
				return a.pal.bg
			}), s.BorderColor(func() s.Color {
				a.viewRevision()
				return a.sidebarColors(c).divider
			}), s.BorderWidth(0, 0, 0, 1)).Children(func() {
				ui.DynamicOn(func() route {
					a.viewRevision()
					return a.route
				}, func(r route) {
					switch r.page {
					case pageSettings:
						a.settingsPage()
						return
					case pageSquare:
						a.squarePage()
						return
					}
					a.content()
				})
				ui.DynamicOn(dark, func(bool) {
					a.pageTop()
					a.playerBar()
				})
			})
		})
		a.nowPlayingLayer()
	})
	ui.DynamicOn(dark, func(bool) {
		a.loginDialog()
		a.playlistNameDialog()
		a.deletePlaylistDialog()
	})
	ui.Watch(a.viewRevision, func(_, _ uint64) {
		if a.toast != "" {
			c.Toast(a.toast)
			a.toast = ""
		}
		a.syncWindows()
	})
	a.toastViewport()
	a.cacheMigrationOverlay(true)
}

func (a *app) shortcuts() {
	c := ui.Current()
	guard := func(fn func()) func() {
		return func() {
			if !a.cacheMoving {
				fn()
			}
		}
	}
	ui.Shortcut(0, ui.KeyBack, guard(a.back))
	ui.Shortcut(0, ui.KeyForward, guard(a.goForward))
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, guard(a.back))
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, guard(a.goForward))
	ui.Shortcut(ui.Cmd, ui.KeyF, guard(func() {
		a.setNowPlaying(false)
		// The sidebar becomes focusable after the Now Playing bindings update.
		c.Post(func() { a.searchBox.Focus() })
	}))
	ui.Shortcut(0, ui.KeySpace, func() {
		if !a.cacheMoving && !a.searchBox.Focused() && !a.settingsPane.FocusWithin() &&
			!a.lyricsSizeOpen && !a.lyricsSizeTrigger.Focused() && !a.square.tagsOpen && !a.square.tagsTrigger.Focused() {
			a.pl.TogglePlay()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, guard(func() {
		a.setNowPlaying(false)
	}))
	for i, tab := range npTabs {
		ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), guard(func() {
			if a.nowPlaying && a.pl.Current() != nil {
				a.choosePane(tab.pane)
			}
		}))
	}
}

func pushNavStack(stack []route, r route) []route {
	stack = append(stack, r)
	if len(stack) > maxNavHistory {
		copy(stack, stack[len(stack)-maxNavHistory:])
		clear(stack[maxNavHistory:])
		stack = stack[:maxNavHistory]
	}
	return stack
}

// prunePageStates drops scroll states and shelf snapshots for routes no longer
// reachable from the active page or Back/Forward history.
func (a *app) prunePageStates() {
	if len(a.pageStates) <= 1 {
		return
	}
	keep := make(map[route]struct{}, 1+len(a.history)+len(a.forward))
	keep[a.route] = struct{}{}
	for _, r := range a.history {
		keep[r] = struct{}{}
	}
	for _, r := range a.forward {
		keep[r] = struct{}{}
	}
	for r := range a.pageStates {
		if _, ok := keep[r]; !ok {
			delete(a.pageStates, r)
		}
	}
}

// go opens a page, remembering the one before for the back button, and
// closes Now Playing over it, though it is the page open.
func (a *app) open(r route) {
	a.nowPlaying = false
	a.queueOpen = false
	if r == a.route {
		a.refreshView()
		return
	}
	a.history, a.forward = pushNavStack(a.history, a.route), nil
	a.show(r)
}

// show shows the page of r.
func (a *app) show(r route) {
	a.queueOpen = false
	if a.route.page == pageSquare && r.page != pageSquare {
		a.square.tagsOpen = false
	}
	a.route = r
	a.prunePageStates()
	if r.page == pageSearch {
		a.query, a.searched = r.query, r
		if a.searchDraft != nil {
			a.searchDraft.Set(a.query)
		}
	}
	a.load(r)
	a.refreshView()
}

// load loads what the page of r shows, unless it has.
func (a *app) load(r route) {
	switch r.page {
	case pageHome:
		a.freshenHome()
	case pagePlaylist:
		a.loadPlaylist(r.id, false)
		if r.tab == 1 && a.isLikedPlaylist(r.id) {
			a.loadLikedAlbums(false)
		}
	case pageSearch:
		a.loadSearch(r, false)
	case pageArtist:
		a.loadArtist(r.id)
	case pageAlbum:
		a.loadAlbum(r.id)
	case pageUser:
		a.loadUser(r.id)
	case pagePurchased:
		a.loadPurchased(r.tab, false)
	case pageSettings:
		a.measureCache()
	case pageSquare:
		a.loadSquare()
	}
}

// back goes to the page before, as the back button of a mouse does, or
// closes Now Playing, which covers the pages.
func (a *app) back() {
	if a.nowPlaying {
		a.setNowPlaying(false)
		return
	}
	if len(a.history) == 0 {
		return
	}
	a.forward = pushNavStack(a.forward, a.route)
	r := a.history[len(a.history)-1]
	a.history[len(a.history)-1] = route{}
	a.history = a.history[:len(a.history)-1]
	a.show(r)
}

// goForward goes to the page back left, as the forward button of a mouse
// does.
func (a *app) goForward() {
	if len(a.forward) == 0 {
		return
	}
	a.history = pushNavStack(a.history, a.route)
	r := a.forward[len(a.forward)-1]
	a.forward[len(a.forward)-1] = route{}
	a.forward = a.forward[:len(a.forward)-1]
	a.nowPlaying = false
	a.show(r)
}

type sidebarNavKey struct {
	page          pageKind
	id            int64
	searchedQuery string
	searchedKind  qqmusic.SearchType
	mineDigest    uint64
	savedDigest   uint64
}

func playlistListDigest(lists []qqmusic.Playlist) uint64 {
	if len(lists) == 0 {
		return 0
	}
	h := fnv.New64a()
	var buf [16]byte
	for i := range lists {
		pl := &lists[i]
		id := uint64(pl.ID)
		spec := uint64(pl.SpecialType)
		for k := range 8 {
			buf[k] = byte(id >> (k * 8))
			buf[8+k] = byte(spec >> (k * 8))
		}
		_, _ = h.Write(buf[:])
		_, _ = h.Write([]byte(pl.Name))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(pl.Cover()))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

func (a *app) sidebarNavKey() sidebarNavKey {
	a.viewRevision()
	var id int64
	if a.route.page == pagePlaylist {
		id = a.route.id
	}
	return sidebarNavKey{
		page:          a.route.page,
		id:            id,
		searchedQuery: a.searched.query,
		searchedKind:  a.searched.kind,
		mineDigest:    playlistListDigest(a.mine),
		savedDigest:   playlistListDigest(a.saved),
	}
}

func (a *app) sidebar() {
	// Under the window buttons where they sit over the sidebar, as the
	// traffic lights do; elsewhere, as close to the top as to the sides.
	c := ui.Current()
	top := float32(14)
	// Where nothing in it takes the press, the sidebar moves the window, as
	// the title bar it reaches up into would.
	side := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
		pad := top
		if c.TitleBar().Get().Left > 0 {
			pad = topBarFor(c) + 4
		}
		return s.Padding(pad, 14, 14, 14)
	}), s.Gap(4)).DragWindow()
	glide := hoverGlide(side, a.sidebarColorsPeek(c).hoverFill, 8, 220*time.Millisecond, 0, 0)
	if a.navScroll == nil {
		a.navScroll = ui.NewScrollState()
	}
	side.Children(func() {
		a.searchField()

		nav := ui.ScrollView().Key("nav").TrackScroll(a.navScroll).Style(s.Grow(1), s.Margin(0, -6), s.Padding(0, 6), s.Gap(4))
		navGlide := glide.within(nav)
		nav.Children(func() {
			ui.DynamicOn(a.sidebarNavKey, func(sidebarNavKey) {
				allowHover := true
				a.navItem(iconHome, "首页", route{page: pageHome}, allowHover, navGlide)
				a.navItem(iconDaily, "每日推荐", route{page: pageDaily}, allowHover, navGlide)
				a.navItem(iconRadio, "电台", route{page: pageFM}, allowHover, navGlide)
				a.navItem(iconCharts, "排行榜", route{page: pageCharts}, allowHover, navGlide)
				a.navItem(iconPurchased, "已购音乐", route{page: pagePurchased, tab: purchasedAlbums}, allowHover, navGlide)
				if a.searched.query != "" {
					a.navItem(iconSearch, "搜索结果", a.searched, allowHover, navGlide)
				}
				a.myPlaylists("我的歌单", a.mine, true, &a.mineCollapsed, allowHover, navGlide)
				a.myPlaylists("收藏的歌单", a.saved, false, &a.savedCollapsed, allowHover, navGlide)
			})
		})

		ui.Box().Key("sidebar-settings-row").Style(s.Width(s.Fill), s.Height(34)).Children(func() {
			ui.DynamicOn(func() bool {
				a.viewRevision()
				return a.route.page == pageSettings
			}, func(_ bool) {
				a.navItem(iconSettings, "设置", route{page: pageSettings}, true, glide).Style(s.Width(s.Fill))
			})
			a.sidebarUpdateButton()
		})
		type accountView struct {
			profile *qqmusic.Profile
			restore accountRestoreState
			dark    bool
		}
		ui.DynamicOn(func() accountView {
			a.viewRevision()
			return accountView{a.profile, a.accountRestore, a.pal.dark}
		}, func(_ accountView) {
			a.accountRow(glide)
		})
	})
}

func (a *app) navItem(icon *ui.SVG, label string, r route, allowHover bool, glide *hoverGlideTarget) ui.Element {
	p := a.pal
	routeSelected := a.route.page == r.page
	selected := func() bool { return routeSelected && !a.npOpenFlag() }
	b := ui.ButtonBase().Key(label).Style(s.Height(34), s.Padding(0, 9, 0, 9), s.Gap(10), s.Radius(8), s.Align(s.Center), s.Justify(s.Start)).FocusRing(false).Label(label)
	glide.bind(b, selected, func() bool { return allowHover })
	a.styleSidebarItem(b, selected, allowHover)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17), s.When(selected, s.TextColor(p.accent)))
		ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true))
	})
	b.OnClick(a.action(func() {
		if r.page == pageSettings {
			a.openSettings()
		} else {
			a.open(r)
		}
	}))
	return b
}

// styleSidebarItem gives navigation and playlists the same selection cue,
// distinct from hover across solid, Mica and Acrylic surfaces.
func (a *app) styleSidebarItem(b ui.Element, selected func() bool, allowHover bool) {
	p := a.pal
	selectedStyle := s.Of(s.Background(a.sidebarColorsPeek(ui.Current()).selectedBg), s.TextColor(p.text))
	restingStyle := s.Of(s.Background(s.Transparent), sidebarForeground(p, p.muted.Mix(p.text, 0.22), allowHover))
	// Keep the existing inset without drawing a frame around the selection.
	b.Checked(selected).Style(s.BorderWidth(1), s.BorderColor(s.Transparent), s.Dynamic(func() s.Attr {
		if selected() {
			return selectedStyle
		}
		return restingStyle
	}))
}

func sidebarForeground(p palette, resting s.Color, allowHover bool) s.Attr {
	attrs := s.Of(s.TextColor(resting), s.FocusVisible(s.TextColor(p.text)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
	if allowHover {
		attrs = s.Of(attrs, s.Hover(s.TextColor(p.text)))
	}
	return attrs
}

type sidebarPalette struct {
	hoverFill     s.Color
	selectedBg    s.Color
	accountOpenBg s.Color
	searchBg      s.Color
	searchHoverBg s.Color
	searchBorder  s.Color
	searchFocusBg s.Color
	divider       s.Color
}

// sidebarColors returns material-aware neutral overlays for solid, Mica and
// Acrylic sidebars in both light and dark appearances.
func (a *app) sidebarColors(c *ui.Context) sidebarPalette {
	return a.sidebarColorsFor(c.Vibrancy().Get())
}

// sidebarColorsPeek reads sidebar colors without subscribing to Vibrancy; use
// inside subtrees already rebuilt by sidebarColors.
func (a *app) sidebarColorsPeek(c *ui.Context) sidebarPalette {
	return a.sidebarColorsFor(c.Vibrancy().Peek())
}

func (a *app) sidebarColorsFor(vibrancyActive bool) sidebarPalette {
	dark := a.pal.dark
	vibrancy := a.settings.sidebarVibrancy()
	solid := vibrancy == mygo.VibrancyNone || !vibrancyActive
	acrylic := !solid && runtime.GOOS == "windows" && vibrancy == mygo.VibrancyAcrylic

	if !dark {
		switch {
		case solid:
			return sidebarPalette{
				hoverFill:     radixInk.Alpha(0.05),
				selectedBg:    radixInk.Alpha(0.095),
				accountOpenBg: radixInk.Alpha(0.065),
				searchBg:      radixPaper.Alpha(0.82),
				searchHoverBg: radixPaper.Alpha(0.92),
				searchBorder:  radixInk.Alpha(0.10),
				searchFocusBg: radixPaper,
				divider:       radixInk.Alpha(0.08),
			}
		case acrylic:
			return sidebarPalette{
				hoverFill:     radixInk.Alpha(0.065),
				selectedBg:    radixInk.Alpha(0.11),
				accountOpenBg: radixInk.Alpha(0.075),
				searchBg:      radixInk.Alpha(0.04),
				searchHoverBg: radixInk.Alpha(0.065),
				searchBorder:  s.Transparent,
				searchFocusBg: radixPaper.Alpha(0.72),
				divider:       radixInk.Alpha(0.07),
			}
		default: // Mica and macOS translucent sidebar
			return sidebarPalette{
				hoverFill:     radixInk.Alpha(0.055),
				selectedBg:    radixInk.Alpha(0.10),
				accountOpenBg: radixInk.Alpha(0.07),
				searchBg:      radixPaper.Alpha(0.74),
				searchHoverBg: radixPaper.Alpha(0.88),
				searchBorder:  radixInk.Alpha(0.10),
				searchFocusBg: radixPaper,
				divider:       radixInk.Alpha(0.07),
			}
		}
	}

	switch {
	case solid:
		return sidebarPalette{
			hoverFill:     radixPaper.Alpha(0.065),
			selectedBg:    radixPaper.Alpha(0.115),
			accountOpenBg: radixPaper.Alpha(0.08),
			searchBg:      radixPaper.Alpha(0.06),
			searchHoverBg: radixPaper.Alpha(0.085),
			searchBorder:  radixPaper.Alpha(0.09),
			searchFocusBg: radixGray(true, 1),
			divider:       radixPaper.Alpha(0.08),
		}
	case acrylic:
		return sidebarPalette{
			hoverFill:     radixPaper.Alpha(0.075),
			selectedBg:    radixPaper.Alpha(0.125),
			accountOpenBg: radixPaper.Alpha(0.09),
			searchBg:      radixPaper.Alpha(0.048),
			searchHoverBg: radixPaper.Alpha(0.075),
			searchBorder:  s.Transparent,
			searchFocusBg: radixGray(true, 1).Alpha(0.60),
			divider:       radixPaper.Alpha(0.075),
		}
	default: // Mica and macOS translucent sidebar
		return sidebarPalette{
			hoverFill:     radixPaper.Alpha(0.07),
			selectedBg:    radixPaper.Alpha(0.12),
			accountOpenBg: radixPaper.Alpha(0.085),
			searchBg:      radixPaper.Alpha(0.065),
			searchHoverBg: radixPaper.Alpha(0.09),
			searchBorder:  radixPaper.Alpha(0.09),
			searchFocusBg: radixGray(true, 1).Alpha(0.72),
			divider:       radixPaper.Alpha(0.075),
		}
	}
}

func (a *app) acrylicSidebar(c *ui.Context) bool {
	return runtime.GOOS == "windows" && a.settings.sidebarVibrancy() == mygo.VibrancyAcrylic && c.Vibrancy().Get()
}

// playerBarHeight is the height of the player along the foot of the pages.
const playerBarHeight = 84

// pageGap is the room between the bar over a page and its content.
const pageGap = 12

// insets returns the room the bars over a page take at its top and its
// bottom: pages pad their content by it, and scroll under the bars.
func (a *app) insets() (top, bottom float32) {
	return pageInsets(ui.Current())
}

func pageInsets(c *ui.Context) (top, bottom float32) {
	top = topBarFor(c)
	if runtime.GOOS == "darwin" {
		// The edge reaches a little below the traffic lights' strip.
		top += topEdgePad
	}
	return top, playerBarHeight
}

// topEdgePad is the room the edge over a page leaves below the strip, on
// macOS.
const topEdgePad = 6

// buttonsHeight is the height of the window buttons off macOS, which fill
// the edge over a page.
const buttonsHeight = topBarHeight + topEdgePad

// topBar returns the height of the strip along the top of the window, as
// tall as the window buttons and the room above and below them, which
// what sits in it centers on.
func topBar() float32 {
	return topBarFor(ui.Current())
}

func topBarFor(c *ui.Context) float32 {
	if runtime.GOOS != "darwin" {
		// The whole edge, which the buttons fill: what sits in the strip
		// centers on their glyphs.
		return buttonsHeight
	}
	return max(c.TitleBar().Get().Height, topBarHeight)
}

// topBarHeight is the least height of the strip along the top.
const topBarHeight = 40

func (a *app) pageScrollSignal() *ui.Signal[*ui.ScrollState] {
	if a.activePageScroll == nil {
		a.activePageScroll = ui.NewSignal[*ui.ScrollState](nil)
	}
	return a.activePageScroll
}

func (a *app) setPageScroll(state *ui.ScrollState) {
	r := a.route
	ui.Current().Post(func() {
		if r == a.route {
			a.pageScrollSignal().Set(state)
		}
	})
}

func (a *app) topEdge() bool {
	scroll := a.pageScrollSignal().Get()
	return scroll != nil && scroll.Y() > 0.5
}

func (a *app) bottomEdge() bool {
	scroll := a.pageScrollSignal().Get()
	return scroll != nil && scroll.Y() < scroll.MaxY()-0.5
}

// edgeShown returns how much of a scroll edge shows over el: fully while
// content is under its bar, and none at rest, as AppKit shows its edges.
func edgeShown(under func() bool) *ui.Animated {
	return ui.AnimateTo(func() float32 {
		if under() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 180 * time.Millisecond})
}

// pageTop is the strip over the top of a page, frosting what scrolls under
// it as macOS 26's hard scroll edge does: it drags the window, and holds
// the back button once there is a page to go back to.
func (a *app) pageTop() {
	c := ui.Current()
	shown := edgeShown(a.topEdge)
	ui.Box().Key("top-edge").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(func() s.Length {
		top, _ := pageInsets(c)
		return s.Px(top)
	}), ui.LiveOpacity(shown)).DragWindow().
		Material(glass.ScrollEdge{Hard: true, Background: a.pal.bg})
	ui.DynamicOn(func() [2]bool {
		a.viewRevision()
		return [2]bool{len(a.history) > 0, len(a.forward) > 0}
	}, func(nav [2]bool) {
		if !nav[0] && !nav[1] {
			return
		}
		ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(20), s.Height(func() s.Length { return s.Px(topBarFor(c)) }), s.Align(s.Center)).Children(func() {
			iconButton(iconBack, 18, a.pal.muted, "返回").Disabled(!nav[0]).
				Style(s.Disabled(s.Opacity(0.35))).OnClick(a.action(a.back))
			if nav[1] {
				iconButton(iconForward, 18, a.pal.muted, "前进").OnClick(a.action(a.goForward))
			}
		})
	})
}

func (a *app) content() {
	c := ui.Current()
	type contentKey struct {
		rev          uint64
		size         ui.Size
		reduceMotion bool
	}
	var shown contentKey
	var haveShown bool
	np := a.npReadState()
	pulled := ui.NewMemo(func() bool {
		return np.shift.Get() != 0
	})
	settled := ui.NewMemo(func() bool {
		return np.progress.Get() >= 1 && np.shift.Get() == 0 && !np.held.Get()
	})
	ui.DynamicOn(func() contentKey {
		rev := a.viewRevision()
		size := c.Size().Get()
		reduceMotion := c.Preferences().ReduceMotion
		if a.npOpenTarget() && !pulled.Get() && haveShown &&
			(size == shown.size && reduceMotion == shown.reduceMotion || settled.Get()) {
			return shown
		}
		shown = contentKey{rev: rev, size: size, reduceMotion: reduceMotion}
		haveShown = true
		return shown
	}, func(contentKey) {
		a.renderContent()
	})
}

func (a *app) renderContent() {
	a.setPageScroll(nil)
	switch a.route.page {
	case pageHome:
		a.homePage()
	case pageDaily:
		a.dailyPage()
	case pageCharts:
		a.chartsPage()
	case pagePlaylist:
		a.playlistPage()
	case pageSearch:
		a.searchPage()
	case pageFM:
		a.fmPage()
	case pageArtist:
		a.artistPage()
	case pageAlbum:
		a.albumPage()
	case pageUser:
		a.userPage()
	case pagePurchased:
		a.purchasedPage()
	case pageSettings:
		a.settingsPage()
	case pageSongShelf:
		a.songShelfPage()
	case pageSquare:
		a.squarePage()
	}
}

// centered shows a message, with a retry button if retry is set: what a
// page shows in place of what failed to load.
func (a *app) centered(err string, retry func()) {
	top, bottom := a.insets()
	ui.Column().Style(s.Grow(1), s.Padding(top, 0, bottom, 0), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		ui.Text(err).Style(s.TextColor(a.pal.muted), s.FontSize(13))
		if retry != nil {
			ui.Button("重试").OnClick(a.action(retry))
		}
	})
}

// Loading what the pages show.

var (
	homeFeatured    = qqmusic.FeaturedPlaylists
	homeCharts      = qqmusic.Charts
	homeDaily       = qqmusic.DailySongs
	homeRecommended = qqmusic.RecommendedPlaylists
)

type homeLoad struct {
	gen              int
	at               time.Time
	pending          int
	cataloguePending int
	catalogueOK      bool
}

func (h *homeLoad) answered(a *app, apply func(), err error, catalogue bool) {
	if h.gen != a.homeGen {
		return
	}
	if err == nil {
		apply()
	}
	if catalogue {
		h.cataloguePending--
		h.catalogueOK = h.catalogueOK || err == nil
		if h.cataloguePending == 0 {
			if h.catalogueOK {
				a.homeAt = h.at
			} else if len(a.featured) == 0 && len(a.charts) == 0 {
				a.homeErr = "无法连接 QQ 音乐，请检查网络"
			}
		}
	}
	h.pending--
	a.homeLoading = h.pending > 0
}

func (a *app) loadHome() {
	if a.pl != nil && a.pl.Cache != nil {
		a.loadCachedHome()
		return
	}
	a.homeLoading, a.homeErr = true, ""
	a.homeGen++
	a.loadSongShelves()
	signedIn := a.profile != nil
	h := &homeLoad{gen: a.homeGen, at: time.Now(), pending: 3, cataloguePending: 2}
	if signedIn {
		h.pending++
	}
	featured, charts, daily, recommended := homeFeatured, homeCharts, homeDaily, homeRecommended
	go func() {
		lists, err := featured(30)
		a.post(func() { h.answered(a, func() { a.featured = lists }, err, true) })
	}()
	go func() {
		lists, err := charts()
		a.post(func() { h.answered(a, func() { a.charts = lists }, err, true) })
	}()
	go func() {
		songs, err := daily()
		a.post(func() { h.answered(a, func() { a.daily = songs }, err, false) })
	}()
	if signedIn {
		go func() {
			lists, err := recommended()
			a.post(func() { h.answered(a, func() { a.recPlaylists = lists }, err, false) })
		}()
	}
}

// freshenHome loads the home page again once NetEase has picked the day's
// songs anew since it last did: the app may stay open overnight.
func (a *app) freshenHome() {
	if !a.homeLoading && !a.homeAt.IsZero() && dailyRenewed(a.homeAt, time.Now()) {
		a.loadHome()
	}
}

// beijing is NetEase's time, without daylight saving.
var beijing = time.FixedZone("CST", 8*60*60)

// dailyRenewed reports whether NetEase has picked new daily songs between
// loaded and now. It does at 6:00, Beijing time.
func dailyRenewed(loaded, now time.Time) bool {
	b := now.In(beijing)
	six := time.Date(b.Year(), b.Month(), b.Day(), 6, 0, 0, 0, beijing)
	if b.Before(six) {
		six = six.AddDate(0, 0, -1)
	}
	return loaded.Before(six)
}

func firstPlayable(tracks []qqmusic.Track) int {
	for i := range tracks {
		if tracks[i].Playable() {
			return i
		}
	}
	return 0
}
