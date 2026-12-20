package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lilt/internal/localmusic"
	"lilt/internal/qqmusic"
)

func localTestWAVBytes(title, artist string, seconds int) []byte {
	const sampleRate = 8000
	frames := sampleRate * seconds
	dataSize := frames * 2
	chunk := func(id string, data []byte) []byte {
		out := make([]byte, 0, 8+len(data)+1)
		out = append(out, id...)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(data)))
		out = append(out, data...)
		if len(data)&1 != 0 {
			out = append(out, 0)
		}
		return out
	}
	infoChunk := func(id, value string) []byte {
		return chunk(id, append([]byte(value), 0))
	}
	var fmtChunk [16]byte
	binary.LittleEndian.PutUint16(fmtChunk[0:2], 1)
	binary.LittleEndian.PutUint16(fmtChunk[2:4], 1)
	binary.LittleEndian.PutUint32(fmtChunk[4:8], sampleRate)
	binary.LittleEndian.PutUint32(fmtChunk[8:12], sampleRate*2)
	binary.LittleEndian.PutUint16(fmtChunk[12:14], 2)
	binary.LittleEndian.PutUint16(fmtChunk[14:16], 16)
	info := append([]byte("INFO"), infoChunk("INAM", title)...)
	info = append(info, infoChunk("IART", artist)...)
	body := append([]byte("WAVE"), chunk("fmt ", fmtChunk[:])...)
	body = append(body, chunk("data", make([]byte, dataSize))...)
	body = append(body, chunk("LIST", info)...)
	out := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(out, body...)
}

func writeLocalTestWAV(t *testing.T, path, title, artist string, seconds int, cover, lyrics bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, localTestWAVBytes(title, artist, seconds), 0o600); err != nil {
		t.Fatal(err)
	}
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	if cover {
		if err := os.WriteFile(stem+".png", coverData(t), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if lyrics {
		if err := os.WriteFile(stem+".lrc", []byte("[00:00.00]本地歌词"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalMusicImportFilesPersistDedupRemoveClear(t *testing.T) {
	a, dataDir := localTestApp(t)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }

	musicDir := t.TempDir()
	first := filepath.Join(musicDir, "first.wav")
	second := filepath.Join(musicDir, "second.wav")
	writeLocalTestWAV(t, first, "第一首", "歌手甲", 1, true, true)
	writeLocalTestWAV(t, second, "第二首", "歌手乙", 2, true, true)

	var gotOptions mygo.OpenDialogOptions
	originalPicker := pickLocalAudio
	t.Cleanup(func() { pickLocalAudio = originalPicker })
	pickLocalAudio = func(opts mygo.OpenDialogOptions) ([]string, error) {
		gotOptions = opts
		return []string{first, first, second}, nil
	}

	a.importLocalFiles()
	pumpPosts(t, posted, func() bool {
		return !a.localScanning.Load() && a.toast == "已导入 2 首本地音乐"
	})
	if !gotOptions.Multiple || gotOptions.Directory {
		t.Fatalf("file picker options = %+v", gotOptions)
	}
	if len(gotOptions.Filters) != 1 || !slices.Equal(gotOptions.Filters[0].Extensions, []string{"flac", "mp3", "wav"}) {
		t.Fatalf("file picker filters = %+v", gotOptions.Filters)
	}

	entries := a.localMusic.List()
	if len(entries) != 2 {
		t.Fatalf("imported entries = %d, want 2", len(entries))
	}
	byPath := map[string]localMusicEntry{}
	for _, entry := range entries {
		if entry.Track.ID >= 0 || entry.Track.ID != localmusic.TrackID(entry.FilePath) {
			t.Fatalf("local ID = %d for %q", entry.Track.ID, entry.FilePath)
		}
		if entry.Format != "wav" || entry.Size <= 0 || entry.ModTime.IsZero() || !entry.HasLocalLyrics {
			t.Fatalf("imported entry = %+v", entry)
		}
		if entry.Track.Album.PicURL != localmusic.FileCoverURL(entry.SidecarCoverPath) {
			t.Fatalf("cover URI = %q", entry.Track.Album.PicURL)
		}
		byPath[entry.FilePath] = entry
	}
	if byPath[first].Track.Name != "第一首" || byPath[second].Track.Name != "第二首" {
		t.Fatalf("imported titles = %q, %q", byPath[first].Track.Name, byPath[second].Track.Name)
	}

	indexPath := filepath.Join(dataDir, localMusicIndexName)
	data, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	var index localMusicIndex
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	if index.Version != localMusicVersion || len(index.Tracks) != 2 {
		t.Fatalf("persisted index = version %d, %d tracks", index.Version, len(index.Tracks))
	}

	a.importLocalFiles()
	pumpPosts(t, posted, func() bool {
		return !a.localScanning.Load() && a.toast == "未发现新的本地音乐"
	})
	if len(a.localMusic.List()) != 2 {
		t.Fatal("re-import duplicated library entries")
	}

	reloaded := newLocalMusicLibrary(indexPath)
	reloadedEntries := reloaded.List()
	if len(reloadedEntries) != 2 {
		t.Fatalf("reloaded entries = %d, want 2", len(reloadedEntries))
	}
	for _, entry := range reloadedEntries {
		if entry.Track.ID != localmusic.TrackID(entry.FilePath) || entry.Track.Album.PicURL == "" {
			t.Fatalf("reloaded entry = %+v", entry)
		}
	}

	firstID := byPath[first].Track.ID
	a.removeLocalMusic(firstID)
	if len(a.localMusic.List()) != 1 {
		t.Fatal("remove did not update the library")
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("remove deleted the original file: %v", err)
	}

	a.clearLocalMusic()
	if len(a.localMusic.List()) != 0 || len(a.localMusic.Folders()) != 0 {
		t.Fatal("clear did not empty the library")
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("clear deleted original file %q: %v", path, err)
		}
	}
}

func TestLocalMusicImportFolderRescan(t *testing.T) {
	a, _ := localTestApp(t)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }

	root := t.TempDir()
	first := filepath.Join(root, "first.wav")
	second := filepath.Join(root, "disc", "second.wav")
	writeLocalTestWAV(t, first, "旧标题", "歌手", 1, true, true)
	writeLocalTestWAV(t, second, "会被删除", "歌手", 1, true, true)
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}

	originalPicker := pickLocalAudio
	t.Cleanup(func() { pickLocalAudio = originalPicker })
	var gotOptions mygo.OpenDialogOptions
	pickLocalAudio = func(opts mygo.OpenDialogOptions) ([]string, error) {
		gotOptions = opts
		return []string{root}, nil
	}

	a.importLocalFolder()
	pumpPosts(t, posted, func() bool {
		return !a.localScanning.Load() && a.toast == "已导入 2 首本地音乐"
	})
	if !gotOptions.Directory {
		t.Fatalf("folder picker options = %+v", gotOptions)
	}
	if folders := a.localMusic.Folders(); len(folders) != 1 || folders[0] != root {
		t.Fatalf("folders = %v", folders)
	}
	if len(a.localMusic.List()) != 2 {
		t.Fatalf("folder import entries = %d, want 2", len(a.localMusic.List()))
	}

	third := filepath.Join(root, "disc", "third.wav")
	writeLocalTestWAV(t, first, "修改后的标题", "歌手", 2, true, true)
	writeLocalTestWAV(t, third, "新文件", "歌手", 1, true, true)
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}

	a.rescanLocalMusic()
	pumpPosts(t, posted, func() bool {
		return !a.localScanning.Load() && a.toast == "本地音乐已更新"
	})
	entries := a.localMusic.List()
	if len(entries) != 2 {
		t.Fatalf("rescan entries = %d, want 2", len(entries))
	}
	got := map[string]localMusicEntry{}
	for _, entry := range entries {
		got[entry.FilePath] = entry
	}
	if got[first].Track.Name != "修改后的标题" {
		t.Fatalf("changed file title = %q", got[first].Track.Name)
	}
	if _, ok := got[second]; ok {
		t.Fatal("rescan kept a missing file")
	}
	if _, ok := got[third]; !ok {
		t.Fatal("rescan did not add a new file")
	}
}

func TestLocalMusicOnlineMatchingAndLocalPriority(t *testing.T) {
	local := qqmusic.Track{
		ID:       -10,
		Name:     "光陰的故事",
		Artists:  []qqmusic.Artist{{Name: "羅大佑"}},
		Duration: 201773,
	}
	wanted := qqmusic.Track{
		ID:       7001,
		Name:     "光阴的故事",
		Artists:  []qqmusic.Artist{{Name: "罗大佑"}},
		Duration: 202500,
		Album:    qqmusic.Album{Name: "在线专辑", PicURL: "https://cover.test/wanted.jpg"},
	}
	wrongArtist := qqmusic.Track{
		ID:       7002,
		Name:     "光阴的故事",
		Artists:  []qqmusic.Artist{{Name: "别的歌手"}},
		Duration: 202000,
	}
	unrelated := qqmusic.Track{
		ID:       7003,
		Name:     "完全不相关的歌",
		Artists:  []qqmusic.Artist{{Name: "罗大佑"}},
		Duration: 201900,
	}
	if scoreLocalMatch(local, wanted) < localMatchThreshold {
		t.Fatalf("traditional/simplified candidate score = %d", scoreLocalMatch(local, wanted))
	}
	if scoreLocalMatch(local, wrongArtist) >= localMatchThreshold {
		t.Fatalf("wrong-artist candidate score = %d", scoreLocalMatch(local, wrongArtist))
	}
	got, ok := bestLocalMatch(local, []qqmusic.Track{unrelated, wrongArtist, wanted})
	if !ok || got.ID != wanted.ID {
		t.Fatalf("best match = %+v, %v; want %d", got, ok, wanted.ID)
	}

	priority := localMusicEntry{
		FilePath:         filepath.Join(t.TempDir(), "track.wav"),
		HasEmbeddedCover: true,
		SidecarCoverPath: "sidecar.png",
		MatchedCoverURL:  "https://cover.test/online.jpg",
	}
	applyEntryCover(&priority)
	if priority.Track.Album.PicURL != localmusic.EmbeddedCoverURL(priority.FilePath) {
		t.Fatalf("embedded cover did not win: %q", priority.Track.Album.PicURL)
	}
	priority.HasEmbeddedCover = false
	applyEntryCover(&priority)
	if priority.Track.Album.PicURL != localmusic.FileCoverURL(priority.SidecarCoverPath) {
		t.Fatalf("sidecar cover did not win: %q", priority.Track.Album.PicURL)
	}
	priority.SidecarCoverPath = ""
	applyEntryCover(&priority)
	if priority.Track.Album.PicURL != priority.MatchedCoverURL {
		t.Fatalf("matched cover fallback = %q", priority.Track.Album.PicURL)
	}
}

func TestLocalMusicEnrichmentPersistsMatch(t *testing.T) {
	a, dataDir := localTestApp(t)
	posted := make(chan func(), 32)
	a.postFn = func(fn func()) { posted <- fn }

	musicDir := t.TempDir()
	path := filepath.Join(musicDir, "traditional.wav")
	writeLocalTestWAV(t, path, "光陰的故事", "罗大佑", 2, false, false)

	searchCalls := make(chan string, 4)
	lyricsCalls := make(chan int64, 4)
	originalSearch, originalLyrics := searchLocalMatch, lyricsLocalMatch
	t.Cleanup(func() { searchLocalMatch, lyricsLocalMatch = originalSearch, originalLyrics })
	searchLocalMatch = func(_ context.Context, query string, limit int) ([]qqmusic.Track, error) {
		searchCalls <- query
		if limit < 5 {
			t.Errorf("match search limit = %d, want room for alternatives", limit)
		}
		return []qqmusic.Track{{
			ID:       9001,
			Name:     "光阴的故事",
			Artists:  []qqmusic.Artist{{Name: "罗大佑"}},
			Album:    qqmusic.Album{Name: "在线专辑", PicURL: "https://cover.test/song.jpg"},
			Duration: 2500,
		}}, nil
	}
	lyricsLocalMatch = func(_ context.Context, id int64) (string, string, string, error) {
		lyricsCalls <- id
		return "[00:00.00]matched", "[00:00.00]translation", "", nil
	}

	originalPicker := pickLocalAudio
	t.Cleanup(func() { pickLocalAudio = originalPicker })
	pickLocalAudio = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{path}, nil
	}

	a.importLocalFiles()
	id := localmusic.TrackID(path)
	pumpPosts(t, posted, func() bool {
		entry, ok := a.localMusic.Get(id)
		return ok && !a.localScanning.Load() && entry.MatchAttempted && entry.MatchedLRC != ""
	})
	entry, _ := a.localMusic.Get(id)
	if entry.MatchedSongID != 9001 || entry.MatchedCoverURL != "https://cover.test/song.jpg" ||
		entry.MatchedLRC != "[00:00.00]matched" || entry.MatchedTrans != "[00:00.00]translation" {
		t.Fatalf("matched entry = %+v", entry)
	}
	if entry.Track.Name != "光陰的故事" || entry.Track.Artists[0].Name != "罗大佑" || entry.Track.Album.Name != "" {
		t.Fatalf("matching overwrote local tags: %+v", entry.Track)
	}
	if entry.Track.Album.PicURL != "https://cover.test/song.jpg" {
		t.Fatalf("matched cover URI = %q", entry.Track.Album.PicURL)
	}
	if query := <-searchCalls; !strings.Contains(query, "光陰的故事") || !strings.Contains(query, "罗大佑") {
		t.Fatalf("match query = %q", query)
	}
	if lyricsID := <-lyricsCalls; lyricsID != 9001 {
		t.Fatalf("lyrics track = %d, want 9001", lyricsID)
	}

	reloaded := newLocalMusicLibrary(filepath.Join(dataDir, localMusicIndexName))
	persisted, ok := reloaded.Get(id)
	if !ok || !persisted.MatchAttempted || persisted.MatchedLRC == "" || persisted.MatchedSongID != 9001 {
		t.Fatalf("persisted match = %+v, ok=%v", persisted, ok)
	}
}

func TestLocalMusicLyricsPriorityAndOnDemand(t *testing.T) {
	a, _ := localTestApp(t)
	dir := t.TempDir()

	localPath := filepath.Join(dir, "local-lyrics.wav")
	writeLocalTestWAV(t, localPath, "本地歌词歌曲", "歌手", 1, true, true)
	localMeta, err := localmusic.Probe(localPath)
	if err != nil {
		t.Fatal(err)
	}
	localEntry := localMusicEntryFromProbe(localPath, localMeta, time.Time{}, time.Now())

	cachedPath := filepath.Join(dir, "cached-lyrics.wav")
	writeLocalTestWAV(t, cachedPath, "缓存歌词歌曲", "歌手", 1, false, false)
	cachedMeta, err := localmusic.Probe(cachedPath)
	if err != nil {
		t.Fatal(err)
	}
	cachedEntry := localMusicEntryFromProbe(cachedPath, cachedMeta, time.Time{}, time.Now())
	cachedEntry.MatchAttempted = true
	cachedEntry.MatchedLRC = "[00:00.00]缓存歌词"
	cachedEntry.MatchedTrans = "[00:00.00]cached translation"

	onlinePath := filepath.Join(dir, "online-lyrics.wav")
	writeLocalTestWAV(t, onlinePath, "按需歌曲", "按需歌手", 1, false, false)
	onlineMeta, err := localmusic.Probe(onlinePath)
	if err != nil {
		t.Fatal(err)
	}
	onlineEntry := localMusicEntryFromProbe(onlinePath, onlineMeta, time.Time{}, time.Now())

	if _, _, err := a.localMusic.MergeScanned([]localMusicEntry{localEntry, cachedEntry, onlineEntry}); err != nil {
		t.Fatal(err)
	}

	searchCalls, lyricsCalls := 0, 0
	originalSearch, originalLyrics := searchLocalMatch, lyricsLocalMatch
	t.Cleanup(func() { searchLocalMatch, lyricsLocalMatch = originalSearch, originalLyrics })
	searchLocalMatch = func(_ context.Context, query string, _ int) ([]qqmusic.Track, error) {
		searchCalls++
		if !strings.Contains(query, "按需歌曲") {
			t.Fatalf("on-demand query = %q", query)
		}
		return []qqmusic.Track{{
			ID:       9101,
			Name:     "按需歌曲",
			Artists:  []qqmusic.Artist{{Name: "按需歌手"}},
			Duration: 1000,
		}}, nil
	}
	lyricsLocalMatch = func(context.Context, int64) (string, string, string, error) {
		lyricsCalls++
		return "[00:00.00]在线歌词", "[00:00.00]online translation", "", nil
	}

	lrc, trans, timed, ok := a.localTrackLyrics(context.Background(), localEntry.Track)
	if !ok || lrc != "[00:00.00]本地歌词" || trans != "" || timed != "" {
		t.Fatalf("local lyrics = %q / %q / %q, %v", lrc, trans, timed, ok)
	}
	if searchCalls != 0 || lyricsCalls != 0 {
		t.Fatalf("local lyrics triggered matching: search=%d lyrics=%d", searchCalls, lyricsCalls)
	}

	lrc, trans, timed, ok = a.localTrackLyrics(context.Background(), cachedEntry.Track)
	if !ok || lrc != cachedEntry.MatchedLRC || trans != cachedEntry.MatchedTrans || timed != "" {
		t.Fatalf("cached lyrics = %q / %q / %q, %v", lrc, trans, timed, ok)
	}
	if searchCalls != 0 {
		t.Fatal("cached lyrics triggered a match")
	}

	lrc, trans, timed, ok = a.localTrackLyrics(context.Background(), onlineEntry.Track)
	if !ok || lrc != "[00:00.00]在线歌词" || trans != "[00:00.00]online translation" || timed != "" {
		t.Fatalf("on-demand lyrics = %q / %q / %q, %v", lrc, trans, timed, ok)
	}
	if searchCalls != 1 || lyricsCalls != 1 {
		t.Fatalf("on-demand matching calls: search=%d lyrics=%d", searchCalls, lyricsCalls)
	}
}

func TestLocalMusicRematchPreservesLocalCoverAndLyrics(t *testing.T) {
	a, _ := localTestApp(t)
	posted := make(chan func(), 16)
	a.postFn = func(fn func()) { posted <- fn }

	dir := t.TempDir()
	path := filepath.Join(dir, "local.wav")
	writeLocalTestWAV(t, path, "本地歌曲", "本地歌手", 1, true, true)
	originalPicker := pickLocalAudio
	t.Cleanup(func() { pickLocalAudio = originalPicker })
	pickLocalAudio = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{path}, nil
	}

	a.importLocalFiles()
	id := localmusic.TrackID(path)
	pumpPosts(t, posted, func() bool {
		return !a.localScanning.Load() && a.localMusic.Has(id)
	})
	before, _ := a.localMusic.Get(id)
	if !before.HasLocalLyrics || before.SidecarCoverPath == "" || before.Track.Album.PicURL != localmusic.FileCoverURL(before.SidecarCoverPath) {
		t.Fatalf("local entry before rematch = %+v", before)
	}

	lyricsCalls := 0
	searchCalls := make(chan struct{}, 2)
	originalSearch, originalLyrics := searchLocalMatch, lyricsLocalMatch
	t.Cleanup(func() { searchLocalMatch, lyricsLocalMatch = originalSearch, originalLyrics })
	searchLocalMatch = func(context.Context, string, int) ([]qqmusic.Track, error) {
		searchCalls <- struct{}{}
		return []qqmusic.Track{{
			ID:       9010,
			Name:     "本地歌曲",
			Artists:  []qqmusic.Artist{{Name: "本地歌手"}},
			Album:    qqmusic.Album{Name: "在线专辑", PicURL: "https://cover.test/should-not-win.jpg"},
			Duration: 1000,
		}}, nil
	}
	lyricsLocalMatch = func(context.Context, int64) (string, string, string, error) {
		lyricsCalls++
		return "online lyrics", "", "", nil
	}

	a.rematchLocalTrack(id)
	pumpPosts(t, posted, func() bool {
		entry, ok := a.localMusic.Get(id)
		return ok && entry.MatchAttempted
	})
	entry, _ := a.localMusic.Get(id)
	if entry.MatchedCoverURL != "" || entry.MatchedLRC != "" || entry.MatchedTrans != "" || entry.MatchedTimed != "" {
		t.Fatalf("online match replaced local media: %+v", entry)
	}
	if entry.Track.Album.PicURL != localmusic.FileCoverURL(entry.SidecarCoverPath) {
		t.Fatalf("local cover URI changed: %q", entry.Track.Album.PicURL)
	}
	if entry.Track.Name != before.Track.Name || entry.Track.Artists[0].Name != before.Track.Artists[0].Name || entry.Track.Album.Name != before.Track.Album.Name {
		t.Fatalf("rematch changed local tags: %+v", entry.Track)
	}
	select {
	case <-searchCalls:
	default:
		t.Fatal("manual rematch did not search")
	}
	if lyricsCalls != 0 {
		t.Fatalf("manual rematch fetched online lyrics %d times despite local lyrics", lyricsCalls)
	}
}
