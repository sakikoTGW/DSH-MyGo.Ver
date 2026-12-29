package app

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func pocketCredit(s string) bool {
	i := strings.IndexAny(s, ":：")
	if i < 0 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(s[:i])) {
	case "作词", "作曲", "编曲", "作詞", "編曲", "混音", "和声", "制作人", "录音", "演唱", "词", "曲", "lyrics", "composer", "arranger", "produced by":
		return true
	}
	return false
}

// The jacket, waveform and desktop type share the same transient. The
// short, damped oscillation scales in time with the local beat interval.
type pocketBeat struct{ phase, power, attack float32 }

func (r pocketRhythm) lyricBeat(ms, duration int) pocketBeat {
	period, phase, power := r.pulseAt(ms, duration)
	if period <= 0 || power == 0 {
		return pocketBeat{}
	}
	return pocketBeat{phase: phase, power: power, attack: power * float32(math.Exp(-6*float64(phase)))}
}

func (p *pocketPlayerState) liveBeat(now time.Time) pocketBeat {
	if p.desktopLyrics != pocketLyricsStage {
		return pocketBeat{}
	}
	return p.playbackBeat(now)
}

func (p *pocketPlayerState) playbackBeat(now time.Time) pocketBeat {
	if !p.playing || p.switching || p.scrub.active {
		return pocketBeat{}
	}
	ms := p.position
	if !p.sampledAt.IsZero() {
		ms += max(0, min(350, int(now.Sub(p.sampledAt)/time.Millisecond)))
	}
	return p.rhythm.lyricBeat(ms, p.duration)
}

// Cache the musical score, never the playhead. Seeking in either direction
// produces exactly the same ink as playing through the same instant.
type pocketTypeset struct {
	verse             pocketVerse
	text, translation string
	first             *pocketWordMark
	lead, sub         []pocketLetter
	accent            pocketAccent
	split             int
	section           *pocketRhythmSection
}

func (t *pocketTypeset) prepare(p *pocketPlayerState, v pocketVerse, line pocketLine) {
	var first *pocketWordMark
	if len(line.marks) > 0 {
		first = &line.marks[0]
	}
	var section *pocketRhythmSection
	if len(p.rhythm.sections) > 0 {
		section = &p.rhythm.sections[0]
	}
	if t.verse == v && t.text == line.text && t.translation == line.translation && t.first == first && t.section == section {
		return
	}
	t.verse, t.text, t.translation, t.first = v, line.text, line.translation, first
	t.lead = v.sing(line)
	t.sub = v.translate(line, t.lead)
	t.section, t.accent = section, p.lyricAccent(v, line.text, t.lead)
	t.split = pocketPhraseBreak(line.text, t.lead, v.beat)
}

type pocketLyricMotion struct {
	ms, attack, next int
	release, alpha   float32
	stagger          float32
	beat             pocketBeat
	accent           pocketAccent
	split            int
	step             float32
	room, energy     float32
	paper, ink, gold ui.Color
}

// A phrase moves as one unit, including its translation. The slow arc uses
// the local tempo. Only measured beats supply the smaller, faster impulse.
// Ease back to rest before the release so opacity is the only thing fading.
type pocketLyricPose struct {
	x, y, angle, scale float32
	beat               pocketBeat
}

func (v pocketVerse) pose(ms, start int, pulse pocketBeat, room float32) pocketLyricPose {
	pose := pocketLyricPose{scale: 1}
	envelope := unitPocket(float32(ms-start)/180) * unitPocket(float32(v.fade-ms-60)/260)
	if envelope == 0 {
		return pose
	}
	// A raw beat's attack jumps from zero to one. Give it a short rise
	// and a soft return on both sides of the measured beat boundary.
	t := pulse.phase
	lift := unitPocket(t/.16) * (1 - unitPocket((t-.16)/.84))
	pulse.power *= envelope * lift
	pulse.attack = pulse.power
	pose.beat = pulse
	phase := 2 * math.Pi * float64(ms-start) / float64(max(1400, min(3600, 4*v.beat)))
	sin, cos := math.Sincos(phase)
	breath := float32(sin) * envelope
	sway := float32(cos) * envelope
	tremor := float32(math.Sin(4*math.Pi*float64(t))) * pulse.power
	// A zero movement range keeps the horizontal reading position fixed.
	reach := float32(v.style.Range) / 100
	pose.x = (2.8*sway + .85*tremor) * reach * room
	pose.y = (-1.65*breath - 2.1*pulse.power + .55*tremor) * room
	pose.angle = (.35*sway + .19*tremor) * reach * room
	pose.scale += (.012*breath*reach + .024*pulse.power) * room
	return pose
}

// Two neighbours can move toward each other at the same time. Share the
// tracking between their horizontal travel, tilt and width growth. Emphasis
// can still rise vertically without pushing a glyph into the next one.
func pocketGlyphSpacing(size, tracking, x, angle, growth float32) (float32, float32, float32) {
	half := max(0, tracking-.8) / 2
	travel := min(half*.45, max(-half*.45, x))
	remaining := half - max(travel, -travel)
	tilt := min(remaining*65/size, max(-remaining*65/size, angle))
	remaining -= size * max(tilt, -tilt) * (math.Pi / 360)
	return travel, tilt, min(growth, 2*remaining/size)
}

// One paragraph keeps its final shape throughout the cue, including soft
// wraps, kerning and RTL runs. Invisible letters still occupy their place.
func (f *pocketLyricMotion) draw(c *ui.Context, span ui.Span, letters []pocketLetter, sub bool) {
	maxLines, stroke, amplitude := 3, float32(2.8), float32(1)
	paper := f.paper
	if sub {
		maxLines, stroke, amplitude = 2, 2.2, .42
		paper = paper.Mix(f.gold, .30)
	}
	turn := float32(0)
	if !sub && f.split > 0 {
		// A breath opens between the two clauses just as the answer
		// arrives. Its first glyph still waits for the recorded onset.
		turn = unitPocket(.5 + float32(f.ms-letters[f.split].ms)/float32(2*f.attack))
		if turn > 0 && turn < 1 {
			f.next = 0
		}
		if turn == 0 {
			f.next = min(f.next, max(0, letters[f.split].ms-f.attack-f.ms))
		}
	}
	row := ui.Text(c, "").Font(span.Font).FontWeight(span.Weight).FontSize(span.Size).LetterSpacing(span.LetterSpacing).
		FillWidth().MaxLines(maxLines).TextAlign(ui.Center).Balance().PassThrough()
	row.Children(func() {
		for i, letter := range letters {
			end := len(span.Text)
			if i+1 < len(letters) {
				end = letters[i+1].at
			}
			glyph := ui.Text(c, span.Text[letter.at:end])
			age := f.ms - letter.ms
			if age < 0 {
				f.next = min(f.next, -age)
				glyph.Invisible()
				continue
			}
			u := float32(i) / float32(max(1, len(letters)-1))
			focal := !sub && i >= f.accent.first && i <= f.accent.last
			delay := f.stagger * u
			if focal {
				delay = f.stagger
			}
			// Ease once. Keep the exit in place, with no second kick from
			// scaling, rotating or dropping the last few visible glyphs.
			fall := unitPocket((f.release - delay) / (1 - f.stagger))
			if fall >= 1 {
				glyph.Invisible()
				continue
			}
			life := float32(age) / float32(f.attack)
			rise := 1 - unitPocket(life)
			shine := 1 - unitPocket(life*.42)
			if shine > 0 {
				f.next = 0
			}
			// Draw the sung word forward while the rest of the phrase
			// settles. A sustained note keeps its colour until its own
			// release, even when there is no new percussion underneath.
			focus, hold := float32(0), float32(0)
			if focal {
				focus = f.accent.force
				hold = 1 - unitPocket(float32(f.ms-f.accent.until)/float32(2*f.attack))
				if hold > 0 && f.ms >= f.accent.until {
					f.next = 0
				}
				if f.ms < f.accent.until {
					f.next = min(f.next, f.accent.until-f.ms)
				}
			}
			heat := focus * (.60 + .40*hold)
			// The same impulse travels through the words. Only the front
			// of the voice catches the short tremor on a drum attack.
			side := 2*u - 1
			x := -side * rise * 5
			y := rise*(12+8*f.energy) - shine*4
			angle := side * rise * 6
			if f.beat.power > 0 {
				phase := float64(f.beat.phase)
				wave := float32(math.Sin(2*math.Pi*(phase-float64(u)*.65))) * f.beat.power
				tremor := float32(math.Sin(6*math.Pi*phase)) * f.beat.attack * max(shine, heat)
				y += wave*2.1 + tremor*3
				x += tremor * 1.4
				angle += tremor * 2
			}
			y -= heat * (6 + 3*f.beat.attack)
			growth := f.room * heat * (.31 + .18*shine + .12*f.beat.attack)
			zoom := 1 - f.room*rise*.17
			x, angle, stretch := pocketGlyphSpacing(span.Size, span.LetterSpacing, x, angle, growth)
			alpha := f.alpha * unitPocket(life*1.65) * (1 - fall)
			dy := float32(0)
			if turn > 0 {
				dy = turn * f.step
				if i < f.split {
					dy = -dy
					alpha *= 1 - .22*turn
				}
				x += dy * .7
			}
			if alpha <= 0 {
				glyph.Invisible()
				continue
			}
			glyph.TextColor(paper.Mix(f.gold, min(1, shine*.65+heat*1.22)).Alpha(alpha)).
				TextStroke(stroke, f.ink.Alpha(alpha)).
				Translate(x*amplitude, y*amplitude*f.room+dy).Rotate(angle*amplitude).Scale(zoom+stretch, zoom+growth)
			glow := max(shine, heat) * amplitude
			glyph.TextShadow(0, 2+glow, 4+2*glow, f.ink.Mix(f.gold, glow*.62).Alpha(alpha*(.77-.22*glow)))
		}
	})
}
