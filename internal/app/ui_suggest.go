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

const (
	// suggestDelay is how long typing pauses before suggestions are asked for.
	suggestDelay = 220 * time.Millisecond
	// suggestPlaylistTrackLimit caps playlist-track matches in the popup.
	suggestPlaylistTrackLimit = 4
	// suggestOnlineWithTracks is how many online suggestions share the popup
	// with playlist-track matches.
	suggestOnlineWithTracks = 6
)

// suggestState is what a search may be after, as its query is typed.
type suggestState struct {
	query          string // what they are for
	items          []suggestion
	playlistTracks []playlistTrackMatch // matching tracks in the listener's playlists
	loading        bool
	failed         bool
	timer          *time.Timer // waiting for typing to pause
	cancel         context.CancelFunc
	gen            uint64 // survives dismissal so an old reply cannot match a later identical query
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
	// The listener's own playlists match right away; online suggestions wait
	// for typing to pause.
	a.suggestMine(q, gen)
	if len([]rune(q)) > 60 {
		s.loading = false
		if len(s.playlistTracks) > 0 {
			a.refreshView()
		}
		return
	}
	if len(s.playlistTracks) > 0 {
		a.refreshView()
	}
	s.timer = time.AfterFunc(suggestDelay, func() {
		res, err := fetch(ctx, q)
		a.post(func() {
			a.finishSuggestions(gen, q, res, err)
		})
	})
}

// suggestMine matches q against the listener's loaded playlists immediately and
// silently loads the others, sharing in-flight reads with searchMine.
func (a *app) suggestMine(q string, gen uint64) {
	s := &a.suggestions
	if a.profile == nil {
		s.playlistTracks = nil
		return
	}
	epoch := a.plEpoch
	lists := make([]*qqmusic.Playlist, len(a.mine))
	names := make([]string, len(a.mine))
	pending := make([]*minePlaylistLoad, len(a.mine))
	var start []*minePlaylistLoad
	hasPending := false
	if a.mineLoads == nil {
		a.mineLoads = make(map[int64]*minePlaylistLoad)
	}
	for i, pl := range a.mine {
		names[i] = pl.Name
		if p := a.playlists[pl.ID]; p != nil {
			snapshot := *p
			if snapshot.Name == "" {
				snapshot.Name = pl.Name
			}
			lists[i] = &snapshot
			continue
		}
		load := a.mineLoads[pl.ID]
		if load == nil || !a.samePlaylistGen(pl.ID, load.epoch, load.gen) {
			load = &minePlaylistLoad{id: pl.ID, epoch: epoch, gen: a.plGen[pl.ID], done: make(chan struct{})}
			a.mineLoads[pl.ID] = load
			start = append(start, load)
		}
		pending[i] = load
		hasPending = true
	}
	if len(start) > 0 {
		a.loadMineDetails(start)
	}
	s.playlistTracks = playlistTrackMatches(lists, q, suggestPlaylistTrackLimit)
	if !hasPending {
		return
	}
	go func() {
		for i, load := range pending {
			if load == nil {
				continue
			}
			<-load.done
			if load.list == nil {
				continue
			}
			snapshot := *load.list
			if snapshot.Name == "" {
				snapshot.Name = names[i]
			}
			lists[i] = &snapshot
		}
		matches := playlistTrackMatches(lists, q, suggestPlaylistTrackLimit)
		a.post(func() {
			for _, load := range pending {
				if load == nil || a.mineLoads[load.id] != load {
					continue
				}
				delete(a.mineLoads, load.id)
				if load.list != nil && a.samePlaylistGen(load.id, load.epoch, load.gen) && a.playlists[load.id] == nil && len(a.playlists) < maxCachedPlaylists {
					snapshot := *load.list
					a.putPlaylist(&snapshot)
				}
			}
			if a.plEpoch != epoch || s.gen != gen || s.query != q {
				return
			}
			s.playlistTracks = matches
		})
	}()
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
		byKind["songs"] = append(byKind["songs"], suggestion{
			key: key, name: t.Name, detail: t.ArtistNames(), kind: "单曲",
			route: route{page: pageSearch, query: t.Name, kind: qqmusic.SearchSongs}, track: &t,
		})
	}
	for _, ar := range res.Artists {
		if ar.ID <= 0 {
			continue
		}
		byKind["artists"] = append(byKind["artists"], suggestion{
			key: suggestionKey("artist", ar.ID, ar.MID), name: ar.Name, kind: "歌手",
			route: route{page: pageArtist, id: ar.ID},
		})
	}
	for _, al := range res.Albums {
		if al.ID <= 0 {
			continue
		}
		byKind["albums"] = append(byKind["albums"], suggestion{
			key: suggestionKey("album", al.ID, al.MID), name: al.Name, detail: al.ArtistNames(), kind: "专辑",
			route: route{page: pageAlbum, id: al.ID},
		})
	}
	for _, pl := range res.Playlists {
		byKind["playlists"] = append(byKind["playlists"], suggestion{
			key: fmt.Sprint("playlist:", pl.ID), name: pl.Name, detail: pl.Creator.Nickname, kind: "歌单",
			route: route{page: pagePlaylist, id: pl.ID},
		})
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
	if !p.dark {
		pop := popoverColors(false)
		return style.Of(style.Padding(6), style.Radius(12), style.Background(pop.fill),
			style.BorderWidth(pop.border), style.BorderColor(pop.edge),
			style.Shadow(pop.shadow))
	}
	return style.Of(style.Padding(6), style.Radius(12), style.Background(p.bg),
		style.BorderWidth(1), style.BorderColor(p.hairline),
		style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: radixInk.Alpha(0.2)}))
}

// suggestionView is what a search suggestion panel shows for the current draft:
// the search action, the suggestions answered for the same query, and matches
// in the listener's playlists.
type suggestionView struct {
	draft, query    string
	fresh           bool // the suggestion reply is for query
	items           []suggestion
	tracks          []playlistTrackMatch
	loading, failed bool
}

func (a *app) suggestionView() suggestionView {
	draft := a.searchDraft.Get()
	q := strings.TrimSpace(draft)
	v := suggestionView{draft: draft, query: q}
	if q == "" || a.suggestions.query != q {
		return v
	}
	v.fresh = true
	v.items = a.suggestions.items
	v.tracks = a.suggestions.playlistTracks
	if len(v.tracks) > 0 && len(v.items) > suggestOnlineWithTracks {
		v.items = v.items[:suggestOnlineWithTracks]
	}
	v.loading, v.failed = a.suggestions.loading, a.suggestions.failed
	return v
}

// openSuggestion chooses an online suggestion: a song searches for it and is
// pinned first, while a page opens its page and remembers the typed query.
func (a *app) openSuggestion(sg suggestion, q string) {
	if sg.route.page == pageSearch {
		a.searchFor(sg.route)
		if d := a.searches[sg.route]; d != nil {
			d.pinned = sg.track
			a.resolvePinnedTrack(d, sg.track)
		}
		return
	}
	a.rememberSearch(q)
	a.dismissSuggestions()
	if a.mobile {
		a.mobilePrepareSuggestionNav(q)
	}
	a.open(sg.route)
}

// openSuggestionTrack chooses a matching song in one of the listener's
// playlists, opening that playlist at the song.
func (a *app) openSuggestionTrack(match playlistTrackMatch, q string) {
	a.rememberSearch(q)
	a.dismissSuggestions()
	if a.mobile {
		a.mobilePrepareSuggestionNav(q)
		a.mobileJumpToPlaylistTrack(match.playlistID, match.track.ID)
		return
	}
	a.jumpToPlaylistTrack(match.playlistID, match.track.ID)
}

// suggestLook is how a desktop suggestion row is sized and set.
type suggestLook struct {
	rowMinHeight             float32
	rowPaddingV, rowPaddingH float32
	rowRadius                float32
	nameSize, detailSize     float32
	kindSize, iconSize       float32
}

var desktopSuggestLook = suggestLook{
	rowMinHeight: 36, rowPaddingV: 6, rowPaddingH: 10, rowRadius: 7,
	nameSize: 13, detailSize: 11.5, kindSize: 11.5, iconSize: 13,
}

type suggestEntry struct {
	key    string
	row    ui.Element
	choose func()
}

type desktopSuggestMenu struct {
	input     *ui.TextInputElement
	open      *ui.Signal[bool]
	activeKey *ui.Signal[string]
	entries   []suggestEntry
	seen      string
}

func (m *desktopSuggestMenu) close(draft string) {
	m.seen = draft
	m.open.Set(false)
	m.activeKey.Set("")
}

func (m *desktopSuggestMenu) move(dir int) {
	if len(m.entries) == 0 {
		return
	}
	at := -1
	cur := m.activeKey.Peek()
	for i, e := range m.entries {
		if e.key == cur {
			at = i
			break
		}
	}
	switch {
	case at < 0 && dir > 0:
		at = 0
	case at < 0:
		at = len(m.entries) - 1
	default:
		at = min(max(at+dir, 0), len(m.entries)-1)
	}
	m.activeKey.Set(m.entries[at].key)
}

func (m *desktopSuggestMenu) active() (suggestEntry, bool) {
	cur := m.activeKey.Peek()
	for _, e := range m.entries {
		if e.key == cur {
			return e, true
		}
	}
	return suggestEntry{}, false
}

// suggestOption is one choice in the desktop search suggestions panel.
func (a *app) suggestOption(menu *desktopSuggestMenu, glide *hoverGlideTarget, key, label string, choose func()) ui.Element {
	look := desktopSuggestLook
	row := ui.Row().Key(key).Role(ui.RoleOption).Label(label).
		Checked(func() bool { return menu.activeKey.Get() == key }).
		Style(
			style.MinHeight(look.rowMinHeight), style.Padding(look.rowPaddingV, look.rowPaddingH),
			style.Gap(10), style.Radius(look.rowRadius), style.Align(style.Center),
		)
	run := a.action(func() {
		menu.close(a.searchDraft.Peek())
		choose()
	})
	menu.entries = append(menu.entries, suggestEntry{key: key, row: row, choose: run})
	row.OnHover(func(in bool) {
		if in {
			menu.activeKey.Set(key)
		}
	})
	row.OnClick(run)
	ui.Watch(func() bool { return menu.activeKey.Get() == key }, func(active, _ bool) {
		if active {
			glide.current.Set(hoverGlideRow{row: row, active: true})
			menu.input.ActiveDescendant(row)
		} else if glide.current.Peek().row == row {
			glide.current.Set(hoverGlideRow{})
		}
	})
	ui.OnCleanup(func() {
		if glide.current.Peek().row == row {
			glide.current.Set(hoverGlideRow{})
		}
	})
	return row
}

// searchSuggestionRows fills panel with the search action, online suggestions
// and the listener's playlist matches for what is typed. Call it inside a
// Dynamic so arriving suggestions redraw the panel.
func (a *app) searchSuggestionRows(menu *desktopSuggestMenu, glide *hoverGlideTarget, panel ui.Element) {
	a.viewRevision()
	look := desktopSuggestLook
	view := a.suggestionView()
	if view.query == "" {
		return
	}
	q := view.query
	panel.Label("搜索建议")
	a.suggestOption(menu, glide, "query", "搜索“"+q+"”", func() { a.search(q) }).Children(func() {
		ui.Icon(iconSearch).Style(style.Width(look.iconSize), style.Height(look.iconSize), style.TextColor(a.pal.muted))
		ui.Text("搜索“"+q+"”").Style(style.FontSize(look.nameSize), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
	if !view.fresh {
		return
	}
	for _, sg := range view.items {
		a.suggestOption(menu, glide, sg.key, sg.kind+"："+sg.name, func() { a.openSuggestion(sg, q) }).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				musicText(sg.name).Style(style.FontSize(look.nameSize), style.SingleLine(true))
				if sg.detail != "" {
					musicText(sg.detail).Style(style.FontSize(look.detailSize), style.TextColor(a.pal.muted), style.SingleLine(true))
				}
			})
			ui.Text(sg.kind).Style(style.FontSize(look.kindSize), style.TextColor(a.pal.faint))
		})
	}
	if len(view.tracks) == 0 {
		return
	}
	ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(a.pal.hairline), style.Margin(4, 6))
	ui.Text("歌单歌曲").Style(style.FontSize(look.kindSize), style.FontWeight(600), style.TextColor(a.pal.faint),
		style.Padding(6, 10, 2, 10))
	for _, match := range view.tracks {
		label := match.track.Name + "（" + match.playlistName + "）"
		key := fmt.Sprintf("playlist-track:%d:%d", match.playlistID, match.track.ID)
		a.suggestOption(menu, glide, key, label, func() { a.openSuggestionTrack(match, q) }).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				musicText(match.track.Name).Style(style.FontSize(look.nameSize), style.SingleLine(true), style.Ellipsis("…"))
				if artists := match.track.ArtistNames(); artists != "" {
					musicText(artists).Style(style.FontSize(look.detailSize), style.TextColor(a.pal.muted),
						style.SingleLine(true), style.Ellipsis("…"))
				}
			})
			musicText(match.playlistName).Style(style.FontSize(look.kindSize), style.TextColor(a.pal.faint),
				style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(140), style.Shrink(1), style.MinWidth(0))
		})
	}
}

// Keep the editor mounted while tabs and result pages change.
func (a *app) searchField() {
	if a.searchDraft == nil {
		a.searchDraft = ui.NewSignal(a.query)
	}
	p := a.pal
	restBg, hoverBg, focusBg := radixInk.Alpha(0.038), radixInk.Alpha(0.06), radixPaper
	restBorder, hoverBorder := radixInk.Alpha(0.06), radixInk.Alpha(0.10)
	if p.dark {
		restBg, hoverBg, focusBg = radixPaper.Alpha(0.055), radixPaper.Alpha(0.085), radixSage(true, 2)
		restBorder, hoverBorder = radixPaper.Alpha(0.085), radixPaper.Alpha(0.13)
	}
	// Keep the input flush with field's top, bottom and trailing edges so
	// the suggestion popover (anchored to input) aligns cleanly under field with Align End.
	field := ui.Row().Key("search-field").Style(
		style.Grow(1), style.MinWidth(0), style.Height(40), style.Padding(0, 0, 0, 14), style.Gap(8), style.Radius(999), style.Align(style.Center),
		style.Background(restBg), style.BorderWidth(1), style.BorderColor(restBorder),
		style.Hover(style.Background(hoverBg), style.BorderColor(hoverBorder)),
		style.FocusWithin(style.Background(focusBg), style.BorderColor(p.accent.Alpha(0.52)),
			style.Shadow(style.BoxShadow{Spread: 2, Color: p.accent.Alpha(0.15)})),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Shadow: true}))
	field.Children(func() {
		ui.Icon(iconSearch).Style(style.Width(16), style.Height(16), style.TextColor(func() style.Color {
			if field.FocusWithin() {
				return p.text
			}
			if strings.TrimSpace(a.searchDraft.Get()) != "" {
				return p.muted
			}
			return p.faint
		}))
		input := ui.TextInputBase(a.searchDraft).Placeholder("搜索")
		input.Role(ui.RoleComboBox)
		menu := &desktopSuggestMenu{
			input:     input,
			open:      ui.NewSignal(false),
			activeKey: ui.NewSignal(""),
			seen:      a.searchDraft.Peek(),
		}
		clearSearch := func() {
			menu.close("")
			a.dismissSuggestions()
			a.show(route{page: pageSearch})
			a.searchBox.Focus()
		}
		// Undo can restore the draft without firing the input's OnChange.
		ui.Watch(a.searchDraft.Get, func(q, _ string) {
			a.query = q
			if q == menu.seen {
				return
			}
			menu.seen = q
			if !a.searchBox.Focused() {
				return
			}
			if strings.TrimSpace(q) == "" {
				menu.open.Set(false)
				menu.activeKey.Set("")
				return
			}
			menu.open.Set(true)
			menu.activeKey.Set("query")
		})
		input.OnClick(func() {
			if !menu.open.Peek() && strings.TrimSpace(a.searchDraft.Peek()) != "" {
				menu.open.Set(true)
				menu.activeKey.Set("query")
			}
		})
		input.OnFocus(func(on bool) {
			if !on {
				menu.close(a.searchDraft.Peek())
			}
		})
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown, ui.KeyUp:
				if !menu.open.Peek() {
					if strings.TrimSpace(a.searchDraft.Peek()) == "" {
						return false
					}
					menu.open.Set(true)
					menu.activeKey.Set("query")
					return true
				}
				if k.Key == ui.KeyDown {
					menu.move(1)
				} else {
					menu.move(-1)
				}
				return true
			case ui.KeyEnter:
				if menu.open.Peek() {
					if e, ok := menu.active(); ok {
						e.choose()
						return true
					}
				}
			case ui.KeyEscape:
				if menu.open.Peek() {
					menu.close(a.searchDraft.Peek())
					return true
				}
			}
			return false
		})
		input.OnSubmit(a.action(func() {
			q := a.searchDraft.Peek()
			if strings.TrimSpace(q) == "" {
				clearSearch()
				return
			}
			menu.close(q)
			a.search(q)
		}))
		a.searchInput = input
		input.Key("search").Ref(&a.searchBox).Label("搜索输入框").Style(
			style.Grow(1), style.MinWidth(0), style.Height(40), style.Margin(-1, -1, -1, 0),
			style.BorderWidth(1), style.BorderColor(style.Transparent), style.Padding(0, 34, 0, 0), style.FontSize(14))
		ui.Show(func() bool { return a.searchDraft.Get() != "" }, func() {
			iconButton(iconX, 13, p.muted, "清除搜索").Style(
				style.Position(style.Absolute), style.Top(5), style.Right(4), style.Width(28), style.Height(28),
			).OnClick(a.action(clearSearch))
		})
		ui.OnCleanup(a.dismissSuggestions)
		ui.Watch(func() string {
			if menu.open.Get() && a.searchBox.Focused() {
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
		ui.PopoverBase(input.Element, menu.open, func(panel ui.Element) {
			panel.Role(ui.RoleListBox).KeepFocus().Label("搜索建议").Style(
				searchPanelStyle(a.pal),
				style.Width(func() style.Length { return style.Px(field.Size().Get().Width) }),
			)
			input.Controls(panel)
			glide := hoverGlide(panel, a.pal.hover, desktopSuggestLook.rowRadius, listHoverGlideDuration, 0, 0)
			ui.OnCleanup(func() {
				menu.entries = nil
				glide.current.Set(hoverGlideRow{})
			})
			ui.Dynamic(func() {
				menu.entries = menu.entries[:0]
				a.searchSuggestionRows(menu, glide, panel)
			})
		}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 8})
	})
}
