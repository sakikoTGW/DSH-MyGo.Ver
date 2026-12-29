package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestFeedbackDisclosureSurvivesLongDraft(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	meta := &sessionMeta{}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.openSessionFeedback()
	draft := a.sessionState().FeedbackDialog
	draft.Text = strings.Repeat("输入长文后仍能看到日志说明。\n", 24)
	draft.Failure = "反馈保存失败"
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.feedbackOverlay(c)
	}, 520, 600)
	v.Frame()
	for _, label := range []string{"提交时会附带当前对话的日志。", "提交", draft.Failure} {
		if box, ok := v.Find(label); !ok || box.Y < 0 || box.Y+box.H > 600 {
			t.Errorf("%q clipped or missing: %+v", label, box)
		}
	}
	a.dismissFeedbackDialog()
	a.openSessionFeedback()
	if a.sessionState().FeedbackDialog == draft {
		t.Fatal("reopened dialog shares state with an outstanding submission")
	}
}

// feedbackTestMessageUUID stands in for one AssistantMessage.id
// (packages/llm/llm/src/message.ts:246-252): per-message feedback addresses
// this UUID, never the transcript row's event seq.
const feedbackTestMessageUUID = "3f7c1f5e-6d6a-4f0f-9a4e-0f0e4b2a1c77"

// TestConversationFeedbackCategoriesMatchOfficial checks the dialog's category
// chips and their presentation order against FeedbackDialog.tsx:23-32 and the
// feedback namespace dictionary (ui-message-feedback/src/client/locales.ts:13-19).
func TestConversationFeedbackCategoriesMatchOfficial(t *testing.T) {
	want := []string{
		"task-result", "instruction-following", "product-interaction", "service-stability",
		"resource-cost", "security-privacy-permission", "other",
	}
	if len(feedbackCategories) != len(want) {
		t.Fatalf("feedback categories = %v; want %v", feedbackCategories, want)
	}
	for i := range want {
		if feedbackCategories[i] != want[i] {
			t.Fatalf("category %d = %q; want %q", i, feedbackCategories[i], want[i])
		}
	}
}

// TestConversationFeedbackDialogFrame draws the shared dialog for a message
// target and checks the official geometry: 28px category chips and the 44px
// full-width submit button (FeedbackDialog.module.css:15-27, :92-98).
func TestConversationFeedbackDialogFrame(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	meta := &sessionMeta{FeedbackDialog: &feedbackDialogState{
		Open: true, Target: feedbackTestMessageUUID, Rating: "positive",
	}}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.feedbackOverlay(c)
	}, 900, 700)
	view.Frame()
	for _, want := range []string{"提交反馈", "任务结果", "指令理解与遵循", "产品功能与交互", "稳定性和速度", "资源使用与费用", "安全隐私与权限", "其他", "提交"} {
		if !view.HasText(want) {
			t.Fatalf("feedback dialog is missing %q: %v", want, view.Texts())
		}
	}
	if box, ok := view.Find("任务结果"); !ok {
		t.Fatalf("the category chip has no box: %v", view.Texts())
	} else if box.H != 28 {
		t.Fatalf("category chip height = %v; want the official 28px", box.H)
	}
	if box, ok := view.Find("提交"); !ok {
		t.Fatalf("the submit control has no box: %v", view.Texts())
	} else if box.H != 44 {
		t.Fatalf("submit height = %v; want the official 44px", box.H)
	}
}

// TestConversationFeedbackLikeDislikeFrame checks the assistant icon row: two
// 28x28 rating buttons between copy and the end-info group, with the official
// labels (MessageFeedbackActions.tsx:79-113, .module.css:1-48).
func TestConversationFeedbackLikeDislikeFrame(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "问题"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "回答", MessageID: feedbackTestMessageUUID},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{2: 1},
		turnStarts:   map[int]int64{1: 1000},
		turnEnds:     map[int]int64{1: 2000},
	}
	a.team = teamState{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	if !view.HasText("好的回答") || !view.HasText("有问题的回答") {
		t.Fatalf("the rating actions are missing: %v", view.Texts())
	}
	for _, label := range []string{"好的回答", "有问题的回答"} {
		box, ok := view.Find(label)
		if !ok {
			t.Fatalf("%q has no box: %v", label, view.Texts())
		}
		if box.W != 28 || box.H != 28 {
			t.Fatalf("%q box = %vx%v; want 28x28", label, box.W, box.H)
		}
	}
}

// feedbackRatingLabels returns the accessible names of the Like/Dislike pair in
// the last frame, so a test can count the pairs rather than just find one.
func feedbackRatingLabels(view *ui.Tester) []string {
	var labels []string
	for _, info := range view.AccessAll() {
		if info.Role == ui.RoleButton && (info.Name == "好的回答" || info.Name == "有问题的回答") {
			labels = append(labels, info.Name)
		}
	}
	return labels
}

// TestConversationFeedbackGatesRowsWithoutMessageUUID checks the official
// access gate: MessageFeedbackActions.tsx:26-27 renders nothing unless
// `messageFeedback/put` is usable, and a transcript row without a durable
// AssistantMessage.id has no target the Host accepts
// (packages/feedback/message-feedback/src/index.ts:172-175 rejects a seq as
// `target-not-found`). Such a row must show no pair instead of recording
// against a target the Host will reject.
func TestConversationFeedbackGatesRowsWithoutMessageUUID(t *testing.T) {
	a := &desktop{}
	a.transcript.set([]transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "问题"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "回答"},
	})
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{2: 1},
		turnStarts:   map[int]int64{1: 1000},
		turnEnds:     map[int]int64{1: 2000},
	}
	a.team = teamState{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	if labels := feedbackRatingLabels(view); len(labels) != 0 {
		t.Fatalf("a row without a message UUID offered feedback controls: %v", labels)
	}
	// The durable assistant/message event replaces that row with one carrying
	// the message's own id; the pair appears for exactly that message.
	// Use the durable projection path. Mutating a private row in place
	// bypasses the transcript's index and projection invalidation.
	a.transcript.projectBlock("2", json.RawMessage(`{"type":"text","text":"回答"}`), nil, false, feedbackTestMessageUUID)
	if len(a.transcript.rows) != 2 || a.transcript.rows[1].MessageID != feedbackTestMessageUUID {
		t.Fatal("durable feedback target did not replace the existing response")
	}
	view.Frame()
	labels := feedbackRatingLabels(view)
	if len(labels) != 2 {
		t.Fatalf("the row with a message UUID has %d feedback controls; want the official pair", len(labels))
	}
	for _, label := range labels {
		if label != "好的回答" && label != "有问题的回答" {
			t.Fatalf("unexpected feedback control %q", label)
		}
	}
}

// TestConversationFeedbackChooseRetractsOrOpens checks MessageFeedbackActions'
// decision: a recorded matching rating retracts instead of opening the dialog;
// any other click opens it (MessageFeedbackActions.tsx:58-74).
func TestConversationFeedbackChooseRetractsOrOpens(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	message := transcriptMessage{ID: "42:0", Role: "assistant", Kind: "text", MessageID: feedbackTestMessageUUID}
	meta := &sessionMeta{MessageFeedback: map[string]feedbackItem{
		feedbackTestMessageUUID: {MessageID: feedbackTestMessageUUID, Rating: "positive", Version: "v1"},
	}}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	a.chooseMessageFeedback(message, "negative")
	if state := a.sessionMeta.feedbackDialog(); !state.Open || state.Target != feedbackTestMessageUUID || state.Rating != "negative" {
		t.Fatalf("choosing a different rating did not open the dialog against the message UUID: %+v", state)
	}
	a.dismissFeedbackDialog()
	a.chooseMessageFeedback(message, "positive")
	if a.sessionMeta.feedbackDialog().Open {
		t.Fatal("choosing the recorded rating opened the dialog instead of retracting")
	}
}

// TestConversationFeedbackLoadFoldsItems checks the one list read's business
// result: items keyed by the assistant message UUID, and the failure code
// surfaced as copy.
func TestConversationFeedbackLoadFoldsItems(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	const first, second = "1d6f8b2c-3a4e-4b50-8c61-7d2e9f0a1b23", "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d"
	items := map[string]feedbackItem{}
	if code, ok := feedbackBusinessCode(json.RawMessage(`{"ok":true,"value":{"items":[{"messageId":"`+first+`","rating":"positive","version":"v1"},{"messageId":"`+second+`","rating":"negative","note":"n","version":"v2"}]}}`), &items); !ok || code != "" {
		t.Fatalf("list result decoded as ok=%v code=%q", ok, code)
	}
	if len(items) != 2 || items[first].Rating != "positive" || items[second].Note != "n" || items[second].Version != "v2" {
		t.Fatalf("folded items = %+v", items)
	}
	if code, ok := feedbackBusinessCode(json.RawMessage(`{"ok":false,"error":{"code":"session-not-found"}}`), &items); ok || code != "session-not-found" {
		t.Fatalf("failed list result decoded as ok=%v code=%q", ok, code)
	}
	if got := officialFeedbackCodeText("version-conflict"); got != "这条反馈已在别处改动，已显示最新状态" {
		t.Fatalf("conflict copy = %q", got)
	}
	if got := officialFeedbackCodeText("note-too-large"); got != "描述太长，请缩短后再提交" {
		t.Fatalf("oversized note copy = %q", got)
	}
	_ = a
}

// TestConversationFeedbackSessionTargetSharesDialog checks the `/feedback`
// target: the same dialog opens with no message and no rating, so its
// submission records a Session remark (dialog.ts:15-18; command-feedback
// SessionFeedbackService.record).
func TestConversationFeedbackSessionTargetSharesDialog(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	meta := &sessionMeta{}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	a.openSessionFeedback()
	state := a.sessionMeta.FeedbackDialog
	if state == nil || !state.Open || state.Target != "" || state.Rating != "" {
		t.Fatalf("session feedback target = %+v", state)
	}
	if !a.feedbackDialogOpen() {
		t.Fatal("the session feedback dialog is not reported open")
	}
	a.dismissFeedbackDialog()
	if a.feedbackDialogOpen() {
		t.Fatal("dismissing the session feedback dialog left it open")
	}
}

// TestConversationInteractionsScreenshot is a diagnostic: with
// CONV_INTERACTIONS_SHOT=1 it renders the three new surfaces (the like/dislike
// action row, the plan chip, and the feedback dialog) under .research/tmp so a
// reviewer can inspect them without the single-instance GUI lock. It is skipped
// in ordinary runs.
func TestConversationInteractionsScreenshot(t *testing.T) {
	if os.Getenv("CONV_INTERACTIONS_SHOT") == "" {
		t.Skip("set CONV_INTERACTIONS_SHOT=1 to write the diagnostic frames")
	}
	old := "func main() {\n\tprintln(\"hi\")\n}\n"
	newText := "func main() {\n\tprintln(\"hello\")\n}\n"
	meta := &sessionMeta{
		messageTurns: map[int64]int{2: 1},
		toolTurns:    map[string]int{"c1": 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 61_000},
		PlanLoaded:   true,
		PlanActive:   true,
		MessageFeedback: map[string]feedbackItem{
			feedbackTestMessageUUID: {MessageID: feedbackTestMessageUUID, Rating: "positive", Version: "v1"},
		},
		FeedbackLoaded: true,
	}
	a := &desktop{sessionID: "s1"}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "把入口的输出改一下"},
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c1", Name: "edit", Status: "done",
			Added: 1, Removed: 1, Diffs: []fileDiff{{Path: "C:\\proj\\main.go", OldText: &old, NewText: newText}}}},
		{ID: "2", Role: "assistant", Kind: "text", Text: "改好了：`main` 现在输出 hello。", MessageID: feedbackTestMessageUUID},
	}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	a.project.Path = `C:\proj`
	dir := filepath.Join(".research", "tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write := func(name string, build func(c *ui.Context)) {
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			build(c)
		}, 900, 640)
		view.Frame()
		file, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer file.Close()
		if err := png.Encode(file, view.Image()); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}
	write("conv-interactions-tail.png", func(c *ui.Context) { a.timelineView(c) })
	write("conv-interactions-composer.png", func(c *ui.Context) { a.composerCard(c) })
	meta.FeedbackDialog = &feedbackDialogState{Open: true, Target: feedbackTestMessageUUID, Rating: "positive"}
	a.sessionMeta = *meta
	write("conv-interactions-dialog.png", func(c *ui.Context) { a.feedbackOverlay(c) })
	// The review tab and the submitted-plan card from the same Turn.
	a.activeTab = "changes"
	write("conv-interactions-review.png", func(c *ui.Context) { a.timelineView(c) })
	a.activeTab = ""
	meta.toolTurns["p1"] = 1
	a.transcript.rows = append(a.transcript.rows, transcriptMessage{ID: "tool:p1", Role: "tool", Kind: "tool",
		Tool: &toolRecord{CallID: "p1", Name: "exit_plan_mode", Status: "done",
			Args: json.RawMessage(`{"plan":"# 交互收口计划\n\n## 步骤\n\n1. 反馈操作行\n2. 计划模式\n3. 交付与 review"}`)}})
	a.sessionMeta = *meta
	write("conv-interactions-plan.png", func(c *ui.Context) { a.planCardsView(c, 1) })
	// A child Session's header lineage.
	child := &sessionMeta{Origin: subagentOrigin, ParentSession: "p1", SiblingsLoaded: true}
	child.Siblings = []sessionSubagent{{ID: "c1", Label: "交互收口"}, {ID: "c2", Label: "右侧栏"}}
	a.sessionID = "c1"
	a.sessionMetas["c1"] = child
	a.sessionMeta = *child
	a.sessions = []dsh.Session{{ID: "p1", Title: "主会话"}}
	write("conv-interactions-breadcrumb.png", func(c *ui.Context) {
		row := ui.Row(c).Padding(10, 28, 10, 28)
		row.Children(func() { a.subagentBreadcrumb(c) })
	})
	t.Logf("wrote %s", dir)
}
