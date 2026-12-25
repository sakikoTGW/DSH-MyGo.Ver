package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// This exercises the installed descriptor and its empty snapshot only.
// It never requests a grant, launches an application or captures a screen.
func TestInstalledRuntimeSessionAppsStream(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for the installed SDK")
	}
	// 0.2.2 ships the shared dsh-cua API for macOS without the Windows
	// provider. Only require the Windows stream on SDKs that ship it.
	if _, err := os.Stat(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh-cua-windows", "package.json")); os.IsNotExist(err) {
		t.Skip("the installed SDK predates Windows Computer Use")
	} else if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	client, err := dsh.New(ctx, dsh.Config{
		NodePath: os.Getenv("DSH_MYGO_TEST_NODE"), RuntimeRoot: root, WorkingDirectory: t.TempDir(),
		StateDir: t.TempDir(), ManagementStateDir: t.TempDir(), Unified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if !client.HasClientModule(sessionAppsModule) {
		t.Fatal("managed host did not report the official Computer Use module")
	}
	raw, err := client.AdminCall(ctx, "settings", "describe")
	if err != nil {
		t.Fatal(err)
	}
	var settings settingsDescribeView
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	a := &desktop{ctx: ctx, sessionID: "empty-test-session", client: client}
	a.settings.loaded, a.settings.namespaces = true, settings.Namespaces
	entry, ok := a.settingsNamespace("ui-cua")
	if !ok {
		t.Fatal("Computer Use settings are missing")
	}
	t.Logf("ui-cua: %s", entry.Value)
	updates := make(chan func(), 4)
	a.runtimeUI = func(fn func()) { updates <- fn }
	view := ui.NewTester(func(c *ui.Context) { a.mountSessionApps(ui.Column(c).Fill()) }, 400, 240)
	view.Frame()
	if a.sessionApps == nil {
		t.Fatal("the enabled application list did not attach")
	}
	defer a.stopSessionApps()
	select {
	case fn := <-updates:
		fn()
		if rows := a.sessionApps.rows; rows == nil || len(rows) != 0 {
			t.Fatalf("expected an empty initial application snapshot, got %#v", rows)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no initial snapshot from cuaAccess/sessionApps")
	}
}

// Drive the native UI through the real client transport. This synthetic Host
// provides only session-scoped application snapshots and records streamClose.
func TestSessionAppsPanelLifecycle(t *testing.T) {
	node := os.Getenv("DSH_MYGO_TEST_NODE")
	if node == "" {
		var err error
		node, err = exec.LookPath("node")
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	boot := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
	if err := os.MkdirAll(filepath.Dir(boot), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boot, nil, 0600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(root, "apps.mjs")
	const fixture = `import { createInterface } from 'node:readline';
const emit = event => console.log(JSON.stringify(event));
const streams = new Map();
emit({kind:'ready',clientModules:['@deepseek-ai/dsh-cua']});
for await (const line of createInterface({input:process.stdin})) {
 const q = JSON.parse(line);
 const reply = value => emit({kind:'response', id:q.requestId, ok:true, value});
 if (q.method === 'streamOpen') {
   const {streamId, envelope} = q.args[0];
   if(envelope.namespace !== 'cuaAccess' || envelope.method !== 'sessionApps' || envelope.args.length !== 1) throw Error('wrong stream');
   streams.set(streamId,{session:envelope.args[0], reads:0});
   reply(null);
 } else if (q.method === 'streamNext') {
   const s = streams.get(q.args[0]);
   if(++s.reads === 1) reply({done:false,value:[]});
   else if(s.reads === 2) reply({done:false,value:[
     {appId:'one',appName:'Done',status:'inactive',lastUsedAt:1000},
     {appId:'two',appName:'Editor '+s.session,status:'running',lastUsedAt:3000},
     {appId:'three',appName:'Reader',status:'done',lastUsedAt:2000}
   ]});
   else s.waiting = reply;
 } else if (q.method === 'streamClose') {
   const s = streams.get(q.args[0]);
   streams.delete(q.args[0]);
   s.waiting?.({done:true});
   emit({kind:'event',event:{type:'test/apps-closed',sessionId:s.session}});
   reply(null);
 } else reply(null);
}`
	if err := os.WriteFile(bridge, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: root, StateDir: filepath.Join(root, "state"), WorkingDirectory: root, BridgePath: bridge})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	updates := make(chan func(), 64)
	a := &desktop{ctx: ctx, sessionID: "A", client: client, runtimeUI: func(fn func()) { updates <- fn }}
	a.transcript.set([]transcriptMessage{{ID: "message", Role: "user", Text: "hello"}})
	defer a.stopSessionApps()
	a.settings.loaded = true
	a.settings.namespaces = []settingsNamespaceView{{NS: "ui-cua", Value: json.RawMessage(`{"enabled":true}`)}}
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.sessionPanelToggle(c)
			a.sessionPanelView(c)
		})
	}, 1024, 768)
	view.SetLocale("zh-CN")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err, view.Texts())
		}
	}
	await := func(ready func() bool) {
		t.Helper()
		timeout := time.NewTimer(3 * time.Second)
		defer timeout.Stop()
		for !ready() {
			select {
			case fn := <-updates:
				fn()
				view.Frame()
			case <-timeout.C:
				t.Fatalf("session apps did not settle: %v", view.Texts())
			}
		}
	}
	closed := func(session string) {
		t.Helper()
		select {
		case ev := <-client.Events():
			if ev.Type != "test/apps-closed" || ev.SessionID != session {
				t.Fatalf("unexpected stream close: %+v", ev)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("session %s subscription leaked", session)
		}
		if a.sessionApps != nil || view.HasText("自动电脑操作") {
			t.Fatal("stale session apps remained visible", view.Texts())
		}
	}
	click("显示会话面板")
	await(func() bool { return a.sessionApps != nil && a.sessionApps.rows != nil })
	if view.HasText("自动电脑操作") {
		t.Fatal("empty roster displayed a heading")
	}
	await(func() bool { return view.HasText("Editor A") })
	running, ok1 := view.Find("Editor A")
	idle, ok2 := view.Find("Reader")
	done, ok3 := view.Find("Done")
	if !ok1 || !ok2 || !ok3 || !(running.Y < idle.Y && idle.Y < done.Y) || !view.HasText("操作中") || !view.HasText("已结束") || !view.HasText("Reader · 空闲") {
		t.Fatalf("activity order or labels missing: %v", view.Texts())
	}
	a.sessionID = "B"
	view.Frame()
	closed("A")
	click("显示会话面板")
	await(func() bool { return view.HasText("Editor B") })
	if view.HasText("Editor A") {
		t.Fatal("old roster leaked onto next session")
	}
	click("隐藏会话面板")
	closed("B")
	a.settings.namespaces[0].Value = json.RawMessage(`{"enabled":false}`)
	click("显示会话面板")
	if a.sessionApps != nil {
		t.Fatal("disabled Computer Use started a subscription")
	}
}
