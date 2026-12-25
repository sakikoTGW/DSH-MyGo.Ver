package app

import (
	"encoding/json"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func TestChatActionsCopyClosingMessage(t *testing.T) {
	messages := readingReport(t)
	var original struct{ Time int64 }
	if err := json.Unmarshal(messages[8].Raw, &original); err != nil {
		t.Fatal(err)
	}
	messages[8].Raw = json.RawMessage(streamEventFrame(t, "assistant/message", 9, original.Time,
		`{"turn":1,"step":3,"message":{"id":"answer-uuid","role":"assistant","content":[{"type":"text","text":"**结论**"},{"type":"reasoning","text":"私有推理"},{"type":"text","text":"\n\n"},{"type":"text","text":"| 版本 | 状态 |\n| --- | --- |\n| 3 | 完成 |"}]}}`))
	a := readingDesktop(t, messages)
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "standard", "foldedReplies": "final"}}
	view := readingView(a, 960, 760)
	readingShot(t, view, "copy-source")
	var count int
	for _, b := range view.AccessAll() {
		if b.Role != ui.RoleButton || b.Name != "复制" || b.Bounds.X > 480 {
			continue
		}
		count++
		view.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	}
	if count != 1 {
		t.Fatalf("got %d assistant copy controls", count)
	}
	view.Frame()
	readingShot(t, view, "copy-complete")
	if got, want := view.Clipboard(), "**结论**\n\n| 版本 | 状态 |\n| --- | --- |\n| 3 | 完成 |"; got != want {
		t.Errorf("copied %q, want only all closing text blocks %q", got, want)
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "已复制"); !ok {
		t.Error("successful copy has no accessible acknowledgement")
	}
	if err := view.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if got := view.Clipboard(); got != "帮我核对导出记录，告诉我哪一项还没通过。" {
		t.Errorf("user copy = %q", got)
	}
}

func TestChatActionsUseDurableIdentity(t *testing.T) {
	old := nativeSlots
	t.Cleanup(func() { nativeSlots = old })
	var target any
	nativeSlots = fakeSlotSource{conversation: []nativeplugin.SlotContribution{{
		Plugin: "test", Name: "conversation.chat.assistant-actions",
		Render: func(c *ui.Context, props map[string]any) { target = props["messageId"] },
	}}}
	a := &desktop{}
	m := transcriptMessage{ID: "42:3", Role: "assistant", Kind: "text", MessageID: "answer-uuid"}
	v := ui.NewTester(func(c *ui.Context) { a.messageExtraActions(c, m) }, 480, 300)
	v.Frame()
	if target != m.MessageID {
		t.Errorf("plugin got %v for %v", target, m.MessageID)
	}
	target = nil
	m.MessageID = ""
	v.Frame()
	if target != nil {
		t.Errorf("anonymous partial rendered per-message actions with %v", target)
	}
}

func TestChatActionsHistoryBranch(t *testing.T) {
	a := readingDesktop(t, readingReport(t))
	a.client = &dsh.Client{}
	a.sessionMeta.apply(json.RawMessage(streamEventFrame(t, "turn/start", 11, 11000, `{"turn":2}`)))
	m := a.transcript.rows[len(a.transcript.rows)-1]
	v := ui.NewTester(func(c *ui.Context) { a.turnTailView(c, m, 1, true) }, 900, 500)
	v.SetLocale("zh-CN")
	v.Frame()
	if b, ok := v.AccessByRole(ui.RoleButton, "在新对话中分支"); !ok || b.Disabled {
		t.Fatalf("completed history cannot branch: %+v", v.AccessAll())
	}
}
