package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// The mobile status-bar soft scroll edge adapts to SafeArea and floating header
// heights, stays transparent at scroll rest, ramps smoothly with scroll in light
// and dark themes without a bottom seam, skips blur under ReduceTransparency,
// suppresses itself behind selection top bars, and paints zero idle frames.
func TestMobileStatusScrim(t *testing.T) {
	const (
		top       float32 = 44
		scrollMid float32 = 12
	)
	channelDelta := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	delta := func(c, base color.RGBA) int {
		return channelDelta(c.R, base.R) + channelDelta(c.G, base.G) + channelDelta(c.B, base.B)
	}
	t.Run("geometry and curve", func(t *testing.T) {
		if got := mobileStatusScrimHeight(0); got != 0 {
			t.Fatalf("mobileStatusScrimHeight(0) = %.1f, want 0", got)
		}
		if got := mobileStatusScrimHeight(20); got != 38 {
			t.Fatalf("mobileStatusScrimHeight(20) = %.1f, want 38", got)
		}
		if got := mobileStatusScrimHeight(32); abs32(got-52.8) > 0.01 {
			t.Fatalf("mobileStatusScrimHeight(32) = %.2f, want 52.8", got)
		}
		if got := mobileStatusScrimHeight(44); got != 72 {
			t.Fatalf("mobileStatusScrimHeight(44) = %.1f, want 72", got)
		}
		if got := mobileStatusScrimHeightFor(32, 0); got != mobileStatusScrimHeight(32) {
			t.Fatalf("mobileStatusScrimHeightFor(32, 0) = %.2f, want %.2f", got, mobileStatusScrimHeight(32))
		}
		if got := mobileStatusScrimHeightFor(32, 40); got != 92 {
			t.Fatalf("mobileStatusScrimHeightFor(32, 40) = %.1f, want 92", got)
		}
		if got := mobileStatusScrimHeightFor(32, mobileTitleBarHeight); got != 103 {
			t.Fatalf("mobileStatusScrimHeightFor(32, 50) = %.1f, want 103", got)
		}
		if got := mobileStatusScrimHeightFor(44, mobileBrowseBarHeight); abs32(got-117.84) > 0.01 {
			t.Fatalf("mobileStatusScrimHeightFor(44, 52) = %.2f, want 117.84", got)
		}
		if got := mobileStatusScrimHeightFor(32, mobileSearchFieldHeight+mobileSearchTabsHeight); got != 160 {
			t.Fatalf("mobileStatusScrimHeightFor(32, 104) = %.1f, want 160", got)
		}
		if got := mobileStatusScrimOpacity(-10); got != 0 {
			t.Fatalf("negative scroll opacity = %v, want 0", got)
		}
		if got := mobileStatusScrimOpacity(0); got != 0 {
			t.Fatalf("rest opacity = %v, want 0", got)
		}
		if got := mobileStatusScrimOpacity(mobileStatusScrimFade / 2); abs32(got-0.5) > 0.001 {
			t.Fatalf("mid opacity = %v, want 0.5", got)
		}
		if got := mobileStatusScrimOpacity(mobileStatusScrimFade); got != 1 {
			t.Fatalf("full opacity = %v, want 1", got)
		}
		if got := mobileStatusScrimOpacityOver(mobileStatusScrimHeroFade/2, mobileStatusScrimHeroFade); abs32(got-0.5) > 0.001 {
			t.Fatalf("hero mid opacity = %v, want 0.5", got)
		}
		if got := mobileStatusScrimOpacityOver(mobileStatusScrimHeroFade, mobileStatusScrimHeroFade); got != 1 {
			t.Fatalf("hero full opacity = %v, want 1", got)
		}
	})

	render := func(t *testing.T, dark, persistent bool, safeTop float32, optsFn func(*ui.ScrollState) mobileStatusScrimOptions) (*ui.Tester, ui.Element, *ui.ScrollState) {
		t.Helper()
		a := newTestApp()
		a.mobile = true
		a.route = route{page: pageLibrary}
		a.pal = paletteForDark(dark)
		scroll := a.pageState().scroll
		background := radixRed(false, 9)
		if dark {
			background = radixGreen(true, 9)
		}
		var scrim ui.Element
		tt := ui.NewTester(func() {
			ui.Column().Style(fullPlaybackLayer(), s.Background(background)).Children(func() {
				if persistent {
					scrim = a.mobileStatusScrim(nil)
					return
				}
				ui.ScrollView().Scrollbars(false).TrackScroll(scroll).Style(
					s.Width(s.Fill), s.Height(s.Fill), s.Background(background),
				).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(2000), s.Background(background))
				})
				if optsFn != nil {
					scrim = a.mobileStatusScrimWith(optsFn(scroll))
				} else {
					scrim = a.mobileStatusScrim(scroll)
				}
			})
		}, 390, 844)
		t.Cleanup(tt.Close)
		tt.SetDark(dark)
		tt.SetInsets(safeTop, 0, 0, 0)
		tt.Frame()
		tt.Frame()
		return tt, scrim, scroll
	}
	scrollTo := func(t *testing.T, tt *ui.Tester, scroll *ui.ScrollState, y float32) {
		t.Helper()
		scroll.ScrollTo(0, y)
		tt.Frame()
		tt.Frame()
		if got := scroll.Y(); got != y {
			t.Fatalf("scrollY = %.1f, want %.1f", got, y)
		}
	}

	t.Run("zero safe area skips status-bar-only scrim", func(t *testing.T) {
		tt, scrim, scroll := render(t, false, false, 0, nil)
		scrollTo(t, tt, scroll, mobileStatusScrimFade)
		if got := scrim.Bounds().H; got != 0 {
			t.Fatalf("safeTop=0 scrim height = %.1f, want 0", got)
		}
		img := tt.Image()
		if got, base := img.RGBAAt(20, 8), img.RGBAAt(20, 800); got != base {
			t.Fatalf("safeTop=0 scrim painted pixel at y=8: got %v, want %v", got, base)
		}
	})

	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run("surface tint and bottom seam "+tc.name, func(t *testing.T) {
			tt, scrim, scroll := render(t, tc.dark, false, top, nil)
			wantH := mobileStatusScrimHeight(top)
			if got := scrim.Bounds().H; got != wantH {
				t.Fatalf("scrim height = %.1f, want %.1f", got, wantH)
			}
			rest := tt.Image()
			base := rest.RGBAAt(20, 800)
			for _, y := range []int{4, int(top), int(wantH) - 1} {
				if got := rest.RGBAAt(20, y); got != base {
					t.Fatalf("unscrolled scrim changed pixel at y=%d: got %v, want %v", y, got, base)
				}
			}

			scrollTo(t, tt, scroll, scrollMid)
			mid := tt.Image().RGBAAt(20, 8)
			if delta(mid, base) == 0 {
				t.Fatal("scrim did not fade in while scrolling")
			}

			scrollTo(t, tt, scroll, mobileStatusScrimFade)
			full := tt.Image()
			fullTop := full.RGBAAt(20, 8)
			if delta(fullTop, base) <= delta(mid, base) {
				t.Fatal("scrim opacity did not ramp toward full strength")
			}
			featherY := int(wantH * 0.74)
			feather := full.RGBAAt(20, featherY)
			if delta(feather, base) == 0 || delta(feather, base) >= delta(fullTop, base) {
				t.Fatalf("scrim feather at y=%d did not fade monotonically: top=%v feather=%v base=%v", featherY, fullTop, feather, base)
			}
			if got := full.RGBAAt(20, int(wantH)); got != base {
				t.Fatalf("scrolled scrim reached pixel below band y=%d: got %v, want %v", int(wantH), got, base)
			}
			tt.Advance(500 * time.Millisecond)
			before := tt.Stats().Frames
			tt.Advance(500 * time.Millisecond)
			if frames := tt.Stats().Frames - before; frames != 0 {
				t.Fatalf("idle scrim painted %d frames", frames)
			}
		})
	}

	t.Run("floating bar plateau covers floating controls before feathering", func(t *testing.T) {
		barH := mobileSearchFieldHeight + mobileSearchTabsHeight
		tt, scrim, scroll := render(t, false, false, 32, func(sc *ui.ScrollState) mobileStatusScrimOptions {
			return mobileStatusScrimOptions{
				scroll:    sc,
				barHeight: func() float32 { return barH },
			}
		})
		wantH := mobileStatusScrimHeightFor(32, barH)
		if got := scrim.Bounds().H; got != wantH {
			t.Fatalf("floating bar scrim height = %.1f, want %.1f", got, wantH)
		}
		scrollTo(t, tt, scroll, mobileStatusScrimFade)
		img := tt.Image()
		base := img.RGBAAt(20, 800)
		topPx := img.RGBAAt(20, 8)
		// Mid-tabs row (y=114 on safeTop=32, field=60, tabs=44) must stay strongly
		// protected (>= 85% of the top pixel's shift toward the surface color).
		tabsMid := img.RGBAAt(20, int(32+mobileSearchFieldHeight+mobileSearchTabsHeight/2))
		if delta(tabsMid, base)*100 < delta(topPx, base)*85 {
			t.Fatalf("floating tabs not strongly protected: top=%v tabsMid=%v base=%v", topPx, tabsMid, base)
		}
		// Feather below the floating bar fades monotonically to untouched base at y=H.
		featherPx := img.RGBAAt(20, int(wantH)-12)
		if delta(featherPx, base) == 0 || delta(featherPx, base) >= delta(tabsMid, base) {
			t.Fatalf("floating bar feather did not fade smoothly: tabsMid=%v feather=%v base=%v", tabsMid, featherPx, base)
		}
		if got := img.RGBAAt(20, int(wantH)); got != base {
			t.Fatalf("floating bar scrim leaked past bottom edge y=%d: got %v, want %v", int(wantH), got, base)
		}
	})

	t.Run("reduce transparency skips blur and elevates tint", func(t *testing.T) {
		a := newTestApp()
		a.mobile = true
		a.pal = paletteForDark(false)
		scroll := ui.NewScrollState()
		leftCol := radixRed(false, 9)
		rightCol := s.RGB(20, 90, 220)
		tt := ui.NewTester(func() {
			ui.Box().Style(fullPlaybackLayer()).Children(func() {
				ui.ScrollView().Scrollbars(false).TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(2000)).Children(func() {
						ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(leftCol))
						ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(rightCol))
					})
				})
				a.mobileStatusScrim(scroll)
			})
		}, 390, 844)
		defer tt.Close()
		tt.SetInsets(top, 0, 0, 0)
		tt.Frame()
		scrollTo(t, tt, scroll, mobileStatusScrimFade)

		withBlur := tt.Image()
		// Blur blends across the vertical seam at x=195 inside the top band,
		// so a pixel 2px left of the seam picks up blue channel from the right half.
		farLeft := withBlur.RGBAAt(20, 12)
		nearSeamBlur := withBlur.RGBAAt(193, 12)
		if delta(nearSeamBlur, farLeft) == 0 {
			t.Fatalf("expected blur to blend across vertical seam: farLeft=%v nearSeam=%v", farLeft, nearSeamBlur)
		}

		tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
		tt.Frame()
		tt.Frame()
		reduced := tt.Image()
		farLeftReduced := reduced.RGBAAt(20, 12)
		nearSeamReduced := reduced.RGBAAt(193, 12)
		if delta(nearSeamReduced, farLeftReduced) != 0 {
			t.Fatalf("ReduceTransparency did not skip blur: farLeft=%v nearSeam=%v", farLeftReduced, nearSeamReduced)
		}
		baseLeft := reduced.RGBAAt(20, 800)
		if delta(farLeftReduced, baseLeft) <= delta(farLeft, baseLeft) {
			t.Fatalf("ReduceTransparency did not elevate gradient protection: reduced=%v blur=%v base=%v", farLeftReduced, farLeft, baseLeft)
		}
	})

	t.Run("persistent fallback", func(t *testing.T) {
		tt, scrim, _ := render(t, false, true, top, nil)
		wantH := mobileStatusScrimHeight(top)
		if got := scrim.Bounds().H; got != wantH {
			t.Fatalf("scrim height = %.1f, want %.1f", got, wantH)
		}
		rest := tt.Image()
		base := rest.RGBAAt(20, 800)
		fullTop := rest.RGBAAt(20, 8)
		if delta(fullTop, base) == 0 {
			t.Fatal("persistent scrim did not show over content")
		}
		if got := rest.RGBAAt(20, int(wantH)); got != base {
			t.Fatalf("persistent scrim reached pixel below band: got %v, want %v", got, base)
		}
		tt.Advance(500 * time.Millisecond)
		before := tt.Stats().Frames
		tt.Advance(500 * time.Millisecond)
		if frames := tt.Stats().Frames - before; frames != 0 {
			t.Fatalf("idle persistent scrim painted %d frames", frames)
		}
	})

	t.Run("library page", func(t *testing.T) {
		actual := mobileBrowseFixture(pageLibrary)
		actualTester := ui.NewTester(actual.view, 390, 844)
		defer actualTester.Close()
		actualTester.SetInsets(top, 0, 24, 0)
		actualTester.Advance(time.Second)
		actualTester.Frame()
		button, ok := actualTester.Find("设置")
		if !ok {
			t.Fatal("unscrolled header button was not rendered")
		}
		img := actualTester.Image()
		lo, hi := 255*3, 0
		for y := int(button.Y); y < int(button.Y+button.H); y++ {
			for x := int(button.X); x < int(button.X+button.W); x++ {
				c := img.RGBAAt(x, y)
				luma := int(c.R) + int(c.G) + int(c.B)
				lo = min(lo, luma)
				hi = max(hi, luma)
			}
		}
		if actual.pageState().scroll.Y() != 0 || hi-lo < 400 {
			t.Fatalf("unscrolled header button contrast %d..%d at scroll %.1f was obscured", lo, hi, actual.pageState().scroll.Y())
		}
	})

	t.Run("browse page", func(t *testing.T) {
		actual := mobileBrowseFixture(pageCharts)
		for len(actual.charts) < 30 {
			c := actual.charts[len(actual.charts)%6]
			c.ID += int64(len(actual.charts)) * 10
			c.Name += "续"
			actual.charts = append(actual.charts, c)
		}
		actualTester := ui.NewTester(actual.view, 390, 844)
		defer actualTester.Close()
		actualTester.SetInsets(top, 0, 24, 0)
		actualTester.Advance(time.Second)
		actualTester.Frame()
		scroll := actual.pageState().scroll
		if scroll.Y() != 0 {
			t.Fatalf("initial browse scrollY = %.1f, want 0", scroll.Y())
		}
		before := actualTester.Image().RGBAAt(20, 8)
		scroll.ScrollTo(0, 150)
		actualTester.Frame()
		actualTester.Frame()
		after := actualTester.Image().RGBAAt(20, 8)
		if delta(after, before) == 0 {
			t.Fatalf("browse content did not scroll under the status scrim: scroll %.1f, before %v, after %v", scroll.Y(), before, after)
		}
	})

	t.Run("hero page and selection suppresses scrim", func(t *testing.T) {
		var scrim ui.Element
		var mounted bool
		origHook := onMobileStatusScrim
		onMobileStatusScrim = func(el ui.Element) { scrim, mounted = el, true }
		defer func() { onMobileStatusScrim = origHook }()

		actual := likedLayoutApp()
		actual.mobile = true
		pl := *actual.playlists[7]
		pl.ID, pl.SpecialType, pl.Name, pl.CoverURL = 99, 0, "雨夜通勤歌单", "hero-scrim-cover"
		seedMobileCover(actual, pl.CoverURL, radixRed(false, 9))
		actual.playlists[99] = &pl
		actual.route = route{page: pagePlaylist, id: 99}
		actualTester := ui.NewTester(actual.view, 390, 844)
		defer actualTester.Close()
		actualTester.SetInsets(top, 0, 24, 0)
		actualTester.Advance(time.Second)
		actualTester.Frame()
		if !mounted {
			t.Fatal("hero page did not mount status scrim")
		}
		wantH := mobileStatusScrimHeight(top)
		if got := scrim.Bounds().H; got != wantH {
			t.Fatalf("hero page scrim height = %.1f, want %.1f (status-bar-only)", got, wantH)
		}
		// At scrollY == 0, the cover sits at y=top+52..top+208. Capture the exact
		// cover pixels that will scroll to y=8, the feather band, and y=wantH+8.
		const scrollDist = 120
		unscrolled := actualTester.Image()
		featherY := int(wantH * 0.68)
		belowY := int(wantH) + 8
		srcTop := unscrolled.RGBAAt(195, 8+scrollDist)
		srcFeather := unscrolled.RGBAAt(195, featherY+scrollDist)
		srcBelow := unscrolled.RGBAAt(195, belowY+scrollDist)
		scroll := actual.pageState().tracks.scrollState()
		if actual.pageScrollSignal().Peek() != scroll {
			t.Fatal("hero page did not register scroll state for status scrim")
		}
		scroll.ScrollTo(0, scrollDist)
		actualTester.Frame()
		actualTester.Frame()
		img := actualTester.Image()
		// With the cover scrolled behind the status bar, the status-bar-only scrim
		// softens y=8 and feathers through featherY while leaving y=wantH+8 unwashed.
		scrolledTop := img.RGBAAt(195, 8)
		scrolledFeather := img.RGBAAt(195, featherY)
		scrolledBelow := img.RGBAAt(195, belowY)
		if scrolledBelow != srcBelow {
			t.Fatalf("hero content below status-bar scrim was washed out: got %v, want %v", scrolledBelow, srcBelow)
		}
		if delta(scrolledTop, srcTop) < 100 {
			t.Fatalf("status scrim did not soften hero cover at y=8: top=%v src=%v", scrolledTop, srcTop)
		}
		if delta(scrolledFeather, srcFeather) == 0 || delta(scrolledFeather, srcFeather) >= delta(scrolledTop, srcTop) {
			t.Fatalf("hero status scrim did not feather smoothly: top=%v(src %v) feather=%v(src %v)", scrolledTop, srcTop, scrolledFeather, srcFeather)
		}
		// Entering selection mounts the floating selection top bar and hides the scrim.
		actual.toggleSelectIndex(pl.Tracks, 0)
		actualTester.Frame()
		actualTester.Frame()
		if !actual.selectionActivePeek() {
			t.Fatal("selection did not activate on hero page")
		}
		if _, ok := actualTester.Find("取消"); !ok {
			t.Fatal("floating selection top bar did not appear on hero page")
		}
		actual.exitSelection()
		actualTester.Frame()
	})

	t.Run("secondary page edge-to-edge", func(t *testing.T) {
		var scrim ui.Element
		var mounted bool
		origHook := onMobileStatusScrim
		onMobileStatusScrim = func(el ui.Element) { scrim, mounted = el, true }
		defer func() { onMobileStatusScrim = origHook }()

		actual, _ := recentTestApp(t)
		actual.mobile = true
		for i := range 24 {
			url := fmt.Sprintf("recent-scrim-%d", i)
			seedMobileCover(actual, url, radixRed(false, 9))
			actual.recent = append(actual.recent, recentPlay{Track: qqmusic.Track{
				ID: int64(500 + i), Name: fmt.Sprintf("曲目 %d", i+1), Duration: 210000,
				Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
				Album:   qqmusic.Album{Name: "迷跡波", PicURL: url},
			}})
		}
		actual.route = route{page: pageRecent}
		tt := ui.NewTester(actual.view, 390, 844)
		defer tt.Close()
		tt.SetInsets(top, 0, 24, 0)
		tt.Advance(time.Second)
		tt.Frame()
		if !mounted {
			t.Fatal("secondary page did not mount status scrim")
		}
		if got, want := scrim.Bounds().H, mobileStatusScrimHeightFor(top, mobileTitleBarHeight); got != want {
			t.Fatalf("secondary page scrim height = %.1f, want %.1f", got, want)
		}
		firstTrack, ok := tt.Find("曲目 1")
		if !ok {
			t.Fatal("first recent track did not render")
		}
		if firstTrack.Y < mobileSecondaryTopInset(ui.Insets{Top: top}) {
			t.Fatalf("first recent track Y=%.1f overlaps floating title (min %.1f)", firstTrack.Y, mobileSecondaryTopInset(ui.Insets{Top: top}))
		}
		before := tt.Image().RGBAAt(30, 8)
		scroll := actual.pageState().tracks.scrollState()
		scroll.ScrollTo(0, 180)
		tt.Frame()
		tt.Frame()
		after := tt.Image().RGBAAt(30, 8)
		if scroll.Y() < 100 {
			t.Fatalf("secondary page did not scroll: scrollY=%.1f", scroll.Y())
		}
		if actual.pageScrollSignal().Peek() != scroll {
			t.Fatal("secondary page did not register scroll state for status scrim")
		}
		if delta(after, before) == 0 {
			t.Fatalf("secondary content did not scroll under status scrim: before=%v after=%v", before, after)
		}
	})

	t.Run("search page edge-to-edge", func(t *testing.T) {
		actual := mobileBrowseFixture(pageSearch)
		actual.settings.SearchHistory = nil
		for i := range 24 {
			actual.settings.SearchHistory = append(actual.settings.SearchHistory, fmt.Sprintf("搜索记录 %d", i+1))
		}
		tt := ui.NewTester(actual.view, 390, 844)
		defer tt.Close()
		tt.SetInsets(top, 0, 24, 0)
		tt.Advance(time.Second)
		tt.Frame()
		firstItem, ok := tt.Find("搜索记录 1")
		if !ok {
			t.Fatal("search history item did not render")
		}
		if firstItem.Y < top+mobileSearchFieldHeight {
			t.Fatalf("search history Y=%.1f overlaps floating search field (min %.1f)", firstItem.Y, top+mobileSearchFieldHeight)
		}
		scroll := actual.pageState().scroll
		if actual.pageScrollSignal().Peek() != scroll {
			t.Fatal("search history did not register scroll state for status scrim")
		}
		scroll.ScrollTo(0, 120)
		tt.Frame()
		tt.Frame()
		if scroll.Y() < 80 {
			t.Fatalf("search history did not scroll: scrollY=%.1f", scroll.Y())
		}

		// Transition to search results with floating tabs.
		songs := make([]qqmusic.Track, 0, 20)
		for i := range 20 {
			url := fmt.Sprintf("search-scrim-%d", i)
			seedMobileCover(actual, url, radixRed(false, 9))
			songs = append(songs, qqmusic.Track{
				ID: int64(800 + i), Name: fmt.Sprintf("搜索单曲 %d", i+1), Duration: 205000,
				Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
				Album:   qqmusic.Album{Name: "迷跡波", PicURL: url},
			})
		}
		r := route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}
		actual.searches[r] = &searchData{res: qqmusic.SearchResult{Songs: songs, Total: len(songs)}, page: paged{loaded: true}}
		actual.query = r.query
		actual.route = r
		actual.refreshView()
		tt.Frame()
		tt.Frame()
		firstResult, ok := tt.Find("搜索单曲 1")
		if !ok {
			t.Fatal("search result track did not render")
		}
		if firstResult.Y < top+mobileSearchFieldHeight+mobileSearchTabsHeight {
			t.Fatalf("search result Y=%.1f overlaps floating search header+tabs (min %.1f)", firstResult.Y, top+mobileSearchFieldHeight+mobileSearchTabsHeight)
		}
		resultScroll := actual.pageState().tracks.scrollState()
		if actual.pageScrollSignal().Peek() != resultScroll {
			t.Fatal("search results did not register scroll state for status scrim")
		}
		resultScroll.ScrollTo(0, 160)
		tt.Frame()
		tt.Frame()
		if resultScroll.Y() < 100 {
			t.Fatalf("search results did not scroll: scrollY=%.1f", resultScroll.Y())
		}
	})
}

// The player's dark backdrop asks for light system bar icons and restores the app's appearance on exit.
func TestMobileSystemBarsFollowPlayer(t *testing.T) {
	original := setSystemBarStyle
	t.Cleanup(func() { setSystemBarStyle = original })
	applied := mygo.BarStyle("")
	setSystemBarStyle = func(style mygo.BarStyle) { applied = style }

	a := queuePopupApp(2)
	a.mobile = true
	a.route = route{page: pageHome}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if applied != mygo.BarStyleAuto {
		t.Fatalf("initial system bars style = %q, want auto", applied)
	}
	a.setNowPlaying(true)
	tt.Advance(time.Second)
	tt.Frame()
	if applied != mygo.BarStyleLight {
		t.Fatalf("player system bars style = %q, want light", applied)
	}
	a.setNowPlaying(false)
	tt.Advance(time.Second)
	tt.Frame()
	if applied != mygo.BarStyleAuto {
		t.Fatalf("restored system bars style = %q, want auto", applied)
	}
}

// The mini player opens full playback and Back restores the original page.
func TestMobilePlaybackNavigation(t *testing.T) {
	a := queuePopupApp(9)
	a.mobile = true
	a.route = route{page: pageLibrary}
	tt := ui.NewTester(a.view, 390, 800)
	if err := tt.Click("正在播放"); err != nil || !a.nowPlaying {
		t.Fatalf("open: %v", err)
	}
	tt.SetInsets(32, 0, 48, 0)
	tt.Advance(time.Second)
	if r, ok := tt.Find("歌词"); !ok || r.Y+r.H > 800-48 {
		t.Fatalf("lyrics button under system bar: %v", r)
	}
	if r, ok := tt.Find("收起播放页"); !ok || r.Y < 32 {
		t.Fatalf("dismiss target under status bar: %v", r)
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(time.Second)
	if a.nowPlaying || a.route.page != pageLibrary {
		t.Fatal("back lost library")
	}
	if _, ok := tt.Find("播放列表"); ok {
		t.Fatal("mini player exposed queue")
	}
	if err := tt.Click("播放"); err != nil || !a.pl.Loading() {
		t.Fatalf("play: %v", err)
	}
	if err := tt.Click("暂停"); err != nil || a.pl.Playing() {
		t.Fatalf("pause: %v", err)
	}
	r, _ := tt.Find("正在播放")
	pt := r.Center()
	tt.FingerDown(pt)
	pt.X -= 80
	tt.FingerMove(pt)
	tt.FingerUp(pt)
	tt.Advance(time.Second)
	if a.pl.Current().ID != 2 {
		t.Fatalf("next: track %d", a.pl.Current().ID)
	}
}

// Reopening the player from the mini player keeps the last stage, lyrics or queue, instead of resetting to the cover.
func TestMobilePlaybackRemembersStage(t *testing.T) {
	for _, tc := range []struct {
		name, open, content string
	}{
		{"lyrics", "歌词", "返回封面"},
		{"queue", "播放列表", "接下来播放"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := queuePopupApp(3)
			a.mobile = true
			a.route = route{page: pageHome}
			tt := ui.NewTester(a.view, 390, 844)
			defer tt.Close()
			tt.Advance(time.Second)
			if err := tt.Click("正在播放"); err != nil {
				t.Fatalf("open player: %v", err)
			}
			tt.Advance(time.Second)
			if err := tt.Click(tc.open); err != nil {
				t.Fatalf("show %s: %v", tc.name, err)
			}
			tt.Advance(time.Second)
			if _, ok := tt.Find(tc.content); !ok {
				t.Fatalf("%s view did not open", tc.name)
			}
			tt.Key(0, ui.KeyBack)
			tt.Advance(time.Second)
			if a.nowPlaying {
				t.Fatal("back did not close player")
			}
			if err := tt.Click("正在播放"); err != nil {
				t.Fatalf("reopen player: %v", err)
			}
			tt.Advance(time.Second)
			if _, ok := tt.Find(tc.content); !ok {
				t.Fatalf("reopened player lost the %s view", tc.name)
			}
			if _, ok := tt.Find("查看歌词"); ok {
				t.Fatal("reopened player showed the cover")
			}
		})
	}
}

// A touch outside the visible ring can pause with selection haptics, while cancelling leaves playback and haptics alone.
func TestMobileMiniPlayTouch(t *testing.T) {
	original := mobileTabHaptic
	t.Cleanup(func() { mobileTabHaptic = original })
	for _, effect := range progressEffects {
		played := 0
		mobileTabHaptic = func() { played++ }
		a := queuePopupApp(3)
		a.mobile = true
		a.settings.setProgressEffect(effect.id)
		out := audio.NewPlayer(&silence{})
		defer out.Close()
		out.Seek(80 * time.Second)
		a.pl.Attach(out)
		tt := ui.NewTester(a.view, 390, 844)
		defer tt.Close()
		pt := find(t, tt, "暂停").Center()
		pt.Y += 22
		tt.FingerDown(pt)
		tt.Advance(150 * time.Millisecond)
		tt.FingerCancel()
		if !a.pl.Playing() || a.nowPlaying || played != 0 {
			t.Fatalf("%s: cancelled press changed playback=%v open=%v haptics=%d", effect.id, a.pl.Playing(), a.nowPlaying, played)
		}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		if a.pl.Playing() || a.nowPlaying || a.pl.Current().ID != 1 || played != 1 {
			t.Fatalf("%s: tap outside the ring did not pause with haptic (playing=%v open=%v track=%d haptics=%d)", effect.id, a.pl.Playing(), a.nowPlaying, a.pl.Current().ID, played)
		}
	}
}

// Pressing the play button depresses only the play control without inflating
// the outer mini-player capsule or moving the cover end, and returns cleanly to rest.
func TestMobileMiniGlassQuickTap(t *testing.T) {
	original := mobileTabHaptic
	t.Cleanup(func() { mobileTabHaptic = original })
	played := 0
	mobileTabHaptic = func() { played++ }
	a := queuePopupApp(2)
	a.mobile = true
	a.settings.setProgressEffect(progressGlass)
	a.settings.setMobileGlassStyle(mobileGlassLiquid)
	a.pl.Current().Album.PicURL = "cover"
	seedMobileCover(a, "cover", radixGreen(false, 7))
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	out.Seek(90 * time.Second)
	a.pl.Attach(out)
	tt := ui.NewTester(func() {
		a.pal = paletteFor(ui.Current().Theme())
		ui.Current().Root().Style(s.Background(a.pal.bg))
		a.mobileDock(ui.NewSignal(0))
	}, 390, 100)
	defer tt.Close()
	tt.Advance(time.Second)
	area := find(t, tt, "正在播放")
	button := find(t, tt, "暂停")
	rest := tt.Image()
	coverChanges := func() int {
		img := tt.Image()
		changed := 0
		for y := int(area.Y); y < int(area.Y+area.H); y++ {
			for x := int(area.X); x < int(area.X)+38; x++ {
				if img.RGBAAt(x, y) != rest.RGBAAt(x, y) {
					changed++
				}
			}
		}
		return changed
	}
	tt.FingerDown(button.Center())
	tt.Advance(85 * time.Millisecond)
	heldImg := tt.Image()
	if coverDiff := coverChanges(); coverDiff != 0 || find(t, tt, "暂停") != button || find(t, tt, "正在播放") != area {
		t.Fatalf("pressing play moved the cover end or touch targets (coverDiff=%d)", coverDiff)
	}
	buttonDiff := 0
	for y := int(button.Y); y < int(button.Y+button.H); y++ {
		for x := int(button.X); x < int(button.X+button.W); x++ {
			if heldImg.RGBAAt(x, y) != rest.RGBAAt(x, y) {
				buttonDiff++
			}
		}
	}
	if buttonDiff < 20 {
		t.Fatalf("play button did not visibly depress on press (buttonDiff=%d)", buttonDiff)
	}
	tt.FingerUp(button.Center())
	if a.pl.Playing() || a.nowPlaying || played != 1 {
		t.Fatalf("tap did not pause immediately with haptic: playing=%v open=%v haptics=%d", a.pl.Playing(), a.nowPlaying, played)
	}
	tt.Advance(time.Second)
	if coverDiffAfter := coverChanges(); coverDiffAfter != 0 || tt.FrameRequested() {
		t.Fatalf("mini player did not stay clean and return to rest after release (coverDiff=%d, frameRequested=%v)", coverDiffAfter, tt.FrameRequested())
	}
}

// Switching between liquid glass and squiggly progress effects preserves mini-player
// layout bounds, animates wave extremes cleanly, and restores exact glass rendering.
func TestMobileMiniProgressEffectSwitch(t *testing.T) {
	a := queuePopupApp(2)
	a.mobile = true
	a.settings.setMobileGlassStyle(mobileGlassLiquid)
	a.settings.setProgressEffect(progressGlass)
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	out.Seek(90 * time.Second)
	a.pl.Attach(out)
	tt := ui.NewTester(func() {
		a.pal = paletteFor(ui.Current().Theme())
		ui.Current().Root().Style(s.Background(a.pal.bg))
		a.mobileDock(ui.NewSignal(0))
	}, 390, 100)
	defer tt.Close()
	tt.Advance(time.Second)
	glassArea := find(t, tt, "正在播放")
	glassButton := find(t, tt, "暂停")
	glassImg := tt.Image()

	a.settings.setProgressEffect(progressSquiggly)
	a.refreshView()
	tt.Advance(time.Second)
	wavyArea := find(t, tt, "正在播放")
	wavyButton := find(t, tt, "暂停")
	if wavyArea != glassArea || wavyButton != glassButton {
		t.Fatalf("switching to squiggly shifted layout: area %v->%v button %v->%v", glassArea, wavyArea, glassButton, wavyButton)
	}
	if !tt.FrameRequested() {
		t.Fatal("playing squiggly ring stopped animating")
	}

	// The track used to lose most of its contrast as soon as playback started.
	// Compare the unplayed left edge, away from both ends and the moving wave.
	leftEdge := func() int {
		img := tt.Image()
		x, y := int(wavyButton.X), int(wavyButton.Center().Y)
		contrast := 0
		for i := 0; i < 5; i++ {
			contrast += 255 - int(img.RGBAAt(x+i, y).G)
		}
		return contrast
	}
	dur := a.pl.Duration()
	var initial int
	for _, frac := range []float64{0, .05, .94, 1} {
		out.Seek(time.Duration(float64(dur) * frac))
		a.refreshView()
		tt.Frame()
		if frac == 0 {
			initial = leftEdge()
		} else if frac == .05 && leftEdge() < initial/2 {
			t.Fatal("unplayed ring faded at the start of playback")
		}
	}
	tt.SetReduceMotion(true)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("reduced motion kept requesting wavy ring frames")
	}
	tt.SetReduceMotion(false)

	// Switching back to glass restores identical pixels and stops continuous redraws.
	out.Seek(90 * time.Second)
	a.settings.setProgressEffect(progressGlass)
	a.refreshView()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("glass mode kept requesting continuous frames after switch")
	}
	restored := tt.Image()
	if restored.Bounds() != glassImg.Bounds() || string(restored.Pix) != string(glassImg.Pix) {
		t.Fatal("switching squiggly back to glass altered liquid glass rendering")
	}
}

// Horizontal swipes change songs without opening playback, even with reduced motion.
func TestMobileMiniSwipe(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := queuePopupApp(3)
		a.mobile = true
		a.route = route{page: pageLibrary}
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetReduceMotion(reduced)
		for _, step := range []struct {
			dx, dy float32
			want   int64
		}{{-80, 0, 2}, {80, 0, 1}, {-24, 0, 1}, {1, -60, 1}} {
			r, _ := tt.Find("正在播放")
			pt := r.Center()
			tt.FingerDown(pt)
			pt.X += step.dx
			pt.Y += step.dy
			tt.FingerMove(pt)
			tt.Advance(120 * time.Millisecond)
			tt.FingerUp(pt)
			tt.Advance(time.Second)
			if a.nowPlaying || a.pl.Current().ID != step.want {
				t.Fatalf("drag %+v: open=%v track=%d", step, a.nowPlaying, a.pl.Current().ID)
			}
		}
		if err := tt.Click("正在播放"); err != nil || !a.nowPlaying {
			t.Fatalf("tap after drag: %v", err)
		}
	}
}

// A quick flick switches early, while a single song resists even a long drag.
func TestMobileMiniFlick(t *testing.T) {
	for _, n := range []int{1, 3} {
		a := queuePopupApp(n)
		a.mobile = true
		tt := ui.NewTester(a.view, 390, 844)
		r, _ := tt.Find("正在播放")
		pt := r.Center()
		tt.FingerDown(pt)
		for range 2 {
			// FingerMove advances the tester clock on its own.
			pt.X -= 16
			if n == 1 {
				pt.X -= 24
			}
			tt.FingerMove(pt)
		}
		tt.FingerUp(pt)
		tt.Advance(time.Second)
		if a.nowPlaying || a.pl.Current().ID != int64(min(n, 2)) || n == 1 && a.pl.Loading() {
			t.Fatalf("queue %d: open=%v track=%d loading=%v", n, a.nowPlaying, a.pl.Current().ID, a.pl.Loading())
		}
	}
}

// The floating dock leaves the gap and side margins interactive for the page beneath it.
func TestMobileDockGaps(t *testing.T) {
	a := queuePopupApp(2)
	a.mobile = true
	taps := 0
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.ButtonBase().Style(s.Width(s.Fill), s.Height(s.Fill)).OnClick(func() { taps++ })
			a.mobileDock(ui.NewSignal(0))
		})
	}, 390, 844)
	for _, pt := range []ui.Point{{X: 180, Y: 772}, {X: 6, Y: 808}, {X: 6, Y: 743}} {
		tt.FingerDown(pt)
		tt.FingerUp(pt)
	}
	if taps != 3 {
		t.Fatalf("page got %d taps", taps)
	}
}

// The final playlist can scroll above the dock when the mini player appears.
func TestMobileDockClearance(t *testing.T) {
	a := mobileBrowseFixture(pageLibrary)
	tt := ui.NewTester(a.view, 390, 560)
	for _, label := range []string{"首页", "正在播放"} {
		if label == "正在播放" {
			a.pl.Cue(a.daily)
			a.refreshView()
			tt.Frame()
		}
		a.pageState().scroll.ScrollTo(0, 10000)
		tt.Frame()
		tt.Advance(time.Second)
		end, found := tt.Find("日本榜")
		dock, ok := tt.Find(label)
		if !found || !ok || end.Y+end.H > dock.Y-8 {
			t.Fatalf("last playlist %v, dock %v", end, dock)
		}
	}
}

// The single-row dock centers the three-tab nav when idle and places the compact player beside it when a track is cued.
func TestMobileDockSingleRow(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	home, okHome := tt.Find("首页")
	search, okSearch := tt.Find("搜索")
	library, okLibrary := tt.Find("我的")
	if !okHome || !okSearch || !okLibrary || home.Y+home.H/2 != search.Y+search.H/2 || search.Y+search.H/2 != library.Y+library.H/2 {
		t.Fatalf("idle nav tabs not on one row: home %v (%v), search %v (%v), library %v (%v)", home, okHome, search, okSearch, library, okLibrary)
	}
	if center := (home.X + library.X + library.W) / 2; abs32(center-195) > 1 {
		t.Fatalf("idle nav center %.1f, want 195", center)
	}
	if width := library.X + library.W - home.X; width < 230 {
		t.Fatalf("idle nav did not expand: width %.1f", width)
	}
	if _, ok := tt.Find("正在播放"); ok {
		t.Fatal("idle dock showed the mini player")
	}

	a.pl.Cue(a.daily)
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	home, okHome = tt.Find("首页")
	search, okSearch = tt.Find("搜索")
	mini, okMini := tt.Find("正在播放")
	if !okHome || !okSearch || !okMini {
		t.Fatalf("cued dock missing nav or mini player: nav %v, search %v, mini %v", okHome, okSearch, okMini)
	}
	if home.Y+home.H/2 != mini.Y+mini.H/2 {
		t.Fatalf("nav and mini player not on the same row: nav %v, mini %v", home, mini)
	}
	library, _ = tt.Find("我的")
	if library.X+library.W > mini.X {
		t.Fatalf("mini player overlaps the nav pill: nav %v, mini %v", library, mini)
	}
	if width := library.X + library.W - home.X; width > 180 {
		t.Fatalf("playing nav did not contract: width %.1f", width)
	}
	if _, ok := tt.Find("下一首"); ok {
		t.Fatal("mini player still exposed a separate next button")
	}
}

// Cued playback morphs the wide idle dock into the compact dock instead of replacing it in one frame.
func TestMobileDockMorph(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	a.pl.Cue(a.daily)
	a.refreshView()
	tt.Frame()
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	home, okHome := tt.Find("首页")
	library, okLibrary := tt.Find("我的")
	_, okMini := tt.Find("正在播放")
	if !okHome || !okLibrary || !okMini {
		t.Fatalf("morph frame missing dock elements: home %v, library %v, mini %v", okHome, okLibrary, okMini)
	}
	width := library.X + library.W - home.X
	if width <= 160 || width >= 230 {
		t.Fatalf("dock did not use an intermediate width during morph: %.1f", width)
	}
}

// The bottom dock's search tab opens search as a root page without a back button,
// and the Home tab returns from search results.
func TestMobileHomeSearchNavigation(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	a.searches[route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}] = &searchData{page: paged{loaded: true}}
	a.searches[route{page: pageSearch, query: "MyGO", kind: searchMine}] = &searchData{page: paged{loaded: true}}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	if a.route.page != pageSearch || a.route.query != "" || len(a.history) != 0 || a.root().page != pageSearch {
		t.Fatalf("search did not open as a root tab: route %v, root %v, history %v", a.route, a.root(), a.history)
	}
	if _, ok := tt.Find("返回"); ok {
		t.Fatal("search root tab showed a back button")
	}
	a.search("MyGO")
	tt.Advance(time.Second)
	if a.route.page != pageSearch || a.route.query != "MyGO" || len(a.history) != 0 {
		t.Fatalf("submitting search left the search tab: route %v, history %v", a.route, a.history)
	}
	if _, ok := tt.Find("返回"); ok {
		t.Fatal("search results showed a back button")
	}
	if err := tt.Click("首页"); err != nil {
		t.Fatalf("return home: %v", err)
	}
	if a.route.page != pageHome || len(a.history) != 0 {
		t.Fatalf("home tab returned to %v (history %v)", a.route, a.history)
	}
}

// Returning to the Search dock tab restores the last query, result tab and draft instead of resetting search.
func TestMobileSearchTabRestoresSearch(t *testing.T) {
	originalSuggest := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	t.Cleanup(func() { searchSuggest = originalSuggest })
	a := mobileBrowseFixture(pageHome)
	result := route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchArtists}
	a.searches[result] = &searchData{page: paged{loaded: true}}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	a.search("MyGO")
	tt.Advance(time.Second)
	if err := tt.Click("歌手"); err != nil {
		t.Fatalf("search results tab: %v", err)
	}
	tt.Advance(time.Second)
	if a.route != result || a.searchDraft.Peek() != "MyGO" {
		t.Fatalf("search tab left route %+v, draft %q", a.route, a.searchDraft.Peek())
	}
	if err := tt.Click("首页"); err != nil {
		t.Fatalf("return home: %v", err)
	}
	if a.route.page != pageHome {
		t.Fatalf("home tab left route %+v", a.route)
	}
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("return to search: %v", err)
	}
	tt.Advance(time.Second)
	if a.route != result || a.searchDraft.Peek() != "MyGO" || len(a.history) != 0 {
		t.Fatalf("search tab reset: route %+v, draft %q, history %v", a.route, a.searchDraft.Peek(), a.history)
	}
	if a.searchBox.Focused() {
		t.Fatal("returning to Search focused the search input")
	}
}

// Typing in the mobile search field asks for suggestions and tapping an album
// suggestion opens its page, remembers the query and keeps Search for Back.
func TestMobileSearchSuggestionsOpenPage(t *testing.T) {
	asked := make(chan string, 4)
	release := make(chan struct{})
	old := searchSuggest
	searchSuggest = func(ctx context.Context, q string) (qqmusic.Suggestions, error) {
		asked <- q
		select {
		case <-release:
		case <-ctx.Done():
		}
		return qqmusic.Suggestions{}, nil
	}
	t.Cleanup(func() { searchSuggest = old })
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("迷跡")
	tt.Frame()
	if q := wait(t, asked, "suggestions"); q != "迷跡" {
		t.Fatalf("suggestions for %q", q)
	}
	a.suggestions.loading = false
	a.suggestions.items = suggestionList(qqmusic.Suggestions{
		Albums: []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}},
		Order:  []string{"albums"},
	})
	a.refreshView()
	tt.Frame()
	if err := tt.Click("专辑：迷跡波"); err != nil {
		t.Fatalf("tap suggestion: %v", err)
	}
	close(release)
	released = true
	tt.Advance(time.Second)
	if a.route != (route{page: pageAlbum, id: 8}) {
		t.Fatalf("opened %+v", a.route)
	}
	if len(a.settings.SearchHistory) != 1 || a.settings.SearchHistory[0] != "迷跡" {
		t.Fatalf("history %q", a.settings.SearchHistory)
	}
	if a.suggestions.query != "" {
		t.Fatalf("suggestions stayed open for %q", a.suggestions.query)
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("back to search: %v", err)
	}
	tt.Advance(time.Second)
	if a.route != (route{page: pageSearch}) {
		t.Fatalf("back opened %+v", a.route)
	}
	if a.searchDraft.Peek() != "迷跡" || !a.mobileSearchSuggestionsOpen() {
		t.Fatalf("back did not resume suggestions: draft %q, open %v", a.searchDraft.Peek(), a.mobileSearchSuggestionsOpen())
	}
	if a.searchBox.Focused() {
		t.Fatal("resuming suggestions on Back abruptly focused the search field")
	}
}

// Tapping the search action suggestion on mobile runs the search and blurs the
// field so the suggestions do not reopen.
func TestMobileQuerySuggestionSearches(t *testing.T) {
	oldSuggest, oldResults := searchSuggest, searchResults
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	searchResults = func(context.Context, string, qqmusic.SearchType, int, int, qqmusic.SearchSource) (qqmusic.SearchResult, error) {
		return qqmusic.SearchResult{}, context.Canceled
	}
	t.Cleanup(func() { searchSuggest, searchResults = oldSuggest, oldResults })
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("迷跡")
	tt.Frame()
	if err := tt.Click("搜索“迷跡”"); err != nil {
		t.Fatalf("tap search action: %v", err)
	}
	tt.Advance(time.Second)
	if a.route != (route{page: pageSearch, query: "迷跡", kind: searchOverview}) {
		t.Fatalf("searched %+v", a.route)
	}
	if a.searchBox.Focused() {
		t.Fatal("search field stayed focused after searching")
	}
	if a.suggestions.query != "" {
		t.Fatalf("suggestions stayed open for %q", a.suggestions.query)
	}
}

// The inline suggestion panel replaces the landing body and hides the dock
// while active; Back and Cancel restore the landing body and dock, and clear
// returns to the landing body with focus kept.
func TestMobileSearchSuggestionsBackAndClear(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	t.Cleanup(func() { searchSuggest = old })
	a := mobileBrowseFixture(pageSearch)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if _, ok := tt.Find("热门搜索"); !ok {
		t.Fatal("empty search did not show hot searches")
	}
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("迷跡")
	tt.Frame()
	if _, ok := tt.Find("搜索“迷跡”"); !ok {
		t.Fatal("suggestions did not show while typing")
	}
	if _, ok := tt.Find("热门搜索"); ok {
		t.Fatal("hot searches stayed visible under suggestions")
	}
	if _, ok := tt.Find("取消"); !ok {
		t.Fatal("Cancel button did not appear while suggestions were open")
	}
	if _, ok := tt.Find("底部导航"); ok {
		t.Fatal("bottom dock stayed visible while suggestions were open")
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.route.page != pageSearch || a.route.query != "" || a.searchDraft.Peek() != "" {
		t.Fatalf("Back left route %+v, draft %q", a.route, a.searchDraft.Peek())
	}
	if _, ok := tt.Find("搜索“迷跡”"); ok {
		t.Fatal("Back did not dismiss suggestions")
	}
	if _, ok := tt.Find("热门搜索"); !ok {
		t.Fatal("Back did not restore the search landing body")
	}
	if _, ok := tt.Find("底部导航"); !ok {
		t.Fatal("Back did not restore the bottom dock")
	}
	if a.searchBox.Focused() {
		t.Fatal("Back left the search field focused")
	}
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("refocus search field: %v", err)
	}
	tt.Type("迷跡")
	tt.Frame()
	if err := tt.Click("清空搜索"); err != nil {
		t.Fatalf("clear search: %v", err)
	}
	tt.Frame()
	if a.searchDraft.Peek() != "" || !tt.Focused("搜索输入框") {
		t.Fatalf("clear left draft %q, focused %v", a.searchDraft.Peek(), tt.Focused("搜索输入框"))
	}
	if _, ok := tt.Find("热门搜索"); !ok {
		t.Fatal("clear did not restore hot searches")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel empty focused search: %v", err)
	}
	tt.Frame()
	if a.searchBox.Focused() || a.mobileSearchActive() {
		t.Fatalf("Cancel left active=%v focused=%v", a.mobileSearchActive(), a.searchBox.Focused())
	}
	if _, ok := tt.Find("底部导航"); !ok {
		t.Fatal("Cancel did not restore the bottom dock")
	}
}

// Pressing a suggestion section header keeps suggestions open, scrolling hides
// the soft keyboard without collapsing suggestions, and Cancel closes them.
func TestMobileSearchSuggestionsScrollAndHeaderPress(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	t.Cleanup(func() { searchSuggest = old })
	a := mobileBrowseFixture(pageSearch)
	var songs []qqmusic.Track
	for i := 1; i <= 10; i++ {
		songs = append(songs, qqmusic.Track{
			ID: int64(i), MID: fmt.Sprintf("song-%d", i), Name: fmt.Sprintf("迷跡歌曲 %d", i),
			Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
		})
	}
	// Use an above-keyboard viewport height so the compact list overflows and scrolls.
	tt := ui.NewTester(a.view, 390, 360)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("迷跡")
	if a.suggestions.timer != nil {
		a.suggestions.timer.Stop()
	}
	a.suggestions.loading = false
	a.suggestions.items = suggestionList(qqmusic.Suggestions{Songs: songs, Order: []string{"songs"}})
	a.suggestions.playlistTracks = []playlistTrackMatch{{playlistID: 10, playlistName: "练习", track: songs[0]}}
	a.refreshView()
	tt.Frame()

	// Pressing non-row padding inside the suggestion ScrollView must not blur
	// or dismiss the suggestion panel (regression: missing KeepFocus on ScrollView).
	tt.ClickAt(ui.Point{X: 4, Y: 140})
	tt.Frame()
	if !a.mobileSearchSuggestionsOpen() || !a.searchBox.Focused() {
		t.Fatalf("pressing scroll padding dropped suggestions: open=%v focused=%v", a.mobileSearchSuggestionsOpen(), a.searchBox.Focused())
	}

	// Scrolling dismisses keyboard focus while keeping the suggestions open.
	tt.Scroll(ui.Point{X: 195, Y: 220}, 0, 220)
	tt.Frame()
	if a.searchBox.Focused() {
		t.Fatal("scrolling suggestions did not blur the search input")
	}
	if !a.mobileSearchSuggestionsOpen() {
		t.Fatal("scrolling collapsed the suggestion panel")
	}
	if err := tt.Click("歌单歌曲"); err != nil {
		t.Fatalf("press section header after scroll: %v", err)
	}
	tt.Frame()
	if !a.mobileSearchSuggestionsOpen() {
		t.Fatal("pressing section header collapsed suggestions")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel after scroll: %v", err)
	}
	tt.Frame()
	if a.mobileSearchSuggestionsOpen() {
		t.Fatal("Cancel did not close suggestions after scroll blur")
	}
}

// Cancelling edits made on top of an active search results page restores the
// results query in the search bar so input and results stay in sync.
func TestMobileSearchResultsEditCancelRestoresQuery(t *testing.T) {
	oldSuggest, oldResults := searchSuggest, searchResults
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	searchResults = func(context.Context, string, qqmusic.SearchType, int, int, qqmusic.SearchSource) (qqmusic.SearchResult, error) {
		return qqmusic.SearchResult{}, context.Canceled
	}
	t.Cleanup(func() { searchSuggest, searchResults = oldSuggest, oldResults })
	a := mobileBrowseFixture(pageSearch)
	result := route{page: pageSearch, query: "周杰伦", kind: searchOverview}
	a.searches[route{page: pageSearch, query: "周杰伦", kind: qqmusic.SearchSongs}] = &searchData{page: paged{loaded: true}}
	a.route = result
	a.query = "周杰伦"
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	a.searchDraft.Set("林俊杰")
	tt.Frame()
	if _, ok := tt.Find("搜索“林俊杰”"); !ok {
		t.Fatal("editing on results page did not open suggestions")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel edit: %v", err)
	}
	tt.Frame()
	if a.route != result || a.searchDraft.Peek() != "周杰伦" {
		t.Fatalf("cancel left route %+v, draft %q", a.route, a.searchDraft.Peek())
	}
	if a.mobileSearchSuggestionsOpen() {
		t.Fatal("suggestions stayed open after Cancel")
	}
}

// Tapping an online song suggestion on mobile opens the Songs search tab with
// the chosen song pinned at the top and exits suggestion mode.
func TestMobileSearchSongSuggestionPinsTrack(t *testing.T) {
	oldSuggest, oldResults, oldDetail := searchSuggest, searchResults, searchTrackDetail
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	searchResults = func(context.Context, string, qqmusic.SearchType, int, int, qqmusic.SearchSource) (qqmusic.SearchResult, error) {
		return qqmusic.SearchResult{}, context.Canceled
	}
	searchTrackDetail = func(context.Context, int64) (qqmusic.Track, error) {
		return qqmusic.Track{}, context.Canceled
	}
	t.Cleanup(func() { searchSuggest, searchResults, searchTrackDetail = oldSuggest, oldResults, oldDetail })
	a := mobileBrowseFixture(pageSearch)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("春日")
	if a.suggestions.timer != nil {
		a.suggestions.timer.Stop()
	}
	a.suggestions.loading = false
	a.suggestions.items = suggestionList(qqmusic.Suggestions{
		Songs: []qqmusic.Track{{ID: 42, MID: "haruhikage", Name: "春日影", Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}},
		Order: []string{"songs"},
	})
	a.refreshView()
	tt.Frame()
	if err := tt.Click("单曲：春日影"); err != nil {
		t.Fatalf("tap song suggestion: %v", err)
	}
	tt.Frame()
	want := route{page: pageSearch, query: "春日影", kind: qqmusic.SearchSongs}
	if a.route != want {
		t.Fatalf("opened %+v, want %+v", a.route, want)
	}
	if d := a.searches[want]; d == nil || d.pinned == nil || d.pinned.ID != 42 {
		t.Fatalf("pinned track %+v", d)
	}
	if a.mobileSearchSuggestionsOpen() || a.searchBox.Focused() {
		t.Fatalf("suggestions stayed active=%v focused=%v", a.mobileSearchSuggestionsOpen(), a.searchBox.Focused())
	}
}

// Typing another character keeps the previous online suggestions visible while
// the next suggestion request is in flight instead of collapsing to a loading line.
func TestMobileSuggestStaleWhileRevalidate(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(ctx context.Context, _ string) (qqmusic.Suggestions, error) {
		<-ctx.Done()
		return qqmusic.Suggestions{}, ctx.Err()
	}
	t.Cleanup(func() { searchSuggest = old })
	a := mobileBrowseFixture(pageSearch)
	defer a.dismissSuggestions()
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("迷")
	if a.suggestions.timer != nil {
		a.suggestions.timer.Stop()
	}
	a.suggestions.loading = false
	a.suggestions.items = suggestionList(qqmusic.Suggestions{
		Albums: []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}}},
		Order:  []string{"albums"},
	})
	a.refreshView()
	tt.Frame()
	if _, ok := tt.Find("专辑：迷跡波"); !ok {
		t.Fatal("initial suggestion did not render")
	}
	tt.Type("跡")
	tt.Frame()
	if _, ok := tt.Find("搜索“迷跡”"); !ok {
		t.Fatal("search action did not update for the new draft")
	}
	if _, ok := tt.Find("专辑：迷跡波"); !ok {
		t.Fatal("previous suggestion vanished while the next request was loading")
	}
}

// Arrow keys highlight suggestion rows for a hardware keyboard and Enter
// chooses the highlighted playlist-track row.
func TestMobileSuggestKeyboardChoosesTrack(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	t.Cleanup(func() { searchSuggest = old })
	a := mobileBrowseFixture(pageHome)
	a.mine = []qqmusic.Playlist{{ID: 7, Name: "练习"}}
	a.playlists[7] = &qqmusic.Playlist{ID: 7, Name: "练习", Tracks: []qqmusic.Track{
		{ID: 1, Name: "目标歌曲", Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Duration: 200000},
	}}
	defer a.dismissSuggestions()
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("目标")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.mobileSuggest.hi != 1 {
		t.Fatalf("highlighted suggestion row %d", a.mobileSuggest.hi)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if a.route != (route{page: pagePlaylist, id: 7}) {
		t.Fatalf("Enter opened %+v", a.route)
	}
	if len(a.history) != 1 || a.history[0] != (route{page: pageSearch}) {
		t.Fatalf("history %+v", a.history)
	}
}

// Tapping a playlist-track suggestion on mobile opens the playlist at the song
// with Search in history, so Back returns to Search.
func TestMobilePlaylistTrackSuggestionKeepsHistory(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	t.Cleanup(func() { searchSuggest = old })
	a := mobileBrowseFixture(pageHome)
	a.mine = []qqmusic.Playlist{{ID: 7, Name: "练习"}}
	a.playlists[7] = &qqmusic.Playlist{ID: 7, Name: "练习", Tracks: []qqmusic.Track{
		{ID: 1, Name: "目标歌曲", Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Duration: 200000},
	}}
	defer a.dismissSuggestions()
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatalf("focus search field: %v", err)
	}
	tt.Type("目标")
	tt.Frame()
	if got := a.suggestions.playlistTracks; len(got) != 1 || got[0].playlistID != 7 || got[0].track.ID != 1 {
		t.Fatalf("playlist matches %+v", got)
	}
	if err := tt.Click("目标歌曲（练习）"); err != nil {
		t.Fatalf("tap playlist match: %v", err)
	}
	tt.Advance(time.Second)
	if a.route != (route{page: pagePlaylist, id: 7}) {
		t.Fatalf("opened %+v", a.route)
	}
	if len(a.history) != 1 || a.history[0] != (route{page: pageSearch}) {
		t.Fatalf("history %+v", a.history)
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("back to search: %v", err)
	}
	tt.Advance(time.Second)
	if a.route != (route{page: pageSearch}) {
		t.Fatalf("back opened %+v", a.route)
	}
	if a.searchDraft.Peek() != "目标" || !a.mobileSearchSuggestionsOpen() {
		t.Fatalf("back did not resume suggestions: draft %q, open %v", a.searchDraft.Peek(), a.mobileSearchSuggestionsOpen())
	}
	if a.searchBox.Focused() {
		t.Fatal("resuming suggestions on Back abruptly focused the search field")
	}
}

// Tapping bottom dock tabs plays selection haptics as it switches root pages.
func TestMobileDockHaptics(t *testing.T) {
	original := mobileTabHaptic
	t.Cleanup(func() { mobileTabHaptic = original })
	played := 0
	mobileTabHaptic = func() { played++ }
	a := mobileBrowseFixture(pageHome)
	a.searches[route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}] = &searchData{page: paged{loaded: true}}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("首页"); err != nil {
		t.Fatalf("tap selected home tab: %v", err)
	}
	if played != 1 || a.root().page != pageHome {
		t.Fatalf("selected home tab: haptics %d, root %v", played, a.root())
	}
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	if played != 2 || a.root().page != pageSearch {
		t.Fatalf("search tab: haptics %d, root %v", played, a.root())
	}
	if err := tt.Click("我的"); err != nil {
		t.Fatalf("open library: %v", err)
	}
	if played != 3 || a.root().page != pageLibrary {
		t.Fatalf("library tab: haptics %d, root %v", played, a.root())
	}
}

// Pressing a dock tab previews it without navigating, and cancelling returns the lens to rest.
func TestMobileDockPressCancel(t *testing.T) {
	a := queuePopupApp(3)
	a.mobile = true
	a.route = route{page: pageHome}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	search, ok := tt.Find("搜索")
	if !ok {
		t.Fatal("missing search tab")
	}
	tt.FingerDown(search.Center())
	tt.Advance(120 * time.Millisecond)
	if a.route.page != pageHome {
		t.Fatalf("press navigated before release: %v", a.route.page)
	}
	before := tt.Stats().Frames
	tt.Advance(80 * time.Millisecond)
	if tt.Stats().Frames == before {
		t.Fatal("press preview did not animate")
	}
	tt.FingerCancel()
	tt.Advance(80 * time.Millisecond)
	if a.route.page != pageHome {
		t.Fatalf("cancel navigated to %v", a.route.page)
	}
	tt.Advance(time.Second)
	before = tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("cancelled press painted %d idle frames", frames)
	}
}

// Arrow keys move the dock selection and keyboard focus together, with tab-list semantics.
func TestMobileDockKeyboardNavigation(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleTabList, "底部导航"); !ok {
		t.Fatal("dock does not expose a tab list")
	}
	home, ok := tt.AccessByRole(ui.RoleTab, "首页")
	if !ok || !home.Selected {
		t.Fatalf("home tab is not the selected tab: %+v, found %v", home, ok)
	}
	if err := tt.Focus("首页"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Second)
	if a.root().page != pageSearch || !tt.Focused("搜索") {
		t.Fatalf("right arrow selected %v, focus search %v", a.root().page, tt.Focused("搜索"))
	}
	search, ok := tt.AccessByRole(ui.RoleTab, "搜索")
	if !ok || !search.Selected {
		t.Fatalf("search tab did not become selected: %+v, found %v", search, ok)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Advance(time.Second)
	if a.root().page != pageLibrary || !tt.Focused("我的") {
		t.Fatalf("end selected %v, focus library %v", a.root().page, tt.Focused("我的"))
	}
	tt.Key(0, ui.KeyHome)
	tt.Advance(time.Second)
	if a.root().page != pageHome || !tt.Focused("首页") {
		t.Fatalf("home selected %v, focus home %v", a.root().page, tt.Focused("首页"))
	}
	tt.Key(0, ui.KeyLeft)
	tt.Advance(time.Second)
	if a.root().page != pageLibrary || !tt.Focused("我的") {
		t.Fatalf("left arrow wrapped to %v, focus library %v", a.root().page, tt.Focused("我的"))
	}
}

// The dock press light stays under the touch point while the clear lens arrives.
func TestMobileDockPressLightAnchor(t *testing.T) {
	touch := mobileDockPressPoint(ui.PointerEvent{X: 39, Y: 22}, 1, 52, 44)
	arrived := mobileDockLensLight(touch, 1, 0, 0, 52, 44)
	if abs32(arrived.X-.75) > .001 || abs32(arrived.Y-.5) > .001 {
		t.Fatalf("light arrived at %.3f, %.3f; want .750, .500", arrived.X, arrived.Y)
	}
	if departing := mobileDockLensLight(touch, 0, 0, 0, 52, 44); departing.X != .86 {
		t.Fatalf("light departing from a cell away lands at %.3f; want the leading edge .860", departing.X)
	}
}

// Reduced motion presents a pressed dock tab immediately and leaves no animation frames pending.
func TestMobileDockPressReducedMotion(t *testing.T) {
	a := queuePopupApp(3)
	a.mobile = true
	a.route = route{page: pageHome}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetReduceMotion(true)
	tt.Advance(time.Second)
	search, ok := tt.Find("搜索")
	if !ok {
		t.Fatal("missing search tab")
	}
	tt.FingerDown(search.Center())
	before := tt.Stats().Frames
	tt.Advance(200 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("reduced-motion press painted %d frames", frames)
	}
	tt.FingerCancel()
	before = tt.Stats().Frames
	tt.Advance(200 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("reduced-motion cancel painted %d frames", frames)
	}
}

// Tapping either player icon again restores the cover, including after switching modes.
func TestMobilePlayerModes(t *testing.T) {
	a := queuePopupApp(9)
	a.mobile = true
	mode := ui.NewSignal(0)
	tt := ui.NewTester(func() { a.mobilePlayer(mode, ui.NewAnimated(1, playerSpring)) }, 370, 824)
	tt.SetInsets(32, 0, 24, 0)
	for _, step := range []struct {
		label string
		want  int
	}{{"歌词", 1}, {"播放列表", 2}, {"播放列表", 0}, {"歌词", 1}, {"歌词", 0}} {
		if err := tt.Click(step.label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if mode.Peek() != step.want {
			t.Fatalf("%s: mode %d, want %d", step.label, mode.Peek(), step.want)
		}
		if os.Getenv("NM_FRAMES") != "" && step.want != 1 {
			saveSettingsFrame(t, "player-"+strconv.Itoa(step.want)+".png", tt)
		}
	}
}

// Cover taps and drags switch views, while a short pull on the player snaps back.
func TestMobilePlayerGestures(t *testing.T) {
	a := queuePopupApp(9)
	a.mobile = true
	a.route = route{page: pageLibrary}
	tt := ui.NewTester(a.view, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	point := func(label string) ui.Point {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r.Center()
	}
	touch := func(label string, dy float32) {
		t.Helper()
		pt := point(label)
		tt.FingerDown(pt)
		if dy != 0 {
			pt.Y += dy
			tt.FingerMove(pt)
			tt.Advance(32 * time.Millisecond)
		}
		tt.FingerUp(pt)
		if os.Getenv("NM_FRAMES") != "" && dy == 0 && (label == "查看歌词" || label == "正在播放") {
			tt.Advance(80 * time.Millisecond)
			saveSettingsFrame(t, "transition-"+label+".png", tt)
		}
		tt.Advance(time.Second)
	}
	touch("正在播放", 0)
	touch("查看歌词", 0)
	touch("返回封面", 0)
	touch("查看歌词", -90)
	touch("返回封面", 100)
	touch("播放列表", 0)
	touch("返回封面", 0)
	point("查看歌词")
	touch("收起播放页", 25)
	if !a.nowPlaying {
		t.Fatal("short pull closed the player")
	}
	touch("收起播放页", 120)
	if a.nowPlaying || a.route.page != pageLibrary {
		t.Fatal("pull did not return to library")
	}
}

// A song's bottom sheet can drill down into copy actions and dismiss without navigating.
func TestMobileSongSheet(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageDaily}
	a.daily = a.artists[7].profile.Songs
	a.profile = &qqmusic.Profile{UserID: 1}
	tt := ui.NewTester(a.view, 390, 800)
	tt.SetInsets(32, 0, 24, 0)
	if err := tt.Click("歌曲操作"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "mobile-actions.png", tt)
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.HasText("复制链接") {
		t.Fatal("song sheet still offered copying a song link")
	}
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "mobile-copy.png", tt)
	}
	tt.Key(0, ui.KeyEscape)
	if a.songSheet.Peek() != nil || a.route.page != pageDaily {
		t.Fatal("sheet remained open or changed page")
	}
}

// Pressing a mobile bottom-sheet action row highlights full-bleed edge-to-edge
// rather than clipping rounded corners into an inset rectangular box.
func TestMobileSongSheetActionFullBleedPress(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageDaily}
	a.daily = a.artists[7].profile.Songs
	a.profile = &qqmusic.Profile{UserID: 1}
	tt := ui.NewTester(a.view, 390, 800)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)
	a.mobileSongMenu(&a.daily[0])
	tt.Advance(time.Second)

	row, ok := tt.Find("复制")
	if !ok {
		t.Fatal("song sheet missing 复制 action")
	}
	if row.X != 0 || row.W != 390 {
		t.Fatalf("sheet action bounds = (%v, %v), want full-bleed (0, 390)", row.X, row.W)
	}
	y := int(row.Y + row.H/2)
	idle := tt.Image()
	leftIdle := idle.RGBAAt(4, y)
	rightIdle := idle.RGBAAt(385, y)

	tt.FingerDown(row.Center())
	tt.Advance(150 * time.Millisecond)
	pressed := tt.Image()
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "mobile-actions-pressed.png", tt)
	}
	leftPressed := pressed.RGBAAt(4, y)
	rightPressed := pressed.RGBAAt(385, y)
	tt.FingerUp(row.Center())

	if leftPressed == leftIdle || rightPressed == rightIdle {
		t.Fatalf("expected full-bleed edge press highlight: left %v->%v right %v->%v", leftIdle, leftPressed, rightIdle, rightPressed)
	}
}

// Dragging the sheet handle down dismisses the sheet, while a short pull springs back.
func TestMobileSongSheetDragHandle(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageDaily}
	a.daily = a.artists[7].profile.Songs
	tt := ui.NewTester(a.view, 390, 800)
	tt.SetInsets(32, 0, 24, 0)
	a.mobileSongMenu(&a.daily[0])
	tt.Advance(time.Second)

	handle, ok := tt.Find("下滑关闭")
	if !ok {
		t.Fatal("bottom sheet has no drag handle")
	}
	from := handle.Center()
	short := ui.Point{X: from.X, Y: from.Y + 30}
	tt.FingerDown(from)
	tt.FingerMove(short)
	tt.FingerUp(short)
	tt.Advance(time.Second)
	if a.songSheet.Peek() == nil {
		t.Fatal("short pull dismissed the sheet")
	}

	long := ui.Point{X: from.X, Y: from.Y + 90}
	tt.FingerDown(from)
	tt.FingerMove(long)
	tt.FingerUp(long)
	tt.Advance(time.Second)
	if a.songSheet.Peek() != nil {
		t.Fatal("pulling the handle down did not dismiss the sheet")
	}
}

// On short displays the last song action remains reachable by scrolling the sheet.
func TestMobileSongSheetScroll(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 1}
	a.route = route{page: pageDaily}
	a.daily = a.artists[7].profile.Songs
	tt := ui.NewTester(a.view, 640, 360)
	tt.SetInsets(20, 0, 24, 0)
	a.mobileSongMenu(&a.daily[0])
	tt.Advance(time.Second)
	pt := ui.Point{X: 200, Y: 300}
	tt.FingerDown(pt)
	pt.Y = 110
	tt.FingerMove(pt)
	tt.FingerUp(pt)
	tt.Advance(time.Second)
	if err := tt.Click("添加到歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("新建歌单"); !ok {
		t.Fatal("could not reach the playlist submenu")
	}
}

// Tapping the heart in the mobile song sheet header toggles like without dismissing the sheet.
func TestMobileSongSheetLikeButton(t *testing.T) {
	calls := make(chan bool, 4)
	likeSong = func(id int64, like bool) error {
		calls <- like
		return nil
	}
	defer func() { likeSong = qqmusic.Like }()

	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageDaily}
	a.daily = a.artists[7].profile.Songs
	tt := ui.NewTester(a.view, 390, 800)
	defer tt.Close()
	tt.SetInsets(32, 0, 24, 0)

	// Signed-out listeners do not see the like button in the song sheet header.
	a.mobileSongMenu(&a.daily[0])
	tt.Advance(time.Second)
	if _, ok := tt.Find("喜欢"); ok {
		t.Fatal("signed-out song sheet showed a like button")
	}

	// Sign in and reopen the sheet: tapping the heart toggles like in place.
	a.songSheet.Set(nil)
	tt.Advance(time.Second)
	a.profile = &qqmusic.Profile{UserID: 1}
	a.mobileSongMenu(&a.daily[0])
	tt.Advance(time.Second)

	if err := tt.Click("喜欢"); err != nil {
		t.Fatal(err)
	}
	if !wait(t, calls, "like song request") {
		t.Fatal("expected like=true request")
	}
	tt.Advance(time.Second)
	if !a.isLiked(&a.daily[0]) {
		t.Fatal("song was not marked liked")
	}
	if a.songSheet.Peek() == nil {
		t.Fatal("tapping like dismissed the song sheet")
	}
	if err := tt.Click("取消喜欢"); err != nil {
		t.Fatal(err)
	}
	if wait(t, calls, "unlike song request") {
		t.Fatal("expected like=false request")
	}
	tt.Advance(time.Second)
	if a.isLiked(&a.daily[0]) {
		t.Fatal("song remained liked after tapping unlike")
	}
	if a.songSheet.Peek() == nil {
		t.Fatal("tapping unlike dismissed the song sheet")
	}
}

// Taps on labels and empty space must not open a menu or change the switch.
func TestMobileSettingsTouch(t *testing.T) {
	original := setThemeSource
	t.Cleanup(func() { setThemeSource = original })
	setThemeSource = func(mygo.ThemeSource) {}
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageSettings}
	a.history = append(a.history, route{page: pageLibrary})
	tt := ui.NewTester(a.view, 390, 800)
	tt.SetInsets(28, 0, 24, 0)
	tap := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		pt := ui.Point{X: r.X + 24, Y: r.Y + r.H/2}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Advance(time.Second)
	}
	checkPassive := func(label string) {
		t.Helper()
		fadeBefore := a.settings.PlaybackFade
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		for _, x := range []float32{44, 188} {
			pt := ui.Point{X: x, Y: r.Y + r.H/2}
			tt.FingerDown(pt)
			tt.FingerUp(pt)
			tt.Advance(time.Second)
			if _, ok := tt.Find("浅色"); ok || a.settings.PlaybackFade != fadeBefore {
				t.Fatalf("tap at %v triggered %s", pt, label)
			}
		}
	}
	checkPassive("选择主题模式")
	tap("选择主题模式")
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "appearance.png", tt)
	}
	tap("深色")
	tt.SetDark(true)
	if a.settings.Appearance != "dark" {
		t.Fatal("theme not changed")
	}
	a.pageState().scroll.ScrollTo(0, 180)
	tt.Frame()
	fade := a.settings.PlaybackFade
	checkPassive("切换播放操作淡入淡出")
	tap("切换播放操作淡入淡出")
	if a.settings.PlaybackFade == fade {
		t.Fatal("tapping the switch did not toggle fade")
	}
	quality := a.settings.Quality
	tap("选择播放音质")
	a.refreshView()
	tt.Frame()
	if _, ok := tt.Find("无损（FLAC）"); !ok {
		t.Fatal("a background refresh dismissed the picker")
	}
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "quality.png", tt)
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(time.Second)
	if _, ok := tt.Find("无损（FLAC）"); ok || a.route.page != pageSettings || a.settings.Quality != quality {
		t.Fatal("Back should only dismiss the menu")
	}
	tap("选择播放音质")
	tap("无损（FLAC）")
	if _, ok := tt.Find("Hi-Res（FLAC）"); ok || a.settings.Quality != "lossless" {
		t.Fatal("quality not changed")
	}
	if a.settings.DownloadQuality != "" {
		t.Fatal("changing playback quality also set download quality")
	}
	tap("选择下载音质")
	tap("标准（128k）")
	if a.settings.DownloadQuality != "standard" || a.settings.Quality != "lossless" {
		t.Fatalf("download quality = %q, playback quality = %q", a.settings.DownloadQuality, a.settings.Quality)
	}
}

// The mobile settings switch toggles the shared flow backdrop choice.
func TestMobileSettingsBackdropSwitch(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageSettings}
	tt := ui.NewTester(a.view, 390, 800)
	tt.Advance(time.Second)
	if _, ok := tt.Find("播放页动态背景"); !ok {
		t.Fatal("missing backdrop setting")
	}
	if err := tt.Click("切换播放页动态背景"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.backdropStyle() != backdropFlow {
		t.Fatalf("backdrop = %q after turning flow on", a.settings.backdropStyle())
	}
	if err := tt.Click("切换播放页动态背景"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.backdropStyle() != backdropStill {
		t.Fatalf("backdrop = %q after turning flow off", a.settings.backdropStyle())
	}
}

// Mobile playback uses the shared glass default and saves a wave selection independently of the dock.
func TestMobileProgressEffectSettings(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageSettings}
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tt := ui.NewTester(a.view, 390, 800)
	tt.Advance(time.Second)
	if a.settings.progressEffect() != progressGlass {
		t.Fatalf("mobile default = %q", a.settings.progressEffect())
	}
	if err := tt.Click("选择进度条样式"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("波浪"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var restored settings
	if err := json.Unmarshal(b, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.progressEffect() != progressSquiggly || restored.mobileGlassStyle() != mobileGlassLiquid {
		t.Fatalf("restored progress %q, dock %q", restored.progressEffect(), restored.mobileGlassStyle())
	}
}

// The mobile dock uses liquid glass by default and persists the frosted-glass choice.
func TestMobileSettingsGlassStyle(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageSettings}
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tt := ui.NewTester(a.view, 390, 800)
	tt.Advance(time.Second)
	if a.settings.mobileGlassStyle() != mobileGlassLiquid {
		t.Fatalf("default mobile glass style = %q, want %q", a.settings.mobileGlassStyle(), mobileGlassLiquid)
	}
	if err := tt.Click("选择底部玻璃"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("磨砂玻璃"); err != nil {
		t.Fatal(err)
	}
	if got := a.settings.mobileGlassStyle(); got != mobileGlassFrosted {
		t.Fatalf("selected mobile glass style = %q, want %q", got, mobileGlassFrosted)
	}
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := defaultSettings()
	if err := json.Unmarshal(b, &restored); err != nil {
		t.Fatal(err)
	}
	if got := restored.mobileGlassStyle(); got != mobileGlassFrosted {
		t.Fatalf("restored mobile glass style = %q, want %q", got, mobileGlassFrosted)
	}
}

// Back cancels sign-out and only confirmation ends the session in settings.
func TestMobileSettingsSignOut(t *testing.T) {
	original := logout
	t.Cleanup(func() { logout = original })
	calls := 0
	logout = func() { calls++ }
	a := newTestApp()
	a.settings = defaultSettings()
	profile := &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	a.profile = profile
	a.mobile = true
	a.route = route{page: pageLibrary}
	tt := ui.NewTester(a.view, 360, 740)
	tt.SetInsets(24, 0, 20, 0)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	click("设置")
	account, ok := tt.Find("退出登录")
	appearance, found := tt.Find("选择主题模式")
	if !ok || !found || account.Y < 0 || account.Y >= appearance.Y {
		t.Fatal("account should be above appearance on entry")
	}
	tt.Frame()
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "mobile-account.png", tt)
	}
	click("退出登录")
	tt.Key(0, ui.KeyBack)
	tt.Advance(time.Second)
	if a.signOutOpen || calls != 0 || a.profile != profile || a.route.page != pageSettings {
		t.Fatal("Back should cancel sign-out and stay in settings")
	}
	click("退出登录")
	click("确认退出")
	if a.signOutOpen || calls != 1 || a.profile != nil || a.route.page != pageSettings {
		t.Fatal("confirmation should sign out once and stay in settings")
	}
}

// Clearing songs requires explicit confirmation even when Android Back dismisses the dialog.
func TestMobileSettingsClearCache(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageSettings}
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	a.pl.Cache = player.NewCache(t.TempDir(), 64<<20)
	a.cacheUsed = 32 << 20
	done := make(chan func(), 1)
	a.postFn = func(fn func()) { done <- fn }
	tt := ui.NewTester(a.view, 390, 844)
	tt.Advance(time.Second)
	a.pageState().scroll.ScrollTo(0, 520)
	tt.Frame()
	saveSettingsFrame(t, "mobile-settings.png", tt)
	checkDisabled := func() {
		t.Helper()
		a.refreshView()
		tt.Frame()
		r, ok := tt.Find("清除缓存")
		if !ok {
			t.Fatal("missing cache control")
		}
		tt.FingerDown(r.Center())
		tt.FingerUp(r.Center())
		if _, open := tt.Find("确认清除"); open {
			t.Fatal("disabled control opened confirmation")
		}
	}
	a.cacheMoving = true
	checkDisabled()
	a.cacheMoving = false
	a.refreshView()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	for _, dismiss := range []string{"取消", "返回", "确认清除"} {
		click("清除缓存")
		if _, ok := tt.Find("确认清除"); !ok || a.cacheUsed != 32<<20 {
			t.Fatal("expected confirmation before clearing")
		}
		if dismiss == "返回" {
			saveSettingsFrame(t, "mobile-clear-cache.png", tt)
			tt.Key(0, ui.KeyBack)
			tt.Advance(time.Second)
		} else {
			click(dismiss)
		}
		if _, ok := tt.Find("确认清除"); ok || a.route.page != pageSettings {
			t.Fatal("dialog should close in settings")
		}
		if dismiss != "确认清除" && a.cacheUsed != 32<<20 {
			t.Fatal("dismissal cleared the cache")
		}
	}
	if a.cacheUsed != 0 {
		t.Fatal("confirmation did not clear cache")
	}
	select {
	case finish := <-done:
		finish()
	case <-time.After(5 * time.Second):
		t.Fatal("cache clear did not finish")
	}
	checkDisabled()
}

// Mobile settings can check for updates into the update sheet, toggle auto-check, and open issue feedback.
func TestMobileSettingsAbout(t *testing.T) {
	origCheck, origOS, origVersion, origDownload, origInstall := mobileUpdaterCheck, mobileUpdateOS, mobileUpdateVersion, mobileDownloadAPK, mobileInstallAPK
	t.Cleanup(func() {
		mobileUpdaterCheck, mobileUpdateOS, mobileUpdateVersion, mobileDownloadAPK, mobileInstallAPK = origCheck, origOS, origVersion, origDownload, origInstall
	})
	mobileUpdateOS = func() string { return "android" }
	mobileUpdateVersion = func() string { return "0.8.0" }
	checks := 0
	mobileUpdaterCheck = func(context.Context) (*updateRelease, error) {
		checks++
		return &updateRelease{
			Version:     "9.9.9",
			Notes:       "- 新增移动端在线更新体验",
			ReleaseURL:  "https://github.com/Amamiya23/Lilt/releases/tag/v9.9.9",
			DownloadURL: "https://github.com/Amamiya23/Lilt/releases/download/v9.9.9/lilt-9.9.9-android-arm64.apk",
			Size:        18 << 20,
		}, nil
	}
	mobileDownloadAPK = func(_ context.Context, _ *updateRelease, progress func(int64, int64)) (string, error) {
		progress(18<<20, 18<<20)
		return "/tmp/lilt-9.9.9.apk", nil
	}
	installed := 0
	mobileInstallAPK = func(string) error {
		installed++
		return nil
	}

	a := catalogApp()
	a.mobile = true
	a.history = append(a.history, route{page: pageLibrary})
	a.route = route{page: pageSettings}
	posted := captureUpdatePosts(a)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Scroll(ui.Point{X: 195, Y: 600}, 0, 3000)
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	runUpdatePost(t, posted)
	tt.Advance(time.Second)
	tt.Frame()
	if checks != 1 || a.update.state != updateAvailable || a.update.release == nil || a.update.release.Version != "9.9.9" || !a.update.sheetOpen {
		t.Fatalf("manual check = %d, state = %v, sheetOpen = %v, release = %+v", checks, a.update.state, a.update.sheetOpen, a.update.release)
	}
	if err := tt.Click("立即下载 · 18.0 MB"); err != nil {
		t.Fatal(err)
	}
	runUpdatePost(t, posted)
	runUpdatePost(t, posted)
	tt.Advance(time.Second)
	tt.Frame()
	if a.update.state != updateReady || installed != 1 {
		t.Fatalf("installed update state = %v, installed = %d", a.update.state, installed)
	}
	if err := tt.Click("稍后安装"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("打开问题反馈"); err != nil {
		t.Fatal(err)
	}
	if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != "https://github.com/Amamiya23/Lilt/issues" {
		t.Fatalf("opened URLs = %v", urls)
	}
}

// Mobile toasts auto-dismiss after the shorter mobile timeout and can be swiped left to dismiss.
func TestMobileToastDismissAndDuration(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)

	// Auto-dismiss after mobileToastTimeout (~2s) instead of the 4s default.
	a.toast = "已添加到播放列表"
	a.refreshView()
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find("已添加到播放列表"); !ok {
		t.Fatal("toast did not appear")
	}
	tt.Advance(mobileToastTimeout + 300*time.Millisecond)
	if _, ok := tt.Find("已添加到播放列表"); ok {
		t.Fatal("mobile toast lingered past mobileToastTimeout")
	}

	// Left-swipe dismisses immediately; a tiny drag snaps back without dismissing.
	a.toast = "已设为下一首播放"
	a.refreshView()
	tt.Advance(250 * time.Millisecond)
	r, ok := tt.Find("已设为下一首播放")
	if !ok {
		t.Fatal("second toast did not appear")
	}
	pt := r.Center()
	tt.FingerDown(pt)
	tt.FingerMove(ui.Point{X: pt.X - 15, Y: pt.Y})
	tt.FingerUp(ui.Point{X: pt.X - 15, Y: pt.Y})
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.Find("已设为下一首播放"); !ok {
		t.Fatal("tiny drag dismissed toast")
	}
	r, _ = tt.Find("已设为下一首播放")
	pt = r.Center()
	tt.FingerDown(pt)
	tt.FingerMove(ui.Point{X: pt.X - 80, Y: pt.Y})
	tt.FingerUp(ui.Point{X: pt.X - 80, Y: pt.Y})
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.Find("已设为下一首播放"); ok {
		t.Fatal("left swipe did not dismiss mobile toast")
	}
}

// Render compact pages using the catalog fixtures for visual review.
func TestMobileDetailFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for name, r := range map[string]route{"daily": {page: pageDaily}, "sheet": {page: pageDaily}, "search": {page: pageSearch, query: "MyGO"}, "settings": {page: pageSettings}, "user": {page: pageUser, id: 9}, "artist": {page: pageArtist, id: 7}} {
		a := catalogApp()
		a.mobile = true
		a.route = r
		a.query = r.query
		a.daily = a.artists[7].profile.Songs
		a.pl = queuePopupApp(9).pl
		tt := ui.NewTester(a.view, 390, 800)
		if name == "sheet" {
			tt.Click("歌曲操作")
		}
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "mobile-"+name+".png", tt)
	}
}
