package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// The listener's own playlists: making them, renaming them, deleting them,
// and adding songs to them or taking songs out.

// These edit playlists with QQ Music; tests replace them.
var (
	createPlaylist        = qqmusic.CreatePlaylist
	renamePlaylist        = qqmusic.RenamePlaylist
	addToPlaylist         = qqmusic.AddToPlaylist
	removeFromPlaylist    = qqmusic.RemoveFromPlaylist
	deletePlaylist        = qqmusic.DeletePlaylist
	favoritePlaylist      = qqmusic.FavoritePlaylist
	unfavoritePlaylist    = qqmusic.UnfavoritePlaylist
	readPlaylistFavorited = qqmusic.PlaylistFavorited
)

// playlistFavorite tracks a non-owned playlist's collection status for one
// account, and any in-flight status read or write.
type playlistFavorite struct {
	uid      int64
	favorite bool
	known    bool
	pending  bool
}

// nameDialog asks for a playlist's name: a new one's, or one's new name.
type nameDialog struct {
	open      bool
	name      string
	rename    int64           // the playlist renamed, or 0 to make one
	add       *qqmusic.Track  // the song to add to the playlist made, if any
	addTracks []qqmusic.Track // the songs to add to the playlist made, if any
	busy      bool            // NetEase is making the playlist
}

// deleteDialog asks whether to delete an owned playlist or unfavorite a saved one.
type deleteDialog struct {
	open  bool
	id    int64
	name  string
	saved bool
}

// editable returns the listener's playlist id if they may edit its songs
// and name, or nil: the liked songs' are their hearts'.
func (a *app) editable(id int64) *qqmusic.Playlist {
	for i := range a.mine {
		if a.mine[i].ID == id && a.mine[i].SpecialType != 5 {
			return &a.mine[i]
		}
	}
	return nil
}

func (a *app) savedPlaylist(id int64) *qqmusic.Playlist {
	for i := range a.saved {
		if a.saved[i].ID == id {
			return &a.saved[i]
		}
	}
	return nil
}

func (a *app) playlistFavoriteFor(id, uid int64) *playlistFavorite {
	if a.playlistFavs == nil {
		a.playlistFavs = map[int64]*playlistFavorite{}
	}
	state := a.playlistFavs[id]
	if state == nil || state.uid != uid {
		state = &playlistFavorite{uid: uid}
		a.playlistFavs[id] = state
	}
	return state
}

// playlistFavorited reports whether the listener has saved the playlist.
func (a *app) playlistFavorited(id int64) bool {
	if a.savedPlaylist(id) != nil {
		return true
	}
	if a.profile == nil {
		return false
	}
	state := a.playlistFavs[id]
	return state != nil && state.uid == a.profile.UserID && state.known && state.favorite
}

// playlistFavoritePending reports whether a favorite request for the playlist is in flight.
func (a *app) playlistFavoritePending(id int64) bool {
	if a.profile == nil {
		return false
	}
	state := a.playlistFavs[id]
	return state != nil && state.uid == a.profile.UserID && state.pending
}

// checkPlaylistFavorite reads a non-owned playlist's collection status when
// the listener's saved list does not already include it.
func (a *app) checkPlaylistFavorite(id int64) {
	if a.profile == nil || id <= 0 || a.editable(id) != nil || a.isLikedPlaylist(id) || a.savedPlaylist(id) != nil {
		return
	}
	uid := a.profile.UserID
	state := a.playlistFavs[id]
	if state != nil && state.uid == uid && (state.known || state.pending) {
		return
	}
	state = a.playlistFavoriteFor(id, uid)
	state.pending = true
	go func() {
		favorited, err := readPlaylistFavorited(id)
		a.post(func() { a.playlistFavoriteStatusAnswered(uid, id, favorited, err) })
	}()
}

func (a *app) playlistFavoriteStatusAnswered(uid, id int64, favorited bool, err error) {
	if a.profile == nil || a.profile.UserID != uid {
		return
	}
	state := a.playlistFavs[id]
	if state == nil || state.uid != uid || !state.pending {
		return
	}
	state.pending = false
	if err != nil {
		return
	}
	state.known, state.favorite = true, favorited
	if favorited && a.savedPlaylist(id) == nil {
		if pl := a.playlists[id]; pl != nil {
			a.addSavedPlaylist(pl)
			a.saveUserPlaylistsCache()
		}
	}
}

func (a *app) addSavedPlaylist(pl *qqmusic.Playlist) {
	if pl == nil || pl.ID <= 0 || a.savedPlaylist(pl.ID) != nil {
		return
	}
	s := qqmusic.Playlist{
		ID:         pl.ID,
		Name:       pl.Name,
		CoverURL:   pl.Cover(),
		TrackCount: pl.TrackCount,
		Creator:    pl.Creator,
	}
	if s.TrackCount == 0 {
		s.TrackCount = len(pl.Tracks)
	}
	a.saved = slices.Insert(a.saved, 0, s)
}

func (a *app) removeSavedPlaylist(id int64) {
	a.saved = slices.DeleteFunc(a.saved, func(pl qqmusic.Playlist) bool { return pl.ID == id })
}

// togglePlaylistFavorite saves or unsaves a non-owned playlist.
func (a *app) togglePlaylistFavorite(pl *qqmusic.Playlist) {
	if a.profile == nil {
		a.openLogin()
		return
	}
	if pl == nil || pl.ID <= 0 || a.editable(pl.ID) != nil || a.isLikedPlaylist(pl.ID) {
		return
	}
	uid := a.profile.UserID
	if state := a.playlistFavs[pl.ID]; state != nil && state.uid == uid && state.pending {
		return
	}
	a.setPlaylistFavorite(pl, !a.playlistFavorited(pl.ID))
}

func (a *app) setPlaylistFavorite(pl *qqmusic.Playlist, favorite bool) {
	uid := a.profile.UserID
	state := a.playlistFavoriteFor(pl.ID, uid)
	if state.pending {
		return
	}
	state.pending = true
	go func() {
		var err error
		if favorite {
			err = favoritePlaylist(pl.ID)
		} else {
			err = unfavoritePlaylist(pl.ID)
		}
		a.post(func() { a.playlistFavoriteWritten(uid, pl, favorite, err) })
	}()
}

func (a *app) playlistFavoriteWritten(uid int64, pl *qqmusic.Playlist, favorite bool, err error) {
	if a.profile == nil || a.profile.UserID != uid {
		return
	}
	state := a.playlistFavs[pl.ID]
	if state == nil || state.uid != uid || !state.pending {
		return
	}
	state.pending = false
	if err != nil {
		if favorite {
			a.toast = "收藏歌单失败，请稍后再试"
		} else {
			a.toast = "取消收藏失败，请稍后再试"
		}
		return
	}
	state.known, state.favorite = true, favorite
	if favorite {
		a.addSavedPlaylist(pl)
		a.toast = "已收藏歌单"
	} else {
		a.removeSavedPlaylist(pl.ID)
		a.toast = "已取消收藏"
	}
	a.saveUserPlaylistsCache()
}

// loadMine loads the playlists the listener uid made and saved.
func (a *app) loadMine(uid int64) {
	a.loadMineWithRefresh(uid, false)
}

func (a *app) loadMineWithRefresh(uid int64, force bool) {
	var cache *player.Cache
	if a.pl != nil {
		cache = a.pl.Cache
	}
	go func() {
		if cache != nil {
			if made, saved, at, ok := cache.LookupUserPlaylistsAt(uid); ok {
				for _, p := range made {
					qqmusic.RememberOwnedPlaylist(p.ID)
				}
				a.post(func() {
					if a.profile != nil && a.profile.UserID == uid && a.mine == nil && a.saved == nil {
						a.mine, a.saved = made, saved
						a.clearAnsweredPlaylistFavorites(uid)
						a.refreshMineSearch()
					}
				})
				if !force && !at.IsZero() && time.Since(at) < 10*time.Minute {
					return
				}
			}
		}
		made, saved, err := userPlaylists(uid)
		if err == nil && cache != nil {
			cache.KeepUserPlaylists(uid, made, saved)
		}
		a.post(func() {
			if err == nil && a.profile != nil && a.profile.UserID == uid {
				a.mine, a.saved = made, saved
				a.clearAnsweredPlaylistFavorites(uid)
				a.refreshMineSearch()
			}
		})
	}()
}

// clearAnsweredPlaylistFavorites drops cached statuses after a full saved list
// arrives; the list and any pending writes are authoritative.
func (a *app) clearAnsweredPlaylistFavorites(uid int64) {
	for id, state := range a.playlistFavs {
		if state.uid == uid && !state.pending {
			delete(a.playlistFavs, id)
		}
	}
}

// playlistChanged forgets what was loaded of playlist id, which NetEase
// changed: loaded anew if shown, and the sidebar's covers with it.
func (a *app) playlistChanged(id int64) {
	a.invalidatePlaylist(id)
	if a.route.page == pagePlaylist && a.route.id == id {
		a.loadPlaylist(id, false)
	}
	if a.profile != nil {
		a.loadMineWithRefresh(a.profile.UserID, true)
	}
}

// newPlaylist asks for the name of a playlist to make, then adds tr to it
// if set. Signed out, it asks the listener to sign in.
func (a *app) newPlaylist(tr *qqmusic.Track) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	var addTracks []qqmusic.Track
	if tr != nil {
		addTracks = []qqmusic.Track{*tr}
	}
	a.naming = nameDialog{open: true, add: tr, addTracks: addTracks}
}

// newPlaylistWithTracks asks for the name of a playlist to make, then adds
// all online tracks in tracks to it. Signed out, it asks the listener to sign in.
func (a *app) newPlaylistWithTracks(tracks []qqmusic.Track) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	online := make([]qqmusic.Track, 0, len(tracks))
	for _, tr := range tracks {
		if !isLocalTrack(tr) && tr.ID > 0 {
			online = append(online, tr)
		}
	}
	var first *qqmusic.Track
	if len(online) == 1 {
		t := online[0]
		first = &t
	}
	a.naming = nameDialog{open: true, add: first, addTracks: online}
}

// startRename asks for a new name for the listener's playlist pl.
func (a *app) startRename(pl *qqmusic.Playlist) {
	a.naming = nameDialog{open: true, name: pl.Name, rename: pl.ID}
}

// submitName makes the playlist named, or renames one: at once in the app,
// as NetEase may refuse, when renaming.
func (a *app) submitName() {
	d := &a.naming
	name := strings.TrimSpace(d.name)
	if name == "" || d.busy {
		return
	}
	if d.rename != 0 {
		id := d.rename
		d.open = false
		pl := a.editable(id)
		if pl == nil || pl.Name == name {
			return
		}
		old := pl.Name
		a.setPlaylistName(id, name)
		go func() {
			err := renamePlaylist(id, name)
			a.post(func() {
				if err != nil {
					a.setPlaylistName(id, old)
					a.toast = "重命名失败，请稍后再试"
					return
				}
				a.saveUserPlaylistsCache()
			})
		}()
		return
	}
	d.busy = true
	add := d.add
	addTracks := append([]qqmusic.Track(nil), d.addTracks...)
	go func() {
		pl, err := createPlaylist(name)
		a.post(func() {
			a.naming.busy = false
			if err != nil {
				a.toast = "创建歌单失败，请稍后再试"
				return
			}
			a.naming.open = false
			// Under the liked songs, as NetEase lists the newest.
			at := 0
			if len(a.mine) > 0 && a.mine[0].SpecialType == 5 {
				at = 1
			}
			a.mine = slices.Insert(a.mine, at, *pl)
			pl.Tracks = nil
			a.markPlaylistSynced(pl.ID)
			a.putPlaylist(pl)
			a.savePlaylistCache(pl)
			a.saveUserPlaylistsCache()
			a.open(route{page: pagePlaylist, id: pl.ID})
			switch {
			case len(addTracks) > 1:
				a.addTracksToPlaylist(pl.ID, addTracks)
			case len(addTracks) == 1:
				a.addTo(pl.ID, &addTracks[0])
			case add != nil:
				a.addTo(pl.ID, add)
			}
		})
	}()
}

// confirmDelete asks whether to delete the listener's playlist pl.
func (a *app) confirmDelete(pl *qqmusic.Playlist) {
	a.deleting = deleteDialog{open: true, id: pl.ID, name: pl.Name}
}

func (a *app) confirmUnfavorite(pl *qqmusic.Playlist) {
	a.deleting = deleteDialog{open: true, id: pl.ID, name: pl.Name, saved: true}
}

// deleteChosen removes the confirmed playlist from the library and leaves its
// page; QQ Music may refuse, in which case the sidebar entry comes back.
func (a *app) deleteChosen() {
	id := a.deleting.id
	saved := a.deleting.saved
	a.deleting.open = false
	lists, remove := &a.mine, deletePlaylist
	if saved {
		lists, remove = &a.saved, unfavoritePlaylist
	}
	i := slices.IndexFunc(*lists, func(pl qqmusic.Playlist) bool { return pl.ID == id })
	if i < 0 || !saved && (*lists)[i].SpecialType == 5 {
		return
	}
	pl := (*lists)[i]
	*lists = slices.Delete(slices.Clone(*lists), i, i+1)
	// Leave no way back to its page, and leave it for the page before.
	gone := func(r route) bool { return r.page == pagePlaylist && r.id == id }
	if gone(a.root()) {
		a.switchRoot(route{page: pageHome})
	} else {
		a.history = slices.DeleteFunc(a.history, gone)
		if gone(a.route) {
			a.popPage()
		} else {
			a.prunePageStates()
		}
	}
	go func() {
		err := remove(id)
		a.post(func() { a.finishPlaylistRemoval(pl, saved, i, err) })
	}()
}

// finishPlaylistRemoval commits the server result or restores the removed library entry.
func (a *app) finishPlaylistRemoval(pl qqmusic.Playlist, saved bool, index int, err error) {
	if err != nil {
		lists := &a.mine
		a.toast = "删除失败，请稍后再试"
		if saved {
			lists = &a.saved
			a.toast = "取消收藏失败，请稍后再试"
		}
		*lists = slices.Insert(*lists, min(index, len(*lists)), pl)
		return
	}
	a.invalidatePlaylist(pl.ID)
	if saved {
		delete(a.playlistFavs, pl.ID)
	}
	a.saveUserPlaylistsCache()
	a.toast = "已删除歌单"
	if saved {
		a.toast = "已取消收藏"
	}
}

func (a *app) setPlaylistName(id int64, name string) {
	if pl := a.editable(id); pl != nil {
		pl.Name = name
	}
	if pl := a.playlists[id]; pl != nil {
		pl.Name = name
		a.savePlaylistCache(pl)
	}
}

// addTo adds tr to the listener's playlist pid; a toast says how it went.
func (a *app) addTo(pid int64, tr *qqmusic.Track) {
	id := tr.ID
	go func() {
		err := addToPlaylist(pid, id)
		a.post(func() {
			switch {
			case errors.Is(err, qqmusic.ErrInPlaylist):
				a.toast = "歌曲已在歌单中"
			case err != nil:
				a.toast = "添加失败，请稍后再试"
			default:
				a.toast = "已添加到歌单"
				a.playlistChanged(pid)
			}
		})
	}()
}

func collectOnlineTrackIDs(tracks []qqmusic.Track) (ids []int64, skippedLocal int) {
	seen := make(map[int64]bool, len(tracks))
	ids = make([]int64, 0, len(tracks))
	for _, tr := range tracks {
		if isLocalTrack(tr) {
			skippedLocal++
			continue
		}
		if tr.ID <= 0 || seen[tr.ID] {
			continue
		}
		seen[tr.ID] = true
		ids = append(ids, tr.ID)
	}
	return ids, skippedLocal
}

// addTracksToPlaylist adds all unique online tracks to pid in one batched operation.
func (a *app) addTracksToPlaylist(pid int64, tracks []qqmusic.Track) {
	ids, skippedLocal := collectOnlineTrackIDs(tracks)
	if len(ids) == 0 {
		if skippedLocal > 0 {
			a.toast = "本地歌曲无法添加到歌单"
		}
		return
	}
	go func() {
		err := addToPlaylist(pid, ids...)
		a.post(func() {
			var batchErr *qqmusic.BatchError
			switch {
			case errors.Is(err, qqmusic.ErrInPlaylist):
				a.toast = "歌曲已在歌单中"
			case err != nil && errors.As(err, &batchErr) && (len(batchErr.Succeeded) > 0 || batchErr.Uncertain):
				if okCount := len(batchErr.Succeeded); okCount > 0 {
					a.toast = fmt.Sprintf("已添加 %d 首到歌单，%d 首失败", okCount, max(0, len(ids)-okCount))
				} else {
					a.toast = "部分歌曲可能已添加，请刷新后检查"
				}
				a.playlistChanged(pid)
			case err != nil:
				a.toast = "添加失败，请稍后再试"
			default:
				if skippedLocal > 0 {
					a.toast = fmt.Sprintf("已添加 %d 首到歌单，跳过 %d 首本地歌曲", len(ids), skippedLocal)
				} else {
					a.toast = fmt.Sprintf("已添加 %d 首到歌单", len(ids))
				}
				a.playlistChanged(pid)
			}
		})
	}()
}

func (a *app) beginPlaylistEdit(pid int64) int {
	if a.plEditGen == nil {
		a.plEditGen = map[int64]int{}
	}
	if a.plPendingEdits == nil {
		a.plPendingEdits = map[int64]int{}
	}
	a.plEditGen[pid]++
	a.plPendingEdits[pid]++
	// Invalidate any earlier in-flight refreshPlaylist response so it cannot
	// overwrite this newer optimistic mutation.
	a.bumpPlaylistGen(pid)
	return a.plEditGen[pid]
}

func (a *app) finishPlaylistEdit(pid int64, needsResync bool) {
	if needsResync {
		if a.plNeedsResync == nil {
			a.plNeedsResync = map[int64]bool{}
		}
		a.plNeedsResync[pid] = true
	}
	if a.plPendingEdits != nil {
		if a.plPendingEdits[pid] > 1 {
			a.plPendingEdits[pid]--
			return
		}
		delete(a.plPendingEdits, pid)
	}
	if !a.plNeedsResync[pid] {
		return
	}
	if a.playlists[pid] != nil {
		if a.plStale == nil {
			a.plStale = map[int64]bool{}
		}
		a.plStale[pid] = true
		if a.route.page == pagePlaylist && a.route.id == pid {
			if a.refreshingPl[pid] {
				// Keep plNeedsResync[pid] set so when the stale in-flight refresh
				// finishes and is discarded by plGen, it immediately triggers a fresh one.
				a.plNeedsResync[pid] = true
			} else {
				delete(a.plNeedsResync, pid)
				a.refreshPlaylist(pid)
			}
		} else {
			delete(a.plNeedsResync, pid)
		}
		if a.profile != nil {
			a.loadMineWithRefresh(a.profile.UserID, true)
		}
	} else {
		delete(a.plNeedsResync, pid)
		a.playlistChanged(pid)
	}
}

// removeTracksFromPlaylist takes all unique online tracks out of pid at once
// in the app, then writes the change to QQ Music and rolls back on failure.
func (a *app) removeTracksFromPlaylist(pid int64, tracks []qqmusic.Track) {
	ids, _ := collectOnlineTrackIDs(tracks)
	if len(ids) == 0 {
		return
	}
	idSet := make(map[int64]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	editGen := a.beginPlaylistEdit(pid)

	pl := a.playlists[pid]
	var before []qqmusic.Track
	if pl != nil {
		// A new list: the player may be playing the old one.
		before = pl.Tracks
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t qqmusic.Track) bool { return idSet[t.ID] })
	}
	go func() {
		err := removeFromPlaylist(pid, ids...)
		a.post(func() {
			concurrentEdit := a.plEditGen[pid] != editGen
			if err != nil {
				var batchErr *qqmusic.BatchError
				if errors.As(err, &batchErr) && (len(batchErr.Succeeded) > 0 || batchErr.Uncertain) {
					confirmed := make(map[int64]bool, len(batchErr.Succeeded))
					for _, id := range batchErr.Succeeded {
						confirmed[id] = true
					}
					if pl != nil && a.playlists[pid] == pl && !concurrentEdit {
						if len(confirmed) > 0 {
							pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t qqmusic.Track) bool { return confirmed[t.ID] })
							a.savePlaylistCache(pl)
						} else {
							pl.Tracks = before
						}
					}
					if okCount := len(confirmed); okCount > 0 {
						a.toast = fmt.Sprintf("已移除 %d 首，%d 首失败", okCount, max(0, len(ids)-okCount))
					} else {
						a.toast = "部分歌曲可能已移除，请刷新后检查"
					}
					a.finishPlaylistEdit(pid, true)
					return
				}
				if pl != nil && a.playlists[pid] == pl && !concurrentEdit {
					pl.Tracks = before
				}
				a.toast = "移除失败，请稍后再试"
				a.finishPlaylistEdit(pid, concurrentEdit)
				return
			}
			if pl != nil && a.playlists[pid] == pl {
				a.savePlaylistCache(pl)
			}
			a.toast = fmt.Sprintf("已从歌单移除 %d 首", len(ids))
			if a.profile != nil {
				a.loadMine(a.profile.UserID)
			}
			a.finishPlaylistEdit(pid, false)
		})
	}()
}

// removeFrom takes tr out of the listener's playlist pid, at once in the
// app and then with NetEase, which may refuse: the song comes back then.
func (a *app) removeFrom(pid int64, tr *qqmusic.Track) {
	id := tr.ID
	editGen := a.beginPlaylistEdit(pid)
	pl := a.playlists[pid]
	var before []qqmusic.Track
	if pl != nil {
		// A new list: the player may be playing the old one.
		before = pl.Tracks
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t qqmusic.Track) bool { return t.ID == id })
	}
	go func() {
		err := removeFromPlaylist(pid, id)
		a.post(func() {
			concurrentEdit := a.plEditGen[pid] != editGen
			if err != nil {
				if pl != nil && a.playlists[pid] == pl && !concurrentEdit {
					pl.Tracks = before
				}
				a.toast = "移除失败，请稍后再试"
				a.finishPlaylistEdit(pid, concurrentEdit)
				return
			}
			if pl != nil && a.playlists[pid] == pl {
				a.savePlaylistCache(pl)
			}
			// The songs listed are right: only the sidebar's covers may
			// have changed.
			if a.profile != nil {
				a.loadMine(a.profile.UserID)
			}
			a.finishPlaylistEdit(pid, false)
		})
	}()
}

// playlistItems are the items of a song's menu that put it in the
// listener's playlists, or take it out of pid, the one it is listed in, if
// set.
func (a *app) playlistItems(m *ui.Menu, tr *qqmusic.Track, pid int64) {
	if a.profile == nil {
		return
	}
	m.Separator()
	m.Submenu("添加到歌单", func(m *ui.Menu) {
		m.Item("新建歌单…").OnClick(a.action(func() {
			a.newPlaylist(tr)
		}))
		var to []*qqmusic.Playlist
		for i := range a.mine {
			if pl := &a.mine[i]; pl.SpecialType != 5 && pl.ID != pid {
				to = append(to, pl)
			}
		}
		if len(to) > 0 {
			m.Separator()
		}
		for _, pl := range to {
			m.Item(pl.Name).OnClick(a.action(func() {
				a.addTo(pl.ID, tr)
			}))
		}
	})
	if a.editable(pid) != nil {
		m.Item("从歌单中移除").OnClick(a.action(func() {
			a.removeFrom(pid, tr)
		}))
	}
}

// playlistNameDialog asks for the name of a playlist to make, or a new
// name for one.
func (a *app) playlistNameDialog() {
	d := &a.naming
	open := a.viewToggle(&d.open)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		p := a.pal
		backdrop.Style(s.Background(radixInk.Alpha(0.35)))
		styleDialogPanel(panel.Key("playlist-name"), p, 16)
		title, action := "新建歌单", "创建"
		if d.rename != 0 {
			title, action = "重命名歌单", "保存"
		}
		ui.Text(title).Style(s.FontSize(17), s.FontWeight(700))
		draft := ui.NewSignal(d.name)
		ui.TextInput(draft).Placeholder("歌单名称").OnChange(func() { d.name = draft.Peek() }).
			OnSubmit(a.action(a.submitName)).Key("name").Label("歌单名称").Style(s.FontSize(14)).AutoFocus()
		ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
			pillButton(nil, "取消", p.hover.Over(p.bg), p.text).OnClick(func() { open.Set(false) })
			ui.DynamicOn(func() bool { a.viewRevision(); return d.busy }, func(busy bool) {
				label := action
				if busy {
					label = "正在创建…"
				}
				pillButton(nil, label, p.accent, p.onAccent).Style(s.Disabled(s.Opacity(0.5))).
					Disabled(func() bool { return busy || strings.TrimSpace(draft.Get()) == "" }).OnClick(a.action(a.submitName))
			})
		})
	})
}

// deletePlaylistDialog confirms deleting an owned playlist or unfavoriting a saved one.
func (a *app) deletePlaylistDialog() {
	d := &a.deleting
	open := a.viewToggle(&d.open)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		p := a.pal
		backdrop.Style(s.Background(radixInk.Alpha(0.35)))
		styleDialogPanel(panel.Key("playlist-delete"), p, 8)
		title, action := "删除歌单", "删除"
		message := "确定删除歌单“" + d.name + "”吗？删除后无法恢复。"
		if d.saved {
			title, action = "取消收藏歌单", "取消收藏"
			message = "确定取消收藏歌单“" + d.name + "”吗？"
		}
		ui.Text(title).Style(s.FontSize(17), s.FontWeight(700))
		ui.Text(message).Style(s.FontSize(13), s.TextColor(p.muted), s.LineHeight(1.45))
		ui.Row().Style(s.Gap(10), s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
			pillButton(nil, "取消", p.hover.Over(p.bg), p.text).OnClick(func() { open.Set(false) })
			pillButton(nil, action, p.accent, p.onAccent).OnClick(a.action(a.deleteChosen))
		})
	})
}

func styleDialogPanel(panel ui.Element, p palette, gap float32) {
	panel.Style(s.Width(360), s.Padding(24), s.Radius(18), s.Gap(gap), s.Background(p.bg),
		s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: radixInk.Alpha(0.4)}),
		s.Enter(s.Scale(0.94)), s.Exit(s.Scale(0.96)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true}))
}
