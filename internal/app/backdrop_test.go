package app

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"
)

func backdropTestView(art *artwork, tint s.Color, style string) *ui.Tester {
	a := newTestApp()
	a.settings.setBackdropStyle(style)
	return ui.NewTester(func() { a.backdrop(art, tint) }, 160, 80)
}

// HiDPI backdrops keep native 1:1 physical pixel size for dither/grain fidelity while capping outgoing trails on rapid skips.
func TestBackdropCapsTexturesDuringRapidSkips(t *testing.T) {
	for _, mode := range []string{backdropStill, backdropFlow} {
		t.Run(mode, func(t *testing.T) {
			a := newTestApp()
			a.settings.setBackdropStyle(mode)
			tint := ui.NewSignal(radixGray(true, 3))
			tt := ui.NewTester(func() {
				ui.DynamicOn(tint.Get, func(color s.Color) { a.backdrop(nil, color) })
			}, 800, 120)
			tt.SetScale(2)
			tt.Frame()
			if w, h := a.backdropCache.canvas.Size(); w != 1600 || h != 240 {
				t.Errorf("canvas is %d×%d, want native 1600×240", w, h)
			}
			for step := range maxBackdropTrails + 3 {
				tint.Set(radixAmber(true, 3+step))
				tt.Frame()
			}
			if n := len(a.backdropCache.trails); n > maxBackdropTrails {
				t.Errorf("rapid skips retained %d outgoing textures", n)
			}
			img := tt.Image()
			for _, at := range []image.Point{img.Bounds().Min, img.Bounds().Max.Sub(image.Pt(1, 1))} {
				if p := img.RGBAAt(at.X, at.Y); p.A != 255 {
					t.Errorf("backdrop left pixel %v uncovered: %v", at, p)
				}
			}
		})
	}
}

// Closing Now Playing releases cached backdrop canvases once its exit transition finishes.
func TestBackdropReleasesOnNowPlayingClose(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.nowPlaying = true
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "Song", Duration: 180000}})

	tt := ui.NewTester(a.view, 920, 620)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	if a.backdropCache.canvas == nil {
		t.Fatal("expected backdrop canvas while Now Playing is open")
	}

	a.nowPlaying = false
	a.refreshView()
	tt.Advance(time.Second)
	if a.backdropCache.canvas != nil || a.backdropCache.before != nil || len(a.backdropCache.trails) != 0 {
		t.Fatal("backdrop canvases were not released after closing Now Playing")
	}
}

// Now Playing's bloom transition used to wrap the backdrop in a scaled
// LiveOpacity container, causing MyGo's group layer to allocate oversized
// backdrop canvases above the window's physical resolution.
func TestNowPlayingBloomAvoidsOversizedBackdropCanvas(t *testing.T) {
	const width, height, scale = 920, 620, 2
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "Song", Duration: 180000}})

	tt := ui.NewTester(a.view, width, height)
	tt.SetScale(scale)
	tt.Frame()

	a.nowPlaying = true
	a.refreshView()
	maxW, maxH := width*scale, height*scale
	sawCanvas := false
	for range 40 {
		tt.Advance(16 * time.Millisecond)
		if cv := a.backdropCache.canvas; cv != nil {
			sawCanvas = true
			if w, h := cv.Size(); w > maxW || h > maxH {
				t.Fatalf("backdrop canvas grew to %dx%d during bloom transition, want <= %dx%d", w, h, maxW, maxH)
			}
		}
	}
	if !sawCanvas {
		t.Fatal("expected backdrop canvas to be created during Now Playing transition")
	}

	a.nowPlaying = false
	a.refreshView()
	tt.Advance(time.Second)
	if a.backdropCache.canvas != nil || a.backdropCache.before != nil || len(a.backdropCache.trails) != 0 {
		t.Fatal("backdrop canvases were not released after closing Now Playing")
	}
}

func backdropTestArt(tint color.Color) *artwork {
	cover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(cover, cover.Bounds(), image.NewUniform(tint), image.Point{}, draw.Src)
	return &artwork{backdrop: ui.NewBitmap(blurImage(cover))}
}

func backdropMeanRGB(img *image.RGBA, box image.Rectangle) (r, g, b float64) {
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			p := img.RGBAAt(x, y)
			r += float64(p.R)
			g += float64(p.G)
			b += float64(p.B)
		}
	}
	total := 255 * float64(box.Dx()*box.Dy())
	return r / total, g / total, b / total
}

func backdropLuma(r, g, b float64) float64 {
	return 0.2126*r + 0.7152*g + 0.0722*b
}

// Now Playing's backdrop and strips used to disagree during a song fade and snap if interrupted.
func TestBackdropOverlayFollowsSongFade(t *testing.T) {
	const width, height = 920, 620
	for _, tc := range []struct {
		name string
		pane int
	}{
		{"lyrics", paneLyrics},
		{"wall", paneWall},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.nowPlaying, a.npPane = true, tc.pane
			covers := []struct {
				url  string
				tint s.Color
			}{
				{"red", s.RGB(240, 40, 25)},
				{"blue", s.RGB(30, 60, 245)},
				{"green", s.RGB(30, 230, 40)},
			}
			lines := lyrics.Build("[00:00]The first line\n[00:12]The next line", "", "")
			showSong := func(i int) {
				cover := covers[i]
				art := backdropTestArt(color.RGBA{R: cover.tint.R, G: cover.tint.G, B: cover.tint.B, A: 255})
				art.bmp, art.tint, art.ready = solidBitmap(cover.tint), cover.tint, artBackdrop
				for _, size := range []int{240, 600} {
					a.art.art[qqmusic.Sized(cover.url, size)] = art
				}
				track := qqmusic.Track{ID: int64(i + 1), Name: cover.url, Duration: 200000, Album: qqmusic.Album{PicURL: cover.url}}
				a.pl.Cue([]qqmusic.Track{track})
				a.pl.SetLyrics(lines)
				a.comments.track = track.ID
				a.refreshView()
			}
			showSong(0)
			var bar float32
			tt := ui.NewTester(func() {
				bar = topBar()
				a.view()
			}, width, height)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Advance(time.Second)
			bands := func(w, h int) [2]image.Rectangle {
				x, y := w-125, int(bar)+8
				if tc.pane == paneWall {
					x, y = 18, int(bar+6+min(max(float32(h)*0.36, 200), 320)-36)+6
				}
				return [2]image.Rectangle{image.Rect(x, y, x+12, y+4), image.Rect(x, h-10, x+12, h-6)}
			}
			checkTint := func(w, h int, blue bool) {
				t.Helper()
				frame := tt.Image()
				for i, band := range bands(w, h) {
					r, _, b := backdropMeanRGB(frame, band)
					if !blue && r-b < 0.04 || blue && b-r < 0.04 {
						t.Errorf("strip %d at %v has red %.2f and blue %.2f, want blue=%v", i, band, r, b, blue)
					}
				}
			}
			stripPoints := [2]image.Point{{width - int(npSideX(width)) - 1, int(bar) + 32}, {width - int(npSideX(width)) - 1, height - 38}}
			if tc.pane == paneWall {
				stripPoints = [2]image.Point{{18, int(bar + 6 + height*0.36)}, {18, height - 56}}
			}
			checkMatch := func(phase string, frame *image.RGBA) {
				t.Helper()
				if tc.pane == paneLyrics {
					for _, pt := range stripPoints {
						checkBackdropPixel(t, phase, frame, pt, frame, pt.Add(image.Pt(1, 0)))
					}
				}
			}
			checkTint(width, height, false)
			showSong(1)
			tt.Frame()
			checkTint(width, height, false)
			checkMatch("fade start", tt.Image())
			// Advance includes one 16 ms frame after the requested interval.
			tt.Advance(184 * time.Millisecond)
			uninterrupted := tt.Image()
			tt.Advance(34 * time.Millisecond)
			checkMatch("250 ms into fade", tt.Image())
			tt.Advance(backdropFade)
			checkTint(width, height, true)

			showSong(0)
			tt.Frame()
			tt.Advance(backdropFade)
			showSong(1)
			tt.Frame()
			tt.Advance(168 * time.Millisecond)
			// Compare the interrupted frame to the same instant of the original fade.
			showSong(2)
			tt.Frame()
			after := tt.Image()
			main := image.Pt(width-18, height/2)
			checkBackdropPixel(t, "interrupted backdrop", after, main, uninterrupted, main)
			for _, pt := range stripPoints {
				checkBackdropPixel(t, "interrupted strip", after, pt, uninterrupted, pt)
			}
			checkMatch("interrupted fade", after)
			tt.Advance(backdropFade + 100*time.Millisecond)
			settled := tt.Image()
			for _, pt := range append(stripPoints[:], main) {
				px := settled.RGBAAt(pt.X, pt.Y)
				if int(px.G)-max(int(px.R), int(px.B)) < 12 {
					t.Errorf("last song's backdrop at %v = %v, want green", pt, px)
				}
			}
			if tt.FrameRequested() {
				t.Error("settled backdrop strips still request frames")
			}
			if bd := &a.backdropCache; bd.before != nil || len(bd.trails) != 0 {
				t.Error("settled backdrop still holds outgoing canvases")
			}
			if tc.pane == paneLyrics {
				showSong(1)
				tt.Frame()
				tt.Advance(backdropFade + 100*time.Millisecond)
				before := tt.Image()
				beforeCanvas := a.backdropCache.canvas
				a.settings.setBackdropStyle(backdropFlow)
				a.refreshView()
				tt.Frame()
				if bd := &a.backdropCache; bd.style != backdropFlow || bd.canvas == nil || bd.canvas == beforeCanvas {
					t.Error("changing backdrop style did not rebuild the canvas")
				}
				after := tt.Image()
				for i, band := range bands(width, height) {
					if before.RGBAAt(band.Min.X, band.Min.Y) != after.RGBAAt(band.Min.X, band.Min.Y) {
						t.Errorf("strip %d changed between the static default and paused flow", i)
					}
				}
				tt.Resize(width+80, height+40)
				tt.Advance(time.Second)
				checkTint(width+80, height+40, true)
				if tt.FrameRequested() {
					t.Error("resized backdrop strips still request frames")
				}
			}
		})
	}
}

func checkBackdropPixel(t *testing.T, phase string, got *image.RGBA, at image.Point, want *image.RGBA, from image.Point) {
	t.Helper()
	p, q := got.RGBAAt(at.X, at.Y), want.RGBAAt(from.X, from.Y)
	if math.Abs(float64(p.R)-float64(q.R)) > 3 || math.Abs(float64(p.G)-float64(q.G)) > 3 || math.Abs(float64(p.B)-float64(q.B)) > 3 {
		t.Errorf("%s: pixel at %v = %v, want %v from %v within 3 per channel", phase, at, p, q, from)
	}
}

// The default backdrop holds the same first frame as Flow so switching styles does not change its look.
func TestBackdropDefaultMatchesFlowStart(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			cover.SetRGBA(x, y, color.RGBA{R: uint8(4 * x), G: uint8(4 * y), B: uint8(200 - 3*x), A: 255})
		}
	}
	art := &artwork{backdrop: ui.NewBitmap(blurImage(cover))}
	still := backdropTestView(art, radixGray(true, 2), backdropStill).Image()
	flow := backdropTestView(art, radixGray(true, 2), backdropFlow).Image()
	for y := range still.Bounds().Dy() {
		for x := range still.Bounds().Dx() {
			if still.RGBAAt(x, y) != flow.RGBAAt(x, y) {
				t.Fatalf("default and flow differ at (%d, %d): %v vs %v", x, y, still.RGBAAt(x, y), flow.RGBAAt(x, y))
			}
		}
	}
}

// Black covers keep a shadow floor and white covers brighten the backdrop within a readable range.
func TestBackdropCoverTones(t *testing.T) {
	for _, style := range []string{backdropStill, backdropFlow} {
		t.Run(style, func(t *testing.T) { testBackdropCoverTones(t, style) })
	}
}

func testBackdropCoverTones(t *testing.T, style string) {
	luma := func(gray uint8) float64 {
		img := backdropTestView(backdropTestArt(color.Gray{Y: gray}), radixGray(true, 2), style).Image()
		return backdropLuma(backdropMeanRGB(img, image.Rect(60, 30, 100, 50)))
	}
	dark, light := luma(0), luma(255)
	if dark < 0.05 || light < dark+0.3 || light > 0.55 {
		t.Fatalf("center luma: black cover %.3f, white cover %.3f", dark, light)
	}
}

// Missing artwork and artwork without a blurred cover both show the tinted fallback.
func TestBackdropFallback(t *testing.T) {
	for _, style := range []string{backdropStill, backdropFlow} {
		t.Run(style, func(t *testing.T) { testBackdropFallback(t, style) })
	}
}

func testBackdropFallback(t *testing.T, style string) {
	tint := radixAmber(false, 9)
	missing := backdropTestView(nil, tint, style).Image()
	pending := backdropTestView(&artwork{}, tint, style).Image()
	top, foot := missing.RGBAAt(80, 12), missing.RGBAAt(80, 70)
	if top.A != 255 || foot.A != 255 || top.R <= top.B || top.R <= foot.R {
		t.Fatalf("expected an opaque, tinted fallback with a darker foot, got %v and %v", top, foot)
	}
	if missing.RGBAAt(80, 12) != pending.RGBAAt(80, 12) {
		t.Fatal("artwork without a blurred cover changed the fallback")
	}
}

// A smooth dark cover varies at the physical pixel scale and keeps the same grain on redraw.
func TestBackdropPhysicalGrain(t *testing.T) {
	for _, style := range []string{backdropStill, backdropFlow} {
		t.Run(style, func(t *testing.T) { testBackdropPhysicalGrain(t, style) })
	}
}

func testBackdropPhysicalGrain(t *testing.T, style string) {
	tt := backdropTestView(backdropTestArt(color.Gray{Y: 32}), radixGray(true, 2), style)
	tt.SetScale(2)
	im := tt.Image()
	y, x := im.Bounds().Dy()/2, im.Bounds().Dx()/2
	var levels [256]bool
	for i := x - 30; i < x+30; i++ {
		levels[im.RGBAAt(i, y).R] = true
	}
	count := 0
	for _, present := range levels {
		if present {
			count++
		}
	}
	if count < 4 {
		t.Fatalf("flat cover produced only %d red levels along a row", count)
	}
	tt.Frame()
	redrawn := tt.Image()
	for i := x - 30; i < x+30; i++ {
		if im.RGBAAt(i, y) != redrawn.RGBAAt(i, y) {
			t.Fatalf("grain changed on redraw at (%d, %d)", i, y)
		}
	}
}

// A neon green cover used to fill Flow with flat, clipped green instead of shaded pools with distinct hues.
func TestBackdropFlowRestrainsNeonGreen(t *testing.T) {
	art := backdropTestArt(color.RGBA{G: 255, A: 255})
	img := backdropTestView(art, radixGray(true, 2), backdropFlow).Image()
	weakest := uint8(255)
	var peakLuma, peakSat float64
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			p := img.RGBAAt(x, y)
			weakest = min(weakest, p.R, p.G, p.B)
			r, g, b := float64(p.R)/255, float64(p.G)/255, float64(p.B)/255
			_, sat, _ := hsv(r, g, b)
			peakSat = max(peakSat, sat)
			peakLuma = max(peakLuma, backdropLuma(r, g, b))
		}
	}
	if weakest == 0 || peakLuma > 0.37 || peakSat > 0.80 {
		t.Fatalf("neon green channel minimum %d, peak luma %.3f, peak saturation %.3f", weakest, peakLuma, peakSat)
	}
	// These regions receive the same vignette and bottom shade.
	lr, lg, lb := backdropMeanRGB(img, image.Rect(35, 15, 45, 25))
	rr, rg, rb := backdropMeanRGB(img, image.Rect(115, 15, 125, 25))
	leftHue, _, _ := hsv(lr, lg, lb)
	rightHue, _, _ := hsv(rr, rg, rb)
	lumaGap := math.Abs(backdropLuma(lr, lg, lb) - backdropLuma(rr, rg, rb))
	hueGap := math.Abs(leftHue - rightHue)
	hueGap = min(hueGap, 360-hueGap)
	if lumaGap < 0.03 || hueGap < 7 {
		t.Fatalf("equally framed green regions differed by %.3f luma and %.1f degrees of hue", lumaGap, hueGap)
	}
}

// The chroma reduction that tames neon covers keeps the warm tint in a muted beige cover.
func TestBackdropFlowKeepsMutedTint(t *testing.T) {
	art := backdropTestArt(color.RGBA{R: 175, G: 153, B: 132, A: 255})
	img := backdropTestView(art, radixGray(true, 2), backdropFlow).Image()
	r, g, b := backdropMeanRGB(img, image.Rect(60, 30, 100, 50))
	if r-g < 0.025 || g-b < 0.025 {
		t.Fatalf("muted beige lost its warm tint, center RGB = (%.3f, %.3f, %.3f)", r, g, b)
	}
}

// Restraining neon covers does not darken or wash out a balanced mid-tone cover.
func TestBackdropFlowKeepsBalancedCoverLuminous(t *testing.T) {
	art := backdropTestArt(color.RGBA{R: 145, G: 95, B: 75, A: 255})
	img := backdropTestView(art, radixGray(true, 2), backdropFlow).Image()
	cr, cg, cb := backdropMeanRGB(img, image.Rect(60, 30, 100, 50))
	mr, mg, mb := backdropMeanRGB(img, img.Bounds())
	centerLuma := backdropLuma(cr, cg, cb)
	meanLuma := backdropLuma(mr, mg, mb)
	if centerLuma < 0.33 || meanLuma < 0.28 || cr-cb < 0.15 {
		t.Fatalf("balanced cover darkened or desaturated: center RGB=(%.3f, %.3f, %.3f) luma=%.3f, mean luma=%.3f", cr, cg, cb, centerLuma, meanLuma)
	}
}

// Flow visibly changes a broad area of a multicolor cover in 2.5 seconds without jumping between frames.
func TestBackdropFlowEvolvesSmoothly(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for y := range 96 {
		for x := range 96 {
			cover.SetRGBA(x, y, color.RGBA{uint8(2 * x), uint8(2 * y), uint8(240 - 2*x), 255})
		}
	}
	art := &artwork{backdrop: ui.NewBitmap(blurImage(cover))}
	render := func(drift float32) *image.RGBA {
		return ui.NewTester(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
				drawFlow(p, r, art, radixGray(true, 2), drift)
			})
		}, 160, 80).Image()
	}
	before, next, later := render(0), render(1.0/30), render(2.5)
	difference := func(a, b color.RGBA) float64 {
		return math.Abs(float64(a.R)-float64(b.R)) +
			math.Abs(float64(a.G)-float64(b.G)) +
			math.Abs(float64(a.B)-float64(b.B))
	}
	var near float64
	var changed, samples int
	for y := 0; y < 80; y += 4 {
		for x := 0; x < 160; x += 4 {
			start := before.RGBAAt(x, y)
			near = max(near, difference(start, next.RGBAAt(x, y)))
			if difference(start, later.RGBAAt(x, y)) >= 24 {
				changed++
			}
			samples++
		}
	}
	if near > 6 || changed*4 < samples {
		t.Fatalf("largest RGB change after one frame = %.0f, substantial changes after 2.5 seconds = %d/%d", near, changed, samples)
	}
}

// Leaving Home or suspending the main window drops cached daily and Now Playing backdrop canvases.
func TestBackdropCanvasesReleaseOnUnmountAndSuspend(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	a.daily = []qqmusic.Track{{ID: 1, Name: "晴天", Album: qqmusic.Album{Name: "叶惠美"}}}
	a.featured = []qqmusic.Playlist{{ID: 1, Name: "精选歌单"}}
	a.charts = []qqmusic.Playlist{{ID: 2, Name: "飙升榜"}}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if a.dailyBackdrop.canvas == nil {
		t.Fatal("home daily card did not populate its backdrop canvas")
	}

	a.switchRoot(route{page: pageCharts})
	a.refreshView()
	tt.Frame()
	if a.dailyBackdrop.canvas != nil {
		t.Fatal("leaving Home left dailyBackdrop.canvas retained")
	}

	a.switchRoot(route{page: pageHome})
	a.refreshView()
	tt.Frame()
	a.backdropCache.canvas = ui.NewCanvas(32, 32)
	if a.dailyBackdrop.canvas == nil {
		t.Fatal("returning to Home did not recreate dailyBackdrop.canvas")
	}

	a.suspendMainWindow()
	if a.dailyBackdrop.canvas != nil || a.backdropCache.canvas != nil {
		t.Fatal("suspendMainWindow did not release cached backdrop canvases")
	}
}

// High-resolution flow windows separate the low-frequency field pass from physical-pixel
// dither and grain, preserving fine grain and dark tones without magnified noise blocks.
func TestBackdropFlowHighResPhysicalGrain(t *testing.T) {
	art := backdropTestArt(color.Gray{Y: 32})
	tint := radixGray(true, 2)
	a := newTestApp()
	a.settings.setBackdropStyle(backdropFlow)
	// 480x270 at 2x scale yields 960x540 physical pixels (> backdropFlowMaxDim).
	tt := ui.NewTester(func() { a.backdrop(art, tint) }, 480, 270)
	tt.SetScale(2)
	im := tt.Image()

	if a.backdropCache.flow == nil {
		t.Fatal("high-resolution flow did not use the separated low-resolution field pass")
	}
	if fw, fh := a.backdropCache.flow.Size(); fw != backdropFlowMaxDim || fh != 360 {
		t.Fatalf("flow field size = %dx%d, want %dx360", fw, fh, backdropFlowMaxDim)
	}
	if cw, ch := a.backdropCache.canvas.Size(); cw != 960 || ch != 540 {
		t.Fatalf("flow composite canvas size = %dx%d, want 960x540", cw, ch)
	}

	y, x := im.Bounds().Dy()/2, im.Bounds().Dx()/2
	var levels [256]bool
	for i := x - 30; i < x+30; i++ {
		levels[im.RGBAAt(i, y).R] = true
	}
	count := 0
	for _, present := range levels {
		if present {
			count++
		}
	}
	if count < 4 {
		t.Fatalf("high-res flat cover produced only %d red levels along a row", count)
	}

	// Magnified low-resolution grain produces long runs of identical adjacent pixels.
	sameAdj, totalAdj := 0, 0
	for yy := y - 40; yy < y+40; yy++ {
		for xx := x - 100; xx < x+100; xx++ {
			if im.RGBAAt(xx, yy).R == im.RGBAAt(xx+1, yy).R {
				sameAdj++
			}
			totalAdj++
		}
	}
	if ratio := float64(sameAdj) / float64(totalAdj); ratio > 0.35 {
		t.Fatalf("adjacent identical red ratio = %.3f, want <= 0.35 (magnified grain detected)", ratio)
	}

	a.backdropCache.release()
	if a.backdropCache.flow != nil || a.backdropCache.canvas != nil {
		t.Fatal("release did not drop cached flow and composite canvases")
	}
}
