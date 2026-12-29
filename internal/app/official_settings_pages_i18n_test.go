package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSettingsPluginPagesRenderEnglishCopy pins the four official plugin pages to
// the en dictionary. Every line they wrote in Chinese — page headers, row labels,
// hints, invalid copy, help rules, menu options and the templates whose {id},
// {path}, {ref} and {fields} placeholders are filled after translation — must
// render its official English text, and none of the Chinese originals may leak.
func TestSettingsPluginPagesRenderEnglishCopy(t *testing.T) {
	for _, test := range []struct {
		page    string
		id      string
		absent  []string
		present []string
	}{
		{
			page: "terminal (shell)",
			id:   "shell",
			absent: []string{
				"终端",
				"限制每条命令最多能跑多久、最多输出多少内容。",
				"命令超时（毫秒）",
				"单条命令允许运行多久，超时即终止。",
				"单流输出上限（字节）",
				"超出部分会转存到临时文件，而不是被丢弃。",
			},
			present: []string{
				"Shell",
				"Limit how long each command may run and how much it may output.",
				"Command timeout (ms)",
				"How long one command may run before it is terminated.",
				"Output cap per stream (bytes)",
				"Output beyond this spills to a temporary file rather than being lost.",
				"Save",
			},
		},
		{
			page: "agent loop",
			id:   "agent-loop",
			absent: []string{
				"Agent 循环",
				"控制 Agent 派发工具调用的方式。",
				"并行工具调用数",
				"同一步内最多同时运行多少个可并行的调用。",
			},
			present: []string{
				"Agent loop",
				"Control how the Agent dispatches tool calls.",
				"Parallel tool calls",
				"Upper bound on parallel-safe calls running at once within one step.",
				"Save",
			},
		},
		{
			page: "subagent",
			id:   "subagent",
			absent: []string{
				"子智能体",
				"设置子智能体的递归层级、数量和模型。",
				"运行限制",
				"最大递归深度",
				"最大递归深度说明",
				"限制 Agent 创建子智能体的递归层级。",
				"0 · 禁用子智能体",
				"1 · 仅允许主 Agent 创建子智能体",
				"如果某个工具单独设置了最大递归深度，以该工具的设置为准。",
				"子智能体并行数量上限",
				"子智能体并行数量上限说明",
				"同一主 Agent 下",
				"模型选择",
				"允许 Agent 为子智能体选择模型",
				"关闭后，子智能体使用配置的默认模型或继承父 Agent 的模型；已选模型会保留。",
			},
			present: []string{
				"Subagent",
				"Set Subagent recursion depth, count, and models.",
				"Limits",
				"Maximum recursion depth",
				"About maximum recursion depth",
				"Limits how many levels of Subagents an Agent can create.",
				"0 · Disable Subagents",
				"1 · Only the main Agent can create Subagents",
				"If a tool defines its own maximum recursion depth, that setting takes precedence.",
				"Subagent parallelism limit",
				"About the Subagent parallelism limit",
				"Total live Subagents under the same main Agent, across all recursion levels. The main Agent is excluded. New start requests are rejected when the limit is reached.",
				"Model selection",
				"Allow agents to choose models for Subagents",
				"Subagents use configured defaults or inherit the parent agent's model. Saved model choices are retained.",
				"Save",
			},
		},
	} {
		t.Run(test.page, func(t *testing.T) {
			a := settingsPagesFixture(t)
			a.settings.active = test.id
			view := settingsFallbackView(a)
			view.SetLocale("en-US")
			assertSettingsPageTexts(t, view, test.id, test.absent, test.present)
		})
	}
}

// TestSettingsWebSearchPageRendersEnglishCopy covers the web page's provider
// menus and both provider panels: the menus' option labels, the selected
// provider's rows, and the three templates that splice an id, a path, a
// credential reference and the overriding fields into official English copy.
func TestSettingsWebSearchPageRendersEnglishCopy(t *testing.T) {
	t.Run("api providers", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.active = "web-search"
		view := settingsFallbackView(a)
		view.SetLocale("en-US")
		assertSettingsPageTexts(t, view, "web-search", []string{
			"网页搜索与获取",
			"选择网页搜索与网页获取使用的提供方。",
			"网页搜索提供方",
			"网页获取提供方",
			"每次搜索结果数",
			"每次搜索返回的结果条数，1–50，默认 10。",
			"计费方式",
			"自动",
			"跟随当前会话的 DeepSeek 账号或 API Key",
		}, []string{
			"Web search and fetch",
			"Choose the providers web search and web fetch use.",
			"Web search provider",
			"Web fetch provider",
			"Results per search",
			"Results returned per search: 1 to 50, default 10.",
			"Billing",
			"Automatic",
			"Follows the conversation's DeepSeek account or API key; with other models, uses the API key first, then the signed-in account.",
			"DeepSeek Search API",
			"Save",
		})
		// The other billing options live in the select's menu; opening it proves
		// their labels resolve through the dictionary too.
		if err := view.Click("Automatic"); err != nil {
			t.Fatalf("open billing menu: %v", err)
		}
		view.Frame()
		assertSettingsPageTexts(t, view, "web-search billing menu", []string{
			"已登录的 DeepSeek 账号",
		}, []string{
			"Signed-in DeepSeek account",
		})
	})

	t.Run("billing modes", func(t *testing.T) {
		for _, mode := range []struct{ value, chinese, english string }{
			{"account", "需要先登录 DeepSeek 账号。", "Requires signing in to DeepSeek."},
			{"api-key", "使用「模型」页配置的 API Key，需要先配置。", "Uses the API key from the Models page; set one first."},
		} {
			a := settingsPagesFixture(t)
			api := settingsPagesWebAPINamespace()
			api.Value = json.RawMessage(`{"count":10,"searchBilling":"` + mode.value + `","fetchBilling":"auto","searchBaseURL":"","searchApiKeyEnv":"","fetchBaseURL":"","fetchApiKeyEnv":""}`)
			api.User = json.RawMessage(`{}`)
			a.settings.namespaces[5] = api
			a.settings.active = "web-search"
			view := settingsFallbackView(a)
			view.SetLocale("en-US")
			assertSettingsPageTexts(t, view, "web-search billing "+mode.value,
				[]string{mode.chinese}, []string{mode.english})
		}
	})

	t.Run("legacy provider", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.namespaces[4] = settingsPagesWebNamespace("deepseek-official", "http")
		legacy := settingsPagesWebLegacyNamespace()
		legacy.Secrets = []settingsSecretView{{Path: []string{"apiKey"}, Set: true}}
		a.settings.namespaces[6] = legacy
		a.settings.active = "web-search"
		view := settingsFallbackView(a)
		view.SetLocale("en-US")
		assertSettingsPageTexts(t, view, "web-search", []string{
			"网页搜索提供方",
			"网页获取提供方",
			"单次请求最多搜索次数",
			"每次 Messages 请求允许的服务端搜索次数上限，须为正整数，默认 5",
			"填写含 API 前缀的地址；留空时使用官方地址；程序追加 /messages",
			"账号模型发起的请求使用已登录账号",
			"留空则保持已存储的密钥",
			"已配置密钥。",
			"DeepSeek 服务端搜索",
			"本机直接获取",
		}, []string{
			"Web search provider",
			"Web fetch provider",
			"Maximum searches per request",
			"Maximum server-side searches per Messages request: a positive integer, default 5.",
			"Include the API prefix. Leave blank to use the official address. The provider appends /messages.",
			"Uses the signed-in account on account-model requests; otherwise uses this API key (DEEPSEEK_API_KEY), shared with Models by default.",
			"A key is configured.",
			"DeepSeek server-side search",
			"Direct fetch",
			"Save",
		})
		// A placeholder is painted, not an element, so read it from the
		// accessibility tree rather than from Texts.
		key, ok := view.AccessByRole(ui.RoleTextField, "API Key")
		if !ok {
			t.Fatalf("legacy key field is missing: %v", view.AccessAll())
		}
		if key.Placeholder != "Enter the API key, or leave the field empty to keep the stored one." {
			t.Fatalf("legacy key placeholder is %q", key.Placeholder)
		}
		// The positive-integer rule is invalid copy, drawn only for a rejected
		// draft; it must resolve through the dictionary too.
		settingsPagesTypeField(t, view, "Maximum searches per request", "abc")
		if strings.Contains(strings.Join(view.Texts(), "\n"), "请填正整数") {
			t.Fatalf("invalid maxUses copy stayed Chinese: %v", view.Texts())
		}
		if !view.HasText("Enter a positive integer, or leave blank to use the default.") {
			t.Fatalf("invalid maxUses copy is not the official English: %v", view.Texts())
		}
	})

	t.Run("automatic provider", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.namespaces[4] = settingsPagesWebNamespace("", "http")
		a.settings.active = "web-search"
		view := settingsFallbackView(a)
		view.SetLocale("en-US")
		assertSettingsPageTexts(t, view, "web-search", []string{
			"自动选择",
			"网页搜索与获取指南",
			"跟随当前会话的模型：DeepSeek 模型使用 DeepSeek 服务端搜索，搜索不按次收费；其他模型使用 DeepSeek Search API。",
		}, []string{
			"Automatic",
			"Search & Fetch guide",
			"Follows the conversation's model: DeepSeek models use DeepSeek server-side search, which has no per-search charge; other models use DeepSeek Search API.",
		})
	})

	t.Run("billing override", func(t *testing.T) {
		a := settingsPagesFixture(t)
		api := settingsPagesWebAPINamespace()
		api.Value = json.RawMessage(`{"count":10,"searchBilling":"auto","searchBaseURL":"https://api.example.com/v1","searchApiKeyEnv":"SEARCH_KEY","fetchBaseURL":"","fetchApiKeyEnv":""}`)
		api.User = json.RawMessage(`{"searchBaseURL":"https://api.example.com/v1","searchApiKeyEnv":"SEARCH_KEY"}`)
		a.settings.namespaces[5] = api
		a.settings.active = "web-search"
		view := settingsFallbackView(a)
		view.SetLocale("en-US")
		assertSettingsPageTexts(t, view, "web-search", []string{
			"已被 searchBaseURL、searchApiKeyEnv 覆盖",
		}, []string{
			"Overridden by searchBaseURL, searchApiKeyEnv",
		})
	})

	t.Run("unloaded provider", func(t *testing.T) {
		a := settingsPagesFixture(t)
		a.settings.namespaces[4] = settingsPagesWebNamespace("third-party-search", "third-party-fetch")
		a.settings.active = "web-search"
		view := settingsFallbackView(a)
		view.SetLocale("en-US")
		assertSettingsPageTexts(t, view, "web-search", []string{
			"third-party-search（未加载）",
			"third-party-fetch（未加载）",
			"请在该插件自己的设置中配置",
		}, []string{
			"third-party-search (not loaded)",
			"third-party-fetch (not loaded)",
		})
		if view.HasText("Configure this provider in its own plugin settings.") {
			t.Fatal("a missing provider has no known plugin settings")
		}
		// The official card only points to plugin settings for a registered
		// provider, never for an unrecognized saved id.
		a.settings.webProviders.list.Search = []webProviderInfo{{ID: "third-party-search"}}
		view.Frame()
		assertSettingsPageTexts(t, view, "web-search", []string{
			"third-party-search (not loaded)",
			"请在该插件自己的设置中配置",
		}, []string{
			"Configure this provider in its own plugin settings.",
		})
	})
}

// assertSettingsPageTexts checks that no Chinese original and every English
// counterpart is in the frame's texts.
func assertSettingsPageTexts(t *testing.T, view *ui.Tester, page string, absent, present []string) {
	t.Helper()
	texts := strings.Join(view.Texts(), "\n")
	for _, text := range absent {
		if strings.Contains(texts, text) {
			t.Errorf("%s still renders Chinese %q: %v", page, text, view.Texts())
		}
	}
	for _, text := range present {
		if !strings.Contains(texts, text) {
			t.Errorf("%s is missing English %q: %v", page, text, view.Texts())
		}
	}
}
