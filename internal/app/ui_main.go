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
	c.SetThemes(applyAppTheme(ui.LightTheme()), applyAppTheme(ui.DarkTheme()))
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
	if a.mobile {
		a.mobileView()
		return
	}
	a.mainView()
}

func (a *app) mainView() {
	c := ui.Current()
	dark := func() bool {
		a.viewRevision()
		return a.pal.dark
	}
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
				type pageKey struct {
					route
					searchDark bool
				}
				ui.DynamicOn(func() pageKey {
					a.viewRevision()
					r := a.route
					searchDark := false
					if r.page == pageSearch {
						// Keep the desktop search header and its field mounted while
						// the query, tabs and results change underneath.
						r = route{page: pageSearch}
						searchDark = a.pal.dark
					}
					return pageKey{route: r, searchDark: searchDark}
				}, func(key pageKey) {
					switch key.page {
					case pageSearch:
						a.searchDesktopPage()
						return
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
					a.selectionTopBar()
					a.selectionActionBar()
					a.playerBar()
				})
			})
		})
		a.nowPlayingLayer()
	})
	ui.DynamicOn(dark, func(bool) {
		a.loginDialog()
		a.signOutDialog()
		a.playlistNameDialog()
		a.playlistEditorDialog()
		a.deletePlaylistDialog()
		a.batchConfirmDialog()
	})
	ui.Watch(a.viewRevision, func(_, _ uint64) {
		if a.toast != "" {
			a.showToast(c, a.toast)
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
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, guard(a.back))
	ui.Shortcut(ui.Cmd, ui.KeyF, guard(func() {
		a.setNowPlaying(false)
		a.openSearch()
		c.Post(func() {
			if a.route.page == pageSearch && a.searchInput != nil {
				a.searchBox.Focus()
				a.searchInput.SetTextSelection(0, len(a.query))
			}
		})
	}))
	ui.Shortcut(0, ui.KeySpace, func() {
		if !a.cacheMoving && !a.login.open && !a.searchBox.Focused() && !a.settingsPane.FocusWithin() &&
			!a.lyricsSizeOpen && !a.lyricsSizeTrigger.Focused() && !a.square.tagsOpen && !a.square.tagsTrigger.Focused() {
			a.pl.TogglePlay()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyA, guard(func() {
		if !a.login.open && !a.signOutOpen && !a.naming.open && !a.playlistEditor.open && !a.deleting.open &&
			!a.selectionConfirmOpen() && !a.nowPlaying && !a.queueOpen &&
			!a.searchBox.Focused() && !a.settingsPane.FocusWithin() &&
			!a.lyricsSizeOpen && !a.lyricsSizeTrigger.Focused() &&
			a.isCurrentListSelectable() {
			a.selectAllCurrent()
		}
	}))
	ui.Shortcut(0, ui.KeyEscape, guard(func() {
		if a.selectionConfirmOpen() {
			a.closeBatchConfirm()
			return
		}
		if a.selectionActivePeek() {
			a.exitSelection()
			return
		}
		if !a.nowPlaying && a.route.page == pageSearch && a.searchBox.Focused() {
			a.query = a.route.query
			if a.searchDraft != nil {
				a.searchDraft.Set(a.query)
			}
			a.searchFocus.Focus()
			return
		}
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
		// Keep the sidebar root even when dropping the oldest detail.
		copy(stack[1:], stack[2:])
		clear(stack[maxNavHistory:])
		stack = stack[:maxNavHistory]
	}
	return stack
}

// prunePageStates drops scroll states and shelf snapshots for routes no longer
// reachable from the active page or its parents.
func (a *app) prunePageStates() {
	if len(a.pageStates) == 0 {
		return
	}
	keep := make(map[route]struct{}, 1+len(a.history))
	keep[a.route] = struct{}{}
	for _, r := range a.history {
		keep[r] = struct{}{}
	}
	for r := range a.pageStates {
		if r.page == pageSearch && a.root().page == pageSearch && r.query == a.searched.query {
			continue
		}
		if _, ok := keep[r]; !ok {
			delete(a.pageStates, r)
		}
	}
}

func (a *app) root() route {
	if len(a.history) > 0 {
		return a.history[0]
	}
	return a.route
}

// switchRoot starts a fresh sidebar visit. Search results live separately
// from the scroll positions of the pages that displayed them.
func (a *app) switchRoot(r route) {
	a.nowPlaying, a.queueOpen = false, false
	if a.mobile {
		a.mobileSuggestReset()
	}
	if len(a.history) == 0 && a.route == r {
		a.refreshView()
		return
	}
	a.history = nil
	clear(a.pageStates)
	a.likedScroll = likedScrollState{}
	a.purchasedScroll = [2]listScrollState{}
	clear(a.square.scrolls)
	a.show(r)
}

// open drills into content, even for playlists also listed in the sidebar.
func (a *app) open(r route) {
	a.nowPlaying = false
	a.queueOpen = false
	if r == a.route {
		a.refreshView()
		return
	}
	a.history = pushNavStack(a.history, a.route)
	a.show(r)
}

// show shows the page of r.
func (a *app) show(r route) {
	a.queueOpen = false
	if a.route.page != r.page || a.route.id != r.id || a.route.tab != r.tab || a.route.kind != r.kind || a.route.query != r.query {
		a.clearSelection()
	}
	if a.route.page == pageSquare && r.page != pageSquare {
		a.square.tagsOpen = false
	}
	if a.route.page != r.page || a.route.id != r.id {
		for _, slide := range a.segmentSlides {
			slide.pending = false
		}
	}
	enteringHome := a.route.page != pageHome && r.page == pageHome
	if a.trackLocate != nil && (r.page != pagePlaylist || r.id != a.trackLocate.playlistID) {
		a.trackLocate = nil
	}
	a.route = r
	if r.page == pageSearch {
		a.searched = r
		if !a.mobile || !a.mobileRestoreSuggestionDraft() {
			a.query = r.query
			if a.searchDraft != nil {
				a.searchDraft.Set(a.query)
			}
		}
	}
	a.prunePageStates()
	if enteringHome {
		a.applyHomePending()
	}
	a.load(r)
	a.refreshView()
}

// load loads what the page of r shows, unless it has.
func (a *app) load(r route) {
	switch r.page {
	case pageHome, pageDaily:
		a.freshenHome()
	case pagePlaylist:
		a.loadPlaylist(r.id, false)
		if r.tab == 1 && a.isLikedPlaylist(r.id) {
			a.loadLikedAlbums(false)
		}
	case pageLikedAlbums:
		a.loadLikedAlbums(false)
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
		if a.mobile {
			a.mobileEnterSettings()
		}
	case pageLibrary:
		if a.mobile {
			a.mobileEnterLibrary()
		}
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
	a.popPage()
}

func (a *app) popPage() {
	r := a.history[len(a.history)-1]
	a.history[len(a.history)-1] = route{}
	a.history = a.history[:len(a.history)-1]
	a.show(r)
}

type sidebarNavKey struct {
	mineDigest  uint64
	savedDigest uint64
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
	return sidebarNavKey{
		mineDigest:  playlistListDigest(a.mine),
		savedDigest: playlistListDigest(a.saved),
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
	colors := a.sidebarColorsPeek(c)
	sel := a.sidebarSelection()
	glide := hoverGlideWith(side, colors.hoverFill, 8, 220*time.Millisecond, 0, 0, func(p *ui.Painter, r ui.Rect) {
		sel.paint(p, r, side, colors.selectedBg, 8)
	})
	ui.Effect(func() {
		sel.current.Get()
		side.Repaint()
	})
	if a.navScroll == nil {
		a.navScroll = ui.NewScrollState()
	}
	side.Children(func() {
		nav := ui.ScrollView().Key("nav").TrackScroll(a.navScroll).ScrollbarStyle(compactScrollbarStyle()).Style(s.Grow(1), s.Margin(0, -6), s.Padding(0, 6), s.Gap(4))
		navGlide := glide.within(nav)
		navPick := sel.within(nav)
		nav.Children(func() {
			ui.DynamicOn(a.sidebarNavKey, func(sidebarNavKey) {
				allowHover := true
				a.navItem(iconHome, iconHomeActive, "首页", route{page: pageHome}, allowHover, navGlide, navPick)
				a.navItem(iconSearch, iconSearchActive, "搜索", route{page: pageSearch}, allowHover, navGlide, navPick)
				a.navItem(iconRadio, iconRadioActive, "电台", route{page: pageFM}, allowHover, navGlide, navPick)
				a.navItem(iconCharts, iconChartsActive, "排行榜", route{page: pageCharts}, allowHover, navGlide, navPick)
				a.navItem(iconRecent, iconRecentActive, "最近播放", route{page: pageRecent}, allowHover, navGlide, navPick)
				a.navItem(iconDownload, iconDownloadActive, "本地与下载", route{page: pageLocal}, allowHover, navGlide, navPick)
				a.navItem(iconPurchased, iconPurchasedActive, "已购音乐", route{page: pagePurchased, tab: purchasedAlbums}, allowHover, navGlide, navPick)
				a.myPlaylists("我的歌单", a.mine, true, &a.mineCollapsed, allowHover, navGlide, navPick)
				a.myPlaylists("收藏的歌单", a.saved, false, &a.savedCollapsed, allowHover, navGlide, navPick)
			})
		})

		ui.Box().Key("sidebar-settings-row").Style(s.Width(s.Fill), s.Height(34)).Children(func() {
			a.navItem(iconSettings, iconSettingsActive, "设置", route{page: pageSettings}, true, glide, sel.unclipped()).Style(s.Width(s.Fill))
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

func (a *app) navItem(icon, activeIcon *ui.SVG, label string, r route, allowHover bool, glide *hoverGlideTarget, pick sidebarPickTarget) ui.Element {
	p := a.pal
	selected := func() bool {
		a.viewRevision()
		return a.root().page == r.page && !a.npOpenFlag()
	}
	b := ui.ButtonBase().Key(label).Style(s.Height(34), s.Padding(0, 9, 0, 9), s.Gap(10), s.Radius(8), s.Align(s.Center), s.Justify(s.Start)).FocusRing(false).Label(label)
	hovered := glide.bind(b, selected, func() bool { return allowHover })
	pick.bind(b, selected)
	a.styleSidebarItem(b, selected, allowHover)
	b.Children(func() {
		resting := p.muted.Mix(p.text, 0.22)
		ui.Icon(func() *ui.SVG {
			if selected() && activeIcon != nil {
				return activeIcon
			}
			return icon
		}).Style(s.Width(18), s.Height(18), s.TextColor(func() s.Color {
			if selected() {
				return p.accent
			}
			if hovered() || b.FocusVisible() {
				return p.text
			}
			return resting
		}), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
		ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if r.page == pageLocal {
			ui.DynamicOn(func() int {
				a.downloadRevision()
				if a.downloads == nil {
					return 0
				}
				return a.downloads.TaskCount()
			}, func(count int) {
				if count <= 0 {
					return
				}
				ui.Box().Key("download-badge").Style(
					s.MinWidth(18), s.Height(18), s.Padding(0, 5), s.Radius(999),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(p.accent.Alpha(0.14)),
				).Children(func() {
					ui.Textf("%d", count).Style(s.FontSize(10.5), s.FontWeight(700), s.FontFeatures("tnum"), s.TextColor(p.accent))
				})
			})
		}
	})
	b.OnClick(a.action(func() {
		if r.page == pageSearch {
			a.openSearch()
			ui.Current().Post(func() { a.searchBox.Focus() })
		} else if r.page == pageSettings {
			a.openSettings()
		} else if r.page == pageLocal && a.downloads != nil && a.downloads.HasTasks() {
			if a.root().page == pageLocal && a.route.page == pageLocal {
				if a.route.tab != localDownloading {
					a.clearSelection()
					a.route.tab = localDownloading
					a.refreshView()
				}
				return
			}
			a.switchRoot(route{page: pageLocal, tab: localDownloading})
		} else {
			a.switchRoot(r)
		}
	}))
	return b
}

// styleSidebarItem gives navigation and playlists the same selection cue,
// distinct from hover across solid, Mica and Acrylic surfaces. The sliding
// pill paints the selection background; this animates the row foreground.
func (a *app) styleSidebarItem(b ui.Element, selected func() bool, allowHover bool) {
	p := a.pal
	resting := p.muted.Mix(p.text, 0.22)
	transition := ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})
	// Keep the existing inset without drawing a frame around the selection.
	b.Checked(selected).Style(s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Dynamic(func() s.Attr {
		if selected() {
			return s.Of(s.TextColor(p.text), transition)
		}
		return sidebarForeground(p, resting, allowHover)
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
				divider:       radixInk.Alpha(0.08),
			}
		case acrylic:
			return sidebarPalette{
				hoverFill:     radixInk.Alpha(0.065),
				selectedBg:    radixInk.Alpha(0.11),
				accountOpenBg: radixInk.Alpha(0.075),
				divider:       radixInk.Alpha(0.07),
			}
		default: // Mica and macOS translucent sidebar
			return sidebarPalette{
				hoverFill:     radixInk.Alpha(0.055),
				selectedBg:    radixInk.Alpha(0.10),
				accountOpenBg: radixInk.Alpha(0.07),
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
			divider:       radixPaper.Alpha(0.08),
		}
	case acrylic:
		return sidebarPalette{
			hoverFill:     radixPaper.Alpha(0.075),
			selectedBg:    radixPaper.Alpha(0.125),
			accountOpenBg: radixPaper.Alpha(0.09),
			divider:       radixPaper.Alpha(0.075),
		}
	default: // Mica and macOS translucent sidebar
		return sidebarPalette{
			hoverFill:     radixPaper.Alpha(0.07),
			selectedBg:    radixPaper.Alpha(0.12),
			accountOpenBg: radixPaper.Alpha(0.085),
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
	if a.mobile {
		return a.mobileInsets()
	}
	if a.route.page == pageSearch {
		// The desktop Search header owns the space below the window strip; its
		// scrolling body starts directly beneath that fixed header.
		return 0, playerBarHeight
	}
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
	ui.Show(func() bool {
		a.viewRevision()
		return len(a.history) > 0
	}, func() {
		ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(20), s.Height(func() s.Length { return s.Px(topBarFor(c)) }), s.Align(s.Center)).Children(func() {
			iconButton(iconBack, 18, a.pal.muted, "返回").OnClick(a.action(a.back))
		})
	})
}

func (a *app) homeContentDigest(now time.Time) uint64 {
	h := fnv.New64a()
	var buf [8]byte
	putU64 := func(v uint64) {
		for k := range 8 {
			buf[k] = byte(v >> (k * 8))
		}
		_, _ = h.Write(buf[:])
	}
	putBool := func(v bool) {
		if v {
			buf[0] = 1
		} else {
			buf[0] = 0
		}
		_, _ = h.Write(buf[:1])
	}
	putStr := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	putU64(uint64(now.Hour()))
	day := a.dailyCardDate(now)
	putU64(uint64(day.Year()*10000 + int(day.Month())*100 + day.Day()))
	putBool(a.homeLoading)
	putStr(a.homeErr)
	putBool(a.homeDailyPending())
	putBool(a.canRefreshSongShelves())
	putU64(a.membershipRevision())
	if profile := a.homeProfile(); profile != nil {
		putBool(true)
		putU64(uint64(profile.UserID))
		putStr(profile.Nickname)
	} else {
		putBool(false)
	}
	putU64(uint64(len(a.daily)))
	for i := range a.daily {
		tr := &a.daily[i]
		putU64(uint64(tr.ID))
		if i < 3 {
			putStr(tr.Name)
			putStr(tr.Album.PicURL)
			putStr(tr.ArtistNames())
		}
	}
	if a.songShelves != nil {
		putBool(true)
		putBool(a.songShelves.loading)
		putU64(uint64(len(a.songShelves.shelves)))
		for i := range a.songShelves.shelves {
			sh := &a.songShelves.shelves[i]
			putStr(sh.Title)
			putU64(uint64(len(sh.Tracks)))
			for j := range sh.Tracks {
				tr := &sh.Tracks[j]
				putU64(uint64(tr.ID))
				putBool(tr.Playable())
				putBool(tr.PaidPlay)
				putStr(tr.Name)
				putStr(tr.Album.PicURL)
				putStr(tr.ArtistNames())
			}
		}
	} else {
		putBool(false)
	}
	putU64(playlistListDigest(a.recPlaylists))
	putU64(playlistListDigest(a.featured))
	putU64(uint64(len(a.charts)))
	return h.Sum64()
}

func (a *app) content() {
	c := ui.Current()
	type contentKey struct {
		page         pageKind
		rev          uint64
		homeDigest   uint64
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
	closing := ui.NewMemo(func() bool {
		return !a.npOpenTarget() && np.progress.Get() > 0
	})
	ui.DynamicOn(func() contentKey {
		rev := a.viewRevision()
		size := c.Size().Get()
		reduceMotion := c.Preferences().ReduceMotion
		if haveShown && !pulled.Get() {
			if a.npOpenTarget() && (size == shown.size && reduceMotion == shown.reduceMotion || settled.Get()) {
				return shown
			}
			if closing.Get() && a.route.page == shown.page && size == shown.size && reduceMotion == shown.reduceMotion {
				return shown
			}
		}
		next := contentKey{page: a.route.page, rev: rev, size: size, reduceMotion: reduceMotion}
		if a.route.page == pageHome {
			next.rev = 0
			next.homeDigest = a.homeContentDigest(c.Now())
		}
		shown = next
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
	case pageLikedAlbums:
		a.likedAlbumsPage()
	case pageRecent:
		a.recentPage()
	case pageLocal:
		a.localPage()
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
	homeDaily       = qqmusic.DailySongsUpdated
	homeRecommended = qqmusic.RecommendedPlaylists
)

var beijing = time.FixedZone("CST", 8*60*60)

func beijingMidnight(now time.Time) time.Time {
	y, m, d := now.In(beijing).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, beijing)
}

func dailyRenewed(loaded, now time.Time) bool {
	return loaded.Before(beijingMidnight(now))
}
