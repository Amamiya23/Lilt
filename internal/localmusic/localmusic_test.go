package localmusic

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/meta"
	"golang.org/x/text/encoding/simplifiedchinese"
)

var (
	pngCover = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0, 0, 0, 0}
	jpgCover = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}
)

// Track IDs stay deterministic, negative, path-normalized, and case-insensitive on Windows.
func TestTrackID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Music")
	path := filepath.Join(dir, "track.flac")
	id := TrackID(path)
	if id >= 0 {
		t.Fatalf("TrackID = %d, want negative", id)
	}
	if again := TrackID(filepath.Join(dir, "sub", "..", "track.flac")); again != id {
		t.Fatalf("canonical path IDs differ: %d and %d", id, again)
	}
	if runtime.GOOS == "windows" {
		if upper := TrackID(filepath.Join(dir, "TRACK.FLAC")); upper != id {
			t.Fatalf("Windows case variants produced %d and %d", id, upper)
		}
	}
	if other := TrackID(filepath.Join(dir, "other.flac")); other >= 0 || other == id {
		t.Fatalf("different path produced ID %d (first ID %d)", other, id)
	}
}

// Artist splitting supports common multi-artist separators while preserving AC/DC.
func TestSplitArtists(t *testing.T) {
	got := splitArtists([]string{"AC/DC", "甲 / 乙、丙；丁"})
	want := []string{"AC/DC", "甲", "乙", "丙", "丁"}
	if !slices.Equal(got, want) {
		t.Fatalf("artists = %v, want %v", got, want)
	}
}

// FLAC probing reads STREAMINFO and Vorbis comments without retaining picture data, while extraction prefers front cover.
func TestProbeFLAC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "track.flac")
	writeTestFLAC(t, path, &meta.StreamInfo{
		BlockSizeMin: 4096, BlockSizeMax: 4096,
		SampleRate: 44100, NChannels: 2, BitsPerSample: 16, NSamples: 132300,
	}, [][2]string{
		{"TITLE", "光陰的故事"},
		{"ARTIST", "罗大佑/Another"},
		{"ARTIST", "Third"},
		{"ALBUM", "之乎者也"},
		{"LYRICS", "[00:00.00]first line"},
	}, &meta.Picture{Type: 4, MIME: "image/jpeg", Desc: "back", Data: jpgCover},
		&meta.Picture{Type: 3, MIME: "image/png", Desc: "front", Data: pngCover})

	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "光陰的故事" || meta.Album != "之乎者也" || meta.Format != FormatFLAC || meta.DurationMs != 3000 {
		t.Fatalf("metadata = %+v", meta)
	}
	if want := []string{"罗大佑", "Another", "Third"}; !slices.Equal(meta.Artists, want) {
		t.Fatalf("artists = %v, want %v", meta.Artists, want)
	}
	if !meta.HasEmbeddedCover || meta.SidecarCoverPath != "" || meta.EmbeddedLyrics != "[00:00.00]first line" {
		t.Fatalf("cover/lyrics metadata = %+v", meta)
	}
	data, mime, ok := ExtractEmbeddedCover(path)
	if !ok || mime != "image/png" || !bytes.Equal(data, pngCover) {
		t.Fatalf("cover = %x, %q, %v", data, mime, ok)
	}
}

// FLAC falls back to ALBUMARTIST when no ARTIST tag exists.
func TestProbeFLACAlbumArtistFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fallback.flac")
	writeTestFLAC(t, path, &meta.StreamInfo{
		BlockSizeMin: 4096, BlockSizeMax: 4096,
		SampleRate: 48000, NChannels: 2, BitsPerSample: 16, NSamples: 48000,
	}, [][2]string{
		{"TITLE", "Song"},
		{"ALBUMARTIST", "Album Artist"},
	}, nil)
	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(meta.Artists, []string{"Album Artist"}) || meta.DurationMs != 1000 {
		t.Fatalf("metadata = %+v", meta)
	}
}

// ID3v2.3 metadata handles UTF-16, UTF-8 text, unsynchronisation, APIC, and USLT.
func TestProbeMP3ID3v23(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v23.mp3")
	title := append([]byte{0xFF, 0xFE}, utf16LE("光陰的故事")...)
	frames := [][]byte{
		id3Frame(3, "TIT2", append([]byte{1}, title...), 0),
		id3Frame(3, "TPE1", append([]byte{3}, []byte("罗大佑/Another")...), 0),
		id3Frame(3, "TALB", append([]byte{0}, []byte("Album")...), 0),
		id3Frame(3, "USLT", append([]byte{3, 'e', 'n', 'g', 0}, []byte("[00:00.00]line")...), 0),
		id3Frame(3, "APIC", apicPayload(0, "image/jpeg", 4, jpgCover), 0),
		id3Frame(3, "APIC", apicPayload(0, "image/png", 3, pngCover), 0),
	}
	body := bytes.Join(frames, nil)
	body = addUnsync(body)
	tag := id3Header(3, 0x80, len(body))
	audio := append(tag, body...)
	audio = append(audio, mpegFrames(10)...)
	if err := os.WriteFile(path, audio, 0o600); err != nil {
		t.Fatal(err)
	}

	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "光陰的故事" || meta.Album != "Album" || meta.Format != FormatMP3 || meta.DurationMs != 261 {
		t.Fatalf("metadata = %+v", meta)
	}
	if want := []string{"罗大佑", "Another"}; !slices.Equal(meta.Artists, want) {
		t.Fatalf("artists = %v, want %v", meta.Artists, want)
	}
	if !meta.HasEmbeddedCover || meta.EmbeddedLyrics != "[00:00.00]line" {
		t.Fatalf("cover/lyrics metadata = %+v", meta)
	}
	data, mime, ok := ExtractEmbeddedCover(path)
	if !ok || mime != "image/png" || !bytes.Equal(data, pngCover) {
		t.Fatalf("cover = %x, %q, %v", data, mime, ok)
	}
}

// ID3v2.4 metadata handles synchsafe frame sizes, UTF-16BE, UTF-8, DLI, and frame unsynchronisation.
func TestProbeMP3ID3v24(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v24.mp3")
	lyrics := append([]byte{0xFF, 0xFE}, utf16LE("歌词")...)
	uslt := append([]byte{1, 'e', 'n', 'g', 0, 0}, lyrics...)
	lyricFrameBody := append(synchsafeBytes(len(uslt)), addUnsync(uslt)...)
	frames := [][]byte{
		id3Frame(4, "TIT2", append([]byte{3}, []byte("标题")...), 0),
		id3Frame(4, "TPE1", append([]byte{2}, utf16BE("Artist")...), 0),
		id3Frame(4, "TALB", append([]byte{1, 0xFE, 0xFF}, utf16BE("Album")...), 0),
		id3Frame(4, "TLEN", append([]byte{3}, []byte("1234")...), 0),
		id3Frame(4, "USLT", lyricFrameBody, 0x03),
		id3Frame(4, "APIC", apicPayload(3, "image/png", 3, pngCover), 0),
	}
	audio := append(id3Header(4, 0, len(bytes.Join(frames, nil))), bytes.Join(frames, nil)...)
	audio = append(audio, mpegFrames(2)...)
	if err := os.WriteFile(path, audio, 0o600); err != nil {
		t.Fatal(err)
	}
	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "标题" || meta.Album != "Album" || meta.DurationMs != 1234 {
		t.Fatalf("metadata = %+v", meta)
	}
	if !slices.Equal(meta.Artists, []string{"Artist"}) || meta.EmbeddedLyrics != "歌词" || !meta.HasEmbeddedCover {
		t.Fatalf("metadata = %+v", meta)
	}
}

// ID3v1 fallback decodes both UTF-8 and GBK fields.
func TestProbeMP3ID3v1Fallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		enc  func(string) []byte
	}{
		{"utf8", func(value string) []byte { return []byte(value) }},
		{"gbk", func(value string) []byte {
			data, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(value))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "v1.mp3")
			data := append(mpegFrames(4), id3v1Tag(tc.enc("光阴的故事"), tc.enc("罗大佑"), tc.enc("之乎者也"))...)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			meta, err := Probe(path)
			if err != nil {
				t.Fatal(err)
			}
			if meta.Title != "光阴的故事" || meta.Album != "之乎者也" || !slices.Equal(meta.Artists, []string{"罗大佑"}) {
				t.Fatalf("metadata = %+v", meta)
			}
		})
	}
}

// Xing and VBRI frame counts take precedence over scanning every MP3 frame.
func TestMP3DurationHeaders(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func([]byte)
		want  int64
	}{
		{"xing", func(frame []byte) {
			copy(frame[36:40], "Xing")
			binary.BigEndian.PutUint32(frame[40:44], 1)
			binary.BigEndian.PutUint32(frame[44:48], 100)
		}, 2612},
		{"vbri", func(frame []byte) {
			copy(frame[36:40], "VBRI")
			binary.BigEndian.PutUint32(frame[50:54], 200)
		}, 5224},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := make([]byte, 417)
			copy(frame, []byte{0xFF, 0xFB, 0x90, 0x00})
			tc.build(frame)
			path := filepath.Join(t.TempDir(), "duration.mp3")
			if err := os.WriteFile(path, frame, 0o600); err != nil {
				t.Fatal(err)
			}
			meta, err := Probe(path)
			if err != nil {
				t.Fatal(err)
			}
			if meta.DurationMs != tc.want {
				t.Fatalf("duration = %d, want %d", meta.DurationMs, tc.want)
			}
		})
	}
}

// WAV probing combines fmt timing, LIST/INFO text with GBK fallback, and an embedded ID3 chunk.
func TestProbeWAV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "track.wav")
	format := wavFormatBody(1, 2, 8000, 4, 16)
	artist, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("测试歌手"))
	if err != nil {
		t.Fatal(err)
	}
	info := bytes.NewBufferString("INFO")
	info.Write(wavInfoSubchunk("INAM", []byte("List Title")))
	info.Write(wavInfoSubchunk("IART", artist))
	info.Write(wavInfoSubchunk("IPRD", []byte("List Album")))
	id3 := id3v23Tag(
		id3Frame(3, "TIT2", append([]byte{3}, []byte("Tag Title")...), 0),
		id3Frame(3, "TALB", append([]byte{3}, []byte("Tag Album")...), 0),
		id3Frame(3, "USLT", append([]byte{3, 'e', 'n', 'g', 0}, []byte("embedded lyrics")...), 0),
		id3Frame(3, "APIC", apicPayload(0, "image/png", 3, pngCover), 0),
	)
	data := make([]byte, 8000*4)
	writeWAVFile(t, path, format, data, riffChunk("LIST", info.Bytes()), riffChunk("id3 ", id3))

	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "Tag Title" || meta.Album != "Tag Album" || meta.DurationMs != 1000 || meta.Format != FormatWAV {
		t.Fatalf("metadata = %+v", meta)
	}
	if !slices.Equal(meta.Artists, []string{"测试歌手"}) || meta.EmbeddedLyrics != "embedded lyrics" || !meta.HasEmbeddedCover {
		t.Fatalf("metadata = %+v", meta)
	}
	cover, mime, ok := ExtractEmbeddedCover(path)
	if !ok || mime != "image/png" || !bytes.Equal(cover, pngCover) {
		t.Fatalf("cover = %x, %q, %v", cover, mime, ok)
	}
}

// Filename fallback recognizes track-numbered and plain artist-title stems.
func TestFilenameFallback(t *testing.T) {
	for _, tc := range []struct {
		stem, artist, title string
	}{
		{"01. Artist - Title", "Artist", "Title"},
		{"01 - Artist - Title", "Artist", "Title"},
		{"Artist - Title", "Artist", "Title"},
		{"01. Just a Song", "", "Just a Song"},
		{"Plain Song", "", "Plain Song"},
	} {
		artist, title := parseFilename(tc.stem)
		if artist != tc.artist || title != tc.title {
			t.Errorf("%q = %q, %q; want %q, %q", tc.stem, artist, title, tc.artist, tc.title)
		}
	}

	path := filepath.Join(t.TempDir(), "07. Fallback Artist - Fallback Title.mp3")
	if err := os.WriteFile(path, mpegFrames(2), 0o600); err != nil {
		t.Fatal(err)
	}
	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(meta.Artists, []string{"Fallback Artist"}) || meta.Title != "Fallback Title" {
		t.Fatalf("metadata = %+v", meta)
	}
}

// Sidecar cover and LRC lookup is case-insensitive and decodes UTF-8, UTF-16, and GBK.
func TestSidecarFiles(t *testing.T) {
	dir := t.TempDir()
	audio := filepath.Join(dir, "Track.mp3")
	if err := os.WriteFile(audio, mpegFrames(2), 0o600); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(dir, "Cover.PNG")
	if err := os.WriteFile(coverPath, pngCover, 0o600); err != nil {
		t.Fatal(err)
	}
	meta, err := Probe(audio)
	if err != nil {
		t.Fatal(err)
	}
	if meta.SidecarCoverPath != coverPath {
		t.Fatalf("sidecar cover = %q, want %q", meta.SidecarCoverPath, coverPath)
	}
	preferred := filepath.Join(dir, "Track.JPG")
	if err := os.WriteFile(preferred, jpgCover, 0o600); err != nil {
		t.Fatal(err)
	}
	if meta, err = Probe(audio); err != nil || meta.SidecarCoverPath != preferred {
		t.Fatalf("preferred sidecar = %q, err %v", meta.SidecarCoverPath, err)
	}

	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"utf8-bom", append([]byte{0xEF, 0xBB, 0xBF}, []byte("测试歌词")...), "测试歌词"},
		{"utf16le", append([]byte{0xFF, 0xFE}, utf16LE("测试歌词")...), "测试歌词"},
		{"gbk", func() []byte {
			data, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("测试歌词"))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}(), "测试歌词"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lrc := filepath.Join(dir, "Track.LRC")
			if err := os.WriteFile(lrc, tc.data, 0o600); err != nil {
				t.Fatal(err)
			}
			got, ok := LoadLocalLyrics(audio)
			if !ok || got != tc.want {
				t.Fatalf("lyrics = %q, %v; want %q", got, ok, tc.want)
			}
		})
	}
}

// The bundled FLAC sample probes with its Vorbis tags and exact STREAMINFO duration.
func TestProbeRealFLAC(t *testing.T) {
	path := `D:\Download\Audio\F000000ieyeh2iSY4m.flac`
	if _, err := os.Stat(path); err != nil {
		t.Skip("sample FLAC is not present")
	}
	meta, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "光陰的故事" || meta.Album != "之乎者也" || !slices.Equal(meta.Artists, []string{"罗大佑"}) {
		t.Fatalf("metadata = %+v", meta)
	}
	if math.Abs(float64(meta.DurationMs-201773)) > 500 {
		t.Fatalf("duration = %dms, want about 201773ms", meta.DurationMs)
	}
	if meta.HasEmbeddedCover || meta.EmbeddedLyrics != "" {
		t.Fatalf("unexpected cover or lyrics: %+v", meta)
	}
}

func writeTestFLAC(t *testing.T, path string, info *meta.StreamInfo, tags [][2]string, pictures ...*meta.Picture) {
	t.Helper()
	var buf bytes.Buffer
	blocks := []*meta.Block{{
		Header: meta.Header{Type: meta.TypeVorbisComment, Length: 1},
		Body:   &meta.VorbisComment{Vendor: "test", Tags: tags},
	}}
	for _, picture := range pictures {
		if picture != nil {
			blocks = append(blocks, &meta.Block{
				Header: meta.Header{Type: meta.TypePicture, Length: 1},
				Body:   picture,
			})
		}
	}
	encoder, err := flac.NewEncoder(&buf, info, blocks...)
	if err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mpegFrames(count int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xFF, 0xFB, 0x90, 0x00})
	return bytes.Repeat(frame, count)
}

func id3Header(version, flags byte, size int) []byte {
	header := []byte{'I', 'D', '3', version, 0, flags}
	return append(header, synchsafeBytes(size)...)
}

func id3v23Tag(frames ...[]byte) []byte {
	body := bytes.Join(frames, nil)
	return append(id3Header(3, 0, len(body)), body...)
}

func id3Frame(version byte, id string, payload []byte, flags byte) []byte {
	header := make([]byte, 10)
	copy(header, id)
	if version == 4 {
		copy(header[4:8], synchsafeBytes(len(payload)))
	} else {
		binary.BigEndian.PutUint32(header[4:8], uint32(len(payload)))
	}
	header[9] = flags
	return append(append(header, payload...), make([]byte, 0)...)
}

func synchsafeBytes(value int) []byte {
	return []byte{
		byte(value>>21) & 0x7F,
		byte(value>>14) & 0x7F,
		byte(value>>7) & 0x7F,
		byte(value) & 0x7F,
	}
}

func addUnsync(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i, value := range data {
		out = append(out, value)
		if value == 0xFF && i+1 < len(data) && (data[i+1] == 0 || data[i+1] >= 0xE0) {
			out = append(out, 0)
		}
	}
	return out
}

func utf16LE(value string) []byte {
	units := utf16.Encode([]rune(value))
	out := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(out[i*2:], unit)
	}
	return out
}

func utf16BE(value string) []byte {
	units := utf16.Encode([]rune(value))
	out := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.BigEndian.PutUint16(out[i*2:], unit)
	}
	return out
}

func apicPayload(encoding byte, mime string, kind byte, image []byte) []byte {
	data := []byte{encoding}
	data = append(data, mime...)
	data = append(data, 0, kind, 0)
	return append(data, image...)
}

func id3v1Tag(title, artist, album []byte) []byte {
	tag := make([]byte, 128)
	copy(tag, "TAG")
	copy(tag[3:33], title)
	copy(tag[33:63], artist)
	copy(tag[63:93], album)
	return tag
}

func wavFormatBody(tag, channels uint16, sampleRate uint32, blockAlign, bits uint16) []byte {
	data := make([]byte, 16)
	binary.LittleEndian.PutUint16(data[0:2], tag)
	binary.LittleEndian.PutUint16(data[2:4], channels)
	binary.LittleEndian.PutUint32(data[4:8], sampleRate)
	binary.LittleEndian.PutUint32(data[8:12], sampleRate*uint32(blockAlign))
	binary.LittleEndian.PutUint16(data[12:14], blockAlign)
	binary.LittleEndian.PutUint16(data[14:16], bits)
	return data
}

func wavInfoSubchunk(id string, data []byte) []byte {
	return riffChunk(id, data)
}

func riffChunk(id string, data []byte) []byte {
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

func writeWAVFile(t *testing.T, path string, format, data []byte, extra ...[]byte) {
	t.Helper()
	body := bytes.NewBuffer(nil)
	body.WriteString("WAVE")
	body.Write(riffChunk("fmt ", format))
	body.Write(riffChunk("data", data))
	for _, chunk := range extra {
		body.Write(chunk)
	}
	out := bytes.NewBuffer(nil)
	out.WriteString("RIFF")
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], uint32(body.Len()))
	out.Write(size[:])
	out.Write(body.Bytes())
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
