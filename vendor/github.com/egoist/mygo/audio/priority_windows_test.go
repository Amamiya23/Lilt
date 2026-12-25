//go:build windows && (amd64 || arm64)

package audio

import (
	"testing"
	"unsafe"
)

// promoteOutputThreadWith tries Pro Audio, falls back to Audio, then TIME_CRITICAL, and skips boost when priority cannot be read.
func TestPromoteOutputThreadFallbackAndRevert(t *testing.T) {
	// Case 1: Pro Audio fails, Audio succeeds and reverts its handle.
	var tried []*uint16
	var reverted uintptr
	revert := promoteOutputThreadWith(
		func(task *uint16) uintptr {
			tried = append(tried, task)
			if task == mmcssAudio {
				return 0x42
			}
			return 0
		},
		func(h uintptr) { reverted = h },
		func() (int32, bool) { return 0, true },
		func(int32) bool { return true },
	)
	if len(tried) != 2 || tried[0] != mmcssProAudio || tried[1] != mmcssAudio {
		t.Fatalf("unexpected MMCSS task order: %v", tried)
	}
	revert()
	if reverted != 0x42 {
		t.Fatalf("reverted handle = %#x, want 0x42", reverted)
	}

	// Case 2: Both MMCSS tasks fail; falls back to TIME_CRITICAL and restores previous priority.
	var prios []int32
	revert = promoteOutputThreadWith(
		func(*uint16) uintptr { return 0 },
		func(uintptr) {},
		func() (int32, bool) { return 0, true },
		func(p int32) bool {
			prios = append(prios, p)
			return true
		},
	)
	revert()
	if len(prios) != 2 || prios[0] != threadPriorityTimeCritical || prios[1] != 0 {
		t.Fatalf("fallback priorities = %v, want [%d 0]", prios, threadPriorityTimeCritical)
	}

	// Case 3: If previous priority cannot be read, do not boost an unrecoverable thread.
	prios = nil
	revert = promoteOutputThreadWith(
		func(*uint16) uintptr { return 0 },
		func(uintptr) {},
		func() (int32, bool) { return 0, false },
		func(p int32) bool {
			prios = append(prios, p)
			return true
		},
	)
	revert()
	if len(prios) != 0 {
		t.Fatalf("boosted thread despite unknown previous priority: %v", prios)
	}
}

// IMMNotificationClient only bumps defaultOutputGen for console render endpoint changes and answers QueryInterface.
func TestDefaultOutputNotificationClient(t *testing.T) {
	client := getDefaultOutputClient()
	before := defaultOutputGen.Load()
	// Capture flow (1) or non-console role (1) must not trigger reopen.
	onDefaultOutputChanged(0, 1, eConsole, 0)
	onDefaultOutputChanged(0, eRender, 1, 0)
	if defaultOutputGen.Load() != before {
		t.Fatal("non-console or capture endpoint change bumped defaultOutputGen")
	}
	// Verify upper-32-bit garbage in register arguments is ignored for 32-bit COM enums.
	onDefaultOutputChanged(0, uintptr(1)<<32|eRender, uintptr(1)<<32|eConsole, 0)
	if defaultOutputGen.Load() != before+1 {
		t.Fatal("console render endpoint change did not bump defaultOutputGen")
	}
	var out uintptr
	if hr := comCall(uintptr(unsafe.Pointer(client)), 0, uintptr(unsafe.Pointer(&iidIMMNotificationClient)), uintptr(unsafe.Pointer(&out))); failed(hr) || out != uintptr(unsafe.Pointer(client)) {
		t.Fatalf("QueryInterface(IMMNotificationClient) failed: hr=%#x out=%#x", uint32(hr), out)
	}
}
