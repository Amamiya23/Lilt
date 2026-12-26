package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"lilt/internal/qqmusic"
)

// A late free membership result used to leave paid songs clickable in an open list.
func TestPaidSongRowMembership(t *testing.T) {
	for _, device := range []string{"desktop", "mobile"} {
		t.Run(device, func(t *testing.T) {
			a := newTestApp()
			stubPlayerLoads(a)
			a.mobile = device == "mobile"
			a.route = route{page: pageRecent}
			a.profile = &qqmusic.Profile{UserID: 9}
			a.membership = membershipState{userID: 9, loading: true}
			a.recent = []recentPlay{
				{Track: qqmusic.Track{ID: 1, Name: "Paid song", PaidPlay: true}},
				{Track: qqmusic.Track{ID: 2, Name: "Free song"}},
				{Track: qqmusic.Track{ID: 3, Name: "Last song"}},
			}
			w, h := float32(1180), float32(800)
			if a.mobile {
				w, h = 390, 844
			}
			tt := ui.NewTester(a.view, w, h)
			defer tt.Close()
			tt.Advance(time.Second)
			rev := a.viewRevision()
			if !a.acceptMembership(9, 0, qqmusic.MembershipFree, nil) || a.viewRevision() == rev {
				t.Fatal("membership did not refresh visible tracks")
			}
			tt.Frame()
			if err := tt.Click("Paid song"); err != nil {
				t.Fatal(err)
			}
			if len(a.pl.Queue()) != 0 {
				t.Fatal("paid row started playback")
			}
			if err := tt.Click("Last song"); err != nil {
				t.Fatal(err)
			}
			if q := a.pl.Queue(); len(q) != 3 || q[0].ID != 1 || a.pl.Current() == nil || a.pl.Current().ID != 3 {
				t.Fatalf("unexpected queue %v or current %v", q, a.pl.Current())
			}
			a.pl.Next()
			if a.pl.Current().ID != 2 {
				t.Fatal("next did not skip blocked song")
			}
			a.pl.Prev()
			if a.pl.Current().ID != 3 {
				t.Fatal("previous did not skip blocked song")
			}
		})
	}
}

// Account restrictions must not leak into purchased songs or local files.
func TestPaidPlayAccess(t *testing.T) {
	a := newTestApp()
	tr := qqmusic.Track{ID: 1, PaidPlay: true, Album: qqmusic.Album{ID: 2}}
	local := localPlayableTrack(tr)
	if a.canPlay(&tr) || !a.canPlay(&local) {
		t.Fatal("guest access")
	}
	a.profile = &qqmusic.Profile{UserID: 9}
	for _, level := range []qqmusic.Membership{qqmusic.MembershipUnknown, qqmusic.MembershipGreen, qqmusic.MembershipSuper, qqmusic.MembershipMusicPack, qqmusic.MembershipFree} {
		a.membership = membershipState{userID: 9, level: level, loaded: true}
		if a.canPlay(&tr) != (level != qqmusic.MembershipFree) {
			t.Errorf("level %s", level)
		}
	}
	d := &purchasedData{}
	d.appendPage([]qqmusic.Track{tr}, nil)
	a.purchased[purchasedSongs] = d
	if !a.canPlay(&tr) {
		t.Fatal("owned song blocked")
	}
	a.purchased[purchasedSongs] = nil
	d = &purchasedData{}
	d.appendPage(nil, []qqmusic.AlbumProfile{{Album: tr.Album}})
	a.purchased[purchasedAlbums] = d
	if !a.canPlay(&tr) {
		t.Fatal("owned album blocked")
	}

	unavailable := qqmusic.Track{ID: 3, Unavailable: true}
	localUnavailable := localPlayableTrack(unavailable)
	a.membership = membershipState{userID: 9, level: qqmusic.MembershipSuper, loaded: true}
	if a.canPlay(&unavailable) {
		t.Fatal("unavailable catalog track was playable for paid account")
	}
	if !a.canPlay(&localUnavailable) {
		t.Fatal("local copy of unavailable track was blocked")
	}
}
