package app

import (
	"errors"
	"math"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

func fullHomeCache(t *testing.T, uid int64, now time.Time) *player.Cache {
	t.Helper()
	cache := player.NewCache(t.TempDir(), 8<<20)
	featured := make([]qqmusic.Playlist, 6)
	for i := range featured {
		featured[i] = qqmusic.Playlist{ID: 100 + int64(i), Name: "缓存精选"}
	}
	charts := make([]player.CachedChart, 6)
	for i := range charts {
		charts[i] = player.CachedChart{
			Playlist: qqmusic.Playlist{ID: 200 + int64(i), Name: "缓存榜单"},
			Preview:  []qqmusic.ChartLine{{First: "榜单歌曲"}},
		}
	}
	if !cache.KeepHomeCatalog(player.CachedHomeCatalog{Featured: featured, FeaturedAt: now, Charts: charts, ChartsAt: now}) {
		t.Fatal("failed to seed home catalog")
	}
	daily := make([]qqmusic.Track, 5)
	for i := range daily {
		daily[i] = qqmusic.Track{ID: 300 + int64(i), Name: "缓存日推", Artists: []qqmusic.Artist{{Name: "歌手"}}, Duration: 180000}
	}
	rec := make([]qqmusic.Playlist, 6)
	for i := range rec {
		rec[i] = qqmusic.Playlist{ID: 400 + int64(i), Name: "缓存推荐歌单"}
	}
	shelves := []qqmusic.SongShelf{
		{Title: "缓存推荐一", Tracks: daily},
		{Title: "缓存推荐二", Tracks: daily[:3]},
	}
	if !cache.KeepHomeFeed(uid, player.CachedHomeFeed{Daily: daily, DailyAt: now, RecPlaylists: rec, RecPlaylistsAt: now, SongShelves: shelves, SongShelvesAt: now}) {
		t.Fatal("failed to seed account home feed")
	}
	return cache
}

func stubHomeSidebarReads(t *testing.T) (chan struct{}, chan struct{}) {
	t.Helper()
	oldLists, oldLikes := userPlaylists, readLikedIDs
	listsDone, likesDone := make(chan struct{}, 1), make(chan struct{}, 1)
	userPlaylists = func(int64) ([]qqmusic.Playlist, []qqmusic.Playlist, error) {
		listsDone <- struct{}{}
		return nil, nil, nil
	}
	readLikedIDs = func(int64) ([]int64, error) {
		likesDone <- struct{}{}
		return nil, nil
	}
	t.Cleanup(func() { userPlaylists, readLikedIDs = oldLists, oldLikes })
	return listsDone, likesDone
}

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

func stubRolloverRecommendations(t *testing.T) {
	t.Helper()
	recommended, shelves := homeRecommended, readSongShelves
	t.Cleanup(func() { homeRecommended, readSongShelves = recommended, shelves })
	homeRecommended = func() ([]qqmusic.Playlist, error) { return []qqmusic.Playlist{{ID: 4}}, nil }
	readSongShelves = func() ([]qqmusic.SongShelf, error) {
		return []qqmusic.SongShelf{{Title: "推荐", Tracks: []qqmusic.Track{{ID: 5}}}}, nil
	}
}

// An open page used to keep yesterday's songs at midnight and label them with today's date.
func TestDailyRollover(t *testing.T) {
	stubRolloverRecommendations(t)
	synctest.Test(t, func(t *testing.T) {
		midnight := beijingMidnight(time.Now()).AddDate(0, 0, 1)
		time.Sleep(time.Until(midnight) - time.Minute)
		a := newTestApp()
		a.homeCache.dailyAt = time.Now()
		a.homeCache.hydrated = true
		a.homeCache.uid = 1
		a.profile = &qqmusic.Profile{UserID: 1}
		a.daily = []qqmusic.Track{{ID: 1}}
		featured, charts, daily := homeFeatured, homeCharts, homeDaily
		defer func() { homeFeatured, homeCharts, homeDaily = featured, charts, daily }()
		homeFeatured = func(int) ([]qqmusic.Playlist, error) { return nil, nil }
		homeCharts = func() ([]qqmusic.Playlist, error) { return nil, nil }
		homeDaily = func() ([]qqmusic.Track, time.Time, error) { return []qqmusic.Track{{ID: 2}}, time.Time{}, nil }
		posted := make(chan func(), 8)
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

// Old cached daily lists without the trusted timestamp marker refresh instead of keeping a stale midnight snapshot.
func TestLegacyDailyCacheIsNotTrusted(t *testing.T) {
	now := time.Now()
	a := newTestApp()
	a.homeGen = 1
	a.applyHomeSnapshot(1, &qqmusic.Profile{UserID: 10}, player.CachedHomeCatalog{}, player.CachedHomeFeed{
		Daily: []qqmusic.Track{{ID: 1}}, DailyAt: now,
	})
	if len(a.daily) != 1 || !a.homeCache.dailyAt.IsZero() {
		t.Fatalf("legacy daily cache was trusted: daily=%v dailyAt=%v", a.daily, a.homeCache.dailyAt)
	}
}

// A daily list QQ generated the previous day must keep its old date right after midnight and retry until the server updates.
func TestDailyRolloverRetriesStaleServerList(t *testing.T) {
	stubRolloverRecommendations(t)
	synctest.Test(t, func(t *testing.T) {
		midnight := beijingMidnight(time.Now()).AddDate(0, 0, 1)
		time.Sleep(time.Until(midnight))
		a := newTestApp()
		a.profile = &qqmusic.Profile{UserID: 1}
		a.homeCache = homeCacheState{hydrated: true, uid: 1, fetchingDaily: true, featuredAt: time.Now(), chartsAt: time.Now(), playlistsAt: time.Now(), shelvesAt: time.Now()}
		a.homeCache.dailyAt = midnight.Add(-time.Hour)
		a.daily = []qqmusic.Track{{ID: 1}}
		a.homeDailyAnswered(0, 1, time.Now(), []qqmusic.Track{{ID: 1}}, midnight.Add(-23*time.Hour), nil)
		if !dailyRenewed(a.homeCache.dailyAt, time.Now()) || a.homeCache.dailyRetryAt.IsZero() || a.dailyCardDate(time.Now()).Day() != midnight.AddDate(0, 0, -1).Day() {
			t.Fatalf("stale server daily was marked fresh: dailyAt=%v retryAt=%v", a.homeCache.dailyAt, a.homeCache.dailyRetryAt)
		}

		featured, charts, daily := homeFeatured, homeCharts, homeDaily
		defer func() { homeFeatured, homeCharts, homeDaily = featured, charts, daily }()
		homeFeatured = func(int) ([]qqmusic.Playlist, error) { return nil, nil }
		homeCharts = func() ([]qqmusic.Playlist, error) { return nil, nil }
		calls := 0
		homeDaily = func() ([]qqmusic.Track, time.Time, error) {
			calls++
			return []qqmusic.Track{{ID: 2}}, midnight.Add(9 * time.Minute), nil
		}
		posted := make(chan func(), 8)
		a.postFn = func(fn func()) { posted <- fn }
		view := ui.NewTesterWith(a.watchDailyRollover, 100, 100, ui.TesterOptions{Now: time.Now()})
		defer view.Close()
		view.Advance(dailyRetryInterval)
		synctest.Wait()
		for len(posted) > 0 {
			(<-posted)()
		}
		if calls != 1 || a.daily[0].ID != 2 || dailyRenewed(a.homeCache.dailyAt, time.Now()) || !a.homeCache.dailyRetryAt.IsZero() {
			t.Fatalf("daily retry did not replace the stale list: calls=%d daily=%v dailyAt=%v retryAt=%v", calls, a.daily, a.homeCache.dailyAt, a.homeCache.dailyRetryAt)
		}
	})
}

// A pre-midnight reply used to be stamped with the next day's date and suppress the refresh.
func TestHomeLoadAcrossMidnight(t *testing.T) {
	stubRolloverRecommendations(t)
	// Clean up only after synctest has joined the background cache writer.
	dir := t.TempDir()
	for _, cached := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			midnight := beijingMidnight(time.Now()).AddDate(0, 0, 1)
			time.Sleep(time.Until(midnight) - time.Second)
			a := newTestApp()
			a.profile = &qqmusic.Profile{UserID: 1}
			if cached {
				a.pl.Cache = player.NewCache(dir, 8<<20)
				a.homeCache.hydrated = true
				a.homeCache.uid = 1
			}
			featured, charts, daily := homeFeatured, homeCharts, homeDaily
			defer func() { homeFeatured, homeCharts, homeDaily = featured, charts, daily }()
			homeFeatured = func(int) ([]qqmusic.Playlist, error) { return []qqmusic.Playlist{{ID: 1}}, nil }
			homeCharts = func() ([]qqmusic.Playlist, error) { return []qqmusic.Playlist{{ID: 2}}, nil }
			homeDaily = func() ([]qqmusic.Track, time.Time, error) {
				return []qqmusic.Track{{ID: int64(time.Now().In(beijing).Day())}}, time.Time{}, nil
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
	cache.KeepHomeCatalog(player.CachedHomeCatalog{Featured: []qqmusic.Playlist{{ID: 1}}, FeaturedAt: now, Charts: []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 2}}}, ChartsAt: now.Add(-7 * time.Hour)})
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

// Local account identity publishes the complete cached Home at once and same-account validation keeps its place.
func TestHomeBootShowsFullCachedAccountBeforeValidation(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		t.Run(map[bool]string{false: "desktop", true: "mobile"}[mobile], func(t *testing.T) {
			now := time.Now()
			cache := fullHomeCache(t, 10, now)
			local := &qqmusic.Profile{UserID: 10, Nickname: "本地听众"}
			verified := &qqmusic.Profile{UserID: 10, Nickname: "联网听众"}
			gate := make(chan struct{})
			oldRestore, oldLocal, oldRead := restoreLoginSession, readLocalLoginAccount, readLoginAccount
			restoreLoginSession = func() (bool, error) { return true, nil }
			readLocalLoginAccount = func() *qqmusic.Profile { return local }
			readLoginAccount = func() (*qqmusic.Profile, error) {
				<-gate
				return verified, nil
			}
			t.Cleanup(func() {
				restoreLoginSession, readLocalLoginAccount, readLoginAccount = oldRestore, oldLocal, oldRead
			})
			listsDone, likesDone := stubHomeSidebarReads(t)
			oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves := homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves
			contentCalls := make(chan string, 5)
			homeFeatured = func(int) ([]qqmusic.Playlist, error) { contentCalls <- "featured"; return nil, nil }
			homeCharts = func() ([]qqmusic.Playlist, error) { contentCalls <- "charts"; return nil, nil }
			homeDaily = func() ([]qqmusic.Track, time.Time, error) { contentCalls <- "daily"; return nil, time.Time{}, nil }
			homeRecommended = func() ([]qqmusic.Playlist, error) { contentCalls <- "recommended"; return nil, nil }
			readSongShelves = func() ([]qqmusic.SongShelf, error) { contentCalls <- "shelves"; return nil, nil }
			t.Cleanup(func() {
				homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves = oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves
			})

			a := newTestApp()
			a.settings = defaultSettings()
			a.mobile = mobile
			a.pl.Cache = cache
			posts := make(chan func(), 16)
			a.postFn = func(fn func()) { posts <- fn }
			a.boot()
			preview := wait(t, posts, "full cached account preview")
			preview()
			if len(posts) != 0 {
				t.Fatal("public cache was published alongside or after the account snapshot")
			}
			if a.profile != nil || a.profileVerified || a.homeProfile() == nil || a.homeProfile().Nickname != "本地听众" ||
				len(a.featured) == 0 || len(a.charts) == 0 || len(a.daily) == 0 || len(a.recPlaylists) == 0 ||
				a.songShelves == nil || len(a.songShelves.shelves) == 0 || a.homeLoading {
				t.Fatal("local session did not publish the complete cached account snapshot")
			}
			if len(contentCalls) != 0 {
				t.Fatal("fresh account cache started a content request")
			}
			width, height := float32(1180), float32(780)
			if mobile {
				width, height = 390, 844
			}
			tt := ui.NewTester(a.view, width, height)
			defer tt.Close()
			tt.Frame()
			if !tt.HasText("每日推荐") || !tt.HasText("缓存推荐一") {
				t.Fatal("cached personal Home sections were not rendered")
			}
			tt.Scroll(ui.Point{X: width * 0.6, Y: height * 0.6}, 0, 280)
			tt.Advance(time.Second)
			tt.Frame()
			scrollY := a.pageState().scroll.Y()
			if scrollY <= 0 {
				t.Fatal("cached account Home did not scroll")
			}
			homeGen, shelves := a.homeGen, a.songShelves

			close(gate)
			wait(t, posts, "same-account validation")()
			wait(t, listsDone, "sidebar list read")
			wait(t, likesDone, "liked-song read")
			for range 2 {
				wait(t, posts, "sidebar cache answer")()
			}
			tt.Frame()
			if a.profile != verified || !a.profileVerified || a.homeGen != homeGen || a.songShelves != shelves {
				t.Fatal("same-account validation rebuilt or replaced the cached Home")
			}
			if math.Abs(float64(a.pageState().scroll.Y()-scrollY)) > 1 {
				t.Fatal("same-account validation moved the Home scroll position")
			}
			if len(contentCalls) != 0 {
				t.Fatal("validation of a fresh account cache started a content request")
			}
		})
	}
}

// Fresh cached sections avoid all Home content requests, including after foreground refresh checks.
func TestHomeFreshCacheSkipsRequests(t *testing.T) {
	now := time.Now()
	cache := fullHomeCache(t, 10, now)
	oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves := homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves
	calls := make(chan string, 1)
	homeFeatured = func(int) ([]qqmusic.Playlist, error) { calls <- "featured"; return nil, nil }
	homeCharts = func() ([]qqmusic.Playlist, error) { calls <- "charts"; return nil, nil }
	homeDaily = func() ([]qqmusic.Track, time.Time, error) { calls <- "daily"; return nil, time.Time{}, nil }
	homeRecommended = func() ([]qqmusic.Playlist, error) { calls <- "recommended"; return nil, nil }
	readSongShelves = func() ([]qqmusic.SongShelf, error) { calls <- "shelves"; return nil, nil }
	t.Cleanup(func() {
		homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves = oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves
	})

	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 10}
	a.pl.Cache = cache
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }
	a.loadHome()
	wait(t, posts, "cache hydration")()
	if !a.homeCache.hydrated || a.homeLoading || len(a.daily) == 0 || a.songShelves == nil {
		t.Fatal("fresh cache did not hydrate")
	}
	a.freshenHome()
	a.show(route{page: pageHome})
	if len(calls) != 0 {
		t.Fatal("fresh cache made a content request")
	}
}

// A temporary validation failure keeps the local preview, while retry promotes it without rebuilding Home.
func TestHomeAccountRestoreNetworkFailureKeepsPreview(t *testing.T) {
	now := time.Now()
	cache := fullHomeCache(t, 10, now)
	local := &qqmusic.Profile{UserID: 10, Nickname: "本地听众"}
	verified := &qqmusic.Profile{UserID: 10, Nickname: "联网听众"}
	oldRestore, oldLocal, oldRead := restoreLoginSession, readLocalLoginAccount, readLoginAccount
	defer func() { restoreLoginSession, readLocalLoginAccount, readLoginAccount = oldRestore, oldLocal, oldRead }()
	restoreLoginSession = func() (bool, error) { return true, nil }
	readLocalLoginAccount = func() *qqmusic.Profile { return local }
	replies := make(chan accountRestoreReply, 2)
	replies <- accountRestoreReply{err: errors.New("offline")}
	replies <- accountRestoreReply{profile: verified}
	readLoginAccount = func() (*qqmusic.Profile, error) {
		reply := <-replies
		return reply.profile, reply.err
	}
	listsDone, likesDone := stubHomeSidebarReads(t)

	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cache = cache
	posts := make(chan func(), 16)
	a.postFn = func(fn func()) { posts <- fn }
	a.boot()
	wait(t, posts, "local preview")()
	homeGen, shelves := a.homeGen, a.songShelves
	wait(t, posts, "failed validation")()
	if a.profile != nil || a.profileVerified || a.homeAccount == nil || a.homeAccount.UserID != 10 ||
		!a.restored || !a.accountRestore.failed || len(a.daily) == 0 || a.songShelves != shelves || a.homeGen != homeGen {
		t.Fatal("temporary validation failure discarded the cached account preview")
	}

	a.freshenHome()
	if !a.accountRestore.loading {
		t.Fatal("returning to Home did not retry temporary validation failure")
	}
	for a.profile == nil {
		wait(t, posts, "retry result")()
	}
	wait(t, listsDone, "sidebar list read")
	wait(t, likesDone, "liked-song read")
	for range 2 {
		wait(t, posts, "sidebar cache answer")()
	}
	if a.profile != verified || !a.profileVerified || a.accountRestore.failed || a.homeGen != homeGen ||
		a.songShelves != shelves || len(a.daily) == 0 {
		t.Fatal("successful retry did not promote the preview in place")
	}
}

// Retrying an empty daily page after an offline startup must revalidate the account and fetch the missing songs.
func TestHomeDailyRetryAfterOfflinePreview(t *testing.T) {
	a := songShelfApp()
	a.homeAccount, a.profile = a.profile, nil
	a.accountRestore = accountRestoreState{gen: 1, failed: true}
	a.daily = nil
	a.restored = true
	a.pl.Cache = nil
	a.route = route{page: pageDaily}
	oldLocal, oldRead, oldDaily := readLocalLoginAccount, readLoginAccount, homeDaily
	defer func() { readLocalLoginAccount, readLoginAccount, homeDaily = oldLocal, oldRead, oldDaily }()
	local := a.homeAccount
	readLocalLoginAccount = func() *qqmusic.Profile { return local }
	readLoginAccount = func() (*qqmusic.Profile, error) { return local, nil }
	homeDaily = func() ([]qqmusic.Track, time.Time, error) { return []qqmusic.Track{{ID: 701}}, time.Time{}, nil }
	stubHomeSidebarReads(t)
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }
	tt := ui.NewTester(a.view, 1180, 780)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	if !a.accountRestore.loading {
		t.Fatal("daily retry skipped account validation")
	}
	for range 5 { // Local preview, validation, two sidebar reads and daily songs.
		wait(t, posts, "retry result")()
	}
	if !a.profileVerified || len(a.daily) != 1 || a.daily[0].ID != 701 || a.homeLoading {
		t.Fatal("retry did not restore the missing daily songs")
	}
}

// An explicitly unusable session clears personal preview data and falls back to the public guest Home.
func TestHomeAccountRestoreInvalidSessionClearsPreview(t *testing.T) {
	now := time.Now()
	cache := fullHomeCache(t, 10, now)
	local := &qqmusic.Profile{UserID: 10, Nickname: "本地听众"}
	oldRestore, oldLocal, oldRead := restoreLoginSession, readLocalLoginAccount, readLoginAccount
	defer func() { restoreLoginSession, readLocalLoginAccount, readLoginAccount = oldRestore, oldLocal, oldRead }()
	restoreLoginSession = func() (bool, error) { return true, nil }
	readLocalLoginAccount = func() *qqmusic.Profile { return local }
	readLoginAccount = func() (*qqmusic.Profile, error) {
		return nil, &qqmusic.SessionError{Stage: "unusable"}
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cache = cache
	posts := make(chan func(), 16)
	a.postFn = func(fn func()) { posts <- fn }
	a.boot()
	wait(t, posts, "local preview")()
	wait(t, posts, "invalid session result")()
	for a.homeCache.uid != 0 || !a.homeCache.hydrated || a.homeAccount != nil {
		wait(t, posts, "guest fallback")()
	}
	if a.profile != nil || a.profileVerified || a.homeAccount != nil ||
		len(a.daily) != 0 || len(a.recPlaylists) != 0 || a.songShelves != nil ||
		!a.restored || len(a.featured) == 0 || len(a.charts) == 0 || !a.accountRestore.rescan {
		t.Fatal("invalid session retained personal preview data")
	}
}

// Signing out clears the local preview and leaves only the public guest Home.
func TestHomeLogoutClearsPreview(t *testing.T) {
	now := time.Now()
	cache := fullHomeCache(t, 10, now)
	local := &qqmusic.Profile{UserID: 10, Nickname: "本地听众"}
	gate := make(chan struct{})
	oldRestore, oldLocal, oldRead, oldLogout := restoreLoginSession, readLocalLoginAccount, readLoginAccount, logout
	defer func() {
		restoreLoginSession, readLocalLoginAccount, readLoginAccount, logout = oldRestore, oldLocal, oldRead, oldLogout
	}()
	restoreLoginSession = func() (bool, error) { return true, nil }
	readLocalLoginAccount = func() *qqmusic.Profile { return local }
	readLoginAccount = func() (*qqmusic.Profile, error) {
		<-gate
		return local, nil
	}
	logout = func() {}

	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cache = cache
	posts := make(chan func(), 16)
	a.postFn = func(fn func()) { posts <- fn }
	a.boot()
	wait(t, posts, "local preview")()
	a.signOut()
	if a.profile != nil || a.homeAccount != nil || a.profileVerified || len(a.daily) != 0 ||
		len(a.recPlaylists) != 0 || a.songShelves != nil {
		t.Fatal("signing out retained personal Home preview")
	}
	close(gate)
	deadline := time.After(2 * time.Second)
	for a.homeCache.uid != 0 || !a.homeCache.hydrated || a.homeAccount != nil {
		select {
		case fn := <-posts:
			fn()
		case <-deadline:
			t.Fatal("guest Home did not hydrate after sign-out")
		}
	}
	if len(a.featured) == 0 || len(a.charts) == 0 {
		t.Fatal("signing out discarded the public Home cache")
	}
}

// Home cache freshness applies the twelve-hour featured window, six-hour chart window, and daily rollover rules.
func TestHomeRefreshFreshnessWindows(t *testing.T) {
	midnight := time.Date(2026, 12, 18, 0, 0, 0, 0, beijing)
	if homeFresh(1, midnight.Add(-time.Minute), midnight.Add(time.Minute), 6*time.Hour, true) {
		t.Fatal("a chart cached yesterday stayed fresh after midnight")
	}
	if !homeFresh(1, midnight.Add(time.Hour), midnight.Add(2*time.Hour), 6*time.Hour, true) {
		t.Fatal("a same-day chart inside six hours was treated as stale")
	}
	if !homeFresh(1, midnight.Add(11*time.Hour), midnight.Add(12*time.Hour-time.Minute), 12*time.Hour, false) ||
		homeFresh(1, midnight.Add(time.Hour), midnight.Add(14*time.Hour), 12*time.Hour, false) {
		t.Fatal("featured playlists did not use a twelve-hour window")
	}
	if !homeFresh(1, midnight.Add(time.Hour), midnight.Add(23*time.Hour), 0, true) ||
		homeFresh(1, midnight.Add(-time.Minute), midnight.Add(time.Minute), 0, true) {
		t.Fatal("daily recommendations were not refreshed exactly on rollover")
	}
}

// Stale sections refresh on demand, keeping featured playlists and song shelves until Home is entered again.
func TestHomeRefreshDefersFeaturedAndShelvesUntilHomeEntry(t *testing.T) {
	now := time.Now()
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 10}
	a.homeAccount = a.profile
	a.profileVerified = true
	a.featured = []qqmusic.Playlist{{ID: 1, Name: "旧精选"}}
	a.charts = []qqmusic.Playlist{{ID: 2, Name: "旧榜单"}}
	a.daily = []qqmusic.Track{{ID: 3, Name: "旧日推"}}
	a.recPlaylists = []qqmusic.Playlist{{ID: 4, Name: "旧推荐歌单"}}
	a.songShelves = &songShelfData{shelves: []qqmusic.SongShelf{{Title: "旧推荐", Tracks: []qqmusic.Track{{ID: 5}}}}}
	a.homeCache = homeCacheState{hydrated: true, uid: 10, featuredAt: now, chartsAt: now, dailyAt: now, playlistsAt: now, shelvesAt: now}

	oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves := homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves
	calls := make(chan string, 8)
	homeFeatured = func(int) ([]qqmusic.Playlist, error) {
		calls <- "featured"
		return []qqmusic.Playlist{{ID: 11, Name: "新精选"}}, nil
	}
	homeCharts = func() ([]qqmusic.Playlist, error) {
		calls <- "charts"
		return []qqmusic.Playlist{{ID: 22, Name: "新榜单"}}, nil
	}
	homeDaily = func() ([]qqmusic.Track, time.Time, error) {
		calls <- "daily"
		return []qqmusic.Track{{ID: 33, Name: "新日推"}}, time.Time{}, nil
	}
	homeRecommended = func() ([]qqmusic.Playlist, error) {
		calls <- "recommended"
		return []qqmusic.Playlist{{ID: 44, Name: "新推荐歌单"}}, nil
	}
	readSongShelves = func() ([]qqmusic.SongShelf, error) {
		calls <- "shelves"
		return []qqmusic.SongShelf{{Title: "新推荐", Tracks: []qqmusic.Track{{ID: 55}}}}, nil
	}
	t.Cleanup(func() {
		homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves = oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves
	})
	posts := make(chan func(), 16)
	a.postFn = func(fn func()) { posts <- fn }

	a.refreshHomeNeeds()
	if len(calls) != 0 {
		t.Fatal("fresh sections made a request")
	}
	day := beijingMidnight(now)
	a.homeCache.featuredAt = now.Add(-13 * time.Hour)
	a.homeCache.chartsAt = now.Add(-7 * time.Hour)
	a.homeCache.dailyAt = day.Add(-time.Minute)
	a.homeCache.playlistsAt = day.Add(-time.Minute)
	a.homeCache.shelvesAt = now.Add(-7 * time.Hour)
	a.refreshHomeNeeds()
	seen := map[string]bool{}
	for range 5 {
		seen[wait(t, calls, "stale section request")] = true
	}
	for _, name := range []string{"featured", "charts", "daily", "recommended", "shelves"} {
		if !seen[name] {
			t.Fatalf("missing stale request %q: %v", name, seen)
		}
	}
	if !a.homeLoading || a.featured[0].Name != "旧精选" || a.charts[0].Name != "旧榜单" ||
		a.daily[0].Name != "旧日推" || a.recPlaylists[0].Name != "旧推荐歌单" || a.songShelves.shelves[0].Title != "旧推荐" {
		t.Fatal("an in-flight refresh replaced displayed content")
	}
	for range 5 {
		wait(t, posts, "refresh answer")()
	}
	if a.homeLoading || a.featured[0].Name != "旧精选" || !a.homeCache.hasPendingFeatured ||
		a.charts[0].Name != "新榜单" || a.daily[0].Name != "新日推" || a.recPlaylists[0].Name != "新推荐歌单" ||
		a.songShelves.shelves[0].Title != "旧推荐" || !a.homeCache.hasPendingShelves {
		t.Fatal("refresh did not defer featured playlists and song shelves correctly")
	}

	a.route = route{page: pageCharts}
	a.show(route{page: pageHome})
	if a.featured[0].Name != "新精选" || a.songShelves.shelves[0].Title != "新推荐" ||
		a.homeCache.hasPendingFeatured || a.homeCache.hasPendingShelves || len(calls) != 0 {
		t.Fatal("returning Home did not apply deferred updates")
	}
}

// A manual song-shelf swap takes priority over an in-flight automatic refresh and is not overwritten by its late reply.
func TestHomeSongShelfManualSwapBeatsBackgroundRefresh(t *testing.T) {
	a := songShelfApp()
	a.charts = []qqmusic.Playlist{{ID: 902}}
	a.homeCache.shelvesAt = time.Now().Add(-7 * time.Hour)
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }
	oldShelves := readSongShelves
	defer func() { readSongShelves = oldShelves }()
	requests := make(chan chan []qqmusic.SongShelf, 4)
	readSongShelves = func() ([]qqmusic.SongShelf, error) {
		reply := make(chan []qqmusic.SongShelf, 1)
		requests <- reply
		return <-reply, nil
	}
	a.refreshHomeNeeds()
	auto := wait(t, requests, "automatic shelf refresh")
	a.loadSongShelves()
	manual := wait(t, requests, "manual shelf swap")
	if !a.songShelves.loading {
		t.Fatal("manual swap did not indicate loading")
	}
	manualShelves := []qqmusic.SongShelf{{Title: "手动推荐", Tracks: []qqmusic.Track{{ID: 9001}}}}
	manual <- manualShelves
	wait(t, posts, "manual shelf answer")()
	if a.songShelves.shelves[0].Title != "手动推荐" || a.homeCache.hasPendingShelves {
		t.Fatal("manual swap did not apply immediately")
	}
	autoShelves := []qqmusic.SongShelf{{Title: "后台推荐", Tracks: []qqmusic.Track{{ID: 8001}}}}
	auto <- autoShelves
	wait(t, posts, "late automatic shelf answer")()
	if a.songShelves.shelves[0].Title != "手动推荐" || a.homeCache.hasPendingShelves || a.homeLoading {
		t.Fatalf("late automatic refresh overwrote the manual swap: title=%q pending=%v loading=%v fetching=%+v", a.songShelves.shelves[0].Title, a.homeCache.hasPendingShelves, a.homeLoading, a.homeCache)
	}
}

// A delayed Home request from the previous account is discarded after switching accounts.
func TestHomeLateAccountResponseDoesNotCrossAccounts(t *testing.T) {
	now := time.Now()
	cache := player.NewCache(t.TempDir(), 8<<20)
	cache.KeepHomeCatalog(player.CachedHomeCatalog{
		Featured: []qqmusic.Playlist{{ID: 1}}, FeaturedAt: now,
		Charts: []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 2}}}, ChartsAt: now,
	})
	cache.KeepHomeFeed(10, player.CachedHomeFeed{
		Daily: []qqmusic.Track{{ID: 101, Name: "A日推"}}, DailyAt: now.Add(-48 * time.Hour),
		RecPlaylists: []qqmusic.Playlist{{ID: 102}}, RecPlaylistsAt: now,
		SongShelves: []qqmusic.SongShelf{{Title: "A推荐", Tracks: []qqmusic.Track{{ID: 103}}}}, SongShelvesAt: now,
	})
	cache.KeepHomeFeed(20, player.CachedHomeFeed{
		Daily: []qqmusic.Track{{ID: 201, Name: "B日推"}}, DailyAt: now,
		RecPlaylists: []qqmusic.Playlist{{ID: 202}}, RecPlaylistsAt: now,
		SongShelves: []qqmusic.SongShelf{{Title: "B推荐", Tracks: []qqmusic.Track{{ID: 203}}}}, SongShelvesAt: now,
	})
	cache.KeepUserPlaylists(10, []qqmusic.Playlist{{ID: 11}}, nil)
	cache.KeepUserPlaylists(20, []qqmusic.Playlist{{ID: 21}}, nil)
	cache.KeepLikedIDs(10, []int64{101})
	cache.KeepLikedIDs(20, []int64{201})

	oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves := homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves
	dailyCalls := make(chan chan []qqmusic.Track, 2)
	unexpected := make(chan string, 4)
	homeFeatured = func(int) ([]qqmusic.Playlist, error) { unexpected <- "featured"; return nil, nil }
	homeCharts = func() ([]qqmusic.Playlist, error) { unexpected <- "charts"; return nil, nil }
	homeDaily = func() ([]qqmusic.Track, time.Time, error) {
		reply := make(chan []qqmusic.Track, 1)
		dailyCalls <- reply
		return <-reply, time.Time{}, nil
	}
	homeRecommended = func() ([]qqmusic.Playlist, error) { unexpected <- "recommended"; return nil, nil }
	readSongShelves = func() ([]qqmusic.SongShelf, error) { unexpected <- "shelves"; return nil, nil }
	t.Cleanup(func() {
		homeFeatured, homeCharts, homeDaily, homeRecommended, readSongShelves = oldFeatured, oldCharts, oldDaily, oldRecommended, oldShelves
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cache = cache
	posts := make(chan func(), 32)
	a.postFn = func(fn func()) { posts <- fn }
	drainUntil := func(label string, done func() bool) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for !done() {
			select {
			case fn := <-posts:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s: hydrated=%v uid=%d profile=%+v", label, a.homeCache.hydrated, a.homeCache.uid, a.profile)
			}
		}
	}
	a.signedIn(&qqmusic.Profile{UserID: 10, Nickname: "A"})
	drainUntil("account A hydration", func() bool {
		return a.homeCache.hydrated && a.homeCache.uid == 10 && a.mine != nil && a.liked != nil
	})
	delayed := wait(t, dailyCalls, "account A daily refresh")
	a.signedIn(&qqmusic.Profile{UserID: 20, Nickname: "B"})
	drainUntil("account B hydration", func() bool {
		return a.homeCache.hydrated && a.homeCache.uid == 20 && len(a.daily) == 1 && a.daily[0].ID == 201 && a.liked[201] && a.mine != nil
	})
	if a.homeCache.uid != 20 || len(a.daily) != 1 || a.daily[0].ID != 201 {
		t.Fatalf("account B did not hydrate its own feed: uid=%d daily=%+v", a.homeCache.uid, a.daily)
	}
	delayed <- []qqmusic.Track{{ID: 111, Name: "迟到的A日推"}}
	wait(t, posts, "delayed account A result")()
	if a.homeProfile().UserID != 20 || a.homeCache.uid != 20 || len(a.daily) != 1 || a.daily[0].ID != 201 ||
		len(a.songShelves.shelves) != 1 || a.songShelves.shelves[0].Title != "B推荐" || len(unexpected) != 0 {
		t.Fatal("delayed response from account A changed account B's Home")
	}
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
