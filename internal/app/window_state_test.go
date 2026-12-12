package app

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func migrateTestWindowStates(t *testing.T, input string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "window-state.json")
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	migrateWindowStates(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Removing the old MyGo decoder must not lose physical placement or other windows' data.
func TestMigrateWindowStates(t *testing.T) {
	data := migrateTestWindowStates(t, `{
		"main":{"x":2286,"y":57,"width":900,"height":600,"maximized":true,
			"windowsBounds":{"x":4000,"y":100,"width":1575,"height":1050},
			"future":{"id":9007199254740993}},
		"desktop-lyrics":{"width":600,"height":180,"pixelX":12,"pixelWidth":-1,"pixelHeight":0,
			"windowsBounds":{"X":-1250,"Y":0,"Width":900,"Height":270}},
		"other":{"width":420,"height":320,"pixelWidth":840,"pixelHeight":640,"extra":[1,2]}
	}`)
	var states map[string]mygo.WindowState
	if err := json.Unmarshal(data, &states); err != nil {
		t.Fatal(err)
	}
	want := map[string]mygo.WindowState{
		"main": {X: 2286, Y: 57, Width: 900, Height: 600, Maximized: true,
			PixelX: 4000, PixelY: 100, PixelWidth: 1575, PixelHeight: 1050},
		"desktop-lyrics": {Width: 600, Height: 180, PixelX: -1250, PixelWidth: 900, PixelHeight: 270},
		"other":          {Width: 420, Height: 320, PixelWidth: 840, PixelHeight: 640},
	}
	if !maps.Equal(states, want) {
		t.Fatalf("migrated states = %+v, want %+v", states, want)
	}
	var fields map[string]struct {
		Legacy json.RawMessage `json:"windowsBounds"`
		Future struct{ ID int64 }
		Extra  [2]int
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for key, state := range fields {
		if state.Legacy != nil {
			t.Errorf("%s still has windowsBounds: %s", key, state.Legacy)
		}
	}
	if fields["main"].Future.ID != 9007199254740993 || fields["other"].Extra != [2]int{1, 2} {
		t.Fatalf("unknown fields changed: %s", data)
	}
	saved, err := json.Marshal(states)
	if err != nil {
		t.Fatal(err)
	}
	var restored map[string]mygo.WindowState
	if err := json.Unmarshal(saved, &restored); err != nil || !maps.Equal(restored, want) {
		t.Fatalf("placement after MyGo round trip = %+v, %v", restored, err)
	}
}

// Either positive pixel dimension protects the entire newer rectangle from legacy coordinates.
func TestMigrateWindowStatesPixelPriority(t *testing.T) {
	for _, dims := range []string{`"pixelWidth":800,"pixelHeight":600`, `"pixelWidth":800`, `"pixelHeight":600`} {
		pixels := `"pixelX":12,"pixelY":34,` + dims
		data := migrateTestWindowStates(t, `{"main":{"windowsBounds":{"x":1,"y":2,"width":3,"height":4},`+pixels+`}}`)
		var want mygo.WindowState
		if err := json.Unmarshal([]byte("{"+pixels+"}"), &want); err != nil {
			t.Fatal(err)
		}
		var saved map[string]struct {
			mygo.WindowState
			Legacy json.RawMessage `json:"windowsBounds"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if main := saved["main"]; main.WindowState != want || main.Legacy != nil {
			t.Errorf("migrating %s gave %s", pixels, data)
		}
	}
}

// Migration leaves current and damaged files untouched and never creates a missing file.
func TestMigrateWindowStatesNoWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-state.json")
	migrateWindowStates(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("missing file after migration: %v", err)
	}
	for _, input := range []string{
		`{"main":{"pixelX":10,"pixelWidth":800,"pixelHeight":600}}`,
		`{"main":{"windowsBounds":{"width":800}},`,
		`{"main":{"windowsBounds":{"width":800}},"other":{"windowsBounds":{"height":"broken"}}}`,
	} {
		if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
			t.Fatal(err)
		}
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		migrateWindowStates(path)
		after, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || !os.SameFile(before, after) || string(data) != input {
			t.Errorf("unexpected rewrite of %q: %s, %v", input, data, err)
		}
	}
}
