package qqmusic

import (
	"encoding/json"
	"testing"
)

// The same pool can appear in multiple lists with different config IDs.
func TestFMScenesGroupByPool(t *testing.T) {
	fakeLibraryModuleRPC(t, func(module, method string, param map[string]json.RawMessage) any {
		if module != "music.startup.RadioConfig" || method != "GetRadioSceneConfigs" || text(obj(param["Ext"]), "client_time") == "" {
			t.Errorf("unexpected scene request: %s/%s %s", module, method, param["Ext"])
		}
		return json.RawMessage(`{
			"TopConfigList":[{"Name":"探索","Ext":{"pool_id":"1001"}},{"Name":"默认","Ext":{"pool_id":"1000"}}],
			"ConfigList":[{"Id":"35","Name":"国风","Ext":{"pool_id":"6097","group_name":"风格"}},{"Id":"42","Name":"无曲池"}],
			"RecConfigList":[{"Id":"18","Name":"国风","Ext":{"pool_id":6097}},{"Id":"36","Name":"专注","Ext":{"pool_id":"7201","group_name":"场景"}}]
		}`)
	})
	list, err := FMScenes()
	if err != nil {
		t.Fatal(err)
	}
	if list.Fallback {
		t.Fatal("full scene list marked as fallback")
	}
	byMode := map[string]string{}
	for _, group := range list.Groups {
		for _, scene := range group.Scenes {
			if _, ok := byMode[scene.Mode]; ok {
				t.Fatalf("duplicate mode %q", scene.Mode)
			}
			byMode[scene.Mode] = group.Title
		}
	}
	if len(byMode) != 4 || byMode[FMDefault] == "" || byMode[FMExplore] != byMode[FMDefault] ||
		byMode["6097"] != "风格" || byMode["7201"] != "场景" {
		t.Fatalf("unexpected pool grouping: %+v", list.Groups)
	}
}

// A missing full list still allows selecting a pool from the cover suggestions.
func TestFMScenesCoverFallback(t *testing.T) {
	calls := 0
	fakeLibraryRPC(t, func(method string, _ map[string]json.RawMessage) any {
		calls++
		if calls == 1 && method == "GetRadioSceneConfigs" {
			return json.RawMessage(`{"ConfigList":[]}`)
		}
		if calls != 2 || method != "GetRadioCoverConfigs" {
			t.Errorf("unexpected call %d: %s", calls, method)
		}
		return json.RawMessage(`{"RecConfigList":[{"Id":"8","Name":"热门","Ext":{"pool_id":"3147"}}]}`)
	})
	list, err := FMScenes()
	if err != nil {
		t.Fatal(err)
	}
	if !list.Fallback {
		t.Fatal("cover suggestions must not be cached as the complete picker")
	}
	for _, group := range list.Groups {
		for _, scene := range group.Scenes {
			if scene.Mode == "3147" && scene.Name == "热门" {
				return
			}
		}
	}
	t.Fatalf("missing cover pool: %+v", list.Groups)
}

// Refills keep the pool without song_ids (QQ rejects it with 22006); default playback clears the pool.
func TestPersonalFMSceneRequests(t *testing.T) {
	for _, tc := range []struct {
		mode, scene, from, first string
		refill                   bool
	}{
		{"6097", `"6097"`, "0", "1", false},
		{"6097", `"6097"`, "1", "", true},
		{FMDefault, "", "0", "1", false},
	} {
		t.Run(tc.mode+"/"+tc.from, func(t *testing.T) {
			fakeLibraryModuleRPC(t, func(module, method string, param map[string]json.RawMessage) any {
				if module != "music.radioProxy.MbTrackRadioSvr" || method != "get_radio_track" || string(param["id"]) != "99" {
					t.Errorf("unexpected radio request: %s/%s %s", module, method, param["id"])
				}
				ext := obj(param["ext"])
				if string(ext["scene_id"]) != tc.scene ||
					text(ext, "FETCH_FROM") != tc.from || string(param["from"]) != tc.from ||
					param["song_ids"] != nil || string(param["firstplay"]) != tc.first {
					t.Errorf("wrong scene or continuation: %s", param)
				}
				return json.RawMessage(`{"tracks":[{"id":42,"mid":"radioMid","title":"Song"}]}`)
			})
			tracks, err := PersonalFM(tc.mode, tc.refill)
			if err != nil || len(tracks) != 1 || tracks[0].ID != 42 {
				t.Fatalf("tracks=%+v err=%v", tracks, err)
			}
		})
	}
}
