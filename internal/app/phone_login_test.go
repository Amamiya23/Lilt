package app

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Phone login switches cleanly from QR, runs the dedicated security WebView step when challenged, starts cooldown on send, and signs in.
func TestPhoneLoginFlowAndSecurityChallenge(t *testing.T) {
	oldSend := sendPhoneAuthCode
	oldLogin := loginPhone
	oldWeb := createPhoneSecurityWebView
	t.Cleanup(func() {
		sendPhoneAuthCode = oldSend
		loginPhone = oldLogin
		createPhoneSecurityWebView = oldWeb
	})

	sendReplies := make(chan error, 4)
	sendCalls := make(chan string, 4)
	sendPhoneAuthCode = func(phone string) error {
		sendCalls <- phone
		return <-sendReplies
	}
	type loginReply struct {
		prof *qqmusic.Profile
		err  error
	}
	loginReplies := make(chan loginReply, 4)
	loginCalls := make(chan [2]string, 4)
	loginPhone = func(phone, code string) (*qqmusic.Profile, error) {
		loginCalls <- [2]string{phone, code}
		r := <-loginReplies
		return r.prof, r.err
	}

	reloads := 0
	cleanups := 0
	testWeb := &ui.TestWebView{}
	createPhoneSecurityWebView = func(a *app, raw string, gen int) (ui.NativeWebView, func(), func(), error) {
		return testWeb, func() { reloads++ }, func() { cleanups++ }, nil
	}

	a := newTestApp()
	a.settings = defaultSettings()
	// Start in a failed QR state to ensure switching to phone clears stale QR errors.
	a.login = loginState{open: true, gen: 1, key: "old-qr", err: "QR fetch failed"}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if err := tt.Click("手机号"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.login.phoneMode || a.login.err != "" || a.login.key != "" {
		t.Fatalf("switching to phone retained stale QR state: %+v", a.login)
	}
	if !tt.HasExactText("手机号登录") {
		t.Fatal("phone login heading did not appear")
	}

	// Phone input auto-focuses when entering phone login with an empty field.
	if !tt.Focused("手机号码") {
		t.Fatal("phone input was not auto-focused")
	}
	tt.Type("13800138000")
	tt.Frame()
	if a.login.phone != "13800138000" {
		t.Fatalf("phone draft not recorded: %q", a.login.phone)
	}

	challengeURL := "https://accounts.qq.com/safe/verify?sid=demo"
	sendReplies <- &qqmusic.SecurityChallengeError{URL: challengeURL, Code: 20276}
	if err := tt.Click("获取验证码"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, sendCalls, "initial SMS request"); got != "13800138000" {
		t.Fatalf("unexpected phone sent: %q", got)
	}
	a.acceptPhoneCodeResult(a.login.gen, "13800138000", false, false, &qqmusic.SecurityChallengeError{URL: challengeURL, Code: 20276})
	a.refreshView()
	tt.Frame()

	if a.login.securityView == nil || a.login.securityHost != "accounts.qq.com" || !a.login.securityLoading {
		t.Fatalf("security stage did not open in loading state: %+v", a.login)
	}
	if !tt.HasExactText("安全验证") || !tt.HasText("accounts.qq.com") {
		t.Fatal("security stage header missing title or verified domain")
	}

	// Simulate page load completion, then verify reload works.
	a.login.securityLoading = false
	a.refreshView()
	tt.Frame()
	if err := tt.Click("刷新验证页面"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if reloads != 1 || !a.login.securityLoading {
		t.Fatalf("reload did not trigger WebView refresh: reloads=%d loading=%v", reloads, a.login.securityLoading)
	}
	a.login.securityLoading = false
	a.refreshView()
	tt.Frame()

	// Clicking continue before finishing captcha keeps the security stage open with a gentle hint.
	sendReplies <- &qqmusic.SecurityChallengeError{URL: challengeURL, Code: 20276}
	if err := tt.Click("我已完成验证，发送验证码"); err != nil {
		t.Fatal(err)
	}
	wait(t, sendCalls, "premature security retry")
	a.acceptPhoneCodeResult(a.login.gen, "13800138000", true, false, &qqmusic.SecurityChallengeError{URL: challengeURL, Code: 20276})
	a.refreshView()
	tt.Frame()
	if a.login.securityView == nil || a.login.securityHint == "" || cleanups != 0 {
		t.Fatalf("premature retry closed WebView instead of showing hint: view=%v hint=%q cleanups=%d", a.login.securityView, a.login.securityHint, cleanups)
	}

	// Completing verification sends SMS, cleans up WebView, starts 60s cooldown, and focuses SMS input.
	sendReplies <- nil
	if err := tt.Click("我已完成验证，发送验证码"); err != nil {
		t.Fatal(err)
	}
	wait(t, sendCalls, "verified SMS retry")
	a.acceptPhoneCodeResult(a.login.gen, "13800138000", true, false, nil)
	a.refreshView()
	tt.Frame()
	if a.login.securityView != nil || cleanups != 1 {
		t.Fatalf("security WebView was not cleaned up after SMS send: view=%v cleanups=%d", a.login.securityView, cleanups)
	}
	if !a.login.smsSent || a.login.smsCooldown != 60 || !tt.HasText("138 **** 8000") {
		t.Fatalf("SMS sent state missing masked phone or cooldown: %+v", a.login)
	}
	if !tt.Focused("短信验证码") {
		t.Fatal("SMS code input was not focused after code was sent")
	}

	// Advancing time ticks the countdown without rebuilding the rest of the dialog.
	tt.Advance(3 * time.Second)
	tt.Frame()
	if a.login.smsCooldown != 57 || !tt.HasText("57s 后重发") {
		t.Fatalf("cooldown did not tick smoothly: %d", a.login.smsCooldown)
	}

	// Type code and submit -> error shows, then typing clears error, then valid submit succeeds.
	tt.Type("123456")
	tt.Frame()
	loginReplies <- loginReply{err: errors.New("wrong")}
	if err := tt.Click("登录"); err != nil {
		t.Fatal(err)
	}
	got := wait(t, loginCalls, "failed login attempt")
	if got != [2]string{"13800138000", "123456"} {
		t.Fatalf("unexpected login credentials: %v", got)
	}
	a.acceptPhoneLoginResult(a.login.gen, nil, &qqmusic.ProtocolError{Code: 20271})
	a.refreshView()
	tt.Frame()
	if a.login.smsErr == "" {
		t.Fatal("failed login did not surface error")
	}

	// Editing the code clears the stale error banner.
	if err := tt.Click("短信验证码"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Type("7")
	tt.Frame()
	if a.login.smsErr != "" {
		t.Fatalf("editing code kept stale error: %q", a.login.smsErr)
	}

	// Successful login enters the finished welcome stage.
	prof := &qqmusic.Profile{UserID: 77, Nickname: "雨宫"}
	loginReplies <- loginReply{prof: prof}
	if err := tt.Click("登录"); err != nil {
		t.Fatal(err)
	}
	wait(t, loginCalls, "successful login attempt")
	a.acceptPhoneLoginResult(a.login.gen, prof, nil)
	a.refreshView()
	tt.Frame()
	if !a.login.finished || a.profile != prof || !tt.HasText("欢迎回来，雨宫") {
		t.Fatalf("successful phone login did not enter welcome state: finished=%v prof=%v", a.login.finished, a.profile)
	}
}

// Blocking QQ's post-verification jump to the official QQ Music client automatically retries sending the SMS without flashing premature warnings.
func TestPhoneSecurityClientJumpAutoSendsCode(t *testing.T) {
	for _, raw := range []string{
		"qqmusic://qq.com/ui/closeWebview",
		"tme://verify/done",
		"jsbridge://close",
		"https://y.qq.com/m/download/index.html",
		phoneSecurityCallbackURL,
	} {
		if !isPhoneSecurityClientJumpURL(raw) {
			t.Errorf("isPhoneSecurityClientJumpURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{
		"https://accounts.qq.com/safe/verify?sid=1",
		"https://t.captcha.qq.com/cap_union_new_show",
		"https://y.qq.com/m/client/verify/index.html",
	} {
		if isPhoneSecurityClientJumpURL(raw) {
			t.Errorf("isPhoneSecurityClientJumpURL(%q) = true, want false", raw)
		}
	}

	oldSend := sendPhoneAuthCode
	oldWeb := createPhoneSecurityWebView
	t.Cleanup(func() {
		sendPhoneAuthCode = oldSend
		createPhoneSecurityWebView = oldWeb
	})

	sendReplies := make(chan error, 4)
	sendCalls := make(chan string, 4)
	sendPhoneAuthCode = func(phone string) error {
		sendCalls <- phone
		return <-sendReplies
	}
	cleanups := 0
	createPhoneSecurityWebView = func(a *app, raw string, gen int) (ui.NativeWebView, func(), func(), error) {
		return &ui.TestWebView{}, func() {}, func() { cleanups++ }, nil
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.login = loginState{open: true, gen: 2, phoneMode: true, phone: "13800138000"}
	a.openPhoneSecurity("https://accounts.qq.com/safe/verify")
	a.login.securityLoading = false
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	// An automatic callback while QQ still demands verification stays quiet instead of showing an amber warning.
	sendReplies <- &qqmusic.SecurityChallengeError{URL: "https://accounts.qq.com/safe/verify", Code: 20276}
	a.autoRetryPhoneCodeFromSecurity(a.login.gen)
	wait(t, sendCalls, "premature automatic retry")
	a.acceptPhoneCodeResult(a.login.gen, "13800138000", true, true, &qqmusic.SecurityChallengeError{URL: "https://accounts.qq.com/safe/verify", Code: 20276})
	a.refreshView()
	tt.Frame()
	if a.login.securityView == nil || a.login.securityHint != "" || cleanups != 0 {
		t.Fatalf("premature auto retry disturbed verification view: view=%v hint=%q cleanups=%d", a.login.securityView, a.login.securityHint, cleanups)
	}

	// Once verification actually succeeded, blocking the client jump sends the SMS, closes WebView, and focuses the code box.
	sendReplies <- nil
	a.autoRetryPhoneCodeFromSecurity(a.login.gen)
	wait(t, sendCalls, "completed automatic retry")
	a.acceptPhoneCodeResult(a.login.gen, "13800138000", true, true, nil)
	a.refreshView()
	tt.Frame()
	if a.login.securityView != nil || cleanups != 1 || !a.login.smsSent || a.login.smsCooldown != 60 {
		t.Fatalf("auto retry after client jump did not complete SMS send: view=%v cleanups=%d sent=%v cd=%d", a.login.securityView, cleanups, a.login.smsSent, a.login.smsCooldown)
	}
	if !tt.Focused("短信验证码") {
		t.Fatal("SMS code input was not focused after auto-sending code")
	}
}

// Leaving the security verification step via Back returns to the phone form with the entered phone intact and destroys the WebView.
func TestPhoneSecurityBackReturnsToPhoneForm(t *testing.T) {
	oldWeb := createPhoneSecurityWebView
	t.Cleanup(func() { createPhoneSecurityWebView = oldWeb })

	cleanups := 0
	createPhoneSecurityWebView = func(a *app, raw string, gen int) (ui.NativeWebView, func(), func(), error) {
		return &ui.TestWebView{}, func() {}, func() { cleanups++ }, nil
	}

	for _, mobile := range []bool{false, true} {
		name := "desktop"
		if mobile {
			name = "mobile"
		}
		t.Run(name, func(t *testing.T) {
			cleanups = 0
			a := newTestApp()
			a.settings = defaultSettings()
			a.mobile = mobile
			a.login = loginState{open: true, gen: 3, phoneMode: true, phone: "13900139000"}
			a.openPhoneSecurity("https://accounts.qq.com/safe/verify")
			a.login.securityLoading = false

			w, h := float32(1000), float32(700)
			if mobile {
				w, h = 390, 844
			}
			tt := ui.NewTester(a.view, w, h)
			if mobile {
				tt.SetInsets(24, 0, 20, 0)
			}
			tt.Frame()
			if !tt.HasExactText("安全验证") {
				t.Fatal("security stage did not render")
			}

			if mobile {
				tt.Key(0, ui.KeyBack)
			} else {
				if err := tt.Click("返回"); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			if !a.login.open || !a.login.phoneMode || a.login.securityView != nil || cleanups != 1 {
				t.Fatalf("back did not return cleanly to phone form: open=%v view=%v cleanups=%d", a.login.open, a.login.securityView, cleanups)
			}
			if a.login.phone != "13900139000" {
				t.Fatalf("returning from security lost typed phone: %q", a.login.phone)
			}
			if !tt.HasExactText("手机号登录") {
				t.Fatal("phone login form did not return after leaving security")
			}
		})
	}
}

// mockSecurityPage renders a crisp synthetic Tencent-style slider verification card for visual frame tests.
func mockSecurityPage() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	fill := func(r image.Rectangle, c color.RGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	// Clean page backdrop
	fill(img.Bounds(), color.RGBA{247, 249, 248, 255})
	// Centered white captcha card
	fill(image.Rect(34, 34, 366, 366), color.RGBA{255, 255, 255, 255})
	// Captcha image area (soft sky gradient)
	for y := 82; y < 252; y++ {
		for x := 54; x < 346; x++ {
			t := float64(y-82) / 170.0
			r := uint8(198 + t*34)
			g := uint8(224 + t*20)
			b := uint8(214 + t*24)
			img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	// Puzzle cutout silhouette + draggable piece
	fill(image.Rect(246, 138, 290, 182), color.RGBA{60, 82, 74, 180})
	fill(image.Rect(92, 138, 136, 182), color.RGBA{48, 164, 108, 255})
	// Slider track + knob
	fill(image.Rect(54, 282, 346, 324), color.RGBA{238, 241, 240, 255})
	fill(image.Rect(54, 282, 114, 324), color.RGBA{48, 164, 108, 255})
	return img
}

// With NM_FRAMES set, renders desktop and mobile phone login & security verification frames in light and dark themes.
func TestPhoneLoginFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	mockWeb := &ui.TestWebView{Page: mockSecurityPage()}
	save := func(name string, dark, mobile bool, setup func(a *app)) {
		t.Helper()
		a := newTestApp()
		a.settings = defaultSettings()
		a.mobile = mobile
		setup(a)
		w, h := float32(1000), float32(720)
		if mobile {
			w, h = 390, 844
		}
		tt := ui.NewTester(a.view, w, h)
		tt.SetDark(dark)
		if mobile {
			tt.SetInsets(24, 0, 20, 0)
		}
		tt.Advance(time.Second)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("encode %s: %v, %v", name, err, closeErr)
		}
	}

	for _, dark := range []bool{false, true} {
		suffix := "light.png"
		if dark {
			suffix = "dark.png"
		}
		save("phone-form-"+suffix, dark, false, func(a *app) {
			a.login = loginState{
				open: true, phoneMode: true, phone: "13800138000", smsCode: "482910",
				smsSent: true, smsSentPhone: "13800138000", smsCooldown: 48,
			}
		})
		save("phone-error-"+suffix, dark, false, func(a *app) {
			a.login = loginState{
				open: true, phoneMode: true, phone: "13800138000", smsCode: "111111",
				smsErr: "验证码有误或已过期，请检查后重试",
			}
		})
		save("phone-security-"+suffix, dark, false, func(a *app) {
			a.login = loginState{
				open: true, phoneMode: true, phone: "13800138000",
				securityURL:  "https://accounts.qq.com/safe/verify",
				securityHost: "accounts.qq.com",
				securityView: mockWeb,
			}
		})
		save("phone-success-"+suffix, dark, false, func(a *app) {
			a.profile = &qqmusic.Profile{UserID: 7, Nickname: "Amamiya"}
			a.login = loginState{open: true, phoneMode: true, finished: true, scanner: "Amamiya"}
		})
	}
	save("phone-security-hint-dark.png", true, false, func(a *app) {
		a.login = loginState{
			open: true, phoneMode: true, phone: "13800138000",
			securityURL:  "https://accounts.qq.com/safe/verify",
			securityHost: "accounts.qq.com",
			securityHint: "验证尚未完成，请先在上方完成人机验证后再试",
			securityView: mockWeb,
		}
	})
	save("phone-mobile-form-dark.png", true, true, func(a *app) {
		a.login = loginState{
			open: true, phoneMode: true, phone: "13800138000",
			smsSent: true, smsSentPhone: "13800138000", smsCooldown: 55,
		}
	})
	save("phone-mobile-security-light.png", false, true, func(a *app) {
		a.login = loginState{
			open: true, phoneMode: true, phone: "13800138000",
			securityURL:  "https://accounts.qq.com/safe/verify",
			securityHost: "accounts.qq.com",
			securityView: mockWeb,
		}
	})
}
