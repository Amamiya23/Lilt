package app

import (
	"fmt"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Check album row alignment with a paused track, guest credit and long title.
func TestMobileAlbumFrames(t *testing.T) {
	if os.Getenv("NM_FRAMES") == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		a := catalogApp()
		a.mobile = true
		a.route = route{page: pageAlbum, id: 8}
		al := a.albums[8].album
		al.PicURL = "album-frame"
		seedMobileCover(a, al.PicURL, radixSage(dark, 8))
		al.Songs[1].Artists = append(al.Songs[1].Artists, qqmusic.Artist{Name: "Guest"})
		al.Songs[2].Name = "Blue Jeans (Album Version | Remastered 2012)"
		a.pl.Cue(al.Songs)
		tt := ui.NewTester(a.view, 360, 800)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		saveSettingsFrame(t, fmt.Sprintf("mobile-album-dark-%t.png", dark), tt)
	}
}

// Render the centered mobile collection header for liked songs and a playlist.
func TestMobilePlaylistFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip("set NM_FRAMES to inspect mobile playlist frames")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	scenes := []struct {
		name     string
		dark     bool
		playlist bool
	}{
		{name: "liked-light"},
		{name: "liked-dark", dark: true},
		{name: "playlist-light", playlist: true},
	}
	names := []string{"春日影", "迷星叫", "壱雫空", "碧天伴走", "音一会", "栞", "無路矢", "名無声"}
	tints := []s.Color{s.RGB(204, 92, 112), s.RGB(88, 142, 176), s.RGB(208, 158, 82), s.RGB(96, 158, 126)}
	for _, scene := range scenes {
		t.Run(scene.name, func(t *testing.T) {
			a := likedAlbumsApp()
			a.mobile = true
			tracks := make([]qqmusic.Track, 0, len(names))
			for i, name := range names {
				url := fmt.Sprintf("playlist-frame-track-%d", i)
				seedMobileCover(a, url, tints[i%len(tints)])
				tracks = append(tracks, qqmusic.Track{
					ID: int64(200 + i), Name: name, Duration: int64(210000 + 8000*i),
					Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
					Album:   qqmusic.Album{Name: "迷跡波", PicURL: url},
				})
			}
			if scene.playlist {
				pl := qqmusic.Playlist{
					ID: 91, Name: "雨夜通勤歌单", CoverURL: "playlist-frame-cover",
					TrackCount: len(tracks), Tracks: tracks,
				}
				pl.Creator.Nickname = "Amamiya"
				seedMobileCover(a, pl.CoverURL, s.RGB(62, 110, 148))
				a.mine = append(a.mine, pl)
				a.playlists[pl.ID] = &a.mine[len(a.mine)-1]
				a.route = route{page: pagePlaylist, id: pl.ID}
			} else {
				pl := a.playlists[7]
				pl.Tracks, pl.TrackCount = tracks, len(tracks)
				a.route = route{page: pagePlaylist, id: 7}
			}
			tt := ui.NewTester(a.view, 390, 844)
			tt.SetDark(scene.dark)
			tt.Advance(time.Second)
			tt.Frame()
			saveSettingsFrame(t, "mobile-playlist-"+scene.name+".png", tt)
		})
	}
}
