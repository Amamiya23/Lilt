package app

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Package-level hooks for detailed playlist editing; tests replace them.
var (
	readPlaylistEditDetail = qqmusic.PlaylistEditDetail
	readPlaylistTags       = qqmusic.PlaylistTags
	uploadPlaylistCover    = qqmusic.UploadPlaylistCover
	editPlaylist           = qqmusic.EditPlaylist
	pickPlaylistCover      = mygo.Dialog.Open
)

type playlistEditorState struct {
	open       bool
	gen        int
	playlistID int64 // zero until the new playlist is created
	addTracks  []qqmusic.Track
	uid        int64

	loadingDetail bool
	detailErr     string
	loadingTags   bool
	tagsErr       string
	tagsExpanded  bool

	baseName     string
	baseDesc     string
	baseCoverURL string
	baseTagIDs   []int64

	name        string
	desc        string
	nameTouched bool
	descTouched bool
	tagsTouched bool

	selectedTags []qqmusic.PlaylistTag
	tagLimitHint bool

	pickingCover bool
	coverErr     string
	newCover     *preparedPlaylistCover
	newCoverBmp  *ui.Bitmap

	saving         bool
	savePhase      string
	errorMsg       string
	confirmDiscard bool
}

func (a *app) playlistEditorTitle() string {
	a.viewRevision()
	if a.playlistEditor.playlistID == 0 {
		return "新建歌单"
	}
	return "编辑歌单"
}

func (a *app) playlistEditorAction() string {
	a.viewRevision()
	if a.playlistEditor.playlistID == 0 {
		return "创建"
	}
	return "保存"
}

func (a *app) playlistEditorButtonText() string {
	a.viewRevision()
	d := &a.playlistEditor
	if !d.saving {
		return a.playlistEditorAction()
	}
	if d.savePhase == "正在上传封面…" {
		return "上传中…"
	}
	return a.playlistEditorAction() + "中…"
}

// startEditPlaylist opens the full playlist metadata and cover editor for an owned playlist.
func (a *app) startEditPlaylist(pl *qqmusic.Playlist) {
	if pl == nil || pl.ID <= 0 || pl.SpecialType == 5 || a.profile == nil {
		return
	}
	if a.editable(pl.ID) == nil {
		return
	}
	initialName := pl.Name
	initialDesc := pl.Description
	initialCover := pl.Cover()
	if cached := a.playlists[pl.ID]; cached != nil {
		if cached.Name != "" {
			initialName = cached.Name
		}
		if cached.Description != "" {
			initialDesc = cached.Description
		}
		if cached.Cover() != "" {
			initialCover = cached.Cover()
		}
	}

	d := &a.playlistEditor
	d.gen++
	gen := d.gen
	uid := a.profile.UserID
	*d = playlistEditorState{
		open:          true,
		gen:           gen,
		playlistID:    pl.ID,
		uid:           uid,
		loadingDetail: true,
		loadingTags:   len(a.playlistTags) == 0,
		tagsExpanded:  true,
		baseName:      initialName,
		baseDesc:      initialDesc,
		baseCoverURL:  initialCover,
		name:          initialName,
		desc:          initialDesc,
	}
	a.loadPlaylistEditorDetail(gen, uid, pl.ID)
	if len(a.playlistTags) == 0 {
		a.loadPlaylistEditorTags(gen, uid)
	}
}

func (a *app) loadPlaylistEditorDetail(gen int, uid, pid int64) {
	d := &a.playlistEditor
	d.loadingDetail = true
	d.detailErr = ""
	go func() {
		info, err := readPlaylistEditDetail(pid)
		a.post(func() {
			if !a.playlistEditor.open || a.playlistEditor.gen != gen || a.profile == nil || a.profile.UserID != uid {
				return
			}
			ed := &a.playlistEditor
			ed.loadingDetail = false
			if err != nil || info == nil {
				if err != nil {
					ed.detailErr = err.Error()
				} else {
					ed.detailErr = "读取歌单信息失败，请重试"
				}
				return
			}
			ed.baseName = info.Name
			ed.baseDesc = info.Description
			if info.CoverURL != "" {
				ed.baseCoverURL = info.CoverURL
			}
			ed.baseTagIDs = playlistTagIDs(info.Tags)
			if !ed.nameTouched {
				ed.name = info.Name
			}
			if !ed.descTouched {
				ed.desc = info.Description
			}
			if !ed.tagsTouched {
				ed.selectedTags = a.hydratePlaylistTagNames(info.Tags)
			}
		})
	}()
}

func (a *app) loadPlaylistEditorTags(gen int, uid int64) {
	d := &a.playlistEditor
	d.loadingTags = true
	d.tagsErr = ""
	go func() {
		groups, err := readPlaylistTags()
		a.post(func() {
			if a.profile == nil || a.profile.UserID != uid {
				return
			}
			if err == nil && len(groups) > 0 {
				a.playlistTags = groups
			}
			if !a.playlistEditor.open || a.playlistEditor.gen != gen {
				return
			}
			ed := &a.playlistEditor
			ed.loadingTags = false
			if err != nil {
				ed.tagsErr = "标签加载失败"
				return
			}
			ed.selectedTags = a.hydratePlaylistTagNames(ed.selectedTags)
		})
	}()
}

func (a *app) hydratePlaylistTagNames(tags []qqmusic.PlaylistTag) []qqmusic.PlaylistTag {
	if len(tags) == 0 {
		return nil
	}
	lookup := make(map[int64]string)
	for _, g := range a.playlistTags {
		for _, t := range g.Tags {
			lookup[t.ID] = t.Name
		}
	}
	out := make([]qqmusic.PlaylistTag, 0, len(tags))
	seen := make(map[int64]bool, len(tags))
	for _, t := range tags {
		if t.ID <= 0 || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		if t.Name == "" {
			if name := lookup[t.ID]; name != "" {
				t.Name = name
			} else {
				t.Name = fmt.Sprintf("标签 #%d", t.ID)
			}
		}
		out = append(out, t)
	}
	return out
}

func playlistTagIDs(tags []qqmusic.PlaylistTag) []int64 {
	if len(tags) == 0 {
		return nil
	}
	out := make([]int64, 0, len(tags))
	for _, t := range tags {
		if t.ID > 0 {
			out = append(out, t.ID)
		}
	}
	return out
}

func (a *app) playlistEditorMask() qqmusic.PlaylistEditMask {
	d := &a.playlistEditor
	if !d.open || d.loadingDetail || d.detailErr != "" {
		return 0
	}
	var mask qqmusic.PlaylistEditMask
	if strings.TrimSpace(d.name) != strings.TrimSpace(d.baseName) {
		mask |= qqmusic.PlaylistEditName
	}
	if d.desc != d.baseDesc {
		mask |= qqmusic.PlaylistEditDesc
	}
	if d.newCover != nil {
		mask |= qqmusic.PlaylistEditCover
	}
	if !slices.Equal(playlistTagIDs(d.selectedTags), d.baseTagIDs) {
		mask |= qqmusic.PlaylistEditTags
	}
	return mask
}

func (a *app) playlistEditorDirty() bool {
	d := &a.playlistEditor
	if !d.open {
		return false
	}
	if d.newCover != nil {
		return true
	}
	if d.loadingDetail || d.detailErr != "" {
		return d.nameTouched || d.descTouched || d.tagsTouched
	}
	return a.playlistEditorMask() != 0
}

func playlistEditorNameError(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "歌单名称不能为空"
	}
	if utf8.RuneCountInString(trimmed) > qqmusic.MaxPlaylistNameRunes {
		return fmt.Sprintf("歌单名称不能超过 %d 个字符", qqmusic.MaxPlaylistNameRunes)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "歌单名称含无效字符"
		}
	}
	return ""
}

func playlistEditorDescError(desc string) string {
	if utf8.RuneCountInString(desc) > qqmusic.MaxPlaylistDescRunes {
		return fmt.Sprintf("歌单简介不能超过 %d 个字符", qqmusic.MaxPlaylistDescRunes)
	}
	return ""
}

func (a *app) playlistEditorCanSave() bool {
	d := &a.playlistEditor
	if !d.open || a.profile == nil || a.profile.UserID != d.uid || d.loadingDetail || d.detailErr != "" || d.saving || d.pickingCover {
		return false
	}
	if a.playlistEditorMask() == 0 {
		return false
	}
	if playlistEditorNameError(d.name) != "" || playlistEditorDescError(d.desc) != "" {
		return false
	}
	if len(d.selectedTags) > qqmusic.MaxPlaylistTags {
		return false
	}
	return true
}

func (a *app) togglePlaylistEditorTag(tag qqmusic.PlaylistTag) {
	d := &a.playlistEditor
	if !d.open || d.saving {
		return
	}
	d.confirmDiscard = false
	d.errorMsg = ""
	if idx := slices.IndexFunc(d.selectedTags, func(t qqmusic.PlaylistTag) bool { return t.ID == tag.ID }); idx >= 0 {
		d.selectedTags = slices.Delete(slices.Clone(d.selectedTags), idx, idx+1)
		d.tagsTouched = true
		d.tagLimitHint = false
		return
	}
	if len(d.selectedTags) >= qqmusic.MaxPlaylistTags {
		d.tagLimitHint = true
		return
	}
	d.selectedTags = append(slices.Clone(d.selectedTags), tag)
	d.tagsTouched = true
	d.tagLimitHint = false
}

func (a *app) pickPlaylistEditorCover() {
	d := &a.playlistEditor
	if !d.open || d.saving || d.pickingCover {
		return
	}
	gen := d.gen
	uid := d.uid
	win := a.win
	d.pickingCover = true
	d.coverErr = ""
	d.confirmDiscard = false
	go func() {
		paths, err := pickPlaylistCover(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择歌单封面",
			ButtonLabel: "选择",
			Filters: []mygo.FileFilter{{
				Name:       "图片文件",
				Extensions: []string{"jpg", "jpeg", "png", "webp"},
				MIMETypes:  []string{"image/jpeg", "image/png", "image/webp"},
			}},
		})
		if err != nil {
			a.post(func() {
				if !a.playlistEditor.open || a.playlistEditor.gen != gen {
					return
				}
				a.playlistEditor.pickingCover = false
				a.playlistEditor.coverErr = "无法打开图片选择器"
			})
			return
		}
		if len(paths) == 0 {
			a.post(func() {
				if !a.playlistEditor.open || a.playlistEditor.gen != gen {
					return
				}
				a.playlistEditor.pickingCover = false
			})
			return
		}
		prepared, prepErr := preparePlaylistCoverFile(paths[0])
		a.post(func() {
			if !a.playlistEditor.open || a.playlistEditor.gen != gen || a.profile == nil || a.profile.UserID != uid {
				return
			}
			ed := &a.playlistEditor
			ed.pickingCover = false
			if prepErr != nil {
				ed.coverErr = prepErr.Error()
				return
			}
			ed.coverErr = ""
			ed.errorMsg = ""
			ed.newCover = prepared
			ed.newCoverBmp = ui.NewBitmap(prepared.preview)
		})
	}()
}

func (a *app) revertPlaylistEditorCover() {
	d := &a.playlistEditor
	if !d.open || d.saving {
		return
	}
	d.newCover = nil
	d.newCoverBmp = nil
	d.coverErr = ""
	d.confirmDiscard = false
}

// requestClosePlaylistEditor returns true when the editor closed immediately,
// or false when closing was refused (saving in flight or awaiting discard confirm).
func (a *app) requestClosePlaylistEditor() bool {
	d := &a.playlistEditor
	if !d.open {
		return true
	}
	if d.saving {
		return false
	}
	if a.playlistEditorDirty() && !d.confirmDiscard {
		d.confirmDiscard = true
		a.refreshView()
		return false
	}
	a.closePlaylistEditor()
	return true
}

func (a *app) closePlaylistEditor() {
	d := &a.playlistEditor
	d.gen++
	d.open = false
	d.addTracks = nil
	d.loadingDetail = false
	d.loadingTags = false
	d.saving = false
	d.pickingCover = false
	d.confirmDiscard = false
	d.newCover = nil
	d.newCoverBmp = nil
	a.refreshView()
}

func (a *app) submitPlaylistEditor() {
	d := &a.playlistEditor
	if !a.playlistEditorCanSave() {
		return
	}
	mask := a.playlistEditorMask()
	if mask == 0 {
		return
	}
	gen := d.gen
	uid := d.uid
	pid := d.playlistID
	name := strings.TrimSpace(d.name)
	if pid == 0 {
		a.createFromPlaylistEditor(name)
		return
	}
	desc := d.desc
	tagIDs := playlistTagIDs(d.selectedTags)
	cover := d.newCover

	d.saving = true
	d.confirmDiscard = false
	d.errorMsg = ""
	if cover != nil && cover.uploadedURL == "" {
		d.savePhase = "正在上传封面…"
	} else {
		d.savePhase = "正在保存…"
	}

	go func() {
		var coverURL string
		if cover != nil {
			if cover.uploadedURL != "" {
				coverURL = cover.uploadedURL
			} else {
				uploaded, err := uploadPlaylistCover(cover.filename, cover.mime, cover.data)
				if err != nil {
					a.post(func() {
						if !a.playlistEditor.open || a.playlistEditor.gen != gen {
							return
						}
						a.playlistEditor.saving = false
						a.playlistEditor.savePhase = ""
						a.playlistEditor.errorMsg = err.Error()
					})
					return
				}
				coverURL = uploaded
				a.post(func() {
					if !a.playlistEditor.open || a.playlistEditor.gen != gen {
						return
					}
					if a.playlistEditor.newCover == cover {
						cover.uploadedURL = uploaded
					}
					a.playlistEditor.savePhase = "正在保存…"
				})
			}
		}

		res, err := editPlaylist(pid, qqmusic.PlaylistEditRequest{
			Mask:        mask,
			Name:        name,
			Description: desc,
			CoverURL:    coverURL,
			TagIDs:      tagIDs,
		})
		a.post(func() {
			if a.profile == nil || a.profile.UserID != uid {
				if a.playlistEditor.open && a.playlistEditor.gen == gen {
					a.closePlaylistEditor()
				}
				return
			}
			if !a.playlistEditor.open || a.playlistEditor.gen != gen {
				return
			}
			if err != nil {
				a.playlistEditor.saving = false
				a.playlistEditor.savePhase = ""
				a.playlistEditor.errorMsg = err.Error()
				return
			}
			a.applyPlaylistEditResult(pid, uid, mask, name, desc, coverURL, cover, res)
			a.closePlaylistEditor()
		})
	}()
}

func (a *app) applyPlaylistEditResult(pid, uid int64, mask qqmusic.PlaylistEditMask, name, desc, coverURL string, cover *preparedPlaylistCover, res *qqmusic.PlaylistEditResult) {
	finalName := name
	finalDesc := desc
	finalCover := coverURL
	if res != nil {
		if mask&qqmusic.PlaylistEditName != 0 && res.Name != "" {
			finalName = res.Name
		}
		if mask&qqmusic.PlaylistEditDesc != 0 {
			finalDesc = res.Description
		}
		if mask&qqmusic.PlaylistEditCover != 0 && res.CoverURL != "" {
			finalCover = res.CoverURL
		}
	}

	if mask&qqmusic.PlaylistEditCover != 0 && finalCover != "" && cover != nil && cover.preview != nil && a.art != nil {
		a.art.add(finalCover, &artwork{
			bmp:   ui.NewBitmap(cover.preview),
			data:  cover.data,
			ready: artCover,
			used:  a.art.now(),
			size:  len(cover.data),
		})
	}

	if pl := a.editable(pid); pl != nil {
		if mask&qqmusic.PlaylistEditName != 0 {
			pl.Name = finalName
		}
		if mask&qqmusic.PlaylistEditDesc != 0 {
			pl.Description = finalDesc
		}
		if mask&qqmusic.PlaylistEditCover != 0 && finalCover != "" {
			pl.CoverURL = finalCover
		}
	}
	if pl := a.playlists[pid]; pl != nil {
		if mask&qqmusic.PlaylistEditName != 0 {
			pl.Name = finalName
		}
		if mask&qqmusic.PlaylistEditDesc != 0 {
			pl.Description = finalDesc
		}
		if mask&qqmusic.PlaylistEditCover != 0 && finalCover != "" {
			pl.CoverURL = finalCover
		}
		a.savePlaylistCache(pl)
	}
	a.saveUserPlaylistsCache()

	if a.playlists[pid] != nil {
		a.setPlaylistStale(pid)
		if a.route.page == pagePlaylist && a.route.id == pid {
			a.refreshPlaylist(pid)
		}
	}
	if a.profile != nil && a.profile.UserID == uid {
		a.loadMineWithRefresh(uid, true)
	}

	if res != nil && (res.SafetyHitName || res.SafetyHitDesc) {
		a.toast = "歌单已保存，部分内容可能未通过审核"
	} else {
		a.toast = "歌单信息已更新"
	}
}

func (a *app) playlistEditorDialog() {
	if a.mobile {
		a.mobilePlaylistEditorDialog()
		return
	}
	c := ui.Current()
	d := &a.playlistEditor
	open := ui.NewSignal(d.open)
	ui.Watch(func() bool { a.viewRevision(); return d.open }, func(on, _ bool) {
		if open.Peek() != on {
			open.Set(on)
		}
	})
	ui.Watch(open.Get, func(on, prev bool) {
		if !on && prev && d.open {
			if !a.requestClosePlaylistEditor() {
				open.Set(true)
			}
		}
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		p := a.pal
		backdrop.Style(s.Background(radixInk.Alpha(0.38)))
		panel.Key("playlist-editor").Style(
			s.Width(560),
			s.Dynamic(func() s.Attr {
				maxH := min(float32(680), max(float32(360), c.Size().Get().Height*0.84))
				if c.Preferences().ReduceMotion {
					return s.MaxHeight(maxH)
				}
				return s.Of(
					s.MaxHeight(maxH),
					s.Enter(s.Scale(0.95), s.Opacity(0)),
					s.Exit(s.Scale(0.97), s.Opacity(0)),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true}),
				)
			}),
			s.Radius(18), s.Background(p.bg), s.Overflow(s.Clip),
			s.BorderWidth(1), s.BorderColor(p.hairline),
			s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: radixInk.Alpha(0.42)}),
		)

		nameSig := ui.NewSignal(d.name)
		descSig := ui.NewSignal(d.desc)
		ui.Watch(func() string { a.viewRevision(); return d.name }, func(next, _ string) {
			if nameSig.Peek() != next {
				nameSig.Set(next)
			}
		})
		ui.Watch(func() string { a.viewRevision(); return d.desc }, func(next, _ string) {
			if descSig.Peek() != next {
				descSig.Set(next)
			}
		})

		// Header
		ui.Row().Style(
			s.Padding(18, 20, 14, 24), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline), s.NoShrink(true),
		).Children(func() {
			ui.Text(a.playlistEditorTitle).Style(s.FontSize(17), s.FontWeight(700), s.LetterSpacing(-0.2), s.TextColor(p.text))
			iconButton(iconX, 16, p.muted, "关闭").Style(s.Width(30), s.Height(30)).OnClick(func() {
				a.requestClosePlaylistEditor()
			})
		})

		// Scrollable form body
		ui.ScrollView().Key("playlist-editor-scroll").ScrollbarStyle(compactScrollbarStyle()).Style(
			s.Grow(1), s.MinHeight(0), s.Padding(20, 24),
		).Children(func() {
			ui.Column().Style(s.Gap(20)).Children(func() {
				// Detail load failure banner
				ui.Show(func() bool { a.viewRevision(); return d.detailErr != "" }, func() {
					a.playlistEditorErrorBanner(p, func() string { a.viewRevision(); return d.detailErr }, "重试加载歌单信息", func() {
						a.loadPlaylistEditorDetail(d.gen, d.uid, d.playlistID)
					})
				})

				// Top row: Cover picker + Title
				ui.Row().Style(s.Gap(20), s.Align(s.Center)).Children(func() {
					a.playlistEditorCoverField(p, 128, 14)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Text("歌单名称").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
							ui.Text(func() string {
								n := utf8.RuneCountInString(strings.TrimSpace(nameSig.Get()))
								return fmt.Sprintf("%d / %d", n, qqmusic.MaxPlaylistNameRunes)
							}).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(func() s.Color {
								a.viewRevision()
								errText := playlistEditorNameError(nameSig.Get())
								if errText != "" && (d.nameTouched || utf8.RuneCountInString(strings.TrimSpace(nameSig.Get())) > qqmusic.MaxPlaylistNameRunes) {
									return radixRed(p.dark, 11)
								}
								return p.faint
							}))
						})

						ui.TextInput(nameSig).Placeholder("输入歌单名称").
							OnSubmit(a.action(a.submitPlaylistEditor)).
							Key("playlist-edit-name").Label("歌单名称").
							AutoFocus().
							Disabled(func() bool { a.viewRevision(); return d.saving }).
							OnChange(func() {
								d.name = nameSig.Peek()
								d.nameTouched = true
								d.errorMsg = ""
								d.confirmDiscard = false
								a.refreshView()
							}).
							Style(s.FontSize(14), s.Width(s.Fill))

						ui.Show(func() bool {
							a.viewRevision()
							return d.nameTouched && playlistEditorNameError(nameSig.Get()) != ""
						}, func() {
							ui.Text(func() string { return playlistEditorNameError(nameSig.Get()) }).Style(s.FontSize(11.5), s.TextColor(radixRed(p.dark, 11)))
						})
					})
				})

				// Description
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("歌单简介").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
						ui.Text(func() string {
							n := utf8.RuneCountInString(descSig.Get())
							return fmt.Sprintf("%d / %d", n, qqmusic.MaxPlaylistDescRunes)
						}).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(func() s.Color {
							if playlistEditorDescError(descSig.Get()) != "" {
								return radixRed(p.dark, 11)
							}
							return p.faint
						}))
					})
					ui.TextArea(descSig).
						Placeholder("介绍一下这个歌单的氛围、主题或故事…").
						Lines(3, 5).
						ReadOnly(func() bool { a.viewRevision(); return d.saving }).
						OnSubmit(a.action(a.submitPlaylistEditor)).
						Key("playlist-edit-desc").Label("歌单简介").
						OnChange(func() {
							d.desc = descSig.Peek()
							d.descTouched = true
							d.errorMsg = ""
							d.confirmDiscard = false
							a.refreshView()
						}).
						Style(s.FontSize(13.5), s.Width(s.Fill), s.MaxHeight(132))
					ui.Show(func() bool { return playlistEditorDescError(descSig.Get()) != "" }, func() {
						ui.Text(func() string { return playlistEditorDescError(descSig.Get()) }).
							Style(s.FontSize(11.5), s.TextColor(radixRed(p.dark, 11)))
					})
				})

				// Tags section
				a.playlistEditorTagsSection(p, false)
			})
		})

		// Footer
		a.playlistEditorFooter(p)
	})
}

func (a *app) playlistEditorCoverField(p palette, size, radius float32) {
	d := &a.playlistEditor
	hasCover := func() bool { a.viewRevision(); return d.newCover != nil || d.baseCoverURL != "" }
	hover := ui.NewSignal(false)

	ui.Column().Style(s.Width(size), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		btn := ui.ButtonBase().Key("playlist-edit-cover").Tooltip("支持 JPG、PNG、WebP，自动居中裁剪为正方形").Label(func() string {
			if hasCover() {
				return "更换封面"
			}
			return "添加封面"
		}).FocusRing(true).
			Disabled(func() bool { a.viewRevision(); return d.saving || d.pickingCover }).
			OnHover(hover.Set).
			OnClick(a.action(a.pickPlaylistEditorCover)).
			Style(
				s.Width(size), s.Height(size), s.Radius(radius), s.Overflow(s.Clip),
				s.Background(radixSage(p.dark, 3)),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Spread: -6, Color: p.cardShade}),
				s.Cursor(s.CursorPointer),
			)
		btn.Children(func() {
			ui.DynamicOn(func() struct {
				local *ui.Bitmap
				url   string
			} {
				a.viewRevision()
				return struct {
					local *ui.Bitmap
					url   string
				}{local: d.newCoverBmp, url: d.baseCoverURL}
			}, func(src struct {
				local *ui.Bitmap
				url   string
			}) {
				switch {
				case src.local != nil:
					ui.Image(src.local).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radius))
				case src.url != "":
					a.coverFill(src.url, 300, radius)
				default:
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(7)).Children(func() {
						ui.Icon(iconCamera).Style(s.Width(24), s.Height(24), s.TextColor(p.muted))
						ui.Text("添加封面").Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.muted))
					})
				}
			})

			// Only show the camera badge over an existing image.
			ui.Box().IgnoreInput(true).Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
				s.Radius(radius), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color {
					a.viewRevision()
					if d.pickingCover {
						return radixInk.Alpha(0.48)
					}
					if hover.Get() {
						if !hasCover() {
							return p.hover
						}
						return radixInk.Alpha(0.42)
					}
					return s.Transparent
				}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true}),
			).Children(func() {
				ui.Show(func() bool {
					a.viewRevision()
					return (hover.Get() && hasCover()) || d.pickingCover
				}, func() {
					ui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Icon(iconCamera).Style(s.Width(20), s.Height(20), s.TextColor(radixPaper))
						ui.Text(func() string {
							a.viewRevision()
							if d.pickingCover {
								return "处理中…"
							}
							return "更换封面"
						}).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(radixPaper))
					})
				})
			})

			ui.Show(func() bool {
				a.viewRevision()
				return hasCover() && !hover.Get() && !d.pickingCover
			}, func() {
				ui.Row().IgnoreInput(true).Style(
					s.Position(s.Absolute), s.Bottom(8), s.Right(8),
					s.Padding(4, 8), s.Radius(999), s.Gap(4), s.Align(s.Center),
					s.Background(radixInk.Alpha(0.56)),
				).Children(func() {
					ui.Icon(iconCamera).Style(s.Width(12), s.Height(12), s.TextColor(radixPaper))
					ui.Text("封面").Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(radixPaper), s.SingleLine(true))
				})
			})
		})

		ui.Show(func() bool { a.viewRevision(); return d.newCover != nil }, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("新封面").Style(
					s.FontSize(11), s.FontWeight(600), s.TextColor(radixGreen(p.dark, 11)),
					s.Padding(2, 7), s.Radius(999), s.Background(radixGreen(p.dark, 3)),
				)
				ui.ButtonBase().Key("revert-cover").Label("还原封面").
					Disabled(func() bool { a.viewRevision(); return d.saving }).
					OnClick(a.action(a.revertPlaylistEditorCover)).
					Style(
						s.Padding(2, 6), s.Radius(6), s.TextColor(p.muted),
						s.Hover(s.Background(p.hover), s.TextColor(p.text)),
					).Children(func() {
					ui.Text("还原").Style(s.FontSize(11.5), s.FontWeight(500))
				})
			})
		})

		ui.Show(func() bool { a.viewRevision(); return d.coverErr != "" }, func() {
			ui.Text(func() string { a.viewRevision(); return d.coverErr }).
				Style(s.FontSize(11), s.TextColor(radixRed(p.dark, 11)), s.TextAlign(s.Center), s.LineHeight(1.35))
		})
	})
}

func (a *app) playlistEditorTagsSection(p palette, touchFriendly bool) {
	d := &a.playlistEditor
	chipHeight := float32(26)
	chipPadH := float32(10)
	chipFont := float32(12)
	if touchFriendly {
		chipHeight = 34
		chipPadH = 12
		chipFont = 13
	}

	ui.Column().Style(s.Gap(10)).Children(func() {
		// Section header
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("歌单标签").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
			ui.Text(func() string {
				a.viewRevision()
				return fmt.Sprintf("已选 %d / %d", len(d.selectedTags), qqmusic.MaxPlaylistTags)
			}).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(func() s.Color {
				a.viewRevision()
				if len(d.selectedTags) > 0 {
					return radixGreen(p.dark, 11)
				}
				return p.faint
			}))
			ui.Show(func() bool { a.viewRevision(); return d.tagLimitHint }, func() {
				ui.Text("最多选择 3 个标签").Style(s.FontSize(11.5), s.TextColor(radixRed(p.dark, 11)))
			})
			ui.Box().Style(s.Grow(1))
			ui.ButtonBase().Key("toggle-tags-panel").Label(func() string {
				a.viewRevision()
				if d.tagsExpanded {
					return "收起标签列表"
				}
				return "展开标签列表"
			}).OnClick(a.action(func() {
				d.tagsExpanded = !d.tagsExpanded
				if d.tagsExpanded && !d.loadingTags && len(a.playlistTags) == 0 {
					a.loadPlaylistEditorTags(d.gen, d.uid)
				}
			})).Style(
				s.Padding(3, 8), s.Radius(6), s.TextColor(p.muted),
				s.Hover(s.Background(p.hover), s.TextColor(p.text)),
			).Children(func() {
				ui.Text(func() string {
					a.viewRevision()
					if d.tagsExpanded {
						return "收起"
					}
					return "选择标签"
				}).Style(s.FontSize(12), s.FontWeight(500))
			})
		})

		// Selected tag pills (quick remove)
		ui.DynamicOn(func() string {
			a.viewRevision()
			return playlistTagSelectionKey(d.selectedTags)
		}, func(string) {
			if len(d.selectedTags) == 0 {
				return
			}
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				for _, tag := range d.selectedTags {
					t := tag
					pill := ui.ButtonBase().Key(fmt.Sprintf("selected-tag-%d", t.ID)).Label("移除标签 "+t.Name).
						Disabled(func() bool { a.viewRevision(); return d.saving }).
						OnClick(a.action(func() { a.togglePlaylistEditorTag(t) })).
						Style(
							s.Height(chipHeight), s.Padding(0, 8, 0, 10), s.Radius(999),
							s.Gap(5), s.Align(s.Center),
							s.Background(radixGreen(p.dark, 3)), s.TextColor(radixGreen(p.dark, 11)),
							s.Hover(s.Background(radixGreen(p.dark, 4))),
						)
					pill.Children(func() {
						ui.Text(t.Name).Style(s.FontSize(chipFont), s.FontWeight(600), s.SingleLine(true))
						ui.Icon(iconX).Style(s.Width(11), s.Height(11))
					})
				}
			})
		})

		// Categorized tag panel
		ui.Show(func() bool { a.viewRevision(); return d.tagsExpanded }, func() {
			panelBg := radixSage(p.dark, 2)
			if !p.dark {
				panelBg = radixSage(false, 2)
			}
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(12, 14), s.Radius(12),
				s.Background(panelBg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Gap(10),
			).Children(func() {
				type tagViewState struct {
					loading bool
					err     string
					groups  int
				}
				ui.DynamicOn(func() tagViewState {
					a.viewRevision()
					return tagViewState{loading: d.loadingTags, err: d.tagsErr, groups: len(a.playlistTags)}
				}, func(st tagViewState) {
					if st.loading && st.groups == 0 {
						sh := a.pageShimmer()
						for row := range 3 {
							ui.Row().Key(row).Style(s.Gap(10), s.Align(s.Center)).Children(func() {
								sh.bone(6).Style(s.Width(42), s.Height(18))
								sh.bone(13).Style(s.Height(24), s.Grow(1))
							})
						}
						return
					}
					if st.err != "" && st.groups == 0 {
						ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
							ui.Text(st.err).Style(s.FontSize(12.5), s.TextColor(p.muted))
							pillButton(nil, "重试", p.hover.Over(p.bg), p.text).Label("重试加载标签").
								Style(s.Height(28), s.Padding(0, 12)).
								OnClick(a.action(func() { a.loadPlaylistEditorTags(d.gen, d.uid) }))
						})
						return
					}
					for gi, g := range a.playlistTags {
						if gi > 0 {
							ui.Box().Style(s.Height(0.5), s.Background(p.hairline))
						}
						ui.Row().Key(g.Name).Style(s.Align(s.Start), s.Gap(10)).Children(func() {
							ui.Text(g.Name).Style(
								s.Width(46), s.Padding(4, 0), s.FontSize(12), s.FontWeight(600),
								s.TextColor(p.muted), s.SingleLine(true), s.NoShrink(true),
							)
							ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Wrap(true), s.Gap(6)).Children(func() {
								for _, tag := range g.Tags {
									t := tag
									selected := func() bool {
										a.viewRevision()
										return slices.ContainsFunc(d.selectedTags, func(x qqmusic.PlaylistTag) bool { return x.ID == t.ID })
									}
									atLimit := func() bool {
										a.viewRevision()
										return len(d.selectedTags) >= qqmusic.MaxPlaylistTags && !selected()
									}
									chip := ui.ButtonBase().Key(t.ID).Label(t.Name).FocusRing(false).
										AccessSelected(selected).
										Disabled(func() bool { a.viewRevision(); return d.saving }).
										OnClick(a.action(func() { a.togglePlaylistEditorTag(t) })).
										Style(
											s.Height(chipHeight), s.Padding(0, chipPadH), s.Radius(999),
											s.Align(s.Center),
											s.Dynamic(func() s.Attr {
												if selected() {
													return s.Of(s.Background(radixGreen(p.dark, 3)), s.TextColor(radixGreen(p.dark, 11)))
												}
												if atLimit() {
													return s.Of(s.Background(s.Transparent), s.TextColor(p.muted), s.Opacity(0.45))
												}
												return s.Of(s.Background(s.Transparent), s.TextColor(p.text), s.Hover(s.Background(p.hover)))
											}),
											ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Colors: true}),
										)
									chip.Children(func() {
										ui.Text(t.Name).Style(s.FontSize(chipFont), s.FontWeight(func() s.Weight {
											if selected() {
												return 600
											}
											return 450
										}), s.SingleLine(true))
									})
								}
							})
						})
					}
				})
			})
		})
	})
}

func playlistTagSelectionKey(tags []qqmusic.PlaylistTag) string {
	if len(tags) == 0 {
		return ""
	}
	var b strings.Builder
	for i, t := range tags {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d:%s", t.ID, t.Name)
	}
	return b.String()
}

func (a *app) playlistEditorErrorBanner(p palette, msg func() string, retryLabel string, retry func()) {
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Align(s.Center), s.Gap(10),
		s.Background(radixRed(p.dark, 3)), s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6)),
	).Children(func() {
		ui.Text(msg).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(radixRed(p.dark, 11)), s.LineHeight(1.4))
		pillButton(nil, "重试", p.bg, radixRed(p.dark, 11)).Label(retryLabel).
			Style(s.Height(28), s.Padding(0, 12)).
			OnClick(a.action(retry))
	})
}

func (a *app) playlistEditorFooter(p palette) {
	d := &a.playlistEditor
	ui.Row().Style(
		s.Padding(14, 24, 18, 24), s.Align(s.Center), s.Gap(12),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.hairline), s.NoShrink(true),
	).Children(func() {
		ui.DynamicOn(func() bool { a.viewRevision(); return d.confirmDiscard }, func(confirm bool) {
			if confirm {
				ui.Text("有未保存的修改，确定放弃吗？").Style(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(500), s.TextColor(p.text),
				)
				pillButton(nil, "继续编辑", p.hover.Over(p.bg), p.text).OnClick(a.action(func() {
					d.confirmDiscard = false
				}))
				pillButton(nil, "放弃修改", radixRed(p.dark, 3), radixRed(p.dark, 11)).
					Style(s.BorderWidth(1), s.BorderColor(radixRed(p.dark, 6))).
					OnClick(a.action(a.closePlaylistEditor))
				return
			}

			ui.Text(func() string {
				a.viewRevision()
				switch {
				case d.errorMsg != "":
					return d.errorMsg
				case d.saving && d.savePhase != "":
					return d.savePhase
				case d.loadingDetail:
					return "正在读取歌单信息…"
				default:
					return ""
				}
			}).Style(
				s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.MaxLines(2), s.LineHeight(1.35),
				s.TextColor(func() s.Color {
					a.viewRevision()
					if d.errorMsg != "" {
						return radixRed(p.dark, 11)
					}
					return p.muted
				}),
			)

			pillButton(nil, "取消", p.hover.Over(p.bg), p.text).
				Disabled(func() bool { a.viewRevision(); return d.saving }).
				OnClick(func() { a.requestClosePlaylistEditor() })

			ui.ButtonBase().Key("playlist-edit-save").Label(a.playlistEditorAction).FocusRing(false).
				Disabled(func() bool { a.viewRevision(); return !a.playlistEditorCanSave() }).
				OnClick(a.action(a.submitPlaylistEditor)).
				Style(
					s.Height(36), s.Padding(0, 20), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
					s.Background(p.accent), s.TextColor(p.onAccent),
					s.Hover(s.Opacity(0.92)), s.Pressed(s.Scale(0.97)), s.Disabled(s.Opacity(0.45)),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Opacity: true, Pose: true}),
				).Children(func() {
				ui.Text(a.playlistEditorButtonText).Style(s.FontSize(13.5), s.FontWeight(600), s.SingleLine(true))
			})
		})
	})
}
