package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
		return ok && !a.localScanning.Load() && entry.MatchAttempted && hasMatchedLyrics(entry)
	})
	entry, _ := a.localMusic.Get(id)
	if entry.MatchedSongID != 9001 || entry.MatchedCoverURL != "https://cover.test/song.jpg" ||
		!hasMatchedLyrics(entry) {
		t.Fatalf("matched entry = %+v", entry)
	}
	if lrc, trans, timed, ok := a.localMusic.LookupLyrics(id); !ok || lrc != "[00:00.00]matched" || trans != "[00:00.00]translation" || timed != "" {
		t.Fatalf("matched lyrics = %q, %q, %q, %v", lrc, trans, timed, ok)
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
	if err := a.localMusic.Flush(); err != nil {
		t.Fatal(err)
	}

	reloaded := newLocalMusicLibrary(filepath.Join(dataDir, localMusicIndexName))
	persisted, ok := reloaded.Get(id)
	if !ok || !persisted.MatchAttempted || !hasMatchedLyrics(persisted) || persisted.MatchedSongID != 9001 {
		t.Fatalf("persisted match = %+v, ok=%v", persisted, ok)
	}
	if lrc, trans, _, ok := reloaded.LookupLyrics(id); !ok || lrc != "[00:00.00]matched" || trans != "[00:00.00]translation" {
		t.Fatalf("reloaded lyrics = %q, %q, %v", lrc, trans, ok)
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
	a.localMusic.UpdateMatch(cachedEntry.Track.ID, localMatchUpdate{
		Attempted: true,
		LRC:       "[00:00.00]缓存歌词",
		Trans:     "[00:00.00]cached translation",
	})
	if err := a.localMusic.Flush(); err != nil {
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
	if !ok || lrc != "[00:00.00]缓存歌词" || trans != "[00:00.00]cached translation" || timed != "" {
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
	if entry.MatchedCoverURL != "" || hasMatchedLyrics(entry) {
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

func writeLocalEntryFixture(t *testing.T, dir, name, title string, seconds int) localMusicEntry {
	t.Helper()
	path := filepath.Join(dir, name)
	writeLocalTestWAV(t, path, title, "歌手", seconds, false, false)
	meta, err := localmusic.Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	return localMusicEntryFromProbe(path, meta, time.Time{}, time.Now())
}

// Version 1 local music migrates inline matched lyrics into dedicated files
// and later lookups read those files lazily.
func TestLocalMusicMigratesInlineLyricsToExternalFiles(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, localMusicIndexName)
	entry := writeLocalEntryFixture(t, dir, "migrated.wav", "迁移本地歌曲", 1)
	entry.MatchAttempted = true
	entry.MatchedSongID = 9201
	legacy := legacyLocalMusicIndex{
		Version: 1,
		Tracks: []legacyLocalMusicEntry{{
			localMusicEntry: entry,
			MatchedLRC:      "[00:01.00]本地迁移歌词",
			MatchedTrans:    "[00:01.00]local migrated translation",
			MatchedTimed:    "local-migrated-timed",
		}},
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indexPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	manager := newLocalMusicLibrary(indexPath)
	got, ok := manager.Get(entry.Track.ID)
	if !ok || !got.LyricsSaved || got.LyricsPath != manager.lyricsPathForID(entry.Track.ID) {
		t.Fatalf("migrated local entry = %+v, ok=%v", got, ok)
	}
	if !strings.Contains(got.LyricsPath, localMusicLyricsDirName) {
		t.Fatalf("local lyrics path = %q", got.LyricsPath)
	}
	persisted, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "本地迁移歌词") || strings.Contains(string(persisted), "matchedLRC") {
		t.Fatalf("migrated local_music.json contains inline lyrics: %s", persisted)
	}
	var index localMusicIndex
	if err := json.Unmarshal(persisted, &index); err != nil || index.Version != localMusicVersion {
		t.Fatalf("migrated local_music.json = %s, %v", persisted, err)
	}
	if lrc, trans, timed, ok := manager.LookupLyrics(entry.Track.ID); !ok || lrc != "[00:01.00]本地迁移歌词" || trans != "[00:01.00]local migrated translation" || timed != "local-migrated-timed" {
		t.Fatalf("migrated local lyrics = %q, %q, %q, %v", lrc, trans, timed, ok)
	}
	if err := writeSavedLyrics(got.LyricsPath, savedLyrics{LRC: "[00:08.00]磁盘本地歌词"}); err != nil {
		t.Fatal(err)
	}
	if lrc, _, _, ok := manager.LookupLyrics(entry.Track.ID); !ok || lrc != "[00:08.00]磁盘本地歌词" {
		t.Fatalf("lazy local lyrics lookup = %q, %v", lrc, ok)
	}
}

// A failed local lyrics migration keeps the v1 index and inline lyrics
// available so a later save cannot silently discard the old content.
func TestLocalMusicPreservesLyricsWhenMigrationFails(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, localMusicIndexName)
	entry := writeLocalEntryFixture(t, dir, "migration-failure.wav", "迁移失败歌曲", 1)
	if err := os.WriteFile(filepath.Join(dir, localMusicLyricsDirName), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := legacyLocalMusicIndex{
		Version: 1,
		Tracks: []legacyLocalMusicEntry{{
			localMusicEntry: entry,
			MatchedLRC:      "[00:01.00]保留本地歌词",
		}},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indexPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	manager := newLocalMusicLibrary(indexPath)
	if lrc, _, _, ok := manager.LookupLyrics(entry.Track.ID); !ok || lrc != "[00:01.00]保留本地歌词" {
		t.Fatalf("lyrics after failed migration = %q, %v", lrc, ok)
	}
	var before legacyLocalMusicIndex
	persisted, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(persisted, &before); err != nil || before.Version != 1 {
		t.Fatalf("failed migration rewrote index = %s, %v", persisted, err)
	}
	if !manager.UpdateMatch(entry.Track.ID, localMatchUpdate{Attempted: true}) {
		t.Fatal("failed to update migrated entry")
	}
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	persisted, err = os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	var after legacyLocalMusicIndex
	if err := json.Unmarshal(persisted, &after); err != nil || after.Version != 1 || after.Tracks[0].MatchedLRC != before.Tracks[0].MatchedLRC {
		t.Fatalf("later save discarded failed migration lyrics = %s, %v", persisted, err)
	}
}

// Missing or corrupt local lyrics files clear only the lyrics metadata, never
// removing the imported track.
func TestLocalMusicClearsMissingOrCorruptLyrics(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, localMusicIndexName)
	manager := newLocalMusicLibrary(indexPath)
	entry := writeLocalEntryFixture(t, dir, "keep.wav", "保留本地歌曲", 1)
	if _, _, err := manager.MergeScanned([]localMusicEntry{entry}); err != nil {
		t.Fatal(err)
	}
	manager.UpdateMatch(entry.Track.ID, localMatchUpdate{Attempted: true, LRC: "[00:02.00]本地歌词"})
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	path := manager.lyricsPathForID(entry.Track.ID)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	reloaded := newLocalMusicLibrary(indexPath)
	got, ok := reloaded.Get(entry.Track.ID)
	if !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("local entry after missing lyrics = %+v, %v", got, ok)
	}
	if _, _, _, ok := reloaded.LookupLyrics(entry.Track.ID); ok {
		t.Fatal("missing local lyrics resolved")
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got.LyricsPath = path
	got.LyricsSaved = true
	if err := reloaded.ReplaceTracks([]localMusicEntry{got}); err != nil {
		t.Fatal(err)
	}
	reloaded = newLocalMusicLibrary(indexPath)
	if got, ok := reloaded.Get(entry.Track.ID); !ok || !got.LyricsSaved {
		t.Fatalf("local entry with corrupt lyrics was dropped: %+v, %v", got, ok)
	}
	if _, _, _, ok := reloaded.LookupLyrics(entry.Track.ID); ok {
		t.Fatal("corrupt local lyrics resolved")
	}
	if got, ok := reloaded.Get(entry.Track.ID); !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("corrupt local lyrics metadata was not cleared: %+v, %v", got, ok)
	}
}

// Local lyrics files are cleaned on replacement, removal and clearing without
// ever touching files outside local_music_lyrics.
func TestLocalMusicCleansExternalLyrics(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, localMusicIndexName)
	manager := newLocalMusicLibrary(indexPath)
	first := writeLocalEntryFixture(t, dir, "first.wav", "第一首", 1)
	second := writeLocalEntryFixture(t, dir, "second.wav", "第二首", 2)
	third := writeLocalEntryFixture(t, dir, "third.wav", "第三首", 3)
	if _, _, err := manager.MergeScanned([]localMusicEntry{first, second, third}); err != nil {
		t.Fatal(err)
	}
	for i, entry := range []localMusicEntry{first, second, third} {
		manager.UpdateMatch(entry.Track.ID, localMatchUpdate{
			Attempted: true,
			LRC:       "[00:0" + strconv.Itoa(i+1) + ".00]歌词",
		})
	}
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		manager.lyricsPathForID(first.Track.ID),
		manager.lyricsPathForID(second.Track.ID),
		manager.lyricsPathForID(third.Track.ID),
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("local lyrics file missing before cleanup: %v", err)
		}
	}

	if ok, err := manager.Remove(first.Track.ID); err != nil || !ok {
		t.Fatalf("remove local track = %v, %v", ok, err)
	}
	if _, err := os.Stat(paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed local lyrics still exist: %v", err)
	}

	if _, _, err := manager.MergeScanned([]localMusicEntry{writeLocalEntryFixture(t, dir, "second.wav", "第二首", 2)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths[1]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replaced local lyrics still exist: %v", err)
	}

	if err := manager.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths[2]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleared local lyrics still exist: %v", err)
	}

	escapeEntry := writeLocalEntryFixture(t, dir, "escape.wav", "越界歌词", 1)
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := writeSavedLyrics(outside, savedLyrics{LRC: "[00:09.00]outside"}); err != nil {
		t.Fatal(err)
	}
	escapeEntry.LyricsPath = outside
	escapeEntry.LyricsSaved = true
	if _, _, err := manager.MergeScanned([]localMusicEntry{escapeEntry}); err != nil {
		t.Fatal(err)
	}
	if got, ok := manager.Get(escapeEntry.Track.ID); !ok || got.LyricsPath != "" || got.LyricsSaved {
		t.Fatalf("outside local lyrics path was kept: %+v, %v", got, ok)
	}
	if removed, err := manager.Remove(escapeEntry.Track.ID); err != nil || !removed {
		t.Fatalf("failed to remove escape entry: %v, %v", removed, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside local lyrics were removed: %v", err)
	}
}

// Rapid online match updates coalesce into one index write, Flush persists all
// of them, and the debounce timer eventually writes a single pending update.
func TestLocalMusicCoalescesDebouncedMatchSaves(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, localMusicIndexName)
	manager := newLocalMusicLibrary(indexPath)
	entries := make([]localMusicEntry, 0, 5)
	for i := 0; i < 5; i++ {
		entries = append(entries, writeLocalEntryFixture(t, dir, "match-"+strconv.Itoa(i)+".wav", "匹配歌曲"+strconv.Itoa(i), i+1))
	}
	if _, _, err := manager.MergeScanned(entries); err != nil {
		t.Fatal(err)
	}
	manager.saveDelay = time.Hour
	before := manager.indexWrites.Load()
	for i, entry := range entries {
		manager.UpdateMatch(entry.Track.ID, localMatchUpdate{
			Attempted: true,
			SongID:    int64(9300 + i),
			LRC:       "[00:0" + strconv.Itoa(i+1) + ".00]匹配歌词",
			Trans:     "[00:0" + strconv.Itoa(i+1) + ".00]matched translation",
		})
	}
	if got := manager.indexWrites.Load(); got != before {
		t.Fatalf("match updates wrote index %d times before flush", got-before)
	}
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := manager.indexWrites.Load(); got != before+1 {
		t.Fatalf("flushed match updates wrote %d times, want 1", got-before)
	}
	reloaded := newLocalMusicLibrary(indexPath)
	for i, entry := range entries {
		got, ok := reloaded.Get(entry.Track.ID)
		if !ok || !got.MatchAttempted || got.MatchedSongID != int64(9300+i) || !hasMatchedLyrics(got) {
			t.Fatalf("persisted match %d = %+v, ok=%v", i, got, ok)
		}
		lrc, trans, _, ok := reloaded.LookupLyrics(entry.Track.ID)
		if !ok || lrc != "[00:0"+strconv.Itoa(i+1)+".00]匹配歌词" || trans != "[00:0"+strconv.Itoa(i+1)+".00]matched translation" {
			t.Fatalf("persisted match lyrics %d = %q, %q, %v", i, lrc, trans, ok)
		}
	}

	manager.saveDelay = 20 * time.Millisecond
	before = manager.indexWrites.Load()
	manager.UpdateMatch(entries[0].Track.ID, localMatchUpdate{Attempted: true, SongID: 9999})
	deadline := time.Now().Add(2 * time.Second)
	for manager.indexWrites.Load() == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if manager.indexWrites.Load() != before+1 {
		t.Fatalf("debounced write count = %d, want 1", manager.indexWrites.Load()-before)
	}
	reloaded = newLocalMusicLibrary(indexPath)
	if got, ok := reloaded.Get(entries[0].Track.ID); !ok || got.MatchedSongID != 9999 {
		t.Fatalf("debounced match was not persisted: %+v, %v", got, ok)
	}
}

// Partial match updates preserve lyric fields that were written by an earlier
// update instead of replacing the external file with empty fields.
func TestLocalMusicPartialMatchUpdatePreservesLyrics(t *testing.T) {
	dir := t.TempDir()
	manager := newLocalMusicLibrary(filepath.Join(dir, localMusicIndexName))
	entry := writeLocalEntryFixture(t, dir, "partial-match.wav", "部分匹配", 1)
	if _, _, err := manager.MergeScanned([]localMusicEntry{entry}); err != nil {
		t.Fatal(err)
	}
	manager.UpdateMatch(entry.Track.ID, localMatchUpdate{Attempted: true, LRC: "lrc", Trans: "translation", Timed: "timed"})
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	manager.UpdateMatch(entry.Track.ID, localMatchUpdate{Trans: "updated translation"})
	if err := manager.Flush(); err != nil {
		t.Fatal(err)
	}
	lrc, trans, timed, ok := manager.LookupLyrics(entry.Track.ID)
	if !ok || lrc != "lrc" || trans != "updated translation" || timed != "timed" {
		t.Fatalf("partial match lyrics = %q, %q, %q, %v", lrc, trans, timed, ok)
	}
}

// The local ID index follows every mutation and is rebuilt after reload.
func TestLocalMusicMaintainsIDIndexAcrossMutations(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, localMusicIndexName)
	manager := newLocalMusicLibrary(indexPath)
	entries := []localMusicEntry{
		writeLocalEntryFixture(t, dir, "a.wav", "索引甲", 1),
		writeLocalEntryFixture(t, dir, "b.wav", "索引乙", 2),
		writeLocalEntryFixture(t, dir, "c.wav", "索引丙", 3),
	}
	if _, _, err := manager.MergeScanned(entries); err != nil {
		t.Fatal(err)
	}
	for i, entry := range manager.List() {
		if manager.byID[entry.Track.ID] != i {
			t.Fatalf("initial byID[%d] = %d, want %d", entry.Track.ID, manager.byID[entry.Track.ID], i)
		}
	}
	if ok, err := manager.Remove(entries[1].Track.ID); err != nil || !ok {
		t.Fatalf("remove indexed track = %v, %v", ok, err)
	}
	if _, exists := manager.byID[entries[1].Track.ID]; exists {
		t.Fatal("removed ID remains in local byID")
	}
	for i, entry := range manager.List() {
		if manager.byID[entry.Track.ID] != i {
			t.Fatalf("byID after remove = %d, want %d", manager.byID[entry.Track.ID], i)
		}
	}

	remaining := manager.List()
	slices.Reverse(remaining)
	if err := manager.ReplaceTracks(remaining); err != nil {
		t.Fatal(err)
	}
	for i, entry := range manager.List() {
		if manager.byID[entry.Track.ID] != i || !manager.Has(entry.Track.ID) {
			t.Fatalf("byID after replace = %d, want %d", manager.byID[entry.Track.ID], i)
		}
	}
	reloaded := newLocalMusicLibrary(indexPath)
	if len(reloaded.byID) != len(remaining) {
		t.Fatalf("reloaded byID count = %d, want %d", len(reloaded.byID), len(remaining))
	}
	for i, entry := range reloaded.List() {
		if reloaded.byID[entry.Track.ID] != i {
			t.Fatalf("reloaded byID = %d, want %d", reloaded.byID[entry.Track.ID], i)
		}
	}
	if err := reloaded.Clear(); err != nil {
		t.Fatal(err)
	}
	if len(reloaded.byID) != 0 {
		t.Fatalf("clear left local byID entries: %d", len(reloaded.byID))
	}
}
