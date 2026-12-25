package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestCommandLifecycleOneRow proves a command's run and done events keep one row
// whose status settles from the done event.
func TestCommandLifecycleOneRow(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"command/run","data":{"commandId":"c1","name":"compact","args":""}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"command/done","data":{"commandId":"c1","kind":"success","text":"done"}}`))
	if len(tr.rows) != 1 || tr.rows[0].Command == nil {
		t.Fatalf("rows = %+v", tr.rows)
	}
	record := tr.rows[0].Command
	if record.Name != "compact" || record.Status != "success" || record.Text != "done" || record.Seq != 1 {
		t.Fatalf("record = %+v", record)
	}
}

// TestCommandErrorSettles proves the error kind lands in the error state.
func TestCommandErrorSettles(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"command/run","data":{"commandId":"c2","name":"export","args":""}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"command/done","data":{"commandId":"c2","kind":"error","text":"boom"}}`))
	if tr.rows[0].Command.Status != "error" || tr.rows[0].Command.Text != "boom" {
		t.Fatalf("record = %+v", tr.rows[0].Command)
	}
}

// TestInheritedHistoryNewestOnly keeps one divider, anchored at the newest cut.
func TestInheritedHistoryNewestOnly(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"session/end-seed","data":{"inherited":true}}`))
	tr.applyDurable(json.RawMessage(`{"seq":9,"type":"session/end-seed","data":{"inherited":true}}`))
	if len(tr.rows) != 1 || tr.rows[0].Inherited == nil || tr.rows[0].ID != "inherited:9" {
		t.Fatalf("rows = %+v", tr.rows)
	}
	if tr.rows[0].Inherited.Seq != 9 {
		t.Fatalf("marker = %+v", tr.rows[0].Inherited)
	}
}

// TestInheritedHistoryIgnoresFalse keeps a non-inherited seed out of the flow.
func TestInheritedHistoryIgnoresFalse(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"session/end-seed","data":{"inherited":false}}`))
	if len(tr.rows) != 0 {
		t.Fatalf("rows = %+v", tr.rows)
	}
}

// TestCommandViewRenders builds the command row and the divider.
func TestCommandViewRenders(t *testing.T) {
	a := &desktop{}
	img := ui.Render(func(c *ui.Context) {
		a.commandView(c, transcriptMessage{ID: "command:c1", Command: &commandRecord{
			ID: "c1", Name: "compact", Status: "error", Text: "line one\nline two",
		}})
		a.inheritedHistoryView(c, transcriptMessage{ID: "inherited:9", Inherited: &inheritedRecord{Seq: 9}})
	}, 520, 120, 1)
	if img == nil {
		t.Fatal("command views rendered nothing")
	}
}
