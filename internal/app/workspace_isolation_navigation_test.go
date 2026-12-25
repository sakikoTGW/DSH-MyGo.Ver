package app

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

func TestWorkspaceIsolationSidebarSwitchUsesDestinationHost(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.isolateWorkspaces = true
	origin := a.client
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cfg := a.workspaceHostConfig(f.second.Path, false)
	cfg.RuntimeRoot = filepath.Join(filepath.Dir(a.stateDir), "carrier")
	cfg.BridgePath = filepath.Join(cfg.RuntimeRoot, "lists56.mjs")
	cfg.NodePath = node
	cfg.PermissionMode = "read-only"
	target, err := dsh.New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	a.runtimes = map[string]*projectRuntime{
		f.first.Path:  {client: origin, active: map[string]struct{}{"lists-a": {}}},
		f.second.Path: {client: target, active: map[string]struct{}{}},
	}
	a.account.view = &accountView{Status: "credential-stored"}
	a.settings.namespaces = []settingsNamespaceView{{NS: "only-in-A"}}
	a.plugins.Status = "ready"
	a.admin.queue = []adminRequest{{method: "oldWorkspace"}}
	a.settings.theme = "dark"
	a.settings.locale = "zh-CN"
	f.client = target
	clickWorkspaceNavigation56(t, f, "sidebar", "乙缓存会话")
	req := nextWorkspaceNavigation56(t, f, "open")
	if req.CWD != f.second.Path || req.SessionID != "lists-b" || a.client != origin || a.project.Path != f.first.Path {
		t.Fatal("wrong target or premature workspace switch")
	}
	releaseWorkspaceNavigation56(t, f, req, "乙缓存会话", "乙工作区独立正文")
	deadline := time.After(10 * time.Second)
	for a.opening {
		select {
		case update := <-f.updates:
			update()
		case <-deadline:
			t.Fatal("open did not finish")
		}
	}
	if a.client != target || a.runtimes[f.first.Path].client != origin || a.runtimes[f.second.Path].client != target || a.sessionID != "lists-b" || a.composerDraftText() != "乙独立草稿" {
		t.Fatalf("incorrect isolated target: %s %s %s", a.project.Path, a.sessionID, a.notice)
	}
	if a.account.view != nil || len(a.settings.namespaces) != 0 || a.plugins.Status != "" || len(a.admin.queue) != 0 || a.settings.theme != "dark" {
		t.Fatal("old Host state retained or desktop preferences lost")
	}
	if _, ok := a.accountClients()[origin]; ok {
		t.Fatal("sign-out would target unrelated workspace")
	}
	list := nextWorkspaceNavigation56(t, f, "list")
	f.release(t, list, f.rows(f.second.Path, "lists-b", "乙缓存会话"), "")
	select {
	case update := <-f.updates:
		update()
	case <-time.After(8 * time.Second):
		t.Fatal("missing target list")
	}
	a.window = nil
	a.selectProject(f.first.Path)
	if a.client != origin || a.sidebarClient(f.second.Path) != target || a.sidebarClient("unopened") != nil {
		t.Fatal("direct selection reused foreign runtime")
	}
}

func TestWorkspaceIsolationSignOutCannotFollowWorkspaceSwitch(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.isolateWorkspaces = true
	a.signOut()
	// Hold the old Host's completion until the foreground profile has changed.
	select {
	case finish := <-f.updates:
		a.project = f.second
		a.switchWorkspaceServices(nil)
		a.account.call = func(service, method string, _ []any, _ func(json.RawMessage, error)) {
			t.Fatalf("old sign-out called %s.%s on the new workspace", service, method)
		}
		finish()
	case <-time.After(8 * time.Second):
		t.Fatal("missing sign-out completion")
	}
}

func TestWorkspaceIsolationConfigFormWritesCannotCrossSwitch(t *testing.T) {
	contacted := false
	s := newNativeConfigFormsService(func(context.Context, string, ...any) (json.RawMessage, error) {
		contacted = true
		return nil, errors.New("wrong workspace")
	})
	s.publish(settingsDescribeView{Writable: true, Namespaces: []settingsNamespaceView{{NS: "private", Value: json.RawMessage(`{"key":"old"}`), Revision: 5}}})
	form := s.form("private")
	write := form.enqueue([]settingsPathOp{{Op: "set", Path: []string{"key"}, Value: "fixture"}}, nil)
	s.changeWorkspace()
	if _, err := write(t.Context()); !errors.Is(err, context.Canceled) || contacted {
		t.Fatal("queued mutation crossed workspace switch", err)
	}
	if form.snapshot["value"] != nil || form.snapshot["revision"] != nil || s.view != nil {
		t.Fatal("stale config view retained")
	}
}
