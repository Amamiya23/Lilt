package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"lilt/internal/mobileupdate"
)

const (
	mobileUpdateDefaultReleaseURL = "https://github.com/Amamiya23/Lilt/releases/latest"
	mobileUpdateMaxManifestBytes  = 1 << 20
	mobileUpdateMaxAPKBytes       = 512 << 20
	mobileUpdateProgressInterval  = 60 * time.Millisecond
)

var (
	mobileUpdateManifestURL  = "https://github.com/Amamiya23/Lilt/releases/latest/download/update-mobile.json"
	mobileUpdateGitHubAPIURL = "https://api.github.com/repos/Amamiya23/Lilt/releases/latest"

	mobileUpdateOS      = func() string { return runtime.GOOS }
	mobileUpdateArch    = func() string { return runtime.GOARCH }
	mobileUpdateVersion = func() string { return mygo.App.Version() }

	mobileUpdaterCheck          = checkMobileUpdate
	mobileDownloadAPK           = downloadMobileAPK
	mobileUpdateHTTPClient      = newMobileUpdateHTTPClient
	mobileUpdateCacheDir        = defaultMobileUpdateCacheDir
	mobileInstallAPK            = defaultMobileInstallAPK
	mobileCanInstallAPK         = defaultMobileCanInstallAPK
	mobileOpenInstallPermission = defaultMobileOpenInstallPermission
	mobileOpenUpdateURL         = func(raw string) {
		if raw != "" {
			_ = mygo.Shell.OpenExternal(raw)
		}
	}

	mobileInstallerMu   sync.Mutex
	mobileInstallerInst mobileupdate.Installer
	mobileInstallerInit bool
)

type mobileUpdateManifest struct {
	Version    string                         `json:"version"`
	Date       string                         `json:"date,omitempty"`
	Notes      string                         `json:"notes,omitempty"`
	ReleaseURL string                         `json:"releaseUrl,omitempty"`
	Android    map[string]mobileUpdatePackage `json:"android,omitempty"`
}

type mobileUpdatePackage struct {
	URL    string `json:"url"`
	Size   int64  `json:"size,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

type githubLatestRelease struct {
	TagName     string                `json:"tag_name"`
	HTMLURL     string                `json:"html_url"`
	Body        string                `json:"body"`
	PublishedAt string                `json:"published_at"`
	Assets      []githubReleaseAsset  `json:"assets"`
	Draft       bool                  `json:"draft"`
	Prerelease  bool                  `json:"prerelease"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

var (
	errMobileUpdateNotFound = errors.New("mobile update manifest not found")
	errMobileUpdateVerify   = errors.New("mobile update package verification failed")
)

func getMobileInstaller() (mobileupdate.Installer, error) {
	mobileInstallerMu.Lock()
	defer mobileInstallerMu.Unlock()
	if mobileInstallerInit {
		if mobileInstallerInst == nil {
			return nil, errors.ErrUnsupported
		}
		return mobileInstallerInst, nil
	}
	mobileInstallerInit = true
	inst, err := mobileupdate.NewInstaller()
	if err != nil {
		return nil, err
	}
	mobileInstallerInst = inst
	return inst, nil
}

func defaultMobileInstallAPK(path string) error {
	inst, err := getMobileInstaller()
	if err != nil {
		return err
	}
	return inst.InstallAPK(path)
}

func defaultMobileCanInstallAPK() bool {
	inst, err := getMobileInstaller()
	if err != nil {
		return false
	}
	return inst.CanInstall()
}

func defaultMobileOpenInstallPermission() error {
	inst, err := getMobileInstaller()
	if err != nil {
		return err
	}
	return inst.OpenInstallPermission()
}

func defaultMobileUpdateCacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "updates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func newMobileUpdateHTTPClient() *http.Client {
	return &http.Client{
		Transport: netproxy.Transport().Clone(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if !allowedMobileUpdateURL(req.URL) {
				return errors.New("insecure update redirect")
			}
			return nil
		},
	}
}

func allowedMobileUpdateURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme == "https" {
		return u.Host != ""
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if host == "localhost" {
			return true
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}
	return false
}

func parseAllowedMobileUpdateURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty update URL")
	}
	u, err := url.Parse(raw)
	if err != nil || !allowedMobileUpdateURL(u) {
		return "", fmt.Errorf("invalid update URL: %q", raw)
	}
	return u.String(), nil
}

func checkMobileUpdate(ctx context.Context) (*updateRelease, error) {
	current := strings.TrimPrefix(strings.TrimSpace(mobileUpdateVersion()), "v")
	arch := mobileUpdateArch()
	client := mobileUpdateHTTPClient()

	rel, err := fetchMobileManifestRelease(ctx, client, current, arch)
	if err == nil {
		return rel, nil
	}
	if !errors.Is(err, errMobileUpdateNotFound) {
		// Fall back to GitHub Releases API if the static manifest failed transiently.
		if apiRel, apiErr := fetchMobileGitHubRelease(ctx, client, current, arch); apiErr == nil {
			return apiRel, nil
		}
		return nil, err
	}
	return fetchMobileGitHubRelease(ctx, client, current, arch)
}

func fetchMobileManifestRelease(ctx context.Context, client *http.Client, current, arch string) (*updateRelease, error) {
	u, err := parseAllowedMobileUpdateURL(mobileUpdateManifestURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lilt-Mobile/"+current)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errMobileUpdateNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update manifest HTTP %d", resp.StatusCode)
	}
	var m mobileUpdateManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, mobileUpdateMaxManifestBytes)).Decode(&m); err != nil {
		return nil, err
	}
	ver := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	if ver == "" {
		return nil, errors.New("mobile update manifest missing version")
	}
	if current != "" && mygo.CompareUpdateVersions(ver, current) <= 0 {
		return nil, nil
	}
	releaseURL := m.ReleaseURL
	if _, err := parseAllowedMobileUpdateURL(releaseURL); err != nil {
		releaseURL = "https://github.com/Amamiya23/Lilt/releases/tag/v" + ver
	}
	pkg := selectManifestAndroidPackage(m.Android, arch)
	downloadURL := ""
	if pkg.URL != "" {
		if valid, err := parseAllowedMobileUpdateURL(pkg.URL); err == nil {
			downloadURL = valid
		}
	}
	parsedDate, _ := time.Parse(time.RFC3339, strings.TrimSpace(m.Date))
	return &updateRelease{
		Version:     ver,
		Notes:       filterMobileReleaseNotes(m.Notes),
		Date:        parsedDate,
		ReleaseURL:  releaseURL,
		DownloadURL: downloadURL,
		Size:        pkg.Size,
		SHA256:      strings.ToLower(strings.TrimSpace(pkg.SHA256)),
	}, nil
}

func selectManifestAndroidPackage(pkgs map[string]mobileUpdatePackage, arch string) mobileUpdatePackage {
	if len(pkgs) == 0 {
		return mobileUpdatePackage{}
	}
	for _, key := range androidArchKeys(arch) {
		if p, ok := pkgs[key]; ok && p.URL != "" {
			return p
		}
	}
	if p, ok := pkgs["universal"]; ok && p.URL != "" {
		return p
	}
	if p, ok := pkgs["default"]; ok && p.URL != "" {
		return p
	}
	return mobileUpdatePackage{}
}

func fetchMobileGitHubRelease(ctx context.Context, client *http.Client, current, arch string) (*updateRelease, error) {
	u, err := parseAllowedMobileUpdateURL(mobileUpdateGitHubAPIURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lilt-Mobile/"+current)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github release HTTP %d", resp.StatusCode)
	}
	var gh githubLatestRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, mobileUpdateMaxManifestBytes)).Decode(&gh); err != nil {
		return nil, err
	}
	if gh.Draft || gh.Prerelease {
		return nil, nil
	}
	ver := strings.TrimPrefix(strings.TrimSpace(gh.TagName), "v")
	if ver == "" {
		return nil, errors.New("github release missing tag_name")
	}
	if current != "" && mygo.CompareUpdateVersions(ver, current) <= 0 {
		return nil, nil
	}
	releaseURL := gh.HTMLURL
	if _, err := parseAllowedMobileUpdateURL(releaseURL); err != nil {
		releaseURL = mobileUpdateDefaultReleaseURL
	}
	asset := selectAndroidAPKAsset(gh.Assets, arch)
	downloadURL := ""
	if asset.BrowserDownloadURL != "" {
		if valid, err := parseAllowedMobileUpdateURL(asset.BrowserDownloadURL); err == nil {
			downloadURL = valid
		}
	}
	parsedDate, _ := time.Parse(time.RFC3339, strings.TrimSpace(gh.PublishedAt))
	return &updateRelease{
		Version:     ver,
		Notes:       filterMobileReleaseNotes(gh.Body),
		Date:        parsedDate,
		ReleaseURL:  releaseURL,
		DownloadURL: downloadURL,
		Size:        asset.Size,
	}, nil
}

func androidArchKeys(arch string) []string {
	switch strings.ToLower(arch) {
	case "arm64", "arm64-v8a", "aarch64":
		return []string{"arm64", "arm64-v8a"}
	case "amd64", "x86_64", "x64":
		return []string{"amd64", "x86_64"}
	case "arm", "armeabi-v7a", "armv7":
		return []string{"arm", "armeabi-v7a"}
	default:
		if arch != "" {
			return []string{strings.ToLower(arch)}
		}
		return nil
	}
}

func selectAndroidAPKAsset(assets []githubReleaseAsset, arch string) githubReleaseAsset {
	keys := androidArchKeys(arch)
	otherTokens := []string{"arm64", "aarch64", "v8a", "amd64", "x86_64", "x86", "armeabi", "v7a"}
	var universal githubReleaseAsset
	for _, a := range assets {
		lower := strings.ToLower(strings.TrimSpace(a.Name))
		if !strings.HasSuffix(lower, ".apk") || a.BrowserDownloadURL == "" {
			continue
		}
		for _, k := range keys {
			if strings.Contains(lower, k) {
				return a
			}
		}
		hasOtherArch := false
		for _, tok := range otherTokens {
			if strings.Contains(lower, tok) {
				hasOtherArch = true
				break
			}
		}
		if !hasOtherArch && universal.BrowserDownloadURL == "" {
			universal = a
		}
	}
	return universal
}

// filterMobileReleaseNotes removes GitHub-only download tables and blockquotes
// so in-app update sheets match desktop update manifests.
func filterMobileReleaseNotes(markdown string) string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	skip := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			skip = false
			continue
		}
		if trimmed == "### 下载指南" {
			skip = true
			continue
		}
		if skip {
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func mobileUpdateNotesItems(markdown string) []string {
	plain := plainUpdateNotes(markdown)
	lines := strings.Split(plain, "\n")
	items := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "•")
		line = strings.TrimSpace(line)
		if line != "" {
			items = append(items, line)
		}
	}
	if len(items) == 0 {
		return []string{"包含体验优化与问题修复"}
	}
	return items
}

func sanitizeMobileUpdateFilename(version string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	var b strings.Builder
	for _, r := range version {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	name := strings.Trim(b.String(), "._-")
	if name == "" {
		name = "latest"
	}
	return "lilt-" + name + ".apk"
}

func verifyAPKFile(path string, expectedSize int64, expectedSHA256 string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() < 4 || info.Size() > mobileUpdateMaxAPKBytes {
		return fmt.Errorf("%w: invalid file size %d", errMobileUpdateVerify, info.Size())
	}
	if expectedSize > 0 && info.Size() != expectedSize {
		return fmt.Errorf("%w: size mismatch %d != %d", errMobileUpdateVerify, info.Size(), expectedSize)
	}
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("%w: %v", errMobileUpdateVerify, err)
	}
	if magic != [4]byte{'P', 'K', 0x03, 0x04} {
		return fmt.Errorf("%w: not an APK archive", errMobileUpdateVerify)
	}
	if expectedSHA256 != "" {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		sum := sha256.New()
		if _, err := io.Copy(sum, f); err != nil {
			return err
		}
		got := hex.EncodeToString(sum.Sum(nil))
		if !strings.EqualFold(got, strings.TrimSpace(expectedSHA256)) {
			return fmt.Errorf("%w: sha256 mismatch", errMobileUpdateVerify)
		}
	}
	return nil
}

func downloadMobileAPK(ctx context.Context, rel *updateRelease, progress func(downloaded, total int64)) (string, error) {
	if rel == nil {
		return "", errors.New("missing update release")
	}
	u, err := parseAllowedMobileUpdateURL(rel.DownloadURL)
	if err != nil {
		return "", err
	}
	dir, err := mobileUpdateCacheDir()
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, sanitizeMobileUpdateFilename(rel.Version))
	if verifyAPKFile(dst, rel.Size, rel.SHA256) == nil {
		if info, err := os.Stat(dst); err == nil && progress != nil {
			progress(info.Size(), info.Size())
		}
		return dst, nil
	}

	client := mobileUpdateHTTPClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Lilt-Mobile/"+strings.TrimPrefix(mobileUpdateVersion(), "v"))
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("APK download HTTP %d", resp.StatusCode)
	}

	total := rel.Size
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	if total > mobileUpdateMaxAPKBytes {
		return "", fmt.Errorf("%w: APK too large (%d bytes)", errMobileUpdateVerify, total)
	}

	part := dst + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	cleanupPart := true
	defer func() {
		if cleanupPart {
			_ = os.Remove(part)
		}
	}()

	sum := sha256.New()
	var magic [4]byte
	var magicRead int
	var downloaded int64
	buf := make([]byte, 32<<10)
	var lastReport time.Time
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if downloaded+int64(n) > mobileUpdateMaxAPKBytes {
				_ = f.Close()
				return "", fmt.Errorf("%w: APK exceeds size limit", errMobileUpdateVerify)
			}
			if magicRead < len(magic) {
				copied := copy(magic[magicRead:], buf[:n])
				magicRead += copied
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return "", werr
			}
			_, _ = sum.Write(buf[:n])
			downloaded += int64(n)
			if progress != nil {
				now := time.Now()
				if lastReport.IsZero() || now.Sub(lastReport) >= mobileUpdateProgressInterval {
					lastReport = now
					progress(downloaded, total)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			return "", readErr
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if magicRead < 4 || magic != [4]byte{'P', 'K', 0x03, 0x04} {
		return "", fmt.Errorf("%w: downloaded file is not a valid APK", errMobileUpdateVerify)
	}
	if rel.Size > 0 && downloaded != rel.Size {
		return "", fmt.Errorf("%w: downloaded %d bytes, want %d", errMobileUpdateVerify, downloaded, rel.Size)
	}
	if rel.SHA256 != "" {
		got := hex.EncodeToString(sum.Sum(nil))
		if !strings.EqualFold(got, strings.TrimSpace(rel.SHA256)) {
			return "", fmt.Errorf("%w: checksum mismatch", errMobileUpdateVerify)
		}
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.Rename(part, dst); err != nil {
		return "", err
	}
	cleanupPart = false
	cleanOldMobileAPKs(dir, filepath.Base(dst))
	if progress != nil {
		finalTotal := total
		if finalTotal <= 0 {
			finalTotal = downloaded
		}
		progress(downloaded, finalTotal)
	}
	return dst, nil
}

func cleanOldMobileAPKs(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == keep || e.IsDir() {
			continue
		}
		if strings.HasSuffix(name, ".apk") || strings.HasSuffix(name, ".apk.part") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func (a *app) mobileSupportsInAppInstall() bool {
	return mobileUpdateOS() == "android" && a.update.release != nil && a.update.release.DownloadURL != ""
}

func (a *app) mobileCheckForUpdates(manual bool) {
	u := &a.update
	if a.quitting || (!manual && !a.settings.autoCheckUpdates()) {
		return
	}
	switch u.state {
	case updateDownloading, updateInstalling, updateReady:
		if manual {
			u.sheetOpen = true
		}
		return
	}
	u.manual = u.manual || manual
	if u.checking {
		return
	}
	u.checking = true
	check := mobileUpdaterCheck
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		release, err := check(ctx)
		a.postUpdate(func() {
			wasManual := u.manual
			u.checking, u.manual = false, false
			if u.state == updateDownloading || u.state == updateInstalling {
				return
			}
			if err != nil {
				if wasManual {
					a.toast = "检查更新失败，请稍后重试"
				}
				return
			}
			a.settings.LastUpdateCheck = time.Now()
			a.settings.save()
			if release == nil {
				u.state, u.release, u.errorText, u.needsInstallPermission = updateIdle, nil, "", false
				if wasManual {
					a.toast = "已是最新版本 " + updateVersion(mobileUpdateVersion())
				}
				return
			}
			sameReady := u.state == updateReady && u.release != nil && u.release.Version == release.Version && u.downloadedPath != ""
			u.release = release
			u.errorText = ""
			if !sameReady {
				u.state = updateAvailable
				u.downloaded, u.total, u.progress = 0, release.Size, 0
				u.downloadedPath = ""
				u.needsInstallPermission = false
			}
			if wasManual {
				u.sheetOpen = true
				return
			}
			if a.settings.DismissedUpdateVersion != release.Version && !a.nowPlaying && !a.login.open {
				u.sheetOpen = true
			}
		})
	}()
}

func (a *app) mobileOpenUpdateSheet() {
	u := &a.update
	if u.release == nil {
		a.mobileCheckForUpdates(true)
		return
	}
	u.sheetOpen = true
}

func (a *app) mobileDismissUpdateSheet(remember bool) {
	u := &a.update
	u.sheetOpen = false
	if remember && u.release != nil && u.state == updateAvailable {
		if a.settings.DismissedUpdateVersion != u.release.Version {
			a.settings.DismissedUpdateVersion = u.release.Version
			a.settings.save()
		}
	}
}

func (a *app) mobileActivateUpdate() {
	u := &a.update
	if u.release == nil {
		return
	}
	if !a.mobileSupportsInAppInstall() {
		a.mobileOpenReleasePage()
		return
	}
	switch u.state {
	case updateReady:
		if u.needsInstallPermission {
			a.mobileRequestInstallPermission()
			return
		}
		a.mobileTriggerAPKInstall()
	case updateAvailable, updateFailed:
		a.mobileStartAPKDownload()
	}
}

func (a *app) mobileStartAPKDownload() {
	u := &a.update
	rel := u.release
	if rel == nil || rel.DownloadURL == "" {
		a.mobileOpenReleasePage()
		return
	}
	if u.downloadCancel != nil {
		u.downloadCancel()
		u.downloadCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.downloadCancel = cancel
	u.downloadGen++
	gen := u.downloadGen
	u.state = updateDownloading
	u.downloaded = 0
	u.total = rel.Size
	u.progress = 0
	u.errorText = ""
	u.needsInstallPermission = false

	go func() {
		path, err := mobileDownloadAPK(ctx, rel, func(downloaded, total int64) {
			var progress float32
			if total > 0 {
				progress = clamp01(float32(downloaded) / float32(total))
			}
			a.postUpdate(func() {
				if u.downloadGen != gen || u.state != updateDownloading {
					return
				}
				u.downloaded, u.total, u.progress = downloaded, total, progress
			})
		})
		a.postUpdate(func() {
			if u.downloadGen != gen {
				return
			}
			u.downloadCancel = nil
			if errors.Is(err, context.Canceled) {
				u.state = updateAvailable
				u.downloaded, u.progress = 0, 0
				u.errorText = ""
				return
			}
			if err != nil {
				u.state = updateFailed
				u.errorText = mobileUpdateErrorMessage(err)
				return
			}
			u.downloadedPath = path
			u.state = updateReady
			u.progress = 1
			if u.total > 0 {
				u.downloaded = u.total
			}
			u.errorText = ""
			a.mobileTriggerAPKInstall()
		})
	}()
}

func (a *app) mobileCancelAPKDownload() {
	u := &a.update
	if u.downloadCancel != nil {
		u.downloadCancel()
		u.downloadCancel = nil
	}
	if u.state == updateDownloading {
		u.downloadGen++
		u.state = updateAvailable
		u.downloaded = 0
		u.progress = 0
		u.errorText = ""
	}
}

func (a *app) mobileTriggerAPKInstall() {
	u := &a.update
	if u.downloadedPath == "" {
		a.mobileStartAPKDownload()
		return
	}
	err := mobileInstallAPK(u.downloadedPath)
	if err == nil {
		u.needsInstallPermission = false
		u.errorText = ""
		return
	}
	if errors.Is(err, mobileupdate.ErrInstallPermission) {
		u.needsInstallPermission = true
		u.errorText = ""
		return
	}
	u.needsInstallPermission = false
	u.errorText = "未能拉起系统安装器，请重试或前往浏览器下载"
}

func (a *app) mobileRequestInstallPermission() {
	if err := mobileOpenInstallPermission(); err != nil {
		a.update.errorText = "无法打开系统授权页，请在系统设置中允许 Lilt 安装应用"
	}
}

func (a *app) resumeMobileUpdate() {
	u := &a.update
	if !a.mobile || u.state != updateReady || !u.needsInstallPermission || u.downloadedPath == "" {
		return
	}
	if mobileCanInstallAPK() {
		u.needsInstallPermission = false
		a.mobileTriggerAPKInstall()
		a.refreshView()
	}
}

func (a *app) mobileOpenReleasePage() {
	target := mobileUpdateDefaultReleaseURL
	if a.update.release != nil && a.update.release.ReleaseURL != "" {
		target = a.update.release.ReleaseURL
	}
	mobileOpenUpdateURL(target)
}

func mobileUpdateErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errMobileUpdateVerify):
		return "安装包校验未通过，请重新下载"
	case errors.Is(err, context.DeadlineExceeded):
		return "下载超时，请检查网络后重试"
	default:
		return "下载中断，请检查网络后重试"
	}
}

func formatMobileUpdateBytes(n int64) string {
	if n <= 0 {
		return ""
	}
	const mb = 1 << 20
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	const kb = 1 << 10
	if n >= kb {
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	}
	return fmt.Sprintf("%d B", n)
}
