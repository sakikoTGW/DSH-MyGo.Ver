package reacthost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserBundleUTF8Preview(t *testing.T) {
	_, rt := testRuntime(t)
	if err := rt.Run(`
		const bytes = new TextEncoder().encode('a文件🌏b');
		if (bytes.length !== 12 || new TextDecoder().decode(bytes.subarray(1,11)) !== '文件🌏')
			throw new Error('UTF-8 preview ignored byte boundaries');
	`); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserBundleGeneratorRejectsUnrelatedScope(t *testing.T) {
	_, rt := testRuntime(t)
	source := []byte(`window.__ModuleLoader__.load({id:"wrong-scope",factory:function() {
		return {apply(ctx) {
			ctx.slots.inject('one', function*() {
				yield ctx.slots.register({name:'two',key:'read'}, function(){});
			});
		}};
	}});`)
	if _, err := rt.LoadBrowserBundle(source, BrowserBundleOptions{}); err == nil || !strings.Contains(err.Error(), "differs from inject scope") {
		t.Fatalf("expected scope mismatch, got %v", err)
	}
}

func TestBrowserBundleGeneratorSlots(t *testing.T) {
	host, rt := testRuntime(t)
	source := []byte(`window.__ModuleLoader__.load({id:"nested",factory:function(require) {
		const React = require('react');
		function Button(){return React.createElement('button', {'aria-label': 'second'}, 'Second');}
		return {inject:['slots'],apply(ctx) {
			ctx.plugin({name:'items',inject:['slots'],apply(child) {
				child.slots.inject('one', () => child.slots.inject('two', function*() {
					yield child.slots.register({name:'one',id:'first'}, Button);
					yield child.slots.register({name:'two',key:'read'}, Button);
				}));
			}});
		}};
	}});`)
	bundle, err := rt.LoadBrowserBundle(source, BrowserBundleOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	if len(bundle.Slots) != 2 || bundle.Slots[0].ID != "first" || bundle.Slots[1].Key != "read" || bundle.Slots[1].ID != "" {
		t.Fatalf("wrong slot identities: %+v", bundle.Slots)
	}
	if err := bundle.RenderSlot(1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(describe(host.Root(), 0), "Second") {
		t.Fatalf("second registration did not render: %s", describe(host.Root(), 0))
	}
}

func TestBrowserBundleInstalledToolViews(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to run the installed client bundle")
	}
	_, rt := testRuntime(t)
	source, err := os.ReadFile(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh-client-ui-tool", "lib", "client.js"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := rt.LoadBrowserBundle(source, BrowserBundleOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	keys := map[string]bool{}
	for _, slot := range b.Slots {
		keys[slot.Name+"/"+slot.Key] = true
	}
	t.Logf("%d registrations, pending %v", len(b.Slots), b.Pending)
	for _, key := range []string{"conversation.chat.node/tool-call", "tool.call.toolview/read", "tool.call.toolview/web_search", "tool.call.toolview/web_fetch"} {
		if !keys[key] {
			t.Errorf("missing registration %s", key)
		}
	}
	if keys["tool.call.toolview/todo_write"] || len(b.Pending) == 0 {
		t.Error("host-dependent todo view must stay pending")
	}
}
