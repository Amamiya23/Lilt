package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Playlist-track suggestions keep one entry for each playlist a song is in,
// while ignoring a repeated track ID within the same playlist.
func TestPlaylistTrackMatches(t *testing.T) {
	mygo := []qqmusic.Artist{{Name: "MyGO!!!!!"}}
	first := &qqmusic.Playlist{ID: 10, Name: "喜欢", Tracks: []qqmusic.Track{
		{ID: 1, Name: "春日影", Artists: mygo, Album: qqmusic.Album{Name: "迷跡波"}},
		{ID: 1, Name: "春日影", Artists: mygo, Album: qqmusic.Album{Name: "迷跡波"}},
	}}
	second := &qqmusic.Playlist{ID: 11, Name: "练习", Tracks: []qqmusic.Track{
		{ID: 2, Name: "碧天伴走", Artists: mygo},
		{ID: 1, Name: "春日影", Alias: []string{"Haruhikage"}, Artists: mygo, Album: qqmusic.Album{Name: "迷跡波"}},
	}}
	lists := []*qqmusic.Playlist{first, second}

	got := playlistTrackMatches(lists, "mygo 迷跡波", 4)
	if len(got) != 2 {
		t.Fatalf("matched %d entries: %+v", len(got), got)
	}
	if got[0].playlistID != 10 || got[0].playlistName != "喜欢" || got[0].track.ID != 1 {
		t.Fatalf("first entry %+v", got[0])
	}
	if got[1].playlistID != 11 || got[1].playlistName != "练习" || got[1].track.ID != 1 {
		t.Fatalf("second entry %+v", got[1])
	}
	if got := playlistTrackMatches(lists, "HARUHIKAGE mygo", 4); len(got) != 1 || got[0].playlistID != 11 || got[0].track.ID != 1 {
		t.Fatalf("alias match %+v", got)
	}
	if got := playlistTrackMatches(lists, "春日影", 1); len(got) != 1 || got[0].playlistID != 10 {
		t.Fatalf("capped match %+v", got)
	}
	if got := playlistTrackMatches(lists, "  ", 4); len(got) != 0 {
		t.Fatalf("blank query matched %+v", got)
	}
}

// Typing in the search field shows loaded playlist matches at once and
// silently loads missing playlists once, refreshing the suggestions when they
// arrive.
func TestSuggestMineLoadsInBackground(t *testing.T) {
	oldDetail := mineDetail
	defer func() { mineDetail = oldDetail }()
	oldSuggest := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	defer func() { searchSuggest = oldSuggest }()

	var calls atomic.Int32
	called := make(chan int64, 4)
	release := make(chan struct{})
	mineDetail = func(id int64) (*qqmusic.Playlist, error) {
		calls.Add(1)
		called <- id
		<-release
		return &qqmusic.Playlist{ID: id, Tracks: []qqmusic.Track{
			{ID: id*10 + 1, Name: "春日影", Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
		}}, nil
	}

	a := newTestApp()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.mine = []qqmusic.Playlist{{ID: 10, Name: "喜欢"}, {ID: 11, Name: "练习"}}
	a.playlists[10] = &qqmusic.Playlist{ID: 10, Name: "喜欢", Tracks: []qqmusic.Track{
		{ID: 101, Name: "春日影", Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}},
	}}
	posts := make(chan func(), 4)
	a.postFn = func(fn func()) { posts <- fn }
	defer a.dismissSuggestions()

	a.suggest("春日影")
	if a.suggestions.timer != nil {
		a.suggestions.timer.Stop()
	}
	if got := a.suggestions.playlistTracks; len(got) != 1 || got[0].playlistID != 10 || got[0].track.ID != 101 {
		t.Fatalf("immediate matches %+v", got)
	}
	if id := wait(t, called, "the missing playlist"); id != 11 {
		t.Fatalf("loaded playlist %d", id)
	}

	// A second query while the first load is still running shares that load.
	a.suggest("春日")
	if a.suggestions.timer != nil {
		a.suggestions.timer.Stop()
	}
	if calls.Load() != 1 {
		t.Fatalf("fetched missing playlists %d times", calls.Load())
	}
	if got := a.suggestions.playlistTracks; len(got) != 1 || got[0].playlistID != 10 {
		t.Fatalf("matches while loading %+v", got)
	}

	close(release)
	for range 2 {
		wait(t, posts, "suggestion refresh")()
	}
	got := a.suggestions.playlistTracks
	if len(got) != 2 || got[0].playlistID != 10 || got[1].playlistID != 11 || got[1].playlistName != "练习" || got[1].track.ID != 111 {
		t.Fatalf("refreshed matches %+v", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("fetched missing playlists %d times", calls.Load())
	}
	if len(a.mineLoads) != 0 || a.playlists[11] == nil {
		t.Fatalf("pending loads %d, cached playlist 11 %v", len(a.mineLoads), a.playlists[11] != nil)
	}
}

// Choosing a playlist-track suggestion opens that playlist at the track,
// consumes the pending locate target, and leaves playback alone.
func TestPlaylistTrackSuggestionJumpsToTrack(t *testing.T) {
	oldSuggest := searchSuggest
	searchSuggest = func(context.Context, string) (qqmusic.Suggestions, error) { return qqmusic.Suggestions{}, nil }
	defer func() { searchSuggest = oldSuggest }()

	tracks := make([]qqmusic.Track, 60)
	for i := range tracks {
		name := fmt.Sprintf("填充曲目%02d", i+1)
		if i == 42 {
			name = "目标歌曲"
		}
		tracks[i] = qqmusic.Track{ID: int64(i + 1), Name: name, Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}}, Duration: 200000}
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &qqmusic.Profile{UserID: 1}
	a.mine = []qqmusic.Playlist{{ID: 7, Name: "练习"}}
	a.playlists[7] = &qqmusic.Playlist{ID: 7, Name: "练习", Tracks: tracks}
	a.mineCollapsed = true
	defer a.dismissSuggestions()
	tt := ui.NewTester(a.view, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("目标")
	tt.Frame()
	tt.Frame()
	if got := a.suggestions.playlistTracks; len(got) != 1 || got[0].playlistID != 7 {
		t.Fatalf("suggestions before click %+v", got)
	}
	if err := tt.Click("目标歌曲（练习）"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if a.route != (route{page: pagePlaylist, id: 7}) {
		t.Fatalf("opened %+v", a.route)
	}
	if len(a.history) != 0 || a.root() != a.route {
		t.Fatalf("suggestion did not switch the sidebar root: history=%v root=%+v", a.history, a.root())
	}
	if a.mineCollapsed {
		t.Fatal("jumping to a playlist left its collapsed sidebar section closed")
	}
	if !tt.Checked("练习") {
		t.Fatal("sidebar did not select the jumped-to playlist")
	}
	if a.trackLocate != nil {
		t.Fatal("pending locate target was not consumed")
	}
	if len(a.pl.Queue()) != 0 || a.pl.Playing() || a.pl.Current() != nil {
		t.Fatalf("choosing a suggestion started playback: %+v playing=%v", a.pl.Queue(), a.pl.Playing())
	}
	if a.locateFlash.playlistID != 7 || a.locateFlash.trackID != 43 {
		t.Fatalf("highlighted %+v", a.locateFlash)
	}
	if y := a.pageState().tracks.scroll.Y(); y <= 0 {
		t.Fatalf("playlist did not scroll to the track: %v", y)
	}
	if row, ok := tt.Find("目标歌曲"); !ok || row.Y < 0 || row.Y+row.H > 800 {
		t.Fatalf("located track not visible: %+v found=%v", row, ok)
	}

	// Jumping again while already on that playlist also scrolls there.
	before := a.pageState().tracks.scroll.Y()
	a.jumpToPlaylistTrack(7, 31)
	for range 60 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if a.trackLocate != nil {
		t.Fatal("pending locate target on the current playlist page was not consumed")
	}
	if a.locateFlash.trackID != 31 {
		t.Fatalf("highlighted %+v", a.locateFlash)
	}
	if after := a.pageState().tracks.scroll.Y(); after >= before {
		t.Fatalf("locating on the current page left the scroll at %v (was %v)", after, before)
	}
	if len(a.pl.Queue()) != 0 || a.pl.Playing() || a.pl.Current() != nil {
		t.Fatal("locating on the current playlist page started playback")
	}
}
