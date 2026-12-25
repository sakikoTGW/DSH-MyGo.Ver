package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func sdkTestConfig(t *testing.T) (context.Context, Config) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to exercise the installed SDK")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	state := t.TempDir()
	working := t.TempDir()
	// Keep workspace-change snapshots inside this fixture rather than walking
	// up to the surrounding development repository and its unrelated edits.
	gitInit := exec.CommandContext(ctx, "git", "-c", "init.templateDir=", "init", "--quiet", working)
	gitInit.SysProcAttr = hiddenChildProcess()
	if output, err := gitInit.CombinedOutput(); err != nil {
		t.Fatalf("initialize isolated SDK workspace: %v (%s)", err, output)
	}
	return ctx, Config{RuntimeRoot: root, StateDir: state, ManagementStateDir: state, WorkingDirectory: working, Administration: true}
}

func sdkTestClient(t *testing.T, ctx context.Context, cfg Config) *Client {
	t.Helper()
	client, err := New(ctx, cfg)
	if err != nil {
		t.Fatalf("start installed SDK: %v", err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("SDK stderr: %s", client.stderrSummary())
		}
		if err := client.Close(); err != nil {
			t.Errorf("close installed SDK: %v", err)
		}
	})
	return client
}

func sdkCall[T any](t *testing.T, ctx context.Context, c *Client, service, method string, args ...any) T {
	t.Helper()
	raw, err := c.Call(ctx, service, method, args...)
	if err != nil {
		t.Fatalf("%s/%s: %v", service, method, err)
	}
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode %s/%s: %v", service, method, err)
	}
	return result
}

func sdkWait(t *testing.T, check func() bool, subject string) {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for !check() {
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", subject)
		case <-tick.C:
		}
	}
}

func sdkRequestError(t *testing.T, err error, code string) {
	t.Helper()
	var re *RequestError
	if !errors.As(err, &re) || re.Code != code {
		t.Fatalf("wanted error %s, got %v", code, err)
	}
}

func TestInstalledSDKAdministration(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	admin := sdkTestClient(t, ctx, cfg)
	projectCfg := cfg
	projectCfg.StateDir, projectCfg.Administration = t.TempDir(), false
	project := sdkTestClient(t, ctx, projectCfg)

	if evidence := os.Getenv("DSH_MYGO_SETTINGS_EVIDENCE"); evidence != "" {
		raw := sdkCall[json.RawMessage](t, ctx, admin, "settings", "describe")
		if err := os.WriteFile(evidence, append(raw, '\n'), 0o600); err != nil {
			t.Fatalf("write isolated official settings evidence: %v", err)
		}
	}
	state := sdkCall[map[string]any](t, ctx, admin, "account", "getState")
	if state["status"] != "signed-out" || state["attempt"] != nil {
		t.Fatalf("fresh account state = %v", state)
	}
	_, err := admin.Call(ctx, "account", "getSecret")
	sdkRequestError(t, err, "native/method-not-allowed")
	_, err = project.Call(ctx, "settings", "update", "ui-theme", map[string]any{"preference": "dark"})
	sdkRequestError(t, err, "native/wrong-runtime")

	type section struct {
		NS       string
		Revision int
		Value    map[string]any
	}
	getSection := func(c *Client, ns string) section {
		t.Helper()
		doc := sdkCall[struct {
			Writable   bool
			Namespaces []section
		}](t, ctx, c, "settings", "describe")
		if !doc.Writable {
			t.Fatal("official settings document is not writable")
		}
		for _, item := range doc.Namespaces {
			if item.NS == ns {
				return item
			}
		}
		t.Fatalf("missing official settings namespace %s", ns)
		return section{}
	}
	original := getSection(admin, "ui-theme")
	updated := sdkCall[section](t, ctx, admin, "settings", "update", "ui-theme", map[string]any{"preference": "dark"}, original.Revision)
	if updated.Value["preference"] != "dark" || updated.Revision == original.Revision {
		t.Fatalf("theme not updated with a revision: %+v", updated)
	}
	if got := getSection(admin, "ui-theme"); got.Value["preference"] != "dark" {
		t.Fatalf("settings readback = %+v", got)
	}

	const ref, token = "MYGO_TEST_PROVIDER_KEY", "fixture-never-return-this-credential"
	readCredential := func(c *Client) bool {
		type info struct{ Configured, Writable bool }
		raw := sdkCall[json.RawMessage](t, ctx, c, "credentials", "describe", []string{ref})
		if strings.Contains(string(raw), token) {
			t.Fatal("SDK describe exposed a credential value")
		}
		var result map[string]info
		if err := json.Unmarshal(raw, &result); err != nil || !result[ref].Writable {
			t.Fatalf("unexpected credential description: %v", err)
		}
		return result[ref].Configured
	}
	if readCredential(project) {
		t.Fatal("fresh project already resolves fixture credential")
	}
	if raw := sdkCall[json.RawMessage](t, ctx, admin, "credentials", "set", ref, token); string(raw) != "null" {
		t.Fatal("credential write returned a non-null result")
	}
	if !readCredential(admin) {
		t.Fatal("credential not visible to writer")
	}
	sdkWait(t, func() bool { return readCredential(project) }, "shared managed credential to reach the live project")

	permissions := getSection(admin, "permission")
	if permissions.Value["defaultPreset"] != "danger-full-access" {
		sdkCall[section](t, ctx, admin, "settings", "mutate", "permission", []any{map[string]any{"op": "set", "path": []string{"defaultPreset"}, "value": "danger-full-access"}}, permissions.Revision)
		sdkWait(t, func() bool {
			return sdkCall[map[string]any](t, ctx, project, "permissionPresets", "catalog")["defaultPreset"] == "danger-full-access"
		}, "official HMR default permission propagation")
	}
	presets := sdkCall[struct{ Presets []struct{ ID string } }](t, ctx, project, "agentPresets", "list")
	// The installed bundle can add presets (for example chat in 0.3).
	// native_presets.test.mjs also checks the complete ordered declaration list.
	available := make(map[string]bool)
	for _, p := range presets.Presets {
		if p.ID == "" || available[p.ID] {
			t.Fatalf("empty or duplicate agent preset ID %q", p.ID)
		}
		available[p.ID] = true
	}
	for _, id := range []string{"standard", "ptc", "minimal", "cordis"} {
		if !available[id] {
			t.Fatalf("missing official agent preset %q in %v", id, available)
		}
	}
	preset := sdkCall[map[string]any](t, ctx, project, "agentPresets", "read", "standard")
	if preset["agentPreset"] != "standard" {
		t.Fatalf("unexpected preset id: %v", preset["agentPreset"])
	}
	if model := sdkCall[map[string]any](t, ctx, project, "session", "modelCatalog"); model["default"] == nil {
		t.Fatal("missing official default model")
	}

	inventory := sdkCall[struct{ Entries []json.RawMessage }](t, ctx, admin, "pluginInventory", "list")
	if len(inventory.Entries) == 0 {
		t.Fatal("official plugin inventory is empty")
	}
	bundles := sdkCall[[]map[string]any](t, ctx, admin, "pluginManager", "listBundles")
	if len(bundles) == 0 {
		t.Fatal("official plugin bundle list is empty")
	}
	sdkCall[json.RawMessage](t, ctx, admin, "pluginMarket", "listIndexes")
	checkInstalledModelDirectory(t, admin)

	if err := admin.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := sdkTestClient(t, ctx, cfg)
	if got := getSection(reopened, "ui-theme"); got.Value["preference"] != "dark" {
		t.Fatalf("theme was not durable: %+v", got)
	}
	if !readCredential(reopened) {
		t.Fatal("managed credential was not durable")
	}
	sdkCall[any](t, ctx, reopened, "credentials", "unset", ref)
	sdkWait(t, func() bool { return !readCredential(project) }, "credential deletion to reach the live project")
}

func checkInstalledModelDirectory(t *testing.T, admin *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	type directoryEntry struct {
		Provider     string
		SettingsNS   string
		SettingsPath []string
	}
	directory := sdkCall[[]directoryEntry](t, ctx, admin, "llm", "listConfigurableProviders")
	pi := ""
	for _, entry := range directory {
		if entry.SettingsNS == "llm-pi-ai" && entry.Provider != "" {
			pi = entry.SettingsNS
			break
		}
	}
	if pi == "" || len(sdkCall[[]struct{ ID, Name string }](t, ctx, admin, "llm", "listProviders")) == 0 {
		t.Fatal("official provider directory or active catalog is empty")
	}
	const key = "local-only-model-discovery-key"
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("SDK did not use the requested loopback provider endpoint and one-shot key")
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"native-local-probe"},{"id":"native-local-probe"}]}`))
	}))
	defer probe.Close()
	models := sdkCall[[]struct{ ID string }](t, ctx, admin, "llm", "discoverModels", pi, map[string]string{"baseURL": probe.URL + "/v1", "api": "openai-completions", "apiKey": key})
	if len(models) != 1 || models[0].ID != "native-local-probe" {
		t.Fatalf("unexpected SDK model discovery projection: %+v", models)
	}
	if after := sdkCall[[]directoryEntry](t, ctx, admin, "llm", "listConfigurableProviders"); len(after) != len(directory) {
		t.Fatal("an exploratory model probe changed the saved provider directory")
	}
	_, err := admin.Call(ctx, "llm", "discoverModels", pi, map[string]string{"baseURL": "http://example.invalid/v1?secret=not-a-real-secret"})
	sdkRequestError(t, err, "native/bad-request")
}
