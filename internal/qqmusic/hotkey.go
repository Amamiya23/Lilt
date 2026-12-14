package qqmusic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	hotSearchLifetime = 5 * time.Minute
	hotSearchModule   = "tencent_musicsoso_hotkey.HotkeyService"
	hotSearchMethod   = "GetHotkeyForQQMusicPC"
)

type hotSearchService struct {
	requests requestGroup[[]HotSearchItem]
	mu       sync.Mutex
	items    []HotSearchItem
	at       time.Time
}

var hotSearches = &hotSearchService{}

// HotSearches returns QQ Music's current PC hot search keywords without login.
func HotSearches() ([]HotSearchItem, error) {
	return HotSearchesContext(context.Background())
}

// HotSearchesContext shares concurrent reads and caches the hot search snapshot.
func HotSearchesContext(ctx context.Context) ([]HotSearchItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	service := hotSearches
	if items, ok := service.get(time.Now()); ok {
		return items, nil
	}
	return service.requests.do(ctx, "pc", func(shared context.Context) ([]HotSearchItem, error) {
		if items, ok := service.get(time.Now()); ok {
			return items, nil
		}
		items, err := fetchHotSearches(shared)
		if err != nil {
			return nil, err
		}
		if err := shared.Err(); err != nil {
			return nil, err
		}
		service.put(items, time.Now())
		return items, nil
	})
}

func (s *hotSearchService) get(now time.Time) ([]HotSearchItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 || now.Sub(s.at) >= hotSearchLifetime {
		return nil, false
	}
	return append([]HotSearchItem(nil), s.items...), true
}

func (s *hotSearchService) put(items []HotSearchItem, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append([]HotSearchItem(nil), items...)
	s.at = now
}

func fetchHotSearches(ctx context.Context) ([]HotSearchItem, error) {
	comm := map[string]any{"format": "json", "ct": 24, "cv": 0}
	var data object
	if err := rpcWithSession(ctx, Session{}, hotSearchModule, hotSearchMethod, map[string]any{}, &data, comm, nil); err != nil {
		return nil, err
	}
	return decodeHotSearches(data)
}

func decodeHotSearches(data object) ([]HotSearchItem, error) {
	if data == nil {
		return nil, fmt.Errorf("qqmusic: missing hot search payload")
	}
	if rawCode, ok := data["ret_code"]; ok {
		var ret int
		if json.Unmarshal(rawCode, &ret) != nil {
			return nil, fmt.Errorf("qqmusic: invalid hot search status")
		}
		if ret != 0 {
			return nil, &ProtocolError{Code: ret, Module: hotSearchModule, Method: hotSearchMethod}
		}
	}
	raw, ok := data["vec_hotkey"]
	if !ok || string(raw) == "null" {
		return nil, nil
	}
	var entries []object
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("qqmusic: malformed hot search list: %w", err)
	}
	seen := make(map[string]bool, len(entries))
	items := make([]HotSearchItem, 0, len(entries))
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		q := strings.TrimSpace(text(entry, "query", "title"))
		if q == "" || seen[q] {
			continue
		}
		seen[q] = true
		title := strings.TrimSpace(text(entry, "title"))
		if title == "" {
			title = q
		}
		cover := strings.TrimSpace(text(entry, "cover_pic_url"))
		if strings.HasPrefix(cover, "http://") {
			cover = "https://" + cover[len("http://"):]
		}
		items = append(items, HotSearchItem{
			Query:       q,
			Title:       title,
			Description: strings.TrimSpace(text(entry, "description")),
			CoverURL:    cover,
			DirectID:    number(entry, "direct_id"),
			Score:       number(entry, "score"),
			Kind:        int(number(entry, "kind")),
		})
	}
	return items, nil
}
