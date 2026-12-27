package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

func sampleTagGroups() []qqmusic.PlaylistTagGroup {
	return []qqmusic.PlaylistTagGroup{
		{
			Name: "语种",
			Tags: []qqmusic.PlaylistTag{
				{ID: 165, Name: "国语"},
				{ID: 167, Name: "英语"},
				{ID: 168, Name: "日语"},
			},
		},
		{
			Name: "流派",
			Tags: []qqmusic.PlaylistTag{
				{ID: 6, Name: "流行"},
				{ID: 11, Name: "摇滚"},
				{ID: 15, Name: "民谣"},
			},
		},
		{
			Name: "场景",
			Tags: []qqmusic.PlaylistTag{
				{ID: 52, Name: "夜晚"},
				{ID: 64, Name: "通勤"},
			},
		},
	}
}

func makeTempCoverPNG(t *testing.T, w, h int, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func stubPlaylistEditorHooks(t *testing.T) {
	t.Helper()
	origDetail := readPlaylistEditDetail
	origTags := readPlaylistTags
	origUpload := uploadPlaylistCover
	origEdit := editPlaylist
	origPick := pickPlaylistCover
	origUser := userPlaylists
	origPlDetail := playlistDetail
	t.Cleanup(func() {
		readPlaylistEditDetail = origDetail
		readPlaylistTags = origTags
		uploadPlaylistCover = origUpload
		editPlaylist = origEdit
		pickPlaylistCover = origPick
		userPlaylists = origUser
		playlistDetail = origPlDetail
	})
	userPlaylists = func(uid int64) ([]qqmusic.Playlist, []qqmusic.Playlist, error) {
		return nil, nil, errors.New("stubbed")
	}
	playlistDetail = func(id int64) (*qqmusic.Playlist, error) {
		return nil, errors.New("stubbed")
	}
}

func wireEditorPosts(a *app) chan func() {
	posted := make(chan func(), 64)
	a.postFn = func(fn func()) { posted <- fn }
	return posted
}

func openPlaylistEditorFromMenu(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("编辑歌单…"); err != nil {
		t.Fatal(err)
	}
}

func settlePlaylistEditor(t *testing.T, tt *ui.Tester, posted chan func(), cond func() bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for !cond() {
		select {
		case fn := <-posted:
			fn()
			tt.Frame()
		case <-deadline:
			t.Fatal("timed out waiting for playlist editor state")
		}
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
}

// Retrying optional details after creation must reuse the new playlist and uploaded cover.
func TestCreatePlaylistDetailsRetry(t *testing.T) {
	stubPlaylistEditorHooks(t)
	original := createPlaylist
	t.Cleanup(func() { createPlaylist = original })
	var created, uploads, edits int
	createPlaylist = func(name string) (*qqmusic.Playlist, error) {
		created++
		return &qqmusic.Playlist{ID: 12, Name: name}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) { return sampleTagGroups(), nil }
	coverPath := makeTempCoverPNG(t, 400, 300, color.RGBA{A: 255})
	pickPlaylistCover = func(mygo.OpenDialogOptions) ([]string, error) { return []string{coverPath}, nil }
	uploadPlaylistCover = func(string, string, []byte) (string, error) {
		uploads++
		return "https://music-file.y.qq.com/songlist/user/cover.jpg", nil
	}
	editPlaylist = func(id int64, req qqmusic.PlaylistEditRequest) (*qqmusic.PlaylistEditResult, error) {
		edits++
		if id != 12 || req.Mask != qqmusic.PlaylistEditCover|qqmusic.PlaylistEditDesc|qqmusic.PlaylistEditTags || req.Description != "晚风" || req.CoverURL == "" || len(req.TagIDs) != 1 || req.TagIDs[0] != 6 {
			t.Errorf("unexpected edit %d: %+v", id, req)
		}
		if edits == 1 {
			return nil, errors.New("retry")
		}
		return nil, nil
	}
	a := editTestApp()
	posted := wireEditorPosts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("新建歌单")
	tt.Type("夜色")
	tt.Frame()
	click("歌单简介")
	tt.Type("晚风")
	tt.Frame()
	click("添加封面")
	d := &a.playlistEditor
	settlePlaylistEditor(t, tt, posted, func() bool { return d.newCover != nil })
	click("展开标签列表")
	settlePlaylistEditor(t, tt, posted, func() bool { return !d.loadingTags })
	click("流行")
	click("创建")
	settlePlaylistEditor(t, tt, posted, func() bool { return d.errorMsg != "" })
	if !d.open || d.playlistID != 12 || a.editable(12) == nil {
		t.Fatal("created playlist missing after failed edit")
	}
	click("保存")
	settlePlaylistEditor(t, tt, posted, func() bool { return !d.open })
	if created != 1 || uploads != 1 || edits != 2 || a.editable(12).Description != "晚风" {
		t.Fatalf("created=%d uploads=%d edits=%d", created, uploads, edits)
	}
}

// Opening the desktop editor hydrates detail/tags, picks a cover, edits title/desc/tags, uploads cover, and sends only dirty mask bits.
func TestDesktopPlaylistEditorFullFlow(t *testing.T) {
	stubPlaylistEditorHooks(t)
	coverPath := makeTempCoverPNG(t, 400, 300, color.RGBA{R: 48, G: 164, B: 108, A: 255})

	readPlaylistEditDetail = func(id int64) (*qqmusic.PlaylistEditInfo, error) {
		return &qqmusic.PlaylistEditInfo{
			ID:          id,
			DirID:       3,
			Name:        "通勤",
			Description: "旧简介",
			CoverURL:    "https://example.test/old.jpg?imageView2/4/w/300/h/300",
			Tags:        []qqmusic.PlaylistTag{{ID: 165, Name: "国语"}},
		}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}
	pickPlaylistCover = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{coverPath}, nil
	}

	uploaded := make(chan string, 1)
	uploadPlaylistCover = func(filename, mime string, data []byte) (string, error) {
		if mime != "image/jpeg" || len(data) == 0 {
			t.Errorf("unexpected upload payload: mime=%q len=%d", mime, len(data))
		}
		uploaded <- filename
		return "https://music-file.y.qq.com/songlist/user/newcover.jpg", nil
	}
	edited := make(chan qqmusic.PlaylistEditRequest, 1)
	editPlaylist = func(id int64, req qqmusic.PlaylistEditRequest) (*qqmusic.PlaylistEditResult, error) {
		if id != 10 {
			t.Errorf("edited playlist id=%d, want 10", id)
		}
		edited <- req
		return &qqmusic.PlaylistEditResult{
			ID:          id,
			DirID:       3,
			Name:        req.Name,
			Description: req.Description,
			CoverURL:    req.CoverURL,
			ResultMask:  4096 | int(req.Mask),
		}, nil
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	openPlaylistEditorFromMenu(t, tt)
	settlePlaylistEditor(t, tt, posted, func() bool {
		return a.playlistEditor.open && !a.playlistEditor.loadingDetail && !a.playlistEditor.loadingTags
	})

	// Pick a new cover.
	if err := tt.Click("更换封面"); err != nil {
		t.Fatal(err)
	}
	settlePlaylistEditor(t, tt, posted, func() bool {
		return !a.playlistEditor.pickingCover && a.playlistEditor.newCover != nil
	})

	// Update title, description, and add a tag (already has 165, add 6 and 52, then try 4th tag 11).
	if err := tt.Click("歌单名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("夜色通勤")
	tt.Frame()

	if err := tt.Click("歌单简介"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("晚风和路灯")
	tt.Frame()

	for _, tag := range []string{"流行", "夜晚", "摇滚"} {
		if err := tt.Click(tag); err != nil {
			t.Fatalf("click tag %s: %v", tag, err)
		}
		tt.Frame()
	}
	// Max 3 tags enforced: 4th click sets tagLimitHint and does not add 摇滚.
	if len(a.playlistEditor.selectedTags) != 3 || !a.playlistEditor.tagLimitHint {
		t.Fatalf("tags=%+v limitHint=%v; want 3 tags with limitHint", a.playlistEditor.selectedTags, a.playlistEditor.tagLimitHint)
	}

	// Save writes cover + all 4 dirty fields.
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if fname := wait(t, uploaded, "cover upload"); !strings.HasSuffix(fname, ".jpg") {
		t.Fatalf("uploaded filename=%q", fname)
	}
	req := wait(t, edited, "edit playlist")
	if req.Mask != qqmusic.PlaylistEditAll {
		t.Fatalf("mask=%d, want %d", req.Mask, qqmusic.PlaylistEditAll)
	}
	if req.Name != "夜色通勤" || req.Description != "晚风和路灯" || req.CoverURL != "https://music-file.y.qq.com/songlist/user/newcover.jpg" {
		t.Fatalf("unexpected edit req: %+v", req)
	}
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.open })

	if a.playlists[10].Name != "夜色通勤" || a.playlists[10].Description != "晚风和路灯" || a.playlists[10].CoverURL != "https://music-file.y.qq.com/songlist/user/newcover.jpg" {
		t.Fatalf("playlist state not updated live: %+v", a.playlists[10])
	}
	if a.editable(10).Name != "夜色通勤" || a.editable(10).CoverURL != "https://music-file.y.qq.com/songlist/user/newcover.jpg" {
		t.Fatalf("sidebar playlist not updated live: %+v", a.editable(10))
	}
}

// Editing only tags sends mask=8 without re-uploading cover or writing back ?imageView2 URLs, and closing dirty prompts discard confirmation.
func TestDesktopPlaylistEditorPartialMaskAndDiscardGuard(t *testing.T) {
	stubPlaylistEditorHooks(t)
	readPlaylistEditDetail = func(id int64) (*qqmusic.PlaylistEditInfo, error) {
		return &qqmusic.PlaylistEditInfo{
			ID:          id,
			DirID:       3,
			Name:        "通勤",
			Description: "原简介",
			CoverURL:    "https://example.test/old.jpg?imageView2/4/w/300/h/300",
			Tags:        nil,
		}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}
	uploadPlaylistCover = func(string, string, []byte) (string, error) {
		t.Error("unexpected cover upload when cover unchanged")
		return "", nil
	}
	edited := make(chan qqmusic.PlaylistEditRequest, 1)
	editPlaylist = func(id int64, req qqmusic.PlaylistEditRequest) (*qqmusic.PlaylistEditResult, error) {
		edited <- req
		return &qqmusic.PlaylistEditResult{ID: id, DirID: 3, ResultMask: 4096 | int(req.Mask), SafetyHitDesc: true}, nil
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	openPlaylistEditorFromMenu(t, tt)
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.loadingDetail && !a.playlistEditor.loadingTags })

	// Select one tag only.
	if err := tt.Click("流行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Clicking cancel while dirty triggers inline discard confirmation instead of closing immediately.
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.playlistEditor.open || !a.playlistEditor.confirmDiscard {
		t.Fatalf("expected discard confirmation, got open=%v confirm=%v", a.playlistEditor.open, a.playlistEditor.confirmDiscard)
	}

	// Continue editing and save.
	if err := tt.Click("继续编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	req := wait(t, edited, "partial edit")
	if req.Mask != qqmusic.PlaylistEditTags || req.CoverURL != "" || len(req.TagIDs) != 1 || req.TagIDs[0] != 6 {
		t.Fatalf("unexpected partial edit req: %+v", req)
	}
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.open })
}

// Server errors keep the editor open with the mapped message and respect ReduceMotion with zero idle frames.
func TestDesktopPlaylistEditorErrorAndReduceMotionIdle(t *testing.T) {
	stubPlaylistEditorHooks(t)
	readPlaylistEditDetail = func(id int64) (*qqmusic.PlaylistEditInfo, error) {
		return &qqmusic.PlaylistEditInfo{ID: id, DirID: 3, Name: "通勤"}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}
	editPlaylist = func(int64, qqmusic.PlaylistEditRequest) (*qqmusic.PlaylistEditResult, error) {
		return nil, &qqmusic.PlaylistEditError{Code: 80081, Message: "歌单名已存在，请换一个名称"}
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	openPlaylistEditorFromMenu(t, tt)
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.loadingDetail && !a.playlistEditor.loadingTags })

	if err := tt.Click("歌单名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("重复")
	tt.Frame()

	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.saving && a.playlistEditor.errorMsg != "" })
	if !a.playlistEditor.open || !strings.Contains(a.playlistEditor.errorMsg, "已存在") {
		t.Fatalf("expected open editor with mapped error, got open=%v err=%q", a.playlistEditor.open, a.playlistEditor.errorMsg)
	}

	// After settling under ReduceMotion, the editor must stop requesting frames.
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("playlist editor still requested frames while idle")
	}
}

// Regression: signing out or switching accounts while the editor is open (even mid-load) closes it and drops stale callbacks.
func TestDesktopPlaylistEditorClosesOnAccountSwitch(t *testing.T) {
	stubPlaylistEditorHooks(t)
	releaseDetail := make(chan struct{})
	readPlaylistEditDetail = func(id int64) (*qqmusic.PlaylistEditInfo, error) {
		<-releaseDetail
		return &qqmusic.PlaylistEditInfo{ID: id, DirID: 3, Name: "旧账号歌单"}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	openPlaylistEditorFromMenu(t, tt)
	tt.Frame()
	if !a.playlistEditor.open || !a.playlistEditor.loadingDetail {
		t.Fatalf("expected editor open and loading detail, got open=%v loading=%v", a.playlistEditor.open, a.playlistEditor.loadingDetail)
	}

	// Switch to a different account before detail loads.
	a.signedIn(&qqmusic.Profile{UserID: 2, Nickname: "小红"})
	tt.Frame()
	if a.playlistEditor.open || a.playlistEditor.loadingDetail {
		t.Fatalf("editor stayed open/loading after account switch: open=%v loading=%v", a.playlistEditor.open, a.playlistEditor.loadingDetail)
	}

	// Late detail callback from previous account must not reopen or mutate state.
	close(releaseDetail)
	drainPosted(posted, 50*time.Millisecond)
	tt.Frame()
	if a.playlistEditor.open || a.playlistEditor.loadingDetail {
		t.Fatalf("stale callback reopened editor: open=%v loading=%v", a.playlistEditor.open, a.playlistEditor.loadingDetail)
	}
}

// With NM_FRAMES set, captures desktop playlist editor screenshots in light and dark mode for visual inspection.
func TestPlaylistEditorFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	stubPlaylistEditorHooks(t)
	coverPath := makeTempCoverPNG(t, 400, 400, color.RGBA{R: 48, G: 164, B: 108, A: 255})
	prepared, err := preparePlaylistCoverFile(coverPath)
	if err != nil {
		t.Fatal(err)
	}
	readPlaylistEditDetail = func(id int64) (*qqmusic.PlaylistEditInfo, error) {
		return &qqmusic.PlaylistEditInfo{
			ID:          id,
			DirID:       3,
			Name:        "夜色通勤",
			Description: "适合下班路上的轻柔流行与华语旋律。",
			Tags:        []qqmusic.PlaylistTag{{ID: 165, Name: "国语"}, {ID: 6, Name: "流行"}},
		}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	a.playlistTags = sampleTagGroups()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.startEditPlaylist(a.editable(10))
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.loadingDetail })
	a.playlistEditor.newCover = prepared
	a.playlistEditor.newCoverBmp = ui.NewBitmap(prepared.preview)
	a.refreshView()

	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		tt.SetDark(dark)
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "playlist-editor-desktop-"+suffix+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
	}
}
