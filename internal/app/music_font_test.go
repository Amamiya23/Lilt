package app

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func spanSignature(span ui.Span) string {
	return ui.ShapeRichText([]ui.Span{span}, s.FontSize(14), 0).Params.Spans
}

// A translated title must keep its punctuation, isolate Han-only aliases across
// brackets and slashes, and only boost Windows Gothic weights for medium text.
func TestMusicTitleScripts(t *testing.T) {
	origJP, origKR := japaneseFont, koreanFont
	japaneseFont = func() string { return "Yu Gothic" }
	koreanFont = func() string { return "Malgun Gothic" }
	defer func() {
		japaneseFont, koreanFont = origJP, origKR
	}()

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

	jpRegular := s.Font("Yu Gothic")
	jpMedium := s.Of(s.Font("Yu Gothic"), s.FontWeight(600))
	krMedium := s.Of(s.Font("Malgun Gothic"), s.FontWeight(600))
	plain := s.Attr{}

	type wantSpan struct {
		text  string
		style s.Attr
	}
	for _, tc := range []struct {
		title  string
		medium bool
		want   []wantSpan
	}{
		{
			title:  "明日への手紙（写给明天的信）",
			medium: true,
			want: []wantSpan{
				{"明日への手紙", jpMedium},
				{"（", plain},
				{"写给明天的信", plain},
				{"）", plain},
			},
		},
		{
			title:  "ヨルシカ / 夜鹿",
			medium: false,
			want: []wantSpan{
				{"ヨルシカ ", jpRegular},
				{"/", plain},
				{" 夜鹿", plain},
			},
		},
		{
			title:  "タイトル【TV动画片尾曲】",
			medium: true,
			want: []wantSpan{
				{"タイトル", jpMedium},
				{"【", plain},
				{"TV动画片尾曲", plain},
				{"】", plain},
			},
		},
		{
			title:  "널 닮은 사람만 찾고 있어 (Vocal 한올) (只是在寻找和你相似的人)",
			medium: true,
			want: []wantSpan{
				{"널 닮은 사람만 찾고 있어 ", krMedium},
				{"(", plain},
				{"Vocal 한올", krMedium},
				{")", plain},
				{" ", plain},
				{"(", plain},
				{"只是在寻找和你相似的人", plain},
				{")", plain},
			},
		},
	} {
		got := musicSpans(tc.title, tc.medium)
		var joined strings.Builder
		for _, span := range got {
			joined.WriteString(span.Text)
		}
		if joined.String() != tc.title {
			t.Fatalf("shaping changed %q to %q", tc.title, joined.String())
		}
		if len(got) != len(tc.want) {
			t.Fatalf("musicSpans(%q, %v) produced %d spans, want %d", tc.title, tc.medium, len(got), len(tc.want))
		}
		for i, want := range tc.want {
			if got[i].Text != want.text {
				t.Errorf("%q span %d text = %q, want %q", tc.title, i, got[i].Text, want.text)
				continue
			}
			gotSig := spanSignature(got[i])
			wantSig := spanSignature(ui.Span{Text: want.text, Style: want.style})
			if gotSig != wantSig {
				t.Errorf("%q span %q style = %q, want %q", tc.title, want.text, gotSig, wantSig)
			}
		}
	}

	// Trailing Chinese count in daily recommendation subtitle must not inherit the last artist's script.
	songs := []qqmusic.Track{
		{Artists: []qqmusic.Artist{{Name: "周杰伦"}}},
		{Artists: []qqmusic.Artist{{Name: "宇多田ヒカル"}}},
	}
	daily := dailyArtistSpans(songs)
	last := daily[len(daily)-1]
	if !strings.Contains(last.Text, "2") || strings.Contains(last.Text, "宇多田ヒカル") || last.Style != plain {
		t.Fatalf("expected a separate unstyled song count, got %+v", last)
	}
}
