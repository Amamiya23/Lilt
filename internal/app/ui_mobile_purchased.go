package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobilePurchasedPage() {
	if a.profile == nil {
		safe := ui.Current().SafeArea()
		ui.Column().Style(
			s.Grow(1), s.MinHeight(0), s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				in := safe.Get()
				return s.Padding(mobileSecondaryTopInset(in), 24, a.mobileBottomInset()+in.Bottom+24, 24)
			}),
		).Children(func() {
			a.mobileEmptyState(iconPurchased, "登录后查看已购音乐", "", func() {
				pillButton(nil, "登录 QQ 音乐", a.pal.accent, a.pal.onAccent).Style(
					s.Height(44), s.Padding(0, 24), s.Justify(s.Center),
				).OnClick(func() { a.openLogin() })
			})
		})
		return
	}
	tab := a.route.tab
	if tab != purchasedSongs {
		tab = purchasedAlbums
	}
	d := a.purchased[tab]
	if d == nil {
		d = &purchasedData{}
	}
	content := route{page: pagePurchased}
	header := func() { a.mobilePurchasedHeader(d, tab) }
	footer := func() { a.mobilePurchasedFooter(d, tab) }
	if tab == purchasedSongs {
		if !d.page.loaded && d.page.loading {
			a.listPageWithKey(content, &a.purchasedScroll[purchasedSongs], func() {
				a.trackSkeletonRows(a.pageShimmer(), true, header)
			})
			return
		}
		a.trackRowsWithKey(content, &a.purchasedScroll[purchasedSongs], d.songs, true, header, footer)
		return
	}
	a.listPageWithKey(content, &a.purchasedScroll[tab], func() {
		header()
		if len(d.albums) > 0 {
			a.mobilePurchasedAlbumGrid(d.albums)
		}
		if !d.page.loaded && d.page.loading {
			a.mobilePurchasedAlbumSkeleton(a.pageShimmer(), 4)
			return
		}
		footer()
	})
}

func (a *app) mobilePurchasedHeader(d *purchasedData, tab int) {
	p := a.pal
	selected := tab
	ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 0, 4, 0)).Children(func() {
		a.fillSegments(segmentMobilePurchased, &selected, func() {
			r := a.route
			r.tab = selected
			a.show(r)
		}, "专辑", "单曲")
		if !d.page.loaded && d.page.loading {
			a.pageShimmer().text(13, 1.3).Style(s.Width(64))
			return
		}
		if !d.page.loaded {
			return
		}
		label := fmt.Sprintf("%d 张专辑", len(d.albums))
		if tab == purchasedSongs {
			label = fmt.Sprintf("%d 首单曲", len(d.songs))
		}
		ui.Text(label).Style(
			s.FontSize(13), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(p.muted),
		)
		if tab == purchasedSongs && len(d.songs) > 0 {
			a.mobilePlaybackActions(true, func() {
				a.mobilePlayPurchasedSongs(d.songs, false)
			}, func() {
				a.mobilePlayPurchasedSongs(d.songs, true)
			})
		}
	})
}

func (a *app) mobilePurchasedFooter(d *purchasedData, tab int) {
	if d.page.loading || d.page.more || d.page.err != "" {
		a.pageFoot(&d.page, func() { a.morePurchased(tab, d) })
	}
	if d.page.loaded && len(d.songs)+len(d.albums) == 0 {
		if tab == purchasedSongs {
			a.mobileEmptyState(iconNote, "暂无已购单曲", "购买的单曲会显示在这里")
			return
		}
		a.mobileEmptyState(iconAlbum, "暂无已购专辑", "购买的专辑会显示在这里")
	}
}

func (a *app) mobilePlayPurchasedSongs(songs []qqmusic.Track, shuffle bool) {
	if len(songs) == 0 {
		return
	}
	if a.pl.Shuffle() != shuffle {
		a.pl.ToggleShuffle()
	}
	a.pl.PlayQueue(songs, 0)
}

func (a *app) mobilePurchasedAlbumGrid(albums []qqmusic.AlbumProfile) {
	ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(14), s.GapY(22)).Children(func() {
		var seen map[int64]struct{}
		for i := range albums {
			id := albums[i].ID
			if id > 0 {
				if seen == nil {
					seen = make(map[int64]struct{}, len(albums))
				}
				if _, dup := seen[id]; dup {
					continue
				}
				seen[id] = struct{}{}
			}
			a.mobilePurchasedAlbumCard(&albums[i])
		}
	})
}

func (a *app) mobilePurchasedAlbumCard(al *qqmusic.AlbumProfile) {
	p := a.pal
	shadow := s.BoxShadow{Y: 3, Blur: 10, Spread: -3, Color: radixBlack(3)}
	if p.dark {
		shadow = s.BoxShadow{Y: 4, Blur: 12, Spread: -3, Color: radixBlack(6)}
	}
	card := ui.ButtonBase().Label(al.Name).FocusRing(false).Style(
		s.Direction(s.Vertical), s.Gap(8), s.Align(s.Stretch), s.Justify(s.Start),
		s.Pressed(s.Scale(.98)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}),
	).OnClick(func() {
		a.open(route{page: pageAlbum, id: al.ID})
	})
	card.Children(func() {
		ui.Box().Style(
			s.Width(s.Fill), s.AspectRatio(1), s.NoShrink(true), s.Radius(14),
			s.Background(radixSage(p.dark, 3)), s.Overflow(s.Clip), s.Shadow(shadow),
		).Children(func() {
			a.coverFill(al.PicURL, 400, 14)
		})
		mediumMusicText(al.Name).Style(
			s.FontSize(14), s.FontWeight(600), s.TextColor(p.text),
			s.SingleLine(true), s.Ellipsis("…"), s.LineHeight(1.35),
		)
		if artist := al.ArtistNames(); artist != "" {
			musicText(artist).Style(
				s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"),
				s.LineHeight(1.3),
			)
		}
	})
}

func (a *app) mobilePurchasedAlbumSkeleton(sh shimmer, n int) {
	ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(14), s.GapY(22)).Children(func() {
		for i := range n {
			ui.Column().Key(i).Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
				sh.bone(14).Style(s.Width(s.Fill), s.AspectRatio(1))
				sh.text(14, 1.3).Style(s.Width(s.Percent(82)))
				sh.text(12, 1.3).Style(s.Width(s.Percent(52)))
			})
		}
	})
}
