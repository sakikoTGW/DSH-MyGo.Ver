package nativeplugin

import (
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// Each acceptance compiles TSX with the real CLI, then loads its unmodified IR
// and logic through LoadDir. A renderSlot callback routes to the same live ledger.
func compileOwnedChildren(t *testing.T, legacy bool) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(root, "tests", "native-plugin", "fixtures", "slot-owned-children")
	if legacy {
		source, err := os.ReadFile(filepath.Join(fixture, "src", "client", "index.tsx"))
		if err != nil {
			t.Fatal(err)
		}
		old := string(source)
		old = strings.Replace(old, ", children: { 'shell.owned.child': { kind: 'single', scope: 'root' } }", "", 1)
		old = strings.Replace(old, ", children: { 'shell.owned.leaf': { kind: 'single', scope: 'root' } }", "", 1)
		temporary := t.TempDir()
		if err := os.MkdirAll(filepath.Join(temporary, "src", "client"), 0700); err != nil {
			t.Fatal(err)
		}
		manifest, err := os.ReadFile(filepath.Join(fixture, "package.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(temporary, "package.json"), manifest, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(temporary, "src", "client", "index.tsx"), []byte(old), 0600); err != nil {
			t.Fatal(err)
		}
		fixture = temporary
	}
	output := t.TempDir()
	command := exec.Command("node", filepath.Join(root, "tools", "native-plugin-compiler", "dist", "cli.js"), "compile", fixture, "-o", output, "--apply-effects", "fail")
	command.Env = append(os.Environ(), "NODE_PATH="+filepath.Join(root, "tools", "native-plugin-compiler", "node_modules"))
	if log, err := command.CombinedOutput(); err != nil {
		t.Fatalf("formal compiler: %v: %s", err, log)
	}
	return output
}

func ownedChildrenRuntime(t *testing.T, output string) *Runtime {
	t.Helper()
	var runtime *Runtime
	var err error
	runtime, err = LoadDir(output, Options{SlotContent: func(name string) (SlotContribution, bool) {
		return SlotContribution{Name: name, Render: func(c *ui.Context, props map[string]any) { runtime.RenderSlot(c, name, props) }}, true
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return runtime
}

func ownedChildrenView(runtime *Runtime) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			runtime.RenderSlot(c, "shell.overlay", nil)
			runtime.RenderSlot(c, "shell.owned.independent", nil)
		})
	}, 600, 360)
}

func TestCompiledOwnedChildrenApplyRendersAndUnloads(t *testing.T) {
	runtime := ownedChildrenRuntime(t, compileOwnedChildren(t, false))
	view := ownedChildrenView(runtime)
	if problems := runtime.Problems(); len(problems) != 0 {
		t.Fatalf("actual compiled Apply/render diagnostics: %+v; visible=%v", problems, view.Texts())
	}
	for _, label := range []string{"compiled parent", "compiled child:0", "compiled leaf", "independent extension"} {
		if !view.HasText(label) {
			t.Fatalf("missing %q in compiled consumer: %v", label, view.Texts())
		}
	}
	if err := view.Click("Increment owned child"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("compiled child:1") {
		t.Fatalf("compiled child action/store did not update: %v", view.Texts())
	}
	seen := make(map[string]bool)
	for _, contribution := range runtime.Slots() {
		if contribution.Name == "shell.owned.child" || contribution.Name == "shell.owned.leaf" {
			seen[contribution.Name] = true
			if contribution.Kind != slotsapi.KindSingle {
				t.Fatalf("custom child publishes kind %q, want single", contribution.Kind)
			}
		}
	}
	if len(seen) != 2 {
		t.Fatalf("compiled child contribution metadata missing: %v", seen)
	}
	dir := filepath.Join("..", "..", "..", ".cache", "slot-owned-children-audit")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	image, err := os.Create(filepath.Join(dir, "compiled-consumer.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(image, view.Image()); err != nil {
		image.Close()
		t.Fatal(err)
	}
	image.Close()
	ledger := runtime.ledger
	// Reload is the public document-unload path that retires the old ledger.
	if err := runtime.Reload(compileOwnedChildren(t, true)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shell.owned.child", "shell.owned.leaf", "shell.owned.independent"} {
		if _, live := ledger.registry.Spec(name); live || len(ledger.registry.EntriesOfSlot(name)) != 0 {
			t.Fatalf("unload retained declaration/entries for %q", name)
		}
	}
}

func TestCompiledOwnedChildrenReloadReplacesLegacyHostExtras(t *testing.T) {
	runtime := ownedChildrenRuntime(t, compileOwnedChildren(t, true))
	view := ownedChildrenView(runtime)
	if problems := runtime.Problems(); len(problems) != 0 {
		t.Fatalf("legacy fixture problems: %+v", problems)
	}
	if !view.HasText("compiled leaf") {
		t.Fatalf("legacy extension missing: %v", view.Texts())
	}
	old := runtime.ledger
	if spec, live := old.registry.Spec("shell.owned.child"); !live || spec.Kind != slotsapi.KindList {
		t.Fatalf("legacy fixture did not exercise host fallback: %+v live=%v", spec, live)
	}
	if err := runtime.Reload(compileOwnedChildren(t, false)); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if problems := runtime.Problems(); len(problems) != 0 {
		t.Fatalf("rebuilt actual Apply problems: %+v", problems)
	}
	if !view.HasText("compiled leaf") || !view.HasText("compiled child:0") || !view.HasText("independent extension") {
		t.Fatalf("reload lost compiled descendants: %v", view.Texts())
	}
	if _, live := old.registry.Spec("shell.owned.child"); live {
		t.Fatal("old host-owned declaration survived rebuild")
	}
	if spec, live := runtime.ledger.registry.Spec("shell.owned.child"); !live || spec.Kind != slotsapi.KindSingle {
		t.Fatalf("new parent declaration = %+v live=%v", spec, live)
	}
}

func TestSlotOwnedChildrenLiveCascadeAndForeignConflict(t *testing.T) {
	const document = "{\"version\":0,\"plugin\":{\"name\":\"@mygo-fixture/live-owned-children\",\"entry\":\"logic.js\",\"root\":\"parent\"},\"components\":{\"cBase\":{\"render\":\"base\",\"hooks\":[]},\"cParent\":{\"render\":\"parent\",\"hooks\":[]},\"cChild\":{\"render\":\"child\",\"hooks\":[]},\"cLeaf\":{\"render\":\"leaf\",\"hooks\":[]},\"cForeign\":{\"render\":\"foreign\",\"hooks\":[]}},\"nodes\":{\"base\":{\"kind\":\"text\",\"value\":\"independent live base\"},\"parent\":{\"kind\":\"element\",\"tag\":\"div\",\"children\":[\"parentText\",\"childSlot\"]},\"parentText\":{\"kind\":\"text\",\"value\":\"live parent\"},\"childSlot\":{\"kind\":\"slot\",\"name\":\"shell.owned.live.child\"},\"child\":{\"kind\":\"element\",\"tag\":\"div\",\"children\":[\"childText\",\"leafSlot\"]},\"childText\":{\"kind\":\"text\",\"value\":\"live child\"},\"leafSlot\":{\"kind\":\"slot\",\"name\":\"shell.owned.live.leaf\"},\"leaf\":{\"kind\":\"text\",\"value\":\"live leaf\"},\"foreign\":{\"kind\":\"text\",\"value\":\"foreign must not render\"}},\"slots\":[{\"name\":\"shell.owned.live.independent\",\"component\":\"cBase\"}]}"
	const program = "(function(){var api,removeParent,removeChild,removeLeaf,previousChildren=[];globalThis.__np={apply:function(ctx){api=ctx},mount:function(){removeParent=api.slots.register({name:'shell.overlay',id:'live-parent',children:{'shell.owned.live.child':{kind:'single',scope:'root'}}},'cParent');removeChild=api.slots.register({name:'shell.owned.live.child',children:{'shell.owned.live.leaf':{kind:'single',scope:'root'}}},'cChild');removeLeaf=api.slots.register({name:'shell.owned.live.leaf'},'cLeaf')},foreign:function(){try{api.slots.register({name:'shell.overlay',id:'other-owner',children:{'shell.owned.live.child':{kind:'single',scope:'root'}}},'cForeign')}catch(e){return String(e)}throw Error('foreign owner accepted')},claimHost:function(){try{api.slots.register({name:'shell.overlay',id:'host-thief',children:{'shell.owned.live.independent':{kind:'list',scope:'root'}}},'cForeign')}catch(e){return String(e)}throw Error('host declaration stolen')},unmount:function(){previousChildren=[removeChild,removeLeaf];removeParent()},lateChild:function(){try{api.slots.register({name:'shell.owned.live.child',id:'late'},'cLeaf')}catch(e){return String(e)}throw Error('late child resurrected closed parent')},releaseChildren:function(){previousChildren.forEach(function(dispose){dispose()})}}})();"
	var runtime *Runtime
	runtime = newHandRuntime(t, document, program, Options{SlotContent: func(name string) (SlotContribution, bool) {
		return SlotContribution{Name: name, Render: func(c *ui.Context, props map[string]any) { runtime.RenderSlot(c, name, props) }}, true
	}})
	call := func(name string) any {
		t.Helper()
		value, err := runtime.logic.Call(name, Call{})
		if err != nil {
			t.Fatalf("actual ctx.slots %s: %v", name, err)
		}
		return value
	}
	call("mount")
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			for _, name := range runtime.SlotNames() {
				if name == "shell.overlay" || name == "shell.owned.live.child" {
					runtime.RenderSlot(c, name, nil)
				}
			}
			runtime.RenderSlot(c, "shell.owned.live.independent", nil)
		})
	}, 600, 300)
	if !view.HasText("live parent") || !view.HasText("live child") || !view.HasText("live leaf") {
		t.Fatalf("live tree missing: %v", view.Texts())
	}
	for _, name := range []string{"foreign", "claimHost"} {
		if message, _ := call(name).(string); !strings.Contains(message, "slot-already-declared") {
			t.Fatalf("%s did not reject genuine duplicate declaration: %q", name, message)
		}
	}
	call("unmount")
	for _, name := range runtime.SlotNames() {
		if name == "shell.owned.live.child" || name == "shell.owned.live.leaf" {
			t.Fatalf("parent collapse left a public orphan contribution: %s", name)
		}
	}
	view.Frame()
	for _, name := range []string{"shell.owned.live.child", "shell.owned.live.leaf"} {
		if _, live := runtime.ledger.registry.Spec(name); live || len(runtime.ledger.registry.EntriesOfSlot(name)) != 0 {
			t.Fatalf("parent disposal retained %s", name)
		}
	}
	if view.HasText("live child") || view.HasText("live leaf") || !view.HasText("independent live base") {
		t.Fatalf("cascade or independent lifetime wrong: %v", view.Texts())
	}
	message, _ := call("lateChild").(string)
	if !strings.Contains(message, "no seat") && !strings.Contains(message, "not declared") && !strings.Contains(message, "undeclared") {
		t.Fatalf("late child was not rejected as undeclared: %q", message)
	}
	if _, live := runtime.ledger.registry.Spec("shell.owned.live.child"); live {
		t.Fatal("host resurrected a child after parent disposal")
	}
	// Re-enter the same components without caller cleanup. Old handles remain
	// idempotent even when released after this fresh occurrence.
	call("mount")
	call("releaseChildren")
	view.Frame()
	if !view.HasText("live child") || !view.HasText("live leaf") {
		t.Fatalf("fresh parent declaration did not re-enter: %v", view.Texts())
	}
	// A document replacement uses the same child component identities. Old
	// declaration callbacks must never delete the new generation's metadata.
	oldLedger := runtime.ledger
	var next map[string]any
	if err := json.Unmarshal([]byte(document), &next); err != nil {
		t.Fatal(err)
	}
	next["nodes"].(map[string]any)["childText"].(map[string]any)["value"] = "next generation child"
	next["slots"] = []map[string]any{
		{"name": "shell.owned.live.independent", "component": "cBase"},
		{"name": "shell.overlay", "component": "cParent", "id": "live-parent", "children": map[string]any{"shell.owned.live.child": map[string]any{"kind": "single", "scope": "root"}}},
		{"name": "shell.owned.live.child", "component": "cChild", "children": map[string]any{"shell.owned.live.leaf": map[string]any{"kind": "single", "scope": "root"}}},
		{"name": "shell.owned.live.leaf", "component": "cLeaf"},
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, IRFileName), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LogicFileName), []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Reload(dir); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("next generation child") || !view.HasText("live leaf") {
		t.Fatalf("reload lost new generation: %v", view.Texts())
	}
	for _, entry := range runtime.Slots() {
		if entry.Name == "shell.owned.live.child" || entry.Name == "shell.owned.live.leaf" {
			if entry.Kind != slotsapi.KindSingle {
				t.Fatalf("old callback deleted new metadata: %+v", entry)
			}
		}
	}
	for _, name := range []string{"shell.owned.live.child", "shell.owned.live.leaf"} {
		if _, live := oldLedger.registry.Spec(name); live {
			t.Fatalf("old generation retained %s", name)
		}
		if _, live := runtime.ledger.registry.Spec(name); !live {
			t.Fatalf("new generation lost %s", name)
		}
	}
	if problems := runtime.Problems(); len(problems) != 0 {
		t.Fatalf("live registration diagnostics: %+v", problems)
	}
}
