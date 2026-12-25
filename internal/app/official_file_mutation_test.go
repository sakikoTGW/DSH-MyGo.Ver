package app

import (
	"encoding/json"
	"testing"
)

// TestApplyPatchRecordsDiffs proves a patch call's applied diff comes from the
// result metadata even though its arguments are a raw patch, not JSON fields.
func TestApplyPatchRecordsDiffs(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"tool/call","data":{"callId":"c1","name":"apply_patch","arguments":"*** Begin Patch\n*** Update File: a.go\n@@\n-old\n+new\n*** End Patch"}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"tool/result","data":{"callId":"c1","message":{"role":"tool","toolCallId":"c1","content":[{"type":"text","text":"patched"}]},"meta":{"diffs":[{"path":"a.go","oldText":"old","newText":"new"}]}}}`))

	if len(tr.rows) != 1 || tr.rows[0].Tool == nil {
		t.Fatalf("rows = %+v", tr.rows)
	}
	tool := tr.rows[0].Tool
	if len(tool.Diffs) != 1 || tool.Diffs[0].Path != "a.go" {
		t.Fatalf("diffs = %+v", tool.Diffs)
	}
	if tool.Path != "a.go" {
		t.Errorf("path = %q, want the diff's path", tool.Path)
	}
}

// TestStrReplaceEditorRecordsDiffs covers the other mutation tool the file card
// treats like write/edit.
func TestStrReplaceEditorRecordsDiffs(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"tool/call","data":{"callId":"c2","name":"str_replace_editor","arguments":"{\"path\":\"b.go\",\"old_str\":\"x\",\"new_str\":\"y\"}"}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"tool/result","data":{"callId":"c2","message":{"role":"tool","toolCallId":"c2","content":[{"type":"text","text":"done"}]},"meta":{"diffs":[{"path":"b.go","oldText":"x","newText":"y"}]}}}`))
	if len(tr.rows) != 1 || tr.rows[0].Tool == nil || len(tr.rows[0].Tool.Diffs) != 1 {
		t.Fatalf("rows = %+v", tr.rows)
	}
}
