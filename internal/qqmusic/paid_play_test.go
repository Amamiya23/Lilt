package qqmusic

import "testing"

// The catalog parser maps QQ's pay and action.switch flags into PaidPlay and Unavailable.
func TestTrackPaidPlay(t *testing.T) {
	for _, tc := range []struct {
		name        string
		raw         string
		paidPlay    bool
		unavailable bool
	}{
		{"paid without action", `{"pay":{"pay_play":1,"time_free":0}}`, true, false},
		{"legacy paid without action", `{"songmid":"old","pay":{"payplay":"1","timefree":"0"}}`, true, false},
		{"time free", `{"pay":{"pay_play":1,"time_free":1}}`, false, false},
		{"legacy time free", `{"pay":{"payplay":1,"timefree":1}}`, false, false},
		{"pay month alone is not paid play", `{"pay":{"pay_play":0,"pay_month":1,"pay_down":1}}`, false, false},
		{"free track with play_lq bit", `{"pay":{"pay_play":0,"pay_down":0},"action":{"switch":3}}`, false, false},
		{"paid track with play_lq bit stays playable", `{"pay":{"pay_play":1,"pay_down":1},"action":{"switch":3}}`, false, false},
		{"paid track with preview bit only", `{"pay":{"pay_play":1,"pay_down":1},"action":{"switch":16793601}}`, true, false},
		{"digital album track stays available for purchase", `{"pay":{"pay_play":1,"pay_month":0,"pay_down":1},"action":{"switch":70401}}`, true, false},
		{"no copyright track without play or purchase rights", `{"pay":{"pay_play":0,"pay_month":1,"pay_down":0},"action":{"switch":65537}}`, false, true},
		{"preview-only track is not disabled", `{"pay":{"pay_play":0,"pay_down":0},"action":{"switch":16385}}`, false, false},
		{"sparse switch without pay does not disable", `{"action":{"switch":65537}}`, false, false},
		{"empty", `{}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := parseTrack(obj([]byte(tc.raw)))
			if tr.PaidPlay != tc.paidPlay || tr.Unavailable != tc.unavailable || tr.Playable() == tc.unavailable {
				t.Errorf("%s: got PaidPlay=%v Unavailable=%v Playable=%v; want PaidPlay=%v Unavailable=%v",
					tc.raw, tr.PaidPlay, tr.Unavailable, tr.Playable(), tc.paidPlay, tc.unavailable)
			}
		})
	}
}
