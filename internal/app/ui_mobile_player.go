package app

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"lilt/internal/qqmusic"
)

var playerSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond}}

const mobileBackdropFade = 600 * time.Millisecond

const (
	mobileLyricsTopPad = 56
)

type lyricRowMetrics struct {
	padding, gap float32
}

func mobileLyricsStyle(hasTranslation bool) linesStyle {
	if hasTranslation {
		return linesStyle{size: 23.5, translationSize: 14, weight: 800, lineHeight: 1.22}
	}
	return linesStyle{size: 25, translationSize: 14, weight: 800, lineHeight: 1.24}
}

func mobileLyricRowMetrics(hasTranslation bool) lyricRowMetrics {
	if hasTranslation {
		return lyricRowMetrics{padding: 5, gap: 2}
	}
	return lyricRowMetrics{padding: 6, gap: 2}
}

// mobileLyricLineOpacity keeps the active lyric bright and lets surrounding
// lines recede smoothly with distance instead of flattening behind a floor.
func mobileLyricLineOpacity(i, cur int) float32 {
	if cur < 0 {
		return 0.32
	}
	d := i - cur
	switch {
	case d == 0:
		return 1
	case d == 1:
		return 0.38
	case d == 2:
		return 0.27
	case d == 3:
		return 0.19
	case d > 3:
		return 0.14
	case d == -1:
		return 0.22
	case d == -2:
		return 0.15
	default:
		return 0.11
	}
}

func (a *app) mobileLyricsAppearance(hasTranslation bool, lang, font string) linesStyle {
	st := mobileLyricsStyle(hasTranslation)
	st.font = a.originalLyricsFont(lang, font)
	st.translationFont = font
	st.lang = lang
	return st
}

func (a *app) mobileLyricScrollPadding(topPad, height float32) s.Attr {
	return s.Padding(topPad, 0, height*.64, 0)
}

func (a *app) mobileLyricRowStyle(hasTranslation bool) s.Attr {
	metrics := mobileLyricRowMetrics(hasTranslation)
	return s.Of(s.Padding(metrics.padding, 0), s.Gap(metrics.gap))
}

const mobileBackdropSource = `package main

var Top vec4
var Foot vec4
var Shade vec4
var Cover vec4
var Base vec3
var Alpha float
` + backdropDither + backdropGrain + `

func Fragment(dst vec4, pos vec2) vec4 {
	uv := pos / rectSize()
	c := mix(Top.rgb, Foot.rgb, uv.y)
	size := image0Size()
	if size.x > 0 {
		at := (pos - Cover.xy) / Cover.zw * size
		body := image0Sample(at).rgb
		wide := image0Sample((uv * 0.9 + vec2(0.05)) * size).rgb
		cover := clamp(mix(body, wide, 0.18), vec3(0), vec3(1))
		luma := dot(cover, vec3(0.2126, 0.7152, 0.0722))
		tone := 0.44 * luma * (1.45 - 0.45*luma)
		c = Base + vec3(tone) + 0.38*(cover - vec3(luma))
	}
	c = mix(c, Shade.rgb, Shade.a * smoothstep(0.62, 1.0, uv.y))
	c = mix(c, Shade.rgb, 0.06 * smoothstep(0.25, 0.75, length(uv - vec2(0.5))))
	pixel := floor(dst.xy)
	n := dither(pixel) + 2.0*grain(pixel)
	color := clamp(c + vec3(n / 255.0), vec3(0), vec3(1))
	return vec4(color * Alpha, Alpha)
}
`

var mobileBackdropShader = sync.OnceValue(func() *shader.Shader { return shader.MustCompile(mobileBackdropSource) })

func drawMobileBackdropLayer(p *ui.Painter, r ui.Rect, art *artwork, tint s.Color, alpha float32) {
	if alpha <= 0 {
		return
	}
	top, foot := backdropColors(tint)
	var blurred *ui.Bitmap
	var cover ui.Rect
	if art != nil && art.backdrop != nil {
		blurred = art.backdrop
		w, h := blurred.Size()
		cover = coverRect(r, float32(w), float32(h))
	}
	mobileBackdropShader().Draw(p, r, shader.Options{
		Uniforms: map[string]any{
			"Top": top, "Foot": foot, "Shade": radixInk.Alpha(0.22), "Base": radixGray(true, 2),
			"Cover": [4]float32{cover.X - r.X, cover.Y - r.Y, cover.W, cover.H}, "Alpha": alpha,
		},
		Images: [4]*ui.Bitmap{blurred},
	})
}

type mobileBackdropLayer struct {
	art  *artwork
	tint s.Color
	w    float32
}

type mobileBackdropCue struct {
	track *qqmusic.Track
	art   *artwork
	tint  s.Color
}

const maxMobileBackdropLayers = 4

type mobileBackdropState struct {
	a      *app
	c      *ui.Context
	el     ui.Element
	fade   *ui.Animated
	base   []mobileBackdropLayer
	target *mobileBackdropLayer
	shown  bool
	flowDrift
	uniforms map[string]any
}

// mobileBackdrop crossfades the blurred artwork beneath the mobile player while
// holding the outgoing backdrop until the next track's artwork is ready.
func (a *app) mobileBackdrop() {
	c := ui.Current()
	state := &mobileBackdropState{a: a, c: c}
	state.fade = ui.NewAnimated(0, ui.Animation{Duration: mobileBackdropFade, Ease: ui.EaseOut})
	el := ui.Box().Style(fullPlaybackLayer()).PassThrough(true)
	el.Children(func() {
		canvas := ui.Box().Style(fullPlaybackLayer()).PassThrough(true)
		canvas.Draw(func(p *ui.Painter, r ui.Rect) { state.draw(p, r) })
		state.el = canvas
	})
	el.Cache()
	ui.Effect(func() { state.fade.Get(); state.el.Repaint() })
	ui.Effect(func() {
		a.viewRevision()
		a.settings.backdropStyle()
		state.el.Repaint()
	})
	ui.Watch(func() float32 { return state.fade.Get() }, func(v, _ float32) {
		if v >= 1 && state.target != nil {
			state.base = []mobileBackdropLayer{{art: state.target.art, tint: state.target.tint, w: 1}}
			state.target = nil
		}
	})
	state.update(state.snapshot())
	ui.Watch(state.snapshot, func(cue, _ mobileBackdropCue) { state.update(cue) })
}

func (s *mobileBackdropState) snapshot() mobileBackdropCue {
	s.a.viewRevision()
	s.a.artRevision()
	tr := s.a.pl.Current()
	if tr == nil {
		return mobileBackdropCue{}
	}
	art := s.a.art.get(qqmusic.Sized(tr.Album.PicURL, 600), artBackdrop)
	tint := radixSage(true, 9)
	if art != nil && !art.failed {
		tint = art.tint
	}
	return mobileBackdropCue{track: tr, art: art, tint: tint}
}

func (s *mobileBackdropState) setImmediate(art *artwork, tint s.Color) {
	s.base = []mobileBackdropLayer{{art: art, tint: tint, w: 1}}
	s.target = nil
	s.shown = true
	s.fade.Jump(0)
	s.el.Repaint()
}

func (s *mobileBackdropState) shows(art *artwork, tint s.Color) bool {
	if s.target != nil {
		return s.target.art == art && s.target.tint == tint
	}
	return len(s.base) == 1 && s.base[0].art == art && s.base[0].tint == tint
}

func (s *mobileBackdropState) fold() {
	if s.target == nil {
		return
	}
	k := clamp01(s.fade.Peek())
	out := make([]mobileBackdropLayer, 0, len(s.base)+1)
	for _, l := range s.base {
		if w := l.w * (1 - k); w > 0.01 {
			l.w = w
			out = append(out, l)
		}
	}
	if k > 0.01 {
		out = append(out, mobileBackdropLayer{art: s.target.art, tint: s.target.tint, w: k})
	}
	if len(out) == 0 {
		out = append(out, mobileBackdropLayer{art: s.target.art, tint: s.target.tint, w: 1})
	}
	for len(out) > maxMobileBackdropLayers {
		smallest := 0
		for i := 1; i < len(out); i++ {
			if out[i].w < out[smallest].w {
				smallest = i
			}
		}
		w := out[smallest].w
		out = append(out[:smallest], out[smallest+1:]...)
		out[len(out)-1].w += w
	}
	var total float32
	for _, l := range out {
		total += l.w
	}
	if total > 0 {
		for i := range out {
			out[i].w /= total
		}
	}
	s.base = out
	s.target = nil
}

func (s *mobileBackdropState) update(cue mobileBackdropCue) {
	if cue.track == nil {
		return
	}
	if cue.art == nil && qqmusic.Sized(cue.track.Album.PicURL, 600) != "" {
		// Hold the outgoing backdrop while the next track's artwork loads.
		if !s.shown {
			s.setImmediate(nil, radixSage(true, 9))
		}
		return
	}
	art := cue.art
	if art != nil && art.failed {
		art = nil
	}
	tint := cue.tint
	if art == nil {
		tint = radixSage(true, 9)
	}
	if s.shows(art, tint) {
		return
	}
	if !s.shown {
		s.setImmediate(art, tint)
		return
	}
	if s.c.Preferences().ReduceMotion {
		s.setImmediate(art, tint)
		return
	}
	s.fold()
	s.target = &mobileBackdropLayer{art: art, tint: tint, w: 1}
	s.fade.Jump(0)
	s.fade.Set(1)
}

// step advances the flow clock only while the flow style is selected, the
// music plays, and motion is allowed.
func (s *mobileBackdropState) step(now time.Time, flow, playing, animate bool) bool {
	if !flow {
		s.speed, s.last = 0, time.Time{}
		return false
	}
	return s.stepFlow(now, playing, animate)
}

func (s *mobileBackdropState) hasFlowArt() bool {
	if s.target != nil && s.target.art != nil && s.target.art.backdrop != nil {
		return true
	}
	for _, l := range s.base {
		if l.art != nil && l.art.backdrop != nil {
			return true
		}
	}
	return false
}

func (s *mobileBackdropState) draw(p *ui.Painter, r ui.Rect) {
	flow := s.a.settings.backdropStyle() == backdropFlow
	moving := s.step(p.Now(), flow, s.a.pl.Playing(), p.Accelerated() && !p.ReduceMotion() && s.hasFlowArt())
	if flow && s.uniforms == nil {
		s.uniforms = make(map[string]any, 6)
	}
	k := float32(0)
	if s.target != nil {
		k = clamp01(s.fade.Peek())
	}
	total := float32(0)
	paint := func(l mobileBackdropLayer, weight float32) {
		if weight <= 0.001 {
			return
		}
		total += weight
		if flow {
			drawFlowWithAlpha(p, r, l.art, l.tint, float32(s.drift), weight/total, s.uniforms)
		} else {
			drawMobileBackdropLayer(p, r, l.art, l.tint, weight/total)
		}
	}
	for _, l := range s.base {
		w := l.w
		if s.target != nil {
			w *= 1 - k
		}
		paint(l, w)
	}
	if s.target != nil {
		paint(*s.target, k)
	}
	if total <= 0 {
		if flow {
			drawFlowWithAlpha(p, r, nil, radixSage(true, 9), float32(s.drift), 1, s.uniforms)
		} else {
			drawMobileBackdropLayer(p, r, nil, radixSage(true, 9), 1)
		}
	}
	if moving {
		p.RepaintAfter(backdropFrame)
	}
}

type mobileTrackPos struct {
	track *qqmusic.Track
	at    int
}

type mobileTrackCue struct {
	track *qqmusic.Track
	dir   int
	seq   int
	at    int
}

// mobileTrackMotion records the direction of every track change from Next/Prev
// gestures and from the play order, so queue jumps and auto-advance slide the
// way the listener went.
type mobileTrackMotion struct {
	a    *app
	cue  *ui.Signal[mobileTrackCue]
	hint int
	dir  int
	seq  int
}

func newMobileTrackMotion(a *app) *mobileTrackMotion {
	pl := a.pl
	a.viewRevision()
	lazy := &mobileTrackMotion{a: a, dir: 1}
	lazy.cue = ui.NewSignal(mobileTrackCue{track: pl.Current(), dir: 1})
	ui.Watch(func() mobileTrackPos {
		a.viewRevision()
		_, at := pl.PlayOrder()
		return mobileTrackPos{track: pl.Current(), at: at}
	}, func(next, prev mobileTrackPos) {
		switch {
		case next.track == nil:
			lazy.cue.Set(mobileTrackCue{})
		case prev.track == nil:
			lazy.seq++
			lazy.dir = 1
			lazy.cue.Set(mobileTrackCue{track: next.track, dir: 1, seq: lazy.seq, at: next.at})
		case next.track == prev.track:
			// Same song; play-order movement is a queue edit, not a track switch.
		case next.track.ID == prev.track.ID && next.at == prev.at:
			// The same song was reloaded, as by jumping to the current row.
		default:
			dir := 0
			if prev.at >= 0 && next.at >= 0 && prev.at != next.at {
				order, _ := pl.PlayOrder()
				dir = stepDir(prev.at, next.at, len(order))
			}
			if dir == 0 {
				dir = lazy.hint
			}
			if dir == 0 {
				dir = 1
			}
			lazy.seq++
			lazy.dir = dir
			lazy.cue.Set(mobileTrackCue{track: next.track, dir: dir, seq: lazy.seq, at: next.at})
		}
		lazy.hint = 0
	})
	return lazy
}

func (m *mobileTrackMotion) next() {
	if len(m.a.pl.Queue()) == 0 {
		return
	}
	m.hint = 1
	m.a.pl.Next()
}

func (m *mobileTrackMotion) prev() {
	if len(m.a.pl.Queue()) == 0 {
		return
	}
	m.hint = -1
	m.a.pl.Prev()
}

func (a *app) mobilePlayer(mode *ui.Signal[int], reveal *ui.Animated) {
	// Only the backdrop extends behind the system bars. The absolute layer
	// bypasses the window's normal safe-area padding.
	c := ui.Current()
	safe := c.SafeArea()
	// Resize only on committed mode changes so a drag keeps its capture target.
	compact := ui.AnimateTo(func() float32 { return b2f(mode.Get() != 0) }, playerSpring)
	spacing := func() float32 { return clamp01(compact.Get()) }
	root := ui.Column().Key("mobile-player").Style(fullPlaybackLayer(),
		s.Overflow(s.Clip), s.When(func() bool { return reveal.Get() < .99 }, s.Radius(24, 24, 0, 0)),
		ui.LivePose(func() s.Transform {
			y := c.Size().Get().Height * (1 - clamp01(reveal.Get()))
			if scale := c.Scale().Get() * c.Zoom(); scale > 0 {
				y = float32(math.Round(float64(y*scale))) / scale
			}
			return s.Transform{Y: y}
		}),
		s.Background(radixSage(true, 2)), s.TextColor(white), s.Dynamic(func() s.Attr {
			in := safe.Get()
			return s.Padding(in.Top, in.Right, in.Bottom, in.Left)
		})).Cache()
	root.Children(func() {
		ui.Show(func() bool { a.viewRevision(); return a.pl.Current() != nil }, func() {
			motion := newMobileTrackMotion(a)
			a.mobileBackdrop()
			closePlayer := func() { a.setNowPlaying(false) }
			grip := ui.ButtonBase().Label("收起播放页").Style(s.Height(func() float32 { return lerp(44, 32, spacing()) }), s.Align(s.Center), s.Justify(s.Center))
			playerDrag(grip, closePlayer, func(dy float32) {
				if !c.Preferences().ReduceMotion {
					reveal.Jump(clamp01(1 - dy/max(1, c.Size().Peek().Height)))
				}
			}, func(dy float32) {
				if dy > 64 {
					closePlayer()
				} else {
					reveal.Set(1)
				}
			})
			grip.Children(func() { ui.Box().Style(s.Width(46), s.Height(5), s.Radius(3), s.Background(white.Alpha(.5))) })
			ui.DynamicOn(func() string { a.viewRevision(); return a.pl.Radio() }, func(radio string) {
				if radio != "" {
					a.mobileRadioChip(radio)
				}
			})
			a.mobileStage(motion, mode)
			a.mobileTransport(motion, mode, spacing)
		})
	})
}

// mobileRadioChip names the radio playing above the track, and leaves it on tap.
func (a *app) mobileRadioChip(name string) {
	icon, label, exit := iconRadio, "电台", "退出电台"
	if name == heartRadio {
		icon, label, exit = iconHeartFill, "心动模式", "退出心动模式"
	}
	pressed := ui.NewSignal(false)
	chip := ui.ButtonBase().Key("radio-chip").Label(exit).Tooltip(exit).Style(
		s.Height(26), s.Padding(0, 9, 0, 10), s.Gap(6), s.Radius(999),
		s.Align(s.Center), s.Justify(s.Center), s.AlignSelf(s.Center), s.Margin(0, 0, 6, 0),
		s.TextColor(white), s.Pressed(s.Scale(0.95)),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Spread: -3, Color: radixInk.Alpha(0.12)}),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).Material(glass.Blur{Radius: 22})
	chip.OnPress(pressed.Set)
	chip.Draw(func(p *ui.Painter, r ui.Rect) {
		radius := r.H / 2
		top, bot := white.Alpha(0.15), white.Alpha(0.08)
		rim := white.Alpha(0.14)
		if pressed.Peek() {
			top, bot = white.Alpha(0.22), white.Alpha(0.14)
			rim = white.Alpha(0.22)
		}
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: top, At: 0},
			{Color: bot, At: 1},
		}}, radius)
		p.Border(r, rim, 0.5, radius)
	})
	ui.Effect(func() { pressed.Get(); chip.Repaint() })
	chip.Children(func() {
		ui.Icon(icon).Style(s.Width(12), s.Height(12), s.TextColor(white.Alpha(0.84)))
		ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(550), s.LetterSpacing(0.25), s.SingleLine(true), s.TextColor(white.Alpha(0.92)))
		ui.Box().Style(s.Width(1), s.Height(10), s.Background(white.Alpha(0.16)))
		ui.Icon(iconX).Style(s.Width(10), s.Height(10), s.TextColor(white.Alpha(0.60)))
	})
	chip.OnClick(a.action(a.exitRadio))
}

// Track in window coordinates because the pressed element moves with the finger.
func playerDrag(el ui.Element, tap func(), move, release func(float32)) {
	var start float32
	var dragged bool
	el.DragAxis(s.Vertical).OnPointer(func(ev ui.PointerEvent) {
		dy := ev.Window.Y - start
		switch ev.Kind {
		case ui.PointerPress:
			start, dragged = ev.Window.Y, false
		case ui.PointerMove:
			if dragged || dy > 6 || dy < -6 {
				dragged = true
				move(dy)
			}
		case ui.PointerRelease:
			if dragged {
				release(dy)
			}
		case ui.PointerCancel:
			if dragged {
				release(0)
			}
		}
	}).OnClick(func() {
		if !dragged {
			tap()
		}
	})
}

// The cover, title, and transport stay mounted across track changes. Only
// track-dependent content reacts to the current cue.
func (a *app) mobileStage(m *mobileTrackMotion, mode *ui.Signal[int]) {
	const header = 76
	progress := ui.NewAnimated(b2f(mode.Peek() != 0), playerSpring)
	preview := ui.NewSignal(false)
	compact := func() bool { return mode.Get() != 0 }
	ui.Watch(compact, func(on, _ bool) { progress.Set(b2f(on)) })
	stage := ui.Box().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip))
	// Give the artwork a head start so it clears the title on its way up.
	// The pane follows the same title baseline, including a reversed drag.
	titlePose := func() s.Transform {
		k := clamp01(progress.Get())
		return s.Transform{Y: max(0, stage.Size().Get().Height-header) * (1 - k*k)}
	}
	stage.Children(func() {
		// Reveal lyrics before the finger lifts without committing the mode yet.
		ui.DynamicOn(func() int {
			if mode.Get() == 0 && preview.Get() {
				return 1
			}
			return mode.Get()
		}, func(view int) {
			if view == 0 {
				return
			}
			direction := float32(-1)
			if view == 2 {
				direction = 1
			}
			body := ui.Column().Key(view).Style(fullPlaybackLayer(), s.Left(22), s.Right(22), s.Top(header), s.MinHeight(0), s.Overflow(s.Clip),
				s.Enter(s.X(24*direction), s.Opacity(0)), s.Exit(s.X(16*direction), s.Opacity(0)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond}, ExitDuration: 140 * time.Millisecond, Pose: true, Opacity: true}),
				ui.LivePose(titlePose), ui.LiveOpacity(func() float32 { return clamp01((progress.Get() - .35) / .65) }))
			body.Children(func() {
				if view == 2 {
					a.mobileQueue()
					return
				}
				ui.DynamicOn(m.cue.Get, func(cue mobileTrackCue) {
					if cue.track == nil {
						return
					}
					pane := ui.Box().Style(fullPlaybackLayer(),
						s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
						ui.Animate(&ui.Transition{
							Animation:    ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut},
							ExitDuration: 120 * time.Millisecond,
							Opacity:      true,
						}))
					pane.Children(func() { a.lyricsPane(cue.track, 0) })
				})
			})
		})
		ui.Row().Style(s.Position(s.Absolute), s.Left(22), s.Right(22), s.Top(0), s.Height(header), s.Align(s.Center), s.Gap(8),
			ui.LivePose(titlePose)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				morph := ui.Row().Style(s.Align(s.Center), s.Origin(0, .5), ui.LivePose(func() s.Transform {
					k := progress.Get()
					return s.Transform{X: 66 * k, Scale: lerp(1, .75, k)}
				}))
				morph.ChildExit(s.Dynamic(func() s.Attr {
					return s.Of(s.X(-16*float32(m.dir)), s.Opacity(0))
				}))
				morph.Children(func() {
					ui.DynamicOn(m.cue.Get, func(cue mobileTrackCue) {
						if cue.track == nil {
							return
						}
						text := mobileTrackText(cue.track, 24)
						text.Style(s.Enter(s.X(16*float32(cue.dir)), s.Opacity(0)), s.Exit(s.Opacity(0)),
							ui.Animate(&ui.Transition{
								Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut},
								ExitDuration: 160 * time.Millisecond,
								Pose:         true, Opacity: true,
							}))
					})
				})
			})
			ui.DynamicOn(m.cue.Get, func(cue mobileTrackCue) {
				if cue.track == nil {
					return
				}
				a.likeButton(cue.track, 21, white, mediaSurface).Style(s.Width(46), s.Height(46))
			})
			iconButton(iconMore, 21, white, "歌曲操作", mediaSurface).Style(s.Width(46), s.Height(46)).OnClick(func() {
				if tr := a.pl.Current(); tr != nil {
					a.mobileSongMenu(tr)
				}
			})
		})
		coverSlot := ui.Box().Style(fullPlaybackLayer(), s.Overflow(s.Clip)).PassThrough(true)
		coverSlot.ChildExit(s.Dynamic(func() s.Attr {
			if mode.Peek() != 0 {
				return s.Of(s.Scale(.96), s.Opacity(0))
			}
			return s.Of(s.X(-44*float32(m.dir)), s.Scale(.94), s.Opacity(0))
		}))
		coverSlot.Children(func() {
			ui.DynamicOn(func() float32 {
				sz := stage.Size().Get()
				return min(sz.Width-60, sz.Height-header-12)
			}, func(side float32) {
				if side <= 0 {
					return
				}
				ui.DynamicOn(m.cue.Get, func(cue mobileTrackCue) {
					if cue.track == nil {
						return
					}
					a.mobileCover(cue, side, m, mode, compact, progress, preview, stage, header, cue.seq > 1)
				})
			})
		})
	})
}

func (a *app) mobileCover(cue mobileTrackCue, side float32, m *mobileTrackMotion, mode *ui.Signal[int], compact func() bool, progress *ui.Animated, preview *ui.Signal[bool], stage ui.Element, header float32, animateIn bool) {
	c := ui.Current()
	pl := a.pl
	tr := cue.track
	drag := ui.NewAnimated(0, ui.Animation{Spring: ui.SpringOptions{Duration: 360 * time.Millisecond, Bounce: 0.08}})
	toggle := func() {
		if mode.Peek() == 0 {
			mode.Set(1)
		} else {
			mode.Set(0)
		}
	}
	cover := ui.ButtonBase().Label(func() string {
		if compact() {
			return "返回封面"
		}
		return "查看歌词"
	}).Style(
		s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(side), s.Height(side), s.Origin(0, 0),
		ui.Animate(&ui.Transition{
			Animation:    ui.Animation{Duration: 320 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 240 * time.Millisecond,
			Pose:         true, Opacity: true,
		}),
		ui.LivePose(func() s.Transform {
			k := clamp01(progress.Get())
			sz := stage.Size().Get()
			dx := drag.Get()
			scale := lerp(1, 56/side, k) * (1 - .04*min(1, abs32(dx)/side))
			return s.Transform{
				X:     lerp((sz.Width-side)*.5, 22, k) + dx,
				Y:     lerp((sz.Height-header-side)*.5, 10, k),
				Scale: scale,
			}
		}),
		ui.LiveOpacity(func() float32 { return 1 - .24*min(1, abs32(drag.Get())/max(side, 1)) }),
	)
	if animateIn {
		if mode.Peek() != 0 {
			cover.Style(s.Enter(s.Scale(.96), s.Opacity(0)), s.Exit(s.Opacity(0)))
		} else {
			cover.Style(s.Enter(s.X(48*float32(cue.dir)), s.Scale(.94), s.Opacity(0)), s.Exit(s.Opacity(0)))
		}
	} else {
		cover.Style(s.Exit(s.Opacity(0)))
	}
	var start ui.Point
	var lastX float32
	var lastAt time.Time
	var velocity float32
	var axis int // 0 none, 1 vertical, 2 horizontal, 3 horizontal disallowed
	var dragged bool
	canSwitch := func() bool { return len(pl.Queue()) > 1 }
	cover.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			start, dragged, axis = ev.Window, false, 0
			lastX, lastAt, velocity = ev.Window.X, c.Now(), 0
			drag.Jump(0)
		case ui.PointerMove:
			dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
			if axis == 0 {
				if abs32(dx) < 8 && abs32(dy) < 8 {
					return
				}
				switch {
				case abs32(dx) > abs32(dy):
					dragged = true
					if mode.Peek() == 0 {
						axis = 2
					} else {
						axis = 3
						return
					}
				case abs32(dy) > 6:
					dragged = true
					axis = 1
				default:
					return
				}
			}
			switch axis {
			case 1:
				if !c.Preferences().ReduceMotion {
					preview.Set(mode.Peek() == 0 && dy < 0)
					progress.Jump(clamp01(b2f(mode.Peek() != 0) - dy/(stage.Size().Peek().Height*.55)))
				}
			case 2:
				now := c.Now()
				if dt := now.Sub(lastAt).Seconds(); dt > 0 && ev.Window.X != lastX {
					velocity = (ev.Window.X - lastX) / float32(dt)
					lastX, lastAt = ev.Window.X, now
				}
				limit := side
				if !canSwitch() {
					limit = 0
				}
				drag.Jump(ui.Rubberband(dx, -limit, limit, side))
			}
		case ui.PointerRelease:
			dy := ev.Window.Y - start.Y
			switch axis {
			case 1:
				if mode.Peek() == 0 && dy < -48 || mode.Peek() != 0 && dy > 48 {
					toggle()
				}
				progress.Set(b2f(mode.Peek() != 0))
				preview.Set(false)
			case 2:
				x := drag.Peek()
				v := float32(0)
				if c.Now().Sub(lastAt) < 80*time.Millisecond {
					v = velocity
				}
				dir := 0
				if canSwitch() {
					switch {
					case x < -56 || x < -12 && v < -420:
						dir = 1
					case x > 56 || x > 12 && v > 420:
						dir = -1
					}
				}
				if dir == 0 {
					drag.Set(0)
				} else {
					m.hint = dir
					if dir > 0 {
						pl.Next()
					} else {
						pl.Prev()
					}
					if pl.Current() == tr {
						drag.Set(0)
					}
				}
			}
		case ui.PointerCancel:
			switch axis {
			case 1:
				progress.Set(b2f(mode.Peek() != 0))
				preview.Set(false)
			case 2:
				drag.Set(0)
			}
		}
	}).OnClick(func() {
		if !dragged {
			toggle()
		}
	})
	cover.Children(func() {
		a.cover(tr.Album.PicURL, 600, side, 15)
	})
}

// Mask the glyphs in viewport coordinates. The real backdrop shows through
// even during transforms and artwork changes, with no overlay to hit-test.
func mobileLyricsMask(scroll ui.Element) {
	ui.Watch(func() float32 { return scroll.Size().Get().Height }, func(h, _ float32) {
		if h <= 0 {
			return
		}
		top, bottom := min(56/h, .25), min(74/h, .3)
		stops := make([]ui.GradientStop, 0, 18)
		for i := range 9 {
			t := float32(i) / 8
			stops = append(stops, ui.GradientStop{At: top * t, Color: white.Alpha(smoothstep(0, 1, t))})
		}
		for i := range 9 {
			t := float32(i) / 8
			stops = append(stops, ui.GradientStop{At: 1 - bottom*(1-t), Color: white.Alpha(1 - smoothstep(0, 1, t))})
		}
		scroll.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: stops}})
	})
}

func mobileTrackText(tr *qqmusic.Track, size float32) ui.Element {
	col := ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4))
	col.Children(func() {
		musicText(tr.Name).Style(s.FontSize(size), s.FontWeight(700), s.SingleLine(true), s.TextColor(white))
		musicText(tr.ArtistNames()).Style(s.FontSize(min(size-2, 16)), s.TextColor(white.Alpha(.74)), s.SingleLine(true))
	})
	return col
}

func (a *app) mobileTransport(m *mobileTrackMotion, mode *ui.Signal[int], spacing func() float32) {
	pl := a.pl
	c := ui.Current()
	ui.Watch(func() string { a.viewRevision(); return pl.Err() }, func(err, _ string) {
		if err != "" {
			a.showToast(c, err)
		}
	})
	safe := c.SafeArea()
	ui.Column().Style(s.Dynamic(func() s.Attr {
		k := spacing()
		// Keep a balanced visual chin even when Android hides the gesture bar (safe.Bottom == 0).
		bottom := max(lerp(28, 22, k)-safe.Get().Bottom, lerp(16, 8, k))
		return s.Padding(0, 28, bottom, 28)
	}), s.NoShrink(true)).Children(func() {
		_, position := a.scrubberWithPosition(&a.npScrub, white.Alpha(.28), white, 38, s.Transparent)
		ui.Row().Style(s.Justify(s.SpaceBetween), s.TextColor(white.Alpha(.8)), s.FontSize(12), s.FontFeatures("tnum")).Children(func() {
			ui.Text(func() string { return clock(position()) })
			ui.Text(func() string { a.viewRevision(); return "−" + clock(max(0, pl.Duration()-position())) })
		})
		ui.Row().Style(s.Height(func() float32 { return lerp(min(120, max(72, c.Size().Get().Height*.14)), 72, spacing()) }), s.Align(s.Center), s.Justify(s.Center), s.Gap(32)).Children(func() {
			iconButton(iconPrev, 30, white, "上一首", mediaSurface).Style(s.Width(56), s.Height(56)).OnClick(m.prev)
			roundButton(40, white, "播放/暂停", mediaSurface).Style(s.Width(64), s.Height(64)).OnClick(pl.TogglePlay).Children(func() {
				playPauseState(func() bool { a.viewRevision(); return pl.Playing() }, 40)
			})
			iconButton(iconNext, 30, white, "下一首", mediaSurface).Style(s.Width(56), s.Height(56)).OnClick(m.next)
		})
		ui.Row().Style(s.Justify(s.Center), s.Gap(56)).Children(func() {
			tab := func(i int, icon, activeIcon *ui.SVG, label string) {
				active := func() bool { return mode.Get() == i }
				ui.ButtonBase().Label(label).AccessSelected(active).Style(
					s.Width(52), s.Height(48), s.Align(s.Center), s.Justify(s.Center),
					s.TextColor(white.Alpha(.76)), s.When(active, s.TextColor(white)), s.Pressed(s.Scale(.86)),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Colors: true, Pose: true}),
				).OnClick(func() {
					if mode.Peek() == i {
						mode.Set(0)
					} else {
						mode.Set(i)
					}
				}).Children(func() {
					ui.Icon(func() *ui.SVG {
						if active() {
							return activeIcon
						}
						return icon
					}).Style(s.Width(25), s.Height(25), s.When(active, s.Y(-3)), ui.Animate(&ui.Transition{Animation: playerSpring, Pose: true}))
					ui.Box().Style(s.Position(s.Absolute), s.Left(23.5), s.Bottom(2), s.Width(5), s.Height(5), s.Radius(3), s.Background(white), s.Opacity(0), s.When(active, s.Opacity(1)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true}))
				})
			}
			tab(1, iconLyrics, iconLyricsActive, "歌词")
			tab(2, iconQueue, iconQueueActive, "播放列表")
		})
	})
}
