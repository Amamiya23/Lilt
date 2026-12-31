package app

import (
	"math/rand/v2"
	"slices"
	"strings"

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

func fmIconName(scene qqmusic.FMScene) string {
	switch scene.Mode {
	case qqmusic.FMDefault:
		return "radio"
	case qqmusic.FMExplore:
		return "compass"
	case qqmusic.FMFamiliar:
		return "heart"
	}
	name := strings.ToLower(strings.TrimSpace(scene.Name))
	has := func(keys ...string) bool {
		for _, key := range keys {
			if strings.Contains(name, key) {
				return true
			}
		}
		return false
	}
	switch {
	case has("默认", "推荐"):
		return "radio"
	case has("探索", "发现"):
		return "compass"
	case has("熟悉", "心动", "喜欢"):
		return "heart"
	case has("专注", "学习", "工作", "办公"):
		return "focus"
	case has("放假", "假期", "假日", "周末", "度假"):
		return "beach-umbrella"
	case has("旅行", "通勤", "出行", "驾驶", "开车", "旅途", "公路"):
		return "plane"
	case has("深夜", "emo", "失眠", "夜晚", "午夜", "晚安", "睡眠", "睡觉"):
		return "moon-star"
	case has("提神", "运动", "健身", "跑步", "能量", "活力", "燃"):
		return "zap"
	case has("放松", "治愈", "冥想", "休闲", "助眠", "舒缓"):
		return "waves"
	case has("咖啡", "下午茶", "茶馆", "午后"):
		return "coffee"
	case has("dj", "舞曲", "蹦迪", "动感"):
		return "disc"
	case has("热门", "热歌", "飙升", "爆款"):
		return "flame"
	case has("新歌", "新碟", "新品", "新声"):
		return "sparkles"
	case has("粤语", "港乐", "粤"):
		return "mic"
	case has("kpop", "韩流", "韩国", "韩语"):
		return "star"
	case has("r&b", "rnb", "灵魂", "蓝调"):
		return "headphones"
	case has("小众", "宝藏", "独立", "indie"):
		return "gem"
	case has("年代", "金曲", "怀旧", "复古", "老歌", "时光"):
		return "clock"
	case has("lofi", "lo-fi", "低保真"):
		return "coffee"
	case has("ai", "尝鲜", "科技", "未来", "实验"):
		return "wand"
	case has("经典", "翻唱", "再绎", "致敬"):
		return "history"
	case has("欧美", "western", "英文", "国际", "海外"):
		return "globe"
	case has("国风", "古风", "中式", "民乐", "古韵"):
		return "mountain"
	case has("古典", "classical", "钢琴", "器乐"):
		return "music"
	case has("电音", "电子", "edm", "舞池"):
		return "audio-lines"
	case has("说唱", "rap", "hiphop", "嘻哈"):
		return "mic"
	case has("摇滚", "rock", "金属", "朋克"):
		return "zap"
	case has("爵士", "jazz"):
		return "coffee"
	case has("轻音乐", "纯音乐", "轻听"):
		return "waves"
	case has("民谣", "folk"):
		return "music"
	case has("流行", "pop"):
		return "star"
	case has("acg", "二次元", "动漫", "游戏"):
		return "sparkles"
	}
	return "music"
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
