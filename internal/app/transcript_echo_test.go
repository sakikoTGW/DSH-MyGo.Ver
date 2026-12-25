package app

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestTranscriptQueuedEchoIdentitySurvivesIdenticalPrompts(t *testing.T) {
	var tr transcript
	first := tr.echo("检查这个", []attachmentRecord{{Name: "A.png", Type: "image"}})
	second := tr.echo("检查这个", nil)
	rpc := tr.echoRPCID(second)
	if rpc == "" || rpc == tr.echoRPCID(first) || !tr.editEcho(rpc, "只改第二条") ||
		tr.rows[0].Text != "检查这个" || tr.rows[1].Text != "只改第二条" {
		t.Fatalf("editing the second prompt changed the wrong row: %+v", tr.rows)
	}
	if !tr.dropQueuedEcho(rpc) || len(tr.rows) != 1 || tr.rows[0].ID != first || tr.rows[0].Attachments[0].Name != "A.png" {
		t.Fatalf("removing the second prompt lost the image: %+v", tr.rows)
	}
	tr.set(nil)
	tr.echo("", []attachmentRecord{{Name: "B.png", Type: "image"}})
	image := tr.echo("", []attachmentRecord{{Name: "C.png", Type: "image"}})
	if tr.dropQueuedEcho(rpc) || tr.dropQueuedEcho("") || !tr.dropQueuedEcho(tr.echoRPCID(image)) ||
		len(tr.rows) != 1 || tr.rows[0].Attachments[0].Name != "B.png" {
		t.Fatalf("a late callback or empty prompt removed the wrong image: %+v", tr.rows)
	}
}

func TestTranscriptDurableRPCSettlesOnlyItsOwnEcho(t *testing.T) {
	var tr transcript
	first := tr.echo("same", nil)
	second := tr.echo("same", nil)
	settle := func(seq int, rpc string) {
		t.Helper()
		event := fmt.Sprintf(`{"seq":%d,"type":"user/message","data":{"role":"user","source":{"kind":"user","rpcId":%q},"content":[{"type":"text","text":"same"}]}}`, seq, rpc)
		if !tr.applyDurable(json.RawMessage(event)) {
			t.Fatal("user event was not applied")
		}
	}
	settle(1, "other-client")
	if len(tr.echoes) != 2 {
		t.Fatal("another client's message consumed a local echo")
	}
	settle(2, tr.echoRPCID(second))
	if len(tr.echoes) != 1 || tr.echoes[0].id != first || tr.dropQueuedEcho("other-client") {
		t.Fatalf("out-of-order reply matched by text: %+v", tr.echoes)
	}
	settle(3, tr.echoRPCID(first))
	if len(tr.echoes) != 0 || len(tr.rows) != 3 {
		t.Fatalf("unexpected final transcript: %+v", tr.rows)
	}
}

// TestTranscriptEchoReplacedByDurable proves a sent message shows at once and
// the durable user/message takes its place, one row either way.
func TestTranscriptEchoReplacedByDurable(t *testing.T) {
	var tr transcript
	tr.echo("hello", nil)
	if len(tr.rows) != 1 || tr.rows[0].Role != "user" || !tr.rows[0].Live || tr.rows[0].ID != "echo:1" {
		t.Fatalf("echo row = %+v", tr.rows)
	}
	if !tr.applyDurable(json.RawMessage(`{"seq":7,"type":"user/message","data":{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"hello"}]}}`)) {
		t.Fatal("durable user/message was not applied")
	}
	if len(tr.rows) != 1 {
		t.Fatalf("rows after settle = %+v", tr.rows)
	}
	if row := tr.rows[0]; row.ID != "7" || row.Live {
		t.Fatalf("settled row = %+v, want the durable seq row", row)
	}
}

// TestTranscriptEchoFallsBackToOldest covers a queued send whose durable text
// differs (trims or rewrites): the oldest pending row still goes away.
func TestTranscriptEchoFallsBackToOldest(t *testing.T) {
	var tr transcript
	tr.echo("first", nil)
	tr.echo("second", nil)
	tr.settleEcho("something else")
	if len(tr.rows) != 1 || tr.rows[0].Text != "second" {
		t.Fatalf("rows = %+v, want the second echo kept", tr.rows)
	}
}

// TestTranscriptDropEcho removes a refused send without touching the flow.
func TestTranscriptDropEcho(t *testing.T) {
	var tr transcript
	tr.echo("before", nil)
	id := tr.echo("refused", nil)
	tr.echo("after", nil)
	tr.dropEcho(id)
	if len(tr.rows) != 2 || tr.rows[0].Text != "before" || tr.rows[1].Text != "after" {
		t.Fatalf("rows = %+v", tr.rows)
	}
}

// TestTranscriptQueuedEchoEditAndDrop keeps the optimistic sent row aligned
// with the QueueDock: an edit preserves position, attachments and identity;
// a removal drops the row before a durable message can replace it.
func TestTranscriptQueuedEchoEditAndDrop(t *testing.T) {
	var tr transcript
	tr.echo("first", nil)
	editedID := tr.echo("  queued  ", []attachmentRecord{{ID: "a1", Name: "shot.png", Type: "image"}})
	tr.echo("queued", nil)
	rpcID := tr.echoRPCID(editedID)
	if !tr.editEcho(rpcID, "  edited  ") {
		t.Fatal("queued echo edit did not find the matching row")
	}
	if len(tr.rows) != 3 || tr.rows[1].ID != editedID || tr.rows[1].Text != "edited" ||
		!tr.rows[1].Live || len(tr.rows[1].Attachments) != 1 || tr.rows[1].Attachments[0].Name != "shot.png" {
		t.Fatalf("edited echo row = %+v", tr.rows)
	}
	if !tr.dropQueuedEcho(rpcID) {
		t.Fatal("queued echo removal did not find the matching row")
	}
	if len(tr.rows) != 2 || tr.rows[0].ID != "echo:1" || tr.rows[0].Text != "first" ||
		tr.rows[1].ID != "echo:3" || tr.rows[1].Text != "queued" {
		t.Fatalf("rows after queued removal = %+v", tr.rows)
	}
	if tr.editEcho("missing", "unused") || tr.dropQueuedEcho("missing") {
		t.Fatal("an unknown queued message changed a pending echo")
	}
}

// TestTranscriptEditedEchoIsSettledByDurable keeps the eventual durable
// user/message matched to the row after an inbox edit renamed its text.
func TestTranscriptEditedEchoIsSettledByDurable(t *testing.T) {
	var tr transcript
	id := tr.echo("queued", nil)
	if !tr.editEcho(tr.echoRPCID(id), "edited") {
		t.Fatal("queued echo edit failed")
	}
	if !tr.applyDurable(json.RawMessage(`{"seq":7,"type":"user/message","data":{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"edited"}]}}`)) {
		t.Fatal("durable user/message was not applied")
	}
	if len(tr.rows) != 1 || tr.rows[0].ID != "7" || tr.rows[0].Text != "edited" {
		t.Fatalf("rows after edit and durable message = %+v", tr.rows)
	}
	if len(tr.echoes) != 0 {
		t.Fatalf("edited echo was not settled: %+v", tr.echoes)
	}
}
