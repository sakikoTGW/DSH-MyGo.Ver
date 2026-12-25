package app

import (
	"encoding/json"
	"testing"
)

// TestManualCompactionMergesIntoCommand proves a /compact command and its
// compaction checkpoint become one manual-compaction row, not two markers.
func TestManualCompactionMergesIntoCommand(t *testing.T) {
	var tr transcript
	apply := func(raw string) {
		if !tr.applyDurable(json.RawMessage(raw)) {
			t.Fatalf("event not applied: %s", raw)
		}
	}
	apply(`{"seq":1,"type":"command/run","data":{"commandId":"c1","name":"compact"}}`)
	apply(`{"seq":2,"type":"compaction/start","data":{"compactionId":"k1","sourceCommandId":"c1"}}`)
	apply(`{"seq":3,"type":"compaction/summary","data":{"compactionId":"k1","sourceCommandId":"c1","summary":[{"type":"text","text":"摘要"}],"shadowedSeqs":[1,2],"shadowedTokenCount":300}}`)
	apply(`{"seq":4,"type":"user/message","surfaceOp":{"op":"replace"},"data":{"role":"user","source":{"kind":"compact-checkpoint","compactionId":"k1","sourceCommandId":"c1"},"content":[]}}`)

	if len(tr.rows) != 1 {
		t.Fatalf("rows = %+v, want one manual-compaction row", tr.rows)
	}
	row := tr.rows[0]
	if row.Kind != "manual-compaction" || row.Command == nil || row.Compaction == nil {
		t.Fatalf("row = %+v", row)
	}
	if row.Compaction.Summary != "摘要" || row.Compaction.ShadowedCount == nil || *row.Compaction.ShadowedCount != 2 {
		t.Fatalf("compaction = %+v", row.Compaction)
	}
	if tr.rows[0].ID != "command:c1" {
		t.Fatalf("id = %q, want the command row", tr.rows[0].ID)
	}
}

// TestManualCompactionSurvivesDone proves the command's done event, which lands
// after the checkpoint, keeps the merged row a manual compaction.
func TestManualCompactionSurvivesDone(t *testing.T) {
	var tr transcript
	apply := func(raw string) {
		tr.applyDurable(json.RawMessage(raw))
	}
	apply(`{"seq":1,"type":"command/run","data":{"commandId":"c1","name":"compact"}}`)
	apply(`{"seq":2,"type":"compaction/start","data":{"compactionId":"k1","sourceCommandId":"c1"}}`)
	apply(`{"seq":3,"type":"compaction/summary","data":{"compactionId":"k1","sourceCommandId":"c1","summary":[{"type":"text","text":"摘要"}],"shadowedSeqs":[1],"shadowedTokenCount":10}}`)
	apply(`{"seq":4,"type":"user/message","surfaceOp":{"op":"replace"},"data":{"role":"user","source":{"kind":"compact-checkpoint","compactionId":"k1","sourceCommandId":"c1"},"content":[]}}`)
	apply(`{"seq":5,"type":"command/done","data":{"commandId":"c1","kind":"success","text":"compacted"}}`)

	if len(tr.rows) != 1 {
		t.Fatalf("rows = %+v", tr.rows)
	}
	row := tr.rows[0]
	if row.Kind != "manual-compaction" || row.Compaction == nil {
		t.Fatalf("row = %+v, want the merged manual compaction", row)
	}
	if row.Command == nil || row.Command.Status != "success" {
		t.Fatalf("command = %+v", row.Command)
	}
}

func TestAutomaticCompactionStillMarks(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"compaction/start","data":{"compactionId":"k2","turn":null}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"user/message","surfaceOp":{"op":"replace"},"data":{"role":"user","source":{"kind":"compact-checkpoint","compactionId":"k2"},"content":[]}}`))
	if len(tr.rows) != 1 || tr.rows[0].Kind != "compaction" {
		t.Fatalf("rows = %+v", tr.rows)
	}
}
