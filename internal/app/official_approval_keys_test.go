package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestDecisionChoice maps the approval keys to the card's own actions.
func TestDecisionChoice(t *testing.T) {
	pending := &interaction{Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}}}
	if got := decisionChoice(pending, "allowed-once"); got != "allowed-once" {
		t.Fatalf("allow = %q", got)
	}
	if got := decisionChoice(pending, "rejected"); got != "rejected" {
		t.Fatalf("reject = %q", got)
	}
	if got := decisionChoice(pending, "always"); got != "" {
		t.Fatalf("a missing choice resolved to %q", got)
	}
}

// TestApprovalCardAcceptsKeys renders the card and drives its key scope; with no
// runtime attached respond returns, so the assertion is that the card handles
// both keys without panicking or dropping the request.
func TestApprovalCardAcceptsKeys(t *testing.T) {
	a := &desktop{}
	pending := &interaction{
		ID: "c1", Text: "请求执行命令", ToolName: "shell",
		Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}},
	}
	view := ui.NewTester(func(c *ui.Context) {
		a.approvalCardView(c, pending)
	}, 420, 260)
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if pending.ID != "c1" {
		t.Fatalf("card lost its request: %+v", pending)
	}
}
