package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// selectionScope identifies the exact list context a selection belongs to.
type selectionScope struct {
	page  pageKind
	id    int64
	tab   int
	kind  qqmusic.SearchType
	query string
	shelf *qqmusic.SongShelf
}

func selectionTrackKey(tr *qqmusic.Track) string {
	if tr == nil {
		return ""
	}
	return recentTrackKey(tr)
}

type batchRemoveKind uint8

const (
	batchRemoveNone batchRemoveKind = iota
	batchRemovePlaylist
	batchRemoveUnlike
	batchRemoveDownloaded
	batchRemoveCached
	batchRemoveImported
	batchRemoveRecent
	batchClearRecent
)

type batchRemoveSpec struct {
	kind    batchRemoveKind
	label   string
	title   string
	message string
	confirm string
	pid     int64
}

// batchCapabilities describes the actions available for the current list
// context and selected tracks. Both desktop and mobile UIs consume this.
type batchCapabilities struct {
	selectedCount int
	playableCount int
	onlineCount   int
	canPlayNext   bool
	canPlayNow    bool
	showDownload  bool
	canDownload   bool
	showAddToPl   bool
	canAddToPl    bool
	showLike      bool
	canLike       bool
	likeCount     int
	willLike      bool
	likeLabel     string
	remove        batchRemoveSpec
	showRemove    bool
	canRemove     bool
}

// selectionState holds reactive multi-select state shared by desktop and mobile.
// Toggling a track selection updates only active/rev signals so the page body
// does not rebuild on every click.
type selectionState struct {
	active  *ui.Signal[bool]
	rev     *ui.Signal[uint64]
	confirm *ui.Signal[bool]

	selected      map[string]bool
	anchor        int
	hasAnchor     bool
	scope         selectionScope
	tracksScope   selectionScope
	tracks        []qqmusic.Track
	confirmSpec   batchRemoveSpec
	confirmTracks []qqmusic.Track
}

const (
	selectionActionBarHeight = 48
	selectionActionBarGap    = 14
	selectionActionBarClear  = selectionActionBarGap + selectionActionBarHeight + 10
)

func (st *selectionState) ensure() {
	if st.active == nil {
		st.active = ui.NewSignal(false)
	}
	if st.rev == nil {
		st.rev = ui.NewSignal(uint64(0))
	}
	if st.confirm == nil {
		st.confirm = ui.NewSignal(false)
	}
	if st.selected == nil {
		st.selected = map[string]bool{}
	}
}

func (st *selectionState) bump() {
	st.ensure()
	st.rev.Set(st.rev.Peek() + 1)
}

func (a *app) currentSelectionScope() selectionScope {
	tab := a.route.tab
	if a.route.page == pageArtist {
		tab = a.artistTab
	}
	return selectionScope{
		page:  a.route.page,
		id:    a.route.id,
		tab:   tab,
		kind:  a.route.kind,
		query: a.route.query,
		shelf: a.route.shelf,
	}
}

// isCurrentListSelectable reports whether the active route/tab supports
// multi-select batch actions.
func (a *app) isCurrentListSelectable() bool {
	switch a.route.page {
	case pagePlaylist:
		if a.isLikedPlaylist(a.route.id) {
			return a.route.tab == 0
		}
		return true
	case pageAlbum, pageDaily, pageSongShelf, pageRecent:
		return true
	case pageArtist:
		return a.artistTab == artistHot || a.artistTab == artistLatest
	case pageSearch:
		return a.route.query != "" && (a.route.kind == qqmusic.SearchSongs || a.route.kind == searchMine)
	case pagePurchased:
		return a.route.tab == purchasedSongs
	case pageLocal:
		return a.route.tab == localDownloaded || a.route.tab == localCached || a.route.tab == localImported
	default:
		return false
	}
}

func (a *app) syncSelectionTracks(tracks []qqmusic.Track) {
	if !a.isCurrentListSelectable() {
		return
	}
	st := &a.selection
	st.ensure()
	st.tracksScope = a.currentSelectionScope()
	st.tracks = tracks
	if st.hasAnchor && (len(tracks) == 0 || st.anchor >= len(tracks)) {
		if len(tracks) == 0 {
			st.anchor = 0
			st.hasAnchor = false
		} else {
			st.anchor = len(tracks) - 1
		}
	}
}

func (a *app) selectionActive() bool {
	st := &a.selection
	st.ensure()
	if !st.active.Get() {
		return false
	}
	return st.scope == a.currentSelectionScope() && a.isCurrentListSelectable()
}

func (a *app) selectionActivePeek() bool {
	st := &a.selection
	st.ensure()
	if !st.active.Peek() {
		return false
	}
	return st.scope == a.currentSelectionScope() && a.isCurrentListSelectable()
}

func (a *app) selectionRev() uint64 {
	st := &a.selection
	st.ensure()
	return st.rev.Get()
}

func (a *app) selectionConfirmOpen() bool {
	st := &a.selection
	st.ensure()
	return st.confirm.Peek()
}

func (a *app) isTrackSelected(tr *qqmusic.Track) bool {
	st := &a.selection
	st.ensure()
	st.rev.Get()
	if !st.active.Get() || st.scope != a.currentSelectionScope() {
		return false
	}
	key := selectionTrackKey(tr)
	return key != "" && st.selected[key]
}

func (a *app) isTrackSelectedPeek(tr *qqmusic.Track) bool {
	st := &a.selection
	st.ensure()
	if !st.active.Peek() || st.scope != a.currentSelectionScope() {
		return false
	}
	key := selectionTrackKey(tr)
	return key != "" && st.selected[key]
}

func (a *app) selectionCount() int {
	st := &a.selection
	st.ensure()
	if !st.active.Peek() || st.scope != a.currentSelectionScope() {
		return 0
	}
	return len(a.selectedTracks(a.currentSelectableTracks()))
}

func (a *app) enterSelection(tracks []qqmusic.Track) {
	if !a.isCurrentListSelectable() || len(tracks) == 0 {
		return
	}
	st := &a.selection
	st.ensure()
	scope := a.currentSelectionScope()
	if st.scope != scope {
		clear(st.selected)
		st.anchor = 0
		st.hasAnchor = false
	}
	st.scope = scope
	st.tracksScope = scope
	st.tracks = tracks
	st.active.Set(true)
	st.bump()
}

func (a *app) exitSelection() {
	a.clearSelection()
}

func (a *app) clearSelection() {
	st := &a.selection
	if st.active == nil && st.rev == nil && st.confirm == nil && len(st.selected) == 0 && len(st.tracks) == 0 {
		return
	}
	st.ensure()
	wasActive := st.active.Peek()
	hadSelected := len(st.selected) > 0
	wasConfirm := st.confirm.Peek()
	clear(st.selected)
	st.anchor = 0
	st.hasAnchor = false
	st.tracks = nil
	st.tracksScope = selectionScope{}
	st.confirmSpec = batchRemoveSpec{}
	st.confirmTracks = nil
	if wasConfirm {
		st.confirm.Set(false)
	}
	if wasActive {
		st.active.Set(false)
	}
	if wasActive || hadSelected || wasConfirm {
		st.bump()
	}
}

func (a *app) toggleSelectIndex(tracks []qqmusic.Track, i int) {
	if i < 0 || i >= len(tracks) || !a.isCurrentListSelectable() {
		return
	}
	st := &a.selection
	st.ensure()
	scope := a.currentSelectionScope()
	if !st.active.Peek() || st.scope != scope {
		clear(st.selected)
		st.scope = scope
		st.anchor = 0
		st.hasAnchor = false
		st.active.Set(true)
	}
	st.tracksScope = scope
	st.tracks = tracks
	key := selectionTrackKey(&tracks[i])
	if key == "" {
		return
	}
	if st.selected[key] {
		delete(st.selected, key)
	} else {
		st.selected[key] = true
	}
	st.anchor = i
	st.hasAnchor = true
	st.bump()
}

func (a *app) selectRangeTo(tracks []qqmusic.Track, i int) {
	if i < 0 || i >= len(tracks) || !a.isCurrentListSelectable() {
		return
	}
	st := &a.selection
	st.ensure()
	scope := a.currentSelectionScope()
	if !st.active.Peek() || st.scope != scope {
		clear(st.selected)
		st.scope = scope
		st.anchor = i
		st.hasAnchor = true
		st.active.Set(true)
	}
	st.tracksScope = scope
	st.tracks = tracks
	anchor := i
	if st.hasAnchor && st.anchor >= 0 && st.anchor < len(tracks) {
		anchor = st.anchor
	} else {
		st.anchor = i
		st.hasAnchor = true
	}
	lo, hi := min(anchor, i), max(anchor, i)
	for idx := lo; idx <= hi; idx++ {
		if key := selectionTrackKey(&tracks[idx]); key != "" {
			st.selected[key] = true
		}
	}
	st.bump()
}

func (a *app) selectAllLoaded(tracks []qqmusic.Track) {
	if len(tracks) == 0 || !a.isCurrentListSelectable() {
		return
	}
	st := &a.selection
	st.ensure()
	scope := a.currentSelectionScope()
	if !st.active.Peek() || st.scope != scope {
		clear(st.selected)
		st.scope = scope
		st.anchor = 0
		st.hasAnchor = false
		st.active.Set(true)
	}
	st.tracksScope = scope
	st.tracks = tracks
	for i := range tracks {
		if key := selectionTrackKey(&tracks[i]); key != "" {
			st.selected[key] = true
		}
	}
	st.bump()
}

func (a *app) allLoadedSelected(tracks []qqmusic.Track) bool {
	if len(tracks) == 0 {
		return false
	}
	st := &a.selection
	st.ensure()
	if !st.active.Peek() || st.scope != a.currentSelectionScope() {
		return false
	}
	seenAny := false
	for i := range tracks {
		key := selectionTrackKey(&tracks[i])
		if key == "" {
			continue
		}
		seenAny = true
		if !st.selected[key] {
			return false
		}
	}
	return seenAny
}

func (a *app) toggleSelectAll(tracks []qqmusic.Track) {
	if len(tracks) == 0 || !a.isCurrentListSelectable() {
		return
	}
	st := &a.selection
	st.ensure()
	if a.allLoadedSelected(tracks) {
		clear(st.selected)
		st.anchor = 0
		st.hasAnchor = false
		st.tracks = tracks
		st.bump()
		return
	}
	a.selectAllLoaded(tracks)
}

func (a *app) selectAllCurrent() {
	if !a.isCurrentListSelectable() {
		return
	}
	tracks := a.currentSelectableTracks()
	if len(tracks) == 0 {
		return
	}
	a.selectAllLoaded(tracks)
}

func (a *app) currentSelectableTracks() []qqmusic.Track {
	switch a.route.page {
	case pagePlaylist:
		if pl := a.playlists[a.route.id]; pl != nil {
			return pl.Tracks
		}
	case pageAlbum:
		if d := a.albums[a.route.id]; d != nil && d.album != nil {
			return d.album.Songs
		}
	case pageArtist:
		if d := a.artists[a.route.id]; d != nil {
			if a.artistTab == artistLatest {
				return d.latest
			}
			if a.artistTab == artistHot && d.profile != nil {
				return d.profile.Songs
			}
		}
	case pageDaily:
		return a.daily
	case pageSongShelf:
		if a.route.shelf != nil {
			return a.route.shelf.Tracks
		}
	case pageSearch:
		if d := a.searches[a.route]; d != nil {
			return d.displaySongs()
		}
	case pageRecent:
		return a.recentTracks()
	case pagePurchased:
		if d := a.purchased[purchasedSongs]; d != nil {
			return d.songs
		}
	case pageLocal:
		if a.route.tab == localDownloading {
			return nil
		}
		if a.selection.tracksScope == a.currentSelectionScope() && a.selection.tracks != nil {
			return a.selection.tracks
		}
		rows, _ := a.localTrackData(a.route.tab)
		return localTrackList(rows)
	}
	return nil
}

// selectedTracks returns selected tracks in current list order, deduplicated by track key.
func (a *app) selectedTracks(tracks []qqmusic.Track) []qqmusic.Track {
	st := &a.selection
	if st.selected == nil || len(st.selected) == 0 || len(tracks) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(st.selected))
	out := make([]qqmusic.Track, 0, min(len(st.selected), len(tracks)))
	for i := range tracks {
		tr := tracks[i]
		key := selectionTrackKey(&tr)
		if key == "" || !st.selected[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tr)
	}
	return out
}

func (a *app) batchRemoveSpecFor(count int) batchRemoveSpec {
	switch a.route.page {
	case pagePlaylist:
		if a.isLikedPlaylist(a.route.id) && a.route.tab == 0 {
			return batchRemoveSpec{
				kind:    batchRemoveUnlike,
				label:   "取消喜欢",
				title:   "取消喜欢",
				message: fmt.Sprintf("确定将选中的 %d 首歌曲从「我喜欢」取消喜欢吗？", count),
				confirm: "取消喜欢",
				pid:     a.route.id,
			}
		}
		if a.editable(a.route.id) != nil {
			return batchRemoveSpec{
				kind:    batchRemovePlaylist,
				label:   "从歌单移除",
				title:   "从歌单移除",
				message: fmt.Sprintf("确定从当前歌单移除选中的 %d 首歌曲吗？", count),
				confirm: "移除",
				pid:     a.route.id,
			}
		}
	case pageLocal:
		switch a.route.tab {
		case localDownloaded:
			return batchRemoveSpec{
				kind:    batchRemoveDownloaded,
				label:   "删除下载",
				title:   "删除下载",
				message: fmt.Sprintf("会从磁盘删除 %d 首已下载的音频文件，删除后无法恢复。", count),
				confirm: "删除",
			}
		case localCached:
			return batchRemoveSpec{
				kind:    batchRemoveCached,
				label:   "移除缓存",
				title:   "移除缓存",
				message: fmt.Sprintf("确定移除选中的 %d 首已缓存的音频文件吗？", count),
				confirm: "移除",
			}
		case localImported:
			return batchRemoveSpec{
				kind:    batchRemoveImported,
				label:   "从列表移除",
				title:   "从列表移除",
				message: fmt.Sprintf("仅从列表移除 %d 首歌曲，保留磁盘原文件。", count),
				confirm: "移除",
			}
		}
	case pageRecent:
		message := fmt.Sprintf("确定从最近播放移除选中的 %d 首记录吗？", count)
		if a.recentSync.enabled {
			message = fmt.Sprintf("将从本机和 QQ 音乐云端移除选中的 %d 首歌曲的播放记录。", count)
		}
		return batchRemoveSpec{
			kind:    batchRemoveRecent,
			label:   "移除记录",
			title:   "移除记录",
			message: message,
			confirm: "移除",
		}
	}
	return batchRemoveSpec{}
}

func (a *app) batchCapabilitiesFor(tracks []qqmusic.Track) batchCapabilities {
	sel := a.selectedTracks(tracks)
	var playable, online int
	for i := range sel {
		if a.canPlay(&sel[i]) {
			playable++
		}
		if !isLocalTrack(sel[i]) && sel[i].ID > 0 {
			online++
		}
	}
	inLocalDownloaded := a.route.page == pageLocal && a.route.tab == localDownloaded
	inLocalImported := a.route.page == pageLocal && a.route.tab == localImported
	inLiked := a.route.page == pagePlaylist && a.isLikedPlaylist(a.route.id) && a.route.tab == 0

	caps := batchCapabilities{
		selectedCount: len(sel),
		playableCount: playable,
		onlineCount:   online,
		canPlayNext:   playable > 0,
		canPlayNow:    playable > 0,
		showDownload:  !inLocalDownloaded && !inLocalImported,
		canDownload:   online > 0,
		showAddToPl:   !inLocalImported,
		canAddToPl:    online > 0,
	}

	// Only 「我喜欢」 exposes destructive 「取消喜欢」; all other online lists
	// expose a positive 「喜欢」 button (disabled when all selected online tracks
	// are already liked).
	if !inLocalImported && !inLiked {
		n, _ := a.batchLikeIntent(sel, false)
		caps.showLike = true
		caps.likeCount = n
		caps.willLike = true
		caps.canLike = n > 0
		caps.likeLabel = "喜欢"
	}

	spec := a.batchRemoveSpecFor(len(sel))
	if spec.kind != batchRemoveNone {
		caps.remove = spec
		caps.showRemove = true
		if spec.kind == batchRemoveUnlike || spec.kind == batchRemovePlaylist {
			caps.canRemove = online > 0
		} else {
			caps.canRemove = len(sel) > 0
		}
	}
	return caps
}

func (a *app) currentBatchCapabilities() batchCapabilities {
	return a.batchCapabilitiesFor(a.currentSelectableTracks())
}

func (a *app) filterPlayable(tracks []qqmusic.Track) (playable []qqmusic.Track, skipped int) {
	playable = make([]qqmusic.Track, 0, len(tracks))
	for i := range tracks {
		if a.canPlay(&tracks[i]) {
			playable = append(playable, tracks[i])
		} else {
			skipped++
		}
	}
	return playable, skipped
}

func (a *app) batchPlayNext(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	playable, skipped := a.filterPlayable(sel)
	if len(playable) == 0 {
		return
	}
	a.pl.PlayNextBatch(playable)
	if skipped > 0 {
		a.toast = fmt.Sprintf("已添加 %d 首到下一首播放，跳过 %d 首不可播放", len(playable), skipped)
	} else {
		a.toast = fmt.Sprintf("已添加 %d 首到下一首播放", len(playable))
	}
	a.exitSelection()
	a.refreshView()
}

func (a *app) batchPlayNow(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	playable, _ := a.filterPlayable(sel)
	if len(playable) == 0 {
		return
	}
	a.pl.PlayQueue(playable, 0)
	a.exitSelection()
	a.refreshView()
}

func (a *app) batchDownload(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	if len(sel) == 0 {
		return
	}
	a.enqueueDownloads(sel)
	a.exitSelection()
}

func (a *app) batchAddToPlaylist(pid int64, tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	if len(sel) == 0 {
		return
	}
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	a.addTracksToPlaylist(pid, sel)
	a.exitSelection()
	a.refreshView()
}

func (a *app) batchNewPlaylist(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	if len(sel) == 0 {
		return
	}
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	a.newPlaylistWithTracks(sel)
	a.exitSelection()
	a.refreshView()
}

func (a *app) batchToggleLike(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	inLiked := a.route.page == pagePlaylist && a.isLikedPlaylist(a.route.id) && a.route.tab == 0
	if inLiked {
		a.requestBatchRemove(tracks)
		return
	}
	n, _ := a.batchLikeIntent(sel, false)
	if n == 0 {
		return
	}
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	a.setTracksLiked(sel, true)
	a.exitSelection()
	a.refreshView()
}

func (a *app) requestBatchRemove(tracks []qqmusic.Track) {
	sel := a.selectedTracks(tracks)
	if len(sel) == 0 {
		return
	}
	spec := a.batchRemoveSpecFor(len(sel))
	if spec.kind == batchRemoveNone {
		return
	}
	if (spec.kind == batchRemoveUnlike || spec.kind == batchRemovePlaylist) && a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	st := &a.selection
	st.ensure()
	st.confirmSpec = spec
	st.confirmTracks = sel
	st.confirm.Set(true)
}

func (a *app) closeBatchConfirm() {
	st := &a.selection
	st.ensure()
	st.confirmSpec = batchRemoveSpec{}
	st.confirmTracks = nil
	st.confirm.Set(false)
}

func (a *app) confirmBatchRemove() {
	st := &a.selection
	st.ensure()
	spec := st.confirmSpec
	tracks := st.confirmTracks
	st.confirmSpec = batchRemoveSpec{}
	st.confirmTracks = nil
	st.confirm.Set(false)
	if spec.kind == batchRemoveNone || len(tracks) == 0 {
		return
	}
	ids := make([]int64, 0, len(tracks))
	for i := range tracks {
		if tracks[i].ID != 0 {
			ids = append(ids, tracks[i].ID)
		}
	}
	switch spec.kind {
	case batchRemovePlaylist:
		a.removeTracksFromPlaylist(spec.pid, tracks)
	case batchRemoveUnlike:
		a.setTracksLiked(tracks, false)
	case batchRemoveDownloaded:
		a.removeDownloads(ids)
	case batchRemoveCached:
		a.removeCachedTracks(ids)
	case batchRemoveImported:
		a.removeLocalMusicTracks(ids)
	case batchRemoveRecent:
		a.removeRecentTracks(tracks)
	case batchClearRecent:
		a.clearRecent()
	}
	a.exitSelection()
	a.refreshView()
}

func (a *app) ownedPlaylistTargets(excludeID int64) []*qqmusic.Playlist {
	var to []*qqmusic.Playlist
	for i := range a.mine {
		if pl := &a.mine[i]; pl.SpecialType != 5 && pl.ID != excludeID {
			to = append(to, pl)
		}
	}
	return to
}

func (a *app) batchAddToPlaylistMenu(m *ui.Menu, tracks []qqmusic.Track, pid int64) {
	m.Item("新建歌单…").OnClick(a.action(func() {
		a.batchNewPlaylist(tracks)
	}))
	to := a.ownedPlaylistTargets(pid)
	if len(to) > 0 {
		m.Separator()
	}
	for _, pl := range to {
		plID := pl.ID
		m.Item(pl.Name).OnClick(a.action(func() {
			a.batchAddToPlaylist(plID, tracks)
		}))
	}
}

// batchSongItems builds the desktop right-click menu when right-clicking a
// selected row inside multi-select mode.
func (a *app) batchSongItems(tracks []qqmusic.Track, pid int64) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		caps := a.batchCapabilitiesFor(tracks)
		m.Item("立即播放所选").Disabled(!caps.canPlayNow).OnClick(a.action(func() {
			a.batchPlayNow(tracks)
		}))
		m.Item("下一首播放").Disabled(!caps.canPlayNext).OnClick(a.action(func() {
			a.batchPlayNext(tracks)
		}))
		if caps.showDownload {
			m.Item("下载").Disabled(!caps.canDownload).OnClick(a.action(func() {
				a.batchDownload(tracks)
			}))
		}
		if caps.showAddToPl {
			m.Separator()
			if a.profile == nil {
				m.Item("添加到歌单…").Disabled(!caps.canAddToPl).OnClick(a.action(func() {
					a.showMain()
					a.openLogin()
				}))
			} else {
				m.Submenu("添加到歌单", func(sub *ui.Menu) {
					a.batchAddToPlaylistMenu(sub, tracks, pid)
				}).Disabled(!caps.canAddToPl)
			}
		}
		if caps.showLike {
			m.Item(caps.likeLabel).Disabled(!caps.canLike).OnClick(a.action(func() {
				a.batchToggleLike(tracks)
			}))
		}
		if caps.showRemove {
			m.Separator()
			m.Item(caps.remove.label).Disabled(!caps.canRemove).OnClick(a.action(func() {
				a.requestBatchRemove(tracks)
			}))
		}
	}
}

// batchSelectButton is the restrained secondary pill button placed in covered
// desktop track-list headers.
func (a *app) batchSelectButton(tracks []qqmusic.Track) ui.Element {
	p := a.pal
	return pillButton(iconListChecks, "批量", p.hover.Over(p.bg), p.text).
		Label("批量").
		Disabled(len(tracks) == 0).
		OnClick(func() {
			a.enterSelection(tracks)
		})
}

func (a *app) selectionCheckbox(checked func() bool) ui.Element {
	p := a.pal
	box := ui.Box().Style(
		s.Width(18), s.Height(18), s.Radius(5),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.BorderWidth(1.5),
		s.Dynamic(func() s.Attr {
			if checked() {
				return s.Of(s.Background(p.accent), s.BorderColor(p.accent))
			}
			return s.Of(s.Background(s.Transparent), s.BorderColor(p.muted.Alpha(0.55)))
		}),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true}),
	)
	box.Children(func() {
		ui.Show(checked, func() {
			ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.TextColor(p.onAccent))
		})
	})
	return box
}

func selectionCapsuleSurface(p palette) (fill, edge s.Color, border float32, shadow []s.BoxShadow) {
	pop := popoverColors(p.dark)
	if p.dark {
		return pop.fill.Alpha(0.94), pop.edge, 1,
			[]s.BoxShadow{{Y: 10, Blur: 26, Spread: -6, Color: radixBlack(7)}}
	}
	return pop.fill.Alpha(0.96), pop.edge, pop.border, pop.shadow
}

func (a *app) selectionBarButton(label string, icon *ui.SVG, color s.Color, disabled bool, height float32) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Label(label).Disabled(disabled).FocusRing(false).Style(
		s.Height(height), s.Padding(0, 12), s.Gap(5), s.Radius(999),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(color),
		s.Hover(s.Background(radixSage(p.dark, 3))),
		s.Pressed(s.Background(radixSage(p.dark, 4)), s.Scale(0.97)),
		s.Disabled(s.Opacity(0.4)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true, Pose: true}),
	)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14))
		}
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true))
	})
	return b
}

// selectionTopBar renders the lightweight desktop selection bar at the top of
// the main pane while multi-select is active.
func (a *app) selectionTopBar() {
	c := ui.Current()
	ui.Show(a.selectionActive, func() {
		p := a.pal
		fill, edge, border, shadow := selectionCapsuleSurface(p)
		top := func() s.Length { return s.Px(topBarFor(c) + 4) }
		ui.Row().Key("selection-top-bar").Style(
			s.Position(s.Absolute), s.Top(top), s.Left(0), s.Right(0),
			s.Justify(s.Center),
		).PassThrough(true).Children(func() {
			ui.Row().Style(
				s.Height(40), s.Padding(4), s.Gap(8), s.Radius(999),
				s.Align(s.Center), s.Background(fill), s.BorderWidth(border), s.BorderColor(edge),
				s.Shadow(shadow),
				s.Enter(s.Y(-6), s.Opacity(0)), s.Exit(s.Y(-6), s.Opacity(0)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true, Opacity: true}),
			).Material(glass.Blur{Radius: 14}).Children(func() {
				a.selectionBarButton("取消", iconX, p.muted, false, 32).OnClick(func() {
					a.exitSelection()
				})
				ui.Dynamic(func() {
					a.selectionRev()
					a.viewRevision()
					count := a.selectionCount()
					ui.Textf("已选 %d 首", count).Style(s.FontSize(13), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.text), s.Padding(0, 6))
				})
				ui.Dynamic(func() {
					a.selectionRev()
					a.viewRevision()
					tracks := a.currentSelectableTracks()
					label := "全选"
					if a.allLoadedSelected(tracks) {
						label = "取消全选"
					}
					a.selectionBarButton(label, nil, p.accent, len(tracks) == 0, 32).OnClick(func() {
						a.toggleSelectAll(a.currentSelectableTracks())
					})
				})
			})
		})
	})
}

// selectionActionBar renders the centered floating capsule above playerBar
// while desktop multi-select is active.
func (a *app) selectionActionBar() {
	ui.Show(a.selectionActive, func() {
		p := a.pal
		fill, edge, border, shadow := selectionCapsuleSurface(p)
		ui.Row().Key("selection-action-bar").Style(
			s.Position(s.Absolute), s.Bottom(playerBarHeight+selectionActionBarGap),
			s.Left(0), s.Right(0), s.Justify(s.Center),
		).PassThrough(true).Children(func() {
			ui.Row().Style(
				s.Height(selectionActionBarHeight), s.Padding(6), s.Gap(2), s.Radius(999),
				s.Align(s.Center), s.Background(fill), s.BorderWidth(border), s.BorderColor(edge),
				s.Shadow(shadow),
				s.Enter(s.Y(10), s.Opacity(0)), s.Exit(s.Y(10), s.Opacity(0)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond}, Pose: true, Opacity: true}),
			).Material(glass.Blur{Radius: 14}).Children(func() {
				ui.Dynamic(func() {
					a.selectionRev()
					a.viewRevision()
					tracks := a.currentSelectableTracks()
					caps := a.batchCapabilitiesFor(tracks)
					var pid int64
					if a.route.page == pagePlaylist {
						pid = a.route.id
					}
					a.selectionBarButton("下一首播放", iconPlayNext, p.text, !caps.canPlayNext, 36).OnClick(func() {
						a.batchPlayNext(tracks)
					})
					if caps.showDownload {
						a.selectionBarButton("下载", iconDownload, p.text, !caps.canDownload, 36).OnClick(func() {
							a.batchDownload(tracks)
						})
					}
					if caps.showAddToPl {
						addBtn := a.selectionBarButton("添加到歌单", iconPlaylistAdd, p.text, !caps.canAddToPl, 36)
						if a.profile == nil {
							addBtn.OnClick(a.action(func() {
								a.showMain()
								a.openLogin()
							}))
						} else {
							addBtn.Menu(func(m *ui.Menu) {
								a.batchAddToPlaylistMenu(m, tracks, pid)
							})
						}
					}
					if caps.showLike {
						a.selectionBarButton(caps.likeLabel, iconHeart, p.text, !caps.canLike, 36).OnClick(func() {
							a.batchToggleLike(tracks)
						})
					}
					if caps.showRemove {
						ui.Box().Style(s.Width(1), s.Height(18), s.Background(p.hairline), s.Margin(0, 4))
						a.selectionBarButton(caps.remove.label, iconTrash, radixRed(p.dark, 10), !caps.canRemove, 36).OnClick(func() {
							a.requestBatchRemove(tracks)
						})
					}
				})
			})
		})
	})
}

// batchConfirmDialog confirms destructive batch removal/delete/unlike actions.
func (a *app) batchConfirmDialog() {
	st := &a.selection
	st.ensure()
	ui.DialogBase(st.confirm, func(backdrop, panel ui.Element) {
		p := a.pal
		backdrop.Style(s.Background(radixInk.Alpha(0.35)))
		styleDialogPanel(panel.Key("batch-confirm"), p, 8)
		spec := st.confirmSpec
		ui.Text(spec.title).Style(s.FontSize(17), s.FontWeight(700))
		ui.Text(spec.message).Style(s.FontSize(13), s.TextColor(p.muted), s.LineHeight(1.45))
		ui.Row().Style(s.Gap(10), s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
			pillButton(nil, "取消", p.hover.Over(p.bg), p.text).OnClick(func() {
				a.closeBatchConfirm()
			})
			pillButton(nil, spec.confirm, radixRed(p.dark, 9), radixPaper).OnClick(func() {
				a.confirmBatchRemove()
			})
		})
	})
}
