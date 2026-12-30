package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func recentEntry(id, sec int64) recentPlay {
	return recentPlay{Track: qqmusic.Track{ID: id, Name: "测试歌曲", Duration: 30000}, PlayedAt: time.Unix(sec, 0)}
}

func checkRecentIDs(t *testing.T, entries []recentPlay, want ...int64) {
	t.Helper()
	var ids []int64
	for _, e := range entries {
		ids = append(ids, e.Track.ID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("got %v, want %v", ids, want)
	}
}

// Cloud removal drops confirmed plays but keeps a more recent local replay and local files.
func TestRecentCloudReconcile(t *testing.T) {
	h := recentHistory{Local: []recentPlay{recentEntry(1, 100), recentEntry(2, 99), recentEntry(-1, 90), recentEntry(4, 85)}}
	h.replaceCloud(qqmusic.RecentSnapshot{Version: 120, Songs: []recentPlay{recentEntry(3, 110), recentEntry(2, 99), recentEntry(1, 95)}})
	checkRecentIDs(t, h.merged(), 3, 1, 2, -1, 4)
	h.replaceCloud(qqmusic.RecentSnapshot{Version: 130, Songs: []recentPlay{recentEntry(5, 125)}})
	checkRecentIDs(t, h.merged(), 5, 1, -1, 4)
	h.replaceCloud(qqmusic.RecentSnapshot{Version: 140})
	checkRecentIDs(t, h.merged(), 1, -1, 4)
}

func recentSyncFixture(t *testing.T) (*app, chan func()) {
	t.Helper()
	a, _ := recentTestApp(t)
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }
	a.profile = &qqmusic.Profile{UserID: 101}
	a.profileVerified = true
	a.selectRecentAccount()
	oldFetch, oldDelete := fetchRecentSongs, deleteRecentSongs
	fetchRecentSongs = func(context.Context, int64, int64, int) (*qqmusic.RecentSnapshot, error) { return nil, nil }
	deleteRecentSongs = func(context.Context, int64, []int64, bool) error { return errors.New("offline") }
	t.Cleanup(func() { a.recentWrites.wait(); fetchRecentSongs, deleteRecentSongs = oldFetch, oldDelete })
	return a, posts
}

// Reopening uses the persisted version. An old request cannot fill a different account's list.
func TestRecentAccountCacheAndSwitch(t *testing.T) {
	a, posts := recentSyncFixture(t)
	a.recordRecent(qqmusic.Track{ID: -7})
	fetchRecentSongs = func(_ context.Context, uid, v int64, n int) (*qqmusic.RecentSnapshot, error) {
		if uid != 101 || n != recentLimit {
			t.Errorf("wrong owner or limit: %d %d", uid, n)
		}
		return &qqmusic.RecentSnapshot{Version: 22, Songs: []recentPlay{recentEntry(42, 20)}}, nil
	}
	a.load(route{page: pageRecent})
	wait(t, posts, "recent load")()
	checkRecentIDs(t, a.recent, -7, 42)
	a.refreshRecent()
	late := wait(t, posts, "old account response")
	a.profile = &qqmusic.Profile{UserID: 102}
	a.selectRecentAccount()
	late()
	checkRecentIDs(t, a.recent)
	a.recordRecent(qqmusic.Track{ID: 8})
	a.recentWrites.wait()
	b := newTestApp()
	b.loadRecent()
	b.profile = &qqmusic.Profile{UserID: 101}
	b.selectRecentAccount()
	defer b.recentWrites.wait()
	checkRecentIDs(t, b.recent, -7, 42)
	if b.recentSync.accounts[101].Cloud.Version != 22 {
		t.Fatal("lost snapshot version")
	}
	b.postFn = a.postFn
	b.profileVerified = true
	fetchRecentSongs = func(_ context.Context, uid, v int64, n int) (*qqmusic.RecentSnapshot, error) {
		if v != 22 {
			t.Errorf("reopened with version %d", v)
		}
		return nil, nil
	}
	b.refreshRecent()
	wait(t, posts, "unchanged snapshot")()
	checkRecentIDs(t, b.recent, -7, 42)
	b.setPlayHistorySync(false)
	checkRecentIDs(t, b.recent, -7)
}

// Failed deletes leave the displayed history intact. Local files never enter the RPC.
func TestRecentCloudRemove(t *testing.T) {
	a, posts := recentSyncFixture(t)
	a.setLocalRecent([]recentPlay{recentEntry(7, 10), recentEntry(-3, 9), recentEntry(8, 8)})
	tracks := a.recentTracks()[:2]
	a.removeRecentTracks(tracks)
	wait(t, posts, "failed removal")()
	wait(t, posts, "refresh after failure")()
	checkRecentIDs(t, a.recent, 7, -3, 8)
	deleteRecentSongs = func(_ context.Context, uid int64, ids []int64, all bool) error {
		if uid != 101 || all || !slices.Equal(ids, []int64{7}) {
			t.Errorf("delete %d %v %v", uid, ids, all)
		}
		return nil
	}
	a.removeRecentTracks(tracks)
	wait(t, posts, "remove")()
	wait(t, posts, "refresh")()
	checkRecentIDs(t, a.recent, 8)
}

// Cloud clearing must require confirmation; cancellation leaves both sources untouched.
func TestRecentCloudClearConfirmation(t *testing.T) {
	a, posts := recentSyncFixture(t)
	a.route = route{page: pageRecent}
	a.setLocalRecent([]recentPlay{recentEntry(7, 10)})
	calls := make(chan bool, 1)
	deleteRecentSongs = func(_ context.Context, uid int64, ids []int64, all bool) error {
		calls <- all && uid == 101 && len(ids) == 0
		return nil
	}
	tt := ui.NewTester(a.view, 1180, 800)
	defer tt.Close()
	click := func(label string) {
		t.Helper()
		tt.Advance(300 * time.Millisecond)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("清空历史")
	click("取消")
	if a.recentSync.deleting || len(calls) != 0 || len(a.recent) != 1 {
		t.Fatal("cancellation deleted recent songs")
	}
	click("清空历史")
	click("确认清空")
	if !wait(t, calls, "clear request") {
		t.Fatal("wrong clear scope")
	}
	wait(t, posts, "clear callback")()
	wait(t, posts, "refresh")()
	checkRecentIDs(t, a.recent)
}
