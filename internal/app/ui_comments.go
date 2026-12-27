package app

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Tests replace the request functions for loading and liking comments.
var (
	threadComments = qqmusic.ThreadComments
	likeComment    = qqmusic.LikeComment
)

// commentLikeOp serializes per-comment like/unlike requests while keeping the
// UI responsive to rapid clicks and rolling back to the last server-confirmed state.
type commentLikeOp struct {
	confirmed bool
	desired   bool
}

// commentState tracks the current song's hot and latest comments.
type commentState struct {
	track   int64
	gen     uint64
	hot     []qqmusic.Comment
	latest  []qqmusic.Comment
	seen    map[string]struct{}
	likeOps map[string]*commentLikeOp
	offset  int
	total   int
	more    bool
	loaded  bool
	loading bool
	pending bool // track switched while Now Playing is expanding; fetch once ready
	err     string
	scroll  *ui.ScrollState
}

// commentKey identifies a comment across hot and latest lists by its verbatim
// QQ Music CmId, falling back to the numeric ID for fixtures without RemoteID.
func commentKey(cm qqmusic.Comment) string {
	if cm.RemoteID != "" {
		return cm.RemoteID
	}
	return strconv.FormatInt(cm.ID, 10)
}

// resetCommentsForAccountChange drops per-user praise state and cancels any
// in-flight comment like callbacks when signing in, signing out, or switching
// accounts, reloading immediately if the comments pane is currently visible.
func (a *app) resetCommentsForAccountChange() {
	cs := &a.comments
	if cs.track == 0 {
		return
	}
	prevTrack := cs.track
	wasActive := cs.loaded || cs.loading || cs.err != ""
	wasPending := cs.pending
	*cs = commentState{gen: cs.gen + 1}
	if wasPending {
		cs.track, cs.pending = prevTrack, true
	} else if wasActive && a.nowPlaying && a.npPane == paneComments && a.pl != nil {
		if tr := a.pl.Current(); tr != nil && tr.ID == prevTrack && !isLocalTrack(*tr) {
			cs.track = prevTrack
			a.loadComments()
		}
	}
	a.refreshComments()
}

// commentPage is how many comments a page loads.
const commentPage = 30

// deferCommentsFor binds comments state to tr without starting a network fetch,
// invalidating any in-flight request from a previous track until commentsFor loads it.
func (a *app) deferCommentsFor(tr *qqmusic.Track) *commentState {
	cs := &a.comments
	if cs.track != tr.ID {
		*cs = commentState{track: tr.ID, gen: cs.gen + 1, pending: true}
	}
	return cs
}

// commentsFor makes the comments those of tr, loading their first page
// once it changed: Now Playing does it as it shows, for the count on the
// pane's tab.
func (a *app) commentsFor(tr *qqmusic.Track) *commentState {
	cs := &a.comments
	if isLocalTrack(*tr) {
		if cs.track != tr.ID {
			*cs = commentState{track: tr.ID, gen: cs.gen + 1}
		}
		return cs
	}
	if cs.track != tr.ID {
		*cs = commentState{track: tr.ID, gen: cs.gen + 1}
		a.loadComments()
	} else if cs.pending {
		cs.pending = false
		a.loadComments()
	}
	return cs
}

// loadComments loads the next page of comments.
func (a *app) loadComments() {
	cs := &a.comments
	if cs.loading || cs.track <= 0 {
		return
	}
	track, gen, offset := cs.track, cs.gen, max(cs.offset, len(cs.latest))
	cs.loading, cs.err = true, ""
	go func() {
		page, err := threadComments(strconv.FormatInt(track, 10), offset, commentPage)
		a.postComments(func() bool {
			if cs.track != track || cs.gen != gen {
				return false
			}
			cs.loading = false
			if err != nil {
				cs.err = "评论加载失败"
				return true
			}
			cs.loaded = true
			if offset == 0 {
				cs.hot = page.Hot
			}
			// New comments shift the pages: those already shown come again.
			if cs.seen == nil {
				cs.seen = make(map[string]struct{}, len(cs.latest)+len(page.Latest))
				for _, cm := range cs.latest {
					cs.seen[commentKey(cm)] = struct{}{}
				}
			}
			for _, cm := range page.Latest {
				key := commentKey(cm)
				if _, seen := cs.seen[key]; !seen {
					cs.seen[key] = struct{}{}
					if existing := cs.findByKey(key); existing != nil {
						cm.Liked = existing.Liked
						cm.LikedCount = existing.LikedCount
					}
					cs.latest = append(cs.latest, cm)
				}
			}
			cs.offset = offset + len(page.Latest)
			cs.total, cs.more = page.Total, page.More && len(page.Latest) > 0
			return true
		})
	}()
}

// commentsTab names the comments' pane, with how many there are.
func (a *app) commentsTab() string {
	if n := a.commentCount(); n > 0 {
		return "评论 " + count(n)
	}
	return "评论"
}

// commentCount is the count the comments' tab shows: the last song's
// while the next one's loads, so that it rolls from one to the other.
func (a *app) commentCount() int {
	switch cs := &a.comments; {
	case cs.loaded:
		return cs.total
	case cs.err != "":
		return 0
	}
	return a.tabCount.n
}

// rollState keeps the last count while the next song's comments load.
type rollState struct {
	n  int
	up bool
}

const rollLine = 14

func rollCount(st *rollState, countValue func() int, fg func() style.Color) {
	ui.Row().Style(style.Overflow(style.ClipY)).Children(func() {
		ui.DynamicOn(countValue, func(n int) {
			if n != st.n {
				st.up, st.n = n > st.n, n
			}
			if n <= 0 {
				return
			}
			direction := float32(1)
			if !st.up {
				direction = -1
			}
			chars := []rune(count(n))
			for i, ch := range chars {
				delay := time.Duration(len(chars)-1-i) * 30 * time.Millisecond
				animation := ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.15}, Delay: delay}
				ui.Text(string(ch)).Key(i).Style(style.FontSize(11), style.FontWeight(500), style.FontFeatures("tnum"),
					style.SingleLine(true), style.TextColor(fg), style.Enter(style.Y(direction*rollLine)), style.Exit(style.Y(-direction*rollLine)),
					ui.Animate(&ui.Transition{Animation: animation, Colors: true}))
			}
		})
	})
}

// count formats a count as people in China read it, to a tenth of a 万.
func count(n int) string {
	if n >= 1e4 && n < 1e6 {
		return fmt.Sprintf("%.1f万", float64(n)/1e4)
	}
	return plays(float64(n))
}

// commentsPane lists the hot comments and pages in the latest ones as they enter view.
// spriteTop is the cover's top edge in the pane, which the list pads its
// content by so its first heading rests level with the cover.
func (a *app) commentsPane(tr *qqmusic.Track, spriteTop func() float32) {
	cs := a.commentsFor(tr)
	type emptyState struct {
		hasRows, loading bool
		err              string
	}
	ui.DynamicOn(func() emptyState {
		a.viewRevision()
		a.commentsRevision()
		if len(cs.hot) != 0 || len(cs.latest) != 0 {
			return emptyState{hasRows: true}
		}
		return emptyState{loading: cs.loading || !cs.loaded && cs.err == "", err: cs.err}
	}, func(state emptyState) {
		switch {
		case state.hasRows:
			a.commentList(cs, spriteTop)
		case state.loading:
			ui.Column().Style(style.Grow(1), style.Dynamic(func() style.Attr {
				return style.Padding(spriteTop(), 8, 0, 0)
			}), style.Gap(2)).Children(func() {
				s := npShimmer()
				s.text(13, 1.3).Style(style.Width(56), style.Margin(0, 12, 6, 12))
				commentSkeleton(s, 6)
			})
		default:
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
				if state.err != "" {
					ui.Text(state.err).Style(style.FontSize(15), style.TextColor(white.Alpha(0.5)))
					pillButton(iconComment, "重试", white.Alpha(0.14), white).OnClick(a.commentAction(a.loadComments))
					return
				}
				ui.Icon(iconComment).Style(style.Width(40), style.Height(40), style.TextColor(white.Alpha(0.3)))
				ui.Text("还没有评论，快来抢沙发").Style(style.FontSize(17), style.FontWeight(600), style.TextColor(white.Alpha(0.45)))
			})
		}
	})
}

func (a *app) commentList(cs *commentState, spriteTop func() float32) {
	now := ui.Current().Now()
	if cs.scroll == nil {
		cs.scroll = ui.NewScrollState()
	}
	row := func(cm qqmusic.Comment) { a.commentRow(&cm, now) }
	a.npPaneEdges("comments", cs.scroll, func() ui.Element {
		view := ui.ScrollView().Key("comments").ScrollbarStyle(glassScrollbarStyle()).Style(style.Grow(1), style.Dynamic(func() style.Attr {
			return style.Padding(spriteTop(), 8, 48, 0)
		})).TrackScroll(cs.scroll)
		view.Children(func() {
			hotShown := func() bool { a.viewRevision(); a.commentsRevision(); return len(cs.hot) > 0 }
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.Show(hotShown, func() {
					commentHeading(func() string { return "精彩评论" }, func() float32 { return 0 })
					ui.For(func() []qqmusic.Comment { a.viewRevision(); a.commentsRevision(); return cs.hot }, commentKey, row)
				})
				commentHeading(func() string { a.viewRevision(); a.commentsRevision(); return "最新评论 " + count(cs.total) }, func() float32 {
					if hotShown() {
						return 18
					}
					return 0
				})
				ui.For(func() []qqmusic.Comment { a.viewRevision(); a.commentsRevision(); return cs.latest }, commentKey, row)
				ui.Show(func() bool { a.viewRevision(); a.commentsRevision(); return cs.loading }, func() { commentSkeleton(npShimmer(), 2) })
				foot := ui.Row().Key("foot").Style(style.Height(56), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Show(func() bool { a.viewRevision(); a.commentsRevision(); return cs.err != "" }, func() {
						retry := ui.ButtonBase().Key("retry").Style(style.Padding(6, 14), style.Radius(999), style.Background(white.Alpha(0.1))).Label("重试")
						retry.Children(func() {
							ui.Text("加载失败，点按重试").Style(style.FontSize(12.5), style.TextColor(white.Alpha(0.7)))
						})
						retry.OnClick(a.commentAction(a.loadComments))
					}, func() {
						ui.Show(func() bool { a.viewRevision(); a.commentsRevision(); return !cs.loading && !cs.more }, func() {
							ui.Text("没有更多评论了").Style(style.FontSize(12), style.TextColor(white.Alpha(0.35)))
						})
					})
				})
				shown := foot.InView(ui.InViewOptions{Margin: style.Pad(0, 0, 200, 0)})
				ui.Watch(shown.Get, func(in, _ bool) {
					if in && cs.more && !cs.loading && cs.err == "" {
						a.loadComments()
						a.refreshComments()
					}
				})
			})
		})
		return view
	})
}

// commentHeading is a section title; top is its top padding, 0 for the first
// heading so it rests level with the cover.
func commentHeading(title func() string, top func() float32) {
	ui.Text(title).Style(style.FontSize(13), style.FontWeight(700), style.TextColor(white.Alpha(0.55)), style.LetterSpacing(0.2),
		style.Dynamic(func() style.Attr { return style.Padding(top(), 12, 6, 12) }))
}

// commentRow is a comment: who wrote it, what, and what it replies to,
// when, from where, and how many liked it, with a thumb to like it too.
func (a *app) commentRow(cm *qqmusic.Comment, now time.Time) {
	key := commentKey(*cm)
	ui.Row().Style(style.Padding(12), style.Gap(12), style.Radius(12), style.Align(style.Start)).Children(func() {
		a.avatar(cm.User.AvatarURL, 34, white.Alpha(0.1))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(cm.User.Nickname).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(white.Alpha(0.6)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Spacer()
				a.commentLike(key, cm.Liked, cm.LikedCount, cm.RemoteID != "")
			})
			ui.Text(cm.Content).Style(style.FontSize(15), style.LineHeight(1.55), style.TextColor(white.Alpha(0.92)))
			if len(cm.BeReplied) > 0 {
				r := cm.BeReplied[0]
				ui.Box().Style(style.Padding(8, 12), style.Radius(10), style.Background(white.Alpha(0.07))).Children(func() {
					ui.RichText(func() {
						ui.Text("@"+r.User.Nickname+"：").Style(style.TextColor(white.Alpha(0.75)), style.FontWeight(600))
						ui.Text(r.Content).Style(style.TextColor(white.Alpha(0.6)))
					}).Style(style.FontSize(13), style.LineHeight(1.5), style.MaxLines(3))
				})
			}
			meta := commentTime(time.UnixMilli(cm.Time), now)
			if loc := cm.IPLocation.Location; loc != "" {
				meta += " · " + loc
			}
			ui.Text(meta).Style(style.FontSize(11.5), style.TextColor(white.Alpha(0.38)))
		})
	})
}

type commentLikeSnapshot struct {
	liked bool
	count int
}

// commentLike renders a reactive thumb-and-count pill for a comment over Now
// Playing's dark glass backdrop, staying in sync across hot and latest lists.
func (a *app) commentLike(key string, initialLiked bool, initialCount int, canLike bool) {
	c := ui.Current()
	state := ui.NewMemo(func() commentLikeSnapshot {
		a.viewRevision()
		a.commentsRevision()
		if live := a.comments.findByKey(key); live != nil {
			return commentLikeSnapshot{liked: live.Liked, count: live.LikedCount}
		}
		return commentLikeSnapshot{liked: initialLiked, count: initialCount}
	})
	liked := func() bool { return state.Get().liked }
	likedCount := func() int { return state.Get().count }
	label := func() string {
		if liked() {
			return "取消点赞"
		}
		return "点赞评论"
	}

	hover := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	scale := ui.NewAnimated(1, ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.45}})

	b := ui.ButtonBase().Key("like").FocusRing(false).Label(label).Tooltip(label).AccessSelected(liked).Disabled(!canLike)
	b.OnHover(hover.Set).OnPress(pressed.Set)

	bg := func() style.Color {
		if liked() {
			switch {
			case pressed.Get():
				return radixRed(true, 9).Alpha(0.28)
			case hover.Get() || b.FocusVisible():
				return radixRed(true, 9).Alpha(0.22)
			default:
				return radixRed(true, 9).Alpha(0.14)
			}
		}
		switch {
		case pressed.Get():
			return white.Alpha(0.14)
		case hover.Get() || b.FocusVisible():
			return white.Alpha(0.08)
		default:
			return style.Transparent
		}
	}
	iconFG := func() style.Color {
		if liked() {
			if hover.Get() || pressed.Get() || b.FocusVisible() {
				return radixRed(true, 11)
			}
			return radixRed(true, 10)
		}
		if pressed.Get() || hover.Get() || b.FocusVisible() {
			return white.Alpha(0.88)
		}
		return white.Alpha(0.50)
	}
	countFG := func() style.Color {
		if liked() {
			return radixRed(true, 11)
		}
		if pressed.Get() || hover.Get() || b.FocusVisible() {
			return white.Alpha(0.88)
		}
		return white.Alpha(0.56)
	}

	b.Style(
		style.Gap(5),
		style.MinWidth(28),
		style.MinHeight(28),
		style.Padding(5, 9),
		style.Margin(-5, -9, -5, 0),
		style.Radius(999),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.NoShrink(true),
		style.Background(bg),
		style.When(func() bool { return !c.Preferences().ReduceMotion }, style.Pressed(style.Scale(0.94))),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Pose: true}),
	)
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if liked() {
				return iconThumbFill
			}
			return iconThumb
		}).Style(
			style.Width(14),
			style.Height(14),
			style.TextColor(iconFG),
			style.Scale(scale.Get),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true}),
		)
		ui.Show(func() bool { return likedCount() > 0 }, func() {
			ui.Text(func() string { return count(likedCount()) }).Style(
				style.FontSize(12),
				style.FontWeight(500),
				style.When(liked, style.FontWeight(600)),
				style.FontFeatures("tnum"),
				style.SingleLine(true),
				style.TextColor(countFG),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true}),
			)
		})
	})
	b.OnClick(func() {
		if a.cacheMoving {
			return
		}
		if a.profile != nil && !c.Preferences().ReduceMotion {
			if state.Peek().liked {
				scale.Jump(0.86)
			} else {
				scale.Jump(0.72)
			}
			scale.Set(1)
		}
		a.toggleCommentLike(key)
	})
}

// toggleCommentLike updates a comment's praise state optimistically across hot
// and latest lists, serializing per-comment requests to QQ Music and rolling
// back on failure. Signed out, it opens the login dialog.
func (a *app) toggleCommentLike(key string) {
	if a.profile == nil {
		a.openLogin()
		return
	}
	cs := &a.comments
	cm := cs.findByKey(key)
	if cm == nil || cm.RemoteID == "" {
		return
	}
	uid, track, remoteID := a.profile.UserID, cs.track, cm.RemoteID
	next := !cm.Liked
	cs.setLikedByKey(key, next)
	a.refreshComments()

	if cs.likeOps == nil {
		cs.likeOps = map[string]*commentLikeOp{}
	}
	if op := cs.likeOps[key]; op != nil {
		op.desired = next
		return
	}
	op := &commentLikeOp{confirmed: !next, desired: next}
	cs.likeOps[key] = op
	a.sendCommentLike(uid, track, key, remoteID, op, next)
}

func (a *app) sendCommentLike(uid, track int64, key, remoteID string, op *commentLikeOp, like bool) {
	go func() {
		err := likeComment(remoteID, like)
		if err != nil {
			a.post(func() {
				a.finishCommentLike(uid, track, key, remoteID, op, like, err)
			})
			return
		}
		a.postComments(func() bool {
			return a.finishCommentLike(uid, track, key, remoteID, op, like, nil)
		})
	}()
}

func (a *app) finishCommentLike(uid, track int64, key, remoteID string, op *commentLikeOp, sentLike bool, err error) bool {
	cs := &a.comments
	if a.profile == nil || a.profile.UserID != uid || cs.track != track || cs.likeOps[key] != op {
		return false
	}
	if err != nil {
		delete(cs.likeOps, key)
		if op.desired != op.confirmed {
			cs.setLikedByKey(key, op.confirmed)
			if sentLike {
				a.toast = "点赞失败，请稍后再试"
			} else {
				a.toast = "取消点赞失败，请稍后再试"
			}
			a.refreshComments()
			return true
		}
		return false
	}
	op.confirmed = sentLike
	if op.desired != op.confirmed {
		a.sendCommentLike(uid, track, key, remoteID, op, op.desired)
		return false
	}
	delete(cs.likeOps, key)
	return false
}

// findByKey returns the first matching comment across hot and latest lists.
func (cs *commentState) findByKey(key string) *qqmusic.Comment {
	for _, list := range [][]qqmusic.Comment{cs.hot, cs.latest} {
		for i := range list {
			if commentKey(list[i]) == key {
				return &list[i]
			}
		}
	}
	return nil
}

// setLikedByKey updates a comment's liked state and count across both hot and
// latest lists whenever the comment appears in either or both.
func (cs *commentState) setLikedByKey(key string, like bool) {
	for _, list := range [][]qqmusic.Comment{cs.hot, cs.latest} {
		for i := range list {
			if cm := &list[i]; commentKey(*cm) == key && cm.Liked != like {
				cm.Liked = like
				if like {
					cm.LikedCount++
				} else {
					cm.LikedCount = max(cm.LikedCount-1, 0)
				}
			}
		}
	}
}

// avatar shows a listener's picture, round, over empty while it loads.
func (a *app) avatar(url string, size float32, empty style.Color) {
	ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true),
		style.Background(empty)).Children(func() { a.coverFill(url, int(size*3), size/2) })
}

// commentTime says when a comment was written, as NetEase does: in
// minutes or hours while recent, then by the day.
func commentTime(t, now time.Time) string {
	d := now.Sub(t)
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", int(d/time.Minute))
	case y1 == y2 && m1 == m2 && d1 == d2:
		return t.Format("15:04")
	case now.AddDate(0, 0, -1).Format("20060102") == t.Format("20060102"):
		return "昨天 " + t.Format("15:04")
	case y1 == y2:
		return fmt.Sprintf("%d月%d日", m1, d1)
	default:
		return fmt.Sprintf("%d年%d月%d日", y1, m1, d1)
	}
}
