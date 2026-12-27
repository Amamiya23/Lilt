package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobileLibrary() {
	safe := ui.Current().SafeArea()
	state := a.pageState().scroll
	a.setPageScroll(state)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.ScrollView().Key(a.route.page).TrackScroll(state).Scrollbars(false).Style(
			s.Grow(1), s.MinHeight(0),
			s.Dynamic(func() s.Attr {
				in := safe.Get()
				return s.Padding(28+in.Top, 19, a.mobileBottomInset()+in.Bottom, 19)
			}),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Height(40), s.Margin(0, 0, 17, 0), s.Gap(10)).Children(func() {
				ui.Text("我的").Style(s.FontSize(27), s.FontWeight(750), s.LetterSpacing(-0.5), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
				ui.Box().Style(s.Width(40), s.Height(40), s.NoShrink(true)).Children(func() {
					a.mobileHeaderAction(iconSettings, "设置", func() { a.open(route{page: pageSettings}) })
					ui.Show(func() bool {
						a.viewRevision()
						return a.update.state != updateIdle && a.update.release != nil
					}, func() {
						ui.Box().IgnoreInput(true).Style(
							s.Position(s.Absolute), s.Top(2), s.Right(2),
							s.Width(9), s.Height(9), s.Radius(999),
							s.Background(radixGreen(a.pal.dark, 9)),
							s.BorderWidth(1.5), s.BorderColor(a.pal.bg),
						)
					})
				})
			})
			profile := a.profile
			localRow := mobileLibraryRow{
				title: "本地与下载", summary: a.mobileOfflineSubtitle(), icon: iconDownload,
				badge: a.mobileDownloadBadge,
				open:  a.mobileOpenLocal,
			}
			if profile == nil {
				a.mobileLibraryWelcome()
				ui.Row().Style(s.Margin(0, 0, 14, 0)).Children(func() {
					a.mobileLibraryRecentHero()
				})
				a.mobileLibraryList(localRow)
				return
			}
			created := mobileCreatedPlaylists(a.mine)
			a.mobileLibraryProfile(profile)
			ui.Row().Style(s.Gap(11), s.Align(s.Stretch), s.Margin(0, 0, 14, 0)).Children(func() {
				a.mobileLibraryLikedHero()
				a.mobileLibraryRecentHero()
			})
			a.mobileLibraryList(
				mobileLibraryRow{
					title: "收藏的专辑", summary: a.mobileLikedAlbumsSubtitle(), icon: iconAlbum,
					open: func() { a.open(route{page: pageLikedAlbums}) },
				},
				mobileLibraryRow{
					title: "已购音乐", summary: a.mobilePurchasedSubtitle(), icon: iconPurchased,
					open: func() { a.open(route{page: pagePurchased, tab: purchasedAlbums}) },
				},
				localRow,
			)
			a.mobileLibraryPlaylists(created)
		})
		a.mobileStatusScrim(state)
	})
}

func (a *app) mobileEnterLibrary() {
	a.ensureMembership()
	if a.profile != nil && a.likedAlbums == nil {
		a.loadLikedAlbums(false)
	}
}

func (a *app) mobileRefreshLibrary() {
	if a.profile == nil {
		return
	}
	a.loadMineWithRefresh(a.profile.UserID, true)
	a.loadLikedAlbums(true)
	a.toast = "正在同步歌单"
}

func mobileCreatedPlaylists(lists []qqmusic.Playlist) []*qqmusic.Playlist {
	out := make([]*qqmusic.Playlist, 0, len(lists))
	for i := range lists {
		if lists[i].SpecialType == 5 {
			continue
		}
		out = append(out, &lists[i])
	}
	return out
}

func (a *app) mobileLibraryProfile(profile *qqmusic.Profile) {
	p := a.pal
	ui.Row().Style(s.Align(s.Center), s.Gap(13), s.MinWidth(0), s.Margin(0, 0, 18, 0)).Children(func() {
		a.avatar(profile.AvatarURL, 52, p.press)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3), s.Align(s.Start)).Children(func() {
			ui.Text(profile.Nickname).Style(s.Width(s.Fill), s.FontSize(19), s.FontWeight(700), s.SingleLine(true), s.Ellipsis("…"))
			ui.DynamicOn(a.membershipRevision, func(uint64) {
				info := membershipStatusOf(a.currentMembership())
				if !info.paid {
					return
				}
				ui.Text(info.label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.muted), s.SingleLine(true))
			})
		})
	})
}

func (a *app) mobileLibraryWelcome() {
	p := a.pal
	card := mobileFloatingCardStyle(p.dark, 18)
	if p.dark {
		card = s.Of(s.Radius(18), s.Background(radixSage(true, 3)))
	}
	ui.Column().Style(
		s.Padding(16), card,
		s.Margin(0, 0, 14, 0), s.Gap(14),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MinWidth(0)).Children(func() {
			ui.Icon(iconNote).Style(s.Width(24), s.Height(24), s.NoShrink(true), s.TextColor(radixGreen(p.dark, 11)))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2), s.Align(s.Start)).Children(func() {
				ui.Text("同步你的音乐").Style(s.FontSize(16), s.FontWeight(700), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text("喜欢、收藏专辑与自建歌单").Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
			})
		})
		pillButton(nil, "登录 QQ 音乐", p.accent, p.onAccent).Style(s.Width(s.Fill), s.Height(44), s.Justify(s.Center)).OnClick(a.action(a.openLogin))
	})
}

func (a *app) mobileLibraryLikedHero() {
	p := a.pal
	id := a.likedPlaylist()
	count := 0
	if id > 0 {
		count = a.mobileLikedCount()
	}
	subtitle := "红心单曲"
	if count > 0 {
		subtitle = fmt.Sprintf("%d 首单曲", count)
	}
	card := ui.ButtonBase().Label("我喜欢").Style(
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(124),
		s.Padding(12, 14), s.Radius(18), s.Direction(s.Vertical),
		s.Align(s.Stretch), s.Justify(s.SpaceBetween), s.Overflow(s.Clip),
		s.Background(radixRed(p.dark, 9)), s.TextColor(white), s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	)
	if !p.dark {
		card.Style(s.Shadow(s.BoxShadow{Y: 5, Blur: 14, Spread: -6, Color: radixRed(p.dark, 9).Alpha(0.24)}))
	}
	card.OnClick(func() {
		if id > 0 {
			a.open(route{page: pagePlaylist, id: id})
		}
	})
	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Icon(iconHeartFill).Style(s.Width(24), s.Height(24), s.NoShrink(true), s.TextColor(white))
			play := ui.ButtonBase().Label("播放我喜欢").FocusRing(false).Style(
				s.Width(32), s.Height(32), s.Radius(999), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center), s.TextColor(white),
				s.Background(white.Alpha(0.22)), s.Pressed(s.Scale(0.92)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}),
			)
			play.Children(func() { ui.Icon(iconPlay).Style(s.Width(14), s.Height(14), s.Margin(0, 0, 0, 2)) })
			play.OnClick(a.action(a.mobilePlayLiked))
		})
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2), s.Align(s.Start)).Children(func() {
			ui.Text("我喜欢").Style(s.FontSize(16), s.FontWeight(750), s.TextColor(white), s.SingleLine(true), s.Ellipsis("…"))
			ui.Text(subtitle).Style(s.FontSize(12), s.TextColor(white.Alpha(0.86)), s.SingleLine(true), s.Ellipsis("…"))
		})
	})
}

func (a *app) mobileLibraryRecentHero() {
	p := a.pal
	surface := radixPaper
	cardStyle := mobileFloatingCardStyle(false, 18)
	if p.dark {
		surface = radixSage(true, 3)
		cardStyle = s.Of(s.Radius(18), s.Background(surface))
	}
	card := ui.ButtonBase().Label("最近播放").Style(
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(124),
		s.Padding(12, 14), s.Direction(s.Vertical),
		s.Align(s.Stretch), s.Justify(s.SpaceBetween), s.Overflow(s.Clip),
		cardStyle, s.TextColor(p.text), s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(func() { a.open(route{page: pageRecent}) })
	card.Children(func() {
		ui.Row().Style(s.Height(34), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			covers := mobileRecentCovers(a.recent, 3)
			if len(covers) == 0 {
				ui.Icon(iconRecent).Style(s.Width(24), s.Height(24), s.NoShrink(true), s.TextColor(radixGreen(p.dark, 11)))
				return
			}
			for i, url := range covers {
				cover := ui.Box().Style(s.Width(34), s.Height(34), s.Radius(8), s.Overflow(s.Clip), s.NoShrink(true))
				if i > 0 {
					cover.Style(s.Margin(0, 0, 0, -10))
				}
				cover.Children(func() {
					a.coverFill(url, 120, 8)
					ui.Box().IgnoreInput(true).Style(
						s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
						s.Radius(8), s.BorderWidth(2), s.BorderColor(surface),
					)
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2), s.Align(s.Start)).Children(func() {
			ui.Text("最近播放").Style(s.FontSize(16), s.FontWeight(750), s.TextColor(p.text), s.SingleLine(true), s.Ellipsis("…"))
			ui.Text(a.mobileRecentSubtitle()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
		})
	})
}

func mobileRecentCovers(recent []recentPlay, limit int) []string {
	if limit <= 0 {
		return nil
	}
	out := make([]string, 0, limit)
	seen := make(map[string]struct{}, limit)
	for i := range recent {
		album := recent[i].Track.Album
		if album.PicURL == "" {
			continue
		}
		key := album.PicURL
		switch {
		case album.MID != "":
			key = "mid:" + album.MID
		case album.ID != 0:
			key = fmt.Sprintf("id:%d", album.ID)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, album.PicURL)
		if len(out) == limit {
			break
		}
	}
	return out
}

func (a *app) mobilePlayLiked() {
	id := a.likedPlaylist()
	if id <= 0 {
		return
	}
	if a.pl.Shuffle() {
		a.pl.ToggleShuffle()
	}
	if pl := a.playlists[id]; pl != nil {
		if len(pl.Tracks) > 0 {
			a.pl.PlayQueue(pl.Tracks, 0)
		}
		return
	}
	a.loadPlaylist(id, true)
}

func (a *app) mobileLikedCount() int {
	id := a.likedPlaylist()
	if id <= 0 {
		return 0
	}
	if pl := a.playlists[id]; pl != nil {
		return len(pl.Tracks)
	}
	for i := range a.mine {
		if a.mine[i].ID == id {
			return a.mine[i].TrackCount
		}
	}
	return 0
}

func (a *app) mobileRecentSubtitle() string {
	if n := len(a.recent); n > 0 {
		return fmt.Sprintf("%d 首曲目", n)
	}
	return "暂无记录"
}

func (a *app) mobileLikedAlbumsSubtitle() string {
	d := a.likedAlbums
	if d == nil || !d.page.loaded {
		return ""
	}
	more := ""
	if d.page.more {
		more = "+"
	}
	return fmt.Sprintf("%d%s 张", len(d.albums), more)
}

func (a *app) mobilePurchasedSubtitle() string {
	albums := a.purchased[purchasedAlbums]
	songs := a.purchased[purchasedSongs]
	albumsLoaded := albums != nil && albums.page.loaded
	songsLoaded := songs != nil && songs.page.loaded
	albumMore, songMore := "", ""
	if albumsLoaded && albums.page.more {
		albumMore = "+"
	}
	if songsLoaded && songs.page.more {
		songMore = "+"
	}
	switch {
	case albumsLoaded && songsLoaded:
		return fmt.Sprintf("%d%s 张 · %d%s 首", len(albums.albums), albumMore, len(songs.songs), songMore)
	case albumsLoaded:
		return fmt.Sprintf("%d%s 张", len(albums.albums), albumMore)
	case songsLoaded:
		return fmt.Sprintf("%d%s 首", len(songs.songs), songMore)
	default:
		return "专辑与单曲"
	}
}

func (a *app) mobileOfflineSubtitle() string {
	downloads, _ := a.downloadedLocalTracks()
	cached, _ := a.cachedLocalTracks()
	if n := len(downloads) + len(cached); n > 0 {
		return fmt.Sprintf("%d 首离线", n)
	}
	return "暂无离线"
}

func (a *app) mobileDownloadBadge() string {
	a.downloadRevision()
	if a.downloads == nil || !a.downloads.HasTasks() {
		return ""
	}
	return fmt.Sprintf("下载中 %d", a.downloads.TaskCount())
}

func (a *app) mobileOpenLocal() {
	tab := localDownloaded
	if a.downloads != nil && a.downloads.HasTasks() {
		tab = localDownloading
	}
	a.open(route{page: pageLocal, tab: tab})
}

type mobileLibraryRow struct {
	title   string
	summary string
	badge   func() string
	icon    *ui.SVG
	open    func()
}

func (a *app) mobileLibraryList(rows ...mobileLibraryRow) {
	p := a.pal
	ui.Column().Style(
		s.Width(s.Fill), s.Overflow(s.Clip),
		mobileFloatingCardStyle(p.dark, 20),
	).Children(func() {
		for i, row := range rows {
			item := ui.ButtonBase().Label(row.title).Style(
				s.Width(s.Fill), s.Height(56), s.Padding(0, 18),
				s.Align(s.Center), s.Gap(14), s.Background(s.Transparent),
				s.Pressed(s.Background(p.press), s.Scale(0.995)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).OnClick(row.open)
			item.Children(func() {
				ui.Icon(row.icon).Style(s.Width(21), s.Height(21), s.NoShrink(true), s.TextColor(p.text))
				ui.Text(row.title).Style(
					s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(15.5), s.FontWeight(600),
					s.TextColor(p.text), s.SingleLine(true), s.Ellipsis("…"),
				)
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
					if row.badge != nil {
						ui.DynamicOn(row.badge, func(badge string) {
							if badge != "" {
								ui.Box().Key("mobile-download-badge").Style(
									s.Padding(2, 8), s.Radius(999),
									s.Background(p.accent.Alpha(0.14)),
								).Children(func() {
									ui.Text(badge).Style(
										s.FontSize(11.5), s.FontWeight(600), s.FontFeatures("tnum"),
										s.TextColor(p.accent), s.SingleLine(true),
									)
								})
								return
							}
							if row.summary != "" {
								ui.Text(row.summary).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
							}
						})
					} else if row.summary != "" {
						ui.Text(row.summary).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
					}
					ui.Icon(iconForward).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
				})
			})
			if i < len(rows)-1 {
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.hairline), s.Margin(0, 18, 0, 53))
			}
		}
	})
}

func (a *app) mobileLibraryPlaylists(created []*qqmusic.Playlist) {
	p := a.pal
	ui.Row().Style(s.Height(40), s.Margin(24, 0, 9, 0), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("创建的歌单").Style(s.FontSize(18), s.FontWeight(750), s.SingleLine(true))
		ui.Textf("%d", len(created)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.muted), s.FontFeatures("tnum"))
		ui.Box().Style(s.Grow(1))
		ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Margin(0, -6, 0, 0), s.NoShrink(true)).Children(func() {
			iconButton(iconReload, 17, p.muted, "刷新歌单").Style(s.Width(36), s.Height(36)).OnClick(a.action(a.mobileRefreshLibrary))
			iconButton(iconPlus, 19, p.muted, "新建歌单").Style(s.Width(36), s.Height(36)).OnClick(a.action(func() { a.newPlaylist(nil) }))
		})
	})
	if len(created) == 0 {
		a.mobileLibraryPlaylistEmpty()
	} else {
		a.mobileLibraryPlaylistStrip(created, true)
	}
	if len(a.saved) > 0 {
		saved := make([]*qqmusic.Playlist, len(a.saved))
		for i := range a.saved {
			saved[i] = &a.saved[i]
		}
		ui.Row().Style(s.Height(40), s.Margin(20, 0, 9, 0), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("收藏的歌单").Style(s.FontSize(18), s.FontWeight(750), s.SingleLine(true))
			ui.Textf("%d", len(saved)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.muted), s.FontFeatures("tnum"))
		})
		a.mobileLibraryPlaylistStrip(saved, false)
	}
}

func (a *app) mobileLibraryPlaylistStrip(lists []*qqmusic.Playlist, mine bool) {
	p := a.pal
	ui.Row().ScrollSnap(s.SnapMandatory).Scrollbars(false).Style(
		s.Overflow(s.ScrollX), s.Gap(12), s.Margin(0, -19, 0, -19), s.Padding(0, 19),
	).Children(func() {
		for _, pl := range lists {
			card := ui.ButtonBase().Key(pl.ID).Label(pl.Name).Style(
				s.Width(132), s.NoShrink(true), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(4),
				s.SnapAlign(s.Start),
				s.Pressed(s.Scale(0.985)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}),
			).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).OnLongPress(func() {
				a.mobilePlaylistMenuSheet(pl, mine)
			})
			card.Children(func() {
				ui.Box().Style(s.Width(132), s.Height(132), s.Radius(13), s.Overflow(s.Clip)).Children(func() {
					a.coverFill(pl.Cover(), 300, 13)
				})
				ui.Text(pl.Name).Style(
					s.Width(s.Fill), s.FontSize(13.5), s.FontWeight(550),
					s.SingleLine(true), s.Ellipsis("…"), s.LineHeight(1.25),
				)
				ui.Textf("%d 首", pl.TrackCount).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.LineHeight(1.2))
			})
		}
	})
}

func (a *app) mobileLibraryPlaylistEmpty() {
	p := a.pal
	ui.Row().Style(
		s.Padding(14, 16), s.Radius(16), s.Background(radixSage(p.dark, 3)),
		s.Align(s.Center), s.Gap(12),
	).Children(func() {
		ui.Text("暂无歌单").Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
		pillButton(nil, "新建歌单", radixGreen(p.dark, 3), radixGreen(p.dark, 11)).Style(s.Height(34), s.Padding(0, 14)).OnClick(a.action(func() { a.newPlaylist(nil) }))
	})
}

func (a *app) mobileLikedPlaylistPage(id int64) {
	pl := a.playlists[id]
	content := route{page: pagePlaylist, id: id}
	header := func() { a.mobileLikedHeader(id) }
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

func (a *app) mobileLikedAlbumsPage() {
	d := a.likedAlbums
	if d == nil {
		a.loadLikedAlbums(false)
		d = a.likedAlbums
	}
	content := route{page: pageLikedAlbums}
	a.listPageWithKey(content, &a.likedScroll.albums, func() {
		a.mobileLikedAlbumsHeader(d)
		if d == nil {
			if a.profile == nil {
				a.empty("登录后查看收藏的专辑")
			} else {
				a.empty("暂无收藏专辑")
			}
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
}

func (a *app) mobileLikedAlbumsHeader(d *likedAlbumData) {
	p := a.pal
	meta := "正在加载专辑"
	if d != nil {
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
	ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Padding(0, 6, 14, 6)).Children(func() {
		ui.Text(meta).Style(s.Grow(1), s.FontSize(15), s.FontWeight(600), s.TextColor(p.text))
		iconButton(iconReload, 18, p.muted, "刷新收藏专辑").Style(s.Width(44), s.Height(44)).Disabled(d == nil || d.page.loading).
			OnClick(a.action(func() { a.loadLikedAlbums(true) }))
	})
}
