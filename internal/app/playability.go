package app

import "lilt/internal/qqmusic"

// Only a confirmed free account or a guest is subject to the catalog gate.
// While the account query is pending or unavailable, let QQ decide at playback.
func (a *app) canPlay(tr *qqmusic.Track) bool {
	if !tr.Playable() {
		return false
	}
	if !tr.PaidPlay || a.profile != nil && a.currentMembership().level != qqmusic.MembershipFree {
		return true
	}
	return a.ownsMusic(purchasedSongs, tr.ID, tr.MID) || a.ownsMusic(purchasedAlbums, tr.Album.ID, tr.Album.MID)
}

func (a *app) ownsMusic(tab int, id int64, mid string) bool {
	d := a.purchased[tab]
	if a.profile == nil || d == nil {
		return false
	}
	_, ok := d.seen[purchaseKey(id, mid)]
	return ok
}

func (a *app) firstPlayable(tracks []qqmusic.Track) int {
	for i := range tracks {
		if a.canPlay(&tracks[i]) {
			return i
		}
	}
	return -1
}

// Queue rows survive page refreshes, including a late membership response.
func (a *app) queueTrackOpacity(tr *qqmusic.Track) func() float32 {
	return func() float32 {
		a.viewRevision()
		if a.canPlay(tr) {
			return 1
		}
		return 0.4
	}
}
