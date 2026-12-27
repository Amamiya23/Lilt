package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Same-ID feed updates must replace stale play counts and disabled daily rows, even alongside playback changes.
func TestHomeRefreshUpdatesPlaybackAndMetadata(t *testing.T) {
	a := songShelfApp()
	a.daily[0].Unavailable = true
	a.recPlaylists[0].PlayCount = 12345
	a.pl.Cue([]qqmusic.Track{{ID: 7, Name: "另一首歌", Duration: 180000}})
	tt := ui.NewTester(a.view, 1550, 950)
	defer tt.Close()
	tt.Advance(time.Second)
	if !tt.HasExactText(plays(12345)) {
		t.Fatal("missing initial play count")
	}

	a.daily = []qqmusic.Track{{ID: a.daily[0].ID, Name: a.daily[0].Name, Duration: 180000}}
	a.recPlaylists[0].PlayCount = 987654
	a.refreshView()
	a.pl.Seek(10 * time.Second)
	tt.Frame()
	if !tt.HasExactText(plays(987654)) || tt.HasExactText(plays(12345)) {
		t.Fatal("same-ID playlist retained its old play count")
	}
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	out.SetVolume(0)
	a.pl.Cue(a.daily)
	a.pl.Attach(out)
	a.pl.Seek(5 * time.Second)
	tt.Frame()
	if err := tt.Click(a.daily[0].Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Playing() || !tt.HasExactText("继续播放") {
		t.Fatal("updated daily row did not pause the current track and refresh its play button")
	}
}

// Each completed section is visible immediately and late replies from an older load are ignored.
func TestHomePublishesSectionsIndependently(t *testing.T) {
	a := newTestApp()
	a.homeGen, a.homeLoading = 1, true
	a.homeCache = homeCacheState{hydrated: true, fetchingFeatured: true, fetchingCharts: true, fetchingDaily: true, fetchingRecommended: true}
	at := time.Now()
	a.homeFeaturedAnswered(1, 0, at, []qqmusic.Playlist{{ID: 1}}, nil)
	if len(a.featured) != 1 || !a.homeLoading {
		t.Fatal("first section waited for the remaining requests")
	}
	a.homeChartsAnswered(1, 0, at, nil, errors.New("offline"))
	if a.homeCache.featuredAt != at || a.homeErr != "" || len(a.featured) != 1 {
		t.Fatal("one failed catalogue discarded a successful section")
	}
	a.homeDailyAnswered(1, 0, at, []qqmusic.Track{{ID: 2}}, time.Time{}, nil)
	a.homeRecommendedAnswered(1, 0, at, []qqmusic.Playlist{{ID: 3}}, nil)
	if a.homeLoading || len(a.daily) != 1 || len(a.recPlaylists) != 1 {
		t.Fatal("home did not finish after all sections answered")
	}
	a.homeGen++
	a.homeDailyAnswered(1, 0, at, []qqmusic.Track{{ID: 4}}, time.Time{}, nil)
	if a.daily[0].ID != 2 {
		t.Fatal("stale home result was applied")
	}
}

// Failed requests keep previously loaded songs and leave them eligible for another refresh.
func TestHomeFailuresPreserveLoadedSections(t *testing.T) {
	a := newTestApp()
	a.daily = []qqmusic.Track{{ID: 7}}
	a.homeLoading = true
	a.homeCache = homeCacheState{hydrated: true, fetchingFeatured: true, fetchingCharts: true, fetchingDaily: true}
	at, err := time.Now(), errors.New("offline")
	a.homeFeaturedAnswered(0, 0, at, nil, err)
	a.homeChartsAnswered(0, 0, at, nil, err)
	a.homeDailyAnswered(0, 0, at, nil, time.Time{}, err)
	if a.homeLoading || a.homeErr == "" || len(a.daily) != 1 || a.daily[0].ID != 7 || !a.homeCache.dailyAt.IsZero() {
		t.Fatal("failed refresh lost loaded data or was marked fresh")
	}
}

func TestHomeRequestsRunConcurrently(t *testing.T) {
	featured, charts, daily, recommended := homeFeatured, homeCharts, homeDaily, homeRecommended
	defer func() {
		homeFeatured, homeCharts, homeDaily, homeRecommended = featured, charts, daily, recommended
	}()
	started, finished := make(chan struct{}, 4), make(chan struct{}, 4)
	release := make(chan struct{})
	wait := func() {
		started <- struct{}{}
		<-release
		finished <- struct{}{}
	}
	homeFeatured = func(int) ([]qqmusic.Playlist, error) { wait(); return nil, nil }
	homeCharts = func() ([]qqmusic.Playlist, error) { wait(); return nil, nil }
	homeDaily = func() ([]qqmusic.Track, time.Time, error) { wait(); return nil, time.Time{}, nil }
	homeRecommended = func() ([]qqmusic.Playlist, error) { wait(); return nil, nil }
	defer func() {
		close(release)
		for range 4 {
			select {
			case <-finished:
			case <-time.After(2 * time.Second):
				t.Error("home request did not finish")
			}
		}
	}()
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.songShelves = &songShelfData{loading: true}
	a.loadHome()
	for range 4 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("a home request waited for another request to finish")
		}
	}
}

// Yesterday's songs used to survive a restart until 06:00 instead of expiring at Beijing midnight.
func TestDailyRenewed(t *testing.T) {
	at := func(day, hour, min int) time.Time { return time.Date(2026, 10, day, hour, min, 0, 0, beijing) }
	for _, c := range []struct {
		loaded, now time.Time
		want        bool
	}{
		{at(26, 23, 59), at(27, 0, 0), true},
		{at(26, 23, 0), at(27, 0, 30), true},
		{at(27, 0, 0), at(27, 23, 59), false},
		{at(27, 5, 59), at(27, 6, 1), false},
		{at(27, 6, 30), at(28, 5, 0), true},
		{at(27, 6, 30), at(29, 1, 0), true},
	} {
		if got := dailyRenewed(c.loaded, c.now); got != c.want {
			t.Errorf("loaded %v, now %v: renewed %v", c.loaded, c.now, got)
		}
		if homeFresh(1, c.loaded.UTC(), c.now, 0, true) == c.want {
			t.Errorf("unexpected daily cache freshness for %v at %v", c.loaded, c.now)
		}
	}

	// Beijing midnight falls at 09:00 in Los Angeles in October.
	la := time.FixedZone("PDT", -7*60*60)
	loaded := time.Date(2026, 10, 26, 23, 0, 0, 0, la)
	if dailyRenewed(loaded, time.Date(2026, 10, 27, 0, 30, 0, 0, la)) {
		t.Error("renewed at midnight in Los Angeles")
	}
	if !dailyRenewed(loaded, time.Date(2026, 10, 27, 9, 0, 0, 0, la)) {
		t.Error("not renewed at midnight in Beijing")
	}
}

// The record follows song changes using the player bar's cached cover, with a daily fallback.
func TestDailyRecordCurrentCover(t *testing.T) {
	a := newTestApp()
	tracks := []qqmusic.Track{
		{ID: 1, Album: qqmusic.Album{PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000first.jpg"}},
		{ID: 2, Album: qqmusic.Album{PicURL: "https://y.gtimg.cn/music/photo_new/T002R500x500M000second.jpg"}},
		{ID: 3},
	}
	now := time.Unix(1000, 0)
	a.art.now = func() time.Time { return now }
	for _, tr := range tracks[:2] {
		a.art.add(qqmusic.Sized(tr.Album.PicURL, 120), &artwork{})
	}
	// Keep the sleeve and the old label size local too, so a regression cannot fetch.
	for _, px := range []int{240, 400} {
		a.art.add(qqmusic.Sized(tracks[0].Album.PicURL, px), &artwork{})
	}
	tt := ui.NewTester(func() {
		a.dailyStack(tracks[:1], func() bool { return false }, ui.NewAnimated(1, ui.Animation{}))
	}, float32(stackWidth), float32(sleeveSize))
	for _, tc := range []struct {
		name string
		at   int
		want int
	}{
		{"no current song", -1, 0},
		{"first song", 0, 0},
		{"changed song while paused", 1, 1},
		{"missing current cover", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.at >= 0 {
				a.pl.Cue(tracks[tc.at : tc.at+1])
			}
			now = now.Add(time.Second)
			a.refreshView()
			tt.Frame()
			for i, tr := range tracks[:2] {
				art := a.art.art[qqmusic.Sized(tr.Album.PicURL, 120)]
				if got := art.used.Equal(now); got != (i == tc.want) {
					t.Errorf("song %d cover used=%t, want %t", i, got, i == tc.want)
				}
			}
			if len(a.art.busy) != 0 {
				t.Fatal("record requested an uncached image despite the player cover being cached")
			}
		})
	}
}
