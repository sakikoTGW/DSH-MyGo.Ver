package workflowui

import (
	"os"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

// officialIcons opens the exported official artwork through an fs.FS rooted at the
// repository, the way package main hands its embed in.
func officialIcons(t *testing.T) *primitives.IconSet {
	t.Helper()
	return primitives.NewIconSet(os.DirFS("../../../.."), "assets/official")
}

// darkEnv is the render environment every panel test resolves against.
func darkEnv(t *testing.T) Env {
	t.Helper()
	return NewEnv(true, officialIcons(t), CopyZH())
}

// panelRun is the two-member phase the render tests draw.
func panelRun() Run {
	return Run{
		Name:   "audit",
		Status: StatusFailed,
		Phases: []Phase{{
			Key:   "missing",
			Phase: phaseOf("Research"),
			Members: []Member{
				{Seq: 1, Label: "worker", ChildID: "child-1", Status: StatusFailed},
				{Seq: 2, Label: "second", ChildID: "child-2", Status: StatusCancelled},
			},
		}},
	}
}

// buttonContaining returns the first button whose accessible name contains part.
// Header rows derive their name from their content, so the exact string carries
// the count and status the row draws.
func buttonContaining(t *testing.T, view *ui.Tester, part string) ui.AccessInfo {
	t.Helper()
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleButton && strings.Contains(node.Name, part) {
			return node
		}
	}
	t.Fatalf("no button whose name contains %q; accessible nodes = %+v", part, view.AccessAll())
	return ui.AccessInfo{}
}

// TestPanelRendersRunPhaseAndMemberRows covers the row composition of
// WorkflowRunPanel.tsx:443-488 with the stylesheet's geometry.
func TestPanelRendersRunPhaseAndMemberRows(t *testing.T) {
	env := darkEnv(t)
	tree := NewTree(panelRun())
	view := ui.NewTester(func(c *ui.Context) {
		Panel(c, env, tree, PanelOptions{ParentSessionID: "parent"})
	}, 480, 320)
	for _, want := range []string{
		"audit", "2 个成员", "失败", "Research", "失败 1 · 已取消 1",
		"worker", "second", "已取消",
	} {
		if !view.HasText(want) {
			t.Fatalf("texts %q do not contain %q", view.Texts(), want)
		}
	}
	run := buttonContaining(t, view, "audit")
	near(t, "run header height", run.Bounds.H, runHeaderHeight)
	phase := buttonContaining(t, view, "Research")
	near(t, "phase header height", phase.Bounds.H, runHeaderHeight)
	if !run.Expanded || !phase.Expanded {
		t.Fatalf("running/failed levels expanded = %v/%v, want both open", run.Expanded, phase.Expanded)
	}
	runTitle, ok := view.Find("audit")
	if !ok {
		t.Fatal("the run title text is missing")
	}
	phaseTitle, ok := view.Find("Research")
	if !ok {
		t.Fatal("the phase title text is missing")
	}
	memberLabel, ok := view.Find("worker")
	if !ok {
		t.Fatal("the member label text is missing")
	}
	// `.phaseList` indents 8 + 22, `.members` another 22, and the member row's
	// leading slot, gap and label padding place the label at 82 (module.css:152,
	// :164, :171, :206-234).
	near(t, "run title x", runTitle.X, runHeaderPaddingX+leadingBox+headerGap)
	near(t, "phase title x", phaseTitle.X, runHeaderPaddingX+leadingBox+headerGap+leadingBox+indentGap)
	near(t, "member label x", memberLabel.X,
		runHeaderPaddingX+leadingBox+indentGap+leadingBox+indentGap+leadingBox+memberRowGap+memberLabelPaddingX)
}

// TestPanelCollapsesPhaseAndRun covers WorkflowRunPanel.tsx:402-423: both header
// clicks hide the level below them, and the choices outlive the next frame.
func TestPanelCollapsesPhaseAndRun(t *testing.T) {
	env := darkEnv(t)
	tree := NewTree(panelRun())
	view := ui.NewTester(func(c *ui.Context) {
		Panel(c, env, tree, PanelOptions{ParentSessionID: "parent"})
	}, 480, 320)
	if err := view.Click("Research"); err != nil {
		t.Fatalf("click the phase header: %v", err)
	}
	if view.HasText("worker") {
		t.Fatalf("the member survived the phase close; texts %q", view.Texts())
	}
	if err := view.Click("audit"); err != nil {
		t.Fatalf("click the run header: %v", err)
	}
	if view.HasText("Research") {
		t.Fatalf("the phase survived the run close; texts %q", view.Texts())
	}
	if tree.RunDisclosure().Open {
		t.Fatal("the tree still reports the run open")
	}
}

// TestPanelEmptyRunShowsTheEmptyLine covers WorkflowRunPanel.tsx:461-462.
func TestPanelEmptyRunShowsTheEmptyLine(t *testing.T) {
	env := darkEnv(t)
	tree := NewTree(Run{Name: "empty", Status: StatusCompleted})
	view := ui.NewTester(func(c *ui.Context) {
		Panel(c, env, tree, PanelOptions{ParentSessionID: "parent"})
	}, 480, 200)
	// A completed run starts folded, so open it first.
	if err := view.Click("empty"); err != nil {
		t.Fatalf("click the run header: %v", err)
	}
	if !view.HasText("没有启动成员") {
		t.Fatalf("texts %q do not contain the empty line", view.Texts())
	}
}

// TestPanelSettledRunStartsFolded covers WorkflowRunPanel.tsx:119-121: a clean
// run shows only its header until the user opens it.
func TestPanelSettledRunStartsFolded(t *testing.T) {
	env := darkEnv(t)
	completed := panelRun()
	completed.Status = StatusCompleted
	for i := range completed.Phases {
		for j := range completed.Phases[i].Members {
			completed.Phases[i].Members[j].Status = StatusCompleted
		}
	}
	tree := NewTree(completed)
	view := ui.NewTester(func(c *ui.Context) {
		Panel(c, env, tree, PanelOptions{ParentSessionID: "parent"})
	}, 480, 200)
	if view.HasText("Research") || view.HasText("worker") {
		t.Fatalf("a clean run drew its children; texts %q", view.Texts())
	}
	if !view.HasText("2 个成员") || !view.HasText("已完成") {
		t.Fatalf("texts %q do not contain the run summary and status", view.Texts())
	}
	if err := view.Click("audit"); err != nil {
		t.Fatalf("click the run header: %v", err)
	}
	if !view.HasText("Research") || view.HasText("worker") {
		t.Fatalf("after opening the run texts = %q, want the folded phase only", view.Texts())
	}
}

// TestPanelOpensChildSession covers WorkflowRunPanel.tsx:245-290: a navigable
// running member opens its child with the child's own mode.
func TestPanelOpensChildSession(t *testing.T) {
	env := darkEnv(t)
	run := Run{Name: "audit", Status: StatusRunning, Phases: []Phase{{
		Key:     "missing",
		Members: []Member{{Seq: 1, Label: "worker", ChildID: "child-1", Status: StatusRunning}},
	}}}
	tree := NewTree(run)
	var opened []SessionTarget
	options := PanelOptions{
		ParentSessionID: "parent",
		Navigable:       map[string]string{"child-1": "one-shot"},
		OpenSession:     func(target SessionTarget) { opened = append(opened, target) },
	}
	view := ui.NewTester(func(c *ui.Context) {
		Panel(c, env, tree, options)
	}, 480, 200)
	button, ok := view.AccessByRole(ui.RoleButton, "打开 worker")
	if !ok {
		t.Fatalf("no member button; accessible nodes = %+v", view.AccessAll())
	}
	near(t, "member row height", button.Bounds.H, memberMinHeight)
	view.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	if len(opened) != 1 {
		t.Fatalf("opened %d targets, want 1: %+v", len(opened), opened)
	}
	want := SessionTarget{ParentSessionID: "parent", ChildSessionID: "child-1", Mode: "one-shot"}
	if opened[0] != want {
		t.Fatalf("target = %+v, want %+v", opened[0], want)
	}
}

// TestSkillCardPreparing covers SkillRow.tsx:104-110.
func TestSkillCardPreparing(t *testing.T) {
	env := darkEnv(t)
	view := ui.NewTester(func(c *ui.Context) {
		SkillCard(c, env, SkillCardProps{Preparing: true})
	}, 480, 120)
	if !view.HasText("加载技能") || !view.HasText("准备加载技能") {
		t.Fatalf("texts %q do not contain the preparing copy", view.Texts())
	}
	if view.HasText("说明") {
		t.Fatalf("the preparing card drew instructions; texts %q", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, ""); ok {
		t.Fatal("the preparing card is interactive")
	}
}

// TestSkillCardExpandsInstructions covers SkillRow.tsx:114-174: a settled call
// expands into the bounded instructions card with the exact body and the inspect
// affordance.
func TestSkillCardExpandsInstructions(t *testing.T) {
	env := darkEnv(t)
	expanded := false
	inspected := 0
	model := DeriveRow(skillBlock())
	view := ui.NewTester(func(c *ui.Context) {
		SkillCard(c, env, SkillCardProps{
			Model: model, Expanded: &expanded,
			Inspect: func() { inspected++ },
		})
	}, 480, 320)
	if view.HasText("说明") {
		t.Fatalf("the collapsed row drew instructions; texts %q", view.Texts())
	}
	if !view.HasText("dsh-manage-issues") {
		t.Fatalf("texts %q do not contain the skill name", view.Texts())
	}
	row := buttonContaining(t, view, "dsh-manage-issues")
	near(t, "skill row height", row.Bounds.H, skillRowHeight)
	if err := view.Click("dsh-manage-issues"); err != nil {
		t.Fatalf("click the skill row: %v", err)
	}
	if !expanded {
		t.Fatal("the row did not expand")
	}
	if !view.HasText("说明") {
		t.Fatalf("texts %q do not contain the instructions header", view.Texts())
	}
	if !view.HasText("Follow the issue workflow.") {
		t.Fatalf("texts %q do not contain the durable body", view.Texts())
	}
	if err := view.Click("查看"); err != nil {
		t.Fatalf("click inspect: %v", err)
	}
	if inspected != 1 {
		t.Fatalf("inspected %d times, want 1", inspected)
	}
	if err := view.Click("dsh-manage-issues"); err != nil {
		t.Fatalf("click the skill row again: %v", err)
	}
	if expanded {
		t.Fatal("the row stayed expanded")
	}
}

// TestSkillCardErrorSummaryAndBody covers SkillRow.tsx:121 and :158-163: the
// summary is the first failure line and the disclosure keeps the whole body.
func TestSkillCardErrorSummaryAndBody(t *testing.T) {
	env := darkEnv(t)
	block := skillBlock()
	block.IsError = true
	block.Error = &ToolError{Name: "SkillError", Code: "missing"}
	block.Content = []ToolContent{{Type: "text", Text: "SkillError: missing resource\nCheck SKILL.md."}}
	model := DeriveRow(block)
	expanded := false
	view := ui.NewTester(func(c *ui.Context) {
		SkillCard(c, env, SkillCardProps{Model: model, Expanded: &expanded})
	}, 480, 320)
	if !view.HasText("SkillError: missing resource") {
		t.Fatalf("texts %q do not contain the first failure line", view.Texts())
	}
	if view.HasText("Check SKILL.md.") {
		t.Fatalf("the collapsed row drew the rest of the failure; texts %q", view.Texts())
	}
	if err := view.Click("SkillError: missing resource"); err != nil {
		t.Fatalf("click the failed row: %v", err)
	}
	if !view.HasText("Check SKILL.md.") {
		t.Fatalf("texts %q do not contain the whole failure", view.Texts())
	}
}

// TestSkillCardStopped covers SkillRow.tsx:121: an interrupted load keeps its
// explicit stopped copy.
func TestSkillCardStopped(t *testing.T) {
	env := darkEnv(t)
	block := skillBlock()
	block.Error = &ToolError{Name: "InterruptedError", Code: "interrupted"}
	model := DeriveRow(block)
	expanded := false
	view := ui.NewTester(func(c *ui.Context) {
		SkillCard(c, env, SkillCardProps{Model: model, Expanded: &expanded})
	}, 480, 200)
	if !view.HasText("skill 加载已中止") {
		t.Fatalf("texts %q do not contain the stopped copy", view.Texts())
	}
	if view.HasText("dsh-manage-issues") {
		t.Fatalf("the stopped row still shows the name; texts %q", view.Texts())
	}
}

// TestSkillCardRunningIsCompact covers SkillRow.tsx:114-157: a call without a
// result cannot expand and announces its state for assistive technology.
func TestSkillCardRunningIsCompact(t *testing.T) {
	env := darkEnv(t)
	model := DeriveRow(ToolBlock{CallID: "call-skill", ArgsRaw: `{"name":"dsh-manage-issues"}`})
	view := ui.NewTester(func(c *ui.Context) {
		SkillCard(c, env, SkillCardProps{Model: model})
	}, 480, 160)
	if !view.HasText("正在加载 skill") || !view.HasText("dsh-manage-issues") {
		t.Fatalf("texts %q do not contain the running copy", view.Texts())
	}
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleButton {
			t.Fatalf("a call without a result is expandable: %+v", node)
		}
	}
}

// TestSkillCardBlankFallback covers SkillRow.tsx:41: a settled call with no
// arguments falls back to the call id and cannot expand.
func TestSkillCardBlankFallback(t *testing.T) {
	env := darkEnv(t)
	model := DeriveRow(ToolBlock{Started: true, CallID: "call-skill"})
	view := ui.NewTester(func(c *ui.Context) {
		SkillCard(c, env, SkillCardProps{Model: model})
	}, 480, 160)
	if !view.HasText("call-skill") {
		t.Fatalf("texts %q do not contain the call id", view.Texts())
	}
	if view.HasText("正在加载 skill") {
		t.Fatalf("a settled row announced a running state; texts %q", view.Texts())
	}
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleButton {
			t.Fatalf("a row with no output is expandable: %+v", node)
		}
	}
}

// TestEnvResolvesTheOfficialTokens checks the three surfaces the stylesheets read
// against the official static palette.
func TestEnvResolvesTheOfficialTokens(t *testing.T) {
	env := NewEnv(true, nil, CopyZH())
	if env.Palette.LabelTertiary.A == 0 || env.Palette.BgModulePlatform.A == 0 {
		t.Fatalf("dark palette is incomplete: %+v", env.Palette)
	}
	if env.Surfaces.MarkdownCodeBlock.A == 0 || env.Surfaces.MarkdownCodeBlockBanner.A == 0 ||
		env.Surfaces.InteractiveBgHoverSolid.A == 0 {
		t.Fatalf("dark surfaces are incomplete: %+v", env.Surfaces)
	}
	if env.CodeFamily == "" || env.CodeSize != 11 {
		t.Fatalf("code font = %q/%v, want the official default", env.CodeFamily, env.CodeSize)
	}
	light := NewEnv(false, nil, CopyEN())
	if light.Palette.Dark || light.Surfaces.MarkdownCodeBlock == env.Surfaces.MarkdownCodeBlock {
		t.Fatalf("light environment = %+v", light)
	}
}

// near compares a measurement with the number its stylesheet sets.
func near(t *testing.T, what string, got, want float32) {
	t.Helper()
	if got < want-1 || got > want+1 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}
