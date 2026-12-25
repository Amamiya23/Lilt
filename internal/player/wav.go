package player

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

type wavFormat struct {
	tag        uint16
	channels   int
	sampleRate int
	blockAlign int
	bits       int
}

var wavExtensibleTail = [14]byte{
	0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80,
	0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71,
}

type wavStream struct {
	dl         *download
	format     uint16
	channels   int
	sampleRate int
	blockAlign int
	bits       int
	dataOffset int64
	frames     int64
	pos        int64
	r          *bufio.Reader
	raw        []byte
	pendingErr error
	spec       *spectrum
}

func openWAVStream(dl *download) (*wavStream, error) {
	if dl.waitFor(12) < 12 {
		return nil, io.ErrUnexpectedEOF
	}
	header := dl.peek(0, 12)
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return nil, errors.New("wav: not a RIFF/WAVE stream")
	}

	var (
		format     wavFormat
		haveFormat bool
		haveData   bool
		dataOffset int64
		dataSize   int64
	)
	for offset := int64(12); ; {
		if dl.waitFor(offset+8) < offset+8 {
			if haveData {
				break
			}
			return nil, io.ErrUnexpectedEOF
		}
		chunkHeader := dl.peek(offset, 8)
		id := string(chunkHeader[:4])
		declared := int64(binary.LittleEndian.Uint32(chunkHeader[4:8]))
		chunkData := offset + 8
		switch id {
		case "fmt ":
			if declared < 16 || declared > 1<<20 {
				return nil, errors.New("wav: invalid fmt chunk size")
			}
			if dl.waitFor(chunkData+declared) < chunkData+declared {
				return nil, io.ErrUnexpectedEOF
			}
			parsed, err := parseWAVFormat(dl.peek(chunkData, int(declared)))
			if err != nil {
				return nil, err
			}
			format, haveFormat = parsed, true
		case "data":
			if !haveFormat {
				return nil, errors.New("wav: data chunk appears before fmt")
			}
			dataOffset = chunkData
			dataSize = declared
			switch {
			case declared == math.MaxUint32 && dl.size > dataOffset:
				dataSize = dl.size - dataOffset
			case declared == math.MaxUint32:
				dataSize = -1
			case dataSize > 0 && dl.size > 0 && dataSize > dl.size-dataOffset:
				dataSize = dl.size - dataOffset
			}
			haveData = true
		}
		if haveData {
			break
		}
		next := chunkData + declared + declared&1
		if next <= offset || dl.size > 0 && next > dl.size {
			break
		}
		offset = next
	}
	if !haveFormat || !haveData {
		return nil, errors.New("wav: missing fmt or data chunk")
	}
	if format.channels <= 0 || format.sampleRate <= 0 || format.blockAlign <= 0 {
		return nil, errors.New("wav: invalid format")
	}
	frames := int64(-1)
	if dataSize >= 0 {
		frames = dataSize / int64(format.blockAlign)
	}
	return &wavStream{
		dl:         dl,
		format:     format.tag,
		channels:   format.channels,
		sampleRate: format.sampleRate,
		blockAlign: format.blockAlign,
		bits:       format.bits,
		dataOffset: dataOffset,
		frames:     frames,
		r:          bufio.NewReaderSize(&downloadReader{d: dl, pos: dataOffset}, streamReadBufferSize()),
		spec:       newSpectrum(format.sampleRate),
	}, nil
}

func parseWAVFormat(data []byte) (wavFormat, error) {
	if len(data) < 16 {
		return wavFormat{}, errors.New("wav: fmt chunk is too short")
	}
	tag := binary.LittleEndian.Uint16(data[0:2])
	format := wavFormat{
		tag:        tag,
		channels:   int(binary.LittleEndian.Uint16(data[2:4])),
		sampleRate: int(binary.LittleEndian.Uint32(data[4:8])),
		blockAlign: int(binary.LittleEndian.Uint16(data[12:14])),
		bits:       int(binary.LittleEndian.Uint16(data[14:16])),
	}
	if tag == 0xFFFE {
		if len(data) < 40 || !bytes.Equal(data[26:40], wavExtensibleTail[:]) {
			return wavFormat{}, errors.New("wav: unsupported extensible subformat")
		}
		format.tag = binary.LittleEndian.Uint16(data[24:26])
	}
	bytesPerSample := format.bits / 8
	if format.channels <= 0 || format.sampleRate <= 0 || format.blockAlign < format.channels*bytesPerSample {
		return wavFormat{}, errors.New("wav: inconsistent channel layout")
	}
	switch {
	case format.tag == 1 && (format.bits == 8 || format.bits == 16 || format.bits == 24 || format.bits == 32):
	case format.tag == 3 && format.bits == 32:
	default:
		return wavFormat{}, errors.New("wav: unsupported sample format")
	}
	return format, nil
}

func (s *wavStream) SampleRate() int { return s.sampleRate }
func (s *wavStream) Channels() int   { return 2 }
func (s *wavStream) Len() int64      { return s.frames }

func (s *wavStream) Read(dst []float32) (int, error) {
	if s.pendingErr != nil {
		err := s.pendingErr
		s.pendingErr = nil
		return 0, err
	}
	count := len(dst) / 2
	if count == 0 {
		return 0, nil
	}
	if s.frames >= 0 {
		remaining := s.frames - s.pos
		if remaining <= 0 {
			return 0, io.EOF
		}
		if int64(count) > remaining {
			count = int(remaining)
		}
	}
	want := count * s.blockAlign
	if cap(s.raw) < want {
		s.raw = make([]byte, want)
	}
	raw := s.raw[:want]
	got, err := io.ReadFull(s.r, raw)
	count = got / s.blockAlign
	if count == 0 {
		if err == io.ErrUnexpectedEOF || err == io.EOF {
			return 0, io.EOF
		}
		return 0, err
	}
	s.decode(raw[:count*s.blockAlign], dst[:count*2])
	s.spec.feed(s.pos, dst[:count*2])
	s.pos += int64(count)
	if err != nil {
		s.frames = s.pos
		if err != io.ErrUnexpectedEOF && err != io.EOF {
			s.pendingErr = err
		}
	}
	return count * 2, nil
}

func (s *wavStream) decode(raw []byte, dst []float32) {
	bytesPerSample := s.bits / 8
	for frame := range len(dst) / 2 {
		base := frame * s.blockAlign
		left := s.sample(raw[base : base+bytesPerSample])
		right := left
		if s.channels > 1 {
			rightAt := base + bytesPerSample
			right = s.sample(raw[rightAt : rightAt+bytesPerSample])
		}
		dst[frame*2] = left
		dst[frame*2+1] = right
	}
}

func (s *wavStream) sample(data []byte) float32 {
	if s.format == 3 {
		value := math.Float32frombits(binary.LittleEndian.Uint32(data))
		if value > 1 {
			return 1
		}
		if value < -1 {
			return -1
		}
		return value
	}
	switch s.bits {
	case 8:
		return (float32(data[0]) - 128) / 128
	case 16:
		return float32(int16(binary.LittleEndian.Uint16(data))) / (1 << 15)
	case 24:
		value := int32(data[0]) | int32(data[1])<<8 | int32(data[2])<<16
		if value&0x800000 != 0 {
			value |= ^0xFFFFFF
		}
		return float32(value) / (1 << 23)
	default:
		return float32(int32(binary.LittleEndian.Uint32(data))) / (1 << 31)
	}
}

func (s *wavStream) SetPosition(frame int64) error {
	if frame < 0 {
		frame = 0
	}
	if s.frames >= 0 && frame > s.frames {
		frame = s.frames
	}
	s.r.Reset(&downloadReader{d: s.dl, pos: s.dataOffset + frame*int64(s.blockAlign)})
	s.pos = frame
	s.pendingErr = nil
	s.spec.seek()
	return nil
}

func (s *wavStream) source() (*download, *spectrum) { return s.dl, s.spec }

func (s *wavStream) Close() error {
	s.dl.Close()
	return nil
}
