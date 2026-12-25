package app

import (
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
)

// One visible character can contain several runes. Keep spaces attached to
// the previous one so they keep their advance without taking a singing turn.
type pocketLetter struct {
	at, ms, weight int
	until          int  // end of this sung unit; exclude any recorded rest after it
	joined         bool // continuation of an alphabetic word
}

func pocketLetters(text string) []pocketLetter {
	var segments segmenter.Segmenter
	segments.Init([]rune(text))
	it := segments.GraphemeIterator()
	var letters []pocketLetter
	at := 0
	previousAlpha := false
	for it.Next() {
		g := it.Grapheme()
		r := g.Text[0]
		alpha := unicode.Is(unicode.Latin, r) || unicode.Is(unicode.Cyrillic, r) || unicode.Is(unicode.Greek, r)
		switch {
		case unicode.IsSpace(r):
			if n := len(letters); n > 0 {
				letters[n-1].weight += 2
			}
		default:
			weight := 10
			switch {
			case unicode.IsPunct(r):
				weight = 5
			case alpha:
				weight = 3
			}
			letters = append(letters, pocketLetter{at: at, weight: weight, joined: previousAlpha && alpha})
		}
		previousAlpha = alpha
		for _, ch := range g.Text {
			at += utf8.RuneLen(ch)
		}
	}
	return letters
}

// Subdivide a sung word, never moving its first letter off the supplied
// onset. Don't stretch a short refrain across the whole instrumental break.
func layPocketLetters(letters []pocketLetter, start, end, beat int) {
	total := 0
	for _, l := range letters {
		total += l.weight
	}
	if total == 0 {
		return
	}
	span := max(0, end-start)
	if beat != 0 {
		// The scene already owns the hold after the last syllable.
		span = min(span*4/5, total*min(480, beat*4/5)/10)
	}
	elapsed := 0
	for i, l := range letters {
		letters[i].ms = start + int(int64(span)*int64(elapsed)/int64(total))
		elapsed += l.weight
		letters[i].until = start + int(int64(span)*int64(elapsed)/int64(total))
	}
}

// Choose one focal word for the whole line. A suspended note can carry the
// phrase even in a quiet passage. Without timestamps, prefer a measured
// downstroke, then the cadence. Do not give punctuation its own accent.
type pocketAccent struct {
	first, last, until int // inclusive letter indexes
	force              float32
}

func (p *pocketPlayerState) lyricAccent(v pocketVerse, text string, letters []pocketLetter) pocketAccent {
	best := pocketAccent{first: -1, last: -1}
	for i := 0; i < len(letters); i++ {
		first := i
		r, _ := utf8.DecodeRuneInString(text[letters[i].at:])
		if unicode.IsPunct(r) {
			continue
		}
		// Keep an alphabetic word on a single baseline even if its
		// syllables have independent timing. CJK graphemes stand alone.
		for i+1 < len(letters) && letters[i+1].joined {
			i++
		}
		on := letters[first].ms
		until := letters[i].until
		beat := p.rhythm.lyricBeat(on-v.style.Offset, p.duration)
		held := unitPocket(float32(until-on) / float32(max(1, v.beat)*2))
		force := .36 + .47*held + .38*beat.attack
		if force >= best.force {
			best = pocketAccent{first: first, last: i, until: until, force: force}
		}
	}
	best.force = min(1, best.force)
	return best
}

// A written caesura or a gap in a timed vocal can split the line into
// a call and an answer. Keep a single break, favouring a real rest.
func pocketPhraseBreak(text string, letters []pocketLetter, beat int) int {
	at, longest := 0, 0
	for i := 2; i+1 < len(letters); i++ {
		if letters[i].joined {
			continue
		}
		prev := letters[i-1]
		pause := letters[i].ms - prev.until
		if pause >= max(120, beat/3) && pause > longest {
			at, longest = i, pause
		} else if longest == 0 {
			r, _ := utf8.DecodeRuneInString(text[prev.at:])
			switch r {
			case '，', ',', '。', '！', '!', '？', '?', '；', ';', '—', '…':
				if at == 0 || max(i, len(letters)-i) < max(at, len(letters)-at) {
					at = i
				}
			}
		}
	}
	return at
}

func (v pocketVerse) letterDeadline() int {
	if v.letterEnd > 0 {
		return v.letterEnd
	}
	return v.fade
}

func (v pocketVerse) sing(line pocketLine) []pocketLetter {
	letters := pocketLetters(line.text)
	endMS := v.letterDeadline()
	if len(line.marks) == 0 {
		layPocketLetters(letters, line.ms, endMS, v.beat)
		return letters
	}
	first := 0
	for i, mark := range line.marks {
		on := min(endMS, max(line.ms, mark.ms))
		until := endMS
		if i+1 < len(line.marks) {
			until = min(until, line.marks[i+1].ms)
		}
		beat := 0
		if mark.until > on {
			until = min(until, mark.until)
		} else if i+1 == len(line.marks) {
			beat = v.beat
		}
		end := first
		for end < len(letters) && letters[end].at < mark.end {
			end++
		}
		layPocketLetters(letters[first:end], on, until, beat)
		first = end
	}
	return letters
}

// A translation has no independent recording. Follow the same phrase,
// interpolating the original's progress rather than exposing the whole
// sentence on its first syllable.
func (v pocketVerse) translate(line pocketLine, lead []pocketLetter) []pocketLetter {
	if line.translation == "" {
		return nil
	}
	sub := pocketLetters(line.translation)
	if len(lead) < 2 || lead[0].ms == lead[len(lead)-1].ms {
		layPocketLetters(sub, line.ms, v.letterDeadline(), v.beat)
		return sub
	}
	last := len(lead) - 1
	steps := max(1, len(sub)-1)
	for i := range sub {
		k, frac := i*last/steps, i*last%steps
		t := lead[k].ms
		if frac > 0 {
			t += (lead[k+1].ms - t) * frac / steps
		}
		sub[i].ms = min(t+min(70, v.enter/3), v.letterDeadline())
	}
	return sub
}
