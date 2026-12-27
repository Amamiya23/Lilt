package app

import "github.com/egoist/mygo/ui"

// Icons drawn on a 24-point grid in currentColor.
//
// Transport controls stay solid. Selected outlines gain a light tint.

// Tint only the silhouette, leaving open detail strokes unfilled.
func iconPair(silhouette, details string) (*ui.SVG, *ui.SVG) {
	return strokeIcon(silhouette + details), activeIcon(`<g fill="currentColor" fill-opacity="0.12">` + silhouette + `</g>` + details)
}

func strokeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func activeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func fillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor">` + paths + `</svg>`))
}

const (
	iconPlayPath  = `<path d="M7 4.6v14.8c0 .8.9 1.3 1.6.9l12-7.4c.6-.4.6-1.3 0-1.7l-12-7.4C7.9 3.3 7 3.8 7 4.6z"/>`
	iconPausePath = `<rect x="5.5" y="4" width="4.5" height="16" rx="1.4"/><rect x="14" y="4" width="4.5" height="16" rx="1.4"/>`
	iconNextPath  = `<path d="M3 5.6v12.8c0 .8.9 1.3 1.6.8l9.4-6.4c.6-.4.6-1.2 0-1.6L4.6 4.8C3.9 4.3 3 4.8 3 5.6z"/><path d="M12 5.6v12.8c0 .8.9 1.3 1.6.8l9.4-6.4c.6-.4.6-1.2 0-1.6l-9.4-6.4c-.7-.5-1.6 0-1.6.8z" transform="translate(-1.5 0)"/>`
	iconPrevPath  = `<g transform="matrix(-1 0 0 1 24 0)">` + iconNextPath + `</g>`

	// Shallow rounded teeth keep the gear readable at sidebar size.
	settingsGearPath = `M10 3Q12 2.5 14 3L15 5Q15.8 5.4 16.6 6L19 6Q20.4 7.4 21 9.4L19.6 11.3V12.7L21 14.6Q20.4 16.6 19 18H16.6Q15.8 18.6 15 19L14 21Q12 21.5 10 21L9 19Q8.2 18.6 7.4 18H5Q3.6 16.6 3 14.6L4.4 12.7V11.3L3 9.4Q3.6 7.4 5 6H7.4Q8.2 5.4 9 5Z`

	desktopLyricsGlyph = `<path d="M7 10h10M9 14h6"/>`
	heartPath          = `<path d="M19.2 12.4l-6.7 6.6c-.3.3-.7.3-1 0l-6.7-6.6a4.85 4.85 0 1 1 7.2-6.45 4.85 4.85 0 1 1 7.2 6.45Z"/>`
	shufflePath        = `<path d="M3 17.5h1.8c1.5 0 2.9-.7 3.8-2l5.2-7c.9-1.3 2.3-2 3.8-2H21"/><path d="M3 6.5h2c1.5 0 2.8.7 3.7 1.9l.6.8"/><path d="M21 17.5h-3.4c-1.5 0-2.9-.7-3.8-2l-.6-.8"/><path d="m18.2 3.8 3 2.7-3 2.7"/><path d="m18.2 14.8 3 2.7-3 2.7"/>`
	barRepeatPath      = `<path d="M3.5 11.5v-.8A4.2 4.2 0 0 1 7.7 6.5H20"/><path d="m17.4 3.8 2.9 2.7-2.9 2.7"/><path d="M20.5 12.5v.8a4.2 4.2 0 0 1-4.2 4.2H4"/><path d="m6.6 20.2-2.9-2.7 2.9-2.7"/>`
	repeatPath         = `<path d="M3 11V10a4 4 0 0 1 4-4h14m-3-3 3 3-3 3M21 13v1a4 4 0 0 1-4 4H3m3 3-3-3 3-3"/>`
	broadcastPath      = `<path d="M18.2 18.2a8.8 8.8 0 1 0-12.4 0"/><path d="M15.3 15.8a4.9 4.9 0 1 0-6.6 0"/><circle cx="12" cy="12" r="1.25" fill="currentColor" stroke="none"/>`
	queueNoteHead      = `<ellipse cx="16.3" cy="17.6" rx="2.3" ry="1.9"/>`
	queueNoteStem      = `<path d="M18.6 17.4V5.6c.5 1.7 1.6 2.7 3 3"/>`

	speakerConePath = `<path d="M10.8 5.2a1 1 0 0 0-1.65-.75L6 7.5a1.6 1.6 0 0 1-1.05.4H3.8A1.3 1.3 0 0 0 2.5 9.2v5.6a1.3 1.3 0 0 0 1.3 1.3h1.15c.39 0 .76.14 1.05.4l3.15 3.05a1 1 0 0 0 1.65-.75Z"/>`
)

var (
	// Preserved transport controls.
	iconPlay  = fillIcon(iconPlayPath)
	iconPause = fillIcon(iconPausePath)
	iconNext  = fillIcon(iconNextPath)
	iconPrev  = fillIcon(iconPrevPath)

	// Navigation
	iconHome, iconHomeActive = iconPair(
		`<path d="M3.5 10.5 10.6 4q1.4-1.3 2.8 0l7.1 6.5V17a3 3 0 0 1-3 3H15v-4.5a3 3 0 0 0-6 0V20H6.5a3 3 0 0 1-3-3Z"/>`,
		``,
	)
	iconSearch, iconSearchActive = iconPair(
		`<circle cx="10.5" cy="10.5" r="7" stroke-width="2"/>`,
		`<path d="m15.5 15.5 5 5" stroke-width="2"/>`,
	)
	iconLibrary, iconLibraryActive = iconPair(
		`<circle cx="12" cy="7.6" r="4.1"/><path d="M4.3 18.8c0-3.1 3.5-5 7.7-5s7.7 1.9 7.7 5q0 1.6-1.8 1.6H6.1q-1.8 0-1.8-1.6Z"/>`,
		``,
	)
	iconRadio                    = strokeIcon(`<g stroke-width="2">` + broadcastPath + `</g>`)
	iconRadioActive              = activeIcon(`<circle cx="12" cy="12" r="8.8" fill="currentColor" fill-opacity="0.12" stroke="none"/>` + broadcastPath)
	iconCalendar                 = strokeIcon(`<rect x="3.5" y="5" width="17" height="15.5" rx="3.2"/><path d="M3.5 10h17M8 3.2v3.4M16 3.2v3.4"/>`)
	iconCharts, iconChartsActive = iconPair(
		`<path d="M3 18v-6q0-1.5 1.5-1.5H9V5.5Q9 4 10.5 4h3Q15 4 15 5.5V13h4.5q1.5 0 1.5 1.5V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>`,
		`<path d="M9 10.5V20m6-7v7"/>`,
	)
	iconRecent, iconRecentActive = iconPair(
		`<circle cx="12" cy="12" r="8.4"/>`,
		`<path d="M12 7.4v5l3.3 1.9"/>`,
	)
	iconDownload, iconDownloadActive = iconPair(
		`<path d="M4.2 15.8v1.6A2.6 2.6 0 0 0 6.8 20h10.4a2.6 2.6 0 0 0 2.6-2.6v-1.6"/>`,
		`<path d="M12 4v11.2M7.8 11.2 12 15.4l4.2-4.2"/>`,
	)
	iconPurchased, iconPurchasedActive = iconPair(
		`<path d="M5.6 7.8h12.8a1.8 1.8 0 0 1 1.78 2.06l-1.08 7.5A3 3 0 0 1 16.13 20H7.87a3 3 0 0 1-2.97-2.64l-1.08-7.5A1.8 1.8 0 0 1 5.6 7.8Z"/>`,
		`<path d="M8.6 7.8V6.3a3.4 3.4 0 0 1 6.8 0v1.5M9.5 11.6a2.5 2.5 0 0 0 5 0"/>`,
	)
	iconSettings, iconSettingsActive = iconPair(
		`<path d="`+settingsGearPath+`"/>`,
		`<circle cx="12" cy="12" r="3"/>`,
	)

	// Queue rows fade toward the note; selection brightens them and fills the head.
	iconQueue       = strokeIcon(`<path d="M4 6.5h10" stroke-opacity=".4"/><path d="M4 11.5h8.5" stroke-opacity=".7"/><path d="M4 16.5h6"/>` + queueNoteHead + queueNoteStem)
	iconQueueActive = activeIcon(`<path d="M4 6.5h10" stroke-opacity=".55"/><path d="M4 11.5h8.5" stroke-opacity=".8"/><path d="M4 16.5h6"/><g fill="currentColor">` + queueNoteHead + `</g>` + queueNoteStem)

	// Lyric quotes.
	iconLyrics, iconLyricsActive = iconPair(
		`<path d="M6.8 4h10.4A3.8 3.8 0 0 1 21 7.8v6.4a3.8 3.8 0 0 1-3.8 3.8h-5.8L7 21v-3h-.2A3.8 3.8 0 0 1 3 14.2V7.8A3.8 3.8 0 0 1 6.8 4Z"/>`,
		`<circle cx="9.2" cy="10.1" r="1.45" fill="currentColor" stroke="none"/><path d="M10.4 10.5c0 1.4-.7 2.5-1.9 3.1" stroke-width="1.6"/><circle cx="14.7" cy="10.1" r="1.45" fill="currentColor" stroke="none"/><path d="M15.9 10.5c0 1.4-.7 2.5-1.9 3.1" stroke-width="1.6"/>`,
	)

	// Playback modes and audio level.
	iconBarShuffle = strokeIcon(shufflePath)
	iconBarRepeat  = strokeIcon(barRepeatPath)
	iconBarRepeat1 = strokeIcon(barRepeatPath + `<circle cx="12" cy="12" r="3.6" fill="currentColor" fill-opacity="0.18" stroke="none"/><path d="M11.1 10.6 12.2 9.8v4.4" stroke-width="1.8"/>`)
	iconShuffle    = strokeIcon(`<g stroke-width="2.15">` + shufflePath + `</g>`)
	iconRepeat     = strokeIcon(`<g stroke-width="2.15">` + repeatPath + `</g>`)
	iconRepeat1    = strokeIcon(`<g stroke-width="2.15">` + repeatPath + `</g><path d="m10.5 11 1.8-1.5v5"/>`)
	iconVolume     = strokeIcon(speakerConePath + `<path d="M15 9q2.6 3 0 6M18.5 6q5 6 0 12" stroke-width="2"/>`)
	iconVolumeLow  = strokeIcon(speakerConePath + `<path d="M15 9q2.6 3 0 6" stroke-width="2"/>`)
	iconMute       = strokeIcon(speakerConePath + `<path d="m15.8 9.6 4.8 4.8M20.6 9.6l-4.8 4.8"/>`)

	// Favorites, reactions, and social actions.
	iconHeart     = strokeIcon(`<g stroke-width="2.05">` + heartPath + `</g>`)
	iconHeartFill = fillIcon(heartPath)
	iconThumb     = strokeIcon(`<rect x="3" y="10.4" width="3.8" height="10.1" rx="1.4"/><path d="M9.6 10.4 12.2 3.8a2.3 2.3 0 0 1 4.1 1.6l-.8 4.4h3.5a2.1 2.1 0 0 1 2.05 2.55l-1.5 6.3a2.4 2.4 0 0 1-2.34 1.85H9.6a1.4 1.4 0 0 1-1.4-1.4v-7.3a1.4 1.4 0 0 1 1.4-1.4Z"/>`)
	iconThumbFill = fillIcon(`<rect x="2.6" y="10" width="4.4" height="10.8" rx="1.6"/><path d="M9.4 10 12.1 3.3a2.45 2.45 0 0 1 4.4 1.7l-.82 4.4h3.52a2.25 2.25 0 0 1 2.2 2.72l-1.52 6.42a2.55 2.55 0 0 1-2.48 1.96H9.4A1.55 1.55 0 0 1 7.85 19v-7.45A1.55 1.55 0 0 1 9.4 10Z"/>`)
	iconComment   = strokeIcon(`<path d="M12 3.8c4.8 0 8.5 3.3 8.5 7.5s-3.7 7.5-8.5 7.5c-1.2 0-2.4-.2-3.5-.65L4.2 20l1.1-3.55A6.9 6.9 0 0 1 3.5 11.3C3.5 7.1 7.2 3.8 12 3.8Z"/><circle cx="8.8" cy="11.3" r="1" fill="currentColor" stroke="none"/><circle cx="12" cy="11.3" r="1" fill="currentColor" stroke="none"/><circle cx="15.2" cy="11.3" r="1" fill="currentColor" stroke="none"/>`)

	// Semantic music, catalog, and action-sheet icons.
	iconNote        = strokeIcon(`<path d="M9.5 17.5V6.2c0-.6.42-1.12 1-1.24l8.3-1.7a1.1 1.1 0 0 1 1.32 1.08V15.4"/><ellipse cx="6.8" cy="17.8" rx="2.8" ry="2.2"/><ellipse cx="17.4" cy="15.8" rx="2.8" ry="2.2"/>`)
	iconAlbum       = strokeIcon(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.3"/><path d="M6.7 10.4A5.6 5.6 0 0 1 10.4 6.7M17.3 13.6A5.6 5.6 0 0 1 13.6 17.3"/>`)
	iconPlayNext    = strokeIcon(`<path d="M4.2 5.4v5.8c0 .55.6.88 1.05.57l4.3-2.9a.68.68 0 0 0 0-1.14l-4.3-2.9c-.45-.31-1.05.02-1.05.57Z"/><path d="M13 8.3h7.5M4.5 15h16M4.5 19.2h11.5"/>`)
	iconPlaylistAdd = strokeIcon(`<path d="M4 6.5h15M4 11.8h10.5M4 17.1h7M17.2 14.3v5M14.7 16.8h5"/>`)
	iconCopy        = strokeIcon(`<rect x="8.2" y="8.2" width="11.6" height="11.6" rx="2.8"/><path d="M15.6 8.2V6.6A2.6 2.6 0 0 0 13 4H6.6A2.6 2.6 0 0 0 4 6.6V13a2.6 2.6 0 0 0 2.6 2.6h1.6"/>`)
	iconEdit        = strokeIcon(`<path d="M4 20h3.8l10.4-10.4a2.1 2.1 0 0 0-3-3L4.8 17Z"/><path d="m13.6 8.2 2.2 2.2"/>`)
	iconCamera      = strokeIcon(`<path d="M4 8.5A2.5 2.5 0 0 1 6.5 6H8l1.2-1.8A1.5 1.5 0 0 1 10.45 3.5h3.1a1.5 1.5 0 0 1 1.25.7L16 6h1.5A2.5 2.5 0 0 1 20 8.5v8.5a2.5 2.5 0 0 1-2.5 2.5h-11A2.5 2.5 0 0 1 4 17Z"/><circle cx="12" cy="12.5" r="3.2"/>`)
	iconUser        = strokeIcon(`<circle cx="12" cy="8.2" r="3.8"/><path d="M5.2 20c.5-3.4 3.2-5.4 6.8-5.4s6.3 2 6.8 5.4"/>`)
	iconLocate      = strokeIcon(`<path d="M4 5.5h16" stroke-opacity=".4"/><ellipse cx="6" cy="12.6" rx="2" ry="1.65" fill="currentColor" stroke="none"/><path d="M8 12.4V8.6M11.5 12h8.5"/><path d="M4 18.5h16" stroke-opacity=".4"/>`)
	iconTrash       = strokeIcon(`<path d="M4.2 6.5h15.6"/><path d="M9.2 6.5V5a1.6 1.6 0 0 1 1.6-1.6h2.4A1.6 1.6 0 0 1 14.8 5v1.5"/><path d="M6.2 6.5h11.6l-.8 11.8a2.3 2.3 0 0 1-2.3 2.1H9.3a2.3 2.3 0 0 1-2.3-2.1Z"/><path d="M10.2 11v5M13.8 11v5" stroke-opacity="0.72"/>`)
	iconReload      = strokeIcon(`<g stroke-width="2.05"><path d="M19.7 11.1a8 8 0 0 0-15.4-2.1"/><path d="M4.3 4.7v4.8h4.8"/><path d="M4.3 12.9a8 8 0 0 0 15.4 2.1"/><path d="M19.7 19.3v-4.8h-4.8"/></g>`)
	iconSignOut     = strokeIcon(`<path d="M10 4H6.5A2.5 2.5 0 0 0 4 6.5v11A2.5 2.5 0 0 0 6.5 20H10"/><path d="M16 8.2 19.8 12 16 15.8M19.5 12H9.5"/>`)
	iconMembership  = strokeIcon(`<path d="M12 3.5c.9 4.8 3.7 7.6 8.5 8.5-4.8.9-7.6 3.7-8.5 8.5-.9-4.8-3.7-7.6-8.5-8.5 4.8-.9 7.6-3.7 8.5-8.5Z"/>`)
	iconGrid        = strokeIcon(`<rect x="3.5" y="3.5" width="7" height="7" rx="2.2"/><rect x="13.5" y="3.5" width="7" height="7" rx="2.2"/><rect x="3.5" y="13.5" width="7" height="7" rx="2.2"/><rect x="13.5" y="13.5" width="7" height="7" rx="2.2"/>`)
	iconInfo        = strokeIcon(`<circle cx="12" cy="12" r="8.5"/><path d="M12 15.8v-4.2"/><circle cx="12" cy="8.2" r="1" fill="currentColor" stroke="none"/>`)
	iconShield      = strokeIcon(`<path d="M12 3.4 5.2 6.2v5.3c0 4.5 2.9 7.8 6.8 9.1 3.9-1.3 6.8-4.6 6.8-9.1V6.2L12 3.4Z"/><path d="m9.2 12.1 2 2 3.8-4"/>`)
	iconUpdate      = strokeIcon(`<path d="M12 16.5V5.8m0 0-4.2 4.2M12 5.8l4.2 4.2"/><path d="M5 17.6a2.4 2.4 0 0 0 2.4 2.4h9.2a2.4 2.4 0 0 0 2.4-2.4"/>`)

	// External lyrics frames and handles (Crisp Line -> Jade-Glass Active).
	iconDesktopLyrics                          = strokeIcon(desktopLyricsGlyph + `<path d="M8.2 4.5H6.5a3 3 0 0 0-3 3v1.7M15.8 4.5h1.7a3 3 0 0 1 3 3v1.7M20.5 14.8v1.7a3 3 0 0 1-3 3h-1.7M8.2 19.5H6.5a3 3 0 0 1-3-3v-1.7"/>`)
	iconDesktopLyricsActive                    = activeIcon(`<rect x="3.5" y="4.5" width="17" height="15" rx="3.2" fill="currentColor" fill-opacity="0.12" stroke="none"/>` + desktopLyricsGlyph + `<path d="M8.2 4.5H6.5a3 3 0 0 0-3 3v1.7M15.8 4.5h1.7a3 3 0 0 1 3 3v1.7M20.5 14.8v1.7a3 3 0 0 1-3 3h-1.7M8.2 19.5H6.5a3 3 0 0 1-3-3v-1.7"/>`)
	iconDesktopLyricsLocked                    = activeIcon(`<rect x="3.5" y="4.5" width="17" height="15" rx="3.2" fill="currentColor" fill-opacity="0.12"/>` + desktopLyricsGlyph)
	iconTaskbarLyrics, iconTaskbarLyricsActive = iconPair(
		`<rect x="3" y="4" width="18" height="13" rx="3"/>`,
		`<path d="M7 9h10M7 12.5h6M6 21h12"/>`,
	)
	taskbarControlsIcon    = strokeIcon(`<rect x="3.2" y="4.2" width="17.6" height="15.6" rx="3.2"/><path d="M3.2 9.2h17.6M7.8 13h6.8M7.8 16.2h3.2"/><circle cx="16.6" cy="16" r="1.4" fill="currentColor" stroke="none"/>`)
	desktopLyricsLockIcon  = strokeIcon(`<rect x="5" y="10.2" width="14" height="10.5" rx="2.8"/><path d="M8.2 10.2V7.4a3.8 3.8 0 0 1 7.6 0v2.8"/><circle cx="12" cy="15.4" r="1.15" fill="currentColor" stroke="none"/>`)
	desktopLyricsMinusIcon = strokeIcon(`<path d="M5.5 12h13" stroke-width="1.95"/>`)
	queueGrip              = fillIcon(`<circle cx="6.2" cy="9.2" r="1.45"/><circle cx="12" cy="9.2" r="1.45"/><circle cx="17.8" cy="9.2" r="1.45"/><circle cx="6.2" cy="14.8" r="1.45"/><circle cx="12" cy="14.8" r="1.45"/><circle cx="17.8" cy="14.8" r="1.45"/>`)

	// Micro UI directional chevrons and utility marks.
	iconDown         = strokeIcon(`<path d="m6.5 9.2 5.5 5.6 5.5-5.6" stroke-width="1.95"/>`)
	iconArrowDown    = strokeIcon(`<path d="M12 5.2v13.6M17.5 13.2 12 18.8l-5.5-5.6" stroke-width="1.95"/>`)
	iconBack         = strokeIcon(`<path d="m14.8 17.5-5.6-5.5 5.6-5.5" stroke-width="1.95"/>`)
	iconForward      = strokeIcon(`<path d="m9.2 17.5 5.6-5.5-5.6-5.5" stroke-width="1.95"/>`)
	iconUpDown       = strokeIcon(`<path d="m7.5 14.8 4.5 4.4 4.5-4.4M7.5 9.2 12 4.8l4.5 4.4" stroke-width="1.9"/>`)
	iconArrowUpRight = strokeIcon(`<path d="M7 17 17 7M9 7h8v8"/>`)
	iconPlus         = strokeIcon(`<path d="M12 5.2v13.6M5.2 12h13.6" stroke-width="1.95"/>`)
	iconCheck        = strokeIcon(`<path d="m5.2 12.2 4.2 4.2 9.4-9.6" stroke-width="2.05"/>`)
	iconListChecks   = strokeIcon(`<path d="M10.5 6.5h9M10.5 12h9M10.5 17.5h9"/><path d="m4 6.5 1.4 1.4L8 5.2M4 12l1.4 1.4L8 10.7M4 17.5l1.4 1.4L8 16.2"/>`)
	iconX            = strokeIcon(`<path d="m17.5 6.5-11 11M6.5 6.5l11 11" stroke-width="1.95"/>`)
	iconMore         = fillIcon(`<circle cx="5.5" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="18.5" cy="12" r="1.8"/>`)
)
