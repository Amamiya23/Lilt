package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Tests replace the membership requests.
var (
	userMembership       = qqmusic.UserMembership
	userMembershipExpiry = qqmusic.UserMembershipExpiry
	userMembershipDates  = qqmusic.UserMembershipDates
)

// membershipState tracks the signed-in listener's QQ Music membership tier and
// expiry date independently of any page cache.
type membershipState struct {
	userID        int64
	gen           int
	level         qqmusic.Membership
	loaded        bool
	loading       bool
	err           bool
	expiry        string
	expiryLoading bool
	expiryErr     bool
	greenExpiry   string
	superExpiry   string
}

func (a *app) resetMembership(uid int64) {
	a.membership = membershipState{
		userID: uid,
		gen:    a.membership.gen + 1,
	}
	a.refreshMembership()
}

func (a *app) currentMembership() membershipState {
	if a.profile == nil || a.membership.userID != a.profile.UserID {
		return membershipState{}
	}
	return a.membership
}

// ensureMembership starts a membership query for the signed-in account if no
// fresh result is loaded yet, or fetches a missing expiry date for paid tiers.
func (a *app) ensureMembership() {
	if a.profile == nil || a.profile.UserID <= 0 {
		return
	}
	uid := a.profile.UserID
	if a.membership.userID != uid {
		a.resetMembership(uid)
		a.loadMembership()
		return
	}
	if a.membership.loading {
		return
	}
	if !a.membership.loaded || a.membership.err {
		a.loadMembership()
		return
	}
	if (a.membership.level == qqmusic.MembershipGreen || a.membership.level == qqmusic.MembershipSuper) && a.membership.expiry == "" && !a.membership.expiryLoading {
		a.loadMembershipExpiry(uid, a.membership.gen, a.membership.level)
	}
}

func (a *app) loadMembership() {
	if a.profile == nil || a.profile.UserID <= 0 {
		return
	}
	if a.membership.userID != a.profile.UserID {
		a.membership = membershipState{
			userID: a.profile.UserID,
			gen:    a.membership.gen + 1,
		}
	}
	if a.membership.loading {
		return
	}
	uid, gen := a.membership.userID, a.membership.gen
	a.membership.loading, a.membership.err = true, false
	a.refreshMembership()
	fetch := userMembership
	go func() {
		level, err := fetch()
		a.postMembership(func() bool {
			return a.acceptMembership(uid, gen, level, err)
		})
	}()
}

func (a *app) acceptMembership(uid int64, gen int, level qqmusic.Membership, err error) bool {
	if a.profile == nil || a.profile.UserID != uid || a.membership.userID != uid || a.membership.gen != gen {
		return false
	}
	m := &a.membership
	m.loading, m.err = false, err != nil
	if err != nil {
		a.loadMembershipDates(uid, gen)
		return true
	}
	m.loaded = true
	previous := m.level
	m.level = level
	if previous != level {
		m.expiry = ""
		if previous == qqmusic.MembershipFree || level == qqmusic.MembershipFree {
			a.refreshView()
		}
	}
	m.expiryErr = false
	if level == qqmusic.MembershipGreen || level == qqmusic.MembershipSuper {
		a.loadMembershipExpiry(uid, gen, level)
	}
	return true
}

func (a *app) loadMembershipDates(uid int64, gen int) {
	m := &a.membership
	if m.expiryLoading || m.userID != uid || m.gen != gen {
		return
	}
	m.expiryLoading, m.expiryErr = true, false
	fetch := userMembershipDates
	go func() {
		green, super, err := fetch()
		a.postMembership(func() bool {
			return a.acceptMembershipDates(uid, gen, green, super, err)
		})
	}()
}

func (a *app) acceptMembershipDates(uid int64, gen int, green, super string, err error) bool {
	if a.profile == nil || a.profile.UserID != uid || a.membership.userID != uid || a.membership.gen != gen {
		return false
	}
	m := &a.membership
	m.expiryLoading, m.expiryErr = false, err != nil
	if !m.err && (m.level == qqmusic.MembershipGreen || m.level == qqmusic.MembershipSuper) {
		a.loadMembershipExpiry(uid, gen, m.level)
		return true
	}
	if err == nil {
		m.greenExpiry, m.superExpiry = green, super
	}
	return true
}

func (a *app) loadMembershipExpiry(uid int64, gen int, level qqmusic.Membership) {
	m := &a.membership
	if m.expiryLoading || m.userID != uid || m.gen != gen {
		return
	}
	m.expiryLoading, m.expiryErr = true, false
	fetch := userMembershipExpiry
	go func() {
		expiry, err := fetch(level)
		a.postMembership(func() bool {
			return a.acceptMembershipExpiry(uid, gen, level, expiry, err)
		})
	}()
}

func (a *app) acceptMembershipExpiry(uid int64, gen int, level qqmusic.Membership, expiry string, err error) bool {
	if a.profile == nil || a.profile.UserID != uid || a.membership.userID != uid || a.membership.gen != gen {
		return false
	}
	m := &a.membership
	m.expiryLoading = false
	if m.err {
		a.loadMembershipDates(uid, gen)
		return true
	}
	if m.level != level {
		if m.level == qqmusic.MembershipGreen || m.level == qqmusic.MembershipSuper {
			a.loadMembershipExpiry(uid, gen, m.level)
		}
		return true
	}
	m.expiryErr = err != nil
	if err == nil {
		m.expiry = expiry
	}
	return true
}

// membershipStatusInfo is the quiet summary of the signed-in listener's tier
// and expiry, shared by the desktop popover and mobile settings.
type membershipStatusInfo struct {
	label         string
	paid          bool
	expiry        string
	extra         []string // dated lines shown when status lookup failed
	expiryLoading bool
	retry         bool
	expiryRetry   bool
}

func membershipStatusOf(m membershipState) membershipStatusInfo {
	if m.err {
		info := membershipStatusInfo{label: "会员状态暂不可用", retry: true}
		if !m.expiryErr {
			if m.greenExpiry != "" {
				info.extra = append(info.extra, "绿钻有效期至 "+m.greenExpiry)
			}
			if m.superExpiry != "" {
				info.extra = append(info.extra, "超级会员有效期至 "+m.superExpiry)
			}
		}
		return info
	}
	if m.loading && m.level == "" {
		return membershipStatusInfo{label: "正在查询会员状态"}
	}
	info := membershipStatusInfo{}
	switch m.level {
	case qqmusic.MembershipSuper:
		info.label, info.paid = "超级会员", true
	case qqmusic.MembershipGreen:
		info.label, info.paid = "绿钻会员", true
	case qqmusic.MembershipMusicPack:
		info.label, info.paid = "付费音乐包", true
	case qqmusic.MembershipFree:
		info.label = "免费账号"
	default:
		info.label = "会员状态未知"
	}
	if info.paid {
		switch {
		case m.expiryErr:
			info.expiryRetry = true
		case m.expiry != "":
			info.expiry = m.expiry
		case m.expiryLoading:
			info.expiryLoading = true
		}
	}
	return info
}

func (a *app) membershipRetryButton(label string, size float32, fn func()) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Label(label).Style(style.Height(24), style.Padding(0, 2), style.Radius(5),
		style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.Hover(style.Background(p.press)), style.Pressed(style.Background(p.press))).OnClick(a.membershipAction(fn))
	b.Children(func() {
		ui.Text("重试").Style(style.FontSize(size), style.FontWeight(500), style.SingleLine(true), style.TextColor(radixGreen(p.dark, 11)))
	})
	return b
}

// accountMembershipStatus shows the listener's tier and expiry as a two-line
// header in the desktop account popover, aligned to the menu item icon grid.
func (a *app) accountMembershipStatus() {
	p := a.pal
	m := a.currentMembership()
	info := membershipStatusOf(m)
	ink := p.muted
	if info.paid {
		ink = p.text
	}
	align := style.Center
	if len(info.extra) > 0 {
		align = style.Start
	}
	ui.Row().Style(style.Width(style.Fill), style.Padding(5, 8, 5, 8), style.Gap(9), style.Align(align)).Children(func() {
		icon := ui.Icon(iconMembership).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(p.muted))
		if align == style.Start {
			icon.Style(style.Margin(2, 0, 0, 0))
		}
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2), style.Align(style.Start)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(info.label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(ink),
					style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
				if info.retry {
					ui.Box().Style(style.Grow(1))
					a.membershipRetryButton("重试会员状态", 12, a.loadMembership)
				}
			})
			if info.paid {
				switch {
				case info.expiryRetry:
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
						ui.Text("到期日获取失败").Style(style.FontSize(11.5), style.TextColor(p.muted),
							style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
						ui.Box().Style(style.Grow(1))
						a.membershipRetryButton("重试到期时间", 11.5, func() {
							a.loadMembershipExpiry(m.userID, m.gen, m.level)
						})
					})
				case info.expiry != "":
					ui.Text(info.expiry+" 到期").Style(style.FontSize(11.5), style.FontFeatures("tnum"),
						style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
				case info.expiryLoading:
					ui.Text("正在查询有效期").Style(style.FontSize(11.5), style.TextColor(p.muted),
						style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
				}
			}
			for _, line := range info.extra {
				ui.Text(line).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			}
		})
	})
}

// membershipMetaLine is the quiet one-line membership status beside the
// account name in mobile settings.
func (a *app) membershipMetaLine() {
	p := a.pal
	m := a.currentMembership()
	info := membershipStatusOf(m)
	ink := p.muted
	if info.paid {
		ink = p.text
	}
	dot := func() {
		ui.Text("·").Style(style.FontSize(12.5), style.TextColor(p.faint), style.SingleLine(true))
	}
	ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
		ui.Text(info.label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(ink),
			style.SingleLine(true), style.NoShrink(true))
		if info.retry {
			a.membershipRetryButton("重试会员状态", 12.5, a.loadMembership)
			return
		}
		if !info.paid {
			return
		}
		switch {
		case info.expiryRetry:
			dot()
			ui.Text("到期日获取失败").Style(style.FontSize(12.5), style.TextColor(p.muted),
				style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			a.membershipRetryButton("重试到期时间", 12.5, func() {
				a.loadMembershipExpiry(m.userID, m.gen, m.level)
			})
		case info.expiry != "":
			dot()
			ui.Text(info.expiry+" 到期").Style(style.FontSize(12.5), style.FontFeatures("tnum"),
				style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
		case info.expiryLoading:
			dot()
			ui.Text("正在查询有效期").Style(style.FontSize(12.5), style.TextColor(p.muted),
				style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
		}
	})
}
