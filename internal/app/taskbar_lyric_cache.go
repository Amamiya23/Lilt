package app

import (
	"github.com/egoist/mygo/ui"
)

type taskbarLyricLayoutKey struct {
	text, secondary string
	families        lyricFamilies
	height          float32
	preview, timed  bool
	secondaryTimed  bool
}

type taskbarLyricLayoutEntry struct {
	key    taskbarLyricLayoutKey
	layout taskbarLyricLayout
}

type taskbarLyricLayoutCache struct {
	entries [lyricLayoutCacheLimit]taskbarLyricLayoutEntry
	count   int
}

// Retain the final fitted size, not just its text. A compact taskbar otherwise
// measures the large sentence and then its smaller replacement on every tick.
func (cache *externalLyricLayoutCache) fittedTaskbarLayout(content desktopLyricContent, height float32, families lyricFamilies) taskbarLyricLayout {
	secondary := content.translation
	preview := secondary == "" && content.preview != ""
	if preview {
		secondary = content.preview
	}
	key := taskbarLyricLayoutKey{
		text: content.text, secondary: secondary, families: families,
		height: height, preview: preview,
		timed:          content.line.Timed && len(content.line.Words) > 0,
		secondaryTimed: preview && content.secondaryLine.Timed && len(content.secondaryLine.Words) > 0,
	}
	fitted := &cache.fitted
	for i := 0; i < fitted.count; i++ {
		entry := fitted.entries[i]
		if entry.key == key &&
			(!key.timed || entry.layout.words.matches(content.line.Words)) &&
			(!key.secondaryTimed || entry.layout.secondaryWords.matches(content.secondaryLine.Words)) {
			copy(fitted.entries[1:i+1], fitted.entries[:i])
			fitted.entries[0] = entry
			return entry.layout
		}
	}
	text := taskbarLyricSingleLine(content.text)
	secondary = taskbarLyricSingleLine(secondary)
	shape := func(size float32) taskbarLyricLayout {
		font := lyricFont{Family: families.original, Size: size, Weight: 600, LineHeight: 1.15}
		layout := taskbarLyricLayout{
			outline: cache.retainedText(text, font, ui.TextShape{}),
			preview: preview,
		}
		if key.timed {
			layout.words = cache.retainedWords(content.line.Words, font, ui.TextShape{}, true, 0)
			layout.text = layout.words.layout
		} else {
			layout.text = layout.outline
		}
		layout.width = layout.text.Width
		layout.rowHeight = max(layout.text.Height, layout.outline.Height)
		layout.height = layout.rowHeight
		if secondary != "" {
			if !preview {
				font.Family = families.translation
			}
			layout.secondaryOutline = cache.retainedText(secondary, font, ui.TextShape{})
			if key.secondaryTimed {
				layout.secondaryWords = cache.retainedWords(content.secondaryLine.Words, font, ui.TextShape{}, true, 0)
				layout.secondary = layout.secondaryWords.layout
			} else {
				layout.secondary = layout.secondaryOutline
			}
			layout.secondaryWidth = layout.secondary.Width
			// Font fallback can give equally sized text different measured
			// line heights. Reserve two equal slots using the taller row.
			layout.rowHeight = max(layout.rowHeight, layout.secondary.Height, layout.secondaryOutline.Height)
			layout.height = 2*layout.rowHeight + taskbarLyricRowGap
		}
		return layout
	}
	size := float32(16)
	layout := shape(size)
	available := max(1, height-2) // room for the contrasting outline
	for layout.height > available && size > 1 {
		gap := float32(0)
		if layout.secondary != nil {
			gap = taskbarLyricRowGap
		}
		// Fit both rows at the same size. Font metrics may be rounded by
		// the shaping engine, so verify the fitted result and shrink further
		// if necessary rather than assuming linear scaling.
		size = max(1, min(size-0.25, size*max(1, available-gap)/(layout.height-gap)))
		layout = shape(size)
	}
	copy(fitted.entries[1:], fitted.entries[:lyricLayoutCacheLimit-1])
	fitted.entries[0] = taskbarLyricLayoutEntry{key: key, layout: layout}
	fitted.count = min(fitted.count+1, lyricLayoutCacheLimit)
	return layout
}
