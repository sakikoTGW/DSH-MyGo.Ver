package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenSubagentAddressRejectsInvalidIdentityAndMode(t *testing.T) {
	var client *Client
	for _, test := range []struct {
		name, parent, child, mode string
	}{
		{"missing parent", "", "child", "continuable"},
		{"missing child", "parent", "", "continuable"},
		{"same session", "parent", "parent", "continuable"},
		{"external", "parent", "child", "external"},
		{"missing mode", "parent", "child", ""},
		{"invalid mode", "parent", "child", "resumable"},
		{"case changed", "parent", "child", "CONTINUABLE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.OpenSubagentAddress(context.Background(), test.parent, test.child, test.mode, "workspace")
			sdkRequestError(t, err, "native/bad-request")
		})
	}
}

// Only the bridge is substituted; New and the request/response transport are real.
func TestOpenSubagentAddressBridgePreservesIdentityAndMode(t *testing.T) {
	if findNodeBinary() == "" {
		t.Skip("node is not available")
	}
	script := writeBridgeFixture(t, `
import readline from "node:readline";
emit({ kind: "ready" });
for await (const line of readline.createInterface({ input: process.stdin, crlfDelay: Infinity })) {
  const request = JSON.parse(line);
  if (request.op === "close") { emit({ kind: "response", id: request.requestId, ok: true }); break; }
  if (request.op !== "open-subagent" || request.parentSessionId !== "direct-parent" || request.sessionId !== "direct-child") {
    emit({ kind: "response", id: request.requestId, ok: false, error: { code: "fixture/unexpected-request", message: "opening lost its direct address" } });
    continue;
  }
  emit({ kind: "response", id: request.requestId, ok: true, value: {
    id: request.sessionId, cwd: request.cwd, title: request.mode, state: "cold"
  } });
}
`)
	cfg := startupTestConfig(t, script)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, mode := range []string{"one-shot", "continuable", "unknown", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			var session Session
			var err error
			wantMode := mode
			if mode == "legacy" {
				session, err = client.OpenSubagent(ctx, "direct-parent", "direct-child", cfg.WorkingDirectory)
				wantMode = "continuable"
			} else {
				session, err = client.OpenSubagentAddress(ctx, "direct-parent", "direct-child", mode, cfg.WorkingDirectory)
			}
			if err != nil {
				t.Fatal(err)
			}
			if session.ID != "direct-child" || session.CWD != cfg.WorkingDirectory || session.Title != wantMode {
				t.Fatalf("addressed opening round trip = %+v; want mode %q", session, wantMode)
			}
		})
	}
}

// Real profile, persistence, projections and journal readers; the fixture only
// seeds stored Session facts through the official Session and descriptor APIs.
func TestInstalledSDKOpenSubagentAddressColdNestedModes(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	cfg.Administration = false
	bootstrap := sdkTestClient(t, ctx, cfg)
	if err := bootstrap.Close(); err != nil {
		t.Fatal(err)
	}
	profileDir := filepath.Join(cfg.StateDir, "profiles", "native-desktop")
	patchPath := filepath.Join(profileDir, "cordis.patch.yml")
	patch, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	foreignCWD := t.TempDir()
	foreignJSON, err := json.Marshal(foreignCWD)
	if err != nil {
		t.Fatal(err)
	}
	fixture := `import { officialModule } from "../../adapter/native_profile.mjs";
const { snapshotSubagentDescriptor } = await import(officialModule(process.env.DSH_RUNTIME_ROOT, "dsh-subagent"));
export const name = "subagent-address-fixture";
export const inject = ["sessions", "sessionPersistence", "subagents"];
export function apply(ctx) {
  function create(id, parent, mode, cwd = process.env.DSH_RUNTIME_CWD) {
    const session = ctx.sessions.create(id, { meta: { cwd, ...(parent ? { origin: "subagent", parentSession: parent } : {}) } });
    if (mode) session.append("subagent/descriptor", snapshotSubagentDescriptor({ mode, provider: "spawn", label: id }));
  }
  create("address-root");
  create("address-parent", "address-root", "continuable");
  create("address-one-shot", "address-parent", "one-shot");
  create("address-continuable", "address-parent", "continuable");
  create("address-no-descriptor", "address-parent");
  create("address-foreign", "address-parent", "continuable", __FOREIGN_CWD__);
}
`
	fixture = strings.ReplaceAll(fixture, "__FOREIGN_CWD__", string(foreignJSON))
	if err := os.WriteFile(filepath.Join(profileDir, "subagent-address-fixture.mjs"), []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	seedPatch := append(append([]byte(nil), patch...), []byte("\n- insert:\n    - id: subagent-address-fixture\n      name: './subagent-address-fixture.mjs'\n")...)
	if err := os.WriteFile(patchPath, seedPatch, 0o600); err != nil {
		t.Fatal(err)
	}
	seed := sdkTestClient(t, ctx, cfg)
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(patchPath, patch, 0o600); err != nil {
		t.Fatal(err)
	}
	client := sdkTestClient(t, ctx, cfg)
	assertCold := func() {
		t.Helper()
		rows, err := client.List(ctx, cfg.WorkingDirectory)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, row := range rows {
			seen[row.ID] = true
			if row.State != "cold" {
				t.Fatalf("passive child opening activated Session %q: %s", row.ID, row.State)
			}
		}
		for _, id := range []string{"address-root", "address-parent", "address-one-shot", "address-continuable"} {
			if !seen[id] {
				t.Fatalf("fixture did not persist Session %q", id)
			}
		}
	}
	assertUnaddressed := func(id string) {
		t.Helper()
		conn, err := client.RetainSession(ctx, id)
		if conn != nil {
			_ = conn.Close()
		}
		sdkRequestError(t, err, "subagent/unauthorized")
	}
	assertCold()
	assertUnaddressed("address-parent")
	for _, test := range []struct{ child, mode string }{
		{"address-one-shot", "one-shot"},
		{"address-continuable", "continuable"},
		{"address-one-shot", "unknown"},
	} {
		t.Run(test.child+"/"+test.mode, func(t *testing.T) {
			session, err := client.OpenSubagentAddress(ctx, "address-parent", test.child, test.mode, cfg.WorkingDirectory)
			if err != nil || session.ID != test.child || session.State != "cold" {
				t.Fatalf("cold nested child opening: session=%+v err=%v", session, err)
			}
			conn, err := client.RetainSession(ctx, test.child)
			if err != nil {
				t.Fatalf("retained child lost its validated address: %v", err)
			}
			defer conn.Close()
			var snapshot struct {
				Header      struct{ ParentSession string }
				Projections struct {
					Values struct{ Subagent struct{ Mode string } }
				}
			}
			if err := json.Unmarshal(conn.CurrentSnapshot(), &snapshot); err != nil {
				t.Fatal(err)
			}
			wantMode := test.mode
			if wantMode == "unknown" {
				wantMode = "one-shot"
			}
			if snapshot.Header.ParentSession != "address-parent" || snapshot.Projections.Values.Subagent.Mode != wantMode {
				t.Fatalf("wrong official child snapshot: %s", conn.CurrentSnapshot())
			}
		})
	}
	for _, test := range []struct{ parent, child, mode, code string }{
		{"address-root", "address-one-shot", "one-shot", "subagent/unauthorized"},
		{"address-parent", "address-one-shot", "continuable", "subagent/unauthorized"},
		{"address-parent", "address-continuable", "one-shot", "subagent/unauthorized"},
		{"address-parent", "address-no-descriptor", "unknown", "subagent/catalog-diagnostic"},
		{"address-parent", "address-missing", "continuable", "subagent/not-found"},
	} {
		t.Run("reject/"+test.child+"/"+test.mode+"/"+test.parent, func(t *testing.T) {
			_, err := client.OpenSubagentAddress(ctx, test.parent, test.child, test.mode, cfg.WorkingDirectory)
			sdkRequestError(t, err, test.code)
		})
	}
	for _, mode := range []string{"", "external", "resumable"} {
		err := client.call(ctx, command{Op: "open-subagent", CWD: cfg.WorkingDirectory, ParentSessionID: "address-parent", SessionID: "address-one-shot", Mode: mode}, nil)
		sdkRequestError(t, err, "native/bad-request")
	}
	if _, err := client.OpenSubagentAddress(ctx, "address-parent", "address-foreign", "continuable", cfg.WorkingDirectory); err == nil || !strings.Contains(err.Error(), "another project") {
		t.Fatalf("child workspace guard did not reject foreign Session: %v", err)
	}
	assertUnaddressed("address-foreign")
	assertUnaddressed("address-parent")
	if _, err := client.Open(ctx, cfg.WorkingDirectory, "address-one-shot"); err == nil {
		t.Fatal("generic open bypassed the direct-parent requirement")
	}
	assertCold()
	t.Log("real persisted cold grandchildren opened as one-shot, continuable and unknown; parent stayed unaddressed and inactive; Host parent/mode/descriptor/workspace guards remained enforced")
}
