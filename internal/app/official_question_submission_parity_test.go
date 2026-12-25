package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func questionSubmissionParityView(t *testing.T, multi bool) (*interaction, *ui.Tester, *[][]answerItem) {
	t.Helper()
	pending := questionInteraction("question-submission-parity", json.RawMessage(`[
		{"id":"scope","header":"提交行为验收","question":"先执行哪一项？","options":[{"label":"选项甲"},{"label":"选项乙"}]},
		{"id":"notes","header":"补充说明","question":"还有什么补充？","options":[{"label":"保留记录"},{"label":"重新检查"}]}
	]`))
	pending.Questions[0].MultiSelect = multi
	a := &desktop{sessionID: pending.ID, pending: map[string]*interaction{pending.ID: pending}}
	var submissions [][]answerItem
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			a.questionFormCardView(c, pending, func() {
				if answers, ready := questionAnswers(pending); ready {
					submissions = append(submissions, answers)
					pending.Submitting = true
				}
			})
		})
	}, 900, 620)
	view.SetLocale("zh-CN")
	view.Frame()
	return pending, view, &submissions
}

func focusQuestionSubmissionOption(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	for step := 0; step < 20; step++ {
		// Tester.Focused also matches a focused ancestor, including the
		// answer scroll surface; require the option button itself here.
		if button, ok := view.AccessByRole(ui.RoleButton, label); ok && button.Focused {
			return
		}
		view.Key(0, ui.KeyTab)
	}
	t.Fatalf("Tab did not reach question option %q", label)
}

// QuestionComposer.tsx:573-586 prevents the option's default Enter click and
// submits the existing drafts, including from a question before the last one.
func TestQuestionSubmissionParityOptionEnter(t *testing.T) {
	for _, multi := range []bool{false, true} {
		name := "single"
		if multi {
			name = "multi"
		}
		t.Run(name, func(t *testing.T) {
			pending, view, submissions := questionSubmissionParityView(t, multi)
			pending.Questions[0].Options[0].Selected = true
			pending.Questions[1].Custom = "  保留后页草稿  "
			if multi {
				pending.Questions[0].Custom = "  保留补充说明  "
			}
			view.Frame()
			focusQuestionSubmissionOption(t, view, "选项乙")
			writeQuestionSubmissionParityImage(t, "option-enter-"+name+"-focused.png", view)
			view.Key(0, ui.KeyEnter)
			want := [][]answerItem{{
				{ID: "scope", Selected: []string{"选项甲"}},
				{ID: "notes", Selected: []string{}, Custom: "保留后页草稿"},
			}}
			if multi {
				want[0][0].Custom = "保留补充说明"
			}
			if !reflect.DeepEqual(*submissions, want) || pending.Page != 0 || !pending.Questions[0].Options[0].Selected || pending.Questions[0].Options[1].Selected {
				t.Fatalf("option Enter changed the selection/page instead of submitting existing drafts: submissions=%#v page=%d selected=%v/%v", *submissions, pending.Page, pending.Questions[0].Options[0].Selected, pending.Questions[0].Options[1].Selected)
			}
			view.Key(0, ui.KeyEnter)
			if !reflect.DeepEqual(*submissions, want) {
				t.Fatalf("submitting option Enter duplicated the draft batch: %#v", *submissions)
			}
			writeQuestionSubmissionParityImage(t, "option-enter-"+name+"-submitted.png", view)
		})
	}
}

func TestQuestionSubmissionParityOptionEnterIncomplete(t *testing.T) {
	pending, view, submissions := questionSubmissionParityView(t, false)
	pending.Questions[0].Options[0].Selected = true
	view.Frame()
	focusQuestionSubmissionOption(t, view, "选项乙")
	view.Key(0, ui.KeyEnter)
	if len(*submissions) != 0 || pending.Page != 1 || !view.HasText("请先完成这道问题。") || !pending.Questions[0].Options[0].Selected || pending.Questions[0].Options[1].Selected {
		t.Fatalf("option Enter did not validate existing drafts at the missing question: submissions=%#v page=%d texts=%v selected=%v/%v", *submissions, pending.Page, view.Texts(), pending.Questions[0].Options[0].Selected, pending.Questions[0].Options[1].Selected)
	}
	writeQuestionSubmissionParityImage(t, "option-enter-incomplete.png", view)
}

// QuestionComposer.tsx:369-372,712-715 distinguishes an answered draft from a
// skipped one and disables the primary action for blank custom text on any page.
func TestQuestionSubmissionParityPrimaryDisabled(t *testing.T) {
	cases := []struct {
		name       string
		page       int
		custom     string
		selected   bool
		skipped    bool
		submitting bool
		disabled   bool
	}{
		{name: "first-empty", disabled: true},
		{name: "first-whitespace", custom: "   \n  ", disabled: true},
		{name: "last-empty", page: 1, disabled: true},
		{name: "last-whitespace", page: 1, custom: "   \n  ", disabled: true},
		{name: "last-skipped", page: 1, skipped: true, disabled: true},
		{name: "first-custom", custom: "继续验证"},
		{name: "last-custom", page: 1, custom: "完成验证"},
		{name: "last-selected", page: 1, selected: true},
		{name: "last-selected-whitespace", page: 1, custom: "   ", selected: true},
		{name: "last-submitting", page: 1, custom: "发送中的回答", submitting: true, disabled: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pending, view, submissions := questionSubmissionParityView(t, false)
			pending.Page = tc.page
			pending.Questions[1-tc.page].Custom = "另一题已完成"
			view.Frame()
			if tc.custom != "" {
				if err := view.Click("补充回答"); err != nil {
					t.Fatal(err)
				}
				view.TypeKey(0, ui.KeyA, tc.custom)
			}
			pending.Questions[tc.page].Options[0].Selected = tc.selected
			pending.Questions[tc.page].Skipped = tc.skipped
			pending.Submitting = tc.submitting
			view.Frame()
			label := "下一题"
			if tc.page == 1 {
				label = "提交回答"
			}
			var button ui.AccessInfo
			ok := false
			// The pager and primary both say 下一题; the primary is the last
			// matching button in reading order, after the pager and Skip.
			for _, control := range view.AccessAll() {
				if control.Role == ui.RoleButton && control.Name == label {
					button, ok = control, true
				}
			}
			if !ok || button.Disabled != tc.disabled {
				t.Errorf("primary disabled state differs from an answered draft: found=%v disabled=%v want=%v", ok, button.Disabled, tc.disabled)
			}
			writeQuestionSubmissionParityImage(t, "primary-"+tc.name+".png", view)
			view.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			if tc.disabled {
				if len(*submissions) != 0 || pending.Page != tc.page || pending.Notice != "" {
					t.Fatalf("disabled primary accepted input: submissions=%#v page=%d notice=%q", *submissions, pending.Page, pending.Notice)
				}
			} else if tc.page == 0 {
				if pending.Page != 1 || len(*submissions) != 0 {
					t.Fatalf("answered primary did not continue: page=%d submissions=%#v", pending.Page, *submissions)
				}
			} else if len(*submissions) != 1 {
				t.Fatalf("answered final primary did not submit: %#v", *submissions)
			}
		})
	}
}

func writeQuestionSubmissionParityImage(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_QUESTION_SUBMISSION_PARITY_EVIDENCE")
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
	t.Logf("native question screenshot: %s", path)
}
