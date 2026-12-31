package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The header and leading artwork or album number share an axis inside the row highlight.
func TestDesktopTrackAxes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		album, ranked bool
		artistX       float32
	}{
		{"playlist", false, false, 40 + 38 + 14},
		{"album", true, false, 40 + 24 + 14},
		{"chart", false, true, 40 + 24 + 14 + 38 + 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.route = route{page: pagePlaylist, id: 10}
			if tc.album {
				a.route.page = pageAlbum
			}
			if tc.ranked {
				a.playlists[10] = &qqmusic.Playlist{ID: 10, UpdateFreq: "weekly"}
			}
			tracks := []qqmusic.Track{{ID: 101, Name: "song", Artists: []qqmusic.Artist{{Name: "artist"}}}}
			tt := ui.NewTester(func() {
				a.pal = paletteFor(ui.Current().Theme())
				a.trackRows(tracks, !tc.album, func() { ui.Text("header") })
			}, 1000, 480)
			defer tt.Close()
			for label, want := range map[string]float32{"header": pagePad, "song": pagePad - 12, "artist": tc.artistX} {
				if r, ok := tt.Find(label); !ok || r.X != want {
					t.Errorf("%s bounds=%v, want x=%v", label, r, want)
				}
			}
			n, ok := tt.Find("1")
			if ok != (tc.album || tc.ranked) || tc.album && n.X != pagePad || tc.ranked && n.X+n.W != pagePad+24 {
				t.Errorf("unexpected index bounds %v (visible=%v)", n, ok)
			}
		})
	}
}

// Three-digit chart ranks stay on one line within the rank slot.
func TestDesktopChartThreeDigitRank(t *testing.T) {
	a := newTestApp()
	a.route = route{page: pagePlaylist, id: 10}
	a.playlists[10] = &qqmusic.Playlist{ID: 10, UpdateFreq: "每日更新"}
	tracks := make([]qqmusic.Track, 100)
	for i := range tracks {
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: "song", Artists: []qqmusic.Artist{{Name: "artist"}}}
	}
	tt := ui.NewTester(func() {
		a.pal = paletteFor(ui.Current().Theme())
		a.trackRow(tracks, 99, 10, false, true, true, nil, nil)
	}, 1000, 120)
	defer tt.Close()
	r, ok := tt.Find("100")
	if !ok {
		t.Fatal("missing rank 100")
	}
	if r.H > 22 || r.X < trackBleed {
		t.Fatalf("rank 100 overflowed or wrapped inside slot: %+v", r)
	}
}

// Clicking the artwork queues the playlist, while the same spot in batch mode selects only.
func TestDesktopTrackCoverClick(t *testing.T) {
	a, tracks := selectionTestPlaylistApp(t)
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	tt.Frame()
	click := func(i int) {
		r, ok := tt.Find(tracks[i].Name)
		if !ok {
			t.Fatal("missing track", i)
		}
		tt.ClickAt(ui.Point{X: r.X + 12 + 19, Y: r.Y + r.H/2})
		tt.Frame()
	}
	click(2)
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[2].ID || len(a.pl.Queue()) != len(tracks) {
		t.Fatalf("playlist click: current=%v queue=%v", cur, a.pl.Queue())
	}
	if err := tt.Click("批量"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click(0)
	if !a.isTrackSelectedPeek(&tracks[0]) || a.pl.Current().ID != tracks[2].ID {
		t.Fatal("selection click changed playback or failed to select the row")
	}
}
