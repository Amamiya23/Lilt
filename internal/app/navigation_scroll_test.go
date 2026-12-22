package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Back restores both the playlist and its parent grid after a multi-level visit.
func TestNavigationRestoresScroll(t *testing.T) {
	for _, page := range []pageKind{pageHome, pageCharts} {
		t.Run(fmt.Sprint(page), func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			var cards, songs []string
			var tracks []qqmusic.Track
			for i := range 100 {
				name := fmt.Sprintf("曲目%03d", i+1)
				songs = append(songs, name)
				tracks = append(tracks, qqmusic.Track{ID: int64(i + 1), Name: name})
			}
			for i := range 40 {
				name := fmt.Sprintf("浏览歌单%02d", i+1)
				cards = append(cards, name)
				pl := qqmusic.Playlist{ID: int64(1000 + i), Name: name, Tracks: tracks}
				a.playlists[pl.ID] = &pl
				if page == pageHome {
					a.featured = append(a.featured, pl)
				} else {
					a.charts = append(a.charts, pl)
				}
			}
			a.switchRoot(route{page: page})
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()
			tt.Scroll(ui.Point{X: 1000, Y: 550}, 0, 600)
			tt.Frame()
			card, cardAt := visibleNavigationItem(t, tt, cards)
			if !a.topEdge() {
				t.Fatal("grid did not scroll")
			}
			if err := tt.Click(card); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.route.page != pagePlaylist {
				t.Fatalf("card did not open a playlist: %+v", a.route)
			}
			playlistRoute := a.route
			tt.Scroll(ui.Point{X: 1000, Y: 550}, 0, 700)
			tt.Frame()
			song, songAt := visibleNavigationItem(t, tt, songs)
			if !a.topEdge() {
				t.Fatal("playlist did not scroll")
			}
			a.albums[8] = catalogApp().albums[8]
			a.open(route{page: pageAlbum, id: 8})
			tt.Frame()
			root := map[pageKind]string{pageHome: "首页", pageCharts: "排行榜"}[page]
			if !tt.Checked(root) || len(a.history) != 2 {
				t.Fatalf("lost root %s in %v", root, a.history)
			}
			clickNavigation(t, tt, "返回")
			if a.route != playlistRoute {
				t.Fatalf("returned to %+v", a.route)
			}
			assertNavigationPosition(t, tt, song, songAt)
			clickNavigation(t, tt, "返回")
			if _, back := tt.Find("返回"); back || a.route.page != page {
				t.Fatalf("returned to %+v with Back visible: %v", a.route, back)
			}
			assertNavigationPosition(t, tt, card, cardAt)
		})
	}
}

// Different playlists keep independent row anchors, and a newly opened playlist starts at its top.
func TestPlaylistsKeepIndependentScroll(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	names := make([][]string, 2)
	for i := range 2 {
		pl := &qqmusic.Playlist{ID: int64(i + 1), Name: fmt.Sprintf("歌单%d", i+1)}
		for j := range 100 {
			name := fmt.Sprintf("歌单%d曲目%03d", i+1, j+1)
			names[i] = append(names[i], name)
			pl.Tracks = append(pl.Tracks, qqmusic.Track{ID: int64(i*100 + j + 1), Name: name})
		}
		a.playlists[pl.ID] = pl
	}
	a.open(route{page: pagePlaylist, id: 1})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Scroll(ui.Point{X: 1000, Y: 550}, 0, 700)
	tt.Frame()
	first, firstAt := visibleNavigationItem(t, tt, names[0])
	a.open(route{page: pagePlaylist, id: 2})
	tt.Frame()
	if a.topEdge() {
		t.Fatal("a new playlist inherited the previous playlist's scroll")
	}
	tt.Scroll(ui.Point{X: 1000, Y: 550}, 0, 1000)
	tt.Frame()
	if !a.topEdge() {
		t.Fatal("second playlist did not scroll")
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	assertNavigationPosition(t, tt, first, firstAt)
	a.open(route{page: pagePlaylist, id: 2})
	tt.Frame()
	if a.topEdge() {
		t.Fatal("reopening a popped playlist restored stale scroll")
	}
}

// visibleNavigationItem finds a fully visible card or row below the navigation bar and above the player.
func visibleNavigationItem(t *testing.T, tt *ui.Tester, names []string) (string, ui.Rect) {
	t.Helper()
	for _, name := range names {
		if r, ok := tt.Find(name); ok && r.Y > 90 && r.Y+r.H < 670 {
			return name, r
		}
	}
	t.Fatal("no visible navigation target")
	return "", ui.Rect{}
}

// assertNavigationPosition checks the actual restored geometry rather than a saved offset alone.
func assertNavigationPosition(t *testing.T, tt *ui.Tester, name string, want ui.Rect) {
	t.Helper()
	got, ok := tt.Find(name)
	if !ok || math.Abs(float64(got.Y-want.Y)) > 1 || math.Abs(float64(got.X-want.X)) > 1 {
		t.Fatalf("%s moved after navigation: got %+v (visible %v), want %+v", name, got, ok, want)
	}
}

// The page under Now Playing is not built while Now Playing covers it, and
// shows again where it was scrolled once Now Playing closes.
func TestCoveredPageKeepsItsPlace(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tracks := make([]qqmusic.Track, 200)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("曲目%d", i+1)}
	}
	a.playlists[42] = &qqmusic.Playlist{ID: 42, Name: "飙升榜", Tracks: tracks}
	for i := range 40 {
		a.charts = append(a.charts, qqmusic.Playlist{ID: int64(100 + i), Name: fmt.Sprintf("榜单%d", i+1)})
	}
	a.pl.Cue([]qqmusic.Track{{ID: 9999, Name: "一张相片"}})
	tt := ui.NewTester(a.view, 1200, 800)

	for _, r := range []route{{page: pagePlaylist, id: 42}, {page: pageCharts}} {
		a.switchRoot(r)
		tt.Frame()
		var names []string
		if r.page == pagePlaylist {
			for _, track := range tracks {
				names = append(names, track.Name)
			}
		} else {
			for _, chart := range a.charts {
				names = append(names, chart.Name)
			}
		}
		initialName, initialAt := visibleNavigationItem(t, tt, names)
		tt.Wheel(ui.Point{X: 700, Y: 400}, 0, 2400, false, 0)
		tt.Advance(time.Second)
		tt.Frame()
		name, before := visibleNavigationItem(t, tt, names)
		if name == initialName && before == initialAt {
			t.Fatalf("%+v: the wheel did not scroll it", r)
		}

		a.nowPlaying = true
		a.refreshView()
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if tt.HasText("首页") {
			t.Errorf("%+v: the sidebar is built under Now Playing", r)
		}

		a.nowPlaying = false
		a.refreshView()
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		// Check the content's actual anchor, not the incidental phase of
		// every hovered heart and animated control elsewhere in the window.
		assertNavigationPosition(t, tt, name, before)
	}
}

func TestScrollEdgesFollowContent(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	for i := range 40 {
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(i + 1), Name: "歌单"})
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if a.topEdge() {
		t.Error("top edge shows before scrolling")
	}
	if !a.bottomEdge() {
		t.Error("no bottom edge over a long page")
	}
	tt.Scroll(ui.Point{X: 800, Y: 400}, 0, 100000)
	tt.Advance(time.Second)
	tt.Frame()
	tt.Frame()
	if !a.topEdge() {
		t.Error("no top edge after scrolling")
	}
	if a.bottomEdge() {
		t.Error("bottom edge shows at the end of the page")
	}
}

func TestShortPageHasNoEdges(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.featured = []qqmusic.Playlist{{ID: 1, Name: "歌单"}}
	tt := ui.NewTester(a.view, 1200, 1400)
	tt.Frame()
	if a.topEdge() || a.bottomEdge() {
		t.Errorf("edges on a page that fits: top %v bottom %v", a.topEdge(), a.bottomEdge())
	}
}

// The desktop top fade stays clear at rest, eases in with scroll, holds a
// near-opaque tint of the background at the top edge, and softens out to
// transparent just below the bar with no blur material.
func TestDesktopTopFade(t *testing.T) {
	if got := desktopTopScrimOpacity(0); got != 0 {
		t.Fatalf("top fade opacity at rest = %v, want 0", got)
	}
	if got := desktopTopScrimOpacity(desktopTopScrimFade); got != 1 {
		t.Fatalf("top fade opacity past its range = %v, want 1", got)
	}
	var prev float32
	for y := float32(0); y <= desktopTopScrimFade+10; y += 2 {
		got := desktopTopScrimOpacity(y)
		if got < prev || got < 0 || got > 1 {
			t.Fatalf("top fade opacity at scroll %v = %v, previous %v", y, got, prev)
		}
		prev = got
	}
	if mid := desktopTopScrimOpacity(desktopTopScrimFade / 2); mid <= 0 || mid >= 1 {
		t.Fatalf("top fade opacity mid-range = %v, want between 0 and 1", mid)
	}
	if got := desktopTopScrimHeight(46); got != 56 {
		t.Fatalf("top fade height over a 46 DIP bar = %v, want 56", got)
	}
	if desktopTopScrimTint != 0.98 || desktopTopScrimHold != 12 {
		t.Fatalf("top scrim look = (%.2f, %.1f), want (0.98, 12)", desktopTopScrimTint, desktopTopScrimHold)
	}
	lightBg := paletteForDark(false).bg
	stops := softFadeStops(lightBg, 56, desktopTopScrimHold, desktopTopScrimTint)
	if len(stops) != 18 {
		t.Fatalf("soft fade stops = %d, want hold plus 16 smooth steps", len(stops))
	}
	if topStop := stops[0]; topStop.At != 0 || topStop.Color != lightBg.Alpha(desktopTopScrimTint) {
		t.Fatalf("top stop = %+v, want the background tint at 0", topStop)
	}
	if holdStop := stops[1]; holdStop.Color != lightBg.Alpha(desktopTopScrimTint) || holdStop.At != desktopTopScrimHold/56 {
		t.Fatalf("hold stop = %+v, want the same tint at %.3f", holdStop, desktopTopScrimHold/56)
	}
	if last := stops[len(stops)-1]; last.At != 1 || last.Color.A != 0 {
		t.Fatalf("fade end stop = %+v, want transparent at 1", last)
	}
	for i := 1; i < len(stops); i++ {
		if stops[i].At <= stops[i-1].At || stops[i].Color.A > stops[i-1].Color.A {
			t.Fatalf("fade stops not monotonic at %d: %+v after %+v", i, stops[i], stops[i-1])
		}
	}

	delta := func(c, base color.RGBA) int {
		channel := func(a, b uint8) int {
			if a > b {
				return int(a - b)
			}
			return int(b - a)
		}
		return channel(c.R, base.R) + channel(c.G, base.G) + channel(c.B, base.B)
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.pal = paletteForDark(false)
	scroll := ui.NewScrollState()
	a.pageScrollSignal().Set(scroll)
	background := radixRed(false, 9)
	var top float32
	tt := ui.NewTester(func() {
		top, _ = pageInsets(ui.Current())
		ui.Column().Style(fullPlaybackLayer(), style.Background(background)).Children(func() {
			ui.ScrollView().Scrollbars(false).TrackScroll(scroll).Style(
				style.Width(style.Fill), style.Height(style.Fill), style.Background(background),
			).Children(func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(2000), style.Background(background))
			})
			a.pageTop()
		})
	}, 400, 300)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	rest := tt.Image()
	base := rest.RGBAAt(20, 290)
	band := int(top + desktopTopScrimExtend)
	hold := int(desktopTopScrimHold)
	for _, y := range []int{3, int(top) - 2, int(top) + 4, band - 1} {
		if got := rest.RGBAAt(20, y); got != base {
			t.Fatalf("unscrolled top fade changed pixel at y=%d: got %v, want %v", y, got, base)
		}
	}
	scrollTo := func(y float32) {
		t.Helper()
		scroll.ScrollTo(0, y)
		tt.Frame()
		tt.Frame()
		if got := scroll.Y(); got != y {
			t.Fatalf("scrollY = %.1f, want %.1f", got, y)
		}
	}
	scrollTo(desktopTopScrimFade / 2)
	mid := tt.Image().RGBAAt(20, int(top/2))
	if delta(mid, base) == 0 {
		t.Fatal("top fade did not appear while scrolling")
	}
	scrollTo(desktopTopScrimFade)
	full := tt.Image()
	fullTop := full.RGBAAt(20, int(top/2))
	if delta(fullTop, base) <= delta(mid, base) {
		t.Fatal("top fade did not strengthen with scroll")
	}
	if got := full.RGBAAt(20, 3); delta(got, base) == 0 {
		t.Fatal("held top of the fade did not cover the window edge")
	}
	if got := full.RGBAAt(20, hold-1); delta(got, base) < delta(fullTop, base) {
		t.Fatal("top fade hold was weaker than the fade below it")
	}
	feather := full.RGBAAt(20, int(float32(hold+band)/2))
	if delta(feather, base) == 0 || delta(feather, base) >= delta(fullTop, base) {
		t.Fatal("top fade feather did not fade toward transparent")
	}
	if got := full.RGBAAt(20, band+1); got != base {
		t.Fatalf("scrolled top fade reached pixel below its band: got %v, want %v", got, base)
	}
	tt.Advance(500 * time.Millisecond)
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("idle top fade painted %d frames", frames)
	}
}

// The desktop top fade lets clicks through its 10 DIP extend zone to the rows
// scrolling beneath it, while the title bar strip only drags the window.
func TestDesktopTopFadePassesClicks(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tracks := make([]qqmusic.Track, 100)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("淡出曲目%03d", i+1)}
	}
	a.playlists[42] = &qqmusic.Playlist{ID: 42, Name: "淡出歌单", Tracks: tracks}
	a.switchRoot(route{page: pagePlaylist, id: 42})
	var top float32
	tt := ui.NewTester(func() {
		top, _ = pageInsets(ui.Current())
		a.view()
	}, 1200, 800)
	t.Cleanup(tt.Close)
	tt.Frame()
	scroll := a.pageState().tracks.scrollState()
	scroll.ScrollTo(0, 500)
	tt.Frame()
	tt.Frame()
	if got := scroll.Y(); got < desktopTopScrimFade {
		t.Fatalf("scroll = %.1f, want past the fade range %.1f", got, desktopTopScrimFade)
	}
	if !a.topEdge() {
		t.Fatal("page did not report scrolling after scrolling")
	}
	target := top + desktopTopScrimExtend*0.4
	var track qqmusic.Track
	var row ui.Rect
	found := false
	for _, tr := range tracks {
		r, ok := tt.Find(tr.Name)
		if ok && r.Y <= target && target < r.Y+r.H {
			track, row, found = tr, r, true
			break
		}
	}
	if !found {
		t.Fatalf("no row under the feather zone at y=%.1f", target)
	}
	// Click in the row's index gutter, inside the extend zone below the drag strip.
	tt.ClickAt(ui.Point{X: row.X + 22, Y: target})
	tt.Frame()
	if cur := a.pl.Current(); cur == nil || cur.ID != track.ID {
		t.Fatalf("click in the feathered zone played %+v, want %s", cur, track.Name)
	}
}

// Opening or closing the account menu leaves the player's edge as it was:
// the content's box had no key, so the menu coming or going made it anew,
// and the edge faded in again from nothing, showing the page bare under
// the player until something asked for another frame.
func TestAccountMenuKeepsPlayerEdge(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "小明"}
	for i := range 40 {
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(i + 1), Name: "歌单"})
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	// The player's foot, right of where the menu's shadow reaches.
	bar := func() *image.RGBA {
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 1000
		r := image.Rect(int((sidebarWidth+60)*s), int((700-playerBarHeight)*s), img.Bounds().Dx(), img.Bounds().Dy())
		out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
		return out
	}
	want := bar()
	for _, step := range []string{"open", "close"} {
		if err := tt.Click("小明"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !bytes.Equal(bar().Pix, want.Pix) {
			t.Fatalf("the player's edge changed on %s", step)
		}
	}
}

func clickNavigation(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// Back dismisses Now Playing before popping details and Forward never reopens them.
func TestNavigationBackOnly(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.playlists[42] = &qqmusic.Playlist{ID: 42, Name: "飙升榜", Tracks: []qqmusic.Track{{ID: 1, Name: "一张相片"}}}
	tt := ui.NewTester(a.view, 1200, 800)
	charts, list := route{page: pageCharts}, route{page: pagePlaylist, id: 42}
	a.switchRoot(charts)
	a.open(list)
	tt.Frame()

	// Back closes Now Playing before it leaves the page under it.
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "一张相片"}})
	a.nowPlaying = true
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.nowPlaying || a.route != list {
		t.Fatalf("back with Now Playing open: open %v, page %+v", a.nowPlaying, a.route)
	}

	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	tt.Frame()
	if _, ok := tt.Find("前进"); ok || a.route != charts {
		t.Fatalf("unexpected navigation after Back: %+v", a.route)
	}
	tt.Key(0, ui.KeyForward)
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	tt.Frame()
	if a.route != charts {
		t.Fatalf("Forward went to %+v", a.route)
	}
}

// A playlist opened from content retains Home, while sidebar clicks always end the detail visit.
func TestSidebarPlaylistRoot(t *testing.T) {
	a := editTestApp()
	a.featured = []qqmusic.Playlist{{ID: 10, Name: "首页通勤推荐"}}
	a.switchRoot(route{page: pageHome})
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	clickNavigation(t, tt, "首页通勤推荐")
	if _, back := tt.Find("返回"); !back || !tt.Checked("首页") || tt.Checked("通勤") || a.route.id != 10 {
		t.Fatalf("content playlist lost its origin: %+v", a.route)
	}
	clickNavigation(t, tt, "首页")
	if len(a.history) != 0 || a.route.page != pageHome {
		t.Fatal("active root did not unwind details")
	}
	clickNavigation(t, tt, "首页通勤推荐")
	clickNavigation(t, tt, "通勤")
	if _, back := tt.Find("返回"); back || !tt.Checked("通勤") || len(a.history) != 0 || a.route.id != 10 {
		t.Fatalf("sidebar did not promote the playlist to a root: %+v", a.route)
	}
	tt.Key(0, ui.KeyBack)
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	tt.Frame()
	if a.route.id != 10 {
		t.Fatal("Back crossed sidebar roots")
	}
}

// Only a signed-in Home with daily songs offers the card, which opens under Home.
func TestDailyHomeNavigation(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.featured = []qqmusic.Playlist{{ID: 1, Name: "精选歌单"}}
	a.daily = []qqmusic.Track{{ID: 2, Name: "今日歌曲"}}
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if _, ok := tt.Find("每日推荐"); ok {
		t.Fatal("guest can open daily recommendations")
	}
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	a.refreshView()
	tt.Frame()
	clickNavigation(t, tt, "每日推荐")
	if a.route.page != pageDaily || !tt.Checked("首页") || len(a.history) != 1 {
		t.Fatalf("daily route %+v, history %v", a.route, a.history)
	}
	clickNavigation(t, tt, "返回")
	if a.route.page != pageHome || len(a.history) != 0 {
		t.Fatal("Back did not return Home")
	}
	clickNavigation(t, tt, "排行榜")
	if _, ok := tt.Find("每日推荐"); ok {
		t.Fatal("daily still available in sidebar")
	}
	a.daily = nil
	clickNavigation(t, tt, "首页")
	if _, ok := tt.Find("每日推荐"); ok {
		t.Fatal("empty daily card is still available")
	}
}

// With NM_FRAMES set, previews Acrylic, Mica, and Solid sidebars over synthetic backdrops in both appearances.
func TestAcrylicSidebarFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" || runtime.GOOS != "windows" {
		t.Skip()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, material := range []string{"acrylic", "mica", "solid"} {
		for _, dark := range []bool{false, true} {
			a := editTestApp()
			a.settings.SidebarMaterial = material
			a.pl.Cue(a.playlists[10].Tracks)
			tt := ui.NewTester(func() {
				c := ui.Current()
				p := paletteFor(c.Theme())
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(painter *ui.Painter, r ui.Rect) {
					switch material {
					case "mica":
						base := style.Hex("#f3f3f3")
						tint := style.Hex("#e8eef2")
						if dark {
							base, tint = style.Hex("#202020"), style.Hex("#242a2e")
						}
						painter.FillGradient(r, ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{
							{Color: base, At: 0}, {Color: tint, At: 0.65}, {Color: base, At: 1},
						}}, 0)
					default:
						painter.FillGradient(r, ui.LinearGradient{Angle: 160, Stops: []ui.GradientStop{
							{Color: radixGreen(dark, 4).Mix(p.sidebar, 0.7), At: 0},
							{Color: radixAmber(dark, 4).Mix(p.sidebar, 0.7), At: 0.5},
							{Color: radixRed(dark, 4).Mix(p.sidebar, 0.7), At: 1},
						}}, 0)
					}
				}).Children(func() { a.view() })
			}, 1180, 780)
			tt.SetDark(dark)
			tt.SetVibrancy(material != "solid")
			tt.Advance(400 * time.Millisecond)
			tt.Frame()
			if radio, ok := tt.Find("电台"); ok {
				tt.MoveTo(ui.Point{X: radio.X + 30, Y: radio.Y + radio.H/2})
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
			}
			appearance := "light"
			if dark {
				appearance = "dark"
			}
			name := material + "-sidebar-" + appearance + ".png"
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			closeErr := f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
		}
	}
}

// Each playlist header hides only its own rows without changing the page
// or queue, and Enter restores their navigation.
func TestSidebarPlaylistCollapse(t *testing.T) {
	for _, tc := range []struct {
		name, header, row, other string
		playlist                 int64
	}{
		{"mine", "我的歌单", "睡前", "飙升榜", 11},
		{"saved", "收藏的歌单", "飙升榜", "睡前", 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := editTestApp()
			a.playlists[tc.playlist] = &qqmusic.Playlist{ID: tc.playlist, Name: tc.row}
			a.pl.Cue(a.playlists[10].Tracks)
			before := a.route
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()

			if err := tt.Click(tc.header); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find(tc.row); ok {
				t.Error("the collapsed section still builds its playlist rows")
			}
			if _, ok := tt.Find(tc.other); !ok {
				t.Error("collapsing one section hid the other section's rows")
			}
			if a.route != before || len(a.pl.Queue()) != 2 || len(a.mine) != 3 || len(a.saved) != 1 {
				t.Error("collapsing the section changed the page, queue or playlists")
			}

			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if err := tt.Click(tc.row); err != nil {
				t.Fatalf("the restored playlist cannot be opened: %v", err)
			}
			tt.Frame()
			if a.route != (route{page: pagePlaylist, id: tc.playlist}) {
				t.Errorf("opened %+v, want playlist %d", a.route, tc.playlist)
			}
		})
	}
}

// The plus still opens the naming dialog with both sections collapsed, without expanding either one.
func TestNewPlaylistInCollapsedSidebar(t *testing.T) {
	a := editTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	for _, header := range []string{"我的歌单", "收藏的歌单"} {
		if err := tt.Click(header); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !a.mineCollapsed || !a.savedCollapsed {
		t.Fatal("the sections did not collapse independently")
	}
	if err := tt.Click("新建歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.naming.open {
		t.Error("the plus did not open the naming dialog")
	}
	if !a.mineCollapsed || !a.savedCollapsed {
		t.Error("the plus also toggled a playlist section")
	}
}
