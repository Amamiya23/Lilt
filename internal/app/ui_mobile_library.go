package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func (a *app) mobileLibrary() {
	p := a.pal
	a.mobileBrowse("", func() {
		ui.Row().Style(s.Align(s.Center), s.Margin(0, 0, 16, 0)).Children(func() {
			ui.Text("我的").Style(s.Grow(1), s.FontSize(26), s.FontWeight(750))
			iconButton(iconSettings, 21, p.text, "设置").Style(s.Width(44), s.Height(44)).OnClick(func() { a.open(route{page: pageSettings}) })
		})
		profile := a.profile
		if profile == nil {
			pillButton(iconNote, "登录 QQ 音乐", p.accent, p.onAccent).Style(s.Height(48)).OnClick(a.action(a.openLogin))
			return
		}
		ui.ButtonBase().Label("我的主页").Style(s.Align(s.Center), s.Gap(15), s.Margin(0, 0, 26, 0)).OnClick(func() { a.open(route{page: pageUser, id: profile.UserID}) }).Children(func() {
			a.avatar(profile.AvatarURL, 56, p.press)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(profile.Nickname).Style(s.FontSize(20), s.FontWeight(700), s.SingleLine(true))
				ui.Text("我的主页").Style(s.FontSize(13), s.TextColor(p.muted))
			})
			ui.Icon(iconForward).Style(s.Width(18), s.Height(18), s.TextColor(p.muted))
		})
		ui.ButtonBase().Label("已购音乐").Style(s.Height(52), s.Radius(12), s.Background(radixSage(p.dark, 3)), s.Padding(0, 15), s.Align(s.Center), s.Gap(14)).OnClick(func() { a.open(route{page: pagePurchased, tab: purchasedAlbums}) }).Children(func() {
			ui.Icon(iconPurchased).Style(s.Width(20), s.Height(20), s.TextColor(radixGreen(p.dark, 11)))
			ui.Text("已购音乐").Style(s.Grow(1), s.FontSize(16), s.FontWeight(600))
			ui.Icon(iconForward).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
		})
		a.mobileLibraryGroup("我的歌单", a.mine, true, &a.mineCollapsed)
		if len(a.saved) > 0 {
			a.mobileLibraryGroup("收藏的歌单", a.saved, false, &a.savedCollapsed)
		}
	})
}

func (a *app) mobileLibraryGroup(title string, lists []qqmusic.Playlist, mine bool, collapsed *bool) {
	p := a.pal
	expanded := ui.NewSignal(!*collapsed)
	ui.Column().Key(title).Style(s.Margin(16, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Height(50), s.Align(s.Center)).Children(func() {
			ui.ButtonBase().Label(title).Role(ui.RoleDisclosure).Expanded(expanded.Get).Style(s.Height(48), s.Grow(1), s.Align(s.Center), s.Justify(s.Start), s.Gap(10)).OnClick(func() {
				*collapsed = !*collapsed
				expanded.Set(!*collapsed)
			}).Children(func() {
				ui.Text(title).Style(s.FontSize(18), s.FontWeight(700))
				ui.Icon(func() *ui.SVG {
					if expanded.Get() {
						return iconDown
					}
					return iconForward
				}).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
			})
			if mine {
				iconButton(iconPlus, 20, p.muted, "新建歌单").Style(s.Width(44), s.Height(44)).OnClick(a.action(func() { a.newPlaylist(nil) }))
			}
		})
		ui.Show(expanded, func() {
			for i := range lists {
				pl := &lists[i]
				ui.Row().Key(pl.ID).Style(s.Height(58), s.Align(s.Center)).Children(func() {
					ui.ButtonBase().Label(pl.Name).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Start), s.Gap(14)).OnClick(func() { a.open(route{page: pagePlaylist, id: pl.ID}) }).Children(func() {
						if mine && pl.SpecialType == 5 {
							ui.Box().Style(s.Width(44), s.Height(44), s.Radius(8), s.Background(radixRed(p.dark, 9)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Icon(iconHeartFill).Style(s.Width(22), s.Height(22), s.TextColor(radixPaper))
							})
						} else {
							a.cover(pl.Cover(), 120, 44, 7)
						}
						ui.Text(pl.Name).Style(s.FontSize(15), s.FontWeight(500), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					})
					if !mine || pl.SpecialType != 5 {
						iconButton(iconMore, 18, p.muted, "歌单操作").Style(s.Width(44), s.Height(44)).Menu(func(m *ui.Menu) {
							if mine {
								m.Item("重命名").OnClick(a.action(func() { a.startRename(pl) }))
								m.Item("删除歌单").OnClick(a.action(func() { a.confirmDelete(pl) }))
							} else {
								m.Item("取消收藏").OnClick(a.action(func() { a.confirmUnfavorite(pl) }))
							}
						})
					}
				})
			}
		})
	})
}
