package app

import (
	"errors"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// fakeMembership stubs membership status and expiry endpoints for deterministic tests.
func fakeMembership(t *testing.T) {
	t.Helper()
	membership := userMembership
	expiry := userMembershipExpiry
	dates := userMembershipDates
	t.Cleanup(func() {
		userMembership, userMembershipExpiry, userMembershipDates = membership, expiry, dates
	})
	userMembership = func() (qqmusic.Membership, error) { return qqmusic.MembershipGreen, nil }
	userMembershipExpiry = func(qqmusic.Membership) (string, error) { return "2027-06-30", nil }
	userMembershipDates = func() (qqmusic.MembershipDates, error) {
		return qqmusic.MembershipDates{Green: "2027-06-30"}, nil
	}
}

// The account popover opens and closes with mouse and keyboard without rebuilding the page underneath it.
func TestAccountMenu(t *testing.T) {
	fakeMembership(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "小明"}
	a.membership = membershipState{
		userID: 1,
		gen:    1,
		level:  qqmusic.MembershipGreen,
		loaded: true,
		expiry: "2027-06-30",
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	revision := a.viewChanges.Peek()

	if err := tt.Click("小明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.accountMenuOpen().Peek() || !tt.HasText("退出登录") || !tt.HasText("绿钻会员") || !tt.HasText("2027-06-30 到期") {
		t.Fatalf("popover missing expected account content: open=%v", a.accountMenuOpen().Peek())
	}
	if _, ok := tt.Find("我的主页"); ok {
		t.Fatal("removed 我的主页 entry still appeared in account menu")
	}
	if tt.Focused("退出登录") {
		t.Fatal("opening with the mouse focused sign out")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("退出登录") {
		t.Fatal("Down did not move from the menu to signing out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.accountMenuOpen().Peek() {
		t.Fatal("Escape left the menu open")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.accountMenuOpen().Peek() || !tt.Focused("退出登录") {
		t.Fatal("opening from the keyboard did not focus sign out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	tt.Click("小明")
	tt.Frame()
	tt.Click("小明")
	tt.Frame()
	if a.accountMenuOpen().Peek() {
		t.Fatal("a second click left the menu open")
	}
	if a.viewChanges.Peek() != revision {
		t.Fatal("opening and closing the account menu refreshed the page underneath")
	}
}

// An accidental menu click used to clear the session without confirmation.
func TestAccountSignOutConfirmation(t *testing.T) {
	fakeMembership(t)
	original := logout
	defer func() { logout = original }()
	calls := 0
	logout = func() { calls++ }

	for _, choice := range []string{"取消", "Escape", "确认退出"} {
		t.Run(choice, func(t *testing.T) {
			calls = 0
			a := newTestApp()
			a.settings = defaultSettings()
			profile := &qqmusic.Profile{UserID: 1, Nickname: "小明"}
			a.profile = profile
			a.membership = membershipState{userID: 1, gen: 1, level: qqmusic.MembershipFree, loaded: true}
			tt := ui.NewTester(a.view, 1000, 700)
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click("小明")
			click("退出登录")
			if calls != 0 || a.profile != profile || a.accountMenuOpen().Peek() || !tt.Focused("取消") {
				t.Fatal("expected confirmation with Cancel focused and the session intact")
			}
			if choice == "Escape" {
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
			} else {
				click(choice)
			}
			if a.signOutOpen {
				t.Fatal("confirmation stayed open")
			}
			if choice == "确认退出" {
				if calls != 1 || a.profile != nil {
					t.Fatal("confirmation did not sign out exactly once")
				}
			} else if calls != 0 || a.profile != profile {
				t.Fatal("dismissal signed out")
			}
		})
	}
}

// Opening the desktop account popover loads membership lazily, and failed status or expiry can be retried in place.
func TestAccountMenuMembershipRefreshAndRetry(t *testing.T) {
	fakeMembership(t)
	asked := make(chan struct{}, 4)
	userMembership = func() (qqmusic.Membership, error) {
		asked <- struct{}{}
		return qqmusic.MembershipGreen, nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "听歌的人"}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	revision := a.viewChanges.Peek()

	if err := tt.Click("听歌的人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wait(t, asked, "membership status")
	gen := a.membership.gen
	if !a.acceptMembership(9, gen, qqmusic.MembershipGreen, nil) {
		t.Fatal("membership result was rejected")
	}
	if a.membership.level != qqmusic.MembershipGreen || a.membership.loading || a.membership.err {
		t.Fatalf("membership result not applied: %+v", a.membership)
	}
	a.acceptMembership(9, gen, qqmusic.MembershipUnknown, errors.New("offline"))
	a.refreshMembership()
	tt.Frame()
	if err := tt.Click("重试会员状态"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wait(t, asked, "membership retry")
	if !a.membership.loading || a.membership.err {
		t.Fatal("retry did not restart membership query")
	}
	if a.viewChanges.Peek() != revision {
		t.Fatal("retrying membership in the popover rebuilt the page underneath")
	}
}

// A result from the previous sign-in cannot replace the current account's membership.
func TestMembershipRejectsOldAccount(t *testing.T) {
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "听歌的人"}
	a.membership = membershipState{userID: 9, gen: 1, level: qqmusic.MembershipGreen, loaded: true, expiry: "2027-06-30"}
	a.resetMembership(9)
	a.membership.level = qqmusic.MembershipFree
	a.acceptMembership(9, 1, qqmusic.MembershipSuper, nil)
	if a.membership.level != qqmusic.MembershipFree {
		t.Fatal("accepted a result from a previous membership generation")
	}
	a.profile = nil
	a.acceptMembership(9, a.membership.gen, qqmusic.MembershipSuper, nil)
	if a.membership.level != qqmusic.MembershipFree {
		t.Fatal("accepted a signed-out membership result")
	}
}

// Expiry failures keep the membership tier, allow retry in place, and ignore results after an account change.
func TestMembershipExpiryRetryAndAccountChange(t *testing.T) {
	fakeMembership(t)
	asked := make(chan struct{}, 2)
	userMembershipExpiry = func(level qqmusic.Membership) (string, error) {
		asked <- struct{}{}
		return "2027-06-30", nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "听歌的人"}
	a.membership = membershipState{userID: 9, gen: 1, level: qqmusic.MembershipGreen, loaded: true, expiry: "2027-06-30"}
	a.acceptMembershipExpiry(9, 1, qqmusic.MembershipGreen, "", errors.New("offline"))
	if !a.membership.expiryErr || a.membership.level != qqmusic.MembershipGreen {
		t.Fatal("expiry failure changed the membership tier or was not recorded")
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if err := tt.Click("听歌的人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("重试到期时间"); err != nil {
		t.Fatal(err)
	}
	wait(t, asked, "membership expiry retry")
	if !a.membership.expiryLoading || a.membership.expiryErr {
		t.Fatal("expiry retry did not start")
	}
	a.resetMembership(10)
	a.profile = &qqmusic.Profile{UserID: 10, Nickname: "另一个人"}
	a.membership.level = qqmusic.MembershipFree
	a.acceptMembershipExpiry(9, 1, qqmusic.MembershipGreen, "2028-01-01", nil)
	if a.membership.expiry != "" {
		t.Fatal("accepted expiry from the previous account")
	}
}

// A membership-status failure still requests expiry dates from the separate client endpoint.
func TestMembershipStatusFailureStillRequestsDates(t *testing.T) {
	fakeMembership(t)
	asked := make(chan struct{}, 1)
	userMembershipDates = func() (qqmusic.MembershipDates, error) {
		asked <- struct{}{}
		return qqmusic.MembershipDates{MusicPack: "2027-05-01", Green: "2027-06-30", Super: "2028-01-01"}, nil
	}
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "听歌的人"}
	a.membership = membershipState{userID: 9, gen: 1}
	a.acceptMembership(9, 1, qqmusic.MembershipUnknown, errors.New("status unavailable"))
	wait(t, asked, "independent membership dates")
	if !a.membership.err || !a.membership.expiryLoading {
		t.Fatal("status failure did not start the independent date request")
	}
	a.acceptMembershipDates(9, 1, qqmusic.MembershipDates{MusicPack: "2027-05-01", Green: "2027-06-30", Super: "2028-01-01"}, nil)
	if info := membershipStatusOf(a.membership); len(info.extra) != 3 {
		t.Fatalf("fallback extra dates = %v, want 3 entries", info.extra)
	}
}

// Paid music pack accounts also request and display their membership expiry date.
func TestMusicPackMembershipRequestsExpiry(t *testing.T) {
	fakeMembership(t)
	asked := make(chan qqmusic.Membership, 1)
	userMembershipExpiry = func(level qqmusic.Membership) (string, error) {
		asked <- level
		return "2027-08-15", nil
	}
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 9, Nickname: "听歌的人"}
	a.membership = membershipState{userID: 9, gen: 1}
	if !a.acceptMembership(9, 1, qqmusic.MembershipMusicPack, nil) {
		t.Fatal("music pack membership result was rejected")
	}
	if got := wait(t, asked, "music pack expiry"); got != qqmusic.MembershipMusicPack {
		t.Fatalf("expiry requested for %q, want %q", got, qqmusic.MembershipMusicPack)
	}
	a.acceptMembershipExpiry(9, 1, qqmusic.MembershipMusicPack, "2027-08-15", nil)
	if info := membershipStatusOf(a.membership); !info.paid || info.expiry != "2027-08-15" {
		t.Fatalf("unexpected music pack status: %+v", info)
	}
}

// With NM_FRAMES set, saves the account popover entering, settled, and leaving in both appearances.
func TestAccountMenuFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	fakeMembership(t)
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.profile = &qqmusic.Profile{UserID: 1, Nickname: "Amamiya"}
		a.membership = membershipState{
			userID: 1,
			gen:    1,
			level:  qqmusic.MembershipGreen,
			loaded: true,
			expiry: "2026-12-31",
		}
		tt := ui.NewTester(a.view, 1000, 600)
		tt.SetDark(dark)
		tt.Frame()
		appearance := "light"
		if dark {
			appearance = "dark"
		}
		save := func(state string) {
			img := tt.Image()
			s := float32(img.Bounds().Dx()) / 1000
			crop := image.Rect(0, int(380*s), int((sidebarWidth+20)*s), img.Bounds().Dy())
			out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
			draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
			f, err := os.Create(filepath.Join(dir, "account-"+appearance+"-"+state+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, out)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("save frame: %v, %v", err, closeErr)
			}
		}
		if err := tt.Click("Amamiya"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(32 * time.Millisecond)
		save("entering")
		tt.Advance(time.Second)
		save("open")
		if err := tt.Click("Amamiya"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(32 * time.Millisecond)
		save("leaving")
	}
}
