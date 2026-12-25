package app

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (s *shelfController) pocketLyricsButton(c *ui.Context) {
	label := s.tr("桌面歌词", "Desktop lyrics")
	mode := s.pocket.desktopLyrics
	b := ui.ButtonBase(c).Size(32, 30).Radius(8).Center().Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	ink := c.Theme().Text
	b.Tooltip(s.lyricModeName(mode) + "  →  " + s.lyricModeName((mode+1)%3) + s.tr(" · 右键调整", " · Right-click to adjust"))
	if mode != pocketLyricsOff {
		b.Background(ink.Alpha(.13))
	} else if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	} else {
		ink = ink.Alpha(.8)
	}
	b.Children(func() {
		icon := ui.Box(c).Size(20, 20)
		page := ui.Local(icon, "lyric symbol", func() ui.Path { return ui.Path{} })
		icon.Draw(func(g *ui.Painter, r ui.Rect) {
			x, y := r.X+10, r.Y+10
			page.Reset()
			switch mode {
			case pocketLyricsOff:
				page.MoveTo(x-8, y-8).LineTo(x+8, y+8)
				page.MoveTo(x-8, y-4).LineTo(x-7, y-4).MoveTo(x-2, y-4).LineTo(x+8, y-4)
				page.MoveTo(x-8, y).LineTo(x-4, y).MoveTo(x+3, y).LineTo(x+8, y)
				page.MoveTo(x-8, y+4).LineTo(x+1, y+4)
			case pocketLyricsScroll:
				page.MoveTo(x-5, y-5).LineTo(x+5, y-5).MoveTo(x-5, y+5).LineTo(x+5, y+5)
				g.Line(x-8, y, x+8, y, 2.6, ink)
			case pocketLyricsStage:
				for _, d := range []float32{-1, 1} {
					page.MoveTo(x, y-4).QuadTo(x+3*d, y-7, x+8*d, y-6).LineTo(x+8*d, y+5).QuadTo(x+3*d, y+4, x, y+7)
					page.MoveTo(x+2.5*d, y-.7).LineTo(x+5.5*d, y-1.6)
				}
				page.MoveTo(x, y-4).LineTo(x, y+7)
			}
			g.StrokePath(page, 1.4, ink)
		})
	})
	if b.RightClicked() {
		s.openLyricControls()
	} else if b.Clicked() {
		s.toggleDesktopLyrics()
	}
}

func (s *shelfController) toggleDesktopLyrics() {
	p := &s.pocket
	if s.closed || p.path == "" {
		return
	}
	p.desktopLyrics = (p.desktopLyrics + 1) % 3
	p.rememberMusic()
	if p.desktopLyrics != pocketLyricsOff {
		s.loadPocketAlbum()
	}
	// Creating or retiring a native surface must happen outside the build.
	s.later(s.syncDesktopLyrics)
	s.refresh()
}

func (p *pocketPlayerState) destroyLyrics() {
	p.stopLyricTimer()
	p.lyricArea = mygo.Rectangle{}
	p.lyricDrawnMS = 0
	p.lyricScene = pocketLyricScene{}
	if w := p.lyricWindow; w != nil {
		p.lyricWindow = nil
		if !w.IsDestroyed() {
			w.Destroy()
		}
	}
}

func (p *pocketPlayerState) stopLyricTimer() {
	if p.lyricTimer != nil {
		p.lyricTimer.Stop()
		p.lyricTimer = nil
	}
}

func (s *shelfController) refreshDesktopLyrics() {
	if s.pocket.desktopLyrics != pocketLyricsOff || s.pocket.lyricWindow != nil {
		s.later(s.syncDesktopLyrics)
	}
}

func pocketLyricBounds(area mygo.Rectangle) mygo.Rectangle {
	w := min(800, max(1, area.Width-32))
	h := min(132, max(1, area.Height))
	return clampPocket(mygo.Rectangle{X: area.X + (area.Width-w)/2, Y: area.Y + area.Height - h - min(86, area.Height/14), Width: w, Height: h}, area)
}

func (s *shelfController) lyricOptions(r mygo.Rectangle) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title: "MyGo Pocket Lyrics", X: r.X, Y: r.Y, Width: r.Width, Height: r.Height,
		Frameless: true, Hidden: true, Transparent: true, DisableShadow: true, Panel: true,
		SkipTaskbar: true, AlwaysOnTop: true, DisableResize: true, DisableClose: true,
		IgnoreMouseEvents: true, Content: ui.View(s.desktopLyricView).DeferGPU(),
	}
}

// The lyrics have no owner. Hiding Pocket or minimizing the DSH window
// must neither hide this panel nor give it focus. Only its pixels are visible.
func (s *shelfController) syncDesktopLyrics() {
	p := &s.pocket
	p.stopLyricTimer()
	if p.desktopLyrics == pocketLyricsOff || s.closed || p.path == "" || s.window == nil {
		p.destroyLyrics()
		return
	}
	w := p.lyricWindow
	scene, ms, wake := p.currentLyricScene()
	p.lyricMS, p.lyricSampledAt = ms, time.Now()
	if wake > ms {
		var timer *time.Timer
		timer = time.AfterFunc(time.Duration(max(10, wake-ms))*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				if p.lyricTimer == timer {
					s.syncDesktopLyrics()
				}
			})
		})
		p.lyricTimer = timer
	}
	// Remove the native surface itself during rests. Transparent content
	// alone still leaves a compositor rectangle on some Windows drivers.
	if scene.n == 0 {
		p.lyricDrawnMS = 0
		p.lyricScene = pocketLyricScene{}
		if w != nil && !w.IsDestroyed() && w.IsVisible() {
			w.Hide()
		}
		return
	}
	if w == nil {
		area := mygo.Screen.DisplayMatching(s.window.Bounds()).WorkArea
		if !s.pocketVisible() {
			area = mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		}
		p.lyricArea = area
	}
	scene.place(p.lyricArea, p.lyricStill, p.lyricScene)
	p.lyricScene = scene
	if w == nil {
		w = mygo.NewWindow(s.lyricOptions(scene.bounds))
		p.lyricWindow = w
		setPocketFrame(w)
		off := mygo.Screen.OnDisplaysChanged(func() {
			if p.lyricWindow == w && !w.IsDestroyed() {
				p.lyricArea = mygo.Screen.DisplayMatching(w.Bounds()).WorkArea
				s.refreshDesktopLyrics()
			}
		})
		w.OnClosed(func() {
			off()
			if p.lyricWindow == w {
				p.stopLyricTimer()
				p.lyricWindow = nil
				p.desktopLyrics = pocketLyricsOff
				s.refresh()
			}
		})
	}
	r := scene.bounds
	if w.Bounds() != r {
		w.SetBounds(r)
	}
	w.Invalidate()
	if !w.IsVisible() {
		w.ShowInactive()
	}
}

// A timer based on the output clock also wakes the hidden window at the
// next sung phrase. Do not depend on a hidden view receiving frames.
func (p *pocketPlayerState) currentLyricScene() (scene pocketLyricScene, ms, wake int) {
	if p.desktopLyrics == pocketLyricsOff || !p.playing || p.album.id != p.current.ID || len(p.album.lines) == 0 {
		return
	}
	if p.switching {
		return
	}
	ms = p.position
	if p.audio != nil {
		playing, now, _ := p.audio.Status()
		if !playing {
			return
		}
		ms = now
	}
	ms += p.lyricStyle().Offset
	if p.audio != nil {
		ms = p.steadyLyricTime(ms)
	}
	scene, wake = p.lyricsAt(ms)
	return
}

// Frames interpolate between output samples. A slightly late WinMM position
// at a timer boundary must not make a fading letter light up a second time.
func (p *pocketPlayerState) steadyLyricTime(ms int) int {
	behind := p.lyricDrawnMS - ms
	if behind > 0 && behind <= 80 && p.desktopLyrics == pocketLyricsStage && p.lyricScene.n > 0 &&
		p.lyricScene.verses[0].style.Offset == p.lyricStyle().Offset {
		return p.lyricDrawnMS
	}
	return ms
}

func (p *pocketPlayerState) currentVerse() (pocketVerse, int, int, bool) {
	scene, ms, wake := p.currentLyricScene()
	return scene.verses[0], ms, wake, scene.n > 0
}

func (p *pocketPlayerState) verseAtPosition(ms int) (pocketVerse, int, int, bool) {
	scene, wake := p.lyricsAt(ms)
	return scene.verses[0], ms, wake, scene.n > 0
}

func (s *shelfController) desktopLyricView(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	p := &s.pocket
	still := c.Preferences().ReduceMotion || c.Preferences().HighContrast
	if still != p.lyricStill {
		p.lyricStill = still
		s.refreshDesktopLyrics()
	}
	panel := ui.Box(c).Fill().Center().PassThrough().Clip()
	panel.Children(func() {
		if s.closed {
			return
		}
		// Drive animation from the last output-clock sample. Never block the UI
		// on a WinMM round trip per moving glyph or frame.
		ms := p.position + p.lyricStyle().Offset
		if !p.lyricSampledAt.IsZero() && p.playing {
			ms = p.lyricMS + max(0, int(c.Now().Sub(p.lyricSampledAt)/time.Millisecond))
		}
		scene := p.lyricScene
		if p.lyricWindow == nil {
			// Standalone previews have no native window or output timer.
			scene, _ = p.lyricsAt(ms)
			w, h := c.Size()
			scene.place(mygo.Rectangle{Width: int(w), Height: int(h)}, still, pocketLyricScene{})
		}
		if scene.n == 0 || !p.playing || p.switching || p.current.ID != p.album.id || p.desktopLyrics == pocketLyricsOff {
			return
		}
		if p.audio != nil {
			p.lyricDrawnMS = ms
		}
		editor := s.lyricInputRect(c, panel, scene.verses[0].line)
		p.paintLyricScene(c, scene, ms, still, editor)
	})
}

func (p *pocketPlayerState) paintLyricScene(c *ui.Context, scene pocketLyricScene, ms int, still bool, editor ui.Rect) {
	if p.desktopLyrics == pocketLyricsScroll {
		v := scene.verses[0]
		if ms < v.end && v.line < len(p.album.lines) {
			p.paintDesktopVerse(c, v, ms, still, editor)
		}
		return
	}
	w, h := c.Size()
	sx, sy := w/float32(max(1, scene.bounds.Width)), h/float32(max(1, scene.bounds.Height))
	pocketShieldLyrics(c, editor, func(dim bool) {
		for i, v := range scene.verses[:scene.n] {
			if ms >= v.end || v.line >= len(p.album.lines) {
				continue
			}
			line, r := p.album.lines[v.line], scene.rects[i]
			x, y := float32(r.X-scene.bounds.X)*sx, float32(r.Y-scene.bounds.Y)*sy
			width, height := float32(r.Width)*sx, float32(r.Height)*sy
			ui.Box(c).Key(line.ms).Absolute().Left(x).Top(y).Width(width).Height(height).
				Center().PassThrough().Clip().Children(func() {
				p.pocketFloatingVerse(c, v, line, p.album.tint, ms, still, dim, width, height)
			})
		}
	})
}

func (p *pocketPlayerState) paintDesktopVerse(c *ui.Context, v pocketVerse, ms int, still bool, editor ui.Rect) {
	pocketShieldLyrics(c, editor, func(dim bool) {
		if p.desktopLyrics == pocketLyricsScroll {
			p.scrollingVerse(c, v, dim)
		} else {
			w, h := c.Size()
			p.pocketFloatingVerse(c, v, p.album.lines[v.line], p.album.tint, ms, still, dim, w, h)
		}
	})
}

func (p *pocketPlayerState) pocketFloatingVerse(c *ui.Context, v pocketVerse, line pocketLine, tint ui.Color, ms int, still, dim bool, w, h float32) {
	dir := v.x * float32(v.style.Range) / 100
	ink := ui.Hex("#14100e")
	paper, gold := ui.Hex("#fff9ed"), ui.Hex("#ffc36c")
	if tint.A != 0 && !c.Preferences().HighContrast {
		ink = ink.Mix(tint, .14)
		paper = ui.Hex("#fffcf3").Mix(tint, .09)
		gold = gold.Mix(tint, .27)
	}
	scale := float32(v.style.Size) / 100
	size := min(v.size*scale, max(22, w/17))
	font := "Georgia, SimSun"
	han := strings.ContainsFunc(line.text, func(r rune) bool { return unicode.Is(unicode.Han, r) })
	if han {
		font = "SimSun, Georgia"
	}
	tracking, energy := float32(.85), float32(0)
	if !v.credit {
		_, energy = p.rhythm.phrase(line.ms-v.style.Offset, p.duration)
		// A short refrain can occupy the space of a full sentence.
		// Reserve its tracking from the first frame, before the accent
		// opens up, so that no subsequent word can shift the line.
		brevity := unitPocket((18 - float32(utf8.RuneCountInString(line.text))) / 14)
		size = min((v.size+brevity*(11+8*energy))*scale, max(18, w/8))
		if han {
			tracking = size * (.055 + .15*brevity)
		} else {
			tracking = size * (.035 + .045*brevity)
		}
	}
	width := max(1, w-54)
	avail := h - 24
	var subWidth float32
	sub := ui.Span{Text: line.translation, Font: "SimSun, Georgia", Size: 19 * scale, Weight: 600, LetterSpacing: .6}
	if line.translation != "" {
		for {
			var th float32
			subWidth, th = c.MeasureText(width, sub)
			if th <= 48*scale || sub.Size <= 14 {
				avail -= min(th, 48*scale) + 5
				break
			}
			sub.Size--
		}
	}
	span := ui.Span{Text: line.text, Font: font, Size: size, Weight: 600, LetterSpacing: tracking}
	var actual, th float32
	for {
		actual, th = c.MeasureText(width, span)
		if th <= avail || span.Size <= 18 {
			break
		}
		span.Size -= 3
		span.LetterSpacing = tracking * span.Size / size
	}
	// Use the outer margin for the line, not just for its transparent
	// window. Leave enough vertical clearance for a long tilted baseline.
	lineWidth := max(actual, subWidth)
	dx := max(0, min(w*.29, (width-lineWidth)*.46)) * dir
	tilt := v.tilt
	maxTilt := max(0, avail-th+6) * 56 / max(1, lineWidth)
	tilt = min(maxTilt, max(-maxTilt, tilt))
	if still {
		dx, tilt = 0, 0
	}
	alpha := float32(v.style.Opacity) / 100
	if c.Preferences().HighContrast {
		alpha = 1
	}
	if dim {
		alpha *= .055
		paper, gold = ui.Hex("#757575"), ui.Hex("#776d60")
	}
	group := ui.Column(c).Key(line.ms).Width(width).AlignItems(ui.Center).Gap(5).PassThrough()
	if still || v.credit {
		group.Rotate(tilt).Translate(dx, 0)
		if !still {
			alpha *= unitPocket(float32(ms-line.ms)/float32(max(1, v.enter))) * unitPocket(float32(v.end-ms)/float32(max(1, v.end-v.fade)))
			if ms < line.ms+v.enter || ms >= v.fade {
				c.After(time.Second / 30)
			}
		}
		group.Children(func() {
			write := func(s ui.Span, color ui.Color, count int) {
				ui.Text(c, s.Text).Font(s.Font).FontWeight(s.Weight).FontSize(s.Size).LetterSpacing(s.LetterSpacing).
					FillWidth().MaxLines(count).TextAlign(ui.Center).Balance().TextColor(color.Alpha(alpha)).
					TextStroke(2.8, ink.Alpha(alpha)).TextShadow(0, 2, 3, ink.Alpha(.76*alpha))
			}
			write(span, paper, 3)
			if sub.Text != "" {
				write(sub, paper, 2)
			}
		})
		return
	}
	score := ui.Local(group, "letter timings", func() pocketTypeset { return pocketTypeset{} })
	score.prepare(p, v, line)
	room := min(1, max(.20, (avail-th+12-lineWidth*max(-tilt, tilt)/56)/32))
	pose := v.pose(ms, line.ms, p.rhythm.lyricBeat(ms-v.style.Offset, p.duration), room)
	group.Scale(pose.scale, pose.scale).Rotate(tilt+pose.angle).Translate(dx+pose.x, pose.y)
	releaseMS := float32(max(1, v.end-v.fade))
	fx := pocketLyricMotion{
		ms: ms, attack: max(1, min(v.enter, 14500/v.style.Speed)), next: v.end - ms,
		release: float32(ms-v.fade) / releaseMS,
		stagger: min(.54, max(0, 1-180/releaseMS)),
		beat:    pose.beat,
		accent:  score.accent, energy: energy,
		room:  room,
		alpha: alpha, paper: paper, ink: ink, gold: gold,
	}
	if score.split > 0 && th < span.Size*1.65 {
		fx.split = score.split
		fx.step = min(12, span.Size*.28) * fx.room
		if sub.Text != "" {
			fx.step *= .55
		}
	}
	group.Children(func() {
		fx.draw(c, span, score.lead, false)
		if sub.Text != "" {
			fx.draw(c, sub, score.sub, true)
		}
	})
	// Keep the phrase breathing between syllables. The native timer
	// handles line changes and instrumental rests on the hidden surface.
	if fx.next == 0 || ms >= v.fade || pose.beat.power > 0 {
		c.After(time.Second / 45)
	} else if ms < v.fade-60 {
		c.After(min(time.Second/30, time.Duration(fx.next)*time.Millisecond))
	}
}
