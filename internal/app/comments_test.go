package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Duplicate comments within and across pages display once while the server offset still advances.
func TestCommentPaginationSkipsDuplicateIDs(t *testing.T) {
	a := newTestApp()
	track := &qqmusic.Track{ID: 17}
	posted := make(chan func(), 1)
	a.postFn = func(fn func()) { posted <- fn }
	old := threadComments
	t.Cleanup(func() { threadComments = old })
	var offsets []int
	pages := [][]qqmusic.Comment{
		{{ID: 1}, {ID: 1}, {ID: 2}},
		{{ID: 2}, {ID: 3}, {ID: 3}},
		{{ID: 4}},
	}
	threadComments = func(thread string, offset, _ int) (*qqmusic.Comments, error) {
		if thread != "17" {
			t.Errorf("requested comments for %q, want song 17", thread)
		}
		i := len(offsets)
		offsets = append(offsets, offset)
		return &qqmusic.Comments{Latest: pages[i], More: i+1 < len(pages)}, nil
	}
	cs := a.commentsFor(track)
	for i := range pages {
		if i > 0 {
			a.loadComments()
		}
		select {
		case apply := <-posted:
			apply()
		case <-time.After(2 * time.Second):
			t.Fatal("comment request did not publish")
		}
	}
	var ids []int64
	for _, comment := range cs.latest {
		ids = append(ids, comment.ID)
	}
	if !slices.Equal(ids, []int64{1, 2, 3, 4}) || !slices.Equal(offsets, []int{0, 3, 6}) || cs.more {
		t.Fatalf("comment IDs=%v, offsets=%v, more=%v", ids, offsets, cs.more)
	}
}

// Comment timestamps format relative to now across seconds, hours, yesterday, and earlier years.
func TestCommentTime(t *testing.T) {
	now := time.Date(2026, 10, 25, 22, 0, 0, 0, time.Local)
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{now.Add(-20 * time.Second), "刚刚"},
		{now.Add(-42 * time.Minute), "42分钟前"},
		{now.Add(-5 * time.Hour), "17:00"},
		{now.Add(-23 * time.Hour), "昨天 23:00"},
		{time.Date(2026, 3, 8, 9, 0, 0, 0, time.Local), "3月8日"},
		{time.Date(2021, 4, 10, 9, 0, 0, 0, time.Local), "2021年4月10日"},
	} {
		if got := commentTime(c.t, now); got != c.want {
			t.Errorf("%v: %q, want %q", c.t, got, c.want)
		}
	}
}

// Leaving QQ's personal radio from Now Playing keeps its current song.
func TestExitQQRadio(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	a.pl.Cue([]qqmusic.Track{{ID: 1, Name: "晚风"}, {ID: 2, Name: "推荐的歌"}})
	a.pl.AttachRadio(fmRadio(qqmusic.FMDefault), func(got func([]qqmusic.Track)) {})
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("退出电台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Radio() != "" || a.pl.Current().ID != 1 || len(a.pl.Queue()) != 1 {
		t.Fatalf("radio %q, current %v, queue %d", a.pl.Radio(), a.pl.Current(), len(a.pl.Queue()))
	}
}
