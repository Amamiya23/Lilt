package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mobileLocalTabToIndex(tab int, hasTasks bool) int {
	if !hasTasks {
		if tab == localCached {
			return 1
		}
		return 0
	}
	switch tab {
	case localDownloading:
		return 1
	case localCached:
		return 2
	default:
		return 0
	}
}

func mobileLocalIndexToTab(idx int, hasTasks bool) int {
	if !hasTasks {
		if idx == 1 {
			return localCached
		}
		return localDownloaded
	}
	switch idx {
	case 1:
		return localDownloading
	case 2:
		return localCached
	default:
		return localDownloaded
	}
}

func (a *app) mobileLocalSegments() {
	ui.DynamicOn(func() int {
		a.downloadRevision()
		if a.downloads == nil {
			return 0
		}
		return a.downloads.TaskCount()
	}, func(taskCount int) {
		hasTasks := taskCount > 0
		labels := []string{"已下载", "已缓存"}
		if hasTasks {
			labels = []string{"已下载", fmt.Sprintf("下载中 %d", taskCount), "已缓存"}
		}
		idx := mobileLocalTabToIndex(a.route.tab, hasTasks)
		if sl := a.segmentSlides[segmentMobileLocal]; sl != nil && sl.to >= len(labels) {
			sl.pending = false
		}
		a.fillSegments(segmentMobileLocal, &idx, func() {
			next := mobileLocalIndexToTab(idx, hasTasks)
			if next == a.route.tab {
				return
			}
			a.clearSelection()
			r := a.route
			r.tab = next
			a.show(r)
		}, labels...)
	})
}

func (a *app) mobileLocalPage() {
	a.watchLocalDownloadDrain()
	hasTasks := a.downloads != nil && a.downloads.HasTasks()
	if a.route.tab == localDownloading && !hasTasks {
		a.route.tab = localDownloaded
	}
	if a.route.tab != localCached && a.route.tab != localDownloading {
		a.route.tab = localDownloaded
	}
	if a.route.tab == localDownloading {
		a.mobileLocalDownloadingPage()
		return
	}
	rows, size := a.localTrackData(a.route.tab)
	tracks := localTrackList(rows)
	header := func() { a.mobileLocalHeader(rows, size) }
	if len(rows) == 0 {
		icon, title, subtitle := iconDownload, "暂无已下载歌曲", "在歌曲菜单中点击下载，离线也能畅听"
		if a.route.tab == localCached {
			icon, title, subtitle = iconNote, "暂无缓存歌曲", "播放过的歌曲会自动缓存在本地"
		}
		a.trackRows(tracks, true, header, func() {
			a.mobileEmptyState(icon, title, subtitle)
		})
		return
	}
	a.trackRows(tracks, true, header)
}

func (a *app) mobileLocalHeader(rows []localTrack, size int64) {
	p := a.pal
	ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 0, 4, 0)).Children(func() {
		a.mobileLocalSegments()
		if len(rows) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Textf("%d 首歌曲", len(rows)).Style(
				s.FontSize(13), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(p.muted),
			)
			ui.Box().Style(
				s.Padding(5, 10), s.Radius(999), s.Background(radixSage(p.dark, 3)),
				s.BorderWidth(1), s.BorderColor(radixSage(p.dark, 6)),
			).Children(func() {
				ui.Text(formatLocalSize(size)).Style(
					s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.muted),
				)
			})
		})
		a.mobilePlaybackActions(true, func() {
			a.playLocal(rows, false)
		}, func() {
			a.playLocal(rows, true)
		})
	})
}

func (a *app) mobileLocalDownloadingPage() {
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
				a.mobileLocalDownloadingHeader(tasks)
			case it.isEmpty:
				a.mobileEmptyState(iconDownload, "暂无下载任务", "")
			case it.isSpacer:
				ui.Box().Style(s.Height(32))
			default:
				a.mobileDownloadTaskRow(it.task)
			}
		}).EstimatedRowHeight(78).Style(s.Grow(1), s.MinHeight(0), s.Padding(top+pageGap, a.listInset(), bottom, a.listInset()))
		list.Element.Key("mobile-local-downloading").TrackScroll(state).Scrollbars(false)
	})
}

func (a *app) mobileLocalDownloadingHeader(tasks []downloadTask) {
	p := a.pal
	active, paused, failed := downloadQueueCounts(tasks)
	ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 0, 12, 0)).Children(func() {
		a.mobileLocalSegments()
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text(downloadQueueSummary(tasks)).Style(
				s.FontSize(13), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(p.muted),
			)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				secondary, border := radixPaper, radixSage(p.dark, 5)
				if p.dark {
					secondary, border = radixSage(true, 3), radixSage(true, 6)
				}
				ctrl := func(label string, icon *ui.SVG, bg, fg s.Color, rim s.Color, disabled bool, fn func()) {
					b := pillButton(icon, label, bg, fg).Disabled(disabled).Style(
						s.Height(36), s.Padding(0, 12), s.Gap(5), s.NoShrink(true),
					)
					if rim != s.Transparent {
						b.Style(s.BorderWidth(1), s.BorderColor(rim))
					}
					b.OnClick(fn)
				}
				ctrl("全部暂停", iconPause, secondary, p.text, border, active == 0, a.pauseAllDownloads)
				ctrl("全部继续", iconPlay, p.accent, p.onAccent, s.Transparent, paused+failed == 0, a.resumeAllDownloads)
				if failed > 0 {
					ctrl("重试失败", iconReload, secondary, p.accent, border, false, a.retryFailedDownloads)
				}
				ctrl("取消全部", iconX, secondary, p.muted, border, len(tasks) == 0, a.cancelAllDownloads)
			})
		})
	})
}

func (a *app) mobileDownloadTaskRow(task downloadTask) {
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
		s.Width(s.Fill), s.MinHeight(72), s.Padding(8, 10), s.Gap(12), s.Radius(14), s.Margin(0, 0, 6, 0),
		s.Align(s.Center), mobileFloatingCardStyle(p.dark, 14),
	).Children(func() {
		a.cover(tr.Album.PicURL, 128, 42, 8)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				mediumMusicText(tr.Name).Style(
					s.FontSize(14.5), s.TextColor(p.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
				)
				ui.Text(downloadQualityLabel(task.Quality)).Style(
					s.FontSize(10), s.FontWeight(600), s.TextColor(p.accent),
					s.Padding(1, 5), s.Radius(4), s.Background(p.accent.Alpha(0.12)),
					s.NoShrink(true),
				)
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				musicText(tr.ArtistNames()).Style(
					s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
				)
			})
			if progSig != nil {
				ui.Dynamic(func() {
					statusText, _ := downloadRunningStatusText(progSig.Get())
					ui.Text(statusText).Style(
						s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(p.muted),
						s.SingleLine(true), s.Ellipsis("…"),
					)
				})
			} else {
				statusColor := p.muted
				if task.Status == downloadFailed {
					statusColor = radixRed(p.dark, 10)
				}
				ui.Text(staticStatus).Style(
					s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(statusColor),
					s.SingleLine(true), s.Ellipsis("…"),
				)
			}
			ui.Box().Style(s.Height(4), s.Width(s.Fill), s.Radius(999), s.Background(radixSage(p.dark, 4))).Children(func() {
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
		ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			switch task.Status {
			case downloadQueued, downloadRunning:
				a.mobileDownloadIconAction("暂停", iconPause, p.text, func() { a.pauseDownload(id) })
			case downloadPaused:
				a.mobileDownloadIconAction("继续", iconPlay, p.accent, func() { a.resumeDownload(id) })
			case downloadFailed:
				a.mobileDownloadIconAction("重试", iconReload, p.accent, func() { a.retryDownload(id) })
			}
			a.mobileDownloadIconAction("取消", iconX, p.muted, func() { a.cancelDownload(id) })
		})
	})
}

func (a *app) mobileDownloadIconAction(label string, icon *ui.SVG, color s.Color, onClick func()) ui.Element {
	p := a.pal
	return ui.ButtonBase().Label(label).FocusRing(false).Style(
		s.Width(36), s.Height(36), s.Radius(999), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(color),
		s.Background(radixSage(p.dark, 3)),
		s.Pressed(s.Background(p.press), s.Scale(0.92)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}),
	).OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15))
	})
}
