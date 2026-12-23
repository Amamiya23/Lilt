package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// TestMacOSIcons checks the packaged and regenerated icons have macOS margins at every size.
func TestMacOSIcons(t *testing.T) {
	config, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ MacOS struct{ Icon string } }
	if err := json.Unmarshal(config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.MacOS.Icon != "assets/icon/AppIcon.icns" {
		t.Fatalf("macOS uses %q instead of its padded icon", cfg.MacOS.Icon)
	}
	for _, variant := range []struct{ source, output string }{
		{"../../resources/icon.png", "AppIcon.icns"},
		{"../../resources/icon-dev.png", "AppIcon-dev.icns"},
	} {
		t.Run(variant.output, func(t *testing.T) {
			// Shared full-canvas PNGs once shipped on macOS without its margins.
			before, err := os.ReadFile(variant.source)
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(t.TempDir(), "icon.png")
			if err := os.WriteFile(source, before, 0o644); err != nil {
				t.Fatal(err)
			}
			generated := filepath.Join(t.TempDir(), variant.output)
			if err := generate(source, generated); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("generation changed the shared artwork")
			}
			for _, file := range []string{variant.output, generated} {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				checkMacOSICNS(t, data)
			}
		})
	}
}

func checkMacOSICNS(t *testing.T, data []byte) {
	t.Helper()
	if len(data) < 8 || string(data[:4]) != "icns" || int(binary.BigEndian.Uint32(data[4:8])) != len(data) {
		t.Fatal("invalid ICNS header or file length")
	}
	want := map[string]int{"ic11": 32, "ic12": 64, "ic07": 128, "ic13": 256, "ic08": 256, "ic14": 512, "ic09": 512, "ic10": 1024}
	for offset := 8; offset < len(data); {
		if offset+8 > len(data) {
			t.Fatal("truncated ICNS entry")
		}
		kind := string(data[offset : offset+4])
		length := int(binary.BigEndian.Uint32(data[offset+4 : offset+8]))
		if length < 8 || length > len(data)-offset {
			t.Fatal("invalid ICNS entry length")
		}
		size, ok := want[kind]
		if !ok {
			t.Fatalf("unexpected or duplicate ICNS entry %q", kind)
		}
		delete(want, kind)
		img, err := png.Decode(bytes.NewReader(data[offset+8 : offset+length]))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds() != image.Rect(0, 0, size, size) {
			t.Fatalf("%s: dimensions = %v", kind, img.Bounds())
		}
		// Inspect opaque coverage only, leaving colors and soft shadows free to change.
		for _, vertical := range []bool{false, true} {
			first, last := size, -1
			for i := range size {
				x, y := i, size/2
				if vertical {
					x, y = y, x
				}
				_, _, _, a := img.At(x, y).RGBA()
				if a >= 0x8000 {
					first = min(first, i)
					last = i
				}
			}
			margin := (100*size + 512) / 1024
			if first < margin-1 || first > margin+1 || last < size-margin-2 || last > size-margin {
				t.Errorf("%s: opaque body spans %d..%d, want margins of about %d pixels", kind, first, last, margin)
			}
		}
		offset += length
	}
	if len(want) != 0 {
		t.Errorf("missing ICNS renditions: %v", want)
	}
}

// TestWindowsIcons checks mygo.json points Windows at the generated multi-size
// ICO and that both release and dev ICOs carry valid DIB/PNG frames at every DPI size.
func TestWindowsIcons(t *testing.T) {
	config, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ Windows struct{ Icon string } }
	if err := json.Unmarshal(config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Windows.Icon != "assets/icon/AppIcon.ico" {
		t.Fatalf("windows uses %q instead of its multi-size icon", cfg.Windows.Icon)
	}
	for _, variant := range []struct {
		source, output string
		dev            bool
	}{
		{"../../resources/icon.png", "AppIcon.ico", false},
		{"../../resources/icon-dev.png", "AppIcon-dev.ico", true},
	} {
		t.Run(variant.output, func(t *testing.T) {
			before, err := os.ReadFile(variant.source)
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(t.TempDir(), "icon.png")
			if err := os.WriteFile(source, before, 0o644); err != nil {
				t.Fatal(err)
			}
			generated := filepath.Join(t.TempDir(), variant.output)
			if err := generateWindowsICO(source, generated, variant.dev); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("generation changed the shared artwork")
			}
			committed, err := os.ReadFile(variant.output)
			if err != nil {
				t.Fatal(err)
			}
			rebuilt, err := os.ReadFile(generated)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(committed, rebuilt) {
				t.Fatalf("%s is out of date; run go run ./assets/icon", variant.output)
			}
			checkWindowsICO(t, committed)
		})
	}
}

func checkWindowsICO(t *testing.T, data []byte) {
	t.Helper()
	le := binary.LittleEndian
	if len(data) < 6 || le.Uint16(data[0:2]) != 0 || le.Uint16(data[2:4]) != 1 {
		t.Fatal("invalid ICO header")
	}
	count := int(le.Uint16(data[4:6]))
	if count != len(windowsIconSizes) {
		t.Fatalf("ICO entry count = %d, want %d", count, len(windowsIconSizes))
	}
	dirEnd := 6 + 16*count
	if len(data) < dirEnd {
		t.Fatal("truncated ICO directory")
	}
	want := make(map[int]bool, len(windowsIconSizes))
	for _, s := range windowsIconSizes {
		want[s] = true
	}
	for i := range count {
		entry := data[6+16*i : 6+16*(i+1)]
		size := int(entry[0])
		if size == 0 {
			size = 256
		}
		if int(entry[1]) != int(entry[0]) {
			t.Fatalf("entry %d is not square: %dx%d", i, entry[0], entry[1])
		}
		if !want[size] {
			t.Fatalf("unexpected or duplicate ICO size %d", size)
		}
		delete(want, size)
		if le.Uint16(entry[4:6]) != 1 || le.Uint16(entry[6:8]) != 32 {
			t.Fatalf("size %d: planes/bpp = %d/%d, want 1/32", size, le.Uint16(entry[4:6]), le.Uint16(entry[6:8]))
		}
		n := int(le.Uint32(entry[8:12]))
		off := int(le.Uint32(entry[12:16]))
		if n == 0 || off < dirEnd || off+n > len(data) {
			t.Fatalf("size %d: invalid payload range [%d:%d]", size, off, off+n)
		}
		payload := data[off : off+n]
		if size <= windowsDIBMaxSize {
			andStride := ((size + 31) / 32) * 4
			wantLen := 40 + size*size*4 + andStride*size
			if len(payload) != wantLen {
				t.Fatalf("size %d DIB length = %d, want %d", size, len(payload), wantLen)
			}
			if le.Uint32(payload[0:4]) != 40 || int(le.Uint32(payload[4:8])) != size || int(le.Uint32(payload[8:12])) != size*2 {
				t.Fatalf("size %d invalid DIB header", size)
			}
			// Corner (0,0) lies in bottom-up row size-1, x=0; it must be transparent.
			if payload[40+(size-1)*size*4+3] != 0 {
				t.Errorf("size %d DIB corner is not transparent", size)
			}
			// Center pixel must be opaque.
			if payload[40+(size/2)*size*4+(size/2)*4+3] != 255 {
				t.Errorf("size %d DIB center is not opaque", size)
			}
		} else {
			img, err := png.Decode(bytes.NewReader(payload))
			if err != nil {
				t.Fatalf("size %d PNG decode: %v", size, err)
			}
			if img.Bounds() != image.Rect(0, 0, size, size) {
				t.Fatalf("size %d PNG bounds = %v", size, img.Bounds())
			}
			if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
				t.Errorf("size %d PNG corner is not transparent", size)
			}
			if _, _, _, a := img.At(size/2, size/2).RGBA(); a != 0xffff {
				t.Errorf("size %d PNG center is not opaque", size)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("missing ICO sizes: %v", want)
	}
}
