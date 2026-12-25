package app

import (
	"encoding/json"
	"testing"
)

// TestScheduleSetActiveSendsPartialPatch proves the pause/resume toggle sends
// only the active flag through the official edit action, never the edit form
// (TaskDetail.tsx:286-292).
func TestScheduleSetActiveSendsPartialPatch(t *testing.T) {
	var record scheduleRecord
	if err := json.Unmarshal([]byte(`{"id":"task-1","kind":"every","title":"Check","prompt":"check","everySeconds":3600,"updatedAt":"2026-12-05T08:00:00.000Z","target":{"kind":"new","create":{}}}`), &record); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.schedule.SelectedID = record.ID
	var request map[string]any
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch method {
		case "edit":
			request = args[0].(map[string]any)
			done(json.RawMessage(`{"id":"task-1","kind":"every","title":"Check","prompt":"check","everySeconds":3600,"updatedAt":"2026-12-05T08:01:00.000Z","target":{"kind":"new","create":{}},"status":"paused"}`), nil)
		case "catalog":
			done(json.RawMessage(`[]`), nil)
		default:
			t.Fatalf("unexpected call %s.%s", service, method)
		}
	}
	a.scheduleSetActive(record, false)
	if request["action"] != "update" || request["expectedUpdatedAt"] != "2026-12-05T08:00:00.000Z" {
		t.Fatalf("edit request = %#v", request)
	}
	patch, ok := request["patch"].(map[string]any)
	if !ok || patch["active"] != false {
		t.Fatalf("patch = %#v, want only active=false", request["patch"])
	}
	if _, exists := patch["title"]; exists {
		t.Fatalf("the toggle sent the edit form: %#v", patch)
	}
	if a.schedule.Notice != "任务已暂停" {
		t.Fatalf("notice = %q", a.schedule.Notice)
	}
	if a.schedule.DetailStatus != "paused" {
		t.Fatalf("status = %q, want paused", a.schedule.DetailStatus)
	}
}
