package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// questionAnswerAutoFocus follows QuestionComposer.tsx:669-679: a timed card
// still has a countdown while held/engaged, even when its deadline is paused.
func (a *desktop) questionAnswerAutoFocus(p *interaction) bool {
	if a.client == nil || a.readOnlySession || p.Submitting || p.Minimized || p.Hidden || p.Timed && !p.Continued {
		return false
	}
	select {
	case <-a.client.CarrierDone():
		return false
	default:
		return true
	}
}

func (a *desktop) questionAnswerField(c *ui.Context, pending *interaction, q *questionForm, page int, last, block bool, submit func()) {
	// Each question owns its editor, including selection, IME and undo state.
	// Reusing the previous question's position would also reuse keyboard focus.
	field := ui.TextArea(c.Key(q), &q.Custom).Label(officialText(c, "补充回答")).
		Placeholder("输入你的答案").FillWidth().MinHeight(52).MaxLines(6).FontSize(14).
		Border(0, ui.Transparent).Background(ui.Transparent).Disabled(pending.Submitting)
	if block {
		// The optionless AnswerField is framed without an option indicator
		// (QuestionComposer.module.css:565-580).
		field.MinHeight(64).Padding(8, 12).Radius(12).
			Border(0.5, officialBorderL3(c.Theme().Dark)).Background(surfaceSelector(c.Theme().Dark))
		if !q.answerFocused && a.questionAnswerAutoFocus(pending) {
			// Focus is one-shot per question rather than born-frame-only: a
			// timed request can become eligible after its continued event.
			field.Focus()
		}
		if field.Focused() {
			q.answerFocused = true
			field.Border(0.5, c.Theme().Accent)
		}
	}
	keyComposing := ui.Local(field, "question-custom-composing", func() bool { return false })
	field.ObserveInput(func(input ui.InputEvent) {
		if input.Kind == ui.InputKeyDown {
			*keyComposing = input.Composing
		}
	})
	// Both variants continue on Enter, soft-wrap and accept Shift+Enter/IME
	// without advancing (QuestionComposer.tsx:104-134,431-448).
	field.OnTextKey(func(key ui.TextKey) bool {
		if key.Key != ui.KeyEnter || key.Mods&ui.Shift != 0 || *keyComposing {
			return false
		}
		if pending.Submitting {
			return true
		}
		q.Custom = key.Text()
		if strings.TrimSpace(q.Custom) == "" && !questionOptionSelected(q) {
			pending.Notice = "请先完成这道问题。"
		} else {
			pending.Notice = ""
			if last {
				submit()
			} else {
				pending.Page = page + 1
			}
		}
		return true
	})
	if field.Changed() {
		engageQuestionWait(pending, c.Now())
		a.scheduleQuestionCountdown(pending)
		q.Skipped = false
		if !q.MultiSelect {
			for k := range q.Options {
				q.Options[k].Selected = false
			}
		}
		pending.Notice = ""
	}
}
