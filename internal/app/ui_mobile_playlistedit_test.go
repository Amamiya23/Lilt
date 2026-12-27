package app

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Mobile playlist sheet opens the mobile bottom-sheet editor, edits title/tags, saves, and guards KeyBack on unsaved changes.
func TestMobilePlaylistEditorFlowAndBackGuard(t *testing.T) {
	stubPlaylistEditorHooks(t)
	readPlaylistEditDetail = func(id int64) (*qqmusic.PlaylistEditInfo, error) {
		return &qqmusic.PlaylistEditInfo{
			ID:          id,
			DirID:       3,
			Name:        "通勤",
			Description: "原简介",
			Tags:        []qqmusic.PlaylistTag{{ID: 165, Name: "国语"}},
		}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}
	edited := make(chan qqmusic.PlaylistEditRequest, 1)
	editPlaylist = func(id int64, req qqmusic.PlaylistEditRequest) (*qqmusic.PlaylistEditResult, error) {
		edited <- req
		return &qqmusic.PlaylistEditResult{ID: id, DirID: 3, Name: req.Name, ResultMask: 4096 | int(req.Mask)}, nil
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	a.mobile = true
	a.route = route{page: pagePlaylist, id: 10}
	tt := ui.NewTester(a.view, 390, 844)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	a.startEditPlaylist(a.editable(10))
	a.refreshView()
	settlePlaylistEditor(t, tt, posted, func() bool {
		return a.playlistEditor.open && !a.playlistEditor.loadingDetail && !a.playlistEditor.loadingTags
	})

	// Toggle a tag to make the draft dirty.
	if err := tt.Click("流行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// KeyBack while dirty shows discard confirmation instead of dropping edits.
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if !a.playlistEditor.open || !a.playlistEditor.confirmDiscard {
		t.Fatalf("KeyBack did not guard dirty edits: open=%v confirm=%v", a.playlistEditor.open, a.playlistEditor.confirmDiscard)
	}

	if err := tt.Click("继续编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	req := wait(t, edited, "mobile edit save")
	if req.Mask != qqmusic.PlaylistEditTags || len(req.TagIDs) != 2 {
		t.Fatalf("unexpected mobile edit req: %+v", req)
	}
	settlePlaylistEditor(t, tt, posted, func() bool { return !a.playlistEditor.open })

	// Idle check after closing.
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("mobile view requested frames while idle")
	}
}

// With NM_FRAMES set, captures mobile playlist editor bottom sheet screenshots for visual inspection.
func TestMobilePlaylistEditorFrames(t *testing.T) {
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
			Description: "适合下班路上的轻柔旋律。",
			Tags:        []qqmusic.PlaylistTag{{ID: 165, Name: "国语"}, {ID: 6, Name: "流行"}},
		}, nil
	}
	readPlaylistTags = func() ([]qqmusic.PlaylistTagGroup, error) {
		return sampleTagGroups(), nil
	}

	a := editTestApp()
	posted := wireEditorPosts(a)
	a.mobile = true
	a.playlistTags = sampleTagGroups()
	a.route = route{page: pagePlaylist, id: 10}
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	a.startEditPlaylist(a.editable(10))
	a.refreshView()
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
		f, err := os.Create(filepath.Join(dir, "playlist-editor-mobile-"+suffix+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
	}
	a.closePlaylistEditor()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.SetDark(false)
	a.newPlaylist(nil)
	a.refreshView()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	f, err := os.Create(filepath.Join(dir, "playlist-create-mobile.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}

}
