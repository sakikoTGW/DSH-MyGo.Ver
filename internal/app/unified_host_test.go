package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
)

func TestUnifiedHostSharedStartupAndShutdown(t *testing.T) {
	client := feedbackFakeBridge(t)
	r := &projectRuntime{ready: make(chan struct{})}
	a := &desktop{ctx: t.Context(), runtimes: map[string]*projectRuntime{"one": r}}
	a.project.Path = "one"
	wait := a.prepareNativeWorkspaceHost("two")
	if a.runtimes["two"] != r {
		t.Fatal("second workspace did not join the pending startup")
	}
	r.client, a.client = client, client
	a.bindAdministration(client)
	close(r.ready)
	if got, err := wait(t.Context()); err != nil || got != client || a.admin.client != client {
		t.Fatalf("workspace and administration did not share the startup: %p %p %v", got, a.admin.client, err)
	}
	epoch := a.admin.epoch
	a.bindAdministration(client)
	if a.admin.epoch != epoch || a.admin.connectedAt.IsZero() || a.admin.connecting {
		t.Fatal("binding the same Host twice reset its management connection")
	}
	if hosts := a.quitHosts(); len(hosts) != 1 || hosts[0] != client {
		t.Fatalf("quit would inspect %d Hosts for one shared connection", len(hosts))
	}
	if err := a.shutdownHostsForRestart(); err != nil {
		t.Fatal(err)
	}
	if len(a.restartClients) != 1 || a.restartClients[0] != client || a.client != nil || a.admin.client != nil || len(a.runtimes) != 0 {
		t.Fatal("restart did not capture the shared Host once and detach every owner")
	}
	select {
	case <-client.CarrierDone():
	default:
		t.Fatal("shutdown returned while the shared Host was alive")
	}
}

func TestUnifiedHostSignOutOnce(t *testing.T) {
	client := feedbackFakeBridge(t)
	r := &projectRuntime{client: client}
	updates := make(chan func(), 1)
	a := &desktop{ctx: t.Context(), client: client, runtimes: map[string]*projectRuntime{"one": r, "two": r},
		runtimeUI: func(fn func()) { updates <- fn }}
	a.bindAdministration(client)
	if len(a.accountClients()) != 1 {
		t.Fatal("sign-out would quiesce the same Host multiple times")
	}
	a.account.view = &accountView{Status: "credential-stored"}
	a.account.signOutOpen = true
	a.settings.modelsInitializePending = true
	calls := 0
	a.account.call = func(service, method string, _ []any, done func(json.RawMessage, error)) {
		if service != "account" || method != "signOut" {
			t.Fatalf("unexpected call %s/%s", service, method)
		}
		calls++
		done(json.RawMessage(`{"status":"signed-out"}`), nil)
	}
	a.signOut()
	select {
	case finish := <-updates:
		finish()
	case <-time.After(5 * time.Second):
		t.Fatal("sign-out did not finish quiescing the shared Host")
	}
	if calls != 1 || a.account.busy || a.account.signOutOpen || a.accountSignedIn() || a.settings.modelsInitializePending {
		t.Fatalf("sign-out did not settle after one operation: calls=%d busy=%v error=%q", calls, a.account.busy, a.account.error)
	}
}

func TestUnifiedHostAdministrationWaitsForStartup(t *testing.T) {
	for _, name := range []string{"success", "failure"} {
		t.Run(name, func(t *testing.T) {
			r := &projectRuntime{ready: make(chan struct{})}
			updates := make(chan func(), 2)
			a := &desktop{ctx: t.Context(), window: &mygo.Window{}, runtimes: map[string]*projectRuntime{"one": r},
				runtimeUI: func(fn func()) { updates <- fn }}
			a.project.Path = "one"
			var wantErr error
			if name == "failure" {
				wantErr = errors.New("fixture startup failed")
			}
			calls := map[string]int{}
			for _, service := range []string{"settings", "credentials"} {
				a.adminCall(service, "describe", nil, func(raw json.RawMessage, err error) {
					calls[service]++
					if err != wantErr || (err == nil && len(raw) == 0) {
						t.Errorf("%s response = %s, %v, want startup error %v", service, raw, err, wantErr)
					}
				})
			}
			if !a.connecting || !a.admin.connecting || len(a.admin.queue) != 2 || len(calls) != 0 || a.runtimes["one"] != r {
				t.Fatal("management requests did not wait for the existing project startup")
			}
			a.window, a.connecting = nil, false
			if wantErr != nil {
				a.failAdministration(wantErr)
			} else {
				r.client = feedbackFakeBridge(t)
				a.client = r.client
				a.bindAdministration(r.client)
				for range 2 {
					select {
					case update := <-updates:
						update()
					case <-time.After(5 * time.Second):
						t.Fatal("queued management request did not complete")
					}
				}
			}
			if a.admin.connecting || len(a.admin.queue) != 0 || calls["settings"] != 1 || calls["credentials"] != 1 {
				t.Fatalf("startup left pending or duplicate requests: %+v", calls)
			}
		})
	}
}

func TestUnifiedHostStartupCatalogSurvivesOnlyInitialAccountSnapshot(t *testing.T) {
	a := &desktop{ctx: t.Context(), client: &dsh.Client{}}
	a.settings.modelsClient, a.settings.modelsLoading = a.client, true
	a.acceptAccount(json.RawMessage(`{"status":"signed-out"}`))
	if a.settings.modelsRevision != 0 {
		t.Fatal("first account snapshot discarded the in-flight catalog")
	}
	a.acceptAccount(json.RawMessage(`{"type":"credentials-changed","state":{"status":"signed-out"}}`))
	if a.settings.modelsRevision != 1 {
		t.Fatal("credential change retained a stale catalog")
	}
}

func TestUnifiedHostDispatchesEachEventOnce(t *testing.T) {
	r := &projectRuntime{client: &dsh.Client{}, active: map[string]struct{}{}}
	a := &desktop{ctx: t.Context(), client: r.client}
	a.bindAdministration(r.client)
	a.dispatchHostEvent(r, dsh.Event{Type: "account", Raw: json.RawMessage(`{"status":"signed-out"}`)})
	if !a.account.loaded || a.account.view == nil || a.account.view.Status != "signed-out" {
		t.Fatal("initial account snapshot was lost")
	}
	if a.settings.modelsRevision != 1 {
		t.Fatalf("account snapshot invalidated the model catalog %d times", a.settings.modelsRevision)
	}
	for _, typ := range []string{"credentials/record-updated", "llm/adapters-updated", "settings/document-updated"} {
		before := a.settings.modelsRevision
		a.dispatchHostEvent(r, dsh.Event{Type: typ})
		if got := a.settings.modelsRevision - before; got != 1 {
			t.Fatalf("%s invalidated the model catalog %d times", typ, got)
		}
	}
	a.plugins.Install.RequestID = "install"
	a.dispatchHostEvent(r, dsh.Event{Type: "plugin-manager/install-log", Raw: json.RawMessage(`{"requestId":"install","text":"ok"}`)})
	if got := a.plugins.Install.Log; got != "ok" {
		t.Fatalf("plugin installation log = %q, want one entry", got)
	}
	a.schedule.Status = "ready"
	catalogs := 0
	a.schedule.call = func(service, method string, _ []any, _ func(json.RawMessage, error)) {
		if service == "schedule" && method == "catalog" {
			catalogs++
		}
	}
	a.dispatchHostEvent(r, dsh.Event{Type: "schedule/changed"})
	a.dispatchHostEvent(r, dsh.Event{Type: "status", SessionID: "work", Status: "running"})
	if catalogs != 1 || !a.running["work"] {
		t.Fatalf("workspace events lost or duplicated: catalogs=%d running=%v", catalogs, a.running)
	}
}

func TestUnifiedHostRestoresLatestBackgroundConnectorSnapshot(t *testing.T) {
	first, second := &projectRuntime{client: &dsh.Client{}}, &projectRuntime{client: &dsh.Client{}}
	a := &desktop{ctx: t.Context(), isolateWorkspaces: true, client: first.client,
		runtimes: map[string]*projectRuntime{"one": first, "two": second}}
	a.project.Path = "one"
	a.bindAdministration(first.client)
	a.dispatchHostEvent(first, dsh.Event{Type: "connector-accounts", Raw: connectorWatchFrame(t)})
	a.project.Path = "two"
	a.switchWorkspaceServices(second.client)
	entry := connectorFixtureEntry()
	a.dispatchHostEvent(first, dsh.Event{Type: "connector-accounts", Raw: connectorWatchFrame(t, entry)})
	a.dispatchHostEvent(first, dsh.Event{Type: "account-capabilities", Raw: json.RawMessage(`{"watch":true}`)})
	if a.plugins.ConnectorLinked || a.account.notifications.capabilities != nil {
		t.Fatal("background snapshots leaked into the selected workspace")
	}
	a.project.Path = "one"
	a.switchWorkspaceServices(first.client)
	if got, ok := a.connectorAccountFor(entry.PackageName); !ok || got.Key != entry.Key || !a.plugins.ConnectorLinked {
		t.Fatal("reselecting a running workspace did not replay its latest connector snapshot")
	}
	if caps := a.account.notifications.capabilities; caps == nil || !caps.Watch {
		t.Fatal("reselecting a running workspace lost its account capabilities")
	}
}

func TestUnifiedHostIsolatedSwitchKeepsBackgroundHostAlive(t *testing.T) {
	origin, target := feedbackFakeBridge(t), feedbackFakeBridge(t)
	old := &projectRuntime{client: origin, active: map[string]struct{}{"background": {}}}
	a := &desktop{ctx: t.Context(), isolateWorkspaces: true, client: origin,
		runtimes: map[string]*projectRuntime{"one": old, "two": {client: target}}}
	a.project.Path = "one"
	a.bindAdministration(origin)
	a.project.Path = "two"
	a.switchWorkspaceServices(target)
	a.hostStarts.Wait()
	if a.client != target || a.admin.client != target || a.runtimes["one"] != old || old.client != origin {
		t.Fatal("workspace switch did not move both foreground roles while keeping the old runtime")
	}
	if _, err := origin.Call(t.Context(), "fixture", "ping"); err != nil {
		t.Fatalf("foreground management switch closed a background Host: %v", err)
	}
	if clients := a.accountClients(); len(clients) != 1 {
		t.Fatal("sign-out would affect an unrelated isolated workspace")
	} else if _, ok := clients[target]; !ok {
		t.Fatal("sign-out did not follow the selected workspace")
	}
	if len(a.quitHosts()) != 2 {
		t.Fatal("quit must still inspect tasks in both isolated workspaces")
	}
	a.dispatchHostEvent(old, dsh.Event{Type: "account", Raw: json.RawMessage(`{"status":"signed-out"}`)})
	a.dispatchHostEvent(old, dsh.Event{Type: "status", SessionID: "background", Status: "running"})
	if a.account.view != nil || !a.running["background"] {
		t.Fatal("background Host must retain task progress without replacing the foreground account")
	}
}
