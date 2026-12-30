package qqmusic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	FMDefault  = "DEFAULT" // also used by saved playback sessions
	FMExplore  = "1001"
	FMFamiliar = "1002"
)

type FMScene struct {
	Mode string
	Name string
}

type FMGroup struct {
	Title  string
	Scenes []FMScene
}

type FMSceneList struct {
	Groups   []FMGroup
	Fallback bool // cover suggestions only, retry the full picker on next open
}

// FMScenes uses the full picker when available. The home cover endpoint
// supplies a smaller selection on accounts without a scene list.
func FMScenes() (*FMSceneList, error) {
	s, err := signedSession()
	if err != nil {
		return nil, err
	}
	param := map[string]any{"Ext": map[string]string{"client_time": strconv.FormatInt(time.Now().Unix(), 10)}}
	for _, method := range []string{"GetRadioSceneConfigs", "GetRadioCoverConfigs"} {
		var data object
		err = rpcWithSession(context.Background(), s, "music.startup.RadioConfig", method, param, &data, songFeedComm(s), nil)
		if err != nil {
			continue
		}
		if groups := fmGroups(data); len(groups) > 0 {
			return &FMSceneList{Groups: groups, Fallback: method == "GetRadioCoverConfigs"}, nil
		}
		err = errors.New("暂无电台模式")
	}
	return nil, err
}

func fmGroups(data object) []FMGroup {
	groups := []FMGroup{{Title: "推荐模式", Scenes: []FMScene{{Mode: FMDefault, Name: "默认模式"}}}}
	index := map[string]int{"推荐模式": 0}
	seen := map[string]bool{"1000": true} // the default pool needs no scene_id
	for _, key := range []string{"TopConfigList", "ConfigList", "RecConfigList"} {
		for _, item := range objects(data, key) {
			ext := obj(item["Ext"])
			id, name := number(ext, "pool_id"), strings.TrimSpace(text(item, "Name"))
			mode := strconv.FormatInt(id, 10)
			if id <= 0 || name == "" || seen[mode] {
				continue
			}
			seen[mode] = true
			title := strings.TrimSpace(text(ext, "group_name"))
			if key == "TopConfigList" || mode == FMExplore || mode == FMFamiliar {
				title = groups[0].Title
			} else if title == "" {
				title = "音乐风格"
			}
			i, ok := index[title]
			if !ok {
				i = len(groups)
				index[title] = i
				groups = append(groups, FMGroup{Title: title})
			}
			groups[i].Scenes = append(groups[i].Scenes, FMScene{Mode: mode, Name: name})
		}
	}
	if len(seen) == 1 {
		return nil
	}
	return groups
}

// PersonalFM scopes the choice to this stream, leaving QQ's account-wide
// scene setting alone. The pool ID, not the config ID, selects the music.
func PersonalFM(mode string, refill bool) ([]Track, error) {
	s, err := signedSession()
	if err != nil {
		return nil, err
	}
	from := 0
	param := map[string]any{"id": 99, "num": 15, "scene": 0}
	if refill {
		// QQ rejects non-empty song_ids with 22006. The player already
		// removes duplicates against the queue when appending a batch.
		from = 1
	} else {
		param["firstplay"] = 1
	}
	ext := map[string]string{"FETCH_FROM": strconv.Itoa(from)}
	if mode != FMDefault {
		if id, err := strconv.ParseInt(mode, 10, 64); err != nil || id <= 0 {
			return nil, ErrUnsupported
		}
		ext["scene_id"] = mode
	}
	param["from"], param["ext"] = from, ext
	var data object
	if err := rpcWithSession(context.Background(), s, "music.radioProxy.MbTrackRadioSvr", "get_radio_track", param, &data, songFeedComm(s), nil); err != nil {
		return nil, err
	}
	return convertTracks(objects(data, "tracks")), nil
}
