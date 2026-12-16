package app

import (
	"os"
	"testing"
	"time"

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
		a := mobileBrowseFixture(page)
		if page == pageHome {
			tall := ui.NewTester(a.view, 390, 1250)
			tall.Advance(time.Second)
			saveSettingsFrame(t, "mobile-home-full.png", tall)
		}
		tt := ui.NewTester(a.view, 390, 844)
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "mobile-browse-"+name+".png", tt)
	}
}

func mobileBrowseFixture(page pageKind) *app {
	a := catalogApp()
	a.mobile = true
	a.route = route{page: page}
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	a.daily = a.artists[7].profile.Songs
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "值得红心的宝藏歌曲", Tracks: a.daily}}}
	for i, title := range []string{"春日来信", "深夜循环", "雨后散步", "日系摇滚", "晴空之下", "温柔晚风"} {
		a.recPlaylists = append(a.recPlaylists, qqmusic.Playlist{ID: int64(100 + i), Name: title})
	}
	for i, title := range []string{"飙升榜", "热歌榜", "新歌榜", "流行指数榜", "摇滚榜", "日本榜"} {
		a.charts = append(a.charts, qqmusic.Playlist{ID: int64(i + 1), Name: title, Preview: []qqmusic.ChartLine{{First: "春日影"}, {First: "迷星叫"}, {First: "碧天伴走"}}})
	}
	a.mine = []qqmusic.Playlist{{ID: 88, Name: "我喜欢", SpecialType: 5}, {ID: 89, Name: "深夜循环"}}
	a.saved = a.charts
	a.featured = a.charts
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
			a.art.art[qqmusic.Sized(pl.CoverURL, 400)] = &artwork{bmp: solidBitmap(tint)}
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
