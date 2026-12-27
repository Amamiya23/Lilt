package app

import (
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"

	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const appLanguage = "zh-Hans"

type pageKind int

const (
	pageHome pageKind = iota
	pageDaily
	pageCharts
	pagePlaylist
	pageLikedAlbums
	pageRecent
	pageSearch
	pageFM
	pageArtist
	pageAlbum
	pageUser
	pagePurchased
	pageSettings
	pageSongShelf
	pageSquare
	pageLibrary
	pageLocal
)

type route struct {
	page pageKind
	// id is the playlist, artist, album or user the page shows.
	id int64
	// query and kind are what a search page searched for.
	query string
	kind  qqmusic.SearchType
	// tab selects singles or albums on the purchased music page.
	tab int
	// A recommendation detail keeps the snapshot it opened, even after a refresh.
	shelf *qqmusic.SongShelf
}

// pageScrollState belongs to one route; MyGo's list and scroll state keep stable identities.
type pageScrollState struct {
	tracks listScrollState
	scroll *ui.ScrollState
}

func (a *app) pageState() *pageScrollState {
	if a.pageStates == nil {
		a.pageStates = make(map[route]*pageScrollState)
	}
	state := a.pageStates[a.route]
	if state == nil {
		state = &pageScrollState{scroll: ui.NewScrollState()}
		a.pageStates[a.route] = state
	}
	return state
}

// app is the state both windows show. Everything in it is read and changed
// on the main thread: by the views, and by goroutines through post.
// sessionWrites owns the synchronized state of its persistence worker.
type app struct {
	mobile              bool
	songSheet           *ui.Signal[*qqmusic.Track]
	songSheetPID        int64
	playlistSheet       *ui.Signal[*mobilePlaylistSheetItem]
	mobileClearSheet    *ui.Signal[mobileClearTarget]
	mobileBatchPlSheet  *ui.Signal[bool]
	mobileBatchPlTracks []qqmusic.Track
	viewChanges         *ui.Signal[uint64]
	pageChanges         uint64
	artChanges          *ui.Signal[uint64]
	commentsChanges     *ui.Signal[uint64]
	membershipChanges   *ui.Signal[uint64]
	volumeChanges       *ui.Signal[float64]
	win                 *mygo.Window
	mainHidden          bool
	hiddenTrimTimer     *time.Timer
	lastHiddenTrim      atomic.Int64
	keepRunning         func()
	offPowerSource      func()
	offPowerResume      func()
	notch               *notch
	desktopLyrics       *desktopLyrics
	taskbarLyrics       *taskbarLyrics
	thumbnailBar        thumbnailBar
	tray                *mygo.Tray // the icon in the menu bar or notification area, while it shows
	art                 *artCache
	pl                  *player.Player
	media               *mobileMedia
	pal                 palette

	refreshWindowChrome func()
	systemAppearance    mygo.ThemeSource

	route   route
	history []route // sidebar root first, immediate parent last

	profile         *qqmusic.Profile
	profileVerified bool
	homeAccount     *qqmusic.Profile
	membership      membershipState
	mine, saved     []qqmusic.Playlist // the listener's playlists: made, and saved
	playlistFavs    map[int64]*playlistFavorite
	recPlaylists    []qqmusic.Playlist // playlists picked for the listener by the home feed
	songShelves     *songShelfData
	shelfPagers     map[*qqmusic.SongShelf]*songShelfPager
	login           loginState
	signOutOpen     bool
	accountRestore  accountRestoreState
	accountOpen     *ui.Signal[bool] // the dropdown of the account row shows
	naming          nameDialog                  // the name of a playlist asked for
	playlistEditor  playlistEditorState         // full metadata and cover editor for an owned playlist
	playlistTags    []qqmusic.PlaylistTagGroup  // cached selectable playlist tags
	deleting        deleteDialog                // whether to delete a playlist, asked
	selection       selectionState   // shared reactive multi-select state (desktop & mobile)
	liked           map[int64]bool   // the songs the listener likes
	likeGen         map[int64]int
	likedAlbums     *likedAlbumData
	likedScroll     likedScrollState
	toast           string   // a message to show once
	picked          pickedUp // the song a login picked up, waiting to play

	daily                []qqmusic.Track
	dailySpin            spinState          // the record on the daily card
	dailyBars            barState           // the bars on its play button
	radioBars            barState           // the bars on the mobile radio hero card
	dailyBackdrop        dailyBackdropCache // cached shader backdrop for the home daily card
	featured             []qqmusic.Playlist
	charts               []qqmusic.Playlist
	homeErr              string
	homeLoading          bool
	homeGen              int
	homeCache            homeCacheState
	homeWriter           homeCacheWriter
	mobileRefreshing     bool
	mobileRefreshPending bool
	square               squareState

	playlists       map[int64]*qqmusic.Playlist
	playlistLRU     []int64
	plSynced        map[int64]bool
	plSyncedAt      map[int64]time.Time
	plStale         map[int64]bool
	refreshingPl    map[int64]bool
	plGen           map[int64]int
	plEditGen       map[int64]int
	plPendingEdits  map[int64]int
	plNeedsResync   map[int64]bool
	plEpoch         int
	playAfterPl     map[int64]func() bool
	loadingPl       map[int64]bool
	plErr           map[int64]string
	postFn          func(func()) // test hook for main-thread callbacks without a window
	artists         map[int64]*artistData
	artistTab       int // what an artist's page lists: artistHot, artistLatest, artistAlbums or artistEvents
	albums          map[int64]*albumData
	users           map[int64]*userData
	purchased       [2]*purchasedData
	purchasedScroll [2]listScrollState
	purchasedEpoch  int
	purchasedWrites [2]purchasedCacheWriter
	// Each page keeps its place when navigating or while Now Playing covers it.
	pageStates map[route]*pageScrollState
	pageLRU    visitedPageLRU
	navScroll  *ui.ScrollState
	sidebarSel *sidebarSelection // sidebar's selected-item highlight, gliding between items

	mineCollapsed, savedCollapsed bool

	query         string
	searchBox     ui.Element
	searchInput   *ui.TextInputElement
	searchFocus   ui.Element
	searchDraft   *ui.Signal[string]
	searches      map[route]*searchData // the results of each search, by its page
	searched      route                 // the search last shown, which the sidebar goes back to
	suggestions   suggestState          // what the search field's query may be after
	mobileSuggest mobileSuggestState    // inline search suggestions on the mobile Search page
	trackLocate   *trackLocateTarget    // playlist track a search jump is locating
	locateFlash   trackLocateFlash      // brief highlight on the located track row
	hotSearches   hotSearchState        // PC hot search keywords shown on the empty search page
	mineLoads     map[int64]*minePlaylistLoad
	mineSlots     chan struct{}

	nowPlaying  bool
	npView      *nowPlayingState
	npOpen      bool    // Now Playing as it last showed: open or not
	npT         float32 // how far open Now Playing last showed, 0 to 1
	npShift     float32 // how far down it showed while pulled
	npPull      float32 // how far the pointer has pulled it down
	npHeld      bool    // whether the pointer is pulling it
	npStill     bool    // reduced motion: fade in place
	npFrom      ui.Rect // the player bar's cover, which it grows out of
	npPane      int
	npPaneTop   float32 // how far the cover beside the pane starts below its top
	lyricScroll *ui.ScrollState
	lyricAt     int
	lyricBrowse bool // the listener scrolled the lyrics: they stay put until told to follow again
	lyricResume bool // re-anchor following lyrics after the window restores its layout
	lyricTrack  int64
	lyricSize   float32   // size used for the preceding lyrics layout
	lyricFont   string    // font used for the preceding lyrics layout
	lyricSizeAt time.Time // frame in which the lyrics changed size
	queueList   *ui.ScrollState
	queueAt     int // the row of the queue pane last scrolled to, -1 while it is hidden
	comments    commentState
	tabCount    rollState // the count on the comments' tab, as it rolls

	stageStyleOpen    bool // the stage's effect menu shows
	lyricsSizeOpen    bool // the scrolling lyrics' size popover shows
	lyricsSizeDirty   bool // lyric size changed while dragging and awaits release to save
	lyricsSizeTrigger ui.Element

	queueOpen    bool // the player bar's floating queue shows
	queuePopup   *ui.ScrollState
	queuePopupAt int // the floating queue's last followed row, reset when opened

	fmMode        int    // the FM mode chosen, in fmModes
	radioStarting string // the radio asked for its first songs, or ""

	scrub      float64
	scrubbing  bool
	volume     float64
	volumeOpen bool // the volume popover of the player bar shows
	mutedFrom  float64

	rowBars          barState
	activePageScroll *ui.Signal[*ui.ScrollState]
	segmentSlides    map[segmentKey]*segmentSlide
	barScrub         scrubState
	npScrub          scrubState
	backdropCache    backdropCache // the backdrop of Now Playing, as last painted
	npArt            *artwork      // the cover whose colors Now Playing shows
	npCoverState     coverState    // the cover of Now Playing, as it is tilted and flicked
	wallState        wallState     // the wall of the queue's covers, as it is dragged
	sig              playerSig
	quitting         bool

	settings                      settings
	settingsWin                   *mygo.Window
	settingsPane                  ui.Element
	cacheMu                       sync.RWMutex
	cacheUsed                     int64  // the bytes the song cache takes, -1 until measured
	cacheDirError                 string // a directory selection that could not be applied
	cacheMoving                   bool
	cacheMoveDone, cacheMoveTotal int64
	cacheMovePhase                cacheMovePhase
	cacheMoveTarget               string
	cacheMoveEpoch                uint64
	cacheMoveTimer                *time.Timer
	update                        appUpdate
	downloads                     *downloadManager
	downloadChanges               *ui.Signal[uint64]
	downloadProgressPending       atomic.Bool
	downloadProgMu                sync.Mutex
	downloadProg                  map[int64]*ui.Signal[downloadProgress]
	downloadPendingProg           map[int64]downloadProgress
	localMusic                    *localMusicLibrary
	localScanning                 atomic.Bool
	cachedTracks                  *cachedTrackStore
	cachedTrackKey                string

	restored      bool // playback picked up where it was left
	sessionWrites sessionWriter
	sessionDue    bool // a save of the session is due

	recent        []recentPlay
	recentLoaded  bool // the saved history was read (or absent)
	recentLoading bool
	playedKey     string // the last track recorded in the recent history
	recentWrites  recentWriter
	playHistory   playHistoryState
}

// viewRevision makes a binding follow changes to main-thread app data.
func (a *app) viewRevision() uint64 {
	if a.viewChanges == nil {
		a.viewChanges = ui.NewSignal(uint64(0))
	}
	return a.viewChanges.Get()
}

func (a *app) refreshView() {
	a.pageChanges++
	a.refreshBindings()
}

// Catalog pages bind playback locally. FM presents the live player itself.
func (a *app) pageRevision() uint64 {
	rev := a.viewRevision()
	if a.route.page == pageFM {
		return rev
	}
	return a.pageChanges
}

func (a *app) refreshBindings() {
	if a.npView != nil {
		a.npView.open.Set(a.nowPlaying)
	}
	if a.volumeChanges != nil && a.volumeChanges.Peek() != a.volume {
		a.volumeChanges.Set(a.volume)
	}
	if a.viewChanges != nil {
		a.viewChanges.Set(a.viewChanges.Peek() + 1)
	}
}

func (a *app) volumeSignal() *ui.Signal[float64] {
	if a.volumeChanges == nil {
		a.volumeChanges = ui.NewSignal(a.volume)
	}
	return a.volumeChanges
}

func (a *app) artRevision() uint64 {
	if a.artChanges == nil {
		a.artChanges = ui.NewSignal(uint64(0))
	}
	return a.artChanges.Get()
}

func (a *app) refreshArt() {
	if a.artChanges != nil {
		a.artChanges.Set(a.artChanges.Peek() + 1)
	}
}

type downloadProgress struct {
	Done  int64
	Total int64
}

func (a *app) playerCache() *player.Cache {
	a.cacheMu.RLock()
	defer a.cacheMu.RUnlock()
	if a.pl == nil {
		return nil
	}
	return a.pl.Cache
}

func (a *app) setPlayerCache(cache *player.Cache) {
	a.cacheMu.Lock()
	if a.pl != nil {
		a.pl.Cache = cache
	}
	a.cacheMu.Unlock()
}

func (a *app) downloadRevision() uint64 {
	if a.downloadChanges == nil {
		a.downloadChanges = ui.NewSignal(uint64(0))
	}
	return a.downloadChanges.Get()
}

func (a *app) refreshDownloads() {
	if a.downloadChanges != nil {
		a.downloadChanges.Set(a.downloadChanges.Peek() + 1)
	}
}

// downloadProgressSignal returns a per-task progress signal updated only on
// byte ticks without bumping viewRevision or rebuilding the queue list.
func (a *app) downloadProgressSignal(id int64, initDone, initTotal int64) *ui.Signal[downloadProgress] {
	if a.downloadProg == nil {
		a.downloadProg = map[int64]*ui.Signal[downloadProgress]{}
	}
	sig, ok := a.downloadProg[id]
	if !ok {
		sig = ui.NewSignal(downloadProgress{Done: initDone, Total: initTotal})
		a.downloadProg[id] = sig
	}
	return sig
}

func (a *app) enqueueDownloadProgress(id, done, total int64) {
	a.downloadProgMu.Lock()
	if a.downloadPendingProg == nil {
		a.downloadPendingProg = map[int64]downloadProgress{}
	}
	a.downloadPendingProg[id] = downloadProgress{Done: done, Total: total}
	a.downloadProgMu.Unlock()

	if a.downloadProgressPending.CompareAndSwap(false, true) {
		a.postDownload(func() {
			a.downloadProgressPending.Store(false)
			a.downloadProgMu.Lock()
			pending := a.downloadPendingProg
			a.downloadPendingProg = nil
			a.downloadProgMu.Unlock()
			if len(pending) == 0 {
				return
			}
			if a.downloadProg == nil {
				a.downloadProg = map[int64]*ui.Signal[downloadProgress]{}
			}
			for taskID, prog := range pending {
				if sig, ok := a.downloadProg[taskID]; ok {
					sig.Set(prog)
				} else {
					a.downloadProg[taskID] = ui.NewSignal(prog)
				}
			}
		})
	}
}

func (a *app) pruneDownloadProgressSignals() {
	if len(a.downloadProg) == 0 || a.downloads == nil {
		return
	}
	for id := range a.downloadProg {
		if status, ok := a.downloads.TaskStatus(id); !ok || status != downloadRunning {
			delete(a.downloadProg, id)
		}
	}
}

func (a *app) commentsRevision() uint64 {
	if a.commentsChanges == nil {
		a.commentsChanges = ui.NewSignal(uint64(0))
	}
	return a.commentsChanges.Get()
}

func (a *app) refreshComments() {
	if a.commentsChanges != nil {
		a.commentsChanges.Set(a.commentsChanges.Peek() + 1)
	}
}

func (a *app) membershipRevision() uint64 {
	if a.membershipChanges == nil {
		a.membershipChanges = ui.NewSignal(uint64(0))
	}
	return a.membershipChanges.Get()
}

func (a *app) refreshMembership() {
	if a.membershipChanges != nil {
		a.membershipChanges.Set(a.membershipChanges.Peek() + 1)
	}
}

func (a *app) action(fn func()) func() {
	return func() {
		if a.cacheMoving {
			return
		}
		fn()
		a.refreshView()
	}
}

func (a *app) commentAction(fn func()) func() {
	return func() {
		if a.cacheMoving {
			return
		}
		fn()
		a.refreshComments()
	}
}

func (a *app) membershipAction(fn func()) func() {
	return func() {
		if a.cacheMoving {
			return
		}
		fn()
		a.refreshMembership()
	}
}

// viewToggle binds a retained dialog or popover to its existing model flag.
func (a *app) viewToggle(value *bool) *ui.Signal[bool] {
	open := ui.NewSignal(*value)
	ui.Watch(func() bool {
		a.viewRevision()
		return *value
	}, func(v, _ bool) {
		open.Set(v)
	})
	ui.Watch(open.Get, func(v, _ bool) {
		if v != *value {
			*value = v
			a.refreshView()
		}
	})
	return open
}

// post runs fn on the main thread and redraws all windows. Without a
// window, as in tests, it drops fn.
func (a *app) post(fn func()) {
	a.postWith(fn, a.refreshView)
}

func (a *app) postPlayback(fn func()) {
	a.postWith(fn, a.refreshBindings)
}

func (a *app) postWith(fn, refresh func()) {
	apply := func() {
		fn()
		refresh()
	}
	if a.postFn != nil {
		a.postFn(apply)
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		apply()
		a.invalidateWindows()
	})
}

// postDownload runs fn on the main thread and invalidates only the main window
// without bumping viewRevision, so download byte progress and queue updates
// never rebuild the active page.
func (a *app) postDownload(fn func()) {
	if a.postFn != nil {
		a.postFn(fn)
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		fn()
		invalidateWindow(a.win)
	})
}

// postArt runs fn on the main thread and redraws only windows that render
// artwork, avoiding desktop/taskbar lyric and settings redraw storms while
// browsing cover grids.
func (a *app) postArt(fn func()) {
	apply := func() {
		fn()
		a.refreshArt()
	}
	if a.postFn != nil {
		a.postFn(apply)
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		apply()
		invalidateWindow(a.win)
		if a.notch != nil && a.notch.win != nil {
			invalidateWindow(a.notch.win)
		}
		if d := a.taskbarLyrics; d != nil && d.visible && a.settings.TaskbarLyrics {
			if d.coverWin != nil {
				invalidateWindow(d.coverWin)
			} else if d.win != nil && a.settings.showTaskbarLyricsCover() {
				invalidateWindow(d.win)
			}
		}
		if d := a.taskbarLyrics; d != nil && d.controls != nil && d.controlsOpen {
			invalidateWindow(d.controls)
		}
	})
}

// postComments runs fn on the main thread and refreshes comment bindings when
// fn reports a state change, keeping background comment loads from rebuilding
// the page covered by Now Playing.
func (a *app) postComments(fn func() bool) {
	apply := func() bool {
		if !fn() {
			return false
		}
		a.refreshComments()
		return true
	}
	if a.postFn != nil {
		a.postFn(func() { apply() })
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		if apply() {
			invalidateWindow(a.win)
		}
	})
}

// Membership details refresh independently. Only a change in playback
// access also refreshes the page from acceptMembership.
func (a *app) postMembership(fn func() bool) {
	apply := func() bool {
		if !fn() {
			return false
		}
		a.refreshMembership()
		return true
	}
	if a.postFn != nil {
		a.postFn(func() { apply() })
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		if apply() {
			invalidateWindow(a.win)
		}
	})
}

func (a *app) redraw() {
	a.refreshView()
	a.invalidateWindows()
}

func (a *app) invalidateWindows() {
	if a.win != nil {
		invalidateWindow(a.win)
	}
	if a.settingsWin != nil {
		invalidateWindow(a.settingsWin)
	}
	if a.notch != nil && a.notch.win != nil {
		invalidateWindow(a.notch.win)
		a.notch.refreshView()
	}
	if d := a.desktopLyrics; d != nil && d.win != nil && a.settings.DesktopLyrics {
		invalidateWindow(d.win)
		d.refreshView()
	}
	if d := a.taskbarLyrics; d != nil && d.win != nil && d.visible && a.settings.TaskbarLyrics {
		invalidateWindow(d.win)
		d.refreshView()
		if d.coverWin != nil {
			invalidateWindow(d.coverWin)
		}
	}
	if d := a.taskbarLyrics; d != nil && d.controls != nil && d.controlsOpen {
		invalidateWindow(d.controls)
	}
}

var invalidateWindow = (*mygo.Window).Invalidate

var acquireKeepRunning = func(reason string) func() {
	return mygo.Power.KeepRunning(reason)
}

var acPowerOnline = systemACPowerOnline

// syncKeepRunning opts desktop playback out of background OS power throttling
// (Windows EcoQoS / macOS App Nap) on AC power while audio is playing, loading,
// or fading out. On battery power it releases the hold so the OS can save
// battery while WASAPI MMCSS still protects the audio render thread.
func (a *app) syncKeepRunning() {
	if a.mobile || !supportsDesktopKeepRunning || a.win == nil || a.quitting {
		return
	}
	want := a.pl != nil && a.pl.ActiveAudio() && acPowerOnline()
	if want {
		if a.keepRunning == nil {
			a.keepRunning = acquireKeepRunning("播放音乐")
		}
		return
	}
	a.releaseKeepRunning()
}

func (a *app) releaseKeepRunning() {
	if a.keepRunning != nil {
		a.keepRunning()
		a.keepRunning = nil
	}
}

// Remember following before a hidden window can discard its scroll layout.
func (a *app) suspendMainWindow() {
	a.mainHidden = true
	setUIThreadFocused(false)
	if !a.lyricBrowse {
		a.lyricResume = true
	}
	a.backdropCache.release()
	a.dailyBackdrop.release()
	if a.win == nil {
		return
	}
	if a.hiddenTrimTimer != nil {
		a.hiddenTrimTimer.Stop()
	}
	a.hiddenTrimTimer = time.AfterFunc(time.Second, func() {
		const minInterval = int64(30 * time.Second)
		now := time.Now().UnixNano()
		last := a.lastHiddenTrim.Load()
		if now-last < minInterval || !a.lastHiddenTrim.CompareAndSwap(last, now) {
			return
		}
		debug.FreeOSMemory()
	})
}

// resumeMainWindow rebuilds playback UI from the audio clock instead of
// presenting the frame cached before minimization. Focus is also a resume
// signal: Wayland does not consistently report iconified/restored states.
func (a *app) resumeMainWindow() {
	a.mainHidden = false
	if a.hiddenTrimTimer != nil {
		a.hiddenTrimTimer.Stop()
		a.hiddenTrimTimer = nil
	}
	if a.win != nil {
		if !a.lyricBrowse {
			a.lyricResume = true
		}
		a.refreshView()
		invalidateWindow(a.win)
	}
}

// playerChanged keeps every window in sync, including seeks while paused.
func (a *app) playerChanged() {
	a.rememberCurrentTrack()
	a.notePlayback()
	a.notePlayHistory()
	a.syncKeepRunning()
	a.syncThumbnailBar()
	if a.notch != nil {
		a.notch.lyricRevision++
	}
	if a.desktopLyrics != nil {
		a.desktopLyrics.revision++
	}
	if a.taskbarLyrics != nil {
		a.taskbarLyrics.revision++
		a.taskbarLyrics.syncCoverWindow()
	}
	a.keepSession()
	if a.media != nil {
		a.media.refresh()
	}
	a.refreshBindings()
	a.invalidateWindows()
}

// shotHook, when set, drives the app to check its design.
var shotHook func(a *app)

func (a *app) showMain() {
	if a.win != nil {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Show()
		a.win.Focus()
		// From the menu bar alone the app may be inactive.
		mygo.App.Focus()
	}
}

// canHideOnClose requires a way to bring the hidden main window back.
func (a *app) canHideOnClose() bool {
	return runtime.GOOS == "darwin" || a.tray != nil
}

// Linux styles the GTK window and returns a callback to refresh its style.
var styleWindowChrome = func(*mygo.Window) func() { return nil }

func newApp(mobile bool) *app {
	return &app{
		mobile:         mobile,
		homeLoading:    true,
		accountRestore: accountRestoreState{boot: true},
		playlists:      map[int64]*qqmusic.Playlist{},
		loadingPl:      map[int64]bool{},
		plErr:          map[int64]string{},
		artists:        map[int64]*artistData{},
		albums:         map[int64]*albumData{},
		users:          map[int64]*userData{},
		searches:       map[route]*searchData{},
		lyricAt:        -1,
		queueAt:        -1,
		cacheUsed:      -1,
	}
}

// initPlayer sets up playback before the window, which lays out its content
// as it is made and asks the player what plays.
func (a *app) initPlayer() {
	a.art = newArtCache(a.postArt)
	a.pl = player.New(a.postPlayback)
	a.pl.CanPlay = a.canPlay
	a.pl.Quality = func() string { return a.settings.Quality }
	a.pl.Normalize = func() string { return a.settings.volumeBalance() }
	a.pl.PlaybackFade = func() bool { return a.settings.PlaybackFade }
	a.pl.Cache = newSongCache(a.settings)
	a.art.disk = a.pl.Cache
	a.initLocalLibrary()
	a.pl.Changed = a.playerChanged
	if a.mobile {
		a.initMobileMedia()
	}
	a.volume = a.settings.Volume
	a.pl.SetVolume(a.volume)
}

// Run runs the app until it quits.
func Run() error {
	const mobile = runtime.GOOS == "android" || runtime.GOOS == "ios"
	// Starting the app again, as from its shortcut while it plays from the
	// tray, hands the launch over to the instance already running, which
	// opens its window again, instead of running a second app beside it.
	if !mobile && !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	mygo.App.SetLanguages(appLanguage)
	if !mobile {
		moveOldData()
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			migrateWindowStates(filepath.Join(dir, "window-state.json"))
		}
	}
	a := newApp(mobile)
	mygo.App.WhenReady(func() {
		a.settings = loadSettings()
		a.loadRecent()
		if !mobile {
			a.prepareDesktop()
		}
		a.applyAppearance()
		a.npPane = a.lyricsPaneChosen()
		a.initPlayer()
		if mobile {
			a.startMobile()
			return
		}
		a.startDesktop()
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		setUIThreadFocused(false)
		if a.offPowerSource != nil {
			a.offPowerSource()
			a.offPowerSource = nil
		}
		if a.offPowerResume != nil {
			a.offPowerResume()
			a.offPowerResume = nil
		}
		if a.hiddenTrimTimer != nil {
			a.hiddenTrimTimer.Stop()
			a.hiddenTrimTimer = nil
		}
		if a.thumbnailBar.offTheme != nil {
			a.thumbnailBar.offTheme()
			a.thumbnailBar.offTheme = nil
		}
		if a.desktopLyrics != nil {
			a.desktopLyrics.destroy()
		}
		if a.taskbarLyrics != nil {
			a.taskbarLyrics.destroy()
		}
		a.settings.Volume = a.volume
		a.settings.save()
		a.saveSession()
		a.saveRecent()
		a.stopPlayHistory()
		if a.downloads != nil {
			a.downloads.Close()
		}
		a.flushLocalStores()
		qqmusic.FlushLoudnessCache()
	})
	// Windows leaves an icon in the notification area after its app until
	// the pointer passes over it.
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	// The event loop has stopped: no UI callbacks can start another track.
	// This also runs before an updater relaunch releases the process.
	mygo.App.OnQuit(a.finishAudio)
	mygo.App.OnWindowAllClosed(func() {})
	// The Dock icon's click, and the launch another instance handed over
	// above, as the shortcut's while the window hides in the tray.
	if !mobile {
		mygo.App.OnActivate(func(bool) { a.showMain() })
		mygo.App.OnSecondInstance(func([]string, string) { a.showMain() })
	}
	return mygo.App.Run()
}
