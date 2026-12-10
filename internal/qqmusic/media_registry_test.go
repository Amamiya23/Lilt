package qqmusic

import "testing"

// forgetTestTrack removes a fixture entry while the caller holds the registry lock.
func forgetTestTrack(id int64) {
	if entry := mediaRegistry.tracks.entries[id]; entry != nil {
		mediaRegistry.tracks.order.Remove(entry)
		delete(mediaRegistry.tracks.entries, id)
	}
}

// Browsing evicts the least recently used identities without evicting private playlist routing.
func TestMediaRegistryEvictsBrowsingEntries(t *testing.T) {
	previous, session := mediaRegistry, sessionSnapshot()
	mediaRegistry = &registry{
		tracks:         mediaLRU[rememberedTrack]{limit: 2},
		albums:         mediaLRU[Album]{limit: 2},
		artists:        mediaLRU[Artist]{limit: 2},
		ownedPlaylists: make(map[int64]string),
	}
	t.Cleanup(func() {
		mediaRegistry = previous
		setSession(session)
	})
	setSession(Session{MusicID: "9922", MusicKey: "fake", EncryptUin: "owner"})
	RememberOwnedPlaylist(6)
	track := func(id int64) Track {
		return Track{ID: id, MID: "song", Album: Album{ID: id, MID: "album"}, Artists: []Artist{{ID: id, MID: "artist"}}}
	}
	RememberTracks([]Track{track(1), track(2)})
	if _, ok := knownTrack(1); !ok || albumMID(1) == "" || artistMID(1) == "" {
		t.Fatal("registry missed a newly remembered track, album or artist")
	}
	RememberTracks([]Track{track(3)})
	if _, ok := knownTrack(2); ok || albumMID(2) != "" || artistMID(2) != "" {
		t.Fatal("the least recently used identities survived eviction")
	}
	if _, ok := knownTrack(1); !ok || albumMID(1) == "" || artistMID(1) == "" || !isOwnedPlaylist(6) {
		t.Fatal("recent identities or private playlist routing were evicted")
	}
}
