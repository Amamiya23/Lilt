package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Center-cropping a wide rectangular image produces a capped square JPEG centered on the middle band.
func TestPreparePlaylistCoverCropsAndResizes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 1200; x++ {
			if x >= 200 && x < 1000 {
				img.SetRGBA(x, y, color.RGBA{R: 30, G: 160, B: 80, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 220, G: 20, B: 20, A: 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "wide.png")
	if err := os.WriteFile(path, raw.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := preparePlaylistCoverFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.mime != "image/jpeg" || got.filename != "wide.jpg" {
		t.Fatalf("metadata = %s %s", got.mime, got.filename)
	}
	if got.preview.Bounds().Dx() != maxPlaylistCoverSide || got.preview.Bounds().Dy() != maxPlaylistCoverSide {
		t.Fatalf("preview bounds = %v, want %dx%d", got.preview.Bounds(), maxPlaylistCoverSide, maxPlaylistCoverSide)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(got.data))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != maxPlaylistCoverSide || decoded.Bounds().Dy() != maxPlaylistCoverSide {
		t.Fatalf("encoded JPEG bounds = %v", decoded.Bounds())
	}
	// Center and edge of the center-cropped square should be green, not the clipped red side bars.
	r, g, b, _ := decoded.At(300, 300).RGBA()
	if g <= r || g <= b {
		t.Fatalf("center pixel not green: r=%d g=%d b=%d", r>>8, g>>8, b>>8)
	}
}

// Transparent PNG regions flatten onto white rather than turning black in the output JPEG.
func TestPreparePlaylistCoverFlattensAlphaToWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	// Fully transparent image.
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	got, err := preparePlaylistCoverBytes(raw.Bytes(), "alpha.png")
	if err != nil {
		t.Fatal(err)
	}
	c := got.preview.RGBAAt(50, 50)
	if c.R < 250 || c.G < 250 || c.B < 250 {
		t.Fatalf("transparent pixel flattened to %+v, want white", c)
	}
}

// EXIF orientation 6 (90 deg CW) rotates a JPEG upright before cropping.
func TestPreparePlaylistCoverAppliesEXIFOrientation(t *testing.T) {
	// 40x20 image with top half blue, bottom half yellow. After 90 deg CW rotation:
	// width=20, height=40; right half (x >= 10) is blue, left half (x < 10) is yellow.
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			if y < 10 {
				img.SetRGBA(x, y, color.RGBA{R: 20, G: 40, B: 230, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 230, G: 210, B: 20, A: 255})
			}
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	withEXIF := injectEXIFOrientation(jpg.Bytes(), 6)
	if got := jpegEXIFOrientation(withEXIF); got != 6 {
		t.Fatalf("jpegEXIFOrientation = %d, want 6", got)
	}
	prepared, err := preparePlaylistCoverBytes(withEXIF, "portrait.jpg")
	if err != nil {
		t.Fatal(err)
	}
	left := prepared.preview.RGBAAt(4, 10)
	right := prepared.preview.RGBAAt(15, 10)
	if left.R < 180 || right.B < 180 {
		t.Fatalf("EXIF rotation not applied: left=%+v right=%+v", left, right)
	}
}

func injectEXIFOrientation(raw []byte, orientation uint16) []byte {
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(raw[:2]) // SOI
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(raw[2:])
	return out.Bytes()
}

// Oversized image dimensions are rejected via DecodeConfig before full pixel decoding (decompression-bomb guard).
func TestPreparePlaylistCoverRejectsOversizedDimensions(t *testing.T) {
	// Minimal PNG signature + IHDR chunk declaring 40000x40000 pixels (~33 bytes).
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	ihdr := make([]byte, 4+13)
	copy(ihdr[:4], "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:8], 40000)
	binary.BigEndian.PutUint32(ihdr[8:12], 40000)
	ihdr[12] = 8 // bit depth
	ihdr[13] = 2 // RGB
	buf.Write(ihdr)
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // CRC ignored by DecodeConfig

	if _, err := preparePlaylistCoverBytes(buf.Bytes(), "bomb.png"); err == nil {
		t.Fatal("expected oversized dimension rejection")
	}
}

// Invalid image bytes return a friendly error instead of panicking.
func TestPreparePlaylistCoverRejectsInvalidBytes(t *testing.T) {
	if _, err := preparePlaylistCoverBytes([]byte("not an image"), "bad.jpg"); err == nil {
		t.Fatal("accepted invalid image data")
	}
}
