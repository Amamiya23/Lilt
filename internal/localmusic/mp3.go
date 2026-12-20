package localmusic

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const maxID3v2Size = 128 << 20

type coverPicture struct {
	kind byte
	mime string
	data []byte
}

type mp3Tags struct {
	title        string
	artists      []string
	album        string
	albumArtists []string
	lyrics       []string
	length       string
	hasCover     bool
	cover        coverPicture
}

func (t *mp3Tags) addCover(picture coverPicture) {
	t.hasCover = true
	if picture.data == nil && t.cover.data != nil {
		return
	}
	if t.cover.data == nil || (t.cover.kind != 3 && picture.kind == 3) {
		t.cover = picture
	}
}

func (t *mp3Tags) merge(other mp3Tags) {
	if t.title == "" {
		t.title = other.title
	}
	if t.album == "" {
		t.album = other.album
	}
	if t.length == "" {
		t.length = other.length
	}
	t.artists = append(t.artists, other.artists...)
	t.albumArtists = append(t.albumArtists, other.albumArtists...)
	t.lyrics = append(t.lyrics, other.lyrics...)
	if !t.hasCover && other.hasCover {
		t.hasCover = true
		if other.cover.data != nil {
			t.cover = other.cover
		}
	}
}

func probeMP3(path string, out *Metadata) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}

	var tags mp3Tags
	offset := int64(0)
	for {
		part, size, err := readID3v2At(file, offset, false)
		if err != nil {
			return err
		}
		if size == 0 {
			break
		}
		tags.merge(part)
		offset += size
	}

	audioEnd := info.Size()
	var id3v1 []byte
	if audioEnd >= 128 {
		id3v1 = make([]byte, 128)
		if _, err := file.ReadAt(id3v1, audioEnd-128); err != nil {
			return err
		}
		if string(id3v1[:3]) == "TAG" {
			audioEnd -= 128
		} else {
			id3v1 = nil
		}
	}
	if id3v1 != nil {
		if tags.title == "" {
			tags.title = decodeLegacy(id3v1[3:33])
		}
		if len(tags.artists) == 0 {
			if artist := decodeLegacy(id3v1[33:63]); artist != "" {
				tags.artists = []string{artist}
			}
		}
		if tags.album == "" {
			tags.album = decodeLegacy(id3v1[63:93])
		}
	}

	duration, err := mp3Duration(file, offset, audioEnd, tags.length)
	if err != nil {
		return err
	}
	out.DurationMs = duration
	out.Title = strings.TrimSpace(tags.title)
	out.Album = strings.TrimSpace(tags.album)
	if len(tags.artists) > 0 {
		out.Artists = tags.artists
	} else {
		out.Artists = tags.albumArtists
	}
	out.HasEmbeddedCover = tags.hasCover
	for _, lyric := range tags.lyrics {
		if text := cleanLyrics(lyric); text != "" {
			out.EmbeddedLyrics = text
			break
		}
	}
	return nil
}

func extractMP3Cover(path string) ([]byte, string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", false
	}
	defer file.Close()
	offset := int64(0)
	for {
		tags, size, err := readID3v2At(file, offset, true)
		if err != nil || size == 0 {
			return nil, "", false
		}
		if tags.cover.data != nil {
			return tags.cover.data, normalizedImageMIME(tags.cover.mime, tags.cover.data), true
		}
		offset += size
	}
}

func readID3v2At(file *os.File, offset int64, wantCover bool) (mp3Tags, int64, error) {
	var header [10]byte
	n, err := file.ReadAt(header[:], offset)
	if err != nil && err != io.EOF {
		return mp3Tags{}, 0, err
	}
	if n < 10 || string(header[:3]) != "ID3" {
		return mp3Tags{}, 0, nil
	}
	size := int64(synchsafe32(header[6:10]))
	if size < 0 || size > maxID3v2Size {
		return mp3Tags{}, 0, fmt.Errorf("localmusic: ID3v2 tag is too large: %d", size)
	}
	total := int64(10) + size
	if header[3] == 4 && header[5]&0x10 != 0 {
		total += 10
	}
	data := make([]byte, 10+size)
	if _, err := io.ReadFull(io.NewSectionReader(file, offset, int64(len(data))), data); err != nil {
		return mp3Tags{}, 0, err
	}
	return parseID3v2Tag(data, wantCover), total, nil
}

func parseID3v2Tag(data []byte, wantCover bool) mp3Tags {
	var tags mp3Tags
	if len(data) < 10 || string(data[:3]) != "ID3" {
		return tags
	}
	version, flags := data[3], data[5]
	if version < 2 || version > 4 {
		return tags
	}
	size := int(synchsafe32(data[6:10]))
	if size > len(data)-10 {
		size = len(data) - 10
	}
	body := data[10 : 10+size]
	if flags&0x80 != 0 {
		body = removeUnsync(body)
	}
	switch {
	case version == 3 && flags&0x40 != 0 && len(body) >= 4:
		extended := int(binary.BigEndian.Uint32(body[:4]))
		if extended >= 0 && 4+extended <= len(body) {
			body = body[4+extended:]
		}
	case version == 4 && flags&0x40 != 0 && len(body) >= 4:
		extended := int(synchsafe32(body[:4]))
		if extended >= 4 && extended <= len(body) {
			body = body[extended:]
		}
	}
	parseID3v2Frames(version, body, wantCover, &tags)
	return tags
}

func parseID3v2Frames(version byte, body []byte, wantCover bool, tags *mp3Tags) {
	for pos := 0; pos < len(body); {
		if body[pos] == 0 {
			break
		}
		var (
			id     string
			size   int
			flags  byte
			header int
		)
		if version == 2 {
			if pos+6 > len(body) {
				break
			}
			id = string(body[pos : pos+3])
			size = int(body[pos+3])<<16 | int(body[pos+4])<<8 | int(body[pos+5])
			header = 6
		} else {
			if pos+10 > len(body) {
				break
			}
			id = string(body[pos : pos+4])
			rawSize := body[pos+4 : pos+8]
			if version == 4 && allSynchsafe(rawSize) {
				size = int(synchsafe32(rawSize))
			} else {
				size = int(binary.BigEndian.Uint32(rawSize))
			}
			flags = body[pos+9]
			header = 10
		}
		pos += header
		if !validFrameID(id) || size < 0 || pos+size > len(body) {
			break
		}
		payload := applyFrameTransform(version, flags, body[pos:pos+size])
		pos += size
		if payload == nil {
			continue
		}

		switch id {
		case "TIT2", "TT2":
			if text := firstID3Value(payload); text != "" && tags.title == "" {
				tags.title = text
			}
		case "TPE1", "TP1":
			tags.artists = append(tags.artists, decodeID3Values(payload)...)
		case "TPE2", "TP2":
			tags.albumArtists = append(tags.albumArtists, decodeID3Values(payload)...)
		case "TALB", "TAL":
			if text := firstID3Value(payload); text != "" && tags.album == "" {
				tags.album = text
			}
		case "TLEN", "TLE":
			if text := firstID3Value(payload); text != "" && tags.length == "" {
				tags.length = text
			}
		case "USLT", "ULT":
			if text := parseID3Lyrics(payload); text != "" {
				tags.lyrics = append(tags.lyrics, text)
			}
		case "APIC", "PIC":
			if picture, ok := parseID3Picture(id, payload, wantCover); ok {
				tags.addCover(picture)
			}
		}
	}
}

func applyFrameTransform(version, flags byte, payload []byte) []byte {
	if version == 2 {
		return payload
	}
	if version == 3 {
		if flags&0x40 != 0 {
			return nil
		}
		if flags&0x20 != 0 {
			if len(payload) < 1 {
				return nil
			}
			payload = payload[1:]
		}
		if flags&0x80 != 0 {
			if len(payload) < 4 {
				return nil
			}
			reader, err := zlib.NewReader(bytes.NewReader(payload[4:]))
			if err != nil {
				return nil
			}
			decoded, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				return nil
			}
			payload = decoded
		}
		return payload
	}
	if flags&0x04 != 0 {
		return nil
	}
	if flags&0x40 != 0 {
		if len(payload) < 1 {
			return nil
		}
		payload = payload[1:]
	}
	if flags&0x01 != 0 {
		if len(payload) < 4 {
			return nil
		}
		payload = payload[4:]
	}
	if flags&0x02 != 0 {
		payload = removeUnsync(payload)
	}
	if flags&0x08 != 0 {
		reader, err := zlib.NewReader(bytes.NewReader(payload))
		if err != nil {
			return nil
		}
		decoded, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			return nil
		}
		payload = decoded
	}
	return payload
}

func firstID3Value(payload []byte) string {
	values := decodeID3Values(payload)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func decodeID3Values(payload []byte) []string {
	if len(payload) < 2 {
		return nil
	}
	text := decodeID3Text(payload[0], payload[1:])
	parts := strings.Split(text, "\x00")
	values := parts[:0]
	for _, part := range parts {
		part = strings.TrimPrefix(part, "\ufeff")
		part = strings.TrimSpace(part)
		if part != "" {
			values = append(values, part)
		}
	}
	return values
}

func decodeID3Text(encoding byte, data []byte) string {
	switch encoding {
	case 0:
		runes := make([]rune, len(data))
		for i, value := range data {
			runes[i] = rune(value)
		}
		return string(runes)
	case 1:
		var order binary.ByteOrder = binary.BigEndian
		switch {
		case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
			order, data = binary.LittleEndian, data[2:]
		case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
			order, data = binary.BigEndian, data[2:]
		}
		return decodeUTF16(data, order)
	case 2:
		if bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
			data = data[2:]
		}
		return decodeUTF16(data, binary.BigEndian)
	default:
		return string(data)
	}
}

func parseID3Lyrics(payload []byte) string {
	if len(payload) < 4 {
		return ""
	}
	encoding := payload[0]
	text, ok := skipEncodedTerminator(payload[4:], encoding)
	if !ok {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(decodeID3Text(encoding, text), "\x00", ""))
}

func parseID3Picture(id string, payload []byte, wantCover bool) (coverPicture, bool) {
	if len(payload) < 5 {
		return coverPicture{}, false
	}
	encoding := payload[0]
	rest := payload[1:]
	var mime string
	var kind byte
	if id == "PIC" {
		format := strings.ToUpper(string(rest[:3]))
		kind = rest[3]
		rest = rest[4:]
		switch format {
		case "JPG", "JPEG":
			mime = "image/jpeg"
		case "PNG":
			mime = "image/png"
		default:
			mime = "image/" + strings.ToLower(format)
		}
	} else {
		end := bytes.IndexByte(rest, 0)
		if end < 0 || end+2 > len(rest) {
			return coverPicture{}, false
		}
		mime = string(rest[:end])
		kind = rest[end+1]
		rest = rest[end+2:]
	}
	data, ok := skipEncodedTerminator(rest, encoding)
	if !ok || len(data) == 0 || mime == "-->" {
		return coverPicture{}, false
	}
	mime = normalizedImageMIME(mime, data)
	picture := coverPicture{kind: kind, mime: mime}
	if wantCover {
		picture.data = append([]byte(nil), data...)
	}
	return picture, true
}

func skipEncodedTerminator(data []byte, encoding byte) ([]byte, bool) {
	if encoding == 1 || encoding == 2 {
		for i := 0; i+1 < len(data); i += 2 {
			if data[i] == 0 && data[i+1] == 0 {
				return data[i+2:], true
			}
		}
		return nil, false
	}
	if end := bytes.IndexByte(data, 0); end >= 0 {
		return data[end+1:], true
	}
	return nil, false
}

func validFrameID(id string) bool {
	for _, value := range []byte(id) {
		if (value < 'A' || value > 'Z') && (value < '0' || value > '9') {
			return false
		}
	}
	return len(id) == 3 || len(id) == 4
}

func synchsafe32(data []byte) uint32 {
	return uint32(data[0]&0x7f)<<21 | uint32(data[1]&0x7f)<<14 | uint32(data[2]&0x7f)<<7 | uint32(data[3]&0x7f)
}

func allSynchsafe(data []byte) bool {
	for _, value := range data {
		if value&0x80 != 0 {
			return false
		}
	}
	return true
}

func removeUnsync(data []byte) []byte {
	if !bytes.Contains(data, []byte{0xFF, 0x00}) {
		return data
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		out = append(out, data[i])
		if data[i] == 0xFF && i+1 < len(data) && data[i+1] == 0 {
			i++
		}
	}
	return out
}

type mpegHeader struct {
	version         int
	layer           int
	bitrate         int
	sampleRate      int
	samplesPerFrame int
	frameSize       int
	channels        int
}

func mp3Duration(file *os.File, start, end int64, length string) (int64, error) {
	if duration, ok := parseTLEN(length); ok {
		return duration, nil
	}
	if start < 0 || end <= start {
		return 0, errors.New("localmusic: MP3 has no audio data")
	}
	firstOffset, first, err := findFirstMPEGFrame(file, start, end)
	if err != nil {
		return 0, err
	}
	firstData := make([]byte, min(int64(first.frameSize), end-firstOffset))
	if _, err := file.ReadAt(firstData, firstOffset); err != nil && err != io.EOF {
		return 0, err
	}
	if frames, ok := xingFrameCount(firstData, first); ok {
		return mpegFramesDuration(frames, first), nil
	}
	if frames, ok := vbriFrameCount(firstData); ok {
		return mpegFramesDuration(frames, first), nil
	}
	samples, err := scanMPEGFrames(file, firstOffset, end)
	if err != nil {
		return 0, err
	}
	return samples * 1000 / int64(first.sampleRate), nil
}

func parseTLEN(value string) (int64, bool) {
	ms, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || ms <= 0 || ms > 7*24*60*60*1000 {
		return 0, false
	}
	return ms, true
}

func findFirstMPEGFrame(file *os.File, start, end int64) (int64, mpegHeader, error) {
	limit := min(end-start, 1<<20)
	data := make([]byte, limit)
	if _, err := file.ReadAt(data, start); err != nil && err != io.EOF {
		return 0, mpegHeader{}, err
	}
	for offset := 0; offset+4 <= len(data); offset++ {
		header, ok := parseMPEGHeader(data[offset : offset+4])
		if !ok || int64(offset)+int64(header.frameSize) > end-start {
			continue
		}
		next := start + int64(offset) + int64(header.frameSize)
		if offset != 0 && next+4 <= end {
			var probe [4]byte
			_, _ = file.ReadAt(probe[:], next)
			if _, ok := parseMPEGHeader(probe[:]); !ok {
				continue
			}
		}
		return start + int64(offset), header, nil
	}
	return 0, mpegHeader{}, errors.New("localmusic: MP3 has no audio frames")
}

func parseMPEGHeader(b []byte) (mpegHeader, bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return mpegHeader{}, false
	}
	versionBits := (b[1] >> 3) & 3
	layerBits := (b[1] >> 1) & 3
	bitrateIndex := int(b[2] >> 4)
	rateIndex := int((b[2] >> 2) & 3)
	if versionBits == 1 || layerBits == 0 || bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 {
		return mpegHeader{}, false
	}
	if b[3]&3 == 2 {
		return mpegHeader{}, false
	}
	var version int
	switch versionBits {
	case 3:
		version = 1
	case 2:
		version = 2
	default:
		version = 25
	}
	var layer int
	switch layerBits {
	case 3:
		layer = 1
	case 2:
		layer = 2
	default:
		layer = 3
	}
	bitratesV1L1 := [16]int{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448, 0}
	bitratesV1L2 := [16]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 0}
	bitratesV1L3 := [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	bitratesV2L1 := [16]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256, 0}
	bitratesV2L23 := [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	var bitrate int
	switch {
	case version == 1 && layer == 1:
		bitrate = bitratesV1L1[bitrateIndex] * 1000
	case version == 1 && layer == 2:
		bitrate = bitratesV1L2[bitrateIndex] * 1000
	case version == 1:
		bitrate = bitratesV1L3[bitrateIndex] * 1000
	case layer == 1:
		bitrate = bitratesV2L1[bitrateIndex] * 1000
	default:
		bitrate = bitratesV2L23[bitrateIndex] * 1000
	}
	rates := [3]int{44100, 48000, 32000}
	rate := rates[rateIndex]
	switch version {
	case 2:
		rate /= 2
	case 25:
		rate /= 4
	}
	padding := int((b[2] >> 1) & 1)
	samples := 1152
	frameSize := 0
	switch layer {
	case 1:
		samples = 384
		frameSize = (12*bitrate/rate + padding) * 4
	case 2:
		frameSize = 144*bitrate/rate + padding
	case 3:
		if version == 1 {
			samples = 1152
			frameSize = 144*bitrate/rate + padding
		} else {
			samples = 576
			frameSize = 72*bitrate/rate + padding
		}
	}
	if frameSize < 4 {
		return mpegHeader{}, false
	}
	channels := 2
	if b[3]>>6 == 3 {
		channels = 1
	}
	return mpegHeader{
		version:         version,
		layer:           layer,
		bitrate:         bitrate,
		sampleRate:      rate,
		samplesPerFrame: samples,
		frameSize:       frameSize,
		channels:        channels,
	}, true
}

func xingFrameCount(data []byte, header mpegHeader) (int64, bool) {
	offset := 4
	if header.version == 1 {
		if header.channels == 1 {
			offset += 17
		} else {
			offset += 32
		}
	} else if header.channels == 1 {
		offset += 9
	} else {
		offset += 17
	}
	if len(data) < offset+12 {
		return 0, false
	}
	name := string(data[offset : offset+4])
	if name != "Xing" && name != "Info" {
		return 0, false
	}
	flags := binary.BigEndian.Uint32(data[offset+4 : offset+8])
	if flags&1 == 0 {
		return 0, false
	}
	frames := int64(binary.BigEndian.Uint32(data[offset+8 : offset+12]))
	return frames, frames > 0
}

func vbriFrameCount(data []byte) (int64, bool) {
	if len(data) < 36+18 || string(data[36:40]) != "VBRI" {
		return 0, false
	}
	frames := int64(binary.BigEndian.Uint32(data[36+14 : 36+18]))
	return frames, frames > 0
}

func mpegFramesDuration(frames int64, header mpegHeader) int64 {
	return frames * int64(header.samplesPerFrame) * 1000 / int64(header.sampleRate)
}

func scanMPEGFrames(file *os.File, start, end int64) (int64, error) {
	reader := bufio.NewReaderSize(io.NewSectionReader(file, start, end-start), 128<<10)
	var window [4]byte
	if _, err := io.ReadFull(reader, window[:]); err != nil {
		return 0, err
	}
	var samples int64
	for {
		if header, ok := parseMPEGHeader(window[:]); ok {
			samples += int64(header.samplesPerFrame)
			skip := header.frameSize - 4
			if skip > 0 {
				n, _ := reader.Discard(skip)
				if n < skip {
					break
				}
			}
			if _, err := io.ReadFull(reader, window[:]); err != nil {
				break
			}
			continue
		}
		next, err := reader.ReadByte()
		if err != nil {
			break
		}
		copy(window[:], window[1:])
		window[3] = next
	}
	if samples == 0 {
		return 0, errors.New("localmusic: MP3 has no audio frames")
	}
	return samples, nil
}
