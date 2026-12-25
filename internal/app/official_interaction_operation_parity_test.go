package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func questionOperationParityView() (*desktop, *interaction, *ui.Tester, *[][]answerItem) {
	a := &desktop{sessionID: "question-operations"}
	p := &interaction{ID: "question-operations", Timed: true, Questions: []questionForm{
		{ID: "first", Header: "操作验收", Question: "接下来执行什么？"},
		{ID: "second", Header: "确认", Question: "还有什么补充？"},
	}}
	a.pending = map[string]*interaction{a.sessionID: p}
	var submissions [][]answerItem
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
			a.questionFormCardView(c, p, func() {
				if answers, ready := questionAnswers(p); ready {
					submissions = append(submissions, answers)
				}
			})
			ui.Button(c, "卡外焦点")
		})
	}, 900, 620)
	view.SetLocale("zh-CN")
	p.Deadline = view.Now().Add(10 * time.Second)
	view.Frame()
	return a, p, view, &submissions
}

func TestQuestionOperationParityCustomEnter(t *testing.T) {
	_, p, view, submissions := questionOperationParityView()
	if err := view.Click("补充回答"); err != nil {
		t.Fatal(err)
	}
	view.TypeKey(0, ui.KeyA, "先检查")
	view.Key(ui.Shift, ui.KeyEnter)
	view.TypeKey(0, ui.KeyB, "再构建")
	if p.Page != 0 || p.Questions[0].Custom != "先检查\n再构建" || len(*submissions) != 0 {
		t.Fatalf("Shift+Enter did not keep a multiline draft: page=%d draft=%q submissions=%v", p.Page, p.Questions[0].Custom, *submissions)
	}
	saveInteractionParityImage(t, "round34-interaction-custom-shift-enter.png", view)
	view.Key(0, ui.KeyEnter)
	if !view.HasText("2 / 2") || !view.HasText("还有什么补充？") || p.Questions[0].Custom != "先检查\n再构建" {
		t.Fatalf("plain Enter did not continue without a newline: texts=%v draft=%q", view.Texts(), p.Questions[0].Custom)
	}
	saveInteractionParityImage(t, "round34-interaction-custom-enter-next.png", view)
	if err := view.Click("补充回答"); err != nil {
		t.Fatal(err)
	}
	view.TypeKey(0, ui.KeyC, "保留截图")
	view.Key(0, ui.KeyEnter)
	if len(*submissions) != 1 || len((*submissions)[0]) != 2 || (*submissions)[0][1].Custom != "保留截图" {
		t.Fatalf("last-question Enter did not submit the actual draft batch: %v", *submissions)
	}
	p.Submitting = true
	view.Frame()
	view.Key(0, ui.KeyEnter)
	if len(*submissions) != 1 || p.Questions[1].Custom != "保留截图" {
		t.Fatalf("submitting Enter duplicated or changed the answer: %v custom=%q", *submissions, p.Questions[1].Custom)
	}
}

func TestQuestionOperationParityCustomIME(t *testing.T) {
	for _, mods := range []ui.Modifiers{0, ui.Ctrl} {
		name := "plain-enter"
		if mods != 0 {
			name = "ctrl-enter"
		}
		t.Run(name, func(t *testing.T) {
			_, p, view, submissions := questionOperationParityView()
			if err := view.Click("补充回答"); err != nil {
				t.Fatal(err)
			}
			view.TypeKey(0, ui.KeyA, "已有回答")
			view.Compose("输入中", 3)
			view.Key(mods, ui.KeyEnter)
			if p.Page != 0 || !view.HasText("1 / 2") || len(*submissions) != 0 {
				t.Fatalf("IME confirmation continued the question: page=%d texts=%v", p.Page, view.Texts())
			}
			view.Compose("", 0)
			view.Key(0, ui.KeyEnter)
			if !view.HasText("2 / 2") {
				t.Fatalf("Enter remained blocked after composition ended: %v", view.Texts())
			}
		})
	}
}

func TestQuestionOperationParityEmptyCustomEnter(t *testing.T) {
	_, p, view, submissions := questionOperationParityView()
	if err := view.Click("补充回答"); err != nil {
		t.Fatal(err)
	}
	view.TypeKey(0, ui.KeySpace, "   ")
	view.Key(0, ui.KeyEnter)
	if p.Page != 0 || len(*submissions) != 0 || p.Questions[0].Custom != "   " || !view.HasText("请先完成这道问题。") {
		t.Fatalf("empty Enter did not report an unanswered draft: page=%d draft=%q texts=%v", p.Page, p.Questions[0].Custom, view.Texts())
	}
}

func TestQuestionOperationParityTimedSkipEngages(t *testing.T) {
	a, p, view, submissions := questionOperationParityView()
	view.Advance(3 * time.Second)
	if err := view.Click("跳过"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("2 / 2") || !view.HasText("会一直等你回答") || !p.Questions[0].Skipped || len(*submissions) != 0 {
		t.Fatalf("nonfinal timed skip did not retain an engaged question: texts=%v skipped=%v", view.Texts(), p.Questions[0].Skipped)
	}
	if err := view.Click("卡外焦点"); err != nil {
		t.Fatal(err)
	}
	view.SetFocused(false)
	view.SetFocused(true)
	view.Advance(time.Hour)
	a.questionCountdownExpiredAt(p, view.Now())
	view.Frame()
	if !view.HasText("会一直等你回答") || p.Continued {
		t.Fatalf("skipped wait resumed after focus left: texts=%v continued=%v", view.Texts(), p.Continued)
	}
	saveInteractionParityImage(t, "round34-interaction-timed-skip-engaged.png", view)
}

func TestQuestionOperationParityPausedCopy(t *testing.T) {
	_, _, view, _ := questionOperationParityView()
	view.Advance(3 * time.Second)
	if err := view.Click("补充回答"); err != nil {
		t.Fatal(err)
	}
	view.Advance(20 * time.Second)
	if !view.HasText("已暂停 · 剩余 7 秒") || view.HasText("7 秒后继续工作") {
		t.Fatalf("focused wait did not identify its paused duration: %v", view.Texts())
	}
	saveInteractionParityImage(t, "round34-interaction-countdown-paused.png", view)
	if err := view.Click("卡外焦点"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("7 秒后继续工作") || view.HasText("已暂停") {
		t.Fatalf("unfocused wait did not restore running copy: %v", view.Texts())
	}
}

func TestApprovalOperationParityButtonEscape(t *testing.T) {
	for _, label := range []string{"拒绝", "允许一次"} {
		t.Run(label, func(t *testing.T) {
			a := &desktop{sessionID: "approval-operations"}
			p := &interaction{ID: "approval-operations", Text: "命令需要你的授权", Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}}}
			var decisions []string
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(24).Children(func() {
					a.approvalDecisionCardView(c, p, func(id string) { decisions = append(decisions, id) })
				})
			}, 900, 360)
			view.SetLocale("zh-CN")
			if err := view.Click(label); err != nil {
				t.Fatal(err)
			}
			if !view.Focused(label) {
				t.Fatalf("native click did not focus %q", label)
			}
			decisions = nil
			for _, mods := range []ui.Modifiers{ui.Ctrl, ui.Super, ui.Alt, ui.Shift} {
				view.Key(mods, ui.KeyEscape)
			}
			view.KeyRepeat(0, ui.KeyEscape)
			if len(decisions) != 0 {
				t.Fatalf("modified/repeated button Escape answered: %v", decisions)
			}
			view.Key(0, ui.KeyEscape)
			if len(decisions) != 1 || decisions[0] != "rejected" {
				t.Fatalf("focused button Escape did not reject exactly once: %v", decisions)
			}
			view.Key(0, ui.KeyEnter)
			want := "rejected"
			if label == "允许一次" {
				want = "allowed-once"
			}
			if len(decisions) != 2 || decisions[1] != want {
				t.Fatalf("focused button Enter lost its native choice: %v", decisions)
			}
			if label == "允许一次" {
				saveInteractionParityImage(t, "round34-interaction-approval-button-escape.png", view)
			}
			p.Submitting = true
			view.Frame()
			view.Key(0, ui.KeyEscape)
			if len(decisions) != 2 {
				t.Fatalf("submitting button Escape answered again: %v", decisions)
			}
		})
	}
}
