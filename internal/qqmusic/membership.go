package qqmusic

import "errors"

// Membership describes the account, not whether a particular song can play.
type Membership string

const (
	MembershipUnknown   Membership = "unknown"
	MembershipFree      Membership = "free"
	MembershipGreen     Membership = "green"
	MembershipSuper     Membership = "super"
	MembershipMusicPack Membership = "music_pack"
)

// Paid reports whether this tier carries a paid music-streaming membership with
// an expiry date.
func (m Membership) Paid() bool {
	return m == MembershipMusicPack || m == MembershipGreen || m == MembershipSuper
}

// UserMembership reads the signed-in account's membership flags. iSuperVip is
// also set for green diamond accounts, so only HugeVip identifies super VIP.
// Paid music packages report ieight (8 RMB) and/or itwelve (12 RMB). Other
// active non-free streaming entitlements fall back to MembershipUnknown rather
// than MembershipFree so playback is not wrongly blocked.
func UserMembership() (Membership, error) {
	s := sessionSnapshot()
	if s.MusicID == "" || s.MusicKey == "" {
		return MembershipUnknown, errors.New("请先登录 QQ 音乐")
	}
	var data struct {
		Info map[string]struct {
			VIP      *int `json:"iVipFlag"`
			Huge     *int `json:"HugeVip"`
			Eight    *int `json:"ieight"`
			Twelve   *int `json:"itwelve"`
			AdActive *int `json:"AdActiveFlag"`
			CPLover  *int `json:"CPLoverFlag"`
			GroupVip *int `json:"GroupVipFlag"`
		} `json:"infoMap"`
	}
	if err := rpc("userInfo.VipQueryServer", "SRFVipQuery_V2", map[string]any{"uin_list": []string{s.MusicID}}, &data); err != nil {
		return MembershipUnknown, err
	}
	info, ok := data.Info[s.MusicID]
	if !ok {
		return MembershipUnknown, errors.New("QQ 音乐未返回会员状态")
	}
	if info.Huge == nil {
		return MembershipUnknown, nil
	}
	if *info.Huge == 1 {
		return MembershipSuper, nil
	}
	if *info.Huge != 0 || info.VIP == nil {
		return MembershipUnknown, nil
	}
	switch *info.VIP {
	case 0:
		if invalidBinaryFlag(info.Eight) || invalidBinaryFlag(info.Twelve) {
			return MembershipUnknown, nil
		}
		if (info.Eight != nil && *info.Eight == 1) || (info.Twelve != nil && *info.Twelve == 1) {
			return MembershipMusicPack, nil
		}
		if info.AdActive != nil && *info.AdActive != 0 {
			return MembershipUnknown, nil
		}
		if info.CPLover != nil && (*info.CPLover < 0 || *info.CPLover&1 != 0) {
			return MembershipUnknown, nil
		}
		if info.GroupVip != nil && (*info.GroupVip < 0 || *info.GroupVip&1 != 0) {
			return MembershipUnknown, nil
		}
		return MembershipFree, nil
	case 1:
		return MembershipGreen, nil
	default:
		return MembershipUnknown, nil
	}
}

func invalidBinaryFlag(v *int) bool {
	return v != nil && *v != 0 && *v != 1
}
