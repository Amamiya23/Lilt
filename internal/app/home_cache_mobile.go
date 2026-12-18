package app

import "time"

func (a *app) applyMobileRefreshPending() {
	if !a.mobileRefreshPending {
		return
	}
	a.mobileRefreshPending = false
	if a.mobileRefreshing {
		a.homeCache.featuredAt, a.homeCache.chartsAt, a.homeCache.playlistsAt = time.Time{}, time.Time{}, time.Time{}
		if a.canRefreshSongShelves() {
			a.loadSongShelves()
		}
	}
}

func (a *app) resetMobileRefresh() {
	a.mobileRefreshing, a.mobileRefreshPending = false, false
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
