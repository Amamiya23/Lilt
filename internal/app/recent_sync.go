package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"lilt/internal/qqmusic"
)

var (
	fetchRecentSongs  = qqmusic.RecentSongsContext
	deleteRecentSongs = qqmusic.DeleteRecentSongsContext
)

// Keep the two sources separate so disabling sync can immediately show
// just this device's plays. A version is only valid alongside its snapshot.
type recentHistory struct {
	Local []recentPlay           `json:"local"`
	Cloud qqmusic.RecentSnapshot `json:"cloud"`
}

type recentSyncState struct {
	accounts                  map[int64]recentHistory
	uid                       int64
	legacy, enabled, deleting bool
	cancel                    context.CancelFunc
	generation                int
}

func (a *app) localRecent() []recentPlay {
	st := &a.recentSync
	if !st.enabled {
		return a.recent
	}
	return st.accounts[st.uid].Local
}

func (a *app) setLocalRecent(local []recentPlay) {
	st := &a.recentSync
	if !st.enabled {
		a.recent = local
		return
	}
	h := st.accounts[st.uid]
	h.Local = local
	st.accounts[st.uid] = h
	a.recent = h.merged()
}

func (h recentHistory) merged() []recentPlay {
	combined := slices.Concat(h.Local, h.Cloud.Songs)
	slices.SortStableFunc(combined, func(x, y recentPlay) int { return y.PlayedAt.Compare(x.PlayedAt) })
	return normalizeRecent(combined)
}

// A missing cloud entry removes a local copy only if the old snapshot
// covered that play. Quick skips, offline plays and newer replays survive.
func (h *recentHistory) replaceCloud(snapshot qqmusic.RecentSnapshot) {
	gone := make(map[int64]int64, len(h.Cloud.Songs))
	for _, entry := range h.Cloud.Songs {
		gone[entry.Track.ID] = entry.PlayedAt.Unix()
	}
	for _, entry := range snapshot.Songs {
		delete(gone, entry.Track.ID)
	}
	h.Local = slices.DeleteFunc(slices.Clone(h.Local), func(entry recentPlay) bool {
		ts, ok := gone[entry.Track.ID]
		return ok && ts >= entry.PlayedAt.Unix()
	})
	h.Cloud = snapshot
}

func (st *recentSyncState) stopRead() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.generation++
}

// The saved account can display its own cache before login validation.
// Only a verified profile may send requests.
func (a *app) selectRecentAccount() {
	if !a.recentLoaded {
		return
	}
	st := &a.recentSync
	uid := a.homeUID()
	enabled := uid > 0 && a.settings.reportPlayHistory()
	if st.uid == uid && st.enabled == enabled {
		return
	}
	st.stopRead()
	st.deleting = false
	if st.accounts == nil {
		st.accounts = make(map[int64]recentHistory)
	}
	if st.legacy && uid != 0 {
		st.accounts[uid] = recentHistory{Local: a.recent}
		st.legacy = false
	} else if !st.enabled {
		st.accounts[st.uid] = recentHistory{Local: a.recent}
	}
	if a.route.page == pageRecent {
		a.clearSelection()
	}
	if st.uid != uid {
		a.playedKey = ""
	}
	st.uid, st.enabled = uid, enabled
	h := st.accounts[uid]
	a.recent = h.Local
	if enabled {
		a.recent = h.merged()
	}
	qqmusic.RememberTracks(a.recentTracks())
	a.saveRecent()
}

func (a *app) refreshRecent() {
	st := &a.recentSync
	if !st.enabled || !a.profileVerified || a.profile == nil || a.profile.UserID != st.uid || a.quitting || st.cancel != nil || st.deleting {
		return
	}
	uid, gen := st.uid, st.generation
	version := st.accounts[uid].Cloud.Version
	ctx, cancel := context.WithTimeout(context.Background(), playHistoryTimeout)
	st.cancel = cancel
	fetch := fetchRecentSongs
	go func() {
		defer cancel()
		snapshot, err := fetch(ctx, uid, version, recentLimit)
		a.postPlayback(func() {
			if gen != st.generation {
				return
			}
			st.cancel = nil
			if err != nil || snapshot == nil || a.quitting {
				return
			}
			h := st.accounts[uid]
			h.replaceCloud(*snapshot)
			st.accounts[uid] = h
			a.recent = h.merged()
			qqmusic.RememberTracks(a.recentTracks())
			a.saveRecent()
			if a.route.page == pageRecent || a.route.page == pageLibrary {
				a.pageChanges++
			}
		})
	}()
}

const clearCloudRecentMessage = "将清空本机和 QQ 音乐云端的全部歌曲播放记录，包括其他设备的记录。"

func (a *app) clearRecent()                              { a.changeRecent(nil, true) }
func (a *app) removeRecentTracks(tracks []qqmusic.Track) { a.changeRecent(tracks, false) }

func (a *app) changeRecent(tracks []qqmusic.Track, all bool) {
	st := &a.recentSync
	if st.deleting {
		a.toast = "正在移除播放记录"
		return
	}
	if !all && len(tracks) == 0 {
		return
	}
	drop := make(map[string]bool, len(tracks))
	var ids []int64
	for i := range tracks {
		drop[recentTrackKey(&tracks[i])] = true
		if tracks[i].ID > 0 {
			ids = append(ids, tracks[i].ID)
		}
	}
	started := time.Now()
	remove := func(entry recentPlay) bool {
		return all || drop[recentTrackKey(&entry.Track)]
	}
	apply := func() {
		before := len(a.recent)
		if st.enabled {
			h := st.accounts[st.uid]
			h.Cloud.Songs = slices.DeleteFunc(slices.Clone(h.Cloud.Songs), remove)
			h.Cloud.Version = 0
			st.accounts[st.uid] = h
		}
		a.setLocalRecent(slices.DeleteFunc(slices.Clone(a.localRecent()), func(entry recentPlay) bool { return !entry.PlayedAt.After(started) && remove(entry) }))
		if all && a.pl != nil && a.pl.Current() != nil {
			a.playedKey = recentTrackKey(a.pl.Current())
		}
		if !all && before > len(a.recent) {
			a.toast = fmt.Sprintf("已从最近播放移除 %d 首", before-len(a.recent))
		}
		a.saveRecent()
		a.refreshView()
	}
	if !st.enabled || (!all && len(ids) == 0) {
		apply()
		return
	}
	if !a.profileVerified || a.profile == nil || a.profile.UserID != st.uid {
		a.toast = "请在登录后重试"
		return
	}
	st.stopRead()
	st.deleting = true
	uid, gen := st.uid, st.generation
	h := &a.playHistory
	// Don't let the current play's delayed report undo the deletion.
	if all || slices.Contains(ids, h.trackID) {
		h.cancelTimer()
		h.reported = true
	}
	del := deleteRecentSongs
	h.worker.enqueue(playHistoryJob{deletion: true, run: func(ctx context.Context) {
		err := del(ctx, uid, ids, all)
		a.post(func() {
			if gen != st.generation || a.quitting {
				return
			}
			st.deleting = false
			if err != nil {
				a.toast = "未能完成云端删除，请重试"
			} else {
				apply()
			}
			a.refreshRecent()
		})
	}})
}
