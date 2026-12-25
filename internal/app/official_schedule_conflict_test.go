package app

import (
	"encoding/json"
	"strings"
	"testing"
)

// Catalog notifications can arrive while an edit is open. The UI must submit
// the version the user actually read and preserve the draft after rejection.
func TestScheduleCatalogRefreshCannotAdvanceDirtyEditRevision(t *testing.T) {
	record := scheduleRecord{ID: "task", Kind: "every", Title: "Read", Prompt: "check", EverySeconds: 3600, UpdatedAt: "old"}
	a := &desktop{}
	a.schedule.ProjectPath = a.project.Path
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: record, Status: "active"}}
	a.schedule.Detail = &record
	a.schedule.SelectedID = record.ID
	a.schedule.Form = scheduleFormFromRecord(record, "")
	a.schedule.Form.Title = "My unsaved edit"
	a.schedule.Dirty = true
	var editRequest map[string]any
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch method {
		case "catalog":
			done(json.RawMessage(`[{"id":"task","kind":"every","title":"External update","prompt":"check","everySeconds":3600,"updatedAt":"new","target":{"kind":"new","create":{}},"status":"active"}]`), nil)
		case "edit":
			editRequest = args[0].(map[string]any)
			done(json.RawMessage(`{"code":"schedule_conflict"}`), nil)
		default:
			t.Fatalf("unexpected request %s.%s", service, method)
		}
	}
	a.scheduleRefreshCatalog()
	if a.schedule.Form.Title != "My unsaved edit" || a.schedule.Form.UpdatedAt != "old" || a.schedule.Detail.UpdatedAt != "old" {
		t.Fatal("catalog refresh replaced the user's draft/read revision")
	}
	a.scheduleSave(record)
	if editRequest["expectedUpdatedAt"] != "old" || !a.schedule.Dirty || a.schedule.Form.Title != "My unsaved edit" {
		t.Fatalf("conflict erased the draft or silently used the newer version: %#v / %+v", editRequest, a.schedule.Form)
	}
	if !strings.Contains(a.schedule.Error, "其他地方更新") || len(a.schedule.Catalog) != 1 {
		t.Fatalf("conflict was not visible or removed the task: %+v", a.schedule)
	}
}

func TestScheduleDeleteConflictKeepsTaskAndConfirmation(t *testing.T) {
	record := scheduleRecord{ID: "task", Kind: "every", Title: "Read", Prompt: "check", EverySeconds: 3600, UpdatedAt: "read"}
	a := &desktop{}
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: record, Status: "paused"}}
	a.schedule.Detail = &record
	a.schedule.SelectedID, a.schedule.ConfirmID = "task", "task"
	a.schedule.Catalog[0].UpdatedAt = "externally-updated"
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch method {
		case "edit":
			request := args[0].(map[string]any)
			if request["expectedUpdatedAt"] != "read" || request["action"] != "delete" {
				t.Fatalf("delete used an unread catalog revision: %#v", request)
			}
			done(json.RawMessage(`{"code":"schedule_conflict"}`), nil)
		case "catalog":
			done(json.RawMessage(`[{"id":"task","kind":"every","title":"Other edit","updatedAt":"externally-updated","status":"paused"}]`), nil)
		default:
			t.Fatalf("unexpected request %s.%s", service, method)
		}
	}
	a.scheduleDelete("task")
	if len(a.schedule.Catalog) != 1 || a.schedule.SelectedID != "task" || a.schedule.ConfirmID != "task" || a.schedule.Detail.UpdatedAt != "read" || a.schedule.Error == "" {
		t.Fatalf("delete conflict discarded read state or task: %+v", a.schedule)
	}
}
