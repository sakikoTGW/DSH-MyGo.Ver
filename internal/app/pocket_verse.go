package app

import (
	"math"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pocketLyricMode uint8

const pocketLyricHoldMS = 700

const (
	pocketLyricsOff pocketLyricMode = iota
	pocketLyricsScroll
	pocketLyricsStage
)

func (s *shelfController) lyricModeName(mode pocketLyricMode) string {
	switch mode {
	case pocketLyricsScroll:
		return s.tr("标准滚动歌词", "Scrolling lyrics")
	case pocketLyricsStage:
		return s.tr("沉浸式", "Immersive")
	default:
		return s.tr("无歌词", "Lyrics off")
	}
}

// A cue is an arrangement of one sung line. LRC times are authoritative.
// An audible pulse changes the attack and release, never the words' onset.
type pocketVerse struct {
	line, enter, fade, end int
	letterEnd              int // word layout deadline, independent of the visible tail
	beat                   int
	x, y, tilt, size       float32
	style                  pocketLyricStyle
	credit                 bool
}

func (p *pocketPlayerState) verseAt(i int) pocketVerse {
	lines := p.album.lines
	line := lines[i]
	end := p.duration
	if i+1 < len(lines) {
		end = lines[i+1].ms
	}
	if end <= line.ms {
		end = line.ms + 5000
	}
	span := end - line.ms
	beat, strength := p.rhythm.phrase(line.ms, p.duration)
	if beat == 0 {
		// The time between adjacent sung phrases is also available for
		// rubato and spoken passages with no reliable percussion.
		gap := span
		if i > 0 && lines[i-1].text != "" {
			gap = min(gap, line.ms-lines[i-1].ms)
		}
		beat = max(260, min(1050, gap/6))
	}
	enter := min(span/3, max(65, int(float32(beat)*(.62-.36*strength))))
	exit := min(span/3, max(65, int(float32(beat)*(.75-.40*strength))))
	style := p.lyricStyle()
	enter = min(span/3, enter*100/style.Speed)
	exit = min(span/3, exit*100/style.Speed)
	v := pocketVerse{line: i, enter: enter, fade: end, end: end, beat: beat, size: 32, style: style}
	if p.desktopLyrics != pocketLyricsStage {
		return v
	}

	// Keep rapid phrases near one another. Longer passages travel among
	// the margins in musical time. Replaying or seeking restores the same
	// placement, without random jumps or following the user's pointer.
	angle := p.rhythm.lyricAngle(line.ms)
	sn, cs := math.Sincos(angle)
	// Favour the two margins, mirroring the baseline toward the centre.
	v.x, v.y = float32(cs*(1.35-.35*cs*cs)), float32(sn)
	v.tilt = -v.x * (2.8 + 3.2*strength)
	v.size = 33 + 8*strength
	if pocketCredit(line.text) {
		v.credit = true
		v.size = 22
		v.tilt = 0
		v.y = -.8
	}
	// LRC frequently omits the blank closing tag before a long solo.
	// Leave reading time proportional to text length, then clear the desk.
	reading := 2400 + utf8.RuneCountInString(line.text)*130
	sungUntil := min(end, line.ms+max(beat*10, reading))
	if n := len(line.marks); n > 0 {
		last := line.marks[n-1]
		sungUntil = last.ms + beat
		if last.until > last.ms {
			sungUntil = last.until
		} else {
			sungUntil = min(end, sungUntil)
		}
	}
	// A new phrase has its own position. Don't stretch syllables into
	// the reading time or change their timestamps to fit a shorter tail.
	v.letterEnd = sungUntil
	v.fade = sungUntil + pocketLyricHoldMS
	v.end = v.fade + max(180, min(exit, 400))
	// In a rapid run, finish the oldest release before all three positions
	// are needed by newer phrases. Otherwise it would vanish at full opacity.
	for j, newer := i+1, 0; j < len(lines) && lines[j].ms < v.end; j++ {
		if lines[j].text == "" {
			continue
		}
		newer++
		if newer == pocketLyricLayers {
			v.end = lines[j].ms
			v.fade = min(v.end, v.fade, max(sungUntil, v.end-180))
			break
		}
	}
	if p.duration > line.ms {
		v.end = min(v.end, p.duration)
		v.fade = min(v.fade, v.end)
	}
	return v
}

// Accumulate musical time up to the cue. Changing tempo must not
// reinterpret the elapsed song or teleport two closely spaced words to
// opposite edges of the display. The beat estimate can be absent.
func (r pocketRhythm) lyricAngle(ms int) float64 {
	const neutral = 500
	beats := 0.0
	for _, section := range r.sections {
		if ms <= 0 || r.window <= 0 {
			break
		}
		period := int(section.period)
		if period == 0 {
			period = neutral
		}
		d := min(ms, r.window)
		beats += float64(d) / float64(max(350, period))
		ms -= d
	}
	return .56 + .2*(beats+float64(ms)/neutral)
}

func (v pocketVerse) bounds(area mygo.Rectangle, still bool) mygo.Rectangle {
	r := pocketLyricBounds(area)
	style := v.style
	if style.Size == 0 {
		return r
	}
	r.Height = min(area.Height, max(105, 132*style.Size/100))
	r.Width = min(max(1, area.Width-32), max(r.Width, 800*style.Size/100))
	dx, dy := area.Width-r.Width, area.Height-r.Height
	r.X = area.X + dx*style.X/100
	r.Y = area.Y + dy*style.Y/100
	if still || v.x == 0 && v.y == 0 {
		if style.Y == 93 || still && style.Y == 50 {
			r.Y = area.Y + dy - min(86, area.Height/14)
		}
		return clampPocket(r, area)
	}
	reach := float32(style.Range) / 100
	r.X += int(float32(dx) * .47 * v.x * reach)
	r.Y += int(float32(dy) * .39 * v.y * reach)
	return clampPocket(r, area)
}

// In the standard layout the baseline is stationary. Keying by timestamp
// carries the next line from the lower margin into focus as the song advances.
func (p *pocketPlayerState) scrollingVerse(c *ui.Context, v pocketVerse, dim bool) {
	w, h := c.Size()
	alpha := float32(v.style.Opacity) / 100
	if c.Preferences().HighContrast {
		alpha = 1
	}
	paper := ui.Hex("#fffdf8")
	if dim {
		alpha *= .055
		paper = ui.Hex("#757575")
	}
	scale := min(float32(v.style.Size)/100, h/130)
	ink := ui.Hex("#101017").Alpha(alpha)
	text := paper.Alpha(alpha)
	lines := p.album.lines
	ui.Box(c).Fill().Clip().PassThrough().Children(func() {
		for i := max(0, v.line-1); i <= min(len(lines)-1, v.line+1); i++ {
			line := lines[i]
			if line.text == "" {
				continue
			}
			current := i == v.line
			fontSize, weight := 18*scale, 500
			y := h/2 + float32(i-v.line)*43*scale
			if current {
				fontSize, weight = min(30*scale, max(21, w/22)), 600
			}
			if current && line.translation != "" {
				y -= 10 * scale
			}
			group := ui.Box(c).Key(line.ms).Absolute().Left(12).Right(12).Top(0).Height(42 * scale).Center().PassThrough()
			pose := ui.Pose{Y: y - 21*scale}
			// Tint the glyphs directly. Fading the whole row would allocate
			// a wide offscreen bitmap for each outlined line on each scroll.
			foreground, stroke := text, ink
			if !current && !c.Preferences().HighContrast {
				foreground, stroke = text.Alpha(.64), ink.Alpha(.72)
			}
			if c.Preferences().ReduceMotion || c.Preferences().HighContrast {
				group.Translate(0, pose.Y)
			} else {
				group.AnimatePose(pose, ui.Animation{Duration: time.Duration(max(1, min(28000/v.style.Speed, v.enter))) * time.Millisecond, Ease: ui.EaseOut})
			}
			group.Children(func() {
				row := ui.Text(c, line.text).FillWidth().SingleLine().TextAlign(ui.Center).FontSize(fontSize).FontWeight(weight).
					TextColor(foreground).TextStroke(2.6, stroke)
				if current {
					row.TextShadow(0, 1, 3, ink.Alpha(.72))
				}
				if current && line.translation != "" {
					ui.Text(c, line.translation).Absolute().Top(39*scale).FillWidth().SingleLine().TextAlign(ui.Center).FontSize(16*scale).
						TextColor(text).TextStroke(2, ink)
				}
			})
		}
	})
}
