package app

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func TestNativeUiSessionPublishesExistingOwnersToConcurrentReaders(t *testing.T) {
	a := &desktop{ctx: context.Background(), sessions: []dsh.Session{{ID: "s1", State: "running"}}, pending: map[string]*interaction{"s1": {ID: "request-1", ToolName: "shell"}}, running: map[string]bool{"s1": true}}
	service := a.nativeUiSessionFace()
	before := service.snapshot()
	if before.Pending["s1"]["kind"] != "approval" || before.Status["s1"]["running"] != true {
		t.Fatalf("initial Host owners = %#v", before)
	}
	var readers sync.WaitGroup
	done := make(chan struct{})
	for index := 0; index < 3; index++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = service.snapshot()
					_ = service.access("s1", "session/cancel")
					_, _ = service.prepareMark("s1", true)
				}
			}
		}()
	}
	for index := 0; index < 100; index++ {
		a.pending["s1"] = &interaction{ID: fmt.Sprint(index), Questions: []questionForm{{}}}
		a.running["s1"] = false
		a.refreshNativeUiSession()
	}
	close(done)
	readers.Wait()
	after := service.snapshot()
	if before.Pending["s1"]["kind"] != "approval" || after.Pending["s1"]["kind"] != "question" || after.Status["s1"]["running"] != false {
		t.Fatalf("published snapshots alias mutable UI owners: before=%#v after=%#v", before, after)
	}
	delete(a.pending, "s1")
	a.refreshNativeUiSession()
	if len(service.snapshot().Pending) != 0 {
		t.Fatal("settled native interaction remained pending")
	}
}

func TestInstalledSDKUiSessionMarksReachHostAndSharedReadingOwner(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtimeRoot == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for real Session reading integration")
	}
	// A cold Host may take the full startup budget before the UI can mark a session.
	ctx, cancel := context.WithTimeout(context.Background(), dsh.StartupTimeout+45*time.Second)
	defer cancel()
	state, cwd := t.TempDir(), t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{RuntimeRoot: runtimeRoot, StateDir: state, ManagementStateDir: state, WorkingDirectory: cwd})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	catalog := newNativeSessionCatalog(ctx, nativeSessionsSDK{client: client}, cwd)
	id, err := catalog.Create(cwd, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := client.Call(ctx, "sessionStatus", "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	items, err := decodeSidebarReading(raw)
	if err != nil {
		t.Fatal(err)
	}
	a := &desktop{ctx: ctx, client: client, project: workspace.Project{Path: cwd}, sessions: []dsh.Session{{ID: id, CWD: cwd}}, running: map[string]bool{}}
	a.projects = []workspace.Project{a.project}
	a.nativeWorkspace.sidebar.reading = map[string]*sidebarReading{cwd: {client: client, ready: true, items: items, selected: id, entered: id}}
	service := a.nativeUiSessionFace()
	logic := fmt.Sprintf(`globalThis.__np={e1:ctx=>ctx.state(0),h1:async function(ctx){try{
 const status=ctx.uiSession.sessionStatus;
 if(ctx.get('uiSession.sessionStatus')!==status)throw Error('status alias identity');
 if(!status.readingReady.getSnapshot())throw Error('missing Host baseline');
 await status.mark(%q,true);
 if(!status.getSnapshot().get(%q).completionUnread)throw Error('Host unread mark not published');
 await status.mark(%q,false);
 if(status.getSnapshot().get(%q).completionUnread)throw Error('Host read mark not published');
 ctx.setState(0,'ui-session-host-marks-done');
 }catch(error){ctx.setState(0,'error:'+String(error.stack||error))}}};`, id, id, id, id)
	runtime, err := nativeplugin.LoadDocument([]byte(nativeSessionsIntegrationDocument), []byte(logic), nativeplugin.Options{Host: nativeplugin.HostServices{Sessions: a.sessionsCatalog()}, Services: map[string]any{"uiSession": service, "uiSession.sessionStatus": service.StatusFace()}})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if problems := runtime.Problems(); len(problems) > 0 {
		t.Fatalf("Goja apply: %+v", problems)
	}
	view := ui.NewTester(runtime.View, 640, 240)
	if err := view.Click("Run sessions integration"); err != nil {
		t.Fatal(err)
	}
	rootPumpSessionState(t, runtime, view, "ui-session-host-marks-done")
	if record, ok := a.nativeWorkspace.sidebar.reading[cwd].items[id]; !ok || record.ManualUnread {
		t.Fatalf("shared reading owner did not receive confirmed read: %#v", record)
	}
	raw, err = client.Call(ctx, "sessionStatus", "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := decodeSidebarReading(raw)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed[id].ManualUnread {
		t.Fatal("Host and native shared reading owner disagree")
	}
	t.Log("actual native button -> Goja uiSession.sessionStatus.mark -> installed SDK Host -> confirmed sidebar owner: unread then read; no model traffic")
}
