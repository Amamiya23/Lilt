package qqmusic

import "testing"

// The catalog parser used to discard both versions of QQ's playback gate.
func TestTrackPaidPlay(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"pay":{"pay_play":1,"time_free":0}}`, true},
		{`{"songmid":"old","pay":{"payplay":"1","timefree":"0"}}`, true},
		{`{"pay":{"pay_play":1,"time_free":1}}`, false},
		{`{"pay":{"payplay":1,"timefree":1}}`, false},
		{`{"pay":{"pay_play":0,"pay_month":1,"pay_down":1}}`, false},
		{`{}`, false},
	} {
		if got := parseTrack(obj([]byte(tc.raw))).PaidPlay; got != tc.want {
			t.Errorf("%s: paid play = %v", tc.raw, got)
		}
	}
}
