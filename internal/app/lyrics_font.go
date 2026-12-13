package app

import (
	"cmp"
	"sync"
	"unicode"

	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
)

// Prefer full-width kana over the narrower UI variants used for menus.
var japaneseLyricsFont = sync.OnceValue(func() string {
	for _, name := range []string{"Noto Sans JP", "Noto Sans CJK JP", "Yu Gothic", "Hiragino Sans"} {
		for _, family := range cachedFontFamilies() {
			if family.Name == name {
				return name
			}
		}
	}
	return ""
})

type lyricFamilies struct {
	original, translation string
}

func (a *app) lyricFamilies(c *ui.Context, lang string) lyricFamilies {
	family := a.lyricsFamily(c)
	return lyricFamilies{original: a.originalLyricsFont(lang, family), translation: family}
}

func (a *app) originalLyricsFont(lang, family string) string {
	if lang == "ja" && a.settings.LyricsFont == "" {
		return cmp.Or(japaneseLyricsFont(), family)
	}
	return family
}

// Use Japanese font fallback for the whole original, including Han-only
// lines. Translations keep their own language and never influence detection.
func originalLyricsLanguage(lines []lyrics.Line) string {
	for _, line := range lines {
		for _, r := range line.Text {
			if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
				return "ja"
			}
		}
	}
	return ""
}

// lyricsFamily resolves the default to the current window's theme font.
func (a *app) lyricsFamily(c *ui.Context) string {
	if a.settings.LyricsFont != "" {
		return a.settings.LyricsFont
	}
	return c.Theme().Font
}
