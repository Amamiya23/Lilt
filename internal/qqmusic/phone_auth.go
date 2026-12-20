package qqmusic

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// SecurityChallengeError means QQ requires an official browser challenge before
// it will send the SMS. The URL is intentionally kept separate from ordinary
// errors so the UI can present it in a WebView without parsing messages.
type SecurityChallengeError struct {
	URL  string
	Code int
}

func (e *SecurityChallengeError) Error() string { return "qqmusic: security verification required" }

type phoneAuthError struct {
	msg string
	err error
}

func (e *phoneAuthError) Error() string { return e.msg }
func (e *phoneAuthError) Unwrap() error { return e.err }

// ValidSecurityURL reports whether raw is an HTTPS URL on an official QQ or
// Tencent Music domain that may be shown in the human-verification WebView.
func ValidSecurityURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "qq.com" || strings.HasSuffix(h, ".qq.com") || h == "tencentmusic.com" || strings.HasSuffix(h, ".tencentmusic.com")
}

// NormalizePhone strips spaces, dashes, and an optional +86 / 0086 prefix from
// a Mainland China phone number.
func NormalizePhone(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if strings.HasPrefix(s, "0086") && len(s) == 15 {
		s = s[4:]
	} else if strings.HasPrefix(s, "86") && len(s) == 13 {
		s = s[2:]
	}
	return s
}

func phoneComm(d *wechatDevice, overrides map[string]any) map[string]any {
	c := d.comm()
	for k, v := range overrides {
		c[k] = v
	}
	return c
}

// SendPhoneAuthCode asks QQ Music to send a one-time code. A SecurityChallengeError
// is returned when QQ requires its official human-verification page first.
func SendPhoneAuthCode(phone string) error {
	phone = NormalizePhone(phone)
	if phone == "" {
		return &phoneAuthError{msg: "请输入手机号码"}
	}
	d, err := bootstrapWechatDevice()
	if err != nil {
		return loginFailure("phone-sms", err)
	}
	var data map[string]any
	comm := phoneComm(d, map[string]any{"tmeLoginMethod": 3})
	err = rpcWithComm("music.login.LoginServer", "SendPhoneAuthCode", map[string]any{
		"tmeAppid": "qqmusic", "areaCode": "86", "phoneNo": phone,
	}, &data, comm, nil)
	if err == nil {
		return nil
	}
	var pe *ProtocolError
	if errors.As(err, &pe) && pe.Code == 20276 {
		for _, key := range []string{"securityURL", "securityUrl"} {
			if raw, ok := pe.Data[key].(string); ok && ValidSecurityURL(raw) {
				return &SecurityChallengeError{URL: raw, Code: pe.Code}
			}
		}
	}
	return phoneProtocolError("phone-sms", err)
}

// LoginPhone exchanges the SMS code for the same native Session used by QR login.
func LoginPhone(phone, code string) (*Profile, error) {
	phone, code = NormalizePhone(phone), strings.TrimSpace(code)
	if phone == "" || code == "" {
		return nil, &phoneAuthError{msg: "请输入手机号和验证码"}
	}
	d, err := bootstrapWechatDevice()
	if err != nil {
		return nil, loginFailure("phone-login", err)
	}
	var data map[string]any
	comm := phoneComm(d, map[string]any{"tmeLoginMethod": 3, "tmeLoginType": 0})
	err = rpcWithComm("music.login.LoginServer", "Login", map[string]any{
		"phoneNo": phone, "code": code, "loginMode": 1,
	}, &data, comm, nil)
	if err != nil {
		return nil, phoneProtocolError("phone-login", err)
	}
	s := Session{LoginType: 2, Device: d}
	s.MusicID = valueString(data, "str_musicid", "musicid")
	s.MusicKey = valueString(data, "musickey")
	s.Nickname = valueString(data, "nick")
	s.AvatarURL = valueString(data, "logo")
	s.EncryptUin = valueString(data, "encryptUin")
	s.RefreshToken = valueString(data, "refresh_token")
	s.RefreshKey = valueString(data, "refresh_key")
	s.CreatedAt = valueInt64(data, "musickeyCreateTime")
	s.ExpiresIn = valueInt64(data, "keyExpiresIn")
	if v := valueInt64(data, "loginType"); v > 0 {
		s.LoginType = int(v)
	}
	if s.MusicID == "" || s.MusicKey == "" {
		return nil, &phoneAuthError{msg: "登录凭证返回不完整，请重试"}
	}
	setSession(s)
	if err := SaveSession(); err != nil {
		return nil, err
	}
	return Account()
}

func valueString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if v != "" && v != "0" {
				return v
			}
		case float64:
			return fmt.Sprintf("%.0f", v)
		case fmt.Stringer:
			return v.String()
		}
	}
	return ""
}

func valueInt64(m map[string]any, key string) int64 {
	s := valueString(m, key)
	var n int64
	_, _ = fmt.Sscan(s, &n)
	return n
}

func phoneProtocolError(step string, err error) error {
	var pe *ProtocolError
	if !errors.As(err, &pe) {
		return loginFailure(step, err)
	}
	switch pe.Code {
	case 20271:
		return &phoneAuthError{msg: "验证码有误或已过期，请检查后重试", err: err}
	case 20261:
		return &phoneAuthError{msg: "手机号或验证码格式有误，请检查后重试", err: err}
	case 20277, 20278, 20450:
		return &phoneAuthError{msg: fmt.Sprintf("当前账号受限，请前往 QQ 音乐 App 处理（%d）", pe.Code), err: err}
	case 20279:
		return &phoneAuthError{msg: "登录设备数已达上限，请先在 QQ 音乐 App 中移除设备", err: err}
	case 100001:
		return &phoneAuthError{msg: "验证码发送过于频繁，请稍后再试", err: err}
	case 104604:
		return &phoneAuthError{msg: "操作过于频繁，请稍后再试", err: err}
	default:
		return &phoneAuthError{msg: fmt.Sprintf("验证服务返回异常（%d），请稍后重试", pe.Code), err: err}
	}
}
