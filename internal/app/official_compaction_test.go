package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestCompactionCheckpointCommitsRow proves a compaction's lifecycle plus its
// checkpoint become one compacted marker with the summary text and counts.
func TestCompactionCheckpointCommitsRow(t *testing.T) {
	var tr transcript
	apply := func(raw string) {
		if !tr.applyDurable(json.RawMessage(raw)) {
			t.Fatalf("event not applied: %s", raw)
		}
	}
	apply(`{"seq":10,"type":"compaction/start","data":{"compactionId":"c1","turn":null}}`)
	apply(`{"seq":11,"type":"compaction/summary","data":{"compactionId":"c1","summary":[{"type":"text","text":"摘要正文"}],"shadowedSeqs":[1,2,3],"shadowedTokenCount":900,"provider":"p","model":"m"}}`)
	apply(`{"seq":12,"type":"compaction/end","data":{"compactionId":"c1","turn":null}}`)
	apply(`{"seq":13,"type":"user/message","surfaceOp":{"op":"replace","startSeq":1,"endSeq":9},"data":{"role":"user","source":{"kind":"compact-checkpoint","compactionId":"c1"},"content":[{"type":"text","text":"checkpoint"}]}}`)

	if len(tr.rows) != 1 {
		t.Fatalf("rows = %+v, want the compaction marker alone", tr.rows)
	}
	row := tr.rows[0]
	if row.Kind != "compaction" || row.Compaction == nil || row.ID != "compaction:c1" {
		t.Fatalf("row = %+v", row)
	}
	if row.Compaction.Summary != "摘要正文" {
		t.Errorf("summary = %q", row.Compaction.Summary)
	}
	if row.Compaction.ShadowedCount == nil || *row.Compaction.ShadowedCount != 3 {
		t.Errorf("shadowed count = %v", row.Compaction.ShadowedCount)
	}
	if row.Compaction.ShadowedTokens == nil || *row.Compaction.ShadowedTokens != 900 {
		t.Errorf("shadowed tokens = %v", row.Compaction.ShadowedTokens)
	}
	if row.Compaction.Status != "done" || row.Compaction.CheckpointSeq != 13 {
		t.Errorf("status = %q, seq = %d", row.Compaction.Status, row.Compaction.CheckpointSeq)
	}
}

// TestCompactionCheckpointWithoutStartStillMarks keeps a marker when the start
// event was outside the loaded window.
func TestCompactionCheckpointWithoutStartStillMarks(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"user/message","surfaceOp":{"op":"replace"},"data":{"role":"user","source":{"kind":"compact-checkpoint","compactionId":"c2"},"content":[]}}`))
	if len(tr.rows) != 1 || tr.rows[0].Compaction == nil || tr.rows[0].Compaction.ID != "c2" {
		t.Fatalf("rows = %+v", tr.rows)
	}
}

// TestCompactionSummaryText covers the parts that are known.
func TestCompactionSummaryText(t *testing.T) {
	count, tokens := 3, 900
	cases := []struct {
		record *compactionRecord
		want   string
	}{
		{&compactionRecord{ShadowedCount: &count, ShadowedTokens: &tokens}, "已压缩 3 条历史记录（约 900 tokens）"},
		{&compactionRecord{ShadowedCount: &count}, "已压缩 3 条历史记录"},
		{&compactionRecord{ShadowedTokens: &tokens}, "约 900 tokens"},
		{&compactionRecord{}, ""},
	}
	for _, tc := range cases {
		var got string
		ui.Render(func(c *ui.Context) { got = compactionSummaryText(c, tc.record) }, 10, 10, 1)
		if got != tc.want {
			t.Errorf("summary = %q, want %q", got, tc.want)
		}
	}
}
