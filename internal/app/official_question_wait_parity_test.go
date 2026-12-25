package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func questionWaitParityView() (*desktop, *interaction, *ui.Tester) {
	a := &desktop{sessionID: "question-wait"}
	p := &interaction{ID: "timed-question", Timed: true, Questions: []questionForm{{
		ID: "scope", Header: "执行范围", Question: "你希望接下来怎么做？", MultiSelect: true,
		Options: []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
			Selected    bool   `json:"-"`
		}{{Label: "继续", Description: "保留当前的执行范围"}, {Label: "调整"}},
	}}}
	a.pending = map[string]*interaction{a.sessionID: p}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
			a.questionCardView(c, p)
			ui.Button(c, "卡外焦点")
		})
	}, 900, 620)
	view.SetLocale("zh-CN")
	p.Deadline = view.Now().Add(10 * time.Second)
	view.Frame()
	return a, p, view
}

func TestQuestionWaitParityEmptyFocusPreservesRemaining(t *testing.T) {
	a, p, view := questionWaitParityView()
	view.Advance(3 * time.Second)
	if err := view.Click("补充回答"); err != nil {
		t.Fatal(err)
	}
	if !p.Focused || p.Engaged || !p.Deadline.IsZero() || p.Remaining != 7*time.Second {
		t.Fatalf("empty focus did not pause seven remaining seconds: %+v", p)
	}
	view.Advance(20 * time.Second)
	a.questionCountdownExpiredAt(p, view.Now())
	if p.Continued {
		t.Fatal("focused empty answer accepted stale timeout")
	}
	saveInteractionParityImage(t, "question-focused-paused.png", view)
	if err := view.Click("卡外焦点"); err != nil {
		t.Fatal(err)
	}
	if p.Focused || p.Engaged || p.Deadline.Sub(view.Now()) != 7*time.Second {
		t.Fatalf("blur did not resume unspent duration: %+v", p)
	}
	view.Advance(6 * time.Second)
	a.questionCountdownExpiredAt(p, view.Now())
	if p.Continued {
		t.Fatal("wait expired before its resumed deadline")
	}
	view.Advance(time.Second)
	a.questionCountdownExpiredAt(p, view.Now())
	view.Frame()
	if !p.Continued || !view.HasText("已继续工作，仍可回答") {
		t.Fatalf("resumed wait did not continue at deadline: %+v texts=%v", p, view.Texts())
	}
}

func TestQuestionWaitParityWindowBlurAndRefocus(t *testing.T) {
	a, p, view := questionWaitParityView()
	view.Advance(2 * time.Second)
	if err := view.Click("补充回答"); err != nil {
		t.Fatal(err)
	}
	view.SetFocused(false)
	view.Frame()
	if p.Focused || p.Engaged || p.Deadline.Sub(view.Now()) != 8*time.Second {
		t.Fatalf("window blur did not release focus pause: %+v", p)
	}
	view.Advance(3 * time.Second)
	view.SetFocused(true)
	view.Frame()
	if !p.Focused || p.Engaged || p.Remaining != 5*time.Second || !p.Deadline.IsZero() {
		t.Fatalf("window refocus did not pause remaining five seconds: %+v", p)
	}
	view.Advance(time.Hour)
	a.questionCountdownExpiredAt(p, view.Now())
	if p.Continued {
		t.Fatal("refocused answer timed out")
	}
}

func TestQuestionWaitParitySelectionAndClearedEditStayEngaged(t *testing.T) {
	for _, action := range []string{"option", "cleared-edit"} {
		t.Run(action, func(t *testing.T) {
			a, p, view := questionWaitParityView()
			view.Advance(time.Second)
			if action == "option" {
				if err := view.Click("继续"); err != nil {
					t.Fatal(err)
				}
				if !p.Questions[0].Options[0].Selected {
					t.Fatal("native option click did not select answer")
				}
			} else {
				if err := view.Click("补充回答"); err != nil {
					t.Fatal(err)
				}
				view.TypeKey(0, ui.KeyA, "a")
				view.Key(ui.Cmd, ui.KeyA)
				view.Key(0, ui.KeyBackspace)
				if p.Questions[0].Custom != "" {
					t.Fatalf("native clear did not empty answer: %q", p.Questions[0].Custom)
				}
			}
			view.Frame()
			if !p.Engaged || p.Focused || !p.Deadline.IsZero() {
				t.Fatalf("answer change lost permanent engagement in its frame: %+v", p)
			}
			if err := view.Click("卡外焦点"); err != nil {
				t.Fatal(err)
			}
			view.SetFocused(false)
			view.SetFocused(true)
			view.Advance(time.Hour)
			a.questionCountdownExpiredAt(p, view.Now())
			view.Frame()
			if !p.Engaged || p.Continued || !view.HasText("会一直等你回答") {
				t.Fatalf("engaged answer resumed countdown after blur: %+v texts=%v", p, view.Texts())
			}
			saveInteractionParityImage(t, "question-"+action+"-engaged.png", view)
		})
	}
}

func TestQuestionWaitParityHoldAndExactZero(t *testing.T) {
	a, p, view := questionWaitParityView()
	if err := view.Click("慢慢回答"); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Hour)
	a.questionCountdownExpiredAt(p, view.Now())
	if !p.Held || p.Focused || p.Continued || !p.Deadline.IsZero() {
		t.Fatalf("explicit hold accepted a stale expiry: %+v", p)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	zero := &interaction{Timed: true, Deadline: now}
	setQuestionFocus(zero, true, now)
	a.questionCountdownExpiredAt(zero, now.Add(time.Hour))
	if zero.Continued {
		t.Fatal("zero-remaining focused answer timed out")
	}
	setQuestionFocus(zero, false, now.Add(time.Hour))
	a.questionCountdownExpiredAt(zero, now.Add(time.Hour))
	if !zero.Continued {
		t.Fatal("zero-remaining answer did not expire when focus left")
	}
	unattached := &interaction{Timed: true}
	setQuestionFocus(unattached, true, now)
	if questionWaitStatusAt(unattached, now) != "" {
		t.Fatal("focus invented a countdown before attachWait")
	}
	setQuestionFocus(unattached, false, now.Add(time.Hour))
	a.questionCountdownExpiredAt(unattached, now.Add(time.Hour))
	if unattached.Continued || !unattached.Deadline.IsZero() {
		t.Fatalf("blur invented a zero deadline before attachWait: %+v", unattached)
	}
	setQuestionFocus(unattached, true, now)
	unattached.Remaining, unattached.Deadline = 4*time.Second, now.Add(4*time.Second)
	pauseQuestionDeadline(unattached, now)
	setQuestionFocus(unattached, false, now.Add(time.Hour))
	if unattached.Deadline.Sub(now.Add(time.Hour)) != 4*time.Second {
		t.Fatalf("late attachWait did not preserve focused duration: %+v", unattached)
	}
}
