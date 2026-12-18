package app

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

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

// The single-row dock centers the two-tab nav when idle and places the compact player beside it when a track is cued.
func TestMobileDockSingleRow(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	home, okHome := tt.Find("首页")
	library, okLibrary := tt.Find("我的")
	if !okHome || !okLibrary || home.Y+home.H/2 != library.Y+library.H/2 {
		t.Fatalf("idle nav tabs not on one row: home %v (%v), library %v (%v)", home, okHome, library, okLibrary)
	}
	if center := (home.X + library.X + library.W) / 2; abs32(center-195) > 1 {
		t.Fatalf("idle nav center %.1f, want 195", center)
	}
	if _, ok := tt.Find("正在播放"); ok {
		t.Fatal("idle dock showed the mini player")
	}

	a.pl.Cue(a.daily)
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	home, okHome = tt.Find("首页")
	mini, okMini := tt.Find("正在播放")
	if !okHome || !okMini {
		t.Fatalf("cued dock missing nav or mini player: nav %v, mini %v", okHome, okMini)
	}
	if home.Y+home.H/2 != mini.Y+mini.H/2 {
		t.Fatalf("nav and mini player not on the same row: nav %v, mini %v", home, mini)
	}
	library, _ = tt.Find("我的")
	if library.X+library.W > mini.X {
		t.Fatalf("mini player overlaps the nav pill: nav %v, mini %v", library, mini)
	}
	if _, ok := tt.Find("下一首"); ok {
		t.Fatal("mini player still exposed a separate next button")
	}
}

// The home header search button pushes a search sub-page whose back button returns to home,
// including after submitting a search query (regression: searchFor called switchRoot and cleared history).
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
	if a.route.page != pageSearch || a.route.query != "" || len(a.history) != 1 || a.history[0].page != pageHome {
		t.Fatalf("search did not open as a home sub-page: route %v, history %v", a.route, a.history)
	}
	a.search("MyGO")
	tt.Advance(time.Second)
	if a.route.page != pageSearch || a.route.query != "MyGO" || len(a.history) != 1 || a.history[0].page != pageHome {
		t.Fatalf("submitting search lost home history: route %v, history %v", a.route, a.history)
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("search back: %v", err)
	}
	if a.route.page != pageHome || len(a.history) != 0 {
		t.Fatalf("search back returned to %v (history %v)", a.route, a.history)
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
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "mobile-copy.png", tt)
	}
	tt.Key(0, ui.KeyEscape)
	if a.songSheet.Peek() != nil || a.route.page != pageDaily {
		t.Fatal("sheet remained open or changed page")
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
	checkPassive("选择外观")
	tap("选择外观")
	if os.Getenv("NM_FRAMES") != "" {
		saveSettingsFrame(t, "appearance.png", tt)
	}
	tap("深色")
	tt.SetDark(true)
	if a.settings.Appearance != "dark" {
		t.Fatal("theme not changed")
	}
	fade := a.settings.PlaybackFade
	checkPassive("切换播放操作淡入淡出")
	tap("切换播放操作淡入淡出")
	if a.settings.PlaybackFade == fade {
		t.Fatal("tapping the switch did not toggle fade")
	}
	quality := a.settings.Quality
	tap("选择音质")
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
	tap("选择音质")
	tap("无损（FLAC）")
	if _, ok := tt.Find("Hi-Res（FLAC）"); ok || a.settings.Quality != "lossless" {
		t.Fatal("quality not changed")
	}
}

// The mobile settings switch toggles the shared flow backdrop choice.
func TestMobileSettingsBackdropSwitch(t *testing.T) {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageSettings}
	tt := ui.NewTester(a.view, 390, 800)
	tt.Advance(time.Second)
	if _, ok := tt.Find("动态背景"); !ok {
		t.Fatal("missing backdrop setting")
	}
	if err := tt.Click("切换动态背景"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.backdropStyle() != backdropFlow {
		t.Fatalf("backdrop = %q after turning flow on", a.settings.backdropStyle())
	}
	if err := tt.Click("切换动态背景"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.backdropStyle() != backdropFrosted {
		t.Fatalf("backdrop = %q after turning flow off", a.settings.backdropStyle())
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
	appearance, found := tt.Find("选择外观")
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
