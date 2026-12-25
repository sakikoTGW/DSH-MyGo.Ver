package dsh

import (
	"encoding/json"
	"testing"
)

// This exercises the installed SDK and the native dispatcher together. No model
// request is needed: all occurrences are an hour away in an isolated test Host.
func TestInstalledSDKScheduleEditAndReadback(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	cfg.Administration = false
	client := sdkTestClient(t, ctx, cfg)
	_, err := client.Create(ctx, cfg.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	created := sdkCall[map[string]any](t, ctx, client, "schedule", "create", map[string]any{
		"title": "Before", "prompt": "Isolated contract regression",
		"timing": map[string]any{"kind": "every", "every_seconds": 3600},
		"target": map[string]any{"kind": "new", "create": map[string]any{"cwd": cfg.WorkingDirectory}},
	})
	id, ok := created["id"].(string)
	if !ok || id == "" {
		t.Fatalf("create returned no durable task: %v", created)
	}
	list := sdkCall[struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}](t, ctx, client, "schedule", "list", map[string]any{"limit": 1, "offset": 0})
	if len(list.Items) != 1 || list.Items[0]["id"] != id || list.Total != 1 {
		t.Fatalf("Host list did not return its task page: %+v", list)
	}
	updated := sdkCall[map[string]any](t, ctx, client, "schedule", "edit", map[string]any{
		"id": id, "action": "update", "expectedUpdatedAt": created["updatedAt"],
		"patch": map[string]any{"title": "After", "prompt": "Saved through the current SDK"},
	})
	if updated["id"] != id || updated["title"] != "After" || updated["prompt"] != "Saved through the current SDK" {
		t.Fatalf("edit did not return the updated catalog entry: %v", updated)
	}
	read := sdkCall[map[string]any](t, ctx, client, "schedule", "view", map[string]any{"id": id})
	if read["title"] != "After" || read["updatedAt"] != updated["updatedAt"] {
		t.Fatalf("saved edit did not read back: %v", read)
	}
	for _, action := range []string{"update", "delete"} {
		request := map[string]any{"id": id, "action": action, "expectedUpdatedAt": "2000-01-01T00:00:00.000Z"}
		if action == "update" {
			request["patch"] = map[string]any{"title": "Stale"}
		}
		result := sdkCall[map[string]any](t, ctx, client, "schedule", "edit", request)
		if result["code"] != "schedule_conflict" {
			t.Fatalf("stale %s was not refused: %v", action, result)
		}
	}
	paused := sdkCall[map[string]any](t, ctx, client, "schedule", "edit", map[string]any{
		"id": id, "action": "update", "expectedUpdatedAt": updated["updatedAt"],
		"patch": map[string]any{"active": false},
	})
	if paused["status"] != "paused" || paused["title"] != "After" {
		t.Fatalf("pause changed unrelated saved task content: %v", paused)
	}
	deleted := sdkCall[map[string]any](t, ctx, client, "schedule", "edit", map[string]any{
		"id": id, "action": "delete", "expectedUpdatedAt": paused["updatedAt"],
	})
	if deleted["deleted"] != true {
		t.Fatalf("delete was not acknowledged: %v", deleted)
	}
	missing := sdkCall[map[string]any](t, ctx, client, "schedule", "view", map[string]any{"id": id})
	if missing["code"] != "schedule_not_found" {
		t.Fatalf("deleted task still reads back: %v", missing)
	}
	catalog := sdkCall[[]json.RawMessage](t, ctx, client, "schedule", "catalog")
	if len(catalog) != 0 {
		t.Fatalf("deleted task remains in the Host catalog: %s", catalog)
	}
}
