package app

import (
	"slices"
	"testing"
	"time"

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
