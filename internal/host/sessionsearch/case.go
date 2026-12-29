package sessionsearch

import (
	"slices"
	"strings"

	"dsh-mygo/internal/host/sessiontext"
)

// One bit per byte, only for long rows that changed exclusively at ASCII
// uppercase letters. Unicode case mappings can change byte lengths or be
// ambiguous, so keep their original strings. An empty mask needs no work.
type caseMask string

func upperMask(raw, folded string) caseMask {
	if len(raw) < 64 || len(raw) != len(folded) || raw == folded {
		return ""
	}
	var b strings.Builder
	b.Grow((len(raw) + 7) / 8)
	for start := 0; start < len(raw); start += 8 {
		var word byte
		for i := start; i < min(start+8, len(raw)); i++ {
			if raw[i] == folded[i] {
				continue
			}
			if raw[i] < 'A' || raw[i] > 'Z' || raw[i]+'a'-'A' != folded[i] {
				return ""
			}
			word |= 1 << (i - start)
		}
		b.WriteByte(word)
	}
	return caseMask(b.String())
}

// Search hits only need the visible byte range, even for a huge tool call.
func (mask caseMask) restore(text string, start, end int) string {
	if mask == "" {
		return text[start:end]
	}
	var b strings.Builder
	b.Grow(end - start)
	for i := start; i < end; i++ {
		c := text[i]
		if mask[i/8]&(1<<(i%8)) != 0 {
			c -= 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Only a growing session needs a full, case-preserving append checkpoint.
// Never mutate the published segment, which may still be serving searches.
func (s *segment) original() *sessiontext.Snapshot {
	out := *s.snapshot
	out.Messages = s.originalMessages()
	if s.actions != nil {
		out.Actions = s.actions.originalMessages()
	}
	return &out
}

func (s *segment) originalMessages() []sessiontext.Message {
	rows := slices.Clone(s.snapshot.Messages)
	for i, m := range rows {
		rows[i].Text = s.upper[i].restore(m.Text, 0, len(m.Text))
	}
	return rows
}
