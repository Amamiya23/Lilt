package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"

	"lilt/internal/localmusic"
	"lilt/internal/qqmusic"
)

// artwork is a cover, decoded and ready to draw, with what the player
// derives from it: its color, and a blurred copy to fill a backdrop.
type artwork struct {
	bmp      *ui.Bitmap
	backdrop *ui.Bitmap
	tint     style.Color // the cover's most vivid color
	data     []byte      // the same encoded data the bitmap keeps to restore its pixels
	restore  func() (image.Image, error)
	ready    artNeeds // which derived resources have been made
	failed   bool
	used     time.Time // when it was last asked for
	size     int       // the bytes it keeps: its data, and the backdrop's pixels
}

type artNeeds uint8

const (
	artCover    artNeeds = 0
	artTint     artNeeds = 1
	artBlur     artNeeds = 2
	artBackdrop          = artTint | artBlur
)

// A request's needs can grow while it waits or fetches the encoded cover.
type artRequest struct {
	url    string
	base   *artwork
	want   atomic.Uint32
	queued bool
}

type coverDiskCache interface {
	LookupCover(url string) ([]byte, bool)
	KeepCover(url string, data []byte) bool
	DropCover(url string)
}

// artCache loads covers on goroutines and keeps them, up to artLimit
// bytes: their pixels on the GPU while they show, and on the CPU only
// their data, which takes a fraction of the pixels. Its methods run on
// the main thread; post runs a function there.
type artCache struct {
	art map[string]*artwork
	// gone are the covers dropped, for as long as something else holds
	// them: Now Playing keeps the cover it shows, which comes back as it
	// was rather than loading again.
	gone         map[string]weak.Pointer[artwork]
	busy         map[string]*artRequest
	queue        []*artRequest // least to most recently requested
	dropped      map[string]struct{}
	active       int
	failed       map[string]*artwork
	watches      map[string]*artWatch
	diskWrites   chan struct{}
	pinnedURL    string
	pinnedArt    *artwork
	post         func(func())
	fetch        func(string) ([]byte, error)
	disk         coverDiskCache
	offlineCover func(url string) ([]byte, bool)
	release      func(*ui.Bitmap)
	now          func() time.Time
	size         int // the bytes the covers in art keep
	limit        int
}

type artWatch struct {
	revision *ui.Signal[uint64]
	refs     int
}

const (
	artWorkers      = 8
	artPendingLimit = 48
	artFailedLimit  = 128
	artDiskWorkers  = 4
)

// artLimit budgets encoded cover data and backdrop pixels; decoded pixels,
// GPU textures and covers held outside the cache are not included.
const artLimit = 24 << 20

// maxArtDecodeSide caps decoded bitmap dimensions for covers whose server URL
// cannot be resized (such as playlist or avatar images), matching the largest
// QQ Music cover bucket without inflating GPU textures to multi-megapixel sizes.
const maxArtDecodeSide = 800

// artRetry keeps a transient failure from being requested every frame, without
// caching it forever now that successful covers no longer expire by time.
const artRetry = 5 * time.Minute

func newArtCache(post func(func())) *artCache {
	return &artCache{
		art: map[string]*artwork{}, gone: map[string]weak.Pointer[artwork]{}, busy: map[string]*artRequest{},
		dropped: map[string]struct{}{}, failed: map[string]*artwork{}, watches: map[string]*artWatch{},
		diskWrites: make(chan struct{}, artDiskWorkers), post: post, fetch: qqmusic.Fetch,
		now: time.Now, limit: artLimit,
	}
}

// watchURL returns a readiness signal for a mounted consumer. Release the
// subscription on cleanup. The signal stays valid across cache eviction.
func (c *artCache) watchURL(url string) (*ui.Signal[uint64], func()) {
	w := c.watches[url]
	if w == nil {
		w = &artWatch{revision: ui.NewSignal(uint64(0))}
		c.watches[url] = w
	}
	w.refs++
	return w.revision, func() {
		w.refs--
		if w.refs == 0 {
			delete(c.watches, url)
			delete(c.dropped, url)
		}
	}
}

func (c *artCache) publishURL(url string) {
	if w := c.watches[url]; w != nil {
		w.revision.Set(w.revision.Peek() + 1)
	}
}

// add keeps a cover, notifies mounted watchers of key, and trims least recently
// used entries once the cache exceeds its limit.
func (c *artCache) add(key string, a *artwork) {
	c.insert(key, a)
	c.publishURL(key)
}

// insert stores a cover without writing reactive signals, so read-only memo
// lookups can safely revive weak entries from c.gone.
func (c *artCache) insert(key string, a *artwork) {
	delete(c.dropped, key)
	if a.failed {
		c.addFailure(key, a)
		return
	}
	if old := c.art[key]; old != nil {
		c.size -= old.size
	}
	c.art[key] = a
	delete(c.gone, key)
	delete(c.failed, key)
	c.size += a.size
	c.trim()
}

func (c *artCache) addFailure(key string, a *artwork) {
	var oldest string
	for url, failure := range c.failed {
		if a.used.Sub(failure.used) >= artRetry {
			delete(c.failed, url)
		} else if oldest == "" || failure.used.Before(c.failed[oldest].used) {
			oldest = url
		}
	}
	if len(c.failed) >= artFailedLimit && c.failed[key] == nil {
		delete(c.failed, oldest)
	}
	c.failed[key] = a
}

func (c *artCache) trim() {
	if c.size <= c.limit {
		return
	}
	for key, p := range c.gone {
		if p.Value() == nil {
			delete(c.gone, key)
		}
	}
	keys := make([]string, 0, len(c.art))
	for key := range c.art {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(x, y string) int { return c.art[x].used.Compare(c.art[y].used) })
	for _, key := range keys {
		if c.size <= c.limit*3/4 {
			break
		}
		a := c.art[key]
		delete(c.art, key)
		c.size -= a.size
		c.gone[key] = weak.Make(a)
	}
}

// get returns the shared cover once the requested resources are ready.
// Plain images need no color measurement or separately decoded image.
func (c *artCache) get(url string, need artNeeds) *artwork {
	if url == "" {
		return nil
	}
	now := c.now()
	if a := c.failed[url]; a != nil {
		if now.Sub(a.used) < artRetry {
			return a
		}
		delete(c.failed, url)
	}
	a := c.art[url]
	if a == nil {
		a = c.gone[url].Value()
		delete(c.gone, url)
		if a != nil {
			a.used = now
			c.insert(url, a)
		}
	}
	if a != nil {
		a.used = now
		if a.ready&need == need {
			return a
		}
	}
	if request := c.busy[url]; request != nil {
		request.want.Or(uint32(need))
		if request.queued {
			i := slices.Index(c.queue, request)
			copy(c.queue[i:], c.queue[i+1:])
			c.queue[len(c.queue)-1] = request
		}
		return nil
	}
	if a != nil {
		need &^= a.ready
	}
	c.load(url, a, need)
	return nil
}

func (c *artCache) load(url string, a *artwork, need artNeeds) {
	delete(c.dropped, url)
	request := &artRequest{url: url, base: a, queued: true}
	request.want.Store(uint32(need))
	c.busy[url] = request
	if len(c.queue) == artPendingLimit {
		evicted := c.queue[0]
		delete(c.busy, evicted.url)
		if c.watches[evicted.url] != nil {
			if c.dropped == nil {
				c.dropped = map[string]struct{}{}
			}
			c.dropped[evicted.url] = struct{}{}
		}
		copy(c.queue, c.queue[1:])
		c.queue[len(c.queue)-1] = request
	} else {
		c.queue = append(c.queue, request)
	}
	c.pump()
}

func (c *artCache) pump() {
	for c.active < artWorkers && len(c.queue) > 0 {
		i := len(c.queue) - 1
		request := c.queue[i]
		c.queue[i] = nil
		c.queue = c.queue[:i]
		request.queued = false
		c.active++
		c.start(request)
	}
	if len(c.queue) == 0 && c.active < artWorkers && len(c.dropped) > 0 {
		budget := artWorkers - c.active
		for url := range c.dropped {
			if budget <= 0 {
				break
			}
			delete(c.dropped, url)
			if c.watches[url] != nil && c.busy[url] == nil && c.art[url] == nil {
				c.publishURL(url)
				budget--
			}
		}
	}
}

func (c *artCache) start(request *artRequest) {
	url, a := request.url, request.base
	var ready artNeeds
	var data []byte
	if a != nil {
		ready, data = a.ready, a.data
	}
	fetch, disk, offline := c.fetch, c.disk, c.offlineCover
	go func() {
		var result *artwork
		var err error
		if a == nil {
			if _, _, local := localmusic.ParseLocalCoverURL(url); local {
				localData, readErr := localmusic.ReadLocalCoverURL(url)
				if readErr == nil {
					result, err = decodeArt(localData, artNeeds(request.want.Load()))
				} else {
					err = readErr
				}
			} else {
				served := false
				if offline != nil && (strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")) {
					if cached, ok := offline(url); ok && len(cached) > 0 {
						result, err = decodeArt(cached, artNeeds(request.want.Load()))
						if err == nil {
							served = true
						} else {
							result, err = nil, nil
						}
					}
				}
				if !served {
					if disk != nil {
						if cached, ok := disk.LookupCover(url); ok {
							result, err = decodeArt(cached, artNeeds(request.want.Load()))
							if err != nil {
								disk.DropCover(url)
							}
						}
					}
					if result == nil {
						data, err = fetch(url)
						if err == nil {
							result, err = decodeArt(data, artNeeds(request.want.Load()))
							if err == nil {
								c.persist(disk, url, result.data)
							}
						}
					}
				}
			}
		} else {
			result, err = deriveArt(data, artNeeds(request.want.Load())&^ready)
		}
		c.post(func() {
			c.active--
			delete(c.busy, url)
			defer c.pump()
			if err != nil {
				c.add(url, &artwork{failed: true, used: c.now()})
				return
			}
			if a == nil {
				a = result
				a.used = c.now()
				c.insert(url, a)
				if url == c.pinnedURL {
					c.pinnedArt = a
				} else {
					// Let the first frame and its smaller copies upload before
					// dropping pixels; encoded data can restore them as before.
					c.scheduleRelease(url, a)
				}
			} else {
				if result.ready&artTint != 0 {
					a.tint = result.tint
				}
				if result.ready&artBlur != 0 {
					a.backdrop = result.backdrop
				}
				a.ready |= result.ready
				a.size += result.size
				if c.art[url] == a {
					c.size += result.size
					c.trim()
				} else {
					c.insert(url, a)
				}
			}
			if missing := artNeeds(request.want.Load()) &^ a.ready; missing != 0 {
				c.load(url, a, missing)
			}
			c.publishURL(url)
		})
	}()
}

// Disk caching is best effort. A slow disk cannot queue retained cover bytes
// behind a busy writer or hold up the decoded cover's UI publication.
func (c *artCache) persist(disk coverDiskCache, url string, data []byte) {
	if disk == nil {
		return
	}
	select {
	case c.diskWrites <- struct{}{}:
		go func() {
			defer func() { <-c.diskWrites }()
			disk.KeepCover(url, data)
		}()
	default:
	}
}

// artRelease is how long a cover keeps its pixels once loaded: past the
// frame that first shows it, and the smaller copies it shows from there.
const artRelease = 500 * time.Millisecond

// pin keeps the active track's decoded cover pixels warm so opening Now
// Playing does not synchronously re-decode the artwork inside present.
func (c *artCache) pin(url string) {
	if c.pinnedURL == url {
		if url != "" && c.pinnedArt == nil {
			c.pinnedArt = c.art[url]
		}
		return
	}
	prev := c.pinnedArt
	prevURL := c.pinnedURL
	c.pinnedURL = url
	c.pinnedArt = nil
	if url != "" {
		c.pinnedArt = c.art[url]
	}
	if prev != nil && prev.bmp != nil && prevURL != url {
		c.scheduleRelease(prevURL, prev)
	}
}

func (c *artCache) scheduleRelease(url string, a *artwork) {
	if c.release != nil {
		c.release(a.bmp)
		return
	}
	bmp, restore := a.bmp, a.restore
	time.AfterFunc(artRelease, func() {
		mygo.RunOnMain(func() {
			if c.pinnedURL == url && c.pinnedArt == a {
				return
			}
			if restore != nil {
				bmp.ReleasePixelsWith(restore)
				return
			}
			bmp.ReleasePixels()
		})
	})
}

// decodeArt keeps the bitmap's compressed restore source. Derived resources
// share one app-side decode and use the same still frame as the bitmap.
func decodeArt(b []byte, need artNeeds) (*artwork, error) {
	b = stillCover(b)
	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(b))
	oversized := cfgErr == nil && (cfg.Width > maxArtDecodeSide || cfg.Height > maxArtDecodeSide)
	restore := func() (image.Image, error) { return decodeImage(b) }
	if need == artCover {
		var (
			bmp *ui.Bitmap
			err error
		)
		if oversized {
			bmp, err = ui.DecodeBitmapScaled(b, maxArtDecodeSide)
		} else {
			bmp, err = ui.DecodeBitmap(b)
		}
		if err != nil {
			return nil, err
		}
		a := &artwork{bmp: bmp, data: b, size: len(b)}
		if oversized {
			a.restore = restore
		}
		return a, nil
	}
	img, err := decodeImage(b)
	if err != nil {
		return nil, err
	}
	a := deriveFromImage(img, need)
	if oversized {
		bmp, err := ui.DecodeBitmapScaled(b, maxArtDecodeSide)
		if err != nil {
			return nil, err
		}
		a.bmp = bmp
	} else {
		a.bmp = ui.NewBitmap(img)
	}
	a.data, a.restore, a.size = b, restore, len(b)+a.size
	return a, nil
}

func deriveArt(data []byte, need artNeeds) (*artwork, error) {
	if need == artCover {
		return &artwork{ready: need}, nil
	}
	// All cached data has already been reduced to a still image.
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return deriveFromImage(img, need), nil
}

func deriveFromImage(img image.Image, need artNeeds) *artwork {
	a := &artwork{ready: need}
	if need&artTint != 0 {
		a.tint = dominantColor(img)
	}
	if need&artBlur != 0 {
		blurred := blurImage(img)
		a.backdrop = ui.NewBitmap(blurred)
		a.size = len(blurred.Pix)
	}
	return a
}

func fetchImage(url string) (image.Image, error) {
	b, err := qqmusic.Fetch(url)
	if err != nil {
		return nil, err
	}
	return decodeImage(b)
}

func decodeImage(b []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(stillCover(b)))
	return img, err
}

// stillCover returns the data of a cover that the decoders read. Some
// covers are animated WebP, whatever their name says, which they cannot:
// those show their first frame.
func stillCover(b []byte) []byte {
	if still := firstWebPFrame(b); still != nil {
		return still
	}
	return b
}

// firstWebPFrame returns the first frame of an animated WebP as a still
// WebP of its own, or nil if b is not one.
func firstWebPFrame(b []byte) []byte {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return nil
	}
	chunk := func(b []byte) (name string, body, rest []byte, ok bool) {
		if len(b) < 8 {
			return "", nil, nil, false
		}
		n := int(binary.LittleEndian.Uint32(b[4:8]))
		if n > len(b)-8 {
			return "", nil, nil, false
		}
		end := min(len(b), 8+n+n&1)
		return string(b[:4]), b[8 : 8+n], b[end:], true
	}
	riff := func(chunks ...[]byte) []byte {
		body := []byte("WEBP")
		for _, c := range chunks {
			body = append(body, c...)
		}
		out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body)))
		return append(out, body...)
	}
	for rest := b[12:]; ; {
		name, body, next, ok := chunk(rest)
		if !ok {
			return nil
		}
		rest = next
		if name != "ANMF" || len(body) < 16 {
			continue
		}
		// A frame: where it sits, its size, how long it shows, then its
		// image as the chunks of a still WebP, its alpha first if any.
		w, h := body[6:9], body[9:12]
		frame := body[16:]
		var alpha []byte
		for len(frame) > 0 {
			name, _, after, ok := chunk(frame)
			if !ok {
				return nil
			}
			whole := frame[:len(frame)-len(after)]
			switch name {
			case "ALPH":
				alpha = whole
			case "VP8L":
				return riff(whole)
			case "VP8 ":
				if alpha == nil {
					return riff(whole)
				}
				// Alpha needs the extended header, which carries the size.
				vp8x := []byte{'V', 'P', '8', 'X', 10, 0, 0, 0, 0x10, 0, 0, 0}
				vp8x = append(append(vp8x, w...), h...)
				return riff(vp8x, alpha, whole)
			}
			frame = after
		}
		return nil
	}
}

// shrink averages img down to n×n pixels.
func shrink(img image.Image, n int) *image.RGBA {
	b := img.Bounds()
	rgba64, _ := img.(image.RGBA64Image)
	out := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			x0, x1 := b.Min.X+x*b.Dx()/n, b.Min.X+(x+1)*b.Dx()/n
			y0, y1 := b.Min.Y+y*b.Dy()/n, b.Min.Y+(y+1)*b.Dy()/n
			var r, g, bl, cnt uint32
			for yy := y0; yy < max(y1, y0+1); yy += max(1, (y1-y0)/4) {
				for xx := x0; xx < max(x1, x0+1); xx += max(1, (x1-x0)/4) {
					var cr, cg, cb uint32
					if rgba64 != nil {
						p := rgba64.RGBA64At(xx, yy)
						cr, cg, cb = uint32(p.R), uint32(p.G), uint32(p.B)
					} else {
						cr, cg, cb, _ = img.At(xx, yy).RGBA()
					}
					r, g, bl, cnt = r+cr>>8, g+cg>>8, bl+cb>>8, cnt+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / cnt), uint8(g / cnt), uint8(bl / cnt), 255})
		}
	}
	return out
}

// dominantColor returns the most vivid color that covers much of img: the
// hue that its saturated pixels share most, at their mean.
func dominantColor(img image.Image) style.Color {
	small := shrink(img, 24)
	const buckets = 18
	var weight [buckets]float64
	var sum [buckets][3]float64
	var gray [3]float64
	for i := 0; i < len(small.Pix); i += 4 {
		r, g, b := float64(small.Pix[i])/255, float64(small.Pix[i+1])/255, float64(small.Pix[i+2])/255
		h, s, v := hsv(r, g, b)
		gray[0], gray[1], gray[2] = gray[0]+r, gray[1]+g, gray[2]+b
		w := s * s * v
		if s < 0.15 || v < 0.15 {
			continue
		}
		k := int(h/360*buckets) % buckets
		weight[k] += w
		sum[k][0], sum[k][1], sum[k][2] = sum[k][0]+r*w, sum[k][1]+g*w, sum[k][2]+b*w
	}
	best := 0
	for k := range weight {
		if weight[k] > weight[best] {
			best = k
		}
	}
	if weight[best] < 2 {
		n := float64(len(small.Pix) / 4)
		return style.RGB(uint8(gray[0]/n*255), uint8(gray[1]/n*255), uint8(gray[2]/n*255))
	}
	w := weight[best]
	return style.RGB(uint8(sum[best][0]/w*255), uint8(sum[best][1]/w*255), uint8(sum[best][2]/w*255))
}

func hsv(r, g, b float64) (h, s, v float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	v = mx
	if mx == 0 {
		return 0, 0, 0
	}
	s = (mx - mn) / mx
	d := mx - mn
	switch {
	case d == 0:
		h = 0
	case mx == r:
		h = math.Mod((g-b)/d, 6) * 60
	case mx == g:
		h = ((b-r)/d + 2) * 60
	default:
		h = ((r-g)/d + 4) * 60
	}
	if h < 0 {
		h += 360
	}
	return h, s, v
}

const backdropBlurSize = 96

var blurScratch = sync.Pool{New: func() any {
	return new([2][backdropBlurSize * backdropBlurSize][3]float64)
}}

// blurImage softens cover details for the Now Playing backdrop.
func blurImage(img image.Image) *image.RGBA {
	const n = backdropBlurSize
	small := shrink(img, n)
	scratch := blurScratch.Get().(*[2][n * n][3]float64)
	defer blurScratch.Put(scratch)
	px, tmp := scratch[0][:], scratch[1][:]
	for i := range px {
		r, g, b := float64(small.Pix[4*i]), float64(small.Pix[4*i+1]), float64(small.Pix[4*i+2])
		l := 0.3*r + 0.59*g + 0.11*b
		px[i] = [3]float64{l + (r-l)*1.25, l + (g-l)*1.25, l + (b-l)*1.25}
	}
	for range 3 {
		boxBlur(px, tmp, n, 7)
	}
	for i, p := range px {
		for c := range 3 {
			small.Pix[4*i+c] = uint8(math.Max(0, math.Min(255, math.Round(p[c]))))
		}
	}
	return small
}

// boxBlur blurs px of n×n pixels by a box of radius r, across then down,
// clamping at the edges.
func boxBlur(px, tmp [][3]float64, n, r int) {
	at := func(i int) int { return max(0, min(n-1, i)) }
	for y := range n {
		for x := range n {
			var s [3]float64
			for k := -r; k <= r; k++ {
				p := px[y*n+at(x+k)]
				s[0], s[1], s[2] = s[0]+p[0], s[1]+p[1], s[2]+p[2]
			}
			d := float64(2*r + 1)
			tmp[y*n+x] = [3]float64{s[0] / d, s[1] / d, s[2] / d}
		}
	}
	for y := range n {
		for x := range n {
			var s [3]float64
			for k := -r; k <= r; k++ {
				p := tmp[at(y+k)*n+x]
				s[0], s[1], s[2] = s[0]+p[0], s[1]+p[1], s[2]+p[2]
			}
			d := float64(2*r + 1)
			px[y*n+x] = [3]float64{s[0] / d, s[1] / d, s[2] / d}
		}
	}
}
