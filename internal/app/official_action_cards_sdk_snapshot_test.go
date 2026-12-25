package app

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The SDK lifecycle suite produces this capture after a real Host restart.
// This test verifies the native canvas against those captured wire values;
// its callback transport is controlled, so it is not an IPC end-to-end test.
func TestActionCardSDKSnapshotHeadless(t *testing.T) {
	path := os.Getenv("DSH_MYGO_CARDS_SDK_SNAPSHOT")
	if path == "" {
		t.Skip("set DSH_MYGO_CARDS_SDK_SNAPSHOT to the SDK lifecycle capture")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var capture struct {
		Version         string            `json:"version"`
		IdentityField   string            `json:"identityField"`
		Before          json.RawMessage   `json:"before"`
		After           json.RawMessage   `json:"after"`
		Replayed        json.RawMessage   `json:"replayed"`
		DurableReceipts []json.RawMessage `json:"durableReceipts"`
	}
	if err := json.Unmarshal(raw, &capture); err != nil {
		t.Fatal(err)
	}
	if capture.IdentityField != "cardId" || len(capture.DurableReceipts) != 1 {
		t.Fatal("capture must contain a message-card identity and one actual durable receipt")
	}
	var before struct {
		Proposals map[string]struct {
			CardID string `json:"cardId"`
			actionCardFields
		} `json:"proposals"`
	}
	if err := json.Unmarshal(capture.Before, &before); err != nil {
		t.Fatal(err)
	}
	if len(before.Proposals) != 1 {
		t.Fatal("capture must contain exactly one admitted proposal")
	}
	previous := actionCardDrafts
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = previous })
	for id, proposal := range before.Proposals {
		fields, err := json.Marshal(proposal.actionCardFields)
		if err != nil {
			t.Fatal(err)
		}
		newView := func(hostView json.RawMessage, replay bool) (*desktop, *ui.Tester) {
			a := actionCardTurn(t, "已整理好建议。\n\n```action-card\n"+string(fields)+"\n```")
			a.sessionID = "sdk-snapshot"
			a.transcript.rows[1].MessageID = id
			a.transcript.set(a.transcript.rows)
			closing := a.transcript.rows[1]
			if replay {
				a.transcript.applyDurable(capture.DurableReceipts[0])
			}
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				if service != "actionCards" || method != "view" {
					t.Fatalf("unexpected replay call: %s/%s", service, method)
				}
				done(hostView, nil)
			}
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(20).Children(func() { a.actionCardView(c, closing, 1) })
			}, 900, 360)
			view.SetLocale("zh-CN")
			return a, view
		}
		a, view := newView(capture.Before, false)
		current := capture.Before
		var actReply func(json.RawMessage, error)
		acts := 0
		a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
			if service == "actionCards" && method == "view" {
				done(current, nil)
				return
			}
			if service != "actionCards" || method != "act" || len(args) != 4 || args[1] != id || args[2] != "dismiss" {
				t.Fatalf("unexpected native dispatch: %s/%s %#v", service, method, args)
			}
			acts++
			actReply = done
		}
		view.Frame()
		view.Frame()
		button, shown := view.AccessByRole(ui.RoleButton, "暂不需要")
		if !shown || button.Disabled || !view.HasText(proposal.Title) {
			t.Fatalf("real admitted Host snapshot lost its native action: %v", view.Texts())
		}
		actionCardParityEvidence(t, view, "sdk-admitted")
		if err := view.Click("暂不需要"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		button, shown = view.AccessByRole(ui.RoleButton, "暂不需要")
		if acts != 1 || actReply == nil || !shown || !button.Disabled {
			t.Fatal("native pending state must keep one disabled action")
		}
		actionCardParityEvidence(t, view, "sdk-pending")
		var after struct {
			Decisions map[string]json.RawMessage `json:"decisions"`
		}
		if err := json.Unmarshal(capture.After, &after); err != nil {
			t.Fatal(err)
		}
		current = capture.After
		a.transcript.applyDurable(capture.DurableReceipts[0])
		actReply(json.RawMessage(`{"status":"settled","decision":`+string(after.Decisions[id])+`}`), nil)
		view.Frame()
		if !view.HasText("已忽略") || view.HasText("暂不需要") {
			t.Fatalf("native receipt state = %v", view.Texts())
		}
		actionCardParityEvidence(t, view, "sdk-dismissed")
		actionCardDrafts = map[string]*actionCardDraft{}
		_, restoredView := newView(capture.Replayed, true)
		restoredView.Frame()
		restoredView.Frame()
		if !restoredView.HasText("已忽略") || restoredView.HasText("暂不需要") {
			t.Fatalf("native replay state = %v", restoredView.Texts())
		}
		actionCardParityEvidence(t, restoredView, "sdk-replayed")
		t.Logf("native canvas verified captured %s Host values; controlled callback transport", capture.Version)
	}
}
