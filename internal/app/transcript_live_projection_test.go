package app

import (
	"reflect"
	"slices"
	"testing"
)

// Build a fresh projection from the transcript without replacing the cache
// under test. The next delta must be able to reuse that same projection.
func checkLiveReplyProjection(t *testing.T, a *desktop) {
	t.Helper()
	got := a.chatRows()
	cache := a.transcript.chat
	want := a.buildChatRows(cache.mode, cache.finalOnly, cache.deferFold)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projected rows differ from a full rebuild: got %+v, want %+v", got, want)
	}
	if marks := chatTurnMarks(want); !slices.Equal(cache.marks, marks) {
		t.Fatalf("turn marks = %v, want %v", cache.marks, marks)
	}
}

func TestLiveReplyProjectionReusesPrefix(t *testing.T) {
	a := &desktop{}
	a.transcript.set([]transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "first"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "answer"},
		{ID: "3", Role: "user", Kind: "text", Text: "next"},
	})
	text := "开始"
	a.transcript.chunk("reply", 0, text)
	rows := a.chatRows()
	cache := a.transcript.chat
	if len(rows) != 4 || len(cache.marks) != 2 {
		t.Fatalf("unexpected initial projection: %d rows, marks %v", len(rows), cache.marks)
	}
	first, mark := &rows[0].messages[0], &cache.marks[0]
	for i, delta := range []string{"一段", " **Markdown", "**", "\n\n", "继续。"} {
		text += delta
		a.transcript.chunk("reply", i+1, delta)
		checkLiveReplyProjection(t, a)
		if a.transcript.chat != cache || &cache.rows[0] != &rows[0] || &cache.rows[0].messages[0] != first || &cache.marks[0] != mark {
			t.Fatalf("delta %d rebuilt the unchanged prefix or turn marks", i)
		}
		if got := cache.rows[3].messages[0].Text; got != text {
			t.Fatalf("delta %d: reply = %q, want %q", i, got, text)
		}
	}
}

func TestLiveReplyProjectionFallsBack(t *testing.T) {
	for _, name := range []string{"non-tail", "reasoning", "attachment", "hidden-tail"} {
		t.Run(name, func(t *testing.T) {
			a := &desktop{}
			tr := &a.transcript
			tr.chunk("reply", 0, "first")
			block := streamChunk{Type: "text-delta", Index: 1, Text: "second"}
			if name == "reasoning" {
				block.Type = "reasoning-delta"
			}
			tr.acceptChunk("reply", 1, block, nil)
			switch name {
			case "non-tail":
				block.Index = 0
			case "attachment":
				tr.rows[1].Attachments = []attachmentRecord{{Name: "image.png"}}
			case "hidden-tail":
				// The visible tail is also live text, but belongs to block zero.
				tr.rows[1].System = &systemPromptRecord{}
			}
			old := a.chatRows()
			tail := &old[len(old)-1].messages[0]
			before := tail.Text
			block.Text = " delta"
			tr.acceptChunk("reply", 2, block, nil)
			if tr.chat != nil || tail.Text != before {
				t.Fatal("delta patched an ineligible cached row")
			}
			checkLiveReplyProjection(t, a)
		})
	}
}

func TestLiveReplyProjectionSwitchesAttempts(t *testing.T) {
	a := &desktop{}
	tr := &a.transcript
	tr.chunk("first", 0, "old")
	old := a.chatRows()
	tr.clearAttempt()
	tr.chunk("second", 0, "new")
	if tr.chat != nil {
		t.Fatal("new attempt retained the old projection")
	}
	checkLiveReplyProjection(t, a)
	tr.chunk("first", 1, "stale")
	tr.chunk("second", 1, " reply")
	checkLiveReplyProjection(t, a)
	rows := a.chatRows()
	if len(rows) != 1 || rows[0].messages[0].Text != "new reply" || old[0].messages[0].Text != "old" {
		t.Fatalf("reply crossed attempts: old %+v, current %+v", old, rows)
	}
}
