package qqmusic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// PlayHistoryTypeSong identifies song entries in QQ Music's PlayRecently APIs.
const PlayHistoryTypeSong = 2

var playHistoryGUID = sync.OnceValue(searchID)

func playHistoryComm(s Session) map[string]any {
	return map[string]any{
		"format":   "json",
		"ct":       20,
		"cv":       2276,
		"platform": "wk_v17",
		"uin":      s.MusicID,
		"guid":     playHistoryGUID(),
	}
}

func playHistoryHeaders(s Session) map[string]string {
	return map[string]string{
		"Cookie": "uin=o" + s.MusicID + "; qm_keyst=" + s.MusicKey + "; qqmusic_key=" + s.MusicKey,
	}
}

func playHistorySession(ctx context.Context) (Session, error) {
	s, err := activeSessionContext(ctx)
	if err != nil {
		return Session{}, err
	}
	if !s.valid() {
		return Session{}, errors.New("请先登录 QQ 音乐")
	}
	return s, nil
}

// ReportPlayRecentlyContext writes a song play to QQ Music's cloud Recent Plays list.
func ReportPlayRecentlyContext(ctx context.Context, songID int64, lastTime time.Time, listenCount int) error {
	if songID <= 0 {
		return errors.New("qqmusic: invalid song ID")
	}
	if listenCount <= 0 {
		listenCount = 1
	}
	ts := lastTime.Unix()
	if lastTime.IsZero() || ts <= 0 {
		ts = time.Now().Unix()
	}
	s, err := playHistorySession(ctx)
	if err != nil {
		return err
	}
	return reportPlayRecentlyWithSession(ctx, s, songID, ts, listenCount)
}

func reportPlayRecentlyWithSession(ctx context.Context, s Session, songID, lastTimeSec int64, listenCount int) error {
	if err := sameSession(s); err != nil {
		return err
	}
	param := map[string]any{
		"data": []map[string]any{
			{
				"id":        strconv.FormatInt(songID, 10),
				"lastTime":  lastTimeSec,
				"listenCnt": listenCount,
				"type":      PlayHistoryTypeSong,
			},
		},
	}
	return writeRecent(ctx, s, "ReportPlayRecentlyInfo", param)
}

func writeRecent(ctx context.Context, s Session, method string, param any) error {
	var data struct {
		Ret      *int64 `json:"ret"`
		TimeList []struct {
			Type           int64  `json:"type"`
			UpdateTime     int64  `json:"updateTime"`
			LastUpdateTime int64  `json:"lastUpdateTime"`
			Code           *int64 `json:"code"`
		} `json:"timeList"`
	}
	if err := rpcWithSession(ctx, s, "music.musicasset.PlayRecentlyWrite", method, param, &data, playHistoryComm(s), playHistoryHeaders(s)); err != nil {
		return err
	}
	if data.Ret == nil || *data.Ret != 0 {
		if data.Ret == nil {
			return fmt.Errorf("qqmusic: %s missing ret", method)
		}
		return fmt.Errorf("qqmusic: %s rejected (ret=%d)", method, *data.Ret)
	}
	if len(data.TimeList) == 0 {
		return fmt.Errorf("qqmusic: %s returned empty timeList", method)
	}
	matchedSong := false
	for _, item := range data.TimeList {
		if item.Code == nil {
			return fmt.Errorf("qqmusic: %s missing timeList code", method)
		}
		if *item.Code != 0 {
			return fmt.Errorf("qqmusic: %s failed for type=%d (code=%d)", method, item.Type, *item.Code)
		}
		if item.Type == PlayHistoryTypeSong {
			matchedSong = true
		}
	}
	if !matchedSong {
		return fmt.Errorf("qqmusic: %s missing song timeList entry", method)
	}
	return nil
}

// ReportListeningContext reports a song listening event to QQ Music's independent
// listening telemetry channel used by official listening stats and annual reports.
func ReportListeningContext(ctx context.Context, songID int64, songType int) error {
	if songID <= 0 {
		return errors.New("qqmusic: invalid song ID")
	}
	if songType < 0 {
		return errors.New("qqmusic: invalid song type")
	}
	s, err := playHistorySession(ctx)
	if err != nil {
		return err
	}
	return reportListeningWithSession(ctx, s, songID, songType)
}

func reportListeningWithSession(ctx context.Context, s Session, songID int64, songType int) error {
	if err := sameSession(s); err != nil {
		return err
	}
	param := map[string]any{
		"songId":   songID,
		"songType": songType,
	}
	var data struct {
		Code         *int64 `json:"code"`
		ErrMsg       string `json:"errmsg"`
		NeedPlayList int    `json:"needPlayList"`
	}
	if err := rpcWithSession(ctx, s, "music.richFlag.listening", "ListeningMusicReport", param, &data, playHistoryComm(s), playHistoryHeaders(s)); err != nil {
		return err
	}
	if data.Code == nil {
		return errors.New("qqmusic: ListeningMusicReport missing code")
	}
	if *data.Code != 0 {
		if data.ErrMsg != "" {
			return fmt.Errorf("qqmusic: ListeningMusicReport rejected (code=%d, errmsg=%s)", *data.Code, data.ErrMsg)
		}
		return fmt.Errorf("qqmusic: ListeningMusicReport rejected (code=%d)", *data.Code)
	}
	return nil
}

// ReportPlayHistoryContext reports a song play through both official channels
// (PlayRecentlyWrite + ListeningMusicReport) concurrently on one validated session.
func ReportPlayHistoryContext(ctx context.Context, songID int64, playedAt time.Time) error {
	if songID <= 0 {
		return errors.New("qqmusic: invalid song ID")
	}
	s, err := playHistorySession(ctx)
	if err != nil {
		return err
	}
	ts := playedAt.Unix()
	if playedAt.IsZero() || ts <= 0 {
		ts = time.Now().Unix()
	}
	var (
		wg        sync.WaitGroup
		errRecent error
		errListen error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errRecent = reportPlayRecentlyWithSession(ctx, s, songID, ts, 1)
	}()
	go func() {
		defer wg.Done()
		errListen = reportListeningWithSession(ctx, s, songID, 0)
	}()
	wg.Wait()
	return errors.Join(errRecent, errListen)
}
