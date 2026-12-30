package app

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Every Kubai line radio icon produces non-trivial motion during its hover
// cycle, keeps ghost layers hidden at rest, and settles back to rest.
func TestKubaiLineIconMotion(t *testing.T) {
	box := ui.Rect{X: 10, Y: 20, W: 17, H: 17}
	for name, spec := range kubaiSpecs {
		if name == "x" {
			continue
		}
		if spec.length <= 0 {
			t.Fatalf("%s has no hover animation duration", name)
		}
		if spec.loop {
			lon0, a0 := kubaiTurnMeridian(spec.fx[0], 0, 0)
			lon1, a1 := kubaiTurnMeridian(spec.fx[0], 0, 450)
			if math.Abs(lon1-lon0) < 10 || a0 < 0.9 || a1 < 0.9 {
				t.Fatalf("%s meridian did not turn cleanly: lon=(%.2f->%.2f) a=(%.2f->%.2f)", name, lon0, lon1, a0, a1)
			}
			continue
		}
		moved := false
		for _, frac := range []float64{0.15, 0.35, 0.55} {
			ms := spec.length * frac
			for _, layer := range spec.layers {
				_, alpha, transformed := spec.layerState(layer, ms, box)
				if transformed || (layer.ghost && alpha > 0.2) || (!layer.ghost && alpha < 0.95) {
					moved = true
					break
				}
			}
			if moved {
				break
			}
		}
		if !moved {
			t.Fatalf("%s produced no visible motion during its %.0fms cycle", name, spec.length)
		}
		for _, layer := range spec.layers {
			_, alpha, _ := spec.layerState(layer, 0, box)
			if layer.ghost && alpha != 0 {
				t.Fatalf("%s ghost layer %q visible at t=0: alpha=%v", name, layer.key, alpha)
			}
		}
	}
}

// Hovering a desktop radio channel triggers its Kubai icon animation, settles
// cleanly after the cycle finishes, and stays still under ReduceMotion.
func TestKubaiRadioIconHoverLifecycle(t *testing.T) {
	a := catalogApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.fmScenes = &qqmusic.FMSceneList{Groups: []qqmusic.FMGroup{
		{Title: "推荐模式", Scenes: []qqmusic.FMScene{{Mode: qqmusic.FMExplore, Name: "探索"}}},
		{Title: "生活场景", Scenes: []qqmusic.FMScene{{Mode: "7201", Name: "专注"}}},
		{Title: "音乐风格", Scenes: []qqmusic.FMScene{{Mode: "6001", Name: "欧美"}}},
	}}
	a.route = route{page: pageFM}

	tt := ui.NewTester(a.view, 1033, 746)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()

	// One-shot icon (探索 -> compass wiggle, 1000ms) animates on hover past the 500ms
	// button color transition and stops cleanly once the 1000ms wiggle completes.
	r, ok := tt.Find("探索")
	if !ok {
		t.Fatal("explore mode button not found")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(650 * time.Millisecond)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("hovering explore did not keep Kubai compass animation running past button fade")
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if tt.Animating() || tt.FrameRequested() {
		t.Fatal("one-shot Kubai icon animation did not settle after completion")
	}

	// Looping icon (欧美 -> globe turn, 900ms) continues while hovered and settles after leave.
	g, ok := tt.Find("欧美")
	if !ok {
		t.Fatal("western genre cell not found")
	}
	tt.MoveTo(ui.Point{X: g.X + g.W/2, Y: g.Y + g.H/2})
	tt.Frame()
	tt.Advance(1500 * time.Millisecond)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("looping globe icon stopped while still hovered")
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	tt.Advance(1200 * time.Millisecond)
	tt.Frame()
	if tt.Animating() || tt.FrameRequested() {
		t.Fatal("looping globe icon did not settle after hover ended")
	}

	// ReduceMotion suppresses both one-shot and looping icon motion completely once button color fades finish.
	tt.SetReduceMotion(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tt.MoveTo(ui.Point{X: g.X + g.W/2, Y: g.Y + g.H/2})
	tt.Advance(650 * time.Millisecond)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("ReduceMotion did not suppress looping Kubai globe hover animation")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(650 * time.Millisecond)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("ReduceMotion did not suppress Kubai compass hover animation")
	}

	// Direct state check: stepMotion never starts or runs when reduceMotion is true.
	st := &kubaiIconState{hovered: true, trigger: true}
	if _, resting, active := st.stepMotion(kubaiSpec("compass"), time.Unix(10, 0), true); !resting || active {
		t.Fatalf("stepMotion ran under ReduceMotion: resting=%v active=%v", resting, active)
	}
}

// Color interpolation reaches the target immediately under ReduceMotion and
// smoothly finishes within the fade duration otherwise.
func TestKubaiIconColorFade(t *testing.T) {
	st := &kubaiIconState{
		colorInit:   true,
		curColor:    style.RGB(90, 99, 95),
		fromColor:   style.RGB(90, 99, 95),
		targetColor: style.RGB(33, 131, 88),
		colorFading: true,
	}
	theme := ui.LightTheme()
	t0 := time.Unix(100, 0)
	c0, fading := st.stepColor(t0, false, theme)
	if !fading || c0 == st.targetColor {
		t.Fatalf("expected fade in progress at t0: fading=%v color=%v", fading, c0)
	}
	cMid, fading := st.stepColor(t0.Add(80*time.Millisecond), false, theme)
	if !fading || cMid == c0 || cMid == st.targetColor {
		t.Fatalf("expected intermediate color at 80ms: fading=%v color=%v", fading, cMid)
	}
	cEnd, fading := st.stepColor(t0.Add(200*time.Millisecond), false, theme)
	if fading || cEnd != st.targetColor {
		t.Fatalf("expected settled target color at 200ms: fading=%v color=%v", fading, cEnd)
	}
}

// NM_FRAMES renders a contact sheet of Kubai line icons at rest vs mid-motion
// so per-layer transforms and 3D globe meridians can be visually inspected.
func TestKubaiIconFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	names := []string{"compass", "clock", "globe", "mic", "coffee", "flame", "wand", "audio-lines", "sparkles", "disc", "history", "waves"}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(radixPaper), style.Padding(16), style.Gap(10)).Children(func() {
			for _, row := range []struct {
				label string
				ms    float64
				rest  bool
			}{
				{"rest", 0, true},
				{"140ms", 140, false},
				{"320ms", 320, false},
			} {
				ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
					ui.Text(row.label).Style(style.Width(48), style.FontSize(12), style.TextColor(radixSage(false, 11)))
					for _, name := range names {
						spec := kubaiSpec(name)
						ms, rest := row.ms, row.rest
						ui.Box().Style(style.Width(28), style.Height(28)).Draw(func(p *ui.Painter, r ui.Rect) {
							spec.paintAt(p, r, radixGreen(false, 11), ms, rest)
						})
					}
				})
			}
		})
	}, 580, 148)
	defer tt.Close()
	tt.Frame()
	saveSettingsFrame(t, "kubai-motion-sheet.png", tt)
}
