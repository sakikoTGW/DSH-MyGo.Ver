package userquestions

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/primitives"
)

// cardRenderState is one mutable render frame of a card.
type cardRenderState struct {
	card      *PendingQuestion
	progress  DraftProgress
	minimized bool
	busy      bool
	review    bool
	feedback  string
	answers   []Answer
}

// renderCardState renders the state and returns the tester.
func renderCardState(t *testing.T, state *cardRenderState, width, height int) *ui.Tester {
	t.Helper()
	return ui.NewTester(func(c *ui.Context) {
		RenderCard(c, CardProps{
			Pending:        state.card,
			Progress:       state.progress,
			Snapshot:       state.card.Snapshot(),
			Review:         state.review,
			Busy:           state.busy,
			Minimized:      state.minimized,
			Feedback:       state.feedback,
			Locale:         LangZH,
			Palette:        primitives.DarkPalette(),
			ViewportHeight: float32(height),
			OnChoose: func(label string) {
				index := state.progress.Index
				question := state.card.Questions()[index]
				draft, advance := Choose(question, state.progress.Drafts[index], label)
				state.progress.Drafts[index] = draft
				if advance && index < len(state.card.Questions())-1 {
					state.progress.Index = index + 1
				}
			},
			OnCustom: func(text string) {
				index := state.progress.Index
				question := state.card.Questions()[index]
				state.progress.Drafts[index] = EditCustom(question, state.progress.Drafts[index], text)
			},
			OnContinue: func() {
				answer, err := BuildAnswer(state.card.Questions(), state.progress.Drafts)
				if err != nil {
					return
				}
				state.answers = append(state.answers, answer)
				_ = state.card.Answer(answer)
			},
			OnSkip: func() {
				index := state.progress.Index
				state.progress.Drafts[index] = SkipDraft()
			},
			OnPrev: func() {
				if state.progress.Index > 0 {
					state.progress.Index--
				}
			},
			OnNext: func() {
				if state.progress.Index < len(state.card.Questions())-1 {
					state.progress.Index++
				}
			},
			OnToggleMinimize: func() { state.minimized = !state.minimized },
			OnDismiss:        func() {},
			OnTakeTime:       func() { state.card.TakeTime() },
		})
	}, width, height)
}

// buttonsNamed returns every button access node with the given name.
func buttonsNamed(view *ui.Tester, name string) []ui.AccessInfo {
	var buttons []ui.AccessInfo
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == name {
			buttons = append(buttons, node)
		}
	}
	return buttons
}

// textField returns the first text field access node of the frame.
func textField(view *ui.Tester) (ui.AccessInfo, bool) {
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleTextField {
			return node, true
		}
	}
	return ui.AccessInfo{}, false
}

// TestRenderCardChrome covers the card's title, options, pager, actions and the
// recommended default (QuestionComposer.tsx:311-358).
func TestRenderCardChrome(t *testing.T) {
	questions := recommendedQuestions()
	card, _ := newTestCard(t, "call-1", questions)
	channel := &recordingChannel{}
	card.AttachWaterfall(channel)
	state := &cardRenderState{card: card, progress: NewProgress(questions)}
	view := renderCardState(t, state, 900, 720)

	for _, want := range []string{"偏好", "选择候选人类型", "按当前空缺岗位的优先级选择。", "1 / 3", "推荐", "工程落地型", "下一题", "跳过"} {
		if !view.HasText(want) {
			t.Errorf("missing text %q in %q", want, view.Texts())
		}
	}
	if field, ok := textField(view); !ok || field.Placeholder != "输入你的答案" {
		t.Errorf("custom field = %+v, want the placeholder", field)
	}
	chosen, ok := view.AccessByRole(ui.RoleRadio, "工程落地型")
	if !ok {
		t.Fatalf("no radio for the recommended option; access %+v", view.AccessAll())
	}
	if !chosen.Checked {
		t.Error("the recommended option does not start selected")
	}
	other, ok := view.AccessByRole(ui.RoleRadio, "研究潜力型")
	if !ok {
		t.Fatal("no radio for the second option")
	}
	if other.Checked {
		t.Error("the non-recommended option starts selected")
	}

	// A single-select choice replaces the selection and advances to question 2.
	if err := view.Click("研究潜力型"); err != nil {
		t.Fatalf("click option: %v", err)
	}
	if state.progress.Index != 1 {
		t.Fatalf("index after the choice = %d, want 1", state.progress.Index)
	}
	view.Frame()
	if !view.HasText("2 / 3") {
		t.Errorf("pager after advancing = %q", view.Texts())
	}
	if !view.HasText("补充你的要求") {
		t.Errorf("question 2 is missing: %q", view.Texts())
	}
}

// TestRenderCardMultiSelectSubmit is the multi-select submission content: the
// checked labels reach the answered batch, and the submit control is disabled
// until the question is answered (QuestionComposer.tsx:247-261).
func TestRenderCardMultiSelectSubmit(t *testing.T) {
	questions := []Question{{
		ID: "checks", Question: "Which checks?", MultiSelect: true,
		Options: []Option{{Label: "系统设计"}, {Label: "代码质量"}, {Label: "产品判断"}},
	}}
	card, _ := newTestCard(t, "call-1", questions)
	channel := &recordingChannel{}
	card.AttachWaterfall(channel)
	state := &cardRenderState{card: card, progress: DraftProgress{Index: 0, Drafts: []DraftAnswer{{}}}}
	view := renderCardState(t, state, 900, 600)

	checks, ok := view.AccessByRole(ui.RoleCheckBox, "系统设计")
	if !ok {
		t.Fatalf("no check box for the option; access %+v", view.AccessAll())
	}
	if checks.Checked {
		t.Error("a multi-select option starts checked")
	}
	submit, ok := view.AccessByRole(ui.RoleButton, "提交")
	if !ok {
		t.Fatalf("no submit button; buttons %+v", buttonsNamed(view, "提交"))
	}
	if !submit.Disabled {
		t.Error("submit is enabled with no answer")
	}

	if err := view.Click("系统设计"); err != nil {
		t.Fatalf("check the option: %v", err)
	}
	view.Frame()
	checks, _ = view.AccessByRole(ui.RoleCheckBox, "系统设计")
	if !checks.Checked {
		t.Error("the clicked option is not checked")
	}
	submit, _ = view.AccessByRole(ui.RoleButton, "提交")
	if submit.Disabled {
		t.Error("submit is disabled with an answer and a live channel")
	}
	if err := view.Click("代码质量"); err != nil {
		t.Fatalf("check the second option: %v", err)
	}
	view.Frame()
	if err := view.Click("提交"); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(state.answers) != 1 {
		t.Fatalf("answers = %d, want 1", len(state.answers))
	}
	got := state.answers[0].Answers[0]
	if got.ID != "checks" || len(got.Selected) != 2 || got.Selected[0] != "系统设计" || got.Selected[1] != "代码质量" {
		t.Errorf("submitted answer = %+v, want both checked labels", got)
	}
	if len(channel.resolved) != 1 {
		t.Errorf("resolved = %d, want the batch through the waterfall", len(channel.resolved))
	}
}

// TestRenderCardCountdown covers the countdown status and the take-time
// control (QuestionComposer.tsx:481-518,820-852).
func TestRenderCardCountdown(t *testing.T) {
	questions := modeQuestion()
	card, clock := newTestCard(t, "call-1", questions)
	card.AttachWaterfall(&recordingChannel{deadline: clock.Now().Add(30 * time.Second), hasDeadline: true})
	state := &cardRenderState{card: card, progress: NewProgress(questions)}
	view := renderCardState(t, state, 900, 600)

	if !view.HasText("秒后继续工作") {
		t.Errorf("no countdown status: %q", view.Texts())
	}
	if buttons := buttonsNamed(view, "慢慢回答"); len(buttons) != 1 {
		t.Fatalf("take-time buttons = %+v, want one", buttons)
	}
	if err := view.Click("慢慢回答"); err != nil {
		t.Fatalf("take time: %v", err)
	}
	view.Frame()
	if view.HasText("秒后继续工作") {
		t.Errorf("the countdown still shows after taking time: %q", view.Texts())
	}
	if !view.HasText("会一直等你回答") {
		t.Errorf("no held status: %q", view.Texts())
	}
}

// TestRenderCardMinimized covers the collapsed card: header strip only.
func TestRenderCardMinimized(t *testing.T) {
	questions := modeQuestion()
	card, _ := newTestCard(t, "call-1", questions)
	state := &cardRenderState{card: card, progress: NewProgress(questions), minimized: true}
	view := renderCardState(t, state, 900, 600)

	if !view.HasText("Choose a mode") {
		t.Errorf("the collapsed card hides the question: %q", view.Texts())
	}
	if view.HasText("跳过") || view.HasText("1 / 1") {
		t.Errorf("the collapsed card still shows its body: %q", view.Texts())
	}
	if buttons := buttonsNamed(view, "展开问题卡片"); len(buttons) != 1 {
		t.Fatalf("maximize buttons = %+v, want one", buttons)
	}
}

// TestRenderCardReview covers the read-only record card: the recorded answers
// freeze the surface and no action is offered (QuestionComposer.tsx:628-681,
// 1018-1116 of the spec).
func TestRenderCardReview(t *testing.T) {
	questions := recommendedQuestions()
	recorded := []AnswerItem{
		{ID: "profile", Selected: []string{"工程落地型 (Recommended)"}},
		{ID: "detail", Selected: []string{}, Custom: "要能独立排查线上问题"},
		{ID: "signals", Selected: []string{}},
	}
	card, _ := newTestCard(t, "call-1", questions, WithReview(recorded))
	state := &cardRenderState{
		card: card, review: true,
		progress: DraftProgress{Index: 0, Drafts: InitialDrafts(questions, recorded, true)},
	}
	view := renderCardState(t, state, 900, 720)

	if !view.HasText("已回答") {
		t.Errorf("no review status: %q", view.Texts())
	}
	if !view.HasText("工程落地型") {
		t.Errorf("the recorded label is missing: %q", view.Texts())
	}
	if len(buttonsNamed(view, "提交")) != 0 || len(buttonsNamed(view, "跳过")) != 0 {
		t.Errorf("a review card still offers actions: %+v", view.AccessAll())
	}
	if _, ok := view.AccessByRole(ui.RoleRadio, "工程落地型"); !ok {
		t.Fatal("the recorded radio is missing")
	}
}

// TestRenderCardSkipNote covers the read-only skipped-question note.
func TestRenderCardSkipNote(t *testing.T) {
	questions := []Question{{ID: "signals", Question: "Which signals?"}}
	card, _ := newTestCard(t, "call-1", questions, WithReview([]AnswerItem{{ID: "signals", Selected: []string{}}}))
	state := &cardRenderState{
		card: card, review: true,
		progress: DraftProgress{Index: 0, Drafts: InitialDrafts(questions, []AnswerItem{{ID: "signals"}}, true)},
	}
	view := renderCardState(t, state, 900, 600)
	if !view.HasText("这道问题当时被跳过。") {
		t.Errorf("no skip note: %q", view.Texts())
	}
}

// TestRenderCardBlockField covers the optionless question: the framed
// free-text block replaces the option list (QuestionComposer.tsx:668-681).
func TestRenderCardBlockField(t *testing.T) {
	questions := []Question{{ID: "detail", Question: "补充你的要求"}}
	card, _ := newTestCard(t, "call-1", questions)
	state := &cardRenderState{card: card, progress: NewProgress(questions)}
	view := renderCardState(t, state, 900, 600)

	if !view.HasText("补充你的要求") {
		t.Fatalf("missing question: %q", view.Texts())
	}
	field, ok := textField(view)
	if !ok {
		t.Fatalf("no text field in the block variant; access %+v", view.AccessAll())
	}
	if field.Placeholder != "输入你的答案" {
		t.Errorf("placeholder = %q, want 输入你的答案", field.Placeholder)
	}
	if _, ok := view.AccessByRole(ui.RoleRadio, ""); ok {
		t.Error("the optionless question rendered a radio group")
	}
}

// TestRenderCardFeedback covers the status line.
func TestRenderCardFeedback(t *testing.T) {
	questions := modeQuestion()
	card, _ := newTestCard(t, "call-1", questions)
	state := &cardRenderState{card: card, progress: NewProgress(questions), feedback: Translate(LangZH, KeyErrorIncomplete)}
	view := renderCardState(t, state, 900, 600)
	if !view.HasText("请先完成这道问题。") {
		t.Errorf("no feedback text: %q", view.Texts())
	}
}

// TestRenderPlanReview covers the plan decision card
// (PlanReviewPanel.tsx:29-91).
func TestRenderPlanReview(t *testing.T) {
	question := Question{
		ID: "plan", Question: "Review the plan",
		Detail:  "# Migrate the client\n\nMove the composer to the new seat.",
		Options: []Option{{Label: "Approve", Description: "Run it now."}, {Label: "Refuse"}},
		Intent:  &Intent{Kind: IntentPlanReview, Approve: "Approve"},
	}
	card, _ := newTestCard(t, "call-1", []Question{question})
	review, ok := PlanReviewOf([]Question{question})
	if !ok {
		t.Fatal("the plan review was declined")
	}
	var approved int
	view := ui.NewTester(func(c *ui.Context) {
		RenderPlanReview(c, PlanReviewProps{
			Pending: card, Review: review, Locale: LangZH, Palette: primitives.DarkPalette(),
			OnApprove: func() { approved++ },
		})
	}, 900, 600)
	for _, want := range []string{"计划待审", "Migrate the client", "Move the composer to the new seat.", "要求修改", "同意执行"} {
		if !view.HasText(want) {
			t.Errorf("missing text %q in %q", want, view.Texts())
		}
	}
	if err := view.Click("同意执行"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved != 1 {
		t.Errorf("approve calls = %d, want 1", approved)
	}
}

// TestRenderReply covers the settled answer bubble
// (QuestionReplyView.tsx:26-61).
func TestRenderReply(t *testing.T) {
	data := ReplyData{
		CallID:     "call-1",
		Questions:  []ReplyQuestion{{ID: "profile", Question: "Pick one", Header: "偏好"}},
		Answers:    []ReplyAnswer{{ID: "profile", Selected: []string{"工程落地型"}}},
		TimeMillis: (9*3600 + 5*60) * 1000,
	}
	var copied string
	view := ui.NewTester(func(c *ui.Context) {
		RenderReply(c, ReplyProps{
			Data: data, Locale: LangZH, Palette: primitives.DarkPalette(),
			OnCopy: func(text string) { copied = text },
		})
	}, 900, 400)
	for _, want := range []string{"偏好", "Pick one", "工程落地型", "09:05", "复制"} {
		if !view.HasText(want) {
			t.Errorf("missing text %q in %q", want, view.Texts())
		}
	}
	if err := view.Click("复制"); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if copied == "" {
		t.Error("the copy action reported no clipboard text")
	}
}
