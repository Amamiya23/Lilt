package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/qqmusic"
)

// settings are the listener's choices, kept in settings.json in the user
// data directory.
type settings struct {
	// QuitOnClose exits the app when the main window is closed; otherwise
	// it stays available from the tray or Dock.
	QuitOnClose bool `json:"quitOnClose"`
	// Notch shows the quick player around the notch: the listener turns
	// it on.
	Notch bool `json:"notch"`
	// DesktopLyrics enables the independent floating lyrics panel.
	DesktopLyrics         bool    `json:"desktopLyrics"`
	DesktopLyricsLocked   bool    `json:"desktopLyricsLocked"`
	DesktopLyricsFontSize float32 `json:"desktopLyricsFontSize,omitempty"`
	// DesktopLyricsDoubleLine previews the next sentence for Chinese lyrics.
	DesktopLyricsDoubleLine bool `json:"desktopLyricsDoubleLine,omitempty"`
	// DesktopLyricsColor is the original lyric color; empty keeps the white palette.
	DesktopLyricsColor string `json:"desktopLyricsColor,omitempty"`
	// TaskbarLyrics embeds a separate compact lyric view in the Windows taskbar.
	TaskbarLyrics bool `json:"taskbarLyrics,omitempty"`
	// TaskbarLyricsHideCover hides the album artwork beside taskbar lyrics.
	TaskbarLyricsHideCover bool `json:"taskbarLyricsHideCover,omitempty"`
	// TaskbarLyricsMaterial selects white or acrylic (also when empty) for the song panel.
	TaskbarLyricsMaterial string `json:"taskbarLyricsMaterial,omitempty"`
	// LyricsMode keeps the preferred location independently of its enabled state.
	LyricsMode string `json:"lyricsMode,omitempty"`
	// NotchActivity shows the cover and the music's levels beside the
	// notch while music plays, which hides the menu bar there.
	NotchActivity bool `json:"notchActivity"`
	// NotchVirtual keeps a notch of the app's own showing at the top of a
	// display without one; else it shows only while the pointer asks.
	NotchVirtual bool `json:"notchVirtual"`
	// NotchGreeted says the notch showed itself, once, as the first song
	// played (greet).
	NotchGreeted bool `json:"notchGreeted"`
	// Quality is the level of the streams: standard, higher, exhigh,
	// lossless or hires.
	Quality string `json:"quality"`
	// DownloadQuality is the level downloads save at; empty follows Quality so
	// existing installs keep their level.
	DownloadQuality string `json:"downloadQuality,omitempty"`
	// Appearance is light, dark, or system to follow the system.
	Appearance string `json:"appearance"`
	// MobileGlassStyle selects the mobile bottom dock's liquid or frosted glass.
	// Empty keeps the current liquid-glass default for older settings files.
	MobileGlassStyle string `json:"mobileGlassStyle,omitempty"`
	// SidebarMaterial selects solid or the platform's available translucent materials.
	SidebarMaterial string `json:"sidebarMaterial,omitempty"`
	// ProgressEffect styles playback progress and the Now Playing volume slider.
	ProgressEffect string `json:"progressEffect,omitempty"`
	// LyricsStage shows lyrics on the stage, Folia's style, in Now
	// Playing, rather than scrolling.
	LyricsStage bool `json:"lyricsStage"`
	// LyricsFontSize is the scrolling lyrics' size; zero keeps the original size.
	LyricsFontSize float64 `json:"lyricsFontSize,omitempty"`
	// LyricsFont is the lyric font family; empty follows the app's default.
	LyricsFont string `json:"lyricsFont,omitempty"`
	// StageStyle is how the stage sets its lyrics (stageStyles): empty for
	// Folia's classic, or the id of another of its visualizers.
	StageStyle string `json:"stageStyle,omitempty"`
	// StageSparks throws sparks off each word on the stage as it is sung,
	// whatever its style.
	StageSparks bool `json:"stageSparks,omitempty"`
	// Volume is where the volume was left, from 0 to 1.
	Volume float64 `json:"volume"`
	// PlaybackFade smooths pause, resume and application shutdown.
	PlaybackFade bool `json:"playbackFade"`
	// DoubleClickPlay requires a double click on desktop track rows to start
	// or toggle playback instead of a single click.
	DoubleClickPlay bool `json:"doubleClickPlay,omitempty"`
	// ReportPlayHistory reports listening activity to QQ Music for cloud
	// Recent Plays and Annual Listening Report. Nil defaults to enabled.
	ReportPlayHistory *bool `json:"reportPlayHistory,omitempty"`
	// Normalize is the old volume-balance switch, kept so installs saved
	// before the mode selector can still be read.
	Normalize bool `json:"volumeBalance"`
	// VolumeBalance selects how far QQ's measured loudness is lifted.
	VolumeBalance string `json:"volumeBalanceMode,omitempty"`
	// Fog is the old backdrop switch, kept so settings saved before the
	// selector still load; it now selects the flow.
	Fog bool `json:"fog"`
	// BackdropStyle selects how Now Playing paints the cover behind it:
	// still, or flow when the backdrop switch is on.
	BackdropStyle string `json:"backdropStyle,omitempty"`
	// AppIcon is where the app's icon shows on macOS (appIcons); elsewhere
	// it is always in the notification area.
	AppIcon string `json:"appIcon"`
	// CacheMB is how many megabytes the songs kept on disk may take; 0
	// keeps none.
	CacheMB int `json:"cacheMB"`
	// CacheDir is the chosen parent of the dedicated Lilt song cache;
	// empty uses the platform's cache directory.
	CacheDir string `json:"cacheDir,omitempty"`
	// PendingCacheDir is migrated and applied before playback on the next launch.
	// A pointer to an empty string means restore the platform's default.
	PendingCacheDir *string `json:"pendingCacheDir,omitempty"`
	// SearchHistory keeps submitted keywords, most recent first.
	SearchHistory          []string  `json:"searchHistory,omitempty"`
	AutoCheckUpdates       *bool     `json:"autoCheckUpdates,omitempty"`
	LastUpdateCheck        time.Time `json:"lastUpdateCheck,omitempty"`
	DismissedUpdateVersion string    `json:"dismissedUpdateVersion,omitempty"`

	path string // where they were loaded from, and are saved to
}

func defaultSettings() settings {
	return settings{NotchActivity: true, Quality: "exhigh", Appearance: "system", SidebarMaterial: "acrylic", ProgressEffect: progressGlass, Volume: 0.8, PlaybackFade: true, Normalize: true, AppIcon: "dock-and-menubar", CacheMB: 2048}
}

func (s settings) autoCheckUpdates() bool {
	return s.AutoCheckUpdates == nil || *s.AutoCheckUpdates
}

func (s settings) reportPlayHistory() bool {
	return s.ReportPlayHistory == nil || *s.ReportPlayHistory
}

const (
	volumeBalanceOff      = "off"
	volumeBalanceQuiet    = "quiet"
	volumeBalanceStandard = "standard"
	volumeBalanceHigh     = "high"
)

var volumeBalances = []struct{ id, label string }{
	{volumeBalanceOff, "关闭"},
	{volumeBalanceQuiet, "安静"},
	{volumeBalanceStandard, "标准"},
	{volumeBalanceHigh, "高音量"},
}

func (s settings) volumeBalance() string {
	switch s.VolumeBalance {
	case volumeBalanceOff, volumeBalanceQuiet, volumeBalanceStandard, volumeBalanceHigh:
		return s.VolumeBalance
	}
	if s.Normalize {
		return volumeBalanceStandard
	}
	return volumeBalanceOff
}

func (s *settings) setVolumeBalance(mode string) {
	s.VolumeBalance = mode
	s.Normalize = mode != volumeBalanceOff
}

const (
	progressSquiggly = "squiggly"
	progressGlass    = "glass"
)

var progressEffects = []struct{ id, label string }{
	{progressGlass, "标准"},
	{progressSquiggly, "波浪"},
}

func (s settings) progressEffect() string {
	if s.ProgressEffect == progressSquiggly {
		return progressSquiggly
	}
	// Unset and retired standard/smoke choices use the new default.
	return progressGlass
}

func (s *settings) setProgressEffect(effect string) {
	s.ProgressEffect = effect
}

const (
	// backdropStill holds the flow on its first frame. Its saved id stays
	// "frosted" so settings written before the default matched the flow still load.
	backdropStill = "frosted"
	backdropFlow  = "flow"
	// legacyBackdropFog is the removed fog backdrop; it was animated, so it
	// loads as the flow.
	legacyBackdropFog = "fog"
)

func (s settings) backdropStyle() string {
	switch s.BackdropStyle {
	case backdropStill, backdropFlow:
		return s.BackdropStyle
	case legacyBackdropFog:
		return backdropFlow
	}
	if s.Fog {
		return backdropFlow
	}
	return backdropStill
}

func (s *settings) setBackdropStyle(style string) {
	s.BackdropStyle = style
	s.Fog = false
}

func settingsPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// oldName is the QQ fork's name before Lilt; NetEase data stays separate.
const oldName = "MyGo QQ 音乐"

// moveOldData moves the user data and the song cache kept under oldName to
// the directories of the app's name, unless those hold something already:
// the login, settings and where playback was left go on. It must run before
// anything reads them.
func moveOldData() {
	previous := oldName
	if strings.HasSuffix(mygo.App.Name(), " Dev") {
		previous += " Dev"
	}
	for _, name := range []mygo.PathName{mygo.PathUserData, mygo.PathCache} {
		dir, err := mygo.App.Path(name)
		if err != nil {
			continue
		}
		moveDir(filepath.Join(filepath.Dir(dir), previous), dir)
	}
}

// moveDir moves the directory old to dir when dir is empty, as Path made
// it, and old exists.
func moveDir(old, dir string) {
	if old == dir {
		return
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
		return
	}
	if _, err := os.Stat(old); err != nil {
		return
	}
	if os.Remove(dir) == nil {
		if err := os.Rename(old, dir); err != nil {
			os.MkdirAll(dir, 0o700)
		}
	}
}

// loadSettings reads the settings, or returns the defaults.
func loadSettings() settings {
	s := defaultSettings()
	if path, err := settingsPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &s)
		}
		s.path = path
		s.readLegacyUpdateSettings()
	}
	s.ProgressEffect = s.progressEffect()
	s.normalizeLyrics()
	return s
}

func (s *settings) readLegacyUpdateSettings() {
	if s.AutoCheckUpdates != nil && !s.LastUpdateCheck.IsZero() {
		return
	}
	var legacy struct {
		AutomaticChecks *bool     `json:"automaticChecks"`
		LastCheck       time.Time `json:"lastCheck"`
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), "updater.json"))
	if err != nil || json.Unmarshal(data, &legacy) != nil {
		return
	}
	if s.AutoCheckUpdates == nil {
		s.AutoCheckUpdates = legacy.AutomaticChecks
	}
	if s.LastUpdateCheck.IsZero() {
		s.LastUpdateCheck = legacy.LastCheck
	}
}

// save keeps the settings where they were loaded from; defaults that were
// never loaded, as in tests, are not saved.
func (s settings) save() error {
	path := s.path
	if path == "" {
		return nil
	}
	return saveJSONFile(path, s)
}

// saveJSONFile replaces path only after the entire document has been written.
func saveJSONFile(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// sidebarVibrancy keeps the Windows material choice across launches while
// preserving the platform's sidebar material elsewhere.
func (s settings) sidebarVibrancy() mygo.Vibrancy {
	if s.SidebarMaterial == "solid" && (runtime.GOOS == "windows" || runtime.GOOS == "darwin") {
		return mygo.VibrancyNone
	}
	if runtime.GOOS != "windows" {
		return mygo.VibrancySidebar
	}
	switch s.SidebarMaterial {
	case "mica":
		return mygo.VibrancyMica
	default:
		return mygo.VibrancyAcrylic
	}
}

func (s settings) appearanceSource() mygo.ThemeSource {
	switch s.Appearance {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

const (
	mobileGlassLiquid  = "liquid"
	mobileGlassFrosted = "frosted"
)

var mobileGlassStyles = []struct{ id, label string }{
	{mobileGlassLiquid, "液态玻璃"},
	{mobileGlassFrosted, "磨砂玻璃"},
}

func (s settings) mobileGlassStyle() string {
	if s.MobileGlassStyle == mobileGlassFrosted {
		return mobileGlassFrosted
	}
	return mobileGlassLiquid
}

func (s *settings) setMobileGlassStyle(style string) {
	if style != mobileGlassLiquid && style != mobileGlassFrosted {
		return
	}
	s.MobileGlassStyle = style
}

// Linux can supply a system preference explicitly when GTK and the portal disagree.
var watchSystemAppearance = func(func(mygo.ThemeSource)) mygo.ThemeSource { return mygo.ThemeSystem }

var setThemeSource = mygo.Theme.SetSource

func (a *app) applyAppearance() {
	source := a.settings.appearanceSource()
	if source == mygo.ThemeSystem && a.systemAppearance != "" {
		source = a.systemAppearance
	}
	setThemeSource(source)
	// GTK may already have the requested scheme, so setting it need not
	// emit another theme notification after the Lilt appearance changes.
	if a.refreshWindowChrome != nil {
		a.refreshWindowChrome()
	}
}

func (a *app) systemAppearanceChanged(source mygo.ThemeSource) {
	if a.systemAppearance == source {
		return
	}
	a.systemAppearance = source
	if a.settings.appearanceSource() == mygo.ThemeSystem {
		a.applyAppearance()
	}
}

// qualityLevels maps stream levels to their settings labels.
var qualityLevels = []struct{ level, label string }{
	{"standard", "标准（128k）"},
	{"exhigh", "极高（320k）"},
	{"lossless", "无损（FLAC）"},
	{"hires", "Hi-Res（FLAC）"},
}

// qualityOptions returns the shared level labels and the index matching current,
// falling back to exhigh when current is not listed.
func qualityOptions(current string) ([]string, int) {
	labels := make([]string, len(qualityLevels))
	selected := 1
	for i, q := range qualityLevels {
		labels[i] = q.label
		if q.level == current {
			selected = i
		}
	}
	return labels, selected
}

// downloadQuality returns the configured download level, following playback
// until a download level is chosen and falling back to exhigh.
func (s settings) downloadQuality() string {
	if slices.Contains(qqmusic.Levels, s.DownloadQuality) {
		return s.DownloadQuality
	}
	if slices.Contains(qqmusic.Levels, s.Quality) {
		return s.Quality
	}
	return "exhigh"
}

// cacheLimits are the sizes the song cache may take, in megabytes.
var cacheLimits = []struct {
	mb    int
	label string
}{
	{0, "关闭"},
	{1024, "1 GB"},
	{2048, "2 GB"},
	{5120, "5 GB"},
	{10240, "10 GB"},
}
