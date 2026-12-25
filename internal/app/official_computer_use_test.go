package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestComputerUsePluginsAndPermissions(t *testing.T) {
	a := pluginHomeFixture()
	view := pluginTestView(a, 1168, 850)
	view.SetLocale("zh-CN")
	view.Frame()
	if view.HasText("自动电脑操作") {
		t.Fatal("absent plugin shown")
	}
	a.settings.namespaces = append(a.settings.namespaces, settingsNamespaceView{NS: "ui-cua", Revision: 1, Value: json.RawMessage(`{"enabled":true,"blockSystemInput":true,"blockPreview":false}`)})
	allowed, blocked := true, true
	calls := 0
	var oldReply func(json.RawMessage, error)
	a.optionalFeatures.call = func(_ *dsh.Client, service, method string, args []any, done func(json.RawMessage, error)) {
		calls++
		req := args[0].(map[string]any)
		if service != "remote" || method != "invoke" || req["namespace"] != "cuaAccess" {
			t.Fatalf("unexpected call %v", args)
		}
		switch req["method"] {
		case "systemStatus":
			if oldReply == nil {
				oldReply = done
			}
			done(nil, errors.New("helper unavailable"))
		case "applications":
			var grants, denied []computerUseApp
			if allowed {
				grants = []computerUseApp{{"app-A", "绘图板", "C:\\Apps\\Paint.exe"}}
			}
			if blocked {
				denied = []computerUseApp{{"app-B", "日历", ""}}
			}
			raw, _ := json.Marshal(map[string]any{"allowedApps": grants, "blockedApps": denied, "persistentAvailable": true})
			done(raw, nil)
		case "systemInputConfiguration":
			done(json.RawMessage(`{"blocked":true,"writable":true}`), nil)
		case "previewAvailable":
			done(json.RawMessage("true"), nil)
		case "animationsAvailable":
			done(json.RawMessage("false"), nil)
		case "revoke", "retryApproval":
			id := req["args"].([]any)[0]
			switch {
			case id == "app-A" && req["method"] == "revoke":
				allowed = false
			case id == "app-B" && req["method"] == "retryApproval":
				blocked = false
			default:
				t.Fatalf("wrong permission change %v", req)
			}
			done(nil, nil)
		default:
			t.Fatalf("unexpected method %v", req)
		}
	}
	a.settings.writable = false
	view.Frame()
	if sw, ok := view.AccessByRole(ui.RoleSwitch, "启用自动电脑操作"); !ok || !sw.Disabled || calls != 0 {
		t.Fatalf("read only or eager read %v %d", sw, calls)
	}
	a.settings.writable = true
	view.Frame()
	pluginHomeEvidence(t, "computer-use-plugins", view)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %s: %v %v", label, err, view.Texts())
		}
		view.Frame()
	}
	click("自动电脑操作")
	if a.settings.active != "ui-cua" || calls != 5 || !view.HasText("绘图板 · 始终允许") || !view.HasText("日历 · 始终拒绝") || !view.HasText("允许请求使用系统鼠标和键盘") || view.HasText("显示实时预览") != computerPreviewSupported {
		t.Fatalf("computer use page %d %v", calls, view.Texts())
	}
	pluginHomeEvidence(t, "computer-use-permissions", view)
	click("再次询问 绘图板")
	if allowed || !blocked || view.HasText("绘图板 · 始终允许") {
		t.Fatal("revoke not applied")
	}
	click("再次询问 日历")
	if blocked || view.HasText("日历 · 始终拒绝") {
		t.Fatal("retry not applied")
	}
	oldReply(json.RawMessage(`{"platform":"windows","sessionLocked":false}`), nil)
	if a.computerUse.system != nil {
		t.Fatal("stale reply changed current card")
	}
	click("关闭")
	if a.settings.dialogOpen || a.plugins.SettingsPage != "" {
		t.Fatal("did not return to plugins")
	}
}

const computerApproval = `[{"id":"cua-app-access","question":"Allow app?","detail":"Allow access","options":[{"label":"Allow for this session"},{"label":"Deny"},{"label":"Always allow"},{"label":"Always deny"}],"intent":{"kind":"approval","subject":{"name":"绘图板"},"display":{"question":{"zh":"允许智能体自动操作此应用吗？"},"detail":{"zh":"允许后，智能体将能够查看并操作此应用。你可随时在插件设置中管理应用权限。"}},"approve":"Allow for this session","reject":"Deny","remember":{"approve":"Always allow","reject":"Always deny"}}}]`

func TestComputerUseQuestions(t *testing.T) {
	for _, tc := range []struct {
		name, raw, button, want string
		remember                bool
	}{
		{"session", computerApproval, "本会话允许", "Allow for this session", false},
		{"deny", computerApproval, "拒绝", "Deny", false},
		{"remember", computerApproval, "始终允许", "Always allow", true},
		{"block", computerApproval, "始终拒绝", "Always deny", true},
		{"input", `[{"id":"cua-system-input","question":"允许智能体直接控制你的键盘和鼠标吗？","options":[{"label":"Allow for this session"},{"label":"Deny"}],"intent":{"kind":"approval","approve":"Allow for this session","reject":"Deny"}}]`, "拒绝", "Deny", false},
		{"intro", `[{"id":"cua-first-use","question":"New feature: computer use","detail":"` + computerUseIntroduction + `","options":[{"label":"Got it"}]}]`, "知道了", "Got it", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{}
			p := questionInteraction("cua", json.RawMessage(tc.raw))
			q := computerUseQuestion(p)
			if q == nil {
				t.Fatal("not routed")
			}
			submitted := 0
			v := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(20).Background(workbenchTheme.Background).Children(func() {
					a.computerUseQuestionCard(c, p, q, func() { submitted++; p.Submitting = true })
				})
			}, 600, 340)
			v.SetLocale("zh-CN")
			v.Frame()
			if tc.remember {
				if err := v.Click("记住对此应用的选择"); err != nil {
					t.Fatal(err)
				}
			}
			if q.ID != "cua-app-access" && v.HasText("记住对此应用的选择") {
				t.Fatal("persistent system input offered")
			}
			if submitted != 0 {
				t.Fatal("unexpected approval")
			}
			pluginHomeEvidence(t, "computer-use-"+tc.name, v)
			if err := v.Click(tc.button); err != nil {
				t.Fatalf("%v %v", err, v.Texts())
			}
			answers, ok := questionAnswers(p)
			if submitted != 1 || !ok || len(answers) != 1 || len(answers[0].Selected) != 1 || answers[0].Selected[0] != tc.want || answers[0].Custom != "" {
				t.Fatalf("wrong answer %+v", answers)
			}
		})
	}
	for _, raw := range []string{strings.Replace(computerApproval, `"reject":"Always deny"`, `"reject":"Always allow"`, 1), `[{"id":"cua-first-use","question":"New feature: computer use","options":[{"label":"Got it"}]}]`} {
		if computerUseQuestion(questionInteraction("model", json.RawMessage(raw))) != nil {
			t.Fatal("malformed or ordinary prompt matched")
		}
	}
}

func TestComputerUseDeadlineAndRejectedSave(t *testing.T) {
	a := pluginTestDesktop()
	p := questionInteraction("timed-approval", json.RawMessage(computerApproval))
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.questionCardView(c, p) })
	}, 500, 360)
	v.SetLocale("zh-CN")
	p.Timed, p.AutoReject, p.Deadline = true, true, v.Now().Add(time.Second)
	v.Frame()
	if !v.HasText("暂停倒计时") {
		t.Fatal(v.Texts())
	}
	v.Advance(2 * time.Second)
	a.questionCountdownExpiredAt(p, v.Now())
	v.Frame()
	button, ok := v.AccessByRole(ui.RoleButton, "本会话允许")
	if !ok || !button.Disabled || p.Continued {
		t.Fatal("expired approval was left answerable")
	}
	a.stageSetting("ui-cua", "blockSystemInput", false)
	a.settingsPagesSaveFailed("ui-cua")
	a.stageSetting("ui-cua", "enabled", false)
	for _, op := range a.settings.edits["ui-cua"] {
		if op.Path[0] != "enabled" {
			t.Fatal("rejected permission was retried with unrelated edit")
		}
	}
}

func TestComputerUseInstalledSDK(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for installed SDK")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	a := pluginTestDesktop()
	a.stateDir, a.project.Path = t.TempDir(), t.TempDir()
	a.ctx, a.runtimeDir, a.node = ctx, root, os.Getenv("DSH_MYGO_TEST_NODE")
	client, err := dsh.New(ctx, a.workspaceHostConfig(a.project.Path, false))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	updates := make(chan func(), 64)
	a.runtimeUI = func(fn func()) {
		select {
		case updates <- fn:
		case <-ctx.Done():
		}
	}
	a.client, a.admin.client = client, client
	a.settings.loaded = false
	view := pluginTestView(a, 1200, 880)
	view.SetLocale("zh-CN")
	await := func(ready func() bool) {
		t.Helper()
		timeout := time.After(35 * time.Second)
		for !ready() {
			select {
			case fn := <-updates:
				fn()
				view.Frame()
			case <-timeout:
				t.Fatalf("timeout %s %s %v", a.settings.loadError, a.settings.error, view.Texts())
			}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %s: %v %v", label, err, view.Texts())
		}
		view.Frame()
	}
	view.Frame()
	await(func() bool { return a.settings.loaded || a.settings.loadError != "" })
	if a.settings.loadError != "" {
		t.Fatal(a.settings.loadError)
	}
	if !a.settingsNamespaceServed("ui-cua") {
		if view.HasText("自动电脑操作") || a.computerUse != nil {
			t.Fatal("unsupported profile exposed computer use controls")
		}
		if os.Getenv("DSH_MYGO_TEST_WINDOWS_CUA") == "1" {
			t.Fatal("expected the Windows Computer Use settings namespace")
		}
		t.Log("no ui-cua service, plugin controls hidden")
		return
	}
	click("自动电脑操作")
	await(func() bool { return a.computerUse != nil && a.computerUse.loading == 0 })
	s := a.computerUse
	t.Logf("system=%+v errors=%v", s.system, s.errors)
	if s.apps == nil || s.input == nil || s.input.Blocked == nil {
		t.Fatalf("missing permissions %v", view.Texts())
	}
	pluginHomeEvidence(t, "computer-use-sdk", view)
	if os.Getenv("DSH_MYGO_TEST_WINDOWS_CUA") == "1" {
		if s.system == nil || s.system.Platform != "windows" || len(s.errors) != 0 {
			t.Fatalf("Windows desktop check failed: %v", s.errors)
		}
		// This test owns an isolated home. Changing the request preference
		// grants no access and does not invoke a tool or control an application.
		if !s.preview {
			t.Fatal("missing desktop preview consumer")
		}
		entry, _ := a.settingsNamespace("ui-cua")
		previewBlocked := a.generalPreferenceBool(entry, "blockPreview", false)
		for _, want := range []bool{!previewBlocked, previewBlocked} {
			control, ok := view.AccessByRole(ui.RoleSwitch, "显示实时预览")
			if !ok || control.Disabled {
				t.Fatal("preview switch unavailable")
			}
			view.ClickAt(control.Bounds.X+control.Bounds.W/2, control.Bounds.Y+control.Bounds.H/2)
			view.Frame()
			await(func() bool { return !a.settings.saving["ui-cua"] && a.computerUse != nil && a.computerUse.loading == 0 })
			entry, _ = a.settingsNamespace("ui-cua")
			var saved struct{ BlockPreview *bool }
			if a.settings.error != "" || json.Unmarshal(entry.Value, &saved) != nil || saved.BlockPreview == nil || *saved.BlockPreview != want {
				t.Fatalf("expected blockPreview=%v: %s %s", want, entry.Value, a.settings.error)
			}
		}
		initial := *s.input.Blocked
		for _, want := range []bool{!initial, initial} {
			control, ok := view.AccessByRole(ui.RoleSwitch, "允许请求使用系统鼠标和键盘")
			if !ok || control.Disabled {
				t.Fatalf("system input switch unavailable %+v", control)
			}
			view.ClickAt(control.Bounds.X+control.Bounds.W/2, control.Bounds.Y+control.Bounds.H/2)
			view.Frame()
			if !a.settings.saving["ui-cua"] {
				t.Fatal("switch failed to initiate save")
			}
			await(func() bool { return !a.settings.saving["ui-cua"] && a.computerUse != nil && a.computerUse.loading == 0 })
			if a.settings.error != "" || a.computerUse.input == nil || a.computerUse.input.Blocked == nil || *a.computerUse.input.Blocked != want {
				entry, _ := a.settingsNamespace("ui-cua")
				t.Fatalf("expected systemInputConfiguration.blocked=%v: rev=%d value=%s %s %v", want, entry.Revision, entry.Value, a.settings.error, a.computerUse.errors)
			}
		}
	}
	click("关闭")
	for _, want := range []bool{false, true} {
		click("启用自动电脑操作")
		if a.settings.dialogOpen {
			t.Fatal("switch also opened details")
		}
		await(func() bool { return !a.settings.saving["ui-cua"] })
		entry, _ := a.settingsNamespace("ui-cua")
		if a.settings.error != "" || a.generalPreferenceBool(entry, "enabled", !want) != want {
			t.Fatalf("wanted enabled=%v: %s %s", want, entry.Value, a.settings.error)
		}
	}
}
