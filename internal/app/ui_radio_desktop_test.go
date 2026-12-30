package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The redesigned desktop radio keeps API groups and unknown items, shows the
// old channel until a switch succeeds, and mode labels (such as 默认) stay clickable.
func TestDesktopRadioDynamicGroups(t *testing.T) {
	a := catalogApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1}
	unknown := qqmusic.FMScene{Mode: "9999", Name: "隐藏频道"}
	a.fmScenes = &qqmusic.FMSceneList{Groups: []qqmusic.FMGroup{
		{Title: "推荐模式", Scenes: []qqmusic.FMScene{
			{Mode: qqmusic.FMDefault, Name: "默认模式"},
			{Mode: qqmusic.FMExplore, Name: "探索"},
			{Mode: qqmusic.FMFamiliar, Name: "熟悉"},
		}},
		{Title: "音乐风格", Scenes: []qqmusic.FMScene{{Mode: "6097", Name: "国风"}}},
		{Title: "自定义分组", Scenes: []qqmusic.FMScene{unknown}},
		{Title: "生活场景", Scenes: []qqmusic.FMScene{{Mode: "7201", Name: "专注"}}},
	}}
	tracks := a.artists[7].profile.Songs
	a.pl.Cue(tracks[:3])
	a.pl.AttachRadio("fm:6097:国风", func(func([]qqmusic.Track)) {})

	posts := make(chan func(), 1)
	a.postFn = func(fn func()) { posts <- fn }
	oldFM := personalFM
	defer func() { personalFM = oldFM }()
	personalFM = func(mode string, refill bool) ([]qqmusic.Track, error) {
		if refill {
			t.Error("scene switch requested a refill")
		}
		if mode == unknown.Mode {
			return tracks[3:6], nil
		}
		return tracks[4:7], nil
	}

	tt := ui.NewTester(a.view, 1160, 820)
	defer tt.Close()
	a.show(route{page: pageFM})
	tt.Advance(time.Second)
	tt.Frame()

	if _, ok := tt.Find("自定义分组"); !ok {
		t.Fatal("unknown API group did not render")
	}
	if err := tt.Click("隐藏频道"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.fmSceneStatus("6097") != fmScenePaused || a.fmSceneStatus(unknown.Mode) != fmSceneTuning {
		t.Fatalf("pending switch state: old=%v target=%v", a.fmSceneStatus("6097"), a.fmSceneStatus(unknown.Mode))
	}
	if a.pl.Current().ID != tracks[0].ID {
		t.Fatal("switch interrupted the previous queue before the response")
	}
	wait(t, posts, "unknown scene")()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if a.pl.Radio() != fmRadio(unknown.Mode)+":隐藏频道" || a.pl.Current().ID != tracks[3].ID {
		t.Fatalf("unknown scene did not start: radio=%q current=%v", a.pl.Radio(), a.pl.Current())
	}
	if a.fmSceneStatus(unknown.Mode) == fmSceneIdle || a.fmSceneStatus("6097") != fmSceneIdle {
		t.Fatalf("scene selection was not exclusive: unknown=%v old=%v", a.fmSceneStatus(unknown.Mode), a.fmSceneStatus("6097"))
	}

	if err := tt.Click("默认"); err != nil {
		t.Fatalf("visible default mode label was not clickable: %v", err)
	}
	tt.Frame()
	wait(t, posts, "default scene")()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if a.pl.Radio() != fmRadio(qqmusic.FMDefault) || a.pl.Current().ID != tracks[4].ID {
		t.Fatalf("default mode did not start: radio=%q current=%v", a.pl.Radio(), a.pl.Current())
	}
}

// Signed-out desktop radio keeps the private-radio hero and login action
// instead of showing scene choices that cannot play without an account.
func TestDesktopRadioSignedOut(t *testing.T) {
	a := catalogApp()
	a.settings = defaultSettings()
	a.fmScenes = sampleFMScenes()
	a.route = route{page: pageFM}
	tt := ui.NewTester(a.view, 1000, 760)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("登录后收听"); !ok {
		t.Fatal("signed-out radio page missing login action")
	}
	if _, ok := tt.Find("专注"); ok {
		t.Fatal("signed-out radio page showed scene choices")
	}
	if _, ok := tt.Find("退出电台"); ok {
		t.Fatal("signed-out idle radio page showed exit action")
	}
}
