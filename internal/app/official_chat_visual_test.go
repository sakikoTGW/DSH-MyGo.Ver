package app

import (
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestChatReadingTextLayerBudget(t *testing.T) {
	paragraph := strings.Repeat("长段落", 200)
	if chatTextLayerFits(ui.Rect{}, paragraph) || chatTextLayerFits(ui.Rect{W: 880, H: 900}, paragraph) {
		t.Fatal("large or unmeasured paragraphs should not allocate a full-size layer")
	}
	if !chatTextLayerFits(ui.Rect{}, "已更新。") || !chatTextLayerFits(ui.Rect{W: 680, H: 510}, paragraph) {
		t.Fatal("short replies and measured articles should share the draft's text rendering")
	}
}

// Use the complete desktop rather than an isolated card. The navigator,
// session utilities, draft, and detailed statistics share a narrow column.
func TestChatReadingArticleLayout(t *testing.T) {
	const title = "核对发布材料和应用商店里不同尺寸的预览图"
	const copyText = "主体放在画面中央，两侧延展背景。这样即使裁成正方形，图标也会完整保留。"
	const reply = "## 封面怎么裁切\n\n" + copyText +
		"\n\n### 交付尺寸\n\n| 用途 | 比例 | 导出尺寸 |\n| --- | --- | --- |\n| 分享卡片 | 2∶1 | 1200 × 600 |\n| 应用图标 | 1∶1 | 600 × 600 |" +
		"\n\n### 导出前检查\n\n- 保留一份**可编辑的原稿**。\n- 把成图放进 `assets/cover`，先预览再提交。" +
		"\n\n```text\ncover-wide.png\ncover-square.png\n```"
	for _, test := range []struct {
		width, height, size int
		theme               string
	}{{1240, 1010, 14, "dark"}, {1240, 1110, 20, "light"}, {420, 790, 14, "dark"}, {360, 660, 18, "light"}} {
		name := fmt.Sprintf("%s-%d-%d", test.theme, test.width, test.size)
		t.Run(name, func(t *testing.T) {
			resetHoverCardRest()
			resetWorkspaceHoverCardRest()
			a := readingDesktop(t, []dsh.Message{
				{ID: "1", Role: "user", Text: "这次要交两种比例的封面。"},
				{ID: "2", Role: "assistant", Text: "可以共用一份原稿。"},
				{ID: "3", Role: "user", Text: "具体怎么裁切？把要交的尺寸也列出来。"},
				{ID: "4", Role: "assistant", Text: reply},
			})
			a.sessionTitle = title
			a.sidebarCollapsed, a.welcomeDismissed = test.width < 1024, true
			a.sessions = []dsh.Session{{ID: a.sessionID, Title: title}, {ID: "docs", Title: "修改新用户指南"}, {ID: "archive", Title: "整理反馈记录"}}
			a.workspaceSessions[a.project.Path] = a.sessions
			a.settings.models = settingsModelCatalog(t, 1)
			a.settings.modelsClient = a.client
			a.settings.modelsLoaded = true
			a.settings.presetsLoaded = true
			a.settings.presets = []agentPresetView{{ID: "standard", IsDefault: true, Name: "标准模式"}}
			a.sessionMeta.AgentPreset = "standard"
			a.sessionMeta.PermissionPreset = "workspace-write"
			a.settings.theme = test.theme
			a.settings.drafts = map[string]map[string]any{"ui-chat": {"performanceUsage": "detailed"}, "ui-theme": {"fontSize": float64(test.size)}}
			capacity, used := int64(100000), int64(64000)
			a.sessionMeta.Activity = &sessionActivity{Turns: 175, Steps: 2771, DecodeMs: 1000, DecodeTokens: 195}
			a.sessionMeta.Usage = &sessionUsage{UncachedInputTokens: 800000, CacheReadTokens: 9200000, OutputTokens: 750000}
			a.sessionMeta.Context = &sessionContext{ContextWindow: &capacity, ProjectedTokens: &used}
			view := ui.NewTester(a.view, test.width, test.height)
			view.SetLocale("zh-CN")
			defer func() { a.settings.theme = "dark"; view.Frame() }()
			view.Frame()
			view.Frame()
			readingShot(t, view, name)
			if !view.HasText("导出前检查") || !view.HasText("64%") {
				t.Fatalf("incomplete conversation: %v", view.Texts())
			}
			if test.width >= 420 && !view.HasText("@ 文件或对话") {
				t.Error("composer lost the reference hint with room to display it")
			}
			table, found := view.AccessByRole(ui.RoleTable, "")
			if !found || table.Bounds.X+table.Bounds.W > float32(test.width)-chatSideGutter {
				t.Errorf("three-column table clips the last dimension: %+v", table.Bounds)
			}
			meter, shown := view.AccessByRole(ui.RoleButton, "上下文已用 64%")
			if !shown || meter.Bounds.X+meter.Bounds.W > float32(test.width)-16 {
				t.Errorf("context meter outside footer: %+v", meter.Bounds)
			}
			if test.width < 540 && view.HasText("标准模式") {
				t.Error("passive badge should yield to the title in a narrow row")
			}
			if test.width == 420 {
				model, ok := view.AccessByRole(ui.RoleButton, "选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High")
				if !ok || model.Bounds.W < 100 {
					t.Errorf("model name hidden despite room for normal trigger: %+v", model.Bounds)
				}
			}
			scrollReading(t, view, -10000)
			readingShot(t, view, name+"-top")
			if test.width < 540 {
				a.sessionMeta.PermissionPreset = ""
				view.Frame()
				if btn, ok := view.AccessByRole(ui.RoleButton, "权限"); !ok || btn.Bounds.W < 55 {
					t.Errorf("a permission without a glyph must keep its name: %+v", btn.Bounds)
				}
				if err := view.Click("10.8M tok · 缓存命中 92%"); err != nil || a.statDialog != "usage" {
					t.Errorf("detailed usage is not reachable after resizing: %v, dialog=%q", err, a.statDialog)
				}
			}
		})
	}
}
