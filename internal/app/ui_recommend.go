package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

var readSongShelves = qqmusic.RecommendedSongShelves

// The request and its old shelves share an identity until the listener changes.
type songShelfData struct {
	shelves []qqmusic.SongShelf
	loading bool
	err     string
}

func (a *app) loadSongShelves() {
	a.requestSongShelves(true)
}

func (a *app) canRefreshSongShelves() bool {
	return a.profile != nil && !a.homeCache.hydrating
}

func (a *app) requestSongShelves(manual bool) {
	if !a.canRefreshSongShelves() {
		return
	}
	st := &a.homeCache
	if manual {
		if st.fetchingShelves && st.shelfManual {
			return
		}
	} else if st.fetchingShelves || a.songShelves != nil && a.songShelves.loading {
		return
	}
	d := a.songShelves
	if d == nil {
		d = &songShelfData{}
		a.songShelves = d
	}
	if manual || len(d.shelves) == 0 {
		d.loading, d.err = true, ""
	}
	st.shelvesSeq++
	seq := st.shelvesSeq
	st.fetchingShelves, st.shelfManual = true, manual
	gen, uid, at := a.homeGen, a.homeUID(), time.Now()
	fetch := readSongShelves
	go func() {
		shelves, err := fetch()
		a.post(func() { a.songShelvesFinished(gen, uid, seq, at, manual, d, shelves, err) })
	}()
	a.settleHome()
}

func (a *app) songShelvesFinished(gen int, uid int64, seq int, at time.Time, manual bool, d *songShelfData, shelves []qqmusic.SongShelf, err error) {
	if !a.homeAnswerValid(gen, uid) || a.songShelves != d || seq != a.homeCache.shelvesSeq {
		return
	}
	st := &a.homeCache
	st.fetchingShelves, st.shelfManual = false, false
	d.loading = false
	if err != nil {
		if manual || len(d.shelves) == 0 {
			d.err = "歌曲推荐加载失败"
		}
		a.settleHome()
		return
	}
	if len(shelves) == 0 {
		if len(d.shelves) == 0 {
			d.shelves, d.err = nil, ""
		}
		a.settleHome()
		return
	}
	if len(d.shelves) > 0 && !manual {
		st.pendingShelves = slices.Clone(shelves)
		st.hasPendingShelves = true
	} else {
		d.shelves = shelves
		st.hasPendingShelves, st.pendingShelves = false, nil
		a.shelfPagers = nil
	}
	st.shelvesAt = at
	d.err = ""
	a.persistHome()
	a.settleHome()
	if dailyRenewed(at, time.Now()) {
		a.refreshHomeNeeds()
	}
}

// Account changes discard personal snapshots, including those in history.
func (a *app) clearSongShelves() {
	a.songShelves = nil
	a.shelfPagers = nil
	if a.route.page == pageSongShelf {
		a.route = route{page: pageHome}
		a.history = nil
	}
	isShelf := func(r route) bool { return r.page == pageSongShelf }
	a.history = slices.DeleteFunc(a.history, isShelf)
	a.prunePageStates()
}

func songShelfColumns(w float32) int {
	return min(3, max(1, int((w-sidebarWidth-2*pagePad+16)/240)))
}

func (a *app) shelfAction(icon *ui.SVG, label string) ui.Element {
	highlight := style.Of(style.Background(a.pal.hover), style.TextColor(a.pal.text))
	b := ui.ButtonBase().Style(style.Height(32), style.Padding(0, 8), style.Gap(5), style.Radius(6), style.Align(style.Center),
		style.TextColor(a.pal.muted), style.Hover(highlight), style.FocusVisible(highlight)).Label(label)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.Width(14), style.Height(14))
		}
		ui.Text(label).Style(style.FontSize(12), style.SingleLine(true))
	})
	return b
}

func (a *app) songShelfSection(start, end int, allowHover func() bool) {
	if a.homeProfile() == nil {
		if start != 0 || a.accountRestore.boot {
			return
		}
		ui.Row().Style(style.Margin(28, 0, 0, 0), style.Align(style.Center)).Children(func() {
			ui.Text("歌曲推荐").Style(style.FontSize(19), style.FontWeight(700), style.Grow(1))
			a.shelfAction(iconUser, "登录查看推荐").OnClick(a.openLogin)
		})
		return
	}
	d := a.songShelves
	if d == nil {
		return
	}
	if len(d.shelves) == 0 && d.loading {
		if start == 0 {
			a.songShelfSkeleton(a.pageShimmer())
		}
		return
	}
	for i := start; i < min(end, len(d.shelves)); i++ {
		shelf := &d.shelves[i]
		if len(shelf.Tracks) == 0 {
			continue
		}
		a.songShelf(shelf, allowHover)
	}
	if start == 0 && (d.err != "" || len(d.shelves) == 0) {
		if a.profile == nil {
			return
		}
		ui.Row().Key("status").Style(style.Margin(24, 0, 0, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
			message := d.err
			if message == "" {
				message = "暂无歌曲推荐"
			}
			ui.Text(message).Style(style.FontSize(12), style.TextColor(a.pal.muted))
			a.shelfAction(iconReload, "重试").Label("重试歌曲推荐").Disabled(d.loading).OnClick(a.action(a.loadSongShelves))
		})
	}
}

func (a *app) songShelf(shelf *qqmusic.SongShelf, allowHover func() bool) {
	c := ui.Current()
	ui.DynamicOn(func() int {
		return songShelfColumns(c.Size().Get().Width)
	}, func(columns int) {
		a.songShelfGrid(shelf, columns, allowHover)
	})
}

func (a *app) songShelfGrid(shelf *qqmusic.SongShelf, columns int, allowHover func() bool) {
	c := ui.Current()
	if a.shelfPagers == nil {
		a.shelfPagers = map[*qqmusic.SongShelf]*songShelfPager{}
	}
	pager := a.shelfPagers[shelf]
	if pager == nil {
		pager = &songShelfPager{}
		a.shelfPagers[shelf] = pager
	}
	pager.layout(len(shelf.Tracks), columns*2)
	page := ui.NewSignal(pager.page)
	start := func() int {
		page.Get()
		return pager.start()
	}
	section := ui.Column().Style(style.Margin(28, 0, 0, 0), style.Gap(10))
	section.OnScroll(func(ev ui.ScrollEvent) bool {
		used := pager.scroll(ev, c.Now())
		page.Set(pager.page)
		return used
	})
	move := func(direction int, keyboard bool) {
		if !pager.move(direction) {
			return
		}
		at := pager.page
		page.Set(at)
		if keyboard || at == 0 || at == pager.pages()-1 {
			next := pager.previous
			if at == 0 || direction > 0 && at < pager.pages()-1 {
				next = pager.next
			}
			c.Post(func() { next.Focus() })
		}
	}
	if pager.pages() > 1 {
		section.OnShortcut(0, ui.KeyLeft, func() { move(-1, true) }).
			OnShortcut(0, ui.KeyRight, func() { move(1, true) })
	}
	section.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			songShelfTitle(shelf.Title).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3),
				style.MaxLines(2), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			if pager.pages() > 1 {
				a.shelfPageButton(iconBack, "上一组歌曲："+shelf.Title, "上一组", func() bool { return page.Get() == 0 }).
					Ref(&pager.previous).OnClick(func() { move(-1, false) })
				a.shelfPageButton(iconForward, "下一组歌曲："+shelf.Title, "下一组", func() bool { return page.Get() == pager.pages()-1 }).
					Ref(&pager.next).OnClick(func() { move(1, false) })
			}
		})
		ui.Box().Key("viewport").Style(style.Overflow(style.Clip)).Children(func() {
			at := ui.AnimateTo(func() float32 { return float32(start()) }, ui.Animation{Duration: 200 * time.Millisecond})
			lag := func() float32 { return min(1, max(-1, (float32(start())-at.Get())/float32(pager.size))) }
			ui.Box().Key("songs").Style(style.Columns(style.Repeat(columns, style.Fr(1))), style.GapX(16), style.GapY(4),
				style.X(func() float32 { return lag() * 20 }), ui.LiveOpacity(func() float32 {
					v := lag()
					return 1 - 0.22*max(v, -v)
				})).Children(func() {
				ui.DynamicOn(start, func(first int) {
					for i := first; i < min(first+pager.size, len(shelf.Tracks)); i++ {
						a.songShelfRow(shelf, i, func() bool { return allowHover() && lag() == 0 })
					}
				})
			})
		})
	})
}

func (a *app) shelfPageButton(icon *ui.SVG, label, tooltip string, disabled func() bool) ui.Element {
	p := a.pal
	highlight := style.Background(p.hover)
	b := ui.ButtonBase().Style(style.Width(32), style.Height(32), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(999), style.TextColor(p.muted), style.Disabled(style.TextColor(radixSage(p.dark, 8))),
		style.Hover(highlight), style.FocusVisible(highlight), style.Pressed(style.Scale(0.9)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true, Pose: true})).
		Label(label).Tooltip(tooltip).Disabled(disabled)
	b.Children(func() { ui.Icon(icon).Style(style.Width(16), style.Height(16)) })
	return b
}

var shelfCornerQuotes = strings.NewReplacer("「", "", "」", "", "｢", "", "｣", "")

// Official shelf titles wrap seed names in corner quotes, which make the
// headings noisy. Keep the original title in the model and accessibility label.
func songShelfTitle(title string) ui.Element {
	return ui.Text(shelfTitleWithoutQuotes(title)).Label(title)
}

func shelfTitleWithoutQuotes(title string) string {
	return shelfCornerQuotes.Replace(title)
}

func (a *app) shelfHasPlayable(shelf *qqmusic.SongShelf) bool {
	return a.firstPlayable(shelf.Tracks) >= 0
}

func (a *app) playSongShelf(shelf *qqmusic.SongShelf) {
	if !a.shelfHasPlayable(shelf) {
		return
	}
	if a.pl.Shuffle() {
		a.pl.ToggleShuffle()
	}
	a.pl.PlayQueue(shelf.Tracks, 0)
}

func (a *app) playShelfSong(shelf *qqmusic.SongShelf, i int) {
	tr := &shelf.Tracks[i]
	if !a.canPlay(tr) {
		return
	}
	if cur := a.pl.Current(); cur != nil && cur.ID == tr.ID {
		a.pl.TogglePlay()
		return
	}
	a.pl.PlayQueue(shelf.Tracks, i)
}

// Keep each home row mounted when the current song changes.
func (a *app) homeTrackCurrent(tr *qqmusic.Track) *ui.Memo[bool] {
	return ui.NewMemo(func() bool {
		a.viewRevision()
		cur := a.pl.Current()
		return cur != nil && cur.ID == tr.ID
	})
}

func (a *app) songShelfRow(shelf *qqmusic.SongShelf, i int, allowHover func() bool) {
	p := a.pal
	tr := &shelf.Tracks[i]
	current := a.homeTrackCurrent(tr)
	playing := func() bool {
		if !current.Get() {
			return false
		}
		a.viewRevision()
		return a.pl.Playing()
	}
	row := ui.Row().Style(style.Height(76), style.Padding(6), style.Gap(3), style.Radius(8), style.Align(style.Center)).ContextMenu(a.songItems(tr, 0))
	hovered := (*hoverGlideTarget)(nil).background(row, p, current.Get, allowHover)
	row.Children(func() {
		playTrack := func() { a.playShelfSong(shelf, i) }
		b := ui.ButtonBase().Key("song").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Label(tr.Name).
			Disabled(!a.canPlay(tr))
		a.bindTrackPlay(b, nil, playTrack)
		revealed := rowHoverReveal(b, hovered)
		if !a.canPlay(tr) {
			b.Style(ui.LiveOpacity(0.42))
		}
		b.Children(func() {
			coverSlot := ui.Box().Style(style.Width(48), style.Height(48)).Style(style.Radius(6))
			if a.canPlay(tr) {
				coverSlot.OnClick(playTrack)
			}
			overlayAlpha := ui.AnimateTo(func() float32 {
				return b2f(current.Get() || (revealed() && a.canPlay(tr)))
			}, ui.Animation{Duration: rowHoverFadeDuration})
			coverSlot.Children(func() {
				a.coverFill(tr.Album.PicURL, 120, 6)
				ui.Box().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(radixBlack(5)), ui.LiveOpacity(overlayAlpha)).PassThrough(true).Children(func() {
					ui.DynamicOn(playing, func(on bool) {
						if on {
							a.nowPlayingBars(radixPaper)
						} else {
							ui.Icon(iconPlay).Style(style.Width(15), style.Height(15)).Style(style.TextColor(radixPaper))
						}
					})
				})
			})
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				name := func() style.Color {
					if current.Get() {
						return radixGreen(p.dark, 11)
					}
					return p.text
				}
				mediumMusicText(tr.Name).Style(style.FontSize(13.5), style.TextColor(name), style.SingleLine(true))
				musicText(tr.ArtistNames()).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
		a.rowLikeButton(tr, 14, p.muted, revealed)
	})
}

func (a *app) songShelfPage() {
	shelf := a.route.shelf
	if shelf == nil || a.homeProfile() == nil {
		a.centered("暂无歌曲推荐", nil)
		return
	}
	a.trackRows(shelf.Tracks, true, func() {
		ui.Column().Style(style.Padding(0, 12, 26, 12), style.Gap(8)).Children(func() {
			songShelfTitle(shelf.Title).Style(style.FontSize(28), style.FontWeight(700), style.LetterSpacing(-0.6), style.MaxLines(3), style.LineHeight(1.25))
			ui.Textf("%d 首歌曲", len(shelf.Tracks)).Style(style.FontSize(13), style.TextColor(a.pal.muted))
			ui.Row().Style(style.Gap(10), style.Margin(8, 0, 0, 0), style.Align(style.Center)).Children(func() {
				pillButton(iconPlay, "播放全部", a.pal.accent, a.pal.onAccent).
					Label("播放全部：" + shelf.Title).Disabled(!a.shelfHasPlayable(shelf)).
					OnClick(func() { a.playSongShelf(shelf) })
				if !a.mobile {
					a.batchSelectButton(shelf.Tracks)
				}
			})
		})
	})
}

func (a *app) songShelfSkeleton(s shimmer) {
	columns := songShelfColumns(ui.Current().Size().Peek().Width)
	ui.Column().Style(style.Margin(28, 0, 0, 0), style.Gap(10)).Children(func() {
		s.text(19, 1.4).Style(style.Width(style.Percent(40)))
		ui.Box().Style(style.Columns(style.Repeat(columns, style.Fr(1))), style.GapX(16), style.GapY(4)).Children(func() {
			for i := range columns * 2 {
				ui.Row().Key(i).Style(style.Height(76), style.Padding(6), style.Gap(10), style.Align(style.Center)).Children(func() {
					s.bone(6).Style(style.Width(48), style.Height(48))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
						s.text(13.5, 1.3).Style(style.Width(style.Percent(boneWidth(i))))
						s.text(12, 1.3).Style(style.Width(style.Percent(45)))
					})
				})
			}
		})
	})
}
