package app

import (
	"strconv"
	"strings"
	"testing"
)

// Compare with -benchtime=30x so both implementations see the same sequence
// of prefix lengths. Each timed iteration is one delta and one projection.
func BenchmarkChatDailyStream(b *testing.B) {
	for _, stream := range []struct{ name, kind string }{
		{"Reasoning", "reasoning-delta"}, {"Text", "text-delta"},
	} {
		for _, size := range []int{120, 10000} {
			b.Run(stream.name+strconv.Itoa(size), func(b *testing.B) {
				a := &desktop{}
				a.sessionMeta.messageTurns = make(map[int64]int, size+1)
				a.sessionMeta.turnEnds = make(map[int]int64, size/2)
				// Completed turns, followed by the question currently being answered.
				for i := 1; i <= size+1; i++ {
					turn := (i + 1) / 2
					role, text := "user", "帮我检查一下这次的修改。"
					if i%2 == 0 {
						role, text = "assistant", "已检查这次的修改，测试全部通过。"
						a.sessionMeta.turnEnds[turn] = int64(i)
					}
					a.sessionMeta.messageTurns[int64(i)] = turn
					a.transcript.upsert(transcriptMessage{ID: strconv.Itoa(i), Role: role, Kind: "text", Text: text})
				}
				chunk := streamChunk{Type: stream.kind, Text: "继续"}
				seed := func() string {
					// Bound prefix growth for adaptive benchmark runs.
					a.transcript.clearAttempt()
					id := "a"
					if a.transcript.closedAttempt == id {
						id = "b"
					}
					a.transcript.acceptChunk(id, 0, chunk, nil)
					a.chatRows()
					return id
				}
				attempt := seed()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					index := i%512 + 1
					if index == 1 && i > 0 {
						b.StopTimer()
						attempt = seed()
						b.StartTimer()
					}
					a.transcript.acceptChunk(attempt, index, chunk, nil)
					rows := a.chatRows()
					tail := rows[len(rows)-1].messages
					if len(rows) != size+2 || len(tail) != 1 || len(tail[0].Text) != (index+1)*len(chunk.Text) {
						b.Fatal("lost live delta or history")
					}
				}
			})
		}
	}
}

// Isolate incremental text accumulation from chat projection and rendering.
func BenchmarkChatLongDelta(b *testing.B) {
	const count = 2048
	chunk := streamChunk{Type: "text-delta", Text: "继续分析，"}
	want := strings.Repeat(chunk.Text, count)
	b.ReportAllocs()
	b.SetBytes(int64(len(want)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var tr transcript
		for j := 0; j < count; j++ {
			tr.acceptChunk("reply", j, chunk, nil)
		}
		if len(tr.rows) != 1 || tr.rows[0].Text != want {
			b.Fatal("accumulated reply differs from deltas")
		}
	}
}

// Model the unchanged document and plain-text reads made by the composer
// during redraws (for example while a different part of the view streams).
func BenchmarkChatDraftReads(b *testing.B) {
	for _, lines := range []int{1, 512} {
		b.Run(strconv.Itoa(lines), func(b *testing.B) {
			text := strings.Repeat("请检查这段改动，保留文件里的注释。\n", lines)
			a := &desktop{draft: text}
			a.composerDraftDocument()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				a.composerDraftDocument()
				for j := 0; j < 3; j++ {
					if a.composerDraftText() != text {
						b.Fatal("stale draft")
					}
				}
			}
		})
	}
}
