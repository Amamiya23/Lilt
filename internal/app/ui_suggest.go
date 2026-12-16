package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// suggestDelay is how long typing pauses before suggestions are asked for.
const suggestDelay = 220 * time.Millisecond

// suggestState is what a search may be after, as its query is typed.
type suggestState struct {
	query   string // what they are for
	items   []suggestion
	loading bool
	failed  bool
	timer   *time.Timer // waiting for typing to pause
	cancel  context.CancelFunc
	gen     uint64 // survives dismissal so an old reply cannot match a later identical query
}

// suggestion is a page a query may be after: a song's search, or an
// artist's, album's or playlist's page.
type suggestion struct {
	key          string // its option in the popup
	name, detail string
	kind         string
	route        route
	track        *qqmusic.Track
}

// suggest asks for suggestions for q, once typing pauses.
func (a *app) suggest(q string) {
	s := &a.suggestions
	if q == s.query {
		return
	}
	a.dismissSuggestions()
	s.query, s.loading = q, true
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	gen, fetch := s.gen, searchSuggest
	s.timer = time.AfterFunc(suggestDelay, func() {
		res, err := fetch(ctx, q)
		a.post(func() {
			a.finishSuggestions(gen, q, res, err)
		})
	})
}

func (a *app) finishSuggestions(gen uint64, q string, res qqmusic.Suggestions, err error) {
	s := &a.suggestions
	if gen != s.gen || q != s.query {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.timer, s.cancel, s.loading, s.failed = nil, nil, false, err != nil
	s.items = suggestionList(res)
}

func (a *app) dismissSuggestions() {
	s := &a.suggestions
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.cancel != nil {
		s.cancel()
	}
	*s = suggestState{gen: s.gen + 1}
}

// suggestionList is the first ten suggestions, the kinds in the order
// QQ Music ranks them.
func suggestionList(res qqmusic.Suggestions) []suggestion {
	byKind := map[string][]suggestion{}
	for _, t := range res.Songs {
		key := suggestionKey("song", t.ID, t.MID)
		if key == "" {
			continue
		}
		byKind["songs"] = append(byKind["songs"], suggestion{key, t.Name, t.ArtistNames(), "单曲",
			route{page: pageSearch, query: t.Name, kind: qqmusic.SearchSongs}, &t})
	}
	for _, ar := range res.Artists {
		if ar.ID <= 0 {
			continue
		}
		byKind["artists"] = append(byKind["artists"], suggestion{suggestionKey("artist", ar.ID, ar.MID), ar.Name, "", "歌手",
			route{page: pageArtist, id: ar.ID}, nil})
	}
	for _, al := range res.Albums {
		if al.ID <= 0 {
			continue
		}
		byKind["albums"] = append(byKind["albums"], suggestion{suggestionKey("album", al.ID, al.MID), al.Name, al.ArtistNames(), "专辑",
			route{page: pageAlbum, id: al.ID}, nil})
	}
	for _, pl := range res.Playlists {
		byKind["playlists"] = append(byKind["playlists"], suggestion{fmt.Sprint("playlist:", pl.ID), pl.Name, pl.Creator.Nickname, "歌单",
			route{page: pagePlaylist, id: pl.ID}, nil})
	}
	var out []suggestion
	for _, kind := range append(res.Order, "songs", "artists", "albums", "playlists") {
		out = append(out, byKind[kind]...)
		delete(byKind, kind) // listed once, if also in the order
	}
	return out[:min(len(out), 10)]
}

func suggestionKey(kind string, id int64, mid string) string {
	if mid != "" {
		return kind + ":mid:" + mid
	}
	if id > 0 {
		return fmt.Sprint(kind, ":id:", id)
	}
	return ""
}

func searchPanelStyle(p palette) style.Attr {
	return style.Of(style.Padding(6), style.Radius(12), style.Background(p.bg),
		style.BorderWidth(1), style.BorderColor(p.hairline),
		style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: radixInk.Alpha(0.2)}))
}

// Keep the editor mounted while tabs and result pages change.
func (a *app) searchField() {
	if a.searchDraft == nil {
		a.searchDraft = ui.NewSignal(a.query)
	}
	p := a.pal
	restBg, hoverBg, focusBg := radixSage(false, 3), radixSage(false, 4), radixPaper
	restBorder, hoverBorder := radixInk.Alpha(0.065), radixInk.Alpha(0.11)
	if p.dark {
		restBg, hoverBg, focusBg = radixPaper.Alpha(0.055), radixPaper.Alpha(0.085), radixSage(true, 2)
		restBorder, hoverBorder = radixPaper.Alpha(0.085), radixPaper.Alpha(0.13)
	}
	// Keep the input flush with field's top, bottom and trailing edges so
	// cb.Popup (anchored to cb.Input) aligns cleanly under field with Align End.
	field := ui.Row().Key("search-field").Style(
		style.Width(420), style.Shrink(1), style.MinWidth(0), style.Height(28), style.Padding(0, 0, 0, 11), style.Gap(6), style.Radius(999), style.Align(style.Center),
		style.Background(restBg), style.BorderWidth(1), style.BorderColor(restBorder),
		style.Hover(style.Background(hoverBg), style.BorderColor(hoverBorder)),
		style.FocusWithin(style.Background(focusBg), style.BorderColor(p.accent.Alpha(0.52)),
			style.Shadow(style.BoxShadow{Spread: 2, Color: p.accent.Alpha(0.15)})),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Shadow: true}))
	field.Children(func() {
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(func() style.Color {
			if field.FocusWithin() {
				return p.text
			}
			if strings.TrimSpace(a.searchDraft.Get()) != "" {
				return p.muted
			}
			return p.faint
		}))
		cb := ui.ComboboxBase(a.searchDraft)
		clearSearch := func() {
			cb.Close()
			a.dismissSuggestions()
			a.show(route{page: pageSearch})
			a.searchBox.Focus()
		}
		input := cb.Input.Placeholder("搜索")
		// Undo can restore the draft without firing the input's OnChange.
		ui.Watch(a.searchDraft.Get, func(q, _ string) { a.query = q })
		input.OnSubmit(a.action(func() {
			q := a.searchDraft.Peek()
			if strings.TrimSpace(q) == "" {
				clearSearch()
				return
			}
			cb.Close()
			a.search(q)
		}))
		a.searchInput = input
		input.PopoverMenu(func(m *ui.Menu) {
			m.Style(searchPanelStyle(p), style.MinWidth(132), style.TextColor(p.text))
			m.ItemStyle(style.MinHeight(32), style.Padding(6, 10), style.Radius(7), style.FontSize(13))
			m.SeparatorStyle(style.Background(p.hairline), style.Margin(4, 6))
			m.EditItems()
		})
		input.Key("search").Ref(&a.searchBox).Label("搜索输入框").Style(
			style.Grow(1), style.MinWidth(0), style.Height(28), style.Margin(-1, -1, -1, 0),
			style.BorderWidth(1), style.BorderColor(style.Transparent), style.Padding(0, 30, 0, 0), style.FontSize(13))
		ui.Show(func() bool { return a.searchDraft.Get() != "" }, func() {
			iconButton(iconX, 11, p.muted, "清除搜索").Style(
				style.Position(style.Absolute), style.Top(2), style.Right(3), style.Width(22), style.Height(22),
			).OnClick(a.action(clearSearch))
		})
		ui.OnCleanup(a.dismissSuggestions)
		ui.Watch(func() string {
			if cb.Open() && a.searchBox.Focused() {
				return strings.TrimSpace(a.searchDraft.Get())
			}
			return ""
		}, func(q, _ string) {
			if q != "" {
				a.suggest(q)
			} else if a.suggestions.query != "" {
				a.dismissSuggestions()
			}
		})
		cb.Popup(func(panel ui.Element) {
			panel.Style(searchPanelStyle(p), style.Width(func() style.Length { return style.Px(field.Size().Get().Width) }))
			ui.Dynamic(func() {
				a.viewRevision()
				draft := a.searchDraft.Get()
				q := strings.TrimSpace(draft)
				option := func(key, value, label string, choose func()) ui.Element {
					// MyGo writes the option's value to the input before OnClick.
					return cb.Item(value).Key(key).Style(style.MinHeight(36), style.Padding(6, 10), style.Gap(10),
						style.Radius(7), style.Align(style.Center), style.Checked(style.Background(p.hover))).Label(label).
						OnClick(a.action(choose))
				}
				if q == "" {
					return
				}
				panel.Label("搜索建议")
				option("query", q, "搜索“"+q+"”", func() { a.search(q) }).Children(func() {
					ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted))
					ui.Text("搜索“"+q+"”").Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
				if a.suggestions.query == q {
					for _, sg := range a.suggestions.items {
						value := draft
						if sg.route.page == pageSearch {
							value = sg.route.query
						}
						option(sg.key, value, sg.kind+"："+sg.name, func() {
							if sg.route.page == pageSearch {
								a.searchFor(sg.route)
								if d := a.searches[sg.route]; d != nil {
									d.pinned = sg.track
								}
								return
							}
							a.rememberSearch(q)
							a.dismissSuggestions()
							a.open(sg.route)
						}).Children(func() {
							ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								musicText(sg.name).Style(style.FontSize(13), style.SingleLine(true))
								if sg.detail != "" {
									musicText(sg.detail).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
								}
							})
							ui.Text(sg.kind).Style(style.FontSize(11.5), style.TextColor(p.faint))
						})
					}
				}
			})
		}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 8})
	})
}
