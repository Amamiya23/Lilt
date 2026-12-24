package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

func (a *app) mobileQueue() {
	pl := a.pl
	count := ui.NewMemo(func() int {
		a.viewRevision()
		order, at := pl.PlayOrder()
		return len(order) - at - 1
	})
	ui.Row().Style(s.Align(s.Center), s.Height(56), s.Gap(8)).Children(func() {
		ui.Text("接下来播放").Style(s.FontSize(19), s.FontWeight(700))
		ui.Text(func() string {
			if n := count.Get(); n > 0 {
				return strconv.Itoa(n)
			}
			return ""
		}).Style(s.Grow(1), s.FontSize(13), s.FontFeatures("tnum"), s.TextColor(white.Alpha(.62)))
		modeButton := func(label string, icon func() *ui.SVG, active func() bool, action func()) {
			b := ui.ButtonBase().Label(label).Style(
				s.Align(s.Center), s.Justify(s.Center), s.Width(46), s.Height(46), s.Radius(23),
				s.Background(s.Transparent), s.Pressed(s.Background(white.Alpha(.12)), s.Scale(.94)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).OnClick(a.action(action))
			b.Children(func() {
				ui.Icon(icon).Style(s.TextColor(white), s.Width(20), s.Height(20))
			})
			fade := ui.AnimateTo(func() float32 { a.viewRevision(); return b2f(active()) }, ui.Animation{Duration: 160 * time.Millisecond, NonMotion: true})
			ui.Effect(func() { fade.Get(); b.Repaint() })
			b.DrawOver(func(p *ui.Painter, r ui.Rect) {
				shown := fade.Peek()
				if shown <= 0.01 {
					return
				}
				rad := 2 * (.5 + .5*shown)
				cx := r.X + r.W/2
				cy := r.Y + r.H - 8.5
				p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, white.Alpha(shown), rad)
			})
		}
		modeButton("随机播放", func() *ui.SVG { return iconShuffle }, pl.Shuffle, pl.ToggleShuffle)
		modeButton("循环", func() *ui.SVG {
			a.viewRevision()
			if pl.Repeat() == player.RepeatOne {
				return iconRepeat1
			}
			return iconRepeat
		}, func() bool { return pl.Repeat() != player.RepeatOff }, pl.CycleRepeat)
	})
	area := ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip))
	mobileEdgeFadeMask(area, queueFadeTop, queueFadeBottom)
	area.Children(func() {
		ui.Show(func() bool { return count.Get() == 0 }, func() {
			ui.Text("暂无待播歌曲").Style(s.TextColor(white.Alpha(.68)), s.FontSize(15))
		})
		a.pendingList(area)
	})
}

const (
	queueRowHeight  = 65
	queueGripWidth  = 52
	queueReveal     = 78
	queueFadeTop    = 28
	queueFadeBottom = 60
)

type queueMove struct{ from, to int }

func (m queueMove) before() int {
	if m.from < m.to {
		return m.to + 1
	}
	return m.to
}

type pendingKey struct {
	id         int64
	occurrence int
}

type pendingRows struct {
	keys []pendingKey
	rows map[pendingKey]playingQueueRow
}

type pendingRevision struct {
	version uint64
	at      int
}

func pendingState(p *player.Player) pendingRevision {
	_, at := p.PlayOrder()
	return pendingRevision{p.QueueVersion(), at}
}

func (a *app) pendingList(area ui.Element) {
	pl, c := a.pl, ui.Current()
	version := ui.NewMemo(func() pendingRevision { a.viewRevision(); return pendingState(pl) })
	preview := ui.NewSignal(queueMove{-1, -1})
	// Removing a song copies the queue, changing every track pointer. Keep
	// the virtual rows keyed by occurrence so the surviving rows can glide.
	base := ui.NewMemo(func() *pendingRows {
		version.Get()
		order, at := pl.PlayOrder()
		queue := pl.Queue()
		seen := make(map[int64]int)
		data := &pendingRows{make([]pendingKey, 0, len(order)-at-1), make(map[pendingKey]playingQueueRow)}
		for _, i := range order[at+1:] {
			tr := &queue[i]
			seen[tr.ID]++
			key := pendingKey{tr.ID, seen[tr.ID]}
			data.keys = append(data.keys, key)
			data.rows[key] = playingQueueRow{i, tr}
		}
		return data
	})
	items := func() []pendingKey {
		keys := base.Get().keys
		m := preview.Get()
		if m.from < 0 || m.from >= len(keys) || m.to >= len(keys) || m.from == m.to {
			return keys
		}
		out := slices.Clone(keys)
		if m.from < m.to {
			copy(out[m.from:m.to], keys[m.from+1:m.to+1])
		} else {
			copy(out[m.to+1:m.from+1], keys[m.to:m.from])
		}
		out[m.to] = keys[m.from]
		return out
	}
	open := ui.NewSignal(-1)
	lifted := ui.NewSignal[*qqmusic.Track](nil)
	scroll := ui.NewScrollState()
	ui.Watch(scroll.Y, func(_, _ float32) { open.Set(-1) })
	// Commit synchronously. Only the departing image outlives the old row,
	// so recycling, a second removal or closing the pane can't retarget it.
	type departure struct {
		tr          *qqmusic.Track
		y, distance float32
		revision    pendingRevision
	}
	leaving := ui.NewSignal[*departure](nil)
	exit := ui.NewAnimated(0, ui.Animation{Duration: 165 * time.Millisecond})
	remove := func(e playingQueueRow, y, distance float32) {
		if a.cacheMoving || version.Peek() != pendingState(pl) {
			return
		}
		undo := pl.RemoveUpcoming(e.index)
		if undo == nil {
			return
		}
		open.Set(-1)
		if !c.Preferences().ReduceMotion {
			leaving.Set(&departure{e.track, y - area.Bounds().Y, distance, pendingState(pl)})
			exit.Jump(0)
			exit.Set(1)
		}
		a.refreshView()
		c.ToastAction("已移除「"+e.track.Name+"」", "撤销", a.action(undo))
	}
	ui.Watch(func() bool { return leaving.Get() != nil && exit.Settled() }, func(done, _ bool) {
		if done {
			leaving.Set(nil)
		}
	})
	list := ui.List(items, func(key pendingKey) pendingKey { return key }, func(key pendingKey, _ ui.ListRow) {
		ui.DynamicOn(func() playingQueueRow { return base.Get().rows[key] }, func(e playingQueueRow) {
			if e.track != nil {
				a.pendingRow(e, open, lifted, remove)
			}
		})
	}).RowHeight(queueRowHeight).KeepOffset(true).MoveAnimation(playerSpring)
	list.Element.Style(fullPlaybackLayer()).Scrollbars(false).TrackScroll(scroll)
	ui.DynamicOn(leaving.Get, func(d *departure) {
		if d == nil {
			return
		}
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(d.y), s.Height(queueRowHeight), s.Overflow(s.Clip), ui.LiveOpacity(func() float32 { return 1 - exit.Get() })).Children(func() {
			distance := func() float32 { return lerp(d.distance, area.Size().Get().Width, exit.Get()) }
			queueTrash(d.tr, distance, func() bool { return true }, nil)
			a.queueContent(d.tr, distance, nil)
		})
	})
	ui.Watch(version.Get, func(v, _ pendingRevision) {
		open.Set(-1)
		if d := leaving.Peek(); d != nil && d.revision != v {
			exit.Stop()
			leaving.Set(nil)
		}
	})
	a.queueReorder(area, list.ScrollBy, scroll, version, open, lifted, preview)
}

// The body and grip share one transform, including on the lift and exit copies.
func (a *app) queueContent(tr *qqmusic.Track, distance func() float32, bind func(ui.Element)) {
	ui.Row().Style(fullPlaybackLayer(), s.Align(s.Center), ui.LivePose(func() s.Transform { return s.Transform{X: -distance()} })).Children(func() {
		body := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Gap(12))
		if tr.PaidPlay || !tr.Playable() {
			body.Style(ui.LiveOpacity(a.queueTrackOpacity(tr)))
		}
		if bind != nil {
			bind(body)
		}
		body.Children(func() { a.cover(tr.Album.PicURL, 96, 48, 8); mobileTrackText(tr, 16) })
		grip := ui.Box().Style(s.Width(queueGripWidth), s.Height(queueRowHeight), s.Align(s.Center), s.Justify(s.Center))
		if bind != nil {
			grip.Label("调整顺序 " + tr.Name)
		}
		grip.Children(func() { ui.Icon(queueGrip).Style(s.Width(22), s.Height(22), s.TextColor(white.Alpha(.65))) })
	})
}

func queueTrash(tr *qqmusic.Track, distance func() float32, armed func() bool, remove func()) {
	c := ui.Current()
	// Grow the actual hit target into the revealed space. The icon travels
	// toward its leading edge as the destructive action takes over.
	width := func() float32 { return max(0, distance()-10) }
	var button ui.Element
	if remove != nil {
		button = ui.ButtonBase().Label("移除 " + tr.Name).OnClick(remove)
	} else {
		button = ui.Box()
	}
	button.Style(s.Position(s.Absolute), s.Right(0), s.Top(6), s.Height(queueRowHeight-12), s.Width(width),
		s.Radius(15), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center),
		s.Background(radixRed(false, 9)), s.When(armed, s.Background(radixRed(false, 10))),
		ui.Animate(&ui.Transition{Animation: playerSpring, Colors: true})).Children(func() {
		ui.Icon(iconTrash).Style(s.Width(23), s.Height(23), s.TextColor(white), ui.LivePose(func() s.Transform {
			return s.Transform{X: -max(0, width()-(queueReveal-10)) * .32}
		}), s.When(func() bool { return armed() && !c.Preferences().ReduceMotion }, s.Scale(1.12)), ui.Animate(&ui.Transition{Animation: playerSpring, Pose: true}))
	})
}

func (a *app) pendingRow(e playingQueueRow, open *ui.Signal[int], lifted *ui.Signal[*qqmusic.Track], remove func(playingQueueRow, float32, float32)) {
	c, pl := ui.Current(), a.pl
	i, tr := e.index, e.track
	valid := func() bool { q := pl.Queue(); return i < len(q) && &q[i] == tr }
	row := ui.Box().Label(tr.Name).Style(s.Height(queueRowHeight), s.Overflow(s.Clip), s.When(func() bool { return lifted.Get() == tr }, s.Opacity(0)))
	row.OnPressOutside(func() {
		if open.Peek() == i {
			open.Set(-1)
		}
	})
	row.Children(func() {
		offset := ui.NewAnimated(0, playerSpring)
		armed := ui.NewSignal(false)
		target := func() float32 { return queueReveal * b2f(open.Get() == i) }
		ui.Watch(target, func(x, _ float32) { offset.Set(x) })
		commit := func() {
			if valid() {
				remove(e, row.Bounds().Y, offset.Peek())
			}
		}
		ui.Show(func() bool { return offset.Get() > 10 }, func() { queueTrash(tr, offset.Get, armed.Get, commit) })
		a.queueContent(tr, offset.Get, func(body ui.Element) {
			var start ui.Point
			var from float32
			var swiping, dismiss bool
			var revision pendingRevision
			var lastMove time.Time
			body.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					start, from, swiping, dismiss = ev.Window, offset.Peek(), false, open.Peek() != -1
					armed.Set(false)
					revision = pendingState(pl)
					if open.Peek() != i {
						open.Set(-1)
					}
					offset.Jump(from)
				case ui.PointerMove:
					dx, dy := start.X-ev.Window.X, start.Y-ev.Window.Y
					if !swiping && (abs32(dx) < 10 || abs32(dx) <= 2*abs32(dy)) {
						return
					}
					if revision != pendingState(pl) {
						return
					}
					swiping = true
					w := row.Bounds().W
					d := max(0, min(w, from+dx))
					offset.Jump(d)
					lastMove = c.Now()
					armed.Set(d >= w*.47-14*b2f(armed.Peek()))
				case ui.PointerRelease:
					if !swiping || revision != pendingState(pl) {
						armed.Set(false)
						offset.Stop()
						offset.Set(target())
						return
					}
					d, v := offset.Peek(), float32(0)
					if c.Now().Sub(lastMove) < 80*time.Millisecond {
						v = offset.Velocity()
					}
					if armed.Peek() || d >= 110 && v > 1450 {
						commit()
						return
					}
					if (d >= 36 && v > -450) || (d >= 16 && v > 360) {
						open.Set(i)
					} else {
						open.Set(-1)
					}
					offset.Stop()
					offset.Set(target())
				case ui.PointerCancel:
					armed.Set(false)
					open.Set(-1)
					offset.Stop()
					offset.Set(0)
				}
			}).OnLongPress(func() {
				open.Set(-1)
				if !swiping && valid() {
					a.mobileSongMenu(tr)
				}
			}).OnClick(func() {
				if swiping {
					return
				}
				if dismiss || open.Peek() != -1 {
					open.Set(-1)
					return
				}
				if a.canPlay(tr) && valid() {
					pl.Jump(i)
				}
			})
		})
	})
}

// Capture on a fixed sibling of the list: edge scrolling can recycle even
// the row where the finger went down without losing the pointer stream.
func (a *app) queueReorder(area ui.Element, scrollBy func(float32) bool, scroll *ui.ScrollState, version *ui.Memo[pendingRevision], open *ui.Signal[int], lifted *ui.Signal[*qqmusic.Track], preview *ui.Signal[queueMove]) {
	c, pl := ui.Current(), a.pl
	var revision pendingRevision
	var start ui.Point
	var from int
	var top, finger float32
	var dragging bool
	y := ui.NewSignal(float32(0))
	lift := ui.NewAnimated(0, playerSpring)
	settle := ui.NewAnimated(0, playerSpring)
	slot := ui.NewSignal(-1)
	update := func() {
		order, at := pl.PlayOrder()
		to := min(len(order)-at-2, max(0, int((y.Peek()+queueRowHeight/2.0+scroll.Y())/queueRowHeight)))
		if to >= 0 {
			preview.Set(queueMove{from, to})
		}
	}
	speed := func() float32 {
		h := area.Bounds().H
		down, up := clamp01((finger-h+64)/64), clamp01((64-finger)/64)
		return (down*down - up*up) * 780
	}
	edge := ui.OnFrame(func(f ui.Frame) bool {
		if !dragging || pendingState(pl) != revision {
			return false
		}
		v := speed()
		if v == 0 || !scrollBy(v*float32(min(f.Delta, 50*time.Millisecond).Seconds())) {
			return false
		}
		update()
		return true
	})
	edge.Stop()
	ui.OnCleanup(edge.Stop)
	ui.Watch(scroll.Y, func(_, _ float32) {
		if dragging && preview.Peek().from >= 0 && revision == pendingState(pl) {
			update()
		}
	})
	reset := func() {
		edge.Stop()
		dragging = false
		preview.Set(queueMove{-1, -1})
		lifted.Set(nil)
		slot.Set(-1)
		lift.Jump(0)
		settle.Jump(0)
	}
	ui.Watch(version.Get, func(v, _ pendingRevision) {
		if v != revision {
			reset()
		}
	})
	ui.Watch(func() bool { return slot.Get() >= 0 && settle.Settled() && lift.Settled() }, func(done, _ bool) {
		if done {
			reset()
		}
	})
	rowAt := func(localY float32) (int, int) {
		order, at := pl.PlayOrder()
		k := int((localY + scroll.Y()) / queueRowHeight)
		if k < 0 || k+at+1 >= len(order) {
			return -1, -1
		}
		return k, order[k+at+1]
	}
	ui.Box().Style(fullPlaybackLayer()).HitTest(func(x, y float32, r ui.Rect) bool {
		_, i := rowAt(y - r.Y)
		if i < 0 {
			return false
		}
		right := r.X + r.W
		if open.Peek() == i {
			right -= queueReveal
		}
		return x >= right-queueGripWidth && x <= right
	}).OnPointer(func(ev ui.PointerEvent) {
		bounds := area.Bounds()
		switch ev.Kind {
		case ui.PointerPress:
			reset()
			open.Set(-1)
			if a.cacheMoving {
				return
			}
			start = ev.Window
			var index int
			from, index = rowAt(start.Y - bounds.Y)
			if index < 0 {
				return
			}
			dragging = true
			revision = pendingState(pl)
			top = float32(from)*queueRowHeight - scroll.Y()
			y.Set(top)
			lifted.Set(&pl.Queue()[index])
			lift.Set(1)
		case ui.PointerMove:
			if !dragging || revision != pendingState(pl) {
				return
			}
			dy := ev.Window.Y - start.Y
			if preview.Peek().from < 0 && (abs32(dy) < 4 || abs32(dy) < abs32(ev.Window.X-start.X)) {
				return
			}
			finger = ev.Window.Y - bounds.Y
			order, at := pl.PlayOrder()
			maxY := max(0, min(bounds.H, float32(len(order)-at-1)*queueRowHeight-scroll.Y())-queueRowHeight)
			y.Set(max(0, min(maxY, top+dy)))
			update()
			if speed() != 0 {
				edge.Start()
			} else {
				edge.Stop()
			}
		case ui.PointerRelease:
			if !dragging || revision != pendingState(pl) {
				reset()
				return
			}
			edge.Stop()
			dragging = false
			m := preview.Peek()
			if m.from < 0 {
				m = queueMove{from, from}
			}
			if m.from != m.to {
				pl.MoveUpcoming(revision.at+1+m.from, revision.at+1+m.before())
				revision = pendingState(pl)
				a.refreshView()
			}
			preview.Set(queueMove{-1, -1})
			slot.Set(m.to)
			settle.Set(1)
			lift.Set(0)
		case ui.PointerCancel:
			reset()
		}
	})
	ui.DynamicOn(lifted.Get, func(tr *qqmusic.Track) {
		if tr == nil {
			return
		}
		pose := func() s.Transform {
			pos := y.Get()
			if to := slot.Get(); to >= 0 {
				pos = lerp(pos, float32(to)*queueRowHeight-scroll.Y(), settle.Get())
			}
			scale := float32(1)
			if !c.Preferences().ReduceMotion {
				scale += .03 * lift.Get()
			}
			return s.Transform{Y: pos, Scale: scale}
		}
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(queueRowHeight), ui.LivePose(pose)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(2), s.Bottom(2), s.Left(6), s.Right(6),
				s.Radius(17), s.Background(radixInk.Alpha(.38)), s.Shadow(s.BoxShadow{Y: 5, Blur: 16, Color: radixInk.Alpha(.28)}),
				ui.LiveOpacity(func() float32 { return clamp01(lift.Get()) })).Material(glass.Blur{Radius: 16}).Children(func() {
				ui.Box().Style(fullPlaybackLayer(), s.Radius(17), s.Background(white.Alpha(.11)), s.BorderWidth(1), s.BorderColor(white.Alpha(.16)))
			})
			inset := func() float32 { return 12 * lift.Get() }
			ui.Box().Style(fullPlaybackLayer(), s.Left(inset), s.Right(inset)).Children(func() {
				a.queueContent(tr, func() float32 { return 0 }, nil)
			})
		})
	})
}
