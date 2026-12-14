package app

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Pending catalog and feed writes keep only the latest snapshot for each destination.
func TestHomeCacheWriterCoalescesByDestination(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var writer homeCacheWriter
		release := make(chan struct{})
		writer.submit(func() { <-release })
		synctest.Wait()

		catalog := homeCacheDestination{dir: "cache"}
		feedA := homeCacheDestination{dir: "cache", uid: 10, feed: true}
		feedB := homeCacheDestination{dir: "cache", uid: 20, feed: true}
		var wrote []string
		record := func(key homeCacheDestination, value string) {
			writer.submitTo(key, func() { wrote = append(wrote, value) })
		}
		record(catalog, "old catalog")
		record(feedA, "old A")
		record(feedB, "B")
		record(catalog, "new catalog")
		record(feedA, "new A")
		close(release)
		synctest.Wait()
		if want := []string{"new catalog", "new A", "B"}; !slices.Equal(wrote, want) {
			t.Fatalf("wrote %q, want %q", wrote, want)
		}
	})
}

// Home publishes the complete cached snapshot in one update and skips fresh requests.
func TestHomeCacheHydration(t *testing.T) {
	cache := player.NewCache(t.TempDir(), 8<<20)
	now := time.Now()
	cache.KeepHomeCatalog(player.CachedHomeCatalog{Featured: []qqmusic.Playlist{{ID: 1}}, FeaturedAt: now, Charts: []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 2}, Preview: []qqmusic.ChartLine{{First: "preview"}}}}, ChartsAt: now})
	cache.KeepHomeFeed(10, player.CachedHomeFeed{Daily: []qqmusic.Track{{ID: 3}}, DailyAt: now, RecPlaylists: []qqmusic.Playlist{{ID: 4}}, RecPlaylistsAt: now, SongShelves: []qqmusic.SongShelf{{Tracks: []qqmusic.Track{{ID: 5}}}}, SongShelvesAt: now})
	a := newTestApp()
	a.pl.Cache = cache
	a.profile = &qqmusic.Profile{UserID: 10}
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	a.loadHome()
	if len(a.featured)+len(a.daily) != 0 {
		t.Fatal("cache published before the UI update")
	}
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("cache hydration timed out")
	}
	if a.homeLoading || len(a.featured) != 1 || len(a.charts) != 1 || len(a.charts[0].Preview) != 1 || len(a.daily) != 1 || len(a.recPlaylists) != 1 || a.songShelves == nil || len(a.songShelves.shelves) != 1 {
		t.Fatal("fresh snapshot was not published atomically")
	}
}

// An open page used to keep yesterday's songs at midnight and label them with today's date.
func TestDailyRollover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		midnight := beijingMidnight(time.Now()).AddDate(0, 0, 1)
		time.Sleep(time.Until(midnight) - time.Minute)
		a := newTestApp()
		a.homeAt = time.Now()
		a.homeCache.dailyAt = a.homeAt
		a.daily = []qqmusic.Track{{ID: 1}}
		featured, charts, daily := homeFeatured, homeCharts, homeDaily
		defer func() { homeFeatured, homeCharts, homeDaily = featured, charts, daily }()
		homeFeatured = func(int) ([]qqmusic.Playlist, error) { return nil, nil }
		homeCharts = func() ([]qqmusic.Playlist, error) { return nil, nil }
		homeDaily = func() ([]qqmusic.Track, error) { return []qqmusic.Track{{ID: 2}}, nil }
		posted := make(chan func(), 3)
		a.postFn = func(fn func()) { posted <- fn }
		view := ui.NewTesterWith(a.watchDailyRollover, 100, 100, ui.TesterOptions{Now: time.Now()})
		defer view.Close()
		time.Sleep(time.Minute)
		view.Advance(time.Minute)
		synctest.Wait()
		if !a.homeLoading || a.dailyCardDate(time.Now()).Day() != midnight.Add(-time.Minute).Day() {
			t.Fatal("expected a refresh with yesterday's date retained until songs arrive")
		}
		for len(posted) > 0 {
			(<-posted)()
		}
		if a.daily[0].ID != 2 || a.dailyCardDate(time.Now()).Day() != midnight.Day() {
			t.Fatal("songs and date did not advance together")
		}
	})
}

// A pre-midnight reply used to be stamped with the next day's date and suppress the refresh.
func TestHomeLoadAcrossMidnight(t *testing.T) {
	// Clean up only after synctest has joined the background cache writer.
	dir := t.TempDir()
	for _, cached := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			midnight := beijingMidnight(time.Now()).AddDate(0, 0, 1)
			time.Sleep(time.Until(midnight) - time.Second)
			a := newTestApp()
			if cached {
				a.pl.Cache = player.NewCache(dir, 8<<20)
				a.homeCache.hydrated = true
			}
			featured, charts, daily := homeFeatured, homeCharts, homeDaily
			defer func() { homeFeatured, homeCharts, homeDaily = featured, charts, daily }()
			homeFeatured = func(int) ([]qqmusic.Playlist, error) { return []qqmusic.Playlist{{ID: 1}}, nil }
			homeCharts = func() ([]qqmusic.Playlist, error) { return []qqmusic.Playlist{{ID: 2}}, nil }
			homeDaily = func() ([]qqmusic.Track, error) {
				return []qqmusic.Track{{ID: int64(time.Now().In(beijing).Day())}}, nil
			}
			posted := make(chan func(), 8)
			a.postFn = func(fn func()) { posted <- fn }
			a.loadHome()
			synctest.Wait()
			time.Sleep(2 * time.Second)
			a.freshenHome()
			for range len(posted) {
				(<-posted)()
			}
			if !a.homeLoading || !a.homeCache.dailyAt.Before(midnight) {
				t.Fatalf("cached=%v: yesterday's reply marked fresh or no catch-up scheduled", cached)
			}
			synctest.Wait()
			for range len(posted) {
				(<-posted)()
			}
			if a.homeLoading || a.homeCache.dailyAt.Before(midnight) || len(a.daily) != 1 || a.daily[0].ID != int64(midnight.Day()) {
				t.Fatalf("cached=%v: daily songs did not catch up", cached)
			}
		})
	}
}

// A failed stale chart refresh leaves the cached chart visible without an error.
func TestHomeCacheStaleRefreshFailure(t *testing.T) {
	cache := player.NewCache(t.TempDir(), 8<<20)
	now := time.Now()
	cache.KeepHomeCatalog(player.CachedHomeCatalog{Featured: []qqmusic.Playlist{{ID: 1}}, FeaturedAt: now, Charts: []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 2}}}, ChartsAt: now.Add(-5 * time.Hour)})
	cache.KeepHomeFeed(0, player.CachedHomeFeed{Daily: []qqmusic.Track{{ID: 3}}, DailyAt: now})
	old := homeCharts
	defer func() { homeCharts = old }()
	started := make(chan struct{})
	release := make(chan struct{})
	homeCharts = func() ([]qqmusic.Playlist, error) { close(started); <-release; return nil, errors.New("offline") }
	a := newTestApp()
	a.pl.Cache = cache
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	a.loadHome()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("hydration timed out")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stale refresh did not start")
	}
	if len(a.charts) != 1 || a.charts[0].ID != 2 {
		t.Fatal("stale chart was hidden")
	}
	close(release)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("refresh timed out")
	}
	if a.homeLoading || a.homeErr != "" || len(a.charts) != 1 || a.charts[0].ID != 2 {
		t.Fatal("failed refresh lost cached content")
	}
}

// Fresh sidebar snapshots hydrate without a request, while a playlist change forces one.
func TestHomeSidebarCacheAndForcedRefresh(t *testing.T) {
	cache := player.NewCache(t.TempDir(), 8<<20)
	cache.KeepUserPlaylists(10, []qqmusic.Playlist{{ID: 1}}, nil)
	cache.KeepLikedIDs(10, []int64{2})
	oldLists, oldLikes := userPlaylists, readLikedIDs
	defer func() { userPlaylists, readLikedIDs = oldLists, oldLikes }()
	requests := make(chan struct{}, 2)
	userPlaylists = func(int64) ([]qqmusic.Playlist, []qqmusic.Playlist, error) {
		requests <- struct{}{}
		return []qqmusic.Playlist{{ID: 3}}, nil, nil
	}
	readLikedIDs = func(int64) ([]int64, error) { requests <- struct{}{}; return nil, nil }
	a := newTestApp()
	a.pl.Cache = cache
	a.profile = &qqmusic.Profile{UserID: 10}
	posted := make(chan func(), 4)
	a.postFn = func(fn func()) { posted <- fn }
	a.loadMine(10)
	a.loadLiked(10)
	for range 2 {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("sidebar hydration timed out")
		}
	}
	if len(a.mine) != 1 || a.mine[0].ID != 1 || !a.liked[2] {
		t.Fatal("sidebar cache did not hydrate")
	}
	select {
	case <-requests:
		t.Fatal("fresh sidebar cache fetched from network")
	default:
	}
	a.loadMineWithRefresh(10, true)
	select {
	case <-requests:
	case <-time.After(2 * time.Second):
		t.Fatal("forced refresh did not fetch")
	}
	// Drain both the optional cached publication and the network result before restoring hooks.
	for range 2 {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("forced refresh did not finish")
		}
	}
	if len(a.mine) != 1 || a.mine[0].ID != 3 {
		t.Fatal("forced refresh did not publish")
	}
}

// Switching accounts clears personal home state and isolates each account's cached feed.
func TestHomeCacheAccountIsolation(t *testing.T) {
	cache := player.NewCache(t.TempDir(), 8<<20)
	now := time.Now()
	cache.KeepHomeCatalog(player.CachedHomeCatalog{
		Featured:   []qqmusic.Playlist{{ID: 1, Name: "公共精选"}},
		FeaturedAt: now,
		Charts:     []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 2, Name: "公共榜"}}},
		ChartsAt:   now,
	})
	cache.KeepHomeFeed(10, player.CachedHomeFeed{
		Daily:          []qqmusic.Track{{ID: 101, Name: "用户A日推"}},
		DailyAt:        now,
		RecPlaylists:   []qqmusic.Playlist{{ID: 102, Name: "用户A歌单"}},
		RecPlaylistsAt: now,
		SongShelves:    []qqmusic.SongShelf{{Title: "用户A推荐", Tracks: []qqmusic.Track{{ID: 103}}}},
		SongShelvesAt:  now,
	})
	cache.KeepHomeFeed(20, player.CachedHomeFeed{
		Daily:          []qqmusic.Track{{ID: 201, Name: "用户B日推"}},
		DailyAt:        now,
		RecPlaylists:   []qqmusic.Playlist{{ID: 202, Name: "用户B歌单"}},
		RecPlaylistsAt: now,
		SongShelves:    []qqmusic.SongShelf{{Title: "用户B推荐", Tracks: []qqmusic.Track{{ID: 203}}}},
		SongShelvesAt:  now,
	})
	cache.KeepUserPlaylists(10, []qqmusic.Playlist{{ID: 11}}, nil)
	cache.KeepUserPlaylists(20, []qqmusic.Playlist{{ID: 21}}, nil)
	cache.KeepLikedIDs(10, []int64{101})
	cache.KeepLikedIDs(20, []int64{201})

	a := newTestApp()
	a.restored = true
	a.pl.Cache = cache
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }

	drainUntil := func(done func() bool) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for !done() {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for account hydration")
			}
		}
	}

	a.signedIn(&qqmusic.Profile{UserID: 10, Nickname: "A"})
	drainUntil(func() bool { return a.homeCache.hydrated && len(a.daily) == 1 && len(a.mine) == 1 && a.liked[101] })
	if a.daily[0].ID != 101 || a.recPlaylists[0].ID != 102 || a.songShelves.shelves[0].Tracks[0].ID != 103 {
		t.Fatalf("unexpected account A feed: daily=%+v rec=%+v", a.daily, a.recPlaylists)
	}

	a.signedIn(&qqmusic.Profile{UserID: 20, Nickname: "B"})
	if len(a.daily) != 0 || len(a.recPlaylists) != 0 || a.songShelves != nil {
		t.Fatal("switching accounts left the previous account's personal home data in memory")
	}
	drainUntil(func() bool { return a.homeCache.hydrated && len(a.daily) == 1 && len(a.mine) == 1 && a.liked[201] })
	if a.daily[0].ID != 201 || a.recPlaylists[0].ID != 202 || a.songShelves.shelves[0].Tracks[0].ID != 203 {
		t.Fatalf("account B hydrated wrong feed: daily=%+v rec=%+v", a.daily, a.recPlaylists)
	}
}

// Swapping song shelves ("换一批") always fetches fresh tracks and persists the replacement to disk.
func TestHomeSongShelfSwapPersistsToDisk(t *testing.T) {
	cache := player.NewCache(t.TempDir(), 8<<20)
	now := time.Now()
	cache.KeepHomeCatalog(player.CachedHomeCatalog{
		Featured:   []qqmusic.Playlist{{ID: 1}},
		FeaturedAt: now,
		Charts:     []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 2}}},
		ChartsAt:   now,
	})
	cache.KeepHomeFeed(10, player.CachedHomeFeed{
		Daily:          []qqmusic.Track{{ID: 3}},
		DailyAt:        now,
		RecPlaylists:   []qqmusic.Playlist{{ID: 4}},
		RecPlaylistsAt: now,
		SongShelves:    []qqmusic.SongShelf{{Title: "旧推荐", Tracks: []qqmusic.Track{{ID: 5}}}},
		SongShelvesAt:  now,
	})
	oldShelves := readSongShelves
	defer func() { readSongShelves = oldShelves }()
	readSongShelves = func() ([]qqmusic.SongShelf, error) {
		return []qqmusic.SongShelf{{Title: "新一批推荐", Tracks: []qqmusic.Track{{ID: 99, Name: "新歌"}}}}, nil
	}

	a := newTestApp()
	a.pl.Cache = cache
	a.profile = &qqmusic.Profile{UserID: 10}
	posted := make(chan func(), 8)
	a.postFn = func(fn func()) { posted <- fn }
	a.loadHome()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("hydration timed out")
	}
	a.loadSongShelves()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("swap timed out")
	}
	if a.songShelves == nil || len(a.songShelves.shelves) != 1 || a.songShelves.shelves[0].Title != "新一批推荐" {
		t.Fatalf("swap did not replace shelves: %+v", a.songShelves)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if feed, ok := cache.LookupHomeFeed(10); ok && len(feed.SongShelves) == 1 && feed.SongShelves[0].Title == "新一批推荐" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("swapped song shelves were not persisted to disk cache")
}

// Mounting the window before boot() runs (as on Windows) must not leave Home stuck on a Retry button while startup restore runs.
func TestBootRefreshesOutOfRetryView(t *testing.T) {
	oldRestore, oldRead := restoreLoginSession, readLoginAccount
	release := make(chan struct{})
	restoreLoginSession = func() (bool, error) { <-release; return false, nil }
	readLoginAccount = func() (*qqmusic.Profile, error) { return nil, nil }
	t.Cleanup(func() {
		close(release)
		restoreLoginSession, readLoginAccount = oldRestore, oldRead
	})

	a := newTestApp()
	a.settings = defaultSettings()
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	a.boot()
	tt.Frame()
	if tt.HasText("重试") {
		t.Fatal("home page stayed on the Retry button while boot() was running")
	}
}
