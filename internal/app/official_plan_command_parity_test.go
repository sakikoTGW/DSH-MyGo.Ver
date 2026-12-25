package app

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func planCommandParityEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	out := os.Getenv("DSH_MYGO_PLAN_COMMAND_EVIDENCE")
	if out == "" {
		return
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(out, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func planCommandParityView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Background(c.Theme().Background).Children(func() {
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 900, 520)
}

// PlanModeControl.tsx:32-34 uses the Host's effective target, including a pending
// entry and exit. Exercise the actual composer so the absent chip leaves no
// inactive control behind in its left group.
func TestPlanCommandParityEffectiveTargetVisibility(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		loaded, active, pending bool
		visible                 bool
	}{
		{name: "projection-unavailable"},
		{name: "unavailable-stale-active", active: true},
		{name: "inactive", loaded: true},
		{name: "active", loaded: true, active: true, visible: true},
		{name: "pending-entry", loaded: true, pending: true, visible: true},
		{name: "pending-exit", loaded: true, active: true, pending: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{sessionID: "plan-parity"}
			a.sessionMeta = sessionMeta{PlanLoaded: tc.loaded, PlanActive: tc.active, PlanPending: tc.pending}
			view := planCommandParityView(a)
			view.Frame()
			box, visible := view.Find("计划")
			if visible != tc.visible {
				t.Fatalf("effective plan control visible=%v; want %v; texts=%v", visible, tc.visible, view.Texts())
			}
			if tc.visible && box.H != planChipHeight {
				t.Fatalf("active chip height=%v; want %v", box.H, planChipHeight)
			}
			if _, ok := view.Find("打开命令菜单"); !ok {
				t.Fatalf("the composer lost its command-menu entry: %v", view.Texts())
			}
			planCommandParityEvidence(t, view, "state-"+tc.name)
		})
	}
}

// The descriptor and command execution in this opt-in test come from an isolated
// real Host. Alpha.2's plan-mode/src/index.ts:250-255 supplies the expected
// identity and input semantics; log the installed runtime version separately.
func TestPlanCommandParityLiveHostMenuEntry(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for isolated Host /plan menu-entry evidence")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	node, err := exec.LookPath("node.exe")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var runtimeVersion struct{ Version string }
	if err := json.Unmarshal(manifest, &runtimeVersion); err != nil {
		t.Fatal(err)
	}
	t.Logf("live Host runtime %s; specification pinned to 0.2.3-alpha.2", runtimeVersion.Version)
	state, working := t.TempDir(), t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{
		NodePath: node, RuntimeRoot: root, StateDir: state,
		ManagementStateDir: state, WorkingDirectory: working,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	defer invalidateHostCommands()

	for _, route := range []string{"plus", "slash"} {
		t.Run(route, func(t *testing.T) {
			session, err := client.Create(ctx, working)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Open(ctx, working, session.ID); err != nil {
				t.Fatal(err)
			}
			connection, err := client.RetainSession(ctx, session.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			commands, err := client.ListCommands(ctx, session.ID)
			if err != nil {
				t.Fatal(err)
			}
			var plan *dsh.CommandDescriptor
			for i := range commands {
				if commands[i].DefinitionID == "@deepseek-ai/dsh-plan-mode" {
					plan = &commands[i]
					break
				}
			}
			if plan == nil || plan.Name != "plan" || plan.Input == nil || plan.Input.Hint != "[off|message]" || !plan.Input.Attachments {
				t.Fatalf("live /plan descriptor differs from pinned alpha.2: %+v", plan)
			}
			if out := os.Getenv("DSH_MYGO_PLAN_COMMAND_EVIDENCE"); out != "" {
				if err := os.MkdirAll(out, 0o755); err != nil {
					t.Fatal(err)
				}
				evidence, err := json.MarshalIndent(struct {
					RuntimeVersion string                `json:"runtimeVersion"`
					Specification  string                `json:"specification"`
					Descriptor     dsh.CommandDescriptor `json:"descriptor"`
				}{runtimeVersion.Version, "0.2.3-alpha.2", *plan}, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(out, "live-"+route+"-descriptor.json"), evidence, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// Seed the same cache the production commands/list callback publishes,
			// using only the descriptors returned by this Session's real Host.
			hostCommandsCache.Lock()
			hostCommandsCache.resetLocked()
			hostCommandsCache.sessionID, hostCommandsCache.source = session.ID, client
			hostCommandsCache.commands, hostCommandsCache.loaded = commands, true
			hostCommandsCache.fetchedAt = time.Now()
			hostCommandsCache.Unlock()
			a := &desktop{ctx: ctx, client: client, sessionID: session.ID, focusInput: true}
			// The headless composer has no window to receive asynchronous catalog
			// callbacks. Keep unrelated permission/model loaders settled; command
			// descriptors and the Session projection still come from the live Host.
			a.settings.modelsClient, a.settings.modelsLoaded = client, true
			a.settings.permissionsLoaded = true
			var snapshot map[string]json.RawMessage
			if err := json.Unmarshal(connection.CurrentSnapshot(), &snapshot); err != nil {
				t.Fatal(err)
			}
			snapshot["type"] = json.RawMessage(`"snapshot"`)
			raw, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			a.sessionMeta.apply(raw)
			if a.sessionMeta.planModeTarget() {
				t.Fatal("fresh isolated Session unexpectedly starts in plan mode")
			}
			view := planCommandParityView(a)
			view.Frame()
			if _, visible := view.Find("计划"); visible {
				t.Fatal("inactive Session shows a plan control before the command menu opens")
			}
			planCommandParityEvidence(t, view, "live-"+route+"-inactive")
			if route == "plus" {
				if err := view.Click("打开命令菜单"); err != nil {
					t.Fatal(err)
				}
			} else {
				view.Type("/plan")
			}
			view.Frame()
			if !view.HasText("计划") {
				t.Fatalf("real Host /plan row missing from %s menu: %v", route, view.Texts())
			}
			planCommandParityEvidence(t, view, "live-"+route+"-menu")
			if err := view.Click("计划"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if strings.TrimSpace(a.draft) != "/计划" {
				t.Fatalf("%s menu did not claim the localized Host /plan token: %q", route, a.draft)
			}
			planCommandParityEvidence(t, view, "live-"+route+"-claimed")
			view.Key(0, ui.KeyEnter)
			view.Frame()
			// Fold the real Session stream as the desktop does. No model prompt,
			// GUI window or shared user Session participates in this command.
			settled := false
			for !settled || !a.sessionMeta.planModeTarget() {
				select {
				case event, ok := <-connection.Events():
					if !ok {
						t.Fatal("isolated Host stream closed before /plan entered")
					}
					if event.Type == "error" {
						t.Fatalf("isolated Host stream error: %+v", event.Error)
					}
					a.sessionMeta.apply(event.Raw)
					if event.Type == "command/done" {
						var done struct{ Data struct{ Kind, Text string } }
						if err := json.Unmarshal(event.Raw, &done); err != nil || done.Data.Kind != "success" {
							t.Fatalf("/plan did not succeed: %s (%v)", event.Raw, err)
						}
						settled = true
					}
				case <-ctx.Done():
					t.Fatalf("%s menu entry did not activate /plan: %v", route, ctx.Err())
				}
			}
			view.Frame()
			box, visible := view.Find("计划")
			if !visible || box.H != planChipHeight {
				t.Fatalf("Host /plan succeeded but the active control is missing: %v", view.Texts())
			}
			planCommandParityEvidence(t, view, "live-"+route+"-active")
		})
	}
}
