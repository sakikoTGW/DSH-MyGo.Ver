package app

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// Verify the installed SDK and the desktop's fallback providers together.
func hostServicesClient(t *testing.T, administration bool, cwd string) (*dsh.Client, context.Context) {
	t.Helper()
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtimeRoot == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to exercise the installed Host services")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	state := t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{
		RuntimeRoot: runtimeRoot, StateDir: state, ManagementStateDir: state,
		WorkingDirectory: cwd, Administration: administration,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	return client, ctx
}

// A Session with no card yet has an empty view; an unknown card is refused by
// act and describe instead of reporting a phase or catalog entry it never read.
func TestHostActionCardRoutesOnInstalledSDK(t *testing.T) {
	cwd := t.TempDir()
	client, ctx := hostServicesClient(t, false, cwd)
	session, err := client.Create(ctx, cwd)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := client.Call(ctx, "actionCards", "view", session.ID)
	if err != nil {
		t.Fatalf("actionCards/view: %v", err)
	}
	var view struct {
		Proposals map[string]json.RawMessage
		Decisions map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("decode view %s: %v", raw, err)
	}
	if len(view.Proposals) != 0 || len(view.Decisions) != 0 {
		t.Fatalf("fresh Session view = %s", raw)
	}
	var payload map[string]any
	acted, err := client.Call(ctx, "actionCards", "act", session.ID, "no-such-card", "dismiss", payload)
	if err != nil {
		t.Fatalf("actionCards/act: %v", err)
	}
	var result struct{ Status, Reason string }
	if err := json.Unmarshal(acted, &result); err != nil {
		t.Fatalf("decode act %s: %v", acted, err)
	}
	if result.Status != "refused" {
		t.Fatalf("unknown card act = %s", acted)
	}
	described, err := client.Call(ctx, "pluginRecommendations", "describe", session.ID, "no-such-card")
	if err != nil {
		t.Fatalf("pluginRecommendations/describe: %v", err)
	}
	var recommendation struct{ Status, Reason string }
	if err := json.Unmarshal(described, &recommendation); err != nil {
		t.Fatalf("decode describe %s: %v", described, err)
	}
	if recommendation.Status != "refused" || recommendation.Reason == "" {
		t.Fatalf("unknown card describe = %s", described)
	}
}

// The administration runtime forwards the connector account watch stream, so the
// Plugins page receives the real (here empty) registry baseline, and a command
// for an unregistered key is an error rather than a silent success.
func TestHostConnectorAccountsOnInstalledSDK(t *testing.T) {
	client, ctx := hostServicesClient(t, true, t.TempDir())
	deadline := time.After(30 * time.Second)
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-deadline:
			t.Fatal("no connector-accounts baseline frame arrived")
		case event, ok := <-client.Events():
			if !ok {
				t.Fatal("event stream closed before the connector baseline")
			}
			if event.Type != "connector-accounts" {
				continue
			}
			var frame struct {
				Accounts *[]json.RawMessage `json:"accounts"`
			}
			if err := json.Unmarshal(event.Raw, &frame); err != nil || frame.Accounts == nil {
				t.Fatalf("connector frame %s: %v", event.Raw, err)
			}
			if len(*frame.Accounts) != 0 {
				t.Fatalf("unregistered runtime reported accounts: %s", event.Raw)
			}
			if _, err := client.Call(ctx, "connectorAccounts", "start", "no-such-connector", "connect"); err == nil {
				t.Fatal("start for an unregistered key succeeded")
			}
			return
		}
	}
}
