package app

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

// Adjusting volume updates the player and volume bindings without advancing viewChanges or rebuilding main content.
func TestVolumeChangeDoesNotRebuildPageOrSidebar(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.volume = 0.4
	a.pl.SetVolume(a.volume)
	a.featured = []qqmusic.Playlist{{ID: 1, Name: "精选歌单"}}
	a.charts = []qqmusic.Playlist{{ID: 2, Name: "热歌榜"}}

	tt := ui.NewTester(a.view, 1100, 760)
	tt.Frame()

	before := a.viewChanges.Peek()
	if err := tt.Click("音量"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("40%") {
		t.Fatalf("volume popover did not show initial 40%%: %q", tt.Texts())
	}

	a.setVolume(0.75)
	tt.Frame()
	if a.viewChanges.Peek() != before {
		t.Fatalf("setVolume bumped viewChanges from %d to %d", before, a.viewChanges.Peek())
	}
	if !tt.HasText("75%") {
		t.Fatalf("volume popover did not update to 75%%: %q", tt.Texts())
	}
}

// Per-URL artwork subscriptions avoid fan-out to unrelated covers and wake evicted mounted covers once slots free up.
func TestPerURLArtworkSkipsUnrelatedFanoutAndRecoversOverflow(t *testing.T) {
	posted := make(chan func(), 128)
	cache := newArtCache(func(fn func()) { posted <- fn })
	done := make(chan struct{})
	cache.fetch = func(url string) ([]byte, error) {
		<-done
		return nil, fmt.Errorf("offline")
	}

	sigA, releaseA := cache.watchURL("https://example.test/a.jpg")
	defer releaseA()
	sigB, releaseB := cache.watchURL("https://example.test/b.jpg")
	defer releaseB()

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	cache.add("https://example.test/a.jpg", &artwork{bmp: ui.NewBitmap(img), ready: artCover})
	if sigA.Peek() != 1 {
		t.Fatalf("watched URL A did not notify: rev=%d", sigA.Peek())
	}
	if sigB.Peek() != 0 {
		t.Fatalf("unrelated URL B notified on URL A completion: rev=%d", sigB.Peek())
	}

	// Fill all active workers plus the pending queue, then push one more to evict the oldest pending watched URL.
	evictedURL := "https://example.test/evicted.jpg"
	sigEvicted, releaseEvicted := cache.watchURL(evictedURL)
	defer releaseEvicted()

	for i := range artWorkers {
		cache.get(fmt.Sprintf("https://example.test/active-%d.jpg", i), artCover)
	}
	cache.get(evictedURL, artCover)
	for i := range artPendingLimit {
		cache.get(fmt.Sprintf("https://example.test/pending-%d.jpg", i), artCover)
	}
	if _, stillBusy := cache.busy[evictedURL]; stillBusy {
		t.Fatal("expected oldest pending URL to be evicted on overflow")
	}
	if _, tracked := cache.dropped[evictedURL]; !tracked {
		t.Fatal("evicted watched URL was not recorded for recovery")
	}

	close(done)
	deadline := time.After(2 * time.Second)
	for sigEvicted.Peek() == 0 {
		select {
		case fn := <-posted:
			fn()
		case <-deadline:
			t.Fatal("evicted mounted cover was never woken for retry after queue drained")
		}
	}
}

// Startup hydrates cached public Home catalog while account restoration is still waiting on the network.
func TestStartupPreloadsPublicHomeCacheWhileAccountRestores(t *testing.T) {
	dir := t.TempDir()
	cache := player.NewCache(dir, 16<<20)
	now := time.Now()
	cache.KeepHomeCatalog(player.CachedHomeCatalog{
		Featured:   []qqmusic.Playlist{{ID: 101, Name: "预加载精选"}},
		Charts:     []player.CachedChart{{Playlist: qqmusic.Playlist{ID: 202, Name: "预加载飙升榜"}}},
		FeaturedAt: now,
		ChartsAt:   now,
	})

	gate := make(chan struct{})
	oldRestore, oldLocal, oldRead := restoreLoginSession, readLocalLoginAccount, readLoginAccount
	restoreLoginSession = func() (bool, error) { return true, nil }
	readLocalLoginAccount = func() *qqmusic.Profile { return nil }
	readLoginAccount = func() (*qqmusic.Profile, error) {
		<-gate
		return nil, nil
	}
	t.Cleanup(func() {
		close(gate)
		restoreLoginSession, readLocalLoginAccount, readLoginAccount = oldRestore, oldLocal, oldRead
	})

	posts := make(chan func(), 8)
	a := newTestApp()
	a.pl.Cache = cache
	a.postFn = func(fn func()) { posts <- fn }
	a.boot()

	select {
	case fn := <-posts:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for public Home cache preload")
	}
	if len(a.featured) != 1 || a.featured[0].Name != "预加载精选" || len(a.charts) != 1 {
		t.Fatalf("public Home cache was not hydrated during account restore: featured=%+v charts=%+v", a.featured, a.charts)
	}
	if a.profile != nil || len(a.daily) != 0 || len(a.recPlaylists) != 0 {
		t.Fatal("personal Home data appeared before account restore completed")
	}
}

// Session restore runs off-thread, skips overwriting active playback, and Player.Session reuses immutable queue slices when only position changes.
func TestAsyncSessionRestoreAndImmutableQueueSnapshot(t *testing.T) {
	userData := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, userData)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })

	saved := player.Session{
		Queue:    []qqmusic.Track{{ID: 7, Name: "Saved Track", Duration: 180000}},
		Order:    []int{0},
		At:       0,
		Position: 42000,
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userData, "session.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Case 1: async restore applies when nothing is playing.
	posts := make(chan func(), 4)
	a := newTestApp()
	a.postFn = func(fn func()) { posts <- fn }
	a.restoreSession()
	select {
	case fn := <-posts:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async session restore")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != 7 {
		t.Fatalf("restored track = %+v, want ID 7", cur)
	}

	// Immutable queue snapshot reuse across repeated position-only Session() calls.
	s1, ok1 := a.pl.Session()
	s2, ok2 := a.pl.Session()
	if !ok1 || !ok2 || len(s1.Queue) != 1 || len(s2.Queue) != 1 {
		t.Fatalf("Session() failed: %v %v", ok1, ok2)
	}
	if &s1.Queue[0] != &s2.Queue[0] {
		t.Fatal("Session() deep-copied an unchanged queue instead of reusing its immutable snapshot")
	}
	verBefore := a.pl.QueueVersion()
	a.pl.PlayNext(qqmusic.Track{ID: 8, Name: "Next Track"})
	if a.pl.QueueVersion() == verBefore {
		t.Fatal("QueueVersion did not advance on PlayNext")
	}
	s3, _ := a.pl.Session()
	if len(s3.Queue) != 2 || &s3.Queue[0] == &s1.Queue[0] {
		t.Fatal("Session() did not refresh snapshot after queue changed")
	}

	// Case 2: if user starts playback before async restore lands, restore must not overwrite it.
	posts2 := make(chan func(), 4)
	b := newTestApp()
	b.postFn = func(fn func()) { posts2 <- fn }
	b.restoreSession()
	b.pl.Cue([]qqmusic.Track{{ID: 99, Name: "User Picked"}})
	select {
	case fn := <-posts2:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second async session restore")
	}
	if cur := b.pl.Current(); cur == nil || cur.ID != 99 {
		t.Fatalf("async restore overwrote user-started playback: %+v", cur)
	}
}

// Navigation history, pageStates, and visited-page caches stay bounded while preserving the active route.
func TestVisitedPageCachesAndHistoryAreBounded(t *testing.T) {
	a := newTestApp()
	for i := range maxNavHistory + 20 {
		shelf := &qqmusic.SongShelf{Title: fmt.Sprintf("Shelf %d", i)}
		r := route{page: pageSongShelf, shelf: shelf}
		a.open(r)
		_ = a.pageState()
	}
	if len(a.history) != maxNavHistory || a.root().page != pageHome {
		t.Fatalf("history len = %d, want %d", len(a.history), maxNavHistory)
	}
	if len(a.pageStates) > maxNavHistory+1 {
		t.Fatalf("pageStates retained %d unreachable routes (max %d)", len(a.pageStates), maxNavHistory+1)
	}

	// Artist cache eviction keeps the active artist and caps total entries.
	for i := int64(1); i <= maxCachedArtists+10; i++ {
		a.route = route{page: pageArtist, id: i}
		_ = a.artist(i)
	}
	if len(a.artists) != maxCachedArtists {
		t.Fatalf("artists cache len = %d, want %d", len(a.artists), maxCachedArtists)
	}
	if a.artists[maxCachedArtists+10] == nil {
		t.Fatal("active artist was evicted from cache")
	}
}

// Local playlist search runs off the UI thread when a window/post hook is active and discards stale queries.
func TestSearchMineRunsOffUIThreadAndDiscardsStale(t *testing.T) {
	posts := make(chan func(), 8)
	a := newTestApp()
	a.postFn = func(fn func()) { posts <- fn }
	a.profile = &qqmusic.Profile{UserID: 1, Nickname: "灯"}
	a.mine = []qqmusic.Playlist{{ID: 10, Name: "我喜欢"}}
	a.playlists[10] = &qqmusic.Playlist{ID: 10, Tracks: []qqmusic.Track{
		{ID: 1, Name: "春日影"},
		{ID: 2, Name: "迷星叫"},
	}}

	r1 := route{page: pageSearch, query: "春日影", kind: searchMine}
	a.loadSearch(r1, true)
	d1 := a.searches[r1]
	if !d1.page.loading {
		t.Fatal("expected cached searchMine to run asynchronously off UI thread")
	}
	// Supersede the same route with a fresh reload before the first completes.
	a.loadSearch(r1, true)
	d2 := a.searches[r1]

	for range 2 {
		select {
		case fn := <-posts:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for off-thread searchMine")
		}
	}
	if d1.page.loaded {
		t.Fatal("stale searchMine result updated superseded searchData")
	}
	if !d2.page.loaded || len(d2.res.Songs) != 1 || d2.res.Songs[0].ID != 1 {
		t.Fatalf("active searchMine result = %+v", d2)
	}
}
