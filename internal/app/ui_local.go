package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func formatLocalSize(n int64) string {
	switch {
	case n <= 0:
		return "0 B"
	case n < 1<<20:
		kb := float64(n) / 1024
		if kb < 10 {
			return fmt.Sprintf("%.1f KB", kb)
		}
		return fmt.Sprintf("%.0f KB", kb)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	}
}

func downloadQualityLabel(level string) string {
	switch level {
	case "standard":
		return "标准"
	case "higher":
		return "较高"
	case "exhigh":
		return "极高"
	case "lossless":
		return "无损"
	case "hires":
		return "Hi-Res"
	default:
		if level == "" {
			return "极高"
		}
		return strings.ToUpper(level)
	}
}

const (
	localDownloaded = iota
	localCached
	localImported
	localDownloading
)

func (a *app) localTrackData(tab int) ([]localTrack, int64) {
	if a.mobile && tab != localCached {
		tab = localDownloaded
	}
	if tab == localCached {
		return a.cachedLocalTracks()
	}
	if tab == localImported {
		return a.importedLocalTracks()
	}
	return a.downloadedLocalTracks()
}

func (a *app) watchLocalDownloadDrain() {
	ui.Watch(func() bool {
		a.downloadRevision()
		return a.downloads != nil && a.downloads.HasTasks()
	}, func(hasTasks, _ bool) {
		if !hasTasks && a.route.page == pageLocal && a.route.tab == localDownloading {
			a.clearSelection()
			a.route.tab = localDownloaded
			a.refreshView()
		}
	})
}

func (a *app) localPage() {
	if a.mobile {
		a.mobileLocalPage()
		return
	}
	if a.route.tab < localDownloaded || a.route.tab > localDownloading {
		a.route.tab = localDownloaded
	}
	a.watchLocalDownloadDrain()
	hasTasks := a.downloads != nil && a.downloads.HasTasks()
	if a.route.tab == localDownloading && !hasTasks {
		a.route.tab = localDownloaded
	}
	if a.route.tab == localDownloading {
		a.localDownloadingPage()
		return
	}
	rows, size := a.localTrackData(a.route.tab)
	tracks := localTrackList(rows)
	a.trackRows(tracks, true, func() {
		a.localHeader(rows, size)
	})
}

func (a *app) localSegments() {
	ui.DynamicOn(func() int {
		a.downloadRevision()
		if a.downloads == nil {
			return 0
		}
		return a.downloads.TaskCount()
	}, func(taskCount int) {
		labels := []string{"已下载", "已缓存", "本地音乐"}
		if taskCount > 0 {
			labels = append(labels, fmt.Sprintf("下载中 %d", taskCount))
		}
		tab := a.route.tab
		if tab >= len(labels) {
			tab = localDownloaded
		}
		if sl := a.segmentSlides[segmentLocal]; sl != nil && sl.to >= len(labels) {
			sl.pending = false
		}
		a.segments(segmentLocal, &tab, a.action(func() {
			a.clearSelection()
			a.route.tab = tab
		}), labels...)
	})
}

func (a *app) localHeader(rows []localTrack, size int64) {
	p := a.pal
	tab := a.route.tab
	scanning := a.localScanning.Load()
	tracks := localTrackList(rows)
	empty := "暂无下载"
	switch tab {
	case localCached:
		empty = "暂无缓存"
	case localImported:
		empty = "暂无本地音乐"
	}
	ui.Column().Style(s.Gap(14), s.Margin(0, 0, 18, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("本地与下载").Style(s.FontSize(30), s.FontWeight(700), s.LetterSpacing(-0.6))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Textf("%d 首 · %s", len(rows), formatLocalSize(size)).Style(s.FontSize(13), s.TextColor(p.muted))
					ui.Show(func() bool { return tab == localImported && scanning }, func() {
						ui.Text("正在扫描…").Style(s.FontSize(12), s.TextColor(p.faint))
					})
				})
			})
			ui.Spacer()
			a.localSegments()
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			disabled := len(rows) == 0
			pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, false) })
			pillButton(iconShuffle, "随机播放", p.hover.Over(p.bg), p.text).Disabled(disabled).
				OnClick(func() { a.playLocal(rows, true) })
			a.batchSelectButton(tracks)
			if tab == localImported {
				pillButton(iconPlus, "导入文件", p.hover.Over(p.bg), p.text).Disabled(scanning).
					OnClick(a.action(a.importLocalFiles))
				pillButton(iconPlus, "导入文件夹", p.hover.Over(p.bg), p.text).Disabled(scanning).
					OnClick(a.action(a.importLocalFolder))
				pillButton(iconReload, "重新扫描", p.hover.Over(p.bg), p.text).Disabled(scanning || !a.localMusicCanScan()).
					OnClick(a.action(a.rescanLocalMusic))
				pillButton(iconTrash, "清空", p.hover.Over(p.bg), p.text).
					Disabled(func() bool { return disabled || scanning || a.selectionActive() }).
					OnClick(a.action(a.clearLocalMusic))
				return
			}
			pillButton(iconTrash, "清空", p.hover.Over(p.bg), p.text).
				Disabled(func() bool { return disabled || a.selectionActive() }).
				OnClick(a.action(func() {
					if a.route.tab == localCached {
						a.clearCachedTracks()
					} else {
						a.clearDownloads()
					}
				}))
		})
		if len(rows) == 0 {
			a.empty(empty)
			if tab == localImported {
				ui.Text("导入文件或文件夹开始播放").Style(s.FontSize(12.5), s.TextColor(p.faint), s.Padding(0, 0, 36, 0), s.AlignSelf(s.Center))
			}
		}
	})
}

func downloadQueueCounts(tasks []downloadTask) (active, paused, failed int) {
	for i := range tasks {
		switch tasks[i].Status {
		case downloadQueued, downloadRunning:
			active++
		case downloadPaused:
			paused++
		case downloadFailed:
			failed++
		}
	}
	return active, paused, failed
}

func downloadQueueSummary(tasks []downloadTask) string {
	active, paused, failed := downloadQueueCounts(tasks)
	var parts []string
	if active > 0 {
		parts = append(parts, fmt.Sprintf("进行中 %d", active))
	}
	if paused > 0 {
		parts = append(parts, fmt.Sprintf("已暂停 %d", paused))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d", failed))
	}
	if len(parts) == 0 {
		return "暂无下载任务"
	}
	return strings.Join(parts, " · ")
}

type downloadListItem struct {
	key      int64
	isHeader bool
	isEmpty  bool
	isSpacer bool
	task     downloadTask
}

func buildDownloadListItems(tasks []downloadTask) []downloadListItem {
	items := make([]downloadListItem, 0, len(tasks)+3)
	items = append(items, downloadListItem{key: 0, isHeader: true})
	if len(tasks) == 0 {
		items = append(items, downloadListItem{key: -1, isEmpty: true})
	} else {
		for i := range tasks {
			items = append(items, downloadListItem{key: tasks[i].Track.ID, task: tasks[i]})
		}
	}
	items = append(items, downloadListItem{key: -2, isSpacer: true})
	return items
}

func downloadRunningStatusText(prog downloadProgress) (string, float32) {
	var progress float32
	if prog.Total > 0 {
		progress = clamp01(float32(prog.Done) / float32(prog.Total))
		return fmt.Sprintf("%d%% · %s / %s", int(progress*100+0.5), formatLocalSize(prog.Done), formatLocalSize(prog.Total)), progress
	}
	if prog.Done > 0 {
		return formatLocalSize(prog.Done), 0
	}
	return "正在下载…", 0
}

func (a *app) localDownloadingPage() {
	top, bottom := a.insets()
	state := a.pageState().scroll
	a.setPageScroll(state)
	ui.DynamicOn(a.downloadRevision, func(uint64) {
		var tasks []downloadTask
		if a.downloads != nil {
			tasks = a.downloads.Tasks()
		}
		items := buildDownloadListItems(tasks)
		list := ui.List(items, func(it downloadListItem) int64 { return it.key }, func(it downloadListItem, _ ui.ListRow) {
			switch {
			case it.isHeader:
				ui.Column().Style(s.Padding(0, trackBleed)).Children(func() { a.localDownloadingHeader(tasks) })
			case it.isEmpty:
				a.empty("暂无下载任务")
			case it.isSpacer:
				ui.Box().Style(s.Height(32))
			default:
				a.downloadTaskRow(it.task)
			}
		}).EstimatedRowHeight(70).Style(s.Grow(1), s.Padding(top+pageGap, a.listInset(), bottom, a.listInset()))
		list.Element.Key("local-downloading").TrackScroll(state).ScrollbarInsets(stylePad(top, bottom))
	})
}

func (a *app) localDownloadingHeader(tasks []downloadTask) {
	p := a.pal
	active, paused, failed := downloadQueueCounts(tasks)
	ui.Column().Style(s.Gap(14), s.Margin(0, 0, 18, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("本地与下载").Style(s.FontSize(30), s.FontWeight(700), s.LetterSpacing(-0.6))
				ui.Text(downloadQueueSummary(tasks)).Style(s.FontSize(13), s.TextColor(p.muted))
			})
			ui.Spacer()
			a.localSegments()
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			pillButton(iconPause, "全部暂停", p.hover.Over(p.bg), p.text).
				Disabled(active == 0).
				OnClick(a.pauseAllDownloads)
			pillButton(iconPlay, "全部继续", p.accent, p.onAccent).
				Disabled(paused+failed == 0).
				OnClick(a.resumeAllDownloads)
			if failed > 0 {
				pillButton(iconReload, "重试失败", p.hover.Over(p.bg), p.text).
					OnClick(a.retryFailedDownloads)
			}
			pillButton(iconX, "取消全部", p.hover.Over(p.bg), p.text).
				Disabled(len(tasks) == 0).
				OnClick(a.cancelAllDownloads)
		})
	})
}

func stylePad(top, bottom float32) s.Edges {
	return s.Pad(top, 0, bottom, 0)
}

func (a *app) downloadTaskRow(task downloadTask) {
	p := a.pal
	tr := task.Track
	id := tr.ID
	var progSig *ui.Signal[downloadProgress]
	if task.Status == downloadRunning {
		progSig = a.downloadProgressSignal(id, task.BytesDone, task.BytesTotal)
	}
	barColor := p.accent
	staticStatus := ""
	switch task.Status {
	case downloadQueued:
		staticStatus = "等待中"
	case downloadPaused:
		barColor = p.faint
		staticStatus = "已暂停"
	case downloadFailed:
		barColor = radixRed(p.dark, 9)
		if task.Err != "" {
			staticStatus = "下载失败 · " + task.Err
		} else {
			staticStatus = "下载失败"
		}
	}

	ui.Row().Key(id).Style(
		s.Height(66), s.Padding(0, 12), s.Gap(14), s.Radius(10), s.Margin(0, 0, 4, 0),
		s.Align(s.Center), s.Hover(s.Background(p.hover)),
	).Children(func() {
		a.cover(tr.Album.PicURL, 96, 42, 6)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				musicText(tr.Name).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(p.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				ui.Text(downloadQualityLabel(task.Quality)).Style(
					s.FontSize(10), s.FontWeight(600), s.TextColor(p.accent),
					s.Padding(1, 5), s.Radius(4), s.Background(p.accent.Alpha(0.10)),
					s.NoShrink(true),
				)
			})
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				musicText(tr.ArtistNames()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if progSig != nil {
					ui.Dynamic(func() {
						statusText, _ := downloadRunningStatusText(progSig.Get())
						ui.Text(statusText).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(p.faint), s.SingleLine(true), s.NoShrink(true))
					})
				} else {
					statusColor := p.faint
					if task.Status == downloadFailed {
						statusColor = radixRed(p.dark, 10)
					}
					ui.Text(staticStatus).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(statusColor), s.SingleLine(true), s.NoShrink(true))
				}
			})
			ui.Box().Style(s.Height(4), s.Width(s.Fill), s.Radius(999), s.Background(p.hover.Over(p.bg))).Children(func() {
				if progSig != nil {
					ui.Dynamic(func() {
						_, progress := downloadRunningStatusText(progSig.Get())
						if widthPct := progress * 100; widthPct > 0 {
							ui.Box().Style(s.Height(4), s.Width(s.Percent(widthPct)), s.Radius(999), s.Background(barColor))
						}
					})
				} else if task.Status == downloadFailed {
					ui.Box().Style(s.Height(4), s.Width(s.Percent(100)), s.Radius(999), s.Background(barColor))
				}
			})
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			switch task.Status {
			case downloadQueued, downloadRunning:
				a.downloadRowAction("暂停", iconPause, p.text, func() { a.pauseDownload(id) })
			case downloadPaused:
				a.downloadRowAction("继续", iconPlay, p.accent, func() { a.resumeDownload(id) })
			case downloadFailed:
				a.downloadRowAction("重试", iconReload, p.accent, func() { a.retryDownload(id) })
			}
			a.downloadRowAction("取消", iconX, p.muted, func() { a.cancelDownload(id) })
		})
	})
}

func (a *app) downloadRowAction(label string, icon *ui.SVG, color s.Color, onClick func()) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Label(label).FocusRing(false).Style(
		s.Height(30), s.Padding(0, 10), s.Gap(4), s.Radius(999),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(color),
		s.Background(p.hover.Over(p.bg)), s.Hover(s.Background(p.press)),
	).OnClick(onClick)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
	})
	return b
}

func (a *app) playLocal(rows []localTrack, shuffle bool) {
	if len(rows) == 0 || a.pl == nil {
		return
	}
	if a.pl.Shuffle() != shuffle {
		a.pl.ToggleShuffle()
	}
	a.pl.PlayQueue(localTrackList(rows), 0)
}
