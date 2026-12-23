package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
)

// windowsIcons lists the Windows ICO outputs and their shared 1024x1024 sources.
var windowsIcons = []struct {
	source, output string
	dev            bool
}{
	{"resources/icon.png", "assets/icon/AppIcon.ico", false},
	{"resources/icon-dev.png", "assets/icon/AppIcon-dev.ico", true},
}

// windowsIconSizes covers 100%, 125%, 150%, and 200% Windows DPI scales from
// title bar / Explorer list (16-24) through taskbar (24-48) to large tiles.
var windowsIconSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

// windowsDIBMaxSize encodes sizes up to 64x64 as 32-bit BGRA DIB bitmaps for
// broad Shell / NSIS compatibility, and larger sizes (128, 256) as PNG.
const windowsDIBMaxSize = 64

type icoFrame struct {
	size int
	img  *image.NRGBA
}

// opticalProfile tunes Lilt's turntable proportions for small Windows sizes
// (16-48 px) so the vinyl disc, center label, spindle hole, and tonearm stay
// legible instead of turning muddy under naive downsampling.
type opticalProfile struct {
	vinylX, vinylY float64
	vinylR         float64
	labelR         float64
	holeR          float64
	armWidth       float64
	pivotX, pivotY float64
	pivotR         float64
	pivotDotR      float64
	headX, headY   float64
	headHalfW      float64
	headHalfL      float64
	sheenAlpha     float64
	sheenWidth     float64
	grooveRadii    []float64
	grooveWidth    float64
	grooveAlpha    float64
	shadowAlpha    float64
	armShadowAlpha float64
}

func profileForSize(size int) opticalProfile {
	switch {
	case size <= 16:
		return opticalProfile{
			vinylX: 400, vinylY: 564, vinylR: 376,
			labelR: 164, holeR: 58,
			armWidth: 108,
			pivotX:   810, pivotY: 242, pivotR: 110, pivotDotR: 50,
			headX: 656, headY: 604, headHalfW: 54, headHalfL: 72,
			sheenAlpha: 0, sheenWidth: 0,
			shadowAlpha: 0.08, armShadowAlpha: 0.14,
		}
	case size <= 20:
		return opticalProfile{
			vinylX: 404, vinylY: 560, vinylR: 372,
			labelR: 158, holeR: 52,
			armWidth: 98,
			pivotX:   814, pivotY: 240, pivotR: 105, pivotDotR: 47,
			headX: 654, headY: 605, headHalfW: 53, headHalfL: 70,
			sheenAlpha: 0, sheenWidth: 0,
			shadowAlpha: 0.10, armShadowAlpha: 0.15,
		}
	case size <= 24:
		return opticalProfile{
			vinylX: 406, vinylY: 558, vinylR: 370,
			labelR: 152, holeR: 46,
			armWidth: 92,
			pivotX:   816, pivotY: 238, pivotR: 101, pivotDotR: 44,
			headX: 652, headY: 606, headHalfW: 52, headHalfL: 69,
			sheenAlpha: 0.24, sheenWidth: 32,
			shadowAlpha: 0.12, armShadowAlpha: 0.16,
		}
	case size <= 32:
		return opticalProfile{
			vinylX: 408, vinylY: 556, vinylR: 367,
			labelR: 146, holeR: 41,
			armWidth: 84,
			pivotX:   818, pivotY: 236, pivotR: 96, pivotDotR: 41,
			headX: 650, headY: 606, headHalfW: 51, headHalfL: 68,
			sheenAlpha: 0.36, sheenWidth: 28,
			shadowAlpha: 0.14, armShadowAlpha: 0.18,
		}
	case size <= 40:
		return opticalProfile{
			vinylX: 409, vinylY: 555, vinylR: 365,
			labelR: 142, holeR: 38,
			armWidth: 80,
			pivotX:   820, pivotY: 235, pivotR: 94, pivotDotR: 39,
			headX: 649, headY: 607, headHalfW: 50.5, headHalfL: 68,
			sheenAlpha: 0.42, sheenWidth: 25,
			grooveRadii: []float64{262}, grooveWidth: 16, grooveAlpha: 0.30,
			shadowAlpha: 0.15, armShadowAlpha: 0.19,
		}
	default: // 48
		return opticalProfile{
			vinylX: 410, vinylY: 555, vinylR: 364,
			labelR: 138, holeR: 35,
			armWidth: 76,
			pivotX:   820, pivotY: 235, pivotR: 93, pivotDotR: 38,
			headX: 648, headY: 607, headHalfW: 50, headHalfL: 68,
			sheenAlpha: 0.46, sheenWidth: 24,
			grooveRadii: []float64{312, 224}, grooveWidth: 14, grooveAlpha: 0.36,
			shadowAlpha: 0.15, armShadowAlpha: 0.20,
		}
	}
}

func generateWindowsICO(source, output string, dev bool) error {
	src, err := decodeMasterIcon(source)
	if err != nil {
		return err
	}
	frames := buildWindowsFrames(src, dev)
	data, err := encodeICO(frames)
	if err != nil {
		return err
	}
	return os.WriteFile(output, data, 0o644)
}

func buildWindowsFrames(src image.Image, dev bool) []icoFrame {
	frames := make([]icoFrame, len(windowsIconSizes))
	for i, size := range windowsIconSizes {
		var img *image.NRGBA
		if size <= 48 {
			img = renderWindowsSmall(size, dev)
		} else {
			img = scaleIcon(src, size)
		}
		frames[i] = icoFrame{size: size, img: img}
	}
	return frames
}

func scaleIcon(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}

// encodeICO writes a Windows .ico container with 32-bit DIB payloads for
// <= windowsDIBMaxSize and PNG payloads for larger entries.
func encodeICO(frames []icoFrame) ([]byte, error) {
	payloads := make([][]byte, len(frames))
	for i, f := range frames {
		if f.size <= windowsDIBMaxSize {
			payloads[i] = encodeDIB(f.img)
			continue
		}
		var p bytes.Buffer
		if err := png.Encode(&p, f.img); err != nil {
			return nil, err
		}
		payloads[i] = p.Bytes()
	}

	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(frames))})
	offset := uint32(6 + 16*len(frames))
	for i, f := range frames {
		dim := byte(f.size)
		if f.size >= 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&out, binary.LittleEndian, [2]uint16{1, 32})
		_ = binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(len(payloads[i])), offset})
		offset += uint32(len(payloads[i]))
	}
	for _, p := range payloads {
		out.Write(p)
	}
	return out.Bytes(), nil
}

// encodeDIB encodes img as a 32-bit BGRA ICO DIB (40-byte BITMAPINFOHEADER,
// bottom-up XOR BGRA pixels, and bottom-up 1-bpp AND transparency mask).
func encodeDIB(img *image.NRGBA) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	xorBytes := w * h * 4
	andStride := ((w + 31) / 32) * 4
	andBytes := andStride * h

	out := make([]byte, 40+xorBytes+andBytes)
	le := binary.LittleEndian
	le.PutUint32(out[0:], 40)
	le.PutUint32(out[4:], uint32(w))
	le.PutUint32(out[8:], uint32(h*2)) // XOR + AND combined height
	le.PutUint16(out[12:], 1)          // planes
	le.PutUint16(out[14:], 32)         // bit count
	le.PutUint32(out[16:], 0)          // BI_RGB
	le.PutUint32(out[20:], uint32(xorBytes+andBytes))

	xorOff := 40
	andOff := 40 + xorBytes
	for y := 0; y < h; y++ {
		srcY := b.Min.Y + (h - 1 - y)
		rowXOR := xorOff + y*w*4
		rowAND := andOff + y*andStride
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(b.Min.X+x, srcY)
			p := rowXOR + x*4
			if c.A == 0 {
				out[rowAND+x/8] |= 1 << (7 - uint(x%8))
			} else {
				out[p+0] = c.B
				out[p+1] = c.G
				out[p+2] = c.R
				out[p+3] = c.A
			}
		}
	}
	return out
}

type vec2 struct{ x, y float64 }

type rgbaF struct{ r, g, b, a float64 } // premultiplied alpha in [0, 1]

func rgbHex(r, g, b uint8, a float64) rgbaF {
	return rgbaF{
		r: float64(r) / 255 * a,
		g: float64(g) / 255 * a,
		b: float64(b) / 255 * a,
		a: a,
	}
}

func lerpRGB(c0, c1 [3]uint8, t float64) rgbaF {
	t = clamp01(t)
	return rgbaF{
		r: (float64(c0[0])*(1-t) + float64(c1[0])*t) / 255,
		g: (float64(c0[1])*(1-t) + float64(c1[1])*t) / 255,
		b: (float64(c0[2])*(1-t) + float64(c1[2])*t) / 255,
		a: 1,
	}
}

func over(dst, src rgbaF) rgbaF {
	inv := 1 - src.a
	return rgbaF{
		r: src.r + dst.r*inv,
		g: src.g + dst.g*inv,
		b: src.b + dst.b*inv,
		a: src.a + dst.a*inv,
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func gradT(p, a, b vec2) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	return clamp01(((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy))
}

// buildArmPolyline discretizes the tonearm SVG path (M820 245 V420 Q820 465 785 500 L665 602)
// with an optional offset for the arm's drop shadow.
func buildArmPolyline(p0, p1, ctrl, p2, p3 vec2) []vec2 {
	const steps = 12
	pts := make([]vec2, 0, steps+3)
	pts = append(pts, p0, p1)
	for i := 1; i <= steps; i++ {
		t := float64(i) / steps
		u := 1 - t
		pts = append(pts, vec2{
			x: u*u*p1.x + 2*u*t*ctrl.x + t*t*p2.x,
			y: u*u*p1.y + 2*u*t*ctrl.y + t*t*p2.y,
		})
	}
	pts = append(pts, p3)
	return pts
}

func distSegment(p, a, b vec2) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := clamp01(((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

func distPolyline(p vec2, pts []vec2) float64 {
	best := math.Inf(1)
	for i := 0; i < len(pts)-1; i++ {
		if d := distSegment(p, pts[i], pts[i+1]); d < best {
			best = d
		}
	}
	return best
}

func distRoundRect(p vec2, cx, cy, halfW, halfH, r float64) float64 {
	qx := math.Abs(p.x-cx) - (halfW - r)
	qy := math.Abs(p.y-cy) - (halfH - r)
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - r
}

// distHeadshell computes the signed distance to the 45°-rotated cartridge with
// rounded bottom-left corners and crisp top-right edge matching b-turntable-final.svg.
func distHeadshell(p vec2, cx, cy, halfW, halfL float64) float64 {
	const invSqrt2 = 0.7071067811865475
	dx, dy := p.x-cx, p.y-cy
	u := (dx + dy) * invSqrt2
	v := (-dx + dy) * invSqrt2
	r := 22.0
	if v < 0 {
		r = 6.0
	}
	qx := math.Abs(u) - (halfW - r)
	qy := math.Abs(v) - (halfL - r)
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - r
}

// distArc computes the distance to a circular arc between angles a0 and a1
// (in radians, a0 < a1) around center c with radius r.
func distArc(p, c vec2, r, a0, a1 float64) float64 {
	ang := math.Atan2(p.y-c.y, p.x-c.x)
	if ang >= a0 && ang <= a1 {
		return math.Abs(math.Hypot(p.x-c.x, p.y-c.y) - r)
	}
	p0 := vec2{c.x + r*math.Cos(a0), c.y + r*math.Sin(a0)}
	p1 := vec2{c.x + r*math.Cos(a1), c.y + r*math.Sin(a1)}
	return min(math.Hypot(p.x-p0.x, p.y-p0.y), math.Hypot(p.x-p1.x, p.y-p1.y))
}

// renderWindowsSmall rasterizes an optically tuned Lilt icon at size x size
// using 8x8 supersampling in premultiplied color space.
func renderWindowsSmall(size int, dev bool) *image.NRGBA {
	prof := profileForSize(size)
	cardStart, cardEnd := [3]uint8{0xD6, 0xF1, 0xDF}, [3]uint8{0x30, 0xA4, 0x6C}
	if dev {
		cardStart, cardEnd = [3]uint8{0xEE, 0xF1, 0xF0}, [3]uint8{0xFF, 0xEE, 0x9C}
	}

	armShiftX := prof.pivotX - 820
	armShiftY := prof.pivotY - 235
	armPts := buildArmPolyline(
		vec2{820 + armShiftX, 245 + armShiftY},
		vec2{820 + armShiftX, 420 + armShiftY},
		vec2{820 + armShiftX, 465 + armShiftY},
		vec2{785 + armShiftX, 500 + armShiftY},
		vec2{prof.headX + 18, prof.headY - 5},
	)
	armShadowPts := make([]vec2, len(armPts))
	for i, pt := range armPts {
		armShadowPts[i] = vec2{pt.x + 12, pt.y + 18}
	}

	vinylC := vec2{prof.vinylX, prof.vinylY}
	vinylShadowC := vec2{prof.vinylX + 14, prof.vinylY + 16}
	pivotC := vec2{prof.pivotX, prof.pivotY}

	// Sheen arc angles matching b-turntable-final.svg relative to (410, 555).
	const (
		arc1Start = -2.981
		arc1End   = -2.138
		arc2Start = 0.246
		arc2End   = 1.011
	)
	sheenR := prof.vinylR * (299.0 / 363.0)

	const samples = 8
	invSamples2 := 1.0 / (samples * samples)
	scale := 1024.0 / float64(size)

	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var acc rgbaF
			for sy := 0; sy < samples; sy++ {
				py := (float64(y) + (float64(sy)+0.5)/samples) * scale
				for sx := 0; sx < samples; sx++ {
					px := (float64(x) + (float64(sx)+0.5)/samples) * scale
					p := vec2{px, py}

					// Clip to rounded icon card.
					if distRoundRect(p, 512, 512, 512, 512, 216) > 0 {
						continue
					}

					// 1. Background card gradient.
					col := lerpRGB(cardStart, cardEnd, gradT(p, vec2{88, 64}, vec2{940, 960}))

					// 2. Subtle vinyl drop shadow.
					if prof.shadowAlpha > 0 && math.Hypot(p.x-vinylShadowC.x, p.y-vinylShadowC.y) <= prof.vinylR+14 {
						col = over(col, rgbHex(0x19, 0x3B, 0x2D, prof.shadowAlpha))
					}

					// 3. Vinyl disc with radial gradient.
					dv := math.Hypot(p.x-vinylC.x, p.y-vinylC.y)
					if dv <= prof.vinylR {
						rv := clamp01(math.Hypot(p.x-322, p.y-414) / 511.0)
						var vc rgbaF
						if rv <= 0.92 {
							vc = lerpRGB([3]uint8{0x37, 0x3B, 0x39}, [3]uint8{0x17, 0x19, 0x18}, rv/0.92)
						} else {
							vc = lerpRGB([3]uint8{0x17, 0x19, 0x18}, [3]uint8{0x10, 0x12, 0x11}, (rv-0.92)/0.08)
						}
						col = vc

						// Simplified concentric grooves at 40-48px for smooth transition to 64px.
						if prof.grooveAlpha > 0 {
							halfG := prof.grooveWidth / 2
							for _, gr := range prof.grooveRadii {
								if math.Abs(dv-gr) <= halfG {
									col = over(col, rgbHex(0x63, 0x70, 0x6B, prof.grooveAlpha))
									break
								}
							}
						}

						// Optional specular sheen arcs (24px+).
						if prof.sheenAlpha > 0 {
							halfW := prof.sheenWidth / 2
							if distArc(p, vinylC, sheenR, arc1Start, arc1End) <= halfW ||
								distArc(p, vinylC, sheenR, arc2Start, arc2End) <= halfW {
								col = over(col, rgbHex(0xAD, 0xB5, 0xB2, prof.sheenAlpha))
							}
						}

						// Center yellow label & spindle hole.
						if dv <= prof.labelR {
							col = lerpRGB([3]uint8{0xFF, 0xEE, 0x9C}, [3]uint8{0xFF, 0xC5, 0x3D},
								gradT(p, vec2{292, 450}, vec2{532, 672}))
							if dv <= prof.holeR {
								col = rgbHex(0x1A, 0x21, 0x1E, 1)
							}
						}
					}

					// 4. Tonearm drop shadow.
					if prof.armShadowAlpha > 0 && distPolyline(p, armShadowPts) <= prof.armWidth/2 {
						col = over(col, rgbHex(0x19, 0x3B, 0x2D, prof.armShadowAlpha))
					}

					// 5. Tonearm tube & pivot base.
					armGrad := lerpRGB([3]uint8{0xFF, 0xFF, 0xFF}, [3]uint8{0xE6, 0xE9, 0xE8},
						gradT(p, vec2{625, 230}, vec2{842, 620}))
					if distPolyline(p, armPts) <= prof.armWidth/2 {
						col = armGrad
					}
					dp := math.Hypot(p.x-pivotC.x, p.y-pivotC.y)
					if dp <= prof.pivotR {
						col = armGrad
						if dp <= prof.pivotDotR {
							col = rgbHex(0xFF, 0xC5, 0x3D, 1)
						}
					}

					// 6. Headshell cartridge.
					if distHeadshell(p, prof.headX, prof.headY, prof.headHalfW, prof.headHalfL) <= 0 {
						col = rgbHex(0xFF, 0xC5, 0x3D, 1)
					}

					acc.r += col.r
					acc.g += col.g
					acc.b += col.b
					acc.a += col.a
				}
			}

			a := acc.a * invSamples2
			if a <= 0 {
				continue
			}
			r := clamp01((acc.r * invSamples2) / a)
			g := clamp01((acc.g * invSamples2) / a)
			b := clamp01((acc.b * invSamples2) / a)
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(r * 255)),
				G: uint8(math.Round(g * 255)),
				B: uint8(math.Round(b * 255)),
				A: uint8(math.Round(clamp01(a) * 255)),
			})
		}
	}
	return dst
}

// writeWindowsPreview writes a side-by-side comparison sheet (naive CatmullRom
// downsampling vs optically tuned Windows ICO frames, over light and dark
// taskbars, at both 1x and zoomed scale) into dir.
func writeWindowsPreview(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, ic := range windowsIcons {
		src, err := decodeMasterIcon(ic.source)
		if err != nil {
			return err
		}
		frames := buildWindowsFrames(src, ic.dev)
		sheet := buildComparisonSheet(src, frames)
		name := "windows-ico-compare.png"
		if ic.dev {
			name = "windows-ico-dev-compare.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := png.Encode(f, sheet); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// buildComparisonSheet arranges 4 horizontal bands over light (#F3F3F3) and
// dark (#202020) backgrounds:
//   Row 1: naive CatmullRom 1x   | Row 2: optical ICO 1x
//   Row 3: naive CatmullRom zoom | Row 4: optical ICO zoom (small sizes zoomed 4x)
func buildComparisonSheet(src image.Image, frames []icoFrame) *image.NRGBA {
	smallSizes := []int{16, 20, 24, 32, 40, 48, 64}
	frameBySize := make(map[int]*image.NRGBA, len(frames))
	for _, f := range frames {
		frameBySize[f.size] = f.img
	}

	const pad, gap, zoom = 24, 18, 4
	// Compute width based on zoomed small sizes (16..48) + 64 at 2x.
	zoomFor := func(s int) int {
		if s <= 48 {
			return zoom
		}
		return 2
	}
	rowW := pad
	for _, s := range smallSizes {
		rowW += s*zoomFor(s) + gap
	}
	rowW += pad - gap

	band1H := 64 + 2*pad
	bandZoomH := 48*zoom + 2*pad
	// Two themes (light, dark) x (1x naive, 1x optical, zoom naive, zoom optical).
	totalH := 2 * (2*band1H + 2*bandZoomH)
	out := image.NewNRGBA(image.Rect(0, 0, rowW, totalH))

	themes := []color.NRGBA{
		{0xF3, 0xF3, 0xF3, 0xFF}, // Windows 11 light taskbar
		{0x20, 0x20, 0x20, 0xFF}, // Windows 11 dark taskbar
	}
	y := 0
	for _, bg := range themes {
		// 1x naive, 1x optical
		for _, optical := range []bool{false, true} {
			draw.Draw(out, image.Rect(0, y, rowW, y+band1H), image.NewUniform(bg), image.Point{}, draw.Src)
			x := pad
			for _, s := range smallSizes {
				img := scaleIcon(src, s)
				if optical {
					img = frameBySize[s]
				}
				slotW := s * zoomFor(s)
				atX := x + (slotW-s)/2
				atY := y + (band1H-s)/2
				draw.Draw(out, image.Rect(atX, atY, atX+s, atY+s), img, image.Point{}, draw.Over)
				x += slotW + gap
			}
			y += band1H
		}
		// zoomed naive, zoomed optical (nearest-neighbor pixel enlargement so exact pixels are visible)
		for _, optical := range []bool{false, true} {
			draw.Draw(out, image.Rect(0, y, rowW, y+bandZoomH), image.NewUniform(bg), image.Point{}, draw.Src)
			x := pad
			for _, s := range smallSizes {
				img := scaleIcon(src, s)
				if optical {
					img = frameBySize[s]
				}
				z := zoomFor(s)
				w := s * z
				atY := y + (bandZoomH-w)/2
				blitZoom(out, img, x, atY, z)
				x += w + gap
			}
			y += bandZoomH
		}
	}
	return out
}

func blitZoom(dst, src *image.NRGBA, ox, oy, zoom int) {
	b := src.Bounds()
	for sy := 0; sy < b.Dy(); sy++ {
		for sx := 0; sx < b.Dx(); sx++ {
			c := src.NRGBAAt(b.Min.X+sx, b.Min.Y+sy)
			if c.A == 0 {
				continue
			}
			for dy := 0; dy < zoom; dy++ {
				for dx := 0; dx < zoom; dx++ {
					px, py := ox+sx*zoom+dx, oy+sy*zoom+dy
					bg := dst.NRGBAAt(px, py)
					a := float64(c.A) / 255
					mix := func(fg, bg uint8) uint8 {
						return uint8(math.Round(float64(fg)*a + float64(bg)*(1-a)))
					}
					dst.SetNRGBA(px, py, color.NRGBA{
						R: mix(c.R, bg.R),
						G: mix(c.G, bg.G),
						B: mix(c.B, bg.B),
						A: 255,
					})
				}
			}
		}
	}
}

func decodeMasterIcon(source string) (image.Image, error) {
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	if src.Bounds().Dx() != 1024 || src.Bounds().Dy() != 1024 {
		return nil, fmt.Errorf("%s: artwork must be 1024x1024", source)
	}
	return src, nil
}
