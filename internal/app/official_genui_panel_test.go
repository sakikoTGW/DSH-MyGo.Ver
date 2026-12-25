package app

import (
	"context"
	"encoding/json"
	"image/png"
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

func genuiPanelFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{ctx: context.Background(), project: workspace.Project{Path: t.TempDir()}, sessionID: "panel-owner", sessionTitle: "Panel test"}
	a.transcript.set(nil)
	rightbarWidthPreference = rightbarWidthState{}
	rightbarDragState = rightbarDrag{}
	return a
}

func genuiPanelMessage(id, body string) transcriptMessage {
	return transcriptMessage{ID: id, Role: "assistant", Kind: "text", Text: "Before panel\n\n```dsh-ui\n" + body + "\n```\n\nAfter panel"}
}

func genuiPanelNativeView(a *desktop, visible func() []transcriptMessage) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.syncGenuiPanels()
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Padding(24).Gap(8).Children(func() {
				for _, message := range visible() {
					a.assistantNodeView(c, message, false)
				}
			})
			a.rightbarPane(c)
		})
	}, 1280, 800)
}

func genuiPanelTabFor(t *testing.T, a *desktop) *rightbarTabRecord {
	t.Helper()
	for _, tab := range a.rightbarPanelOwner().tabs {
		if tab.kind == genuiPanelTabKind {
			return tab
		}
	}
	t.Fatal("native rightbar has no GenUI session panel")
	return nil
}

func TestGenuiPanelNativeDockOwnsSurfaceOutsideMessageFlow(t *testing.T) {
	a := genuiPanelFixture(t)
	message := genuiPanelMessage("10", `{"panel":true,"title":"Review deployment","items":[{"type":"input","id":"region","label":"Panel region","value":"Tokyo"},{"type":"text","content":"Panel-only document"}]}`)
	a.transcript.set([]transcriptMessage{message})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return []transcriptMessage{message} })
	view.Frame()
	if !view.HasText("Before panel") || !view.HasText("After panel") || !view.HasText("Review deployment") {
		t.Fatalf("panel routing lost surrounding prose or dock title: %q", view.Texts())
	}
	if view.HasText("Panel-only document") || view.HasText("Panel region") || view.HasText("dsh-ui") {
		t.Fatalf("collapsed panel rendered a component/code block in message flow: %q", view.Texts())
	}
	if !a.rightbarPaneOpen() || genuiPanelTabFor(t, a).kind != genuiPanelTabKind {
		t.Fatal("panel was not seated in the existing native rightbar")
	}
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("Panel-only document") || !view.HasText("Panel region") {
		t.Fatalf("expanded native panel did not draw actual GenUI controls: %q", view.Texts())
	}
	field, ok := view.Find("Panel region")
	dock, dockOK := view.Find("GenUI session dock")
	if !ok || !dockOK || field.X < dock.X || field.X+field.W > dock.X+dock.W+1 {
		t.Fatalf("panel control leaked into transcript geometry: field=%+v dock=%+v", field, dock)
	}
	if field.Y+field.H > dock.Y+dock.H+1 {
		t.Fatalf("panel body exceeds the dock viewport: field=%+v dock=%+v", field, dock)
	}
	genuiPanelEvidence(t, view, "native-session-dock.png")
}

func TestGenuiPanelOffscreenHistoryUsesDurableOrderAndReplaysOnce(t *testing.T) {
	a := genuiPanelFixture(t)
	base := genuiPanelMessage("10:1", `{"panel":true,"title":"Base","items":[{"type":"text","content":"base"}]}`)
	late := genuiPanelMessage("30", `{"panel":true,"append":true,"items":[{"type":"text","content":"late"}]}`)
	middle := genuiPanelMessage("20:2", `{"panel":true,"append":true,"items":[{"type":"text","content":"middle"}]}`)
	// The visible row carries no panel. Discovery must scan all three offscreen
	// durable messages and fold by their seq, not by this arrival/render order.
	a.transcript.set([]transcriptMessage{late, base, middle})
	visible := []transcriptMessage{{ID: "40", Role: "assistant", Kind: "text", Text: "Visible final reply"}}
	view := genuiPanelNativeView(a, func() []transcriptMessage { return visible })
	view.Frame()
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	for _, text := range []string{"base", "middle", "late"} {
		if !view.HasText(text) {
			t.Fatalf("offscreen panel operation %q was not folded: %v", text, view.Texts())
		}
	}
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	if got := a.genuiPanelStore().Snapshot(key); got == nil || len(got.Items) != 3 || got.Items[1].String("content") != "middle" || got.Items[2].String("content") != "late" {
		t.Fatalf("offscreen arrival order changed content: %+v", got)
	}
	visible = []transcriptMessage{middle, base, late}
	for frame := 0; frame < 3; frame++ {
		view.Frame()
	}
	if snapshot := a.genuiPanelStore().Snapshot(key); len(snapshot.Items) != 3 {
		t.Fatalf("mounting history duplicated already-folded panel sources: %d", len(snapshot.Items))
	}
}

func TestGenuiPanelDelayedCompleteJSONDoesNotAppendUntilSettled(t *testing.T) {
	a := genuiPanelFixture(t)
	base := genuiPanelMessage("1", `{"panel":true,"items":[{"type":"text","content":"base"}]}`)
	append := genuiPanelMessage("2", `{"panel":true,"append":true,"items":[{"type":"text","content":"new"}]}`)
	append.Live = true
	a.transcript.set([]transcriptMessage{base, append})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	view.Frame()
	if got := a.genuiPanelStore().Snapshot(key); len(got.Items) != 1 {
		t.Fatal("complete JSON from an unstable live source touched the panel")
	}
	append.Live = false
	append.Text = "```dsh-ui\n{\"panel\":true,\"append\":true,\"items\":[{\"type\":\"text\",\"content\":\"new\"}]\n```"
	a.transcript.upsert(append)
	view.Frame()
	if len(a.genuiPanelStore().Snapshot(key).Items) != 1 {
		t.Fatal("truncated settled append merged partial content")
	}
	append = genuiPanelMessage("2", `{"panel":true,"append":true,"items":[{"type":"text","content":"new"}]}`)
	a.transcript.upsert(append)
	view.Frame()
	view.Frame()
	if got := a.genuiPanelStore().Snapshot(key); len(got.Items) != 2 || got.Items[1].String("content") != "new" {
		t.Fatalf("completion was lost or appended more than once: %+v", got)
	}
}

func TestGenuiPanelNativeAppendKeepsDraftReplaceResetsAndSessionsStaySeparate(t *testing.T) {
	a := genuiPanelFixture(t)
	base := genuiPanelMessage("1", `{"panel":true,"title":"Profile","items":[{"type":"input","id":"name","label":"Panel name","value":"Original"}]}`)
	a.transcript.set([]transcriptMessage{base})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Panel name"); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Ctrl, ui.KeyA)
	view.Type("Ada")
	delta := genuiPanelMessage("2", `{"panel":true,"append":true,"items":[{"type":"text","content":"Appended summary"}]}`)
	a.transcript.upsert(delta)
	view.Frame()
	genuiPanelAssertInput(t, view, "Panel name", "Ada")
	if !view.HasText("Appended summary") {
		t.Fatal("append was treated as replace")
	}
	if err := view.Click("折叠 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	genuiPanelAssertInput(t, view, "Panel name", "Ada")
	owner := a.sessionID
	a.sessionID = "another-session"
	a.transcript.set([]transcriptMessage{genuiPanelMessage("1", `{"panel":true,"title":"Other session","items":[{"type":"input","id":"name","label":"Other name","value":"Other"}]}`)})
	view.Frame()
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	genuiPanelAssertInput(t, view, "Other name", "Other")
	a.sessionID = owner
	a.transcript.set([]transcriptMessage{base, delta})
	view.Frame()
	genuiPanelAssertInput(t, view, "Panel name", "Ada")
	a.transcript.upsert(genuiPanelMessage("3", `{"panel":true,"title":"Replacement","items":[{"type":"input","id":"name","label":"Panel name","value":"Reset"}]}`))
	view.Frame()
	genuiPanelAssertInput(t, view, "Panel name", "Reset")
	if view.HasText("Appended summary") {
		t.Fatal("replace kept old appended items")
	}
}

func TestGenuiPanelNativeCloseAndReopenDoesNotResurrectOldFences(t *testing.T) {
	a := genuiPanelFixture(t)
	a.stateDir = t.TempDir()
	message := genuiPanelMessage("10", `{"panel":true,"title":"Closable","items":[{"type":"text","content":"Closed content"}]}`)
	a.transcript.set([]transcriptMessage{message})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return []transcriptMessage{message} })
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("关闭 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	if a.genuiPanelStore().Snapshot(key) != nil || view.HasText("Closed content") {
		t.Fatal("explicit dock close left its old panel alive")
	}
	// Simulate a desktop reopening the same session and replaying the actual
	// historical fence. The filesystem checkpoint must preserve its close barrier.
	reopened := genuiPanelFixture(t)
	reopened.project, reopened.sessionID, reopened.stateDir = a.project, a.sessionID, a.stateDir
	reopened.transcript.set([]transcriptMessage{message})
	reopenedView := genuiPanelNativeView(reopened, func() []transcriptMessage { return []transcriptMessage{message} })
	reopenedView.Frame()
	if reopened.genuiPanelStore().Snapshot(key) != nil || reopenedView.HasText("Closed content") {
		t.Fatal("reopening or historical remount resurrected a dismissed panel")
	}
	reopened.transcript.upsert(genuiPanelMessage("11", `{"panel":true,"append":true,"title":"New panel","items":[{"type":"text","content":"New content"}]}`))
	reopenedView.Frame()
	if err := reopenedView.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if !reopenedView.HasText("New content") || reopenedView.HasText("Closed content") {
		t.Fatal("new append did not start a new panel after the close barrier")
	}
}

func TestGenuiPanelStripCloseUsesSameReplayBarrier(t *testing.T) {
	a := genuiPanelFixture(t)
	message := genuiPanelMessage("10", `{"panel":true,"items":[{"type":"text","content":"strip close"}]}`)
	a.transcript.set([]transcriptMessage{message})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	tab := genuiPanelTabFor(t, a)
	ui.NewTester(func(c *ui.Context) { a.rightbarCloseTab(c, tab.id) }, 1280, 800).Frame()
	view.Frame()
	if a.genuiPanelStore().Snapshot(genuiPanelSessionKey(a.project.Path, a.sessionID)) != nil {
		t.Fatal("native tab close did not establish the panel replay barrier")
	}
	for _, tab := range a.rightbarPanelOwner().tabs {
		if tab.kind == genuiPanelTabKind {
			t.Fatal("history scan recreated a panel tab after its strip close")
		}
	}
}

func TestGenuiPanelNativeDraftSurvivesFilesystemReopen(t *testing.T) {
	a := genuiPanelFixture(t)
	a.stateDir = t.TempDir()
	base := genuiPanelMessage("10", `{"panel":true,"title":"Persistent panel","items":[{"type":"input","id":"name","label":"Saved name","value":"Original"}]}`)
	a.transcript.set([]transcriptMessage{base})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Saved name"); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Ctrl, ui.KeyA)
	view.Type("Saved draft")
	view.Frame()
	if a.storageError != "" {
		t.Fatal(a.storageError)
	}
	reopened := genuiPanelFixture(t)
	reopened.project, reopened.sessionID, reopened.stateDir = a.project, a.sessionID, a.stateDir
	reopened.transcript.set([]transcriptMessage{base})
	restored := genuiPanelNativeView(reopened, func() []transcriptMessage { return nil })
	genuiPanelAssertInput(t, restored, "Saved name", "Saved draft")
	reopened.transcript.upsert(genuiPanelMessage("11", `{"panel":true,"append":true,"items":[{"type":"text","content":"After reopening"}]}`))
	restored.Frame()
	genuiPanelAssertInput(t, restored, "Saved name", "Saved draft")
	if !restored.HasText("After reopening") {
		t.Fatal("append after checkpoint restore dropped the persisted base")
	}
}

func TestGenuiPanelNativeButtonUsesOriginalSessionDSHTransport(t *testing.T) {
	a := genuiPanelFixture(t)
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
	bridge := filepath.Join(root, "panel-record.mjs")
	recorder := `import {createInterface} from 'node:readline';
import {writeFileSync} from 'node:fs';
console.log(JSON.stringify({kind:'ready',clientModules:['@changfenhuang/dsh-genui']}));
for await(const line of createInterface({input:process.stdin})) {
 const q=JSON.parse(line);
 if(q.op==='send') writeFileSync('panel-sent.json',JSON.stringify(q));
 console.log(JSON.stringify({kind:'response',id:q.requestId,ok:true,value:null}));
}`
	if err := os.WriteFile(bridge, []byte(recorder), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: root, StateDir: filepath.Join(root, "state"), BridgePath: bridge, WorkingDirectory: root})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	a.ctx, a.client, a.draft = ctx, client, "Keep composer draft"
	a.sending = map[string]bool{a.sessionID: true}
	updates := make(chan func(), 4)
	a.runtimeUI = func(fn func()) { updates <- fn }
	a.transcript.set([]transcriptMessage{genuiPanelMessage("10", `{"panel":true,"title":"Panel action","items":[{"type":"button","label":"Send panel action","action":"continue"}]}`)})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Send panel action"); err != nil {
		t.Fatal(err)
	}
	select {
	case update := <-updates:
		update()
	case <-ctx.Done():
		t.Fatal("native panel action did not complete production DSH transport")
	}
	raw, err := os.ReadFile(filepath.Join(root, "panel-sent.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sent struct{ Op, SessionID, Prompt string }
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Op != "send" || sent.SessionID != "panel-owner" || sent.Prompt != `[genui-action] continue {"label":"Send panel action","type":"button"}` {
		t.Fatalf("panel action used wrong conversation/protocol: %s", raw)
	}
	if a.draft != "Keep composer draft" || !a.sending["panel-owner"] {
		t.Fatal("panel action consumed or changed composer ownership")
	}
	state := a.genuiPanelSessionFor(a.project.Path, a.sessionID)
	owner, oldClient := state.owner, state.client
	a.sessionID = "different-session"
	a.sendGenuiAction(owner, oldClient, genui.Action{ID: "stale-panel"})
	if len(updates) != 0 {
		t.Fatal("a stale panel callback targeted the newly selected conversation")
	}
}

func TestGenuiPanelSourceOrderDoesNotDependOnHistoryInsertion(t *testing.T) {
	id, order, ok := genuiPanelSource(transcriptMessage{ID: "123:4"}, 9)
	if !ok || id != `["assistant",123,4,9]` || order != (genui.PanelOrder{123, 4, 9}) {
		t.Fatalf("durable structural source=%s order=%v ok=%v", id, order, ok)
	}
	for _, row := range []transcriptMessage{{ID: "live:uuid", Live: true}, {ID: "123", Live: true}, {ID: "uuid"}, {ID: "-1"}, {ID: "123:bad"}} {
		if _, _, ok := genuiPanelSource(row, 1); ok {
			t.Fatalf("unstable identity was assigned an invented order: %+v", row)
		}
	}
}

func genuiPanelAssertInput(t *testing.T, view *ui.Tester, label, want string) {
	t.Helper()
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Ctrl, ui.KeyA)
	view.Key(ui.Ctrl, ui.KeyC)
	if got := view.Clipboard(); got != want {
		t.Fatalf("%s=%q; want %q", label, got, want)
	}
}

func genuiPanelEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	path := filepath.Join(".research", "genui-panel-evidence", name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
