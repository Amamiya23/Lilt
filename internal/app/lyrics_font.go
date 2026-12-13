package app

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
)

type lyricFamilies struct {
	original, translation string
}

func (a *app) lyricFamilies(c *ui.Context, lang string) lyricFamilies {
	family := a.lyricsFamily(c)
	return lyricFamilies{original: a.originalLyricsFont(lang, family), translation: family}
}

func (a *app) originalLyricsFont(lang, family string) string {
	if lang == "ja" && a.settings.LyricsFont == "" {
		return cmp.Or(japaneseFont(), family)
	}
	return family
}

// Use Japanese font fallback for the whole original, including Han-only
// lines. Translations keep their own language and never influence detection.
func originalLyricsLanguage(lines []lyrics.Line) string {
	for _, line := range lines {
		if hasKana(line.Text) {
			return "ja"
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
