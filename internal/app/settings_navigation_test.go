package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Opening the guest account menu must not start login until its login action is chosen.
func TestGuestAccountMenuLogin(t *testing.T) {
	asked := make(chan struct{}, 1)
	begin := beginLoginQR
	beginLoginQR = func() (string, error) { asked <- struct{}{}; return "", errors.New("offline") }
	t.Cleanup(func() { beginLoginQR = begin })
	a := newTestApp()
	a.settings = defaultSettings()
	tt := ui.NewTester(a.view, 1000, 700)
	if err := tt.Click("账户"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.accountMenuOpen().Peek() || a.login.open || len(asked) != 0 {
		t.Fatal("opening the account menu started login")
	}
	if tt.Focused("登录 QQ 音乐") {
		t.Fatal("opening the guest menu with the mouse focused its login action")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.accountMenuOpen().Peek() {
		t.Fatal("Escape left the guest menu open")
	}
	if err := tt.Click("账户"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("登录 QQ 音乐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.accountMenuOpen().Peek() || !a.login.open {
		t.Fatal("login did not replace the guest menu")
	}
	wait(t, asked, "the guest login QR")
}

// Settings from the sidebar uses the main route without duplicating history or creating a window.
func TestSidebarSettingsPage(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS opens a native settings window")
	}
	for _, signedIn := range []bool{false, true} {
		t.Run(fmt.Sprint(signedIn), func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			if signedIn {
				a.profile = &qqmusic.Profile{UserID: 1, Nickname: "小明"}
			}
			tt := ui.NewTester(a.view, 1180, 780)
			for range 2 {
				if err := tt.Click("设置"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if a.route.page != pageSettings || a.settingsWin != nil || a.accountMenuOpen().Peek() || a.login.open {
					t.Fatalf("settings did not open in the main window: route %+v", a.route)
				}
				if len(a.history) != 0 {
					t.Fatalf("settings history = %v", a.history)
				}
			}
			a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "宝船"}})
			a.nowPlaying = true
			a.openSettings()
			tt.Frame()
			if a.nowPlaying || len(a.history) != 0 {
				t.Fatal("reopening settings did not dismiss Now Playing without duplicating history")
			}
		})
	}
}

// Switching between Settings and Charts starts each root at the top and leaves Back inactive.
func TestSettingsNavigationResetsScroll(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS opens a native settings window")
	}
	a := newTestApp()
	a.settings = defaultSettings()
	for i := range 40 {
		name := fmt.Sprintf("浏览歌单%02d", i+1)
		a.charts = append(a.charts, qqmusic.Playlist{ID: int64(i + 1), Name: name})
	}
	a.switchRoot(route{page: pageCharts})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	for _, label := range []string{"设置", "排行榜", "设置"} {
		tt.Scroll(ui.Point{X: 1000, Y: 550}, 0, 500)
		tt.Frame()
		if !a.topEdge() {
			t.Fatalf("%+v did not scroll", a.route)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Key(0, ui.KeyBack)
		tt.Frame()
		if !tt.Checked(label) || a.topEdge() || len(a.history) != 0 {
			t.Fatalf("%s: route %+v, scrolled %v, history %v", label, a.route, a.topEdge(), a.history)
		}
	}
}

// Embedded settings must let Space toggle a focused switch rather than pause the playing song.
func TestSettingsPageSpaceTogglesControl(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.route = route{page: pageSettings}
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "宝船"}})
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	tt := ui.NewTester(a.view, 1180, 780)
	if err := tt.Click("切换播放操作淡入淡出"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	before := a.settings.PlaybackFade
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.settings.PlaybackFade == before || !a.pl.Playing() {
		t.Fatal("Space was taken from the focused setting by the playback shortcut")
	}
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved settings
	if err := json.Unmarshal(b, &saved); err != nil || saved.PlaybackFade != a.settings.PlaybackFade {
		t.Fatalf("keyboard change was not saved: %v", err)
	}
}

func saveSettingsFrame(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, tt.Image())
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("write frame: %v, %v", err, closeErr)
	}
}

// Switching appearance across a theme rebuild keeps the segmented capsule sliding from its live position.
func TestSettingsAppearanceSlideAcrossTheme(t *testing.T) {
	originalSetSource := setThemeSource
	t.Cleanup(func() { setThemeSource = originalSetSource })
	setThemeSource = func(mygo.ThemeSource) {}

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Appearance = "light"
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.route = route{page: pageSettings}
	tt := ui.NewTester(a.view, 1100, 780)
	tt.SetDark(false)
	tt.Frame()
	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("switching appearance across themes lost the segmented slide animation")
	}
	// Clicking back mid-slide should continue from the live intermediate position rather than jumping back to index 2.
	tt.Advance(60 * time.Millisecond)
	if err := tt.Click("浅色"); err != nil {
		t.Fatal(err)
	}
	slide := a.segmentSlides[segmentAppearance]
	if slide == nil || slide.from <= 1 || slide.from >= 2 {
		t.Fatalf("mid-slide rebuild started from %+v, want an intermediate position in (1, 2)", slide)
	}
	tt.SetDark(false)
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("reversing appearance mid-slide lost the segmented slide animation")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.Animating() || tt.FrameRequested() {
		t.Fatal("appearance slide did not settle after theme switch")
	}
}

// Opening a select keeps the menu right-aligned while only the chosen label sizes the trigger.
func TestSettingsSelectLayout(t *testing.T) {
	fonts := []string{"跟随默认"}
	for i := range 12 {
		fonts = append(fonts, fmt.Sprintf("Font Family %d", i))
	}
	for _, tc := range []struct {
		name     string
		options  []string
		minPopup float32
		maxPopup float32
	}{
		{"short", []string{"标准", "烟雾", "波浪"}, 108, 120},
		{"mixed", []string{"标准", "自动跟随系统的设置"}, 152, 240},
		{"fonts", fonts, 220, 240},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := tc.options[0]
			var labelWidth float32
			tt := ui.NewTester(func() {
				labelWidth = ui.ShapeText(tc.options[1], style.FontSize(13), 0).Width
				ui.Row().Style(style.Justify(style.End), style.Padding(16)).Children(func() {
					settingSelect(&value, tc.options).Label("选择")
				})
			}, 400, 520)
			tt.Frame()
			trigger, ok := tt.Find("选择")
			if !ok || trigger.W < 88 || trigger.W > 104 {
				t.Fatalf("expected compact trigger, got %v", trigger)
			}
			if err := tt.Click("选择"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(400 * time.Millisecond)
			list, ok := tt.AccessByRole(ui.RoleList, "")
			popup := list.Bounds
			if !ok || popup.W < tc.minPopup || popup.W > tc.maxPopup || popup.W <= trigger.W {
				t.Fatalf("popup %v for trigger %v", popup, trigger)
			}
			if dx := popup.X + popup.W - (trigger.X + trigger.W); dx < -1 || dx > 1 {
				t.Fatalf("right edges differ by %v", dx)
			}
			if tc.name == "mixed" {
				if popup.W < labelWidth+46 {
					t.Fatalf("popup %v clips label of width %v", popup, labelWidth)
				}
				if err := tt.Click(tc.options[1]); err != nil {
					t.Fatal(err)
				}
				tt.Advance(250 * time.Millisecond)
				updated, ok := tt.Find("选择")
				if !ok || value != tc.options[1] || updated.W < labelWidth+46 || updated.W > 180 {
					t.Fatalf("trigger %v after selecting %q", updated, value)
				}
				if tt.FrameRequested() {
					t.Fatal("select kept requesting frames after settling")
				}
			}
		})
	}
}

// Opening and closing a select animate smoothly across enter and exit, then settle to zero idle frames.
func TestSettingsSelectMotion(t *testing.T) {
	value := "标准"
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Justify(style.End), style.Padding(16)).Children(func() {
			settingSelect(&value, []string{"标准", "烟雾", "波浪"}).Label("选择")
		})
	}, 360, 260)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("closed select requested idle frames on mount")
	}

	if err := tt.Click("选择"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(50 * time.Millisecond)
	if !tt.FrameRequested() {
		t.Fatal("opening select did not animate")
	}
	tt.Advance(300 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("open select did not settle to idle")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Advance(40 * time.Millisecond)
	if !tt.FrameRequested() {
		t.Fatal("closing select did not animate exit")
	}
	tt.Advance(300 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("closed select did not settle to idle after exit")
	}
}

// The long font menu used to open upward into the window buttons.
func TestSettingsSelectAvoidsTitleBar(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("settings use a separate native window")
	}
	options := make([]string, 30)
	for i := range options {
		options[i] = fmt.Sprintf("Font %d", i)
	}
	value := options[0]
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Justify(style.End), style.Padding(390, 24, 0, 0)).Children(func() {
			settingSelect(&value, options).Label("选择歌词字体")
		})
	}, 680, 720)
	tt.Frame()
	if err := tt.Click("选择歌词字体"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	trigger, _ := tt.Find("选择歌词字体")
	list, ok := tt.AccessByRole(ui.RoleList, "")
	b := list.Bounds
	if !ok || b.Y < buttonsHeight || b.H <= 0 || b.Y+b.H > trigger.Y || b.X+b.W != trigger.X+trigger.W {
		t.Fatalf("menu %v, trigger %v, title bar height %d", b, trigger, buttonsHeight)
	}
}

// Save open settings menus in both themes for visual inspection.
func TestSettingsSelectFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, theme := range []string{"light", "dark"} {
		for _, menu := range []struct{ name, label string }{
			{"progress", "选择进度条样式"}, {"font", "选择歌词字体"},
		} {
			a := newTestApp()
			a.settings = defaultSettings()
			a.tray = &mygo.Tray{}
			tt := ui.NewTester(a.settingsView, 680, 920)
			tt.SetDark(theme == "dark")
			tt.Frame()
			if menu.name == "font" {
				// Leave room below the trigger for the scrollable menu.
				tt.Scroll(ui.Point{X: 320, Y: 500}, 0, 360)
				tt.Frame()
			}
			if err := tt.Click(menu.label); err != nil {
				t.Fatal(err)
			}
			tt.Advance(400 * time.Millisecond)
			saveSettingsFrame(t, "settings-select-"+menu.name+"-"+theme+".png", tt)
		}
	}
}

// Moving across options slides one highlight without committing the hovered value.
func TestSettingsSelectHoverGlide(t *testing.T) {
	value := "A"
	tt := ui.NewTester(func() {
		settingSelect(&value, []string{"A", "B", "C"}).Label("选择")
	}, 300, 240)
	tt.Frame()
	if err := tt.Click("选择"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	from, okFrom := tt.Find("B")
	to, okTo := tt.Find("C")
	if !okFrom || !okTo {
		t.Fatal("select options missing")
	}
	rest := tt.Image()
	tt.MoveTo(ui.Point{X: from.X + 20, Y: from.Y + from.H/2})
	tt.Advance(400 * time.Millisecond)
	tt.MoveTo(ui.Point{X: to.X + 20, Y: to.Y + to.H/2})
	assertHoverHidden(t, tt, rest, to)
	assertHoverGlides(t, tt, rest, from, to)
	if !tt.Focused("C") || value != "A" {
		t.Fatal("hover should move focus but keep the selected value")
	}
}

// Navigating the quality menu leaves playback settings alone until Enter commits the choice.
func TestSettingsQualityKeyboard(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.Quality = "lossless"
		a.settings.path = filepath.Join(t.TempDir(), "settings.json")
		a.tray = &mygo.Tray{}
		a.route = route{page: pageSettings}
		tt := ui.NewTester(a.view, 1100, 780)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Focus("选择播放音质"); err != nil {
			t.Fatal(err)
		}
		for _, key := range []ui.Key{ui.KeyEscape, ui.KeyEnter} {
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if a.settings.Quality != "lossless" || !tt.Focused("Hi-Res（FLAC）") {
				t.Fatal("moving focus should preview Hi-Res and keep the lossless setting")
			}
			if key == ui.KeyEscape {
				name := "settings-quality-keyboard-light.png"
				if dark {
					name = "settings-quality-keyboard-dark.png"
				}
				saveSettingsFrame(t, name, tt)
			}
			tt.Key(0, key)
			tt.Frame()
			if !tt.Focused("选择播放音质") || a.route.page != pageSettings {
				t.Fatal("closing the quality menu did not return to the settings control")
			}
		}
		if a.settings.Quality != "hires" {
			t.Fatal("Enter did not apply Hi-Res")
		}
	}
}

// Clicking feedback in either settings host opens the repository's Issues page.
func TestSettingsFeedbackOpensIssues(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.route = route{page: pageSettings}
	for _, host := range []struct {
		name  string
		view  func()
		width int
	}{
		{"main page", a.view, 1180},
		{"settings window", a.settingsView, 560},
	} {
		t.Run(host.name, func(t *testing.T) {
			tt := ui.NewTester(host.view, float32(host.width), 720)
			tt.Frame()
			tt.Scroll(ui.Point{X: float32(host.width) / 2, Y: 550}, 0, 2000)
			tt.Frame()
			if err := tt.Click("打开问题反馈"); err != nil {
				t.Fatal(err)
			}
			if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != "https://github.com/Amamiya23/Lilt/issues" {
				t.Fatalf("opened URLs = %v", urls)
			}
		})
	}
}

// The directory picker must be attached to whichever window hosts settings.
func TestCacheDirectoryPickerHost(t *testing.T) {
	picker := pickCacheDirectory
	defer func() { pickCacheDirectory = picker }()
	a := newTestApp()
	a.win = &mygo.Window{}
	for _, detached := range []bool{false, true} {
		parent := a.win
		if detached {
			a.settingsWin = &mygo.Window{}
			parent = a.settingsWin
		}
		pickCacheDirectory = func(opts mygo.OpenDialogOptions) ([]string, error) {
			if opts.Parent != parent {
				t.Fatal("picker was attached to the wrong settings host")
			}
			return nil, nil
		}
		a.chooseCacheDirectory()
	}
}

// With NM_FRAMES set, saves embedded settings at narrow, regular and wide window sizes.
func TestSettingsPageFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		for _, width := range []int{880, 1180, 1600} {
			a := newTestApp()
			a.settings = defaultSettings()
			a.tray = &mygo.Tray{}
			a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "宝船", Artists: []qqmusic.Artist{{Name: "DOUDOU"}}, Duration: 200000}})
			a.switchRoot(route{page: pageSettings})
			tt := ui.NewTester(a.view, float32(width), 780)
			tt.SetDark(dark)
			tt.Frame()
			for _, bottom := range []bool{false, true} {
				if bottom {
					tt.Scroll(ui.Point{X: float32(width - 100), Y: 550}, 0, 2000)
					tt.Frame()
				}
				name := fmt.Sprintf("settings-page-%d-dark-%t-bottom-%t.png", width, dark, bottom)
				saveSettingsFrame(t, name, tt)
			}
		}
	}
}

// A selected directory is copied, committed and used without restarting.
func TestCacheDirectorySettings(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cache = newSongCache(a.settings)
	a.art.disk = a.pl.Cache
	old := a.pl.Cache
	writeCacheFixture(t, filepath.Join(old.Directory(), "1-exhigh.mp3"), "old song")
	writeCacheFixture(t, filepath.Join(old.Directory(), "1-exhigh.json"), `{"level":"exhigh","type":"mp3","size":8}`)
	selected := t.TempDir()
	posted := make(chan func(), 100)
	a.postFn = func(fn func()) { posted <- fn }
	picker := pickCacheDirectory
	defer func() { pickCacheDirectory = picker }()
	pickCacheDirectory = func(mygo.OpenDialogOptions) ([]string, error) { return []string{selected}, nil }
	tt := ui.NewTester(a.settingsView, 560, 2000)
	tt.Frame()
	if err := tt.Click("更改缓存目录"); err != nil {
		t.Fatal(err)
	}
	pumpCacheMove(t, a, posted)
	if a.settings.CacheDir != selected || a.settings.PendingCacheDir != nil || a.pl.Cache == old || a.art.disk != a.pl.Cache {
		t.Fatal("live cache was not committed")
	}
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved settings
	if err := json.Unmarshal(b, &saved); err != nil || saved.CacheDir != selected {
		t.Fatalf("saved settings: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for old.Size() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if old.Size() != 0 {
		t.Fatal("source was not cleaned")
	}
}

func pumpCacheMove(t *testing.T, a *app, posted <-chan func()) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for a.cacheMoving {
		select {
		case fn := <-posted:
			fn()
		case <-timeout:
			t.Fatal("migration timed out")
		}
	}
}

// Cancelled, failed, or unwritable selections leave the live cache and persisted path unchanged.
func TestCacheDirectorySelectionFailure(t *testing.T) {
	for _, scenario := range []string{"cancel", "picker error", "blocked directory", "save error"} {
		t.Run(scenario, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.settings.CacheDir = t.TempDir()
			a.settings.path = filepath.Join(t.TempDir(), "settings.json")
			if err := a.settings.save(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(a.settings.path)
			if err != nil {
				t.Fatal(err)
			}
			a.pl.Cache = newSongCache(a.settings)
			previousCache, previousDir := a.pl.Cache, a.settings.CacheDir
			selected := t.TempDir()
			if scenario == "blocked directory" {
				writeCacheFixture(t, filepath.Join(selected, "Lilt"), "a file blocks the directory")
			}
			if scenario == "save error" {
				blocker := filepath.Join(t.TempDir(), "file")
				writeCacheFixture(t, blocker, "a file blocks settings writes")
				a.settings.path = filepath.Join(blocker, "settings.json")
			}
			picker := pickCacheDirectory
			defer func() { pickCacheDirectory = picker }()
			pickCacheDirectory = func(mygo.OpenDialogOptions) ([]string, error) {
				switch scenario {
				case "cancel":
					return nil, nil
				case "picker error":
					return nil, errors.New("picker unavailable")
				default:
					return []string{selected}, nil
				}
			}
			posted := make(chan func(), 100)
			a.postFn = func(fn func()) { posted <- fn }
			tt := ui.NewTester(a.settingsView, 560, 2000)
			tt.Frame()
			if err := tt.Click("更改缓存目录"); err != nil {
				t.Fatal(err)
			}
			if a.cacheMoving {
				pumpCacheMove(t, a, posted)
			}
			if a.pl.Cache != previousCache || a.settings.CacheDir != previousDir {
				t.Fatal("unsuccessful selection changed the cache")
			}
			if scenario != "cancel" && a.cacheDirError == "" {
				t.Fatal("the failed selection was not reported")
			}
			if scenario != "save error" {
				after, err := os.ReadFile(a.settings.path)
				if err != nil || string(after) != string(before) {
					t.Fatalf("persisted settings changed: %v", err)
				}
			}
		})
	}
}

// Restoring the default switches the live cache to the platform directory.
func TestRestoreDefaultCacheDirectory(t *testing.T) {
	root := t.TempDir()
	mygo.App.SetPath(mygo.PathCache, root)
	defer mygo.App.SetPath(mygo.PathCache, "")
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cache = newSongCache(a.settings)
	posted := make(chan func(), 100)
	a.postFn = func(fn func()) { posted <- fn }
	tt := ui.NewTester(a.settingsView, 560, 2000)
	tt.Frame()
	if err := tt.Click("恢复默认缓存目录"); err != nil {
		t.Fatal(err)
	}
	pumpCacheMove(t, a, posted)
	if a.settings.CacheDir != "" || a.settings.PendingCacheDir != nil || a.pl.Cache.Directory() != filepath.Join(root, "songs") {
		t.Fatal("default cache was not selected")
	}
}

// A measurement finishing after a directory switch must not replace the new directory's usage.
func TestCacheMeasurementAfterDirectoryChange(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	oldCache := newSongCache(a.settings)
	a.settings.CacheDir = t.TempDir()
	a.pl.Cache = newSongCache(a.settings)
	a.cacheMeasured(a.pl.Cache, 15)
	a.cacheMeasured(oldCache, 99)
	if a.cacheUsed != 15 {
		t.Fatalf("usage = %d, want the current cache's 15", a.cacheUsed)
	}
}

// If the completed migration cannot be saved, the original cache and pending choice stay selected.
func TestCacheDirectoryCommitFailure(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	destination := t.TempDir()
	a.settings.PendingCacheDir = &destination
	blocker := filepath.Join(t.TempDir(), "file")
	writeCacheFixture(t, blocker, "settings writes fail here")
	a.settings.path = filepath.Join(blocker, "settings.json")
	a.pl.Cache = newSongCache(a.settings)
	original := a.pl.Cache
	source := filepath.Join(original.Directory(), "1-exhigh.mp3")
	writeCacheFixture(t, source, "old song")
	writeCacheFixture(t, filepath.Join(original.Directory(), "1-exhigh.json"), `{"level":"exhigh","type":"mp3","size":8}`)
	posted := make(chan func(), 100)
	a.postFn = func(fn func()) { posted <- fn }
	a.changeCacheDirectory(destination)
	pumpCacheMove(t, a, posted)
	if a.cacheDirError == "" {
		t.Fatal("the failed settings write was ignored")
	}
	if a.pl.Cache != original || a.settings.PendingCacheDir == nil || a.settings.CacheDir == destination {
		t.Fatal("failed commit changed the selected cache")
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("source removed after failed commit: %v", err)
	}
}

// A legacy pending directory starts moving in the background while the main view remains mounted.
func TestLegacyPendingCacheDirMigratesLive(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	target := t.TempDir()
	a.settings.PendingCacheDir = &target
	a.pl.Cache = newSongCache(a.settings)
	posted := make(chan func(), 100)
	a.postFn = func(fn func()) { posted <- fn }
	a.startPendingCacheMigration()
	if !a.cacheMoving {
		t.Fatal("legacy migration did not start")
	}
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	pumpCacheMove(t, a, posted)
	if a.settings.CacheDir != target || a.settings.PendingCacheDir != nil {
		t.Fatal("legacy choice did not commit")
	}
}

// Moving a cache removes old cache files and empty folders while keeping unrelated user files intact.
func TestCacheMigrationMovesAndRemovesEmptyDirs(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	oldParent := t.TempDir()
	a.settings.CacheDir = oldParent
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cache = newSongCache(a.settings)
	a.art.disk = a.pl.Cache
	oldDir := a.pl.Cache.Directory()
	writeCacheFixture(t, filepath.Join(oldDir, "1-exhigh.mp3"), "moved song")
	writeCacheFixture(t, filepath.Join(oldDir, "1-exhigh.json"), `{"level":"exhigh","type":"mp3","size":10}`)
	writeCacheFixture(t, filepath.Join(oldDir, "covers", "abandoned.part"), "partial")
	personal := filepath.Join(oldParent, "my-music.mp3")
	writeCacheFixture(t, personal, "keep me")

	selected := t.TempDir()
	posted := make(chan func(), 100)
	a.postFn = func(fn func()) { posted <- fn }
	a.changeCacheDirectory(selected)
	pumpCacheMove(t, a, posted)

	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(oldParent, "Lilt")); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("empty old Lilt cache folder still remains at %s", filepath.Join(oldParent, "Lilt"))
		}
		time.Sleep(time.Millisecond)
	}
	if got, err := os.ReadFile(filepath.Join(selected, "Lilt", "songs", "1-exhigh.mp3")); err != nil || string(got) != "moved song" {
		t.Fatalf("moved song in target = %q, %v", got, err)
	}
	if got, err := os.ReadFile(personal); err != nil || string(got) != "keep me" {
		t.Fatalf("unrelated user file changed = %q, %v", got, err)
	}
}

// Migration no longer changes the settings row height and stops animating when done or motion is reduced.
func TestCacheMigrationTrayFrameBudget(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	row := ui.NewTester(a.cacheDirectoryRow, 560, 200)
	row.Frame()
	before, ok := row.Find("缓存目录行")
	if !ok {
		t.Fatal("cache directory row missing")
	}
	a.cacheMovePhase, a.cacheMoving = cacheMoveCopying, true
	a.cacheMoveTotal, a.cacheMoveDone = 100, 42
	a.refreshView()
	row.Frame()
	after, ok := row.Find("缓存目录行")
	if !ok || before != after {
		t.Fatalf("cache row moved: before=%+v after=%+v", before, after)
	}
	tt := ui.NewTester(a.settingsView, 560, 720)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.FrameRequested() {
		t.Fatal("moving indicator did not animate")
	}
	a.cacheMovePhase, a.cacheMoving, a.cacheMoveDone = cacheMoveDone, false, 100
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("completed migration still requests frames")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.cacheMovePhase = cacheMoveCopying
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("reduced motion still requests frames")
	}
}

// The overlay blocks navigation while moving and releases it on completion.
func TestCacheMigrationOverlayHostAndPassThrough(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.route = route{page: pageSettings}
	a.cacheMoving, a.cacheMovePhase = true, cacheMoveCopying
	tt := ui.NewTester(a.view, 960, 680)
	tt.Frame()
	home := find(t, tt, "首页")
	tt.ClickAt(ui.Point{X: home.X + home.W/2, Y: home.Y + home.H/2})
	tt.Frame()
	if a.route.page != pageSettings {
		t.Fatal("navigation passed through the migration overlay")
	}
	a.cacheMoving, a.cacheMovePhase = false, cacheMoveDone
	a.refreshView()
	tt.Frame()
	if err := tt.Click("首页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.page == pageSettings {
		t.Fatal("completed migration still blocks navigation")
	}
}

// Clearing from settings during migration used to delete the source while it was being copied.
func TestCacheClearDuringMigration(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	a.pl.Cache = newSongCache(a.settings)
	writeCacheFixture(t, filepath.Join(a.pl.Cache.Directory(), "1-exhigh.mp3"), "source")
	a.cacheUsed, a.cacheMoving = 6, true
	tt := ui.NewTester(a.settingsView, 560, 2000)
	tt.Frame()
	if err := tt.Click("清除"); err != nil {
		t.Fatal(err)
	}
	if a.cacheUsed != 6 || a.pl.Cache.Size() != 6 {
		t.Fatal("clearing during migration modified the source cache")
	}
}

func writeCacheFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCacheLimitSettingsLabelAndSharedUsage(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheDir = t.TempDir()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cache = newSongCache(a.settings)
	a.art.disk = a.pl.Cache
	if !a.pl.Cache.KeepCover("https://example.com/cover.jpg", []byte("cover-bytes")) {
		t.Fatal("failed to cache cover")
	}
	if !a.pl.Cache.KeepLyrics(1, "[00:01.00]test", "", "") {
		t.Fatal("failed to cache lyrics")
	}
	a.cacheUsed = a.pl.Cache.Size()
	if a.cacheUsed <= 0 {
		t.Fatalf("expected shared cache usage > 0, got %d", a.cacheUsed)
	}
	tt := ui.NewTester(a.settingsView, 560, 2000)
	tt.Frame()
	if _, ok := tt.Find("歌曲缓存"); ok {
		t.Fatal("old label 歌曲缓存 is still present")
	}
	if _, ok := tt.Find("缓存上限"); !ok {
		t.Fatal("new label 缓存上限 not found")
	}
	if err := tt.Click("选择缓存上限"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.CacheMB != 0 {
		t.Fatalf("CacheMB = %d, want 0", a.settings.CacheMB)
	}
}

// The playback fade switch must control quitting as well as pause and resume.
func TestQuitAudioFollowsPlaybackFadeSetting(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tt := ui.NewTester(a.settingsView, 560, 2000)
	tt.Frame()
	previous := shutdownAudio
	defer func() { shutdownAudio = previous }()
	var durations []time.Duration
	shutdownAudio = func(ctx context.Context, fade time.Duration) error {
		if ctx.Err() != nil {
			t.Fatal("shutdown received an expired context")
		}
		durations = append(durations, fade)
		return nil
	}
	a.finishAudio()
	if err := tt.Click("切换播放操作淡入淡出"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.finishAudio()
	if len(durations) != 2 || durations[0] != player.FadeOutDuration || durations[1] != 0 {
		t.Fatalf("shutdown fade durations = %v", durations)
	}
}

func TestMainWindowCloseUsesConfiguredExitBehavior(t *testing.T) {
	a := newTestApp()
	a.tray = &mygo.Tray{}
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tt := ui.NewTester(a.settingsView, 560, 2000)
	tt.Frame()
	// Verify both the default hide behavior and the real settings control.
	hideLabel := "关闭主窗口时最小化到托盘"
	switch runtime.GOOS {
	case "darwin":
		hideLabel = "关闭主窗口时保持后台运行"
	case "linux":
		hideLabel = "关闭主窗口时隐藏到托盘"
	}
	for _, exit := range []bool{false, true} {
		if exit {
			if err := tt.Click(hideLabel); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		hides, quits := 0, 0
		e := &mygo.CloseEvent{}
		a.mainWindowClose(e, func() { hides++ }, func() { quits++ })
		if !e.DefaultPrevented() || (exit && (quits != 1 || hides != 0)) || (!exit && (hides != 1 || quits != 0)) {
			t.Fatalf("exit=%t: hides=%d quits=%d", exit, hides, quits)
		}
	}
	// Without a usable tray/Dock, hiding must never strand the application.
	a.tray = nil
	a.settings.QuitOnClose = false
	if !a.canHideOnClose() {
		quits := 0
		a.mainWindowClose(&mygo.CloseEvent{}, func() { t.Fatal("hid without a tray") }, func() { quits++ })
		if quits != 1 {
			t.Fatal("did not quit without a way to restore the window")
		}
	}
	// Closing windows during a real quit must neither hide nor re-enter Quit.
	a.quitting = true
	e := &mygo.CloseEvent{}
	a.mainWindowClose(e, func() { t.Fatal("hid during quit") }, func() { t.Fatal("recursive quit") })
	if e.DefaultPrevented() {
		t.Fatal("window prevented final quit")
	}
}
