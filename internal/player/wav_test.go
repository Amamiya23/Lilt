package player

import (
	"encoding/binary"
	"io"
	"math"
	"testing"
)

// WAV streams decode mono, stereo, 8/16/24/32-bit PCM, 32-bit float, and extensible PCM to stereo float32.
func TestWAVStreamDecodeFormats(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format []byte
		data   []byte
		want   []float32
	}{
		{
			name:   "pcm16 mono",
			format: testWAVFormat(1, 1, 48000, 16),
			data:   packSample16(0x4000, -0x8000, 0),
			want:   []float32{0.5, 0.5, -1, -1, 0, 0},
		},
		{
			name:   "pcm16 stereo",
			format: testWAVFormat(1, 2, 44100, 16),
			data:   packSample16(0x2000, -0x4000, 0x6000, -0x2000),
			want:   []float32{0.25, -0.5, 0.75, -0.25},
		},
		{
			name:   "pcm8 mono",
			format: testWAVFormat(1, 1, 22050, 8),
			data:   []byte{192, 128, 0},
			want:   []float32{0.5, 0.5, 0, 0, -1, -1},
		},
		{
			name:   "pcm24 stereo",
			format: testWAVFormat(1, 2, 96000, 24),
			data:   append(packSample24(0x400000), packSample24(-0x400000)...),
			want:   []float32{0.5, -0.5},
		},
		{
			name:   "pcm32 stereo",
			format: testWAVFormat(1, 2, 48000, 32),
			data:   packSample32(0x40000000, -0x80000000),
			want:   []float32{0.5, -1},
		},
		{
			name:   "float32 stereo",
			format: testWAVFormat(3, 2, 48000, 32),
			data:   packFloat32(0.25, -0.75),
			want:   []float32{0.25, -0.75},
		},
		{
			name:   "extensible pcm16 stereo",
			format: testWAVExtensibleFormat(1, 2, 44100, 16),
			data:   packSample16(0x2000, -0x2000),
			want:   []float32{0.25, -0.25},
		},
		{
			name:   "extensible float32 stereo",
			format: testWAVExtensibleFormat(3, 2, 44100, 32),
			data:   packFloat32(0.5, -0.5),
			want:   []float32{0.5, -0.5},
		},
		{
			name:   "three channels",
			format: testWAVFormat(1, 3, 48000, 16),
			data:   packSample16(0x2000, -0x4000, 0x7FFF),
			want:   []float32{0.25, -0.5},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wav := testWAVFile(tc.format, tc.data)
			stream, err := openStream(downloaded(wav), 0)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			s, ok := stream.(*wavStream)
			if !ok {
				t.Fatalf("opened %T, want *wavStream", stream)
			}
			if s.Channels() != 2 || s.Len() != int64(len(tc.want)/2) {
				t.Fatalf("channels %d, length %d", s.Channels(), s.Len())
			}
			got := decodeAll(t, wav)
			if len(got) != len(tc.want) {
				t.Fatalf("decoded %d samples, want %d", len(got), len(tc.want))
			}
			for i := range got {
				if math.Abs(float64(got[i]-tc.want[i])) > 1e-6 {
					t.Fatalf("sample %d = %v, want %v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// WAV seeking lands on the exact requested frame and clamps positions to the stream.
func TestWAVStreamSeek(t *testing.T) {
	samples := make([]int16, 100*2)
	for frame := range 100 {
		samples[frame*2] = int16(frame * 256)
		samples[frame*2+1] = int16(-frame * 256)
	}
	wav := testWAVFile(testWAVFormat(1, 2, 44100, 16), packSample16(samples...))
	opened, err := openStream(downloaded(wav), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	s := opened.(*wavStream)

	if err := s.SetPosition(37); err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 10)
	n, err := s.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 10 {
		t.Fatalf("read %d samples, want 10", n)
	}
	for i := range 5 {
		frame := 37 + i
		wantL := float32(frame*256) / (1 << 15)
		wantR := float32(-frame*256) / (1 << 15)
		if buf[i*2] != wantL || buf[i*2+1] != wantR {
			t.Fatalf("frame %d = %v,%v; want %v,%v", frame, buf[i*2], buf[i*2+1], wantL, wantR)
		}
	}

	if err := s.SetPosition(1000); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("read past end = %d, %v", n, err)
	}
	if err := s.SetPosition(-5); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Read(buf[:2]); n != 2 || err != nil || buf[0] != 0 || buf[1] != 0 {
		t.Fatalf("read after rewind = %d, %v, %v", n, err, buf[:2])
	}
}

func testWAVFormat(tag, channels uint16, sampleRate uint32, bits uint16) []byte {
	blockAlign := channels * bits / 8
	data := make([]byte, 16)
	binary.LittleEndian.PutUint16(data[0:2], tag)
	binary.LittleEndian.PutUint16(data[2:4], channels)
	binary.LittleEndian.PutUint32(data[4:8], sampleRate)
	binary.LittleEndian.PutUint32(data[8:12], sampleRate*uint32(blockAlign))
	binary.LittleEndian.PutUint16(data[12:14], blockAlign)
	binary.LittleEndian.PutUint16(data[14:16], bits)
	return data
}

func testWAVExtensibleFormat(tag, channels uint16, sampleRate uint32, bits uint16) []byte {
	base := testWAVFormat(0xFFFE, channels, sampleRate, bits)
	data := make([]byte, 40)
	copy(data, base)
	binary.LittleEndian.PutUint16(data[16:18], 22)
	binary.LittleEndian.PutUint16(data[18:20], bits)
	copy(data[24:28], []byte{byte(tag), 0, 0, 0})
	copy(data[26:40], wavExtensibleTail[:])
	return data
}

func testWAVFile(format, data []byte) []byte {
	var body []byte
	body = append(body, "WAVE"...)
	body = append(body, testRIFFChunk("fmt ", format)...)
	body = append(body, testRIFFChunk("data", data)...)
	out := make([]byte, 0, 8+len(body))
	out = append(out, "RIFF"...)
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], uint32(len(body)))
	out = append(out, size[:]...)
	return append(out, body...)
}

func testRIFFChunk(id string, data []byte) []byte {
	out := make([]byte, 0, 8+len(data)+1)
	out = append(out, id...)
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], uint32(len(data)))
	out = append(out, size[:]...)
	out = append(out, data...)
	if len(data)&1 != 0 {
		out = append(out, 0)
	}
	return out
}

func packSample16(values ...int16) []byte {
	out := make([]byte, len(values)*2)
	for i, value := range values {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(value))
	}
	return out
}

func packSample24(value int32) []byte {
	return []byte{byte(value), byte(value >> 8), byte(value >> 16)}
}

func packSample32(values ...int32) []byte {
	out := make([]byte, len(values)*4)
	for i, value := range values {
		binary.LittleEndian.PutUint32(out[i*4:], uint32(value))
	}
	return out
}

func packFloat32(values ...float32) []byte {
	out := make([]byte, len(values)*4)
	for i, value := range values {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(value))
	}
	return out
}
