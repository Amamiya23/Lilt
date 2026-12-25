//go:build windows

package app

import "testing"

// Main UI thread priority elevates only when prior priority is readable, restores cleanly on blur, and never stacks calls.
func TestUIThreadFocusedPriorityToggle(t *testing.T) {
	origGet, origSet := getUIThreadPriorityForTest, setUIThreadPriorityForTest
	origBoosted, origPrev := uiThreadBoosted, uiThreadPrevPriority
	defer func() {
		getUIThreadPriorityForTest, setUIThreadPriorityForTest = origGet, origSet
		uiThreadBoosted, uiThreadPrevPriority = origBoosted, origPrev
	}()

	uiThreadBoosted = false
	uiThreadPrevPriority = 0

	var calls []int32
	getUIThreadPriorityForTest = func() (int32, bool) { return uiThreadPriorityNormal, true }
	setUIThreadPriorityForTest = func(p int32) bool {
		calls = append(calls, p)
		return true
	}

	setUIThreadFocused(true)
	setUIThreadFocused(true)
	setUIThreadFocused(false)
	setUIThreadFocused(false)

	if len(calls) != 2 || calls[0] != uiThreadPriorityAboveNormal || calls[1] != uiThreadPriorityNormal {
		t.Fatalf("priority calls = %v, want [%d %d]", calls, uiThreadPriorityAboveNormal, uiThreadPriorityNormal)
	}

	// If current priority cannot be queried, skip boosting instead of stranding the thread.
	calls = nil
	getUIThreadPriorityForTest = func() (int32, bool) { return 0, false }
	setUIThreadFocused(true)
	if len(calls) != 0 || uiThreadBoosted {
		t.Fatalf("boosted UI thread despite unreadable prior priority: calls=%v boosted=%v", calls, uiThreadBoosted)
	}
}
