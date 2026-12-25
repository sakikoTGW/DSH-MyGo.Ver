package app

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func pluginRecommendationTurn(t *testing.T) *desktop {
	t.Helper()
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = map[string]*actionCardDraft{} })
	a := actionCardTurn(t, "~~~action-card\n{\"action\":\"enable_official_plugin\",\"title\":\"推荐的工具\",\"brief\":\"需要查询资料\",\"details\":{\"name\":\"example-plugin\"}}\n~~~")
	a.sessionID = "recommendation-session"
	a.transcript.rows[1].MessageID = "f89e9ef5-ad59-47c7-8b3d-392f6e871907"
	return a
}

func pluginRecommendationView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 700)
}

func actionCardHostResponse(t *testing.T, a *desktop, decision *actionCardDecision) json.RawMessage {
	t.Helper()
	card, ok := a.actionCardOf(a.transcript.rows[1], 1)
	if !ok {
		t.Fatal("fixture has no card")
	}
	decisions := map[string]actionCardDecision{}
	if decision != nil {
		decisions[card.ID] = *decision
	}
	raw, err := json.Marshal(map[string]any{
		"proposals": map[string]any{card.ID: map[string]any{"cardId": card.ID, "turn": card.Turn, "action": card.Action, "title": card.Title, "brief": card.Brief, "details": card.Details}},
		"decisions": decisions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPluginRecommendationDirectoryLoadingThenNavigates(t *testing.T) {
	a := pluginRecommendationTurn(t)
	var respond func(json.RawMessage, error)
	acts := 0
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch service + "/" + method {
		case "actionCards/view":
			done(actionCardHostResponse(t, a, nil), nil)
		case "pluginRecommendations/describe":
			if len(args) != 2 || args[0] != a.sessionID || args[1] != a.transcript.rows[1].MessageID {
				t.Fatalf("describe args = %#v", args)
			}
			respond = done
		case "pluginManager/listBundles":
			done(json.RawMessage(`[{"name":"example-plugin","official":true,"optional":true,"enabled":false}]`), nil)
		case "actionCards/act":
			acts++
			t.Fatal("loading or navigation acted on a card")
		default:
			t.Fatalf("unexpected Host call: %s/%s", service, method)
		}
	}
	view := pluginRecommendationView(a)
	view.Frame()
	if respond == nil {
		t.Fatal("describe never requested")
	}
	if err := view.Click("启用"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if acts != 0 {
		t.Fatal("enable ran while describe was loading")
	}
	respond(json.RawMessage(`{"status":"available","title":{"zh":"Host 标题","en":"Host title"},"description":{"zh":"Host 说明"},"enabled":false}`), nil)
	view.Frame()
	if !view.HasText("Host 标题") || !view.HasText("Host 说明") {
		t.Fatalf("missing describe text: %v", view.Texts())
	}
	if err := view.Click("查看详情：Host 标题"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "plugins" || a.plugins.Detail != "example-plugin" || a.plugins.bundle("example-plugin") == nil {
		t.Fatalf("details = %q/%q", a.panel, a.plugins.Detail)
	}
	if a.plugins.bundle("example-plugin").Enabled || acts != 0 {
		t.Fatal("opening details enabled the plugin")
	}
}

func TestPluginRecommendationInstallableRequiresExplicitEnable(t *testing.T) {
	a := pluginRecommendationTurn(t)
	id := a.transcript.rows[1].MessageID
	var decision *actionCardDecision
	acts := 0
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch service + "/" + method {
		case "actionCards/view":
			done(actionCardHostResponse(t, a, decision), nil)
		case "pluginRecommendations/describe":
			done(json.RawMessage(`{"status":"installable","title":{"zh":"示例连接器","en":"Example"},"description":{"zh":"读取示例文档","en":"Read example documents"}}`), nil)
		case "actionCards/act":
			acts++
			if acts != 1 || len(args) < 3 || len(args) > 4 || args[0] != a.sessionID || args[1] != id || args[2] != "enable" {
				t.Fatalf("unexpected card action: %#v", args)
			}
			if len(args) == 4 {
				if payload, _ := json.Marshal(args[3]); string(payload) != "null" {
					t.Fatalf("unexpected install payload: %s", payload)
				}
			}
			decision = &actionCardDecision{CardID: id, Action: "enable_official_plugin", Phase: "failed", Data: json.RawMessage(`{"pendingBuilds":["example"]}`)}
			raw, _ := json.Marshal(map[string]any{"status": "settled", "decision": decision})
			done(raw, nil)
		default:
			t.Fatalf("unexpected call %s/%s", service, method)
		}
	}
	view := pluginRecommendationView(a)
	view.Frame()
	if acts != 0 || !view.HasText("示例连接器") || !view.HasText("读取示例文档") || !slices.Contains(view.Texts(), "安装并启用") {
		t.Fatalf("missing installable offer: %v", view.Texts())
	}
	if err := view.Click("安装并启用"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if acts != 1 || !view.HasText("安装脚本需要批准，请前往插件页确认。") {
		t.Fatalf("missing script approval guidance: %v", view.Texts())
	}
}

func TestPluginRecommendationDirectoryFailureRetries(t *testing.T) {
	a := pluginRecommendationTurn(t)
	var respond func(json.RawMessage, error)
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service == "actionCards" && method == "view" {
			done(actionCardHostResponse(t, a, nil), nil)
			return
		}
		if service != "pluginRecommendations" || method != "describe" {
			t.Fatalf("unexpected call %s/%s", service, method)
		}
		respond = done
	}
	view := pluginRecommendationView(a)
	view.Frame()
	respond(nil, errors.New("describe disconnected"))
	view.Frame()
	if !view.HasText("无法读取插件信息，请重试。") {
		t.Fatalf("failure missing: %v", view.Texts())
	}
	if err := view.Click("重试"); err != nil {
		t.Fatal(err)
	}
	respond(json.RawMessage(`{"status":"available","title":"重新读取后的标题","description":"","enabled":false}`), nil)
	view.Frame()
	if !view.HasText("重新读取后的标题") || view.HasText("无法读取插件信息，请重试。") {
		t.Fatalf("retry failed: %v", view.Texts())
	}
}

func TestPluginRecommendationReflectsHostDescriptionRefresh(t *testing.T) {
	a := pluginRecommendationTurn(t)
	enabled := false
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service == "actionCards" && method == "view" {
			done(actionCardHostResponse(t, a, nil), nil)
			return
		}
		if service != "pluginRecommendations" || method != "describe" {
			t.Fatalf("unexpected call %s/%s", service, method)
		}
		raw, _ := json.Marshal(map[string]any{"status": "available", "title": "Host title", "description": "", "enabled": enabled})
		done(raw, nil)
	}
	view := pluginRecommendationView(a)
	view.Frame()
	if !view.HasText("启用后可在所有会话中使用") {
		t.Fatal("initial offer missing")
	}
	enabled = true
	a.plugins.Revision++
	view.Frame()
	if !view.HasText("已在插件页开启，可查看详情了解运行状态") || view.HasText("启用后可在所有会话中使用") {
		t.Fatalf("refresh failed: %v", view.Texts())
	}
}

func TestPluginRecommendationDirectoryRefusesHostDescriptions(t *testing.T) {
	for _, reason := range []string{"unavailable", "unknown", "not-live-root", "closing"} {
		t.Run(reason, func(t *testing.T) {
			a := pluginRecommendationTurn(t)
			acts := 0
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				switch service + "/" + method {
				case "actionCards/view":
					done(actionCardHostResponse(t, a, nil), nil)
				case "pluginRecommendations/describe":
					raw, _ := json.Marshal(map[string]string{"status": "refused", "reason": reason})
					done(raw, nil)
				case "actionCards/act":
					acts++
					t.Fatal("refused description enabled plugin")
				default:
					t.Fatalf("unexpected call %s/%s", service, method)
				}
			}
			view := pluginRecommendationView(a)
			view.Frame()
			if slices.Contains(view.Texts(), "启用") || !view.HasText("重试") {
				t.Fatalf("refusal still offered enable: %v", view.Texts())
			}
			if acts != 0 {
				t.Fatal("refusal mutated Host")
			}
		})
	}
}

func TestPluginRecommendationRecordedDismissalSurvivesCatalogChange(t *testing.T) {
	a := pluginRecommendationTurn(t)
	decision := &actionCardDecision{CardID: a.transcript.rows[1].MessageID, Action: "enable_official_plugin", Phase: "dismissed"}
	enabled := false
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service == "actionCards" && method == "view" {
			done(actionCardHostResponse(t, a, decision), nil)
			return
		}
		if service != "pluginRecommendations" || method != "describe" {
			t.Fatalf("unexpected call %s/%s", service, method)
		}
		raw, _ := json.Marshal(map[string]any{"status": "available", "title": "Host title", "description": "", "enabled": enabled})
		done(raw, nil)
	}
	view := pluginRecommendationView(a)
	view.Frame()
	enabled = true
	a.plugins.Revision++
	view.Frame()
	if !view.HasText("已忽略") || view.HasText("暂不需要") || view.HasText("已在插件页开启，可查看详情了解运行状态") {
		t.Fatalf("catalog replaced durable outcome: %v", view.Texts())
	}
}
