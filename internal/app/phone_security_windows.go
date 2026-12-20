//go:build windows && (amd64 || arm64)

package app

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	// IID_ICoreWebView2_18: {7A626017-28BE-49B2-B865-3BA2B3522D90}
	iidCoreWebView2_18 = comGUID{0x7a626017, 0x28be, 0x49b2, [8]byte{0xb8, 0x65, 0x3b, 0xa2, 0xb3, 0x52, 0x2d, 0x90}}
	iidComIMarshal     = comGUID{0x00000003, 0x0000, 0x0000, [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidComIAgileObject = comGUID{0x94ea2b94, 0xe9cc, 0x49e0, [8]byte{0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90}}
	iidComINoMarshal   = comGUID{0xecc8691b, 0xc1db, 0x4dc0, [8]byte{0x85, 0x5e, 0x65, 0xf6, 0xc5, 0x51, 0xaf, 0x49}}

	ole32DLL          = syscall.NewLazyDLL("ole32.dll")
	procCoTaskMemFree = ole32DLL.NewProc("CoTaskMemFree")
)

const (
	comSOK          = 0
	comENoInterface = 0x80004002

	// ICoreWebView2_18 slots in WebView2.h.
	wv18AddLaunchingExternalUriScheme    = 117
	wv18RemoveLaunchingExternalUriScheme = 118

	// ICoreWebView2LaunchingExternalUriSchemeEventArgs slots in WebView2.h.
	extURIGetURI    = 3
	extURIPutCancel = 7
)

type extURIHandler struct {
	vtbl *[4]uintptr
	refs int32
	fn   func(sender, args uintptr)
}

var (
	extURIVtbl     [4]uintptr
	extURIMu       sync.Mutex
	extURIHandlers = map[uintptr]*extURIHandler{}
)

func init() {
	extURIVtbl = [4]uintptr{
		syscall.NewCallback(func(this, riid, out uintptr) uintptr {
			iid := *(*comGUID)(comPtr(riid))
			if iid == iidComIMarshal || iid == iidComIAgileObject || iid == iidComINoMarshal {
				*(*uintptr)(comPtr(out)) = 0
				return comENoInterface
			}
			*(*uintptr)(comPtr(out)) = this
			extURIRef(this, 1)
			return comSOK
		}),
		syscall.NewCallback(func(this uintptr) uintptr { return uintptr(extURIRef(this, 1)) }),
		syscall.NewCallback(func(this uintptr) uintptr { return uintptr(extURIRef(this, -1)) }),
		syscall.NewCallback(func(this, sender, args uintptr) uintptr {
			extURIMu.Lock()
			h := extURIHandlers[this]
			extURIMu.Unlock()
			if h != nil {
				h.fn(sender, args)
			}
			return comSOK
		}),
	}
}

func extURIRef(this uintptr, delta int32) int32 {
	extURIMu.Lock()
	defer extURIMu.Unlock()
	h := extURIHandlers[this]
	if h == nil {
		return 0
	}
	h.refs += delta
	if h.refs <= 0 {
		delete(extURIHandlers, this)
		return 0
	}
	return h.refs
}

func newExtURIHandler(fn func(sender, args uintptr)) uintptr {
	h := &extURIHandler{vtbl: &extURIVtbl, refs: 1, fn: fn}
	p := uintptr(unsafe.Pointer(h))
	extURIMu.Lock()
	extURIHandlers[p] = h
	extURIMu.Unlock()
	return p
}

//go:nosplit
func comPtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

//go:uintptrescapes
func wvComCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(comPtr(obj))
	fn := *(*uintptr)(unsafe.Add(comPtr(vtbl), slot*int(unsafe.Sizeof(uintptr(0)))))
	var a [8]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}

func takeCoTaskMemString(p uintptr) string {
	if p == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(p)
	const maxLen = 4096
	u16 := unsafe.Slice((*uint16)(comPtr(p)), maxLen)
	n := 0
	for n < len(u16) && u16[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(u16[:n])
}

// attachPhoneSecurityExternalSchemeBlocker hooks WebView2's
// ICoreWebView2_18::LaunchingExternalUriScheme so external client protocols
// like qqmusic:// are always canceled without showing the OS "Open QQ Music?"
// prompt, while notifying onExternal with the blocked URI.
func attachPhoneSecurityExternalSchemeBlocker(pg *mygo.Page, onExternal func(rawURL string)) func() {
	if pg == nil {
		return nil
	}
	rawWV := pg.NativeHandle()
	if rawWV == 0 {
		return nil
	}
	var wv18 uintptr
	hr := wvComCall(rawWV, 0, uintptr(unsafe.Pointer(&iidCoreWebView2_18)), uintptr(unsafe.Pointer(&wv18)))
	if int32(hr) < 0 || wv18 == 0 {
		return nil
	}
	h := newExtURIHandler(func(_, args uintptr) {
		if args == 0 {
			return
		}
		// Cancel the external protocol launch immediately to suppress WebView2's OS prompt.
		wvComCall(args, extURIPutCancel, 1)
		var uriPtr uintptr
		if int32(wvComCall(args, extURIGetURI, uintptr(unsafe.Pointer(&uriPtr)))) >= 0 {
			if raw := takeCoTaskMemString(uriPtr); raw != "" && onExternal != nil {
				onExternal(raw)
			}
		}
	})
	var token int64
	hr = wvComCall(wv18, wv18AddLaunchingExternalUriScheme, h, uintptr(unsafe.Pointer(&token)))
	// Release our initial ref; WebView2 holds its own ref if add succeeded.
	wvComCall(h, 2)
	if int32(hr) < 0 {
		wvComCall(wv18, 2)
		return nil
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			wvComCall(wv18, wv18RemoveLaunchingExternalUriScheme, uintptr(token))
			wvComCall(wv18, 2)
		})
	}
}
