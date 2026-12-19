package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) mobileDailySkeleton(s shimmer) {
	width := mobileHeroWidth(ui.Current().Size().Peek().Width)
	ui.Row().Key("daily-skeleton").Style(
		style.Width(style.Fill), style.Height(mobileHeroHeight), style.NoShrink(true),
		style.Gap(mobileHeroGap), style.Margin(0, -19, 0, -19), style.Padding(0, 19),
		style.Overflow(style.Clip),
	).Children(func() {
		for i := range 2 {
			ui.Column().Key(i).Style(
				style.Width(width), style.Height(mobileHeroHeight), style.NoShrink(true),
				style.Direction(style.Vertical), style.Justify(style.SpaceBetween),
				style.Padding(15, 16), style.Radius(mobileHeroRadius),
				style.Background(radixSage(a.pal.dark, 3)),
				style.BorderWidth(1), style.BorderColor(radixSage(a.pal.dark, 6)),
			).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Height(34)).Children(func() {
					s.bone(6).Style(style.Width(68), style.Height(14))
					s.bone(17).Style(style.Width(34), style.Height(34))
				})
				ui.Column().Style(style.Gap(7), style.Align(style.Start)).Children(func() {
					s.bone(7).Style(style.Width(style.Percent(48)), style.Height(18))
					s.bone(6).Style(style.Width(style.Percent(78)), style.Height(12))
				})
			})
		}
	})
}

func (a *app) mobileTrackSkeletonRows(s shimmer, h float32) {
	for i := range max(8, int(h/57)) {
		ui.Row().Key(i).Style(style.Height(57), style.NoShrink(true), style.Align(style.Center), style.Padding(0, 0, 0, 8)).Children(func() {
			ui.Row().Style(style.Height(style.Fill), style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.Gap(12)).Children(func() {
				s.bone(8).Style(style.Width(42), style.Height(42))
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
					s.text(15, 1.3).Style(style.Width(style.Percent(boneWidth(i) * 0.85)))
					s.text(12, 1.3).Style(style.Width(style.Percent(boneWidth(i+5) * 0.55)))
				})
			})
			ui.Box().Style(style.Width(44), style.Height(48))
		})
	}
}

// mobileCollectionSkeleton matches mobileCollection's geometry on mobile so the
// header and first track row do not jump when tracks finish loading.
func (a *app) mobileCollectionSkeleton(s shimmer) {
	safe := ui.Current().SafeArea()
	ui.Column().Style(
		style.Width(style.Fill), style.Align(style.Center), style.MinWidth(0),
		style.Dynamic(func() style.Attr { return style.Padding(safe.Get().Top+52, 0, 0, 0) }),
	).Children(func() {
		s.bone(18).Style(style.Width(156), style.Height(156))
		s.text(22, 1.25).Style(style.Width(style.Percent(58)), style.Margin(14, 0, 0, 0))
		s.text(13, 1.3).Style(style.Width(style.Percent(30)), style.Margin(5, 0, 0, 0))
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Margin(16, 4, 18, 4), style.Align(style.Stretch)).Children(func() {
			s.bone(999).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(44))
			s.bone(999).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(44))
		})
	})
}

func (a *app) mobileArtistHeaderSkeleton(s shimmer) {
	a.mobileCollectionSkeleton(s)
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center), style.Margin(0, 0, 14, 0)).Children(func() {
		s.bone(6).Style(style.Width(174), style.Height(28))
	})
}
