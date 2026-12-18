package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Tests replace the user and playlist requests.
var (
	userDetail    = qqmusic.UserDetail
	userPlaylists = qqmusic.UserPlaylists
)

// userData is what the app has of a user: who they are, and the playlists
// they made that anyone may see.
type userData struct {
	user      *qqmusic.User
	playlists []qqmusic.Playlist
	loading   int // how many of the two are on their way
	err       string
}

func (a *app) loadUser(id int64) {
	d := a.users[id]
	if d == nil {
		d = &userData{}
		a.users[id] = d
	}
	a.touchUserCache(id)
	if d.user != nil || d.loading > 0 {
		return
	}
	d.loading, d.err = 2, ""
	go func() {
		u, err := userDetail(id)
		a.post(func() {
			d.loading--
			if err != nil {
				d.err = "用户加载失败"
				return
			}
			d.user = u
		})
	}()
	go func() {
		made, _, err := userPlaylists(id)
		a.post(func() {
			d.loading--
			if err == nil {
				d.playlists = publicPlaylists(made, id)
			}
		})
	}()
}

// publicPlaylists are the playlists of lists a user made that anyone may
// see: their own, as made lists those they saved too, but not their
// private ones.
func publicPlaylists(lists []qqmusic.Playlist, uid int64) []qqmusic.Playlist {
	var out []qqmusic.Playlist
	for _, pl := range lists {
		if pl.Creator.UserID == uid && pl.Privacy != 10 {
			out = append(out, pl)
		}
	}
	return out
}

func (a *app) userPage() {
	p := a.pal
	id := a.route.id
	d := a.users[id]
	if d.user == nil {
		if d.loading == 0 {
			a.centered(d.err, func() { a.loadUser(id) })
			return
		}
		s := a.pageShimmer()
		a.scrollPage(func() {
			a.playlistHeaderSkeleton(s)
			a.playlistCardsSkeleton(s, a.columns(168), 168, false)
		})
		return
	}
	u := d.user
	size, font := float32(artistPhotoSize), float32(30)
	if a.mobile {
		size, font = a.mobileProfileHeaderSize()
	}
	a.scrollPageRows(func(allowHover func() bool, _ *hoverGlideTarget) {
		ui.Row().Style(style.Gap(28), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(size), style.Height(size)).Style(style.Radius(size/2), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
				a.coverFill(u.AvatarURL, 600, size/2)
			})
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Align(style.Start), style.Gap(8)).Children(func() {
				ui.Text(u.Nickname).Style(style.MinWidth(0), style.FontSize(font), style.FontWeight(700), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
				if u.Signature != "" {
					ui.Text(u.Signature).Style(style.FontSize(12.5), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45))
				}
			})
		})
		a.section("创建的歌单")
		switch {
		case d.loading > 0:
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(168), 168, false)
		case len(d.playlists) == 0:
			a.empty("暂无公开歌单")
		default:
			ui.Box().Style(style.Columns(style.Repeat(a.columns(168), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range d.playlists {
					a.playlistCard(&d.playlists[i], allowHover)
				}
			})
		}
	})
}

// userRow is a user in a list, opening their page.
func (a *app) userRow(u *qqmusic.User, allowHover func() bool, glide *hoverGlideTarget) {
	p := a.pal
	row := ui.ButtonBase().Style(style.Padding(10, 12), style.Gap(14), style.Radius(10), style.Align(style.Center)).FocusRing(false).Label(u.Nickname)
	hovered := glide.background(row, p, func() bool { return false }, allowHover)
	metaColor := func() style.Color {
		if hovered() {
			return p.muted.Mix(p.text, 0.22)
		}
		return p.muted
	}
	row.Children(func() {
		a.cover(u.AvatarURL, 120, 48, 24)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(u.Nickname).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			if u.Signature != "" {
				ui.Text(u.Signature).Style(style.FontSize(12.5), style.TextColor(metaColor), style.SingleLine(true))
			}
		})
	})
	row.OnClick(func() {
		a.open(route{page: pageUser, id: u.UserID})
	})
}
