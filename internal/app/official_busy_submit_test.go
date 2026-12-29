package app

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestComposerBusyParity(t *testing.T) {
	for _, tc := range []struct{ action, preferred, want string }{
		{"click", "queue", "queue"}, {"enter", "queue", "queue"}, {"ctrl", "queue", "steer"},
		{"click", "steer", "steer"}, {"enter", "steer", "steer"}, {"ctrl", "steer", "queue"},
		{"same-frame", "queue", "queue"}, {"same-frame", "steer", "steer"},
	} {
		t.Run(tc.action+"-"+tc.preferred, func(t *testing.T) {
			a := readingDesktop(t, nil)
			client, log := composerWireBridge(t)
			a.client, a.runtimes[a.project.Path].client = client, client
			updates := composerAsync65(t, a)
			a.running[a.sessionID] = true
			a.settings.drafts = map[string]map[string]any{"ui-conversation": {"busyEnter": tc.preferred}}
			a.focusInput = true
			view := readingView(a, 920, 660)
			view.Type("继续")
			if tc.action == "same-frame" {
				// The last edit and Enter may be delivered before another layout pass.
				a.composerDraftDocument().InsertText("检查")
			} else {
				view.Type("检查")
			}
			switch tc.action {
			case "click":
				label := "排队发送"
				if tc.preferred == "steer" {
					label = "插话发送"
				}
				if err := view.Click(label); err != nil {
					t.Fatal(err)
				}
			case "ctrl":
				view.Key(ui.Cmd, ui.KeyEnter)
			default:
				view.Key(0, ui.KeyEnter)
			}
			view.Frame()
			if !a.sending[a.sessionID] || len(a.transcript.echoes) != 1 {
				t.Fatalf("sending=%v echoes=%d draft=%q focus=%v", a.sending[a.sessionID], len(a.transcript.echoes), a.composerDraftText(), a.composerFocused)
			}
			if rows := a.queueDockRows(); len(rows) > 1 || (len(rows) == 1) != (tc.want == "queue") {
				t.Fatalf("unexpected queue %#v", rows)
			}
			// Hold the simulated Host acknowledgement. A key repeat must
			// not resubmit or leave a modified copy of the pending draft.
			if field, ok := view.AccessByRole(ui.RoleTextField, "消息"); !ok || !field.ReadOnly {
				t.Fatal("pending draft is editable")
			}
			view.Type("“")
			view.Key(0, ui.KeyEnter)
			var sent struct{ Mode, Prompt, PromptID, SessionID string }
			if err := json.Unmarshal(composerWireRequest(t, log, "send"), &sent); err != nil {
				t.Fatal(err)
			}
			if sent.Prompt != "继续检查" || sent.Mode != tc.want || sent.SessionID != a.sessionID || sent.PromptID == "" {
				t.Fatalf("request = %+v", sent)
			}
			timeout := time.After(5 * time.Second)
			for a.sending[a.sessionID] {
				select {
				case apply := <-updates:
					apply()
				case <-timeout:
					t.Fatal("no admission")
				}
			}
			view.Frame()
			if got := a.composerDraftText(); got != "" {
				t.Fatalf("draft remained %q", got)
			}
			data, err := os.ReadFile(log)
			if err != nil || bytes.Count(data, []byte(`"op":"send"`)) != 1 || len(a.transcript.echoes) != 1 {
				t.Fatal("expected one prompt and one echo", err)
			}
			view.Type("下一条")
			if got := a.composerDraftText(); got != "下一条" {
				t.Fatalf("editor did not resume after admission: %q", got)
			}
		})
	}
}

func TestComposerBusyEnterOwnership(t *testing.T) {
	a := readingDesktop(t, nil)
	a.running[a.sessionID] = true
	a.focusInput = true
	a.setComposerDraftText("上一个草稿")
	v := ui.NewTester(func(c *ui.Context) {
		c.SetKeyboardObserver(func(e ui.InputEvent, prevented bool) bool {
			if e.Kind == ui.InputKeyDown && e.Key == ui.KeyEnter && prevented {
				a.setComposerDraftText("新草稿")
			}
			return prevented
		})
		ui.Column(c).Fill().Children(func() { ui.Spacer(c); a.composerCard(c) })
	}, 840, 580)
	client, _ := composerWireBridge(t)
	a.client, a.runtimes[a.project.Path].client = client, client
	composerAsync65(t, a)
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if a.composerDraftText() != "新草稿" || a.sending[a.sessionID] || len(a.transcript.echoes) != 0 {
		t.Fatal("Enter submitted a replacement draft")
	}
}
