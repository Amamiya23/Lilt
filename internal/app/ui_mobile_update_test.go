package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/mobileupdate"
)

// Mobile update check reads update-mobile.json, selects the matching ABI APK, verifies SHA-256, and caches the download.
func TestMobileUpdateManifestAndAPKDownload(t *testing.T) {
	apkBytes := append([]byte{'P', 'K', 0x03, 0x04}, []byte(strings.Repeat("lilt-apk-payload", 256))...)
	sum := sha256.Sum256(apkBytes)
	apkSHA := hex.EncodeToString(sum[:])

	downloads := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-mobile.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(mobileUpdateManifest{
				Version:    "0.9.0",
				Date:       "2026-12-21T08:00:00Z",
				Notes:      "- 全新移动端在线更新\n- 优化播放页流畅度",
				ReleaseURL: srv.URL + "/releases/tag/v0.9.0",
				Android: map[string]mobileUpdatePackage{
					"arm64": {
						URL:    srv.URL + "/lilt-0.9.0-android-arm64.apk",
						Size:   int64(len(apkBytes)),
						SHA256: apkSHA,
					},
				},
			})
		case "/lilt-0.9.0-android-arm64.apk":
			downloads++
			w.Header().Set("Content-Type", "application/vnd.android.package-archive")
			_, _ = w.Write(apkBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origManifest, origAPI, origVersion, origArch, origCacheDir, origClient :=
		mobileUpdateManifestURL, mobileUpdateGitHubAPIURL, mobileUpdateVersion, mobileUpdateArch, mobileUpdateCacheDir, mobileUpdateHTTPClient
	t.Cleanup(func() {
		mobileUpdateManifestURL, mobileUpdateGitHubAPIURL, mobileUpdateVersion, mobileUpdateArch, mobileUpdateCacheDir, mobileUpdateHTTPClient =
			origManifest, origAPI, origVersion, origArch, origCacheDir, origClient
	})
	cacheDir := t.TempDir()
	mobileUpdateManifestURL = srv.URL + "/update-mobile.json"
	mobileUpdateGitHubAPIURL = srv.URL + "/api/latest"
	mobileUpdateVersion = func() string { return "0.8.0" }
	mobileUpdateArch = func() string { return "arm64" }
	mobileUpdateCacheDir = func() (string, error) { return cacheDir, nil }
	mobileUpdateHTTPClient = func() *http.Client { return srv.Client() }

	// Seed an older APK that should be cleaned after a newer download succeeds.
	stale := filepath.Join(cacheDir, "lilt-0.7.0.apk")
	if err := os.WriteFile(stale, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	rel, err := checkMobileUpdate(context.Background())
	if err != nil || rel == nil {
		t.Fatalf("checkMobileUpdate = %+v, %v", rel, err)
	}
	if rel.Version != "0.9.0" || rel.SHA256 != apkSHA || rel.Size != int64(len(apkBytes)) {
		t.Fatalf("unexpected release metadata: %+v", rel)
	}

	var lastDone, lastTotal int64
	path, err := downloadMobileAPK(context.Background(), rel, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("downloadMobileAPK: %v", err)
	}
	if downloads != 1 || lastDone != int64(len(apkBytes)) || lastTotal != int64(len(apkBytes)) {
		t.Fatalf("downloads=%d progress=%d/%d", downloads, lastDone, lastTotal)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale APK was not cleaned up: %v", err)
	}

	// Re-downloading the verified version reuses the cached file without hitting the network.
	path2, err := downloadMobileAPK(context.Background(), rel, nil)
	if err != nil || path2 != path || downloads != 1 {
		t.Fatalf("cached APK reuse failed: path=%q err=%v downloads=%d", path2, err, downloads)
	}

	// Already up-to-date returns nil without error.
	mobileUpdateVersion = func() string { return "0.9.0" }
	if rel, err := checkMobileUpdate(context.Background()); err != nil || rel != nil {
		t.Fatalf("up-to-date check = %+v, %v", rel, err)
	}
}

// Mobile update check falls back to the GitHub Releases API when update-mobile.json is absent, stripping download tables and matching ABI.
func TestMobileUpdateGitHubFallback(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-mobile.json":
			http.NotFound(w, r)
		case "/api/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(githubLatestRelease{
				TagName:     "v0.9.0",
				HTMLURL:     srv.URL + "/releases/tag/v0.9.0",
				PublishedAt: "2026-12-21T08:00:00Z",
				Body:        "- 支持移动端在线更新\n- 优化搜索体验\n\n> 感谢贡献者\n\n### 下载指南\n| 架构 | 下载 |\n",
				Assets: []githubReleaseAsset{
					{Name: "lilt-0.9.0-android-amd64.apk", Size: 1200, BrowserDownloadURL: srv.URL + "/amd64.apk"},
					{Name: "lilt-0.9.0-android-arm64.apk", Size: 1500, BrowserDownloadURL: srv.URL + "/arm64.apk"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origManifest, origAPI, origVersion, origArch, origClient :=
		mobileUpdateManifestURL, mobileUpdateGitHubAPIURL, mobileUpdateVersion, mobileUpdateArch, mobileUpdateHTTPClient
	t.Cleanup(func() {
		mobileUpdateManifestURL, mobileUpdateGitHubAPIURL, mobileUpdateVersion, mobileUpdateArch, mobileUpdateHTTPClient =
			origManifest, origAPI, origVersion, origArch, origClient
	})
	mobileUpdateManifestURL = srv.URL + "/update-mobile.json"
	mobileUpdateGitHubAPIURL = srv.URL + "/api/latest"
	mobileUpdateVersion = func() string { return "0.8.0" }
	mobileUpdateArch = func() string { return "arm64" }
	mobileUpdateHTTPClient = func() *http.Client { return srv.Client() }

	rel, err := checkMobileUpdate(context.Background())
	if err != nil || rel == nil {
		t.Fatalf("fallback check = %+v, %v", rel, err)
	}
	if !strings.HasSuffix(rel.DownloadURL, "/arm64.apk") || rel.Size != 1500 {
		t.Fatalf("selected asset = %q size=%d", rel.DownloadURL, rel.Size)
	}
	if strings.Contains(rel.Notes, "下载指南") || strings.Contains(rel.Notes, "感谢贡献者") {
		t.Fatalf("GitHub-only sections were not filtered from notes: %q", rel.Notes)
	}
}

// Android OTA downloads in-app with live progress, handles unknown-sources permission handoff on resume, and supports cancel.
func TestMobileUpdateAndroidFlowAndPermissionResume(t *testing.T) {
	origOS, origVersion, origDownload, origInstall, origCanInstall, origOpenPerm :=
		mobileUpdateOS, mobileUpdateVersion, mobileDownloadAPK, mobileInstallAPK, mobileCanInstallAPK, mobileOpenInstallPermission
	t.Cleanup(func() {
		mobileUpdateOS, mobileUpdateVersion, mobileDownloadAPK, mobileInstallAPK, mobileCanInstallAPK, mobileOpenInstallPermission =
			origOS, origVersion, origDownload, origInstall, origCanInstall, origOpenPerm
	})
	mobileUpdateOS = func() string { return "android" }
	mobileUpdateVersion = func() string { return "0.8.0" }

	allowFinish := make(chan struct{})
	downloadAttempt := 0
	mobileDownloadAPK = func(ctx context.Context, _ *updateRelease, progress func(int64, int64)) (string, error) {
		downloadAttempt++
		progress(9<<20, 18<<20)
		if downloadAttempt == 1 {
			<-ctx.Done()
			return "", ctx.Err()
		}
		<-allowFinish
		progress(18<<20, 18<<20)
		return "/cache/updates/lilt-0.9.0.apk", nil
	}

	canInstall := false
	installCalls := 0
	permOpens := 0
	mobileCanInstallAPK = func() bool { return canInstall }
	mobileOpenInstallPermission = func() error { permOpens++; return nil }
	mobileInstallAPK = func(path string) error {
		installCalls++
		if !canInstall {
			return mobileupdate.ErrInstallPermission
		}
		if path != "/cache/updates/lilt-0.9.0.apk" {
			return errors.New("unexpected path")
		}
		return nil
	}

	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageLibrary}
	a.update.state = updateAvailable
	a.update.release = &updateRelease{
		Version:     "0.9.0",
		Date:        time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		Notes:       "- 新增移动端在线更新\n- 优化播放页细节",
		ReleaseURL:  "https://github.com/Amamiya23/Lilt/releases/tag/v0.9.0",
		DownloadURL: "https://github.com/Amamiya23/Lilt/releases/download/v0.9.0/lilt-0.9.0-android-arm64.apk",
		Size:        18 << 20,
	}
	a.update.sheetOpen = true
	posted := captureUpdatePosts(a)

	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("settled update sheet requests continuous frames")
	}

	// Start download, verify connecting + live progress states, then cancel cleanly.
	if err := tt.Click("立即更新"); err != nil {
		t.Fatal(err)
	}
	// Before the first byte arrives, show connecting copy instead of a bare "/ 18.0 MB · 0%".
	tt.Frame()
	if !tt.HasText("正在连接…") || tt.HasText("/ 18.0 MB · 0%") {
		t.Fatalf("connecting state did not render cleanly: downloaded=%d total=%d", a.update.downloaded, a.update.total)
	}
	runUpdatePost(t, posted)
	tt.Frame()
	if a.update.state != updateDownloading || !tt.HasText("正在下载 · 50%") || !tt.HasText("9.0 / 18.0 MB") {
		t.Fatalf("download progress state=%v downloaded=%d/%d", a.update.state, a.update.downloaded, a.update.total)
	}
	if err := tt.Click("取消下载"); err != nil {
		t.Fatal(err)
	}
	runUpdatePost(t, posted)
	tt.Frame()
	if a.update.state != updateAvailable {
		t.Fatalf("cancel did not reset to updateAvailable: %v", a.update.state)
	}

	// Start second download and finish it -> hits ErrInstallPermission.
	if err := tt.Click("立即更新"); err != nil {
		t.Fatal(err)
	}
	runUpdatePost(t, posted)
	close(allowFinish)
	runUpdatePost(t, posted)
	runUpdatePost(t, posted)
	tt.Frame()
	if a.update.state != updateReady || !a.update.needsInstallPermission || installCalls != 1 {
		t.Fatalf("expected permission prompt: state=%v perm=%v calls=%d", a.update.state, a.update.needsInstallPermission, installCalls)
	}
	if err := tt.Click("前往开启安装权限"); err != nil {
		t.Fatal(err)
	}
	if permOpens != 1 {
		t.Fatalf("expected permission settings to open once, got %d", permOpens)
	}

	// Returning from system settings with permission granted resumes installation automatically.
	canInstall = true
	a.resumeMobileUpdate()
	tt.Frame()
	if a.update.needsInstallPermission || installCalls != 2 {
		t.Fatalf("resume did not continue install: perm=%v calls=%d", a.update.needsInstallPermission, installCalls)
	}
}

// iOS detects updates, opens the release page on CTA, and suppresses repeat auto-prompts after "稍后提醒".
func TestMobileUpdateIOSPromptAndDismissal(t *testing.T) {
	origOS, origVersion, origCheck, origOpenURL := mobileUpdateOS, mobileUpdateVersion, mobileUpdaterCheck, mobileOpenUpdateURL
	t.Cleanup(func() {
		mobileUpdateOS, mobileUpdateVersion, mobileUpdaterCheck, mobileOpenUpdateURL = origOS, origVersion, origCheck, origOpenURL
	})
	mobileUpdateOS = func() string { return "ios" }
	mobileUpdateVersion = func() string { return "0.8.0" }
	mobileUpdaterCheck = func(context.Context) (*updateRelease, error) {
		return &updateRelease{
			Version:    "0.9.0",
			Date:       time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
			Notes:      "- 支持 iOS 新版检测提示",
			ReleaseURL: "https://github.com/Amamiya23/Lilt/releases/tag/v0.9.0",
		}, nil
	}
	var opened []string
	mobileOpenUpdateURL = func(raw string) { opened = append(opened, raw) }

	a := catalogApp()
	a.mobile = true
	a.route = route{page: pageLibrary}
	posted := captureUpdatePosts(a)
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)

	// Automatic background check prompts once for an unseen release.
	a.checkForUpdates(false)
	runUpdatePost(t, posted)
	tt.Advance(time.Second)
	tt.Frame()
	if !a.update.sheetOpen || !tt.HasText("前往 GitHub 下载") {
		t.Fatalf("iOS auto-check did not open update prompt: sheetOpen=%v", a.update.sheetOpen)
	}
	if err := tt.Click("前往 GitHub 下载"); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 || opened[0] != "https://github.com/Amamiya23/Lilt/releases/tag/v0.9.0" {
		t.Fatalf("opened URLs = %v", opened)
	}

	// Dismissing remembers this version so another background check will not nag again.
	if err := tt.Click("稍后提醒"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.update.sheetOpen || a.settings.DismissedUpdateVersion != "0.9.0" {
		t.Fatalf("dismiss state = sheetOpen:%v dismissed:%q", a.update.sheetOpen, a.settings.DismissedUpdateVersion)
	}
	a.checkForUpdates(false)
	runUpdatePost(t, posted)
	if a.update.sheetOpen {
		t.Fatal("dismissed version auto-prompted again")
	}

	// Manual check still opens the sheet on demand.
	a.checkForUpdates(true)
	runUpdatePost(t, posted)
	if !a.update.sheetOpen {
		t.Fatal("manual check did not reopen dismissed release")
	}
}

// Progress formatting never emits a leading slash at 0 bytes and condenses same-unit MB pairs cleanly.
func TestMobileUpdateProgressFormatting(t *testing.T) {
	const total int64 = 276 * (1 << 20) / 10
	if got := mobileUpdateProgressText(0, total, 0); got != "连接中…" {
		t.Fatalf("0-byte progress text = %q, want %q", got, "连接中…")
	}
	if got := mobileUpdateSizePair(0, total); got != "" {
		t.Fatalf("0-byte size pair = %q, want empty", got)
	}
	if got := mobileUpdateSizePair(420<<10, total); got != "420 KB / 27.6 MB" {
		t.Fatalf("mixed-unit size pair = %q", got)
	}
	if got := mobileUpdateSizePair(9<<20, 18<<20); got != "9.0 / 18.0 MB" {
		t.Fatalf("MB size pair = %q", got)
	}
	if got := mobileUpdateProgressText(18<<20, 18<<20, 1); got != "18.0 MB / 18.0 MB · 100%" {
		t.Fatalf("completed progress text = %q", got)
	}
}

// With NM_FRAMES set, captures mobile update sheet states and the settings update card in light and dark mode.
func TestMobileUpdateFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	origOS, origVersion := mobileUpdateOS, mobileUpdateVersion
	t.Cleanup(func() { mobileUpdateOS, mobileUpdateVersion = origOS, origVersion })
	mobileUpdateVersion = func() string { return "0.8.0" }

	release := &updateRelease{
		Version:     "0.9.0",
		Date:        time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		Notes:       "- 移动端支持在线更新与安装包下载\n- 新增本地音乐导入与在线信息匹配\n- 手机号短信登录与安全验证体验优化\n- 打磨液态玻璃底栏与播放页背景动效",
		ReleaseURL:  "https://github.com/Amamiya23/Lilt/releases/tag/v0.9.0",
		DownloadURL: "https://github.com/Amamiya23/Lilt/releases/download/v0.9.0/lilt-0.9.0-android-arm64.apk",
		Size:        21*1024*1024 + 400*1024,
	}

	cases := []struct {
		name     string
		os       string
		dark     bool
		page     pageKind
		state    updateState
		sheet    bool
		perm     bool
		progress float32
		errText  string
	}{
		{"android-available-light", "android", false, pageLibrary, updateAvailable, true, false, 0, ""},
		{"android-available-dark", "android", true, pageLibrary, updateAvailable, true, false, 0, ""},
		{"android-connecting-light", "android", false, pageLibrary, updateDownloading, true, false, 0, ""},
		{"android-downloading-light", "android", false, pageLibrary, updateDownloading, true, false, 0.58, ""},
		{"android-downloading-dark", "android", true, pageLibrary, updateDownloading, true, false, 0.58, ""},
		{"android-ready-light", "android", false, pageLibrary, updateReady, true, false, 1, ""},
		{"android-permission-dark", "android", true, pageLibrary, updateReady, true, true, 1, ""},
		{"android-failed-light", "android", false, pageLibrary, updateFailed, true, false, 0, "下载超时，请检查网络后重试"},
		{"ios-available-light", "ios", false, pageLibrary, updateAvailable, true, false, 0, ""},
		{"settings-update-light", "android", false, pageSettings, updateAvailable, false, false, 0, ""},
		{"settings-update-dark", "android", true, pageSettings, updateAvailable, false, false, 0, ""},
		{"settings-idle-light", "android", false, pageSettings, updateIdle, false, false, 0, ""},
		{"settings-idle-dark", "android", true, pageSettings, updateIdle, false, false, 0, ""},
		{"settings-ready-light", "android", false, pageSettings, updateReady, false, false, 1, ""},
		{"settings-ready-dark", "android", true, pageSettings, updateReady, false, false, 1, ""},
		{"settings-failed-light", "android", false, pageSettings, updateFailed, false, false, 0, "下载失败，请检查网络后重试"},
		{"settings-failed-dark", "android", true, pageSettings, updateFailed, false, false, 0, "下载失败，请检查网络后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mobileUpdateOS = func() string { return tc.os }
			a := catalogApp()
			a.mobile = true
			a.route = route{page: tc.page}
			if tc.page == pageSettings {
				a.history = []route{{page: pageLibrary}}
			}
			a.update.state = tc.state
			a.update.release = release
			a.update.sheetOpen = tc.sheet
			a.update.needsInstallPermission = tc.perm
			a.update.errorText = tc.errText
			a.update.total = release.Size
			a.update.progress = tc.progress
			a.update.downloaded = int64(float32(release.Size) * tc.progress)

			tt := ui.NewTester(a.view, 390, 844)
			defer tt.Close()
			tt.SetScale(2)
			tt.SetDark(tc.dark)
			tt.SetInsets(44, 0, 28, 0)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Advance(time.Second)
			tt.Frame()
			if tc.page == pageSettings {
				tt.Scroll(ui.Point{X: 195, Y: 600}, 0, 3000)
				tt.Advance(time.Second)
				tt.Frame()
			}
			saveSettingsFrame(t, "mobile-update-"+tc.name+".png", tt)
		})
	}
}
