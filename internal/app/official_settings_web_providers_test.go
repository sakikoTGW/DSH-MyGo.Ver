package app

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func webProvidersFixture(t *testing.T, search, fetch string) (*desktop, *ui.Tester) {
	t.Helper()
	a := settingsPagesFixture(t)
	a.settings.namespaces[4] = settingsPagesWebNamespace(search, fetch)
	a.settings.webProviders = nil
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.settingsWebSearchPage(c) })
	}, 460, 680)
	view.SetLocale("zh-CN")
	view.Frame()
	return a, view
}

func nextWebProvidersRead(t *testing.T, a *desktop) adminRequest {
	t.Helper()
	if len(a.admin.queue) != 1 {
		t.Fatalf("expected one shared provider read, got %#v", a.admin.queue)
	}
	req := a.admin.queue[0]
	a.admin.queue = nil
	want := []any{map[string]any{"namespace": "web", "method": "listProviders", "args": []any{}}}
	if req.service != "remote" || req.method != "invoke" || !reflect.DeepEqual(req.args, want) {
		t.Fatalf("unexpected registry call: %#v", req)
	}
	return req
}

func TestSettingsWebProvidersRegistry(t *testing.T) {
	a, view := webProvidersFixture(t, "one", "mirror")
	if !view.HasText("正在读取提供方列表…") || !view.HasText("one") || strings.Contains(strings.Join(view.Texts(), "\n"), "未加载") {
		t.Fatalf("unconfirmed selection: %v", view.Texts())
	}
	nextWebProvidersRead(t, a).done(json.RawMessage(`{
		"search":[{"id":"one","title":"Orbit","description":{"zh":"本地搜索","en":"Local search"}},
			{"id":"deepseek-official"},{"id":"two","title":"Orbit"},{"id":"deepseek-search-api"}],
		"fetch":[{"id":"mirror","description":"Plain text"},{"id":"http"}]
	}`), nil)
	view.Frame()
	for _, text := range []string{"Orbit · one", "本地搜索", "mirror", "Plain text"} {
		if !strings.Contains(strings.Join(view.Texts(), "\n"), text) {
			t.Fatalf("missing provider %q: %v", text, view.Texts())
		}
	}
	a.settings.writable = false
	view.SetLocale("en-US")
	view.Frame()
	assertSettingsPageTexts(t, view, "providers", []string{"本地搜索"}, []string{"Local search", "Plain text"})
	for _, name := range []string{"Web search provider", "Web fetch provider"} {
		if control, ok := view.AccessByRole(ui.RolePopUpButton, name); !ok || !control.Disabled {
			t.Fatalf("no disabled %q: %v", name, view.AccessAll())
		}
	}
	if len(a.admin.queue) != 0 {
		t.Fatal("changing locale or read-only state fetched the list again")
	}
	a.settings.writable = true
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("Orbit · one"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("自动选择") {
		t.Fatal("a composed provider cannot be reset to automatic selection")
	}
	if err := view.Click("Orbit · two"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 1 || a.admin.queue[0].service != "settings" || a.admin.queue[0].args[0] != "web" {
		t.Fatalf("unexpected save: %#v", a.admin.queue)
	}
	ops, ok := a.admin.queue[0].args[1].([]settingsPathOp)
	if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "searchProvider" || ops[0].Value != "two" {
		t.Fatalf("expected a registry id, got %#v", ops)
	}
}

func TestSettingsWebProvidersFailureAndRetry(t *testing.T) {
	a, view := webProvidersFixture(t, "deepseek-search-api", "http")
	nextWebProvidersRead(t, a).done(json.RawMessage(`{"fetch":[]}`), nil)
	view.Frame()
	if !view.HasText("重试") || !view.HasText("每次搜索结果数") || len(a.admin.queue) != 0 {
		t.Fatalf("incomplete reply should preserve selected controls: %v", view.Texts())
	}
	view.SetLocale("en-US")
	view.Frame()
	assertSettingsPageTexts(t, view, "providers", []string{"重试", "(not loaded)"}, []string{"Retry", "Couldn't load the provider list"})
	if err := view.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	nextWebProvidersRead(t, a).done(json.RawMessage(`{"search":[],"fetch":[]}`), nil)
	view.Frame()
	assertSettingsPageTexts(t, view, "providers", []string{"Retry", "Results per search"}, []string{"DeepSeek Search API (not loaded)", "Direct fetch (not loaded)"})
	if len(a.settings.edits["web"]) > 0 || len(a.admin.queue) != 0 {
		t.Fatal("provider disappearance wrote settings or retried a successful read")
	}
}

func TestSettingsWebProvidersRefreshOwnership(t *testing.T) {
	a, view := webProvidersFixture(t, "one", "http")
	notify := func(selected bool) {
		owner := &dsh.Client{}
		a.client, a.admin.client = owner, owner
		r := &projectRuntime{client: owner}
		if !selected {
			r.client = &dsh.Client{}
		}
		a.dispatchHostEvent(r, dsh.Event{Type: "web/providers-changed"})
		a.client, a.admin.client = nil, nil
	}
	older := nextWebProvidersRead(t, a)
	notify(false)
	if a.settings.webProviders.stale {
		t.Fatal("background workspace invalidated the active list")
	}
	notify(true)
	notify(true)
	view.Frame()
	nextWebProvidersRead(t, a).done(json.RawMessage(`{"search":[{"id":"one","title":"Fresh"}],"fetch":[]}`), nil)
	older.done(json.RawMessage(`{"search":[],"fetch":[]}`), nil)
	view.Frame()
	if !view.HasText("Fresh") {
		t.Fatalf("a superseded reply replaced the new one: %v", view.Texts())
	}
	notify(true)
	view.Frame()
	nextWebProvidersRead(t, a).done(nil, errors.New("temporary failure"))
	view.Frame()
	if !view.HasText("Fresh") || !view.HasText("重试") {
		t.Fatalf("failed refresh dropped previous results: %v", view.Texts())
	}
	notify(true)
	view.Frame()
	oldHost := nextWebProvidersRead(t, a)
	a.admin.epoch++
	view.Frame()
	oldHost.done(json.RawMessage(`{"search":[{"id":"one","title":"Old"}],"fetch":[]}`), nil)
	view.Frame()
	if view.HasText("Old") || view.HasText("Fresh") || !view.HasText("one") {
		t.Fatalf("previous Host leaked a provider into the new workspace: %v", view.Texts())
	}
	nextWebProvidersRead(t, a).done(json.RawMessage(`{"search":[{"id":"one","title":"Current"}],"fetch":[]}`), nil)
	view.Frame()
	if !view.HasText("Current") {
		t.Fatalf("new Host did not get its own read: %v", view.Texts())
	}
}
