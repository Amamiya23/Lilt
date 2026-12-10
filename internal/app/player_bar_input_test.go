package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Mount the real playback bar above a clickable page so the click goes
// through the same hit testing as it does over a song on Home or Daily.
func TestPlayerBarShieldsPageClicks(t *testing.T) {
	const width, height = 1200, 800
	a := newTestApp()
	a.settings = defaultSettings()
	pageClicks := 0
	tt := ui.NewTester(func() {
		a.pal = paletteFor(ui.Current().Theme())
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0)).
				OnClick(func() { pageClicks++ })
			a.playerBar()
		})
	}, width, height)
	tt.Frame()

	blank := ui.Point{X: 8, Y: height - playerBarHeight/2}
	tt.ClickAt(ui.Point{X: blank.X, Y: height - playerBarHeight - 1})
	if pageClicks != 1 {
		t.Fatalf("page above playback bar received %d clicks, want 1", pageClicks)
	}

	tt.ClickAt(blank)
	if pageClicks != 1 {
		t.Fatalf("click in playback bar gap reached the page: %d clicks, want 1", pageClicks)
	}

	volume, ok := tt.Find("音量")
	if !ok {
		t.Fatal("playback bar has no volume control")
	}
	tt.ClickAt(volume.Center())
	if !a.volumeOpen || pageClicks != 1 {
		t.Fatalf("volume control did not take the click: open=%v, page clicks=%d", a.volumeOpen, pageClicks)
	}
}

func TestDailySongUnderPlayerBarDoesNotPlay(t *testing.T) {
	const width, height = 1200, 800
	const barTop = height - playerBarHeight
	a := newTestApp()
	a.settings = defaultSettings()
	for i := range 40 {
		a.daily = append(a.daily, qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("Daily track %02d", i+1)})
	}
	a.open(route{page: pageDaily})
	tt := ui.NewTester(a.view, width, height)
	tt.Frame()
	tt.Scroll(ui.Point{X: 950, Y: 530}, 0, 430)
	tt.Advance(time.Second)
	tt.Frame()

	var covered, visible ui.Point
	var visibleID int64
	for _, track := range a.daily {
		r, ok := tt.Find(track.Name)
		if !ok {
			continue
		}
		if y := r.Center().Y; y > barTop-100 && y < barTop-15 {
			visible = ui.Point{X: r.X + 20, Y: y}
			visibleID = track.ID
		}
		lo := max(float32(barTop+4), r.Y+3)
		hi := min(float32(barTop+24), r.Y+r.H-3)
		if hi > lo {
			covered = ui.Point{X: r.X + 20, Y: (lo + hi) / 2}
		}
	}
	if covered.X == 0 || visible.X == 0 {
		t.Fatalf("need a track under the bar and a visible track; covered=%v visible=%v", covered, visible)
	}

	tt.ClickAt(covered)
	if a.pl.Current() != nil || len(a.pl.Queue()) != 0 {
		t.Fatal("clicking through the playback bar started a daily song")
	}
	tt.ClickAt(visible)
	if cur := a.pl.Current(); cur == nil || cur.ID != visibleID {
		t.Fatalf("clicking above the playback bar did not start track %d: %v", visibleID, cur)
	}
}
