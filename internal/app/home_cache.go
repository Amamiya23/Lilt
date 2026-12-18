package app

import (
	"path/filepath"
	"slices"
	"sync"
	"time"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

type homeCacheState struct {
	hydrated, hydrating                                   bool
	uid                                                   int64
	featuredAt, chartsAt, dailyAt, playlistsAt, shelvesAt time.Time
	dailyRetryAt                                          time.Time

	fetchingFeatured, fetchingCharts, fetchingDaily, fetchingRecommended, fetchingShelves bool
	shelfManual                                                                           bool
	shelvesSeq                                                                            int
	hasPendingFeatured, hasPendingShelves                                                 bool
	pendingFeatured                                                                       []qqmusic.Playlist
	pendingShelves                                                                        []qqmusic.SongShelf
}

// homeCacheWriter serializes writes and replaces queued snapshots of the same file.
type homeCacheWriter struct {
	mu      sync.Mutex
	jobs    []*homeCacheJob
	pending map[homeCacheDestination]*homeCacheJob
	running bool
}

type homeCacheDestination struct {
	dir  string
	feed bool
	uid  int64
}

type homeCacheJob struct {
	destination homeCacheDestination
	run         func()
}

func (w *homeCacheWriter) submit(job func()) {
	w.submitTo(homeCacheDestination{}, job)
}

func (w *homeCacheWriter) submitTo(destination homeCacheDestination, run func()) {
	w.mu.Lock()
	if pending := w.pending[destination]; pending != nil {
		pending.run = run
		w.mu.Unlock()
		return
	}
	job := &homeCacheJob{destination: destination, run: run}
	if destination.dir != "" {
		if w.pending == nil {
			w.pending = make(map[homeCacheDestination]*homeCacheJob)
		}
		w.pending[destination] = job
	}
	w.jobs = append(w.jobs, job)
	if w.running {
		w.mu.Unlock()
		return
	}
	w.running = true
	w.mu.Unlock()
	go func() {
		for {
			w.mu.Lock()
			if len(w.jobs) == 0 {
				w.running = false
				w.mu.Unlock()
				return
			}
			job := w.jobs[0]
			w.jobs[0] = nil
			w.jobs = w.jobs[1:]
			delete(w.pending, job.destination)
			w.mu.Unlock()
			job.run()
		}
	}()
}

func (a *app) persistHome() {
	if a.pl == nil || a.pl.Cache == nil || !a.homeCache.hydrated {
		return
	}
	cache, state := a.pl.Cache, a.homeCache
	featured, featuredAt := a.featured, state.featuredAt
	if state.hasPendingFeatured {
		featured = state.pendingFeatured
	}
	catalog := player.CachedHomeCatalog{Featured: slices.Clone(featured), FeaturedAt: featuredAt, ChartsAt: state.chartsAt}
	for _, chart := range a.charts {
		catalog.Charts = append(catalog.Charts, player.CachedChart{Playlist: chart, Preview: slices.Clone(chart.Preview)})
	}
	dir := filepath.Clean(cache.Directory())
	a.homeWriter.submitTo(homeCacheDestination{dir: dir}, func() { cache.KeepHomeCatalog(catalog) })
	uid := state.uid
	if a.profile == nil || uid != a.profile.UserID {
		return
	}
	shelves, shelvesAt := []qqmusic.SongShelf(nil), state.shelvesAt
	if state.hasPendingShelves {
		shelves = state.pendingShelves
	} else if a.songShelves != nil {
		shelves = a.songShelves.shelves
	}
	feed := player.CachedHomeFeed{
		Daily: slices.Clone(a.daily), DailyAt: state.dailyAt,
		RecPlaylists: slices.Clone(a.recPlaylists), RecPlaylistsAt: state.playlistsAt,
		SongShelves: slices.Clone(shelves), SongShelvesAt: shelvesAt,
	}
	a.homeWriter.submitTo(homeCacheDestination{dir: dir, feed: true, uid: uid}, func() { cache.KeepHomeFeed(uid, feed) })
}

func homeFresh(n int, at, now time.Time, ttl time.Duration, daily bool) bool {
	return n > 0 && !at.IsZero() && (ttl == 0 || now.Sub(at) < ttl) && (!daily || !dailyRenewed(at, now))
}

func (a *app) homeProfile() *qqmusic.Profile {
	if a.profile != nil {
		return a.profile
	}
	return a.homeAccount
}

func (a *app) homeUID() int64 {
	if profile := a.homeProfile(); profile != nil {
		return profile.UserID
	}
	return 0
}

func readHomeSnapshot(cache *player.Cache, uid int64) (player.CachedHomeCatalog, player.CachedHomeFeed) {
	var catalog player.CachedHomeCatalog
	var feed player.CachedHomeFeed
	if cache != nil {
		catalog, _ = cache.LookupHomeCatalog()
		feed, _ = cache.LookupHomeFeed(uid)
	}
	qqmusic.RememberTracks(feed.Daily)
	for _, shelf := range feed.SongShelves {
		qqmusic.RememberTracks(shelf.Tracks)
	}
	return catalog, feed
}

func (a *app) previewHome(profile *qqmusic.Profile, catalog player.CachedHomeCatalog, feed player.CachedHomeFeed) {
	if profile != nil {
		if a.profile != nil {
			if a.profile.UserID == profile.UserID && !a.profileVerified {
				a.homeAccount = a.profile
			}
			return
		}
		if a.homeAccount != nil && a.homeAccount.UserID == profile.UserID && a.homeCache.hydrated {
			a.homeAccount = profile
			return
		}
	} else {
		if a.profile != nil || a.homeAccount != nil {
			return
		}
		if a.homeCache.hydrated && a.homeCache.uid == 0 {
			return
		}
	}
	a.homeGen++
	a.applyHomeSnapshot(a.homeGen, profile, catalog, feed)
}

func (a *app) applyHomeSnapshot(gen int, profile *qqmusic.Profile, catalog player.CachedHomeCatalog, feed player.CachedHomeFeed) {
	if gen != a.homeGen {
		return
	}
	if profile != nil && profile.UserID <= 0 {
		profile = nil
	}
	if a.profile != nil && (profile == nil || a.profile.UserID != profile.UserID) {
		return
	}
	oldProfile, oldState := a.homeProfile(), a.homeCache
	oldUID := a.homeUID()
	uid := int64(0)
	if profile != nil {
		uid = profile.UserID
	}
	ownerChanged := (oldProfile == nil) != (profile == nil) || (profile != nil && oldUID != profile.UserID)
	if ownerChanged {
		a.daily = nil
		a.recPlaylists = nil
		a.clearSongShelves()
	}
	a.homeAccount = profile
	a.homeCache = homeCacheState{hydrated: true, uid: uid}
	state := &a.homeCache
	if len(catalog.Featured) > 0 {
		a.featured = slices.Clone(catalog.Featured)
		state.featuredAt = catalog.FeaturedAt
	} else if !ownerChanged && len(a.featured) > 0 {
		state.featuredAt = oldState.featuredAt
	} else {
		state.featuredAt = catalog.FeaturedAt
	}
	if len(catalog.Charts) > 0 {
		a.charts = nil
		for _, cached := range catalog.Charts {
			chart := cached.Playlist
			chart.Preview = cached.Preview
			a.charts = append(a.charts, chart)
		}
		state.chartsAt = catalog.ChartsAt
	} else if !ownerChanged && len(a.charts) > 0 {
		state.chartsAt = oldState.chartsAt
	} else {
		state.chartsAt = catalog.ChartsAt
	}
	if len(feed.Daily) > 0 {
		a.daily = slices.Clone(feed.Daily)
		if feed.DailyVersion >= player.HomeFeedDailyVersion {
			state.dailyAt = feed.DailyAt
		}
	} else if !ownerChanged && len(a.daily) > 0 {
		state.dailyAt = oldState.dailyAt
	} else {
		state.dailyAt = feed.DailyAt
	}
	if len(feed.RecPlaylists) > 0 {
		a.recPlaylists = slices.Clone(feed.RecPlaylists)
		state.playlistsAt = feed.RecPlaylistsAt
	} else if !ownerChanged && len(a.recPlaylists) > 0 {
		state.playlistsAt = oldState.playlistsAt
	} else {
		state.playlistsAt = feed.RecPlaylistsAt
	}
	if len(feed.SongShelves) > 0 {
		a.songShelves = &songShelfData{shelves: slices.Clone(feed.SongShelves)}
		a.shelfPagers = nil
		state.shelvesAt = feed.SongShelvesAt
	} else if !ownerChanged && a.songShelves != nil && len(a.songShelves.shelves) > 0 {
		state.shelvesAt = oldState.shelvesAt
	} else {
		state.shelvesAt = feed.SongShelvesAt
	}
	a.homeErr = ""
	if a.mobileRefreshPending {
		a.mobileRefreshPending = false
		if a.mobileRefreshing {
			a.homeCache.featuredAt, a.homeCache.chartsAt, a.homeCache.playlistsAt = time.Time{}, time.Time{}, time.Time{}
			if a.canRefreshSongShelves() {
				a.loadSongShelves()
			}
		}
	}
	a.refreshHomeNeeds()
}

func (a *app) loadHome() {
	if a.homeCache.hydrated {
		if a.homeAccount != nil && a.profile == nil && a.accountRestore.failed && !a.accountRestore.rescan {
			a.startAccountRestore(false)
		}
		a.homeErr = ""
		a.refreshHomeNeeds()
		return
	}
	if a.homeCache.hydrating {
		return
	}
	profile := a.homeProfile()
	if profile != nil && profile.UserID <= 0 {
		profile = nil
	}
	uid := int64(0)
	if profile != nil {
		uid = profile.UserID
	}
	a.homeGen++
	gen := a.homeGen
	a.homeErr = ""
	a.homeLoading = true
	a.homeCache = homeCacheState{hydrating: true, uid: uid}
	var cache *player.Cache
	if a.pl != nil {
		cache = a.pl.Cache
	}
	if cache == nil {
		a.applyHomeSnapshot(gen, profile, player.CachedHomeCatalog{}, player.CachedHomeFeed{})
		return
	}
	go func() {
		catalog, feed := readHomeSnapshot(cache, uid)
		a.post(func() {
			if gen != a.homeGen || !a.homeCache.hydrating {
				return
			}
			a.applyHomeSnapshot(gen, profile, catalog, feed)
		})
	}()
}

func (a *app) refreshHomeNeeds() {
	st := &a.homeCache
	if !st.hydrated || st.hydrating {
		return
	}
	gen, uid, now := a.homeGen, st.uid, time.Now()
	if !st.fetchingFeatured && !homeFresh(len(a.featured), st.featuredAt, now, 12*time.Hour, false) {
		st.fetchingFeatured = true
		a.homeErr = ""
		fetch := homeFeatured
		go func() {
			items, err := fetch(30)
			a.post(func() { a.homeFeaturedAnswered(gen, uid, now, items, err) })
		}()
	}
	if !st.fetchingCharts && !homeFresh(len(a.charts), st.chartsAt, now, 6*time.Hour, true) {
		st.fetchingCharts = true
		a.homeErr = ""
		fetch := homeCharts
		go func() {
			items, err := fetch()
			a.post(func() { a.homeChartsAnswered(gen, uid, now, items, err) })
		}()
	}
	if a.profile != nil && a.profile.UserID == uid {
		if !st.fetchingDaily && !homeFresh(len(a.daily), st.dailyAt, now, 0, true) {
			st.fetchingDaily = true
			st.dailyRetryAt = time.Time{}
			fetch := homeDaily
			go func() {
				items, updated, err := fetch()
				a.post(func() { a.homeDailyAnswered(gen, uid, now, items, updated, err) })
			}()
		}
		if !st.fetchingRecommended && !homeFresh(len(a.recPlaylists), st.playlistsAt, now, 0, true) {
			st.fetchingRecommended = true
			fetch := homeRecommended
			go func() {
				items, err := fetch()
				a.post(func() { a.homeRecommendedAnswered(gen, uid, now, items, err) })
			}()
		}
		count := 0
		if st.hasPendingShelves {
			count = len(st.pendingShelves)
		} else if a.songShelves != nil {
			count = len(a.songShelves.shelves)
		}
		busy := a.songShelves != nil && a.songShelves.loading
		if !st.fetchingShelves && !busy && !homeFresh(count, st.shelvesAt, now, 6*time.Hour, true) {
			a.requestSongShelves(false)
		}
	}
	a.settleHome()
}

func (a *app) homeAnswerValid(gen int, uid int64) bool {
	return gen == a.homeGen && uid == a.homeUID()
}

func (a *app) homeFeaturedAnswered(gen int, uid int64, at time.Time, items []qqmusic.Playlist, err error) {
	if !a.homeAnswerValid(gen, uid) {
		return
	}
	st := &a.homeCache
	st.fetchingFeatured = false
	if err == nil && len(items) > 0 {
		st.featuredAt = at
		if len(a.featured) > 0 || st.hasPendingFeatured {
			st.pendingFeatured = slices.Clone(items)
			st.hasPendingFeatured = true
		} else {
			a.featured = slices.Clone(items)
		}
		a.persistHome()
	}
	a.settleHome()
}

func (a *app) homeChartsAnswered(gen int, uid int64, at time.Time, items []qqmusic.Playlist, err error) {
	if !a.homeAnswerValid(gen, uid) {
		return
	}
	a.homeCache.fetchingCharts = false
	if err == nil && len(items) > 0 {
		a.charts = items
		a.homeCache.chartsAt = at
		a.persistHome()
	}
	a.settleHome()
	if err == nil && dailyRenewed(at, time.Now()) {
		a.refreshHomeNeeds()
	}
}

func (a *app) homeDailyAnswered(gen int, uid int64, at time.Time, items []qqmusic.Track, updated time.Time, err error) {
	if !a.homeAnswerValid(gen, uid) {
		return
	}
	a.homeCache.fetchingDaily = false
	if err == nil && len(items) > 0 {
		stamp := at
		if !updated.IsZero() {
			stamp = updated
		}
		a.daily = items
		a.homeCache.dailyAt = stamp
		if dailyRenewed(stamp, time.Now()) {
			a.homeCache.dailyRetryAt = time.Now().Add(dailyRetryInterval)
		} else {
			a.homeCache.dailyRetryAt = time.Time{}
		}
		a.persistHome()
	}
	a.settleHome()
	if err == nil && dailyRenewed(at, time.Now()) {
		a.refreshHomeNeeds()
	}
}

func (a *app) homeRecommendedAnswered(gen int, uid int64, at time.Time, items []qqmusic.Playlist, err error) {
	if !a.homeAnswerValid(gen, uid) {
		return
	}
	a.homeCache.fetchingRecommended = false
	if err == nil && len(items) > 0 {
		a.recPlaylists = items
		a.homeCache.playlistsAt = at
		a.persistHome()
	}
	a.settleHome()
	if err == nil && dailyRenewed(at, time.Now()) {
		a.refreshHomeNeeds()
	}
}

func (a *app) settleHome() {
	defer a.settleMobileRefresh()
	st := &a.homeCache
	loading := st.fetchingFeatured || st.fetchingCharts || st.fetchingDaily || st.fetchingRecommended || st.fetchingShelves
	if !loading && st.hydrated && a.homeAccount != nil && a.profile == nil && a.accountRestore.loading {
		if len(a.daily) == 0 || len(a.recPlaylists) == 0 || a.songShelves == nil || len(a.songShelves.shelves) == 0 {
			loading = true
		}
	}
	a.homeLoading = loading
	if len(a.featured) > 0 || len(a.charts) > 0 {
		a.homeErr = ""
		return
	}
	if loading || st.hydrating || !st.hydrated {
		return
	}
	if a.accountRestore.loading && a.homeAccount != nil && a.profile == nil {
		return
	}
	a.homeErr = "无法连接 QQ 音乐，请检查网络"
}

func (a *app) applyHomePending() {
	if !a.homeCache.hydrated {
		return
	}
	if a.homeCache.hasPendingFeatured {
		a.featured = slices.Clone(a.homeCache.pendingFeatured)
		a.homeCache.pendingFeatured, a.homeCache.hasPendingFeatured = nil, false
	}
	if a.homeCache.hasPendingShelves && !a.homeCache.fetchingShelves {
		shelves := slices.Clone(a.homeCache.pendingShelves)
		a.homeCache.pendingShelves, a.homeCache.hasPendingShelves = nil, false
		a.songShelves = &songShelfData{shelves: shelves}
		a.shelfPagers = nil
	}
}

// forceRefreshHomeCatalog marks the public catalog and recommended playlists
// stale so refreshHomeNeeds fetches them again while keeping what is shown.
func (a *app) forceRefreshHomeCatalog() {
	st := &a.homeCache
	if !st.hydrated || st.hydrating {
		return
	}
	st.featuredAt, st.chartsAt, st.playlistsAt = time.Time{}, time.Time{}, time.Time{}
	a.refreshHomeNeeds()
}

// refreshMobileHome pulls fresh song shelves and home recommendations for the
// mobile Home pull-to-refresh gesture.
func (a *app) refreshMobileHome() {
	if a.mobileRefreshing {
		return
	}
	a.mobileRefreshing = true
	st := &a.homeCache
	if !st.hydrated {
		a.mobileRefreshPending = true
		if !st.hydrating {
			a.loadHome()
		}
		a.settleMobileRefresh()
		return
	}
	if a.canRefreshSongShelves() {
		a.loadSongShelves()
	}
	a.forceRefreshHomeCatalog()
	a.settleMobileRefresh()
}

func (a *app) settleMobileRefresh() {
	if !a.mobileRefreshing {
		return
	}
	st := &a.homeCache
	if !st.hydrated || st.hydrating || st.fetchingFeatured || st.fetchingCharts || st.fetchingRecommended || st.fetchingShelves ||
		a.songShelves != nil && a.songShelves.loading {
		return
	}
	a.applyHomePending()
	a.mobileRefreshing, a.mobileRefreshPending = false, false
}

func (a *app) freshenHome() {
	if !a.homeCache.hydrated {
		if a.accountRestore.loading && a.homeAccount == nil && a.profile == nil {
			return
		}
		if a.accountRestore.gen == 0 {
			return
		}
	}
	a.loadHome()
}

func (a *app) discardHomePreview() {
	if a.homeAccount == nil {
		return
	}
	a.homeAccount = nil
	a.profile = nil
	a.profileVerified = false
	a.homeCache = homeCacheState{}
	a.mobileRefreshing, a.mobileRefreshPending = false, false
	a.daily = nil
	a.recPlaylists = nil
	a.homeErr = ""
	a.clearSongShelves()
	a.homeGen++
	a.loadHome()
}
