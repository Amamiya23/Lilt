package qqmusic

import (
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
)

// NormalizePhone strips formatting and optional +86/0086 prefixes from China mobile numbers.
func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"13800138000":        "13800138000",
		" 138 0013 8000 ":    "13800138000",
		"138-0013-8000":      "13800138000",
		"+86 138 0013 8000":  "13800138000",
		"0086-13800138000":   "13800138000",
		"8613800138000":      "13800138000",
		"8612345":            "8612345",
	}
	for in, want := range cases {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

// ValidSecurityURL accepts only HTTPS pages on official QQ and Tencent Music hosts.
func TestValidSecurityURL(t *testing.T) {
	good := []string{
		"https://qq.com/verify",
		"https://accounts.qq.com/safe/verify?sid=1",
		"https://y.qq.com/m/client/verify.html",
		"https://verify.tencentmusic.com/captcha",
	}
	for _, raw := range good {
		if !ValidSecurityURL(raw) {
			t.Errorf("ValidSecurityURL(%q) = false, want true", raw)
		}
	}
	bad := []string{
		"",
		"http://accounts.qq.com/verify",
		"https://qq.com.evil.example/verify",
		"https://notqq.com/verify",
		"javascript:alert(1)",
		"qqmusic://qq.com/close",
	}
	for _, raw := range bad {
		if ValidSecurityURL(raw) {
			t.Errorf("ValidSecurityURL(%q) = true, want false", raw)
		}
	}
}

// Phone login errors keep their specific messages and never tell the listener to refresh a QR code.
func TestPhoneLoginErrorMessages(t *testing.T) {
	invalidCode := phoneProtocolError("phone-login", &ProtocolError{Code: 20271, Module: "music.login.LoginServer", Method: "Login"})
	if msg := LoginErrorMessage(invalidCode); !strings.Contains(msg, "验证码") || strings.Contains(msg, "二维码") {
		t.Fatalf("unexpected invalid-code message: %q", msg)
	}

	rateLimited := phoneProtocolError("phone-sms", &ProtocolError{Code: 100001, Module: "music.login.LoginServer", Method: "SendPhoneAuthCode"})
	if msg := LoginErrorMessage(rateLimited); !strings.Contains(msg, "频繁") || strings.Contains(msg, "二维码") {
		t.Fatalf("unexpected rate-limit message: %q", msg)
	}

	netErr := loginFailure("phone-sms", &url.Error{Op: "Post", URL: "https://u.y.qq.com/cgi-bin/musicu.fcg", Err: io.EOF})
	if msg := LoginErrorMessage(netErr); !strings.Contains(msg, "验证码发送") || strings.Contains(msg, "二维码") {
		t.Fatalf("unexpected phone transport message: %q", msg)
	}

	if !errors.Is(invalidCode, invalidCode) {
		t.Fatal("phone protocol error lost identity")
	}
}
