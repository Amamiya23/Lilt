package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lilt/internal/lyrics"
	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// MemoryProbeOptions configures the native-window memory baseline probe.
type MemoryProbeOptions struct {
	Heavy       bool
	SavePath    string
	ComparePath string
	MaxDeltaMB  float64
	HeapProfile string
}

// MemorySample records process and Go runtime memory at one probe checkpoint.
type MemorySample struct {
	Stage      string  `json:"stage"`
	WorkingSet float64 `json:"workingSetMB"`
	Private    float64 `json:"privateMB"`
	HasOS      bool    `json:"hasOS"`
	HeapAlloc  float64 `json:"heapAllocMB"`
	HeapInuse  float64 `json:"heapInuseMB"`
	HeapSys    float64 `json:"heapSysMB"`
	Sys        float64 `json:"sysMB"`
	NumGC      uint32  `json:"numGC"`
}

// MemoryReport is the persisted JSON snapshot written by RunMemoryProbe.
type MemoryReport struct {
	MyGoVersion string         `json:"mygoVersion,omitempty"`
	OS          string         `json:"os"`
	Arch        string         `json:"arch"`
	Mode        string         `json:"mode"`
	RecordedAt  time.Time      `json:"recordedAt"`
	Samples     []MemorySample `json:"samples"`
}

// RunMemoryProbe launches an isolated native Lilt window and measures memory
// across startup, multi-page browsing, Now Playing open/close, idle trimming,
// tray hide, and window restoration. Must be called from the main goroutine.
func RunMemoryProbe(opts MemoryProbeOptions) error {
	mode := "standard"
	if opts.Heavy {
		mode = "heavy"
	}
	report := MemoryReport{
		MyGoVersion: mygoModuleVersion(),
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Mode:        mode,
		RecordedAt:  time.Now(),
	}
	var base MemoryReport
	if opts.ComparePath != "" {
		var err error
		base, err = loadMemoryBaseline(opts, report)
		if err != nil {
			return err
		}
	}

	userData, err := os.MkdirTemp("", "lilt-memory-probe-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(userData)
	mygo.App.SetPath(mygo.PathUserData, userData)
	defer mygo.App.SetPath(mygo.PathUserData, "")

	record := func(stage string) {
		sample := captureMemorySample(stage)
		report.Samples = append(report.Samples, sample)
		printMemorySample(sample)
	}

	record("start")
	a := newMemoryProbeApp(opts.Heavy)
	record("populate")

	var probeErr error
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "Lilt Memory Probe",
			Width:           1180,
			Height:          780,
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  buttonsHeight,
			Vibrancy:        mygo.VibrancyAcrylic,
			BackgroundColor: "light-dark(#fbfdfc, #101211)",
			Content:         ui.View(a.view),
		})
		a.art.post = a.postArt
		a.win.OnHide(a.suspendMainWindow)
		a.win.OnShow(a.resumeMainWindow)
		go func() {
			defer mygo.RunOnMain(mygo.App.Quit)

			time.Sleep(1500 * time.Millisecond)
			record("home")
			time.Sleep(3000 * time.Millisecond)
			record("home-idle")

			for _, r := range []route{
				{page: pageCharts},
				{page: pagePlaylist, id: 500},
				{page: pageSearch},
				{page: pageSettings},
				{page: pageHome},
			} {
				target := r
				mygo.RunOnMain(func() {
					a.switchRoot(target)
					a.redraw()
				})
				time.Sleep(450 * time.Millisecond)
			}
			record("nav")
			time.Sleep(3000 * time.Millisecond)
			record("nav-idle")

			mygo.RunOnMain(func() {
				a.setNowPlaying(true)
				a.redraw()
			})
			time.Sleep(1500 * time.Millisecond)
			record("np-open")

			mygo.RunOnMain(func() {
				a.npPane = paneStage
				a.redraw()
			})
			time.Sleep(1000 * time.Millisecond)
			record("np-stage")

			mygo.RunOnMain(func() {
				a.setNowPlaying(false)
				a.redraw()
			})
			time.Sleep(1500 * time.Millisecond)
			record("np-closed")
			time.Sleep(3000 * time.Millisecond)
			record("np-closed-idle")

			mygo.RunOnMain(func() {
				a.win.Hide()
			})
			time.Sleep(1500 * time.Millisecond)
			record("hidden")

			mygo.RunOnMain(func() {
				a.win.Show()
			})
			time.Sleep(1000 * time.Millisecond)
			record("restored")

			if opts.HeapProfile != "" {
				if err := writeHeapProfile(opts.HeapProfile); err != nil && probeErr == nil {
					probeErr = err
				}
			}
		}()
	})

	if err := mygo.App.Run(); err != nil {
		return err
	}
	if probeErr != nil {
		return probeErr
	}
	if err := validateMemorySamples(report); err != nil {
		return fmt.Errorf("incomplete probe: %w", err)
	}
	if opts.SavePath != "" {
		if err := saveMemoryReport(opts.SavePath, report); err != nil {
			return err
		}
		fmt.Printf("\nsaved memory baseline to %s\n", opts.SavePath)
	}
	if opts.ComparePath != "" {
		return compareMemoryReport(opts.ComparePath, base, report, opts.MaxDeltaMB)
	}
	return nil
}

func newMemoryProbeApp(heavy bool) *app {
	a := &app{
		settings:  defaultSettings(),
		art:       newArtCache(func(func()) {}),
		pl:        player.New(func(func()) {}),
		playlists: map[int64]*qqmusic.Playlist{},
		loadingPl: map[int64]bool{},
		plErr:     map[int64]string{},
		artists:   map[int64]*artistData{},
		albums:    map[int64]*albumData{},
		users:     map[int64]*userData{},
		searches:  map[route]*searchData{},
		lyricAt:   -1,
		queueAt:   -1,
		cacheUsed: -1,
	}
	a.art.fetch = func(string) ([]byte, error) { return nil, fmt.Errorf("offline probe") }
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "听众"}
	// Keep the empty search page on its cached path during navigation.
	a.hotSearches = hotSearchState{loaded: true, at: time.Now()}
	for i := range 10 {
		a.hotSearches.items = append(a.hotSearches.items, qqmusic.HotSearchItem{
			Query: fmt.Sprintf("测试歌曲 %02d", i),
		})
	}

	normalCovers, oversizedCovers := 24, 6
	if heavy {
		normalCovers, oversizedCovers = 40, 24
	}
	var tracks []qqmusic.Track
	for i := range 60 {
		pic := fmt.Sprintf("https://example.test/cover-%02d.jpg", i%normalCovers)
		tracks = append(tracks, qqmusic.Track{
			ID:       int64(1000 + i),
			Name:     fmt.Sprintf("测试歌曲 %02d - 晴天与春日影", i),
			Duration: 220000,
			Artists:  []qqmusic.Artist{{ID: int64(i + 1), Name: fmt.Sprintf("歌手 %d", i%10)}},
			Album:    qqmusic.Album{ID: int64(i + 1), Name: fmt.Sprintf("专辑 %d", i%12), PicURL: pic},
		})
	}
	a.daily = tracks[:30]
	for i := range max(16, oversizedCovers) {
		pic := fmt.Sprintf("https://example.test/playlist-%02d.jpg", i%oversizedCovers)
		a.featured = append(a.featured, qqmusic.Playlist{
			ID: int64(500 + i), Name: fmt.Sprintf("推荐歌单 %02d 深夜听歌", i), CoverURL: pic, TrackCount: 40,
		})
		a.charts = append(a.charts, qqmusic.Playlist{
			ID: int64(600 + i), Name: fmt.Sprintf("排行榜 %02d 热歌榜", i), CoverURL: fmt.Sprintf("https://example.test/cover-%02d.jpg", i%normalCovers), TrackCount: 50,
		})
	}
	a.playlists[500] = &qqmusic.Playlist{
		ID: 500, Name: "推荐歌单 00", CoverURL: a.featured[0].CoverURL, Tracks: tracks, TrackCount: len(tracks),
	}

	for i := range normalCovers {
		jpg := probeJPEG(600, 600, byte(i))
		need := artCover
		if i < 3 {
			need = artBackdrop
		}
		if art, err := decodeArt(jpg, need); err == nil {
			url := fmt.Sprintf("https://example.test/cover-%02d.jpg", i)
			a.art.add(qqmusic.Sized(url, 600), art)
			a.art.add(qqmusic.Sized(url, 400), art)
			a.art.add(qqmusic.Sized(url, 240), art)
			a.art.add(qqmusic.Sized(url, 120), art)
			releaseProbeArt(art)
		}
	}
	for i := range oversizedCovers {
		jpg := probeJPEG(1600, 1600, byte(100+i))
		if art, err := decodeArt(jpg, artCover); err == nil {
			url := fmt.Sprintf("https://example.test/playlist-%02d.jpg", i)
			a.art.add(qqmusic.Sized(url, 400), art)
			a.art.add(qqmusic.Sized(url, 240), art)
			releaseProbeArt(art)
		}
	}

	a.pl.Cue(tracks)
	var lines []lyrics.Line
	for i := range 80 {
		lines = append(lines, lyrics.Line{
			At:          time.Duration(i*3) * time.Second,
			Text:        fmt.Sprintf("这是第 %02d 行歌词测试内容，包含中文和 English Words 123", i),
			Translation: fmt.Sprintf("This is translated lyric line %02d for memory measurement", i),
		})
	}
	a.pl.SetLyrics(lines)
	return a
}

func releaseProbeArt(art *artwork) {
	if art.restore != nil {
		art.bmp.ReleasePixelsWith(art.restore)
	} else {
		art.bmp.ReleasePixels()
	}
}

func probeJPEG(w, h int, seed byte) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: byte((x*3 + int(seed)*17) & 0xff),
				G: byte((y*5 + int(seed)*31) & 0xff),
				B: byte((x + y + int(seed)*47) & 0xff),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	return buf.Bytes()
}

func captureMemorySample(stage string) MemorySample {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	ws, priv, hasOS := processMemoryMB()
	const mb = 1024 * 1024
	return MemorySample{
		Stage:      stage,
		WorkingSet: ws,
		Private:    priv,
		HasOS:      hasOS,
		HeapAlloc:  float64(ms.HeapAlloc) / mb,
		HeapInuse:  float64(ms.HeapInuse) / mb,
		HeapSys:    float64(ms.HeapSys) / mb,
		Sys:        float64(ms.Sys) / mb,
		NumGC:      ms.NumGC,
	}
}

func printMemorySample(s MemorySample) {
	if s.HasOS {
		fmt.Printf("%-16s WS=%6.1fMB Priv=%6.1fMB | HeapAlloc=%5.1fMB HeapInuse=%5.1fMB HeapSys=%5.1fMB Sys=%5.1fMB GC=%d\n",
			s.Stage, s.WorkingSet, s.Private, s.HeapAlloc, s.HeapInuse, s.HeapSys, s.Sys, s.NumGC)
		return
	}
	fmt.Printf("%-16s HeapAlloc=%5.1fMB HeapInuse=%5.1fMB HeapSys=%5.1fMB Sys=%5.1fMB GC=%d\n",
		s.Stage, s.HeapAlloc, s.HeapInuse, s.HeapSys, s.Sys, s.NumGC)
}

func mygoModuleVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path == "github.com/egoist/mygo" {
			return dep.Version
		}
	}
	return ""
}

func writeHeapProfile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	runtime.GC()
	err = pprof.WriteHeapProfile(f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func saveMemoryReport(path string, report MemoryReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

var memoryGateStages = map[string]bool{
	"home-idle":      true,
	"nav-idle":       true,
	"np-closed-idle": true,
	"hidden":         true,
	"restored":       true,
}

func validateMemorySamples(report MemoryReport) error {
	seen := make(map[string]bool)
	for _, s := range report.Samples {
		if seen[s.Stage] {
			return fmt.Errorf("duplicate stage %q", s.Stage)
		}
		seen[s.Stage] = true
	}
	for stage := range memoryGateStages {
		if !seen[stage] {
			return fmt.Errorf("missing stage %q", stage)
		}
	}
	return nil
}

func loadMemoryBaseline(opts MemoryProbeOptions, cur MemoryReport) (MemoryReport, error) {
	var base MemoryReport
	path := opts.ComparePath
	info, err := os.Stat(path)
	if err != nil {
		return base, fmt.Errorf("stat baseline %s: %w", path, err)
	}
	for _, out := range []string{opts.SavePath, opts.HeapProfile} {
		if out == "" {
			continue
		}
		dest, err := os.Stat(out)
		if err != nil && !os.IsNotExist(err) {
			return base, err
		}
		if err == nil && os.SameFile(info, dest) {
			return base, fmt.Errorf("output %s would overwrite baseline %s", out, path)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return base, fmt.Errorf("read baseline %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &base); err != nil {
		return base, fmt.Errorf("parse baseline %s: %w", path, err)
	}
	if base.OS != cur.OS || base.Arch != cur.Arch || base.Mode != cur.Mode {
		return base, fmt.Errorf("incompatible baseline %s: got %s/%s %q, want %s/%s %q",
			path, base.OS, base.Arch, base.Mode, cur.OS, cur.Arch, cur.Mode)
	}
	if err := validateMemorySamples(base); err != nil {
		return base, fmt.Errorf("invalid baseline %s: %w", path, err)
	}
	return base, nil
}

func compareMemoryReport(basePath string, base, cur MemoryReport, maxDeltaMB float64) error {
	byStage := make(map[string]MemorySample, len(base.Samples))
	for _, s := range base.Samples {
		byStage[s.Stage] = s
	}
	fmt.Printf("\nComparison vs %s (%s -> %s, mode=%s):\n", basePath, base.MyGoVersion, cur.MyGoVersion, cur.Mode)
	var failed []string
	for _, s := range cur.Samples {
		prev, ok := byStage[s.Stage]
		if !ok {
			continue
		}
		dHeap := s.HeapAlloc - prev.HeapAlloc
		if s.HasOS && prev.HasOS {
			dPriv := s.Private - prev.Private
			dWS := s.WorkingSet - prev.WorkingSet
			fmt.Printf("%-16s Priv: %6.1f -> %6.1f (%+5.1fMB) | WS: %6.1f -> %6.1f (%+5.1fMB) | Heap: %5.1f -> %5.1f (%+5.1fMB)\n",
				s.Stage, prev.Private, s.Private, dPriv, prev.WorkingSet, s.WorkingSet, dWS, prev.HeapAlloc, s.HeapAlloc, dHeap)
			if maxDeltaMB > 0 && memoryGateStages[s.Stage] && dPriv > maxDeltaMB {
				failed = append(failed, fmt.Sprintf("%s Private %+.1fMB (> %.1fMB)", s.Stage, dPriv, maxDeltaMB))
			}
		} else {
			fmt.Printf("%-16s Heap: %5.1f -> %5.1f (%+5.1fMB)\n", s.Stage, prev.HeapAlloc, s.HeapAlloc, dHeap)
			if maxDeltaMB > 0 && memoryGateStages[s.Stage] && dHeap > maxDeltaMB {
				failed = append(failed, fmt.Sprintf("%s Heap %+.1fMB (> %.1fMB)", s.Stage, dHeap, maxDeltaMB))
			}
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("memory regression exceeded threshold: %s", strings.Join(failed, "; "))
	}
	return nil
}
