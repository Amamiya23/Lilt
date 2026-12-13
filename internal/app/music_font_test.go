package app

import (
	"strings"
	"testing"
)

// A translated title must keep its punctuation and must not assign the original's script to a Han-only alias.
func TestMusicTitleScripts(t *testing.T) {
	for _, tc := range []struct{ title, lang string }{
		{"明日への手紙", "ja"},
		{"한올", "ko"},
		{"明日", ""},
		{"Vocal", ""},
	} {
		if got := musicLanguage(tc.title); got != tc.lang {
			t.Errorf("language for %q = %q, want %q", tc.title, got, tc.lang)
		}
	}
	for _, title := range []string{"明日への手紙（写给明天的信）", "널 닮은 사람만 찾고 있어 (Vocal 한올) (只是在寻找和你相似的人)"} {
		var joined strings.Builder
		for _, span := range musicSpans(title, 500) {
			joined.WriteString(span.Text)
		}
		if joined.String() != title {
			t.Errorf("shaping changed %q to %q", title, joined.String())
		}
	}
}
