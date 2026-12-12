package app

import (
	"bytes"
	"encoding/json"
	"os"

	"github.com/egoist/mygo"
)

// migrateWindowStates converts Lilt's old mixed-DPI bounds before MyGo
// loads all windows together on the first NewWindow with a StateKey.
func migrateWindowStates(path string) {
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte(`"windowsBounds"`)) {
		return
	}
	var saved map[string]struct {
		mygo.WindowState
		WindowsBounds *mygo.Rectangle `json:"windowsBounds"`
	}
	if json.Unmarshal(data, &saved) != nil {
		return
	}

	// Edit the original objects so fields unknown to this version survive,
	// including numbers too large to round-trip through float64.
	var states map[string]map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&states) != nil {
		return
	}
	changed := false
	for key, st := range saved {
		b := st.WindowsBounds
		if b == nil {
			continue
		}
		fields := states[key]
		if st.PixelWidth <= 0 && st.PixelHeight <= 0 {
			fields["pixelX"], fields["pixelY"] = b.X, b.Y
			fields["pixelWidth"], fields["pixelHeight"] = b.Width, b.Height
		}
		delete(fields, "windowsBounds")
		changed = true
	}
	if changed {
		saveJSONFile(path, states)
	}
}
