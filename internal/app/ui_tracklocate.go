package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const trackRowHeight = 54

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
		in := s.Transform{Y: 6, Scale: 0.92}
		button := ui.ButtonBase().Key("locate-track").Style(
			s.Position(s.Absolute), s.Right(20), s.Bottom(bottom+20), s.Width(36), s.Height(36),
			s.Radius(999), s.Align(s.Center), s.Justify(s.Center), s.TextColor(radixGreen(a.pal.dark, 11)),
			s.FocusVisible(s.BorderWidth(1.5), s.BorderColor(radixGreen(a.pal.dark, 8))),
			s.Enter(s.Pose(in)), s.Exit(s.Pose(in)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Pose: true})).
			FocusRing(false).Label("定位当前歌曲").Tooltip(tip).Material(glass.Glass{Interactive: true})
		button.Children(func() { ui.Icon(iconLocate).Style(s.Width(16), s.Height(16)) })
		button.OnClick(func() {
			scrollTo(index+1, s.Center, ui.Smooth)
		})
	})
}
