package app

import (
	"slices"
	"testing"
	"testing/synctest"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Overlapping purchased pages keep first-seen records and leave already queued snapshot elements intact.
func TestPurchasedAppendPageDeduplicates(t *testing.T) {
	d := &purchasedData{songs: make([]qqmusic.Track, 0, 8)}
	d.appendPage([]qqmusic.Track{{ID: 1, Name: "original"}, {MID: "only-mid"}}, nil)
	snapshot := d.songs
	d.appendPage([]qqmusic.Track{{ID: 1, Name: "duplicate"}, {MID: "only-mid"}, {ID: 2}, {ID: 2}}, nil)
	if len(d.songs) != 3 || &d.songs[0] != &snapshot[0] || snapshot[0].Name != "original" || d.songs[2].ID != 2 {
		t.Errorf("overlapping songs replaced the published prefix or added duplicates: %+v", d.songs)
	}

	d = &purchasedData{albums: []qqmusic.AlbumProfile{{ID: 1}, {MID: "only-mid"}}}
	d.appendPage(nil, []qqmusic.AlbumProfile{{ID: 1}, {MID: "only-mid"}, {ID: 2}, {ID: 2}})
	if len(d.albums) != 3 || d.albums[2].ID != 2 {
		t.Errorf("overlapping albums added duplicates: %+v", d.albums)
	}
}

// The ordered purchase writer drops replaced snapshots but keeps pending writes for another account.
func TestPurchasedWriterCoalescesPerAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		oldWrite := writePurchasedCache
		defer func() { writePurchasedCache = oldWrite }()
		release := make(chan struct{})
		var wrote []int64
		writePurchasedCache = func(job purchasedCacheWrite) {
			if job.uid == 10 && len(job.songs) == 1 {
				<-release
			}
			wrote = append(wrote, job.songs[len(job.songs)-1].ID)
		}
		var writer purchasedCacheWriter
		cache := &player.Cache{}
		submit := func(uid int64, songs ...qqmusic.Track) {
			writer.submit(purchasedCacheWrite{cache: cache, tab: purchasedSongs, uid: uid, songs: songs})
		}
		submit(10, qqmusic.Track{ID: 1})
		synctest.Wait()
		submit(10, qqmusic.Track{ID: 1}, qqmusic.Track{ID: 2})
		submit(20, qqmusic.Track{ID: 10})
		submit(10, qqmusic.Track{ID: 1}, qqmusic.Track{ID: 2}, qqmusic.Track{ID: 3})
		close(release)
		writer.wait()
		if !slices.Equal(wrote, []int64{1, 3, 10}) {
			t.Errorf("wrote snapshots ending in %v, want [1 3 10]", wrote)
		}
	})
}
