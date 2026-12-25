package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func interactionCardView(a *desktop, pending *interaction, width, height float32) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() { a.pendingView(c, pending) })
	}, int(width), int(height))
}

// TestApprovalCardRendersOfficialDecision pins the shared approval card: the
// warning strip and state dot, the escalation headline, and the right-aligned
// outline reject plus primary allow-once actions (ui-approval ApprovalCard.tsx).
func TestApprovalCardRendersOfficialDecision(t *testing.T) {
	a := &desktop{sessionID: "approval"}
	pending := &interaction{
		ID: "call-1", Label: "DSH 请求授权 · pwsh", ToolName: "pwsh",
		Text:    "执行命令仍被 Windows 文件权限挡住（每次运行都新建一个随机临时文件夹，授权失败）。你想怎么处理？",
		Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}},
	}
	view := interactionCardView(a, pending, 900, 360)
	view.SetLocale("zh-CN")
	for _, text := range []string{"等待审批", "执行命令仍被 Windows 文件权限挡住", "拒绝", "允许一次"} {
		if !view.HasText(text) {
			t.Fatalf("approval card lost %q: %q", text, view.Texts())
		}
	}
	if view.HasText("仅允许本次") {
		t.Fatalf("approval card kept the non-official allow label: %q", view.Texts())
	}
	shot, err := os.Create(filepath.Join(t.ArtifactDir(), "approval-card.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalCardLongCommandScrollKeepsDecisionRowReachable(t *testing.T) {
	a := &desktop{sessionID: "approval-long"}
	lines := make([]string, 0, 40)
	for i := 0; i < 39; i++ {
		lines = append(lines, "line-"+strconv.Itoa(i)+" — command output that must remain readable")
	}
	lines = append(lines, "approval-command-tail-marker")
	command := strings.Join(lines, "\n")
	args, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	a.transcript.rows = []transcriptMessage{{
		ID: "tool:call-long", Role: "tool", Kind: "tool",
		Tool: &toolRecord{CallID: "call-long", Name: "pwsh", Status: "running", Args: args},
	}}
	pending := &interaction{
		ID: "call-long", Label: "DSH 请求授权 · pwsh", ToolName: "pwsh",
		Text:    "长命令需要授权",
		Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}},
	}
	var decisions []string
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			a.approvalDecisionCardView(c, pending, func(id string) { decisions = append(decisions, id) })
		})
	}, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	footer, ok := view.Find("允许一次")
	if !ok || footer.Y+footer.H > 700 {
		t.Fatalf("approval footer is not reachable before scrolling: %#v", footer)
	}
	if !view.HasText("line-0") || !view.HasText("approval-command-tail-marker") {
		t.Fatalf("long approval command was not retained in the accessible text: %v", view.Texts())
	}
	commandBounds, ok := view.Find(command)
	if !ok {
		t.Fatal("long approval command has no rendered text node")
	}
	saveInteractionParityImage(t, "approval-long-command-top.png", view)
	view.Scroll(400, 220, 0, 10000)
	view.Frame()
	commandAfter, ok := view.Find(command)
	if !ok || commandAfter.Y >= commandBounds.Y {
		t.Fatalf("long command did not scroll: before=%#v after=%#v", commandBounds, commandAfter)
	}
	footer, ok = view.Find("允许一次")
	if !ok || footer.Y+footer.H > 700 {
		t.Fatalf("approval footer became unreachable after scrolling: %#v", footer)
	}
	saveInteractionParityImage(t, "approval-long-command-bottom.png", view)
	if err := view.Click("审批命令详情"); err != nil {
		t.Fatal(err)
	}
	if !view.Focused("审批命令详情") {
		t.Fatal("approval command scroll body did not accept keyboard focus")
	}
	view.Key(0, ui.KeyEnter)
	view.Key(0, ui.KeyEscape)
	if len(decisions) != 2 || decisions[0] != "allowed-once" || decisions[1] != "rejected" {
		t.Fatalf("keyboard decisions from the scroll body = %v", decisions)
	}
}

// TestApprovalCardShowsCorrelatedCommand pins conversation.approval.detail: the
// command comes from the tool call correlated by call id, not from the reason.
func TestApprovalCardShowsCorrelatedCommand(t *testing.T) {
	a := &desktop{sessionID: "approval"}
	a.transcript.rows = []transcriptMessage{{
		ID: "tool:call-1", Role: "tool", Kind: "tool",
		Tool: &toolRecord{CallID: "call-1", Name: "pwsh", Status: "running",
			Args: json.RawMessage(`{"command":"go test ./... -count=1"}`)},
	}}
	pending := &interaction{
		ID: "call-1", Label: "DSH 请求授权 · pwsh", ToolName: "pwsh",
		Text:    "执行命令仍被 Windows 文件权限挡住。",
		Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}},
	}
	view := interactionCardView(a, pending, 900, 360)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText("go test ./... -count=1") {
		t.Fatalf("approval card lost its correlated command: %q", view.Texts())
	}
}

// TestQuestionCardCountdownAndTakenTime follows QuestionComposer's timed wait:
// the header counts down, 「慢慢回答」 stops it, and expiry marks the call
// continued while the same card stays answerable.
func TestQuestionCardCountdownAndTakenTime(t *testing.T) {
	a := &desktop{sessionID: "timed"}
	pending := &interaction{
		ID: "q-timed", Timed: true, Deadline: time.Now().Add(5 * time.Second),
		Questions: []questionForm{{
			ID: "first", Question: "要继续吗？",
			Options: []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
				Selected    bool   `json:"-"`
			}{{Label: "继续"}, {Label: "停下"}},
		}},
	}
	view := interactionCardView(a, pending, 900, 420)
	view.SetLocale("zh-CN")
	view.Frame()
	if !strings.Contains(strings.Join(view.Texts(), ""), "秒后继续工作") {
		t.Fatalf("timed card lost its countdown: %q", view.Texts())
	}
	if err := view.Click("慢慢回答"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("会一直等你回答") || pending.Continued {
		t.Fatalf("take time did not stop the countdown: %q continued=%v", view.Texts(), pending.Continued)
	}
	a.questionCountdownExpired(pending)
	view.Frame()
	if pending.Continued || !view.HasText("会一直等你回答") {
		t.Fatalf("held wait accepted a stale expiry: %q continued=%v", view.Texts(), pending.Continued)
	}
}

// TestQuestionCardMinimizeAndHide pins the two header actions: collapsing keeps
// only the title strip, and the close action hides the panel so the tool row can
// reopen it (QuestionComposer nav.minimize / nav.close).
func TestQuestionCardMinimizeAndHide(t *testing.T) {
	client, _ := questionDismissalParityBridge(t, "keyed")
	updates := make(chan func(), 1)
	a := &desktop{sessionID: "question-dismissal-parity", client: client, ctx: t.Context(), runtimeUI: func(update func()) { updates <- update }}
	pending := &interaction{
		ID: "official-call-id", Questions: []questionForm{{
			ID: "first", Header: "范围", Question: "先跑哪一组测试？",
			Options: []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
				Selected    bool   `json:"-"`
			}{{Label: "全量"}, {Label: "右栏"}},
		}},
	}
	a.enqueueInteraction(a.sessionID, pending)
	view := interactionCardView(a, pending, 900, 420)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("收起问题卡片"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !pending.Minimized || !view.HasText("先跑哪一组测试？") || view.HasText("跳过") || view.HasText("提交回答") {
		t.Fatalf("minimized card kept its body: %q minimized=%v", view.Texts(), pending.Minimized)
	}
	if err := view.Click("收起问题面板"); err != nil {
		t.Fatal(err)
	}
	if pending.Hidden {
		t.Fatal("close hid the panel before Host acknowledgement")
	}
	applyQuestionDismissalParityUpdate(t, updates)
	if !pending.Hidden {
		t.Fatal("confirmed keyed close did not hide the question panel")
	}
}

// TestAskQuestionRowReopensHiddenCard pins QuestionToolRow's panel action: a
// hidden pending question stays reachable from its ask_user_question row.
func TestAskQuestionRowReopensHiddenCard(t *testing.T) {
	a := &desktop{sessionID: "reopen"}
	pending := &interaction{
		ID: "call-7", Hidden: true, Label: "DSH 等待你的回答",
		Questions: []questionForm{{ID: "first", Question: "要继续吗？"}},
	}
	a.pending = map[string]*interaction{"reopen": pending}
	message := transcriptMessage{
		ID: "tool:call-7", Role: "tool", Kind: "tool",
		Tool: &toolRecord{CallID: "call-7", Name: "ask_user_question", Status: "running"},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.toolView(c, message)
	}, 700, 220)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText("等待回答") || !view.HasText("回答") {
		t.Fatalf("ask row lost its pending summary or panel action: %q", view.Texts())
	}
	if err := view.Click("回答"); err != nil {
		t.Fatal(err)
	}
	if pending.Hidden || pending.Minimized {
		t.Fatalf("the tool row did not reopen the card: hidden=%v minimized=%v", pending.Hidden, pending.Minimized)
	}
}

func TestQuestionCardPagesAndSkip(t *testing.T) {
	a := &desktop{sessionID: "questions"}
	pending := &interaction{
		ID: "q-1", Label: "DSH 等待你的回答",
		Questions: []questionForm{
			{
				ID: "first", Header: "验收范围", Question: "先跑哪一组测试？",
				Options: []struct {
					Label       string `json:"label"`
					Description string `json:"description"`
					Selected    bool   `json:"-"`
				}{
					{Label: "全量测试（推荐）", Description: "构建和全部包"},
					{Label: "只跑右栏"},
				},
			},
			{
				ID: "second", Question: "要留截图吗？", MultiSelect: true,
				Options: []struct {
					Label       string `json:"label"`
					Description string `json:"description"`
					Selected    bool   `json:"-"`
				}{
					{Label: "审批卡"}, {Label: "问答卡"},
				},
			},
		},
	}
	view := interactionCardView(a, pending, 900, 620)
	view.SetLocale("zh-CN")
	for _, text := range []string{"验收范围", "先跑哪一组测试？", "1 / 2", "全量测试", "推荐", "补充回答", "跳过", "下一题", "上一题"} {
		if !view.HasText(text) {
			t.Fatalf("question card lost %q: %q", text, view.Texts())
		}
	}
	if view.HasText("全量测试（推荐）") {
		t.Fatalf("recommended suffix was not split from the option label: %q", view.Texts())
	}
	if err := view.Click("全量测试"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("2 / 2") || !view.HasText("要留截图吗？") {
		t.Fatalf("single choice did not page to the next question: %q", view.Texts())
	}
	if !view.HasText("提交回答") {
		t.Fatalf("the last question lost its submit action: %q", view.Texts())
	}
	if err := view.Click("审批卡"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("跳过"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	shot, err := os.Create(filepath.Join(t.ArtifactDir(), "question-card.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
}
