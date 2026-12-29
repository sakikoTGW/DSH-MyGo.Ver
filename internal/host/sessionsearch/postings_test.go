package sessionsearch

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"dsh-mygo/internal/host/sessiontext"
)

// Compare the index against an unfiltered literal search, including
// non-overlapping duplicate matches and the tool-call fallback.
func scanBest(s *sessiontext.Snapshot, q string) match {
	var best match
	for pass, rows := range [][]sessiontext.Message{s.Messages, s.Actions} {
		for _, m := range rows {
			text := strings.ToLower(m.Text)
			at := strings.Index(text, q)
			if at < 0 {
				continue
			}
			candidate := match{id: s.ID, msg: m, count: strings.Count(text, q), length: utf8.RuneCountInString(m.Text), at: utf8.RuneCountInString(text[:at]), action: pass == 1}
			if best.count == 0 || compare(candidate, best) < 0 {
				best = candidate
			}
		}
		if best.count > 0 {
			break
		}
	}
	return best
}

func TestPostingsLiteralEquivalence(t *testing.T) {
	r := rand.New(rand.NewPCG(33, 49))
	terms := []string{"x", "xy", "xyz", "_aβ", "KÉ好", "aaa", "abab", "工作区", "📙", strings.Repeat("AB", 35)}
	queries := []string{"a", "é", "k", "β", "zza", "好x", "aba", "nomatch", "x📙"}
	for _, term := range terms {
		queries = append(queries, strings.ToLower(term))
	}
	s := &sessiontext.Snapshot{ID: "abc"}
	var prior *segment
	for pass := 0; pass < 4; pass++ {
		for i := range 45 {
			text := strings.Repeat("x", r.IntN(4096)) + strings.Repeat(terms[r.IntN(len(terms))], r.IntN(7)+1)
			m := sessiontext.Message{Seq: i, Time: int64(r.IntN(8)), Text: text}
			if pass < 2 {
				s.Actions = append(s.Actions, m)
			} else {
				s.Messages = append(s.Messages, m)
			}
		}
		if pass == 3 {
			s.Messages[0].Text = strings.Repeat("a", 4567) + "abc"
			s.Actions = s.Actions[5:]
		}
		prior = build(&sessiontext.Snapshot{ID: s.ID, Messages: slices.Clone(s.Messages), Actions: slices.Clone(s.Actions)}, prior)
		for _, q := range queries {
			got, want := prior.best(q), scanBest(s, q)
			if got.count != want.count || got.count > 0 && got != want {
				t.Fatalf("pass %d, %q got #%d at %d count %d, expected #%d at %d count %d", pass, q, got.msg.Seq, got.at, got.count, want.msg.Seq, want.at, want.count)
			}
		}
	}
}

func TestCompactTranscript(t *testing.T) {
	for _, tag := range []string{"MyGo", "mygo", "Kernel", "École", "Γεια"} {
		text := strings.Repeat("树🌱x", 76) + tag + " needle " + strings.Repeat("中文AB", 80)
		row := sessiontext.Message{Text: text}
		s := &sessiontext.Snapshot{ID: "id", Messages: []sessiontext.Message{row}, Actions: []sessiontext.Message{row}}
		seg := build(s, nil)
		compressed := tag == "MyGo" || tag == "mygo"
		if (seg.upper[0] != "") != compressed || (seg.actions.upper[0] != "") != compressed {
			t.Fatalf("unexpected case representation for %s", tag)
		}
		got := seg.original()
		if s.Messages[0].Text != text || s.Actions[0].Text != text || got.Messages[0] != row || got.Actions[0] != row {
			t.Fatalf("original or append checkpoint changed for %s", tag)
		}
		for _, sub := range []*segment{seg, seg.actions} {
			hits, _, err := rank(t.Context(), []*segment{sub}, "needle")
			if err != nil || len(hits) != 1 || hits[0].Snippet != snippet(scanBest(s, "needle")) {
				t.Fatalf("wrong visible window for %s", tag)
			}
		}
		s.Messages[0].Text = strings.ToLower(text)
		edited := buildFrom(s, seg, got)
		if edited.original().Messages[0].Text != s.Messages[0].Text || seg.original().Messages[0] != row {
			t.Fatal("case-only edit changed the prior index or reused stale case")
		}
	}
}

func TestPostingsBoundaryAndReplacement(t *testing.T) {
	for _, q := range []string{"a1", "abcd", "中文", "x📙", strings.Repeat("bc", prefixBytes+2), strings.Repeat("v", spanBytes+11)} {
		for _, before := range []int{1, 3, 7, 15, 22, 31, 32, 33, 63, 64, 65, 127, spanBytes - 1} {
			// The first match can straddle both a 64-bit postings block and
			// a vector window. The second tests overlapping suffix counting.
			prefix := strings.Repeat(" ", spanBytes*groupSize-before)
			text := prefix + q + q + strings.Repeat("z", spanBytes)
			s := &sessiontext.Snapshot{ID: "boundary", Messages: []sessiontext.Message{{Text: text}}}
			got := build(s, nil).best(q)
			if got.count != 2 || got.at != len(prefix) {
				t.Fatalf("length %d at %d: count %d, at %d", len(q), len(prefix), got.count, got.at)
			}
		}
	}
	old := &sessiontext.Snapshot{ID: "edit", Messages: []sessiontext.Message{{Text: "initial"}}}
	for i := range groupSize + 1 {
		old.Messages = append(old.Messages, sessiontext.Message{Text: fmt.Sprintf("row-%04d", i)})
	}
	edited := &sessiontext.Snapshot{ID: "edit", Messages: slices.Clone(old.Messages)}
	edited.Messages[0].Text = ""
	if got := build(edited, build(old, nil)).best("row-0063"); got.count != 1 {
		t.Fatal("removal did not invalidate shifted blocks")
	}
}

func TestRankMatchesFullSort(t *testing.T) {
	for _, prose := range []int{0, 1, 19, 20, 21, 43} {
		for _, tools := range []int{0, 1, 41} {
			var segments []*segment
			var reference []match
			for i := range prose + tools {
				s := &sessiontext.Snapshot{ID: fmt.Sprintf("s%d", i)}
				m := sessiontext.Message{Text: strings.Repeat("Alpha ", 1+i%3), Time: int64(i % 7)}
				if i < prose {
					s.Messages = []sessiontext.Message{m}
				}
				s.Actions = []sessiontext.Message{m}
				segments = append(segments, build(s, nil))
				reference = append(reference, scanBest(s, "alpha"))
			}
			slices.SortFunc(reference, compare)
			hits, more, err := rank(t.Context(), segments, "  ALPHA ")
			if err != nil || more != (len(reference) > 20) || len(hits) != min(20, len(reference)) {
				t.Fatal(prose, tools, more, len(hits), err)
			}
			for i, h := range hits {
				if h.SessionID != reference[i].id || h.Snippet != snippet(reference[i]) {
					t.Fatalf("prose %d, tools %d, #%d got %q want %q", prose, tools, i, h.SessionID, reference[i].id)
				}
			}
		}
	}
}

func BenchmarkPostings(b *testing.B) {
	r := rand.New(rand.NewPCG(7, 23))
	lex := strings.Fields("func var read Source strings sql body bytes group []byte file go path.Join nil result case var g.Select index ctx err os.ReadFile root action session time json int current log defer return read dir switch for map range old callback import if project run go error len job func filter pending table changes")
	var segments []*segment
	for i := range 27 {
		s := &sessiontext.Snapshot{ID: fmt.Sprint(i)}
		for j := range 248 {
			var text strings.Builder
			n := 50 + r.IntN(48)
			if j%13 == 0 {
				n += r.IntN(2100)
			}
			for range n {
				text.WriteString(lex[r.IntN(len(lex))])
				text.WriteByte(' ')
			}
			if j%21 == 0 {
				text.WriteString("配置文件工作区 ")
			}
			if j%23 == 0 {
				text.WriteString("test ")
			}
			if j%31 == 0 {
				text.WriteString("main ")
			}
			if j == 103 && i%3 == 0 {
				text.WriteString("README ")
			}
			m := sessiontext.Message{Seq: j, Text: text.String()}
			if j < 89 {
				s.Messages = append(s.Messages, m)
			} else {
				s.Actions = append(s.Actions, m)
			}
		}
		segments = append(segments, build(s, nil))
	}
	for _, q := range []string{"main", "test", "工作区", "README", "no-match", "a"} {
		b.Run(q, func(b *testing.B) {
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				_, _, _ = rank(ctx, segments, q)
			}
		})
	}
}
