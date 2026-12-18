package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

func (a *app) mobileTrackInfo(tr *qqmusic.Track, size float32, color s.Color, subtitle string) {
	a.cover(tr.Album.PicURL, 128, size, 8)
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
		mediumMusicText(tr.Name).Style(s.FontSize(15), s.TextColor(color), s.SingleLine(true))
		musicText(subtitle).Style(s.FontSize(12), s.TextColor(a.pal.muted), s.SingleLine(true))
	})
}

func (a *app) mobileTrack(tracks []qqmusic.Track, i int, playing bool) ui.Element {
	tr := &tracks[i]
	p := a.pal
	row := ui.Row().Style(s.Height(57), s.Align(s.Center), s.Radius(10), s.Padding(0, 0, 0, 8))
	color := p.text
	if playing {
		row.Style(s.Background(radixGreen(p.dark, 3)))
		color = radixGreen(p.dark, 11)
	}
	row.Children(func() {
		b := ui.ButtonBase().Label(tr.Name).Disabled(!tr.Playable()).Style(s.Height(s.Fill), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(12))
		b.OnClick(func() {
			if playing {
				a.pl.TogglePlay()
			} else if a.route.page == pageSearch {
				a.pl.PlayNow(*tr)
			} else {
				a.pl.PlayQueue(tracks, i)
			}
		}).Children(func() {
			subtitle := tr.ArtistNames()
			if a.route.page == pageSearch && tr.Album.Name != "" {
				subtitle += " · " + tr.Album.Name
			}
			a.mobileTrackInfo(tr, 42, color, subtitle)
		})
		iconButton(iconMore, 18, p.muted, "歌曲操作").Style(s.Width(44), s.Height(48)).OnClick(func() { a.mobileSongMenu(tr) })
	})
	return row
}

func (a *app) mobileCollection(kind, title, url string, songs []qqmusic.Track) {
	p := a.pal
	ui.Row().Style(s.Align(s.Center), s.Gap(18), s.Padding(0, 6)).Children(func() {
		switch kind {
		case "每日推荐":
			a.dailyArt(a.dailyCardDate(ui.Current().Now()), 102)
		case "收藏":
			ui.Box().Style(s.Width(98), s.Height(98), s.Radius(14), s.Background(radixRed(p.dark, 8)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Icon(iconHeartFill).Style(s.Width(42), s.Height(42), s.TextColor(radixPaper)) })
		default:
			a.cover(url, 300, 100, 12)
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(7)).Children(func() {
			if kind != title {
				ui.Text(kind).Style(s.FontSize(12), s.TextColor(radixGreen(p.dark, 11)))
			}
			musicText(title).Style(s.FontSize(21), s.FontWeight(700), s.MaxLines(2))
			ui.Textf("%d 首", len(songs)).Style(s.FontSize(13), s.TextColor(p.muted))
		})
	})
	ui.Row().Style(s.Gap(12), s.Padding(20, 6)).Children(func() {
		for shuffle, label := range []string{"播放全部", "随机播放"} {
			icon, bg, fg := iconPlay, p.accent, p.onAccent
			if shuffle == 1 {
				icon, bg, fg = iconShuffle, radixSage(p.dark, 3), p.text
			}
			i := firstPlayable(songs)
			pillButton(icon, label, bg, fg).Style(s.Height(42)).Disabled(i < 0 || i >= len(songs) || !songs[i].Playable()).OnClick(func() {
				if a.pl.Shuffle() != (shuffle == 1) {
					a.pl.ToggleShuffle()
				}
				a.pl.PlayQueue(songs, i)
			})
		}
	})
}

func (a *app) mobileAlbumHeader(al *qqmusic.AlbumProfile) {
	a.mobileCollection("专辑", al.Name, al.PicURL, al.Songs)
}

func (a *app) mobileArtistHeader(ar *qqmusic.ArtistProfile, songs []qqmusic.Track) {
	a.mobileCollection("歌手", ar.Name, ar.PicURL, songs)
	segmented(&a.artistTab, a.action(func() { a.loadArtist(ar.ID) }), "热门", "最新", "专辑")
}

func (a *app) mobilePlaylistHeader(pl *qqmusic.Playlist) {
	a.mobileCollection("歌单", pl.Name, pl.Cover(), pl.Tracks)
}

func (a *app) mobileLikedHeader(id int64) {
	var tracks []qqmusic.Track
	if pl := a.playlists[id]; pl != nil {
		tracks = pl.Tracks
	}
	a.mobileCollection("收藏", "我喜欢", "", tracks)
}

func (a *app) mobileDailyPage(loading bool, songs []qqmusic.Track) {
	if loading {
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.mobileCollectionSkeleton(s) })
		return
	}
	a.trackRows(songs, true, func() { a.mobileCollection("每日推荐", "每日推荐", "", songs) })
}

func (a *app) mobileSongMenu(tr *qqmusic.Track) { a.songSheet.Set(tr) }

func (a *app) mobileSongSheet() {
	open := ui.NewSignal(false)
	ui.Watch(a.songSheet.Get, func(tr, _ *qqmusic.Track) { open.Set(tr != nil) })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.songSheet.Set(nil)
		}
	})
	c := ui.Current()
	ui.DialogBase(open, func(back, panel ui.Element) {
		tr := a.songSheet.Peek()
		if tr == nil {
			return
		}
		p := a.pal
		back.Style(s.Background(radixInk.Alpha(.45)), s.Justify(s.End), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Opacity: true}))
		panel.Style(s.Width(s.Fill), s.Background(p.bg), s.Radius(24, 24, 0, 0),
			s.Enter(s.Y(90)), s.Exit(s.Y(90)), ui.Animate(&ui.Transition{Animation: playerSpring, ExitDuration: 160 * time.Millisecond, Pose: true}), s.Dynamic(func() s.Attr {
				return s.Of(s.MaxHeight(c.Size().Get().Height*.8), s.Padding(12, 20, 8+c.SafeArea().Get().Bottom, 20))
			}))
		ui.Box().Style(s.Width(42), s.Height(4), s.Radius(2), s.AlignSelf(s.Center), s.Background(p.hairline))
		ui.Row().Style(s.Height(92), s.Gap(14), s.Align(s.Center), s.BorderColor(p.hairline), s.BorderWidth(0, 0, 1, 0)).Children(func() { a.mobileTrackInfo(tr, 52, p.text, tr.ArtistNames()) })
		sub := ui.NewSignal("")
		ui.DynamicOn(sub.Get, func(section string) {
			ui.Column().Key(section).Style(s.Overflow(s.Scroll), s.Shrink(1), s.MinHeight(0), s.Enter(s.X(14), s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond}, Pose: true, Opacity: true})).Children(func() {
				item := func(icon *ui.SVG, label string, fn func()) {
					ui.ButtonBase().Label(label).Style(s.Height(56), s.NoShrink(true), s.Gap(18), s.Align(s.Center)).OnClick(a.action(fn)).Children(func() {
						ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(p.muted))
						ui.Text(label).Style(s.FontSize(16), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					})
				}
				action := func(icon *ui.SVG, label string, fn func()) { item(icon, label, func() { open.Set(false); fn() }) }
				if section != "" {
					item(iconBack, "返回", func() { sub.Set("") })
				}
				switch section {
				case "复制":
					action(iconNote, "复制歌名", func() { copyText(tr.Name) })
					action(iconUser, "复制歌名和歌手", func() { copyText(tr.Name + " - " + tr.ArtistNames()) })
					action(iconLink, "复制链接", func() { copyText(tr.URL()) })
				case "添加到歌单":
					action(iconPlus, "新建歌单", func() { a.newPlaylist(tr) })
					for _, pl := range a.mine {
						if pl.SpecialType != 5 {
							action(iconQueue, pl.Name, func() { a.addTo(pl.ID, tr) })
						}
					}
				default:
					if tr.Playable() {
						action(iconPlayNext, "下一首播放", func() { a.pl.PlayNext(*tr); a.toast = "已设为下一首播放" })
					}
					item(iconCopy, "复制", func() { sub.Set("复制") })
					for _, artist := range tr.Artists {
						if artist.ID != 0 {
							label := "查看歌手"
							if len(tr.Artists) > 1 {
								label = artist.Name
							}
							action(iconUser, label, func() { a.open(route{page: pageArtist, id: artist.ID}) })
						}
					}
					if tr.Album.ID != 0 {
						action(iconAlbum, "查看专辑", func() { a.open(route{page: pageAlbum, id: tr.Album.ID}) })
					}
					if a.profile != nil {
						item(iconPlaylistAdd, "添加到歌单", func() { sub.Set("添加到歌单") })
					}
				}
			})
		})
	})
}
