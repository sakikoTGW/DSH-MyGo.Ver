package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

const askedToolArgs = `{"questions":[{"id":"q1","question":"选哪个？","header":"选择","detail":"选一个继续","multi_select":false,"options":[{"label":"A"},{"label":"B"}]},{"id":"q2","question":"还要什么？","multi_select":true,"options":[{"label":"X"},{"label":"Y"}]}]}`
const askedToolResult = `{"answers":[{"id":"q1","selected":["B"]},{"id":"q2","selected":["X"],"custom":"再补一句"}]}`

// TestAskedQuestionsPairs proves the call's questions pair with the recorded
// answers by id, marking the picked options and carrying the typed answer.
func TestAskedQuestionsPairs(t *testing.T) {
	tool := &toolRecord{Args: json.RawMessage(askedToolArgs), Result: json.RawMessage(askedToolResult)}
	questions, ok := askedQuestions(tool)
	if !ok || len(questions) != 2 {
		t.Fatalf("askedQuestions = %+v, %v", questions, ok)
	}
	if questions[0].Options[1].Label != "B" || !questions[0].Options[1].Selected || questions[0].Options[0].Selected {
		t.Fatalf("first question options = %+v", questions[0].Options)
	}
	if len(questions[0].Answers) != 1 || questions[0].Answers[0] != "B" {
		t.Fatalf("first answers = %+v", questions[0].Answers)
	}
	if got := questions[1].Answers; len(got) != 2 || got[0] != "X" || got[1] != "再补一句" {
		t.Fatalf("second answers = %+v", got)
	}
}

// TestAskedQuestionsRejectsUnpaired keeps the generic card when the ids or the
// counts do not pair, rather than showing answers under the wrong question.
func TestAskedQuestionsRejectsUnpaired(t *testing.T) {
	for _, result := range []string{
		`{"answers":[{"id":"q9","selected":["A"]}]}`,
		`{"answers":[{"id":"q1","selected":["A"]}]}`,
		`{}`,
		`not json`,
	} {
		tool := &toolRecord{Args: json.RawMessage(askedToolArgs), Result: json.RawMessage(result)}
		if _, ok := askedQuestions(tool); ok {
			t.Errorf("result %q paired, want rejected", result)
		}
	}
}

// TestAskedQuestionDetailsRender proves the read-only transcript builds.
func TestAskedQuestionDetailsRender(t *testing.T) {
	a := &desktop{}
	tool := &toolRecord{Args: json.RawMessage(askedToolArgs), Result: json.RawMessage(askedToolResult)}
	drew := false
	img := ui.Render(func(c *ui.Context) {
		drew = a.askedQuestionDetails(c, tool)
	}, 520, 260, 1)
	if !drew || img == nil {
		t.Fatalf("askedQuestionDetails = %v, image nil = %v", drew, img == nil)
	}
}
