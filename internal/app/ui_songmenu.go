package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

// copyText puts text on the clipboard; tests replace it.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

// songMenu is three dots that open the menu of tr.
func (a *app) songMenu(tr *qqmusic.Track, size float32, color s.Color, surface ...buttonSurface) ui.Element {
	b := iconButton(iconMore, size, color, "更多", surface...)
	b.Menu(a.songItems(tr, 0))
	return b
}

// queueSongItems extends songItems with queue removal for the playback queue list.
func (a *app) queueSongItems(tr *qqmusic.Track, queueIndex int) func(m *ui.Menu) {
	base := a.songItems(tr, 0)
	return func(m *ui.Menu) {
		base(m)
		m.Separator()
		m.Item("移除歌曲").OnClick(a.action(func() {
			a.pl.Remove(queueIndex)
			if a.pl.Current() == nil {
				a.nowPlaying = false
				a.queueOpen = false
			}
		}))
	}
}

// songItems builds the menu of what can be done with tr, behind its dots
// or a right click on its row: playing it next, copying its title, its title
// with its artists, opening its artists' or album's, and, signed in, adding
// it to a playlist or taking it out of pid, the playlist it is listed in,
// if set.
func (a *app) songItems(tr *qqmusic.Track, pid int64) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		if isLocalTrack(*tr) {
			a.localSongItems(m, tr)
			return
		}
		m.Item("下一首播放").Disabled(!a.canPlay(tr)).OnClick(a.action(func() {
			a.pl.PlayNext(*tr)
			a.toast = "已设为下一首播放"
		}))
		label, disabled, run := a.songDownloadAction(tr)
		downloadItem := m.Item(label).Disabled(disabled)
		if run != nil {
			downloadItem.OnClick(a.action(run))
		}
		if a.route.page == pageLocal && a.route.tab == 1 && a.isCached(tr.ID) {
			m.Item("移除缓存").OnClick(a.action(func() { a.removeCachedTrack(tr.ID) }))
		}
		m.Separator()
		m.Item("复制歌名").OnClick(a.action(func() {
			copyText(tr.Name)
		}))
		m.Item("复制歌名和歌手").OnClick(a.action(func() {
			copyText(tr.Name + " - " + tr.ArtistNames())
		}))
		// Its artists' and album's pages, those NetEase has.
		var artists []qqmusic.Artist
		for _, ar := range tr.Artists {
			if ar.ID > 0 {
				artists = append(artists, ar)
			}
		}
		if len(artists) > 0 || tr.Album.ID > 0 {
			m.Separator()
		}
		if len(artists) == 1 {
			m.Item("查看歌手").OnClick(a.action(func() {
				a.openArtist(artists[0].ID)
			}))
		} else if len(artists) > 1 {
			m.Submenu("查看歌手", func(m *ui.Menu) {
				for _, ar := range artists {
					m.Item(ar.Name).OnClick(a.action(func() {
						a.openArtist(ar.ID)
					}))
				}
			})
		}
		if tr.Album.ID > 0 {
			m.Item("查看专辑").OnClick(a.action(func() {
				a.openPage(route{page: pageAlbum, id: tr.Album.ID})
			}))
		}
		a.playlistItems(m, tr, pid)
	}
}

func (a *app) localSongItems(m *ui.Menu, tr *qqmusic.Track) {
	m.Item("下一首播放").Disabled(!a.canPlay(tr)).OnClick(a.action(func() {
		a.pl.PlayNext(*tr)
		a.toast = "已设为下一首播放"
	}))
	m.Separator()
	m.Item("复制歌名").OnClick(a.action(func() {
		copyText(tr.Name)
	}))
	m.Item("复制歌名和歌手").OnClick(a.action(func() {
		copyText(tr.Name + " - " + tr.ArtistNames())
	}))
	var artists []qqmusic.Artist
	for _, ar := range tr.Artists {
		if ar.ID > 0 {
			artists = append(artists, ar)
		}
	}
	if len(artists) > 0 || tr.Album.ID > 0 {
		m.Separator()
	}
	if len(artists) == 1 {
		m.Item("查看歌手").OnClick(a.action(func() {
			a.openArtist(artists[0].ID)
		}))
	} else if len(artists) > 1 {
		m.Submenu("查看歌手", func(m *ui.Menu) {
			for _, ar := range artists {
				m.Item(ar.Name).OnClick(a.action(func() {
					a.openArtist(ar.ID)
				}))
			}
		})
	}
	if tr.Album.ID > 0 {
		m.Item("查看专辑").OnClick(a.action(func() {
			a.openPage(route{page: pageAlbum, id: tr.Album.ID})
		}))
	}
	m.Separator()
	path, hasPath := a.localMusicPath(tr.ID)
	reveal := m.Item("打开文件所在位置").Disabled(!hasPath)
	if hasPath {
		reveal.OnClick(a.action(func() {
			if err := revealLocalFile(path); err != nil {
				a.toast = "无法打开文件所在位置"
			}
		}))
	}
	hasEntry := a.localMusic != nil && a.localMusic.Has(tr.ID)
	rematch := m.Item("重新匹配封面与歌词").Disabled(!hasEntry)
	if hasEntry {
		rematch.OnClick(a.action(func() { a.rematchLocalTrack(tr.ID) }))
	}
	remove := m.Item("从列表移除").Disabled(!hasEntry)
	if hasEntry {
		remove.OnClick(a.action(func() { a.removeLocalMusic(tr.ID) }))
	}
}
