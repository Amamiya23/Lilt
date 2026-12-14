package app

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Prefer full-width kana over the narrower UI variants used for menus.
var japaneseFont = preferredMusicFont("Noto Sans JP", "Noto Sans CJK JP", "Yu Gothic", "Hiragino Sans")
var koreanFont = preferredMusicFont("Noto Sans KR", "Noto Sans CJK KR", "Malgun Gothic", "Apple SD Gothic Neo")

func preferredMusicFont(names ...string) func() string {
	return sync.OnceValue(func() string {
		for _, name := range names {
			for _, family := range cachedFontFamilies() {
				if family.Name == name {
					return name
				}
			}
		}
		return ""
	})
}

func hasKana(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool {
		return unicode.In(r, unicode.Hiragana, unicode.Katakana)
	}) >= 0
}

func musicLanguage(text string) string {
	if hasKana(text) {
		return "ja"
	}
	if strings.IndexFunc(text, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) >= 0 {
		return "ko"
	}
	return ""
}

func musicFont(lang string) string {
	switch lang {
	case "ja":
		return japaneseFont()
	case "ko":
		return koreanFont()
	}
	return ""
}

// Keep the title and any inline translations in one truncatable text node.
// Each parenthesized/bracketed alias and each artist gets its own script decision.
func musicSpans(text string, medium bool) []ui.Span {
	if musicLanguage(text) == "" {
		return []ui.Span{{Text: text}}
	}
	var spans []ui.Span
	add := func(part string) {
		if part == "" {
			return
		}
		lang := musicLanguage(part)
		font := musicFont(lang)
		var attrs []s.Attr
		if font != "" {
			attrs = append(attrs, s.Font(font))
		}
		// The Windows Gothic families look lighter than surrounding medium text.
		if medium && (font == "Yu Gothic" || font == "Malgun Gothic" || (lang == "ko" && font == "")) {
			attrs = append(attrs, s.FontWeight(600))
		}
		spans = append(spans, ui.Span{Text: part, Style: s.Of(attrs...)})
	}
	start := 0
	for i, r := range text {
		if strings.ContainsRune("()（）[]【】/,、·", r) {
			add(text[start:i])
			start = i + utf8.RuneLen(r)
			add(text[i:start])
		}
	}
	add(text[start:])
	return spans
}

func musicText(text string) ui.Element {
	if musicLanguage(text) == "" {
		return ui.Text(text)
	}
	return ui.Spans(musicSpans(text, false))
}

func mediumMusicText(text string) ui.Element {
	if musicLanguage(text) == "" {
		return ui.Text(text).Style(s.FontWeight(500))
	}
	return ui.Spans(musicSpans(text, true)).Style(s.FontWeight(500))
}
