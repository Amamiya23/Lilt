package app

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"
)

func scrollbarTestApp() *app {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	tracks := make([]qqmusic.Track, 40)
	for i := range tracks {
		tracks[i] = qqmusic.Track{
			ID:       int64(100 + i),
			Name:     fmt.Sprintf("春日影 %02d", i+1),
			Artists:  []qqmusic.Artist{{Name: "MyGO!!!!!"}},
			Album:    qqmusic.Album{Name: "迷迹波", PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000sb0.jpg"},
			Duration: 210000,
		}
	}
	a.playlists[10] = &qqmusic.Playlist{ID: 10, Name: "夜间循环", Tracks: tracks}
	for i := range 16 {
		a.mine = append(a.mine, qqmusic.Playlist{ID: int64(10 + i), Name: fmt.Sprintf("歌单 %02d", i+1)})
	}
	a.pl.Cue(tracks)
	lines := make([]lyrics.Line, 36)
	for i := range lines {
		lines[i] = lyrics.Line{At: time.Duration(i*4) * time.Second, Text: fmt.Sprintf("第 %02d 句歌词测试", i+1)}
	}
	a.pl.SetLyrics(lines)
	img := image.NewRGBA(image.Rect(0, 0, backdropBlurSize, backdropBlurSize))
	for y := range backdropBlurSize {
		for x := range backdropBlurSize {
			fx := float64(x) / float64(backdropBlurSize-1)
			fy := float64(y) / float64(backdropBlurSize-1)
			r := uint8(95*(1-fx) + 64*fx + 28*fy)
			g := uint8(82*(1-fx) + 84*fx + 18*fy)
			b := uint8(56*(1-fx) + 114*fx - 12*fy)
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	bmp := ui.NewBitmap(img)
	a.art.add(qqmusic.Sized(tracks[0].Album.PicURL, 600), &artwork{bmp: bmp, backdrop: bmp, tint: style.RGB(96, 86, 68), ready: artBackdrop})
	a.open(route{page: pagePlaylist, id: 10})
	return a
}

// Overlay scrollbars adapt across page rest, hover, and drag states, and Now Playing keeps a light glass thumb in light mode.
func TestScrollbarThemeAndGlassStates(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			a := scrollbarTestApp()
			tt := ui.NewTester(a.view, 1180, 760)
			tt.SetDark(dark)
			tt.Frame()

			// Sample inside the vertical scrollbar thumb along the right edge of the main page.
			thumbX := 1180 - 6
			// Move pointer over sidebar so main page scrollbar is hidden (overlay).
			tt.MoveTo(ui.Point{X: 40, Y: 40})
			tt.Frame()
			hidden := tt.Image().RGBAAt(thumbX, 110)

			// Hover main page content: overlay scrollbar appears.
			tt.MoveTo(ui.Point{X: 600, Y: 200})
			tt.Frame()
			shown := tt.Image().RGBAAt(thumbX, 110)
			if shown == hidden {
				t.Fatal("overlay scrollbar did not appear when hovering scrollable page")
			}

			// Hover the scrollbar track itself: thumb deepens.
			tt.MoveTo(ui.Point{X: float32(thumbX), Y: 110})
			tt.Frame()
			hovered := tt.Image().RGBAAt(thumbX, 110)
			if hovered == shown {
				t.Fatal("scrollbar thumb did not change color on hover")
			}

			// Press and drag the thumb: thumb enters active state and scrolls the page.
			tt.Press(ui.Point{X: float32(thumbX), Y: 110}, 0)
			tt.Frame()
			active := tt.Image().RGBAAt(thumbX, 110)
			if active == hovered {
				t.Fatal("scrollbar thumb did not change color while dragging")
			}
			tt.Release(ui.Point{X: float32(thumbX), Y: 110})
			tt.Frame()
			if tt.FrameRequested() {
				t.Fatal("idle scrollbar kept requesting frames")
			}
		})
	}

	// Regression guard: Now Playing lyrics hides its scrollbar while still allowing
	// wheel browsing, docks "回到当前" at the bottom-right of the lyrics spread clear
	// of left-aligned lyrics, and keeps a light glass scrollbar for queue/comments.
	a := scrollbarTestApp()
	a.nowPlaying = true
	a.npPane = paneLyrics
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(false)
	tt.Advance(time.Second)
	tt.Frame()
	if tt.FrameRequested() {
		tt.Advance(time.Second)
	}
	glass := glassScrollbarStyle().Resolve(applyAppTheme(ui.LightTheme()))
	if glass.Thumb.R < 200 || glass.Thumb.G < 200 || glass.Thumb.B < 200 {
		t.Fatalf("Now Playing glass scrollbar thumb is not light: %+v", glass.Thumb)
	}
	firstLine, ok := tt.Find("第 01 句歌词测试")
	if !ok {
		t.Fatal("first lyric line missing in Now Playing")
	}
	tt.Scroll(ui.Point{X: firstLine.X + 80, Y: 320}, 0, 520)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !a.lyricBrowse {
		t.Fatal("wheel scroll over lyrics with hidden scrollbar did not enter browse mode")
	}
	followBtn, ok := tt.Find("回到上方的当前歌词")
	if !ok {
		t.Fatal("return-to-current button did not appear after scrolling lyrics")
	}
	wantCenter := firstLine.X + 240
	gotCenter := followBtn.X + followBtn.W/2
	if d := gotCenter - wantCenter; d < -2 || d > 2 {
		t.Fatalf("return-to-current center = %.1f, want reading-column center %.1f", gotCenter, wantCenter)
	}
}

// With NM_FRAMES set, saves scrollbar previews across light, dark, hover, drag, compact, and Now Playing glass surfaces.
func TestScrollbarFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip("set NM_FRAMES to inspect scrollbar visuals")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, img image.Image) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		a := scrollbarTestApp()
		tt := ui.NewTester(a.view, 1180, 760)
		tt.SetDark(dark)
		tt.Advance(400 * time.Millisecond)

		// 1. Main page resting overlay thumb.
		tt.MoveTo(ui.Point{X: 600, Y: 200})
		tt.Frame()
		save("scrollbar-page-"+mode+"-rest", tt.Image())

		// 2. Main page hovered thumb.
		tt.MoveTo(ui.Point{X: 1174, Y: 110})
		tt.Frame()
		save("scrollbar-page-"+mode+"-hover", tt.Image())

		// 3. Main page dragged/active thumb (widened).
		tt.Press(ui.Point{X: 1174, Y: 110}, 0)
		tt.Frame()
		save("scrollbar-page-"+mode+"-active", tt.Image())
		tt.Release(ui.Point{X: 1174, Y: 110})

		// 4. Compact sidebar scrollbar.
		tt.MoveTo(ui.Point{X: 100, Y: 360})
		tt.Frame()
		save("scrollbar-sidebar-"+mode, tt.Image())

		// 5. Now Playing lyrics (hidden scrollbar + left-aligned follow button) & queue glass scrollbar.
		a.setNowPlaying(true)
		a.npPane = paneLyrics
		tt.Advance(800 * time.Millisecond)
		tt.Scroll(ui.Point{X: 650, Y: 320}, 0, 320)
		tt.Advance(500 * time.Millisecond)
		tt.MoveTo(ui.Point{X: 900, Y: 320})
		tt.Frame()
		save("scrollbar-nowplaying-lyrics-"+mode, tt.Image())

		a.choosePane(paneQueue)
		tt.Advance(400 * time.Millisecond)
		tt.MoveTo(ui.Point{X: 700, Y: 320})
		tt.Frame()
		save("scrollbar-nowplaying-queue-"+mode, tt.Image())
	}
}
