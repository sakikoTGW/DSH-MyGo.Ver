package app

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	pocketMiniWidth     = 338
	pocketMiniHeight    = 68
	pocketDeckHeight    = 430
	pocketMorphDuration = 275 * time.Millisecond
)

type pocketFace uint8

const (
	faceTools pocketFace = iota
	facePlayer
	faceQueue
	faceDeck
)

type pocketForm struct {
	face          pocketFace
	width, height int
	dock          bool
}
type pocketShape struct {
	before, after  pocketForm
	radius, height float32
}

func (s *shelfController) pocketForm() pocketForm {
	face := faceTools
	if s.pocket.deck {
		face = faceDeck
	} else if s.pocket.mini {
		face = facePlayer
	} else if s.pocket.page == "music" {
		face = faceQueue
	}
	return pocketForm{face, s.pocketWidth(), s.pocketHeight(), s.compact}
}

func (s *shelfController) changePocketFace(face pocketFace) {
	s.morphPocketTo(face, nil)
}

func (s *shelfController) morphPocketTo(face pocketFace, b *pocketMusicBrowser) {
	p := &s.pocket
	before := s.pocketForm()
	if before.face == face || (face == facePlayer || face == faceDeck) && p.path == "" {
		return
	}
	if face == faceTools {
		s.selectPocketPage("home")
	} else {
		s.selectPocketPage("music")
		p.browser = b
		p.mini = face == facePlayer
		p.deck = face == faceDeck
		if p.deck || p.mini {
			s.loadPocketAlbum()
		}
	}
	if s.pocketVisible() {
		p.motion.shape = pocketShape{before: before, after: s.pocketForm()}
		p.motion.start("morph")
	}
	s.later(s.fitPocket)
	s.refresh()
}

// Width leads height on opening. Closing reverses that order, collecting
// the queue into the player before the ends contract. The curve changes
// the actual glass contour. Text and symbols keep their native size.
func (m pocketShape) at(t float32) (width, height, radius float32) {
	x := pocketReveal.at(t * 1.15)
	y := pocketReveal.at((t - .055) / .945)
	if m.after.height < m.before.height {
		x, y = y, x
	}
	w0, h0 := float32(m.before.width), float32(m.before.height)
	width = w0 + float32(m.after.width-m.before.width)*x
	height = h0 + float32(m.after.height-m.before.height)*y
	radii := [...]float32{pocketBarRadius, pocketPlayerRadius, pocketPanelRadius, pocketPlayerRadius}
	r0, r1 := radii[m.before.face], radii[m.after.face]
	radius = min(height*.5, r0+(r1-r0)*y+float32(math.Sin(float64(x)*math.Pi))*9)
	return
}

func (s *shelfController) drawPocketShape(c *ui.Context) {
	p := &s.pocket
	m := &p.motion
	if m.startAt.IsZero() {
		m.startAt = c.Now()
	}
	t := float32(c.Now().Sub(m.startAt)) / float32(pocketMorphDuration)
	if c.Preferences().ReduceMotion {
		t = 1
	}
	shape := m.shape
	width, height, radius := shape.at(t)
	m.shape.radius, m.shape.height = radius, height
	// One native surface reserves the larger bounds for this transition.
	// Keep the attached corner, or the floating window's anchor, fixed.
	panel := ui.Column(c).Absolute().Width(width).Height(height).IgnoreInput(true).Clip()
	if p.alignRight {
		panel.Right(0)
	} else {
		panel.Left(0)
	}
	if !p.barTop {
		panel.Bottom(0)
	} else {
		panel.Top(0)
	}
	panel.Children(func() {
		s.pocketFrame(c).Children(func() {
			draw := func(form pocketForm, alpha, offset float32) {
				if alpha <= 0 {
					return
				}
				content := ui.Column(c).Key(int(form.face)).Absolute().Width(float32(form.width)).Height(float32(form.height)).Opacity(alpha).Translate(0, offset)
				if form.face == facePlayer {
					content.Width(min(width, pocketMiniWidth)).Height(min(height, pocketMiniHeight))
				}
				if p.alignRight {
					content.Right(0)
				} else {
					content.Left(0)
				}
				if !p.barTop {
					content.Bottom(0)
				} else {
					content.Top(0)
				}
				content.Children(func() {
					switch form.face {
					case facePlayer:
						s.pocketMiniPlayer(c)
					case faceTools:
						s.pocketBarFace(c, false, form.dock)
					case faceDeck:
						s.pocketDeck(c)
					case faceQueue:
						s.pocketPlayer(c)
					}
				})
			}
			out := unitPocket(t / .28)
			in := unitPocket((t - .22) / .42)
			draw(shape.before, 1-out, -3*out)
			draw(shape.after, in, 3*(1-in))
			if m.opensJacket() && p.album.cover != nil {
				s.pocketMovingJacket(c, width, height, t)
			}
			if m.flowsToPlayer() {
				s.pocketSignal(c, width, height, t)
			}
		})
	})
	if t >= 1 {
		m.kind = ""
		s.finishPocketMotion("morph")
	} else {
		c.AnimationFrame()
	}
}

func (m *pocketMotion) flowsToPlayer() bool {
	a, b := m.shape.before.face, m.shape.after.face
	return m.kind == "morph" && (a == faceTools && b == facePlayer || a == facePlayer && b == faceTools)
}

// The music glyph spreads into the progress waveform as a single object.
// The other controls recede first, keeping the moving signal unobscured.
func (s *shelfController) pocketSignal(c *ui.Context, width, height, t float32) {
	p := &s.pocket
	shape := p.motion.shape
	tools := shape.before
	opening := tools.face == faceTools
	if !opening {
		tools = shape.after
	}
	order := p.layout.Apps
	if tools.dock {
		order = s.pocketLayoutVisible().Dock
	}
	i := slices.Index(order, "music")
	if i < 0 {
		i = len(order) / 2
	}
	x := pocketGripWidth + (float32(i)+.5)*pocketShortcutWidth(len(order))
	y := float32(shelfBarHeight) / 2
	if p.alignRight {
		x += width - float32(tools.width)
	}
	if !p.barTop {
		y += height - shelfBarHeight
	}
	k := unitPocket(t / .64)
	if !opening {
		k = 1 - k
	}
	ink, accent, muted := c.Theme().Text, c.Theme().Accent, c.Theme().TextMuted.Alpha(.48)
	ratio := float32(p.position) / float32(max(1, p.duration))
	ui.Box(c).Absolute().Fill().PassThrough().Draw(func(paint *ui.Painter, box ui.Rect) {
		heights := [...]float32{7, 14, 19, 12, 6}
		start, end := float32(44), float32(113)
		if p.album.cover != nil {
			start += 10
			end += 33
		}
		pitch := (width - start - end) / float32(len(p.peaks))
		for j, a := range p.peaks {
			f := float32(j) / float32(len(p.peaks))
			slot := int(f * 5)
			h := heights[slot]
			h += (3 + 15*a - h) * k
			from := x + float32(slot-2)*4 - 1
			left := from + (start+float32(j)*pitch-from)*k
			mid := y + (height*.5+12.5-y)*k
			to := muted
			if f < ratio {
				to = accent
			}
			paint.Fill(ui.Rect{X: box.X + left, Y: box.Y + mid - h*.5, W: 2 + (pitch-3.25)*k, H: h}, ink.Mix(to, k), 1)
		}
	})
}

// Use uncached ui.Text for the player. Per-label bitmap caches outlive
// progress and lyric changes and allocate new surfaces during a morph.
// Song title expands the portable player. The left glyph returns to the
// launcher without releasing the device or interrupting a track.
func (s *shelfController) pocketMiniPlayer(c *ui.Context) {
	p := &s.pocket
	secondary := c.Theme().Text
	if !c.Preferences().HighContrast {
		secondary = secondary.Mix(c.Theme().TextMuted, .53)
	}
	// The centered 47px title and waveform leave uninterrupted drag margins
	// above and below the controls, including the cover and transport.
	row := ui.Row(c).Fill().AlignItems(ui.Center).Gap(5).Padding(0, 12, 0, 8)
	pocketWindowHandle(row)
	row.ContextMenu(s.pocketMenu)
	row.Children(func() {
		if p.album.cover != nil {
			tip := s.tr("展开随身听", "Expand player")
			art := ui.ButtonBase(c).Size(38, 38).Radius(10).Center().Label(s.tr("专辑封面", "Album cover")).Tooltip(tip).Cursor(ui.CursorGrab).DragWindow()
			if p.motion.opensJacket() {
				art.Opacity(0)
			}
			art.Children(func() {
				ui.Image(c, p.album.cover).Size(38, 38).Fit(ui.Cover).Radius(10).Border(1, c.Theme().Text.Alpha(.18))
			})
			if art.Clicked() {
				s.changePocketFace(faceDeck)
			}
		} else if shelfIcon(c, "layers-outline-regular", s.tr("返回 Pocket", "Back to Pocket"), false).Clicked() {
			s.changePocketFace(faceTools)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			title := p.current.Title
			hint := s.tr("展开随身听", "Expand player")
			b := ui.ButtonBase(c).FillWidth().Height(24).Row().AlignItems(ui.Center).Gap(6).Cursor(ui.CursorGrab).Label(hint).Tooltip(hint).DragWindow()
			b.Children(func() {
				label := ui.Text(c, title).SingleLine().Grow(1).MinWidth(0).FontSize(14).FontWeight(600)
				if b.Hovered() {
					label.TextColor(c.Theme().Accent)
				}
				ui.Text(c, pocketTime(p.position)).FontSize(11).TextColor(secondary)
			})
			if b.Clicked() {
				s.changePocketFace(faceDeck)
			}
			ui.Row(c).FillWidth().Height(22).AlignItems(ui.Center).Children(func() {
				if !p.motion.flowsToPlayer() {
					s.pocketWaveform(c)
				}
			})
		})
		s.pocketTransport(c, facePlayer)
		if p.album.cover != nil {
			back := shelfIcon(c, "chevron-down-outline-regular", s.tr("返回 Pocket", "Back to Pocket"), false).DragWindow()
			if !back.Hovered() {
				back.TextColor(secondary)
			}
			if back.Clicked() {
				s.changePocketFace(faceTools)
			}
		}
	})
}

func (s *shelfController) pocketTransport(c *ui.Context, face pocketFace) {
	ink := c.Theme().Text
	p := &s.pocket
	gap, size := float32(1), float32(37)
	if face == faceDeck {
		gap, size = 19, 52
	}
	ui.Row(c).AlignItems(ui.Center).Gap(gap).Children(func() {
		for _, step := range []int{-1, 0, 1} {
			if step == 0 {
				title := s.tr("播放", "Play")
				if p.playing {
					title = s.tr("暂停", "Pause")
				} else if face == faceQueue && p.resumePosition(p.current) > 0 {
					title = s.tr("继续播放", "Resume")
				}
				b := ui.ButtonBase(c).Size(size, size).Center().Radius(size / 2).Label(title).Tooltip(title).Cursor(ui.CursorPointer).Disabled(p.switching || (p.loading || len(p.tracks) == 0) && p.path == "")
				if face == facePlayer {
					b.DragWindow()
				}
				if pocketGlassEnabled(c) {
					pocketGlassLens(c, b, true)
				} else {
					b.LinearGradient(ui.LinearGradient{Angle: 145, From: ink.Alpha(.23), To: ink.Alpha(.07)}).Border(1, ink.Alpha(.24))
					if b.Hovered() {
						b.BorderColor(ink.Alpha(.65))
					}
					if b.Pressed() && !c.Preferences().ReduceMotion {
						b.Scale(.94, .94)
					}
				}
				b.Children(func() { pocketPlaySymbol(c, p.playing, ink) })
				if b.Clicked() {
					s.togglePocketMusic()
				}
				continue
			}
			title := s.tr("上一首", "Previous track")
			if step > 0 {
				title = s.tr("下一首", "Next track")
			}
			disabled := len(p.tracks) < 2 || p.switching
			if step < 0 && p.mode == pocketShuffle {
				_, ok := p.previous(nil)
				disabled = disabled || !ok
			}
			b := ui.ButtonBase(c).Size(28, 32).Center().Radius(14).Label(title).Tooltip(title).Cursor(ui.CursorPointer).Disabled(disabled)
			if face == facePlayer {
				b.DragWindow()
			}
			if b.Hovered() {
				b.Background(ink.Alpha(.13))
			}
			b.Children(func() {
				icon := pocketPlaySymbol(c, false, ink)
				if step < 0 {
					icon.Scale(-.77, .77)
				} else {
					icon.Scale(.77, .77)
				}
				line := ui.Box(c).Absolute().Top(10).Size(2, 12).Radius(1).Background(ink)
				if step < 0 {
					line.Left(7)
				} else {
					line.Right(7)
				}
			})
			if b.Clicked() {
				s.stepMusic(step, false)
			}
		}
	})
}
func pocketPlaySymbol(c *ui.Context, pause bool, ink ui.Color) ui.Element {
	icon := ui.Box(c).Size(18, 18)
	path := ui.Local(icon, "mark", func() ui.Path { return ui.Path{} })
	return icon.Draw(func(p *ui.Painter, r ui.Rect) {
		if pause {
			for _, dx := range []float32{4, 10.5} {
				p.Fill(ui.Rect{X: r.X + dx, Y: r.Y + 2, W: 3.5, H: 14}, ink, 1.5)
			}
			return
		}
		path.Reset()
		x, y := r.X+4, r.Y+2
		path.MoveTo(x, y+1.3).QuadTo(x, y-.6, x+1.8, y+.3).LineTo(x+11.4, y+5.9).
			QuadTo(x+13.2, y+7, x+11.4, y+8.1).LineTo(x+1.8, y+13.7).QuadTo(x, y+14.6, x, y+12.7).Close()
		p.FillPath(path, ink)
	})
}
