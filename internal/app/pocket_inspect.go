package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

// Probe one short range per recording. Missing media can use a different
// catalog, but an unreliable network must not become a permanent miss.
func (c pocketSourceClient) inspectSongs(ctx context.Context, tracks []pocketTrack, index *pocketAvailability, force bool, progress func(int)) error {
	seen := make(map[string]bool, len(tracks))
	pending := make([]pocketTrack, 0, len(tracks))
	for _, t := range tracks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if seen[t.ID] || t.isProgram() || !validPocketTrack(t) {
			continue
		}
		seen[t.ID] = true
		if _, known := index.checked(t); known && !force {
			continue
		}
		pending = append(pending, t)
	}
	var done atomic.Int64
	var wg sync.WaitGroup
	jobs := make(chan []pocketTrack)
	worker := func() {
		defer wg.Done()
		for batch := range jobs {
			var ids []string
			for _, t := range batch {
				if t.Source == pocketNetease && t.URL != "" {
					ids = append(ids, strings.TrimPrefix(t.ID, "netease:"))
				}
			}
			cloud := c.probeCloudRecordings(ctx, ids)
			probe := func(t pocketTrack) pocketBufferedFile {
				err := c.probeTrack(ctx, &t, true)
				return pocketBufferedFile{recording: t, err: err}
			}
			for _, t := range batch {
				if ctx.Err() != nil {
					return
				}
				var e error
				switch {
				case t.Path == "" && t.URL == "":
					e = errPocketUnavailable
				case t.Source == pocketNetease && t.Path == "":
					e = cloud[strings.TrimPrefix(t.ID, "netease:")]
				default:
					e = c.probeTrack(ctx, &t, false)
				}
				f := pocketBufferedFile{recording: t, err: e}
				if errors.Is(e, errPocketUnavailable) && t.Path == "" {
					f = c.matchRecording(ctx, t, f, probe)
				}
				if ctx.Err() != nil {
					return
				}
				switch {
				case f.err == nil:
					index.remember(t, f.recording)
				case errors.Is(f.err, errPocketUnavailable) && !f.uncertain:
					if _, known := index.lookup(t); !known || force {
						index.remember(t, pocketTrack{})
					}
				}
				if done.Add(1)%32 == 0 {
					_ = index.flush()
				}
			}
			if progress != nil {
				progress(len(batch))
			}
		}
	}
	// Bound the number of in-flight requests, not playlist length.
	for range min(3, (len(pending)+7)/8) {
		wg.Add(1)
		go worker()
	}
	for len(pending) > 0 && ctx.Err() == nil {
		n := min(8, len(pending))
		select {
		case jobs <- pending[:n]:
			pending = pending[n:]
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	if err := index.flush(); err != nil {
		return err
	}
	return ctx.Err()
}

type pocketInspection struct {
	tracks   []pocketTrack
	cancel   context.CancelFunc
	filter   int
	finished int
	failed   bool
	force    bool
}

func (p *pocketPlayerState) stopInspection() {
	if p.inspection != nil && p.inspection.cancel != nil {
		p.inspection.cancel()
		p.inspection.cancel = nil
	}
	p.inspection = nil
}

func (s *shelfController) openInspection(parent *pocketMusicBrowser, tracks []pocketTrack) {
	p := &s.pocket
	if p.inspection == nil || !slices.Equal(p.inspection.tracks, tracks) {
		p.stopInspection()
		p.inspection = &pocketInspection{tracks: slices.Clone(tracks)}
	}
	s.browseMusic(&pocketMusicBrowser{page: musicCheckSources, parent: parent, tracks: p.inspection.tracks})
	if p.inspection.cancel == nil {
		s.runInspection(false)
	}
}

func (s *shelfController) runInspection(force bool) {
	p, w := &s.pocket, s.window
	job := p.inspection
	if job == nil || job.cancel != nil || w == nil || s.closed {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	job.cancel, job.failed, job.finished = cancel, false, 0
	job.force = force
	index := p.availability
	go func() {
		defer cancel()
		err := pocketPlaybackClient().inspectSongs(ctx, job.tracks, index, force, func(n int) {
			w.Update(func() {
				if !s.closed && p.inspection == job && ctx.Err() == nil {
					job.finished += n
					if p.browser != nil && p.browser.page == musicCheckSources {
						w.Invalidate()
					}
				}
			})
		})
		w.Update(func() {
			if !s.closed && p.inspection == job {
				job.cancel = nil
				job.failed = err != nil && !errors.Is(err, context.Canceled)
				w.Invalidate()
			}
		})
	}()
}

func (s *shelfController) inspectControl(c *ui.Context, parent *pocketMusicBrowser, tracks []pocketTrack) {
	if len(tracks) == 0 {
		return
	}
	label := s.tr("检查音源", "Check sources")
	btn := ui.ButtonBase(c).Height(28).Padding(0, 7).Radius(7).Label(label).Cursor(ui.CursorPointer).Center()
	if btn.Hovered() {
		btn.Background(c.Theme().SurfaceHover)
	}
	btn.Children(func() { ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted) })
	if btn.Clicked() {
		s.openInspection(parent, tracks)
	}
}

func (s *shelfController) inspectionView(c *ui.Context, b *pocketMusicBrowser) {
	p := &s.pocket
	job := p.inspection
	if job == nil {
		return
	}
	var counts [4]int
	var filtered []int
	tracks := job.tracks
	if job.filter != 0 {
		filtered = make([]int, 0, len(tracks))
	}
	classify := func(t pocketTrack) int {
		if t.Path == "" && p.availability != nil {
			p.availability.mu.RLock()
			id, known := p.availability.catalog[t.ID]
			p.availability.mu.RUnlock()
			switch {
			case !known:
				return 3
			case id == pocketNoRecording:
				return 2
			default:
				return 1
			}
		}
		recording, known := p.availability.lookup(t)
		if !known {
			return 3
		}
		if recording.ID == "" {
			return 2
		}
		return 1
	}
	counts[0] = len(tracks)
	for i, t := range tracks {
		k := classify(t)
		counts[k]++
		if k == job.filter {
			filtered = append(filtered, i)
		}
	}
	rows := len(tracks)
	if filtered != nil {
		rows = len(filtered)
	}
	s.musicHeading(c, b, s.tr("音源", "Sources"), func() {
		if job.cancel != nil {
			done := counts[1] + counts[2]
			if job.force {
				done = job.finished
			}
			ui.Text(c, fmt.Sprintf("%d / %d", done, counts[0])).FontSize(12).TextColor(c.Theme().TextMuted)
			if pocketButton(c, s.tr("停止", "Stop"), false).Clicked() {
				job.cancel()
			}
		} else {
			if counts[3] > 0 && pocketButton(c, s.tr("继续检查", "Continue"), false).Clicked() {
				s.runInspection(false)
			}
			if shelfIcon(c, "refresh-outline-regular", s.tr("重新检查全部", "Recheck all"), false).Clicked() {
				s.runInspection(true)
			}
		}
	})
	labels := [...]string{s.tr("全部", "All"), s.tr("可播", "Ready"), s.tr("暂无", "Missing"), s.tr("未确认", "Unknown")}
	ui.Row(c).FillWidth().Height(40).Padding(0, 12).Gap(3).AlignItems(ui.Center).Children(func() {
		for i, label := range labels {
			tab := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(32).Radius(9).Center().Label(label).Cursor(ui.CursorPointer)
			ink := c.Theme().TextMuted
			if i == job.filter {
				tab.Background(c.Theme().Text.Alpha(.09))
				ink = c.Theme().Text
			} else if tab.Hovered() {
				tab.Background(c.Theme().SurfaceHover)
			}
			tab.Children(func() { ui.Text(c, fmt.Sprintf("%s %d", label, counts[i])).FontSize(12).SingleLine().TextColor(ink) })
			if tab.Clicked() {
				job.filter = i
				b.scroll = ui.ListState{}
			}
		}
	})
	if job.failed {
		musicHint(c, s.tr("无法保存检查结果", "Could not save the results"))
	}
	ui.List(c, &b.scroll, rows, func(i int) {
		if filtered != nil {
			i = filtered[i]
		}
		t := tracks[i]
		k := classify(t)
		r := musicRow(c, s.tr("播放 ", "Play ")+t.Title).Disabled(k == 2)
		r.Children(func() {
			source := t.Artist
			if source == "" {
				source = t.Source
			}
			musicCaption(c, t.Title, source)
			caption := labels[k]
			if k == 1 {
				a, _ := p.availability.lookup(t)
				caption = a.Source
				if a.Source == pocketNetease || a.Source == pocketQQ {
					pocketSourceMark(c, a.Source, 13)
				}
			}
			ui.Text(c, caption).TextColor(c.Theme().TextMuted).FontSize(12)
		})
		if r.Clicked() && k != 2 {
			if b.parent != nil {
				s.playPlaylist(b.parent, t)
			} else {
				s.browseMusic(nil)
				s.playTrack(t)
			}
		}
	}).FillWidth().Grow(1).MinHeight(0).Padding(0, 12)
}
