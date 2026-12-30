package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func doubleClickAt(tt *ui.Tester, p ui.Point) {
	tt.ClickCount(p, 1)
	tt.ClickCount(p, 2)
}

// Switching between single-click and double-click playback updates live settings
// and persists across launches, while older settings files default to single-click.
func TestDoubleClickPlaySettings(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	if a.settings.DoubleClickPlay {
		t.Fatal("default DoubleClickPlay = true, want false")
	}

	tt := ui.NewTester(a.settingsView, 560, 2000)
	defer tt.Close()
	tt.Frame()

	for _, tc := range []struct {
		label string
		want  bool
	}{
		{"双击", true},
		{"单击", false},
		{"双击", true},
	} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settings.DoubleClickPlay != tc.want {
			t.Fatalf("after clicking %q, DoubleClickPlay = %t, want %t", tc.label, a.settings.DoubleClickPlay, tc.want)
		}
		b, err := os.ReadFile(a.settings.path)
		if err != nil {
			t.Fatal(err)
		}
		restored := defaultSettings()
		if err := json.Unmarshal(b, &restored); err != nil {
			t.Fatal(err)
		}
		if restored.DoubleClickPlay != tc.want {
			t.Fatalf("after clicking %q, restored DoubleClickPlay = %t, want %t", tc.label, restored.DoubleClickPlay, tc.want)
		}
	}
}

// In double-click mode, playlist rows ignore single mouse clicks on the row body,
// play on double-click, ignore accidental triple-clicks, still play on left-icon
// single click, keyboard Enter, and touch tap, and keep multi-select single-click working.
func TestPlaylistRowDoubleClickPlay(t *testing.T) {
	a, _ := selectionTestPlaylistApp(t)
	a.settings.DoubleClickPlay = true
	a.pl.PlaybackFade = func() bool { return false }

	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()

	row1 := find(t, tt, "第一首")
	row3 := find(t, tt, "第三首")
	row4 := find(t, tt, "第四首")

	// Single click on row body must NOT start playback.
	tt.ClickAt(row1.Center())
	if a.pl.Current() != nil {
		t.Fatalf("single click in double-click mode started playback: %+v", a.pl.Current())
	}

	// Double click starts playback from that track.
	doubleClickAt(tt, row1.Center())
	if cur := a.pl.Current(); cur == nil || cur.ID != 101 {
		t.Fatalf("double click played %+v, want track 101", cur)
	}

	// Attach a silent output so we can verify pause/resume toggling cleanly.
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	a.pl.Attach(out)
	tt.Frame()
	if !a.pl.Playing() {
		t.Fatal("expected track 101 to be playing after Attach")
	}

	// Single click on the playing row does NOT pause it.
	row1 = find(t, tt, "第一首")
	tt.ClickAt(row1.Center())
	if !a.pl.Playing() {
		t.Fatal("single click on playing row paused in double-click mode")
	}

	// Double click toggles pause; an immediate 3rd click does NOT re-toggle.
	tt.ClickCount(row1.Center(), 1)
	tt.ClickCount(row1.Center(), 2)
	if a.pl.Playing() {
		t.Fatal("double click on playing row did not pause")
	}
	tt.ClickCount(row1.Center(), 3)
	if a.pl.Playing() {
		t.Fatal("triple click unexpectedly re-toggled playback")
	}

	// Single clicking the left index/play icon plays immediately even in double-click mode.
	leftIcon := ui.Point{X: row3.X + 24, Y: row3.Y + row3.H/2}
	tt.ClickAt(leftIcon)
	if cur := a.pl.Current(); cur == nil || cur.ID != 103 {
		t.Fatalf("single clicking left play icon played %+v, want track 103", cur)
	}

	// Drag-releasing outside a row followed by keyboard Enter still activates immediately.
	tt.PressButton(row4.Center(), 0, 1)
	tt.ReleaseButton(ui.Point{X: 5, Y: 5}, 0)
	if err := tt.Focus("第四首"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if cur := a.pl.Current(); cur == nil || cur.ID != 104 {
		t.Fatalf("Enter on focused row played %+v, want track 104", cur)
	}

	// Touch tap on a desktop row still activates on single tap.
	tt.FingerDown(row1.Center())
	tt.FingerUp(row1.Center())
	if cur := a.pl.Current(); cur == nil || cur.ID != 101 {
		t.Fatalf("touch tap played %+v, want track 101", cur)
	}

	// Multi-select (Cmd+Click, plain click while active, Shift+Click) still works on single click.
	modClickRow(t, tt, "第三首", ui.Cmd)
	if !a.selectionActivePeek() || a.selectionCount() != 1 || a.pl.Current().ID != 101 {
		t.Fatalf("Cmd+Click in double-click mode failed: active=%v count=%d cur=%+v", a.selectionActivePeek(), a.selectionCount(), a.pl.Current())
	}
	tt.ClickAt(row4.Center())
	if a.selectionCount() != 2 || a.pl.Current().ID != 101 {
		t.Fatalf("plain click while selection active failed: count=%d cur=%+v", a.selectionCount(), a.pl.Current())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Switching back to single-click mode immediately allows single-click playback.
	a.settings.DoubleClickPlay = false
	tt.ClickAt(row3.Center())
	if cur := a.pl.Current(); cur == nil || cur.ID != 103 {
		t.Fatalf("single click after disabling double-click mode played %+v, want track 103", cur)
	}
}

// Queue popover rows, home song shelf rows, daily picks, and search rows all
// honor DoubleClickPlay while keeping their cover/icon quick-play single-click.
func TestOtherDesktopTrackListsDoubleClickPlay(t *testing.T) {
	t.Run("queue", func(t *testing.T) {
		a := queuePopupApp(6)
		a.settings.DoubleClickPlay = true
		tt := ui.NewTester(a.view, 1180, 700)
		defer tt.Close()
		if err := tt.Click("播放列表"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)

		row2 := find(t, tt, "队列歌曲 02")
		tt.ClickAt(row2.Center())
		if cur := a.pl.Current(); cur == nil || cur.ID != 1 {
			t.Fatalf("single click in queue jumped to %+v, want track 1", cur)
		}

		doubleClickAt(tt, row2.Center())
		if cur := a.pl.Current(); cur == nil || cur.ID != 2 {
			t.Fatalf("double click in queue jumped to %+v, want track 2", cur)
		}

		row3 := find(t, tt, "队列歌曲 03")
		coverPt := ui.Point{X: row3.X + 30, Y: row3.Y + row3.H/2}
		tt.ClickAt(coverPt)
		if cur := a.pl.Current(); cur == nil || cur.ID != 3 {
			t.Fatalf("clicking queue cover played %+v, want track 3", cur)
		}
	})

	t.Run("song_shelf", func(t *testing.T) {
		a := songShelfApp()
		a.settings.DoubleClickPlay = true
		shelf := &a.songShelves.shelves[0]
		view := func() {
			c := ui.Current()
			a.pal = paletteFor(c.Theme())
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				a.songShelf(shelf, func() bool { return true })
			})
		}
		tt := ui.NewTester(view, 1200, 600)
		defer tt.Close()
		tt.Frame()

		row := find(t, tt, shelf.Tracks[1].Name)
		tt.ClickAt(row.Center())
		if a.pl.Current() != nil {
			t.Fatalf("single click on shelf row played %+v", a.pl.Current())
		}

		doubleClickAt(tt, row.Center())
		if cur := a.pl.Current(); cur == nil || cur.ID != shelf.Tracks[1].ID {
			t.Fatalf("double click on shelf row played %+v, want %d", cur, shelf.Tracks[1].ID)
		}

		row2 := find(t, tt, shelf.Tracks[2].Name)
		coverPt := ui.Point{X: row2.X + 24, Y: row2.Y + row2.H/2}
		tt.ClickAt(coverPt)
		if cur := a.pl.Current(); cur == nil || cur.ID != shelf.Tracks[2].ID {
			t.Fatalf("clicking shelf cover played %+v, want %d", cur, shelf.Tracks[2].ID)
		}
	})

	t.Run("daily_picks", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.DoubleClickPlay = true
		songs := []qqmusic.Track{
			{ID: 501, Name: "日推第一首", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手1"}}},
			{ID: 502, Name: "日推第二首", Duration: 180000, Artists: []qqmusic.Artist{{Name: "歌手2"}}},
		}
		view := func() {
			c := ui.Current()
			a.pal = paletteFor(c.Theme())
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				a.dailyPicks(songs, func() bool { return true })
			})
		}
		tt := ui.NewTester(view, 600, 400)
		defer tt.Close()
		tt.Frame()

		row := find(t, tt, "日推第一首")
		tt.ClickAt(row.Center())
		if a.pl.Current() != nil {
			t.Fatalf("single click on daily pick played %+v", a.pl.Current())
		}

		doubleClickAt(tt, row.Center())
		if cur := a.pl.Current(); cur == nil || cur.ID != 501 {
			t.Fatalf("double click on daily pick played %+v, want 501", cur)
		}

		row2 := find(t, tt, "日推第二首")
		iconPt := ui.Point{X: row2.X + 20, Y: row2.Y + row2.H/2}
		tt.ClickAt(iconPt)
		if cur := a.pl.Current(); cur == nil || cur.ID != 502 {
			t.Fatalf("clicking daily pick icon played %+v, want 502", cur)
		}
	})

	t.Run("search_row", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.DoubleClickPlay = true
		stubPlayerLoads(a)
		r := route{page: pageSearch, query: "晴天", kind: qqmusic.SearchSongs}
		a.searches[r] = &searchData{
			res: qqmusic.SearchResult{Songs: []qqmusic.Track{
				{ID: 701, Name: "晴天", Duration: 269000, Artists: []qqmusic.Artist{{Name: "周杰伦"}}},
				{ID: 702, Name: "七里香", Duration: 299000, Artists: []qqmusic.Artist{{Name: "周杰伦"}}},
			}},
			page: paged{loaded: true},
		}
		a.route = r
		tt := ui.NewTester(a.view, 1180, 800)
		defer tt.Close()
		tt.Frame()

		row := find(t, tt, "晴天")
		tt.ClickAt(row.Center())
		if a.pl.Current() != nil {
			t.Fatalf("single click on search row played %+v", a.pl.Current())
		}

		doubleClickAt(tt, row.Center())
		if cur := a.pl.Current(); cur == nil || cur.ID != 701 {
			t.Fatalf("double click on search row played %+v, want 701", cur)
		}
	})
}
