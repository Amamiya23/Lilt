package player

import (
	"slices"
	"testing"
	"time"

	"lilt/internal/qqmusic"
)

// Undo preserves the playing stream, original queue and the separate shuffled play order.
func TestRemoveUpcomingUndo(t *testing.T) {
	for _, shuffled := range []bool{false, true} {
		p := &Player{}
		tracks := []qqmusic.Track{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 2}}
		p.Cue(tracks)
		if shuffled {
			p.shuffle = true
			p.order = []int{2, 3, 0, 4, 1}
			p.track = &p.queue[2]
		}
		p.Hold(17 * time.Second)
		p.indexRadioQueue()
		current, order := p.Current(), slices.Clone(p.order)
		if p.RemoveUpcoming(order[0]) != nil || p.RemoveUpcoming(-1) != nil {
			t.Fatal("accepted a non-pending track")
		}
		undo := p.RemoveUpcoming(1)
		if undo == nil || p.radioIDs[2] != 1 {
			t.Fatal("did not remove one occurrence")
		}
		second := p.RemoveUpcoming(2)
		if second == nil || p.radioIDs[4] != 0 {
			t.Fatal("second removal lost its position")
		}
		second()
		beforeQueue, beforeOrder := p.Queue(), p.order
		original := slices.Clone(beforeOrder)
		undo()
		undo()
		if !slices.Equal(p.order, order) || p.radioIDs[2] != 2 || p.radioIDs[4] != 1 || len(p.queue) != len(tracks) {
			t.Fatalf("restored order %v, radio %v", p.order, p.radioIDs)
		}
		for i, tr := range p.queue {
			if tr.ID != tracks[i].ID {
				t.Fatalf("restored track %d at %d", tr.ID, i)
			}
		}
		if beforeQueue[1].ID != 3 || !slices.Equal(beforeOrder, original) {
			t.Fatal("undo mutated a published slice")
		}
		if p.Current() != current || !p.Playing() || p.Position() != 17*time.Second || p.at != 0 {
			t.Fatal("undo disturbed playback")
		}
	}
}

// Undo stays after a newly advanced track, and cannot put a stale song in another queue.
func TestRemoveUpcomingSession(t *testing.T) {
	p := &Player{}
	p.Cue([]qqmusic.Track{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}})
	undo := p.RemoveUpcoming(1)
	p.at, p.track = 1, &p.queue[1]
	undo()
	if !slices.Equal(p.order, []int{0, 2, 1, 3}) || p.Current().ID != 3 || p.at != 1 {
		t.Fatalf("history changed: %v", p.order)
	}
	undo = p.RemoveUpcoming(1)
	p.Cue([]qqmusic.Track{{ID: 3}, {ID: 5}})
	version := p.QueueVersion()
	undo()
	if p.QueueVersion() != version || len(p.queue) != 2 {
		t.Fatal("undo crossed a queue replacement")
	}
}
