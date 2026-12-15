package app

import (
	"context"
	"path/filepath"
	"testing"

	"lilt/internal/qqmusic"
)

func probeTestReport() MemoryReport {
	r := MemoryReport{OS: "windows", Arch: "amd64", Mode: "standard"}
	for _, stage := range []string{"home-idle", "nav-idle", "np-closed-idle", "hidden", "restored"} {
		r.Samples = append(r.Samples, MemorySample{Stage: stage, HasOS: true, Private: 100})
	}
	return r
}

// Missing checkpoints and incompatible baselines used to pass the memory gate.
func TestMemoryProbeBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "base.json")
	opts := MemoryProbeOptions{ComparePath: path}
	cur := probeTestReport()
	for name, change := range map[string]func(*MemoryReport){
		"empty":     func(r *MemoryReport) { *r = MemoryReport{} },
		"missing":   func(r *MemoryReport) { r.Samples = r.Samples[:4] },
		"duplicate": func(r *MemoryReport) { r.Samples = append(r.Samples, r.Samples[0]) },
		"os":        func(r *MemoryReport) { r.OS = "linux" },
		"arch":      func(r *MemoryReport) { r.Arch = "arm64" },
		"mode":      func(r *MemoryReport) { r.Mode = "heavy" },
	} {
		t.Run(name, func(t *testing.T) {
			base := probeTestReport()
			change(&base)
			if err := saveMemoryReport(path, base); err != nil {
				t.Fatal(err)
			}
			if _, err := loadMemoryBaseline(opts, cur); err == nil {
				t.Fatal("accepted invalid baseline")
			}
		})
	}
}

// Saving over the comparison file used to hide every regression.
func TestMemoryProbeOutputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "base.json")
	cur := probeTestReport()
	if err := saveMemoryReport(path, cur); err != nil {
		t.Fatal(err)
	}
	for _, opts := range []MemoryProbeOptions{
		{ComparePath: path, SavePath: path},
		{ComparePath: path, HeapProfile: path},
	} {
		if _, err := loadMemoryBaseline(opts, cur); err == nil {
			t.Fatal("accepted output overwriting baseline")
		}
	}
	opts := MemoryProbeOptions{ComparePath: path, SavePath: filepath.Join(dir, "after.json")}
	base, err := loadMemoryBaseline(opts, cur)
	if err != nil {
		t.Fatal(err)
	}
	cur.Samples[4].Private += 20
	if err := compareMemoryReport(path, base, cur, 20); err != nil {
		t.Fatal(err)
	}
	cur.Samples[4].Private++
	if err := compareMemoryReport(path, base, cur, 20); err == nil {
		t.Fatal("missed restored memory regression")
	}
}

// Opening search in the probe used to start a live hot-search request.
func TestMemoryProbeSearchOffline(t *testing.T) {
	old := searchHot
	defer func() { searchHot = old }()
	searchHot = func(context.Context) ([]qqmusic.HotSearchItem, error) { return nil, nil }
	a := newMemoryProbeApp(false)
	a.switchRoot(route{page: pageSearch})
	if a.hotSearches.loading || len(a.hotSearches.items) == 0 {
		t.Fatal("search did not use the offline fixture")
	}
}
