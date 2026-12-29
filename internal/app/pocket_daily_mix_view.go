package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

func (s *shelfController) mixLabels(e dailyMixEntry, source string) (kind, action string) {
	switch e.kind {
	case "playlist":
		kind, action = s.tr("歌单", "Playlist"), s.tr("查看歌单", "View playlist")
	case "album":
		kind, action = s.tr("专辑", "Album"), s.tr("查看专辑", "View album")
	case "podcast":
		kind, action = s.tr("播客", "Podcast"), s.programAction(e.item)
	case "radio":
		kind, action = s.tr("电台", "Radio"), s.tr("查看节目", "Episodes")
		if source == pocketQQ {
			action = s.tr("查看曲目", "Tracks")
		}
	default:
		kind, action = s.tr("单曲", "Song"), s.tr("播放", "Play")
		if p := &s.pocket; p.loading && p.pendingID == e.track.ID {
			action = s.tr("取消加载", "Cancel loading")
		} else if p.playing && p.current.ID == e.track.ID {
			action = s.tr("暂停", "Pause")
		}
	}
	if n := e.item.Count; n > 0 {
		unit := s.tr(" · %d 首", " · %d tracks")
		if e.kind == "radio" {
			unit = s.tr(" · %d 期", " · %d episodes")
		}
		kind += fmt.Sprintf(unit, n)
	}
	return kind, action
}

func (s *shelfController) dailyMixView(c *ui.Context, b *pocketMusicBrowser) {
	d := &b.daily.discovery
	if d.mix == nil {
		d.mix = newPocketDailyMix(b.daily.source, b.tracks, nil)
	}
	m := d.mix
	s.fillDailyMix(c, b, m)
	if d.mix != m || s.pocket.browser != b {
		return
	}
	f := &m.flow
	strip := ui.Box(c.Key("daily-current")).FillWidth().Grow(1).MinHeight(0).Clip()
	w, h := strip.Bounds().W, strip.Bounds().H
	if w < 1 || h < 1 {
		w, h = c.Size()
		h = max(220, h-96)
	}
	size := min(float32(112), max(float32(58), h*.5-61))
	pitch := float64(size + 25)
	limit := float64(max(0, (len(m.rows)-1)/2-1))
	if m.exhausted && len(m.rows) > 0 {
		limit += 1.5
	}
	still := c.Preferences().ReduceMotion || c.Preferences().HighContrast
	visible := s.window == nil || s.pocketVisible()
	stopped := !visible || s.pocket.motion.kind != "" || c.HasOpenDialog() || c.HasOpenPopover() || b.cancel != nil
	px, py, over := strip.PointerPosition()
	if !over {
		if f.hovering {
			f.resume = c.Now().Add(380 * time.Millisecond)
		}
		f.hovering = false
	} else if f.hasPoint && (px != f.px || py != f.py) {
		f.hovering = true
	}
	f.px, f.py, f.hasPoint = px, py, true
	if stopped {
		f.rest()
	} else {
		if !c.FocusTakesText() {
			step := 0.
			if c.Shortcut(0, ui.KeyRight) {
				step = 1
			}
			if c.Shortcut(0, ui.KeyLeft) {
				step = -1
			}
			if step != 0 {
				if still {
					f.move(step, limit)
				} else {
					f.velocity = step * 6
				}
				f.resume = c.Now().Add(time.Second)
			}
		}
		if f.glide(c.Now(), limit, !still) {
			if f.velocity != 0 || f.wake != 0 || f.lift > 0 && f.lift < 1 {
				c.AnimationFrame()
			} else {
				c.After(time.Second / 30)
			}
		} else if !still && !f.paused && !f.hovering && !f.grabbed && f.position < limit && c.Now().Before(f.resume) {
			c.After(f.resume.Sub(c.Now()))
		}
	}
	strip.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll && ev.Mods&ui.Ctrl == 0 {
			b.cancelDiscoveryDetail()
			if f.velocity == 0 {
				f.lower = ev.Y > h/2
			}
		}
		return f.scroll(ev, pitch, limit, still)
	})
	strip.Children(func() {
		bg := ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Right(0).Cursor(ui.CursorGrab)
		if !f.grabbed && bg.Pressed() {
			f.lower = py > h*.5
		}
		f.drag(c, bg, "", pitch, limit)
		pos := f.position
		tide := .175 * math.Sin(f.course*2.1)
		m.visibleSong = ""
		first := max(0, (int(pos)-2)*2)
		last := min(len(m.rows), (int(pos)+6)*2)
		heldVisible := false
		for i := first; i < last; i++ {
			e := m.rows[i]
			// Offset the two paths. Each cover travels a shallow curve,
			// with no single point every item has to stop at.
			lower := i%2 == 1
			phase := float64(i/2) + float64(m.base)
			origin := float64(w) * .5
			dx, dy, edge := .68+tide, float64(h)*.25, float64(size)
			if lower {
				dx, dy, edge = .25-tide, float64(h)*.75, edge-8
			}
			if f.lower != lower {
				dx -= f.wake
			}
			wave := f.course*2.45 - phase*1.18 + float64(i%2)*1.25
			x := origin + (pos-float64(i/2)+dx)*pitch + 6*math.Sin(wave)
			y := dy + 6*math.Sin(wave+.6) + 2*math.Sin(.017*x) - 2
			if (x < -.58*pitch || x > float64(w)+.58*pitch) && f.dragKey != e.key() {
				continue
			}
			inset := min(x, float64(w)-x)
			if inset > edge*.28 {
				m.viewed[e.key()] = e.title()
			}
			alpha := float32(max(0, min(1, (inset-edge*.15)/(.42*edge))))
			paper := ((m.base*2+i)*3 + paperIndex(b.daily.source)) % len(pocketPaper)
			tile := dailyMixTile{x: float32(x), y: float32(y), edge: float32(edge), alpha: alpha, paper: paper, lower: lower}
			if !still {
				tile.pose(f, wave, inset)
			}
			if !stopped && !still && !f.paused && inset > -edge*.35 && e.track.ID != "" && e.track.ID == s.pocket.current.ID {
				m.visibleSong = e.track.ID
			}
			s.mixCover(c, b, m, e, tile, pitch, limit)
			if e.key() == f.dragKey {
				heldVisible = true
			}
		}
		// Retain the original hit target for a long drag across the
		// window edge, even when it is outside the normal render range.
		if f.grabbed && f.dragKey != "" && !heldVisible {
			hit := ui.ButtonBase(c.Key(f.dragKey)).Absolute().Top(-h).Left(-w).Size(w, h)
			f.drag(c, hit, f.dragKey, pitch, limit)
		}
		if m.exhausted && pos >= limit-.15 || len(m.rows) == 0 {
			x := float32(4)
			if len(m.rows) == 0 {
				x = (w - 112) / 2
			}
			ui.Column(c).Absolute().Top(h*.5-28).Left(x).Size(112, 56).Center().Children(func() {
				if !m.exhausted {
					appText(c, s.tr("正在加载…", "Loading…")).FontSize(13).TextColor(c.Theme().TextMuted)
				} else if slices.ContainsFunc(m.lanes, func(l dailyMixLane) bool { return l.failed }) {
					if pocketButton(c, s.tr("重新加载", "Retry"), false).Clicked() {
						for j := range m.lanes {
							m.lanes[j].failed = false
						}
						m.exhausted = false
						c.Invalidate()
					}
				} else if pocketButton(c, s.tr("刷新推荐", "Refresh"), false).Clicked() {
					s.refreshDiscovery(b, true)
				}
			})
		}
	})
}

type dailyMixTile struct {
	x, y, edge, alpha                float32
	paper                            int
	lower                            bool
	angle, zoom, raise, nudge, focus float32
}

func (s *shelfController) mixCover(c *ui.Context, b *pocketMusicBrowser, m *pocketDailyMix, e dailyMixEntry, tile dailyMixTile, pitch, limit float64) {
	x, y, edge := tile.x, tile.y, tile.edge
	p := &s.pocket
	song := e.kind == "song"
	title := e.title()
	kind, action := s.mixLabels(e, b.daily.source)
	by := e.item.Byline
	playing, pending := song && p.playing && p.current.ID == e.track.ID, song && p.loading && p.pendingID == e.track.ID
	if song {
		by = e.track.Artist
		if pending {
			kind = s.tr("正在准备播放…", "Loading…")
		} else if !playing && p.missing(e.track) {
			kind = s.tr("暂无音源", "Unavailable")
		}
	} else if e.kind == "podcast" {
		id := e.item.programID()
		playing, pending = id != "" && p.playing && p.current.ID == id, id != "" && p.loading && p.pendingID == id
		if pending {
			kind = s.tr("正在准备播放…", "Loading…")
		} else if id == "" {
			kind += " · " + action
		}
	}
	width := float32(pitch) - 8
	key := e.key()
	btn := ui.ButtonBase(c.Key(key)).Column().Absolute().Left(x-width/2).Top(y-edge/2-19).Size(width, edge+42).AlignItems(ui.Center).Label(action + " " + title).Cursor(ui.CursorGrab)
	tip := title
	if by != "" {
		tip += " · " + by
	}
	btn.Tooltip(tip)
	f := &m.flow
	if !f.grabbed && btn.Pressed() {
		f.lower = tile.lower
	}
	clicked := f.drag(c, btn, key, pitch, limit)
	hover := btn.Hovered() && !f.grabbed && f.hovering
	img := s.sleeveImage(b, e.item.Cover, e.track)
	var tint ui.Color
	if img == nil {
		img = pocketPaperSleeveAt(tile.paper)
		tint = pocketPaper[tile.paper].tint
	} else if img == p.album.cover {
		tint = p.album.tint
	} else if b.art != nil {
		tint = b.art.tints[firstNonempty(e.item.Cover, e.track.ID)]
	}
	if tint.A == 0 {
		tint = c.Theme().Accent
	}
	btn.Children(func() {
		artKind := e.kind
		if artKind == "podcast" && e.item.AudioID == "" {
			artKind = "radio"
		}
		tile.jacket(c, &p.pocketPlayerState, img, tint, artKind, playing, pending, btn.Pressed() && f.travel < 5)
		ui.Column(c).FillWidth().Padding(6, 0, 0, 0).AlignItems(ui.Center).Gap(1).PassThrough().Opacity(tile.alpha).Children(func() {
			name := appText(c, title).FillWidth().SingleLine().FontSize(14).FontWeight(600).TextAlign(ui.Center)
			if playing {
				name.TextColor(shelfAccent(c))
			}
			appText(c, kind).FillWidth().SingleLine().FontSize(12).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
		})
	})
	if clicked {
		if song {
			s.toggleMixTrack(b, e.track)
		} else {
			s.openDiscoveryItem(b, e.kind, e.item)
		}
		return
	}
	link := e.item.link(b.daily.source, e.kind)
	if !song && link == "" {
		return
	}
	saved := p.library.Favorites[e.track.ID]
	label := s.tr("收藏歌曲", "Favorite song")
	if !song {
		saved = m.saved(s.book.Items, link)
		label = s.tr("收藏到 Pocket", "Save to Pocket")
	}
	icon := "like-outline-regular"
	if saved {
		icon = "like-fill-regular"
		label = s.tr("取消收藏歌曲", "Unfavorite song")
		if !song {
			label = s.tr("已收藏到 Pocket", "Saved to Pocket")
		}
	}
	// Keep the hover action present while the pointer is over it.
	if hover || saved || (f.hovering && f.px > x-edge/2 && f.px < x+edge/2 && f.py > y-edge/2-19 && f.py < y+edge/2-19) {
		save := shelfIcon(c.Key(key+"-save"), icon, label+" "+title, saved).Absolute().Top(y-edge/2-14).Left(x+edge/2-33).Size(28, 28).Radius(14).Background(c.Theme().Surface).Disabled(saved && !song)
		if save.Clicked() {
			if song {
				s.toggleMusicFavorite(e.track)
			} else {
				s.saveDiscovery(b, e.kind, e.item)
			}
		}
	}
}
