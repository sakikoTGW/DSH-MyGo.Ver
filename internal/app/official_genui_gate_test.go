package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/genui"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// genuiGateClient starts the real dsh.Client transport against a Node recorder
// whose ready handshake names the active client modules, exactly what the
// native bridge publishes from the official clientModules graph.
func genuiGateClient(t *testing.T, activeModules []string) (*dsh.Client, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node unavailable for real DSH transport fixture")
	}
	root := t.TempDir()
	boot := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
	if err := os.MkdirAll(filepath.Dir(boot), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boot, []byte("// transport fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	modules, err := json.Marshal(activeModules)
	if err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(root, "record.mjs")
	recorder := fmt.Sprintf(`import {createInterface} from 'node:readline';
import {writeFileSync} from 'node:fs';
console.log(JSON.stringify({kind:'ready',clientModules:%s}));
for await(const line of createInterface({input:process.stdin})) {
 const q=JSON.parse(line);
 if(q.op==='send') writeFileSync('sent.json',JSON.stringify(q));
 console.log(JSON.stringify({kind:'response',id:q.requestId,ok:true,value:null}));
}`, modules)
	if err := os.WriteFile(bridge, []byte(recorder), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: root, StateDir: filepath.Join(root, "state"), BridgePath: bridge, WorkingDirectory: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, root
}

// TestGenuiFenceWithoutActivePluginKeepsCodeBlock proves the native renderer is
// the plugin's client half: with a connected Host whose active client-module
// graph lacks @changfenhuang/dsh-genui, the fence stays a normal code block and
// no action is dispatched.
func TestGenuiFenceWithoutActivePluginKeepsCodeBlock(t *testing.T) {
	client, root := genuiGateClient(t, []string{"@deepseek-ai/other-client"})
	a := &desktop{ctx: context.Background(), client: client, project: workspace.Project{Path: t.TempDir()}, sessionID: "gate-owner"}
	message := transcriptMessage{ID: "reply", Role: "assistant", Text: "```dsh-ui\n{\"items\":[{\"type\":\"button\",\"label\":\"Must not render\",\"action\":\"continue\"}]}\n```"}
	view := ui.NewTester(func(c *ui.Context) { a.assistantNodeView(c, message, false) }, 700, 500)
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "Must not render"); ok {
		t.Fatalf("inactive plugin still rendered a native control: %q", view.Texts())
	}
	if !view.HasText("dsh-ui") {
		t.Fatalf("inactive plugin hid the fence instead of keeping its code block: %q", view.Texts())
	}
	if _, err := os.Stat(filepath.Join(root, "sent.json")); !os.IsNotExist(err) {
		t.Fatal("inactive plugin dispatched a GenUI action")
	}
	// A stale callback from a surface rendered before the plugin left the
	// graph must be dropped the same way.
	a.sendGenuiAction(genuiSurfaceKey{Project: a.project.Path, Session: a.sessionID, Message: "reply"}, client, genui.Action{ID: "stale"})
	if _, err := os.Stat(filepath.Join(root, "sent.json")); !os.IsNotExist(err) {
		t.Fatal("stale callback dispatched after the plugin left the graph")
	}
}

// TestGenuiPanelSkipsWhenPluginNotActive proves the session panel belongs to
// the plugin too: without the active module the replay publishes no panel and
// opens no GenUI tab.
func TestGenuiPanelSkipsWhenPluginNotActive(t *testing.T) {
	client, _ := genuiGateClient(t, []string{"@deepseek-ai/other-client"})
	a := genuiPanelFixture(t)
	a.client = client
	a.transcript.set([]transcriptMessage{genuiPanelMessage("10", `{"panel":true,"title":"Blocked panel","items":[{"type":"text","content":"secret"}]}`)})
	a.syncGenuiPanels()
	if a.genuiPanelStore().Snapshot(genuiPanelSessionKey(a.project.Path, a.sessionID)) != nil {
		t.Fatal("inactive plugin published a GenUI panel")
	}
	for _, tab := range a.rightbarPanelOwner().tabs {
		if tab.kind == genuiPanelTabKind {
			t.Fatal("inactive plugin opened the GenUI session panel tab")
		}
	}
}
