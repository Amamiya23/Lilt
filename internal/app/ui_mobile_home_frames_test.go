package app

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

// Render logged-in mobile browse screens to review width and the first fold.
func TestMobileBrowseFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for name, page := range map[string]pageKind{"library": pageLibrary, "home": pageHome, "charts": pageCharts} {
		for _, dark := range []bool{false, true} {
			suffix := ""
			if dark {
				suffix = "-dark"
			}
			a := mobileBrowseFixture(page)
			if page == pageHome {
				tall := ui.NewTester(a.view, 390, 1250)
				tall.SetDark(dark)
				tall.Advance(time.Second)
				tall.Frame()
				saveSettingsFrame(t, "mobile-home-full"+suffix+".png", tall)
			}
			tt := ui.NewTester(a.view, 390, 844)
			tt.SetDark(dark)
			tt.Advance(time.Second)
			tt.Frame()
			saveSettingsFrame(t, "mobile-browse-"+name+suffix+".png", tt)
		}
	}
}

// seedMobileCover stores a tinted cover at the sizes the mobile home asks for.
func seedMobileCover(a *app, url string, tint s.Color) {
	for _, px := range []int{120, 180, 300, 500} {
		a.art.art[qqmusic.Sized(url, px)] = &artwork{
			bmp: solidBitmap(tint), backdrop: solidBitmap(tint), tint: tint, ready: artBackdrop,
		}
	}
}

func mobileBrowseFixture(page pageKind) *app {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: page}
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	dailyTints := []s.Color{s.RGB(46, 132, 176), s.RGB(196, 84, 138), s.RGB(226, 162, 78), s.RGB(88, 148, 108)}
	tracks := a.artists[7].profile.Songs
	daily := make([]qqmusic.Track, 0, len(tracks))
	for i, tr := range tracks {
		tr.Album.PicURL = fmt.Sprintf("daily-%d", i)
		seedMobileCover(a, tr.Album.PicURL, dailyTints[i%len(dailyTints)])
		daily = append(daily, tr)
	}
	a.daily = daily
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "值得红心的宝藏歌曲", Tracks: a.daily}}}
	// Include covers that blend into the page in each appearance.
	recTints := []s.Color{s.RGB(78, 150, 118), radixPaper, radixSage(true, 1), s.RGB(170, 104, 168), s.RGB(214, 160, 86), s.RGB(96, 158, 172)}
	recPlays := []float64{9640000, 1410000, 320000, 128000000, 85000, 4200000}
	for i, title := range []string{"春日来信", "深夜循环", "雨后散步", "日系摇滚", "晴空之下", "温柔晚风"} {
		url := fmt.Sprintf("rec-%d", i)
		seedMobileCover(a, url, recTints[i%len(recTints)])
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(100 + i), Name: title, CoverURL: url, PlayCount: recPlays[i%len(recPlays)]})
	}
	chartTints := []s.Color{s.RGB(18, 20, 22), s.RGB(24, 22, 24), s.RGB(96, 132, 206), s.RGB(92, 168, 128), s.RGB(188, 142, 84), s.RGB(140, 116, 194)}
	for i, title := range []string{"飙升榜", "热歌榜", "新歌榜", "流行指数榜", "摇滚榜", "日本榜"} {
		url := fmt.Sprintf("chart-%d", i)
		seedMobileCover(a, url, chartTints[i%len(chartTints)])
		a.charts = append(a.charts, qqmusic.Playlist{
			ID: int64(i + 1), Name: title, CoverURL: url, UpdateFreq: "每日更新",
			Preview: []qqmusic.ChartLine{{First: "春日影", Second: "MyGO!!!!!"}, {First: "迷星叫", Second: "MyGO!!!!!"}, {First: "碧天伴走", Second: "MyGO!!!!!"}},
		})
	}
	a.mine = []qqmusic.Playlist{{ID: 88, Name: "我喜欢", SpecialType: 5}, {ID: 89, Name: "深夜循环"}}
	a.saved = a.charts
	for i, title := range []string{"春日来信", "深夜循环", "雨后散步", "日系摇滚", "晴空之下", "温柔晚风"} {
		url := fmt.Sprintf("featured-%d", i)
		seedMobileCover(a, url, recTints[(i+2)%len(recTints)])
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(200 + i), Name: title, CoverURL: url})
	}
	return a
}

// Render both glass surfaces over scrolling content and the single-bar idle state.
func TestMobileDockFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, name := range []string{"light", "dark", "idle", "library"} {
		a := mobileBrowseFixture(pageHome)
		// Distinct cover colors make it easier to see the backdrop through the glass.
		for i, tint := range []s.Color{radixGreen(false, 7), radixSage(true, 6), radixRed(false, 6), radixRed(true, 7), radixGreen(true, 7), radixSage(false, 7)} {
			pl := &a.recPlaylists[i]
			pl.CoverURL = pl.Name
			seedMobileCover(a, pl.CoverURL, tint)
		}
		if name != "idle" {
			a.pl.Cue(a.daily)
			a.pl.Seek(64 * time.Second)
		}
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetDark(name == "dark")
		tt.Advance(time.Second)
		if name == "library" {
			if err := tt.Click("我的"); err != nil {
				t.Fatal(err)
			}
		} else {
			a.pageState().scroll.ScrollTo(0, 95)
		}
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "mobile-dock-"+name+".png", tt)
	}
}

// Render both dock materials while a different tab is pressed, in both appearances and dock widths.
func TestMobileDockPressFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, style := range []string{mobileGlassLiquid, mobileGlassFrosted} {
		for _, dark := range []bool{false, true} {
			for _, compact := range []bool{false, true} {
				a := mobileBrowseFixture(pageHome)
				a.settings.MobileGlassStyle = style
				if compact {
					a.pl.Cue(a.daily)
				}
				tt := ui.NewTester(a.view, 390, 844)
				tt.SetDark(dark)
				tt.Advance(time.Second)
				search, ok := tt.Find("搜索")
				if !ok {
					t.Fatal("missing search tab")
				}
				tt.FingerDown(search.Center())
				tt.Advance(160 * time.Millisecond)
				appearance, width := "light", "idle"
				if dark {
					appearance = "dark"
				}
				if compact {
					width = "compact"
				}
				saveSettingsFrame(t, fmt.Sprintf("mobile-dock-press-%s-%s-%s.png", style, appearance, width), tt)
				tt.Close()
			}
		}
	}
}

// Render the mini-player circular wavy ring across progress extremes, play/pause
// transition, and the liquid-glass baseline in both appearances.
func TestMobileMiniWavyFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		appearance := "light"
		if dark {
			appearance = "dark"
		}
		a := mobileBrowseFixture(pageHome)
		a.settings.MobileGlassStyle = mobileGlassLiquid
		a.settings.setProgressEffect(progressSquiggly)
		a.pl.Cue(a.daily)
		out := audio.NewPlayer(&silence{})
		defer out.Close()
		a.pl.Attach(out)
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		dur := a.pl.Duration()
		for _, sample := range []struct {
			name string
			frac float64
		}{
			{"000", 0},
			{"006", .06},
			{"045", .45},
			{"094", .94},
			{"100", 1},
		} {
			out.Seek(time.Duration(float64(dur) * sample.frac))
			a.refreshView()
			tt.Advance(40 * time.Millisecond)
			saveSettingsFrame(t, fmt.Sprintf("mobile-mini-wavy-%s-%s.png", sample.name, appearance), tt)
		}
		// Play -> Pause mid-transition and settled paused ring.
		out.Seek(time.Duration(float64(dur) * .45))
		a.refreshView()
		tt.Advance(40 * time.Millisecond)
		a.pl.TogglePlay()
		a.refreshView()
		tt.Advance(250 * time.Millisecond)
		saveSettingsFrame(t, fmt.Sprintf("mobile-mini-wavy-midpause-%s.png", appearance), tt)
		tt.Advance(time.Second)
		saveSettingsFrame(t, fmt.Sprintf("mobile-mini-wavy-paused-%s.png", appearance), tt)
		// Switch to liquid glass baseline at the same progress to check zero jump/regression.
		a.pl.TogglePlay()
		a.settings.setProgressEffect(progressGlass)
		a.refreshView()
		tt.Advance(time.Second)
		saveSettingsFrame(t, fmt.Sprintf("mobile-mini-glass-045-%s.png", appearance), tt)
		tt.Close()
	}
}
