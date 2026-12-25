package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// Use temporary homes, no model calls, and only a synthetic credential.
func TestWorkspaceIsolationInstalledSDK(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to exercise the installed SDK")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	// Seed A with the previous standalone administration Host. Reopen both
	// workspaces with the desktop's unified configuration, one at a time.
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	a := &desktop{stateDir: t.TempDir(), runtimeDir: root, node: node, isolateWorkspaces: true, permissionMode: "read-only"}
	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		if output, err := exec.CommandContext(ctx, "git", "-c", "init.templateDir=", "init", "--quiet", dir).CombinedOutput(); err != nil {
			t.Fatalf("initialize test workspace: %v %s", err, output)
		}
	}
	const ref = "MYGO_TEST_ISOLATION_CREDENTIAL"
	start := func(path string, admin bool) *dsh.Client {
		t.Helper()
		client, err := dsh.New(ctx, a.workspaceHostConfig(path, admin))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	call := func(client *dsh.Client, service, method string, args ...any) json.RawMessage {
		t.Helper()
		raw, err := client.AdminCall(ctx, service, method, args...)
		if err != nil {
			t.Fatalf("%s.%s: %v", service, method, err)
		}
		return raw
	}
	configured := func(c *dsh.Client) bool {
		var state map[string]struct{ Configured bool }
		if err := json.Unmarshal(call(c, "credentials", "describe", []string{ref}), &state); err != nil {
			t.Fatal(err)
		}
		if _, ok := state[ref]; !ok {
			t.Fatal("missing fixture credential state")
		}
		return state[ref].Configured
	}
	theme := func(c *dsh.Client) (string, int64) {
		var settings settingsDescribeView
		if err := json.Unmarshal(call(c, "settings", "describe"), &settings); err != nil {
			t.Fatal(err)
		}
		for _, row := range settings.Namespaces {
			if row.NS == "ui-theme" {
				var value struct{ Preference string }
				if err := json.Unmarshal(row.Value, &value); err != nil {
					t.Fatal(err)
				}
				return value.Preference, row.Revision
			}
		}
		t.Fatal("missing theme namespace")
		return "", 0
	}
	admin := start(first, true)
	initial, revision := theme(admin)
	choice := "dark"
	if initial == choice {
		choice = "light"
	}
	call(admin, "settings", "update", "ui-theme", map[string]any{"preference": choice}, revision)
	call(admin, "credentials", "set", ref, "isolated-fixture-only")
	if got, _ := theme(admin); got != choice || !configured(admin) {
		t.Fatal("workspace A write not visible")
	}
	_ = admin.Close()
	t.Log("A saved an SDK setting and a synthetic credential")
	project := start(first, false)
	if value, _ := theme(project); value != choice || !configured(project) {
		t.Fatal("A unified Host lost the legacy theme or credential")
	}
	if _, err := project.Call(ctx, "settings", "describe"); err == nil {
		t.Fatal("non-management operation accessed settings")
	}
	if _, err := project.AdminCall(ctx, "schedule", "catalog"); err == nil {
		t.Fatal("management operation accessed project schedules")
	}
	if _, err := project.Call(ctx, "schedule", "catalog"); err != nil {
		t.Fatal(err)
	}
	if _, err := project.AdminCallValue(ctx, "pluginManager", "listPlugins"); err != nil {
		t.Fatalf("plugin-facing management call: %v", err)
	}
	call(project, "credentials", "unset", ref)
	if configured(project) {
		t.Fatal("unified Host could not remove its own synthetic credential")
	}
	call(project, "credentials", "set", ref, "unified-fixture-only")
	session, err := project.Create(ctx, first)
	if err != nil || session.ID == "" {
		t.Fatalf("create A session: %v", err)
	}
	if rows, err := project.List(ctx, first); err != nil || len(rows) == 0 {
		t.Fatalf("A has no session: %v", err)
	}
	_ = project.Close()
	t.Log("A project read its own credential and created a session")
	other := start(second, false)
	if value, _ := theme(other); value != initial || configured(other) {
		t.Fatal("A credential or settings leaked into B unified Host")
	}
	for _, cwd := range []string{first, second} {
		rows, err := other.List(ctx, cwd)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == session.ID {
				t.Fatal("A session leaked into B")
			}
		}
	}
	_ = other.Close()
	t.Log("B had no A credential, setting or session, even querying A's cwd")
	reopened := start(first, false)
	if value, _ := theme(reopened); value != choice || !configured(reopened) {
		t.Fatal("A lost its settings or credential after switching back")
	}
	if rows, err := reopened.List(ctx, first); err != nil || len(rows) != 1 || rows[0].ID != session.ID {
		t.Fatalf("A session did not survive switch: %v", err)
	}
}
