package app

import (
	"fmt"
	"image/color"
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

// Clicking the collapse control dismisses Now Playing as one layer over the page.
func TestNowPlayingClosesAsOneLayer(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tr := qqmusic.Track{ID: 1, Name: "宝船", Artists: []qqmusic.Artist{{Name: "DOUDOU"}}, Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(false)
	a.nowPlaying = true
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("收起播放页") {
		t.Fatal("now playing did not open")
	}
	// Mid-way out, it still covers the page and the sidebar alike.
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("收起播放页"); err != nil {
		t.Fatal(err)
	}
	if a.nowPlaying {
		t.Fatal("the collapse control did not dismiss Now Playing")
	}
	tt.Frame()
	tt.Advance(12 * time.Millisecond)
	img := tt.Image()
	sx, sy := img.Bounds().Dx(), img.Bounds().Dy()
	dark := func(x, y float32) bool {
		r, g, b, _ := img.At(int(x*float32(sx)/1200), int(y*float32(sy)/800)).RGBA()
		return (r+g+b)/3 < 0x9000
	}
	if !dark(900, 400) || !dark(100, 400) {
		t.Errorf("page %v, sidebar %v: the closing layer should cover both", dark(900, 400), dark(100, 400))
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if tt.HasText("收起播放页") {
		t.Error("now playing still shows after closing")
	}
}

func TestQueueStaysAsATrackIsPlayed(t *testing.T) {
	a := newTestApp()
	var tracks []qqmusic.Track
	for i := range 12 {
		tracks = append(tracks, qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("歌%02d", i), Duration: 200000})
	}
	a.pl.Cue(tracks)
	a.nowPlaying, a.npPane = true, paneQueue
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("歌05"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌05" {
		t.Fatalf("playing %q, want 歌05", got)
	}
	// The tracks before it are still listed, as they were.
	for _, s := range []string{"歌01", "歌04", "歌06", "歌09"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q in %q", s, tt.Texts())
		}
	}
}

// Entering the desktop queue on a later current song lands that row level with the cover top, with the row before it showing in the reclaimed space above.
func TestQueueEntryAlignsCurrentRowWithCover(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"regular", 1200, 800},
		{"short", 860, 560},
		{"tiny", 860, 360},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			var tracks []qqmusic.Track
			for i := range 30 {
				tracks = append(tracks, qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("歌%02d", i), Duration: 200000})
			}
			a.pl.Cue(tracks)
			a.pl.Jump(5)
			a.nowPlaying, a.npPane = true, paneQueue
			tt := ui.NewTester(a.view, float32(tc.w), float32(tc.h))
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			if a.queueList.Y() <= 0 {
				t.Fatalf("queue did not scroll to the current row: y=%v", a.queueList.Y())
			}
			next, ok := tt.Find("歌06")
			if !ok {
				t.Fatal("missing row after the current one")
			}
			prev, ok := tt.Find("歌04")
			if !ok {
				t.Fatal("missing row before the current one")
			}
			cover, ok := tt.Find("专辑封面")
			if !ok {
				t.Fatal("missing cover beside the queue")
			}
			currentTop := next.Y - (queuePaneRowHeight + queuePaneRowGap)
			if a.npPaneTop >= npPaneFadeTop {
				if off := currentTop - cover.Y; off < -1 || off > 1 {
					t.Fatalf("current row top is %v from the cover top %v, want aligned", currentTop, cover.Y)
				}
			} else {
				// The cover sits below the pane top, up to the 16 DIP clamp:
				// the row lands at the top fade's foot, clear of the fade.
				if diff := currentTop - cover.Y; diff < npPaneFadeTop-16-1 {
					t.Fatalf("current row top is only %v below the cover top, want clear of the %v top fade", diff, npPaneFadeTop)
				}
			}
			if prev.Y >= cover.Y {
				t.Fatalf("row above the current one starts at %v, not above the cover top %v", prev.Y, cover.Y)
			}
		})
	}
}

// A resize after the queue entry landed must not re-land the current row over the listener's own scrolling.
func TestQueueEntryLeavesLaterScrollAlone(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	var tracks []qqmusic.Track
	for i := range 30 {
		tracks = append(tracks, qqmusic.Track{ID: int64(i + 1), Name: fmt.Sprintf("歌%02d", i), Duration: 200000})
	}
	a.pl.Cue(tracks)
	a.pl.Jump(5)
	a.nowPlaying, a.npPane = true, paneQueue
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	landed := a.queueList.Y()
	if landed <= 0 {
		t.Fatalf("queue did not land on the current row: y=%v", landed)
	}
	tt.Scroll(ui.Point{X: 900, Y: 400}, 0, 120)
	tt.Frame()
	scrolled := a.queueList.Y()
	if scrolled <= landed+1 {
		t.Fatalf("user scroll did not move the queue: y=%v", scrolled)
	}
	// Resizing narrows the cover and moves its top, updating the pane's top padding.
	tt.Resize(900, 900)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if got := a.queueList.Y(); abs32(got-scrolled) > 1 {
		t.Fatalf("queue moved from %v to %v after resize, want the user's scroll kept", scrolled, got)
	}
}

// The comments pane pads its content to the cover top, so its first heading rests level with the cover and later sections keep their spacing.
func TestCommentsHeadingAlignsWithCoverTop(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hot   []qqmusic.Comment
		first string
		next  string
	}{
		{"hot", []qqmusic.Comment{{ID: 1, Content: "热门评论"}}, "精彩评论", "最新评论 2"},
		{"latest only", nil, "最新评论 2", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			tr := qqmusic.Track{ID: 7, Name: "宝船", Duration: 200000}
			a.pl.Cue([]qqmusic.Track{tr})
			a.pl.SetLyrics(nil)
			a.comments = commentState{
				track: tr.ID, loaded: true, total: 2, hot: tc.hot,
				latest: []qqmusic.Comment{{ID: 2, Content: "最新评论内容"}},
			}
			a.nowPlaying, a.npPane = true, paneComments
			tt := ui.NewTester(a.view, 1200, 800)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			first, ok := tt.Find(tc.first)
			if !ok {
				t.Fatalf("missing heading %q", tc.first)
			}
			cover, ok := tt.Find("专辑封面")
			if !ok {
				t.Fatal("missing cover beside the comments")
			}
			if off := first.Y - cover.Y; off < -1 || off > 1 {
				t.Fatalf("first heading top is %v from the cover top %v, want aligned", first.Y, cover.Y)
			}
			if tc.next != "" {
				next, ok := tt.Find(tc.next)
				if !ok {
					t.Fatalf("missing heading %q", tc.next)
				}
				if next.Y <= first.Y+first.H {
					t.Fatalf("second heading at %v did not follow the first ending at %v", next.Y, first.Y+first.H)
				}
				// The latest heading keeps its regular 18 DIP top padding below the hot section.
				if next.H-first.H < 17 || next.H-first.H > 19 {
					t.Fatalf("second heading height %v differs from the first %v by %v, want its 18 DIP top padding", next.H, first.H, next.H-first.H)
				}
			}
		})
	}
}

// Desktop queue and comments fade content into the backdrop only while it is clipped at an edge, and the edges let clicks through.
func TestDesktopPaneEdgeFade(t *testing.T) {
	const width, height = 320, 240
	tint := radixSage(true, 9)
	art := &artwork{backdrop: solidBitmap(tint)}

	backdropApp := newTestApp()
	backdropApp.settings = defaultSettings()
	backdropApp.settings.setBackdropStyle(backdropStill)
	refTester := ui.NewTester(func() { backdropApp.backdrop(art, tint) }, width, height)
	refTester.SetPreferences(ui.Preferences{ReduceMotion: true})
	refTester.Frame()
	ref := refTester.Image()

	taps := 0
	scroll := ui.NewScrollState()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.setBackdropStyle(backdropStill)
	tt := ui.NewTester(func() {
		ui.Column().Style(fullPlaybackLayer()).Children(func() {
			a.backdrop(art, tint)
			a.npPaneEdges("test", scroll, func() ui.Element {
				view := ui.ScrollView().Scrollbars(false).TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(s.Fill))
				view.Children(func() {
					ui.ButtonBase().Label("row").Style(s.Width(s.Fill), s.Height(1000), s.Background(white), s.Radius(0)).OnClick(func() { taps++ })
				})
				return view
			})
		})
	}, width, height)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()

	near := func(p, q color.RGBA) bool {
		return abs32(float32(p.R)-float32(q.R)) <= 4 && abs32(float32(p.G)-float32(q.G)) <= 4 && abs32(float32(p.B)-float32(q.B)) <= 4
	}
	whiteAt := func(img interface{ RGBAAt(int, int) color.RGBA }, x, y int) bool {
		p := img.RGBAAt(x, y)
		return p.R > 248 && p.G > 248 && p.B > 248
	}
	x := width - 10

	// At rest the first row stays crisp; the foot fades because more rows lie below.
	rest := tt.Image()
	if !whiteAt(rest, x, 2) {
		t.Errorf("rest top pixel = %v, want uncovered content", rest.RGBAAt(x, 2))
	}
	if !near(rest.RGBAAt(x, height-2), ref.RGBAAt(x, height-2)) {
		t.Errorf("rest bottom pixel = %v, want backdrop %v", rest.RGBAAt(x, height-2), ref.RGBAAt(x, height-2))
	}
	mid := rest.RGBAAt(x, height-int(npPaneFadeBottom/2))
	if mid.R == 255 && mid.G == 255 && mid.B == 255 || near(mid, ref.RGBAAt(x, height-int(npPaneFadeBottom/2))) {
		t.Errorf("bottom fade midpoint = %v, want a blend of content and backdrop", mid)
	}

	// Scrolling brings the top fade in and lets clicks in the fade reach the row.
	scroll.ScrollTo(0, 200)
	tt.Frame()
	tt.Frame()
	scrolled := tt.Image()
	if !near(scrolled.RGBAAt(x, 2), ref.RGBAAt(x, 2)) {
		t.Errorf("scrolled top pixel = %v, want backdrop %v", scrolled.RGBAAt(x, 2), ref.RGBAAt(x, 2))
	}
	if !whiteAt(scrolled, x, int(npPaneFadeTop)+20) {
		t.Errorf("below top fade = %v, want uncovered content", scrolled.RGBAAt(x, int(npPaneFadeTop)+20))
	}
	tt.ClickAt(ui.Point{X: width / 2, Y: 10})
	tt.Frame()
	if taps != 1 {
		t.Fatalf("click in top fade reached the row %d times, want 1", taps)
	}

	// At the end of the list the foot clears so the last row stays crisp.
	scroll.ScrollTo(0, scroll.MaxY())
	tt.Frame()
	tt.Frame()
	end := tt.Image()
	if !whiteAt(end, x, height-2) {
		t.Errorf("end bottom pixel = %v, want uncovered content", end.RGBAAt(x, height-2))
	}
	if !near(end.RGBAAt(x, 2), ref.RGBAAt(x, 2)) {
		t.Errorf("end top pixel = %v, want backdrop %v", end.RGBAAt(x, 2), ref.RGBAAt(x, 2))
	}
	tt.ClickAt(ui.Point{X: width / 2, Y: height - 10})
	tt.Frame()
	if taps != 2 {
		t.Fatalf("click in bottom fade reached the row %d times, want 2", taps)
	}
}

// Reaching the bottom asks for the next page, and the results join the comments already loaded.
func TestNowPlayingCommentPagination(t *testing.T) {
	a := newTestApp()
	tr := qqmusic.Track{ID: 7}
	posted := make(chan func(), 2)
	a.postFn = func(fn func()) { posted <- fn }
	old := threadComments
	t.Cleanup(func() { threadComments = old })
	threadComments = func(_ string, offset, _ int) (*qqmusic.Comments, error) {
		if offset != 0 {
			return &qqmusic.Comments{Latest: []qqmusic.Comment{{ID: 31, Content: "下一页的评论"}}, Total: 31}, nil
		}
		first := make([]qqmusic.Comment, 30)
		for i := range first {
			first[i] = qqmusic.Comment{ID: int64(i + 1), Content: fmt.Sprintf("第 %d 条评论", i+1)}
		}
		return &qqmusic.Comments{Latest: first, Total: 31, More: true}, nil
	}
	apply := func() {
		t.Helper()
		select {
		case done := <-posted:
			done()
		case <-time.After(2 * time.Second):
			t.Fatal("评论分页请求未完成")
		}
	}
	tt := ui.NewTester(func() { a.commentsPane(&tr, func() float32 { return 4 }) }, 640, 420)
	apply()
	tt.Frame()
	if a.comments.loading || len(a.comments.latest) != 30 || !tt.HasText("第 1 条评论") {
		t.Fatal("the first page did not appear before scrolling")
	}
	tt.Scroll(ui.Point{X: 300, Y: 200}, 0, 10000)
	tt.Frame()
	apply()
	tt.Frame()
	if len(a.comments.latest) != 31 || a.comments.more || !tt.HasText("下一页的评论") {
		t.Fatal("the next page did not append to the current comments")
	}
}

// The app chooses Now Playing's pane before it makes the player: it
// crashed on start when the choice asked the player what played.
func TestLyricsPaneBeforePlayer(t *testing.T) {
	a := &app{settings: settings{LyricsStage: true}}
	if pane := a.lyricsPaneChosen(); pane != paneStage {
		t.Errorf("pane %d", pane)
	}
}

// 上一首 plays the song before, however far this one has played: a few
// seconds in, it went back to this one's start, and took a second click.
func TestPrevGoesBackASong(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "一", Duration: 200000}, {ID: 2, Name: "二", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.pl.Hold(30 * time.Second)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("上一首"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if id := a.pl.Current().ID; id != 2 {
		t.Errorf("playing %d, want the one before, 2", id)
	}
}

// Now Playing holds still as the quality's badge goes, while the next song
// loads, and comes back: the row of times grew with it, moving the column.
func TestNowPlayingHoldsStillWithoutBadge(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "一", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	var at []float32
	for _, st := range []*qqmusic.Stream{{Level: "lossless"}, nil} {
		a.pl.SetStream(st)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		r, ok := tt.Find("专辑封面")
		if !ok {
			t.Fatal("no cover")
		}
		at = append(at, r.Y)
	}
	if at[0] != at[1] {
		t.Errorf("the cover moved from %v to %v as the badge went", at[0], at[1])
	}
}

// ⌘ and a number choose Now Playing's tab in that position.
func TestCmdNumberChoosesTab(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "宝船", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	for _, tc := range []struct {
		key  ui.Key
		pane int
	}{
		{ui.Key4, paneWall},
		{ui.Key2, paneStage},
		{ui.Key1, paneLyrics},
		{ui.Key3, paneQueue},
		{ui.Key5, paneComments},
		{ui.Key6, paneComments},
	} {
		tt.Key(ui.Cmd, tc.key)
		tt.Frame()
		if a.npPane != tc.pane {
			t.Errorf("key %v chose pane %d, want %d", tc.key, a.npPane, tc.pane)
		}
	}
}

// Now Playing's tabs used to jump between panes and shift as the comments' count grew; they stay in place after either change.
func TestNowPlayingTabsStayPut(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "一", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.comments = commentState{track: 1, loaded: true}
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	first, ok := tt.Find("歌词")
	if !ok {
		t.Fatal("no 歌词 tab")
	}
	checkPosition := func() {
		t.Helper()
		r, ok := tt.Find("歌词")
		if !ok {
			t.Fatal("no 歌词 tab")
		}
		if r.X != first.X || r.Y != first.Y {
			t.Errorf("in pane %d, with %d comments, the 歌词 tab is at %v,%v, was at %v,%v", a.npPane, a.comments.total, r.X, r.Y, first.X, first.Y)
		}
	}
	for _, tab := range []struct {
		label string
		pane  int
	}{{"律动", paneStage}, {"播放列表", paneQueue}, {"选歌", paneWall}, {"评论", paneComments}, {"歌词", paneLyrics}} {
		if err := tt.Click(tab.label); err != nil {
			t.Fatal(err)
		}
		settle()
		if a.npPane != tab.pane {
			t.Fatalf("%s chose pane %d, want %d", tab.label, a.npPane, tab.pane)
		}
		checkPosition()
	}
	for _, pane := range []int{paneStage, paneLyrics} {
		a.npPane = pane
		a.comments.total = 0
		settle()
		a.comments.total = 12345678
		settle()
		checkPosition()
	}
}

// With NM_FRAMES set, saves Now Playing's layouts and control states to inspect alignment and media contrast in both appearances.
func TestNowPlayingFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, scene := range []struct {
		name    string
		w, h    int
		pane    int
		hover   string
		pressed bool
		dark    bool
	}{
		{name: "short", w: 860, h: 560},
		{name: "regular", w: 1200, h: 800},
		{name: "collapse-hover-light", w: 1200, h: 800, hover: "收起播放页"},
		{name: "collapse-hover-dark", w: 1200, h: 800, hover: "收起播放页", dark: true},
		{name: "collapse-pressed", w: 1200, h: 800, hover: "收起播放页", pressed: true},
		{name: "play-hover-light", w: 1200, h: 800, hover: "播放/暂停"},
		{name: "play-hover-dark", w: 1200, h: 800, hover: "播放/暂停", dark: true},
		{name: "play-pressed", w: 1200, h: 800, hover: "播放/暂停", pressed: true},
		{name: "previous-hover", w: 1200, h: 800, hover: "上一首"},
		{name: "next-hover", w: 1200, h: 800, hover: "下一首"},
		{name: "shuffle-hover", w: 1200, h: 800, hover: "随机播放"},
		{name: "shuffle-on-hover", w: 1200, h: 800, hover: "随机播放"},
		{name: "repeat-hover", w: 1200, h: 800, hover: "循环"},
		{name: "like-hover", w: 1200, h: 800, hover: "喜欢"},
		{name: "liked-hover", w: 1200, h: 800, hover: "取消喜欢"},
		{name: "more-hover", w: 1200, h: 800, hover: "更多"},
		{name: "mute-hover", w: 1200, h: 800, hover: "静音"},
		{name: "volume-hover", w: 1200, h: 800, hover: "音量"},
		{name: "tab-hover", w: 1200, h: 800, hover: "播放列表"},
		{name: "wide", w: 1920, h: 1080},
		{name: "stage", w: 1200, h: 800, pane: paneStage},
		{name: "stage-play-hover", w: 1200, h: 800, pane: paneStage, hover: "播放/暂停"},
		{name: "wall", w: 1200, h: 800, pane: paneWall},
		{name: "wall-play-hover", w: 1200, h: 800, pane: paneWall, hover: "播放/暂停"},
		{name: "queue", w: 1200, h: 800, pane: paneQueue},
		{name: "queue-dark", w: 1200, h: 800, pane: paneQueue, dark: true},
	} {
		t.Run(scene.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			tr := qqmusic.Track{ID: 1, Name: "宝船", Artists: []qqmusic.Artist{{Name: "DOUDOU"}}, Album: qqmusic.Album{PicURL: "layout-cover"}, Duration: 200000}
			tracks := []qqmusic.Track{tr}
			if scene.pane == paneQueue {
				for idx, name := range []string{"春日影", "迷星叫", "碧天伴走", "影色舞"} {
					tracks = append(tracks, qqmusic.Track{
						ID:       int64(idx + 2),
						Name:     name,
						Artists:  []qqmusic.Artist{{Name: "MyGO!!!!!"}},
						Album:    qqmusic.Album{PicURL: "layout-cover"},
						Duration: 200000,
					})
				}
			}
			a.pl.Cue(tracks)
			a.pl.SetLyrics(nil)
			a.volume = 0.72
			a.pl.SetVolume(a.volume)
			if scene.hover == "取消喜欢" {
				a.liked = map[int64]bool{tr.ID: true}
			}
			if scene.name == "shuffle-on-hover" {
				a.pl.ToggleShuffle()
			}
			a.comments = commentState{track: tr.ID, loaded: true, total: 12345678}
			a.nowPlaying, a.npPane = true, scene.pane
			art := &artwork{bmp: solidBitmap(radixSage(true, 9)), tint: radixSage(true, 9), ready: artBackdrop}
			for _, size := range []int{96, 120, 240, 600} {
				a.art.art[qqmusic.Sized(tr.Album.PicURL, size)] = art
			}
			tt := ui.NewTester(a.view, float32(scene.w), float32(scene.h))
			tt.SetDark(scene.dark)
			tt.Frame()
			tt.MoveTo(ui.Point{X: float32(scene.w) / 2, Y: float32(scene.h) / 2})
			tt.Advance(time.Second)
			tt.Frame()
			if scene.hover != "" {
				b, ok := tt.Find(scene.hover)
				if !ok {
					t.Fatalf("no %s control", scene.hover)
				}
				tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
				if scene.pressed {
					tt.Press(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}, 0)
				}
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
			}
			f, err := os.Create(filepath.Join(dir, "now-playing-"+scene.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// transitionApp opens Now Playing by clicking the player bar, as a listener does.
func transitionApp(t *testing.T, reduceMotion bool) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.npPane = paneQueue
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: reduceMotion})
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	return a, tt
}

// A toggle alone must not rebuild the underlying page. An unrelated update
// received while the page is covered can still require a rebuild on return.
func TestNowPlayingToggleRetainsUnderlyingPage(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.comments = commentState{track: 7, loaded: true}
	a.npPane = paneLyrics
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	if !tt.Checked("首页") {
		t.Fatal("home is not selected before opening Now Playing")
	}
	rev := a.viewChanges.Peek()
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	if tt.Checked("首页") {
		t.Fatal("home stayed selected while opening Now Playing")
	}
	tt.Advance(time.Second)
	if a.npT < 1 {
		t.Fatal("Now Playing did not settle open")
	}
	if got := a.viewChanges.Peek(); got != rev {
		t.Fatalf("opening refreshed the underlying view: revision %d → %d", rev, got)
	}

	before := tt.Stats()
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if a.npT > 0 || !tt.Checked("首页") {
		t.Fatal("closing did not restore the selected home page")
	}
	if got := a.viewChanges.Peek(); got != rev {
		t.Fatalf("closing refreshed the underlying view: revision %d → %d", rev, got)
	}
	if made := tt.Stats().Made - before.Made; made != 0 {
		t.Fatalf("closing created %d nodes, want 0", made)
	}
}

// Escape during opening and another bar click during closing leave the new opening usable.
func TestNowPlayingReopensDuringTransition(t *testing.T) {
	a, tt := transitionApp(t, false)
	tt.Advance(80 * time.Millisecond)
	tt.Key(0, ui.KeyEscape)
	if a.nowPlaying {
		t.Fatal("Escape did not close the opening view")
	}
	tt.Advance(60 * time.Millisecond)
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !a.nowPlaying {
		t.Fatal("the bar click did not reopen Now Playing")
	}
	if _, visible := tt.Find("打开正在播放"); visible {
		t.Fatal("the reopened view did not cover the player bar")
	}
	if err := tt.Click("收起播放页"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.nowPlaying {
		t.Fatal("the reopened view could not be closed")
	}
	if _, visible := tt.Find("打开正在播放"); !visible {
		t.Fatal("closing did not restore the player bar")
	}
}

// pullTransition drags the blank gap beside the cover, avoiding its own fling gesture.
func pullTransition(t *testing.T, dy float32, steps int, rest time.Duration) (*app, *ui.Tester, ui.Rect) {
	t.Helper()
	a, tt := transitionApp(t, false)
	tt.Advance(time.Second)
	cover, ok := tt.Find("专辑封面")
	if !ok {
		t.Fatal("Now Playing did not show its cover")
	}
	x, y := float32(450), float32(300)
	tt.Press(ui.Point{X: x, Y: y}, 0)
	for i := 1; i <= steps; i++ {
		tt.MoveTo(ui.Point{X: x, Y: y + dy*float32(i)/float32(steps)})
	}
	tt.Advance(rest)
	tt.Release(ui.Point{X: x, Y: y + dy})
	tt.Advance(time.Second)
	return a, tt, cover
}

// A long downward pull closes the page and returns input to the player bar.
func TestNowPlayingPullDownCloses(t *testing.T) {
	a, tt, _ := pullTransition(t, 320, 12, 300*time.Millisecond)
	if a.nowPlaying {
		t.Fatal("Now Playing stayed open after a long pull")
	}
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	if !a.nowPlaying {
		t.Fatal("the player bar did not receive input after the pull")
	}
}

// A short pull released at rest returns the cover to its place and keeps the page open.
func TestNowPlayingShortPullSpringsBack(t *testing.T) {
	a, tt, before := pullTransition(t, 60, 6, 300*time.Millisecond)
	if !a.nowPlaying {
		t.Fatal("a short pull closed Now Playing")
	}
	after, ok := tt.Find("专辑封面")
	if !ok || math.Abs(float64(after.X-before.X))+math.Abs(float64(after.Y-before.Y)) > 1 {
		t.Fatalf("the cover did not return to its place: before %v, after %v", before, after)
	}
	if err := tt.Click("收起播放页"); err != nil {
		t.Fatal(err)
	}
	if a.nowPlaying {
		t.Fatal("the returned page did not receive its collapse click")
	}
}

// A quick downward flick closes the page before it travels the long-pull distance.
func TestNowPlayingFlickDownCloses(t *testing.T) {
	a, tt, _ := pullTransition(t, 80, 3, 0)
	if a.nowPlaying {
		t.Fatal("Now Playing stayed open after a downward flick")
	}
	if _, visible := tt.Find("打开正在播放"); !visible {
		t.Fatal("the flick did not restore the player bar")
	}
}

// Closing used to hide both covers in the landing frame; the bar must stay covered by artwork throughout the handoff.
func TestNowPlayingClosingCoverDoesNotBlink(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tr := qqmusic.Track{ID: 7, Name: "宝船", Album: qqmusic.Album{PicURL: "transition-cover"}, Duration: 200000}
	art := &artwork{bmp: solidBitmap(radixAmber(false, 9)), tint: radixAmber(false, 9), ready: artBackdrop}
	for _, size := range []int{120, 600} {
		a.art.art[qqmusic.Sized(tr.Album.PicURL, size)] = art
	}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(nil)
	a.npPane = paneQueue
	tt := ui.NewTester(a.view, 1200, 800)
	bar, ok := tt.Find("打开正在播放")
	if !ok {
		t.Fatal("the bar did not show its track")
	}
	x, y := bar.X+24, bar.Y+bar.H/2
	saveTransitionFrame(t, tt, "bar")
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	saveTransitionFrame(t, tt, "open")
	tt.Key(0, ui.KeyEscape)
	for ms := range 1000 {
		tt.Advance(time.Millisecond)
		if a.npT > 0.05 {
			continue // The moving cover has not reached the bar yet.
		}
		img := tt.Image()
		scale := float32(img.Bounds().Dx()) / 1200
		r, g, b, _ := img.At(int(x*scale), int(y*scale)).RGBA()
		if max(r, g, b)-min(r, g, b) < 0x2000 {
			saveTransitionFrame(t, tt, "missing-cover")
			t.Fatalf("at %d ms after closing, the bar's cover was missing at (%v,%v): t=%v, from=%v, pixel=%x/%x/%x", ms+1, x, y, a.npT, a.npFrom, r, g, b)
		}
	}
}

// Reduced motion keeps opening and closing operable while the view fades in place.
func TestNowPlayingReducedMotionInput(t *testing.T) {
	a, tt := transitionApp(t, true)
	tt.Advance(time.Second)
	if !a.nowPlaying {
		t.Fatal("the bar did not open Now Playing with reduced motion")
	}
	if err := tt.Click("收起播放页"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(80 * time.Millisecond)
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !a.nowPlaying {
		t.Fatal("the fading view blocked the bar's reopen click")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if a.nowPlaying {
		t.Fatal("Escape did not close Now Playing with reduced motion")
	}
}

// With NM_FRAMES set, saves the actual bar-to-page transition to inspect its cover and clipping.
func TestNowPlayingTransitionFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, scene := range []struct {
		name string
		pane int
		w, h int
	}{
		{"queue", paneQueue, 1200, 800},
		{"stage", paneStage, 1200, 800},
		{"wall", paneWall, 1200, 800},
		{"short", paneQueue, 860, 560},
	} {
		t.Run(scene.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			tr := qqmusic.Track{ID: 7, Name: "宝船", Album: qqmusic.Album{PicURL: "transition-frames"}, Duration: 200000}
			art := &artwork{bmp: solidBitmap(radixAmber(false, 9)), tint: radixAmber(false, 9), ready: artBackdrop}
			for _, size := range []int{120, 600} {
				a.art.art[qqmusic.Sized(tr.Album.PicURL, size)] = art
			}
			a.pl.Cue([]qqmusic.Track{tr})
			a.pl.SetLyrics(nil)
			a.npPane = scene.pane
			tt := ui.NewTester(a.view, float32(scene.w), float32(scene.h))
			if err := tt.Click("打开正在播放"); err != nil {
				t.Fatal(err)
			}
			for i, advance := range []time.Duration{80 * time.Millisecond, 100 * time.Millisecond, time.Second} {
				tt.Advance(advance)
				saveTransitionFrame(t, tt, scene.name+"-"+[]string{"opening-80ms", "opening-180ms", "opened"}[i])
			}
			tt.Key(0, ui.KeyEscape)
			for i, advance := range []time.Duration{80 * time.Millisecond, 100 * time.Millisecond, time.Second} {
				tt.Advance(advance)
				saveTransitionFrame(t, tt, scene.name+"-"+[]string{"closing-80ms", "closing-180ms", "closed"}[i])
			}
		})
	}
}

func saveTransitionFrame(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, "transition-"+name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// Now Playing keeps its clock updating after it covers the player bar,
// without input or notifications from the player.
func TestNowPlayingTimesWithoutInput(t *testing.T) {
	for name, pane := range map[string]int{"lyrics": paneLyrics, "queue": paneQueue, "stage": paneStage, "wall": paneWall} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.settings.setProgressEffect(progressStandard)
			a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "测试歌曲", Duration: 200000}})
			a.pl.SetLyrics(nil)
			out := audio.NewPlayer(&silence{})
			defer out.Close()
			out.Seek(10 * time.Second)
			a.pl.Attach(out)
			a.nowPlaying, a.npPane = true, pane
			tt := ui.NewTester(a.view, 1200, 800)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Advance(2 * time.Second)
			_, barVisible := tt.Find("打开正在播放")
			if !a.npOpen || barVisible {
				t.Fatal("Now Playing did not cover the page")
			}
			for _, sec := range []int{11, 12, 13} {
				// Move only the audio clock, as playback does; do not force a
				// build through pl.Seek, pointer input, or Tester.Frame.
				out.Seek(time.Duration(sec) * time.Second)
				tt.Advance(1100 * time.Millisecond)
				elapsed := clock(time.Duration(sec) * time.Second)
				if pane == paneStage {
					elapsed += " / " + clock(200*time.Second)
				}
				if !tt.HasText(elapsed) {
					t.Fatalf("elapsed time did not update at %ds", sec)
				}
				if pane != paneStage && !tt.HasText("-"+clock(time.Duration(200-sec)*time.Second)) {
					t.Fatalf("remaining time did not update at %ds", sec)
				}
			}
		})
	}
}

// silence is a song of silence, to play without a stream.
type silence struct{ pos int64 }

func (s *silence) SampleRate() int           { return 48000 }
func (s *silence) Channels() int             { return 2 }
func (s *silence) Len() int64                { return 48000 * 200 }
func (s *silence) SetPosition(f int64) error { s.pos = f; return nil }
func (s *silence) Read(buf []float32) (int, error) {
	clear(buf)
	s.pos += int64(len(buf) / 2)
	return len(buf), nil
}

// Space pauses right after a click opened Now Playing: the button clicked
// has the focus then, and would take Space as another click.
func TestSpaceAfterOpeningNowPlaying(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tr := qqmusic.Track{ID: 7, Name: "宝船", Artists: []qqmusic.Artist{{Name: "DOUDOU"}}, Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(nil)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()

	tt := ui.NewTester(a.view, 1200, 800)
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !a.nowPlaying {
		t.Fatal("now playing did not open")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.pl.Playing() {
		t.Error("Space did not pause")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.pl.Playing() {
		t.Error("Space did not play again")
	}
}

// Now Playing places its single-row header controls clear of platform window
// buttons across lyrics and stage panes.
func TestNowPlayingHeaderLayoutWithTitleBar(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.comments = commentState{track: 7, loaded: true, total: 15000}
	a.nowPlaying, a.npPane = true, paneLyrics

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	tt.Frame()

	collapse, ok := tt.Find("收起播放页")
	if !ok {
		t.Fatal("missing collapse button")
	}
	lyricsTab, ok := tt.Find("歌词")
	if !ok {
		t.Fatal("missing 歌词 tab")
	}
	commentsTab, ok := tt.Find("评论 1.5万")
	if !ok {
		t.Fatal("missing comments tab")
	}
	sizeBtn, ok := tt.Find("歌词字号")
	if !ok {
		t.Fatal("missing 歌词字号 button")
	}
	if collapse.X+collapse.W > lyricsTab.X {
		t.Fatalf("collapse button %+v overlaps tabs starting at %+v", collapse, lyricsTab)
	}
	if sizeBtn.X <= commentsTab.X+commentsTab.W {
		t.Fatalf("Aa button %+v is not to the right of comments tab %+v", sizeBtn, commentsTab)
	}
	if sizeBtn.X+sizeBtn.W > 1200-138 {
		t.Fatalf("Aa button %+v overlaps Windows caption buttons", sizeBtn)
	}

	a.choosePane(paneStage)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	stageBtn, ok := tt.Find("律动效果")
	if !ok {
		t.Fatal("missing 律动效果 button")
	}
	if stageBtn.X <= commentsTab.X+commentsTab.W {
		t.Fatalf("stage button %+v is not to the right of comments tab %+v", stageBtn, commentsTab)
	}
	if stageBtn.X+stageBtn.W > 1200-138 {
		t.Fatalf("stage button %+v overlaps Windows caption buttons", stageBtn)
	}
}
