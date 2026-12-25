package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func questionParity64Fixture(t *testing.T, pending *interaction, a *desktop) *ui.Tester {
	t.Helper()
	if a == nil {
		a = &desktop{}
	}
	a.sessionID = pending.ID
	if a.pending == nil {
		a.pending = map[string]*interaction{pending.ID: pending}
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
			a.questionFormCardView(c, pending, func() {})
			ui.Button(c, "卡外焦点")
		})
	}, 900, 680)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func questionParity64Interaction(t *testing.T, raw string) *interaction {
	t.Helper()
	p := questionInteraction("question-parity64", json.RawMessage(raw))
	if p == nil {
		t.Fatal("question fixture did not decode")
	}
	return p
}

// QuestionComposer.tsx:56-59 marks every recommended multi-choice draft, but
// only the first option can initialize a single-choice draft.
func TestQuestionRecommendationParity64(t *testing.T) {
	p := questionParity64Interaction(t, `[
		{"id":"single-first","question":"单选首项推荐","options":[{"label":"首选（推荐）"},{"label":"次选（推荐）"}]},
		{"id":"single-later","question":"单选后项推荐","options":[{"label":"普通项"},{"label":"后项（推荐）"}]},
		{"id":"multi","question":"多选推荐","multiSelect":true,"options":[{"label":"普通项"},{"label":"后项（推荐）"},{"label":"另一个（recommended）"}]}
	]`)
	view := questionParity64Fixture(t, p, nil)
	if !view.HasText("首项推荐") || !view.HasText("推荐") {
		t.Fatalf("native question card did not render recommended option: %q", view.Texts())
	}
	if !p.Questions[0].Options[0].Selected || p.Questions[0].Options[1].Selected {
		t.Fatalf("single-select recommendation must select only a marked first option: %v/%v", p.Questions[0].Options[0].Selected, p.Questions[0].Options[1].Selected)
	}
	p.Page = 1
	view.Frame()
	if p.Questions[1].Options[0].Selected || p.Questions[1].Options[1].Selected {
		t.Fatalf("single-select defaulted a marked non-first option: %v/%v", p.Questions[1].Options[0].Selected, p.Questions[1].Options[1].Selected)
	}
	p.Page = 2
	view.Frame()
	if p.Questions[2].Options[0].Selected || !p.Questions[2].Options[1].Selected || !p.Questions[2].Options[2].Selected {
		t.Fatalf("multi-select did not default every marked option: %v/%v/%v", p.Questions[2].Options[0].Selected, p.Questions[2].Options[1].Selected, p.Questions[2].Options[2].Selected)
	}
	p.Questions[1].Skipped = true
	answers, ready := questionAnswers(p)
	if !ready || !reflect.DeepEqual(answers[0].Selected, []string{"首选（推荐）"}) || len(answers[1].Selected) != 0 || !reflect.DeepEqual(answers[2].Selected, []string{"后项（推荐）", "另一个（recommended）"}) {
		t.Fatalf("recommendation drafts did not flow to native answers: ready=%v answers=%#v", ready, answers)
	}
	writeQuestionParity64Image(t, "recommendations-multiselect.png", view)
}

// The official block answer autofocuses only when the request can be answered,
// has no countdown, is unlocked, and has not already been focused once.
func TestQuestionBlockFocusEligibilityParity64(t *testing.T) {
	cases := []struct {
		name string
		edit func(*desktop, *interaction)
		want bool
	}{
		{name: "connected", edit: func(a *desktop, _ *interaction) { a.client = &dsh.Client{} }, want: true},
		{name: "no-client", want: false},
		{name: "read-only", edit: func(a *desktop, _ *interaction) { a.client = &dsh.Client{}; a.readOnlySession = true }, want: false},
		{name: "timed-before-claim", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Timed = true }, want: false},
		{name: "timed-running", edit: func(a *desktop, p *interaction) {
			a.client = &dsh.Client{}
			p.Timed = true
			p.Deadline = time.Now().Add(time.Hour)
		}, want: false},
		{name: "timed-held", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Timed, p.Held = true, true }, want: false},
		{name: "timed-engaged", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Timed, p.Engaged = true, true }, want: false},
		{name: "timed-continued", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Timed, p.Continued = true, true }, want: true},
		{name: "submitting", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Submitting = true }, want: false},
		{name: "minimized", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Minimized = true }, want: false},
		{name: "hidden", edit: func(a *desktop, p *interaction) { a.client = &dsh.Client{}; p.Hidden = true }, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := questionParity64Interaction(t, `[{"id":"block","question":"请补充说明"}]`)
			a := &desktop{}
			if tc.edit != nil {
				tc.edit(a, p)
			}
			view := questionParity64Fixture(t, p, a)
			if got := view.Focused("补充回答"); got != tc.want {
				t.Fatalf("block field focus = %v, want %v; texts=%v", got, tc.want, view.Texts())
			}
			if got := a.questionAnswerAutoFocus(p); got != tc.want {
				t.Fatalf("focus eligibility = %v, want %v", got, tc.want)
			}
			if tc.name == "timed-continued" {
				writeQuestionParity64Image(t, "continued-block-first-focus.png", view)
			}
		})
	}
}

func TestQuestionBlockFocusClosedClientParity64(t *testing.T) {
	client, _ := questionDismissalParityBridge(t, "keyed")
	if err := client.Close(); err != nil {
		t.Fatalf("close fixture bridge: %v", err)
	}
	a := &desktop{client: client}
	p := questionParity64Interaction(t, `[{"id":"block","question":"关闭连接不可聚焦"}]`)
	if a.questionAnswerAutoFocus(p) {
		t.Fatal("closed DSH bridge remained autofocus eligible")
	}
	view := questionParity64Fixture(t, p, a)
	if view.Focused("补充回答") {
		t.Fatal("closed DSH bridge autofocus moved focus into the answer field")
	}
}

func TestQuestionBlockFocusIdentityAndReexpandParity64(t *testing.T) {
	p := questionParity64Interaction(t, `[
		{"id":"first","question":"第一道无选项问题"},
		{"id":"second","question":"第二道无选项问题"}
	]`)
	a := &desktop{client: &dsh.Client{}}
	view := questionParity64Fixture(t, p, a)
	if !view.Focused("补充回答") {
		t.Fatal("first optionless question did not autofocus its answer field")
	}
	view.TypeKey(0, ui.KeyA, "首题草稿")
	if p.Questions[0].Custom != "首题草稿" {
		t.Fatalf("first question text entered wrong field: %q", p.Questions[0].Custom)
	}
	view.Key(0, ui.KeyEnter)
	if p.Page != 1 || !view.HasText("第二道无选项问题") || !view.Focused("补充回答") {
		t.Fatalf("Enter did not focus the next question's own field: page=%d focused=%v texts=%v", p.Page, view.Focused("补充回答"), view.Texts())
	}
	view.TypeKey(0, ui.KeyB, "次题草稿")
	if p.Questions[0].Custom != "首题草稿" || p.Questions[1].Custom != "次题草稿" {
		t.Fatalf("question editors shared text state: first=%q second=%q", p.Questions[0].Custom, p.Questions[1].Custom)
	}
	if err := view.Click("上一题"); err != nil {
		t.Fatal(err)
	}
	if p.Page != 0 || view.Focused("补充回答") {
		t.Fatalf("return navigation stole focus from the pager: page=%d fieldFocused=%v", p.Page, view.Focused("补充回答"))
	}
	if err := view.Click("收起问题卡片"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("展开问题卡片"); err != nil {
		t.Fatal(err)
	}
	if p.Minimized || view.Focused("补充回答") {
		t.Fatalf("re-expanding a visited question stole focus: minimized=%v fieldFocused=%v", p.Minimized, view.Focused("补充回答"))
	}
	if p.Questions[0].Custom != "首题草稿" || p.Questions[1].Custom != "次题草稿" {
		t.Fatalf("navigation/re-expansion lost per-question drafts: %q / %q", p.Questions[0].Custom, p.Questions[1].Custom)
	}
	writeQuestionParity64Image(t, "question-identity-reexpanded.png", view)
}

func TestQuestionBlockFocusContinuedEligibilityParity64(t *testing.T) {
	p := questionParity64Interaction(t, `[{"id":"block","question":"迟到的回答仍可写入"}]`)
	p.Timed = true
	a := &desktop{client: &dsh.Client{}}
	view := questionParity64Fixture(t, p, a)
	if view.Focused("补充回答") {
		t.Fatal("timed question autofocused before the wait continued")
	}
	p.Continued = true
	view.Frame()
	if !view.Focused("补充回答") {
		t.Fatal("timed question did not autofocus when continuation made it answerable")
	}
	view.TypeKey(0, ui.KeyA, "继续后回答")
	if p.Questions[0].Custom != "继续后回答" {
		t.Fatalf("continued question did not accept text: %q", p.Questions[0].Custom)
	}
	writeQuestionParity64Image(t, "continued-question-typed.png", view)
}

func TestQuestionAnswerEnterShiftEnterIMEParity64(t *testing.T) {
	p := questionParity64Interaction(t, `[
		{"id":"first","question":"第一道问题"},
		{"id":"second","question":"最后一道问题"}
	]`)
	a := &desktop{client: &dsh.Client{}, sessionID: p.ID, pending: map[string]*interaction{p.ID: p}}
	var submitted [][]answerItem
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			a.questionFormCardView(c, p, func() {
				if answers, ready := questionAnswers(p); ready {
					submitted = append(submitted, answers)
					p.Submitting = true
				}
			})
		})
	}, 900, 680)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.Focused("补充回答") {
		t.Fatal("first answer field did not receive initial focus")
	}
	view.TypeKey(0, ui.KeyA, "第一行")
	view.Key(ui.Shift, ui.KeyEnter)
	view.TypeKey(0, ui.KeyB, "第二行")
	if p.Questions[0].Custom != "第一行\n第二行" || p.Page != 0 || len(submitted) != 0 {
		t.Fatalf("Shift+Enter did not preserve a multiline draft: page=%d draft=%q submissions=%v", p.Page, p.Questions[0].Custom, submitted)
	}
	view.Compose("输入中", 3)
	view.Key(0, ui.KeyEnter)
	if p.Page != 0 || len(submitted) != 0 {
		t.Fatalf("IME confirmation advanced the question: page=%d submissions=%v", p.Page, submitted)
	}
	view.Compose("", 0)
	view.Key(0, ui.KeyEnter)
	if p.Page != 1 || p.Questions[0].Custom != "第一行\n第二行" || !view.Focused("补充回答") {
		t.Fatalf("plain Enter did not advance to its own field: page=%d focus=%v draft=%q texts=%v", p.Page, view.Focused("补充回答"), p.Questions[0].Custom, view.Texts())
	}
	view.TypeKey(0, ui.KeyC, "最终回答")
	view.Key(0, ui.KeyEnter)
	want := [][]answerItem{{
		{ID: "first", Selected: []string{}, Custom: "第一行\n第二行"},
		{ID: "second", Selected: []string{}, Custom: "最终回答"},
	}}
	if !reflect.DeepEqual(submitted, want) || !p.Submitting {
		t.Fatalf("last-question Enter did not submit the completed draft batch: got=%#v want=%#v submitting=%v", submitted, want, p.Submitting)
	}
	view.Key(0, ui.KeyEnter)
	if !reflect.DeepEqual(submitted, want) {
		t.Fatalf("submitting field duplicated the answer batch: %#v", submitted)
	}
	writeQuestionParity64Image(t, "answer-enter-shift-ime.png", view)
}

func writeQuestionParity64Image(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_QUESTION_PARITY64_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("native question parity64 screenshot: %s", path)
}
