package app

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func playerHoverApp() *app {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
	tr := qqmusic.Track{ID: 7, Name: "红豆", Artists: []qqmusic.Artist{{Name: "王菲"}}, Album: qqmusic.Album{PicURL: "player-hover-cover"}, Duration: 256000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(nil)
	a.pl.Seek(24 * time.Second)
	a.volume = 0.63
	a.pl.SetVolume(a.volume)
	art := &artwork{bmp: solidBitmap(radixCyan9), tint: radixCyan9}
	for _, size := range []int{96, 120, 240, 600} {
		a.art.art[qqmusic.Sized(tr.Album.PicURL, size)] = art
	}
	return a
}

// A stationary pointer used to hide keyboard seeks and keep the old preview after a resize.
func TestScrubHoverPreview(t *testing.T) {
	a := playerHoverApp()
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	bar := find(t, tt, "播放进度")
	p := bar.Center()
	tt.MoveTo(p)
	tt.Frame()
	if !tt.HasExactText("2:08") || a.pl.Position() != 24*time.Second {
		t.Fatal("hover did not preview the midpoint without seeking")
	}
	tt.Resize(1376, 800)
	tt.Advance(time.Second)
	bar = find(t, tt, "播放进度")
	want := secs(float64((p.X-bar.X)/bar.W) * a.pl.Duration().Seconds())
	if !tt.HasExactText(clock(want)) {
		t.Errorf("preview did not follow the resized bar to %v", want)
	}
	tt.Press(p, 0)
	tt.Release(p)
	tt.Frame()
	if a.pl.Position() != want {
		t.Fatalf("click sought to %v, want %v", a.pl.Position(), want)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if pos := a.pl.Position(); pos <= want || !tt.HasExactText(clock(pos)) {
		t.Errorf("keyboard seek to %v was hidden by the hover preview", pos)
	}
	tt.MoveTo(bar.Center())
	tt.Frame()
	if !tt.HasExactText("2:08") {
		t.Error("moving the pointer did not resume preview")
	}
	tt.MoveTo(ui.Point{X: bar.X, Y: bar.Y - 20})
	tt.Frame()
	if !tt.HasExactText(clock(a.pl.Position())) {
		t.Error("leaving the bar did not restore the playback time")
	}
}

// Hover and drag used to preview the full duration even though seeking stops one second earlier.
func TestScrubPreviewAtEnd(t *testing.T) {
	a := playerHoverApp()
	tt := ui.NewTester(func() {
		bar, shown := a.scrubberWithPosition(&a.barScrub, white, white, 16)
		bar.Style(s.Width(400))
		ui.Text(func() string { return clock(shown()) })
	}, 400, 48)
	defer tt.Close()
	bar := find(t, tt, "播放进度")
	p := ui.Point{X: bar.X + bar.W - 0.5, Y: bar.Center().Y}
	want := a.pl.Duration() - time.Second
	tt.MoveTo(p)
	tt.Frame()
	if !tt.HasExactText(clock(want)) {
		t.Error("hover preview exceeded the last seekable position")
	}
	tt.Press(p, 0)
	tt.Frame()
	if !tt.HasExactText(clock(want)) || a.pl.Position() != 24*time.Second {
		t.Error("drag did not preview the last seekable position without seeking")
	}
	tt.Release(p)
	tt.Frame()
	if a.pl.Position() != want || !tt.HasExactText(clock(want)) {
		t.Error("released position and preview disagree")
	}
}

// The volume speaker keeps its popover open after the pointer leaves, closes on explicit dismissal, and adjusts volume by wheel without opening it.
func TestPlayerVolumePopoverInteraction(t *testing.T) {
	a := playerHoverApp()
	tt := ui.NewTester(a.view, 1180, 600)
	tt.Frame()
	r, ok := tt.Find("音量")
	if !ok {
		t.Fatal("cannot target the volume speaker")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.ClickAt(ui.Point{X: x, Y: y})
	if !a.volumeOpen {
		t.Fatal("clicking the speaker did not open its popover")
	}
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !a.volumeOpen {
		t.Fatal("moving away closed the explicitly opened volume popover")
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	if a.volumeOpen {
		t.Fatal("clicking the speaker again did not close the popover")
	}
	before := a.volume
	tt.Wheel(ui.Point{X: x, Y: y}, 0, -40, false, 0)
	if a.volume <= before || a.volumeOpen {
		t.Fatal("scrolling the speaker did not raise the volume locally with the popover closed")
	}
	if a.pl.Playing() || a.pl.Position() != 24*time.Second || a.nowPlaying {
		t.Fatal("using the volume speaker changed playback or opened Now Playing")
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Key(0, ui.KeyEscape)
	if a.volumeOpen {
		t.Fatal("Escape did not dismiss the volume popover")
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.ClickAt(ui.Point{X: 10, Y: 400})
	if a.volumeOpen {
		t.Fatal("clicking outside did not dismiss the volume popover")
	}
}

// Dragging and keyboard-adjusting the volume slider changes the volume without seeking or starting playback.
func TestPlayerVolumeSliderInput(t *testing.T) {
	a := playerHoverApp()
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { a.nativeVolumeSlider(popoverColors(a.pal.dark)) })
	}, 100, 180)
	tt.Frame()
	r, ok := tt.Find("音量")
	if !ok {
		t.Fatal("cannot target the volume slider")
	}
	x, y := r.X+r.W/2, r.Y+r.H*0.2
	tt.Press(ui.Point{X: x, Y: r.Y + r.H*0.75}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Release(ui.Point{X: x, Y: y})
	tt.Frame()
	if a.volume <= 0.75 || a.volume > 1 {
		t.Fatalf("dragging the slider near its top left volume at %v", a.volume)
	}
	before := a.volume
	tt.Key(0, ui.KeyDown)
	if a.volume >= before {
		t.Fatal("the focused slider no longer accepts keyboard volume changes")
	}
	if a.pl.Playing() || a.pl.Position() != 24*time.Second {
		t.Fatal("adjusting volume changed playback or the current position")
	}
}

// Both Now Playing styles adjust volume live, including outside the track,
// without moving the playhead or keeping the paused page animating.
func TestNowPlayingVolumeInput(t *testing.T) {
	a := playerHoverApp()
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Advance(time.Second)
	for _, mode := range []string{progressGlass, progressSquiggly} {
		a.settings.setProgressEffect(mode)
		a.refreshView()
		tt.Frame()
		r := find(t, tt, "音量")
		point := func(v float32) ui.Point { return ui.Point{X: r.X + v*r.W, Y: r.Y + r.H/2} }
		capture := func(stage string) { saveTransitionFrame(t, tt, "volume-"+mode+"-"+stage) }
		check := func(want float64) {
			t.Helper()
			if math.Abs(a.volume-want) > 1e-6 || a.pl.Playing() || a.pl.Position() != 24*time.Second {
				t.Fatalf("%s: volume %g, want %g, playing %t, position %s", mode, a.volume, want, a.pl.Playing(), a.pl.Position())
			}
		}
		capture("rest")
		start := point(.25)
		start.Y -= 10 // Press inside the hit target but well above the visible track.
		tt.MoveTo(start)
		tt.Advance(300 * time.Millisecond)
		capture("hover")
		tt.Press(start, 0)
		tt.Advance(200 * time.Millisecond)
		check(.25)
		capture("press")
		end := point(.8)
		end.Y += 32
		tt.MoveTo(end)
		tt.Advance(32 * time.Millisecond)
		check(.8)
		capture("drag")
		tt.Release(end)
		tt.Advance(60 * time.Millisecond)
		capture("release")
		tt.Advance(time.Second)
		capture("settled")
		if tt.FrameRequested() {
			t.Fatalf("%s: volume motion did not settle", mode)
		}
		tt.Key(0, ui.KeyLeft)
		check(.79)
		tt.Wheel(point(.5), 0, -99, false, 0)
		check(.84)
		tt.Scroll(point(.5), 0, 4)
		check(.83)
		if err := tt.Click("静音"); err != nil {
			t.Fatal(err)
		}
		check(0)
		tt.Advance(350 * time.Millisecond)
		capture("muted")
		if err := tt.Click("静音"); err != nil {
			t.Fatal(err)
		}
		check(.83)
	}
}

// Wheel input changes volume by 5% instead of the former 25% jump, while touchpad input stays continuous and volume stays within its limits.
func TestPlayerVolumeScroll(t *testing.T) {
	for _, control := range []string{"speaker", "slider"} {
		t.Run(control, func(t *testing.T) {
			a := playerHoverApp()
			a.volume = 0.5
			a.pl.SetVolume(a.volume)
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.pal = paletteFor(c.Theme())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					if control == "speaker" {
						a.volumeButton(a.pal.muted)
					} else {
						a.nativeVolumeSlider(popoverColors(a.pal.dark))
					}
				})
			}, 100, 180)
			tt.Frame()
			r, ok := tt.Find("音量")
			if !ok {
				t.Fatal("cannot target the volume control")
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			for _, step := range []struct {
				dx, dy  float32
				precise bool
				want    float64
			}{
				{dy: 99, want: 0.45}, // Windows' default wheel distance is 3 lines of 33 DIPs.
				{dy: -99, want: 0.5},
				{dy: -50, want: 0.55}, // Other platforms and system scroll settings use different distances.
				{dy: 40, want: 0.5},
				{dy: -165, want: 0.55},
				{dx: 99, want: 0.55},
				{dy: -4, precise: true, want: 0.56},
				{dy: 4, precise: true, want: 0.55},
				{dy: -400, precise: true, want: 1},
				{dy: -99, want: 1},
				{dy: 400, precise: true, want: 0},
				{dy: 99, want: 0},
			} {
				if step.precise {
					tt.Scroll(ui.Point{X: x, Y: y}, step.dx, step.dy)
				} else {
					tt.Wheel(ui.Point{X: x, Y: y}, step.dx, step.dy, false, 0)
				}
				if math.Abs(a.volume-step.want) > 1e-9 {
					t.Fatalf("scroll (%v, %v), precise=%t: volume=%v, want %v", step.dx, step.dy, step.precise, a.volume, step.want)
				}
			}
			if a.volumeOpen || a.pl.Playing() || a.pl.Position() != 24*time.Second {
				t.Fatal("scrolling volume opened the popover or changed playback")
			}
		})
	}
}

// With NM_FRAMES set, saves player-bar pointer states in both appearances without loading audio or remote artwork.
func TestPlayerBarHoverFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, width := range []int{880, 1180} {
		for _, dark := range []bool{false, true} {
			for _, scene := range []struct {
				name, label string
				pressed     bool
				opened      bool
			}{
				{name: "normal"},
				{name: "volume", label: "音量"},
				{name: "previous", label: "上一首"},
				{name: "play", label: "播放/暂停"},
				{name: "queue", label: "播放列表"},
				{name: "info", label: "打开正在播放"},
				{name: "like", label: "喜欢"},
				{name: "pressed-play", label: "播放/暂停", pressed: true},
				{name: "opened-volume", label: "音量", opened: true},
			} {
				if width == 880 && scene.name != "normal" && scene.name != "volume" && scene.name != "info" && !scene.opened {
					continue
				}
				a := playerHoverApp()
				tt := ui.NewTester(a.view, float32(width), 600)
				tt.SetDark(dark)
				tt.Frame()
				tt.MoveTo(ui.Point{X: 10, Y: 10})
				tt.Advance(time.Second)
				tt.Frame()
				if scene.label != "" {
					r, ok := tt.Find(scene.label)
					if !ok {
						t.Fatalf("cannot target %s", scene.label)
					}
					x, y := r.X+r.W/2, r.Y+r.H/2
					tt.MoveTo(ui.Point{X: x, Y: y})
					if scene.pressed {
						tt.Press(ui.Point{X: x, Y: y}, 0)
					}
					if scene.opened {
						tt.ClickAt(ui.Point{X: x, Y: y})
						tt.MoveTo(ui.Point{X: 10, Y: 10})
					}
					tt.Advance(250 * time.Millisecond)
					tt.Frame()
				}
				img := tt.Image()
				scale := float32(img.Bounds().Dx()) / float32(width)
				height := float32(playerBarHeight + 8)
				if scene.opened {
					height = 300
				}
				crop := image.Rect(int(float32(sidebarWidth)*scale), int((600-height)*scale), img.Bounds().Dx(), img.Bounds().Dy())
				out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
				draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
				name := fmt.Sprintf("player-bar-%d-dark-%t-%s.png", width, dark, scene.name)
				f, err := os.Create(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, out)
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// Dragging the progress bar seeks once, where it is let go: not as the
// pointer moves, even off the thin bar, and not to the end, which would
// play the next song, before it is let go.
func TestScrubSeeksOnRelease(t *testing.T) {
	for _, effect := range progressEffects {
		t.Run(effect.id, func(t *testing.T) { testScrubSeeksOnRelease(t, effect.id) })
	}
}

func testScrubSeeksOnRelease(t *testing.T, effect string) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.setProgressEffect(effect)
	tr := qqmusic.Track{ID: 7, Name: "宝船", Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr, {ID: 8, Name: "下一首"}})
	a.pl.SetLyrics(nil)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	bar, ok := tt.Find("播放进度")
	if !ok {
		t.Fatal("no progress bar")
	}
	y := bar.Y + bar.H/2
	at := func(f float32) float32 { return bar.X + bar.W*f }

	tt.Press(ui.Point{X: at(0.25), Y: y}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: at(0.6), Y: y - 40}) // off the bar, above it
	tt.Frame()
	tt.MoveTo(ui.Point{X: at(1) + 30, Y: y + 30}) // past its end, below it
	tt.Frame()
	if pos := a.pl.Position(); pos > 10*time.Second {
		t.Fatalf("seeked to %v while dragging", pos)
	}
	if a.pl.Current().ID != 7 {
		t.Fatal("went to the next song while dragging")
	}
	tt.MoveTo(ui.Point{X: at(0.6), Y: y - 40})
	tt.Frame()
	tt.Release(ui.Point{X: at(0.6), Y: y - 40})
	tt.Frame()
	tt.Frame()
	if pos := a.pl.Position(); pos < 110*time.Second || pos > 130*time.Second {
		t.Errorf("let go at 60%%, at %v", pos)
	}
}

// Dragging a paused squiggly bar seeks on release and leaves playback paused;
// the same slider still accepts keyboard seeking after the drag.
func TestSquigglyPausedSeek(t *testing.T) {
	a := newTestApp()
	a.settings.setProgressEffect(progressSquiggly)
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
	a.pl.Seek(40 * time.Second)
	tt := ui.NewTester(func() {
		a.scrubber(&a.barScrub, radixSage(false, 5), radixGreen(false, 9), 16).Style(s.Width(400))
	}, 400, 48)
	tt.Frame()
	bar, ok := tt.Find("播放进度")
	if !ok {
		t.Fatal("no progress bar")
	}
	y := bar.Y + bar.H/2
	x := bar.X + bar.W*0.75
	tt.Press(ui.Point{X: bar.X + bar.W*0.2, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y + 30})
	tt.Frame()
	if a.pl.Position() != 40*time.Second {
		t.Fatal("paused seek committed before release")
	}
	tt.Release(ui.Point{X: x, Y: y + 30})
	tt.Frame()
	if a.pl.Playing() || a.pl.Position() != 150*time.Second {
		t.Fatalf("paused release: playing %v, position %v", a.pl.Playing(), a.pl.Position())
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if a.pl.Playing() || a.pl.Position() >= 150*time.Second {
		t.Fatalf("keyboard seek: playing %v, position %v", a.pl.Playing(), a.pl.Position())
	}
}

// The glass bar used to accept Tab and arrow keys without showing keyboard focus.
func TestGlassScrubKeyboardFocus(t *testing.T) {
	a := playerHoverApp()
	a.settings.setProgressEffect(progressGlass)
	tt := ui.NewTester(func() {
		ui.Current().Root().Style(s.Padding(12), s.Background(radixPaper))
		a.scrubber(&a.barScrub, radixSage(false, 5), radixGreen(false, 9), 14).Style(s.Width(300))
	}, 324, 40)
	defer tt.Close()
	tt.Advance(time.Second)
	rest := tt.Image()
	at := a.pl.Position()
	tt.Key(0, ui.KeyTab)
	tt.Advance(time.Second)
	if !tt.Focused("播放进度") || bytes.Equal(rest.Pix, tt.Image().Pix) || a.pl.Position() != at {
		t.Fatal("Tab should visibly focus the paused progress bar without seeking")
	}
	tt.Key(0, ui.KeyRight)
	if a.pl.Position() <= at || a.pl.Playing() {
		t.Fatal("focused slider did not seek forward while paused")
	}
}

// Switching effects on a mounted bar keeps its drag preview and stops animating after release.
func TestGlassScrubTransition(t *testing.T) {
	for _, height := range []float32{14, 38} {
		a := newTestApp()
		a.settings.setProgressEffect(progressSquiggly)
		a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 200000}})
		a.pl.Seek(40 * time.Second)
		var displayed func() time.Duration
		tt := ui.NewTester(func() {
			dark := height == 38
			ui.Current().Root().Style(s.Background(radixSage(dark, 2)), s.Padding(20, 32))
			bar, position := a.scrubberWithPosition(&a.barScrub, radixSage(dark, 6), radixGreen(dark, 9), height)
			bar.Style(s.Width(320))
			displayed = position
		}, 384, 80)
		tt.SetScale(2)
		tt.SetDark(height == 38)
		tt.Frame()
		a.settings.setProgressEffect(progressGlass)
		a.refreshView()
		tt.Frame()
		capture := func(stage string) {
			saveTransitionFrame(t, tt, fmt.Sprintf("glass-%g-%s", height, stage))
		}
		capture("rest")
		bar := find(t, tt, "播放进度")
		start := ui.Point{X: bar.X + bar.W*.2, Y: bar.Y + bar.H/2}
		end := ui.Point{X: bar.X + bar.W*.75, Y: start.Y}
		tt.MoveTo(start)
		tt.Advance(time.Second)
		capture("hover")
		tt.Press(start, 0)
		tt.Advance(48 * time.Millisecond)
		capture("press")
		tt.Advance(240 * time.Millisecond)
		capture("held")
		for i := 1; i <= 8; i++ {
			tt.MoveTo(ui.Point{X: start.X + 3*float32(i), Y: start.Y})
			tt.Frame()
		}
		capture("slow")
		tt.MoveTo(end)
		tt.Advance(32 * time.Millisecond)
		capture("drag")
		if displayed() != 150*time.Second || a.pl.Position() != 40*time.Second {
			t.Fatalf("drag preview %v, committed %v", displayed(), a.pl.Position())
		}
		tt.Release(end)
		tt.Advance(64 * time.Millisecond)
		capture("release")
		tt.Advance(time.Second)
		capture("settled")
		if tt.FrameRequested() || a.pl.Playing() || a.pl.Position() != 150*time.Second {
			t.Fatalf("after release: frames %v, playing %v, position %v", tt.FrameRequested(), a.pl.Playing(), a.pl.Position())
		}
	}
}

// Canceling a progress drag used to seek on capture loss; discard it and allow the next drag to commit.
func TestScrubCanceledDrag(t *testing.T) {
	for _, effect := range progressEffects {
		t.Run(effect.id, func(t *testing.T) {
			a := newTestApp()
			a.settings.setProgressEffect(effect.id)
			a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
			a.pl.Seek(40 * time.Second)
			var position func() time.Duration
			tt := ui.NewTester(func() {
				slider, displayed := a.scrubberWithPosition(&a.barScrub, radixSage(false, 5), radixGreen(false, 9), 16)
				position = displayed
				slider.Style(s.Width(400))
			}, 400, 48)
			tt.Frame()
			bar, ok := tt.Find("播放进度")
			if !ok {
				t.Fatal("no progress bar")
			}
			y := bar.Y + bar.H/2
			x := bar.X + bar.W*0.75
			tt.Press(ui.Point{X: bar.X + bar.W*0.2, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x, Y: y + 30})
			tt.Frame()
			tt.CancelPress()
			tt.Frame()
			tt.Frame()
			if a.pl.Position() != 40*time.Second || a.barScrub.held || a.barScrub.active || position() != 40*time.Second {
				t.Fatalf("canceled drag: position %v, visual position %v, scrub %+v", a.pl.Position(), position(), a.barScrub)
			}
			tt.Press(ui.Point{X: bar.X + bar.W*0.2, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x, Y: y + 30})
			tt.Release(ui.Point{X: x, Y: y + 30})
			tt.Frame()
			if a.pl.Playing() || a.pl.Position() != 150*time.Second {
				t.Fatalf("next drag: playing %v, position %v", a.pl.Playing(), a.pl.Position())
			}
		})
	}
}

// With NM_FRAMES set, saves flowing, settling and endpoint frames in both
// themes so the played sine and straight unplayed track can be inspected.
func TestSquigglyFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		a.settings.setProgressEffect(progressSquiggly)
		a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 200000}})
		out := audio.NewPlayer(&silence{})
		out.SetVolume(0)
		defer out.Close()
		a.pl.Attach(out)
		a.pl.Seek(80 * time.Second)
		label := "播放"
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.Root().Style(s.Background(radixSage(dark, 1)), s.Padding(16, 24))
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.TextColor(radixSage(dark, 11)))
				a.scrubber(&a.barScrub, radixSage(dark, 5), radixGreen(dark, 9), 16).Style(s.Width(552))
			})
		}, 600, 76)
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()
		const rows = 9
		shot := tt.Image()
		w, h := shot.Bounds().Dx(), shot.Bounds().Dy()
		strip := image.NewRGBA(image.Rect(0, 0, w, h*rows))
		capture := func(row int, title string, dt time.Duration) {
			label = title
			tt.Advance(dt)
			tt.Frame()
			draw.Draw(strip, image.Rect(0, row*h, w, (row+1)*h), tt.Image(), image.Point{}, draw.Src)
		}
		capture(0, "播放 · 0 ms", 0)
		capture(1, "播放 · 250 ms", 250*time.Millisecond)
		capture(2, "播放 · 500 ms", 250*time.Millisecond)
		a.pl.TogglePlay()
		tt.Frame()
		capture(3, "暂停 · 100 ms", 100*time.Millisecond)
		capture(4, "暂停 · 550 ms", 450*time.Millisecond)
		a.pl.Hold(0)
		a.pl.Seek(0)
		tt.Frame()
		capture(5, "播放 · 0%", time.Second)
		a.pl.Seek(2 * time.Second)
		capture(6, "播放 · 1%", 0)
		a.pl.Seek(198 * time.Second)
		capture(7, "播放 · 99%", 0)
		a.pl.Seek(200 * time.Second)
		capture(8, "播放 · 100%", 0)
		name := fmt.Sprintf("squiggly-dark-%t.png", dark)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, strip)
		closeErr := f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
	}
}
