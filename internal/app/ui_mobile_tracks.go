package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

func (a *app) mobileTrackHeight() float32 {
	if a.route.page == pageAlbum {
		return 52
	}
	return 57
}

func (a *app) mobileTrackInfo(tr *qqmusic.Track, index int, album *qqmusic.AlbumProfile, color func(s.Color) s.Color) {
	p := a.pal
	subtitle := tr.ArtistNames()
	if album != nil {
		ui.Textf("%d", index+1).Style(s.Width(24), s.TextAlign(s.Center), s.FontSize(13), s.FontFeatures("tnum"),
			s.TextColor(func() s.Color { return color(p.muted) }))
		if subtitle == album.ArtistNames() {
			subtitle = ""
		}
	} else {
		a.cover(tr.Album.PicURL, 128, 42, 8)
		if a.route.page == pageSearch && tr.Album.Name != "" {
			subtitle += " · " + tr.Album.Name
		}
	}
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
		mediumMusicText(tr.Name).Style(s.FontSize(15), s.TextColor(func() s.Color { return color(p.text) }), s.SingleLine(true))
		if album == nil || subtitle != "" {
			musicText(subtitle).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
		}
	})
	if album != nil && tr.Duration > 0 {
		ui.Text(clock(tr.Length())).Style(s.FontSize(12.5), s.FontFeatures("tnum"), s.TextColor(p.muted), s.SingleLine(true))
	}
}

func (a *app) mobileTrack(tracks []qqmusic.Track, i int, playing bool) ui.Element {
	tr := &tracks[i]
	p := a.pal
	var album *qqmusic.AlbumProfile
	if a.route.page == pageAlbum {
		album = a.albums[a.route.id].album
	}
	selectable := a.isCurrentListSelectable()
	selected := func() bool {
		return selectable && a.isTrackSelected(tr)
	}
	selecting := func() bool {
		return selectable && a.selectionActive()
	}
	row := ui.Row().Style(
		s.Height(a.mobileTrackHeight()), s.Align(s.Center), s.Radius(10), s.Padding(0, 0, 0, 8),
		s.Background(func() s.Color {
			if selected() {
				return p.accent.Alpha(0.12)
			}
			if album == nil && playing && !selecting() {
				return radixGreen(p.dark, 3)
			}
			return s.Transparent
		}),
	)
	color := func(normal s.Color) s.Color {
		if playing && !selecting() {
			return radixGreen(p.dark, 11)
		}
		return normal
	}
	row.Children(func() {
		b := ui.ButtonBase().Label(tr.Name).Style(s.Height(s.Fill), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(12))
		if !selectable {
			b.Disabled(!a.canPlay(tr))
		} else {
			b.Checked(selected)
		}
		if !a.canPlay(tr) {
			b.Style(ui.LiveOpacity(func() float32 {
				if selecting() {
					if selected() {
						return 0.88
					}
					return 0.62
				}
				return 0.42
			}))
		}
		b.OnLongPress(func() {
			if selectable && !a.selectionActivePeek() {
				mobileTabHaptic()
				a.toggleSelectIndex(tracks, i)
			}
		}).OnClick(func() {
			if selectable && a.selectionActivePeek() {
				a.toggleSelectIndex(tracks, i)
				return
			}
			if !a.canPlay(tr) {
				return
			}
			if playing {
				a.pl.TogglePlay()
			} else if a.route.page == pageSearch {
				a.pl.PlayNow(*tr)
			} else {
				a.pl.PlayQueue(tracks, i)
			}
		}).Children(func() {
			if selectable {
				ui.Show(selecting, func() {
					a.mobileSelectionCheckbox(selected)
				})
			}
			a.mobileTrackInfo(tr, i, album, color)
		})
		openMenu := func() {
			if a.route.page == pagePlaylist {
				a.mobileSongMenuFromPlaylist(tr, a.route.id)
				return
			}
			a.mobileSongMenu(tr)
		}
		if selectable {
			ui.Show(func() bool { return !selecting() }, func() {
				iconButton(iconMore, 18, p.muted, "歌曲操作").Style(s.Width(44), s.Height(48)).OnClick(openMenu)
			})
		} else {
			iconButton(iconMore, 18, p.muted, "歌曲操作").Style(s.Width(44), s.Height(48)).OnClick(openMenu)
		}
	})
	return row
}

func (a *app) mobileLocateTrackButton(state *listScrollState, index int, header ui.Reader[float32], current ui.Reader[ui.Element], scrollTo func(int, s.Alignment, ...ui.Animation)) {
	c := ui.Current()
	p := a.pal
	safe := c.SafeArea()
	rowHeight := a.mobileTrackHeight()
	listTop := func() float32 {
		if bounds := state.Bounds(); bounds.H > 0 {
			return max(bounds.Y, safe.Peek().Top)
		}
		return safe.Peek().Top
	}
	rowTop := func() float32 {
		scrollY := state.scroll.Y()
		if row := current.Get(); row.Valid() {
			return row.LayoutBounds().Y
		}
		return listTop() + header.Get() + float32(index)*rowHeight - scrollY
	}
	ui.DynamicOn(func() int {
		_, bottom := a.insets()
		height := c.Size().Get().Height
		if header.Get() == 0 || height == 0 {
			return 0
		}
		y := rowTop()
		if y+rowHeight <= listTop() {
			return -1
		}
		if y >= height-bottom {
			return 1
		}
		return 0
	}, func(direction int) {
		if direction == 0 {
			return
		}
		off := s.Transform{Y: 6, Scale: 0.92}
		button := ui.ButtonBase().Key("locate-track").Style(
			s.Position(s.Absolute), s.Right(16), s.Bottom(func() float32 {
				if a.selectionActive() {
					return a.mobileSelectionBottomInset() + safe.Get().Bottom + 6
				}
				_, bottom := a.insets()
				return bottom + 6
			}),
			s.Width(44), s.Height(44), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(radixGreen(p.dark, 11)),
			s.Enter(s.Pose(off)), s.Exit(s.Pose(off)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Pose: true}),
		).Label("定位当前歌曲").Material(glass.Glass{Tint: locateGlassTint(p.dark), Interactive: true})
		button.Children(func() { ui.Icon(iconLocate).Style(s.Width(19), s.Height(19)) })
		button.OnClick(func() { scrollTo(index+1, s.Center, ui.Smooth) })
	})
}

func mobileCollectionMeta(by string, songs []qqmusic.Track) string {
	count := fmt.Sprintf("%d 首", len(songs))
	if by = strings.TrimSpace(by); by != "" {
		return by + " · " + count
	}
	return count
}

func (a *app) mobileCollection(kind, title, by, url string, songs []qqmusic.Track) {
	p := a.pal
	sized := qqmusic.Sized(url, 300)
	var tintRevision *ui.Signal[uint64]
	if sized != "" && kind != "收藏" && kind != "每日推荐" {
		var release func()
		tintRevision, release = a.art.watchURL(sized)
		ui.OnCleanup(release)
	}
	tint := func() s.Color {
		switch kind {
		case "收藏":
			return radixRed(p.dark, 9)
		case "每日推荐":
			return radixGreen(p.dark, 9)
		}
		if tintRevision != nil {
			tintRevision.Get()
			if art := a.art.get(sized, artTint); art != nil && !art.failed && art.ready&artTint != 0 {
				return art.tint
			}
		}
		return radixSage(p.dark, 4)
	}
	alpha := float32(0.14)
	if p.dark {
		alpha = 0.20
	}
	artShadow := s.BoxShadow{Y: 10, Blur: 24, Spread: -6, Color: radixInk.Alpha(0.16)}
	if p.dark {
		artShadow.Color = radixInk.Alpha(0.36)
	}
	secondary, secondaryBorder := radixPaper, radixSage(p.dark, 5)
	secondaryShadow := s.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: radixInk.Alpha(0.08)}
	if p.dark {
		secondary, secondaryBorder = radixSage(true, 3), radixPaper.Alpha(0.08)
		secondaryShadow = s.BoxShadow{Y: 2, Blur: 10, Spread: -3, Color: radixInk.Alpha(0.24)}
	}
	safe := ui.Current().SafeArea()
	playable := a.firstPlayable(songs)
	ui.Box().Style(s.Width(s.Fill)).Children(func() {
		ui.Box().Key("mobile-collection-wash").IgnoreInput(true).Style(
			s.Position(s.Absolute), s.Top(-24), s.Bottom(0), s.Left(-12), s.Right(-12),
			s.Dynamic(func() s.Attr {
				color := tint()
				return ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: color.Alpha(alpha), At: 0},
					{Color: color.Alpha(alpha * 0.72), At: 0.45},
					{Color: color.Alpha(0), At: 1},
				}})
			}),
		)
		ui.Column().Style(
			s.Width(s.Fill), s.Align(s.Center), s.MinWidth(0),
			s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top+52, 0, 0, 0) }),
		).Children(func() {
			switch kind {
			case "每日推荐":
				a.dailyArt(a.dailyCardDate(ui.Current().Now()), 156)
			case "收藏":
				ui.Box().Style(
					s.Width(156), s.Height(156), s.NoShrink(true), s.Radius(18),
					s.Background(radixRed(p.dark, 9)), s.Shadow(artShadow),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Icon(iconHeartFill).Style(s.Width(68), s.Height(68), s.TextColor(radixPaper))
				})
			default:
				ui.Box().Style(
					s.Width(156), s.Height(156), s.NoShrink(true), s.Radius(18),
					s.Background(radixSage(p.dark, 3)), s.Shadow(artShadow),
				).Children(func() { a.coverFill(url, 300, 18) })
			}
			musicText(title).Style(
				s.Width(s.Fill), s.Margin(14, 0, 0, 0),
				s.FontSize(22), s.FontWeight(750), s.LineHeight(1.25),
				s.TextAlign(s.Center), s.MaxLines(2), s.Ellipsis("…"),
			)
			musicText(mobileCollectionMeta(by, songs)).Style(
				s.Width(s.Fill), s.Margin(5, 0, 0, 0),
				s.FontSize(13), s.TextColor(p.muted),
				s.TextAlign(s.Center), s.SingleLine(true), s.Ellipsis("…"),
			)
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Margin(16, 4, 18, 4), s.Align(s.Stretch)).Children(func() {
				for shuffle, label := range []string{"播放全部", "随机播放"} {
					var pill ui.Element
					if shuffle == 0 {
						pill = pillButton(iconPlay, label, p.accent, p.onAccent).Style(
							s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
						)
					} else {
						pill = pillButton(iconShuffle, label, secondary, p.text).Style(
							s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
							s.BorderWidth(1), s.BorderColor(secondaryBorder), s.Shadow(secondaryShadow),
						)
					}
					pill.Disabled(playable < 0).OnClick(func() {
						if a.pl.Shuffle() != (shuffle == 1) {
							a.pl.ToggleShuffle()
						}
						a.pl.PlayQueue(songs, playable)
					})
				}
			})
		})
	})
}

func (a *app) mobileAlbumHeader(al *qqmusic.AlbumProfile) {
	a.mobileCollection("专辑", al.Name, al.ArtistNames(), al.PicURL, al.Songs)
}

func (a *app) mobileArtistHeader(ar *qqmusic.ArtistProfile, songs []qqmusic.Track) {
	a.mobileCollection("歌手", ar.Name, "", ar.PicURL, songs)
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Margin(0, 0, 14, 0)).Children(func() {
		a.segments(segmentArtist, &a.artistTab, a.action(func() {
			a.clearSelection()
			a.loadArtist(ar.ID)
		}), "热门", "最新", "专辑")
	})
}

func (a *app) mobilePlaylistHeader(pl *qqmusic.Playlist) {
	a.mobileCollection("歌单", pl.Name, pl.Creator.Nickname, pl.Cover(), pl.Tracks)
}

func (a *app) mobileLikedHeader(id int64) {
	var tracks []qqmusic.Track
	if pl := a.playlists[id]; pl != nil {
		tracks = pl.Tracks
	}
	a.mobileCollection("收藏", "我喜欢", "", "", tracks)
}

func (a *app) mobileDailyPage(loading bool, songs []qqmusic.Track) {
	if loading {
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.mobileCollectionSkeleton(s) })
		return
	}
	a.trackRows(songs, true, func() { a.mobileCollection("每日推荐", "每日推荐", "", "", songs) })
}

func mobileCollectionHeroPage(page pageKind) bool {
	switch page {
	case pagePlaylist, pageAlbum, pageArtist, pageDaily:
		return true
	default:
		return false
	}
}

func (a *app) mobileCollectionTopAction() {
	switch a.route.page {
	case pageAlbum:
		if d := a.albums[a.route.id]; d != nil && d.album != nil {
			a.mobileAlbumTopAction(d.album)
		}
	case pagePlaylist:
		if pl := a.playlists[a.route.id]; pl != nil && !a.isLikedPlaylist(pl.ID) {
			a.mobilePlaylistTopAction(pl)
		}
	}
}

func (a *app) mobileAlbumTopAction(al *qqmusic.AlbumProfile) {
	d := a.albums[al.ID]
	if d == nil || al.MID == "" {
		return
	}
	p := a.pal
	if a.profile != nil && (d.likeUID != a.profile.UserID || !d.likeKnown) {
		label := "重试专辑收藏状态"
		if d.likeLoading {
			label = "正在读取专辑收藏状态"
		}
		a.mobileHeaderAction(iconReload, label, a.action(func() { a.loadAlbumLike(d) }), p.muted).
			Disabled(d.likeLoading)
		return
	}
	icon, label, color := iconHeart, "收藏专辑", p.text
	if a.profile != nil && d.likeUID == a.profile.UserID && d.likeKnown && d.liked {
		icon, label, color = iconHeartFill, "取消收藏专辑", radixRed(p.dark, 9)
	}
	a.mobileHeaderAction(icon, label, a.action(func() { a.toggleAlbumLike(d) }), color).
		Disabled(d.likeLoading)
}

func (a *app) mobilePlaylistTopAction(pl *qqmusic.Playlist) {
	if mine := a.editable(pl.ID); mine != nil {
		a.mobileHeaderAction(iconMore, "更多", func() { a.mobilePlaylistMenuSheet(mine, true) })
		return
	}
	if a.isLikedPlaylist(pl.ID) {
		return
	}
	p := a.pal
	icon, label, color := iconHeart, "收藏歌单", p.text
	if a.playlistFavorited(pl.ID) {
		icon, label, color = iconHeartFill, "取消收藏歌单", radixRed(p.dark, 9)
	}
	a.mobileHeaderAction(icon, label, a.action(func() { a.togglePlaylistFavorite(pl) }), color).
		Disabled(a.playlistFavoritePending(pl.ID))
}

func (a *app) mobileSongMenu(tr *qqmusic.Track) {
	a.songSheetPID = 0
	a.songSheet.Set(tr)
}

func (a *app) mobileSongMenuFromPlaylist(tr *qqmusic.Track, pid int64) {
	a.songSheetPID = pid
	a.songSheet.Set(tr)
}

type mobilePlaylistSheetItem struct {
	playlist *qqmusic.Playlist
	mine     bool
}

func (a *app) mobilePlaylistMenuSheet(pl *qqmusic.Playlist, mine bool) {
	if a.playlistSheet == nil {
		a.playlistSheet = ui.NewSignal[*mobilePlaylistSheetItem](nil)
	}
	a.playlistSheet.Set(&mobilePlaylistSheetItem{playlist: pl, mine: mine})
}

type mobileClearTarget uint8

const (
	mobileClearNone mobileClearTarget = iota
	mobileClearDownloads
	mobileClearCached
	mobileClearRecent
)

// mobilePlaybackActions is the equal-width primary action row for a populated
// mobile track list.
func (a *app) mobilePlaybackActions(canPlay bool, play, shuffle func()) {
	p := a.pal
	secondary, border := radixPaper, radixSage(p.dark, 5)
	shadow := s.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: radixBlack(2)}
	if p.dark {
		secondary, border = radixSage(true, 3), radixSage(true, 6)
		shadow = s.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: radixBlack(5)}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch)).Children(func() {
		pillButton(iconPlay, "播放", p.accent, p.onAccent).Style(
			s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
		).Disabled(!canPlay).OnClick(play)
		pillButton(iconShuffle, "随机播放", secondary, p.text).Style(
			s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
			s.BorderWidth(1), s.BorderColor(border), s.Shadow(shadow),
		).Disabled(!canPlay).OnClick(shuffle)
	})
}

// mobileEmptyState centers a quiet icon, message and optional helper under an
// empty mobile list.
func (a *app) mobileEmptyState(icon *ui.SVG, title, subtitle string, extra ...func()) {
	p := a.pal
	ui.Column().Style(
		s.Width(s.Fill), s.MinHeight(320), s.Padding(48, 24, 40, 24),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(16),
	).Children(func() {
		ui.Box().Style(
			s.Width(72), s.Height(72), s.Radius(36), s.NoShrink(true),
			s.Background(radixSage(p.dark, 3)), s.BorderWidth(1), s.BorderColor(radixSage(p.dark, 6)),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(icon).Style(s.Width(28), s.Height(28), s.TextColor(p.muted))
		})
		ui.Column().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.text), s.TextAlign(s.Center))
			if subtitle != "" {
				ui.Text(subtitle).Style(
					s.FontSize(13), s.TextColor(p.muted), s.TextAlign(s.Center),
					s.LineHeight(1.45), s.MaxWidth(270),
				)
			}
		})
		for _, fn := range extra {
			if fn != nil {
				fn()
			}
		}
	})
}

func (a *app) mobileClearConfirmationSheet() {
	open := ui.NewSignal(false)
	ui.Watch(a.mobileClearSheet.Get, func(target, _ mobileClearTarget) {
		open.Set(target != mobileClearNone)
	})
	ui.Watch(open.Get, func(on, _ bool) {
		if !on && a.mobileClearSheet.Peek() != mobileClearNone {
			a.mobileClearSheet.Set(mobileClearNone)
		}
	})
	a.mobileBottomSheet(open, func() {
		target := a.mobileClearSheet.Peek()
		if target == mobileClearNone {
			return
		}
		a.mobileClearConfirmContent(open, target)
	})
}

func (a *app) mobileClearConfirmContent(open *ui.Signal[bool], target mobileClearTarget) {
	var title, subtitle string
	var count int
	var clear func()
	switch target {
	case mobileClearDownloads:
		rows, _ := a.localTrackData(localDownloaded)
		count = len(rows)
		title, subtitle = "清空已下载", fmt.Sprintf("将删除 %d 首歌曲的本地文件", count)
		clear = a.clearDownloads
	case mobileClearCached:
		rows, _ := a.localTrackData(localCached)
		count = len(rows)
		title, subtitle = "清空已缓存", fmt.Sprintf("将清除 %d 首歌曲的缓存文件", count)
		clear = a.clearCachedTracks
	case mobileClearRecent:
		count = len(a.recent)
		title, subtitle = "清空最近播放", fmt.Sprintf("将移除 %d 首歌曲的播放记录", count)
		if a.recentSync.enabled {
			subtitle = clearCloudRecentMessage
		}
		clear = a.clearRecent
	default:
		return
	}
	p := a.pal
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 20, 8, 20), s.Gap(8)).Children(func() {
		ui.Text(title).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(p.text))
		ui.Text(subtitle).Style(s.FontSize(14), s.TextColor(p.muted), s.LineHeight(1.5))
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Margin(18, 0, 0, 0)).Children(func() {
			pillButton(nil, "取消", radixSage(p.dark, 3), p.text).Style(
				s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
			).OnClick(func() { open.Set(false) })
			confirm := pillButton(nil, "确认清空", radixRed(p.dark, 3), radixRed(p.dark, 11)).Style(
				s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Justify(s.Center),
				s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6)),
				s.Pressed(s.Background(radixRed(p.dark, 4))),
			).Disabled(count == 0)
			confirm.OnClick(a.action(func() {
				open.Set(false)
				if clear != nil {
					clear()
				}
			}))
		})
	})
}

func (a *app) mobileBottomSheet(open *ui.Signal[bool], content func()) {
	c := ui.Current()
	ui.DialogBase(open, func(back, panel ui.Element) {
		p := a.pal
		offset := ui.NewAnimated(0, playerSpring)
		back.Style(s.Background(radixInk.Alpha(.45)), s.Justify(s.End), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Opacity: true}))
		panel.Style(s.Width(s.Fill), s.Background(p.bg), s.Radius(24, 24, 0, 0), ui.LivePose(ui.AnimatedPose{Y: offset}),
			s.Enter(s.Y(90)), s.Exit(s.Y(90)), ui.Animate(&ui.Transition{Animation: playerSpring, ExitDuration: 160 * time.Millisecond, Pose: true}), s.Dynamic(func() s.Attr {
				return s.Of(s.MaxHeight(c.Size().Get().Height*.8), s.Padding(0, 0, 8+c.SafeArea().Get().Bottom, 0))
			}))
		panel.OverlayShortcut(0, ui.KeyBack, func() { open.Set(false) })
		handle := ui.Box().Label("下滑关闭").Style(s.Width(120), s.Height(28), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorGrab))
		mobileSheetDrag(handle, offset, func() { open.Set(false) })
		handle.Children(func() {
			ui.Box().Style(s.Width(42), s.Height(4), s.Radius(2), s.Background(p.hairline))
		})
		content()
	})
}

func mobileSheetDrag(handle ui.Element, offset *ui.Animated, close func()) {
	var startY, lastY float32
	var velocity float32
	var lastTime float64
	var dragging bool
	handle.DragAxis(s.Vertical).OnPointer(func(ev ui.PointerEvent) {
		dy := ev.Window.Y - startY
		switch ev.Kind {
		case ui.PointerPress:
			startY = ev.Window.Y - offset.Peek()
			lastY, lastTime = ev.Window.Y, ev.Time
			velocity = 0
			dragging = false
			offset.Jump(offset.Peek())
		case ui.PointerMove:
			if !dragging && dy <= 6 && dy >= -6 {
				return
			}
			dragging = true
			if dy < 0 {
				dy = 0
			}
			offset.Jump(dy)
			if ev.Time > lastTime {
				if v := (ev.Window.Y - lastY) / float32(ev.Time-lastTime) * 1000; v > 0 {
					velocity = v
				}
			}
			lastY, lastTime = ev.Window.Y, ev.Time
		case ui.PointerRelease:
			if !dragging {
				return
			}
			if ev.Time-lastTime > 120 {
				velocity = 0
			}
			if dy > 64 || dy > 16 && velocity > 900 {
				close()
				return
			}
			offset.Set(0)
		case ui.PointerCancel:
			if dragging {
				offset.Set(0)
			}
		}
	})
}

func (a *app) mobileSheetHeader(url, title, subtitle string, trailing ...func()) {
	p := a.pal
	ui.Row().Style(s.Height(92), s.Gap(14), s.Align(s.Center), s.Margin(0, 20), s.BorderColor(p.hairline), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		cover := ui.Box().Style(s.Width(52), s.Height(52), s.NoShrink(true), s.Radius(10), s.Overflow(s.Clip), s.Background(p.hover))
		if url == "" {
			cover.Style(s.Align(s.Center), s.Justify(s.Center))
		}
		cover.Children(func() {
			if url != "" {
				a.coverFill(url, 128, 10)
				return
			}
			ui.Icon(iconNote).Style(s.Width(24), s.Height(24), s.TextColor(p.muted))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4), s.Align(s.Start)).Children(func() {
			musicText(title).Style(s.FontSize(16), s.FontWeight(650), s.SingleLine(true), s.TextColor(p.text), s.Ellipsis("…"))
			if subtitle != "" {
				ui.Text(subtitle).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
			}
		})
		for _, fn := range trailing {
			fn()
		}
	})
}

func (a *app) mobileSheetAction(icon *ui.SVG, label string, danger bool, fn func()) ui.Element {
	p := a.pal
	color, iconColor := p.text, p.muted
	pressBg := radixInk.Alpha(0.045)
	if p.dark {
		pressBg = white.Alpha(0.06)
	}
	if danger {
		color = radixRed(p.dark, 11)
		iconColor = color
		pressBg = radixRed(p.dark, 3)
	}
	b := ui.ButtonBase().Label(label).Style(
		s.Width(s.Fill), s.Height(56), s.NoShrink(true), s.Padding(0, 20),
		s.Gap(18), s.Align(s.Center), s.Background(s.Transparent),
		s.Pressed(s.Background(pressBg)), s.Disabled(s.Opacity(0.38)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Colors: true}),
	)
	if fn != nil {
		b.OnClick(a.action(fn))
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(iconColor))
		ui.Text(label).Style(s.FontSize(16), s.TextColor(color), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
	})
	return b
}

func (a *app) mobilePlaylistSheet() {
	open := ui.NewSignal(false)
	ui.Watch(a.playlistSheet.Get, func(target, _ *mobilePlaylistSheetItem) { open.Set(target != nil) })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.playlistSheet.Set(nil)
		}
	})
	a.mobileBottomSheet(open, func() {
		target := a.playlistSheet.Peek()
		if target == nil {
			return
		}
		pl := target.playlist
		count := pl.TrackCount
		if count == 0 {
			count = len(pl.Tracks)
		}
		a.mobileSheetHeader(pl.Cover(), pl.Name, fmt.Sprintf("%d 首", count))
		ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Scroll), s.Shrink(1), s.MinHeight(0)).Children(func() {
			if target.mine {
				a.mobileSheetAction(iconEdit, "编辑歌单", false, func() {
					open.Set(false)
					a.startEditPlaylist(pl)
				})
				a.mobileSheetAction(iconEdit, "重命名", false, func() {
					open.Set(false)
					a.startRename(pl)
				})
				a.mobileSheetAction(iconTrash, "删除歌单", true, func() {
					open.Set(false)
					a.confirmDelete(pl)
				})
				return
			}
			a.mobileSheetAction(iconHeart, "取消收藏", true, func() {
				open.Set(false)
				a.confirmUnfavorite(pl)
			})
		})
	})
}

func (a *app) mobileSongSheet() {
	open := ui.NewSignal(false)
	ui.Watch(a.songSheet.Get, func(tr, _ *qqmusic.Track) { open.Set(tr != nil) })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.songSheetPID = 0
			a.songSheet.Set(nil)
		}
	})
	a.mobileBottomSheet(open, func() {
		tr := a.songSheet.Peek()
		if tr == nil {
			return
		}
		a.mobileSheetHeader(tr.Album.PicURL, tr.Name, tr.ArtistNames(), func() {
			if a.profile == nil || tr.ID <= 0 || isLocalTrack(*tr) {
				return
			}
			a.likeButton(tr, 21, a.pal.muted).Style(s.Width(44), s.Height(44), s.NoShrink(true), s.Margin(0, -6, 0, 0))
		})
		sub := ui.NewSignal("")
		ui.DynamicOn(sub.Get, func(section string) {
			ui.Column().Key(section).Style(s.Width(s.Fill), s.Overflow(s.Scroll), s.Shrink(1), s.MinHeight(0), s.Enter(s.X(14), s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond}, Pose: true, Opacity: true})).Children(func() {
				item := func(icon *ui.SVG, label string, fn func()) {
					a.mobileSheetAction(icon, label, false, fn)
				}
				action := func(icon *ui.SVG, label string, fn func()) { item(icon, label, func() { open.Set(false); fn() }) }
				if section != "" {
					item(iconBack, "返回", func() { sub.Set("") })
				}
				switch section {
				case "复制":
					action(iconNote, "复制歌名", func() { copyText(tr.Name) })
					action(iconUser, "复制歌名和歌手", func() { copyText(tr.Name + " - " + tr.ArtistNames()) })
				case "添加到歌单":
					action(iconPlus, "新建歌单", func() { a.newPlaylist(tr) })
					for _, pl := range a.mine {
						if pl.SpecialType != 5 {
							action(iconQueue, pl.Name, func() { a.addTo(pl.ID, tr) })
						}
					}
				default:
					if a.canPlay(tr) {
						action(iconPlayNext, "下一首播放", func() { a.pl.PlayNext(*tr); a.toast = "已设为下一首播放" })
					}
					if !isLocalTrack(*tr) {
						label, disabled, run := a.songDownloadAction(tr)
						icon := iconDownload
						if label == "删除下载" {
							icon = iconTrash
						}
						download := a.mobileSheetAction(icon, label, false, nil)
						download.Disabled(disabled)
						if run != nil {
							download.OnClick(a.action(func() { open.Set(false); run() }))
						}
					}
					if a.route.page == pageLocal && a.route.tab == 1 && a.isCached(tr.ID) {
						action(iconTrash, "移除缓存", func() { a.removeCachedTrack(tr.ID) })
					}
					item(iconCopy, "复制", func() { sub.Set("复制") })
					for _, artist := range tr.Artists {
						if artist.ID > 0 {
							label := "查看歌手"
							if len(tr.Artists) > 1 {
								label = artist.Name
							}
							action(iconUser, label, func() { a.open(route{page: pageArtist, id: artist.ID}) })
						}
					}
					if tr.Album.ID > 0 {
						action(iconAlbum, "查看专辑", func() { a.open(route{page: pageAlbum, id: tr.Album.ID}) })
					}
					if !isLocalTrack(*tr) && a.profile != nil {
						item(iconPlaylistAdd, "添加到歌单", func() { sub.Set("添加到歌单") })
					}
					if pid := a.songSheetPID; pid > 0 && a.editable(pid) != nil && !isLocalTrack(*tr) {
						a.mobileSheetAction(iconTrash, "从歌单中移除", true, func() {
							open.Set(false)
							a.removeFrom(pid, tr)
						})
					}
				}
			})
		})
	})
}
