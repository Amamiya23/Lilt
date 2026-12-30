package app

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const heartRadio = "heart"

var personalFM = qqmusic.PersonalFM
var fetchFMScenes = qqmusic.FMScenes

type radioRequest struct {
	name    string
	current func() bool
}

func (a *app) radioStarting() string {
	if req := a.pendingRadio; req != nil && req.current() {
		return req.name
	}
	return ""
}

// A repeated choice can have the same name as an earlier request. Only the
// owner can clear the pending state, and manual playback cancels its result.
func (a *app) beginRadio(name string) func() bool {
	req := &radioRequest{name: name, current: a.pl.BeginQueueRequest()}
	a.pendingRadio = req
	return func() bool {
		if a.pendingRadio != req {
			return false
		}
		a.pendingRadio = nil
		return req.current()
	}
}

func fmRadio(mode string) string { return "fm:" + mode }

// Keep the label with the pool in the saved queue so the player can show
// the scene before the picker has loaded. Existing fm:DEFAULT queues work too.
func fmScene(name string) qqmusic.FMScene {
	mode, label, _ := strings.Cut(strings.TrimPrefix(name, "fm:"), ":")
	if mode == "" || mode == qqmusic.FMDefault {
		return qqmusic.FMScene{Mode: qqmusic.FMDefault, Name: "默认模式"}
	}
	return qqmusic.FMScene{Mode: mode, Name: label}
}

func (a *app) fmActiveScene() (qqmusic.FMScene, bool) {
	if cur := a.pl.Radio(); strings.HasPrefix(cur, "fm:") {
		return fmScene(cur), true
	}
	return qqmusic.FMScene{}, false
}

func (a *app) fmPendingScene() (qqmusic.FMScene, bool) {
	if start := a.radioStarting(); strings.HasPrefix(start, "fm:") {
		return fmScene(start), true
	}
	return qqmusic.FMScene{}, false
}

func (a *app) fmDisplayScene() qqmusic.FMScene {
	if sc, ok := a.fmActiveScene(); ok {
		return sc
	}
	if sc, ok := a.fmPendingScene(); ok {
		return sc
	}
	return fmScene("")
}

// radioLabel names a radio as the listener knows it.
func radioLabel(name string) string {
	if name == heartRadio {
		return "心动模式"
	}
	if scene := fmScene(name); scene.Name != "" {
		return "电台 · " + scene.Name
	}
	return "电台"
}

func (a *app) loadFMScenes() {
	if a.profile == nil || a.fmLoading || a.fmScenes != nil && !a.fmScenes.Fallback {
		return
	}
	a.fmLoading = true
	uid := a.profile.UserID
	go func() {
		scenes, err := fetchFMScenes()
		a.postPlayback(func() {
			if a.profile != nil && a.profile.UserID == uid {
				a.fmLoading = false
				if err == nil {
					a.fmScenes = scenes
				}
			}
		})
	}()
}

func playable(tracks []qqmusic.Track) []qqmusic.Track {
	var out []qqmusic.Track
	for _, t := range tracks {
		if t.Playable() {
			out = append(out, t)
		}
	}
	return out
}

// likedPlaylist returns the ID of the listener's liked songs, or 0.
func (a *app) likedPlaylist() int64 {
	for _, pl := range a.mine {
		if pl.SpecialType == 5 {
			return pl.ID
		}
	}
	return 0
}

// radioFeed returns what gives the radio name more tracks: it loads them
// on a goroutine, and gives them to got on the main thread, none if it
// cannot.
func (a *app) radioFeed(name string) func(got func([]qqmusic.Track)) {
	return func(got func([]qqmusic.Track)) {
		var fetch func() ([]qqmusic.Track, error)
		switch {
		case strings.HasPrefix(name, "fm:"):
			mode, refill := fmScene(name).Mode, a.pl.Radio() == name
			fetch = func() ([]qqmusic.Track, error) { return personalFM(mode, refill) }
		case name == heartRadio:
			// More like the last song queued, from the song it began with.
			q, pid := a.pl.Queue(), a.likedPlaylist()
			if len(q) == 0 || pid == 0 {
				got(nil)
				return
			}
			start, last := q[0].ID, q[len(q)-1].ID
			fetch = func() ([]qqmusic.Track, error) { return qqmusic.HeartMode(last, start, pid) }
		default:
			got(nil)
			return
		}
		go a.fetchRadioBatch(name, fetch, got, 3)
	}
}

// Check access and the current queue on the UI thread. Only a refill needs
// to exclude queued songs: a new scene will replace the previous queue.
func (a *app) fetchRadioBatch(name string, fetch func() ([]qqmusic.Track, error), got func([]qqmusic.Track), tries int) {
	tracks, err := fetch()
	a.postPlayback(func() {
		allowed, _ := a.filterPlayable(tracks)
		if a.pl.Radio() == name {
			allowed = slices.DeleteFunc(allowed, func(t qqmusic.Track) bool { return a.pl.RadioContains(t.ID) })
		}
		if err == nil && len(allowed) == 0 && tries > 1 {
			go a.fetchRadioBatch(name, fetch, got, tries-1)
			return
		}
		got(allowed)
	})
}

func (a *app) playFM() {
	a.chooseFM(a.fmDisplayScene())
}

func (a *app) chooseFM(scene qqmusic.FMScene) {
	a.chooseFMWith(scene, nil)
}

// chooseFMWith keeps the current queue until the new scene returns playable
// songs, and invokes onSuccess only when the switch actually succeeds.
func (a *app) chooseFMWith(scene qqmusic.FMScene, onSuccess func()) {
	if a.profile == nil {
		a.openLogin()
		return
	}
	name := fmRadio(scene.Mode)
	if scene.Mode != qqmusic.FMDefault {
		name += ":" + scene.Name
	}
	if a.radioStarting() == name {
		return
	}
	if current := a.pl.Radio(); strings.HasPrefix(current, "fm:") && fmScene(current).Mode == scene.Mode {
		a.pendingRadio = nil
		if !a.pl.Playing() {
			a.pl.TogglePlay()
		}
		if onSuccess != nil {
			onSuccess()
		}
		return
	}
	finish := a.beginRadio(name)
	feed := a.radioFeed(name)
	feed(func(tracks []qqmusic.Track) {
		if !finish() {
			return
		}
		if len(tracks) == 0 {
			a.toast = "电台暂时无法播放，请稍后再试"
			return
		}
		a.pl.PlayRadio(name, tracks, feed)
		if onSuccess != nil {
			onSuccess()
		}
	})
}

// exitRadio stops the radio playing, but not the song it plays.
func (a *app) exitRadio() {
	a.pendingRadio = nil
	name := a.pl.Radio()
	if name == "" {
		return
	}
	a.pl.EndRadio()
	label := radioLabel(name)
	if name != heartRadio {
		label = "电台"
	}
	a.toast = "已退出" + label
}

// trashFM skips the song playing on the FM, which plays it no more.
func (a *app) trashFM() {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	id := tr.ID
	a.pl.Next()
	go qqmusic.FMTrash(id)
}

// startHeartMode plays songs like one the listener likes: the one playing,
// if they like it, or else one of their liked songs at random.
func (a *app) startHeartMode() {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	pid := a.likedPlaylist()
	if pid == 0 {
		a.toast = "喜欢一些歌曲后，即可开启心动模式"
		return
	}
	if a.pl.Radio() == heartRadio {
		a.nowPlaying = true
		return
	}
	var seed *qqmusic.Track
	fromPlaying := false
	if cur := a.pl.Current(); cur != nil && a.liked[cur.ID] {
		s := *cur
		seed, fromPlaying = &s, true
	}
	liked := a.playlists[pid]
	finish := a.beginRadio(heartRadio)
	go func() {
		if seed == nil {
			if liked == nil {
				liked, _ = qqmusic.PlaylistDetail(pid)
			}
			if liked != nil {
				if ok := playable(liked.Tracks); len(ok) > 0 {
					seed = &ok[rand.IntN(len(ok))]
				}
			}
		}
		var more []qqmusic.Track
		var err error
		if seed != nil {
			more, err = qqmusic.HeartMode(seed.ID, seed.ID, pid)
		}
		a.post(func() {
			if !finish() {
				return
			}
			if seed == nil || err != nil {
				a.toast = "心动模式暂时无法开启，请稍后再试"
				return
			}
			more, _ = a.filterPlayable(more)
			if fromPlaying && a.pl.Current() != nil && a.pl.Current().ID == seed.ID {
				a.pl.RadioFrom(heartRadio, more, a.radioFeed(heartRadio))
				return
			}
			if a.canPlay(seed) {
				more = append([]qqmusic.Track{*seed}, more...)
			}
			a.pl.PlayRadio(heartRadio, more, a.radioFeed(heartRadio))
		})
	}()
}

// fmSceneState keeps currently playing/paused/buffering separate from an
// in-flight target channel so the UI never announces a switch before it succeeds.
type fmSceneState uint8

const (
	fmSceneIdle fmSceneState = iota
	fmSceneTuning
	fmSceneBuffering
	fmScenePaused
	fmScenePlaying
)

func (st fmSceneState) current() bool {
	return st == fmScenePlaying || st == fmScenePaused || st == fmSceneBuffering
}

func (a *app) fmSceneStatus(mode string) fmSceneState {
	if active, ok := a.fmActiveScene(); ok && active.Mode == mode {
		switch {
		case a.pl.Loading():
			return fmSceneBuffering
		case a.pl.Playing():
			return fmScenePlaying
		default:
			return fmScenePaused
		}
	}
	if pending, ok := a.fmPendingScene(); ok && pending.Mode == mode {
		return fmSceneTuning
	}
	return fmSceneIdle
}

// fmPage pairs a porcelain/anodized cover-backlit deck with a Swiss editorial
// typography index so all channels share one restrained single-select grammar.
func (a *app) fmPage() {
	top, bottom := a.insets()
	scroll := a.pageState().scroll
	a.setPageScroll(scroll)
	ui.ScrollView().Key("fm").TrackScroll(scroll).Style(style.Grow(1), style.Padding(func() style.Edges {
		top, bottom := a.insets()
		return style.Pad(top+pageGap, pagePad, bottom+48, pagePad)
	})).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(12), style.Margin(0, 0, 18, 0)).Children(func() {
			ui.Text("电台").Style(style.Grow(1), style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
			ui.Show(func() bool {
				a.viewRevision()
				_, ok := a.fmActiveScene()
				return ok
			}, func() {
				a.fmExitPill()
			})
		})
		a.fmCard()
		ui.Show(func() bool {
			a.viewRevision()
			return a.profile != nil
		}, func() {
			ui.Column().Style(style.Margin(28, 0, 0, 0)).Children(func() {
				a.fmChoices(36, a.chooseFM)
			})
		})
	})
}

func (a *app) fmExitPill() {
	ui.DynamicOn(func() bool { a.viewRevision(); return a.pal.dark }, func(dark bool) {
		p := a.pal
		b := ui.ButtonBase().Key("fm-exit").Label("退出电台").Style(
			style.Height(32), style.Padding(0, 13, 0, 11), style.Gap(5), style.Radius(999),
			style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.Background(radixSage(dark, 3)), style.TextColor(p.muted),
			style.Hover(style.Background(radixSage(dark, 4)), style.TextColor(p.text)),
			style.FocusVisible(style.Background(radixSage(dark, 4)), style.TextColor(p.text)),
			style.Pressed(style.Scale(0.96)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
		).OnClick(a.action(a.exitRadio))
		b.Children(func() {
			ui.Icon(iconX).Style(style.Width(12), style.Height(12))
			ui.Text("退出电台").Style(style.FontSize(12.5), style.FontWeight(550), style.SingleLine(true))
		})
	})
}

// fmChoices renders the Swiss editorial typography index: left muted category
// column and right unboxed typographic flow separated by subtle hairlines.
func (a *app) fmChoices(height float32, choose func(qqmusic.FMScene)) {
	type key struct {
		loading bool
		scenes  *qqmusic.FMSceneList
		dark    bool
	}
	ui.DynamicOn(func() key {
		a.viewRevision()
		return key{a.fmLoading, a.fmScenes, a.pal.dark}
	}, func(st key) {
		p := a.pal
		if st.loading && st.scenes == nil {
			a.fmDesktopSkeleton(height)
			return
		}
		if st.scenes == nil {
			a.fmDesktopRetry(height, choose)
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.NoShrink(true)).Children(func() {
			for gi, group := range st.scenes.Groups {
				if len(group.Scenes) == 0 {
					continue
				}
				if gi > 0 {
					ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.hairline))
				}
				a.fmEditorialRow(group, height, choose)
			}
		})
	})
}

func (a *app) fmDesktopSkeleton(height float32) {
	s := a.pageShimmer()
	p := a.pal
	rows := [][]float32{
		{72, 54, 54},
		{56, 56, 58, 56, 54, 56, 58, 66},
		{56, 56, 56, 56, 66, 56, 56, 56},
	}
	ui.Column().Key("fm-skeleton").Style(style.Width(style.Fill), style.NoShrink(true)).Children(func() {
		for gi, widths := range rows {
			if gi > 0 {
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.hairline))
			}
			ui.Row().Key(gi).Style(style.Width(style.Fill), style.Padding(16, 0), style.Gap(24), style.Align(style.Start)).Children(func() {
				s.text(12, 1.3).Style(style.Width(64), style.Margin(9, 0, 0, 0))
				ui.Row().Style(style.Grow(1), style.Wrap(true), style.Gap(8)).Children(func() {
					for i, w := range widths {
						s.bone(999).Key(i).Style(style.Width(w), style.Height(height))
					}
				})
			})
		}
	})
}

func (a *app) fmDesktopRetry(height float32, choose func(qqmusic.FMScene)) {
	p := a.pal
	ui.Row().Key("fm-retry").Style(
		style.Width(style.Fill), style.Padding(18, 0), style.Gap(14), style.Align(style.Center),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.hairline),
	).Children(func() {
		ui.Text("电台模式加载失败").Style(style.FontSize(13.5), style.FontWeight(550), style.TextColor(p.muted))
		ui.Show(func() bool {
			a.viewRevision()
			active, ok := a.fmActiveScene()
			return !ok || active.Mode != qqmusic.FMDefault
		}, func() {
			a.fmEditorialItem(fmScene(""), height, choose)
		})
		pillButton(iconReload, "重新加载", radixSage(p.dark, 3), p.text).
			Label("重新加载电台模式").Style(style.Height(34), style.Padding(0, 14)).
			OnClick(a.action(a.loadFMScenes))
	})
}

func (a *app) fmEditorialRow(group qqmusic.FMGroup, height float32, choose func(qqmusic.FMScene)) {
	p := a.pal
	ui.Row().Key("row-" + group.Title).Style(
		style.Width(style.Fill), style.Padding(16, 0), style.Gap(24), style.Align(style.Start),
	).Children(func() {
		ui.Text(group.Title).Style(
			style.Width(76), style.NoShrink(true), style.Padding(9, 0, 0, 0),
			style.FontSize(12), style.FontWeight(600), style.LetterSpacing(0.2),
			style.TextColor(p.faint), style.SingleLine(true), style.Ellipsis("…"),
		)
		ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Wrap(true), style.Gap(6)).Children(func() {
			for _, scene := range group.Scenes {
				a.fmEditorialItem(scene, height, choose)
			}
		})
	})
}

func (a *app) fmEditorialItem(scene qqmusic.FMScene, height float32, choose func(qqmusic.FMScene)) {
	p := a.pal
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	hoverBg := radixSage(p.dark, 3)
	pendingBg := radixGreen(p.dark, 3)
	activeBg := radixGreen(p.dark, 9)

	b := ui.ButtonBase().Key(scene.Mode).Label(scene.Name).Style(
		style.Height(height), style.Padding(0, 14), style.Gap(7),
		style.Align(style.Center), style.Justify(style.Center), style.Radius(999),
		style.Background(func() style.Color {
			switch st := status.Get(); {
			case st.current():
				return activeBg
			case st == fmSceneTuning:
				return pendingBg
			default:
				return style.Transparent
			}
		}),
		style.TextColor(func() style.Color {
			switch st := status.Get(); {
			case st.current():
				return white
			case st == fmSceneTuning:
				return radixGreen(p.dark, 11)
			default:
				return p.text
			}
		}),
		style.Dynamic(func() style.Attr {
			st := status.Get()
			if st.current() {
				if !p.dark {
					return style.Shadow(style.BoxShadow{Y: 5, Blur: 14, Spread: -5, Color: radixGreen(false, 9).Alpha(0.55)})
				}
				return style.Of()
			}
			return style.Of(
				style.Hover(style.Background(hoverBg)),
				style.FocusVisible(style.Background(hoverBg)),
			)
		}),
		style.Pressed(style.Scale(0.96)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(a.action(func() { choose(scene) }))

	b.Children(func() {
		ui.Text(scene.Name).Style(
			style.FontSize(14.5), style.SingleLine(true), style.MaxWidth(210), style.Ellipsis("…"),
			style.Dynamic(func() style.Attr {
				if status.Get().current() {
					return style.FontWeight(650)
				}
				return style.FontWeight(550)
			}),
		)
		ui.DynamicOn(status.Get, func(st fmSceneState) {
			switch st {
			case fmScenePlaying:
				a.fmMiniBars(white)
			case fmSceneBuffering:
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.NoShrink(true), style.Background(white.Alpha(0.75)))
			case fmScenePaused:
				ui.Icon(iconPause).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(white.Alpha(0.88)))
			case fmSceneTuning:
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.NoShrink(true), style.Background(radixGreen(p.dark, 9)))
			}
		})
	})
}

func (a *app) fmMiniBars(color style.Color) {
	pl := a.pl
	ui.Box().Style(style.Width(11), style.Height(10), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Preferences().ReduceMotion {
			// Calm static equalizer silhouette when ReduceMotion is enabled.
			heights := [3]float32{0.48, 0.92, 0.66}
			w := float32(2.2)
			gap := (r.W - w*3) / 2
			for i, frac := range heights {
				h := r.H * frac
				p.Fill(ui.Rect{X: r.X + float32(i)*(w+gap), Y: r.Y + r.H - h, W: w, H: h}, color, w/2)
			}
			return
		}
		lv, live := pl.Levels()
		a.radioBars.step(p.Now(), lv, live)
		drawBars(p, r, &a.radioBars, 3, color, 2.1)
		if live || a.radioBars.group(0, player.Bands) > 0.01 {
			p.AnimationFrameRate(dailyRate)
		}
	})
}

// fmNowPlayingChoices renders the compact dark-glass scene picker inside
// Desktop Now Playing's popover. Selecting keeps the popover open until the
// channel switch succeeds so failures can be retried in place.
func (a *app) fmNowPlayingChoices(open *ui.Signal[bool]) {
	type key struct {
		loading bool
		scenes  *qqmusic.FMSceneList
	}
	ui.DynamicOn(func() key {
		a.viewRevision()
		return key{a.fmLoading, a.fmScenes}
	}, func(st key) {
		if st.loading && st.scenes == nil {
			s := npShimmer()
			ui.Column().Style(style.Padding(12, 16, 16, 16), style.Gap(14)).Children(func() {
				for g := range 2 {
					ui.Column().Key(g).Style(style.Gap(8)).Children(func() {
						s.text(12, 1.3).Style(style.Width(54))
						ui.Box().Style(style.Columns(style.Repeat(3, style.Fr(1))), style.Gap(6)).Children(func() {
							for i := range 6 {
								s.bone(9).Key(i).Style(style.Height(30))
							}
						})
					})
				}
			})
			return
		}
		if st.scenes == nil {
			ui.Column().Style(style.Padding(20, 16), style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Text("电台模式加载失败").Style(style.FontSize(12.5), style.TextColor(white.Alpha(0.66)))
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Show(func() bool {
						a.viewRevision()
						active, ok := a.fmActiveScene()
						return !ok || active.Mode != qqmusic.FMDefault
					}, func() {
						a.fmNowPlayingCell(fmScene(""), open)
					})
					retry := ui.ButtonBase().Key("np-fm-retry").Label("重新加载电台模式").Style(
						style.Height(30), style.Padding(0, 12), style.Gap(6), style.Radius(999),
						style.Align(style.Center), style.Justify(style.Center),
						style.Background(white.Alpha(0.14)), style.TextColor(white),
						style.Hover(style.Background(white.Alpha(0.22))),
						style.Pressed(style.Scale(0.96)),
						ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
					).OnClick(a.action(a.loadFMScenes))
					retry.Children(func() {
						ui.Icon(iconReload).Style(style.Width(12), style.Height(12))
						ui.Text("重新加载").Style(style.FontSize(12), style.FontWeight(600))
					})
				})
			})
			return
		}
		ui.ScrollView().Key("np-fm-scroll").ScrollbarStyle(glassScrollbarStyle()).Style(
			style.Grow(1), style.MinHeight(0), style.Padding(9, 10, 9, 10), style.Gap(6),
		).Children(func() {
			for _, group := range st.scenes.Groups {
				if len(group.Scenes) == 0 {
					continue
				}
				cols := min(4, len(group.Scenes))
				ui.Column().Key(group.Title).Style(style.Gap(4)).Children(func() {
					ui.Text(group.Title).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(radixWhite(9)))
					ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(4)).Children(func() {
						for _, scene := range group.Scenes {
							a.fmNowPlayingCell(scene, open)
						}
					})
				})
			}
		})
	})
}

func (a *app) fmNowPlayingCell(scene qqmusic.FMScene, open *ui.Signal[bool]) {
	status := ui.NewMemo(func() fmSceneState {
		a.viewRevision()
		return a.fmSceneStatus(scene.Mode)
	})
	b := ui.ButtonBase().Key(scene.Mode).Label(scene.Name).Style(
		style.Height(27), style.Padding(0, 5), style.Gap(2), style.Radius(7),
		style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(0.5),
		style.Background(func() style.Color {
			switch st := status.Get(); {
			case st.current():
				return white.Alpha(0.20)
			case st == fmSceneTuning:
				return white.Alpha(0.13)
			default:
				return white.Alpha(0.06)
			}
		}),
		style.BorderColor(func() style.Color {
			if status.Get().current() {
				return white.Alpha(0.28)
			}
			return style.Transparent
		}),
		style.TextColor(func() style.Color {
			switch st := status.Get(); {
			case st.current():
				return white
			case st == fmSceneTuning:
				return white.Alpha(0.92)
			default:
				return white.Alpha(0.76)
			}
		}),
		style.Dynamic(func() style.Attr {
			if status.Get().current() {
				return style.Of()
			}
			return style.Of(
				style.Hover(style.Background(white.Alpha(0.13)), style.TextColor(white)),
				style.FocusVisible(style.Background(white.Alpha(0.13)), style.TextColor(white)),
			)
		}),
		style.Pressed(style.Scale(0.97)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(a.action(func() {
		a.chooseFMWith(scene, func() { open.Set(false) })
	}))
	b.Children(func() {
		ui.Text(scene.Name).Style(
			style.Grow(1), style.Shrink(1), style.MinWidth(0),
			style.FontSize(11.5), style.SingleLine(true), style.Ellipsis("…"),
			style.Dynamic(func() style.Attr {
				if status.Get().current() {
					return style.FontWeight(650)
				}
				return style.FontWeight(500)
			}),
		)
		ui.DynamicOn(status.Get, func(st fmSceneState) {
			if st == fmSceneIdle {
				return
			}
			ui.Box().Style(style.Width(12), style.Height(12), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				switch st {
				case fmScenePlaying:
					a.fmMiniBars(white)
				case fmSceneBuffering, fmSceneTuning:
					ui.Box().Style(style.Width(5), style.Height(5), style.Radius(999), style.Background(white.Alpha(0.78)))
				case fmScenePaused:
					ui.Icon(iconPause).Style(style.Width(9), style.Height(9), style.TextColor(white.Alpha(0.88)))
				}
			})
		})
	})
}

const (
	fmHeroHeight = 136
	fmHeroRadius = 20
	fmCoverSize  = 90
)

type fmUpcomingItem struct {
	queueIndex int
	track      qqmusic.Track
}

func (a *app) fmUpcoming(limit int) []fmUpcomingItem {
	if _, ok := a.fmActiveScene(); !ok || a.pl.Current() == nil {
		return nil
	}
	order, at := a.pl.PlayOrder()
	queue := a.pl.Queue()
	if at < 0 || at+1 >= len(order) {
		return nil
	}
	var out []fmUpcomingItem
	for k := at + 1; k < len(order) && len(out) < limit; k++ {
		idx := order[k]
		if idx >= 0 && idx < len(queue) {
			out = append(out, fmUpcomingItem{queueIndex: idx, track: queue[idx]})
		}
	}
	return out
}

// fmCard is the porcelain / anodized cover-backlit audio deck: a light- or
// dark-native surface lit by a diffused color halo from the real album cover,
// pairing channel typography with a borderless floating up-next preview.
func (a *app) fmCard() {
	c := ui.Current()
	pl := a.pl
	track := ui.NewMemo(func() *qqmusic.Track {
		a.viewRevision()
		if _, ok := a.fmActiveScene(); ok {
			return pl.Current()
		}
		return nil
	})
	artPair := ui.NewMemo(func() [2]*artwork {
		a.artRevision()
		a.viewRevision()
		var out [2]*artwork
		if tr := track.Get(); tr != nil {
			out[0] = a.art.get(qqmusic.Sized(tr.Album.PicURL, 400), artTint)
			if up := a.fmUpcoming(1); len(up) > 0 {
				out[1] = a.art.get(qqmusic.Sized(up[0].track.Album.PicURL, 240), artTint)
			}
		}
		return out
	})
	glow := ui.NewMemo(func() [2]style.Color {
		a.viewRevision()
		pair := artPair.Get()
		if pair[0] == nil {
			return [2]style.Color{radixGreen(a.pal.dark, 9), radixGreen(a.pal.dark, 8)}
		}
		_, c0, c1, _ := dailyAuraColors(pair[0], pair[1], nil)
		return [2]style.Color{c0, c1}
	})

	full := style.Of(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
	wide := func() bool { return c.Size().Get().Width-sidebarWidth-2*pagePad >= 740 }

	ui.Box().Key("fm-card").Style(
		style.Height(fmHeroHeight), style.Radius(fmHeroRadius), style.Overflow(style.Clip),
		style.Background(func() style.Color {
			a.viewRevision()
			return radixSage(a.pal.dark, 2)
		}),
		style.Dynamic(func() style.Attr {
			a.viewRevision()
			if !a.pal.dark {
				return style.Shadow(style.BoxShadow{Y: 4, Blur: 18, Spread: -6, Color: radixInk.Alpha(0.08)})
			}
			return style.Shadow(style.BoxShadow{Y: 12, Blur: 28, Spread: -12, Color: a.pal.cardShade})
		}),
	).Children(func() {
		bg := ui.Box().PassThrough(true).Style(full).Draw(func(p *ui.Painter, r ui.Rect) {
			dark := a.pal.dark
			colors := glow.Peek()
			c0, c1 := colors[0], colors[1]
			surface := radixSage(dark, 2)
			primaryAlpha, secondaryAlpha := float32(0.22), float32(0.11)
			rim := radixInk.Alpha(0.065)
			sheen := white.Alpha(0.55)
			if dark {
				primaryAlpha, secondaryAlpha = 0.28, 0.14
				rim = white.Alpha(0.09)
				sheen = white.Alpha(0.07)
			}
			p.Clip(r, fmHeroRadius, func() {
				p.Fill(r, surface, 0)
				// Diffused ambient backlight radiating from behind the album sleeve.
				p.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.11, Y: 0.50}, Radius: max(180, r.H*1.65),
					Stops: []ui.GradientStop{
						{Color: c0.Alpha(primaryAlpha), At: 0},
						{Color: c0.Alpha(primaryAlpha * 0.35), At: 0.48},
						{Color: c0.Alpha(0), At: 1},
					},
				}, 0)
				p.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.34, Y: 0.92}, Radius: max(160, r.H*1.4),
					Stops: []ui.GradientStop{
						{Color: c1.Alpha(secondaryAlpha), At: 0},
						{Color: c1.Alpha(0), At: 1},
					},
				}, 0)
				// Crisp porcelain/anodized top bevel sheen.
				p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: sheen, At: 0},
					{Color: sheen.Alpha(0), At: 0.28},
				}}, 0)
			})
			p.Border(r, rim, 1, fmHeroRadius)
		})
		ui.Effect(func() {
			a.viewRevision()
			glow.Get()
			bg.Repaint()
		})

		ui.Row().Style(full, style.Padding(0, 24), style.Gap(20), style.Align(style.Center)).Children(func() {
			a.fmCover(track)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				a.fmDeckKicker(track)
				type deckKey struct {
					tr   *qqmusic.Track
					dark bool
				}
				ui.DynamicOn(func() deckKey {
					a.viewRevision()
					return deckKey{tr: track.Get(), dark: a.pal.dark}
				}, func(k deckKey) {
					if k.tr == nil {
						a.fmDeckIdle()
					} else {
						a.fmDeckPlaying(k.tr)
					}
				})
			})
			a.fmDeckAction(track)
			ui.Show(func() bool {
				a.viewRevision()
				return wide() && track.Get() != nil && len(a.fmUpcoming(2)) > 0
			}, func() {
				a.fmUpcomingPanel()
			})
		})
	})
}

func (a *app) fmDeckKicker(track *ui.Memo[*qqmusic.Track]) {
	pl := a.pl
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		ui.DynamicOn(func() int {
			a.viewRevision()
			if track.Get() == nil {
				return 0
			}
			if pl.Playing() && !pl.Loading() {
				return 1
			}
			return 2
		}, func(st int) {
			if st == 1 {
				a.fmMiniBars(radixGreen(a.pal.dark, 9))
			} else if st == 2 {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(radixGreen(a.pal.dark, 9).Alpha(0.6)))
			}
		})
		ui.Text(func() string {
			a.viewRevision()
			pending, hasPending := a.fmPendingScene()
			if track.Get() == nil {
				if hasPending {
					return "正在调频 · " + pending.Name
				}
				return "私人电台"
			}
			if hasPending {
				return "正在切换到 · " + pending.Name
			}
			if pl.Loading() {
				return "正在缓冲"
			}
			if pl.Playing() {
				return "正在收听"
			}
			return "已暂停"
		}).Style(
			style.FontSize(11.5), style.FontWeight(650), style.SingleLine(true), style.Ellipsis("…"),
			style.TextColor(func() style.Color {
				a.viewRevision()
				if track.Get() != nil || strings.HasPrefix(a.radioStarting(), "fm:") {
					return radixGreen(a.pal.dark, 11)
				}
				return a.pal.muted
			}),
		)
	})
}

func (a *app) fmDeckIdle() {
	ui.Text(func() string {
		a.viewRevision()
		if pending, ok := a.fmPendingScene(); ok {
			return pending.Name
		}
		return "私人电台"
	}).Style(style.FontSize(24), style.FontWeight(750), style.LetterSpacing(-0.5), style.SingleLine(true), style.Ellipsis("…"),
		style.TextColor(func() style.Color { a.viewRevision(); return a.pal.text }))
	ui.Text(func() string {
		a.viewRevision()
		if a.profile == nil {
			return "登录后按风格与场景随心调频"
		}
		return "从下方任选一个频道，即刻开始无尽推荐"
	}).Style(style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"),
		style.TextColor(func() style.Color { a.viewRevision(); return a.pal.muted }))
}

func (a *app) fmDeckPlaying(tr *qqmusic.Track) {
	pl := a.pl
	ui.Text(func() string {
		a.viewRevision()
		if active, ok := a.fmActiveScene(); ok {
			return active.Name
		}
		return "私人电台"
	}).Style(style.FontSize(24), style.FontWeight(750), style.LetterSpacing(-0.5), style.SingleLine(true), style.Ellipsis("…"),
		style.TextColor(func() style.Color { a.viewRevision(); return a.pal.text }))

	ui.Show(func() bool { a.viewRevision(); return pl.Err() != "" }, func() {
		ui.Text(func() string { a.viewRevision(); return pl.Err() }).Style(
			style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"),
			style.TextColor(func() style.Color { a.viewRevision(); return radixRed(a.pal.dark, 11) }),
		)
	}, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			musicText(tr.Name).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"),
				style.Shrink(1), style.MinWidth(0), style.TextColor(func() style.Color { a.viewRevision(); return a.pal.text }))
			ui.Text("·").Style(style.FontSize(12.5), style.NoShrink(true),
				style.TextColor(func() style.Color { a.viewRevision(); return a.pal.faint }))
			a.artistLinks(tr, a.pal.muted, a.pal.text, false).Style(style.FontSize(13), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
	})
}

func (a *app) fmDeckAction(track *ui.Memo[*qqmusic.Track]) {
	pl := a.pl
	type actKey struct {
		signedIn bool
		hasTrack bool
		playing  bool
		starting bool
		dark     bool
	}
	ui.DynamicOn(func() actKey {
		a.viewRevision()
		_, starting := a.fmPendingScene()
		return actKey{
			signedIn: a.profile != nil,
			hasTrack: track.Get() != nil,
			playing:  pl.Playing(),
			starting: starting,
			dark:     a.pal.dark,
		}
	}, func(k actKey) {
		p := a.pal
		switch {
		case !k.signedIn:
			pillButton(iconUser, "登录后收听", p.accent, p.onAccent).
				Style(style.Height(36), style.Padding(0, 18), style.NoShrink(true)).
				OnClick(a.action(a.openLogin))
		case !k.hasTrack:
			label := "开始收听"
			if k.starting {
				label = "正在调频…"
			}
			pillButton(iconPlay, label, p.text, p.bg).
				Style(style.Height(36), style.Padding(0, 18), style.NoShrink(true)).
				OnClick(a.action(a.playFM))
		case !k.playing:
			pillButton(iconPlay, "继续播放", p.text, p.bg).
				Label("播放/暂停").Style(style.Height(36), style.Padding(0, 18), style.NoShrink(true)).
				OnClick(a.action(pl.TogglePlay))
		default:
			b := ui.ButtonBase().Key("fm-next").Label("下一首").Style(
				style.Height(34), style.Padding(0, 14), style.Gap(6), style.Radius(999), style.NoShrink(true),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(radixSage(p.dark, 3)), style.TextColor(p.text),
				style.Hover(style.Background(radixSage(p.dark, 4))),
				style.FocusVisible(style.Background(radixSage(p.dark, 4))),
				style.Pressed(style.Scale(0.96)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).OnClick(a.action(pl.Next))
			b.Children(func() {
				ui.Icon(iconNext).Style(style.Width(14), style.Height(14))
				ui.Text("下一首").Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
			})
		}
	})
}

// fmCover shows the crisp current FM cover (clickable to open Now Playing), or
// a clean jade radio emblem while idle.
func (a *app) fmCover(track *ui.Memo[*qqmusic.Track]) {
	c := ui.Current()
	scale := func() float32 {
		a.viewRevision()
		if c.Preferences().ReduceMotion {
			return 1
		}
		if track.Get() != nil && !a.pl.Playing() {
			return 0.95
		}
		return 1
	}
	ui.Box().Key("front").Style(
		style.Width(fmCoverSize), style.Height(fmCoverSize), style.NoShrink(true),
		style.Radius(12), style.Align(style.Center), style.Justify(style.Center),
		style.Dynamic(func() style.Attr {
			a.viewRevision()
			if !a.pal.dark {
				return style.Shadow(style.BoxShadow{Y: 10, Blur: 22, Spread: -8, Color: radixInk.Alpha(0.24)})
			}
			return style.Shadow(style.BoxShadow{Y: 12, Blur: 26, Spread: -8, Color: radixInk.Alpha(0.55)})
		}),
		style.Scale(scale), ui.Animate(&ui.Transition{
			Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 460 * time.Millisecond, Bounce: 0.2}},
			Pose:      true,
		}),
	).Children(func() {
		ui.DynamicOn(track.Get, func(tr *qqmusic.Track) {
			if tr == nil {
				ui.Box().Style(
					style.Width(style.Fill), style.Height(style.Fill), style.Radius(12),
					style.Align(style.Center), style.Justify(style.Center),
					ui.GradientFill(ui.LinearGradient{
						Angle: 135, Oklab: true, From: radixGreen(false, 9), To: radixGreen(true, 6),
					}),
				).Children(func() {
					ui.Icon(iconRadio).Style(style.Width(32), style.Height(32), style.TextColor(white.Alpha(0.92)))
				})
				return
			}
			ui.ButtonBase().Key(tr.ID).Label("打开正在播放").FocusRing(false).Style(
				style.Width(style.Fill), style.Height(style.Fill), style.Radius(12), style.Cursor(style.CursorPointer),
				style.Enter(style.Scale(0.94)), style.Pressed(style.Scale(0.97)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}),
			).OnClick(a.action(func() { a.setNowPlaying(true) })).
				Children(func() { a.coverFill(tr.Album.PicURL, 400, 12) })
		})
	})
}

// fmUpcomingPanel floats borderless beside the deck's main info (like dailyPicks)
// and keys on QueueVersion + play position so each row jumps to its live index.
func (a *app) fmUpcomingPanel() {
	type upKey struct {
		version uint64
		at      int
		dark    bool
	}
	ui.DynamicOn(func() upKey {
		a.viewRevision()
		_, at := a.pl.PlayOrder()
		return upKey{version: a.pl.QueueVersion(), at: at, dark: a.pal.dark}
	}, func(k upKey) {
		items := a.fmUpcoming(2)
		if len(items) == 0 {
			return
		}
		p := a.pal
		ui.Row().Key("fm-upcoming").Style(style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Box().Style(style.Width(1), style.Height(78), style.Background(p.hairline), style.Margin(0, 18, 0, 0))
			ui.Column().Style(style.Width(204), style.Gap(2)).Children(func() {
				ui.Text("即将播放").Style(
					style.Padding(0, 6, 3, 6), style.FontSize(11), style.FontWeight(650),
					style.LetterSpacing(0.3), style.TextColor(p.faint),
				)
				for i, item := range items {
					item := item
					row := ui.ButtonBase().Key(fmt.Sprintf("%d-%d", item.queueIndex, item.track.ID)).
						Label(item.track.Name).FocusRing(false).Style(
						style.Width(style.Fill), style.Padding(5, 6), style.Gap(9), style.Radius(9),
						style.Align(style.Center), style.Background(style.Transparent),
						style.Hover(style.Background(p.hover)),
						style.FocusVisible(style.Background(p.hover)),
						style.Pressed(style.Scale(0.98)),
						ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
					).OnClick(a.action(func() { a.pl.Jump(item.queueIndex) }))
					row.Children(func() {
						ui.Textf("%02d", i+1).Style(
							style.Width(16), style.NoShrink(true), style.FontSize(11), style.FontWeight(700),
							style.FontFeatures("tnum"), style.TextColor(p.faint),
						)
						ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(1)).Children(func() {
							musicText(item.track.Name).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true), style.Ellipsis("…"))
							musicText(item.track.ArtistNames()).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true), style.Ellipsis("…"))
						})
					})
				}
			})
		})
	})
}

// heartCard starts heart mode: songs like those the listener likes.
func (a *app) heartCard(p palette) {
	on := func() bool { a.viewRevision(); return a.pl.Radio() == heartRadio }
	ui.Row().Style(style.Padding(22, 26), style.Gap(20), style.Radius(18), style.Align(style.Center), style.Background(p.hover)).Children(func() {
		ui.Box().Style(style.Width(56), style.Height(56), style.Radius(16), style.Align(style.Center),
			style.Justify(style.Center), style.NoShrink(true), ui.GradientFill(ui.LinearGradient{
				Angle: 135, Oklab: true, From: radixGreen(false, 9), To: radixGreen(false, 10),
			}), style.TextColor(white)).Children(func() { ui.Icon(iconHeartFill).Style(style.Width(26), style.Height(26)) })
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text("从你喜欢的音乐出发").Style(style.FontSize(15), style.FontWeight(700))
			ui.Text("根据你红心过的歌曲，智能推荐风格相似的音乐，与你的喜欢穿插播放").Style(style.FontSize(12.5), style.TextColor(p.muted))
		})
		ui.Show(on, func() {
			pillButton(iconX, "退出心动模式", p.press.Over(p.bg), p.text).OnClick(a.action(a.exitRadio))
		})
		ui.DynamicOn(func() string {
			a.viewRevision()
			switch {
			case a.profile == nil:
				return "登录后开启"
			case on():
				return "正在播放"
			case a.radioStarting() == heartRadio:
				return "正在开启…"
			default:
				return "开启心动模式"
			}
		}, func(label string) {
			pillButton(iconHeartFill, label, p.accent, p.onAccent).OnClick(a.action(a.startHeartMode))
		})
	})
}
