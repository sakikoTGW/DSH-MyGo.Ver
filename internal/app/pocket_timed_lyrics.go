package app

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A mark covers UTF-8 bytes [at,end) of the displayed line. Both times
// are absolute playback milliseconds; until is zero for an open last cue.
type pocketWordMark struct {
	at, end, ms, until int
}

func (l *pocketLine) shiftMarks(delta int) {
	if delta == 0 {
		return
	}
	for i := range l.marks {
		m := &l.marks[i]
		m.ms = max(0, m.ms+delta)
		if m.until != 0 {
			m.until = max(0, m.until+delta)
		}
	}
}

func pocketLyricStamp(tag string) (int, bool) {
	m, s, ok := strings.Cut(tag, ":")
	if !ok || len(s) > 6 || len(m) > 3 {
		return 0, false
	}
	minutes, e1 := strconv.Atoi(m)
	sec, e2 := strconv.ParseFloat(s, 64)
	if e1 == nil && e2 == nil && minutes >= 0 && sec >= 0 && sec < 60 {
		return minutes*60000 + int(sec*1000+.5), true
	}
	return 0, false
}

// YRC has [start,duration] lines containing (start,duration,flags) words.
// Word starts are absolute, not offsets from the start of the line.
func pocketYrcStamp(tag string) (int, int, bool) {
	start, length, ok := strings.Cut(tag, ",")
	if !ok {
		return 0, 0, false
	}
	ms, e1 := strconv.ParseUint(start, 10, 31)
	duration, e2 := strconv.ParseUint(length, 10, 31)
	if e1 != nil || e2 != nil || ms+duration > 1<<31-1 {
		return 0, 0, false
	}
	if duration == 0 {
		return int(ms), 0, true
	}
	return int(ms), int(ms + duration), true
}

// Enhanced LRC stamps sit between sung chunks. YRC supplies an explicit
// duration too. Strip only recognised timing tags, not literal punctuation.
func pocketMarkedText(src string, start int, yrc bool) (string, []pocketWordMark) {
	open, close := '<', '>'
	if yrc {
		open, close = '(', ')'
	}
	var words []pocketWordMark
	var text strings.Builder
	at, from, ms, until := -1, 0, start, 0
	valid := true
	write := func(part string, next int) {
		if text.Len() == 0 {
			part = strings.TrimLeftFunc(part, unicode.IsSpace)
		}
		if part == "" {
			return
		}
		if next > ms && (until == 0 || next < until) {
			until = next
		}
		b := text.Len()
		text.WriteString(part)
		words = append(words, pocketWordMark{b, text.Len(), ms, until})
	}
	for i, r := range src {
		if r == open {
			at = i + 1
			continue
		}
		if r != close || at < 0 {
			continue
		}
		tag, end := src[at:i], at-1
		at = -1
		var next, stop int
		var ok bool
		if yrc {
			if k := strings.LastIndexByte(tag, ','); k >= 0 && strings.Contains(tag[:k], ",") {
				next, stop, ok = pocketYrcStamp(tag[:k])
				if !ok && tag[0] >= '0' && tag[0] <= '9' {
					return "", nil
				}
			}
		} else {
			next, ok = pocketLyricStamp(tag)
		}
		if !ok {
			continue
		}
		write(src[from:end], next)
		valid = valid && next >= ms
		ms, until, from = next, stop, i+1
	}
	if from == 0 {
		return src, nil
	}
	write(src[from:], 0)
	clean := strings.TrimRightFunc(text.String(), unicode.IsSpace)
	if !valid || clean == "" {
		return clean, nil
	}
	for words[len(words)-1].at >= len(clean) {
		words = words[:len(words)-1]
	}
	words[len(words)-1].end = len(clean)
	return clean, words
}

func pocketYrc(src string) []pocketLine {
	if len(src) > maxPocketLRC || !utf8.ValidString(src) {
		return nil
	}
	var lines []pocketLine
	for row := range strings.SplitSeq(strings.TrimPrefix(src, "\ufeff"), "\n") {
		row = strings.TrimSpace(row)
		if !strings.HasPrefix(row, "[") {
			continue // credit metadata
		}
		tag, payload, ok := strings.Cut(row[1:], "]")
		ms, _, valid := pocketYrcStamp(tag)
		if !ok || !valid || len(lines) > 0 && ms <= lines[len(lines)-1].ms {
			continue
		}
		text, marks := pocketMarkedText(payload, ms, true)
		if len(marks) == 0 || len(text) > 768 {
			continue
		}
		lines = append(lines, pocketLine{ms: ms, text: text, marks: marks})
	}
	return lines
}

func pocketTranslateLines(lines, tr []pocketLine) {
	for i, j := 0, 0; i < len(lines) && j < len(tr); i++ {
		for j < len(tr) && tr[j].ms < lines[i].ms {
			j++
		}
		if j < len(tr) && tr[j].ms == lines[i].ms && lines[i].text != "" && tr[j].text != lines[i].text && lines[i].translation == "" {
			lines[i].translation = tr[j].text
		}
	}
}

func pocketCloudLyrics(lrc, translated, yrc, yTranslated string) []pocketLine {
	plain := pocketLyrics(lrc)
	pocketTranslateLines(plain, pocketLyrics(translated))
	timed := pocketYrc(yrc)
	if len(timed) == 0 {
		return plain
	}
	pocketTranslateLines(timed, pocketLyrics(yTranslated))
	if len(plain) == 0 {
		return timed
	}
	// The two clocks can differ by hundreds of milliseconds. A complete
	// YRC has one entry per sung line, excluding the LRC's blank rests.
	// Keep the original captions if the timed track is incomplete.
	sung := 0
	for _, line := range plain {
		if line.text != "" {
			sung++
		}
	}
	if sung > len(timed) {
		// Missing credits, an omitted chorus or a malformed row must not
		// displace later phrases. Only replace a matching nearest line,
		// never attaching the words to a different repeat of the chorus.
		j := 0
		for _, cue := range timed {
			for j+1 < len(plain) && plain[j+1].ms-cue.ms <= cue.ms-plain[j].ms {
				j++
			}
			if j >= len(plain) {
				break
			}
			if plain[j].text != cue.text {
				continue
			}
			if cue.translation == "" {
				cue.translation = plain[j].translation
			}
			plain[j] = cue
			j++
		}
		return plain
	}
	if sung < len(timed) {
		return timed
	}
	out := plain[:0]
	j, sungUntil := 0, -1
	for _, line := range plain {
		if line.text == "" {
			// Don't cut off an actual sustained note with a rest belonging
			// to the approximate LRC clock.
			if line.ms >= sungUntil && (j == len(timed) || line.ms < timed[j].ms) {
				out = append(out, line)
			}
			continue
		}
		cue := timed[j]
		if cue.translation == "" && line.text == cue.text {
			cue.translation = line.translation
		}
		out = append(out, cue)
		last := cue.marks[len(cue.marks)-1]
		sungUntil = max(last.ms+1, last.until)
		j++
	}
	return out
}
