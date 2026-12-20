package localmusic

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

type wavFormat struct {
	tag        uint16
	channels   uint16
	sampleRate uint32
	blockAlign uint16
	bits       uint16
}

var extensibleSubformatTail = [14]byte{
	0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80,
	0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71,
}

func probeWAV(path string, out *Metadata) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}

	var (
		format     wavFormat
		haveFormat bool
		haveData   bool
		dataSize   int64
		infoTitle  string
		infoArtist string
		infoAlbum  string
		id3Tags    mp3Tags
	)
	err = walkWAV(file, info.Size(), func(id string, dataOffset int64, declared uint32, actual int64) error {
		switch strings.ToLower(id) {
		case "fmt ":
			if actual < 16 {
				return errors.New("localmusic: WAV fmt chunk is too short")
			}
			data := make([]byte, min(actual, int64(40)))
			if _, err := file.ReadAt(data, dataOffset); err != nil {
				return err
			}
			parsed, err := parseWAVFormat(data)
			if err != nil {
				return err
			}
			format, haveFormat = parsed, true
		case "data":
			if !haveData {
				dataSize = int64(declared)
				if declared == 0 || declared == ^uint32(0) || dataSize > actual {
					dataSize = actual
				}
				haveData = true
			}
		case "list":
			if actual < 4 || actual > 16<<20 {
				return nil
			}
			data := make([]byte, actual)
			if _, err := file.ReadAt(data, dataOffset); err != nil {
				return err
			}
			title, artist, album := parseWAVInfo(data)
			if title != "" {
				infoTitle = title
			}
			if artist != "" {
				infoArtist = artist
			}
			if album != "" {
				infoAlbum = album
			}
		default:
			if id == "id3 " || id == "ID3 " {
				if actual < 10 || actual > maxID3v2Size+10 {
					return nil
				}
				data := make([]byte, actual)
				if _, err := file.ReadAt(data, dataOffset); err != nil {
					return err
				}
				id3Tags.merge(parseID3v2Tag(data, false))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !haveFormat || !haveData {
		return errors.New("localmusic: WAV is missing fmt or data")
	}
	if format.sampleRate == 0 || format.blockAlign == 0 {
		return errors.New("localmusic: WAV has invalid timing information")
	}
	out.DurationMs = dataSize / int64(format.blockAlign) * 1000 / int64(format.sampleRate)
	out.Title = infoTitle
	out.Artists = []string{infoArtist}
	out.Album = infoAlbum
	if id3Tags.title != "" {
		out.Title = id3Tags.title
	}
	if len(id3Tags.artists) > 0 {
		out.Artists = id3Tags.artists
	} else if len(id3Tags.albumArtists) > 0 {
		out.Artists = id3Tags.albumArtists
	}
	if id3Tags.album != "" {
		out.Album = id3Tags.album
	}
	if out.Artists[0] == "" {
		out.Artists = nil
	}
	out.HasEmbeddedCover = id3Tags.hasCover
	for _, lyric := range id3Tags.lyrics {
		if text := cleanLyrics(lyric); text != "" {
			out.EmbeddedLyrics = text
			break
		}
	}
	return nil
}

func extractWAVCover(path string) ([]byte, string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, "", false
	}
	var cover coverPicture
	found := false
	_ = walkWAV(file, info.Size(), func(id string, dataOffset int64, _ uint32, actual int64) error {
		if found || (id != "id3 " && id != "ID3 ") || actual < 10 || actual > maxID3v2Size+10 {
			return nil
		}
		data := make([]byte, actual)
		if _, err := file.ReadAt(data, dataOffset); err != nil {
			return nil
		}
		tags := parseID3v2Tag(data, true)
		if tags.cover.data != nil {
			cover, found = tags.cover, true
		}
		return nil
	})
	if !found {
		return nil, "", false
	}
	return cover.data, normalizedImageMIME(cover.mime, cover.data), true
}

func walkWAV(file *os.File, size int64, visit func(id string, dataOffset int64, declared uint32, actual int64) error) error {
	if size < 12 {
		return errors.New("localmusic: WAV is too short")
	}
	var header [12]byte
	if _, err := io.ReadFull(io.NewSectionReader(file, 0, 12), header[:]); err != nil {
		return err
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return errors.New("localmusic: not a RIFF/WAVE file")
	}
	for offset := int64(12); offset+8 <= size; {
		var chunkHeader [8]byte
		if _, err := file.ReadAt(chunkHeader[:], offset); err != nil {
			return err
		}
		id := string(chunkHeader[:4])
		declared := binary.LittleEndian.Uint32(chunkHeader[4:8])
		dataOffset := offset + 8
		actual := int64(declared)
		if actual > size-dataOffset {
			actual = size - dataOffset
		}
		if err := visit(id, dataOffset, declared, actual); err != nil {
			return err
		}
		next := dataOffset + int64(declared) + int64(declared&1)
		if next <= offset || next > size {
			break
		}
		offset = next
	}
	return nil
}

func parseWAVFormat(data []byte) (wavFormat, error) {
	if len(data) < 16 {
		return wavFormat{}, errors.New("localmusic: WAV fmt chunk is too short")
	}
	tag := binary.LittleEndian.Uint16(data[0:2])
	format := wavFormat{
		tag:        tag,
		channels:   binary.LittleEndian.Uint16(data[2:4]),
		sampleRate: binary.LittleEndian.Uint32(data[4:8]),
		blockAlign: binary.LittleEndian.Uint16(data[12:14]),
		bits:       binary.LittleEndian.Uint16(data[14:16]),
	}
	if tag == 0xFFFE {
		if len(data) < 40 {
			return wavFormat{}, errors.New("localmusic: WAV extensible fmt chunk is too short")
		}
		if !bytes.Equal(data[26:40], extensibleSubformatTail[:]) {
			return wavFormat{}, errors.New("localmusic: unsupported WAV extensible subformat")
		}
		format.tag = binary.LittleEndian.Uint16(data[24:26])
	}
	if format.channels == 0 || format.sampleRate == 0 || format.bits == 0 || format.blockAlign == 0 {
		return wavFormat{}, errors.New("localmusic: WAV has invalid format fields")
	}
	return format, nil
}

func parseWAVInfo(data []byte) (title, artist, album string) {
	if len(data) < 4 || string(data[:4]) != "INFO" {
		return "", "", ""
	}
	for offset := 4; offset+8 <= len(data); {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		offset += 8
		if size < 0 || offset+size > len(data) {
			break
		}
		value := strings.TrimRight(decodeText(data[offset:offset+size]), "\x00")
		value = strings.TrimSpace(value)
		switch id {
		case "INAM":
			title = value
		case "IART":
			artist = value
		case "IPRD", "IALB":
			album = value
		}
		offset += size
		if size&1 != 0 && offset < len(data) {
			offset++
		}
	}
	return title, artist, album
}
