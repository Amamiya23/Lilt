package qqmusic

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	MaxPlaylistNameRunes = 20
	MaxPlaylistDescRunes = 10000
	MaxPlaylistTags      = 3
)

// PlaylistEditMask selects which metadata fields EditPlaylist applies.
// Bit 16 (dirShow) is intentionally omitted because QQ Music rejects/ignores setting dirShow=0.
type PlaylistEditMask int

const (
	PlaylistEditName  PlaylistEditMask = 1
	PlaylistEditDesc  PlaylistEditMask = 2
	PlaylistEditCover PlaylistEditMask = 4
	PlaylistEditTags  PlaylistEditMask = 8
	PlaylistEditAll   PlaylistEditMask = PlaylistEditName | PlaylistEditDesc | PlaylistEditCover | PlaylistEditTags
)

// PlaylistTag is one selectable tag returned by PlaylistTag.getPlaylistTag or attached to a playlist.
type PlaylistTag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// PlaylistTagGroup is one category of selectable playlist tags.
type PlaylistTagGroup struct {
	Name string        `json:"name"`
	Tags []PlaylistTag `json:"tags"`
}

// PlaylistEditInfo is the authoritative metadata snapshot for editing an owned playlist.
type PlaylistEditInfo struct {
	ID          int64
	DirID       int64
	Name        string
	Description string
	CoverURL    string
	Tags        []PlaylistTag
}

// PlaylistEditRequest specifies the dirty fields to write via PlaylistBaseWrite.EditPlaylist.
type PlaylistEditRequest struct {
	Mask        PlaylistEditMask
	Name        string
	Description string
	CoverURL    string
	TagIDs      []int64
}

// PlaylistEditResult reports the server-confirmed metadata write outcome.
type PlaylistEditResult struct {
	ID            int64
	DirID         int64
	Name          string
	Description   string
	CoverURL      string
	ResultMask    int
	SafetyHitName bool
	SafetyHitDesc bool
	UpdateTime    int64
}

// PlaylistEditError carries a user-facing Chinese message mapped from a QQ Music server code.
type PlaylistEditError struct {
	Code    int
	Message string
	Err     error
}

func (e *PlaylistEditError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("歌单编辑失败（错误码 %d）", e.Code)
}

func (e *PlaylistEditError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

var playlistEditGUID = sync.OnceValue(func() string {
	n, err := rand.Int(rand.Reader, big.NewInt(9_000_000_000))
	if err != nil {
		return "1000000000"
	}
	return strconv.FormatInt(1_000_000_000+n.Int64(), 10)
})

var playlistEditNow = time.Now

func playlistEditComm(s Session) map[string]any {
	comm := map[string]any{
		"format":      "json",
		"ct":          20,
		"cv":          2276,
		"platform":    "wk_v17",
		"inCharset":   "utf-8",
		"outCharset":  "utf-8",
		"notice":      0,
		"needNewCode": 1,
		"guid":        playlistEditGUID(),
	}
	if s.MusicID != "" {
		comm["uin"] = s.MusicID
	}
	return comm
}

func playlistEditHeaders(s Session) map[string]string {
	if s.MusicKey == "" || s.MusicID == "" {
		return nil
	}
	return map[string]string{
		"Cookie": "uin=o" + s.MusicID + "; qm_keyst=" + s.MusicKey + "; qqmusic_key=" + s.MusicKey,
	}
}

func rpcPlaylistEditBound(ctx context.Context, initSess Session, module, method string, param any, out any) error {
	if err := sameSession(initSess); err != nil {
		return err
	}
	return rpcWithSession(ctx, initSess, module, method, param, out, playlistEditComm(initSess), playlistEditHeaders(initSess))
}

func playlistEditErrorMessage(code int, serverMsg string) string {
	switch code {
	case 80080:
		return "自建歌单数量已达上限"
	case 80081:
		return "歌单名已存在，请换一个名称"
	case 80082:
		return "不能操作系统类歌单"
	case 80083:
		return "歌单不存在或已被删除"
	case 80084:
		return "操作过于频繁，请稍后再试"
	case 80085:
		return "当前地区暂不支持此操作"
	case 80086:
		return "该操作需要先完成实名认证"
	case 1101:
		return "参数无效，请检查后重试"
	case 1000, 104400, 104401:
		return "登录状态已失效，请重新登录"
	}
	if msg := strings.TrimSpace(serverMsg); msg != "" {
		return msg
	}
	return ""
}

func mapPlaylistEditError(err error) error {
	if err == nil {
		return nil
	}
	var proto *ProtocolError
	if errors.As(err, &proto) {
		var serverMsg string
		if proto.Data != nil {
			if s, ok := proto.Data["msg"].(string); ok {
				serverMsg = s
			} else if s, ok := proto.Data["ErrMsg"].(string); ok {
				serverMsg = s
			}
		}
		if msg := playlistEditErrorMessage(proto.Code, serverMsg); msg != "" {
			return &PlaylistEditError{Code: proto.Code, Message: msg, Err: err}
		}
	}
	return err
}

func ordinaryPlaylistWK17(ctx context.Context, s Session, id int64) (object, error) {
	if id <= 0 {
		return nil, errors.New("只能编辑自己创建的普通歌单")
	}
	var data object
	if err := rpcPlaylistEditBound(ctx, s, "music.musicasset.PlaylistBaseRead", "GetPlaylistByUin", map[string]any{"uin": s.MusicID}, &data); err != nil {
		return nil, mapPlaylistEditError(err)
	}
	var found object
	matches := 0
	for _, o := range objects(data, "v_playlist") {
		if number(o, "tid") == id {
			found = o
			matches++
		}
	}
	if matches != 1 || number(found, "dirId") <= 0 || number(found, "dirId") >= 200 || number(found, "dirType") != 0 {
		return nil, errors.New("只能编辑自己创建的普通歌单")
	}
	if uin := text(found, "uin"); uin != "" && uin != s.MusicID {
		return nil, errors.New("不能编辑其他用户的歌单")
	}
	return found, nil
}

var playlistTagsCache struct {
	mu     sync.RWMutex
	groups []PlaylistTagGroup
}

func resetPlaylistTagsCache() {
	playlistTagsCache.mu.Lock()
	playlistTagsCache.groups = nil
	playlistTagsCache.mu.Unlock()
}

func cloneTagGroups(groups []PlaylistTagGroup) []PlaylistTagGroup {
	if len(groups) == 0 {
		return nil
	}
	out := make([]PlaylistTagGroup, len(groups))
	for i, g := range groups {
		out[i] = PlaylistTagGroup{
			Name: g.Name,
			Tags: append([]PlaylistTag(nil), g.Tags...),
		}
	}
	return out
}

// PlaylistTags fetches selectable playlist tags (usable == 1 only) grouped by category.
func PlaylistTags() ([]PlaylistTagGroup, error) {
	playlistTagsCache.mu.RLock()
	if len(playlistTagsCache.groups) > 0 {
		cached := cloneTagGroups(playlistTagsCache.groups)
		playlistTagsCache.mu.RUnlock()
		return cached, nil
	}
	playlistTagsCache.mu.RUnlock()

	s, err := activeSession()
	if err != nil {
		return nil, err
	}
	var data struct {
		Categories []struct {
			Name  string `json:"categoryGroupName"`
			Items []struct {
				ID     int64  `json:"categoryId"`
				Name   string `json:"categoryName"`
				Usable int    `json:"usable"`
			} `json:"items"`
		} `json:"categories"`
	}
	if err := rpcWithSession(context.Background(), s, "music.musicasset.PlaylistTag", "getPlaylistTag", map[string]any{}, &data, playlistEditComm(s), playlistEditHeaders(s)); err != nil {
		return nil, mapPlaylistEditError(err)
	}
	groups := make([]PlaylistTagGroup, 0, len(data.Categories))
	for _, cat := range data.Categories {
		groupName := strings.TrimSpace(cat.Name)
		if groupName == "" {
			continue
		}
		tags := make([]PlaylistTag, 0, len(cat.Items))
		seen := make(map[int64]bool, len(cat.Items))
		for _, item := range cat.Items {
			name := strings.TrimSpace(item.Name)
			if item.Usable != 1 || item.ID <= 0 || name == "" || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			tags = append(tags, PlaylistTag{ID: item.ID, Name: name})
		}
		if len(tags) > 0 {
			groups = append(groups, PlaylistTagGroup{Name: groupName, Tags: tags})
		}
	}
	if len(groups) == 0 {
		return nil, errors.New("未获取到可选歌单标签")
	}
	playlistTagsCache.mu.Lock()
	playlistTagsCache.groups = cloneTagGroups(groups)
	playlistTagsCache.mu.Unlock()
	return groups, nil
}

// PlaylistEditDetail reads the authoritative metadata (title, desc, cover, tags)
// for editing an owned playlist identified by its global tid.
func PlaylistEditDetail(id int64) (*PlaylistEditInfo, error) {
	ctx := context.Background()
	s, err := signedSession()
	if err != nil {
		return nil, err
	}
	entry, err := ordinaryPlaylistWK17(ctx, s, id)
	if err != nil {
		return nil, err
	}
	dirID := number(entry, "dirId")

	var data object
	if err := rpcPlaylistEditBound(ctx, s, "music.srfDissInfo.aiDissInfo", "uniform_get_Dissinfo", map[string]any{
		"dirid":    dirID,
		"optype":   3,
		"tag":      1,
		"userinfo": 0,
		"pic_dpi":  300,
	}, &data); err != nil {
		return nil, mapPlaylistEditError(err)
	}
	if rawCode, ok := data["code"]; ok && hasRaw(rawCode) {
		if code, ok := parseNumber(rawCode); ok && code != 0 {
			return nil, mapPlaylistEditError(&ProtocolError{Code: int(code), Module: "music.srfDissInfo.aiDissInfo", Method: "uniform_get_Dissinfo"})
		}
	}

	info := obj(data["dirinfo"])
	if info == nil {
		return nil, errors.New("QQ 音乐未返回歌单设置")
	}
	if gotDir := number(info, "dirid"); gotDir != 0 && gotDir != dirID {
		return nil, errors.New("QQ 音乐返回的歌单标识不一致")
	}

	out := &PlaylistEditInfo{
		ID:          id,
		DirID:       dirID,
		Name:        text(info, "title"),
		Description: text(info, "desc"),
		CoverURL:    text(info, "picurl"),
		Tags:        parseEditDetailTags(info, entry),
	}
	if out.Name == "" {
		out.Name = text(entry, "dirName")
	}
	if out.Description == "" {
		out.Description = text(entry, "desc")
	}
	if out.CoverURL == "" {
		out.CoverURL = text(entry, "bigpicUrl", "picUrl")
	}
	return out, nil
}

func parseEditDetailTags(info, entry object) []PlaylistTag {
	var tags []PlaylistTag
	seen := map[int64]bool{}
	for _, rawTag := range objects(info, "tag") {
		id := number(rawTag, "id", "categoryId")
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		tags = append(tags, PlaylistTag{ID: id, Name: strings.TrimSpace(text(rawTag, "name", "categoryName"))})
		if len(tags) >= MaxPlaylistTags {
			return tags
		}
	}
	if len(tags) > 0 {
		return tags
	}
	if rawVec, ok := info["vec_tagid"]; ok && hasRaw(rawVec) {
		var ids []json.RawMessage
		if json.Unmarshal(rawVec, &ids) == nil {
			for _, rawID := range ids {
				if id, ok := parseNumber(rawID); ok && id > 0 && !seen[id] {
					seen[id] = true
					tags = append(tags, PlaylistTag{ID: id})
					if len(tags) >= MaxPlaylistTags {
						return tags
					}
				}
			}
		}
	}
	if len(tags) > 0 {
		return tags
	}
	if rawList := strings.TrimSpace(text(entry, "strTagIdList")); rawList != "" {
		for _, part := range strings.Split(rawList, ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 && !seen[id] {
				seen[id] = true
				tags = append(tags, PlaylistTag{ID: id})
				if len(tags) >= MaxPlaylistTags {
					return tags
				}
			}
		}
	}
	return tags
}

// UploadPlaylistCover uploads an image to QQ Music's songlist bucket via
// music.filesys.FileSystem.PutImage and returns the raw cover URL.
func UploadPlaylistCover(filename, mimeType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("封面图片数据为空")
	}
	s, err := signedSession()
	if err != nil {
		return "", err
	}
	mime, ext, err := normalizeCoverMIME(filename, mimeType, data)
	if err != nil {
		return "", err
	}
	remoteName := fmt.Sprintf("%s_%d.%s", s.MusicID, playlistEditNow().UnixMilli(), ext)
	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)

	var resp struct {
		ErrCode int    `json:"ErrCode"`
		ErrMsg  string `json:"ErrMsg"`
		URL     string `json:"URL"`
	}
	if err := rpcPlaylistEditBound(context.Background(), s, "music.filesys.FileSystem", "PutImage", map[string]any{
		"BusID":    "songlist",
		"FileName": remoteName,
		"Data":     dataURL,
	}, &resp); err != nil {
		return "", mapPlaylistEditError(err)
	}
	if resp.ErrCode != 0 {
		msg := playlistEditErrorMessage(resp.ErrCode, resp.ErrMsg)
		if msg == "" {
			msg = fmt.Sprintf("上传封面失败（错误码 %d）", resp.ErrCode)
		}
		return "", &PlaylistEditError{Code: resp.ErrCode, Message: msg}
	}
	rawURL := strings.TrimSpace(resp.URL)
	if rawURL == "" {
		return "", errors.New("上传封面失败：未返回图片地址")
	}
	return rawURL, nil
}

func normalizeCoverMIME(filename, mimeType string, data []byte) (mime, ext string, err error) {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	if m == "" {
		m = strings.ToLower(http.DetectContentType(data))
	}
	switch m {
	case "image/jpeg", "image/jpg":
		return "image/jpeg", "jpg", nil
	case "image/png":
		return "image/png", "png", nil
	default:
		switch strings.ToLower(path.Ext(strings.ReplaceAll(filename, `\`, "/"))) {
		case ".jpg", ".jpeg":
			return "image/jpeg", "jpg", nil
		case ".png":
			return "image/png", "png", nil
		}
		return "", "", errors.New("仅支持上传 JPG 或 PNG 格式封面")
	}
}

func validatePlaylistEditRequest(req PlaylistEditRequest) (tagList string, err error) {
	if req.Mask == 0 || req.Mask&^PlaylistEditAll != 0 {
		return "", errors.New("无效的歌单编辑字段")
	}
	if req.Mask&PlaylistEditName != 0 {
		if err := playlistName(req.Name); err != nil {
			return "", err
		}
	}
	if req.Mask&PlaylistEditDesc != 0 {
		if utf8.RuneCountInString(req.Description) > MaxPlaylistDescRunes {
			return "", fmt.Errorf("歌单简介不能超过 %d 个字符", MaxPlaylistDescRunes)
		}
	}
	if req.Mask&PlaylistEditCover != 0 {
		pic := strings.TrimSpace(req.CoverURL)
		if pic == "" {
			return "", errors.New("歌单封面地址无效")
		}
		u, parseErr := url.Parse(pic)
		if parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", errors.New("歌单封面地址无效")
		}
		if strings.Contains(u.RawQuery, "imageView2") {
			return "", errors.New("歌单封面地址不能包含缩略图参数")
		}
	}
	if req.Mask&PlaylistEditTags != 0 {
		if len(req.TagIDs) > MaxPlaylistTags {
			return "", fmt.Errorf("最多只能选择 %d 个标签", MaxPlaylistTags)
		}
		seen := make(map[int64]bool, len(req.TagIDs))
		parts := make([]string, 0, len(req.TagIDs))
		for _, id := range req.TagIDs {
			if id <= 0 {
				return "", errors.New("歌单标签无效")
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			parts = append(parts, strconv.FormatInt(id, 10))
		}
		tagList = strings.Join(parts, ",")
	}
	return tagList, nil
}

// EditPlaylist updates the masked fields (name/desc/cover/tags) of an owned playlist.
func EditPlaylist(id int64, req PlaylistEditRequest) (*PlaylistEditResult, error) {
	tagList, err := validatePlaylistEditRequest(req)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	initSess, err := signedSession()
	if err != nil {
		return nil, err
	}
	entry, err := ordinaryPlaylistWK17(ctx, initSess, id)
	if err != nil {
		return nil, err
	}
	dirID := number(entry, "dirId")

	param := map[string]any{
		"dirId":         dirID,
		"mask":          int(req.Mask),
		"dirNewName":    "",
		"dirNewDesc":    "",
		"dirNewPicUrl":  "",
		"dirNewtaglist": "",
	}
	if req.Mask&PlaylistEditName != 0 {
		param["dirNewName"] = req.Name
	}
	if req.Mask&PlaylistEditDesc != 0 {
		param["dirNewDesc"] = req.Description
	}
	if req.Mask&PlaylistEditCover != 0 {
		param["dirNewPicUrl"] = strings.TrimSpace(req.CoverURL)
	}
	if req.Mask&PlaylistEditTags != 0 {
		param["dirNewtaglist"] = tagList
	}

	var data object
	if err := rpcPlaylistEditBound(ctx, initSess, "music.musicasset.PlaylistBaseWrite", "EditPlaylist", param, &data); err != nil {
		return nil, mapPlaylistEditError(err)
	}
	retRaw, ok := data["retCode"]
	retCode, retOK := parseNumber(retRaw)
	if !ok || !retOK || retCode != 0 {
		code := int(retCode)
		msg := playlistEditErrorMessage(code, text(data, "msg"))
		if msg == "" {
			msg = fmt.Sprintf("保存歌单失败（retCode %s）", string(retRaw))
		}
		return nil, &PlaylistEditError{Code: code, Message: msg}
	}
	result := obj(data["result"])
	if result == nil {
		return nil, errors.New("QQ 音乐未返回歌单保存结果")
	}
	if gotTID := number(result, "tid"); gotTID != 0 && gotTID != id {
		return nil, errors.New("QQ 音乐返回的歌单标识不一致")
	}
	if gotDir := number(result, "dirId"); gotDir != 0 && gotDir != dirID {
		return nil, errors.New("QQ 音乐返回的歌单目录不一致")
	}
	resultMask := int(number(result, "resultMask"))
	if resultMask&int(req.Mask) != int(req.Mask) {
		return nil, errors.New("QQ 音乐未确认歌单修改结果")
	}
	var safetyName, safetyDesc bool
	_ = json.Unmarshal(result["bSafetyHitName"], &safetyName)
	_ = json.Unmarshal(result["bSafetyHitDesc"], &safetyDesc)

	return &PlaylistEditResult{
		ID:            id,
		DirID:         dirID,
		Name:          text(result, "dirName"),
		Description:   text(result, "dirDesc"),
		CoverURL:      text(result, "dirPicUrl"),
		ResultMask:    resultMask,
		SafetyHitName: safetyName,
		SafetyHitDesc: safetyDesc,
		UpdateTime:    number(result, "updateTime"),
	}, nil
}
