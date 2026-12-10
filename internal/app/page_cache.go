package app

import "slices"

const (
	maxCachedSearches   = 16
	maxCachedArtists    = 24
	maxCachedAlbums     = 32
	maxCachedUsers      = 16
	maxCachedPodcasts   = 16
	maxCachedSquareCats = 12
)

type visitedPageLRU struct {
	searches []route
	artists  []int64
	albums   []int64
	users    []int64
	podcasts []int64
	square   []squareTabKey
}

func touchLRU[K comparable](order *[]K, key K) {
	if i := slices.Index(*order, key); i >= 0 {
		*order = append((*order)[:i], (*order)[i+1:]...)
	}
	*order = append(*order, key)
}

func trimCacheMap[K comparable, V any](m map[K]V, order *[]K, limit int, keep func(K) bool) {
	if len(m) <= limit {
		return
	}
	kept := (*order)[:0]
	for _, k := range *order {
		if _, exists := m[k]; !exists {
			continue
		}
		if len(m) > limit && (keep == nil || !keep(k)) {
			delete(m, k)
			continue
		}
		kept = append(kept, k)
	}
	clear((*order)[len(kept):])
	*order = kept
	if len(m) > limit {
		for k := range m {
			if len(m) <= limit {
				break
			}
			if keep != nil && keep(k) {
				continue
			}
			delete(m, k)
		}
	}
}

func (a *app) touchSearchCache(r route) {
	touchLRU(&a.pageLRU.searches, r)
	trimCacheMap(a.searches, &a.pageLRU.searches, maxCachedSearches, func(k route) bool {
		return k == r || k == a.route || k == a.searched
	})
}

func (a *app) touchArtistCache(id int64) {
	touchLRU(&a.pageLRU.artists, id)
	trimCacheMap(a.artists, &a.pageLRU.artists, maxCachedArtists, func(k int64) bool {
		return k == id || (a.route.page == pageArtist && a.route.id == k)
	})
}

func (a *app) touchAlbumCache(id int64) {
	touchLRU(&a.pageLRU.albums, id)
	trimCacheMap(a.albums, &a.pageLRU.albums, maxCachedAlbums, func(k int64) bool {
		return k == id || (a.route.page == pageAlbum && a.route.id == k)
	})
}

func (a *app) touchUserCache(id int64) {
	touchLRU(&a.pageLRU.users, id)
	trimCacheMap(a.users, &a.pageLRU.users, maxCachedUsers, func(k int64) bool {
		return k == id || (a.route.page == pageUser && a.route.id == k) || (a.profile != nil && a.profile.UserID == k)
	})
}

func (a *app) touchPodcastCache(id int64) {
	touchLRU(&a.pageLRU.podcasts, id)
	trimCacheMap(a.podcasts, &a.pageLRU.podcasts, maxCachedPodcasts, func(k int64) bool {
		return k == id || (a.route.page == pagePodcast && a.route.id == k)
	})
}

func (a *app) touchSquareCategoryCache(key squareTabKey) {
	touchLRU(&a.pageLRU.square, key)
	active := squareTabKey{id: a.square.activeID, ai: a.square.activeAI}
	trimCacheMap(a.square.cats, &a.pageLRU.square, maxCachedSquareCats, func(k squareTabKey) bool {
		return k == key || k == active
	})
}
