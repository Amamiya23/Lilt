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

// suggestOption is one choice in the desktop search suggestions panel.
func (a *app) suggestOption(cb *ui.ComboboxParts, key, value, label string, choose func()) ui.Element {
	look := desktopSuggestLook
	// MyGo writes the option's value to the input before OnClick.
	return cb.Item(value).Key(key).Style(
		style.MinHeight(look.rowMinHeight), style.Padding(look.rowPaddingV, look.rowPaddingH),
		style.Gap(10), style.Radius(look.rowRadius), style.Align(style.Center),
		style.Checked(style.Background(a.pal.hover)),
	).Label(label).OnClick(a.action(choose))
}

// searchSuggestionRows fills panel with the search action, online suggestions
// and the listener's playlist matches for what is typed. Call it inside a
// Dynamic so arriving suggestions redraw the panel.
func (a *app) searchSuggestionRows(cb *ui.ComboboxParts, panel ui.Element) {
	a.viewRevision()
	look := desktopSuggestLook
	view := a.suggestionView()
	if view.query == "" {
		return
	}
	draft, q := view.draft, view.query
	panel.Label("搜索建议")
	a.suggestOption(cb, "query", q, "搜索“"+q+"”", func() { a.search(q) }).Children(func() {
		ui.Icon(iconSearch).Style(style.Width(look.iconSize), style.Height(look.iconSize), style.TextColor(a.pal.muted))
		ui.Text("搜索“"+q+"”").Style(style.FontSize(look.nameSize), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
	if !view.fresh {
		return
	}
	for _, sg := range view.items {
		value := draft
		if sg.route.page == pageSearch {
			value = sg.route.query
		}
		a.suggestOption(cb, sg.key, value, sg.kind+"："+sg.name, func() { a.openSuggestion(sg, q) }).Children(func() {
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
		a.suggestOption(cb, key, draft, label, func() { a.openSuggestionTrack(match, q) }).Children(func() {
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
	// cb.Popup (anchored to cb.Input) aligns cleanly under field with Align End.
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
			style.Grow(1), style.MinWidth(0), style.Height(40), style.Margin(-1, -1, -1, 0),
			style.BorderWidth(1), style.BorderColor(style.Transparent), style.Padding(0, 34, 0, 0), style.FontSize(14))
		ui.Show(func() bool { return a.searchDraft.Get() != "" }, func() {
			iconButton(iconX, 13, p.muted, "清除搜索").Style(
				style.Position(style.Absolute), style.Top(5), style.Right(4), style.Width(28), style.Height(28),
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
			ui.Dynamic(func() { a.searchSuggestionRows(cb, panel) })
		}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 8})
	})
}
