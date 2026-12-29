package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// Browsing has its own cursor. A swipe may change playback only after the
// user explicitly starts this set, while it still owns the active queue.
type dailyFlow struct {
	index                int
	list                 bool
	revision             uint64
	follow               bool
	offset, from, travel float32
	grabbed              bool
	arriving             bool
	settling             time.Time
}

func (p *pocketPlayerState) dailyOnAir() bool {
	b := p.browser
	if b == nil || b.daily == nil || b.daily.discovery.activeKind() == "mix" || b.daily.flow.list || p.loading || !p.playing {
		return false
	}
	i := b.daily.flow.index
	return i < len(b.tracks) && b.tracks[i].ID == p.current.ID
}

func (s *shelfController) resetDailyFlow(b *pocketMusicBrowser) {
	p := &s.pocket
	f := &b.daily.flow
	*f = dailyFlow{list: f.list}
	if p.custom && slices.Equal(p.tracks, b.tracks) {
		if i := p.index(p.current.ID); i >= 0 {
			f.index, f.follow, f.revision = i, true, p.revision
		}
	}
}

func (s *shelfController) playDaily(b *pocketMusicBrowser, t pocketTrack) {
	p := &s.pocket
	if p.browser != b || p.switching {
		return
	}
	i := slices.IndexFunc(b.tracks, func(v pocketTrack) bool { return v.ID == t.ID })
	if i < 0 {
		return
	}
	f := &b.daily.flow
	if i != f.index {
		f.index, f.offset, f.settling = i, 0, time.Time{}
	}
	if !f.follow || p.revision != f.revision {
		p.setQueue(slices.Clone(b.tracks), true)
	}
	f.follow, f.revision = true, p.revision
	s.startDailyTrack(t, pocketAdvance{step: 1})
	s.refresh()
}

func (f *dailyFlow) settle(now time.Time, step, n int, still bool) {
	f.index = (f.index + n + step) % n
	f.grabbed, f.travel = false, 0
	// Changing the logical index must not change the on-screen position.
	// Carry the current displacement into a second swipe mid-transition.
	f.from = max(-1.6, min(1.6, f.offset+float32(step)))
	f.offset, f.settling = f.from, now
	if still || f.offset == 0 {
		f.offset, f.settling = 0, time.Time{}
	}
}

func (f *dailyFlow) sample(c *ui.Context) {
	if f.settling.IsZero() {
		return
	}
	t := float32(c.Now().Sub(f.settling)) / float32(310*time.Millisecond)
	if t >= 1 || c.Preferences().ReduceMotion {
		f.offset, f.settling = 0, time.Time{}
		return
	}
	f.offset = f.from * (1 - pocketReveal.at(t))
	c.AnimationFrame()
}

func (s *shelfController) stepDaily(c *ui.Context, b *pocketMusicBrowser, step int) {
	f, p := &b.daily.flow, &s.pocket
	n := b.dailyCount()
	if n == 0 {
		return
	}
	if n < 2 || p.switching && len(b.tracks) > 0 {
		step = 0
	}
	f.settle(c.Now(), step, n, c.Preferences().ReduceMotion)
	if step != 0 {
		b.cancelDiscoveryDetail()
		if len(b.tracks) > 0 && f.follow && p.revision == f.revision && (p.playing || p.loading) {
			t := b.tracks[f.index]
			if p.loading && p.playing && p.current.ID == t.ID {
				s.cancelDailyLoad()
			} else {
				s.startPocketTrack(t, pocketAdvance{step: step})
			}
		} else {
			f.follow = false
		}
	}
	c.Invalidate()
}

func (s *shelfController) cancelDailyLoad() {
	p := &s.pocket
	if p.switching || !p.loading || p.cancel == nil {
		return
	}
	p.cancel()
	p.cancel, p.loading, p.pendingID = nil, false, ""
	if p.audio != nil && p.path != "" {
		// The old device keeps playing during resolution. Its end timer
		// may have expired while loading, so sample it and re-arm the timer.
		p.playing = false
		s.updateMusic()
	}
	s.refresh()
}

func (s *shelfController) toggleDaily(b *pocketMusicBrowser) {
	p := &s.pocket
	t := b.tracks[b.daily.flow.index]
	if p.switching {
		return
	}
	if p.pendingID == t.ID && p.loading {
		b.daily.flow.follow = false
		s.cancelDailyLoad()
		return
	}
	if p.current.ID == t.ID && p.audio != nil && p.path != "" {
		if !p.playing && (!b.daily.flow.follow || p.revision != b.daily.flow.revision) {
			p.setQueue(slices.Clone(b.tracks), true)
			b.daily.flow.follow, b.daily.flow.revision = true, p.revision
		}
		s.togglePocketMusic()
		return
	}
	s.playDaily(b, t)
}

func (s *shelfController) dailyPlayer(c *ui.Context, b *pocketMusicBrowser) {
	f, p := &b.daily.flow, &s.pocket
	n := b.dailyCount()
	rows := b.daily.discovery.items
	still := c.Preferences().ReduceMotion
	if f.arriving {
		f.arriving = false
		f.offset = .12
		f.settle(c.Now(), 0, n, still)
	}
	f.sample(c)
	if f.follow && p.revision == f.revision && !f.grabbed && !p.loading && p.playing {
		if i := p.index(p.current.ID); i >= 0 && i < n && i != f.index {
			dir := 1
			if i == (f.index+n-1)%n {
				dir = -1
			}
			f.index = (i + n - dir) % n
			f.settle(c.Now(), dir, n, still)
			c.Invalidate()
		}
	}
	if !c.HasOpenDialog() && !c.HasOpenPopover() && !c.FocusTakesText() {
		switch {
		case c.Shortcut(0, ui.KeyLeft):
			s.stepDaily(c, b, -1)
		case c.Shortcut(0, ui.KeyRight):
			s.stepDaily(c, b, 1)
		}
	}
	// One stable hit target owns the gesture even while the artwork moves.
	label := s.tr("切换推荐歌曲", "Browse daily picks")
	if len(rows) > 0 {
		label = s.tr("浏览推荐", "Browse recommendations")
	}
	strip := ui.ButtonBase(c.Key("daily-sleeves")).FillWidth().Grow(1).MinHeight(0).Clip().Label(label).Cursor(ui.CursorGrab)
	w, h := strip.Bounds().W, strip.Bounds().H
	if w < 1 || h < 1 {
		w, h = c.Size()
		h = max(90, h-227)
	}
	edge := min(w*.49, min(184, max(48, h-20)))
	pitch := edge*.88 + 19
	dx, _, held := strip.Dragged()
	vx, _, up := strip.DragEnded()
	switch {
	case strip.PressCanceled():
		if f.grabbed {
			s.stepDaily(c, b, 0)
		}
	case held && n > 1 && (dx != 0 || f.grabbed):
		if !f.grabbed {
			f.from, f.travel, f.grabbed, f.settling = f.offset, 0, true, time.Time{}
		}
		f.travel += dx
		if !still {
			f.offset = max(-1, min(1, f.from+f.travel/pitch))
		}
	case up && f.grabbed:
		step := 0
		if f.travel <= -pitch*.23 || f.travel < -10 && vx < -440 {
			step = 1
		}
		if f.travel >= pitch*.23 || f.travel > 10 && vx > 440 {
			step = -1
		}
		s.stepDaily(c, b, step)
	case strip.Clicked():
		x, _, over := strip.PointerPosition()
		switch {
		case over && n > 1 && x < w/2-edge/2:
			s.stepDaily(c, b, -1)
		case over && n > 1 && x > w/2+edge/2:
			s.stepDaily(c, b, 1)
		default:
			if f.grabbed {
				s.stepDaily(c, b, 0)
			}
			if len(rows) > 0 {
				s.openDiscoveryItem(b, b.daily.discovery.kind, rows[f.index])
			} else {
				s.toggleDaily(b)
			}
		}
	case f.grabbed:
		s.stepDaily(c, b, 0)
	}
	if s.pocket.browser != b || b.dailyCount() == 0 {
		return
	}
	key := ""
	if len(rows) > 0 {
		key = rows[f.index].Cover
	} else {
		key = b.tracks[f.index].ID
	}
	if g := b.art; g != nil && g.cancel != nil && g.fetching != key && key != "" {
		if _, ok := g.images[key]; !ok && (p.album.id != key || p.album.cover == nil) {
			g.stop()
		}
	}
	cover := s.dailySleeve(b, f.index, true)
	var paper int
	if len(rows) > 0 {
		paper = paperIndex(rows[0].Title + rows[0].ID)
	} else {
		paper = paperIndex(b.tracks[0].Title + b.tracks[0].Artist)
	}
	strip.Children(func() {
		for _, d := range []int{0, -1, 1, -2, 2} {
			if n == 1 && d != 0 {
				continue
			}
			pos := float32(d) + f.offset
			distance := float32(math.Abs(float64(pos)))
			if distance*pitch > w*.5+edge*.5 {
				continue
			}
			i := (f.index + d + 2*n) % n
			pic := cover
			if d != 0 {
				pic = s.dailySleeve(b, i, (d == 1 || d == -1) && f.settling.IsZero() && !f.grabbed)
			}
			if pic == nil {
				pic = pocketPaperSleeveAt((paper + 3*i) % len(pocketPaper))
			}
			// A continuous arc, with no discontinuity at the center.
			fall := min(1, distance*distance)
			side := edge * (1 - .23*fall)
			x, y := (w-side)*.5+pitch*pos, (h-side)*.5+fall*4
			image := ui.Image(c.Key(d), pic).Absolute().Left(x).Top(y).Size(side, side).Fit(ui.Cover).Radius(side * .105).PassThrough()
			image.Opacity(1-.4*fall).Border(1, ui.Hex("#ffffff").Alpha(.16))
			if distance < .85 {
				image.Shadow(0, 4, 9, 0, ui.Hex("#060b17").Alpha(.18*(1-fall)))
			}
		}
	})
	t := c.Theme()
	// Move both captions in the same coordinate system as their covers.
	// Advancing the queue index at release must not swap the title in place.
	ui.Box(c).FillWidth().Height(70).Shrink(0).Clip().Children(func() {
		for d := -2; d <= 2; d++ {
			pos := float32(d) + f.offset
			distance := float32(math.Abs(float64(pos)))
			// A centered title can use the full line. As its neighbour
			// arrives their two captions stay beneath their own covers.
			width := min(w-28, 2*pitch-12)
			room := min(width, 2*pitch*(1-distance)-8)
			if room < 24 {
				continue
			}
			title, meta := s.discoveryCaption(b, (f.index+d+2*n)%n)
			alpha := 1 - distance*distance*(3-2*distance)
			scale := float32(1)
			if len(rows) > 0 {
				// Keep two legible captions side by side at the midpoint.
				// Podcast titles can still take two balanced lines at rest.
				width = min(width, pitch*1.35)
				scale = min(1, room/width)
				if scale <= .5 {
					continue
				}
				if scale < .72 {
					alpha *= (scale - .5) / .22
				}
			}
			ui.Box(c.Key(d)).Absolute().Top(0).Left((w-room)*.5 + pos*pitch).Width(room).Height(70).Clip().Opacity(alpha).Children(func() {
				// Slide a fixed text layout through the viewport. Rewrapping
				// long show titles on every single drag frame makes them jump.
				ui.Column(c).Absolute().Top(0).Left((room-width)*.5).Width(width).Height(70).Center().Gap(4).Scale(scale, scale).Children(func() {
					text := appText(c, title).FontSize(20).FontWeight(600).TextAlign(ui.Center).FillWidth().Tooltip(title)
					if len(rows) > 0 {
						text.FontSize(17).Balance().MaxLines(2)
					} else {
						text.SingleLine()
					}
					appText(c, meta).FontSize(14).SingleLine().TextAlign(ui.Center).FillWidth().TextColor(t.TextMuted).Tooltip(meta)
				})
			})
		}
	})
	if len(rows) > 0 {
		s.discoveryTransport(c, b)
		return
	}
	track := b.tracks[f.index]
	s.dailyTransport(c, b, track, p.current.ID == track.ID && p.playing && !p.loading, p.pendingID == track.ID && p.loading)
}

func (s *shelfController) dailyTransport(c *ui.Context, b *pocketMusicBrowser, track pocketTrack, running, pending bool) {
	p := &s.pocket
	ink := c.Theme().Text
	ui.Row(c).FillWidth().Height(72).Shrink(0).Padding(0, 20, 12, 20).AlignItems(ui.Center).Children(func() {
		fav := p.library.Favorites[track.ID]
		heart, label := "like-outline-regular", s.tr("收藏歌曲", "Favorite song")
		if fav {
			heart, label = "like-fill-regular", s.tr("取消收藏歌曲", "Unfavorite song")
		}
		if shelfIcon(c, heart, label, fav).Size(34, 36).Clicked() {
			s.toggleMusicFavorite(track)
		}
		ui.Spacer(c)
		for _, step := range []int{-1, 0, 1} {
			if step == 0 {
				label := s.tr("播放", "Play")
				if pending {
					label = s.tr("取消加载", "Cancel loading")
				} else if running {
					label = s.tr("暂停", "Pause")
				}
				btn := ui.ButtonBase(c.Key("daily-toggle")).Size(48, 48).Center().Radius(24).Background(ink).Label(label).Tooltip(label).Disabled(p.switching).Cursor(ui.CursorPointer)
				if btn.Pressed() && !c.Preferences().ReduceMotion {
					btn.Scale(.95, .95)
				}
				btn.Children(func() {
					if pending {
						ui.Box(c).Size(12, 12).Radius(3).Background(c.Theme().Surface)
					} else {
						pocketPlaySymbol(c, running, c.Theme().Surface).Scale(1.14, 1.14)
					}
				})
				if btn.Clicked() {
					s.toggleDaily(b)
				}
				continue
			}
			title := s.tr("上一首", "Previous track")
			if step > 0 {
				title = s.tr("下一首", "Next track")
			}
			btn := ui.ButtonBase(c.Key(step)).Size(48, 44).Center().Label(title).Tooltip(title).Cursor(ui.CursorPointer).Disabled(len(b.tracks) < 2 || p.switching)
			btn.Children(func() {
				color := ink
				if btn.Hovered() {
					color = c.Theme().Accent
				}
				pocketPlaySymbol(c, false, color).Scale(.88*float32(step), .88)
				bar := ui.Box(c).Absolute().Top(15).Size(2.4, 14).Radius(1).Background(color)
				if step < 0 {
					bar.Left(15)
				} else {
					bar.Right(15)
				}
			})
			if btn.Clicked() {
				s.stepDaily(c, b, step)
			}
		}
		ui.Spacer(c)
		list := shelfIcon(c, "flat-list-outline-regular", s.tr("推荐列表", "Track list"), false).Size(34, 36)
		list.Description(fmt.Sprintf("%d / %d", b.daily.flow.index+1, len(b.tracks)))
		if list.Clicked() {
			b.daily.flow.list = true
			b.scroll = ui.ListState{}
			c.Invalidate()
		}
	})
}
