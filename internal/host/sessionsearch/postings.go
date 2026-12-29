package sessionsearch

import (
	"cmp"
	"context"
	"math/bits"
	"slices"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/host/sessiontext"
)

// Each bit represents a short span, so a long tool call can't saturate
// its filter with unrelated trigrams. Index the next 31 bytes too, so
// even a prefix crossing the span boundary belongs to its starting span.
// Hash collisions only add candidates. Verification uses the full query.
const (
	groupSize   = 64
	spanBytes   = 768
	prefixBytes = 32
)

type textSpan struct{ row, offset uint32 }

type postings [1024]uint64

func bucket(s string, i int) uint32 {
	v := uint32(s[i]) | uint32(s[i+1])<<8 | uint32(s[i+2])<<16
	return v * 2654435761 >> 22
}

type segment struct {
	snapshot  *sessiontext.Snapshot
	actions   *segment
	textBytes int
	folded    []string
	upper     []caseMask
	lengths   []uint32
	spans     []textSpan
	groups    []postings
}

func build(s *sessiontext.Snapshot, prior *segment) *segment {
	return buildFrom(s, prior, nil)
}

// The serialized checkpoint always contains original text. In memory share
// long strings with the search index and keep only their case differences.
func buildFrom(s *sessiontext.Snapshot, prior *segment, original *sessiontext.Snapshot) *segment {
	n := len(s.Messages)
	snapshot := *s
	snapshot.Messages = slices.Clone(s.Messages)
	seg := &segment{snapshot: &snapshot, folded: make([]string, n), upper: make([]caseMask, n), lengths: make([]uint32, n)}
	// The official message search also indexes a model's tool calls.
	// Keep these in separate postings so prose always wins and its
	// match doesn't need to touch the (often much longer) arguments.
	if len(s.Actions) > 0 {
		var old *segment
		if prior != nil {
			old = prior.actions
		}
		var prev *sessiontext.Snapshot
		if original != nil {
			prev = &sessiontext.Snapshot{Messages: original.Actions}
		}
		seg.actions = buildFrom(&sessiontext.Snapshot{ID: s.ID, Messages: s.Actions}, old, prev)
		snapshot.Actions = seg.actions.snapshot.Messages
		seg.textBytes = seg.actions.textBytes
	}
	shared, spans := 0, 0
	unchanged := prior != nil
	for i, msg := range s.Messages {
		seg.textBytes += len(msg.Text)
		// Unchanged messages of a growing session retain their normalized text.
		if prior != nil && original != nil && i < len(original.Messages) && original.Messages[i].Text == msg.Text {
			seg.folded[i] = prior.folded[i]
			seg.upper[i] = prior.upper[i]
			seg.lengths[i] = prior.lengths[i]
		} else {
			seg.folded[i] = strings.ToLower(msg.Text)
			seg.upper[i] = upperMask(msg.Text, seg.folded[i])
			seg.lengths[i] = uint32(utf8.RuneCountInString(msg.Text))
		}
		if seg.upper[i] != "" {
			snapshot.Messages[i].Text = seg.folded[i]
		}
		count := (len(seg.folded[i]) + spanBytes - 1) / spanBytes
		unchanged = unchanged && i < len(prior.folded) && prior.folded[i] == seg.folded[i]
		if unchanged {
			shared += count
		}
		spans += count
	}
	seg.spans = make([]textSpan, 0, spans)
	seg.groups = make([]postings, (spans+groupSize-1)/groupSize)
	// An append can reuse all complete blocks before the first edit.
	if shared >= groupSize {
		copy(seg.groups, prior.groups[:shared/groupSize])
	}
	for row, text := range seg.folded {
		for offset := 0; offset < len(text); offset += spanBytes {
			i := len(seg.spans)
			seg.spans = append(seg.spans, textSpan{uint32(row), uint32(offset)})
			if i/groupSize < shared/groupSize {
				continue
			}
			data := text[offset:min(len(text), offset+spanBytes+prefixBytes-1)]
			table := &seg.groups[i/groupSize]
			bit := uint64(1) << (i % groupSize)
			for k := 0; k+2 < len(data); k++ {
				table[bucket(data, k)] |= bit
			}
		}
	}
	return seg
}

type match struct {
	id                string
	msg               sessiontext.Message
	upper             caseMask
	count, length, at int
	action            bool
}

func compare(a, b match) int {
	if a.action != b.action {
		if a.action {
			return 1
		}
		return -1
	}
	return cmp.Or(cmp.Compare(b.count, a.count), cmp.Compare(a.length, b.length), cmp.Compare(b.msg.Time, a.msg.Time), cmp.Compare(a.id, b.id), cmp.Compare(b.msg.Seq, a.msg.Seq))
}

func (s *segment) best(q string) match {
	best := s.bestMessage(q)
	if best.count == 0 && s.actions != nil {
		best = s.actions.bestMessage(q)
		best.action = true
	}
	if best.upper != "" {
		best.msg.Text = best.upper.restore(best.msg.Text, 0, len(best.msg.Text))
		best.upper = ""
	}
	return best
}

// Go's amd64 short-string matcher can use a vector comparison directly
// on <=64-byte inputs. Overlap by len(q)-1 to keep every starting point.
func spanIndex(text, q string) int {
	if len(q) < 2 || len(q) > 16 || q[0] >= utf8.RuneSelf {
		return strings.Index(text, q)
	}
	for start := 0; start+len(q) <= len(text); start += 65 - len(q) {
		if at := strings.Index(text[start:min(start+64, len(text))], q); at >= 0 {
			return start + at
		}
	}
	return -1
}

func (s *segment) bestMessage(q string) match {
	var best match
	var bestPrefix string
	matched := -1
	for block := range s.groups {
		table := &s.groups[block]
		mask := ^uint64(0)
		for k := 0; k+2 < min(len(q), prefixBytes) && mask != 0; k++ {
			mask &= table[bucket(q, k)]
		}
		for mask != 0 {
			span := block*groupSize + bits.TrailingZeros64(mask)
			if span >= len(s.spans) {
				break
			}
			mask &= mask - 1
			part := s.spans[span]
			i, start := int(part.row), int(part.offset)
			if i == matched || len(q) > len(s.folded[i])-start {
				continue
			}
			text := s.folded[i]
			// Once we have a hit, count on the complete suffix, preserving
			// non-overlapping matches even across multiple span boundaries.
			end := min(len(text), start+spanBytes+len(q)-1)
			if len(q) > spanBytes {
				end = len(text)
				matched = i
			}
			at := spanIndex(text[start:end], q)
			if at < 0 {
				continue
			}
			matched = i
			at += start
			n := 1 + strings.Count(text[at+len(q):], q)
			if n < best.count {
				continue
			}
			m := s.snapshot.Messages[i]
			candidate := match{id: s.snapshot.ID, msg: m, upper: s.upper[i], count: n, length: int(s.lengths[i])}
			if n > best.count || compare(candidate, best) < 0 {
				best = candidate
				bestPrefix = text[:at]
			}
		}
	}
	best.at = utf8.RuneCountInString(bestPrefix)
	return best
}

// Only copy the visible window. A short-lived result must not keep the
// entire transcript alive after its session was replaced or deleted.
func snippet(m match) string {
	const width = 240
	text := m.msg.Text
	if m.length <= width {
		return m.upper.restore(text, 0, len(text))
	}
	start := min(max(0, m.at-60), m.length-width+1)
	left, right := "", ""
	end := start + width
	if start > 0 {
		left = "…"
		end--
	}
	if end < m.length {
		right = "…"
		end--
	}
	from, to := 0, len(text)
	i := 0
	for pos := range text {
		if i == start {
			from = pos
		}
		if i == end {
			to = pos
			break
		}
		i++
	}
	return left + m.upper.restore(text, from, to) + right
}

func rank(ctx context.Context, segments []*segment, query string) ([]Hit, bool, error) {
	const limit = 20 // Visible session/search page size in the DSH sidebar.
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, false, nil
	}
	var winners [limit]match
	count := 0
	add := func(m match) {
		i := min(count, limit)
		for i > 0 && compare(m, winners[i-1]) < 0 {
			if i < limit {
				winners[i] = winners[i-1]
			}
			i--
		}
		if i < limit {
			winners[i] = m
		}
		count++
	}
	var fallback [32]*segment
	actions := fallback[:0]
	for _, s := range segments {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if m := s.bestMessage(q); m.count > 0 {
			add(m)
		} else if s.actions != nil && count <= limit {
			actions = append(actions, s.actions)
		}
	}
	// Tool matches always sort after prose. Once the prose fills a page,
	// look only for evidence of another page.
	if count <= limit {
		prose := count
		for _, s := range actions {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			if m := s.bestMessage(q); m.count > 0 {
				m.action = true
				add(m)
				if prose == limit {
					break
				}
			}
		}
	}
	page := make([]Hit, min(limit, count))
	for i := range page {
		page[i] = Hit{SessionID: winners[i].id, Snippet: snippet(winners[i])}
	}
	return page, count > limit, nil
}
