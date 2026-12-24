package app

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"
)

// A route change slides once and retains its progress through unrelated refreshes.
func TestMobilePageMotion(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	var shell ui.Element
	tt := ui.NewTester(func() { shell = a.mobilePageShell() }, 390, 844)
	tt.Frame()
	step := func(move func(), sign float32) {
		t.Helper()
		move()
		tt.Frame()
		tt.Advance(32 * time.Millisecond)
		start := shell.Bounds().X * sign
		a.refreshView()
		tt.Frame()
		tt.Advance(64 * time.Millisecond)
		mid := shell.Bounds().X * sign
		if !(start > mid && mid > 0) {
			t.Fatalf("page %v, signed movement %v -> %v", a.route.page, start, mid)
		}
		tt.Advance(200 * time.Millisecond)
		a.refreshView()
		tt.Frame()
		tt.Advance(32 * time.Millisecond)
		if x := shell.Bounds().X; x != 0 {
			t.Fatalf("refresh moved page to %v", x)
		}
	}
	step(func() { a.switchRoot(route{page: pageLibrary}) }, 1)
	step(func() { a.switchRoot(route{page: pageHome}) }, -1)
	step(func() { a.open(route{page: pageCharts}) }, 1)
	step(a.back, -1)
	step(func() { a.open(route{page: pageSearch}) }, 1)
	step(a.back, -1)
	tt.SetReduceMotion(true)
	a.switchRoot(route{page: pageLibrary})
	tt.Frame()
	if x := shell.Bounds().X; x != 0 {
		t.Fatalf("reduced motion moved page to %v", x)
	}
	checkQueueIdle(t, tt)
}

// Both edges reveal the background gradually without blocking taps in the fade.
func TestMobileLyricsMask(t *testing.T) {
	taps := 0
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(100), s.Height(300), s.Background(radixSage(true, 1))).Children(func() {
			pane := ui.Box().Style(s.Width(100), s.Height(300))
			mobileLyricsMask(pane)
			pane.Children(func() {
				ui.ButtonBase().Style(s.Width(100), s.Height(300), s.Background(white)).OnClick(func() { taps++ })
			})
		})
	}, 100, 300)
	tt.Advance(time.Second)
	img := tt.Image()
	for _, ys := range [][3]int{{1, 26, 80}, {298, 266, 220}} {
		edge, half, inside := img.RGBAAt(50, ys[0]).R, img.RGBAAt(50, ys[1]).R, img.RGBAAt(50, ys[2]).R
		if !(edge < half && half < inside) {
			t.Fatalf("coverage at %v = %d %d %d", ys, edge, half, inside)
		}
		p := ui.Point{X: 50, Y: float32(ys[1])}
		tt.FingerDown(p)
		tt.FingerUp(p)
	}
	if taps != 2 {
		t.Fatalf("received %d edge taps", taps)
	}
}

// Compact modes give bilingual rows more room while keeping transport targets accessible.
func TestMobileLyricsLayout(t *testing.T) {
	a := queuePopupApp(12)
	a.mobile = true
	a.nowPlaying = true
	tr := a.pl.Current()
	tr.Name = "夜の窓"
	tr.Artists = []qqmusic.Artist{{Name: "青い海"}}
	tr.Album.PicURL = "mobile-cover"
	img := image.NewRGBA(image.Rect(0, 0, 320, 320))
	for y := range 320 {
		for x := range 320 {
			img.SetRGBA(x, y, color.RGBA{uint8(40 + (x+y)/4), uint8(60 + y/3), uint8(180 - x/4), 255})
		}
	}
	art := &artwork{bmp: ui.NewBitmap(img), backdrop: ui.NewBitmap(blurImage(img)), tint: radixSage(true, 9), ready: artBackdrop}
	a.art.art[qqmusic.Sized(tr.Album.PicURL, 600)] = art
	var lines []lyrics.Line
	for i, pair := range [][2]string{
		{"夕暮れの駅", "黄昏的车站"}, {"夜の窓に映る", "映在夜晚的窗上"},
		{"小さな灯りが", "那一点微光"}, {"遠くへ流れていく", "渐渐流向远方"},
		{"風がページをめくる", "风翻过书页"}, {"君の声を覚えている", "还记得你的声音"},
		{"海の向こうまで", "直到海的另一端"}, {"明日を迎えに行こう", "一起去迎接明天吧"},
		{"雨上がりの街を歩いて", "走在雨后的街头"}, {"星を数えながら", "一边数着星星"},
		{"朝が来るまで", "直到清晨来临"}, {"ここにいよう", "就留在这里吧"},
	} {
		lines = append(lines, lyrics.Line{At: time.Duration(i) * 12 * time.Second, Text: pair[0], Translation: pair[1]})
	}
	a.pl.SetLyrics(lines)
	a.pl.Seek(61 * time.Second)
	mode := ui.NewSignal(0)
	tt := ui.NewTester(func() { a.mobilePlayer(mode, ui.NewAnimated(1, playerSpring)) }, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	tt.Advance(time.Second)
	saveSettingsFrame(t, "mobile-player-cover.png", tt)
	playY := func() float32 { return queuePoint(t, tt, "播放/暂停").Y }
	cover := playY()
	if err := tt.Click("歌词"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(64 * time.Millisecond)
	mid := playY()
	tt.Advance(time.Second)
	compact := playY()
	if !(cover < mid && mid < compact && compact-cover > 30) {
		t.Fatalf("play positions %v -> %v -> %v", cover, mid, compact)
	}
	if a.lyricSize < 23 || a.lyricSize > 24 || a.lyricAt != 5 || a.lyricBrowse {
		t.Fatalf("size %v, active %d, browsing %v", a.lyricSize, a.lyricAt, a.lyricBrowse)
	}
	if span := queuePoint(t, tt, lines[8].Text).Y - queuePoint(t, tt, lines[3].Text).Y; span > 370 {
		t.Fatalf("six bilingual rows span %v px", span)
	}
	saveSettingsFrame(t, "mobile-lyrics-bilingual.png", tt)
	if err := tt.Click(lines[6].Text); err != nil || a.pl.Position() != lines[6].At {
		t.Fatalf("lyric tap at %v: %v", a.pl.Position(), err)
	}
	checkQueueIdle(t, tt)
	if err := tt.Click("播放列表"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if playY() != compact || mode.Peek() != 2 {
		t.Fatal("queue changed compact transport")
	}
	for _, label := range []string{"上一首", "下一首", "播放/暂停", "歌词", "播放列表"} {
		if r, ok := tt.Find(label); !ok || r.H < 48 || r.Y+r.H > 820 {
			t.Fatalf("%s bounds %v", label, r)
		}
	}
	saveSettingsFrame(t, "mobile-player-queue.png", tt)
	tt.SetReduceMotion(true)
	if err := tt.Click("返回封面"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if playY() != cover {
		t.Fatal("reduced motion did not restore cover immediately")
	}
}

// Monolingual mobile lyrics get larger type and more row padding than bilingual rows, with tightened line spacing while desktop keeps its column gap.
func TestMobilePlayerLyricsDensity(t *testing.T) {
	mono, bilingual := mobileLyricsStyle(false), mobileLyricsStyle(true)
	if mono.size <= bilingual.size {
		t.Fatalf("monolingual size %.2f is not larger than bilingual %.2f", mono.size, bilingual.size)
	}
	if mono.lineHeight <= bilingual.lineHeight {
		t.Fatalf("monolingual line height %.2f is not larger than bilingual %.2f", mono.lineHeight, bilingual.lineHeight)
	}
	monoRow, bilingualRow := mobileLyricRowMetrics(false), mobileLyricRowMetrics(true)
	if monoRow.padding <= bilingualRow.padding {
		t.Fatalf("monolingual padding %.2f is not larger than bilingual %.2f", monoRow.padding, bilingualRow.padding)
	}
	if bilingualRow.gap != 2 {
		t.Fatalf("bilingual couplet gap %.2f, want 2", bilingualRow.gap)
	}
	if got := lyricColumnGap(true); got != 3 {
		t.Fatalf("mobile column gap %.2f, want 3", got)
	}
	if got := lyricColumnGap(false); got != 4 {
		t.Fatalf("desktop column gap %.2f, want 4", got)
	}

	lines := mobileLyricTestLines(false)
	tt := mobilePlayerTester(mobileLyricTestApp("嗯", "王菲", lines), ui.NewSignal(1))
	before, ok := tt.Find(lines[4].Text)
	if !ok {
		t.Fatalf("missing lyric row %q", lines[4].Text)
	}
	after, ok := tt.Find(lines[5].Text)
	if !ok {
		t.Fatalf("missing lyric row %q", lines[5].Text)
	}
	if pitch := after.Y - before.Y; pitch < 42 || pitch > 50 {
		t.Fatalf("monolingual row pitch %.2f outside the tightened range 42–50", pitch)
	}
}

// Mobile lyric opacity recedes strictly with distance instead of flattening inactive rows at 0.21.
func TestMobilePlayerLyricsOpacityFalloff(t *testing.T) {
	for _, check := range []struct {
		i, cur int
		want   float32
	}{
		{4, 4, 1},
		{5, 4, 0.38},
		{6, 4, 0.27},
		{7, 4, 0.19},
		{8, 4, 0.14},
		{3, 4, 0.22},
		{2, 4, 0.15},
		{1, 4, 0.11},
		{4, -1, 0.32},
	} {
		if got := mobileLyricLineOpacity(check.i, check.cur); got != check.want {
			t.Errorf("opacity for index %d with current %d = %.3f, want %.3f", check.i, check.cur, got, check.want)
		}
	}
	if !(mobileLyricLineOpacity(4, 4) > mobileLyricLineOpacity(5, 4) &&
		mobileLyricLineOpacity(5, 4) > mobileLyricLineOpacity(6, 4) &&
		mobileLyricLineOpacity(6, 4) > mobileLyricLineOpacity(7, 4) &&
		mobileLyricLineOpacity(7, 4) > mobileLyricLineOpacity(8, 4)) {
		t.Fatal("upcoming opacity does not recede strictly with distance")
	}
	if !(mobileLyricLineOpacity(3, 4) > mobileLyricLineOpacity(2, 4) &&
		mobileLyricLineOpacity(2, 4) > mobileLyricLineOpacity(1, 4)) {
		t.Fatal("past opacity does not recede strictly with distance")
	}
}

// NM_FRAMES saves monolingual and bilingual mobile lyrics over a muted backdrop for visual review.
func TestMobilePlayerLyricsFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip("set NM_FRAMES to inspect mobile lyric rhythm")
	}
	monoLines := mobileLyricTestLines(false)
	monoTester := mobilePlayerTester(mobileLyricTestApp("嗯", "王菲", monoLines), ui.NewSignal(1))
	saveSettingsFrame(t, "mobile-lyrics-mono.png", monoTester)

	bilingualLines := mobileLyricTestLines(true)
	bilingualTester := mobilePlayerTester(mobileLyricTestApp("夜の窓", "青い海", bilingualLines), ui.NewSignal(1))
	saveSettingsFrame(t, "mobile-lyrics-bilingual.png", bilingualTester)
}

func mobileQueueTester(n int) (*app, *ui.Tester) {
	a := queuePopupApp(n)
	a.mobile = true
	a.nowPlaying = true
	tt := ui.NewTester(func() {
		a.songSheet = ui.NewSignal[*qqmusic.Track](nil)
		a.mobilePlayer(ui.NewSignal(2), ui.NewAnimated(1, playerSpring))
		a.toastViewport()
	}, 390, 800)
	tt.Advance(time.Second)
	return a, tt
}

func queuePoint(t *testing.T, tt *ui.Tester, label string) ui.Point {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %s", label)
	}
	return r.Center()
}

func queueSwipe(t *testing.T, tt *ui.Tester, label string, distances ...float32) {
	t.Helper()
	start := queuePoint(t, tt, label)
	p := start
	tt.FingerDown(p)
	for _, d := range distances {
		p.X = start.X - d
		tt.FingerMove(p)
	}
	tt.FingerUp(p)
	tt.Advance(time.Second)
}

func checkQueueIdle(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Advance(2 * time.Second)
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("idle queue painted %d frames", frames)
	}
}

// Pausing stops the scrubber's progress repaints so the test can check that
// no transition left an animation running.
func checkPlayerIdle(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	tt.Advance(time.Second)
	if a.pl.Playing() {
		a.pl.TogglePlay()
	}
	tt.Advance(time.Second)
	checkQueueIdle(t, tt)
}

// The grip takes the first move immediately and hands the song back at its new slot after release.
func TestMobileQueue(t *testing.T) {
	a, tt := mobileQueueTester(12)
	saveSettingsFrame(t, "queue-default.png", tt)
	p := queuePoint(t, tt, "调整顺序 队列歌曲 02")
	start := p
	tt.FingerDown(p)
	p.Y += 85
	tt.FingerMove(p)
	// Let all preview motion finish so only the drop can request more frames.
	tt.Advance(time.Second)
	if order, _ := a.pl.PlayOrder(); order[1] != 1 {
		t.Fatal("preview committed before release")
	}
	saveSettingsFrame(t, "queue-lift.png", tt)
	tt.FingerUp(p)
	if order, _ := a.pl.PlayOrder(); !slices.Equal(order[:3], []int{0, 2, 1}) {
		t.Fatalf("order = %v", order)
	}
	before := tt.Stats().Frames
	tt.Advance(50 * time.Millisecond)
	if tt.Stats().Frames == before {
		t.Fatal("drop skipped settle")
	}
	checkQueueIdle(t, tt)
	if got := queuePoint(t, tt, "调整顺序 队列歌曲 02"); got.Y != start.Y+queueRowHeight {
		t.Fatalf("dropped at %v from %v", got, start)
	}
}

// Tapping and swiping across a grip cannot delete, jump or change order, even during a new lift.
func TestMobileQueueGripSwipe(t *testing.T) {
	a, tt := mobileQueueTester(12)
	tr, version := a.pl.Current(), a.pl.QueueVersion()
	p := queuePoint(t, tt, "调整顺序 队列歌曲 03")
	tt.FingerDown(p)
	tt.FingerUp(p)
	tt.FingerDown(p)
	p.X -= 210
	tt.FingerMove(p)
	tt.FingerUp(p)
	checkQueueIdle(t, tt)
	if version != a.pl.QueueVersion() || a.pl.Current() != tr {
		t.Fatal("grip swipe edited queue")
	}
}

// Edge scrolling keeps the grip captured beyond the original viewport and stops on cancel or drop.
func TestMobileQueueGripEdge(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		a, tt := mobileQueueTester(40)
		p := queuePoint(t, tt, "调整顺序 队列歌曲 03")
		tt.FingerDown(p)
		p.Y = queuePoint(t, tt, "播放进度").Y - 22 // Just above the scrubber, inside the queue.
		tt.FingerMove(p)
		for range 65 {
			tt.Advance(16 * time.Millisecond)
		}
		if r, ok := tt.Find("队列歌曲 02"); ok && r.Y > 0 {
			t.Fatal("edge did not scroll past first row")
		}
		if cancel {
			tt.FingerCancel()
		} else {
			tt.FingerUp(p)
		}
		checkQueueIdle(t, tt)
		order, _ := a.pl.PlayOrder()
		pos := slices.Index(order, 2)
		if cancel && pos != 2 || !cancel && pos < 10 {
			t.Fatalf("cancel %v: dropped at %d", cancel, pos)
		}
	}
}

// A queue edit invalidates a captured drag rather than moving the new occupant of its slot.
func TestMobileQueueDragInvalidated(t *testing.T) {
	a, tt := mobileQueueTester(12)
	p := queuePoint(t, tt, "调整顺序 队列歌曲 04")
	tt.FingerDown(p)
	p.Y += 110
	tt.FingerMove(p)
	a.pl.Remove(1)
	a.refreshView()
	tt.Frame()
	v := a.pl.QueueVersion()
	tt.FingerUp(p)
	if v != a.pl.QueueVersion() {
		t.Fatal("drop moved another song")
	}
	checkQueueIdle(t, tt)
}

// A short swipe offers removal and the toast restores the song, its position and the pending count.
func TestMobileQueueRevealUndo(t *testing.T) {
	a, tt := mobileQueueTester(12)
	tr := a.pl.Current()
	queuePoint(t, tt, "11")
	queueSwipe(t, tt, "队列歌曲 03", 63)
	saveSettingsFrame(t, "queue-reveal.png", tt)
	p := queuePoint(t, tt, "移除 队列歌曲 03")
	tt.FingerDown(p)
	tt.FingerUp(p)
	tt.Advance(time.Second)
	if len(a.pl.Queue()) != 11 || a.pl.Queue()[2].ID != 4 || a.pl.Current() != tr {
		t.Fatal("removed the wrong song or jumped")
	}
	queuePoint(t, tt, "10")
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	order, _ := a.pl.PlayOrder()
	if len(order) != 12 || a.pl.Queue()[order[2]].ID != 3 || a.pl.Current() != tr {
		t.Fatal("undo did not restore the pending song")
	}
	queuePoint(t, tt, "11")
	checkQueueIdle(t, tt)
}

// Deep swipes disarm on reversal and remove only on release, without leaving the list animating.
func TestMobileQueueDeepSwipe(t *testing.T) {
	a, tt := mobileQueueTester(12)
	tr := a.pl.Current()
	queueSwipe(t, tt, "队列歌曲 04", 188, 14)
	if len(a.pl.Queue()) != 12 || tr != a.pl.Current() {
		t.Fatal("reversed swipe removed or played the song")
	}
	p := queuePoint(t, tt, "队列歌曲 04")
	p.X += 65
	tt.FingerDown(p)
	p.X -= 214
	tt.FingerMove(p)
	tt.Advance(400 * time.Millisecond)
	saveSettingsFrame(t, "queue-armed.png", tt)
	if len(a.pl.Queue()) != 12 || a.songSheet.Peek() != nil {
		t.Fatal("swipe acted before release")
	}
	tt.FingerUp(p)
	checkQueueIdle(t, tt)
	if len(a.pl.Queue()) != 11 || a.pl.Queue()[3].ID != 5 || tr != a.pl.Current() {
		t.Fatal("deep swipe missed its target")
	}
}

// Only one row stays open and an outside tap, right swipe, reorder or scroll closes it without jumping.
func TestMobileQueueDismiss(t *testing.T) {
	a, tt := mobileQueueTester(18)
	tr := a.pl.Current()
	closed := func(song string) {
		t.Helper()
		tt.Advance(time.Second)
		if _, ok := tt.Find("移除 " + song); ok || tr != a.pl.Current() || len(a.pl.Queue()) != 18 {
			t.Fatalf("did not dismiss %s", song)
		}
	}
	const first, second = "队列歌曲 03", "队列歌曲 04"
	queueSwipe(t, tt, first, 65)
	queueSwipe(t, tt, second, 52)
	closed(first)
	queuePoint(t, tt, "移除 "+second)
	queueSwipe(t, tt, first)
	closed(second)
	queueSwipe(t, tt, first, 58)
	queueSwipe(t, tt, first)
	closed(first)
	queueSwipe(t, tt, first, 58)
	queueSwipe(t, tt, first, -65)
	closed(first)
	queueSwipe(t, tt, first, 58)
	queueSwipe(t, tt, "调整顺序 "+second)
	closed(first)
	queueSwipe(t, tt, first, 58)
	p := queuePoint(t, tt, first)
	tt.FingerDown(p)
	p.Y -= 24
	tt.FingerMove(p)
	p.Y -= 42
	tt.FingerMove(p)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(p)
	closed(first)
	if a.songSheet.Peek() != nil || queuePoint(t, tt, first).Y >= p.Y+66 {
		t.Fatal("scroll lost priority")
	}
}

// A short flick reveals, system cancellation rolls a deep swipe back, and fast consecutive swipes only remove their own rows.
func TestMobileQueueFlickAndCancel(t *testing.T) {
	a, tt := mobileQueueTester(12)
	tr := a.pl.Current()
	flick := func(label string, dx float32) {
		t.Helper()
		p := queuePoint(t, tt, label)
		tt.FingerDown(p)
		tt.Advance(20 * time.Millisecond)
		p.X -= dx
		tt.FingerMove(p)
		tt.FingerUp(p)
	}
	flick("队列歌曲 02", 24)
	tt.Advance(time.Second)
	queuePoint(t, tt, "移除 队列歌曲 02")
	p := queuePoint(t, tt, "队列歌曲 03")
	tt.FingerDown(p)
	p.X -= 186
	tt.FingerMove(p)
	tt.FingerCancel()
	tt.Advance(time.Second)
	if _, ok := tt.Find("移除 队列歌曲 03"); ok || len(a.pl.Queue()) != 12 {
		t.Fatal("cancelled swipe stayed open or removed")
	}
	flick("队列歌曲 05", 122)
	tt.Advance(32 * time.Millisecond)
	flick("队列歌曲 03", 122)
	checkQueueIdle(t, tt)
	q := a.pl.Queue()
	if len(q) != 10 || q[2].ID != 4 || q[3].ID != 6 || a.pl.Current() != tr {
		t.Fatalf("rapid removals left %d songs", len(q))
	}
}

// A fresh grip press takes over during the previous drop without replaying its move.
func TestMobileQueueRegrab(t *testing.T) {
	a, tt := mobileQueueTester(12)
	p := queuePoint(t, tt, "调整顺序 队列歌曲 02")
	tt.FingerDown(p)
	p.Y += 74
	tt.FingerMove(p)
	tt.FingerUp(p)
	tt.Advance(50 * time.Millisecond)
	tt.FingerDown(p)
	p.Y += 65
	tt.FingerMove(p)
	tt.FingerUp(p)
	checkQueueIdle(t, tt)
	if order, _ := a.pl.PlayOrder(); !slices.Equal(order[:4], []int{0, 2, 3, 1}) {
		t.Fatalf("re-grab order = %v", order)
	}
}

// Holding a song opens its action sheet and consumes the release, even with reduced motion.
func TestMobileQueueLongPress(t *testing.T) {
	a, tt := mobileQueueTester(12)
	tr := a.pl.Current()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	p := queuePoint(t, tt, "队列歌曲 04")
	tt.FingerDown(p)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(p)
	if a.songSheet.Peek() != &a.pl.Queue()[3] || a.pl.Current() != tr {
		t.Fatal("long press did not exclusively open the song sheet")
	}
	a.songSheet.Set(nil)
	p = queuePoint(t, tt, "调整顺序 队列歌曲 04")
	tt.FingerDown(p)
	p.Y -= 70
	tt.FingerMove(p)
	tt.FingerUp(p)
	tt.Frame()
	if order, _ := a.pl.PlayOrder(); order[2] != 3 {
		t.Fatal("reduced motion blocked reorder")
	}
	queueSwipe(t, tt, "队列歌曲 04", 180)
	if len(a.pl.Queue()) != 11 || a.pl.Current() != tr {
		t.Fatal("reduced motion blocked removal")
	}
	checkQueueIdle(t, tt)
}

func mobileSolidArt(c color.RGBA) *artwork {
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := range 120 {
		for x := range 120 {
			img.SetRGBA(x, y, c)
		}
	}
	return &artwork{bmp: ui.NewBitmap(img), backdrop: ui.NewBitmap(blurImage(img)), tint: s.RGB(c.R, c.G, c.B), ready: artBackdrop}
}

type mobileBackdropPalette struct {
	name           string
	tl, tr, bl, br color.RGBA
}

var mobileBackdropPalettes = []mobileBackdropPalette{
	{
		name: "vibrant",
		tl:   color.RGBA{R: 255, G: 82, B: 82, A: 255},
		tr:   color.RGBA{R: 124, G: 58, B: 237, A: 255},
		bl:   color.RGBA{R: 0, G: 184, B: 217, A: 255},
		br:   color.RGBA{R: 255, G: 45, B: 111, A: 255},
	},
	{
		name: "pastel",
		tl:   color.RGBA{R: 255, G: 205, B: 210, A: 255},
		tr:   color.RGBA{R: 200, G: 228, B: 255, A: 255},
		bl:   color.RGBA{R: 255, G: 238, B: 185, A: 255},
		br:   color.RGBA{R: 195, G: 246, B: 220, A: 255},
	},
	{
		name: "moody",
		tl:   color.RGBA{R: 20, G: 28, B: 63, A: 255},
		tr:   color.RGBA{R: 58, G: 22, B: 88, A: 255},
		bl:   color.RGBA{R: 8, G: 48, B: 60, A: 255},
		br:   color.RGBA{R: 82, G: 27, B: 50, A: 255},
	},
}

func mobileMixRGBA(a, b color.RGBA, t float64) color.RGBA {
	channel := func(a, b uint8) uint8 {
		return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5)
	}
	return color.RGBA{channel(a.R, b.R), channel(a.G, b.G), channel(a.B, b.B), 255}
}

func mobilePaletteCover(palette mobileBackdropPalette) *image.RGBA {
	const n = 320
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		fy := float64(y) / (n - 1)
		for x := range n {
			fx := float64(x) / (n - 1)
			top := mobileMixRGBA(palette.tl, palette.tr, fx)
			bottom := mobileMixRGBA(palette.bl, palette.br, fx)
			img.SetRGBA(x, y, mobileMixRGBA(top, bottom, fy))
		}
	}
	return img
}

func mobilePaletteArt(img image.Image) *artwork {
	return &artwork{bmp: ui.NewBitmap(img), backdrop: ui.NewBitmap(blurImage(img)), tint: dominantColor(img), ready: artBackdrop}
}

func renderMobileBackdrop(art *artwork, tint s.Color, style string, w, h int, drift float32) *image.RGBA {
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			if style != backdropFlow {
				drift = 0
			}
			drawFlowWithAlpha(p, r, art, tint, drift, 1, make(map[string]any, 6))
		})
	}, float32(w), float32(h))
	img := tt.Image()
	tt.Close()
	return img
}

func mobileArtPlayerApp(n int) *app {
	a := queuePopupApp(n)
	a.mobile = true
	a.nowPlaying = true
	colors := []color.RGBA{
		{R: 220, G: 45, B: 45, A: 255},
		{R: 35, G: 85, B: 215, A: 255},
		{R: 30, G: 180, B: 90, A: 255},
		{R: 235, G: 165, B: 25, A: 255},
		{R: 150, G: 60, B: 210, A: 255},
		{R: 225, G: 80, B: 160, A: 255},
	}
	q := a.pl.Queue()
	for i := range q {
		url := fmt.Sprintf("mobile-art-%d", i+1)
		q[i].Album.PicURL = url
		a.art.art[qqmusic.Sized(url, 600)] = mobileSolidArt(colors[i%len(colors)])
	}
	return a
}

func mobilePlayerTester(a *app, mode *ui.Signal[int]) *ui.Tester {
	tt := ui.NewTester(func() { a.mobilePlayer(mode, ui.NewAnimated(1, playerSpring)) }, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	tt.Advance(time.Second)
	return tt
}

// A finger drifting vertically or reversing near its start used to cancel the seek preview.
func TestMobileScrubTouchCapture(t *testing.T) {
	for _, effect := range progressEffects {
		t.Run(effect.id, func(t *testing.T) {
			a := mobileArtPlayerApp(2)
			a.settings.setProgressEffect(effect.id)
			a.pl.Seek(50 * time.Second)
			tt := mobilePlayerTester(a, ui.NewSignal(0))
			defer tt.Close()
			r := find(t, tt, "播放进度")
			point := func(fraction, dy float32) ui.Point {
				return ui.Point{X: r.X + fraction*r.W, Y: r.Center().Y + dy}
			}
			tt.FingerDown(point(.25, 12))
			tt.FingerMove(point(.27, 38))
			tt.FingerMove(point(.75, 64))
			if !tt.HasExactText("2:30") || a.pl.Position() != 50*time.Second {
				t.Fatal("diagonal drag lost its preview or sought before release")
			}
			tt.FingerMove(point(.25, -55))
			end := point(.5, -70)
			tt.FingerMove(end)
			tt.FingerUp(end)
			if a.pl.Position() != 100*time.Second || a.pl.Playing() {
				t.Fatalf("release after reversal: position %v, playing %v", a.pl.Position(), a.pl.Playing())
			}
			tt.FingerDown(point(.5, 0))
			tt.FingerMove(point(.75, 50))
			tt.FingerCancel()
			if a.pl.Position() != 100*time.Second || !tt.HasExactText("1:40") || a.npScrub.held {
				t.Fatal("system cancellation did not restore the original position")
			}
		})
	}
}

// A glass scrub can start above or below the visible track without changing the layout.
func TestMobileGlassScrubTouchArea(t *testing.T) {
	a := mobileArtPlayerApp(2)
	a.settings.setProgressEffect(progressGlass)
	tt := mobilePlayerTester(a, ui.NewSignal(0))
	defer tt.Close()
	r := find(t, tt, "播放进度")
	for i, dy := range []float32{-23, 23} {
		fraction := float32(.25 + .5*float32(i))
		p := ui.Point{X: r.X + r.W*fraction, Y: r.Center().Y + dy}
		tt.FingerDown(p)
		if !a.npScrub.held {
			t.Errorf("missed press at %g from the track", dy)
		}
		tt.FingerUp(p)
		if a.pl.Position() != time.Duration(50+100*i)*time.Second || find(t, tt, "播放进度") != r {
			t.Errorf("tap at %g: position %v or track bounds changed", dy, a.pl.Position())
		}
	}
}

func mobileLyricTestLines(translated bool) []lyrics.Line {
	if translated {
		pairs := [][2]string{
			{"夕暮れの駅", "黄昏的车站"}, {"夜の窓に映る", "映在夜晚的窗上"},
			{"小さな灯りが", "那一点微光"}, {"遠くへ流れていく", "渐渐流向远方"},
			{"風がページをめくる", "风翻过书页"}, {"君の声を覚えている", "还记得你的声音"},
			{"海の向こうまで", "直到海的另一端"}, {"明日を迎えに行こう", "一起去迎接明天吧"},
			{"雨上がりの街を歩いて", "走在雨后的街头"}, {"星を数えながら", "一边数着星星"},
			{"朝が来るまで", "直到清晨来临"}, {"ここにいよう", "就留在这里吧"},
		}
		lines := make([]lyrics.Line, len(pairs))
		for i, pair := range pairs {
			lines[i] = lyrics.Line{At: time.Duration(i) * 12 * time.Second, Text: pair[0], Translation: pair[1]}
		}
		return lines
	}
	texts := []string{
		"风吹过安静的街", "路灯把影子拉长", "雨停在玻璃窗上", "远处传来晚钟",
		"你说今晚月色很好", "我把这句悄悄记住", "云慢慢越过屋顶", "夜班车驶向桥头",
		"城市在身后合眼", "只剩心跳还在响", "明天醒来也许会忘", "此刻却清楚地烫",
		"再走一段也无妨", "直到天色微微发亮",
	}
	lines := make([]lyrics.Line, len(texts))
	for i, text := range texts {
		lines[i] = lyrics.Line{At: time.Duration(i) * 12 * time.Second, Text: text}
	}
	return lines
}

func mobileLyricTestApp(title, artist string, lines []lyrics.Line) *app {
	a := queuePopupApp(12)
	a.mobile = true
	a.nowPlaying = true
	tr := a.pl.Current()
	tr.Name = title
	tr.Artists = []qqmusic.Artist{{Name: artist}}
	tr.Album.PicURL = "mobile-lyrics-neutral"
	a.art.art[qqmusic.Sized(tr.Album.PicURL, 600)] = mobileSolidArt(color.RGBA{R: 78, G: 84, B: 86, A: 255})
	a.pl.SetLyrics(lines)
	a.pl.Seek(61 * time.Second)
	return a
}

func sampleBackdrop(img *image.RGBA) [3]int {
	var r, g, b, n int
	for y := 4; y < 16; y++ {
		for x := 4; x < 16; x++ {
			c := img.RGBAAt(x, y)
			r, g, b, n = r+int(c.R), g+int(c.G), b+int(c.B), n+1
		}
	}
	return [3]int{r / n, g / n, b / n}
}

func colorDistance(a, b [3]int) int {
	d := 0
	for i := range 3 {
		if a[i] > b[i] {
			d += a[i] - b[i]
		} else {
			d += b[i] - a[i]
		}
	}
	return d
}

func colorBetween(mid, a, b [3]int, tol int) bool {
	for i := range 3 {
		lo, hi := a[i], b[i]
		if lo > hi {
			lo, hi = hi, lo
		}
		if mid[i] < lo-tol || mid[i] > hi+tol {
			return false
		}
	}
	return true
}

func findCoverRect(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing cover %q", label)
	}
	return r
}

// Mobile flow follows the setting while mounted, crossfades songs, only
// advances its clock while playing with motion allowed, and the static default
// holds the flow's first frame.
func TestMobileBackdropFlow(t *testing.T) {
	a := mobileArtPlayerApp(4)
	a.pl.Hold(0)
	a.settings.setBackdropStyle(backdropFlow)
	tt := ui.NewTester(a.mobileBackdrop, 80, 160)
	tt.Advance(time.Second)
	flowTint := sampleBackdrop(tt.Image())
	a.pl.Next()
	a.refreshView()
	tt.Frame()
	tt.Advance(96 * time.Millisecond)
	midTint := sampleBackdrop(tt.Image())
	tt.Advance(time.Second)
	secondTint := sampleBackdrop(tt.Image())
	if colorDistance(flowTint, secondTint) < 30 {
		t.Fatalf("fixture flow backdrops are not distinct: %v vs %v", flowTint, secondTint)
	}
	if !colorBetween(midTint, flowTint, secondTint, 6) ||
		colorDistance(midTint, flowTint) < 3 || colorDistance(midTint, secondTint) < 3 {
		t.Fatalf("flow backdrop jumped instead of crossfading: %v -> %v -> %v", flowTint, midTint, secondTint)
	}
	a.settings.setBackdropStyle(backdropStill)
	a.refreshView()
	tt.Frame()
	staticTint := sampleBackdrop(tt.Image())
	tr := a.pl.Current()
	art := a.art.art[qqmusic.Sized(tr.Album.PicURL, 600)]
	flowStart := sampleBackdrop(renderMobileBackdrop(art, art.tint, backdropFlow, 80, 160, 0))
	if colorDistance(staticTint, flowStart) > 2 {
		t.Fatalf("static backdrop does not match the flow's first frame: %v vs %v", staticTint, flowStart)
	}
	tt.Advance(time.Second)
	if settled := sampleBackdrop(tt.Image()); settled != staticTint {
		t.Fatalf("static backdrop drifted to %v, want %v", settled, staticTint)
	}

	var state mobileBackdropState
	now := time.Unix(10, 0)
	if state.step(now, false, true, true) || state.drift != 0 {
		t.Fatal("flow moved while the setting was off")
	}
	if state.step(now, true, false, true) || state.drift != 0 {
		t.Fatal("flow moved while paused")
	}
	if state.step(now, true, true, false) || state.speed != 0 || state.drift != 0 {
		t.Fatal("flow moved with motion disabled")
	}
	now = now.Add(backdropFrame)
	if !state.step(now, true, true, true) || state.speed <= 0 || state.drift <= 0 {
		t.Fatal("playing flow did not start drifting")
	}
}

// Portrait default mobile backdrops look luminous on normal and dark covers while capping bright covers for white text and controls.
func TestMobileBackdropPortraitTone(t *testing.T) {
	const w, h = 180, 390
	band := func(img *image.RGBA, y0, y1 float64) (r, g, b, luma float64) {
		r, g, b = backdropMeanRGB(img, image.Rect(0, int(float64(h)*y0), w, int(float64(h)*y1)))
		return r, g, b, backdropLuma(r, g, b)
	}

	normal := mobileSolidArt(color.RGBA{R: 210, G: 90, B: 80, A: 255})
	normalImg := renderMobileBackdrop(normal, normal.tint, backdropStill, w, h, 0)
	nr, ng, nb, nl := band(normalImg, 0.20, 0.50)
	if nl < 0.40 || nr-nb < 0.25 {
		t.Fatalf("normal cover upper-middle too dim or muted: RGB=(%.3f, %.3f, %.3f), luma=%.3f", nr, ng, nb, nl)
	}

	dark := mobileSolidArt(color.RGBA{R: 35, G: 45, B: 80, A: 255})
	darkImg := renderMobileBackdrop(dark, dark.tint, backdropStill, w, h, 0)
	_, _, _, darkLuma := band(darkImg, 0.20, 0.50)
	if darkLuma < 0.25 {
		t.Fatalf("dark cover upper-middle luma %.3f is not lifted enough", darkLuma)
	}

	bright := mobileSolidArt(color.RGBA{R: 255, G: 255, B: 255, A: 255})
	brightImg := renderMobileBackdrop(bright, bright.tint, backdropStill, w, h, 0)
	_, _, _, topLuma := band(brightImg, 0.0, 0.16)
	_, _, _, middleLuma := band(brightImg, 0.20, 0.50)
	_, _, _, lowerLuma := band(brightImg, 0.56, 1.0)
	if topLuma > 0.60 || middleLuma > 0.62 || lowerLuma > 0.56 {
		t.Fatalf("white cover luma top=%.3f middle=%.3f lower=%.3f", topLuma, middleLuma, lowerLuma)
	}
}

// Portrait flow keeps neon covers restrained and moves smoothly through the taller canvas.
func TestMobileBackdropPortraitFlow(t *testing.T) {
	neon := renderMobileBackdrop(backdropTestArt(color.RGBA{G: 255, A: 255}), radixGray(true, 2), backdropFlow, 180, 390, 0.8)
	weakest := uint8(255)
	var peakLuma, peakSat float64
	for y := range neon.Bounds().Dy() {
		for x := range neon.Bounds().Dx() {
			p := neon.RGBAAt(x, y)
			weakest = min(weakest, p.R, p.G, p.B)
			r, g, b := float64(p.R)/255, float64(p.G)/255, float64(p.B)/255
			_, sat, _ := hsv(r, g, b)
			peakSat = max(peakSat, sat)
			peakLuma = max(peakLuma, backdropLuma(r, g, b))
		}
	}
	if weakest == 0 || peakLuma > 0.42 || peakSat > 0.82 {
		t.Fatalf("portrait neon cover: channel minimum %d, peak luma %.3f, peak saturation %.3f", weakest, peakLuma, peakSat)
	}

	cover := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for y := range 96 {
		for x := range 96 {
			cover.SetRGBA(x, y, color.RGBA{uint8(2 * x), uint8(2 * y), uint8(240 - 2*x), 255})
		}
	}
	art := &artwork{backdrop: ui.NewBitmap(blurImage(cover))}
	render := func(drift float32) *image.RGBA {
		return renderMobileBackdrop(art, radixGray(true, 2), backdropFlow, 90, 195, drift)
	}
	before, next, later := render(0), render(1.0/30), render(2.5)
	difference := func(a, b color.RGBA) float64 {
		return math.Abs(float64(a.R)-float64(b.R)) +
			math.Abs(float64(a.G)-float64(b.G)) +
			math.Abs(float64(a.B)-float64(b.B))
	}
	var near float64
	var changed, samples int
	for y := 0; y < 195; y += 5 {
		for x := 0; x < 90; x += 5 {
			start := before.RGBAAt(x, y)
			near = max(near, difference(start, next.RGBAAt(x, y)))
			if difference(start, later.RGBAAt(x, y)) >= 24 {
				changed++
			}
			samples++
		}
	}
	if near > 6 || changed*4 < samples {
		t.Fatalf("portrait flow: largest change after one frame = %.0f, substantial changes after 2.5 seconds = %d/%d", near, changed, samples)
	}
}

// With NM_FRAMES set, saves mobile Now Playing for default and flow backdrops across three cover palettes.
func TestMobileBackdropFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip("set NM_FRAMES to inspect mobile backdrop tones")
	}
	for _, palette := range mobileBackdropPalettes {
		for _, style := range []string{backdropStill, backdropFlow} {
			a := mobileArtPlayerApp(1)
			a.settings.setBackdropStyle(style)
			tr := a.pl.Current()
			a.art.art[qqmusic.Sized(tr.Album.PicURL, 600)] = mobilePaletteArt(mobilePaletteCover(palette))
			a.pl.Hold(42 * time.Second)
			mode := ui.NewSignal(0)
			tt := mobilePlayerTester(a, mode)
			saveSettingsFrame(t, fmt.Sprintf("mobile-backdrop-%s-%s.png", style, palette.name), tt)
			tt.Close()
		}
	}
}

// Next and Prev slide the cover and title in their direction while the
// backdrop crossfades, then everything settles with no idle frames.
func TestMobilePlayerTrackSwitchMotion(t *testing.T) {
	a := mobileArtPlayerApp(4)
	mode := ui.NewSignal(0)
	tt := mobilePlayerTester(a, mode)

	firstTint := sampleBackdrop(tt.Image())
	cover1 := findCoverRect(t, tt, "查看歌词")
	if err := tt.Click("下一首"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(96 * time.Millisecond)
	midCover := findCoverRect(t, tt, "查看歌词")
	midTitle, ok := tt.Find("队列歌曲 02")
	if !ok {
		t.Fatal("missing incoming title")
	}
	midTint := sampleBackdrop(tt.Image())
	tt.Advance(time.Second)
	secondTint := sampleBackdrop(tt.Image())
	cover2 := findCoverRect(t, tt, "查看歌词")
	title2, _ := tt.Find("队列歌曲 02")
	if !(midCover.X > cover2.X+0.5) || !(midCover.W < cover2.W) {
		t.Fatalf("Next cover entered wrong: mid %v, settled %v", midCover, cover2)
	}
	if !(midTitle.X > title2.X+0.5) {
		t.Fatalf("Next title entered wrong: mid %v, settled %v", midTitle, title2)
	}
	if colorDistance(firstTint, secondTint) < 30 {
		t.Fatalf("fixture backdrops are not distinct: %v vs %v", firstTint, secondTint)
	}
	if !colorBetween(midTint, firstTint, secondTint, 4) ||
		colorDistance(midTint, firstTint) < 4 || colorDistance(midTint, secondTint) < 4 {
		t.Fatalf("Next backdrop jumped instead of crossfading: %v -> %v -> %v", firstTint, midTint, secondTint)
	}
	checkPlayerIdle(t, a, tt)

	if err := tt.Click("上一首"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(96 * time.Millisecond)
	midBack := findCoverRect(t, tt, "查看歌词")
	backTitle, ok := tt.Find("队列歌曲 01")
	if !ok {
		t.Fatal("missing previous title")
	}
	tt.Advance(time.Second)
	backCover := findCoverRect(t, tt, "查看歌词")
	settledTitle, _ := tt.Find("队列歌曲 01")
	if !(midBack.X < backCover.X-0.5) || !(midBack.W < backCover.W) {
		t.Fatalf("Prev cover entered wrong: mid %v, settled %v", midBack, backCover)
	}
	if !(backTitle.X < settledTitle.X-0.5) {
		t.Fatalf("Prev title entered wrong: mid %v, settled %v", backTitle, settledTitle)
	}
	if !colorBetween(sampleBackdrop(tt.Image()), firstTint, secondTint, 4) {
		t.Fatalf("Prev backdrop did not settle back to song one: %v", sampleBackdrop(tt.Image()))
	}
	if d := abs32(findCoverRect(t, tt, "查看歌词").X - cover1.X); d > 1 {
		t.Fatal("cover did not return to its original place")
	}
	checkPlayerIdle(t, a, tt)

	// Transport stays mounted and responsive after both switches.
	if _, ok := tt.Find("播放/暂停"); !ok {
		t.Fatal("transport disappeared after track switches")
	}
	if _, ok := tt.Find("歌词"); !ok {
		t.Fatal("bottom tabs disappeared after track switches")
	}
}

// Rapid switches end on the final track with the final cover, title, and
// backdrop and nothing left animating.
func TestMobilePlayerRapidTrackSwitch(t *testing.T) {
	a := mobileArtPlayerApp(5)
	mode := ui.NewSignal(0)
	tt := mobilePlayerTester(a, mode)
	for i, step := range []struct {
		label string
		wait  time.Duration
	}{{"下一首", 64 * time.Millisecond}, {"下一首", 64 * time.Millisecond}, {"上一首", 0}} {
		if err := tt.Click(step.label); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if step.wait > 0 {
			tt.Advance(step.wait)
		}
	}
	tt.Advance(2 * time.Second)
	if a.pl.Current() == nil || a.pl.Current().ID != 2 {
		t.Fatalf("rapid switches ended on %v", a.pl.Current())
	}
	if _, ok := tt.Find("队列歌曲 02"); !ok {
		t.Fatal("final title missing")
	}
	gotTint := sampleBackdrop(tt.Image())

	ref := mobileArtPlayerApp(5)
	ref.pl.Jump(1)
	ref.refreshView()
	refTT := mobilePlayerTester(ref, ui.NewSignal(0))
	wantTint := sampleBackdrop(refTT.Image())
	if d := colorDistance(gotTint, wantTint); d > 12 {
		t.Fatalf("final backdrop %v does not match track two %v", gotTint, wantTint)
	}
	lastCover := findCoverRect(t, tt, "查看歌词")
	if findCoverRect(t, refTT, "查看歌词").X != lastCover.X {
		t.Fatal("final cover is still displaced")
	}
	checkPlayerIdle(t, a, tt)
}

// The large cover follows a horizontal swipe, switches tracks past the
// threshold, and springs back on a short swipe without toggling lyrics.
func TestMobilePlayerCoverSwipe(t *testing.T) {
	a := mobileArtPlayerApp(4)
	mode := ui.NewSignal(0)
	tt := mobilePlayerTester(a, mode)
	start := findCoverRect(t, tt, "查看歌词")

	swipe := func(dx float32, settleDelay time.Duration) {
		t.Helper()
		p := findCoverRect(t, tt, "查看歌词").Center()
		tt.FingerDown(p)
		p.X += dx / 3
		tt.FingerMove(p)
		p.X += dx / 3
		tt.FingerMove(p)
		p.X += dx / 3
		tt.FingerMove(p)
		if settleDelay > 0 {
			tt.Advance(settleDelay)
		}
		tt.FingerUp(p)
		tt.Advance(time.Second)
	}

	// Next: swipe left past the threshold.
	p := findCoverRect(t, tt, "查看歌词").Center()
	tt.FingerDown(p)
	p.X -= 40
	tt.FingerMove(p)
	p.X -= 50
	tt.FingerMove(p)
	if moved := findCoverRect(t, tt, "查看歌词"); moved.X >= start.X-10 {
		t.Fatalf("cover did not follow the finger: %v from %v", moved, start)
	}
	tt.FingerUp(p)
	tt.Advance(time.Second)
	if a.pl.Current() == nil || a.pl.Current().ID != 2 || mode.Peek() != 0 {
		t.Fatalf("left swipe: track %v, mode %d", a.pl.Current(), mode.Peek())
	}
	checkPlayerIdle(t, a, tt)

	// Prev: swipe right past the threshold.
	swipe(120, 0)
	if a.pl.Current() == nil || a.pl.Current().ID != 1 || mode.Peek() != 0 {
		t.Fatalf("right swipe: track %v, mode %d", a.pl.Current(), mode.Peek())
	}

	// A short, slow swipe springs back and must not toggle lyrics.
	before := findCoverRect(t, tt, "查看歌词")
	swipe(-40, 120*time.Millisecond)
	if a.pl.Current().ID != 1 || mode.Peek() != 0 {
		t.Fatalf("short swipe changed state: track %v, mode %d", a.pl.Current(), mode.Peek())
	}
	after := findCoverRect(t, tt, "查看歌词")
	if after.X < before.X-1 || after.X > before.X+1 {
		t.Fatalf("short swipe did not spring back: %v -> %v", before, after)
	}

	// Vertical drag up still reveals lyrics, preserving the cover gesture.
	a.pl.SetLyrics(lyrics.Build("[00:01.00]第一句", "", ""))
	if a.pl.Playing() {
		a.pl.TogglePlay()
	}
	tt.Advance(time.Second)
	p = findCoverRect(t, tt, "查看歌词").Center()
	tt.FingerDown(p)
	p.Y -= 90
	tt.FingerMove(p)
	tt.FingerUp(p)
	tt.Advance(time.Second)
	if mode.Peek() != 1 {
		t.Fatalf("vertical drag did not reveal lyrics: mode %d", mode.Peek())
	}
	checkPlayerIdle(t, a, tt)
}

// Jumping to a queued song keeps the queue pane, its scroll offset, and
// its compact transport mounted instead of replaying the pane entrance.
func TestMobileQueueJumpKeepsPane(t *testing.T) {
	a := queuePopupApp(30)
	a.mobile = true
	a.nowPlaying = true
	mode := ui.NewSignal(2)
	tt := ui.NewTester(func() {
		a.songSheet = ui.NewSignal[*qqmusic.Track](nil)
		a.mobilePlayer(mode, ui.NewAnimated(1, playerSpring))
		a.toastViewport()
	}, 390, 800)
	tt.Advance(time.Second)
	headerBefore, ok := tt.Find("接下来播放")
	if !ok {
		t.Fatal("missing queue header")
	}
	listTop := headerBefore.Y + headerBefore.H
	scrollAt := ui.Point{X: 195, Y: listTop + 150}
	tt.Scroll(scrollAt, 0, 220)
	tt.Advance(500 * time.Millisecond)
	row, ok := tt.Find("队列歌曲 06")
	if !ok || row.Y < listTop || row.Y+row.H > scrollAt.Y+220 {
		t.Fatalf("queue did not scroll: row %v, top %v", row, listTop)
	}
	transportBefore, _ := tt.Find("播放/暂停")
	headerBefore, _ = tt.Find("接下来播放")
	row10Before, ok := tt.Find("队列歌曲 10")
	if !ok {
		t.Fatal("missing row after scrolling")
	}
	// Tap a visible row to jump.
	p := row.Center()
	tt.FingerDown(p)
	tt.FingerUp(p)
	tt.Frame()
	if a.pl.Current() == nil || a.pl.Current().Name != "队列歌曲 06" {
		t.Fatalf("jump played %v", a.pl.Current())
	}
	headerAfter, ok := tt.Find("接下来播放")
	if !ok {
		t.Fatal("queue header disappeared on jump")
	}
	if headerAfter.X != headerBefore.X {
		t.Fatalf("queue pane replayed its entrance: x %v -> %v", headerBefore.X, headerAfter.X)
	}
	if transportAfter, ok := tt.Find("播放/暂停"); !ok || transportAfter.Y != transportBefore.Y {
		t.Fatalf("transport did not stay mounted: %v -> %v", transportBefore, transportAfter)
	}
	tt.Advance(time.Second)
	// With the offset preserved, every surviving row shifts up by exactly the
	// five songs removed ahead of it instead of jumping back to the top.
	next, ok := tt.Find("队列歌曲 10")
	if !ok || abs32(next.Y-(row10Before.Y-5*queueRowHeight)) > 1 || next.Y+next.H <= listTop {
		t.Fatalf("queue scroll reset on jump: %v -> %v at %v", row10Before, next, listTop)
	}
	// Transport controls still respond.
	if err := tt.Click("下一首"); err != nil || a.pl.Current().Name != "队列歌曲 07" {
		t.Fatalf("transport after jump: %v", err)
	}
	checkPlayerIdle(t, a, tt)
}

// With Reduce Motion the backdrop swaps at once and the cover snaps to its
// settled pose, leaving no animation running.
func TestMobilePlayerReducedMotionSwitch(t *testing.T) {
	a := mobileArtPlayerApp(3)
	mode := ui.NewSignal(0)
	tt := ui.NewTester(func() { a.mobilePlayer(mode, ui.NewAnimated(1, playerSpring)) }, 390, 844)
	tt.SetInsets(32, 0, 24, 0)
	tt.SetReduceMotion(true)
	tt.Advance(time.Second)
	beforeTint := sampleBackdrop(tt.Image())
	if err := tt.Click("下一首"); err != nil {
		t.Fatal(err)
	}
	afterTint := sampleBackdrop(tt.Image())
	coverNow := findCoverRect(t, tt, "查看歌词")
	tt.Advance(time.Second)
	if colorDistance(beforeTint, afterTint) < 30 {
		t.Fatalf("reduced-motion switch did not swap the backdrop: %v -> %v", beforeTint, afterTint)
	}
	if colorDistance(afterTint, sampleBackdrop(tt.Image())) > 2 {
		t.Fatal("reduced-motion backdrop kept changing after the switch")
	}
	if coverNow != findCoverRect(t, tt, "查看歌词") {
		t.Fatalf("reduced-motion cover did not snap: %v -> %v", coverNow, findCoverRect(t, tt, "查看歌词"))
	}
	checkQueueIdle(t, tt)
}

// Tapping the mobile player radio chip leaves the radio on the current song and refreshes the view.
func TestMobilePlayerRadioChip(t *testing.T) {
	for _, c := range []struct {
		name, label string
	}{
		{fmRadio(qqmusic.FMDefault), "退出电台"},
		{heartRadio, "退出心动模式"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := mobileArtPlayerApp(3)
			a.pl.AttachRadio(c.name, func(func([]qqmusic.Track)) {})
			mode := ui.NewSignal(0)
			tt := mobilePlayerTester(a, mode)
			defer tt.Close()
			if _, ok := tt.Find(c.label); !ok {
				t.Fatalf("missing radio chip %q", c.label)
			}
			before := a.viewRevision()
			current := a.pl.Current()
			if err := tt.Click(c.label); err != nil {
				t.Fatal(err)
			}
			if a.pl.Radio() != "" || a.viewRevision() == before {
				t.Fatalf("radio %q, revision %d -> %d", a.pl.Radio(), before, a.viewRevision())
			}
			if a.pl.Current() != current {
				t.Fatal("leaving radio changed the current song")
			}
			tt.Frame()
			if _, ok := tt.Find(c.label); ok {
				t.Fatal("radio chip stayed after leaving radio")
			}
		})
	}
}

// NM_FRAMES renders the mobile player's radio chip for FM and heart radio.
func TestMobilePlayerRadioFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, c := range []struct {
		name, file string
	}{
		{fmRadio(qqmusic.FMDefault), "mobile-player-radio-fm.png"},
		{heartRadio, "mobile-player-radio-heart.png"},
	} {
		a := mobileArtPlayerApp(4)
		a.pl.Hold(42 * time.Second)
		a.pl.AttachRadio(c.name, func(func([]qqmusic.Track)) {})
		mode := ui.NewSignal(0)
		tt := mobilePlayerTester(a, mode)
		saveSettingsFrame(t, c.file, tt)
		tt.Close()
	}
}

// Render mid-transition and settled frames for visual review when NM_FRAMES is set.
func TestMobilePlayerTrackTransitionFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	a := mobileArtPlayerApp(4)
	mode := ui.NewSignal(0)
	tt := mobilePlayerTester(a, mode)
	saveSettingsFrame(t, "mobile-switch-settled-before.png", tt)
	if err := tt.Click("下一首"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(96 * time.Millisecond)
	saveSettingsFrame(t, "mobile-switch-mid.png", tt)
	tt.Advance(time.Second)
	saveSettingsFrame(t, "mobile-switch-settled.png", tt)
	p := findCoverRect(t, tt, "查看歌词").Center()
	tt.FingerDown(p)
	p.X -= 80
	tt.FingerMove(p)
	tt.Frame()
	saveSettingsFrame(t, "mobile-cover-swipe.png", tt)
	tt.FingerUp(p)
	tt.Advance(time.Second)
}
