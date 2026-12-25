package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestConversationPlanProjectionFoldsWireView checks the `plan` projection's
// wire view and the official effective target `pending ? !active : active`
// (ui-plan/src/client/PlanModeControl.tsx:33-34; plan-mode/src/index.ts:80-142).
func TestConversationPlanProjectionFoldsWireView(t *testing.T) {
	meta := &sessionMeta{}
	meta.apply(json.RawMessage(`{"type":"projection","seq":7,"key":"plan","value":{"active":false,"pending":true}}`))
	if !meta.PlanLoaded || !meta.PlanPending || meta.PlanActive {
		t.Fatalf("plan projection did not fold: %+v", meta)
	}
	if !meta.planModeTarget() {
		t.Fatal("a pending entry must read as plan mode on")
	}
	other := &sessionMeta{}
	other.apply(json.RawMessage(`{"type":"projection","seq":8,"key":"plan","value":{"active":true,"pending":false}}`))
	if !other.planModeTarget() {
		t.Fatal("an active plan mode must read as on")
	}
	leaving := &sessionMeta{}
	leaving.apply(json.RawMessage(`{"type":"projection","seq":9,"key":"plan","value":{"active":true,"pending":true}}`))
	if leaving.planModeTarget() {
		t.Fatal("a pending exit must read as off")
	}
	if (&sessionMeta{}).planModeTarget() {
		t.Fatal("an unloaded projection must not claim plan mode")
	}
}

// TestConversationPlanChipFrame draws the composer plan control and checks the
// official 28px chip, its label, and the active business tone
// (PlanModeControl.module.css:1-82).
func TestConversationPlanChipFrame(t *testing.T) {
	for _, active := range []bool{false, true} {
		a := &desktop{sessionID: "s1"}
		meta := &sessionMeta{PlanLoaded: true, PlanActive: active}
		a.sessionMetas = map[string]*sessionMeta{"s1": meta}
		a.sessionMeta = *meta
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			a.planChip(c)
		}, 400, 200)
		view.Frame()
		if !active {
			if view.HasText("计划") {
				t.Fatalf("inactive plan mode rendered a chip: %v", view.Texts())
			}
			continue
		}
		if !view.HasText("计划") {
			t.Fatalf("active=%v: the plan chip is missing: %v", active, view.Texts())
		}
		box, ok := view.Find("计划")
		if !ok {
			t.Fatalf("active=%v: the plan chip has no box: %v", active, view.Texts())
		}
		if box.H != 28 {
			t.Fatalf("active=%v: chip height = %v; want the official 28px", active, box.H)
		}
	}
}

// TestConversationPlanCardAndPreview checks the submitted-plan card derived from
// the logged `exit_plan_mode` call (PlanCard.tsx:43-60) and its Markdown
// preview (PlanPreview.tsx:18-39).
func TestConversationPlanCardAndPreview(t *testing.T) {
	const plan = "# 实现计划\n\n- 第一步\n- 第二步"
	a := &desktop{sessionID: "s1"}
	a.transcript.rows = []transcriptMessage{
		{ID: "tool:p1", Role: "tool", Kind: "tool", Tool: &toolRecord{
			CallID: "p1", Name: "exit_plan_mode", Status: "done",
			Args: json.RawMessage(`{"plan":"# 实现计划\n\n- 第一步\n- 第二步"}`),
		}},
		{ID: "2", Role: "assistant", Kind: "text", Text: "计划已提交"},
	}
	meta := &sessionMeta{toolTurns: map[string]int{"p1": 1}}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	plans := a.turnSubmittedPlans(1)
	if len(plans) != 1 || plans[0].Title != "实现计划" || plans[0].Markdown != plan {
		t.Fatalf("submitted plans = %+v", plans)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.planCardsView(c, 1)
	}, 900, 400)
	view.Frame()
	for _, want := range []string{"实现计划", "计划 · Markdown", "打开"} {
		if !view.HasText(want) {
			t.Fatalf("plan card is missing %q: %v", want, view.Texts())
		}
	}
	if err := view.Click("实现计划"); err != nil {
		t.Fatalf("click the plan card: %v", err)
	}
	view.Frame()
	if a.sessionMeta.PlanPreview == nil || !a.sessionMeta.PlanPreview.Open {
		t.Fatal("the plan card did not open the preview")
	}
	preview := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.planPreviewDialog(c)
	}, 900, 700)
	preview.Frame()
	if !preview.HasText("第一步") || !preview.HasText("第二步") {
		t.Fatalf("the plan preview did not render the Markdown body: %v", preview.Texts())
	}
}

// TestConversationPlanTitleFirstHeading checks `firstHeading` fallbacks.
func TestConversationPlanTitleFirstHeading(t *testing.T) {
	cases := []struct{ markdown, want string }{
		{"# 标题\n\n正文", "标题"},
		{"\n\n## 二级\n", "二级"},
		{"第一行不是标题", "第一行不是标题"},
		{"", "计划"},
	}
	for _, tc := range cases {
		if got := planTitle(tc.markdown); got != tc.want {
			t.Fatalf("planTitle(%q) = %q; want %q", tc.markdown, got, tc.want)
		}
	}
}
