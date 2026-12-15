//go:build windows && (amd64 || arm64)

package audio

import (
	"math"
	"slices"
	"testing"
	"unsafe"
)

func TestBitPerfectFloatToPCMConversions(t *testing.T) {
	// 16-bit exact round-trip for every extreme and midpoint value.
	in16 := []float32{-1.0, float32(-12345) / 32768.0, 0, float32(12345) / 32768.0, float32(32767) / 32768.0}
	out16 := make([]int16, len(in16))
	writeConvertedSamples(unsafe.Pointer(&out16[0]), in16, len(in16)/2+1, sampleFormatInt16, 2)
	want16 := []int16{-32768, -12345, 0, 12345, 32767}
	for i, w := range want16 {
		if out16[i] != w {
			t.Fatalf("int16[%d] = %d, want %d", i, out16[i], w)
		}
	}

	// 24-bit exact round-trip into 24-in-32 (MSB-aligned) and packed 24-bit.
	raw24 := []int32{-8388608, -4567890, 0, 4567890, 8388607, 1}
	in24 := make([]float32, len(raw24))
	for i, v := range raw24 {
		in24[i] = float32(v) / 8388608.0
	}
	out24In32 := make([]int32, len(raw24))
	writeConvertedSamples(unsafe.Pointer(&out24In32[0]), in24, len(raw24)/2, sampleFormatInt24In32, 4)
	for i, v := range raw24 {
		if got := out24In32[i] >> 8; got != v {
			t.Fatalf("int24-in-32[%d] >> 8 = %d, want %d", i, got, v)
		}
		if out24In32[i]&0xff != 0 {
			t.Fatalf("int24-in-32[%d] low byte non-zero: %#x", i, out24In32[i])
		}
	}

	outPacked := make([]byte, len(raw24)*3)
	writeConvertedSamples(unsafe.Pointer(&outPacked[0]), in24, len(raw24)/2, sampleFormatInt24, 3)
	for i, v := range raw24 {
		u := uint32(outPacked[i*3]) | uint32(outPacked[i*3+1])<<8 | uint32(outPacked[i*3+2])<<16
		got := int32(u<<8) >> 8
		if got != v {
			t.Fatalf("packed int24[%d] = %d, want %d", i, got, v)
		}
	}

	// 32-bit int PCM keeps exact 24-bit FLAC upper bits and clamps +1.0 safely.
	out32 := make([]int32, len(raw24))
	writeConvertedSamples(unsafe.Pointer(&out32[0]), in24, len(raw24)/2, sampleFormatInt32, 4)
	for i, v := range raw24 {
		if got := out32[i] >> 8; got != v {
			t.Fatalf("int32[%d] >> 8 = %d, want %d", i, got, v)
		}
	}
	clampIn := []float32{-1.0, 1.0}
	clampOut := make([]int32, 2)
	writeConvertedSamples(unsafe.Pointer(&clampOut[0]), clampIn, 1, sampleFormatInt32, 4)
	if clampOut[0] != math.MinInt32 || clampOut[1] != math.MaxInt32 {
		t.Fatalf("int32 clamp got (%d, %d)", clampOut[0], clampOut[1])
	}
}

func TestListWindowsOutputDevices(t *testing.T) {
	devs, err := OutputDevices()
	if err != nil {
		t.Fatalf("OutputDevices failed: %v", err)
	}
	t.Logf("found %d active output devices", len(devs))
	for _, d := range devs {
		t.Logf("  default=%t id=%q name=%q", d.Default, d.ID, d.Name)
	}
}

func TestFallbackRatesPreservesClockFamily(t *testing.T) {
	if got := fallbackRates(88200); !slices.Equal(got, []int{44100, 48000}) {
		t.Fatalf("fallbackRates(88200) = %v, want [44100 48000]", got)
	}
	if got := fallbackRates(176400); !slices.Equal(got, []int{88200, 44100, 48000}) {
		t.Fatalf("fallbackRates(176400) = %v, want [88200 44100 48000]", got)
	}
	if got := fallbackRates(192000); !slices.Equal(got, []int{96000, 48000, 44100}) {
		t.Fatalf("fallbackRates(192000) = %v, want [96000 48000 44100]", got)
	}
	if got := fallbackRates(44100); !slices.Equal(got, []int{48000}) {
		t.Fatalf("fallbackRates(44100) = %v, want [48000]", got)
	}
}
