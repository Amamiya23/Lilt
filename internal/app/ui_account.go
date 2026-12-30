package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// loginState is a QR code or phone login under way.
type loginState struct {
	open            bool
	gen             int // counts logins, to stop the polls of closed ones
	key             string
	code            *ui.Bitmap
	status          int // a QR state, or 0 while the code loads
	scanner         string
	avatar          string
	err             string
	finished        bool
	wechat          bool
	phoneMode       bool
	phone           string
	smsCode         string
	smsSending      bool
	smsLoggingIn    bool
	smsErr          string
	smsSent         bool
	smsSentPhone    string
	smsCooldown     int
	smsCooldownGen  int
	smsFocusCodeGen int
	securityURL     string
	securityHost    string
	securityLoading bool
	securityErr     string
	securityHint    string
	securityView    ui.NativeWebView
	securityReload  func()
	securityCleanup func()
}

type loginStage uint8

const (
	loginStageQR loginStage = iota
	loginStagePhone
	loginStageSecurity
	loginStagePhoneSuccess
)

type accountRestoreState struct {
	gen     int
	loading bool
	failed  bool
	boot    bool
	reload  bool
	rescan  bool
	err     string
}

// beginLoginQR and phone auth hooks are replaced by UI tests so actions never contact QQ.
var (
	beginLoginQR       = qqmusic.QRKey
	beginWechatLoginQR = qqmusic.WechatQRKey
	sendPhoneAuthCode  = qqmusic.SendPhoneAuthCode
	loginPhone         = qqmusic.LoginPhone
)

const phoneSecurityCallbackURL = "https://lilt.invalid/phone-security-done"

// phoneSecurityPreloadScript runs in the verification WebView and its subframes
// before page scripts execute. QQ's official H5 challenge tries to wake the QQ
// Music client via custom URI schemes (often through a hidden iframe, anchor,
// or window.open) once verification completes. Intercepting those prevents the
// OS "Open QQ Music?" prompt and signals Lilt to request the SMS code directly.
const phoneSecurityPreloadScript = `(() => {
	const CALLBACK_URL = "` + phoneSecurityCallbackURL + `";
	const WEB_SCHEMES = new Set(["http", "https", "about", "blob", "data", "javascript"]);
	const CLIENT_SCHEMES = new Set(["qqmusic", "tme", "qm", "mqq", "mqqapi", "wtloginmqq", "jsbridge"]);

	function schemeOf(raw) {
		const s = String(raw || "").trim();
		const m = /^([a-zA-Z][a-zA-Z0-9+.-]*):/.exec(s);
		return m ? m[1].toLowerCase() : "";
	}
	function isExternalScheme(raw) {
		const sc = schemeOf(raw);
		return sc !== "" && !WEB_SCHEMES.has(sc);
	}
	function isClientJump(raw) {
		const sc = schemeOf(raw);
		if (CLIENT_SCHEMES.has(sc)) return true;
		try {
			const u = new URL(String(raw || ""), location.href);
			const h = u.hostname.toLowerCase();
			const p = u.pathname.toLowerCase();
			if ((h === "y.qq.com" || h.endsWith(".y.qq.com")) &&
				(p.includes("/download") || p.includes("/openapp") || p.includes("/apg"))) {
				return true;
			}
		} catch {}
		return false;
	}

	let interacted = false;
	let lastNotify = 0;
	function triggerCallback() {
		const now = Date.now();
		if (!interacted || now - lastNotify < 1500) return;
		lastNotify = now;
		try { location.href = CALLBACK_URL; } catch {}
	}
	function markInteracted() {
		if (interacted) return;
		interacted = true;
		if (window !== window.top) {
			try { window.top.postMessage({ __liltSec: "interacted" }, "*"); } catch {}
		}
	}
	function reportJump(raw) {
		if (!isClientJump(raw)) return;
		if (window !== window.top) {
			try { window.top.postMessage({ __liltSec: "jump", url: String(raw || "") }, "*"); } catch {}
			return;
		}
		triggerCallback();
	}

	for (const ev of ["pointerdown", "touchstart", "mousedown", "keydown"]) {
		window.addEventListener(ev, markInteracted, true);
	}
	if (window === window.top) {
		window.addEventListener("message", (e) => {
			const d = e && e.data;
			if (!d || typeof d !== "object" || !d.__liltSec) return;
			if (d.__liltSec === "interacted") {
				interacted = true;
			} else if (d.__liltSec === "jump") {
				triggerCallback();
			}
		});
	}

	const iframeSrc = Object.getOwnPropertyDescriptor(HTMLIFrameElement.prototype, "src");
	if (iframeSrc && iframeSrc.set) {
		Object.defineProperty(HTMLIFrameElement.prototype, "src", {
			configurable: true,
			enumerable: iframeSrc.enumerable,
			get: iframeSrc.get,
			set(v) {
				if (isExternalScheme(v)) {
					reportJump(v);
					return;
				}
				return iframeSrc.set.call(this, v);
			},
		});
	}

	const origSetAttr = Element.prototype.setAttribute;
	Element.prototype.setAttribute = function(name, value) {
		const k = String(name || "").toLowerCase();
		if ((k === "src" || k === "href") && isExternalScheme(value)) {
			reportJump(value);
			return;
		}
		return origSetAttr.call(this, name, value);
	};

	function scrubNode(node) {
		if (!node || (node.nodeType !== 1 && node.nodeType !== 11)) return;
		if (node.tagName === "IFRAME") {
			const src = node.getAttribute("src");
			if (isExternalScheme(src)) {
				node.removeAttribute("src");
				reportJump(src);
			}
		}
		if (typeof node.querySelectorAll === "function") {
			const frames = node.querySelectorAll("iframe[src]");
			for (const f of frames) {
				const src = f.getAttribute("src");
				if (isExternalScheme(src)) {
					f.removeAttribute("src");
					reportJump(src);
				}
			}
		}
	}
	for (const method of ["appendChild", "insertBefore", "replaceChild"]) {
		const orig = Node.prototype[method];
		if (typeof orig === "function") {
			Node.prototype[method] = function(...args) {
				if (args[0]) scrubNode(args[0]);
				return orig.apply(this, args);
			};
		}
	}
	for (const method of ["append", "prepend"]) {
		const orig = Element.prototype[method];
		if (typeof orig === "function") {
			Element.prototype[method] = function(...args) {
				for (const a of args) scrubNode(a);
				return orig.apply(this, args);
			};
		}
	}

	const origClick = HTMLAnchorElement.prototype.click;
	if (typeof origClick === "function") {
		HTMLAnchorElement.prototype.click = function() {
			const href = this.getAttribute("href") || this.href;
			if (isExternalScheme(href) || isClientJump(href)) {
				reportJump(href);
				return;
			}
			return origClick.call(this);
		};
	}
	document.addEventListener("click", (e) => {
		const a = e.target && e.target.closest ? e.target.closest("a[href]") : null;
		if (!a) return;
		const href = a.getAttribute("href") || a.href;
		if (isExternalScheme(href) || isClientJump(href)) {
			e.preventDefault();
			e.stopImmediatePropagation();
			reportJump(href);
		}
	}, true);

	const origOpen = window.open;
	if (typeof origOpen === "function") {
		window.open = function(url, ...rest) {
			if (isExternalScheme(url) || isClientJump(url)) {
				reportJump(url);
				return null;
			}
			return origOpen.call(this, url, ...rest);
		};
	}
	for (const method of ["assign", "replace"]) {
		try {
			const orig = Location.prototype[method];
			if (typeof orig === "function") {
				Location.prototype[method] = function(url) {
					if (isExternalScheme(url) || isClientJump(url)) {
						reportJump(url);
						return;
					}
					return orig.call(this, url);
				};
			}
		} catch {}
	}
})();`

var createPhoneSecurityWebView func(a *app, raw string, gen int) (ui.NativeWebView, func(), func(), error)

func (a *app) newPhoneSecurityWebView(raw string, gen int) (ui.NativeWebView, func(), func(), error) {
	if a.win == nil {
		return nil, nil, nil, errors.New("window unavailable")
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:             raw,
		BackgroundColor: "#ffffff",
		Page: mygo.PageOptions{
			Untrusted:        true,
			PreloadScript:    phoneSecurityPreloadScript,
			PreloadAllFrames: true,
		},
	})
	if err != nil {
		return nil, nil, nil, err
	}
	pg := v.Page()
	active := func() bool {
		return gen == a.login.gen && a.login.open && a.login.phoneMode && a.login.securityView == v
	}
	var detachExternal func()
	ensureExternalBlocker := func() {
		if detachExternal != nil {
			return
		}
		detachExternal = attachPhoneSecurityExternalSchemeBlocker(pg, func(rawURL string) {
			if active() && isPhoneSecurityClientJumpURL(rawURL) && !a.login.securityLoading {
				a.autoRetryPhoneCodeFromSecurity(gen)
			}
		})
	}
	ensureExternalBlocker()
	pg.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if active() && isPhoneSecurityClientJumpURL(req.URL) && !a.login.securityLoading {
			a.autoRetryPhoneCodeFromSecurity(gen)
		}
		return nil
	})
	offWill := pg.OnWillNavigate(func(e *mygo.NavigateEvent) {
		ensureExternalBlocker()
		if isPhoneSecurityClientJumpURL(e.URL) {
			e.PreventDefault()
			if active() && (e.URL == phoneSecurityCallbackURL || !a.login.securityLoading) {
				a.autoRetryPhoneCodeFromSecurity(gen)
			}
			return
		}
		if !validPhoneSecurityURL(e.URL) {
			e.PreventDefault()
			return
		}
		if active() {
			a.login.securityLoading = true
			a.login.securityErr = ""
			a.login.securityHost = securityDisplayHost(e.URL)
			a.refreshView()
		}
	})
	offNav := pg.OnDidNavigate(func(string) {
		ensureExternalBlocker()
	})
	offDOM := pg.OnDOMReady(func() {
		ensureExternalBlocker()
		if active() {
			a.login.securityLoading = false
			a.login.securityErr = ""
			a.refreshView()
		}
	})
	offFinish := pg.OnDidFinishLoad(func() {
		ensureExternalBlocker()
		if active() {
			a.login.securityLoading = false
			a.login.securityErr = ""
			a.refreshView()
		}
	})
	offFail := pg.OnDidFailLoad(func(loadErr *mygo.LoadError) {
		if !active() || ignoreSecurityLoadError(loadErr) {
			return
		}
		a.login.securityLoading = false
		a.login.securityErr = "安全验证页面加载失败，请检查网络后重试"
		a.refreshView()
	})
	offGone := pg.OnRenderProcessGone(func(string) {
		if !active() {
			return
		}
		a.login.securityLoading = false
		a.login.securityErr = "安全验证页面意外中断，请点击刷新重试"
		a.refreshView()
	})
	reload := func() {
		if pg.URL() == "" {
			_ = pg.LoadURL(raw)
			return
		}
		pg.Reload()
	}
	cleanup := func() {
		pg.SetWindowOpenHandler(nil)
		if detachExternal != nil {
			detachExternal()
			detachExternal = nil
		}
		offWill()
		offNav()
		offDOM()
		offFinish()
		offFail()
		offGone()
		v.Destroy()
	}
	return v, reload, cleanup, nil
}

// Restoration tests isolate local credentials and remote validation.
var restoreLoginSession = qqmusic.RestoreSession
var readLocalLoginAccount = qqmusic.LocalAccount
var readLoginAccount = qqmusic.Account

// boot signs in with the session in the keychain, if any, then loads the
// home page for whoever is listening.
func (a *app) boot() {
	a.homeLoading = true
	a.accountRestore.boot = true
	a.refreshView()
	a.startAccountRestore(true)
}

// Retries re-read credentials only if storage failed before a session reached memory.
func (a *app) startAccountRestore(boot bool) {
	if a.accountRestore.loading {
		return
	}
	a.accountRestore.gen++
	a.accountRestore.loading = true
	a.accountRestore.boot = boot
	gen := a.accountRestore.gen
	reload := boot || a.accountRestore.reload
	var cache *player.Cache
	if a.pl != nil {
		cache = a.pl.Cache
	}
	go func() {
		var prof *qqmusic.Profile
		var err error
		saved := true
		if reload {
			saved, err = restoreLoginSession()
		}
		if err != nil || !saved {
			a.post(func() {
				if !a.acceptAccountRestore(gen, nil, err) {
					return
				}
				if err != nil && qqmusic.SessionNeedsLogin(err) && a.homeAccount != nil {
					a.discardHomePreview()
					return
				}
				if boot || err == nil {
					a.signedIn(a.profile)
					a.setAccountRestoreError(err)
				} else {
					a.settleHome()
				}
			})
			return
		}
		local := readLocalLoginAccount()
		if local != nil && local.UserID <= 0 {
			local = nil
		}
		uid := int64(0)
		if local != nil {
			uid = local.UserID
		}
		catalog, feed := readHomeSnapshot(cache, uid)
		a.post(func() {
			if gen != a.accountRestore.gen || !a.accountRestore.loading {
				return
			}
			a.previewHome(local, catalog, feed)
		})
		prof, err = readLoginAccount()
		if prof != nil && prof.UserID <= 0 {
			prof = nil
		}
		a.post(func() {
			if !a.acceptAccountRestore(gen, prof, err) {
				return
			}
			if boot && err != nil {
				// Failed validation can keep a preview without going through signedIn.
				a.restoreSession()
			}
			if err != nil && qqmusic.SessionNeedsLogin(err) {
				a.discardHomePreview()
				a.setAccountRestoreError(err)
				return
			}
			if err == nil || boot && a.homeAccount == nil && a.profile == nil {
				a.signedIn(a.profile)
				a.setAccountRestoreError(err)
			} else {
				a.setAccountRestoreError(err)
				a.settleHome()
			}
		})
	}()
}

// acceptAccountRestore applies only the active request; failure keeps the session available to retry.
func (a *app) acceptAccountRestore(gen int, prof *qqmusic.Profile, err error) bool {
	if gen != a.accountRestore.gen || !a.accountRestore.loading {
		return false
	}
	a.accountRestore.loading = false
	a.accountRestore.boot = false
	a.setAccountRestoreError(err)
	if err == nil {
		a.profile = prof
	}
	return true
}

func (a *app) setAccountRestoreError(err error) {
	r := &a.accountRestore
	r.failed = err != nil
	r.reload = qqmusic.SessionNeedsReload(err)
	r.rescan = qqmusic.SessionNeedsLogin(err)
	r.err = ""
	if err != nil {
		r.err = qqmusic.SessionErrorMessage(err)
	}
}

// signedIn shows what is personal to prof, or to nobody.
func (a *app) signedIn(prof *qqmusic.Profile) {
	if prof != nil && prof.UserID <= 0 {
		prof = nil
	}
	sameVerified := prof != nil && a.profileVerified && a.homeAccount != nil && a.homeAccount.UserID == prof.UserID
	samePreview := prof != nil && !a.profileVerified && a.homeAccount != nil && a.homeAccount.UserID == prof.UserID
	a.accountRestore = accountRestoreState{gen: a.accountRestore.gen + 1}
	if sameVerified {
		a.refreshRecent()
		a.profile, a.homeAccount, a.profileVerified = prof, prof, true
		a.restoreSession()
		if a.pl != nil && a.pl.Err() == qqmusic.ErrLoginRequired.Error() {
			a.pl.ClearErr()
		}
		if a.liked == nil {
			a.loadLiked(prof.UserID)
		}
		if a.mine == nil && a.saved == nil {
			a.loadMine(prof.UserID)
		}
		if a.membership.userID != prof.UserID || (!a.membership.loaded && !a.membership.loading) {
			a.ensureMembership()
		}
		if a.homeCache.hydrated {
			a.refreshHomeNeeds()
		} else {
			a.loadHome()
		}
		return
	}
	a.profile = prof
	a.profileVerified = prof != nil
	a.homeAccount = prof
	a.selectRecentAccount()
	a.refreshRecent()
	if !samePreview {
		a.resetPlayHistory()
	}
	if prof != nil {
		a.notePlayHistory()
	}
	// Playback picks up where it was left, once the session that lets
	// the listener play their songs is back.
	a.restoreSession()
	if prof != nil && a.pl != nil && a.pl.Err() == qqmusic.ErrLoginRequired.Error() {
		a.pl.ClearErr()
	}
	a.mine, a.saved, a.liked = nil, nil, nil
	a.likeGen = nil
	a.resetCommentsForAccountChange()
	a.playlistFavs = nil
	a.closePlaylistEditor()
	a.likedAlbums = nil
	a.likedScroll = likedScrollState{}
	// What the listener may play, and follows, changed: load the pages
	// again.
	a.resetPlaylistCacheState()
	a.artists, a.albums, a.users = map[int64]*artistData{}, map[int64]*albumData{}, map[int64]*userData{}
	a.purchasedEpoch++
	a.purchased = [2]*purchasedData{}
	a.purchasedScroll = [2]listScrollState{}
	a.searches = map[route]*searchData{}
	a.square = squareState{gen: a.square.gen + 1}
	a.fmScenes, a.fmLoading, a.fmSheetOpen = nil, false, false
	a.pendingRadio = nil
	if samePreview {
		if a.route.page != pageHome && a.route.page != pageDaily {
			a.load(a.route)
		}
		if a.homeCache.hydrated {
			a.refreshHomeNeeds()
		} else {
			a.loadHome()
		}
	} else {
		a.recPlaylists = nil
		a.daily = nil
		a.homeCache = homeCacheState{}
		a.clearSongShelves()
		a.pageLRU = visitedPageLRU{}
		a.loadHome()
		if a.route.page != pageHome && a.route.page != pageDaily {
			a.load(a.route)
		}
	}
	if prof == nil {
		a.resetMembership(0)
		return
	}
	a.resetMembership(prof.UserID)
	a.loadLiked(prof.UserID)
	a.loadMine(prof.UserID)
	a.loadMembership()
}

func (a *app) openLogin() {
	a.openLoginChannel(false)
}

func (a *app) openLoginChannel(wechat bool) {
	a.closePhoneSecurity()
	a.login.phoneMode = false
	if a.accountRestore.loading && a.accountRestore.boot {
		// Choosing a fresh login must still finish startup if the QR is later dismissed.
		a.signedIn(nil)
	}
	a.accountRestore.gen++
	a.accountRestore.loading = false
	a.accountRestore.boot = false
	qqmusic.CancelQR(a.login.key)
	a.login = loginState{open: true, gen: a.login.gen + 1, wechat: wechat}
	a.refreshView()
	gen := a.login.gen
	begin := beginLoginQR
	if wechat {
		begin = beginWechatLoginQR
	}
	go func() {
		key, err := begin()
		var code *ui.Bitmap
		if err == nil {
			var png []byte
			png, err = qqmusic.QRImage(key)
			if err == nil {
				code, err = ui.DecodeBitmap(png)
				if err != nil {
					err = &qqmusic.LoginError{Step: "qr-image", Err: err}
				}
			}
		}
		a.post(func() {
			if a.acceptLoginQR(gen, key, code, err) {
				a.pollLogin(gen, key)
			}
		})
	}()
}

func (a *app) openPhoneLogin() {
	a.closePhoneSecurity()
	if a.login.key != "" {
		qqmusic.CancelQR(a.login.key)
	}
	prevPhone := a.login.phone
	prevSent := a.login.smsSent
	prevSentPhone := a.login.smsSentPhone
	prevCooldown := a.login.smsCooldown
	prevCooldownGen := a.login.smsCooldownGen
	a.login = loginState{
		open:           true,
		gen:            a.login.gen + 1,
		phoneMode:      true,
		phone:          prevPhone,
		smsSent:        prevSent,
		smsSentPhone:   prevSentPhone,
		smsCooldown:    prevCooldown,
		smsCooldownGen: prevCooldownGen,
	}
	a.refreshView()
}

func (a *app) closePhoneSecurity() {
	if a.login.securityCleanup != nil {
		cleanup := a.login.securityCleanup
		a.login.securityCleanup = nil
		cleanup()
	}
	a.login.securityView = nil
	a.login.securityReload = nil
	a.login.securityURL = ""
	a.login.securityHost = ""
	a.login.securityLoading = false
	a.login.securityErr = ""
	a.login.securityHint = ""
}

func (a *app) reloadPhoneSecurity() {
	l := &a.login
	if l.securityView == nil {
		return
	}
	l.securityLoading = true
	l.securityErr = ""
	l.securityHint = ""
	if l.securityReload != nil {
		l.securityReload()
	}
	a.refreshView()
}

func (a *app) requestPhoneCode() {
	a.requestPhoneCodeWithContext(false, false)
}

func (a *app) retryPhoneCodeFromSecurity() {
	a.requestPhoneCodeWithContext(true, false)
}

func (a *app) autoRetryPhoneCodeFromSecurity(gen int) {
	l := &a.login
	if gen != l.gen || !l.open || !l.phoneMode || l.securityView == nil || l.smsSending || l.smsLoggingIn {
		return
	}
	a.requestPhoneCodeWithContext(true, true)
}

func (a *app) requestPhoneCodeWithContext(fromSecurity, auto bool) {
	l := &a.login
	phone := normalizeChinaPhone(l.phone)
	if !validChinaPhone(phone) {
		l.smsErr = "请输入 11 位中国大陆手机号"
		a.refreshView()
		return
	}
	if l.smsSending || l.smsLoggingIn {
		return
	}
	if !fromSecurity && l.smsCooldown > 0 {
		return
	}
	l.smsSending = true
	l.smsErr = ""
	if !auto {
		l.securityHint = ""
	}
	gen := l.gen
	a.refreshView()
	go func() {
		err := sendPhoneAuthCode(phone)
		a.post(func() {
			a.acceptPhoneCodeResult(gen, phone, fromSecurity, auto, err)
		})
	}()
}

// acceptPhoneCodeResult applies an SMS request outcome on the main thread.
func (a *app) acceptPhoneCodeResult(gen int, phone string, fromSecurity, auto bool, err error) bool {
	l := &a.login
	if gen != l.gen || !l.open || !l.phoneMode {
		return false
	}
	l.smsSending = false
	var challenge *qqmusic.SecurityChallengeError
	if errors.As(err, &challenge) {
		if fromSecurity && l.securityView != nil {
			if !auto {
				if challenge.URL != "" && challenge.URL != l.securityURL {
					a.openPhoneSecurity(challenge.URL)
				}
				l.securityHint = "验证尚未完成，请先在上方完成人机验证后再试"
			}
			return true
		}
		a.openPhoneSecurity(challenge.URL)
		return true
	}
	if err != nil {
		if fromSecurity {
			a.closePhoneSecurity()
		}
		l.smsErr = qqmusic.LoginErrorMessage(err)
		return true
	}
	a.closePhoneSecurity()
	l.smsSent = true
	l.smsSentPhone = phone
	l.smsErr = ""
	l.smsCooldown = 60
	l.smsCooldownGen++
	l.smsFocusCodeGen++
	return true
}

func (a *app) submitPhoneLogin() {
	l := &a.login
	if l.smsLoggingIn || l.smsSending {
		return
	}
	phone := normalizeChinaPhone(l.phone)
	if !validChinaPhone(phone) {
		l.smsErr = "请输入 11 位中国大陆手机号"
		a.refreshView()
		return
	}
	code := strings.TrimSpace(l.smsCode)
	if len(code) < 4 {
		l.smsErr = "请输入短信验证码"
		a.refreshView()
		return
	}
	l.smsLoggingIn = true
	l.smsErr = ""
	gen := l.gen
	a.refreshView()
	go func() {
		prof, err := loginPhone(phone, code)
		a.post(func() {
			a.acceptPhoneLoginResult(gen, prof, err)
		})
	}()
}

// acceptPhoneLoginResult applies a phone login response on the main thread.
func (a *app) acceptPhoneLoginResult(gen int, prof *qqmusic.Profile, err error) bool {
	l := &a.login
	if gen != l.gen || !l.open || !l.phoneMode {
		return false
	}
	l.smsLoggingIn = false
	if err != nil {
		l.smsErr = qqmusic.LoginErrorMessage(err)
		return true
	}
	if prof == nil {
		l.smsErr = "未能获取 QQ 音乐账号，请重试"
		return true
	}
	a.closePhoneSecurity()
	l.finished = true
	l.scanner = prof.Nickname
	l.avatar = prof.AvatarURL
	a.signedIn(prof)
	a.closeLoginSoon(gen)
	return true
}

func (a *app) openPhoneSecurity(raw string) {
	if !validPhoneSecurityURL(raw) {
		a.login.smsErr = "安全验证链接无效，请稍后重试"
		a.refreshView()
		return
	}
	a.closePhoneSecurity()
	creator := createPhoneSecurityWebView
	if creator == nil {
		creator = (*app).newPhoneSecurityWebView
	}
	v, reload, cleanup, err := creator(a, raw, a.login.gen)
	if err != nil || v == nil {
		a.login.smsErr = "无法打开安全验证页面，请稍后重试"
		a.refreshView()
		return
	}
	a.login.securityURL = raw
	a.login.securityHost = securityDisplayHost(raw)
	a.login.securityLoading = true
	a.login.securityErr = ""
	a.login.securityHint = ""
	a.login.securityView = v
	a.login.securityReload = reload
	a.login.securityCleanup = cleanup
	a.refreshView()
}

func validPhoneSecurityURL(raw string) bool {
	return qqmusic.ValidSecurityURL(raw)
}

// isPhoneSecurityClientJumpURL reports whether raw is an attempt by QQ's H5
// verification page to wake or jump to the official QQ Music client (or our
// preload script's sentinel callback after blocking such a jump).
func isPhoneSecurityClientJumpURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if raw == phoneSecurityCallbackURL {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "qqmusic", "tme", "qm", "mqq", "mqqapi", "wtloginmqq", "jsbridge", "weixin", "intent":
		return true
	case "http", "https":
		h := strings.ToLower(u.Hostname())
		p := strings.ToLower(u.Path)
		if (h == "y.qq.com" || strings.HasSuffix(h, ".y.qq.com")) &&
			(strings.Contains(p, "/download") || strings.Contains(p, "/openapp") || strings.Contains(p, "/apg")) {
			return true
		}
	}
	return false
}

func normalizeChinaPhone(raw string) string {
	return qqmusic.NormalizePhone(raw)
}

func validChinaPhone(raw string) bool {
	p := normalizeChinaPhone(raw)
	return len(p) == 11 && p[0] == '1'
}

func maskChinaPhone(raw string) string {
	p := normalizeChinaPhone(raw)
	if len(p) != 11 {
		return raw
	}
	return p[:3] + " **** " + p[7:]
}

func securityDisplayHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return "QQ 音乐官方安全验证"
	}
	return strings.ToLower(u.Hostname())
}

func ignoreSecurityLoadError(err *mygo.LoadError) bool {
	if err == nil {
		return true
	}
	if err.Code == -999 || err.Code == -3 {
		return true
	}
	desc := strings.ToLower(err.Description)
	if strings.Contains(desc, "cancel") || strings.Contains(desc, "abort") {
		return true
	}
	if err.URL != "" && !validPhoneSecurityURL(err.URL) {
		return true
	}
	return false
}

// acceptLoginQR applies a worker result on the main thread before polling starts.
func (a *app) acceptLoginQR(gen int, key string, code *ui.Bitmap, err error) bool {
	if gen != a.login.gen || !a.login.open {
		qqmusic.CancelQR(key)
		return false
	}
	if err != nil {
		a.login.err = qqmusic.LoginErrorMessage(err)
		return false
	}
	a.login.key, a.login.code, a.login.status, a.login.err = key, code, qqmusic.QRWaiting, ""
	return true
}

// pollLogin asks every two seconds whether the code was scanned, until the
// login ends or the dialog closes.
func (a *app) pollLogin(gen int, key string) {
	go func() {
		for {
			time.Sleep(2 * time.Second)
			code, msg, name, avatar, err := qqmusic.QRCheck(key)
			var prof *qqmusic.Profile
			if code == qqmusic.QRConfirmed {
				prof, err = qqmusic.Account()
				if err == nil {
					err = qqmusic.SaveSession()
				}
			}
			done := make(chan bool, 1)
			a.post(func() {
				l := &a.login
				if gen != l.gen || !l.open {
					done <- true
					return
				}
				switch {
				case err != nil:
					l.err = qqmusic.LoginErrorMessage(err)
				case code == qqmusic.QRConfirmed:
					if prof == nil {
						l.err = "未能获取 QQ 音乐账号，请刷新二维码"
						break
					}
					l.status, l.finished = code, true
					a.signedIn(prof)
					a.closeLoginSoon(gen)
				case code == qqmusic.QRExpired || code == qqmusic.QRWaiting || code == qqmusic.QRScanned:
					l.status = code
					if name != "" {
						l.scanner, l.avatar = name, avatar
					}
				default:
					l.err = msg
					if l.err == "" {
						l.err = "登录失败，请稍后再试"
					}
				}
				done <- l.status == qqmusic.QRExpired || l.finished || l.err != ""
			})
			if <-done {
				return
			}
		}
	}()
}

// closeLoginSoon closes the dialog a moment after it showed the welcome.
func (a *app) closeLoginSoon(gen int) {
	go func() {
		time.Sleep(1200 * time.Millisecond)
		a.post(func() {
			if gen == a.login.gen {
				a.login.open = false
			}
		})
	}()
}

func (a *app) signOutDialog() {
	open := a.viewToggle(&a.signOutOpen)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		p := a.pal
		backdrop.Style(style.Background(radixInk.Alpha(0.35)))
		styleDialogPanel(panel.Key("sign-out"), p, 22)
		if a.mobile {
			a.mobileDialogBack(panel, func() { open.Set(false) })
		}
		panel.Style(style.Width(300), style.Padding(26, 20, 20, 20), style.Align(style.Center))
		ui.Text("退出当前账号？").Style(style.FontSize(18), style.FontWeight(700))
		ui.Row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			pillButton(nil, "取消", radixSage(p.dark, 3), p.text).
				Style(style.Width(0), style.Grow(1), style.Height(38), style.Justify(style.Center)).
				AutoFocus().OnClick(func() { open.Set(false) })
			pillButton(nil, "确认退出", radixRed(p.dark, 3), radixRed(p.dark, 11)).
				Style(style.Width(0), style.Grow(1), style.Height(38), style.Justify(style.Center),
					style.Hover(style.Background(radixRed(p.dark, 4)))).
				OnClick(a.action(a.signOut))
		})
	})
}

var logout = qqmusic.Logout

func (a *app) signOut() {
	a.closePhoneSecurity()
	a.signOutOpen = false
	if a.login.key != "" {
		qqmusic.CancelQR(a.login.key)
		a.login.key = ""
	}
	a.login.gen++
	logout()
	a.signedIn(nil)
}

// loginDialog shows QQ QR, WeChat QR, or SMS phone login with an integrated
// official security verification step when QQ requests a human check.
func (a *app) loginDialog() {
	p := a.pal
	l := &a.login
	open := a.viewToggle(&l.open)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(radixInk.Alpha(0.38)))
		if a.mobile {
			backdrop.Style(style.Padding(16))
			a.mobileDialogBack(panel, func() {
				if l.securityView != nil {
					a.closePhoneSecurity()
					a.refreshView()
					return
				}
				open.Set(false)
			})
		}
		stage := func() loginStage {
			a.viewRevision()
			if !l.phoneMode {
				return loginStageQR
			}
			if l.finished {
				return loginStagePhoneSuccess
			}
			if l.securityView != nil {
				return loginStageSecurity
			}
			return loginStagePhone
		}
		panel.Key("login").Style(
			style.Dynamic(func() style.Attr {
				if stage() == loginStageSecurity {
					if a.mobile {
						return style.Of(style.Width(style.Fill), style.MaxWidth(420), style.Padding(16, 16, 18, 16), style.Gap(12), style.Align(style.Stretch))
					}
					return style.Of(style.Width(440), style.Padding(16, 20, 20, 20), style.Gap(12), style.Align(style.Stretch))
				}
				if a.mobile {
					return style.Of(style.Width(style.Fill), style.MaxWidth(360), style.Padding(26, 22, 24, 22), style.Gap(6), style.Align(style.Center))
				}
				return style.Of(style.Width(360), style.Padding(28, 28, 26, 28), style.Gap(6), style.Align(style.Center))
			}),
			style.Radius(22), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: radixInk.Alpha(0.4)}),
			style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)),
			ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true}),
		)
		ui.Show(func() bool {
			st := stage()
			return st != loginStageSecurity && !l.finished
		}, func() {
			iconButton(iconX, 14, p.muted, "关闭").Tooltip("关闭").Style(
				style.Position(style.Absolute), style.Top(12), style.Right(12), style.Width(30), style.Height(30),
			).OnClick(func() { open.Set(false) })
		})
		ui.DynamicOn(stage, func(st loginStage) {
			switch st {
			case loginStagePhone:
				a.phoneLoginForm(p)
			case loginStageSecurity:
				a.phoneSecurityStage(p, open)
			case loginStagePhoneSuccess:
				a.phoneLoginSuccess(p)
			default:
				a.qrLoginStage(p)
			}
		})
	})

	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.closePhoneSecurity()
			l.gen++
			l.smsSending = false
			l.smsLoggingIn = false
			l.smsErr = ""
			l.smsCode = ""
			if l.key != "" {
				qqmusic.CancelQR(l.key)
				l.key = ""
			}
		}
	})
}

func (a *app) loginChannelSegments() {
	l := &a.login
	kind := 0
	if l.phoneMode {
		kind = 2
	} else if l.wechat {
		kind = 1
	}
	ui.Box().Style(style.Margin(4, 0, 2, 0)).Children(func() {
		a.segments(segmentLoginChannel, &kind, func() {
			if kind == 2 {
				a.openPhoneLogin()
			} else {
				a.openLoginChannel(kind == 1)
			}
		}, "QQ", "微信", "手机号")
	})
}

func (a *app) qrLoginStage(p palette) {
	l := &a.login
	ui.Dynamic(func() {
		a.viewRevision()
		channel := "QQ"
		if l.wechat {
			channel = "微信"
		}
		title, sub := "扫码登录", "打开"+channel+"，扫一扫登录"
		switch {
		case l.finished:
			title, sub = "登录成功", "欢迎回来，"+a.profileName()
		case l.err != "":
			title, sub = "登录失败", l.err
		case l.status == qqmusic.QRScanned:
			title, sub = "扫描成功", "请在手机上确认登录"
		case l.status == qqmusic.QRExpired:
			sub = "二维码已失效"
		}
		ui.Text(title).Style(style.FontSize(20), style.FontWeight(700))
		if !l.finished {
			a.loginChannelSegments()
		}
		ui.Text(sub).Style(style.Width(style.Fill), style.MaxLines(3), style.FontSize(13), style.TextColor(p.muted), style.TextAlign(style.Center), style.Margin(0, 0, 14, 0))
		ui.Box().Style(style.Width(212), style.Height(212), style.Radius(16), style.Background(radixPaper), style.BorderWidth(1), style.BorderColor(p.hairline)).Children(func() {
			if l.code != nil {
				code := l.code
				opacity := float32(1)
				if l.status == qqmusic.QRScanned || l.status == qqmusic.QRExpired || l.finished || l.err != "" {
					opacity = 0.12
				}
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Opacity(opacity)).
					Children(func() { ui.Image(code).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill)) })
			} else if l.err == "" {
				// On white whatever the appearance, as the code is.
				s := shimmer{base: radixBlack(3), sheen: radixBlack(1)}.in()
				qrSkeleton(s, 14).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
			}
			ui.Column().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
				switch {
				case l.status == qqmusic.QRExpired || l.err != "":
					pillButton(iconRepeat, "刷新二维码", p.accent, p.onAccent).OnClick(a.action(func() {
						a.openLoginChannel(l.wechat)
					}))
				case l.finished || l.status == qqmusic.QRScanned:
					if l.avatar != "" {
						pic := ui.Box().Style(style.Width(72), style.Height(72), style.Radius(36), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 16, Spread: -4, Color: radixInk.Alpha(0.3)}))
						pic.Children(func() { a.coverFill(l.avatar, 160, 36) })
					}
					if l.scanner != "" {
						ui.Text(l.scanner).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(radixSage(false, 12)))
					}
				}
			})
		})
	})
}

func loginInputSurface(p palette) style.Attr {
	restBg, hoverBg, focusBg := radixSage(false, 2), radixSage(false, 3), radixPaper
	restBorder, hoverBorder := radixSage(false, 6), radixSage(false, 7)
	focusRing := p.accent.Alpha(0.14)
	if p.dark {
		restBg, hoverBg, focusBg = radixSage(true, 2), radixSage(true, 3), radixSage(true, 2)
		restBorder, hoverBorder = radixSage(true, 6), radixSage(true, 7)
		focusRing = p.accent.Alpha(0.18)
	}
	return style.Of(
		style.Width(style.Fill), style.Height(44), style.Radius(12), style.Align(style.Center),
		style.Background(restBg), style.BorderWidth(1), style.BorderColor(restBorder),
		style.Hover(style.Background(hoverBg), style.BorderColor(hoverBorder)),
		style.FocusWithin(style.Background(focusBg), style.BorderColor(p.accent.Alpha(0.65)),
			style.Shadow(style.BoxShadow{Spread: 2, Color: focusRing})),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Colors: true, Shadow: true}),
	)
}

func (a *app) phoneLoginForm(p palette) {
	c := ui.Current()
	l := &a.login
	phoneSig := ui.NewSignal(l.phone)
	codeSig := ui.NewSignal(l.smsCode)
	cooldownSig := ui.NewSignal(l.smsCooldown)
	errSig := ui.NewSignal(l.smsErr)

	var cancelTimer func()
	stopTimer := func() {
		if cancelTimer != nil {
			cancelTimer()
			cancelTimer = nil
		}
	}
	var scheduleTick func()
	scheduleTick = func() {
		stopTimer()
		if l.smsCooldown <= 0 {
			cooldownSig.Set(0)
			return
		}
		cooldownSig.Set(l.smsCooldown)
		cancelTimer = c.After(time.Second, func() {
			cancelTimer = nil
			if l.smsCooldown > 0 {
				l.smsCooldown--
			}
			cooldownSig.Set(l.smsCooldown)
			if l.smsCooldown > 0 {
				scheduleTick()
			}
		})
	}
	if l.smsCooldown > 0 {
		scheduleTick()
	}
	ui.OnCleanup(stopTimer)

	var phoneInput *ui.TextInputElement
	var codeInput *ui.TextInputElement

	ui.Watch(func() int {
		a.viewRevision()
		return l.smsCooldownGen
	}, func(next, prev int) {
		if next != prev {
			scheduleTick()
		}
	})
	ui.Watch(func() string {
		a.viewRevision()
		return l.smsErr
	}, func(next, _ string) {
		errSig.Set(next)
	})
	ui.Watch(func() int {
		a.viewRevision()
		return l.smsFocusCodeGen
	}, func(next, prev int) {
		if next != prev && codeInput != nil && codeInput.Valid() {
			codeInput.Focus()
		}
	})

	sending := func() bool { a.viewRevision(); return l.smsSending }
	loggingIn := func() bool { a.viewRevision(); return l.smsLoggingIn }
	busy := func() bool { return sending() || loggingIn() }
	phoneValid := func() bool { return validChinaPhone(phoneSig.Get()) }
	canSend := func() bool { return phoneValid() && !busy() && cooldownSig.Get() <= 0 }
	canSubmit := func() bool { return phoneValid() && len(strings.TrimSpace(codeSig.Get())) >= 4 && !busy() }

	ui.Text("手机号登录").Style(style.FontSize(20), style.FontWeight(700))
	a.loginChannelSegments()
	ui.Text(func() string {
		a.viewRevision()
		if l.smsSent && l.smsSentPhone != "" {
			return "验证码已发送至 " + maskChinaPhone(l.smsSentPhone)
		}
		return "使用短信验证码登录 QQ 音乐"
	}).Style(
		style.Width(style.Fill), style.MaxLines(2), style.FontSize(13),
		style.TextColor(func() style.Color {
			a.viewRevision()
			if l.smsSent && l.smsSentPhone != "" {
				return radixGreen(p.dark, 11)
			}
			return p.muted
		}),
		style.TextAlign(style.Center), style.Margin(0, 0, 14, 0),
	)

	ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		// Phone number field with +86 prefix and quick-clear button.
		ui.Row().Key("phone-field").Style(loginInputSurface(p), style.Padding(0, 6, 0, 14), style.Gap(10)).Children(func() {
			ui.Text("+86").Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.NoShrink(true))
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(p.hairline), style.NoShrink(true))
			phoneInput = ui.TextInputBase(phoneSig).
				Placeholder("请输入手机号").
				Keyboard(ui.KeyboardPhone).
				ReturnKey(ui.ReturnNext).
				Autofill(ui.AutofillPhone).
				MaxLength(16).
				ReadOnly(busy).
				OnChange(func() {
					v := phoneSig.Peek()
					l.phone = v
					if errSig.Peek() != "" {
						l.smsErr = ""
						errSig.Set("")
					}
					if l.smsSent && normalizeChinaPhone(v) != l.smsSentPhone {
						l.smsSent = false
						l.smsSentPhone = ""
					}
				}).
				OnSubmit(func() {
					if canSend() && !l.smsSent {
						a.requestPhoneCode()
						return
					}
					if codeInput != nil && codeInput.Valid() {
						codeInput.Focus()
					}
				})
			phoneInput.Key("phone-input").Label("手机号码").FocusRing(false).Style(
				style.Grow(1), style.MinWidth(0), style.Height(42), style.FontSize(14), style.TextColor(p.text),
			)
			if strings.TrimSpace(l.phone) == "" {
				phoneInput.AutoFocus()
			}
			ui.Show(func() bool { return phoneSig.Get() != "" && !busy() }, func() {
				iconButton(iconX, 12, p.muted, "清除手机号").Style(style.Width(28), style.Height(28), style.NoShrink(true)).OnClick(func() {
					phoneSig.Set("")
					l.phone = ""
					l.smsSent = false
					l.smsSentPhone = ""
					l.smsErr = ""
					errSig.Set("")
					if phoneInput != nil && phoneInput.Valid() {
						phoneInput.Focus()
					}
				})
			})
		})

		// SMS code field with integrated trailing send/countdown control.
		ui.Row().Key("sms-field").Style(loginInputSurface(p), style.Padding(0, 6, 0, 14), style.Gap(8)).Children(func() {
			codeInput = ui.TextInputBase(codeSig).
				Placeholder("短信验证码").
				Keyboard(ui.KeyboardNumber).
				ReturnKey(ui.ReturnDone).
				Autofill(ui.AutofillOneTimeCode).
				MaxLength(8).
				ReadOnly(busy).
				OnChange(func() {
					l.smsCode = codeSig.Peek()
					if errSig.Peek() != "" {
						l.smsErr = ""
						errSig.Set("")
					}
				}).
				OnSubmit(a.action(a.submitPhoneLogin))
			codeInput.Key("sms-input").Label("短信验证码").FocusRing(false).Style(
				style.Grow(1), style.MinWidth(0), style.Height(42), style.FontSize(14), style.TextColor(p.text),
			)
			if l.smsSent && strings.TrimSpace(l.smsCode) == "" {
				codeInput.AutoFocus()
			}
			ui.Box().Style(style.Width(1), style.Height(18), style.Background(p.hairline), style.NoShrink(true))
			sendLabel := func() string {
				if sending() {
					return "发送中"
				}
				if sec := cooldownSig.Get(); sec > 0 {
					return fmt.Sprintf("%ds 后重发", sec)
				}
				a.viewRevision()
				if l.smsSent {
					return "重新获取"
				}
				return "获取验证码"
			}
			sendBtn := ui.ButtonBase().Key("send-sms").Label(sendLabel).Disabled(func() bool { return !canSend() }).
				Style(
					style.Height(32), style.Padding(0, 10), style.Radius(8), style.Gap(6),
					style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Background(style.Transparent),
					style.Dynamic(func() style.Attr {
						if !canSend() {
							return style.Of(style.TextColor(p.faint), style.Opacity(0.65))
						}
						return style.Of(
							style.TextColor(radixGreen(p.dark, 11)),
							style.Hover(style.Background(radixGreen(p.dark, 3))),
							style.Pressed(style.Background(radixGreen(p.dark, 4)), style.Scale(0.97)),
						)
					}),
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
				).
				OnClick(a.action(a.requestPhoneCode))
			sendBtn.Children(func() {
				ui.Show(sending, func() {
					ui.Spinner().Style(style.Width(13), style.Height(13), style.TextColor(p.muted))
				})
				ui.Text(sendLabel).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
			})
		})

		// Inline error banner, visible only when there is an active error.
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			loginAlertBanner(p, false, errSig.Get)
		})

		// Primary login CTA button.
		submitLabel := func() string {
			if loggingIn() {
				return "正在登录…"
			}
			return "登录"
		}
		submitBtn := ui.ButtonBase().Key("phone-submit").Label(submitLabel).Disabled(func() bool { return !canSubmit() }).
			Style(
				style.Width(style.Fill), style.Height(42), style.Margin(4, 0, 0, 0), style.Radius(12), style.Gap(8),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(p.accent), style.TextColor(p.onAccent),
				style.Hover(style.Background(radixGreen(p.dark, 10))),
				style.Pressed(style.Scale(0.985)),
				style.Disabled(style.Opacity(0.45)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).
			OnClick(a.action(a.submitPhoneLogin))
		submitBtn.Children(func() {
			ui.Show(loggingIn, func() {
				ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(p.onAccent))
			})
			ui.Text(submitLabel).Style(style.FontSize(14.5), style.FontWeight(600), style.SingleLine(true))
		})
	})
}

func (a *app) phoneSecurityStage(p palette, open *ui.Signal[bool]) {
	l := &a.login
	loading := func() bool { a.viewRevision(); return l.securityLoading }
	loadErr := func() string { a.viewRevision(); return l.securityErr }
	hint := func() string { a.viewRevision(); return l.securityHint }
	sending := func() bool { a.viewRevision(); return l.smsSending }
	host := func() string {
		a.viewRevision()
		if l.securityHost != "" {
			return l.securityHost
		}
		return "QQ 音乐官方安全验证"
	}

	// Navigation header: balanced 62px left/right slots keep the title optically centered.
	ui.Row().Key("security-header").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Width(62), style.Align(style.Center), style.Justify(style.Start), style.NoShrink(true)).Children(func() {
			iconButton(iconBack, 16, p.text, "返回").Tooltip("返回手机号登录").
				Style(style.Width(32), style.Height(32), style.NoShrink(true)).
				OnClick(a.action(a.closePhoneSecurity))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(2)).Children(func() {
			ui.Text("安全验证").Style(style.FontSize(15), style.FontWeight(700), style.TextColor(p.text), style.SingleLine(true))
			ui.Row().Style(style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
				ui.Icon(iconShield).Style(style.Width(12), style.Height(12), style.TextColor(radixGreen(p.dark, 11)), style.NoShrink(true))
				ui.Text(host).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
		ui.Row().Style(style.Width(62), style.Align(style.Center), style.Justify(style.End), style.Gap(2), style.NoShrink(true)).Children(func() {
			iconButton(iconReload, 14, p.muted, "刷新验证页面").Tooltip("刷新验证页面").
				Style(style.Width(30), style.Height(30)).
				OnClick(a.reloadPhoneSecurity)
			iconButton(iconX, 14, p.muted, "关闭").Tooltip("关闭").
				Style(style.Width(30), style.Height(30)).
				OnClick(func() { open.Set(false) })
		})
	})

	// Framed WebView viewport with native loading and error overlays.
	webHeight := float32(400)
	if a.mobile {
		webHeight = 360
	}
	ui.Box().Key("security-frame").Style(
		style.Width(style.Fill), style.Height(webHeight), style.Radius(14),
		style.Background(radixPaper), style.BorderWidth(1), style.BorderColor(p.hairline),
		style.Overflow(style.Clip),
	).Children(func() {
		ui.WebView(l.securityView).Style(style.Width(style.Fill), style.Height(style.Fill))
		ui.Show(func() bool { return loading() && loadErr() == "" }, func() {
			ui.Column().Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Background(p.bg), style.Align(style.Center), style.Justify(style.Center), style.Gap(10),
			).Children(func() {
				ui.Spinner().Style(style.Width(20), style.Height(20), style.TextColor(p.accent))
				ui.Text("正在加载官方安全验证…").Style(style.FontSize(13), style.TextColor(p.muted))
			})
		})
		ui.Show(func() bool { return loadErr() != "" }, func() {
			ui.Column().Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Background(p.bg), style.Padding(24), style.Align(style.Center), style.Justify(style.Center), style.Gap(12),
			).Children(func() {
				ui.Box().Style(
					style.Width(40), style.Height(40), style.Radius(20),
					style.Background(radixRed(p.dark, 3)), style.Align(style.Center), style.Justify(style.Center),
				).Children(func() {
					ui.Icon(iconInfo).Style(style.Width(18), style.Height(18), style.TextColor(radixRed(p.dark, 11)))
				})
				ui.Text(loadErr).Style(style.FontSize(13), style.TextColor(p.muted), style.TextAlign(style.Center), style.MaxLines(3), style.LineHeight(1.45))
				pillButton(iconReload, "重新加载", p.accent, p.onAccent).OnClick(a.reloadPhoneSecurity)
			})
		})
	})

	// Gentle hint if the user retries before finishing the challenge.
	ui.Show(func() bool { return hint() != "" }, func() {
		loginAlertBanner(p, true, hint)
	})

	// Footer guidance + primary continuation action.
	ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Show(func() bool { return hint() == "" }, func() {
			ui.Text("完成验证后将自动发送验证码，如未自动跳转请点击下方按钮").Style(
				style.FontSize(12), style.TextColor(p.muted), style.TextAlign(style.Center),
			)
		})
		confirmLabel := func() string {
			if sending() {
				return "正在发送验证码…"
			}
			return "我已完成验证，发送验证码"
		}
		canContinue := func() bool { return !sending() && !loading() && loadErr() == "" }
		btn := ui.ButtonBase().Key("security-continue").Label(confirmLabel).Disabled(func() bool { return !canContinue() }).
			Style(
				style.Width(style.Fill), style.Height(40), style.Radius(12), style.Gap(8),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(p.accent), style.TextColor(p.onAccent),
				style.Hover(style.Background(radixGreen(p.dark, 10))),
				style.Pressed(style.Scale(0.985)),
				style.Disabled(style.Opacity(0.45)),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
			).
			OnClick(a.action(a.retryPhoneCodeFromSecurity))
		btn.Children(func() {
			ui.Show(sending, func() {
				ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(p.onAccent))
			})
			ui.Text(confirmLabel).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
		})
	})
}

func (a *app) phoneLoginSuccess(p palette) {
	l := &a.login
	ui.Text("登录成功").Style(style.FontSize(20), style.FontWeight(700))
	ui.Text("欢迎回来，"+a.profileName()).Style(
		style.Width(style.Fill), style.MaxLines(2), style.FontSize(13), style.TextColor(p.muted), style.TextAlign(style.Center), style.Margin(0, 0, 18, 0),
	)
	ui.Box().Style(style.Width(76), style.Height(76), style.Margin(0, 0, 10, 0)).Children(func() {
		pic := ui.Box().Style(
			style.Width(72), style.Height(72), style.Radius(36),
			style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center),
			style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 16, Spread: -4, Color: radixInk.Alpha(0.28)}),
		)
		pic.Children(func() {
			if l.avatar != "" {
				a.coverFill(l.avatar, 160, 36)
			} else {
				ui.Icon(iconUser).Style(style.Width(30), style.Height(30), style.TextColor(p.muted))
			}
		})
		ui.Box().Style(
			style.Position(style.Absolute), style.Right(0), style.Bottom(0),
			style.Width(24), style.Height(24), style.Radius(12),
			style.Background(p.accent), style.BorderWidth(2), style.BorderColor(p.bg),
			style.Align(style.Center), style.Justify(style.Center),
		).Children(func() {
			ui.Icon(iconCheck).Style(style.Width(12), style.Height(12), style.TextColor(p.onAccent))
		})
	})
	if name := a.profileName(); name != "" {
		ui.Text(name).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(p.text))
	}
}

func loginAlertBanner(p palette, warning bool, message func() string) {
	bg, border, fg := radixRed(p.dark, 2), radixRed(p.dark, 5), radixRed(p.dark, 11)
	if warning {
		bg, border, fg = radixAmber(p.dark, 2), radixAmber(p.dark, 6), radixAmber(p.dark, 11)
	}
	ui.Row().Style(
		style.Width(style.Fill), style.Padding(9, 11), style.Gap(8), style.Radius(10),
		style.Align(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
	).Children(func() {
		ui.Icon(iconInfo).Style(style.Width(14), style.Height(14), style.TextColor(fg), style.NoShrink(true))
		ui.Text(message).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5), style.TextColor(fg), style.LineHeight(1.4), style.MaxLines(3))
	})
}

func (a *app) profileName() string {
	if a.profile == nil {
		return ""
	}
	return a.profile.Nickname
}

func (a *app) accountMenuOpen() *ui.Signal[bool] {
	if a.accountOpen == nil {
		a.accountOpen = ui.NewSignal(false)
	}
	return a.accountOpen
}

// accountRow sits at the foot of the sidebar: who is signed in, with a
// dropdown to view membership status or sign out, or a way to sign in.
func (a *app) accountRow(glide *hoverGlideTarget) {
	c := ui.Current()
	p := a.pal
	b := ui.ButtonBase().Key("account").Style(style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(10), style.Radius(10), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false)
	open := a.accountMenuOpen()
	glide.bind(b, open.Get, func() bool { return true })
	b.Style(style.Background(func() style.Color {
		if open.Get() {
			return a.sidebarColors(c).accountOpenBg
		}
		return style.Transparent
	}))
	b.Style(sidebarForeground(p, p.muted, true))
	if a.profile == nil {
		status := "未登录"
		if a.accountRestore.loading {
			status = "正在恢复登录"
		} else if a.accountRestore.failed {
			status = "登录恢复失败"
		}
		b.Label("账户").Expanded(open.Get).Children(func() {
			ui.Box().Style(style.Width(26), style.Height(26)).Style(style.Radius(13), style.Background(p.press), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(iconUser).Style(style.Width(14), style.Height(14))
			})
			ui.Text(status).Style(style.FontSize(13), style.FontWeight(500), style.Grow(1))
			ui.Icon(iconUpDown).Style(style.Width(13), style.Height(13)).Style(style.TextColor(p.faint))
		})
		b.OnClick(func() {
			open.Set(!open.Peek())
		})
		a.accountMenu(b, open)
		return
	}
	prof := a.profile
	b.Label(prof.Nickname).Expanded(open.Get).Children(func() {
		a.avatar(prof.AvatarURL, 26, p.press)
		ui.Text(prof.Nickname).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		ui.Icon(iconUpDown).Style(style.Width(13), style.Height(13)).Style(style.TextColor(p.faint))
	})
	b.OnClick(func() {
		next := !open.Peek()
		open.Set(next)
		if next {
			a.ensureMembership()
		}
	})
	a.accountMenu(b, open)
}

// accountMenu drops up from the account row, as wide as it, in the colors
// of the volume popover: the listener's membership status and signing out.
func (a *app) accountMenu(row ui.Element, open *ui.Signal[bool]) {
	pop := popoverColors(a.pal.dark)
	motion := ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut},
		ExitDuration: 120 * time.Millisecond,
		Pose:         true,
		Opacity:      true,
	})
	ui.PopoverBase(row, open, func(panel ui.Element) {
		panel.Key("account-menu").Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label("账户").
			Style(style.Enter(style.Y(4), style.Opacity(0)), motion)
		// PopoverBase retires the layer's children separately. Give the
		// surface an exit so its contents leave together with its background.
		ui.Column().Style(style.Width(style.Fill), style.Padding(5), style.Gap(1), style.Radius(12),
			style.Background(pop.fill), style.BorderWidth(pop.border), style.BorderColor(pop.edge),
			style.Shadow(pop.shadow),
			style.Exit(style.Y(4), style.Opacity(0)), motion).Children(func() {
			first, last := a.accountMenuItems(open, pop.edge)
			if row.FocusVisible() {
				first.AutoFocus()
				return
			}
			// A pointer opening gives the menu the keyboard without highlighting an item.
			panel.TabStop(false).FocusRing(false).AutoFocus().OnKey(func(ev ui.KeyEvent) bool {
				if !panel.Focused() || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown, ui.KeyHome, ui.KeyTab, ui.KeyEnter, ui.KeySpace:
					first.Focus()
				case ui.KeyUp, ui.KeyEnd:
					last.Focus()
				default:
					return false
				}
				return true
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 6, MatchWidth: true})
}

func (a *app) accountMenuItems(open *ui.Signal[bool], edge style.Color) (first, last ui.Element) {
	if a.profile != nil {
		ui.DynamicOn(a.membershipRevision, func(uint64) {
			a.accountMembershipStatus()
		})
		ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(edge))
		exit := a.menuItem(iconSignOut, "退出登录", "").OnClick(a.action(func() {
			open.Set(false)
			a.signOutOpen = true
		}))
		return exit, exit
	}
	r := a.accountRestore
	if r.err != "" {
		ui.Text(r.err).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.MaxLines(5), style.Margin(6, 8))
	}
	if (r.failed || r.loading) && !r.rescan {
		retry := a.menuItem(iconRepeat, "重试恢复登录", "").Disabled(r.loading).OnClick(a.action(func() {
			open.Set(false)
			a.startAccountRestore(false)
		}))
		if !r.loading {
			first = retry
		}
	}
	label := "登录 QQ 音乐"
	if r.rescan {
		label = "重新扫码登录"
	}
	scan := a.menuItem(iconUser, label, "").OnClick(a.action(func() {
		open.Set(false)
		a.openLogin()
	}))
	if !first.Valid() {
		first = scan
	}
	return first, scan
}

// menuItem is an item of a dropdown: an icon, its label, and the shortcut
// that does the same, if any.
func (a *app) menuItem(icon *ui.SVG, label, shortcut string) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Key(label).Role(ui.RoleMenuItem).Label(label).Style(style.Height(30), style.Padding(0, 8, 0, 8), style.Gap(9), style.Radius(7), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false)
	b.Style(style.Hover(style.Background(p.press)), style.FocusVisible(style.Background(p.press)))
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(15), style.Height(15)).Style(style.TextColor(p.muted))
		ui.Text(label).Style(style.FontSize(13), style.Grow(1))
		if shortcut != "" {
			ui.Text(shortcut).Style(style.FontSize(12), style.TextColor(p.faint))
		}
	})
	return b
}

// myPlaylists lists the listener's playlists under a header that opens
// and closes them: those they made, if mine, with a button to make one
// and a menu to rename them.
func (a *app) myPlaylists(title string, lists []qqmusic.Playlist, mine bool, collapsed *bool, allowHover bool, glide *hoverGlideTarget, pick sidebarPickTarget) {
	if len(lists) == 0 {
		return
	}
	p := a.pal
	expanded := func() bool {
		a.viewRevision()
		return !*collapsed
	}
	ui.Row().Key(title).Style(style.Align(style.Center), style.Margin(18, 4, 6, 6)).Children(func() {
		b := ui.ButtonBase().Key("toggle").Style(style.Grow(1), style.Height(26), style.Padding(0, 4, 0, 4), style.Gap(6), style.Radius(6), style.Align(style.Center), style.Justify(style.Start)).Role(ui.RoleDisclosure).Label(title)
		b.OnClick(func() {
			*collapsed = !*collapsed
			a.refreshView()
		})
		b.Expanded(expanded)
		b.Style(sidebarForeground(p, p.faint, allowHover))
		b.Children(func() {
			ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(600), style.Grow(1))
			ui.Icon(func() *ui.SVG {
				if expanded() {
					return iconDown
				}
				return iconForward
			}).Style(style.Width(12), style.Height(12))
		})
		if mine {
			iconButton(iconPlus, 13, p.faint, "新建歌单").Style(style.Width(26), style.Height(26)).Style(style.Radius(6)).OnClick(a.action(func() {
				a.newPlaylist(nil)
			}))
		}
	})
	ui.Show(expanded, func() {
		for i := range lists {
			pl := &lists[i]
			selected := func() bool {
				a.viewRevision()
				root := a.root()
				return root.page == pagePlaylist && root.id == pl.ID && !a.npOpenFlag()
			}
			b := ui.ButtonBase().Key(pl.ID).Style(style.Height(34), style.Padding(0, 7, 0, 7), style.Gap(10), style.Radius(8), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false).Label(pl.Name)
			glide.bind(b, selected, func() bool { return allowHover })
			pick.bind(b, selected)
			a.styleSidebarItem(b, selected, allowHover)
			b.Children(func() {
				a.cover(pl.Cover(), 80, 22, 5)
				ui.Text(pl.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
			if mine && pl.SpecialType != 5 {
				b.ContextMenu(func(m *ui.Menu) {
					m.Item("编辑歌单…").OnClick(a.action(func() {
						a.startEditPlaylist(pl)
					}))
					m.Item("重命名…").OnClick(a.action(func() {
						a.startRename(pl)
					}))
					m.Separator()
					m.Item("删除歌单…").OnClick(a.action(func() {
						a.confirmDelete(pl)
					}))
				})
			} else if !mine {
				b.ContextMenu(func(m *ui.Menu) {
					m.Item("取消收藏…").OnClick(a.action(func() {
						a.confirmUnfavorite(pl)
					}))
				})
			}
			b.OnClick(func() {
				a.switchRoot(route{page: pagePlaylist, id: pl.ID})
			})
		}
	})
}
