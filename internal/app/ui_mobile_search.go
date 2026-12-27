package app

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	mobileSuggestActionHeight = float32(46)
	mobileSuggestMinHeight    = float32(48)
)

// mobileSuggestState is the inline suggestion surface on the mobile Search
// page. active is decoupled from input focus so scrolling can dismiss the soft
// keyboard while keeping the suggestion list open for browsing.
type mobileSuggestState struct {
	active      bool         // inline suggestion mode is open
	focused     bool         // search input currently holds keyboard focus
	query       string       // last trimmed query, to avoid spurious scroll resets
	stale       []suggestion // previous online suggestions shown while the next query loads
	hi          int          // hardware-keyboard highlighted row, -1 for none
	scroll      *ui.ScrollState
	resumeDraft string // draft restored when returning from a suggestion-opened entity page
}

func (a *app) mobileSearchActive() bool {
	return a.mobile && a.route.page == pageSearch && !a.nowPlaying && (a.mobileSuggest.active || a.mobileSuggest.focused)
}

func (a *app) mobileHideDock() bool {
	return a.mobileSearchActive() || a.selectionActive()
}

func (a *app) mobileSearchSuggestionsOpen() bool {
	if !a.mobile || a.route.page != pageSearch || a.nowPlaying || !a.mobileSuggest.active || a.searchDraft == nil {
		return false
	}
	return strings.TrimSpace(a.searchDraft.Peek()) != ""
}

func (a *app) mobileSuggestChanged(q string) {
	trimmed := strings.TrimSpace(q)
	if trimmed == a.mobileSuggest.query {
		return
	}
	a.mobileSuggest.query = trimmed
	a.mobileSuggest.hi = -1
	a.mobileSuggest.scroll = nil
	if trimmed != "" && (a.mobileSuggest.active || a.mobileSuggest.focused) {
		a.mobileSuggest.active = true
		a.suggest(trimmed)
	} else {
		a.mobileSuggest.stale = nil
		if a.suggestions.query != "" {
			a.dismissSuggestions()
		}
	}
	a.refreshView()
}

func (a *app) mobileSuggestFocus(on bool) {
	a.mobileSuggest.focused = on
	a.mobileSuggest.hi = -1
	if on {
		a.mobileSuggest.active = true
		q := ""
		if a.searchDraft != nil {
			q = strings.TrimSpace(a.searchDraft.Peek())
		}
		a.mobileSuggest.query = q
		if q != "" {
			a.suggest(q)
		}
	} else if a.searchDraft == nil || strings.TrimSpace(a.searchDraft.Peek()) == "" {
		// On an empty field, blurring returns to the idle landing state.
		// With a non-empty draft, keep active true so scrolling can hide the
		// soft keyboard without collapsing the suggestion list.
		a.mobileSuggest.active = false
		a.mobileSuggest.stale = nil
		a.dismissSuggestions()
	}
	a.refreshView()
}

// mobileSuggestLeave clears live suggestion state when leaving the Search page
// while preserving resumeDraft for Back navigation from an entity page.
func (a *app) mobileSuggestLeave() {
	a.mobileSuggest.active = false
	a.mobileSuggest.focused = false
	a.mobileSuggest.hi = -1
	a.mobileSuggest.scroll = nil
	a.mobileSuggest.stale = nil
	a.mobileSuggest.query = ""
}

func (a *app) mobileSuggestReset() {
	a.mobileSuggest = mobileSuggestState{hi: -1}
}

func (a *app) mobilePrepareSuggestionNav(q string) {
	a.mobileSuggest.resumeDraft = strings.TrimSpace(q)
	a.mobileSuggestLeave()
	a.mobileBlurSearch()
}

// mobileRestoreSuggestionDraft reopens the typed suggestions when Back returns
// to Search from an artist, album or playlist chosen in suggestions.
func (a *app) mobileRestoreSuggestionDraft() bool {
	draft := strings.TrimSpace(a.mobileSuggest.resumeDraft)
	if draft == "" {
		return false
	}
	a.mobileSuggest.resumeDraft = ""
	a.query = draft
	if a.searchDraft != nil {
		a.searchDraft.Set(draft)
	}
	a.mobileSuggest.active = true
	a.mobileSuggest.focused = false
	a.mobileSuggest.hi = -1
	a.mobileSuggest.scroll = nil
	a.mobileSuggest.query = draft
	a.suggest(draft)
	return true
}

func (a *app) mobileSearchSubmit(input *ui.TextInputElement) {
	if strings.TrimSpace(a.searchDraft.Peek()) == "" {
		a.mobileClearSearch(input)
		return
	}
	a.search(a.searchDraft.Peek())
}

func (a *app) mobileClearSearch(input *ui.TextInputElement) {
	a.mobileSuggest.active = true
	a.mobileSuggest.hi = -1
	a.mobileSuggest.scroll = nil
	a.mobileSuggest.stale = nil
	a.mobileSuggest.query = ""
	a.mobileSuggest.resumeDraft = ""
	a.dismissSuggestions()
	a.show(route{page: pageSearch})
	input.Focus()
}

// mobileCancelSearch exits suggestion mode, hides the soft keyboard, and
// aligns the search input text with the page currently shown beneath it.
func (a *app) mobileCancelSearch() {
	a.mobileSuggestReset()
	a.dismissSuggestions()
	a.mobileBlurSearch()
	if a.route.page == pageSearch && a.searchDraft != nil && a.searchDraft.Peek() != a.route.query {
		a.query = a.route.query
		a.searchDraft.Set(a.route.query)
	}
	a.refreshView()
}

func (a *app) mobileBlurSearch() {
	if a.mobile && a.searchBox.Focused() {
		a.searchFocus.Focus()
	}
}

func (a *app) mobileSuggestionItems(view suggestionView) (items []suggestion, stale bool) {
	if view.fresh && (!view.loading || len(view.items) > 0) {
		return view.items, false
	}
	if len(a.mobileSuggest.stale) == 0 {
		return nil, false
	}
	items = a.mobileSuggest.stale
	if len(view.tracks) > 0 && len(items) > suggestOnlineWithTracks {
		items = items[:suggestOnlineWithTracks]
	}
	return items, true
}

func (a *app) mobileSuggestionActions(q string, items []suggestion, tracks []playlistTrackMatch) []func() {
	if q == "" {
		return nil
	}
	actions := make([]func(), 0, 1+len(items)+len(tracks))
	actions = append(actions, func() { a.search(q) })
	for _, sg := range items {
		actions = append(actions, func() { a.openSuggestion(sg, q) })
	}
	for _, match := range tracks {
		actions = append(actions, func() { a.openSuggestionTrack(match, q) })
	}
	return actions
}

func (a *app) mobileSuggestKey(k ui.TextKey) bool {
	if k.Mods != 0 {
		return false
	}
	if k.Key == ui.KeyEscape && a.mobileSearchActive() {
		a.mobileCancelSearch()
		return true
	}
	if !a.mobileSearchSuggestionsOpen() {
		return false
	}
	view := a.suggestionView()
	items, _ := a.mobileSuggestionItems(view)
	actions := a.mobileSuggestionActions(view.query, items, view.tracks)
	switch k.Key {
	case ui.KeyDown:
		if len(actions) == 0 {
			return true
		}
		if a.mobileSuggest.hi < 0 {
			a.mobileSuggest.hi = 0
		} else if a.mobileSuggest.hi < len(actions)-1 {
			a.mobileSuggest.hi++
		}
		a.refreshView()
		return true
	case ui.KeyUp:
		if len(actions) == 0 {
			return true
		}
		if a.mobileSuggest.hi < 0 {
			a.mobileSuggest.hi = len(actions) - 1
		} else if a.mobileSuggest.hi > 0 {
			a.mobileSuggest.hi--
		}
		a.refreshView()
		return true
	case ui.KeyEnter:
		if idx := a.mobileSuggest.hi; idx >= 0 && idx < len(actions) {
			a.mobileSuggest.hi = -1
			actions[idx]()
			return true
		}
	}
	return false
}

// mobileHighlightTerms returns lowercased rune slices to highlight in
// suggestion labels, preferring the full query before individual words.
func mobileHighlightTerms(query string) [][]rune {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	lowerRunes := func(str string) []rune {
		out := []rune(str)
		for i, r := range out {
			out[i] = unicode.ToLower(r)
		}
		return out
	}
	terms := [][]rune{lowerRunes(q)}
	if fields := strings.Fields(q); len(fields) > 1 {
		for _, f := range fields {
			terms = append(terms, lowerRunes(f))
		}
	}
	return terms
}

// mobileSuggestText renders text with music-script font selection and tints
// occurrences matching query in accent.
func mobileSuggestText(text, query string, medium bool, accent s.Color) ui.Element {
	terms := mobileHighlightTerms(query)
	base := musicSpans(text, medium)
	if len(terms) == 0 {
		if medium {
			return mediumMusicText(text)
		}
		return musicText(text)
	}
	var out []ui.Span
	matched := false
	hiStyle := func(st s.Attr) s.Attr {
		return s.Of(st, s.TextColor(accent), s.FontWeight(600))
	}
	for _, sp := range base {
		runes := []rune(sp.Text)
		if len(runes) == 0 {
			continue
		}
		lower := make([]rune, len(runes))
		for i, r := range runes {
			lower[i] = unicode.ToLower(r)
		}
		start := 0
		for i := 0; i < len(runes); {
			matchLen := 0
			for _, term := range terms {
				n := len(term)
				if n == 0 || n <= matchLen || i+n > len(lower) {
					continue
				}
				ok := true
				for j := range n {
					if lower[i+j] != term[j] {
						ok = false
						break
					}
				}
				if ok {
					matchLen = n
				}
			}
			if matchLen > 0 {
				if i > start {
					out = append(out, ui.Span{Text: string(runes[start:i]), Style: sp.Style})
				}
				out = append(out, ui.Span{Text: string(runes[i : i+matchLen]), Style: hiStyle(sp.Style)})
				matched = true
				i += matchLen
				start = i
				continue
			}
			i++
		}
		if start < len(runes) {
			out = append(out, ui.Span{Text: string(runes[start:]), Style: sp.Style})
		}
	}
	if !matched {
		if medium {
			return mediumMusicText(text)
		}
		return musicText(text)
	}
	el := ui.Spans(out)
	if medium {
		el.Style(s.FontWeight(500))
	}
	return el
}

// mobileSearchSuggestions replaces the mobile search tabs and results while
// suggestion mode is active, laying a unified, typography-first list inline in
// the page so online candidates and playlist matches share one calm visual weight.
func (a *app) mobileSearchSuggestions() {
	p := a.pal
	view := a.suggestionView()
	if view.query == "" {
		a.setPageScroll(nil)
		return
	}
	if view.fresh && !view.loading && !view.failed {
		a.mobileSuggest.stale = a.suggestions.items
	}
	q := view.query
	items, stale := a.mobileSuggestionItems(view)
	actions := a.mobileSuggestionActions(q, items, view.tracks)
	if a.mobileSuggest.scroll == nil {
		a.mobileSuggest.scroll = ui.NewScrollState()
	}
	scroll := a.mobileSuggest.scroll
	a.setPageScroll(scroll)
	ui.Watch(scroll.Y, func(y, prev float32) {
		if abs32(y-prev) > 1 && a.mobileSuggest.focused && a.mobileSuggest.hi < 0 {
			a.mobileBlurSearch()
		}
	})
	hi := a.mobileSuggest.hi
	if hi >= len(actions) {
		hi = -1
	}
	accentText := radixGreen(p.dark, 11)
	idx := 0

	itemButton := func(key, label string, minH, padV float32, body func()) {
		i := idx
		idx++
		b := ui.ButtonBase().Key(key).Label(label).KeepFocus().FocusRing(false).Style(
			s.MinHeight(minH), s.Width(s.Fill), s.Padding(padV, 10), s.Radius(10),
			s.Gap(12), s.Align(s.Center), s.Pressed(s.Background(p.press)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Colors: true}),
		)
		if i == hi {
			b.Style(s.Background(p.hover))
			b.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
		if i < len(actions) {
			b.OnClick(a.action(actions[i]))
		}
		b.Children(body)
	}
	textRow := func(key, label, title, detail string, highlight bool, trailing func()) {
		itemButton(key, label, mobileSuggestMinHeight, 8, func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				var titleEl ui.Element
				if highlight {
					titleEl = mobileSuggestText(title, q, true, accentText)
				} else {
					titleEl = mediumMusicText(title)
				}
				titleEl.Style(s.FontSize(15), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(p.text))
				if detail != "" {
					var detailEl ui.Element
					if highlight {
						detailEl = mobileSuggestText(detail, q, false, accentText)
					} else {
						detailEl = musicText(detail)
					}
					detailEl.Style(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(p.muted))
				}
			})
			if trailing != nil {
				trailing()
			}
		})
	}
	divider := func(top, bottom float32) {
		ui.Box().Style(s.Width(s.Fill), s.Padding(top, 10, bottom, 10), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(p.hairline))
		})
	}

	safe := ui.Current().SafeArea()
	ui.ScrollView().Key("mobile-search-suggestions").KeepFocus().TrackScroll(scroll).Scrollbars(false).Style(
		s.Grow(1), s.MinHeight(0),
		s.Dynamic(func() s.Attr {
			in := safe.Get()
			return s.Padding(in.Top+mobileSearchFieldHeight+4, 8, in.Bottom+16, 8)
		}),
	).Children(func() {
		itemButton("query", "搜索“"+q+"”", mobileSuggestActionHeight, 8, func() {
			ui.Icon(iconSearch).Style(s.Width(15), s.Height(15), s.TextColor(accentText), s.NoShrink(true))
			mediumMusicText("搜索“"+q+"”").Style(
				s.FontSize(15), s.SingleLine(true), s.Ellipsis("…"),
				s.TextColor(accentText), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			)
		})

		if len(items) > 0 || len(view.tracks) > 0 || (view.fresh && (view.loading || view.failed)) {
			divider(2, 4)
		}

		renderOnline := func() {
			for _, sg := range items {
				sg := sg
				textRow(sg.key, sg.kind+"："+sg.name, sg.name, sg.detail, !stale, func() {
					ui.Text(sg.kind).Style(s.FontSize(12), s.TextColor(p.faint), s.NoShrink(true))
				})
			}
		}
		if stale {
			ui.Column().Style(s.Width(s.Fill), s.Opacity(0.55)).Children(renderOnline)
		} else {
			renderOnline()
		}

		if view.fresh && len(items) == 0 && len(view.tracks) == 0 {
			switch {
			case view.loading:
				ui.Text("正在搜索建议…").Style(s.FontSize(13), s.TextColor(p.faint), s.Padding(12, 10))
			case view.failed:
				ui.ButtonBase().Label("重试搜索建议").KeepFocus().FocusRing(false).Style(
					s.Height(44), s.Width(s.Fill), s.Padding(0, 10), s.Radius(10),
					s.Align(s.Center), s.Justify(s.Start), s.Pressed(s.Background(p.press)),
				).OnClick(a.action(func() {
					a.dismissSuggestions()
					a.suggest(q)
				})).Children(func() {
					ui.Text("搜索建议加载失败，轻触重试").Style(s.FontSize(13), s.TextColor(p.muted))
				})
			}
		}

		if len(view.tracks) > 0 {
			if len(items) > 0 {
				divider(6, 2)
			}
			ui.Text("歌单歌曲").Style(
				s.FontSize(12), s.FontWeight(600), s.LetterSpacing(0.3),
				s.TextColor(p.faint), s.Padding(8, 10, 4, 10), s.NoShrink(true),
			)
			for _, match := range view.tracks {
				match := match
				artists := match.track.ArtistNames()
				textRow(
					fmt.Sprintf("playlist-track:%d:%d", match.playlistID, match.track.ID),
					match.track.Name+"（"+match.playlistName+"）",
					match.track.Name, artists, true,
					func() {
						ui.Box().Style(
							s.Padding(2, 8), s.Radius(999), s.NoShrink(true), s.MaxWidth(120),
							s.Background(func() s.Color {
								if p.dark {
									return radixSage(true, 3)
								}
								return p.hover
							}),
						).Children(func() {
							musicText(match.playlistName).Style(
								s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"),
								s.TextColor(radixSage(p.dark, 11)),
							)
						})
					},
				)
			}
		}
	})
}

// mobileSearchHistory renders recent and hot searches edge-to-edge beneath the
// floating search field and registers its scroll state with the page scrim.
func (a *app) mobileSearchHistory() {
	p := a.pal
	history := a.settings.SearchHistory
	hot := a.hotSearches.items
	if len(hot) > 20 {
		hot = hot[:20]
	}
	if len(history) == 0 && len(hot) == 0 {
		a.setPageScroll(nil)
		return
	}
	both := len(history) > 0 && len(hot) > 0
	isHot := len(history) == 0 || both && a.hotSearches.selected
	state := a.pageState().scroll
	if isHot {
		if a.hotSearches.scroll == nil {
			a.hotSearches.scroll = ui.NewScrollState()
		}
		state = a.hotSearches.scroll
	}
	a.setPageScroll(state)
	safe := ui.Current().SafeArea()
	ui.ScrollView().Key(state).TrackScroll(state).Scrollbars(false).Style(
		s.Grow(1), s.MinHeight(0),
		s.Dynamic(func() s.Attr {
			in := safe.Get()
			bottom := a.mobileBottomInset() + in.Bottom
			if a.mobileSearchActive() {
				bottom = in.Bottom + 16
			}
			return s.Padding(in.Top+mobileSearchFieldHeight+8, 12, bottom, 12)
		}),
	).Children(func() {
		ui.Row().Style(s.Height(46), s.Align(s.Center), s.Padding(0, 8, 0, 12), s.Gap(6)).Children(func() {
			if both {
				for i, label := range []string{"最近搜索", "热门搜索"} {
					hotTab := i == 1
					selected := hotTab == isHot
					b := ui.ButtonBase().Label(label).AccessSelected(selected).Style(s.Padding(7, 13), s.Radius(16), s.TextColor(p.muted), s.Hover(s.Background(p.hover)))
					if selected {
						b.Style(s.Background(p.accent.Alpha(.12)), s.TextColor(radixGreen(p.dark, 11)))
					}
					b.OnClick(a.action(func() { a.hotSearches.selected = hotTab })).Children(func() {
						ui.Text(label).Style(s.FontSize(14), s.FontWeight(600))
					})
				}
			} else {
				title := "最近搜索"
				if isHot {
					title = "热门搜索"
				}
				ui.Text(title).Style(s.FontSize(18), s.FontWeight(600))
			}
			if !isHot {
				ui.Box().Style(s.Grow(1))
				ui.ButtonBase().Label("清空搜索历史").Style(s.Width(29), s.Height(29), s.Align(s.Center), s.Justify(s.Center)).
					OnClick(a.action(a.clearSearchHistory)).Children(func() {
					ui.Text("清空").Style(s.TextColor(p.muted), s.FontSize(13))
				})
			}
		})
		noop := func(ui.Element) {}
		if isHot {
			a.hotSearchRows(hot, false, noop)
		} else {
			a.recentSearchRows(history, noop)
		}
	})
}
