package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// The mobile library profile shows membership as a plain secondary line without
// aggregate counts, while settings still shows the tier and expiry.
func TestMobileLibraryProfileMembershipStatus(t *testing.T) {
	fakeMembership(t)
	asked := make(chan struct{}, 4)
	userMembership = func() (qqmusic.Membership, error) {
		asked <- struct{}{}
		return qqmusic.MembershipSuper, nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.mobile = true
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "Amamiya"}
	a.mine = []qqmusic.Playlist{
		{ID: 7, Name: "我喜欢", SpecialType: 5, TrackCount: 12},
		{ID: 10, Name: "通勤", TrackCount: 18},
	}
	a.saved = []qqmusic.Playlist{{ID: 20, Name: "收藏歌单", TrackCount: 30}}
	a.likedAlbums = &likedAlbumData{page: paged{loaded: true}}
	a.switchRoot(route{page: pageLibrary})

	wait(t, asked, "mobile library membership")
	gen := a.membership.gen
	a.acceptMembership(9, gen, qqmusic.MembershipSuper, nil)
	a.acceptMembershipExpiry(9, gen, qqmusic.MembershipSuper, "2027-06-30", nil)
	a.refreshMembership()

	tt := ui.NewTester(a.view, 390, 844)
	tt.SetInsets(24, 0, 20, 0)
	tt.Frame()
	if _, ok := tt.Find("我的主页"); ok {
		t.Fatal("mobile library should not expose 我的主页 button")
	}
	if _, ok := tt.Find("设置"); !ok {
		t.Fatal("mobile library should still offer settings")
	}
	if !tt.HasText("Amamiya") {
		t.Fatal("mobile library profile lost the nickname")
	}
	if tt.HasText("· 2 个歌单") || tt.HasText("喜欢 12 首") {
		t.Fatal("mobile library profile kept aggregate counts")
	}
	if !tt.HasExactText("超级会员") {
		t.Fatal("mobile library profile did not show the membership status")
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("超级会员") || !tt.HasText("2027-06-30 到期") {
		t.Fatal("mobile settings account row did not show membership tier and expiry")
	}
}

// With NM_FRAMES set, saves the mobile settings account row with membership status in both appearances.
func TestMobileMembershipFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	fakeMembership(t)
	for _, dark := range []bool{false, true} {
		appearance := "light"
		if dark {
			appearance = "dark"
		}
		a := newTestApp()
		a.settings = defaultSettings()
		a.mobile = true
		a.profile = &qqmusic.Profile{UserID: 9, Nickname: "Amamiya"}
		a.membership = membershipState{
			userID: 9,
			gen:    1,
			level:  qqmusic.MembershipSuper,
			loaded: true,
			expiry: "2026-12-31",
		}
		a.mine = []qqmusic.Playlist{
			{ID: 1, Name: "我喜欢", SpecialType: 5, TrackCount: 42},
			{ID: 2, Name: "纯音乐", TrackCount: 18},
			{ID: 3, Name: "日常", TrackCount: 25},
		}
		a.route = route{page: pageSettings}
		tt := ui.NewTester(a.view, 390, 844)
		tt.SetDark(dark)
		tt.SetInsets(24, 0, 20, 0)
		tt.Advance(time.Second)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "mobile-settings-account-"+appearance+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
}
