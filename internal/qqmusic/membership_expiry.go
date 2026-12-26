package qqmusic

import (
	"encoding/json"
	"errors"
	"time"
)

// MembershipDates holds each explicitly identified paid tier's expiry date in
// YYYY-MM-DD format.
type MembershipDates struct {
	MusicPack string
	Green     string
	Super     string
}

// UserMembershipExpiry returns a paid membership's expiry date, or an empty
// string when the service does not provide a reliable date for that tier.
func UserMembershipExpiry(level Membership) (string, error) {
	if !level.Paid() {
		return "", nil
	}
	dates, err := UserMembershipDates()
	if err != nil {
		return "", err
	}
	switch level {
	case MembershipSuper:
		return dates.Super, nil
	case MembershipGreen:
		return dates.Green, nil
	case MembershipMusicPack:
		return dates.MusicPack, nil
	default:
		return "", nil
	}
}

// UserMembershipDates reads each explicitly identified membership expiry independently.
func UserMembershipDates() (MembershipDates, error) {
	s := sessionSnapshot()
	if s.MusicID == "" || s.MusicKey == "" {
		return MembershipDates{}, errors.New("请先登录 QQ 音乐")
	}
	var data struct {
		Identity map[string]json.RawMessage `json:"identity"`
	}
	if err := rpc("VipLogin.VipLoginInter", "vip_login_base", map[string]any{}, &data); err != nil {
		return MembershipDates{}, err
	}
	return MembershipDates{
		MusicPack: laterMembershipDate(membershipDate(data.Identity["eightEnd"]), membershipDate(data.Identity["twelveEnd"])),
		Green:     membershipDate(data.Identity["overdate"]),
		Super:     membershipDate(data.Identity["HugeVipEnd"]),
	}, nil
}

func laterMembershipDate(a, b string) string {
	if a == "" || b > a {
		return b
	}
	return a
}

func membershipDate(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		for _, layout := range []string{"2006-01-02", "2006-01-02 15:04:05"} {
			if date, err := time.Parse(layout, value); err == nil && date.Year() > 1970 {
				return date.Format("2006-01-02")
			}
		}
		return ""
	}
	var seconds int64
	if json.Unmarshal(raw, &seconds) != nil || seconds <= 0 {
		return ""
	}
	date := time.Unix(seconds, 0).In(time.FixedZone("CST", 8*60*60))
	if date.Year() < 1971 || date.Year() > 9999 {
		return ""
	}
	return date.Format("2006-01-02")
}
