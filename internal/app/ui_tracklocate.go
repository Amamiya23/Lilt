package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

const (
	trackRowHeight      = 54
	locateFlashDuration = 1500 * time.Millisecond
)

// trackLocateTarget is a playlist track a search jump is locating, waiting
// for that playlist's rows to render.
type trackLocateTarget struct {
	playlistID int64
	trackID    int64
}

// trackLocateFlash tints the located row briefly and fades it out.
type trackLocateFlash struct {
	playlistID int64
	trackID    int64
	start      time.Time
	duration   time.Duration
}

// hasPlaylist reports whether lists contains playlist id.
func hasPlaylist(lists []qqmusic.Playlist, id int64) bool {
	for i := range lists {
		if lists[i].ID == id {
			return true
		}
	}
	return false
}

// jumpToPlaylistTrack opens playlist playlistID at track trackID from search,
// promoting it to the sidebar root, and reveals its sidebar section when
// collapsed so the selected playlist is visible.
func (a *app) jumpToPlaylistTrack(playlistID, trackID int64) {
	a.trackLocate = &trackLocateTarget{playlistID: playlistID, trackID: trackID}
	if a.mineCollapsed && hasPlaylist(a.mine, playlistID) {
		a.mineCollapsed = false
	}
	if a.savedCollapsed && hasPlaylist(a.saved, playlistID) {
		a.savedCollapsed = false
	}
	a.switchRoot(route{page: pagePlaylist, id: playlistID})
}

// takeTrackLocate consumes the pending target when playlistID's loaded rows
// render, beginning the highlight and returning the track's row index.
func (a *app) takeTrackLocate(c *ui.Context, playlistID int64, tracks []qqmusic.Track) int {
	target := a.trackLocate
	if target == nil || target.playlistID != playlistID {
		return -1
	}
	a.trackLocate = nil
	index := -1
	for i := range tracks {
		if tracks[i].ID == target.trackID {
			index = i
			break
		}
	}
	if index >= 0 {
		a.locateFlash = trackLocateFlash{
			playlistID: playlistID,
			trackID:    target.trackID,
			start:      c.Now(),
			duration:   locateFlashDuration,
		}
	}
	return index
}

// listScrollState preserves the virtual row anchor when a page is revisited.
type listScrollState struct {
	scroll       *ui.ScrollState
	headerHeight float32
	visible      func() (int, int)
	bounds       func() ui.Rect
	scrollTo     func(int, s.Alignment, ...ui.Animation)
	mount        uint64
}

func (state *listScrollState) scrollState() *ui.ScrollState {
	if state.scroll == nil {
		state.scroll = ui.NewScrollState()
	}
	return state.scroll
}

func (state *listScrollState) Visible() (int, int) {
	if state.visible == nil {
		return 0, 0
	}
	return state.visible()
}

func (state *listScrollState) Bounds() ui.Rect {
	if state.bounds == nil {
		return ui.Rect{}
	}
	return state.bounds()
}

func (a *app) locateTrackButton(state *listScrollState, index int, header ui.Reader[float32], current ui.Reader[ui.Element], scrollTo func(int, s.Alignment, ...ui.Animation)) {
	c := ui.Current()
	rowTop := func() float32 {
		scrollY := state.scroll.Y()
		if row := current.Get(); row.Valid() {
			return row.LayoutBounds().Y
		}
		top, _ := pageInsets(c)
		return top + header.Get() + float32(index)*trackRowHeight - scrollY
	}
	ui.DynamicOn(func() int {
		top, bottom := pageInsets(c)
		height := c.Size().Get().Height
		h := header.Get()
		if h == 0 || height == 0 {
			return 0
		}
		y := rowTop()
		if y+trackRowHeight <= top {
			return -1
		}
		if y >= height-bottom {
			return 1
		}
		return 0
	}, func(direction int) {
		if direction == 0 {
			return
		}
		tip := "定位下方的当前歌曲"
		if direction < 0 {
			tip = "定位上方的当前歌曲"
		}
		_, bottom := a.insets()
		btnBottom := bottom + 20
		if a.selectionActive() {
			btnBottom = bottom + selectionActionBarClear + 2
		}
		in := s.Transform{Y: 6, Scale: 0.92}
		button := ui.ButtonBase().Key("locate-track").Style(
			s.Position(s.Absolute), s.Right(20), s.Bottom(btnBottom), s.Width(36), s.Height(36),
			s.Radius(999), s.Align(s.Center), s.Justify(s.Center), s.TextColor(radixGreen(a.pal.dark, 11)),
			s.FocusVisible(s.BorderWidth(1.5), s.BorderColor(radixGreen(a.pal.dark, 8))),
			s.Enter(s.Pose(in)), s.Exit(s.Pose(in)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Pose: true})).
			FocusRing(false).Label("定位当前歌曲").Tooltip(tip).Material(glass.Glass{Tint: locateGlassTint(a.pal.dark), Interactive: true})
		button.Children(func() { ui.Icon(iconLocate).Style(s.Width(16), s.Height(16)) })
		button.OnClick(func() {
			scrollTo(index+1, s.Center, ui.Smooth)
		})
	})
}
