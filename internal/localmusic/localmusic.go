// Package localmusic reads metadata from local audio files without network
// access or third-party audio decoding dependencies.
package localmusic

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const (
	FormatFLAC = "flac"
	FormatMP3  = "mp3"
	FormatWAV  = "wav"
)

var (
	ErrUnsupportedFormat = errors.New("localmusic: unsupported audio format")
	trackPrefix          = regexp.MustCompile(`^\s*\d{1,3}(?:\s*[.)．、]\s*|\s*[-–—]\s+|\s+)(.*)$`)
	artistTitleSeparator = regexp.MustCompile(`\s+[-–—]\s+`)
)

// Metadata describes a local audio file. Cover bytes are intentionally
// excluded so scanning a library does not retain every image in memory.
type Metadata struct {
	Title            string
	Artists          []string
	Album            string
	DurationMs       int64
	Format           string
	Size             int64
	ModTime          time.Time
	HasEmbeddedCover bool
	EmbeddedLyrics   string
	SidecarCoverPath string
}

// Supported reports whether path has a supported audio extension.
func Supported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac", ".mp3", ".wav":
		return true
	default:
		return false
	}
}

// TrackID returns a deterministic negative ID derived from an absolute file
// path. Windows paths are compared case-insensitively.
func TrackID(absPath string) int64 {
	path := filepath.Clean(absPath)
	if !filepath.IsAbs(path) {
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(path))
	return int64(hash.Sum64()) | math.MinInt64
}

// Probe extracts metadata, duration, lyrics, and cover presence from path.
func Probe(path string) (Metadata, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Metadata{}, err
	}
	if !info.Mode().IsRegular() {
		return Metadata{}, fmt.Errorf("localmusic: %q is not a regular file", path)
	}
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	meta := Metadata{Format: format, Size: info.Size(), ModTime: info.ModTime()}
	switch format {
	case FormatFLAC:
		err = probeFLAC(path, &meta)
	case FormatMP3:
		err = probeMP3(path, &meta)
	case FormatWAV:
		err = probeWAV(path, &meta)
	default:
		return Metadata{}, ErrUnsupportedFormat
	}
	if err != nil {
		return Metadata{}, err
	}
	meta.Artists = splitArtists(meta.Artists)
	meta.EmbeddedLyrics = cleanLyrics(meta.EmbeddedLyrics)
	applyFilenameFallback(path, &meta)
	if !meta.HasEmbeddedCover {
		meta.SidecarCoverPath = findSidecarCover(path)
	}
	return meta, nil
}

// ExtractEmbeddedCover returns the preferred embedded front cover, or the first
// embedded picture when no front cover is present.
func ExtractEmbeddedCover(path string) ([]byte, string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		return extractFLACCover(path)
	case ".mp3":
		return extractMP3Cover(path)
	case ".wav":
		return extractWAVCover(path)
	default:
		return nil, "", false
	}
}

// LoadLocalLyrics returns embedded lyrics, or a sibling .lrc file when the
// audio file has no embedded lyrics.
func LoadLocalLyrics(audioPath string) (string, bool) {
	if meta, err := Probe(audioPath); err == nil && meta.EmbeddedLyrics != "" {
		return meta.EmbeddedLyrics, true
	}
	path := findSidecarFile(audioPath, []string{stem(audioPath) + ".lrc"})
	if path == "" {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	text := cleanLyrics(decodeText(data))
	return text, text != ""
}

func applyFilenameFallback(path string, meta *Metadata) {
	if meta.Title != "" {
		return
	}
	artist, title := parseFilename(stem(path))
	if meta.Title == "" {
		meta.Title = title
	}
	if len(meta.Artists) == 0 && artist != "" {
		meta.Artists = splitArtists([]string{artist})
	}
}

func parseFilename(stem string) (artist, title string) {
	value := strings.TrimSpace(stem)
	if match := trackPrefix.FindStringSubmatch(value); len(match) == 2 {
		value = strings.TrimSpace(match[1])
	}
	if loc := artistTitleSeparator.FindStringIndex(value); loc != nil {
		artist = strings.TrimSpace(value[:loc[0]])
		title = strings.TrimSpace(value[loc[1]:])
		if artist != "" && title != "" {
			return artist, title
		}
	}
	return "", value
}

func stem(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func splitArtists(values []string) []string {
	var artists []string
	seen := make(map[string]bool)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		artists = append(artists, value)
	}
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), "AC/DC") {
			add(value)
			continue
		}
		for _, part := range strings.FieldsFunc(value, func(r rune) bool {
			switch r {
			case '/', '、', ';', '；':
				return true
			default:
				return false
			}
		}) {
			add(part)
		}
	}
	return artists
}

func cleanLyrics(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\x00", "")
	return strings.TrimSpace(text)
}

func findSidecarCover(audioPath string) string {
	name := stem(audioPath)
	candidates := []string{
		name + ".jpg", name + ".jpeg", name + ".png", name + ".webp",
		"cover.jpg", "cover.jpeg", "cover.png", "cover.webp",
		"folder.jpg", "folder.jpeg", "folder.png", "folder.webp",
	}
	return findSidecarFile(audioPath, candidates)
}

func findSidecarFile(audioPath string, candidates []string) string {
	dir := filepath.Dir(audioPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	files := make(map[string]string, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			files[strings.ToLower(entry.Name())] = entry.Name()
		}
	}
	for _, candidate := range candidates {
		if actual, ok := files[strings.ToLower(candidate)]; ok {
			return filepath.Join(dir, actual)
		}
	}
	return ""
}

func decodeText(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return string(data[3:])
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data[2:], binary.BigEndian)
	}
	if utf8.Valid(data) {
		return string(data)
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), data)
	if err == nil && utf8.Valid(decoded) {
		return string(decoded)
	}
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

func decodeLegacy(data []byte) string {
	data = bytes.Trim(data, "\x00 ")
	if len(data) == 0 {
		return ""
	}
	if utf8.Valid(data) {
		return strings.TrimSpace(string(data))
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), data)
	if err == nil && utf8.Valid(decoded) {
		return strings.TrimSpace(string(decoded))
	}
	var out strings.Builder
	for _, value := range data {
		out.WriteRune(rune(value))
	}
	return strings.TrimSpace(out.String())
}

func decodeUTF16(data []byte, order binary.ByteOrder) string {
	if len(data)%2 != 0 {
		data = data[:len(data)-1]
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[i*2:])
	}
	return string(utf16.Decode(units))
}

func sniffImageMIME(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "image/png"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif"
	default:
		return ""
	}
}

func normalizedImageMIME(mime string, data []byte) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if mime == "image/jpg" {
		mime = "image/jpeg"
	}
	if strings.HasPrefix(mime, "image/") {
		return mime
	}
	return sniffImageMIME(data)
}
