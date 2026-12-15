//go:build windows && (amd64 || arm64)

package audio

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Windows plays through WASAPI in shared or exclusive mode on the default or
// selected output, reopened when the endpoint or configuration changes. Every
// call on an active session runs on the output's thread, locked, in COM's
// multithreaded apartment.

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

type propertyKey struct {
	fmtid guid
	pid   uint32
}

type propVariant struct {
	vt         uint16
	wReserved1 uint16
	wReserved2 uint16
	wReserved3 uint16
	val        uintptr
	pad        uintptr
}

type wasapiSampleFormat uint8

const (
	sampleFormatFloat32 wasapiSampleFormat = iota
	sampleFormatInt32
	sampleFormatInt24In32
	sampleFormatInt24
	sampleFormatInt16
)

var (
	clsidMMDeviceEnumerator   = guid{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidIUnknown               = guid{0x00000000, 0x0000, 0x0000, [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIMMNotificationClient  = guid{0x7991eec9, 0x7e89, 0x4d85, [8]byte{0x83, 0x90, 0x6c, 0x70, 0x3c, 0xec, 0x60, 0xc0}}
	iidIMMDeviceEnumerator    = guid{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidIAudioClient           = guid{0x1cb9ad4c, 0xdbfa, 0x4c32, [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	iidIAudioRenderClient     = guid{0xf294acfc, 0x3146, 0x4483, [8]byte{0xa7, 0xbf, 0xad, 0xdc, 0xa7, 0xc2, 0x60, 0xe2}}
	ksDataFormatSubtypePCM    = guid{0x00000001, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	ksDataFormatSubtypeFloat  = guid{0x00000003, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	pkeyDeviceFriendlyName    = propertyKey{guid{0xa45c254e, 0xdf1c, 0x4efd, [8]byte{0x80, 0x20, 0x67, 0xd1, 0x46, 0xa8, 0x50, 0xe0}}, 14}
	ole32                           = syscall.NewLazyDLL("ole32.dll")
	kernel32                        = syscall.NewLazyDLL("kernel32.dll")
	avrt                            = syscall.NewLazyDLL("avrt.dll")
	procCoInitializeEx              = ole32.NewProc("CoInitializeEx")
	procCoUninitialize              = ole32.NewProc("CoUninitialize")
	procCoCreateInstance            = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree               = ole32.NewProc("CoTaskMemFree")
	procPropVariantClear            = ole32.NewProc("PropVariantClear")
	procCreateEventW                = kernel32.NewProc("CreateEventW")
	procCloseHandle                 = kernel32.NewProc("CloseHandle")
	procAvSetMmThreadCharacteristicsW = avrt.NewProc("AvSetMmThreadCharacteristicsW")
	procAvRevertMmThreadCharacteristics = avrt.NewProc("AvRevertMmThreadCharacteristics")
	comInitialized                  bool
	errDefaultDeviceChanged         = errors.New("audio: the default output changed")
	errDeviceUnavailable            = errors.New("audio: the selected output is unavailable")
	errAudioClientUnresponded       = errors.New("audio: the audio client stopped asking for frames")

	endpointWatchOnce  sync.Once
	endpointWatchReady atomic.Bool
	defaultDeviceSeq   atomic.Uint64
	endpointStateSeq   atomic.Uint64
	devNotifyCh        = make(chan struct{}, 1)
	endpointPinner     runtime.Pinner
	endpointVtbl       [8]uintptr
	endpointClient     struct {
		vtbl uintptr
	}
)

const eNoInterface = 0x80004002

func signalEndpointNotify() {
	select {
	case devNotifyCh <- struct{}{}:
	default:
	}
}

func ensureEndpointWatcher() {
	endpointWatchOnce.Do(func() {
		endpointVtbl = [8]uintptr{
			syscall.NewCallback(func(this uintptr, riid *guid, ppv *uintptr) uintptr {
				if riid != nil && (*riid == iidIUnknown || *riid == iidIMMNotificationClient) {
					*ppv = this
					return 0
				}
				if ppv != nil {
					*ppv = 0
				}
				return eNoInterface
			}),
			syscall.NewCallback(func(uintptr) uintptr { return 1 }),
			syscall.NewCallback(func(uintptr) uintptr { return 1 }),
			syscall.NewCallback(func(uintptr, uintptr, uint32) uintptr {
				endpointStateSeq.Add(1)
				signalEndpointNotify()
				return 0
			}),
			syscall.NewCallback(func(uintptr, uintptr) uintptr {
				endpointStateSeq.Add(1)
				signalEndpointNotify()
				return 0
			}),
			syscall.NewCallback(func(uintptr, uintptr) uintptr {
				endpointStateSeq.Add(1)
				signalEndpointNotify()
				return 0
			}),
			syscall.NewCallback(func(_ uintptr, flow, role int32, _ uintptr) uintptr {
				if flow == eRender && role == eConsole {
					defaultDeviceSeq.Add(1)
					signalEndpointNotify()
				}
				return 0
			}),
			syscall.NewCallback(func(uintptr, uintptr, uintptr) uintptr { return 0 }),
		}
		endpointPinner.Pin(&endpointVtbl[0])
		endpointClient.vtbl = uintptr(unsafe.Pointer(&endpointVtbl[0]))
		endpointPinner.Pin(&endpointClient)

		ready := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
			if failed(hr) && uint32(hr) != rpcEChangedMode {
				close(ready)
				return
			}
			var enumerator uintptr
			if hr := callCoCreateInstanceEnumerator(&enumerator); failed(hr) {
				close(ready)
				return
			}
			if hr := comCall(enumerator, 6, uintptr(unsafe.Pointer(&endpointClient))); !failed(hr) {
				endpointWatchReady.Store(true)
			}
			close(ready)

			var timer *time.Timer
			var timerCh <-chan time.Time
			for {
				select {
				case <-devNotifyCh:
					if timer == nil {
						timer = time.NewTimer(120 * time.Millisecond)
						timerCh = timer.C
					} else {
						if !timer.Stop() {
							select {
							case <-timer.C:
							default:
							}
						}
						timer.Reset(120 * time.Millisecond)
					}
				case <-timerCh:
					timer = nil
					timerCh = nil
					notifyStatusChange()
				}
			}
		}()
		<-ready
	})
}

type waveFormatExtensible struct {
	formatTag      uint16
	channels       uint16
	samplesPerSec  uint32
	avgBytesPerSec uint32
	blockAlign     uint16
	bitsPerSample  uint16
	size           uint16
	validBits      uint16
	channelMask    uint32
	subFormat      guid
}

const (
	clsctxAll                       = 0x17
	coinitMultithreaded             = 0
	coinitApartmentThreaded         = 2
	rpcEChangedMode                 = 0x80010106
	eRender                         = 0
	eConsole                        = 0
	deviceStateActive               = 0x00000001
	stgmRead                        = 0
	vtLPWSTR                        = 31
	waveFormatPCMTag                = 1
	waveFormatExtensibleTag         = 0xfffe
	speakerFrontLeft                = 0x1
	speakerFrontRight               = 0x2
	audclntShareModeShared          = 0
	audclntShareModeExclusive       = 1
	audclntStreamFlagsEventCB       = 0x00040000
	audclntStreamFlagsNoPersist     = 0x00080000
	audclntStreamFlagsAutoConvert   = 0x80000000
	audclntStreamFlagsSRCQuality    = 0x08000000
	audclntErrDeviceInUse           = 0x8889000a
	audclntErrExclusiveNotAllowed   = 0x8889000e
	audclntErrBufferSizeNotAligned  = 0x88890019
	waitObject0                     = 0
)

// comCall calls method i of the COM interface obj. Pointers converted to
// uintptr in the call stay valid until it returns (go:uintptrescapes),
// which moves what they point to, and args, to the heap: write calls
// syscall.SyscallN and method instead.
//
//go:uintptrescapes
func comCall(obj uintptr, i int, args ...uintptr) uintptr {
	var a [16]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(method(obj, i), a[:n+1]...)
	return r
}

// method returns the address of method i of the COM interface obj, to
// call with syscall.SyscallN, obj first. SyscallN keeps pointers
// converted to uintptr in its call valid without moving them to the heap
// (go:uintptrkeepalive), so such a call allocates nothing.
func method(obj uintptr, i int) uintptr {
	vtbl := *(*uintptr)(native(obj))
	return *(*uintptr)(unsafe.Add(native(vtbl), i*int(unsafe.Sizeof(uintptr(0)))))
}

// native converts a native address to a pointer.
func native(addr uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&addr)) }

func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

func hresult(what string, hr uintptr) error {
	return fmt.Errorf("audio: %s failed (HRESULT %#08x)", what, uint32(hr))
}

func release(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

func deviceIDString(dev uintptr) (string, error) {
	var p *uint16
	if hr := comCall(dev, 5, uintptr(unsafe.Pointer(&p))); failed(hr) {
		return "", hresult("IMMDevice.GetId", hr)
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return utf16PtrToString(p), nil
}

func deviceFriendlyName(dev uintptr) string {
	var store uintptr
	if hr := comCall(dev, 4, stgmRead, uintptr(unsafe.Pointer(&store))); failed(hr) {
		return ""
	}
	defer release(store)
	var pv propVariant
	if hr := comCall(store, 5, uintptr(unsafe.Pointer(&pkeyDeviceFriendlyName)), uintptr(unsafe.Pointer(&pv))); failed(hr) {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
	if pv.vt != vtLPWSTR || pv.val == 0 {
		return ""
	}
	return utf16PtrToString((*uint16)(unsafe.Pointer(pv.val)))
}

func endpointState(dev uintptr) (uint32, error) {
	var st uint32
	if hr := comCall(dev, 6, uintptr(unsafe.Pointer(&st))); failed(hr) {
		return 0, hresult("IMMDevice.GetState", hr)
	}
	return st, nil
}

func listOutputDevices() ([]OutputDevice, error) {
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	uninit := !failed(hr)
	if failed(hr) && uint32(hr) != rpcEChangedMode {
		return nil, hresult("CoInitializeEx", hr)
	}
	if uninit {
		defer procCoUninitialize.Call()
	}

	var enumerator uintptr
	if hr := callCoCreateInstanceEnumerator(&enumerator); failed(hr) {
		return nil, hresult("CoCreateInstance(MMDeviceEnumerator)", hr)
	}
	defer release(enumerator)

	defID, _ := defaultID(enumerator)

	var collection uintptr
	if hr := comCall(enumerator, 3, eRender, deviceStateActive, uintptr(unsafe.Pointer(&collection))); failed(hr) {
		return nil, hresult("IMMDeviceEnumerator.EnumAudioEndpoints", hr)
	}
	defer release(collection)

	var count uint32
	if hr := comCall(collection, 3, uintptr(unsafe.Pointer(&count))); failed(hr) {
		return nil, hresult("IMMDeviceCollection.GetCount", hr)
	}
	devices := make([]OutputDevice, 0, count)
	for i := uint32(0); i < count; i++ {
		var dev uintptr
		if hr := comCall(collection, 4, uintptr(i), uintptr(unsafe.Pointer(&dev))); failed(hr) {
			continue
		}
		id, err := deviceIDString(dev)
		name := deviceFriendlyName(dev)
		release(dev)
		if err != nil || id == "" {
			continue
		}
		if name == "" {
			name = id
		}
		devices = append(devices, OutputDevice{
			ID:      id,
			Name:    name,
			Default: id == defID,
		})
	}
	return devices, nil
}

func callCoCreateInstanceEnumerator(out *uintptr) uintptr {
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(out)),
	)
	return hr
}

type wasapiDevice struct {
	enumerator, dev, client, render uintptr
	event                           uintptr
	mmcssHandle                     uintptr
	frames                          uint32 // the client's buffer
	requestedID                     string
	id                              string // the opened device's endpoint ID
	name                            string
	exclusive                       bool
	sampleFmt                       wasapiSampleFormat
	bits                            int
	defaultSeq                      uint64
	stateSeq                        uint64
	checked                         time.Time
}

func (d *wasapiDevice) status() (int, bool, string, string) {
	return d.bits, d.exclusive, d.id, d.name
}

func (d *wasapiDevice) bufferFrames() int {
	if d.exclusive {
		return int(d.frames)
	}
	return 0
}

// defaultID returns the endpoint ID of the default output.
func defaultID(enumerator uintptr) (string, error) {
	var dev uintptr
	if hr := comCall(enumerator, 4, eRender, eConsole, uintptr(unsafe.Pointer(&dev))); failed(hr) {
		if uint32(hr) == 0x80070490 { // E_NOTFOUND
			return "", errors.New("audio: no audio output")
		}
		return "", hresult("GetDefaultAudioEndpoint", hr)
	}
	defer release(dev)
	return deviceIDString(dev)
}

func openDevice(ahead time.Duration, rate int) (device, int, int, error) {
	return openDeviceWithConfig(ahead, rate, "", false)
}

func openDeviceWithConfig(ahead time.Duration, rate int, deviceID string, exclusive bool) (device, int, int, error) {
	ensureEndpointWatcher()
	if !comInitialized {
		// COM is initialized per thread: run's goroutine keeps this one.
		runtime.LockOSThread()
		// S_FALSE, already initialized, succeeds as well.
		if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); failed(hr) {
			runtime.UnlockOSThread()
			return nil, 0, 0, hresult("CoInitializeEx", hr)
		}
		comInitialized = true
	}
	d := &wasapiDevice{requestedID: deviceID, exclusive: exclusive}
	if err := d.open(ahead, rate); err != nil {
		d.close()
		return nil, 0, 0, err
	}
	chunk := max(2, rate/100)
	if exclusive && d.frames > 0 {
		chunk = int(d.frames)
	}
	return d, chunk, rate, nil
}

type exclusiveCandidate struct {
	fmt       waveFormatExtensible
	sampleFmt wasapiSampleFormat
	bits      int
}

func exclusiveCandidates(rate int) []exclusiveCandidate {
	ext := func(bits, valid uint16, sub guid, sf wasapiSampleFormat) exclusiveCandidate {
		align := uint16(channels) * (bits / 8)
		return exclusiveCandidate{
			fmt: waveFormatExtensible{
				formatTag:      waveFormatExtensibleTag,
				channels:       channels,
				samplesPerSec:  uint32(rate),
				avgBytesPerSec: uint32(rate) * uint32(align),
				blockAlign:     align,
				bitsPerSample:  bits,
				size:           22,
				validBits:      valid,
				channelMask:    speakerFrontLeft | speakerFrontRight,
				subFormat:      sub,
			},
			sampleFmt: sf,
			bits:      int(valid),
		}
	}
	return []exclusiveCandidate{
		ext(32, 32, ksDataFormatSubtypePCM, sampleFormatInt32),
		ext(32, 24, ksDataFormatSubtypePCM, sampleFormatInt24In32),
		ext(24, 24, ksDataFormatSubtypePCM, sampleFormatInt24),
		ext(32, 32, ksDataFormatSubtypeFloat, sampleFormatFloat32),
		ext(16, 16, ksDataFormatSubtypePCM, sampleFormatInt16),
		{
			fmt: waveFormatExtensible{
				formatTag:      waveFormatPCMTag,
				channels:       channels,
				samplesPerSec:  uint32(rate),
				avgBytesPerSec: uint32(rate) * channels * 2,
				blockAlign:     channels * 2,
				bitsPerSample:  16,
				size:           0,
			},
			sampleFmt: sampleFormatInt16,
			bits:      16,
		},
	}
}

func (d *wasapiDevice) selectExclusiveFormat(rate int) (waveFormatExtensible, error) {
	for _, c := range exclusiveCandidates(rate) {
		hr := comCall(d.client, 7, audclntShareModeExclusive, uintptr(unsafe.Pointer(&c.fmt)), 0)
		if hr == 0 {
			d.sampleFmt = c.sampleFmt
			d.bits = c.bits
			return c.fmt, nil
		}
	}
	return waveFormatExtensible{}, fmt.Errorf("audio: exclusive mode unsupported at %d Hz", rate)
}

func (d *wasapiDevice) activateClient() error {
	if hr := comCall(d.dev, 3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&d.client))); failed(hr) {
		return hresult("IMMDevice.Activate", hr)
	}
	return nil
}

func (d *wasapiDevice) open(ahead time.Duration, rate int) error {
	if hr := callCoCreateInstanceEnumerator(&d.enumerator); failed(hr) {
		return hresult("CoCreateInstance(MMDeviceEnumerator)", hr)
	}
	if d.requestedID != "" {
		utf16ID, err := syscall.UTF16PtrFromString(d.requestedID)
		if err != nil {
			return err
		}
		if hr := comCall(d.enumerator, 5, uintptr(unsafe.Pointer(utf16ID)), uintptr(unsafe.Pointer(&d.dev))); failed(hr) {
			if uint32(hr) == 0x80070490 {
				return errDeviceUnavailable
			}
			return hresult("IMMDeviceEnumerator.GetDevice", hr)
		}
		if st, err := endpointState(d.dev); err != nil || st != deviceStateActive {
			return errDeviceUnavailable
		}
	} else {
		if hr := comCall(d.enumerator, 4, eRender, eConsole, uintptr(unsafe.Pointer(&d.dev))); failed(hr) {
			if uint32(hr) == 0x80070490 { // E_NOTFOUND
				return errors.New("audio: no audio output")
			}
			return hresult("GetDefaultAudioEndpoint", hr)
		}
	}
	id, err := deviceIDString(d.dev)
	if err != nil {
		return err
	}
	d.id = id
	d.name = deviceFriendlyName(d.dev)
	if err := d.activateClient(); err != nil {
		return err
	}

	if d.exclusive {
		if err := d.initExclusive(rate); err != nil {
			return err
		}
	} else {
		if err := d.initShared(ahead, rate); err != nil {
			return err
		}
	}

	if hr := comCall(d.client, 4, uintptr(unsafe.Pointer(&d.frames))); failed(hr) {
		return hresult("IAudioClient.GetBufferSize", hr)
	}
	if hr := comCall(d.client, 14, uintptr(unsafe.Pointer(&iidIAudioRenderClient)), uintptr(unsafe.Pointer(&d.render))); failed(hr) {
		return hresult("IAudioClient.GetService", hr)
	}
	ev, _, err := procCreateEventW.Call(0, 0, 0, 0)
	if ev == 0 {
		return fmt.Errorf("audio: CreateEvent failed: %v", err)
	}
	d.event = ev
	if hr := comCall(d.client, 13, d.event); failed(hr) {
		return hresult("IAudioClient.SetEventHandle", hr)
	}
	if d.exclusive {
		// Prime the first exclusive buffer with silence before Start so event swaps stay aligned.
		var data unsafe.Pointer
		if hr := comCall(d.render, 3, uintptr(d.frames), uintptr(unsafe.Pointer(&data))); failed(hr) {
			return hresult("IAudioRenderClient.GetBuffer", hr)
		}
		clear(unsafe.Slice((*byte)(data), int(d.frames)*channels*d.bytesPerSample()))
		if hr := comCall(d.render, 4, uintptr(d.frames), 0); failed(hr) {
			return hresult("IAudioRenderClient.ReleaseBuffer", hr)
		}
	}
	if hr := comCall(d.client, 10); failed(hr) {
		return hresult("IAudioClient.Start", hr)
	}
	d.enableMMCSS()
	d.defaultSeq = defaultDeviceSeq.Load()
	d.stateSeq = endpointStateSeq.Load()
	d.checked = time.Now()
	return nil
}

func (d *wasapiDevice) enableMMCSS() {
	taskName, err := syscall.UTF16PtrFromString("Pro Audio")
	if err != nil {
		return
	}
	var taskIndex uint32
	if h, _, _ := procAvSetMmThreadCharacteristicsW.Call(uintptr(unsafe.Pointer(taskName)), uintptr(unsafe.Pointer(&taskIndex))); h != 0 {
		d.mmcssHandle = h
	}
}

func (d *wasapiDevice) initShared(ahead time.Duration, rate int) error {
	f := waveFormatExtensible{
		formatTag:      waveFormatExtensibleTag,
		channels:       channels,
		samplesPerSec:  uint32(rate),
		avgBytesPerSec: uint32(rate * channels * 4),
		blockAlign:     channels * 4,
		bitsPerSample:  32,
		size:           22,
		validBits:      32,
		channelMask:    speakerFrontLeft | speakerFrontRight,
		subFormat:      ksDataFormatSubtypeFloat,
	}
	d.sampleFmt = sampleFormatFloat32
	d.bits = 32
	// ahead, converted to the device's format by WASAPI's resampler.
	duration := uintptr(ahead / 100) // in 100 ns
	flags := uintptr(audclntStreamFlagsEventCB | audclntStreamFlagsNoPersist | audclntStreamFlagsAutoConvert | audclntStreamFlagsSRCQuality)
	if hr := comCall(d.client, 3, audclntShareModeShared, flags, duration, 0, uintptr(unsafe.Pointer(&f)), 0); failed(hr) {
		return hresult("IAudioClient.Initialize", hr)
	}
	return nil
}

func (d *wasapiDevice) initExclusive(rate int) error {
	f, err := d.selectExclusiveFormat(rate)
	if err != nil {
		return err
	}
	var defaultPeriod, minPeriod int64
	if hr := comCall(d.client, 9, uintptr(unsafe.Pointer(&defaultPeriod)), uintptr(unsafe.Pointer(&minPeriod))); failed(hr) {
		return hresult("IAudioClient.GetDevicePeriod", hr)
	}
	period := max(defaultPeriod, minPeriod)
	if period <= 0 {
		period = 100000 // 10 ms fallback
	}
	flags := uintptr(audclntStreamFlagsEventCB | audclntStreamFlagsNoPersist)
	hr := comCall(d.client, 3, audclntShareModeExclusive, flags, uintptr(period), uintptr(period), uintptr(unsafe.Pointer(&f)), 0)
	if uint32(hr) == audclntErrBufferSizeNotAligned {
		var alignedFrames uint32
		if hr2 := comCall(d.client, 4, uintptr(unsafe.Pointer(&alignedFrames))); failed(hr2) {
			return hresult("IAudioClient.GetBufferSize", hr2)
		}
		aligned := uintptr(math.Round(10000000.0 * float64(alignedFrames) / float64(rate)))
		release(d.client)
		d.client = 0
		if err := d.activateClient(); err != nil {
			return err
		}
		hr = comCall(d.client, 3, audclntShareModeExclusive, flags, aligned, aligned, uintptr(unsafe.Pointer(&f)), 0)
	}
	if failed(hr) {
		switch uint32(hr) {
		case audclntErrDeviceInUse:
			return errors.New("audio: exclusive output is already in use by another app")
		case audclntErrExclusiveNotAllowed:
			return errors.New("audio: exclusive mode is disabled in Windows sound settings")
		}
		return hresult("IAudioClient.Initialize(Exclusive)", hr)
	}
	return nil
}

func (d *wasapiDevice) bytesPerSample() int {
	switch d.sampleFmt {
	case sampleFormatInt16:
		return 2
	case sampleFormatInt24:
		return 3
	default:
		return 4
	}
}

func (d *wasapiDevice) write(samples []float32) error {
	if d.exclusive {
		return d.writeExclusive(samples)
	}
	return d.writeShared(samples)
}

func (d *wasapiDevice) writeShared(samples []float32) error {
	n := uint32(len(samples) / channels)
	deadline := time.Now().Add(time.Second)
	// Called on every write: through syscall.SyscallN, not comCall, so
	// padding and data stay on the stack.
	for {
		var padding uint32
		if hr, _, _ := syscall.SyscallN(method(d.client, 6), d.client, uintptr(unsafe.Pointer(&padding))); failed(hr) {
			return hresult("IAudioClient.GetCurrentPadding", hr)
		}
		if padding <= d.frames && d.frames-padding >= n {
			break
		}
		if time.Now().After(deadline) {
			return errAudioClientUnresponded
		}
		syscall.WaitForSingleObject(syscall.Handle(d.event), 100)
	}
	var data unsafe.Pointer
	if hr, _, _ := syscall.SyscallN(method(d.render, 3), d.render, uintptr(n), uintptr(unsafe.Pointer(&data))); failed(hr) {
		return hresult("IAudioRenderClient.GetBuffer", hr)
	}
	copy(unsafe.Slice((*float32)(data), len(samples)), samples)
	if hr, _, _ := syscall.SyscallN(method(d.render, 4), d.render, uintptr(n), 0); failed(hr) {
		return hresult("IAudioRenderClient.ReleaseBuffer", hr)
	}
	return d.checkEndpoint()
}

func (d *wasapiDevice) writeExclusive(samples []float32) error {
	remaining := samples
	for len(remaining) > 0 {
		waitRes, _ := syscall.WaitForSingleObject(syscall.Handle(d.event), 1000)
		if waitRes != waitObject0 {
			return errAudioClientUnresponded
		}
		var data unsafe.Pointer
		if hr, _, _ := syscall.SyscallN(method(d.render, 3), d.render, uintptr(d.frames), uintptr(unsafe.Pointer(&data))); failed(hr) {
			return hresult("IAudioRenderClient.GetBuffer", hr)
		}
		take := min(len(remaining), int(d.frames)*channels)
		writeConvertedSamples(data, remaining[:take], int(d.frames), d.sampleFmt, d.bytesPerSample())
		if hr, _, _ := syscall.SyscallN(method(d.render, 4), d.render, uintptr(d.frames), 0); failed(hr) {
			return hresult("IAudioRenderClient.ReleaseBuffer", hr)
		}
		remaining = remaining[take:]
	}
	return d.checkEndpoint()
}

func (d *wasapiDevice) checkEndpoint() error {
	if endpointWatchReady.Load() {
		if d.requestedID != "" {
			seq := endpointStateSeq.Load()
			if seq == d.stateSeq {
				return nil
			}
			d.stateSeq = seq
		} else {
			seq := defaultDeviceSeq.Load()
			if seq == d.defaultSeq {
				return nil
			}
			d.defaultSeq = seq
		}
		return d.verifyEndpoint()
	}
	if time.Since(d.checked) <= 500*time.Millisecond {
		return nil
	}
	d.checked = time.Now()
	return d.verifyEndpoint()
}

func (d *wasapiDevice) verifyEndpoint() error {
	if d.requestedID != "" {
		if st, err := endpointState(d.dev); err != nil || st != deviceStateActive {
			return errDeviceUnavailable
		}
		return nil
	}
	// The default output changing (headphones plugged in, a choice in
	// Settings) moves a shared stream nowhere: open the new one.
	if id, err := defaultID(d.enumerator); err != nil || id != d.id {
		return errDefaultDeviceChanged
	}
	return nil
}

func writeConvertedSamples(dst unsafe.Pointer, samples []float32, totalFrames int, sf wasapiSampleFormat, bps int) {
	totalSamples := totalFrames * channels
	switch sf {
	case sampleFormatFloat32:
		out := unsafe.Slice((*float32)(dst), totalSamples)
		n := copy(out, samples)
		clear(out[n:])
	case sampleFormatInt32:
		out := unsafe.Slice((*int32)(dst), totalSamples)
		for i, s := range samples {
			out[i] = floatToInt32(s)
		}
		clear(out[len(samples):])
	case sampleFormatInt24In32:
		out := unsafe.Slice((*int32)(dst), totalSamples)
		for i, s := range samples {
			out[i] = floatToInt24(s) << 8
		}
		clear(out[len(samples):])
	case sampleFormatInt24:
		out := unsafe.Slice((*byte)(dst), totalSamples*3)
		for i, s := range samples {
			v := uint32(floatToInt24(s))
			off := i * 3
			out[off] = byte(v)
			out[off+1] = byte(v >> 8)
			out[off+2] = byte(v >> 16)
		}
		clear(out[len(samples)*3:])
	case sampleFormatInt16:
		out := unsafe.Slice((*int16)(dst), totalSamples)
		for i, s := range samples {
			out[i] = floatToInt16(s)
		}
		clear(out[len(samples):])
	default:
		clear(unsafe.Slice((*byte)(dst), totalSamples*bps))
	}
}

func floatToInt32(s float32) int32 {
	v := math.Round(float64(s) * 2147483648.0)
	if v >= 2147483647.0 {
		return math.MaxInt32
	}
	if v <= -2147483648.0 {
		return math.MinInt32
	}
	return int32(v)
}

func floatToInt24(s float32) int32 {
	v := math.Round(float64(s) * 8388608.0)
	if v > 8388607.0 {
		return 8388607
	}
	if v < -8388608.0 {
		return -8388608
	}
	return int32(v)
}

func floatToInt16(s float32) int16 {
	v := math.Round(float64(s) * 32768.0)
	if v > 32767.0 {
		return math.MaxInt16
	}
	if v < -32768.0 {
		return math.MinInt16
	}
	return int16(v)
}

func (d *wasapiDevice) close() {
	if d.mmcssHandle != 0 {
		procAvRevertMmThreadCharacteristics.Call(d.mmcssHandle)
		d.mmcssHandle = 0
	}
	if d.client != 0 {
		comCall(d.client, 11)
	}
	release(d.render)
	release(d.client)
	release(d.dev)
	release(d.enumerator)
	d.render, d.client, d.dev, d.enumerator = 0, 0, 0, 0
	if d.event != 0 {
		procCloseHandle.Call(d.event)
		d.event = 0
	}
}

// drain preserves the final queued frames before a natural track transition.
// In exclusive mode, keep the hardware stream open across same-rate tracks
// so USB DACs avoid relay clicks and clock re-lock delays.
func (d *wasapiDevice) drain() (bool, error) {
	if d.exclusive {
		waitRes, _ := syscall.WaitForSingleObject(syscall.Handle(d.event), 1000)
		if waitRes != waitObject0 {
			return false, errAudioClientUnresponded
		}
		var data unsafe.Pointer
		if hr, _, _ := syscall.SyscallN(method(d.render, 3), d.render, uintptr(d.frames), uintptr(unsafe.Pointer(&data))); failed(hr) {
			return false, hresult("IAudioRenderClient.GetBuffer", hr)
		}
		clear(unsafe.Slice((*byte)(data), int(d.frames)*channels*d.bytesPerSample()))
		if hr, _, _ := syscall.SyscallN(method(d.render, 4), d.render, uintptr(d.frames), 0); failed(hr) {
			return false, hresult("IAudioRenderClient.ReleaseBuffer", hr)
		}
		syscall.WaitForSingleObject(syscall.Handle(d.event), 200)
		return false, nil
	}
	deadline := time.Now().Add(time.Second)
	for {
		var padding uint32
		if hr := comCall(d.client, 6, uintptr(unsafe.Pointer(&padding))); failed(hr) {
			return false, hresult("IAudioClient.GetCurrentPadding", hr)
		}
		if padding == 0 {
			return false, nil
		}
		if time.Now().After(deadline) {
			return false, errAudioClientUnresponded
		}
		syscall.WaitForSingleObject(syscall.Handle(d.event), 100)
	}
}
