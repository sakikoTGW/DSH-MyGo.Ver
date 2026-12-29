package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// settingsPagesNamespace builds one settings.describe namespace for the four
// plugin pages, with the schema the Host publishes for its fields.
func settingsPagesNamespace(ns, value, base, user, schema string) settingsNamespaceView {
	return settingsNamespaceView{
		NS: ns, Revision: 3,
		Value:  json.RawMessage(value),
		Base:   json.RawMessage(base),
		User:   json.RawMessage(user),
		Schema: json.RawMessage(schema),
	}
}

func settingsPagesShellNamespace() settingsNamespaceView {
	return settingsPagesNamespace("pwsh-sandbox",
		`{"timeoutMs":120000,"maxOutputBytes":64000}`,
		`{"timeoutMs":120000,"maxOutputBytes":64000}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"timeoutMs":2,"maxOutputBytes":3}},"2":{"type":"number","meta":{"default":120000}},"3":{"type":"number","meta":{"default":64000}}}}`)
}

func settingsPagesAgentLoopNamespace() settingsNamespaceView {
	return settingsPagesNamespace("agent-loop",
		`{"maxParallelToolCalls":4}`,
		`{"maxParallelToolCalls":4}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"maxParallelToolCalls":2}},"2":{"type":"number","meta":{"default":4}}}}`)
}

func settingsPagesSubagentNamespace() settingsNamespaceView {
	return settingsPagesNamespace("subagent",
		`{"maxDepth":1,"maxActiveSubagents":8}`,
		`{"maxDepth":1,"maxActiveSubagents":8}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"maxDepth":2,"maxActiveSubagents":3}},"2":{"type":"number","meta":{"default":1}},"3":{"type":"number","meta":{"default":8}}}}`)
}

func settingsPagesSubagentModelsNamespace(allowed string) settingsNamespaceView {
	return settingsPagesNamespace("subagent-model-selection-settings",
		`{"enabled":false,"allowedModels":`+allowed+`}`,
		`{"enabled":false,"allowedModels":[]}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"enabled":2,"allowedModels":3}},"2":{"type":"boolean","meta":{"default":false}},"3":{"type":"array","inner":4},"4":{"type":"object","dict":{"provider":5,"model":6}},"5":{"type":"string"},"6":{"type":"string"}}}`)
}

func settingsPagesWebNamespace(searchProvider, fetchProvider string) settingsNamespaceView {
	return settingsPagesNamespace("web",
		`{"searchProvider":"`+searchProvider+`","fetchProvider":"`+fetchProvider+`"}`,
		`{"searchProvider":"`+searchProvider+`","fetchProvider":"`+fetchProvider+`"}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"searchProvider":2,"fetchProvider":2}},"2":{"type":"string"}}}`)
}

func settingsPagesWebAPINamespace() settingsNamespaceView {
	return settingsPagesNamespace("web-deepseek-api",
		`{"count":10,"searchBilling":"auto","fetchBilling":"auto","searchBaseURL":"","searchApiKeyEnv":"","fetchBaseURL":"","fetchApiKeyEnv":""}`,
		`{"count":10,"searchBilling":"auto","fetchBilling":"auto"}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"count":2,"searchBilling":3,"fetchBilling":3,"searchBaseURL":4,"searchApiKeyEnv":4,"fetchBaseURL":4,"fetchApiKeyEnv":4}},"2":{"type":"number","meta":{"default":10}},"3":{"type":"string"},"4":{"type":"string"}}}`)
}

func settingsPagesWebLegacyNamespace() settingsNamespaceView {
	return settingsPagesNamespace("web-search-deepseek",
		`{"apiKeyEnv":"DEEPSEEK_API_KEY","baseURL":"","maxUses":5}`,
		`{"apiKeyEnv":"DEEPSEEK_API_KEY","baseURL":"","maxUses":5}`,
		`{}`,
		`{"uid":1,"refs":{"1":{"type":"object","dict":{"apiKeyEnv":2,"baseURL":2,"maxUses":3}},"2":{"type":"string"},"3":{"type":"number","meta":{"default":5}}}}`)
}

// settingsPagesFixture is the settings document of a deployment that serves all
// four plugin pages. The model catalog is pre-loaded: a page must not ask the
// Host for it when the snapshot is already there.
func settingsPagesFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), panel: "settings"}
	a.admin.connecting = true
	a.account.loaded = true
	a.account.view = &accountView{Status: "signed-out"}
	a.plugins.Status = "ready"
	a.modelEditor.loaded = true
	a.settings.loaded, a.settings.writable, a.settings.presetsLoaded = true, true, true
	a.settings.modelsLoaded = true
	var catalog modelCatalogView
	if err := json.Unmarshal([]byte(`{"groups":[{"id":"deepseek","name":"DeepSeek","models":[{"id":"deepseek-chat","name":"DeepSeek Chat"}]}]}`), &catalog); err != nil {
		t.Fatal(err)
	}
	a.settings.models = catalog
	// Save tests start after the provider request has settled. The registry
	// tests drive the actual Remote read separately.
	a.settings.webProviders = &webProviderCatalog{list: &webProviderList{
		Search: []webProviderInfo{{ID: "deepseek-search-api"}, {ID: "deepseek-official"}},
		Fetch:  []webProviderInfo{{ID: "http"}, {ID: "deepseek-fetch-api"}},
	}}
	a.settings.namespaces = []settingsNamespaceView{
		settingsPagesShellNamespace(),
		settingsPagesAgentLoopNamespace(),
		settingsPagesSubagentNamespace(),
		settingsPagesSubagentModelsNamespace(`[]`),
		settingsPagesWebNamespace("deepseek-search-api", "deepseek-fetch-api"),
		settingsPagesWebAPINamespace(),
		settingsPagesWebLegacyNamespace(),
	}
	return a
}

// settingsPagesTypeField types into one of a page's text fields by its
// accessible name. A plugin page draws a visible label above each control, so
// clicking that label would hit the text rather than the field.
func settingsPagesTypeField(t *testing.T, view *ui.Tester, label, value string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("no text field %q: %v", label, view.Texts())
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Key(ui.Cmd, ui.KeyA)
	view.Type(value)
}

// settingsPagesToggle flips the switch or check box with this accessible name.
func settingsPagesToggle(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	for _, role := range []ui.Role{ui.RoleSwitch, ui.RoleCheckBox} {
		if toggle, ok := view.AccessByRole(role, label); ok {
			view.ClickAt(toggle.Bounds.X+toggle.Bounds.W/2, toggle.Bounds.Y+toggle.Bounds.H/2)
			return
		}
	}
	t.Fatalf("no switch %q: %v", label, view.Texts())
}

// TestSettingsPluginPagesRegisterInOfficialOrder pins the settings navigation to
// the official settings.section orders: account -10 (ui-settings-account
// index.ts:327), general 0, models 10 (ui-settings-models index.ts:146),
// 插件管理 15 (ui-plugin-manager index.ts:176-180), Agent 预设 20
// (ui-agent-preset index.ts:284-286). The five plugin pages are `plugins.item`
// rows on the plugin manager page, so they stay out of the modal navigation.
func TestSettingsPluginPagesRegisterInOfficialOrder(t *testing.T) {
	var ids []string
	for _, section := range slots.SettingsSections() {
		ids = append(ids, section.ID)
		switch section.ID {
		case "subagent", "web-search", "agent-loop", "shell", "ui-cua":
			if !section.DialogHidden {
				t.Fatalf("plugin page %q must stay out of modal navigation", section.ID)
			}
		}
	}
	want := []string{"account", "general", "models", "plugins", "agent-presets",
		"plugin-inventory", "subagent", "web-search", "agent-loop", "shell", "ui-cua", "all-settings"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("settings sections = %v, want %v", ids, want)
	}
}

func TestSettingsPluginPagesOpenWithTitleDescriptionAndRows(t *testing.T) {
	a := settingsPagesFixture(t)
	view := settingsFallbackView(a)
	for _, test := range []struct{ label, id, title, description, row string }{
		{"子智能体", "subagent", "子智能体", "设置子智能体的递归层级、数量和模型。", "最大递归深度"},
		{"网页搜索与获取", "web-search", "网页搜索与获取", "选择网页搜索与网页获取使用的提供方。", "网页搜索提供方"},
		{"Agent 循环", "agent-loop", "Agent 循环", "控制 Agent 派发工具调用的方式。", "并行工具调用数"},
		{"终端", "shell", "终端", "限制每条命令最多能跑多久、最多输出多少内容。", "命令超时（毫秒）"},
	} {
		if err := view.Click(test.label); err != nil {
			t.Fatalf("open %s: %v; %v", test.label, err, view.Texts())
		}
		if a.settings.active != test.id {
			t.Fatalf("%s opened %q", test.label, a.settings.active)
		}
		for _, text := range []string{test.title, test.description, test.row} {
			if !view.HasText(text) {
				t.Fatalf("%s did not render %q: %v", test.label, text, view.Texts())
			}
		}
	}
}

func TestSettingsTerminalPageSavesShellNamespace(t *testing.T) {
	a := settingsPagesFixture(t)
	view := settingsFallbackView(a)
	if err := view.Click("终端"); err != nil {
		t.Fatal(err)
	}
	settingsPagesTypeField(t, view, "命令超时（毫秒）", "90000")
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 1 {
		t.Fatalf("save did not reach the Host: %d calls", len(a.admin.queue))
	}
	request := a.admin.queue[0]
	if request.service != "settings" || request.method != "mutate" || request.args[0] != "pwsh-sandbox" {
		t.Fatalf("save did not target the shell namespace: %#v", request.args)
	}
	ops, ok := request.args[1].([]settingsPathOp)
	if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "timeoutMs" || ops[0].Value != float64(90000) {
		t.Fatalf("save did not stage the official field: %#v", request.args[1])
	}
	if request.args[2] != int64(3) {
		t.Fatalf("save did not fence with the namespace revision: %#v", request.args[2])
	}
	request.done(json.RawMessage(`{"ns":"pwsh-sandbox","revision":4,"value":{"timeoutMs":90000,"maxOutputBytes":64000}}`), nil)
	view.Frame()
	if a.settings.error != "" || !view.HasText("设置已保存。") {
		t.Fatalf("accepted save was not reported: error=%q texts=%v", a.settings.error, view.Texts())
	}
	if got := settingsPageValueText(a.settings.drafts["pwsh-sandbox"]["timeoutMs"]); got != "90000" {
		t.Fatalf("accepted value was not read back: %q", got)
	}
}

func TestSettingsAgentLoopBlocksNonNumericAndSavesWholeNumber(t *testing.T) {
	a := settingsPagesFixture(t)
	view := settingsFallbackView(a)
	if err := view.Click("Agent 循环"); err != nil {
		t.Fatal(err)
	}
	settingsPagesTypeField(t, view, "并行工具调用数", "0")
	if !view.HasText("请填数字；留空表示使用默认值。") {
		t.Fatalf("invalid draft did not show the official copy: %v", view.Texts())
	}
	_ = view.Click("保存")
	if len(a.admin.queue) != 0 {
		t.Fatal("invalid draft was saved")
	}
	settingsPagesTypeField(t, view, "并行工具调用数", "6")
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 1 {
		t.Fatalf("valid draft did not save: %d calls", len(a.admin.queue))
	}
	request := a.admin.queue[0]
	ops, ok := request.args[1].([]settingsPathOp)
	if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "maxParallelToolCalls" || ops[0].Value != float64(6) {
		t.Fatalf("agent loop save = %#v", request.args)
	}
	if request.args[0] != "agent-loop" {
		t.Fatalf("agent loop save targeted %v", request.args[0])
	}
}

func TestSettingsSubagentLimitsAndModelsSaveTheirOwnNamespaces(t *testing.T) {
	t.Run("limits", func(t *testing.T) {
		a := settingsPagesFixture(t)
		view := settingsFallbackView(a)
		if err := view.Click("子智能体"); err != nil {
			t.Fatal(err)
		}
		settingsPagesTypeField(t, view, "最大递归深度", "2")
		if err := view.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if len(a.admin.queue) != 1 || a.admin.queue[0].args[0] != "subagent" {
			t.Fatalf("limits save = %#v", a.admin.queue)
		}
		ops, ok := a.admin.queue[0].args[1].([]settingsPathOp)
		if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "maxDepth" || ops[0].Value != float64(2) {
			t.Fatalf("limits save ops = %#v", a.admin.queue[0].args[1])
		}
	})
	t.Run("models", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.namespaces[3] = settingsPagesSubagentModelsNamespace(`[{"provider":"deepseek","model":"deepseek-chat"}]`)
		view := settingsFallbackView(a)
		if err := view.Click("子智能体"); err != nil {
			t.Fatal(err)
		}
		settingsPagesToggle(t, view, "允许 Agent 为子智能体选择模型")
		if !view.HasText("DeepSeek Chat") || !view.HasText("DeepSeek · deepseek/deepseek-chat") {
			t.Fatalf("authorized model was not listed: %v", view.Texts())
		}
		if err := view.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if len(a.admin.queue) != 1 || a.admin.queue[0].args[0] != "subagent-model-selection-settings" {
			t.Fatalf("models save = %#v", a.admin.queue)
		}
		ops, ok := a.admin.queue[0].args[1].([]settingsPathOp)
		if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "enabled" || ops[0].Value != true {
			t.Fatalf("models save ops = %#v", a.admin.queue[0].args[1])
		}
	})
	t.Run("enabled without routes blocks the save", func(t *testing.T) {
		a := settingsPagesFixture(t)
		view := settingsFallbackView(a)
		if err := view.Click("子智能体"); err != nil {
			t.Fatal(err)
		}
		settingsPagesToggle(t, view, "允许 Agent 为子智能体选择模型")
		if !view.HasText("保存前请至少选择一个模型。") {
			t.Fatalf("missing authorization was not reported: %v", view.Texts())
		}
		_ = view.Click("保存")
		if len(a.admin.queue) != 0 {
			t.Fatal("save ran while no model was authorized")
		}
	})
}

func TestSettingsWebSearchPageSavesProviderNamespaces(t *testing.T) {
	t.Run("search api", func(t *testing.T) {
		a := settingsPagesFixture(t)
		view := settingsFallbackView(a)
		if err := view.Click("网页搜索与获取"); err != nil {
			t.Fatal(err)
		}
		if !view.HasText("每次搜索结果数") || !view.HasText("计费方式") {
			t.Fatalf("selected provider panel is missing: %v", view.Texts())
		}
		settingsPagesTypeField(t, view, "每次搜索结果数", "20")
		if err := view.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if len(a.admin.queue) != 1 || a.admin.queue[0].args[0] != "web-deepseek-api" {
			t.Fatalf("search settings save = %#v", a.admin.queue)
		}
		ops, ok := a.admin.queue[0].args[1].([]settingsPathOp)
		if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "count" || ops[0].Value != float64(20) {
			t.Fatalf("search settings save ops = %#v", a.admin.queue[0].args[1])
		}
	})
	t.Run("legacy search", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.namespaces[4] = settingsPagesWebNamespace("deepseek-official", "http")
		view := settingsFallbackView(a)
		if err := view.Click("网页搜索与获取"); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"单次请求最多搜索次数", "Base URL"} {
			if !view.HasText(text) {
				t.Fatalf("legacy panel is missing %q: %v", text, view.Texts())
			}
		}
		settingsPagesTypeField(t, view, "单次请求最多搜索次数", "7")
		if err := view.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if len(a.admin.queue) != 1 || a.admin.queue[0].args[0] != "web-search-deepseek" {
			t.Fatalf("legacy save = %#v", a.admin.queue)
		}
		ops, ok := a.admin.queue[0].args[1].([]settingsPathOp)
		if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "maxUses" || ops[0].Value != float64(7) {
			t.Fatalf("legacy save ops = %#v", a.admin.queue[0].args[1])
		}
	})
	t.Run("billing equal to the composed value clears the override", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.namespaces[5] = settingsPagesNamespace("web-deepseek-api",
			`{"count":10,"searchBilling":"api-key","searchBaseURL":"","searchApiKeyEnv":""}`,
			`{"count":10,"searchBilling":"auto"}`,
			`{"searchBilling":"api-key"}`,
			`{"uid":1,"refs":{"1":{"type":"object","dict":{"count":2,"searchBilling":3,"searchBaseURL":4,"searchApiKeyEnv":4}},"2":{"type":"number","meta":{"default":10}},"3":{"type":"string"},"4":{"type":"string"}}}`)
		view := settingsFallbackView(a)
		if err := view.Click("网页搜索与获取"); err != nil {
			t.Fatal(err)
		}
		if err := view.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if len(a.admin.queue) != 0 {
			t.Fatal("an unedited page wrote settings")
		}
	})
}

func TestSettingsPluginPagesReportUnservedNamespace(t *testing.T) {
	a := settingsPagesFixture(t)
	a.settings.namespaces = nil
	for _, id := range []string{"subagent", "web-search", "agent-loop", "shell"} {
		a.settings.active = id
		view := settingsFallbackView(a)
		if !view.HasText("该插件当前未加载，暂时无法配置。") {
			t.Fatalf("%s did not report the unserved namespace: %v", id, view.Texts())
		}
		if _, ok := view.Find("保存"); ok {
			t.Fatalf("%s offered a save for a namespace nothing serves", id)
		}
	}
}

func TestSettingsPluginPagesReportRefusedSave(t *testing.T) {
	a := settingsPagesFixture(t)
	view := settingsFallbackView(a)
	if err := view.Click("终端"); err != nil {
		t.Fatal(err)
	}
	settingsPagesTypeField(t, view, "命令超时（毫秒）", "90000")
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	a.admin.queue[0].done(nil, errors.New("fixture refused the write"))
	view.Frame()
	if !view.HasText("本部署没有接受这些值，已保留供你修改。") {
		t.Fatalf("refused save did not show the official copy: %v", view.Texts())
	}
	if !view.HasText("fixture refused the write") {
		t.Fatalf("refused save hid the Host's reason: %v", view.Texts())
	}
	if len(a.settings.edits["pwsh-sandbox"]) == 0 {
		t.Fatal("refused save dropped the drafts")
	}
}

func TestSettingsPluginPagesAreReadOnlyWithoutWritableDocument(t *testing.T) {
	a := settingsPagesFixture(t)
	a.settings.writable = false
	view := settingsFallbackView(a)
	if err := view.Click("Agent 循环"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("本部署的设置为只读。") {
		t.Fatalf("read-only document was not reported: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleTextField, "并行工具调用数"); !ok {
		t.Fatalf("read-only page hid its field: %v", view.Texts())
	}
	_ = view.Click("保存")
	if len(a.admin.queue) != 0 {
		t.Fatal("read-only page wrote settings")
	}
}
