package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// Render the redesigned mobile secondary pages in both appearances for layout
// and contrast review.
func TestMobileSecondaryFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip("set NM_FRAMES to inspect mobile secondary frames")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tints := []s.Color{
		s.RGB(62, 112, 148), s.RGB(196, 112, 92), s.RGB(88, 148, 118),
		s.RGB(162, 106, 168), s.RGB(206, 156, 82), s.RGB(82, 136, 174),
	}
	render := func(name string, dark bool, build func(*testing.T) (*app, func(*ui.Tester))) {
		t.Helper()
		suffix := "-light"
		if dark {
			suffix = "-dark"
		}
		t.Run(name+suffix, func(t *testing.T) {
			a, before := build(t)
			tt := ui.NewTester(a.view, 390, 844)
			defer tt.Close()
			tt.SetInsets(32, 0, 24, 0)
			tt.SetDark(dark)
			tt.Advance(time.Second)
			tt.Frame()
			if before != nil {
				before(tt)
			}
			saveSettingsFrame(t, "mobile-"+name+suffix+".png", tt)
		})
	}
	purchased := func(tab int) func(*testing.T) (*app, func(*ui.Tester)) {
		return func(t *testing.T) (*app, func(*ui.Tester)) {
			a := purchasedApp()
			a.mobile = true
			albums := make([]qqmusic.AlbumProfile, 0, 6)
			for i, title := range []string{"迷跡波", "BanG Dream!", "春日影", "雨夜通勤", "晴空之下", "温柔晚风"} {
				cover := fmt.Sprintf("purchased-album-%d", i)
				seedMobileCover(a, cover, tints[i%len(tints)])
				albums = append(albums, qqmusic.AlbumProfile{
					Album:   qqmusic.Album{ID: int64(80 + i), MID: fmt.Sprintf("album-%d", i), Name: title, PicURL: cover},
					Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
				})
			}
			a.purchased[purchasedAlbums] = &purchasedData{albums: albums, page: paged{loaded: true}}
			songs := make([]qqmusic.Track, 0, 7)
			for i, title := range []string{"春日影", "迷星叫", "壱雫空", "碧天伴走", "音一会", "栞", "無路矢"} {
				cover := fmt.Sprintf("purchased-song-%d", i)
				seedMobileCover(a, cover, tints[i%len(tints)])
				songs = append(songs, qqmusic.Track{
					ID: int64(100 + i), MID: fmt.Sprintf("song-%d", i), Name: title, Duration: int64(210000 + i*7000),
					Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
					Album:   qqmusic.Album{Name: "迷跡波", PicURL: cover},
				})
			}
			a.purchased[purchasedSongs] = &purchasedData{songs: songs, page: paged{loaded: true}}
			a.route = route{page: pagePurchased, tab: tab}
			return a, nil
		}
	}
	local := func(populated bool) func(*testing.T) (*app, func(*ui.Tester)) {
		return func(t *testing.T) (*app, func(*ui.Tester)) {
			a, _ := localTestApp(t)
			a.mobile = true
			if populated {
				for i, title := range []string{"春日影", "迷星叫", "壱雫空", "碧天伴走", "音一会"} {
					cover := fmt.Sprintf("local-download-%d", i)
					seedMobileCover(a, cover, tints[i%len(tints)])
					addMobileFrameDownload(t, a, int64(200+i), title, cover, 240_000+i*37_000)
				}
			}
			a.route = route{page: pageLocal, tab: localDownloaded}
			return a, nil
		}
	}
	recent := func(populated bool) func(*testing.T) (*app, func(*ui.Tester)) {
		return func(t *testing.T) (*app, func(*ui.Tester)) {
			a, _ := recentTestApp(t)
			a.mobile = true
			if populated {
				titles := []string{"春日影", "迷星叫", "壱雫空", "碧天伴走", "音一会"}
				for i := range titles {
					cover := fmt.Sprintf("recent-song-%d", i)
					seedMobileCover(a, cover, tints[i%len(tints)])
					a.recent = append(a.recent, recentPlay{Track: qqmusic.Track{
						ID: int64(300 + i), Name: titles[i], Duration: 215000,
						Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
						Album:   qqmusic.Album{Name: "迷跡波", PicURL: cover},
					}})
				}
			}
			a.route = route{page: pageRecent}
			return a, nil
		}
	}
	settings := func(scrolled bool) func(*testing.T) (*app, func(*ui.Tester)) {
		return func(t *testing.T) (*app, func(*ui.Tester)) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.mobile = true
			a.history = append(a.history, route{page: pageLibrary})
			a.route = route{page: pageSettings}
			return a, func(tt *ui.Tester) {
				if scrolled {
					tt.Scroll(ui.Point{X: 195, Y: 600}, 0, 3000)
					tt.Advance(time.Second)
					tt.Frame()
				}
			}
		}
	}
	search := func(t *testing.T) (*app, func(*ui.Tester)) {
		a := mobileBrowseFixture(pageSearch)
		artist := qqmusic.Artist{ID: 7, MID: "mygo-mid", Name: "MyGO!!!!!"}
		album := a.artists[7].albums[0]
		song := a.artists[7].profile.Songs[0]
		secondSong := qqmusic.Track{
			ID: 902, MID: "mayoiuta", Name: "迷星叫",
			Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
		}
		thirdSong := qqmusic.Track{
			ID: 903, MID: "mayoiuta-live", Name: "迷跡波 (Live)",
			Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
		}
		playlist := qqmusic.Playlist{ID: 501, Name: "迷跡波 · MyGO!!!!! 全曲循环收藏"}
		playlist.Creator.Nickname = "听歌的人"
		items := suggestionList(qqmusic.Suggestions{
			Songs:     []qqmusic.Track{song, secondSong, thirdSong},
			Artists:   []qqmusic.Artist{artist},
			Albums:    []qqmusic.AlbumProfile{album},
			Playlists: []qqmusic.Playlist{playlist},
			Order:     []string{"songs", "artists", "albums", "playlists"},
		})
		return a, func(tt *ui.Tester) {
			if err := tt.Click("搜索输入框"); err != nil {
				t.Fatal(err)
			}
			a.searchDraft.Set("迷跡")
			if a.suggestions.timer != nil {
				a.suggestions.timer.Stop()
			}
			a.suggestions.query = "迷跡"
			a.suggestions.loading = false
			a.suggestions.items = items
			a.suggestions.playlistTracks = []playlistTrackMatch{
				{playlistID: 10, playlistName: "深夜循环", track: song},
				{playlistID: 11, playlistName: "通勤摇滚", track: thirdSong},
			}
			a.mobileSuggest.scroll = nil
			a.refreshView()
			tt.Frame()
		}
	}
	for _, dark := range []bool{false, true} {
		render("purchased-albums", dark, purchased(purchasedAlbums))
		render("purchased-songs", dark, purchased(purchasedSongs))
		render("local-empty", dark, local(false))
		render("local-populated", dark, local(true))
		render("recent-populated", dark, recent(true))
		render("recent-empty", dark, recent(false))
		render("settings", dark, settings(false))
		render("settings-scrolled", dark, settings(true))
		render("search-suggestions", dark, search)
		render("clear-confirm", dark, func(t *testing.T) (*app, func(*ui.Tester)) {
			a, before := local(true)(t)
			return a, func(tt *ui.Tester) {
				if before != nil {
					before(tt)
				}
				if err := tt.Click("清空"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
				tt.Frame()
			}
		})
	}
}

func addMobileFrameDownload(t *testing.T, a *app, id int64, name, cover string, size int) {
	t.Helper()
	path := filepath.Join(a.downloads.Directory(), fmt.Sprintf("%d-exhigh.mp3", id))
	if err := os.MkdirAll(a.downloads.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	err := a.downloads.Put(downloadedTrack{
		Track: qqmusic.Track{
			ID: id, Name: name, Duration: 210000,
			Artists: []qqmusic.Artist{{Name: "MyGO!!!!!"}},
			Album:   qqmusic.Album{Name: "迷跡波", PicURL: cover},
		},
		Quality: "exhigh", FilePath: path, Size: int64(size),
		DownloadedAt: time.Now(), Format: "mp3", Ext: ".mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
}
