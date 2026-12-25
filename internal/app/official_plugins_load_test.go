package app

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPluginManagerFetchesPresetsOnlyOnInventoryPage(t *testing.T) {
	a := pluginTestDesktop()
	p := &a.plugins
	p.inventoryDeferred = true
	var reply func(json.RawMessage, error)
	p.call = func(service, method string, _ []any, done func(json.RawMessage, error)) {
		if service != "pluginInventory" || method != "list" || reply != nil {
			t.Fatalf("unexpected request %s.%s", service, method)
		}
		reply = done
	}
	pluginTestView(a, 900, 680)
	if reply != nil {
		t.Fatal("installed list requested presets")
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.pluginsInventoryView(c) })
	}, 900, 680)
	view.Frame()
	if !p.Loading || reply == nil {
		t.Fatal("inventory page skipped presets")
	}
	// A slow but successful response can arrive after the timeout notice.
	p.Loading, p.Status, p.Error = false, "error", "timeout"
	reply(json.RawMessage(`{"managementAvailable":true,"agentPresets":[{"id":"main"}]}`), nil)
	view.Frame()
	if p.Status != "ready" || p.Error != "" || p.Loading || p.inventoryDeferred || len(p.Inventory.AgentPresets) == 0 {
		t.Fatalf("late inventory did not recover: %+v", p)
	}
}

func TestPluginManagerFastPathPublishesOneGeneration(t *testing.T) {
	a := pluginTestDesktop()
	p := &a.plugins
	p.Bundles = []pluginBundle{{Name: "old"}}
	calls := map[string]func(json.RawMessage, error){}
	p.call = func(service, method string, _ []any, done func(json.RawMessage, error)) {
		calls[service+"."+method] = done
	}
	a.loadPluginCatalog(true)
	entries, bundles := calls["pluginManager.listPlugins"], calls["pluginManager.listBundles"]
	if entries == nil || bundles == nil || len(calls) != 2 {
		t.Fatalf("expected two concurrent manager reads, got %v", calls)
	}
	entries(json.RawMessage(`[{"entryId":"item"}]`), nil)
	if !p.Loading || len(p.Entries) != 0 || p.Bundles[0].Name != "old" {
		t.Fatal("published a partial catalog")
	}
	bundles(json.RawMessage(`[{"name":"new"}]`), nil)
	if p.Loading || p.Status != "ready" || !p.inventoryDeferred || len(p.Bundles) != 1 || p.Bundles[0].Name != "new" || len(p.Entries) != 1 || p.Entries[0].EntryID != "item" || len(p.Inventory.Entries) != 1 || !p.Inventory.ManagementAvailable {
		t.Fatalf("catalog not published: %+v", p)
	}
}

func TestPluginManagerFastPathRechecksReadOnlyHost(t *testing.T) {
	a := pluginTestDesktop()
	p := &a.plugins
	p.Bundles = []pluginBundle{{Name: "old"}}
	p.call = func(service, method string, _ []any, done func(json.RawMessage, error)) {
		switch service + "." + method {
		case "pluginManager.listPlugins":
			done(nil, errors.New("profile disabled"))
		case "pluginManager.listBundles":
			done(json.RawMessage(`[{"name":"removed"}]`), nil)
		case "pluginInventory.list":
			done(json.RawMessage(`{"managementAvailable":false,"entries":[{"entryId":"only"}]}`), nil)
		default:
			t.Fatal(service, method)
		}
	}
	a.loadPluginCatalog(true)
	if p.Loading || p.Status != "unavailable" || p.inventoryDeferred || len(p.Bundles) != 0 || p.Inventory.ManagementAvailable || len(p.Entries) != 1 || p.Entries[0].EntryID != "only" {
		t.Fatalf("stale management controls: %+v", p)
	}
}
