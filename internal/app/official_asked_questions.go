package app

import (
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// askedQuestion is one recorded ask_user_question entry: the call's question and
// the answer Host recorded for it.
type askedQuestion struct {
	Header   string
	Question string
	Detail   string
	Options  []askedOption
	Multi    bool
	Answers  []string
}

// askedOption is one choice of a recorded question, marked when it was picked.
type askedOption struct {
	Label    string
	Selected bool
}

// askedQuestions pairs an ask_user_question call with its recorded answers. ok is
// false when either side cannot be read or the ids do not pair, so the caller
// keeps the generic card rather than inventing a transcript
// (ask-question-row.tsx:41-91, :150-180).
func askedQuestions(tool *toolRecord) ([]askedQuestion, bool) {
	var args struct {
		Questions []struct {
			ID       string `json:"id"`
			Question string `json:"question"`
			Header   string `json:"header"`
			Detail   string `json:"detail"`
			Multi    bool   `json:"multi_select"`
			Options  []struct {
				Label string `json:"label"`
			} `json:"options"`
		} `json:"questions"`
	}
	if len(tool.Args) == 0 || json.Unmarshal(tool.Args, &args) != nil || len(args.Questions) == 0 {
		return nil, false
	}
	var result struct {
		Answers []struct {
			ID       string   `json:"id"`
			Selected []string `json:"selected"`
			Custom   string   `json:"custom"`
		} `json:"answers"`
	}
	if len(tool.Result) == 0 || json.Unmarshal(tool.Result, &result) != nil || len(result.Answers) != len(args.Questions) {
		return nil, false
	}
	byID := make(map[string]struct {
		selected []string
		custom   string
	}, len(result.Answers))
	for _, answer := range result.Answers {
		if _, duplicate := byID[answer.ID]; duplicate {
			return nil, false
		}
		byID[answer.ID] = struct {
			selected []string
			custom   string
		}{answer.Selected, answer.Custom}
	}
	questions := make([]askedQuestion, 0, len(args.Questions))
	for _, question := range args.Questions {
		answer, ok := byID[question.ID]
		if !ok {
			return nil, false
		}
		q := askedQuestion{
			Header: question.Header, Question: question.Question, Detail: question.Detail,
			Multi: question.Multi, Answers: append([]string(nil), answer.selected...),
		}
		if answer.custom != "" {
			q.Answers = append(q.Answers, answer.custom)
		}
		q.Options = make([]askedOption, 0, len(question.Options))
		for _, option := range question.Options {
			selected := false
			for _, picked := range answer.selected {
				if picked == option.Label {
					selected = true
					break
				}
			}
			q.Options = append(q.Options, askedOption{Label: option.Label, Selected: selected})
		}
		questions = append(questions, q)
	}
	return questions, true
}

// askedSummary is the collapsed row's copy for a settled question set
// (ask-question-row.tsx:150-180 'ask.answered').
func askedSummary(c *ui.Context, tool *toolRecord) string {
	questions, ok := askedQuestions(tool)
	if !ok {
		return ""
	}
	answered := 0
	for _, question := range questions {
		if len(question.Answers) > 0 {
			answered++
		}
	}
	return fmt.Sprintf("%s %d/%d", localizedText(c, "已回答", "Answered"), answered, len(questions))
}

// askedQuestionDetails is the read-only transcript of a settled question set:
// each question with its choices, the picked ones marked, and the typed answer
// (ask-question-row.tsx:186-353 renders the same pairing behind its panel).
func (a *desktop) askedQuestionDetails(c *ui.Context, tool *toolRecord) bool {
	questions, ok := askedQuestions(tool)
	if !ok {
		return false
	}
	dark := c.Theme().Dark
	card := ui.Column(c).FillWidth().Margin(4, 0, 4, 4).Clip().
		Border(0.5, officialBorderL1(dark)).Radius(toolCardRadius).
		Background(officialCodeBlockSurface(dark)).TextColor(labelSecondary)
	card.Children(func() {
		for i := range questions {
			question := &questions[i]
			if i > 0 {
				ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
			}
			ui.Column(c).FillWidth().Padding(12, 14).Gap(4).Children(func() {
				if question.Header != "" {
					appText(c, question.Header).FontSize(11).FixedLineHeight(16).
						TextColor(c.Theme().TextMuted).SingleLine()
				}
				appText(c, question.Question).FontSize(13).FixedLineHeight(20).FontWeight(500).
					TextColor(c.Theme().Text).FillWidth()
				if question.Detail != "" {
					appText(c, question.Detail).FontSize(12).FixedLineHeight(18).
						TextColor(c.Theme().TextMuted).MaxLines(4).FillWidth()
				}
				for _, option := range question.Options {
					ui.Row(c).FillWidth().Padding(6, 8, 6, 8).Gap(8).AlignItems(ui.Start).Children(func() {
						questionCheckbox(c, option.Selected, dark)
						color := c.Theme().TextMuted
						if option.Selected {
							color = c.Theme().Text
						}
						appText(c, option.Label).FontSize(13).FixedLineHeight(20).TextColor(color).
							Grow(1).MinWidth(0)
					})
				}
				if len(question.Answers) > 0 {
					answer := question.Answers[len(question.Answers)-1]
					ui.Row(c).FillWidth().Padding(6, 8, 6, 8).Gap(8).AlignItems(ui.Start).Children(func() {
						glyph(c, "check-outline-regular", 14).TextColor(c.Theme().Success)
						appText(c, answer).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Text).
							Grow(1).MinWidth(0)
					})
				} else {
					appText(c, officialText(c, "未回答")).FontSize(12).FixedLineHeight(18).
						TextColor(c.Theme().TextMuted).Padding(6, 8, 6, 8)
				}
			})
		}
	})
	return true
}
