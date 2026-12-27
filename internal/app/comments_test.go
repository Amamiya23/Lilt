package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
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

// Liking and unliking a comment updates hot and latest rows sharing its RemoteID immediately, calls the API with verbatim CmId, and settles with zero idle frames.
func TestCommentLikeUIOptimisticAndCrossListSync(t *testing.T) {
	type call struct {
		id   string
		like bool
	}
	calls := make(chan call, 4)
	oldLike := likeComment
	likeComment = func(id string, like bool) error {
		calls <- call{id: id, like: like}
		return nil
	}
	t.Cleanup(func() { likeComment = oldLike })

	posts := make(chan func(), 4)
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 2592993327, Nickname: "听众"}
	a.postFn = func(fn func()) { posts <- fn }

	const sharedCmID = "1!TxSkfjKt5l1lSaHqoevu1C-dPEXjaokJwlz98WSpp3k*"
	tr := qqmusic.Track{ID: 97773, Name: "晴天", Duration: 269000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(nil)
	a.comments = commentState{
		track:  tr.ID,
		loaded: true,
		total:  2,
		hot: []qqmusic.Comment{
			{ID: 101, RemoteID: sharedCmID, Content: "故事的小黄花", LikedCount: 22928, Liked: false, Time: time.Now().Add(-time.Hour).UnixMilli()},
		},
		latest: []qqmusic.Comment{
			// Distinct numeric ID sharing the same RemoteID verifies cross-list sync by CmId.
			{ID: 202, RemoteID: sharedCmID, Content: "故事的小黄花", LikedCount: 22928, Liked: false, Time: time.Now().Add(-time.Hour).UnixMilli()},
		},
	}
	a.comments.hot[0].User.Nickname = "乐评人"
	a.comments.latest[0].User.Nickname = "乐评人"
	a.nowPlaying, a.npPane = true, paneComments

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("点赞评论"); err != nil {
		t.Fatal(err)
	}
	if !a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 22929 ||
		!a.comments.latest[0].Liked || a.comments.latest[0].LikedCount != 22929 {
		t.Fatalf("optimistic cross-list sync failed: hot=%+v latest=%+v", a.comments.hot[0], a.comments.latest[0])
	}
	got := <-calls
	if got.id != sharedCmID || !got.like {
		t.Fatalf("unexpected like call: %+v", got)
	}
	(<-posts)()
	tt.Advance(time.Second)
	tt.Frame()

	if _, ok := tt.Find("取消点赞"); !ok {
		t.Fatal("comment like button label did not switch to 取消点赞")
	}
	if err := tt.Click("取消点赞"); err != nil {
		t.Fatal(err)
	}
	if a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 22928 ||
		a.comments.latest[0].Liked || a.comments.latest[0].LikedCount != 22928 {
		t.Fatalf("optimistic unlike cross-list sync failed: hot=%+v latest=%+v", a.comments.hot[0], a.comments.latest[0])
	}
	got = <-calls
	if got.id != sharedCmID || got.like {
		t.Fatalf("unexpected unlike call: %+v", got)
	}
	(<-posts)()
	tt.Advance(time.Second)
	tt.Frame()

	if _, ok := tt.Find("点赞评论"); !ok {
		t.Fatal("comment like button label did not switch back to 点赞评论")
	}
	if tt.FrameRequested() {
		t.Fatal("comment like button kept requesting frames after settling")
	}
}

// Rapidly toggling a comment while a request is in flight serializes writes without concurrent races and coalesces redundant toggles.
func TestCommentLikeCoalescesRapidClicks(t *testing.T) {
	t.Run("like then unlike serializes follow-up", func(t *testing.T) {
		var inFlight atomic.Int32
		started := make(chan bool, 4)
		release := make(chan struct{})
		oldLike := likeComment
		likeComment = func(_ string, like bool) error {
			if n := inFlight.Add(1); n != 1 {
				t.Errorf("concurrent comment like writes detected: %d", n)
			}
			defer inFlight.Add(-1)
			started <- like
			<-release
			return nil
		}
		t.Cleanup(func() { likeComment = oldLike })

		posts := make(chan func(), 4)
		a := newTestApp()
		a.profile = &qqmusic.Profile{UserID: 7}
		a.postFn = func(fn func()) { posts <- fn }
		a.comments = commentState{
			track: 10, loaded: true,
			hot: []qqmusic.Comment{{ID: 1, RemoteID: "1!rapid", LikedCount: 5}},
		}

		a.toggleCommentLike("1!rapid")
		if got := <-started; !got {
			t.Fatal("first call was not like=true")
		}
		a.toggleCommentLike("1!rapid")
		if a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 5 {
			t.Fatalf("UI did not optimistically revert to unliked: %+v", a.comments.hot[0])
		}
		select {
		case v := <-started:
			t.Fatalf("second request fired concurrently while first was in flight: like=%v", v)
		case <-time.After(30 * time.Millisecond):
		}

		release <- struct{}{}
		(<-posts)()

		if got := <-started; got {
			t.Fatal("follow-up serialized call was not like=false")
		}
		release <- struct{}{}
		(<-posts)()

		if len(a.comments.likeOps) != 0 || a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 5 {
			t.Fatalf("final state mismatch: ops=%v comment=%+v", a.comments.likeOps, a.comments.hot[0])
		}
	})

	t.Run("like unlike like coalesces to single request", func(t *testing.T) {
		var callCount atomic.Int32
		started := make(chan bool, 4)
		release := make(chan struct{})
		oldLike := likeComment
		likeComment = func(_ string, like bool) error {
			callCount.Add(1)
			started <- like
			<-release
			return nil
		}
		t.Cleanup(func() { likeComment = oldLike })

		posts := make(chan func(), 4)
		a := newTestApp()
		a.profile = &qqmusic.Profile{UserID: 7}
		a.postFn = func(fn func()) { posts <- fn }
		a.comments = commentState{
			track: 10, loaded: true,
			hot: []qqmusic.Comment{{ID: 1, RemoteID: "1!coalesce", LikedCount: 0}},
		}

		a.toggleCommentLike("1!coalesce")
		<-started
		a.toggleCommentLike("1!coalesce")
		a.toggleCommentLike("1!coalesce")
		close(release)
		(<-posts)()

		if callCount.Load() != 1 || len(a.comments.likeOps) != 0 || !a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 1 {
			t.Fatalf("coalesce failed: calls=%d ops=%v comment=%+v", callCount.Load(), a.comments.likeOps, a.comments.hot[0])
		}
	})
}

// Failed comment likes roll back both hot and latest lists and show an error toast, unless the user already toggled back.
func TestCommentLikeRollbackAndToastOnError(t *testing.T) {
	oldLike := likeComment
	t.Cleanup(func() { likeComment = oldLike })

	t.Run("rolls back and shows toast", func(t *testing.T) {
		likeComment = func(string, bool) error { return errors.New("server rejected") }
		posts := make(chan func(), 4)
		a := newTestApp()
		a.settings = defaultSettings()
		a.profile = &qqmusic.Profile{UserID: 9}
		a.postFn = func(fn func()) { posts <- fn }
		tr := qqmusic.Track{ID: 42, Name: "晴天", Duration: 200000}
		a.pl.Cue([]qqmusic.Track{tr})
		a.comments = commentState{
			track: tr.ID, loaded: true, total: 1,
			hot:    []qqmusic.Comment{{ID: 1, RemoteID: "1!err", LikedCount: 12, Content: "热评"}},
			latest: []qqmusic.Comment{{ID: 1, RemoteID: "1!err", LikedCount: 12, Content: "热评"}},
		}
		a.nowPlaying, a.npPane = true, paneComments

		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		if err := tt.Click("点赞评论"); err != nil {
			t.Fatal(err)
		}
		(<-posts)()
		tt.Frame()

		if a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 12 ||
			a.comments.latest[0].Liked || a.comments.latest[0].LikedCount != 12 {
			t.Fatalf("did not roll back: hot=%+v latest=%+v", a.comments.hot[0], a.comments.latest[0])
		}
		if !tt.HasText("点赞失败，请稍后再试") {
			t.Fatalf("expected failure toast, texts=%v", tt.Texts())
		}
	})

	t.Run("no toast when user already toggled back before failure", func(t *testing.T) {
		release := make(chan struct{})
		likeComment = func(string, bool) error {
			<-release
			return errors.New("network down")
		}
		posts := make(chan func(), 4)
		a := newTestApp()
		a.profile = &qqmusic.Profile{UserID: 9}
		a.postFn = func(fn func()) { posts <- fn }
		a.comments = commentState{
			track: 42, loaded: true,
			hot: []qqmusic.Comment{{ID: 1, RemoteID: "1!err2", LikedCount: 3}},
		}
		a.toggleCommentLike("1!err2")
		a.toggleCommentLike("1!err2")
		close(release)
		(<-posts)()

		if a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 3 || a.toast != "" {
			t.Fatalf("unexpected rollback/toast: comment=%+v toast=%q", a.comments.hot[0], a.toast)
		}
	})
}

// Clicking comment like while signed out opens the login dialog without mutating state or sending a request.
func TestCommentLikeLoggedOutOpensLogin(t *testing.T) {
	called := false
	oldLike := likeComment
	oldQR := beginLoginQR
	likeComment = func(string, bool) error { called = true; return nil }
	beginLoginQR = func() (string, error) { return "", errors.New("skip qr in test") }
	t.Cleanup(func() {
		likeComment = oldLike
		beginLoginQR = oldQR
	})

	a := newTestApp()
	a.settings = defaultSettings()
	tr := qqmusic.Track{ID: 7, Name: "晴天", Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.comments = commentState{
		track: tr.ID, loaded: true, total: 1,
		latest: []qqmusic.Comment{{ID: 1, RemoteID: "1!guest", LikedCount: 4, Content: "游客测试"}},
	}
	a.nowPlaying, a.npPane = true, paneComments

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("点赞评论"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !a.login.open || called || a.comments.latest[0].Liked || a.comments.latest[0].LikedCount != 4 {
		t.Fatalf("login=%v called=%v comment=%+v", a.login.open, called, a.comments.latest[0])
	}
}

// Signing out while a comment like request is in flight discards the stale callback and clears user praise state.
func TestCommentLikeAccountSwitchCancelsInFlight(t *testing.T) {
	release := make(chan struct{})
	oldLike := likeComment
	likeComment = func(string, bool) error {
		<-release
		return errors.New("stale failure")
	}
	t.Cleanup(func() { likeComment = oldLike })

	posts := make(chan func(), 4)
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 100}
	a.postFn = func(fn func()) { posts <- fn }
	a.comments = commentState{
		track: 7, loaded: true,
		hot: []qqmusic.Comment{{ID: 1, RemoteID: "1!acct", LikedCount: 2}},
	}

	a.toggleCommentLike("1!acct")
	a.signedIn(nil)
	close(release)
	(<-posts)()

	if a.toast != "" || len(a.comments.hot) != 0 || len(a.comments.likeOps) != 0 {
		t.Fatalf("stale callback leaked after sign-out: toast=%q comments=%+v", a.toast, a.comments)
	}
}

// An in-flight comment fetch for the same track from before an account switch must not overwrite the new account's comments or IsPraised state.
func TestLoadCommentsIgnoresStaleReplyAfterAccountSwitch(t *testing.T) {
	oldThread := threadComments
	t.Cleanup(func() { threadComments = oldThread })

	var reqNum atomic.Int32
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})

	threadComments = func(thread string, offset, _ int) (*qqmusic.Comments, error) {
		n := reqNum.Add(1)
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			return &qqmusic.Comments{
				Total:  1,
				Hot:    []qqmusic.Comment{{ID: 1, RemoteID: "1!same", Content: "旧账号热评", Liked: true, LikedCount: 10}},
				Latest: []qqmusic.Comment{{ID: 1, RemoteID: "1!same", Content: "旧账号最新", Liked: true, LikedCount: 10}},
			}, nil
		}
		close(secondStarted)
		<-releaseSecond
		return &qqmusic.Comments{
			Total:  1,
			Hot:    []qqmusic.Comment{{ID: 1, RemoteID: "1!same", Content: "新账号热评", Liked: false, LikedCount: 10}},
			Latest: []qqmusic.Comment{{ID: 1, RemoteID: "1!same", Content: "新账号最新", Liked: false, LikedCount: 10}},
		}, nil
	}

	posts := make(chan func(), 64)
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 100}
	a.postFn = func(fn func()) { posts <- fn }
	tr := qqmusic.Track{ID: 77, Name: "晴天"}
	a.pl.Cue([]qqmusic.Track{tr})
	a.nowPlaying, a.npPane = true, paneComments

	a.commentsFor(&tr)
	<-firstStarted

	// Switch account while the first loadComments is still in flight on the same track.
	a.signedIn(&qqmusic.Profile{UserID: 200})
	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("account switch did not start a fresh comment load")
	}

	// Deliver the stale pre-switch response first and drain queued main-thread posts.
	close(releaseFirst)
	settle := time.NewTimer(50 * time.Millisecond)
	defer settle.Stop()
	for draining := true; draining; {
		select {
		case apply := <-posts:
			apply()
		case <-settle.C:
			draining = false
		}
	}
	if a.comments.loaded || len(a.comments.hot) != 0 || len(a.comments.latest) != 0 {
		t.Fatalf("stale pre-switch reply populated comments: %+v", a.comments)
	}

	// Now deliver the new account's response and drain until it applies.
	close(releaseSecond)
	deadline := time.After(2 * time.Second)
	for !a.comments.loaded {
		select {
		case apply := <-posts:
			apply()
		case <-deadline:
			t.Fatal("new-account comment reply did not apply")
		}
	}
	if len(a.comments.hot) != 1 || len(a.comments.latest) != 1 ||
		a.comments.hot[0].Liked || a.comments.latest[0].Liked || a.comments.hot[0].Content != "新账号热评" {
		t.Fatalf("new account comments were clobbered: hot=%+v latest=%+v", a.comments.hot, a.comments.latest)
	}
}

// Paginated latest comments inherit live optimistic praise state when they match an already-liked hot comment.
func TestCommentLikePaginationReconcilesHotState(t *testing.T) {
	oldThread := threadComments
	oldLike := likeComment
	t.Cleanup(func() {
		threadComments = oldThread
		likeComment = oldLike
	})
	likeComment = func(string, bool) error { return nil }
	threadComments = func(string, int, int) (*qqmusic.Comments, error) {
		return &qqmusic.Comments{
			Total: 2,
			Latest: []qqmusic.Comment{
				{ID: 999, RemoteID: "1!hot-and-new", LikedCount: 10, Liked: false},
			},
		}, nil
	}

	posts := make(chan func(), 4)
	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 5}
	a.postFn = func(fn func()) { posts <- fn }
	a.comments = commentState{
		track: 17, loaded: true, offset: 1, more: true,
		hot:    []qqmusic.Comment{{ID: 1, RemoteID: "1!hot-and-new", LikedCount: 10, Liked: false}},
		latest: []qqmusic.Comment{{ID: 2, RemoteID: "1!other", LikedCount: 1}},
	}

	a.toggleCommentLike("1!hot-and-new")
	(<-posts)()
	a.loadComments()
	(<-posts)()

	got := a.comments.latest[len(a.comments.latest)-1]
	if !got.Liked || got.LikedCount != 11 {
		t.Fatalf("paginated latest comment lost optimistic hot state: %+v", got)
	}
}

// Under ReduceMotion, clicking comment like skips the 320ms spring animation, updates zero-like counts immediately, and settles with zero idle frames.
func TestCommentLikeReduceMotionSettlesCleanly(t *testing.T) {
	oldLike := likeComment
	likeComment = func(string, bool) error { return nil }
	t.Cleanup(func() { likeComment = oldLike })

	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1}
	tr := qqmusic.Track{ID: 7, Name: "晴天", Duration: 200000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.comments = commentState{
		track: tr.ID, loaded: true, total: 1,
		hot: []qqmusic.Comment{{ID: 1, RemoteID: "1!rm", LikedCount: 0, Content: "零赞评论"}},
	}

	tt := ui.NewTester(func() { a.commentsPane(&tr, func() float32 { return 4 }) }, 640, 420)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("点赞评论"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.comments.hot[0].Liked || a.comments.hot[0].LikedCount != 1 || !tt.HasText("1") {
		t.Fatalf("zero-like comment did not increment to 1: %+v texts=%v", a.comments.hot[0], tt.Texts())
	}
	// After the 140ms color fade, ReduceMotion must have zero lingering spring frames.
	tt.Advance(180 * time.Millisecond)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("ReduceMotion requested extra animation frames after color transition settled")
	}
}

// With NM_FRAMES set, captures Now Playing's comments pane showing liked, unliked, and zero-like comment buttons.
func TestCommentLikeFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	now := time.Now()
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	tr := qqmusic.Track{ID: 97773, Name: "晴天", Artists: []qqmusic.Artist{{Name: "周杰伦"}}, Duration: 269000}
	a.pl.Cue([]qqmusic.Track{tr})
	a.pl.SetLyrics(nil)
	hot1 := qqmusic.Comment{ID: 1, RemoteID: "1!a", Content: "从前从前有个人爱你很久，但偏偏风渐渐把距离吹得好远。", Time: now.Add(-3 * time.Hour).UnixMilli(), LikedCount: 22929, Liked: true}
	hot1.User.Nickname = "青柠味的风"
	hot2 := qqmusic.Comment{ID: 2, RemoteID: "1!b", Content: "每次前奏一响起，就好像回到高三晚自习下课的走廊。", Time: now.Add(-26 * time.Hour).UnixMilli(), LikedCount: 8642, Liked: false}
	hot2.User.Nickname = "晚风与海"
	new1 := qqmusic.Comment{ID: 3, RemoteID: "1!c", Content: "耳机里循环了一整个下午，还是那么耐听。", Time: now.Add(-12 * time.Minute).UnixMilli(), LikedCount: 18, Liked: true}
	new1.User.Nickname = "林深见鹿"
	new2 := qqmusic.Comment{ID: 4, RemoteID: "1!d", Content: "路过打卡，今天也是晴天。", Time: now.Add(-30 * time.Second).UnixMilli(), LikedCount: 0, Liked: false}
	new2.User.Nickname = "星河漫游"
	a.comments = commentState{
		track: tr.ID, loaded: true, total: 3964,
		hot:    []qqmusic.Comment{hot1, hot2},
		latest: []qqmusic.Comment{new1, new2},
	}
	a.nowPlaying, a.npPane = true, paneComments

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetScale(2)
	tt.SetDark(true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "comments-like.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
