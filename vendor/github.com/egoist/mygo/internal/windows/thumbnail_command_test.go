//go:build windows && (amd64 || arm64)

package windows

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// Windows 10 thumbnail clicks were discarded when Explorer supplied a nonzero lParam.
func TestThumbnailCommandDispatch(t *testing.T) {
	old := thumbClicked
	defer func() { thumbClicked = old }()
	w := &window{b: &Backend{}, opts: &platform.WindowOptions{}, hwnd: 0x1234}
	var clicks []uint16
	thumbClicked = func(_ *window, id uint16) { clicks = append(clicks, id) }
	for _, lp := range []uintptr{0, w.hwnd} {
		for id := range 3 {
			clicks = nil
			_, handled := w.message(wmCommand, uintptr(0x1800<<16|id), lp)
			if !handled || len(clicks) != 1 || clicks[0] != uint16(id) {
				t.Errorf("lp=%#x id=%d handled=%v clicks=%v", lp, id, handled, clicks)
			}
		}
	}
	for _, wp := range []uintptr{1, 0x10001} {
		clicks = nil
		if _, handled := w.message(wmCommand, wp, w.hwnd); handled || len(clicks) != 0 {
			t.Errorf("unexpected dispatch for wp=%#x", wp)
		}
	}
}
