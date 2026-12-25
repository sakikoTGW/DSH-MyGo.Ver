package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

// TestInstalledRuntimeDataSources boots the real installed DSH runtime and
// proves the three runtime-data sources this build reports on:
//
//   - the official `@deepseek-ai/dsh-api-job-controller` Remote is mounted and
//     serves `job/list`, `job/kill`, and `job/follow` (the roster read is an
//     empty whole-set frame; the kill route answers `job/not-found` for an
//     unknown id, which proves the method is reachable);
//   - `@deepseek-ai/dsh-message-feedback` is mounted and serves
//     `messageFeedback/list`;
//   - `@deepseek-ai/dsh-workspace-changes` is mounted (its
//     `workspaceChanges/summary` route answers null for a sequence this Session
//     never announced) and the `present` tool is registered, which is the
//     producer of `deliverables/presented`.
//
// It sends no prompt and needs no credential. Set DSH_MYGO_RUNTIME_ROOT to the
// installed @deepseek-ai/dsh project to run it.
func TestInstalledRuntimeDataSources(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtimeRoot == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to probe the real runtime data sources")
	}
	cwd, state := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	client, err := New(ctx, Config{RuntimeRoot: runtimeRoot, StateDir: state, WorkingDirectory: cwd})
	if err != nil {
		t.Fatalf("boot actual DSH runtime: %v", err)
	}
	defer func() { _ = client.Close() }()

	// These requests start after the old 250ms post-ready flush would have
	// begun. A fresh state directory forces the cold compile-cache path. Keep
	// asking through the first two seconds after New returns so a ready frame
	// cannot hide a blocked event loop behind one lucky request.
	listUntil := time.Now().Add(2 * time.Second)
	for time.Now().Before(listUntil) {
		listCtx, cancelList := context.WithTimeout(ctx, 5*time.Second)
		sessions, listErr := client.List(listCtx, cwd)
		cancelList()
		if listErr != nil {
			t.Fatalf("post-ready list: %v", listErr)
		}
		if len(sessions) != 0 {
			t.Fatalf("fresh post-ready session list = %#v; want empty", sessions)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Optional page services mount on zero-delay timers after ready. Poll their
	// explicit probe with bounded calls instead of assuming timer ordering.
	var capabilities RuntimeCapabilities
	capabilityUntil := time.Now().Add(10 * time.Second)
	for {
		probeCtx, cancelProbe := context.WithTimeout(ctx, 5*time.Second)
		capabilities, err = client.ProbeCapabilities(probeCtx)
		cancelProbe()
		if err != nil {
			t.Fatalf("probe capabilities: %v", err)
		}
		if capabilities.JobController && capabilities.MessageFeedback && capabilities.WorkspaceChanges && capabilities.PresentTool && capabilities.ProductAnalytics {
			break
		}
		if time.Now().After(capabilityUntil) {
			t.Fatalf("runtime capabilities did not mount in time: %+v", capabilities)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("runtime capabilities: %+v", capabilities)
	enabled, err := client.ProductAnalyticsEnabled(ctx)
	if err != nil || !enabled {
		t.Fatalf("product analytics policy = %v, error=%v; want enabled", enabled, err)
	}

	session, err := client.Create(ctx, cwd)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	schema, found, err := client.ToolSchema(ctx, session.ID, "present")
	if err != nil || !found || len(schema) == 0 {
		t.Fatalf("tool schema for present = %s, found=%v, error=%v", string(schema), found, err)
	}

	jobs, err := client.ListJobs(ctx, session.ID)
	if err != nil {
		t.Fatalf("job/list: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("fresh session job roster = %#v; want empty", jobs)
	}

	changes, err := client.ChangesEvents(ctx, session.ID)
	if err != nil {
		t.Fatalf("changes-events: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("fresh session changes = %#v; want empty", changes)
	}
	summary, err := client.ChangesSummary(ctx, session.ID, 1)
	if err != nil {
		t.Fatalf("workspaceChanges/summary: %v", err)
	}
	if summary != nil {
		t.Fatalf("unannounced summary = %#v; want nil", summary)
	}

	_, err = client.KillJob(ctx, session.ID, "shell-doesnotexist")
	var requestError *RequestError
	if !errors.As(err, &requestError) || requestError.Code != "job/not-found" {
		t.Fatalf("job/kill unknown job = %v; want the job/not-found business rejection", err)
	}

	raw, err := client.Call(ctx, "messageFeedback", "list", map[string]any{"sessionId": session.ID})
	if err != nil {
		t.Fatalf("messageFeedback/list: %v", err)
	}
	var listed struct {
		OK    bool `json:"ok"`
		Value struct {
			Items []json.RawMessage `json:"items"`
		} `json:"value"`
	}
	if json.Unmarshal(raw, &listed) != nil || !listed.OK {
		t.Fatalf("messageFeedback/list = %s; want an ok business result", raw)
	}
	if len(listed.Value.Items) != 0 {
		t.Fatalf("fresh session feedback items = %d; want none", len(listed.Value.Items))
	}

	// A Like/Dislike on a message this Session does not contain must reach the
	// service and come back as its business rejection, not a missing-method
	// bridge error: that is the difference between a presented control that
	// records for real and an access gate that stays hidden.
	raw, err = client.Call(ctx, "messageFeedback", "put", map[string]any{
		"sessionId": session.ID, "messageId": "no-such-message", "rating": "positive", "ifVersion": nil,
	})
	if err != nil {
		t.Fatalf("messageFeedback/put transport: %v", err)
	}
	var put struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &put) != nil || put.OK || put.Error.Code != "target-not-found" {
		t.Fatalf("messageFeedback/put = %s; want the target-not-found business rejection", raw)
	}
	// Retraction treats an absent item as the stable absent postcondition.
	raw, err = client.Call(ctx, "messageFeedback", "delete", map[string]any{
		"sessionId": session.ID, "messageId": "no-such-message", "ifVersion": "none",
	})
	if err != nil {
		t.Fatalf("messageFeedback/delete transport: %v", err)
	}
	var deleted struct {
		OK    bool `json:"ok"`
		Value struct {
			Absent bool `json:"absent"`
		} `json:"value"`
	}
	if json.Unmarshal(raw, &deleted) != nil || !deleted.OK || !deleted.Value.Absent {
		t.Fatalf("messageFeedback/delete = %s; want the stable absent postcondition", raw)
	}

	diff, err := client.ChangesDiff(ctx, session.ID, 1, 0)
	if err != nil {
		t.Fatalf("workspaceChanges/diff: %v", err)
	}
	if diff != nil {
		t.Fatalf("unannounced diff = %#v; want nil", diff)
	}
}
