package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// presetDefaultFixture renders the Agent-presets settings page against a fake
// admin bridge and returns the desktop with the roster already read.
func presetDefaultFixture(t *testing.T) *desktop {
	t.Helper()
	a := settingsFallbackFixture(t)
	// ensureSettingsLoaded initializes these maps beside writable; the fixture
	// states the same loaded document by hand.
	a.settings.edits = map[string]map[string]settingsPathOp{}
	a.settings.drafts = map[string]map[string]any{}
	a.settings.stale = map[string]bool{}
	a.settings.namespaces = append(a.settings.namespaces, settingsNamespaceView{
		NS: "agent-preset-registry", Revision: 3,
		Value: json.RawMessage(`{"default":"standard"}`),
	})
	a.settings.presetsLoaded = true
	a.settings.presets = []agentPresetView{
		{ID: "standard", IsDefault: true, Name: "标准模式"},
		{ID: "minimal", Name: "极简模式"},
	}
	a.settings.active = "agent-presets"
	return a
}

func TestAgentPresetChatUsesInstalledRosterAndOfficialCopy(t *testing.T) {
	a := presetDefaultFixture(t)
	if _, ok := settingsFallbackView(a).Find("设为新任务默认: 聊天模式"); ok {
		t.Fatal("chat mode appeared on an older host")
	}
	a.settings.presets = append(a.settings.presets, agentPresetView{ID: "chat"})
	view := settingsFallbackView(a)
	if err := view.Click("设为新任务默认: 聊天模式"); err != nil {
		t.Fatal(err)
	}
	mutateOp(t, takeAdminRequest(t, a), "chat")
	guide := agentPresetGuides["chat"]
	if !strings.Contains(guide.explanation, "联网搜索") || guide.usage == "" {
		t.Fatalf("missing chat guide: %#v", guide)
	}
	custom := agentPresetView{ID: "chat", Name: "My chat", Description: "My tools"}
	if name, description := localizedAgentPresetCopy(nil, custom); name != custom.Name || description != custom.Description {
		t.Fatalf("custom chat copy lost: %q %q", name, description)
	}
}

func TestAgentPresetChatHeroFollowsHostLocale(t *testing.T) {
	a := presetDefaultFixture(t)
	a.settings.presets = []agentPresetView{{ID: "standard"}, {ID: "chat", IsDefault: true}}
	for locale, label := range map[string]string{"zh-CN": "聊天模式", "en-US": "Chat mode"} {
		view := ui.NewTester(a.heroAgentPreset, 860, 240)
		view.SetLocale(locale)
		if _, ok := view.Find(label); !ok {
			t.Fatalf("%s hero selections = %v, want %q", locale, view.Texts(), label)
		}
	}
}

func TestAgentPresetChatHeaderShowsCapabilityAndKeepsSessionSelection(t *testing.T) {
	a := presetDefaultFixture(t)
	a.settings.presets = append(a.settings.presets, agentPresetView{ID: "chat"})
	a.sessionID, a.sessionTitle, a.sessionMeta.AgentPreset = "existing", "问候", "chat"
	a.addMessage("1", "user", "你好", "", "")
	view := ui.NewTester(a.conversationHeader, 1050, 92)
	view.SetLocale("zh-CN")
	if !view.HasText("聊天模式") || !view.HasText("仅网页工具") {
		t.Fatalf("chat header lost the current session or its tool limit: %v", view.Texts())
	}
	a.sessionMeta.AgentPreset = "standard"
	view.Frame()
	if !view.HasText("标准模式") || view.HasText("仅网页工具") {
		t.Fatalf("standard mode inherited a chat restriction: %v", view.Texts())
	}
}

// Exercise the actual desktop, native menus, SDK preset registry and settings
// writer with isolated homes. Never submit a prompt or use existing credentials.
func TestInstalledRuntimeAgentPresetDesktopFlow(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to exercise the installed SDK")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	path := t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{
		NodePath: os.Getenv("DSH_MYGO_TEST_NODE"), RuntimeRoot: root, StateDir: t.TempDir(),
		ManagementStateDir: t.TempDir(), WorkingDirectory: path, Unified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	a := &desktop{ctx: ctx, client: client, stateDir: t.TempDir(), welcomeDismissed: true, running: map[string]bool{}}
	a.project.Path, a.project.Name = path, "测试工作区"
	a.admin.client = client
	a.account.loaded, a.modelEditor.loaded = true, true
	a.account.view = &accountView{Status: "signed-out"}
	a.plugins.Status = "ready"
	updates := make(chan func(), 64)
	a.runtimeUI = func(fn func()) {
		select {
		case updates <- fn:
		case <-ctx.Done():
		}
	}
	view := ui.NewTester(a.view, 1448, 898)
	view.SetLocale("zh-CN")
	await := func(label string, ready func() bool) {
		t.Helper()
		timeout := time.NewTimer(15 * time.Second)
		defer timeout.Stop()
		for !ready() {
			select {
			case fn := <-updates:
				fn()
				view.Frame()
			case <-timeout.C:
				t.Fatalf("%s: %s %s %s %v", label, a.notice, a.settings.error, a.settings.presetsError, view.Texts())
			}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v, visible %v", label, err, view.Texts())
		}
	}
	capture := func(name string) {
		t.Helper()
		if dir := os.Getenv("DSH_MYGO_COMPATIBILITY_EVIDENCE"); dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(filepath.Join(dir, "preset-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, view.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	await("preset roster", func() bool { return a.settings.presetsLoaded })
	click("新会话")
	await("create a blank session", func() bool { return a.sessionID != "" && !a.opening })
	click("标准模式")
	menu := view.Menu()
	capture("menu")
	for _, label := range []string{"标准模式", "PTC 模式", "极简模式", "创造模式"} {
		if !slices.Contains(menu, label) {
			t.Fatalf("missing %q in %v", label, menu)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh-web-app", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "./presets/chat.patch.yml") {
		if slices.Contains(menu, "聊天模式") {
			t.Fatalf("the old Host advertised a chat preset: %v", menu)
		}
		return
	}
	if err := view.ChooseMenuItem("聊天模式"); err != nil {
		t.Fatalf("chat mode in %v: %v", menu, err)
	}
	await("new chat session", func() bool { return a.sessionID != "" && a.sessionMeta.AgentPreset == "chat" })
	if !view.HasText(chatPresetCapabilities(nil)) {
		t.Fatalf("chat tools were not explained: %v", view.Texts())
	}
	capture("chat")
	click("聊天模式")
	if err := view.ChooseMenuItem("标准模式"); err != nil {
		t.Fatal(err)
	}
	await("return to standard mode", func() bool { return a.sessionMeta.AgentPreset == "standard" })
	if view.HasText(chatPresetCapabilities(nil)) {
		t.Fatal("chat-only tool notice remained on the standard composer")
	}
	view.KeyAt(ui.Cmd, ui.KeyComma)
	click("Agent 预设")
	click("设为新任务默认: 聊天模式")
	await("saved chat default", func() bool {
		return a.settingsAgentPresetSelectedDefault() == "chat" && a.settings.presetsLoaded
	})
	if a.sessionMeta.AgentPreset != "standard" {
		t.Fatal("changing a default rewrote the active session")
	}
	if count := strings.Count(strings.Join(view.Texts(), "\n"), "设置已保存。"); count != 1 {
		t.Fatalf("expected one confirmation of the setting, got %d", count)
	}
	capture("settings")
	click("模式说明: 聊天模式")
	if !view.HasText("模式说明 · 聊天模式") {
		t.Fatalf("chat explanation did not open: %v", view.Texts())
	}
	capture("guide")
	click("关闭")
	click("如何使用: 聊天模式")
	if !view.HasText("如何使用 · 聊天模式") {
		t.Fatalf("chat usage examples did not open: %v", view.Texts())
	}
	click("关闭")
	click("查看配置: 聊天模式")
	await("official chat configuration", func() bool {
		state := a.settings.presetDetails["chat"]
		return state != nil && state.loaded
	})
	if content := a.settings.presetDetails["chat"].document.Content; !strings.Contains(content, "web_search") || !strings.Contains(content, "web_fetch") || strings.Contains(content, "tool-bash") {
		t.Fatalf("unexpected installed chat composition: %s", content)
	}
	capture("config")
}

// TestAgentPresetCardClickRequestsSelectedDefaultMutation pins the card's
// selection action: clicking it must submit settings.mutate for the registry's
// selectedDefault field, not merely restyle the card.
func TestAgentPresetCardClickRequestsSelectedDefaultMutation(t *testing.T) {
	a := presetDefaultFixture(t)
	view := settingsFallbackView(a)
	if err := view.Click("设为新任务默认: 极简模式"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) == 0 {
		t.Fatal("selecting a preset card did not request a settings mutation")
	}
	request := a.admin.queue[len(a.admin.queue)-1]
	if request.service != "settings" || request.method != "mutate" {
		t.Fatalf("card click called %s/%s, want settings/mutate", request.service, request.method)
	}
	if len(request.args) != 3 {
		t.Fatalf("mutate args = %#v", request.args)
	}
	if ns, _ := request.args[0].(string); ns != "agent-preset-registry" {
		t.Fatalf("mutate namespace = %#v", request.args[0])
	}
	ops, ok := request.args[1].([]settingsPathOp)
	if !ok || len(ops) != 1 {
		t.Fatalf("mutate ops = %#v", request.args[1])
	}
	if len(ops[0].Path) != 1 || ops[0].Path[0] != "selectedDefault" || ops[0].Value != "minimal" {
		t.Fatalf("mutate op = %#v", ops[0])
	}
}

// TestAgentPresetCardDefaultSurvivesMissingDescribeEntry covers a settings
// document that has not caught up with the registry namespace: either the
// describe read is answering a reload (the cache is marked not loaded but still
// names the pre-write revision) or the namespace is absent from it. The click
// still has to reach settings.mutate, without inventing a revision fence.
func TestAgentPresetCardDefaultSurvivesMissingDescribeEntry(t *testing.T) {
	for _, test := range []struct {
		name  string
		stale bool
	}{{"reload in flight", false}, {"namespace absent", true}} {
		t.Run(test.name, func(t *testing.T) {
			a := presetDefaultFixture(t)
			a.settings.loaded = false
			if test.stale {
				a.settings.namespaces = nil
			}
			view := settingsFallbackView(a)
			if err := view.Click("设为新任务默认: 极简模式"); err != nil {
				t.Fatal(err)
			}
			if len(a.admin.queue) == 0 {
				t.Fatal("selecting a preset card did not request a settings mutation")
			}
			request := a.admin.queue[len(a.admin.queue)-1]
			if fence := mutateOp(t, request, "minimal"); fence != nil {
				t.Fatalf("revision fence = %#v, want none while the document reloads", fence)
			}
		})
	}
}

// presetMutationReply answers one settings.mutate call the way the Host does:
// the namespace's new redacted view.
func presetMutationReply(ns string, revision int, value string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"ns":%q,"value":%s,"revision":%d,"base":{},"user":{}}`, ns, value, revision))
}

// takeAdminRequest pops the request head, as the fake bridge answering it.
func takeAdminRequest(t *testing.T, a *desktop) adminRequest {
	t.Helper()
	if len(a.admin.queue) == 0 {
		t.Fatal("no admin request was queued")
	}
	request := a.admin.queue[0]
	a.admin.queue = a.admin.queue[1:]
	return request
}

// mutateOp asserts request is one settings.mutate of the registry's
// selectedDefault field and returns its revision fence.
func mutateOp(t *testing.T, request adminRequest, wantValue string) any {
	t.Helper()
	if request.service != "settings" || request.method != "mutate" {
		t.Fatalf("call = %s/%s, want settings/mutate", request.service, request.method)
	}
	if len(request.args) != 2 && (len(request.args) != 3 || request.args[2] == nil) {
		t.Fatalf("mutate args = %#v", request.args)
	}
	if ns, _ := request.args[0].(string); ns != settingsAgentPresetNS {
		t.Fatalf("mutate namespace = %#v", request.args[0])
	}
	ops, ok := request.args[1].([]settingsPathOp)
	if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "selectedDefault" || ops[0].Value != wantValue {
		t.Fatalf("mutate ops = %#v, want selectedDefault=%s", request.args[1], wantValue)
	}
	if len(request.args) == 2 {
		return nil
	}
	return request.args[2]
}

// TestAgentPresetDefaultAppliesChoiceQueuedDuringSave covers the acceptance
// race: the preset card the runner clicks next can be pressed while the
// previous card's write is still settling, because the roster read that labels
// the cards is older than the write. The choice must survive instead of being
// dropped, and it must fence on the revision the settled write returned.
func TestAgentPresetDefaultAppliesChoiceQueuedDuringSave(t *testing.T) {
	a := presetDefaultFixture(t)
	view := settingsFallbackView(a)
	if err := view.Click("设为新任务默认: 极简模式"); err != nil {
		t.Fatal(err)
	}
	first := takeAdminRequest(t, a)
	if fence := mutateOp(t, first, "minimal"); fence != int64(3) {
		t.Fatalf("first fence = %#v, want the described revision 3", fence)
	}
	// The next click lands before the Host answered the first write.
	a.setAgentPresetDefault("standard")
	if len(a.admin.queue) != 0 {
		t.Fatalf("second write was submitted while the first was in flight: %#v", a.admin.queue)
	}
	first.done(presetMutationReply(settingsAgentPresetNS, 4, `{"default":"standard","selectedDefault":"minimal"}`), nil)
	if len(a.admin.queue) != 1 {
		t.Fatalf("queued choice was dropped when the in-flight write settled: %#v", a.admin.queue)
	}
	second := takeAdminRequest(t, a)
	if fence := mutateOp(t, second, "standard"); fence != int64(4) {
		t.Fatalf("queued write fence = %#v, want the settled revision 4", fence)
	}
	second.done(presetMutationReply(settingsAgentPresetNS, 5, `{"default":"standard","selectedDefault":"standard"}`), nil)
	if got := a.settingsAgentPresetSelectedDefault(); got != "standard" {
		t.Fatalf("selected default = %q, want standard", got)
	}
}

// TestAgentPresetDefaultRefusedWriteStaysVisible keeps the official failure
// surface: a refused write leaves the error and never paints the card as the
// new default (section-store.ts:115).
func TestAgentPresetDefaultRefusedWriteStaysVisible(t *testing.T) {
	a := presetDefaultFixture(t)
	view := settingsFallbackView(a)
	if err := view.Click("设为新任务默认: 极简模式"); err != nil {
		t.Fatal(err)
	}
	request := takeAdminRequest(t, a)
	mutateOp(t, request, "minimal")
	request.done(nil, errors.New(`settings namespace "agent-preset-registry" changed since it was read (expected revision 3, now 4)`))
	if a.settings.error == "" {
		t.Fatal("refused default write produced no error")
	}
	if got := a.settingsAgentPresetSelectedDefault(); got != "standard" {
		t.Fatalf("refused write changed the selected default to %q", got)
	}
	// A conflict leaves the cached revision stale; the refused click re-reads so
	// the next one fences on the document the Host actually holds.
	if len(a.admin.queue) != 1 || a.admin.queue[0].service != "settings" || a.admin.queue[0].method != "describe" {
		t.Fatalf("refused write did not re-read the document: %#v", a.admin.queue)
	}
}

// TestAgentPresetCardsFollowCommittedDefault pins the card labels to the
// settings value the write returns, without waiting for a roster read.
func TestAgentPresetCardsFollowCommittedDefault(t *testing.T) {
	a := presetDefaultFixture(t)
	view := settingsFallbackView(a)
	// The document has no selectedDefault yet: the roster's resolved default
	// marks the standard card, and it does not take the selection action.
	if _, ok := view.AccessByRole(ui.RoleButton, "新任务默认: 标准模式"); !ok {
		t.Fatalf("default card missing from the accessibility tree: %v", view.Texts())
	}
	if err := view.Click("设为新任务默认: 极简模式"); err != nil {
		t.Fatal(err)
	}
	request := takeAdminRequest(t, a)
	request.done(presetMutationReply(settingsAgentPresetNS, 4, `{"default":"standard","selectedDefault":"minimal"}`), nil)
	view.Frame()
	defaultCard, ok := view.AccessByRole(ui.RoleButton, "新任务默认: 极简模式")
	if !ok {
		t.Fatal("committed default did not move the card's 新任务默认 label")
	}
	if !defaultCard.Disabled {
		t.Fatal("the default card still takes a selection action")
	}
	other, ok := view.AccessByRole(ui.RoleButton, "设为新任务默认: 标准模式")
	if !ok || other.Disabled {
		t.Fatal("the previous default card did not become selectable again")
	}
}

// realSettingsDesktop loads one settings document from the installed runtime.
func realSettingsDesktop(t *testing.T) (*desktop, *dsh.Client, func()) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for the real settings service")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	state := t.TempDir()
	cfg := dsh.Config{NodePath: os.Getenv("DSH_MYGO_TEST_NODE"), RuntimeRoot: root, StateDir: state, ManagementStateDir: state, WorkingDirectory: t.TempDir(), Administration: true}
	client, err := dsh.New(ctx, cfg)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	a := &desktop{stateDir: t.TempDir()}
	a.admin.connecting = true
	a.account.loaded = true
	a.account.view = &accountView{Status: "signed-out"}
	a.plugins.Status = "ready"
	a.modelEditor.loaded = true
	return a, client, func() { _ = client.Close(); cancel() }
}

func drainAdmin(t *testing.T, a *desktop, client *dsh.Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	for len(a.admin.queue) > 0 {
		request := a.admin.queue[0]
		a.admin.queue = a.admin.queue[1:]
		raw, err := client.Call(ctx, request.service, request.method, request.args...)
		request.done(raw, err)
	}
}

// TestInstalledRuntimeAgentPresetRegistryWrite follows the card click through
// the installed settings service: describe, select, mutate, and the persisted
// selectedDefault.
func TestInstalledRuntimeAgentPresetRegistryWrite(t *testing.T) {
	a, client, done := realSettingsDesktop(t)
	defer done()
	a.ensureSettingsLoaded(false)
	drainAdmin(t, a, client)
	if !a.settings.loaded || !a.settings.writable {
		t.Fatalf("real settings describe failed: %q", a.settings.loadError)
	}
	entry, ok := a.settingsNamespace("agent-preset-registry")
	if !ok {
		names := make([]string, 0, len(a.settings.namespaces))
		for _, item := range a.settings.namespaces {
			names = append(names, item.NS)
		}
		t.Fatalf("installed runtime does not describe agent-preset-registry: %v", names)
	}
	t.Logf("agent-preset-registry revision %d value %s", entry.Revision, entry.Value)
	a.settings.presetsLoaded = true
	a.settings.presets = []agentPresetView{{ID: "standard", IsDefault: true}, {ID: "minimal"}}
	a.settings.active = "agent-presets"
	view := settingsFallbackView(a)
	if err := view.Click("设为新任务默认: 极简模式"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) == 0 {
		t.Fatal("card click did not request settings.mutate")
	}
	request := a.admin.queue[len(a.admin.queue)-1]
	t.Logf("mutate args: ns=%#v ops=%#v revision=%#v", request.args[0], request.args[1], request.args[2])
	drainAdmin(t, a, client)
	if a.settings.error != "" {
		t.Fatalf("real mutation failed: %s", a.settings.error)
	}
	updated, ok := a.settingsNamespace("agent-preset-registry")
	if !ok {
		t.Fatal("registry namespace disappeared after the mutation")
	}
	var value map[string]any
	if err := json.Unmarshal(updated.Value, &value); err != nil {
		t.Fatal(err)
	}
	if value["selectedDefault"] != "minimal" {
		t.Fatalf("persisted selectedDefault = %#v, want minimal", value["selectedDefault"])
	}
	// Reproduce the acceptance run's reload window: settingsDocumentChanged
	// clears `loaded` while the next describe is in flight, so the cached
	// namespace view still names the revision the write replaced. Without a
	// current snapshot the write carries no revision fence, as the official card
	// action does (settings-store.ts:35), and the Host must still accept it.
	a.settings.loaded = false
	view.Frame()
	if err := view.Click("设为新任务默认: 标准模式"); err != nil {
		t.Fatalf("click during the document reload: %v", err)
	}
	if len(a.admin.queue) == 0 {
		t.Fatal("card click during the document reload did not request settings.mutate")
	}
	request = a.admin.queue[len(a.admin.queue)-1]
	if len(request.args) != 2 {
		t.Fatalf("expected no revision during the reload, got %#v", request.args)
	}
	t.Logf("unfenced mutate args: ns=%#v ops=%#v", request.args[0], request.args[1])
	drainAdmin(t, a, client)
	if a.settings.error != "" {
		t.Fatalf("unfenced real mutation failed: %s", a.settings.error)
	}
	updated, ok = a.settingsNamespace("agent-preset-registry")
	if !ok {
		t.Fatal("registry namespace missing after the unfenced mutation")
	}
	value = nil
	if err := json.Unmarshal(updated.Value, &value); err != nil {
		t.Fatal(err)
	}
	if value["selectedDefault"] != "standard" {
		t.Fatalf("persisted selectedDefault = %#v, want standard", value["selectedDefault"])
	}
	if got := a.settingsAgentPresetSelectedDefault(); got != "standard" {
		t.Fatalf("selected default after the reload = %q, want standard", got)
	}
}
