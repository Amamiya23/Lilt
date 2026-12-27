package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Scroll hover wakes once under a stationary pointer and stays idle after it settles or when scrolling off-pointer.
func TestQuietHoverFrameBudget(t *testing.T) {
	state := ui.NewScrollState()
	var allowed func() bool
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			scroll := ui.ScrollView().Style(style.Width(200), style.Height(150)).TrackScroll(state)
			allowed = scrollHoverAllowed(scroll, state.Y)
			scroll.Children(func() { ui.Box().Style(style.Height(500)) })
		})
	}, 300, 240)

	tt.MoveTo(ui.Point{X: 40, Y: 40})
	tt.Scroll(ui.Point{X: 40, Y: 40}, 0, 80)
	if allowed() {
		t.Fatal("hover remained enabled during scrolling")
	}
	tt.Advance(2 * scrollHoverQuiet)
	if !allowed() || tt.FrameRequested() {
		t.Fatal("hover did not return to idle after scrolling")
	}

	tt.MoveTo(ui.Point{X: 240, Y: 200})
	state.ScrollTo(0, 100)
	tt.Frame()
	tt.Advance(2 * scrollHoverQuiet)
	if tt.FrameRequested() {
		t.Fatal("scrolling off-pointer scheduled another frame")
	}
}

// The turning daily record used to stay cached because only its backdrop requested frames.
func TestDailyRecordFrameBudget(t *testing.T) {
	a := newTestApp()
	a.dailySpin.speed = 1
	songs := []qqmusic.Track{{ID: 7}}
	tt := ui.NewTester(func() {
		a.dailyStack(songs, func() bool { return false }, ui.NewAnimated(1, ui.Animation{}))
	}, float32(stackWidth), float32(sleeveSize))
	tt.Frame()
	tt.Advance(time.Second)
	if _, scheduled := tt.NextTimer(); !tt.FrameRequested() && !scheduled {
		t.Fatal("turning record does not request its own animation frames")
	}
	a.dailySpin.speed = 0
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	if _, scheduled := tt.NextTimer(); tt.FrameRequested() || scheduled {
		t.Fatal("stopped record keeps requesting animation frames")
	}
}

// The daily card settles to zero idle frames in both light and dark modes.
func TestDailyCardFrameBudget(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	makeGradientImg := func(c1, c2 color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, backdropBlurSize, backdropBlurSize))
		for y := range backdropBlurSize {
			for x := range backdropBlurSize {
				fx := float64(x) / float64(backdropBlurSize-1)
				fy := float64(y) / float64(backdropBlurSize-1)
				k := 0.5*fx + 0.5*fy
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c1.R)*(1-k) + float64(c2.R)*k),
					G: uint8(float64(c1.G)*(1-k) + float64(c2.G)*k),
					B: uint8(float64(c1.B)*(1-k) + float64(c2.B)*k),
					A: 255,
				})
			}
		}
		return img
	}
	tracks := []qqmusic.Track{
		{ID: 101, Name: "晴天", Artists: []qqmusic.Artist{{Name: "周杰伦"}}, Album: qqmusic.Album{Name: "叶惠美", PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000daily0.jpg"}},
		{ID: 102, Name: "春日影", Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Album: qqmusic.Album{Name: "迷星叫", PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000daily1.jpg"}},
		{ID: 103, Name: "夏夜", Artists: []qqmusic.Artist{{Name: "落日飞车"}}, Album: qqmusic.Album{Name: "JINJI KIKKO", PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000daily2.jpg"}},
	}
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
			a.daily = tracks
			a.featured = []qqmusic.Playlist{{ID: 1, Name: "精选歌单"}}
			a.charts = []qqmusic.Playlist{{ID: 2, Name: "飙升榜"}}

			now := time.Unix(1700000000, 0)
			a.art.now = func() time.Time { return now }
			cover0 := makeGradientImg(color.RGBA{36, 118, 168, 255}, color.RGBA{222, 110, 86, 255})
			cover1 := makeGradientImg(color.RGBA{196, 82, 134, 255}, color.RGBA{92, 64, 158, 255})
			cover2 := makeGradientImg(color.RGBA{228, 168, 72, 255}, color.RGBA{56, 138, 108, 255})
			a.art.add(qqmusic.Sized(tracks[0].Album.PicURL, 600), &artwork{
				bmp:      ui.NewBitmap(cover0),
				backdrop: ui.NewBitmap(cover0),
				tint:     style.RGB(44, 132, 186),
				ready:    artBackdrop,
			})
			a.art.add(qqmusic.Sized(tracks[0].Album.PicURL, 400), &artwork{bmp: ui.NewBitmap(cover0)})
			a.art.add(qqmusic.Sized(tracks[0].Album.PicURL, 120), &artwork{bmp: ui.NewBitmap(cover0)})
			a.art.add(qqmusic.Sized(tracks[1].Album.PicURL, 240), &artwork{
				bmp:   ui.NewBitmap(cover1),
				tint:  style.RGB(196, 82, 134),
				ready: artTint,
			})
			a.art.add(qqmusic.Sized(tracks[2].Album.PicURL, 240), &artwork{
				bmp:   ui.NewBitmap(cover2),
				tint:  style.RGB(228, 168, 72),
				ready: artTint,
			})

			tt := ui.NewTester(a.view, 1380, 800)
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			tt.Advance(time.Second)
			if tt.FrameRequested() {
				t.Fatalf("daily card (%s) keeps requesting frames while idle", mode)
			}
			if dir != "" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, "daily-"+mode+".png"))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, tt.Image())
				closeErr := f.Close()
				if err != nil {
					t.Fatal(err)
				}
				if closeErr != nil {
					t.Fatal(closeErr)
				}
			}
		})
	}
}

// Hovering a paused player control stops requesting frames once its feedback settles.
func TestPlayerBarHoverFrameBudget(t *testing.T) {
	for _, label := range []string{"打开正在播放", "上一首", "播放/暂停", "播放列表", "音量"} {
		t.Run(label, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "春日影", Duration: 200000}})
			a.pl.Seek(30 * time.Second)
			tt := ui.NewTester(a.view, 1180, 700)
			tt.Frame()
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("cannot hover %s", label)
			}
			tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Advance(time.Second)
			tt.Frame()
			tt.Advance(time.Second)
			if tt.FrameRequested() {
				t.Fatal("settled player hover keeps requesting frames")
			}
		})
	}
}

// The paused floating queue stops requesting frames after opening and hovering.
func TestPlayerQueuePopoverFrameBudget(t *testing.T) {
	a := queuePopupApp(30)
	tt := ui.NewTester(a.view, 1180, 700)
	if err := tt.Click("播放列表"); err != nil {
		t.Fatal(err)
	}
	r, ok := tt.Find(a.pl.Queue()[2].Name)
	if !ok {
		t.Fatal("cannot hover a queue entry")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("the idle floating queue keeps requesting frames")
	}
}

// Loaded recommendation shelves and their details do not animate while idle.
func TestSongShelfFrameBudget(t *testing.T) {
	for _, detail := range []bool{false, true} {
		a := songShelfApp()
		if detail {
			a.open(route{page: pageSongShelf, shelf: &a.songShelves.shelves[0]})
		}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if !detail {
			if err := tt.Click("下一组歌曲：" + a.songShelves.shelves[0].Title); err != nil {
				t.Fatal(err)
			}
		}
		tt.Advance(time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Errorf("recommendation detail=%t keeps requesting idle frames", detail)
		}
	}
}

// Loaded purchases ask for no frames while their songs and albums are idle.
func TestPurchasedFrameBudget(t *testing.T) {
	for _, tab := range []int{purchasedSongs, purchasedAlbums} {
		a := purchasedApp()
		a.switchRoot(route{page: pagePurchased, tab: tab})
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Advance(time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Errorf("purchase tab %d asks for frames while idle", tab)
		}
	}
}

// playingApp is an app playing a track with lyrics, at a position the test
// sets with pl.Seek, and the number of times its view was built.
func playingApp() (*app, *ui.Tester, *int) {
	a := newTestApp()
	a.settings = defaultSettings()
	tr := qqmusic.Track{ID: 7, Name: "宝船", Artists: []qqmusic.Artist{{Name: "DOUDOU"}}, Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	// A line every 10 seconds, sung over the first 5 of them.
	var lrc string
	for i := range 12 {
		lrc += "[0" + string(rune('0'+i*10/60)) + ":" + string(rune('0'+i*10%60/10)) + "0.00]一二三四五六\n"
	}
	lines := lyrics.Build(lrc, "", "")
	for i := range lines {
		l := &lines[i]
		l.End = l.At + 5*time.Second
		l.Words = lyrics.SpreadWords(l.Text, l.At, l.End)
	}
	a.pl.SetLyrics(lines)
	a.pl.Hold(0)
	builds := 0
	tt := ui.NewTester(func() { builds++; a.view() }, 1200, 800)
	return a, tt, &builds
}

// framesAt counts the frames the view asks for over a second, at 60 a
// second, with playback held at pos.
func framesAt(a *app, tt *ui.Tester, pos time.Duration) int {
	a.pl.Seek(pos)
	a.refreshView()
	tt.Advance(time.Second)
	before := tt.Stats().Frames
	tt.Advance(time.Second)
	return tt.Stats().Frames - before
}

// Seeks and player callbacks used to remount the home catalog and discard keyboard focus.
func TestHomePlaybackKeepsCatalog(t *testing.T) {
	a := songShelfApp()
	a.pl.Cue(a.daily)
	a.sessionDue = true
	a.pl.Changed = a.playerChanged
	a.postFn = func(fn func()) { fn() }
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Advance(time.Second)
	shelf := &a.songShelves.shelves[0]
	next := "下一组歌曲：" + shelf.Title
	if err := tt.Focus(next); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	before := tt.Stats()
	a.pl.Seek(42 * time.Second)
	tt.Frame()
	a.postPlayback(func() { a.pl.Seek(43 * time.Second) })
	tt.Frame()
	if !tt.HasExactText(clock(43*time.Second)) || !tt.Focused(next) {
		t.Fatal("playback update failed to advance the clock while keeping shelf focus")
	}
	if made := tt.Stats().Made - before.Made; made > 10 {
		t.Fatalf("two seeks created %d nodes on the home page", made)
	}
}

// Measure one seek and the following home frame with populated recommendation shelves.
func BenchmarkHomePlaybackSeek(b *testing.B) {
	a := songShelfApp()
	a.pl.Cue(a.daily)
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		a.pl.Seek(time.Duration(i%180) * time.Second)
		tt.Frame()
	}
}

// Now Playing asks for frames only as fast as what it shows changes. The
// Tester runs timers as it settles a frame, so this counts only what does
// not change for a while: a frame log of the app (MYGO_FRAME_STATS) measures
// the rest.
func TestNowPlayingFrameBudget(t *testing.T) {
	a, tt, _ := playingApp()
	if n := framesAt(a, tt, 12*time.Second); n > 3 {
		t.Errorf("a page under the player: %d frames a second", n)
	}
	// Its rows still, the wall asks for no more than the lyrics beside it
	// do: it moves only as it is moved.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.nowPlaying, a.npPane = true, paneLyrics
	lyricsFrames := framesAt(a, tt, 12*time.Second)
	a.npPane = paneWall
	if n := framesAt(a, tt, 12*time.Second); n > lyricsFrames+3 {
		t.Errorf("the wall, still: %d frames a second, the lyrics %d", n, lyricsFrames)
	}
	tt.SetPreferences(ui.Preferences{})
	a.npPane = paneStage
	a.settings.StageSparks = true
	for _, s := range stageStyles {
		a.settings.StageStyle = s.id
		if n := framesAt(a, tt, 18*time.Second); n > 12 {
			t.Errorf("the stage between lines, in %s: %d frames a second", s.label, n)
		}
	}
}

// Opening and closing the cover card must stop requesting animation frames once it settles.
func TestNowPlayingTransitionFrameBudget(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
	a.pl.SetLyrics(nil)
	a.npPane = paneQueue
	tt := ui.NewTester(a.view, 1200, 800)
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	// Commit the open pose before settling the paused cover's breathing pose.
	tt.Advance(time.Second)
	tt.Frame()
	if n := framesAt(a, tt, 12*time.Second); n > 3 {
		t.Errorf("the open card at rest: %d frames a second", n)
	}
	tt.Key(0, ui.KeyEscape)
	if n := framesAt(a, tt, 12*time.Second); n > 3 {
		t.Errorf("the closed card at rest: %d frames a second", n)
	}
}

// Expanding Now Playing defers comment fetches until settled, delivers comment results
// via commentsChanges without bumping viewRevision, and prevents mid-expand background
// view refreshes from rebuilding the covered home page until Now Playing closes.
func TestNowPlayingExpandDefersCommentsAndBlocksHomeRebuild(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	for i := range 8 {
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(200 + i), Name: "初始歌单"})
	}
	tr := qqmusic.Track{ID: 77, Name: "宝船", Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]第一句\n[00:05.00]第二句", "", ""))
	a.npPane = paneLyrics

	var commentCalls atomic.Int32
	posted := make(chan func(), 4)
	a.postFn = func(fn func()) { posted <- fn }
	old := threadComments
	t.Cleanup(func() { threadComments = old })
	threadComments = func(_ string, _, _ int) (*qqmusic.Comments, error) {
		commentCalls.Add(1)
		return &qqmusic.Comments{
			Latest: []qqmusic.Comment{{ID: 1, Content: "好听"}},
			Total:  15000,
		}, nil
	}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	beforeUntracked := len(tt.Untracked())
	beforeOwned := len(tt.OwnedWrites())
	beforeStatic := len(tt.StaticEffects())
	viewRev := a.viewChanges.Peek()
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	// Step into the middle of expansion (0 < npT < 1).
	for range 6 {
		tt.Frame()
	}
	if a.npT <= 0 || a.npT >= 1 {
		t.Fatalf("expected mid-expand progress in (0, 1), got %v", a.npT)
	}
	if got := commentCalls.Load(); got != 0 {
		t.Fatalf("commentsFor triggered %d fetch(es) before expand settled (npT=%v)", got, a.npT)
	}
	if got := a.viewChanges.Peek(); got != viewRev {
		t.Fatalf("opening bumped viewRevision from %d to %d", viewRev, got)
	}

	// Simulate an unrelated background refresh arriving mid-expand: the covered home page must not rebuild mid-transition.
	a.featured[0].Name = "后台更新歌单"
	beforeRefresh := tt.Stats()
	a.refreshView()
	tt.Frame()
	afterRefresh := tt.Stats()
	if shaped := afterRefresh.Shaped - beforeRefresh.Shaped; shaped > 10 {
		t.Fatalf("mid-expand refreshView rebuilt the covered home page (%d shaped texts, want <= 10)", shaped)
	}
	if made := afterRefresh.Made - beforeRefresh.Made; made > 20 {
		t.Fatalf("mid-expand refreshView recreated %d nodes on the covered page (want <= 20)", made)
	}

	// Once settled open, commentsFor fires and its completion updates the tab without bumping viewRevision.
	tt.Advance(time.Second)
	tt.Frame()
	if a.npT < 1 {
		t.Fatalf("Now Playing did not settle open: t=%v", a.npT)
	}
	select {
	case done := <-posted:
		viewRevBeforeComment := a.viewChanges.Peek()
		done()
		if got := a.viewChanges.Peek(); got != viewRevBeforeComment {
			t.Fatalf("comment load completion bumped viewRevision from %d to %d", viewRevBeforeComment, got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deferred commentsFor did not fire after Now Playing settled")
	}
	if got := commentCalls.Load(); got != 1 {
		t.Fatalf("expected 1 comment fetch after settle, got %d", got)
	}
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("评论 1.5万") {
		t.Fatalf("comments tab did not update via commentsChanges: %v", tt.Texts())
	}

	// Closing Now Playing reveals the home page update that arrived mid-expand.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("后台更新歌单") {
		t.Fatalf("deferred home page refresh did not catch up after closing Now Playing")
	}
	if got := tt.Untracked()[beforeUntracked:]; len(got) > 0 {
		t.Fatalf("untracked reactive reads during expand/close: %v", got)
	}
	if got := tt.OwnedWrites()[beforeOwned:]; len(got) > 0 {
		t.Fatalf("owned writes during expand/close: %v", got)
	}
	if got := tt.StaticEffects()[beforeStatic:]; len(got) > 0 {
		t.Fatalf("static effects during expand/close: %v", got)
	}
}

// Pulling down an open Now Playing card reveals pending home page updates immediately
// without triggering per-frame rebuilds while dragging further.
func TestNowPlayingPullDownRevealsUpdatedHomePage(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	for i := range 8 {
		a.featured = append(a.featured, qqmusic.Playlist{ID: int64(200 + i), Name: "旧歌单名称"})
	}
	tr := qqmusic.Track{ID: 77, Name: "宝船", Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]第一句\n[00:05.00]第二句", "", ""))
	a.comments = commentState{track: tr.ID, loaded: true}
	a.npPane = paneLyrics

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	beforeUntracked := len(tt.Untracked())
	beforeOwned := len(tt.OwnedWrites())
	beforeStatic := len(tt.StaticEffects())

	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.npT < 1 {
		t.Fatalf("Now Playing did not settle open: t=%v", a.npT)
	}

	// Update home page while fully covered; it stays paused until exposed.
	a.featured[0].Name = "下拉露出新歌单"
	a.refreshView()
	tt.Frame()
	if tt.HasText("下拉露出新歌单") {
		t.Fatal("covered home page rebuilt before being exposed")
	}

	// Pull down 300px without releasing: exposed home page must catch up immediately.
	tt.Press(ui.Point{X: 450, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 450, Y: 400})
	tt.Frame()
	if !a.nowPlaying || a.npShift <= 0 {
		t.Fatalf("expected active downward pull, nowPlaying=%v shift=%v", a.nowPlaying, a.npShift)
	}
	if !tt.HasText("下拉露出新歌单") {
		t.Fatal("pulling Now Playing down exposed stale home page content")
	}

	// Further drag frames must not rebuild the underlying page per frame.
	beforeDrag := tt.Stats()
	for _, y := range []float32{420, 440, 460} {
		tt.MoveTo(ui.Point{X: 450, Y: y})
		tt.Frame()
	}
	afterDrag := tt.Stats()
	if made := afterDrag.Made - beforeDrag.Made; made != 0 {
		t.Fatalf("continuing pull drag recreated %d nodes, want 0", made)
	}
	if shaped := afterDrag.Shaped - beforeDrag.Shaped; shaped != 0 {
		t.Fatalf("continuing pull drag reshaped %d texts, want 0", shaped)
	}

	tt.Release(ui.Point{X: 450, Y: 460})
	tt.Advance(time.Second)
	tt.Frame()

	if got := tt.Untracked()[beforeUntracked:]; len(got) > 0 {
		t.Fatalf("untracked reactive reads during pull-down: %v", got)
	}
	if got := tt.OwnedWrites()[beforeOwned:]; len(got) > 0 {
		t.Fatalf("owned writes during pull-down: %v", got)
	}
	if got := tt.StaticEffects()[beforeStatic:]; len(got) > 0 {
		t.Fatalf("static effects during pull-down: %v", got)
	}
}

// Switching tracks before an in-flight comment request finishes invalidates the stale
// response immediately on expand while still deferring the new track's fetch until settled.
func TestNowPlayingExpandDiscardsStaleTrackComments(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	trackA := qqmusic.Track{ID: 101, Name: "歌曲A", Duration: 200000}
	trackB := qqmusic.Track{ID: 202, Name: "歌曲B", Duration: 200000}
	a.pl.Cue([]qqmusic.Track{trackA, trackB})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]第一句", "", ""))
	a.npPane = paneLyrics

	startedA := make(chan struct{}, 1)
	releaseA := make(chan struct{})
	var callsB atomic.Int32
	posted := make(chan func(), 4)
	a.postFn = func(fn func()) { posted <- fn }
	old := threadComments
	t.Cleanup(func() { threadComments = old })
	threadComments = func(thread string, _, _ int) (*qqmusic.Comments, error) {
		switch thread {
		case "101":
			select {
			case startedA <- struct{}{}:
			default:
			}
			<-releaseA
			return &qqmusic.Comments{
				Latest: []qqmusic.Comment{{ID: 1, Content: "A 的评论"}},
				Total:  12000,
			}, nil
		case "202":
			callsB.Add(1)
			return &qqmusic.Comments{
				Latest: []qqmusic.Comment{{ID: 2, Content: "B 的评论"}},
				Total:  3400,
			}, nil
		default:
			return &qqmusic.Comments{}, nil
		}
	}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	beforeUntracked := len(tt.Untracked())
	beforeOwned := len(tt.OwnedWrites())
	beforeStatic := len(tt.StaticEffects())

	// Open track A until its comment request is in flight, then close before A responds.
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	select {
	case <-startedA:
	case <-time.After(2 * time.Second):
		t.Fatal("track A comment request did not start")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	tt.Frame()

	// Switch to track B and expand part-way (around 60%-75%).
	a.pl.Next()
	a.refreshView()
	tt.Frame()
	if a.pl.Current() == nil || a.pl.Current().ID != trackB.ID {
		t.Fatalf("did not switch to track B, current=%+v", a.pl.Current())
	}
	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		tt.Frame()
		if a.npT >= 0.55 {
			break
		}
	}
	if a.npT <= 0 || a.npT >= 1 {
		t.Fatalf("expected mid-expand progress in (0, 1), got %v", a.npT)
	}
	if got := callsB.Load(); got != 0 {
		t.Fatalf("track B comment fetch fired before expand settled: %d", got)
	}

	// Let track A's in-flight request finish mid-expand of track B: it must be discarded.
	commentsRevBefore := uint64(0)
	if a.commentsChanges != nil {
		commentsRevBefore = a.commentsChanges.Peek()
	}
	close(releaseA)
	select {
	case done := <-posted:
		done()
	case <-time.After(2 * time.Second):
		t.Fatal("stale track A callback did not post")
	}
	if a.commentsChanges != nil && a.commentsChanges.Peek() != commentsRevBefore {
		t.Fatalf("discarded track A response bumped commentsChanges from %d to %d", commentsRevBefore, a.commentsChanges.Peek())
	}
	if a.comments.track != trackB.ID || a.comments.loaded {
		t.Fatalf("stale track A response overwrote track B comments: %+v", a.comments)
	}
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Frame()
	if tt.HasText("评论 1.2万") {
		t.Fatalf("track B tab showed stale track A comment count: %v", tt.Texts())
	}

	// Once expand settles, track B's deferred fetch runs and updates the tab.
	tt.Advance(time.Second)
	tt.Frame()
	if a.npT < 1 {
		t.Fatalf("Now Playing did not settle open: t=%v", a.npT)
	}
	select {
	case done := <-posted:
		done()
	case <-time.After(2 * time.Second):
		t.Fatal("deferred track B comment fetch did not fire after settle")
	}
	if got := callsB.Load(); got != 1 {
		t.Fatalf("expected 1 comment fetch for track B after settle, got %d", got)
	}
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("评论 3400") {
		t.Fatalf("track B comments tab did not update after settle: %v", tt.Texts())
	}

	if got := tt.Untracked()[beforeUntracked:]; len(got) > 0 {
		t.Fatalf("untracked reactive reads during stale-comment test: %v", got)
	}
	if got := tt.OwnedWrites()[beforeOwned:]; len(got) > 0 {
		t.Fatalf("owned writes during stale-comment test: %v", got)
	}
	if got := tt.StaticEffects()[beforeStatic:]; len(got) > 0 {
		t.Fatalf("static effects during stale-comment test: %v", got)
	}
}

// Resizing the window mid-expand updates the still-visible underlying page immediately,
// while resizing after Now Playing has settled keeps the hidden page paused until revealed.
func TestNowPlayingExpandResizeRelayoutsVisiblePage(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	playing := qqmusic.Track{ID: 77, Name: "宝船", Duration: 200000}
	rowTrack := qqmusic.Track{
		ID:       78,
		Name:     "歌单曲目",
		Album:    qqmusic.Album{ID: 88, Name: "宽屏专属专辑"},
		Duration: 200000,
	}
	a.playlists[42] = &qqmusic.Playlist{ID: 42, Name: "测试歌单", Tracks: []qqmusic.Track{rowTrack}}
	a.route = route{page: pagePlaylist, id: 42}
	a.pl.Cue([]qqmusic.Track{playing})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]第一句", "", ""))
	a.comments = commentState{track: playing.ID, loaded: true}
	a.npPane = paneLyrics

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("宽屏专属专辑") {
		t.Fatal("wide playlist did not show album column at 1200px")
	}

	beforeUntracked := len(tt.Untracked())
	beforeOwned := len(tt.OwnedWrites())
	beforeStatic := len(tt.StaticEffects())

	if err := tt.Click("打开正在播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.npT <= 0 || a.npT >= 1 {
		t.Fatalf("expected early expand progress in (0, 1), got %v", a.npT)
	}

	// Narrowing mid-expand must immediately hide the wide-only album column on the visible page.
	tt.Resize(900, 800)
	tt.Frame()
	if a.npT >= 1 {
		t.Fatalf("Now Playing settled before resize check: t=%v", a.npT)
	}
	if tt.HasText("宽屏专属专辑") {
		t.Fatal("mid-expand resize left stale wide album column on the visible playlist page")
	}

	// Once settled open (underlying row Hidden), resizing back to wide stays paused until closed.
	tt.Advance(time.Second)
	tt.Frame()
	if a.npT < 1 {
		t.Fatalf("Now Playing did not settle open: t=%v", a.npT)
	}
	tt.Resize(1200, 800)
	tt.Frame()

	// Closing Now Playing catches up the deferred 1200px resize (rebuilding the underlying
	// page now that it is visible again) and reveals the wide album column.
	beforeClose := tt.Stats()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	afterClose := tt.Stats()
	if made := afterClose.Made - beforeClose.Made; made == 0 {
		t.Fatal("settled resize rebuilt the hidden playlist eagerly instead of deferring until close")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("宽屏专属专辑") {
		t.Fatal("wide album column did not catch up after closing Now Playing")
	}

	if got := tt.Untracked()[beforeUntracked:]; len(got) > 0 {
		t.Fatalf("untracked reactive reads during resize test: %v", got)
	}
	if got := tt.OwnedWrites()[beforeOwned:]; len(got) > 0 {
		t.Fatalf("owned writes during resize test: %v", got)
	}
	if got := tt.StaticEffects()[beforeStatic:]; len(got) > 0 {
		t.Fatalf("static effects during resize test: %v", got)
	}
}

// Word-timed bilingual lyrics rendered with ui.Spans avoid creating per-word child nodes
// on expand mount and repaint word progress and line switches without layout or reshaping.
func TestLyricsSpansMountAndTickBudget(t *testing.T) {
	makeLines := func() []lyrics.Line {
		lines := make([]lyrics.Line, 60)
		for i := range lines {
			at := time.Duration(i*3) * time.Second
			end := at + 2500*time.Millisecond
			text := "記憶の付箋が剥がれ落ちないよ"
			words := lyrics.SpreadWords(text, at, end)
			if i == 30 {
				// Simulate YRC where trimmed line text differs by surrounding space from joined words.
				words[0].Text = " " + words[0].Text
			}
			lines[i] = lyrics.Line{
				At:          at,
				End:         end,
				Text:        text,
				Translation: "记忆的便签也怎么都剥落不掉啊",
				Timed:       true,
				Words:       words,
			}
		}
		return lines
	}

	t.Run("expand_mount_nodes", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		tr := qqmusic.Track{ID: 7, Name: "クラッシュバック", Duration: 200000}
		a.pl.Cue([]qqmusic.Track{tr})
		a.pl.SetLyrics(makeLines())
		a.pl.Hold(90 * time.Second)
		a.comments = commentState{track: tr.ID, loaded: true}
		a.npPane = paneLyrics

		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()

		before := tt.Stats()
		beforeUntracked := len(tt.Untracked())
		beforeOwned := len(tt.OwnedWrites())
		beforeStatic := len(tt.StaticEffects())
		if err := tt.Click("打开正在播放"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		after := tt.Stats()
		made := after.Made - before.Made
		t.Logf("60-line bilingual word-timed expand mount: Made=%d", made)
		if made > 450 {
			t.Fatalf("expanding 60-line bilingual word-timed lyrics mounted %d nodes, want <= 450", made)
		}
		if got := tt.Untracked()[beforeUntracked:]; len(got) > 0 {
			t.Fatalf("untracked reactive reads on expand mount: %v", got)
		}
		if got := tt.OwnedWrites()[beforeOwned:]; len(got) > 0 {
			t.Fatalf("owned writes on expand mount: %v", got)
		}
		if got := tt.StaticEffects()[beforeStatic:]; len(got) > 0 {
			t.Fatalf("static effects on expand mount: %v", got)
		}
	})

	t.Run("word_ticks_zero_relayout", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		tr := qqmusic.Track{ID: 7, Name: "クラッシュバック", Duration: 200000}
		a.pl.Cue([]qqmusic.Track{tr})
		a.pl.SetLyrics(makeLines())
		a.pl.Hold(90*time.Second + 100*time.Millisecond)
		a.comments = commentState{track: tr.ID, loaded: true}

		tt := ui.NewTester(func() {
			ui.Column().Style(style.Width(600), style.Height(700)).Children(func() {
				a.lyricsPane(a.pl.Current(), 700)
			})
		}, 600, 700)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()

		before := tt.Stats()
		for step := range 20 {
			a.pl.Hold(90*time.Second + time.Duration(100+(step+1)*50)*time.Millisecond)
			tt.Advance(50 * time.Millisecond)
		}
		after := tt.Stats()
		if frames := after.Frames - before.Frames; frames < 15 {
			t.Fatalf("word highlighting painted only %d frames across 20 ticks, want >= 15", frames)
		}
		if measured := after.Measured - before.Measured; measured != 0 {
			t.Fatalf("word highlighting measured %d nodes across 20 ticks, want 0", measured)
		}
		if arranged := after.Arranged - before.Arranged; arranged != 0 {
			t.Fatalf("word highlighting arranged %d nodes across 20 ticks, want 0", arranged)
		}
		if shaped := after.Shaped - before.Shaped; shaped != 0 {
			t.Fatalf("word highlighting shaped %d texts across 20 ticks, want 0", shaped)
		}

		// Crossing onto the next line flips line 30 back to plainSpans and activates line 31;
		// both must keep their text layout without reshaping.
		beforeSwitch := tt.Stats()
		a.pl.Hold(93*time.Second + 100*time.Millisecond)
		tt.Advance(2 * time.Second)
		tt.Frame()
		afterSwitch := tt.Stats()
		if a.lyricAt != 31 {
			t.Fatalf("did not advance to line 31, got %d", a.lyricAt)
		}
		if shaped := afterSwitch.Shaped - beforeSwitch.Shaped; shaped != 0 {
			t.Fatalf("switching away from spaced timed line reshaped %d texts, want 0", shaped)
		}
	})
}

// Only real word timing needs periodic highlight builds; the old estimated
// LRC highlighting kept repainting even though its timing was invented.
func TestLyricsWordFrameBudget(t *testing.T) {
	for _, timed := range []bool{false, true} {
		a := newTestApp()
		a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 20000}})
		qrc := ""
		if timed {
			qrc = "[1000,6000]慢(1000,3000)唱(5000,2000)"
		}
		a.pl.SetLyrics(lyrics.Build("[00:01.00]慢唱", "", qrc))
		a.pl.Hold(2 * time.Second)
		tt := ui.NewTester(func() {
			ui.Column().Style(style.Width(600), style.Height(400)).Children(func() { a.lyricsPane(a.pl.Current(), 400) })
		}, 600, 400)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Advance(time.Second)
		before := tt.Stats().Frames
		for step := range 12 {
			a.pl.Hold(2*time.Second + time.Duration(step+1)*40*time.Millisecond)
			tt.Advance(40 * time.Millisecond)
		}
		n := tt.Stats().Frames - before
		if timed && (n < 10 || n > 15) {
			t.Errorf("word highlighting painted %d frames over 480ms, want about 12", n)
		}
		if !timed && n != 0 {
			t.Errorf("plain lyrics painted %d frames while the line was unchanged", n)
		}
	}
}

// The mini ring animates only during visible wave playback and its pause transition.
func TestMobileMiniRingFrames(t *testing.T) {
	a := queuePopupApp(2)
	a.mobile = true
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	out.Seek(100 * time.Second)
	a.pl.Attach(out)
	tt := ui.NewTester(func() { a.mobileDock(ui.NewSignal(0)) }, 390, 100)
	defer tt.Close()
	check := func(state string, active bool) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() != active {
			t.Fatalf("%s: continuous redraw = %v", state, !active)
		}
	}
	check("glass", false)
	a.settings.setProgressEffect(progressSquiggly)
	a.refreshView()
	check("wave", true)
	tt.SetWindowHidden(true)
	check("hidden", false)
	tt.SetWindowHidden(false)
	check("visible", true)
	tt.SetReduceMotion(true)
	check("reduced motion", false)
	tt.SetReduceMotion(false)
	check("motion restored", true)
	a.pl.TogglePlay()
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if !tt.FrameRequested() {
		t.Fatal("pause skipped the transition")
	}
	check("paused", false)
}

// Tab changes keep the sliding indicator alive across refreshes and stop painting at rest.
func TestMobileDockIdleFrames(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := queuePopupApp(3)
		a.mobile = true
		a.route = route{page: pageHome}
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetReduceMotion(reduced)
		for _, tab := range []struct {
			label string
			page  pageKind
		}{{"我的", pageLibrary}, {"首页", pageHome}} {
			if err := tt.Click(tab.label); err != nil || a.route.page != tab.page {
				t.Fatalf("%s: page %v, err %v", tab.label, a.route.page, err)
			}
			tt.Advance(40 * time.Millisecond)
			a.refreshView()
			tt.Frame()
			before := tt.Stats().Frames
			tt.Advance(100 * time.Millisecond)
			if frames := tt.Stats().Frames - before; reduced && frames != 0 || !reduced && frames < 2 {
				t.Fatalf("%s: reduced=%v, transition painted %d frames", tab.label, reduced, frames)
			}
			tt.Advance(time.Second)
			before = tt.Stats().Frames
			tt.Advance(500 * time.Millisecond)
			if frames := tt.Stats().Frames - before; frames != 0 {
				t.Fatalf("%s: idle dock painted %d frames", tab.label, frames)
			}
		}
	}
}

// A paused mobile player should stop requesting frames after returning from the queue.
func TestMobilePlayerIdleFrames(t *testing.T) {
	a := queuePopupApp(9)
	a.mobile = true
	tt := ui.NewTester(a.view, 390, 844)
	for _, label := range []string{"正在播放", "播放列表", "返回封面"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("idle player painted %d frames", frames)
	}
}

// Opening the mobile player reuses the cached sheet instead of repainting every control while it slides.
func TestMobilePlayerOpenTransitionBudget(t *testing.T) {
	a := mobileArtPlayerApp(4)
	a.nowPlaying = false
	tt := ui.NewTester(a.view, 390, 844)
	tt.SetInsets(28, 0, 24, 0)
	tt.Advance(time.Second)
	r, ok := tt.Find("正在播放")
	if !ok {
		t.Fatal("missing mini player")
	}
	pt := r.Center()
	tt.FingerDown(pt)
	tt.FingerUp(pt)
	tt.Advance(40 * time.Millisecond)
	before := tt.Stats()
	tt.Advance(260 * time.Millisecond)
	after := tt.Stats()
	frames := after.Frames - before.Frames
	if frames < 10 {
		t.Fatalf("mobile player slide painted only %d frames", frames)
	}
	if painted := after.Painted - before.Painted; painted > 500 {
		t.Fatalf("mobile player slide painted %d nodes across %d frames", painted, frames)
	}
}

// Word-timed main lyrics used to rebuild at 25 Hz through gaps, interludes and the outro.
func TestLyricsIdleFrameBudget(t *testing.T) {
	for _, tc := range []struct {
		name string
		pos  time.Duration
	}{{"gap", 5 * time.Second}, {"interlude", 12 * time.Second}, {"outro", 23 * time.Second}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 30000}})
			a.pl.SetLyrics(lyrics.Build("", "", "[1000,9000]慢(1000,3000)唱(8000,2000)\n[20000,2000]后句(20000,2000)"))
			a.pl.Hold(tc.pos)
			tt := ui.NewTester(func() {
				ui.Column().Style(style.Width(600), style.Height(400)).Children(func() { a.lyricsPane(a.pl.Current(), 400) })
			}, 600, 400)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			tt.Advance(time.Second)
			before := tt.Stats().Frames
			tt.Advance(500 * time.Millisecond)
			if frames := tt.Stats().Frames - before; frames != 0 {
				t.Fatalf("%s lyrics painted %d frames while unchanged", tc.name, frames)
			}
		})
	}
}

// Sleeping main lyrics still wake for the next word and the next line using the Tester's clock.
func TestLyricsWakeAfterGap(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 30000}})
	a.pl.SetLyrics(lyrics.Build("", "", "[1000,9000]慢(1000,3000)唱(8000,2000)\n[20000,2000]后句(20000,2000)"))
	a.pl.Hold(5 * time.Second)
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(600), style.Height(400)).Children(func() { a.lyricsPane(a.pl.Current(), 400) })
	}, 600, 400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Advance(time.Second)
	before := tt.Stats().Frames
	a.pl.Hold(7900 * time.Millisecond)
	tt.Advance(1900 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("lyrics woke before the next word: %d frames", frames)
	}
	a.pl.Hold(8100 * time.Millisecond)
	tt.Advance(200 * time.Millisecond)
	if tt.Stats().Frames == before || a.lyricAt != 0 {
		t.Fatalf("next word did not wake: position=%v line=%d", a.pl.Position(), a.lyricAt)
	}
	a.pl.Hold(20 * time.Second)
	tt.Advance(12 * time.Second)
	if a.lyricAt != 1 {
		t.Fatalf("next line did not wake after the interlude: line=%d", a.lyricAt)
	}
}

// Another song's backdrop fades in over the last one's, which is then let
// go, so that the backdrop stops asking for frames.
func TestBackdropFadeEnds(t *testing.T) {
	a, tt, _ := coverApp(t)
	a.art.art[qqmusic.Sized("a", 600)] = &artwork{tint: style.RGB(200, 40, 40), ready: artBackdrop}
	a.art.art[qqmusic.Sized("b", 600)] = &artwork{tint: style.RGB(40, 40, 200), ready: artBackdrop}
	q := a.pl.Queue()
	q[1].Album.PicURL, q[2].Album.PicURL = "a", "b"
	tt.Frame()
	a.pl.Next()
	tt.Frame()
	if a.backdropCache.before == nil {
		t.Fatal("the backdrop changed songs without fading")
	}
	tt.Advance(backdropFade + 100*time.Millisecond)
	tt.Frame()
	if a.backdropCache.before != nil {
		t.Error("the last song's backdrop still fades after the fade")
	}
}

// Flow requests frames through the pause glide and stops on rest or when motion is disabled.
func TestBackdropFlowFrameBudget(t *testing.T) {
	var bd backdropCache
	now := time.Unix(10, 0)
	if bd.stepFlow(now, false, true) {
		t.Fatal("paused flow requested a frame")
	}
	now = now.Add(backdropFrame)
	if !bd.stepFlow(now, true, true) || bd.speed <= 0 || bd.speed >= 1 {
		t.Fatalf("playing flow did not ease in, speed = %g", bd.speed)
	}
	now = now.Add(backdropFrame)
	if !bd.stepFlow(now, false, true) {
		t.Fatal("flow stopped without gliding")
	}
	for range 120 {
		now = now.Add(backdropFrame)
		bd.stepFlow(now, false, true)
	}
	drift := bd.drift
	if bd.stepFlow(now.Add(backdropFrame), false, true) || bd.speed != 0 || bd.drift != drift {
		t.Fatal("flow kept moving after the pause glide")
	}
	now = now.Add(2 * backdropFrame)
	bd.stepFlow(now, true, true)
	drift = bd.drift
	if bd.stepFlow(now.Add(backdropFrame), true, false) || bd.speed != 0 || bd.drift != drift {
		t.Fatal("flow kept moving with motion disabled")
	}
}

// The squiggly seekbar stops continuous frames after pausing or when reduced motion is requested.
func TestSquigglyFrameBudget(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.setProgressEffect(progressSquiggly)
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "宝船", Duration: 200000}})
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	out.Seek(70 * time.Second)
	a.pl.Attach(out)
	tt := ui.NewTester(func() {
		a.scrubber(&a.barScrub, radixSage(false, 5), radixSage(false, 12), 16).Style(style.Width(400))
	}, 400, 40)
	tt.Advance(time.Second)
	playing := tt.Stats().Frames
	tt.Advance(100 * time.Millisecond)
	if tt.Stats().Frames-playing < 2 {
		t.Fatal("playing squiggle does not request another animation frame")
	}
	a.pl.TogglePlay()
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if !tt.FrameRequested() {
		t.Fatal("paused squiggle stopped frames before its amplitude settled")
	}
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("paused squiggle still requests continuous frames after settling")
	}
	a.pl.Attach(out)
	a.refreshView()
	tt.Frame()
	tt.Advance(time.Second)
	resumed := tt.Stats().Frames
	tt.Advance(100 * time.Millisecond)
	if tt.Stats().Frames-resumed < 2 {
		t.Fatal("resumed squiggle does not request animation frames")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	// Playback may still schedule occasional progress updates through After;
	// FrameRequested checks that the continuous wave loop has stopped.
	if tt.FrameRequested() {
		t.Fatal("reduced motion keeps the squiggle animation running")
	}
	a.pl.TogglePlay()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("paused reduced-motion seekbar does not settle")
	}
}

// skeletonScenes are the views that load, as they show while they do.
var skeletonScenes = []struct {
	name string
	set  func(a *app)
}{
	{"home", func(a *app) { a.accountRestore.boot = true }},
	{"charts", func(a *app) { a.route = route{page: pageCharts} }},
	{"daily", func(a *app) { a.route = route{page: pageDaily} }},
	{"playlist", func(a *app) {
		a.route = route{page: pagePlaylist, id: 7}
		a.loadingPl[7] = true
	}},
	{"search", func(a *app) {
		a.route = route{page: pageSearch, query: "春日影", kind: qqmusic.SearchSongs}
		a.searches[a.route] = &searchData{page: paged{loading: true}}
	}},
	{"artists", func(a *app) {
		a.route = route{page: pageSearch, query: "春日影", kind: qqmusic.SearchArtists}
		a.searches[a.route] = &searchData{page: paged{loading: true}}
	}},
	{"login", func(a *app) { a.login = loginState{open: true} }},
	{"comments", func(a *app) {
		a.nowPlaying, a.npPane = true, paneComments
		a.comments = commentState{track: 1, loading: true}
	}},
	{"more-comments", func(a *app) {
		a.nowPlaying, a.npPane = true, paneComments
		a.comments = commentState{track: 1, loading: true, loaded: true, total: 1, latest: []qqmusic.Comment{{ID: 1, Content: "好听"}}}
	}},
	{"lyrics", func(a *app) { a.nowPlaying, a.npPane = true, paneLyrics }},
	{"stage", func(a *app) { a.nowPlaying, a.npPane = true, paneStage }},
}

func skeletonApp(set func(a *app)) *app {
	a := newTestApp()
	a.settings = defaultSettings()
	a.homeLoading = true
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "春日影"}})
	set(a)
	return a
}

// With NM_FRAMES set, saves each skeleton in the light and the dark, the
// shimmer partway across.
func TestSkeletonFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, s := range skeletonScenes {
		for _, dark := range []bool{false, true} {
			a := skeletonApp(s.set)
			tt := ui.NewTester(a.view, 1200, 800)
			tt.SetDark(dark)
			tt.Advance(450 * time.Millisecond)
			tt.Frame()
			name := s.name
			if dark {
				name += "-dark"
			}
			f, _ := os.Create(filepath.Join(dir, "skeleton-"+name+".png"))
			png.Encode(f, tt.Image())
			f.Close()
		}
	}
}

// Segmented controls stay idle at rest and stop requesting frames after hover or selection settles.
func TestSegmentedFrameBudget(t *testing.T) {
	for _, fill := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			selected := 0
			slide := &segmentSlide{}
			tt := ui.NewTester(func() {
				segmentControl(segmentOptions{slide: slide, fill: fill}, &selected, func() {}, "跟随系统", "浅色", "深色")
			}, 320, 64)
			tt.SetDark(dark)
			tt.Frame()
			if tt.Animating() || tt.FrameRequested() {
				t.Fatalf("fill=%t dark=%t: segmented control requested frames at rest", fill, dark)
			}
			if err := tt.Hover("深色"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(300 * time.Millisecond)
			if tt.Animating() || tt.FrameRequested() {
				t.Fatalf("fill=%t dark=%t: segmented hover did not return to idle", fill, dark)
			}
			if err := tt.Click("浅色"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(500 * time.Millisecond)
			if tt.Animating() || tt.FrameRequested() {
				t.Fatalf("fill=%t dark=%t: segmented selection did not return to idle", fill, dark)
			}
		}
	}
}

func TestClockAndPlays(t *testing.T) {
	if s := clock(185 * time.Second); s != "3:05" {
		t.Error(s)
	}
	if s := plays(123456789); s != "1.2亿" {
		t.Error(s)
	}
	if s := plays(56789); s != "6万" {
		t.Error(s)
	}
}

func newTestApp() *app {
	a := &app{
		playlists: map[int64]*qqmusic.Playlist{}, loadingPl: map[int64]bool{}, plErr: map[int64]string{},
		artists: map[int64]*artistData{}, albums: map[int64]*albumData{}, users: map[int64]*userData{},
		searches: map[route]*searchData{},
		lyricAt:  -1, queueAt: -1,
	}
	a.art = newArtCache(func(func()) {})
	a.pl = player.New(func(func()) {})
	a.pl.CanPlay = a.canPlay
	a.pl.Changed = a.refreshBindings
	a.pl.SetVolume(0.5)
	return a
}

// Playback used to discard the entire list, including its focus and locate button.
func TestPlaybackKeepsTrackList(t *testing.T) {
	for _, name := range []string{"playlist", "search", "mobile"} {
		t.Run(name, func(t *testing.T) {
			a, tt := playbackListFixture(name)
			defer tt.Close()
			tracks := a.songShelves.shelves[0].Tracks
			state := &a.pageState().tracks
			mount := state.mount
			if mount == 0 {
				t.Fatal("missing list")
			}
			before := tt.Stats().Made
			a.pl.Seek(10 * time.Second)
			tt.Frame()
			if n := tt.Stats().Made - before; n > 15 {
				t.Fatalf("seek created %d nodes", n)
			}
			for _, i := range []int{29, 1} {
				a.pl.Cue(tracks[i:])
				a.refreshBindings()
				tt.Frame()
				tt.Advance(time.Second)
				if _, ok := tt.Find("定位当前歌曲"); ok != (i == 29) {
					t.Fatalf("locate button visible=%v for index %d", ok, i)
				}
			}
			if state.mount != mount {
				t.Fatal("playback replaced the list")
			}
			tracks[0].Name = "更新后的歌曲"
			a.refreshView()
			tt.Frame()
			if !tt.HasText(tracks[0].Name) {
				t.Fatal("metadata refresh left a stale row")
			}
		})
	}
}

func playbackListFixture(name string) (*app, *ui.Tester) {
	a := songShelfApp()
	tracks := a.songShelves.shelves[0].Tracks
	a.pl.Cue(tracks)
	w, h := float32(1200), float32(800)
	if name == "mobile" || name == "mobileHome" {
		a.mobile = true
		w, h = 390, 844
	}
	switch name {
	case "search":
		a.route = route{page: pageSearch, query: "歌曲", kind: qqmusic.SearchSongs}
		a.searches[a.route] = &searchData{res: qqmusic.SearchResult{Songs: tracks}, page: paged{loaded: true}}
	case "daily":
		a.daily = tracks
		a.route = route{page: pageDaily}
	case "playlist", "mobile":
		a.playlists[42] = &qqmusic.Playlist{ID: 42, Name: "测试歌单", Tracks: tracks, TrackCount: len(tracks)}
		a.route = route{page: pagePlaylist, id: 42}
	}
	tt := ui.NewTester(a.view, w, h)
	tt.Advance(time.Second)
	return a, tt
}

// Measure seeking with populated desktop and mobile pages.
func BenchmarkCatalogPlaybackSeek(b *testing.B) {
	for _, name := range []string{"playlist", "search", "daily", "mobile", "mobileHome"} {
		b.Run(name, func(b *testing.B) {
			a, tt := playbackListFixture(name)
			defer tt.Close()
			before := tt.Stats().Made
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				a.pl.Seek(time.Duration(i%180) * time.Second)
				tt.Frame()
			}
			b.StopTimer()
			b.ReportMetric(float64(tt.Stats().Made-before)/float64(b.N), "nodes/op")
		})
	}
}
