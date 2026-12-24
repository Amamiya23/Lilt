package app

import (
	"errors"
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Tests replace the requests for liking songs and albums.
var (
	likeSong        = qqmusic.Like
	likeTracks      func([]int64, bool) error
	likeTrackItems  = qqmusic.LikeTracksWithMIDs
	readLikedAlbums = qqmusic.LikedAlbums
	readAlbumLiked  = qqmusic.AlbumLiked
	likeAlbum       = qqmusic.LikeAlbum
)

const likedAlbumsLimit = 30

type likedAlbumData struct {
	albums []qqmusic.AlbumProfile
	page   paged
}

// Each collection keeps its own place when switching tabs or returning from a detail page.
type likedScrollState struct {
	songs  listScrollState
	albums listScrollState
}

func (a *app) isLikedPlaylist(id int64) bool {
	return id > 0 && a.likedPlaylist() == id
}

func (a *app) loadLikedAlbums(again bool) {
	if a.profile == nil || a.likedAlbums != nil && !again {
		return
	}
	d := &likedAlbumData{}
	a.likedAlbums = d
	a.moreLikedAlbums(d)
}

func (a *app) moreLikedAlbums(d *likedAlbumData) {
	if a.profile == nil || d.page.loading {
		return
	}
	uid, offset := a.profile.UserID, len(d.albums)
	d.page.loading, d.page.err = true, ""
	go func() {
		albums, more, err := readLikedAlbums(likedAlbumsLimit, offset)
		a.post(func() {
			if a.profile == nil || a.profile.UserID != uid || a.likedAlbums != d {
				return
			}
			d.page.loading = false
			if err != nil {
				d.page.err = "收藏专辑加载失败"
				return
			}
			d.albums = append(d.albums, albums...)
			d.page.loaded, d.page.more = true, more && len(albums) > 0
		})
	}()
}

func (a *app) likedPlaylistPage(id int64) {
	if a.mobile {
		a.mobileLikedPlaylistPage(id)
		return
	}
	pl := a.playlists[id]
	content := route{page: pagePlaylist, id: id}
	header := func() {
		a.likedCollectionHeader(id)
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Margin(0, 0, 18, 0)).Children(func() {
			tab := a.route.tab
			a.segments(segmentLiked, &tab, func() {
				r := a.route
				r.tab = tab
				a.show(r)
			}, "单曲", "专辑")
		})
	}
	if a.route.tab == 1 {
		d := a.likedAlbums
		if d == nil {
			a.loadLikedAlbums(false)
			d = a.likedAlbums
		}
		a.listPageWithKey(content, &a.likedScroll.albums, func() {
			header()
			if d == nil {
				return
			}
			a.albumGrid(d.albums)
			if !d.page.loaded && d.page.loading {
				a.playlistCardsSkeleton(a.pageShimmer(), a.columns(156), 156, false)
				return
			}
			a.pageFoot(&d.page, func() { a.moreLikedAlbums(d) })
			if d.page.loaded && len(d.albums) == 0 {
				a.empty("暂无收藏专辑")
			}
		})
		return
	}
	if pl == nil {
		if a.loadingPl[id] {
			a.listPageWithKey(content, &a.likedScroll.songs, func() {
				a.trackSkeletonRows(a.pageShimmer(), true, header)
			})
		} else {
			a.listPageWithKey(content, &a.likedScroll.songs, func() {
				header()
				a.centered(a.plErr[id], func() { a.loadPlaylist(id, false) })
			})
		}
		return
	}
	a.trackRowsWithKey(content, &a.likedScroll.songs, pl.Tracks, true, header)
}

func (a *app) likedAlbumsPage() {
	if a.mobile {
		a.mobileLikedAlbumsPage()
	}
}

func (a *app) likedCollectionHeader(id int64) {
	if a.mobile {
		a.mobileLikedHeader(id)
		return
	}
	p := a.pal
	pl := a.playlists[id]
	loaded := pl != nil
	if pl == nil {
		for i := range a.mine {
			if a.mine[i].ID == id {
				pl = &a.mine[i]
				break
			}
		}
	}
	if pl == nil {
		pl = &qqmusic.Playlist{ID: id, Name: "我喜欢"}
	}
	count := pl.TrackCount
	if loaded {
		count = len(pl.Tracks)
	}
	meta := fmt.Sprintf("%d 首单曲", count)
	if a.route.tab == 1 {
		meta = "正在加载专辑"
		if d := a.likedAlbums; d != nil {
			switch {
			case d.page.loaded:
				more := ""
				if d.page.more {
					more = "+"
				}
				meta = fmt.Sprintf("%d%s 张专辑", len(d.albums), more)
			case d.page.err != "":
				meta = "专辑暂不可用"
			}
		}
	}
	a.collectionHeader(pl, "收藏", meta, func() {
		if a.route.tab == 1 {
			d := a.likedAlbums
			pillButton(iconReload, "刷新", p.hover.Over(p.bg), p.text).
				Label("刷新收藏专辑").Disabled(d == nil || d.page.loading).
				OnClick(a.action(func() { a.loadLikedAlbums(true) }))
			return
		}
		pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(!loaded || len(pl.Tracks) == 0).
			OnClick(func() {
				if a.pl.Shuffle() {
					a.pl.ToggleShuffle()
				}
				a.pl.PlayQueue(pl.Tracks, firstPlayable(pl.Tracks))
			})
		pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).Disabled(!loaded || len(pl.Tracks) == 0).
			OnClick(func() {
				if !a.pl.Shuffle() {
					a.pl.ToggleShuffle()
				}
				a.pl.PlayQueue(pl.Tracks, firstPlayable(pl.Tracks))
			})
		a.batchSelectButton(pl.Tracks)
	})
}

func (a *app) loadAlbumLike(d *albumData) {
	if a.profile == nil || d.album == nil || d.album.MID == "" || d.likeUID == a.profile.UserID && (d.likeLoading || d.likeKnown) {
		return
	}
	uid, mid := a.profile.UserID, d.album.MID
	d.likeUID, d.likeKnown, d.likeLoading = uid, false, true
	go func() {
		liked, err := readAlbumLiked(mid)
		a.post(func() { a.albumLikeStatusAnswered(uid, d, liked, err) })
	}()
}

func (a *app) albumLikeStatusAnswered(uid int64, d *albumData, liked bool, err error) {
	if a.profile == nil || a.profile.UserID != uid || d.likeUID != uid {
		return
	}
	d.likeLoading = false
	if err == nil {
		d.liked, d.likeKnown = liked, true
	}
}

func (a *app) albumLikeButton(al *qqmusic.AlbumProfile) {
	d := a.albums[al.ID]
	if d == nil || al.MID == "" {
		return
	}
	if a.profile != nil && (d.likeUID != a.profile.UserID || !d.likeKnown) {
		label := "重试专辑收藏状态"
		if d.likeLoading {
			label = "正在读取专辑收藏状态"
		}
		iconButton(iconReload, 20, a.pal.muted, label).Disabled(d.likeLoading).
			OnClick(a.action(func() { a.loadAlbumLike(d) }))
		return
	}
	icon, label, color := iconHeart, "收藏专辑", a.pal.muted
	if a.profile != nil && d.likeUID == a.profile.UserID && d.likeKnown && d.liked {
		icon, label, color = iconHeartFill, "取消收藏专辑", radixRed(a.pal.dark, 9)
	}
	iconButton(icon, 20, color, label).Disabled(d.likeLoading).
		OnClick(a.action(func() { a.toggleAlbumLike(d) }))
}

func (a *app) toggleAlbumLike(d *albumData) {
	if a.profile == nil {
		a.openLogin()
		return
	}
	if d.album == nil || d.album.MID == "" || d.likeLoading {
		return
	}
	if d.likeUID != a.profile.UserID || !d.likeKnown {
		a.loadAlbumLike(d)
		return
	}
	uid, mid := a.profile.UserID, d.album.MID
	liked := !(d.likeUID == uid && d.likeKnown && d.liked)
	d.likeUID, d.likeLoading = uid, true
	go func() {
		err := likeAlbum(mid, liked)
		a.post(func() { a.albumLikeAnswered(uid, d, liked, err) })
	}()
}

func (a *app) albumLikeAnswered(uid int64, d *albumData, liked bool, err error) {
	if a.profile == nil || a.profile.UserID != uid || d.likeUID != uid {
		return
	}
	d.likeLoading = false
	if err != nil {
		a.toast = "专辑收藏操作失败，请稍后再试"
		return
	}
	d.liked, d.likeKnown = liked, true
	// Re-read the collection next time; its ordering belongs to QQ Music.
	a.likedAlbums = nil
	if a.route.page == pageLikedAlbums || a.route.page == pagePlaylist && a.route.tab == 1 && a.isLikedPlaylist(a.route.id) {
		a.loadLikedAlbums(false)
	}
}

var readLikedIDs = qqmusic.LikedIDs

// loadLiked loads the listener's liked songs.
func (a *app) loadLiked(uid int64) {
	fetch := readLikedIDs
	var cache *player.Cache
	if a.pl != nil {
		cache = a.pl.Cache
	}
	go func() {
		if cache != nil {
			if ids, at, ok := cache.LookupLikedIDs(uid); ok {
				a.post(func() {
					if a.profile != nil && a.profile.UserID == uid && a.liked == nil {
						a.liked = make(map[int64]bool, len(ids))
						for _, id := range ids {
							a.liked[id] = true
						}
					}
				})
				if !at.IsZero() && time.Since(at) < 10*time.Minute {
					return
				}
			}
		}
		ids, err := fetch(uid)
		a.post(func() {
			if err != nil || a.profile == nil || a.profile.UserID != uid {
				return
			}
			a.liked = make(map[int64]bool, len(ids))
			for _, id := range ids {
				a.liked[id] = true
			}
			if cache != nil {
				snapshot := append([]int64(nil), ids...)
				a.homeWriter.submit(func() { cache.KeepLikedIDs(uid, snapshot) })
			}
		})
	}()
}

// toggleLike updates the song's heart immediately and rolls it back if
// the request fails. Signed out, it asks the listener to sign in.
func (a *app) toggleLike(tr *qqmusic.Track) {
	if tr == nil || isLocalTrack(*tr) {
		return
	}
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	if a.liked == nil {
		a.liked = map[int64]bool{}
	}
	if a.likeGen == nil {
		a.likeGen = map[int64]int{}
	}
	uid := a.profile.UserID
	id, like := tr.ID, !a.liked[tr.ID]
	gen := a.likeGen[id] + 1
	a.likeGen[id] = gen
	a.setLiked(id, like)
	if a.media != nil {
		a.media.refresh()
	}
	go func() {
		err := likeSong(id, like)
		a.post(func() {
			if a.profile == nil || a.profile.UserID != uid || a.likeGen[id] != gen {
				return
			}
			if err != nil {
				a.setLiked(id, !like)
				a.toast = "操作失败，请稍后再试"
				if a.media != nil {
					a.media.refresh()
				}
				return
			}
			if a.pl != nil && a.pl.Cache != nil {
				cache := a.pl.Cache
				ids := make([]int64, 0, len(a.liked))
				for id, liked := range a.liked {
					if liked {
						ids = append(ids, id)
					}
				}
				a.homeWriter.submit(func() { cache.KeepLikedIDs(uid, ids) })
			}
			// The liked songs' playlist changed: load it anew when shown.
			for _, pl := range a.mine {
				if pl.SpecialType == 5 {
					a.invalidatePlaylist(pl.ID)
					if a.route.page == pagePlaylist && a.route.id == pl.ID {
						a.loadPlaylist(pl.ID, false)
					}
				}
			}
		})
	}()
}

// batchLikeIntent determines how many unique online tracks are eligible for the
// batch like/unlike action. Only the "我喜欢" page unlikes; all other lists
// expose a positive "喜欢" action enabled iff at least one selected online track
// is not yet liked.
func (a *app) batchLikeIntent(tracks []qqmusic.Track, inLikedPage bool) (applicable int, willLike bool) {
	seen := make(map[int64]bool, len(tracks))
	online := 0
	unliked := 0
	for _, tr := range tracks {
		if isLocalTrack(tr) || tr.ID <= 0 || seen[tr.ID] {
			continue
		}
		seen[tr.ID] = true
		online++
		if !a.liked[tr.ID] {
			unliked++
		}
	}
	if inLikedPage {
		return online, false
	}
	return unliked, true
}

// reloadLikedFromServer forces an authoritative server read of liked song IDs
// (bypassing the 10-minute cache) and merges authoritative state ONLY for the
// batch target IDs whose likeGen has not advanced, so concurrent likes on
// unrelated songs or newer toggles on batch songs are never overwritten.
func (a *app) reloadLikedFromServer(uid int64, gens map[int64]int) {
	fetch := readLikedIDs
	cache := a.playerCache()
	go func() {
		ids, err := fetch(uid)
		a.post(func() {
			if err != nil || a.profile == nil || a.profile.UserID != uid {
				return
			}
			serverSet := make(map[int64]bool, len(ids))
			for _, id := range ids {
				serverSet[id] = true
			}
			for id, startGen := range gens {
				if a.likeGen[id] == startGen {
					a.setLiked(id, serverSet[id])
				}
			}
			if cache != nil {
				snapshot := make([]int64, 0, len(a.liked))
				for id, ok := range a.liked {
					if ok {
						snapshot = append(snapshot, id)
					}
				}
				a.homeWriter.submit(func() { cache.KeepLikedIDs(uid, snapshot) })
			}
			if a.media != nil {
				a.media.refresh()
			}
		})
	}()
}

// setTracksLiked updates the liked state for all unique online tracks that are
// not already in the target state, rolling back on request failure.
func (a *app) setTracksLiked(tracks []qqmusic.Track, liked bool) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	ids, skippedLocal := collectOnlineTrackIDs(tracks)
	var target []int64
	var targetTracks []qqmusic.Track
	byID := make(map[int64]qqmusic.Track, len(tracks))
	for _, tr := range tracks {
		if !isLocalTrack(tr) && tr.ID > 0 {
			if _, ok := byID[tr.ID]; !ok {
				byID[tr.ID] = tr
			}
		}
	}
	skippedSame := 0
	for _, id := range ids {
		if a.liked[id] == liked {
			skippedSame++
			continue
		}
		target = append(target, id)
		if tr, ok := byID[id]; ok {
			targetTracks = append(targetTracks, tr)
		} else {
			targetTracks = append(targetTracks, qqmusic.Track{ID: id})
		}
	}
	if len(target) == 0 {
		switch {
		case skippedLocal > 0 && skippedSame == 0:
			a.toast = "本地歌曲暂不支持喜欢"
		case liked:
			a.toast = "所选歌曲均已喜欢"
		default:
			a.toast = "所选歌曲均未喜欢"
		}
		return
	}
	if a.liked == nil {
		a.liked = map[int64]bool{}
	}
	if a.likeGen == nil {
		a.likeGen = map[int64]int{}
	}
	uid := a.profile.UserID
	gens := make(map[int64]int, len(target))
	for _, id := range target {
		gen := a.likeGen[id] + 1
		a.likeGen[id] = gen
		gens[id] = gen
		a.setLiked(id, liked)
	}
	if a.media != nil {
		a.media.refresh()
	}
	go func() {
		var err error
		if likeTracks != nil {
			err = likeTracks(target, liked)
		} else {
			err = likeTrackItems(targetTracks, liked)
		}
		a.post(func() {
			if a.profile == nil || a.profile.UserID != uid {
				return
			}
			var stillOwned []int64
			for _, id := range target {
				if a.likeGen[id] == gens[id] {
					stillOwned = append(stillOwned, id)
				}
			}
			if len(stillOwned) == 0 {
				return
			}
			refreshLikedState := func() {
				if cache := a.playerCache(); cache != nil {
					all := make([]int64, 0, len(a.liked))
					for id, ok := range a.liked {
						if ok {
							all = append(all, id)
						}
					}
					a.homeWriter.submit(func() { cache.KeepLikedIDs(uid, all) })
				}
				for _, pl := range a.mine {
					if pl.SpecialType == 5 {
						a.invalidatePlaylist(pl.ID)
						if a.route.page == pagePlaylist && a.route.id == pl.ID {
							a.loadPlaylist(pl.ID, false)
						}
					}
				}
			}
			if err != nil {
				var batchErr *qqmusic.BatchError
				confirmed := map[int64]bool{}
				uncertain := false
				if errors.As(err, &batchErr) {
					uncertain = batchErr.Uncertain
					for _, id := range batchErr.Succeeded {
						confirmed[id] = true
					}
				}
				okCount, failCount := 0, 0
				for _, id := range stillOwned {
					if confirmed[id] {
						okCount++
						continue
					}
					failCount++
					a.setLiked(id, !liked)
				}
				if uncertain {
					// Force authoritative server reload instead of caching a rolled-back guess.
					for _, pl := range a.mine {
						if pl.SpecialType == 5 {
							a.invalidatePlaylist(pl.ID)
							if a.route.page == pagePlaylist && a.route.id == pl.ID {
								a.loadPlaylist(pl.ID, false)
							}
						}
					}
					a.reloadLikedFromServer(uid, gens)
				} else if okCount > 0 {
					refreshLikedState()
				}
				switch {
				case okCount > 0 && liked:
					a.toast = fmt.Sprintf("已喜欢 %d 首，%d 首失败", okCount, failCount)
				case okCount > 0:
					a.toast = fmt.Sprintf("已取消喜欢 %d 首，%d 首失败", okCount, failCount)
				case uncertain:
					a.toast = "部分歌曲状态可能已变更，请刷新后检查"
				default:
					a.toast = "操作失败，请稍后再试"
				}
				if a.media != nil {
					a.media.refresh()
				}
				return
			}
			refreshLikedState()
			switch {
			case liked && skippedLocal > 0:
				a.toast = fmt.Sprintf("已喜欢 %d 首歌曲，跳过 %d 首本地歌曲", len(target), skippedLocal)
			case liked:
				a.toast = fmt.Sprintf("已喜欢 %d 首歌曲", len(target))
			case skippedLocal > 0:
				a.toast = fmt.Sprintf("已取消喜欢 %d 首歌曲，跳过 %d 首本地歌曲", len(target), skippedLocal)
			default:
				a.toast = fmt.Sprintf("已取消喜欢 %d 首歌曲", len(target))
			}
		})
	}()
}

// isLiked reports whether the listener likes the song.
func (a *app) isLiked(tr *qqmusic.Track) bool {
	if tr == nil || isLocalTrack(*tr) {
		return false
	}
	return a.liked[tr.ID]
}

// likeCurrent toggles the current song's like from the keyboard (⌘D).
func (a *app) likeCurrent() {
	tr := a.pl.Current()
	if tr == nil || isLocalTrack(*tr) {
		return
	}
	a.toggleLike(tr)
	switch {
	case a.profile == nil:
		return // asked to sign in
	case !a.isLiked(tr):
		a.toast = "已取消喜欢"
	default:
		a.toast = "已添加到我喜欢的音乐"
	}
}

func (a *app) setLiked(id int64, like bool) {
	if like {
		if a.liked == nil {
			a.liked = map[int64]bool{}
		}
		a.liked[id] = true
	} else {
		delete(a.liked, id)
	}
}

// rowLikeButton keeps the liked heart visible and fades in the others on dwell.
func (a *app) rowLikeButton(tr *qqmusic.Track, size float32, color s.Color, revealed func() bool) {
	if isLocalTrack(*tr) {
		ui.Box().Style(s.Width(32), s.Height(32))
		return
	}
	visible := func() bool {
		a.viewRevision()
		return a.isLiked(tr) || revealed()
	}
	alpha := ui.AnimateTo(func() float32 { return b2f(visible()) }, ui.Animation{Duration: rowHoverFadeDuration})
	ui.Box().Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Box().Style(s.Align(s.Center), s.Justify(s.Center), ui.LiveOpacity(alpha)).
			Hidden(func() bool { return alpha.Get() <= 0.01 && !visible() }).
			IgnoreInput(func() bool { return !visible() }).Children(func() {
			a.likeButton(tr, size, color)
		})
	})
}

// likeButton is a heart that likes tr: filled in red once liked. Liking
// pops it in on a spring while a ring swells around it and confetti flies
// out; unliking lets it give a little.
func (a *app) likeButton(tr *qqmusic.Track, size float32, color s.Color, surface ...buttonSurface) ui.Element {
	if tr == nil || isLocalTrack(*tr) {
		return ui.Box().Style(s.Width(size+16), s.Height(size+16), s.NoShrink(true))
	}
	c := ui.Current()
	liked := func() bool {
		a.viewRevision()
		return a.isLiked(tr)
	}
	likedColor := radixRed(a.pal.dark, 9)
	if len(surface) > 0 && surface[0] == mediaSurface {
		likedColor = white
	}
	scale := ui.NewAnimated(1, ui.Animation{Spring: ui.SpringOptions{Duration: 550 * time.Millisecond, Bounce: 0.55}})
	var burst time.Time
	wrap := ui.Box().Style(s.Align(s.Center), s.Justify(s.Center))
	wrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !burst.IsZero() && drawBurst(p, r, size, p.Now().Sub(burst), likedColor.Alpha(1)) {
			p.RepaintNext()
		}
	})
	wrap.Children(func() {
		label := func() string {
			if liked() {
				return "取消喜欢"
			}
			return "喜欢"
		}
		button := roundButton(size, color, ui.Untrack(label), surface...).Label(label).Style(s.Scale(scale.Get))
		button.Children(func() {
			ui.Icon(func() *ui.SVG {
				if liked() {
					return iconHeartFill
				}
				return iconHeart
			}).Style(s.Width(size), s.Height(size), s.TextColor(func() s.Color {
				if liked() {
					return likedColor
				}
				return color
			}))
		})
		button.OnClick(a.action(func() {
			if a.profile != nil {
				if a.isLiked(tr) {
					scale.Jump(0.8)
				} else {
					scale.Jump(0.2)
					burst = c.Now()
					wrap.Repaint()
				}
				scale.Set(1)
			}
			a.toggleLike(tr)
		}))
	})
	return wrap
}

// burstColors are the confetti's colors, around the heart's red.
var burstColors = []s.Color{
	radixRed(false, 9), radixOrange9, radixAmber(false, 9),
	radixPurple9, radixCyan9, radixPink9,
}

const burstTime = 750 * time.Millisecond

// drawBurst draws the burst of a heart of size in r, at elapsed since the
// like, and reports whether it goes on.
func drawBurst(p *ui.Painter, r ui.Rect, size float32, elapsed time.Duration, accent s.Color) bool {
	t := float32(elapsed) / float32(burstTime)
	if t >= 1 || t < 0 {
		return false
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	out := func(x float32) float32 { return 1 - (1-x)*(1-x)*(1-x) } // ease out

	// The ring swells from the heart and thins away, in the first half.
	if rt := t * 2; rt < 1 {
		radius := size * (0.35 + 0.65*out(rt))
		width := size * 0.22 * (1 - rt)
		ring := (&ui.Path{}).Circle(cx, cy, radius)
		p.StrokePath(ring, width, accent.Alpha(0.9*(1-rt)))
	}

	// Two rings of confetti fly out, slowing, shrinking and fading; the
	// inner one a little behind and turned, as if thrown at once.
	for ring := range 2 {
		lag := float32(ring) * 0.08
		pt := (t - 0.12 - lag) / (0.88 - lag)
		if pt <= 0 {
			continue
		}
		pt = min(pt, 1)
		const n = 7
		dist := size * (0.55 + (1.15-0.25*float32(ring))*out(pt))
		dot := size * (0.16 - 0.04*float32(ring)) * (1 - pt*pt)
		alpha := 1 - pt*pt
		for i := range n {
			angle := (float64(i)/n + float64(ring)*0.5/n - 0.25) * 2 * math.Pi
			x := cx + dist*float32(math.Cos(angle))
			y := cy + dist*float32(math.Sin(angle))
			color := burstColors[(i+ring*3)%len(burstColors)].Alpha(alpha)
			p.Fill(ui.Rect{X: x - dot, Y: y - dot, W: 2 * dot, H: 2 * dot}, color, dot)
		}
	}
	return true
}
