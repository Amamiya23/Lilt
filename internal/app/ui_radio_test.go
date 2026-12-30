package app

import (
	"errors"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// A late first batch used to replace a newer queue, even after returning to the same mode.
func TestFMSelectionOrder(t *testing.T) {
	for _, change := range []string{"playQueue", "pause", "reselect"} {
		t.Run(change, func(t *testing.T) {
			a := newTestApp()
			a.profile = &qqmusic.Profile{UserID: 1}
			posts := make(chan func(), 1)
			a.postFn = func(fn func()) { posts <- fn }
			oldFM := personalFM
			defer func() { personalFM = oldFM }()
			calls := 0
			personalFM = func(string, bool) ([]qqmusic.Track, error) {
				calls++
				if change == "reselect" && calls == 1 {
					return nil, errors.New("old request failed")
				}
				return []qqmusic.Track{{ID: 10}, {ID: 11}, {ID: 12}}, nil
			}
			scene := qqmusic.FMScene{Mode: "7201", Name: "专注"}
			a.pl.PlayQueue([]qqmusic.Track{{ID: 1}}, 0)
			a.chooseFM(scene)
			first := wait(t, posts, "first scene")
			switch change {
			case "playQueue":
				a.pl.PlayQueue([]qqmusic.Track{{ID: 2}}, 0)
				first()
				if a.pl.Current().ID != 2 || a.pl.Radio() != "" {
					t.Fatal("late scene replaced the user's new queue")
				}
			case "pause":
				a.pl.TogglePlay()
				first()
				if a.pl.Playing() || a.pl.Current().ID != 1 {
					t.Fatal("late scene overrode pause")
				}
			case "reselect":
				a.chooseFM(fmScene(""))
				second := wait(t, posts, "different scene")
				a.chooseFM(scene)
				last := wait(t, posts, "same scene again")
				first()
				second()
				if a.fmDisplayScene() != scene || a.toast != "" || a.pl.Current().ID != 1 {
					t.Fatal("stale result consumed the pending scene")
				}
				last()
				if a.pl.Current().ID != 10 || a.fmDisplayScene() != scene {
					t.Fatal("newest scene did not start")
				}
			}
		})
	}
}

// A duplicate-only refill used to stop a listener waiting at the end of the queue.
func TestFMRefillDuplicates(t *testing.T) {
	for _, result := range []string{"newTrack", "allRepeated"} {
		t.Run(result, func(t *testing.T) {
			a := newTestApp()
			posts := make(chan func(), 1)
			a.postFn = func(fn func()) { posts <- fn }
			oldFM := personalFM
			defer func() { personalFM = oldFM }()
			calls := 0
			personalFM = func(_ string, refill bool) ([]qqmusic.Track, error) {
				calls++
				if !refill {
					t.Error("retry lost refill mode")
				}
				if calls == 3 && result == "newTrack" {
					return []qqmusic.Track{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}, nil
				}
				return []qqmusic.Track{{ID: 1}}, nil
			}
			a.pl.Cue([]qqmusic.Track{{ID: 1}})
			name := fmRadio(qqmusic.FMDefault)
			a.pl.AttachRadio(name, a.radioFeed(name))
			a.pl.Next()
			for attempt := 1; attempt <= 3; attempt++ {
				wait(t, posts, "refill")()
				if attempt < 3 && a.pl.Err() != "" {
					t.Fatalf("stopped after %d duplicate batches", attempt)
				}
			}
			if result == "newTrack" {
				if a.pl.Current().ID != 2 || len(a.pl.Queue()) != 4 || a.pl.Err() != "" {
					t.Fatalf("unexpected queue after retry: %v", a.pl.Queue())
				}
			} else if a.pl.Playing() || a.pl.Err() == "" || len(a.pl.Queue()) != 1 {
				t.Fatal("duplicate retries did not stop after three batches")
			}
		})
	}
}

// A successful cover fallback used to hide the full picker until the next login.
func TestFMRetryCoverFallback(t *testing.T) {
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 1}
	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldScenes := fetchFMScenes
	defer func() { fetchFMScenes = oldScenes }()
	cover := qqmusic.FMScene{Mode: "3147", Name: "热门"}
	full := qqmusic.FMScene{Mode: "7201", Name: "专注"}
	calls := 0
	fetchFMScenes = func() (*qqmusic.FMSceneList, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("offline")
		}
		group := qqmusic.FMGroup{Title: "场景", Scenes: []qqmusic.FMScene{cover}}
		if calls > 2 {
			group.Scenes = append(group.Scenes, full)
		}
		return &qqmusic.FMSceneList{Groups: []qqmusic.FMGroup{group}, Fallback: calls == 1}, nil
	}
	var picked qqmusic.FMScene
	tt := ui.NewTester(func() {
		a.fmChoices(34, func(scene qqmusic.FMScene) { picked = scene })
	}, 420, 300)
	defer tt.Close()
	pick := func(scene qqmusic.FMScene) {
		t.Helper()
		picked = qqmusic.FMScene{}
		tt.Frame()
		if err := tt.Click(scene.Name); err != nil || picked != scene {
			t.Fatalf("cannot select %v: picked %v, err %v", scene, picked, err)
		}
	}
	a.loadFMScenes()
	wait(t, posts, "cover picker")()
	a.action(a.loadFMScenes)()
	pick(cover)
	wait(t, posts, "failed refresh")()
	pick(cover)
	a.action(a.loadFMScenes)()
	wait(t, posts, "full picker")()
	pick(full)
	a.loadFMScenes()
	if a.fmLoading || calls != 3 {
		t.Fatal("complete picker was not cached")
	}
}

// Switching from the desktop picker keeps the playing queue until a new pool succeeds.
func TestFMSceneSwitch(t *testing.T) {
	a := catalogApp()
	a.profile = &qqmusic.Profile{UserID: 1}
	tracks := a.artists[7].profile.Songs
	a.pl.Cue(tracks[:3])
	a.pl.AttachRadio(fmRadio(qqmusic.FMDefault), func(func([]qqmusic.Track)) {})
	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldScenes, oldFM := fetchFMScenes, personalFM
	defer func() { fetchFMScenes, personalFM = oldScenes, oldFM }()
	scene := qqmusic.FMScene{Mode: "7201", Name: "专注"}
	fetchFMScenes = func() (*qqmusic.FMSceneList, error) {
		group := qqmusic.FMGroup{Title: "场景", Scenes: []qqmusic.FMScene{scene, fmScene("")}}
		return &qqmusic.FMSceneList{Groups: []qqmusic.FMGroup{group}}, nil
	}
	personalFM = func(mode string, refill bool) ([]qqmusic.Track, error) {
		if refill {
			t.Error("scene switch requested a refill")
		}
		if mode == scene.Mode {
			return tracks[3:], nil
		}
		return nil, errors.New("offline")
	}
	tt := ui.NewTester(a.view, 1200, 850)
	defer tt.Close()
	a.show(route{page: pageFM})
	wait(t, posts, "FM picker")()
	tt.Frame()
	if err := tt.Click(scene.Name); err != nil {
		t.Fatal(err)
	}
	if a.pl.Current().ID != tracks[0].ID {
		t.Fatal("switch interrupted the previous queue before the response")
	}
	wait(t, posts, "scene start")()
	tt.Frame()
	if a.fmDisplayScene() != scene || a.pl.Current().ID != tracks[3].ID {
		t.Fatalf("new scene %q, current %v", a.pl.Radio(), a.pl.Current())
	}
	if err := tt.Click(fmScene("").Name); err != nil {
		t.Fatal(err)
	}
	wait(t, posts, "failed switch")()
	tt.Frame()
	if a.radioStarting() != "" || a.fmDisplayScene() != scene || a.pl.Current().ID != tracks[3].ID || len(a.pl.Queue()) != 3 {
		t.Fatal("failed switch lost the playing scene or queue")
	}
}

// A restored FM queue must refill its original pool even before the picker loads.
// A lone VIP recommendation used to end the stream for free listeners.
func TestFMRestoredSceneRefill(t *testing.T) {
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.membership = membershipState{userID: 1, level: qqmusic.MembershipFree}
	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldFM := personalFM
	defer func() { personalFM = oldFM }()
	calls := 0
	personalFM = func(mode string, refill bool) ([]qqmusic.Track, error) {
		if mode != "6097" || !refill {
			t.Errorf("unexpected request: mode=%s refill=%v", mode, refill)
		}
		calls++
		return []qqmusic.Track{{ID: int64(calls + 1), PaidPlay: calls == 1}}, nil
	}
	a.pl.Cue([]qqmusic.Track{{ID: 1}})
	const name = "fm:6097:国风"
	a.pl.AttachRadio(name, a.radioFeed(name))
	wait(t, posts, "paid track")()
	wait(t, posts, "retry")()
	if q := a.pl.Queue(); len(q) != 2 || q[1].ID != 3 || a.fmDisplayScene().Name != "国风" {
		t.Fatalf("refilled %q with %v", a.pl.Radio(), q)
	}
}

func sampleFMScenes() *qqmusic.FMSceneList {
	return &qqmusic.FMSceneList{
		Groups: []qqmusic.FMGroup{
			{
				Title: "推荐模式",
				Scenes: []qqmusic.FMScene{
					{Mode: qqmusic.FMDefault, Name: "默认模式"},
					{Mode: qqmusic.FMExplore, Name: "探索"},
					{Mode: qqmusic.FMFamiliar, Name: "熟悉"},
				},
			},
			{
				Title: "音乐风格",
				Scenes: []qqmusic.FMScene{
					{Mode: "6097", Name: "国风"},
					{Mode: "6098", Name: "流行"},
					{Mode: "6099", Name: "摇滚"},
					{Mode: "6100", Name: "民谣"},
					{Mode: "6101", Name: "ACG"},
					{Mode: "6102", Name: "电子"},
					{Mode: "6103", Name: "R&B"},
					{Mode: "6104", Name: "爵士"},
					{Mode: "6105", Name: "轻音乐"},
					{Mode: "6106", Name: "说唱"},
				},
			},
			{
				Title: "生活场景",
				Scenes: []qqmusic.FMScene{
					{Mode: "7201", Name: "专注"},
					{Mode: "7202", Name: "通勤"},
					{Mode: "7203", Name: "睡眠"},
					{Mode: "7204", Name: "运动"},
					{Mode: "7205", Name: "咖啡馆"},
					{Mode: "7206", Name: "驾驶"},
					{Mode: "7207", Name: "深夜"},
					{Mode: "7208", Name: "放松"},
				},
			},
		},
	}
}

// Desktop Now Playing's split FM chip switches scenes via its popover and exits via its close button.
func TestFMNowPlayingSwitch(t *testing.T) {
	a := catalogApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.fmScenes = sampleFMScenes()
	tracks := a.artists[7].profile.Songs
	a.pl.Cue(tracks[:3])
	a.pl.SetLyrics(nil)
	a.pl.AttachRadio(fmRadio(qqmusic.FMDefault), func(func([]qqmusic.Track)) {})
	a.nowPlaying = true

	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldFM := personalFM
	defer func() { personalFM = oldFM }()
	personalFM = func(mode string, refill bool) ([]qqmusic.Track, error) {
		if mode != "7201" || refill {
			t.Errorf("unexpected FM request: mode=%q refill=%v", mode, refill)
		}
		return tracks[3:], nil
	}

	tt := ui.NewTester(a.view, 1200, 820)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("切换电台模式"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("专注"); err != nil {
		t.Fatal(err)
	}
	wait(t, posts, "FM scene")()
	tt.Frame()
	if a.fmDisplayScene().Mode != "7201" || a.pl.Current().ID != tracks[3].ID {
		t.Fatalf("Now Playing switch failed: radio=%q current=%v", a.pl.Radio(), a.pl.Current())
	}
	if err := tt.Click("退出电台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Radio() != "" {
		t.Fatalf("exit from Now Playing failed: %q", a.pl.Radio())
	}
}

// Mobile Now Playing can open the FM mode sheet directly over the player and exit FM from its header.
func TestMobileNowPlayingRadioSwitchAndSheetExit(t *testing.T) {
	a := mobileArtPlayerApp(4)
	a.profile = &qqmusic.Profile{UserID: 1}
	a.fmScenes = sampleFMScenes()
	a.pl.AttachRadio("fm:6097:国风", func(func([]qqmusic.Track)) {})
	a.nowPlaying = true

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if err := tt.Click("切换电台模式"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if !a.fmSheetOpen {
		t.Fatal("tapping FM chip in Now Playing did not open the mode sheet")
	}
	if err := tt.Click("退出电台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if a.fmSheetOpen || a.pl.Radio() != "" {
		t.Fatalf("sheet header exit failed: open=%v radio=%q", a.fmSheetOpen, a.pl.Radio())
	}
}

// Switching channels keeps the current channel active until the new pool returns playable tracks,
// and keeps the mobile sheet open on failure so the listener can retry without reopening it.
func TestFMSwitchKeepsActiveUntilSuccess(t *testing.T) {
	a := mobileBrowseFixture(pageHome)
	a.fmScenes = sampleFMScenes()
	tracks := a.artists[7].profile.Songs
	a.pl.Cue(tracks[:3])
	a.pl.AttachRadio("fm:6097:国风", func(func([]qqmusic.Track)) {})
	a.fmSheetOpen = true

	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldFM := personalFM
	defer func() { personalFM = oldFM }()
	calls := 0
	personalFM = func(mode string, refill bool) ([]qqmusic.Track, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("offline")
		}
		return tracks[3:], nil
	}

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)

	if err := tt.Click("专注"); err != nil {
		t.Fatal(err)
	}
	if a.fmSceneStatus("6097") != fmScenePaused || a.fmSceneStatus("7201") != fmSceneTuning {
		t.Fatalf("expected old channel active and target tuning: old=%v target=%v", a.fmSceneStatus("6097"), a.fmSceneStatus("7201"))
	}
	if !a.fmSheetOpen {
		t.Fatal("sheet closed before switch succeeded")
	}
	wait(t, posts, "failed switch")()
	tt.Frame()
	if !a.fmSheetOpen || a.fmSceneStatus("6097") != fmScenePaused || a.fmSceneStatus("7201") != fmSceneIdle {
		t.Fatalf("failed switch should keep sheet open on old channel: open=%v old=%v target=%v", a.fmSheetOpen, a.fmSceneStatus("6097"), a.fmSceneStatus("7201"))
	}
	if err := tt.Click("专注"); err != nil {
		t.Fatal(err)
	}
	wait(t, posts, "succeeded switch")()
	tt.Advance(500 * time.Millisecond)
	if a.fmSheetOpen || a.fmSceneStatus("7201") == fmSceneIdle || a.fmSceneStatus("6097") != fmSceneIdle {
		t.Fatalf("succeeded switch should close sheet and transfer selection: open=%v old=%v target=%v", a.fmSheetOpen, a.fmSceneStatus("6097"), a.fmSceneStatus("7201"))
	}
}

// NM_FRAMES renders the redesigned desktop and mobile FM views for visual review.
func TestFMDesignFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		a := catalogApp()
		a.settings = defaultSettings()
		a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
		a.fmScenes = sampleFMScenes()
		tracks := a.artists[7].profile.Songs
		fmTints := []s.Color{s.RGB(62, 118, 148), s.RGB(178, 94, 134), s.RGB(204, 152, 76), s.RGB(84, 144, 110)}
		for i := range tracks {
			url := "fm-cover-" + string(rune('0'+i%len(fmTints)))
			tracks[i].Album.PicURL = url
			seedMobileCover(a, url, fmTints[i%len(fmTints)])
			for _, px := range []int{120, 240, 400, 600} {
				a.art.art[qqmusic.Sized(url, px)] = &artwork{
					bmp: solidBitmap(fmTints[i%len(fmTints)]), backdrop: solidBitmap(fmTints[i%len(fmTints)]),
					tint: fmTints[i%len(fmTints)], ready: artBackdrop,
				}
			}
		}
		a.pl.Cue(tracks[:4])
		a.pl.AttachRadio("fm:6097:国风", func(func([]qqmusic.Track)) {})
		a.route = route{page: pageFM}

		tt := ui.NewTester(a.view, 1200, 920)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "desktop-fm-"+suffix+".png", tt)
		tt.Close()
	}

	// Desktop FM idle state
	{
		a := catalogApp()
		a.settings = defaultSettings()
		a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
		a.fmScenes = sampleFMScenes()
		a.route = route{page: pageFM}
		tt := ui.NewTester(a.view, 1200, 920)
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "desktop-fm-idle-light.png", tt)
		tt.Close()
	}

	// Desktop Now Playing with FM mode switcher popover open
	{
		a := catalogApp()
		a.settings = defaultSettings()
		a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
		a.fmScenes = sampleFMScenes()
		tracks := a.artists[7].profile.Songs
		tracks[0].Album.PicURL = "fm-cover"
		for _, px := range []int{240, 400, 600, 800} {
			a.art.art[qqmusic.Sized("fm-cover", px)] = &artwork{
				bmp: solidBitmap(s.RGB(62, 118, 148)), backdrop: solidBitmap(s.RGB(36, 68, 92)),
				tint: s.RGB(62, 118, 148), ready: artBackdrop,
			}
		}
		a.pl.Cue(tracks[:3])
		a.pl.SetLyrics(nil)
		a.pl.AttachRadio("fm:6097:国风", func(func([]qqmusic.Track)) {})
		a.nowPlaying = true
		tt := ui.NewTester(a.view, 1200, 820)
		tt.SetDark(true)
		tt.Advance(time.Second)
		if err := tt.Click("切换电台模式"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		saveSettingsFrame(t, "desktop-np-fm-popover.png", tt)
		tt.Close()
	}

	// Mobile FM bottom sheet in both appearances
	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		a := mobileBrowseFixture(pageHome)
		a.fmScenes = sampleFMScenes()
		a.pl.Cue(a.daily[:3])
		a.pl.AttachRadio("fm:6097:国风", func(func([]qqmusic.Track)) {})
		a.fmSheetOpen = true
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, "mobile-fm-sheet-"+suffix+".png", tt)
		tt.Close()
	}
}
