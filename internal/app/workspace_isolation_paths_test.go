package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
)

func TestWorkspaceIsolationPathsAndStore(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "foo", "bar")
	second := filepath.Join(root, "foo-bar")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	shared, err := workspace.Open(filepath.Join(root, "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = shared.Select(first); err != nil {
		t.Fatal(err)
	}
	if err = shared.Rename(first, "First project"); err != nil {
		t.Fatal(err)
	}
	if err = shared.SetSession(first, "shared-session"); err != nil {
		t.Fatal(err)
	}
	if err = shared.SetComposerDraft(first, "shared-session", workspace.DraftSnapshot{Text: "shared draft"}); err != nil {
		t.Fatal(err)
	}
	if _, err = shared.Select(second); err != nil {
		t.Fatal(err)
	}
	original := shared.Snapshot()

	a := &desktop{stateDir: root, isolateWorkspaces: true, providerEnv: true}
	p1, p2 := a.workspaceHostConfig(first, false), a.workspaceHostConfig(second, false)
	admin1, admin2 := a.workspaceHostConfig(first, true), a.workspaceHostConfig(second, true)
	if p1.StateDir == p2.StateDir || p1.ManagementStateDir == p2.ManagementStateDir {
		t.Fatal("distinct workspace paths share host data")
	}
	if p1.ManagementStateDir != admin1.StateDir || admin1.StateDir != admin1.ManagementStateDir || p2.ManagementStateDir != admin2.StateDir || admin2.StateDir != admin2.ManagementStateDir {
		t.Fatal("project and admin host management homes differ")
	}
	if p1.InheritProviderCredentials || admin1.InheritProviderCredentials {
		t.Fatal("isolated host inherited provider credentials")
	}
	if runtime.GOOS == "windows" && a.workspaceHome(strings.ToUpper(first)) != a.workspaceHome(strings.ToLower(first)) {
		t.Fatal("Windows path case changed isolated home")
	}

	isolated, err := a.openWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	seed := isolated.Snapshot()
	if seed.SelectedPath != original.SelectedPath || len(seed.Projects) != len(original.Projects) {
		t.Fatalf("seed selection or project count changed: %+v", seed)
	}
	for i, p := range seed.Projects {
		want := original.Projects[i]
		if p.Path != want.Path || p.Name != want.Name || p.CreatedAt != want.CreatedAt {
			t.Fatalf("seed project changed: %+v vs %+v", p, want)
		}
		if p.SessionID != "" || p.Draft != "" || len(p.Drafts) != 0 {
			t.Fatalf("shared session or draft copied: %+v", p)
		}
	}
	if err = isolated.SetSession(first, "isolated-session"); err != nil {
		t.Fatal(err)
	}
	if err = isolated.SetComposerDraft(first, "isolated-session", workspace.DraftSnapshot{Text: "isolated draft"}); err != nil {
		t.Fatal(err)
	}
	prepareSharedRuntimeHome(root)
	reopened, err := a.openWorkspaceStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range reopened.Snapshot().Projects {
		if p.Path == first && (p.SessionID != "isolated-session" || p.ComposerDraft("isolated-session").Text != "isolated draft") {
			t.Fatalf("isolated session changed: %+v", p)
		}
	}
	sharedAgain, err := workspace.Open(filepath.Join(root, "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range sharedAgain.Snapshot().Projects {
		if p.Path == first && (p.SessionID != "shared-session" || p.ComposerDraft("shared-session").Text != "shared draft") {
			t.Fatalf("shared session changed: %+v", p)
		}
	}
	a.isolateWorkspaces = false
	cfg := a.workspaceHostConfig(first, false)
	if cfg.StateDir != runtimeStateDir(root, first) || cfg.ManagementStateDir != filepath.Join(root, "admin") || !cfg.InheritProviderCredentials {
		t.Fatalf("shared host paths changed: %+v", cfg)
	}
}
