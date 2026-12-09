package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
	"lilt/internal/qqmusic"
)

// Choosing a page suggestion by mouse or keyboard leaves the typed search visible and reusable.
func TestSuggestionKeepsTypedQuery(t *testing.T) {
	old := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	t.Cleanup(func() { searchSuggest = old })
	for _, tc := range []struct {
		label string
		route route
		keys  bool
	}{
		{"专辑：迷跡波", route{page: pageAlbum, id: 8}, false},
		{"歌手：MyGO!!!!!", route{page: pageArtist, id: 9}, true},
		{"歌单：迷跡歌單", route{page: pagePlaylist, id: 10}, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.albums[8] = &albumData{loading: true}
			a.artists[9] = &artistData{loading: true}
			a.loadingPl[10] = true
			tt := ui.NewTester(a.view, 1200, 800)
			defer tt.Close()
			defer a.dismissSuggestions()
			if err := tt.Click("搜索"); err != nil {
				t.Fatal(err)
			}
			const typed = " 迷跡 "
			tt.Type(typed)
			items := suggestionList(qqmusic.Suggestions{
				Albums:    []qqmusic.AlbumProfile{{Album: qqmusic.Album{ID: 8, Name: "迷跡波"}}},
				Artists:   []qqmusic.Artist{{ID: 9, Name: "MyGO!!!!!"}},
				Playlists: []qqmusic.Playlist{{ID: 10, Name: "迷跡歌單"}},
			})
			for _, item := range items {
				if item.route == tc.route {
					a.suggestions.items = []suggestion{item}
					break
				}
			}
			a.refreshView()
			tt.Frame()
			if tc.keys {
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			if a.route != tc.route || a.query != typed || a.searchDraft.Peek() != typed {
				t.Fatalf("selection left route=%+v, query=%q, field=%q", a.route, a.query, a.searchDraft.Peek())
			}
		})
	}
}

// Space toggles playback after a pointer click and activates a transport control reached by keyboard.
func TestSpaceAfterTransportClick(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "First", Duration: 200000}})
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	a.pl.PlaybackFade = func() bool { return false }
	a.pl.Attach(out)
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	before := a.pl.Repeat()
	if err := tt.Click("循环"); err != nil {
		t.Fatal(err)
	}
	repeat := a.pl.Repeat()
	if !a.pl.Playing() || repeat == before {
		t.Fatal("click did not change repeat mode")
	}
	tt.Key(0, ui.KeySpace)
	if a.pl.Playing() || a.pl.Repeat() != repeat {
		t.Fatal("Space changed repeat mode instead of pausing the current track")
	}
	if err := tt.Focus("循环"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	if a.pl.Playing() || a.pl.Repeat() == repeat {
		t.Fatal("Space did not activate the keyboard-focused Repeat button")
	}
}

// The search shortcut closes settled Now Playing and directs subsequent typing to the sidebar field.
func TestFindFromNowPlayingFocusesSearch(t *testing.T) {
	a := playerHoverApp()
	a.comments.track = a.pl.Current().ID
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	defer a.dismissSuggestions()
	tt.Advance(time.Second)
	if !a.nowPlaying || a.npT < 1 {
		t.Fatal("fixture did not settle Now Playing")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if a.nowPlaying || !tt.Focused("搜索") {
		t.Fatal("Find closed Now Playing without focusing search")
	}
	tt.Type("Lilt")
	if a.query != "Lilt" {
		t.Fatalf("typing after Find set query to %q", a.query)
	}
}

// Leaving a radio through Now Playing removes the chip and publishes the toast while keeping the current song.
func TestNowPlayingExitRadioRefreshes(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "First"}, {ID: 2, Name: "Second"}})
	a.pl.SetLyrics(nil)
	a.pl.AttachRadio("fm", func(func([]qqmusic.Track)) {})
	a.comments.track = 1
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	if err := tt.Click("退出电台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Radio() != "" || a.pl.Current().ID != 1 || len(a.pl.Queue()) != 1 {
		t.Fatal("exiting changed the current song or kept the radio queue")
	}
	if _, found := tt.Find("退出电台"); found || !tt.HasExactText("已退出电台") {
		t.Fatal("the exit chip or toast waited for another refresh")
	}
}

// Each signed-out page opens the login dialog while the QR request is still blocked.
func TestLoginPromptOpensBeforeQR(t *testing.T) {
	for _, tc := range []struct {
		page  pageKind
		label string
	}{{pageHome, "登录查看推荐"}, {pagePurchased, "登录 QQ 音乐"}} {
		t.Run(tc.label, func(t *testing.T) {
			release := make(chan struct{})
			old := beginLoginQR
			beginLoginQR = func() (string, error) { <-release; return "", errors.New("offline") }
			t.Cleanup(func() { beginLoginQR = old; close(release) })
			a := newTestApp()
			a.settings = defaultSettings()
			a.route.page = tc.page
			a.featured = []qqmusic.Playlist{{ID: 1, Name: "Featured"}}
			tt := ui.NewTester(a.view, 1200, 800)
			defer tt.Close()
			if err := tt.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.login.open || a.login.code != nil || !tt.HasExactText("扫码登录") {
				t.Fatal("QR loading dialog did not appear while the request was pending")
			}
		})
	}
}

// Refreshing songs on Home publishes the pending state before the replacement shelf arrives.
func TestHomeSongShelfShowsPendingRefresh(t *testing.T) {
	old := readSongShelves
	release := make(chan struct{})
	readSongShelves = func() ([]qqmusic.SongShelf, error) { <-release; return nil, errors.New("offline") }
	t.Cleanup(func() { readSongShelves = old; close(release) })
	a := songShelfApp()
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	if err := tt.Click("更换歌曲推荐"); err != nil {
		t.Fatal(err)
	}
	if !a.songShelves.loading || !tt.HasExactText("更新中…") {
		t.Fatal("Home waited for the response to show the pending refresh")
	}
}

// A podcast subscription updates on click and rolls back only when the request fails.
func TestPodcastSubscriptionShowsOptimisticState(t *testing.T) {
	old := subscribePodcast
	req := make(chan bool, 1)
	reply := make(chan struct{}, 1)
	posted := make(chan func(), 1)
	subscribePodcast = func(_ int64, sub bool) error { req <- sub; <-reply; return errors.New("offline") }
	t.Cleanup(func() { subscribePodcast = old; close(reply) })
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.route = route{page: pagePodcast, id: 1}
	a.postFn = func(fn func()) { posted <- fn }
	pod := &qqmusic.Podcast{ID: 1, Name: "Podcast", SubCount: 2}
	d := &podcastData{podcast: pod, page: paged{loaded: true}}
	a.podcasts[1] = d
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	if err := tt.Click("订阅"); err != nil {
		t.Fatal(err)
	}
	if !wait(t, req, "subscribe request") || !d.subscribing || pod.SubCount != 3 || !tt.HasExactText("已订阅") {
		t.Fatal("optimistic subscription was hidden while the request was pending")
	}
	reply <- struct{}{}
	wait(t, posted, "subscription response")()
	tt.Frame()
	if d.subscribing || pod.Subed || pod.SubCount != 2 || !tt.HasExactText("订阅") {
		t.Fatal("the failed subscription did not restore the original button and count")
	}
}

// Native scrollbar and keyboard scrolling hold browsed lyrics in place across lyric changes.
func TestLyricsNativeScrollEntersBrowse(t *testing.T) {
	for _, method := range []string{"thumb", "page-down", "arrow"} {
		t.Run(method, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.pl.Cue([]qqmusic.Track{{ID: 7, Duration: 400000}})
			lines := make([]lyrics.Line, 32)
			for i := range lines {
				lines[i] = lyrics.Line{At: time.Duration(i) * time.Second, Text: fmt.Sprintf("Line %d", i)}
			}
			a.pl.Seek(5 * time.Second)
			var scroll ui.Element
			sb := ui.ScrollbarStyle{TrackWidth: 14, ThumbWidth: 14, Flush: true, MinLength: 20}
			tt := ui.NewTester(func() {
				scroll = a.lyricScroller(a.pl.Current(), 500, "lyrics").KeepScrollbars(true).ScrollbarStyle(sb)
				a.timedLines(scroll, lines, func() linesStyle { return linesStyle{size: 28} }, nil, nil, nil, nil)
			}, 600, 500)
			defer tt.Close()
			tt.Advance(time.Second)
			place, box := a.lyricScroll, scroll.Bounds()
			before := place.Y()
			if a.lyricBrowse || before <= 0 || place.MaxY() <= before {
				t.Fatalf("programmatic follow did not settle at an interior offset: y=%v browse=%v", before, a.lyricBrowse)
			}
			if method == "thumb" {
				bar := ui.Scrollbar{Box: box, View: box.H, Content: box.H + place.MaxY(), Offset: before, Style: sb}
				start, length := bar.Thumb()
				from := ui.Point{X: box.X + box.W - sb.TrackWidth/2, Y: start + length/2}
				tt.MoveTo(from)
				tt.Drag(from, ui.Point{X: from.X, Y: from.Y + 80})
			} else {
				tt.MoveTo(box.Center())
				key := ui.KeyPageDown
				if method == "arrow" {
					key = ui.KeyDown
				}
				tt.Key(0, key)
			}
			tt.Frame()
			browsed := place.Y()
			if !a.lyricBrowse || browsed <= before {
				t.Fatalf("%s: y=%v was %v, browse=%v", method, browsed, before, a.lyricBrowse)
			}
			a.pl.Seek(22 * time.Second)
			tt.Advance(time.Second)
			if place.Y() != browsed || a.lyricAt != 5 {
				t.Fatal("a lyric change displaced the browsed position")
			}
		})
	}
}

// A retained playing-row meter repaints when playback resumes and leaves no idle frames after pausing.
func TestQueueMeterRepaintsOnResume(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "Meter", Duration: 200000}})
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	defer out.Close()
	a.pl.PlaybackFade = func() bool { return false }
	a.pl.Attach(out)
	a.pl.TogglePlay()
	var scroll *ui.ScrollState
	at := -1
	tt := ui.NewTester(func() { a.queueTracks(&scroll, &at, palette{glass: true}) }, 380, 300)
	defer tt.Close()
	tt.Advance(time.Second)
	pausedPaint := a.rowBars.last
	if pausedPaint.IsZero() {
		t.Fatal("meter did not mount")
	}
	a.pl.TogglePlay()
	tt.Frame()
	if !a.rowBars.last.After(pausedPaint) {
		t.Fatal("resuming did not redraw the retained meter")
	}
	a.pl.TogglePlay()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("paused meter kept asking for frames")
	}
}

// The migration scrim consumes playback clicks and volume scrolling until copying ends.
func TestCacheMigrationBlocksPlayerPointer(t *testing.T) {
	a := playerHoverApp()
	a.cacheMoving, a.cacheMovePhase = true, cacheMoveCopying
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	play, volume := find(t, tt, "播放/暂停").Center(), find(t, tt, "音量").Center()
	before := a.volume
	tt.ClickAt(play)
	tt.Scroll(volume, 0, -80)
	if a.pl.Playing() || a.volume != before {
		t.Fatal("pointer input reached the player through the scrim")
	}
	a.cacheMoving, a.cacheMovePhase = false, cacheMoveDone
	a.refreshView()
	tt.Advance(time.Second)
	tt.Scroll(volume, 0, -80)
	if a.volume <= before {
		t.Fatal("the player remained blocked after migration finished")
	}
}

// Leaving the stage by shortcut dismisses its menu and returning keeps it closed.
func TestStageStyleMenuClosesOnPaneSwitch(t *testing.T) {
	a := lyricSizeTestApp()
	a.npPane, a.settings.LyricsStage = paneStage, true
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	if err := tt.Click("律动效果"); err != nil {
		t.Fatal(err)
	}
	if !a.stageStyleOpen {
		t.Fatal("stage menu did not open")
	}
	tt.Key(ui.Cmd, ui.Key1)
	if a.npPane != paneLyrics || a.stageStyleOpen {
		t.Fatal("leaving the stage kept its menu open")
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if _, found := tt.Find("律动效果菜单"); a.npPane != paneStage || a.stageStyleOpen || found {
		t.Fatal("returning to the stage reopened the menu")
	}
}
