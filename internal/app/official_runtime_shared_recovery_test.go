package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo"
)

func TestSharedProjectRuntimeReconnectsSelectedWorkspace(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to run with an installed Host")
	}
	stateDir := t.TempDir()
	store, err := workspace.Open(filepath.Join(stateDir, "workspaces.json"))
	if err != nil {
		t.Fatal(err)
	}
	ownerPath, aliasPath, selectedPath := t.TempDir(), t.TempDir(), t.TempDir()
	project, err := store.Select(ownerPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	a := &desktop{
		ctx: ctx, window: &mygo.Window{}, stateDir: stateDir, store: store, project: project,
		runtimeDir: root, node: os.Getenv("DSH_MYGO_TEST_NODE"),
	}
	uiCalls := make(chan func())
	a.runtimeUI = nativeCarrierTestDispatcher(ctx, uiCalls)
	t.Cleanup(func() {
		cancel()
		a.hostStarts.Wait()
		if a.client != nil {
			_ = a.client.Close()
		}
	})

	await := func(label string, condition func() bool) {
		t.Helper()
		for !condition() {
			select {
			case fn := <-uiCalls:
				fn()
			case <-ctx.Done():
				t.Fatal(label, ctx.Err())
			}
		}
	}
	waitOwner := a.prepareNativeWorkspaceHost(ownerPath)
	await("start original Host", func() bool {
		run := a.runtimes[ownerPath]
		return run == nil || run.client != nil
	})
	original, err := waitOwner(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = original.Close() })
	alias, err := a.prepareNativeWorkspaceHost(aliasPath)(ctx)
	if err != nil || alias != original {
		t.Fatalf("second workspace did not share the first Host: %v", err)
	}
	a.selectProject(selectedPath)
	if a.project.Path != selectedPath || a.client != original {
		t.Fatal("workspace navigation did not keep the shared Host")
	}
	revision := a.selectRevision
	if err := original.Close(); err != nil {
		t.Logf("Host close reported %v, waiting for process exit", err)
	}
	if err := original.WaitClosed(ctx); err != nil {
		t.Fatal(err)
	}
	await("handle original Host disconnect", func() bool { return a.selectRevision != revision })
	if run := a.runtimes[aliasPath]; run != nil && run.client == original {
		t.Fatal("workspace alias still points at the disconnected Host")
	}
	await("reconnect selected workspace", func() bool { return a.client != nil || !a.connecting })
	if a.client == nil {
		t.Fatalf("selected workspace did not reconnect: %s", a.notice)
	}

	for _, path := range []string{ownerPath, aliasPath, selectedPath} {
		client, err := a.prepareNativeWorkspaceHost(path)(ctx)
		if err != nil || client != a.client {
			t.Fatalf("workspace %q did not acquire the same replacement Host: %v", path, err)
		}
	}
	if _, err := a.client.List(ctx, selectedPath); err != nil {
		t.Fatalf("replacement Host could not list the selected workspace: %v", err)
	}
}
