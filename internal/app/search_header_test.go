package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The desktop search field stays mounted and usable across results, tab changes and clearing.
func TestSearchHeaderKeepsFieldMounted(t *testing.T) {
	a := catalogApp()
	a.settings.SearchHistory = []string{"MyGO"}
	a.switchRoot(route{page: pageSearch})
	a.searched = route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if a.searchInput == nil || !a.searchBox.Valid() {
		t.Fatal("empty Search did not mount its input")
	}
	id := a.searchBox.ID()
	if err := tt.Click("搜索输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Type("草稿")
	if a.searchDraft.Peek() != "草稿" || !a.searchBox.Focused() {
		t.Fatalf("draft %q, focused %v", a.searchDraft.Peek(), a.searchBox.Focused())
	}

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if a.route.query != "MyGO" || a.searchBox.ID() != id || !a.searchBox.Focused() {
		t.Fatalf("Find left route %+v, input %d/%d, focused %v", a.route, id, a.searchBox.ID(), a.searchBox.Focused())
	}
	// Dismiss the suggestions left open from typing before reaching the tabs.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("歌手"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.kind != qqmusic.SearchArtists || a.searchBox.ID() != id {
		t.Fatalf("tab left kind %v, input %d/%d", a.route.kind, id, a.searchBox.ID())
	}

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("新")
	if a.query != "新" || a.searchDraft.Peek() != "新" || a.searchBox.ID() != id {
		t.Fatalf("Find did not select the mounted input: query %q, draft %q, input %d/%d", a.query, a.searchDraft.Peek(), id, a.searchBox.ID())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "新" || !a.searchBox.Focused() {
		t.Fatalf("first Escape should only dismiss suggestions: query %q, focused %v", a.query, a.searchBox.Focused())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "MyGO" || a.searchDraft.Peek() != "MyGO" || a.searchBox.Focused() || a.searchBox.ID() != id {
		t.Fatalf("Escape left query %q, draft %q, focused %v, input %d/%d", a.query, a.searchDraft.Peek(), a.searchBox.Focused(), id, a.searchBox.ID())
	}
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{page: pageSearch}) || !a.searchBox.Valid() || a.searchBox.ID() != id {
		t.Fatalf("clear left route %+v, input %d/%d", a.route, id, a.searchBox.ID())
	}
}

// The desktop Search title collapses and expands smoothly, while reduced motion snaps it.
func TestSearchHeaderCollapseMotion(t *testing.T) {
	fieldY := func(t *testing.T, tt *ui.Tester) float32 {
		t.Helper()
		r, ok := tt.Find("搜索输入框")
		if !ok {
			t.Fatal("missing search field")
		}
		return r.Y
	}
	for _, reduced := range []bool{false, true} {
		name := "animated"
		if reduced {
			name = "reduced"
		}
		t.Run(name, func(t *testing.T) {
			a := catalogApp()
			a.switchRoot(route{page: pageSearch})
			a.searched = route{page: pageSearch, query: "MyGO", kind: qqmusic.SearchSongs}
			tt := ui.NewTester(a.view, 1200, 800)
			defer tt.Close()
			tt.SetReduceMotion(reduced)
			tt.Advance(time.Second)
			emptyY := fieldY(t, tt)
			if tt.Animating() || tt.FrameRequested() {
				t.Fatal("empty Search did not settle")
			}

			tt.Key(ui.Cmd, ui.KeyF)
			tt.Frame()
			resultsAtKey := fieldY(t, tt)
			if reduced {
				tt.Advance(80 * time.Millisecond)
				midY := fieldY(t, tt)
				tt.Advance(300 * time.Millisecond)
				finalY := fieldY(t, tt)
				if finalY >= emptyY || math.Abs(float64(resultsAtKey-finalY)) > 0.5 || math.Abs(float64(midY-finalY)) > 0.5 {
					t.Fatalf("reduced collapse did not snap: empty %.1f, key %.1f, 80ms %.1f, final %.1f", emptyY, resultsAtKey, midY, finalY)
				}
			} else {
				tt.Advance(80 * time.Millisecond)
				midY := fieldY(t, tt)
				tt.Advance(300 * time.Millisecond)
				finalY := fieldY(t, tt)
				if finalY >= emptyY || midY <= finalY || midY >= emptyY {
					t.Fatalf("collapse did not move smoothly: empty %.1f, 80ms %.1f, final %.1f", emptyY, midY, finalY)
				}
				if tt.Animating() || tt.FrameRequested() {
					t.Fatal("collapsed Search did not settle")
				}
				resultsAtKey = finalY
			}

			if err := tt.Click("清除搜索"); err != nil {
				t.Fatal(err)
			}
			expandedAtKey := fieldY(t, tt)
			tt.Advance(80 * time.Millisecond)
			midY := fieldY(t, tt)
			tt.Advance(300 * time.Millisecond)
			expandedY := fieldY(t, tt)
			if math.Abs(float64(expandedY-emptyY)) > 0.5 {
				t.Fatalf("expand did not restore the title: empty %.1f, final %.1f", emptyY, expandedY)
			}
			if reduced {
				if math.Abs(float64(expandedAtKey-emptyY)) > 0.5 || math.Abs(float64(midY-emptyY)) > 0.5 {
					t.Fatalf("reduced expand did not snap: key %.1f, 80ms %.1f, empty %.1f", expandedAtKey, midY, emptyY)
				}
			} else if midY <= resultsAtKey || midY >= expandedY {
				t.Fatalf("expand did not move smoothly: results %.1f, 80ms %.1f, expanded %.1f", resultsAtKey, midY, expandedY)
			}
			if tt.Animating() || tt.FrameRequested() {
				t.Fatal("expanded Search did not settle")
			}
		})
	}
}
