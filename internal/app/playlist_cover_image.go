package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxPlaylistCoverFileBytes = 20 << 20   // 20 MiB
	maxPlaylistCoverPixels    = 40_000_000 // 40 MP decompression-bomb guard
	maxPlaylistCoverDim       = 16384
	maxPlaylistCoverSide      = 600
	playlistCoverJPEGQuality  = 90
)

type preparedPlaylistCover struct {
	filename    string
	mime        string
	data        []byte
	preview     *image.RGBA
	uploadedURL string
}

func preparePlaylistCoverFile(path string) (*preparedPlaylistCover, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("无法读取所选图片文件")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxPlaylistCoverFileBytes+1))
	if err != nil {
		return nil, errors.New("读取图片文件失败")
	}
	if len(raw) == 0 {
		return nil, errors.New("所选图片文件为空")
	}
	if len(raw) > maxPlaylistCoverFileBytes {
		return nil, errors.New("图片文件过大，请选择 20 MB 以内的图片")
	}
	return preparePlaylistCoverBytes(raw, filepath.Base(path))
}

func preparePlaylistCoverBytes(raw []byte, filename string) (*preparedPlaylistCover, error) {
	if len(raw) == 0 {
		return nil, errors.New("所选图片文件为空")
	}
	if len(raw) > maxPlaylistCoverFileBytes {
		return nil, errors.New("图片文件过大，请选择 20 MB 以内的图片")
	}
	orientation := jpegEXIFOrientation(raw)
	still := stillCover(raw)

	cfg, _, err := image.DecodeConfig(bytes.NewReader(still))
	if err != nil {
		return nil, errors.New("无法解析图片，请选择 JPG、PNG 或 WebP 格式")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.New("图片尺寸无效")
	}
	if cfg.Width > maxPlaylistCoverDim || cfg.Height > maxPlaylistCoverDim || int64(cfg.Width)*int64(cfg.Height) > maxPlaylistCoverPixels {
		return nil, errors.New("图片分辨率过大，请选择较小尺寸的图片")
	}

	img, _, err := image.Decode(bytes.NewReader(still))
	if err != nil {
		return nil, errors.New("无法解析图片，请选择 JPG、PNG 或 WebP 格式")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("图片尺寸无效")
	}

	// Center-crop to a 1:1 square and downscale first (invariant under all 8
	// dihedral EXIF orientations), then orient the <=600x600 result cheaply.
	side := min(w, h)
	cropX := bounds.Min.X + (w-side)/2
	cropY := bounds.Min.Y + (h-side)/2
	cropRect := image.Rect(cropX, cropY, cropX+side, cropY+side)

	targetSide := min(side, maxPlaylistCoverSide)
	dst := image.NewRGBA(image.Rect(0, 0, targetSide, targetSide))
	// Fill white background so transparent PNG/WebP areas stay clean in JPEG.
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)

	if side == targetSide {
		draw.Draw(dst, dst.Bounds(), img, cropRect.Min, draw.Over)
	} else {
		// Flatten cropped region over white first so CatmullRom avoids dark alpha fringes.
		flat := image.NewRGBA(image.Rect(0, 0, side, side))
		draw.Draw(flat, flat.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), img, cropRect.Min, draw.Over)
		draw.CatmullRom.Scale(dst, dst.Bounds(), flat, flat.Bounds(), draw.Src, nil)
	}

	if orientation > 1 && orientation <= 8 {
		dst = applyEXIFOrientation(dst, orientation)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: playlistCoverJPEGQuality}); err != nil {
		return nil, errors.New("封面图片编码失败")
	}
	base := strings.TrimSuffix(filename, filepath.Ext(filename))
	if strings.TrimSpace(base) == "" {
		base = "cover"
	}
	return &preparedPlaylistCover{
		filename: base + ".jpg",
		mime:     "image/jpeg",
		data:     buf.Bytes(),
		preview:  dst,
	}, nil
}

// jpegEXIFOrientation reads the TIFF IFD0 Orientation tag (0x0112) from a JPEG APP1 segment.
// Returns 1 when absent or non-JPEG.
func jpegEXIFOrientation(raw []byte) int {
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(raw) {
		if raw[i] != 0xFF {
			return 1
		}
		for i < len(raw) && raw[i] == 0xFF {
			i++
		}
		if i >= len(raw) {
			return 1
		}
		marker := raw[i]
		i++
		if marker == 0xD9 || marker == 0xDA { // EOI or SOS
			return 1
		}
		if marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 {
			continue
		}
		if i+2 > len(raw) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(raw[i : i+2]))
		if segLen < 2 || i+segLen > len(raw) {
			return 1
		}
		seg := raw[i+2 : i+segLen]
		i += segLen
		if marker != 0xE1 || len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
			continue
		}
		tiff := seg[6:]
		var bo binary.ByteOrder
		switch string(tiff[:2]) {
		case "II":
			bo = binary.LittleEndian
		case "MM":
			bo = binary.BigEndian
		default:
			return 1
		}
		if bo.Uint16(tiff[2:4]) != 42 {
			return 1
		}
		ifdOff := int(bo.Uint32(tiff[4:8]))
		if ifdOff < 8 || ifdOff+2 > len(tiff) {
			return 1
		}
		count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
		pos := ifdOff + 2
		for n := 0; n < count && pos+12 <= len(tiff); n++ {
			tag := bo.Uint16(tiff[pos : pos+2])
			typ := bo.Uint16(tiff[pos+2 : pos+4])
			cnt := bo.Uint32(tiff[pos+4 : pos+8])
			if tag == 0x0112 && typ == 3 && cnt == 1 {
				val := int(bo.Uint16(tiff[pos+8 : pos+10]))
				if val >= 1 && val <= 8 {
					return val
				}
				return 1
			}
			pos += 12
		}
		return 1
	}
	return 1
}

func applyEXIFOrientation(src image.Image, orientation int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstW, dstH := w, h
	if orientation >= 5 && orientation <= 8 {
		dstW, dstH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2: // flip horizontal
				dx, dy = w-1-x, y
			case 3: // rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // flip vertical
				dx, dy = x, h-1-y
			case 5: // transpose
				dx, dy = y, x
			case 6: // rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // transverse
				dx, dy = h-1-y, w-1-x
			case 8: // rotate 270 CW
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}
