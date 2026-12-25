package genui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// interactionHarness drives one catalog component through the same native
// renderer the app uses, records real hit targets, and keeps the host actions
// it observed so the browser replay can demand exactly the same result.
type interactionHarness struct {
	t       *testing.T
	tt      *ui.Tester
	plan    *controlsBrowserCase
	actions []Action
}

func (h *interactionHarness) settle() {
	h.tt.Frame()
	h.tt.Advance(300 * time.Millisecond)
	h.tt.Frame()
}

func (h *interactionHarness) record(step controlsBrowserStep) {
	h.settle()
	step.Events = len(h.actions)
	if len(h.actions) > 0 {
		action := h.actions[len(h.actions)-1]
		step.Action = &action
	}
	h.plan.Steps = append(h.plan.Steps, step)
}

func (h *interactionHarness) clickAt(x, y float32, name string) {
	h.tt.ClickAt(x, y)
	h.record(controlsBrowserStep{Name: name, Kind: "click", X: x, Y: y})
}

func (h *interactionHarness) click(label, name string) {
	rect, ok := h.tt.Find(label)
	if !ok {
		h.t.Fatalf("%s: missing %q: %v", h.plan.Type, label, h.tt.Texts())
	}
	h.clickAt(rect.X+rect.W/2, rect.Y+rect.H/2, name)
}

func (h *interactionHarness) key(key ui.Key, value, name string) {
	h.tt.Key(0, key)
	h.record(controlsBrowserStep{Name: name, Kind: "key", Value: value})
}

func (h *interactionHarness) typing(text, name string) {
	h.tt.Type(text)
	h.record(controlsBrowserStep{Name: name, Kind: "type", Value: text})
}

func (h *interactionHarness) move(x, y float32, name string) {
	h.tt.Move(x, y)
	h.record(controlsBrowserStep{Name: name, Kind: "move", X: x, Y: y})
}

func (h *interactionHarness) probe(name string, rect ui.Rect, visible bool) {
	value := visible
	h.record(controlsBrowserStep{Name: name, Kind: "probe", InkProbe: &rect, InkVisible: &value})
}

func (h *interactionHarness) clipboard(name, want string) {
	h.record(controlsBrowserStep{Name: name, Kind: "probe", Clipboard: want})
}

func (h *interactionHarness) pixels() []byte {
	return append([]byte(nil), h.tt.Image().Pix...)
}

func (h *interactionHarness) markChanged(changed bool) {
	if len(h.plan.Steps) == 0 {
		h.t.Fatal("no recorded step to mark")
	}
	h.plan.Steps[len(h.plan.Steps)-1].Changed = &changed
}

func (h *interactionHarness) lastAction() Action {
	if len(h.actions) == 0 {
		h.t.Fatalf("%s: no host action was delivered", h.plan.Type)
	}
	return h.actions[len(h.actions)-1]
}

func (h *interactionHarness) expectText(text string) {
	h.t.Helper()
	if !h.tt.HasText(text) {
		h.t.Fatalf("%s: expected %q in the rendered component: %v", h.plan.Type, text, h.tt.Texts())
	}
}

func (h *interactionHarness) expectNoText(text string) {
	h.t.Helper()
	if h.tt.HasText(text) {
		h.t.Fatalf("%s: %q must not be visible before the interaction: %v", h.plan.Type, text, h.tt.Texts())
	}
}

func (h *interactionHarness) find(label string) ui.Rect {
	h.t.Helper()
	rect, ok := h.tt.Find(label)
	if !ok {
		h.t.Fatalf("%s: missing %q: %v", h.plan.Type, label, h.tt.Texts())
	}
	return rect
}

func runInteractionCase(t *testing.T, kind string, width, height int, body func(*interactionHarness)) controlsBrowserCase {
	t.Helper()
	var spec Spec
	for _, entry := range Catalog() {
		if entry.Type == kind {
			spec = entry.Spec
			break
		}
	}
	if len(spec.Items) == 0 {
		t.Fatalf("missing catalog fixture for %s", kind)
	}
	wire, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var clean Spec
	if err = json.Unmarshal(wire, &clean); err != nil {
		t.Fatal(err)
	}
	state := NewState()
	coverA := mediaAnchorSource(t, 640, 360, color.RGBA{30, 60, 90, 255})
	coverB := mediaAnchorSource(t, 640, 360, color.RGBA{198, 92, 38, 255})
	media := func(reference string) string {
		switch {
		case strings.HasSuffix(reference, "cover-a.png"):
			return coverA
		case strings.HasSuffix(reference, "cover-b.png"):
			return coverB
		}
		return reference
	}
	h := &interactionHarness{t: t, plan: &controlsBrowserCase{
		Name: fmt.Sprintf("%s-%d", kind, width), Type: kind, Width: width, Height: height, Spec: clean,
	}}
	options := Options{State: state, MediaURL: media, OnAction: func(a Action) { h.actions = append(h.actions, a) }}
	if kind == "mermaid" {
		// The diagram's own engine runs in the browser; a fixed SVG keeps this
		// harness focused on the native toolbar around it.
		options.Mermaid = func(context.Context, MermaidRequest) (MermaidResult, error) {
			return MermaidResult{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="220"><rect x="1" y="1" width="478" height="218" fill="none" stroke="#94a3b8"/><text x="24" y="48" font-size="16">A</text></svg>`}, nil
		}
	}
	h.tt = ui.NewTester(func(c *ui.Context) {
		theme := *ui.LightTheme()
		theme.Background = ui.Hex("#f8fafc")
		c.SetTheme(&theme)
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
				Render(c, clean, options)
			})
		})
	}, width, height)
	h.tt.SetLocale("en-US")
	h.settle()
	body(h)
	return *h.plan
}

// Export real input for the same catalog examples the comparison page mounts.
// Each body asserts the semantic result before its coordinates are written, so
// the browser replay cannot pass on geometry alone.
func TestInteractionBrowserPlan(t *testing.T) {
	output := os.Getenv("GENUI_INTERACTION_PLAN")
	if output == "" {
		t.Skip("set GENUI_INTERACTION_PLAN to an absolute browser-plan output path")
	}
	if !filepath.IsAbs(output) {
		t.Fatal("GENUI_INTERACTION_PLAN must be an absolute path")
	}
	cases := []struct {
		kind          string
		width, height int
		body          func(*interactionHarness)
	}{
		{"button", 648, 320, func(h *interactionHarness) {
			rect := h.find("保存更改")
			resting := h.pixels()
			h.move(rect.X+rect.W/2, rect.Y+rect.H/2, "hover-button")
			h.markChanged(!bytes.Equal(resting, h.pixels()))
			h.click("保存更改", "click-button")
			if action := h.lastAction(); action.ID != "catalog_button_run" {
				h.t.Fatalf("button did not deliver its author action: %+v", action)
			}
		}},
		{"input", 648, 360, func(h *interactionHarness) {
			field, ok := h.tt.AccessByRole(ui.RoleTextField, "项目名称")
			if !ok {
				h.t.Fatalf("native text field missing: %v", h.tt.Texts())
			}
			h.clickAt(field.Bounds.X+field.Bounds.W-8, field.Bounds.Y+field.Bounds.H/2, "focus-field")
			h.typing(" 2026", "type-year")
			h.key(ui.KeyEnter, "Enter", "submit-with-enter")
			action := h.lastAction()
			payload, _ := action.Value.(map[string]any)
			if action.ID != "catalog_project_name_change" || payload["value"] != "山野手记 2026" || payload["submit"] != true {
				h.t.Fatalf("typed value did not reach the host: %+v", action)
			}
		}},
		{"input", 390, 360, func(h *interactionHarness) {
			field, ok := h.tt.AccessByRole(ui.RoleTextField, "项目名称")
			if !ok {
				h.t.Fatalf("narrow native text field missing")
			}
			h.clickAt(field.Bounds.X+field.Bounds.W-6, field.Bounds.Y+field.Bounds.H/2, "focus-field")
			h.typing(" A", "type-suffix")
			h.key(ui.KeyEnter, "Enter", "submit-with-enter")
			action := h.lastAction()
			if payload, _ := action.Value.(map[string]any); payload["value"] != "山野手记 A" {
				h.t.Fatalf("narrow typed value: %+v", action)
			}
		}},
		{"textarea", 648, 420, func(h *interactionHarness) {
			field, ok := h.tt.AccessByRole(ui.RoleTextField, "行程备注")
			if !ok {
				h.t.Fatalf("native textarea missing")
			}
			h.clickAt(field.Bounds.X+field.Bounds.W-10, field.Bounds.Y+field.Bounds.H-12, "focus-textarea")
			h.typing("!", "type-mark")
			// Control+Enter is the textarea's authored submit gesture.
			h.tt.Key(ui.Ctrl, ui.KeyEnter)
			h.record(controlsBrowserStep{Name: "submit-with-control-enter", Kind: "key", Value: "Control+Enter"})
			action := h.lastAction()
			if action.ID != "catalog_notes_change" {
				h.t.Fatalf("textarea draft did not reach the host: %+v", action)
			}
			want := "周六清晨出发，沿北侧山径上山。\n带上相机和一件防风外套。!"
			if payload, _ := action.Value.(map[string]any); payload["value"] != want {
				h.t.Fatalf("textarea lost authored text: %+v", payload["value"])
			}
		}},
		{"select", 648, 420, func(h *interactionHarness) {
			trigger, ok := h.tt.AccessByRole(ui.RolePopUpButton, "发布环境")
			if !ok {
				h.t.Fatalf("native select trigger missing: %v", h.tt.Texts())
			}
			h.clickAt(trigger.Bounds.X+trigger.Bounds.W/2, trigger.Bounds.Y+trigger.Bounds.H/2, "open-select")
			h.click("生产", "choose-production")
			h.expectText("生产")
			if action := h.lastAction(); action.ID != "catalog_environment_change" {
				h.t.Fatalf("select did not deliver its option: %+v", action)
			}
		}},
		{"select", 390, 420, func(h *interactionHarness) {
			trigger, ok := h.tt.AccessByRole(ui.RolePopUpButton, "发布环境")
			if !ok {
				h.t.Fatalf("narrow select trigger missing")
			}
			h.clickAt(trigger.Bounds.X+trigger.Bounds.W/2, trigger.Bounds.Y+trigger.Bounds.H/2, "open-select")
			h.click("测试", "choose-test")
			h.expectText("测试")
		}},
		{"segmented-control", 648, 400, func(h *interactionHarness) {
			h.click("近 30 天", "choose-period")
			if action := h.lastAction(); action.ID != "catalog_period_change" {
				h.t.Fatalf("segmented control did not deliver its value: %+v", action)
			}
			h.probe("period-selected", h.find("近 30 天"), true)
		}},
		{"checkbox", 648, 320, func(h *interactionHarness) {
			h.click("保留本地草稿", "toggle-draft")
			if action := h.lastAction(); action.ID != "catalog_keep_draft" {
				h.t.Fatalf("checkbox did not deliver its state: %+v", action)
			}
		}},
		{"switch", 648, 320, func(h *interactionHarness) {
			h.click("自动保存草稿", "toggle-autosave")
			if action := h.lastAction(); action.ID != "catalog_autosave_toggle" {
				h.t.Fatalf("switch did not deliver its state: %+v", action)
			}
		}},
		{"radio", 648, 400, func(h *interactionHarness) {
			h.click("深色", "choose-dark")
			if action := h.lastAction(); action.ID != "catalog_radio_theme" {
				h.t.Fatalf("radio did not deliver its option: %+v", action)
			}
			h.probe("radio-selected", h.find("深色"), true)
		}},
		{"slider", 648, 360, func(h *interactionHarness) {
			info, ok := h.tt.AccessByRole(ui.RoleSlider, "音量")
			if !ok {
				h.t.Fatalf("native slider missing")
			}
			h.clickAt(info.Bounds.X+info.Bounds.W*.8, info.Bounds.Y+info.Bounds.H/2, "set-volume")
			action := h.lastAction()
			if action.ID != "catalog_volume_change" {
				h.t.Fatalf("slider did not deliver its value: %+v", action)
			}
		}},
		{"tabs", 648, 420, func(h *interactionHarness) {
			h.expectNoText("出发日期")
			h.click("详情", "open-details")
			h.expectText("出发日期")
			h.probe("details-visible", h.find("出发日期"), true)
			h.click("概览", "back-to-overview")
			h.expectNoText("出发日期")
			h.expectText("山野手记 · 第一辑")
		}},
		{"accordion", 648, 460, func(h *interactionHarness) {
			firstBody := "周六清晨上山，下午在湖边休息。周日走南侧步道返回。"
			secondBody := "轻便徒步鞋、防风外套、饮用水，以及充好电的相机。"
			h.expectText(firstBody)
			h.expectNoText(secondBody)
			h.click("需要带些什么？", "expand-second")
			h.expectText(secondBody)
			h.probe("accordion-open", h.find(secondBody), true)
			h.expectNoText(firstBody)
			h.click("需要带些什么？", "collapse-second")
			h.expectNoText(secondBody)
			h.probe("accordion-closed", h.find("需要带些什么？"), true)
		}},
		{"copy", 648, 340, func(h *interactionHarness) {
			const link = "https://example.com/notes/mountain"
			h.click("复制分享链接", "copy-link")
			h.clipboard("clipboard-link", link)
			h.expectText("已复制")
		}},
		{"quiz", 648, 560, func(h *interactionHarness) {
			feedback := "正确：这是随页面提供的本地相对地址。"
			h.expectNoText(feedback)
			h.click("assets/cover-a.png", "answer-correct")
			h.expectText(feedback)
			h.probe("quiz-feedback", h.find(feedback), true)
			if action := h.lastAction(); action.ID != "catalog_quiz_answer" {
				h.t.Fatalf("quiz did not deliver its answer: %+v", action)
			}
		}},
		{"popover", 648, 360, func(h *interactionHarness) {
			content := "下载后的路线可在没有网络时查看。出发前，记得打开一次地图确认保存成功。"
			h.expectNoText(content)
			h.click("关于离线地图", "open-popover")
			h.expectText(content)
			probe := h.find(content)
			h.probe("popover-visible", probe, true)
			h.key(ui.KeyEscape, "Escape", "dismiss-popover")
			h.expectNoText(content)
			h.probe("popover-dismissed", probe, false)
		}},
		{"submit", 648, 560, func(h *interactionHarness) {
			h.click("发布手记", "submit-form")
			action := h.lastAction()
			if action.ID != "catalog_form_submit" {
				h.t.Fatalf("submit did not deliver the form: %+v", action)
			}
			payload, _ := action.Value.(map[string]any)
			fields, _ := payload["fields"].(map[string]any)
			if fields["catalog_submit_name"] != "山野手记" || fields["catalog_submit_scope"] != "所有人" {
				h.t.Fatalf("submit carried wrong field values: %+v", payload["fields"])
			}
		}},
		{"submit", 390, 560, func(h *interactionHarness) {
			h.click("发布手记", "submit-narrow")
			action := h.lastAction()
			payload, _ := action.Value.(map[string]any)
			fields, _ := payload["fields"].(map[string]any)
			if action.ID != "catalog_form_submit" || len(fields) != 2 {
				h.t.Fatalf("narrow submit lost the form: %+v", action)
			}
		}},
		{"file-tree", 648, 360, func(h *interactionHarness) {
			h.expectText("cover-a.png")
			before := h.pixels()
			h.click("assets", "collapse-folder")
			h.expectNoText("cover-a.png")
			h.markChanged(!bytes.Equal(before, h.pixels()))
			before = h.pixels()
			h.click("assets", "expand-folder")
			h.expectText("cover-a.png")
			h.markChanged(!bytes.Equal(before, h.pixels()))
		}},
		{"table", 648, 460, func(h *interactionHarness) {
			detail := "已整理 24 张照片，按拍摄时间归档。"
			h.expectNoText(detail)
			before := h.pixels()
			h.click("展开详情 1", "expand-row")
			h.expectText(detail)
			h.markChanged(!bytes.Equal(before, h.pixels()))
			h.click("收起详情 1", "collapse-row")
			h.expectNoText(detail)
			h.click("表格选项", "open-table-menu")
			h.click("搜索表格", "open-search")
			filter, ok := h.tt.AccessByRole(ui.RoleTextField, "筛选表格")
			if !ok {
				h.t.Fatalf("table search field missing: %v", h.tt.Texts())
			}
			before = h.pixels()
			h.clickAt(filter.Bounds.X+filter.Bounds.W/2, filter.Bounds.Y+filter.Bounds.H/2, "focus-search")
			h.typing("手记", "type-search")
			h.markChanged(!bytes.Equal(before, h.pixels()))
			h.expectNoText("整理照片")
			h.expectText("撰写手记")
			h.click("收起表格搜索", "close-search")
			h.expectText("整理照片")
		}},
		{"editor", 648, 460, func(h *interactionHarness) {
			field, ok := h.tt.AccessByRole(ui.RoleTextField, "正文草稿")
			if !ok {
				h.t.Fatalf("native editor missing")
			}
			authored := "山野手记\n\n天刚亮，雾还留在山腰。沿着林间的小路走，偶尔听见鸟鸣。"
			h.clickAt(field.Bounds.X+field.Bounds.W-24, field.Bounds.Y+field.Bounds.H-18, "focus-editor")
			h.typing("!", "type-mark")
			h.click("复制正文", "copy-edited-body")
			edited := h.tt.Clipboard()
			if edited == authored || !strings.Contains(edited, "!") {
				h.t.Fatalf("editor copy did not include the typed mark: %q", edited)
			}
			h.clipboard("clipboard-edited-body", edited)
		}},
		{"image-group", 648, 460, func(h *interactionHarness) {
			h.click("封面方案 A", "open-first")
			h.expectText("1 / 2")
			h.probe("lightbox-open", h.find("1 / 2"), true)
			h.click("下一张", "next-image")
			h.expectText("2 / 2")
			h.key(ui.KeyEscape, "Escape", "close-lightbox")
			h.expectNoText("2 / 2")
		}},
		{"schedule", 648, 460, func(h *interactionHarness) {
			h.click("整理照片 09:00 – 11:00", "open-event")
			if action := h.lastAction(); action.ID != "catalog_schedule_schema" {
				h.t.Fatalf("schedule event did not deliver its author action: %+v", action)
			}
		}},
		{"gantt", 648, 460, func(h *interactionHarness) {
			h.click("正文编辑 11:00 – 15:00", "open-task")
			if action := h.lastAction(); action.ID != "catalog_gantt_interaction" {
				h.t.Fatalf("gantt task did not deliver its author action: %+v", action)
			}
		}},
		{"map", 648, 520, func(h *interactionHarness) {
			h.click("选择地点 外滩", "select-bund")
			action := h.lastAction()
			if action.ID != "catalog_map_location" || action.Value != "bund" {
				h.t.Fatalf("map selection did not reach the host: %+v", action)
			}
		}},
		{"diagram", 648, 460, func(h *interactionHarness) {
			h.click("共享数据", "select-node")
			action := h.lastAction()
			if action.ID != "catalog_diagram_node" || action.Value != "source" {
				h.t.Fatalf("diagram node did not reach the host: %+v", action)
			}
		}},
		{"entity-card", 648, 480, func(h *interactionHarness) {
			h.click("打开手记", "card-action")
			if action := h.lastAction(); action.ID != "catalog_entity_inspect" {
				h.t.Fatalf("entity card action lost: %+v", action)
			}
		}},
		{"code", 648, 460, func(h *interactionHarness) {
			before := h.pixels()
			h.click("代码换行", "toggle-wrap")
			h.markChanged(!bytes.Equal(before, h.pixels()))
			h.click("复制代码", "copy-code")
			text := h.tt.Clipboard()
			if !strings.Contains(text, "package main") || !strings.Contains(text, "GenUI") {
				h.t.Fatalf("code copy lost the authored source: %q", text)
			}
			h.clipboard("clipboard-code", text)
		}},
		{"diff", 648, 520, func(h *interactionHarness) {
			for _, step := range []struct{ label, name string }{
				{"差异换行", "toggle-wrap"},
				{"关闭换行", "restore-wrap"},
			} {
				before := h.pixels()
				h.click(step.label, step.name)
				h.markChanged(!bytes.Equal(before, h.pixels()))
			}
			h.click("复制差异", "copy-diff")
			text := h.tt.Clipboard()
			if !strings.Contains(text, "theme") || !strings.Contains(text, "autosave") {
				h.t.Fatalf("diff copy lost the authored change: %q", text)
			}
			h.clipboard("clipboard-diff", text)
		}},
		{"json", 648, 460, func(h *interactionHarness) {
			before := h.pixels()
			h.click("settings: {2}", "expand-node")
			h.markChanged(!bytes.Equal(before, h.pixels()))
		}},
		{"chart", 648, 560, func(h *interactionHarness) {
			field, ok := h.tt.AccessByRole(ui.RoleTextField, "筛选类别")
			if !ok {
				h.t.Fatalf("chart filter missing: %v", h.tt.Texts())
			}
			before := h.pixels()
			h.clickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2, "focus-filter")
			h.typing("周四", "type-filter")
			// The bound filter narrows the bars while typing, not on submit.
			h.markChanged(!bytes.Equal(before, h.pixels()))
			h.key(ui.KeyEnter, "Enter", "apply-filter")
			action := h.lastAction()
			payload, _ := action.Value.(map[string]any)
			if action.ID != "catalog_chart_filter_change" || payload["value"] != "周四" {
				h.t.Fatalf("chart filter did not reach the host: %+v", action)
			}
		}},
		{"scene3d", 648, 520, func(h *interactionHarness) {
			h.click("3D 工具", "open-3d-tools")
			before := h.pixels()
			h.click("显示网格", "toggle-grid")
			h.markChanged(!bytes.Equal(before, h.pixels()))
		}},
		{"x-post", 648, 540, func(h *interactionHarness) {
			h.click("复制帖子 1", "copy-first-post")
			text := h.tt.Clipboard()
			if !strings.Contains(text, "周末沿着山径走了很久") {
				h.t.Fatalf("x-post copy lost the authored text: %q", text)
			}
			h.clipboard("clipboard-post", text)
			h.expectNoText("加权字数 78/280")
			h.click("帖子 1 字数与线程", "open-budget")
			h.expectText("第 1 条，共 2 条")
			h.expectText("加权字数 78/280")
			h.key(ui.KeyEscape, "Escape", "close-budget")
			h.expectNoText("加权字数 78/280")
		}},
		{"linkedin-post", 648, 540, func(h *interactionHarness) {
			before := h.pixels()
			h.click("手机", "switch-mobile")
			h.markChanged(!bytes.Equal(before, h.pixels()))
			if _, folded := h.tt.Find("…查看更多"); folded {
				before = h.pixels()
				h.click("…查看更多", "expand-mobile")
				h.markChanged(!bytes.Equal(before, h.pixels()))
			}
		}},
		{"plot", 648, 560, func(h *interactionHarness) {
			param, ok := h.tt.AccessByRole(ui.RoleSlider, "参数 a")
			if !ok {
				h.t.Fatalf("plot parameter slider missing: %v", h.tt.Texts())
			}
			before := h.pixels()
			h.clickAt(param.Bounds.X+param.Bounds.W*.8, param.Bounds.Y+param.Bounds.H/2, "raise-amplitude")
			h.markChanged(!bytes.Equal(before, h.pixels()))
		}},
		{"mermaid", 648, 520, func(h *interactionHarness) {
			for i := 0; i < 60 && !h.tt.HasText("Mermaid 工具"); i++ {
				h.settle()
			}
			h.expectText("Mermaid 工具")
			h.click("Mermaid 工具", "open-tools")
			h.expectText("复制源码")
			h.click("复制源码", "copy-source")
			text := h.tt.Clipboard()
			if !strings.Contains(text, "flowchart LR") {
				h.t.Fatalf("mermaid copy lost the authored DSL: %q", text)
			}
			h.clipboard("clipboard-source", text)
		}},
	}
	var plans []controlsBrowserCase
	for _, item := range cases {
		item := item
		t.Run(item.kind+"-"+fmt.Sprint(item.width), func(t *testing.T) {
			plans = append(plans, runInteractionCase(t, item.kind, item.width, item.height, item.body))
		})
	}
	if t.Failed() {
		return
	}
	if len(plans) != len(cases) {
		t.Fatalf("incomplete interaction plan: %d cases", len(plans))
	}
	data, err := json.MarshalIndent(plans, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var replay []controlsBrowserCase
	if err = json.Unmarshal(data, &replay); err != nil {
		t.Fatal(err)
	}
	for _, plan := range replay {
		found := false
		for _, item := range plan.Spec.Items {
			if item.Type == plan.Type {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("exported interaction spec lost the type for %s", plan.Name)
		}
		if len(plan.Steps) == 0 {
			t.Fatalf("exported interaction plan has no steps for %s", plan.Name)
		}
	}
	if err = os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("exported %d native interaction cases to %s", len(plans), output)
}
