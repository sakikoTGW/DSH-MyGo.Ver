package app

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Official ui-conversation input/facade.ts:151-162,544-563 and
// editor/keymap.ts:251-260 define loaded human prompt recall. These tests enter
// through the existing production keyboard consumer; no proposed recall API is
// needed to compile the missing-behavior RED run.
type promptHistoryFixture57 struct {
	a    *desktop
	menu composerTriggerMenu
	keys composerGestureState
	view *ui.Tester
}

func promptHistoryMessage57(t *testing.T, seq int64, source string, blocks ...map[string]any) dsh.Message {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"type": "user/message", "seq": seq, "time": seq + 1, "surfaceOp": "append",
		"data": map[string]any{"id": fmt.Sprintf("prompt-%d", seq), "role": "user", "source": map[string]any{"kind": source}, "content": blocks},
	})
	if err != nil {
		t.Fatal(err)
	}
	return dsh.Message{ID: fmt.Sprint(seq), Role: "user", Raw: raw}
}

func promptHistoryText57(t *testing.T, seq int64, text string) dsh.Message {
	t.Helper()
	return promptHistoryMessage57(t, seq, "user", map[string]any{"type": "text", "text": text})
}

func newPromptHistoryFixture57(t *testing.T, messages ...dsh.Message) *promptHistoryFixture57 {
	t.Helper()
	previous := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previous) })
	f := &promptHistoryFixture57{
		a:    &desktop{project: workspace.Project{Path: t.TempDir(), SessionID: "recall-a"}, running: map[string]bool{}, sending: map[string]bool{}},
		menu: newComposerTriggerMenu(),
	}
	f.a.showSession(dsh.Session{ID: "recall-a", CWD: f.a.project.Path, Messages: messages})
	t.Cleanup(func() {
		if f.a.draftTimer != nil {
			f.a.draftTimer.Stop()
		}
	})
	return f
}

func (f *promptHistoryFixture57) step(t *testing.T, key ui.Key, wantHandled bool, want string) {
	t.Helper()
	handled := f.a.composerRichKey(&f.menu, &f.keys, key, 0)
	text := f.a.composerDraftText()
	if handled != wantHandled || text != want {
		t.Fatalf("history arrow %v: handled=%v draft=%q; want handled=%v draft=%q", key, handled, text, wantHandled, want)
	}
	if wantHandled {
		doc := f.a.composerDraftDocument()
		anchor, caret := doc.Selection()
		if anchor != doc.Text().Len() || caret != anchor {
			t.Fatalf("recalled draft caret=(%d,%d), want collapsed at %d", anchor, caret, doc.Text().Len())
		}
	}
}

func (f *promptHistoryFixture57) event(t *testing.T, message dsh.Message) {
	t.Helper()
	f.a.applyEvent(dsh.Event{Type: "user/message", SessionID: f.a.sessionID, Raw: message.Raw})
}

func TestPromptHistoryRoundTripParity57(t *testing.T) {
	f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "first"), promptHistoryText57(t, 20, "second\nsecond line"))
	f.step(t, ui.KeyDown, false, "")
	f.step(t, ui.KeyUp, true, "second\nsecond line")
	f.step(t, ui.KeyUp, true, "first")
	f.step(t, ui.KeyUp, false, "first")
	f.step(t, ui.KeyDown, true, "second\nsecond line")
	f.step(t, ui.KeyDown, true, "")
	f.step(t, ui.KeyDown, false, "")
}

func TestPromptHistoryLoadedOlderWindowParity57(t *testing.T) {
	messages := make([]dsh.Message, conversationInitialWindow+1)
	messages[0] = promptHistoryText57(t, 0, "older loaded page")
	for seq := 1; seq < len(messages)-1; seq++ {
		messages[seq] = dsh.Message{ID: fmt.Sprint(seq), Role: "assistant", Text: "assistant filler", Raw: json.RawMessage(fmt.Sprintf(
			`{"type":"assistant/message","seq":%d,"data":{"message":{"role":"assistant","content":[{"type":"text","text":"assistant filler"}]}}}`, seq))}
	}
	messages[len(messages)-1] = promptHistoryText57(t, int64(len(messages)-1), "newest loaded prompt")
	f := newPromptHistoryFixture57(t, messages...)
	f.step(t, ui.KeyUp, true, "newest loaded prompt")
	f.step(t, ui.KeyUp, false, "newest loaded prompt")
	if !f.a.loadOlderHistory() {
		t.Fatal("the older transcript window did not load")
	}
	f.step(t, ui.KeyUp, true, "older loaded page")
	f.step(t, ui.KeyUp, false, "older loaded page")
	f.step(t, ui.KeyDown, true, "newest loaded prompt")
}

func TestPromptHistoryNativeKeyboardParity57(t *testing.T) {
	f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "第一条已发送提示词"), promptHistoryText57(t, 20, "第二条已发送提示词\n第二行"))
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			ui.Spacer(c)
			f.a.composerCard(c)
		})
	}, 1000, 620)
	f.view.SetLocale("zh-CN")
	f.view.Frame()
	f.view.Type("未发送的草稿")
	f.view.Frame()
	f.view.Key(0, ui.KeyUp)
	f.view.Frame()
	if got := f.a.composerDraftText(); got != "未发送的草稿" {
		t.Fatalf("Up displaced typed text: %q", got)
	}
	f.view.Key(ui.Cmd, ui.KeyA)
	f.view.Key(0, ui.KeyBackspace)
	f.view.Frame()
	promptHistoryImage57(t, f.view, "native-empty")
	for _, step := range []struct {
		key  ui.Key
		mods ui.Modifiers
		name string
		text string
	}{
		{ui.KeyUp, 0, "native-up-newest", "第二条已发送提示词\n第二行"},
		{ui.KeyUp, 0, "native-up-oldest", "第一条已发送提示词"},
		{ui.KeyDown, 0, "native-down-newest", "第二条已发送提示词\n第二行"},
		{ui.KeyDown, 0, "native-down-empty", ""},
		{ui.KeyZ, ui.Cmd, "native-undo", "第二条已发送提示词\n第二行"},
	} {
		f.view.Key(step.mods, step.key)
		f.view.Frame()
		promptHistoryImage57(t, f.view, step.name)
		if got := f.a.composerDraftText(); got != step.text {
			t.Fatalf("%s draft=%q, want %q", step.name, got, step.text)
		}
	}
}

func TestPromptHistoryHumanTextAndRepeatsParity57(t *testing.T) {
	messages := []dsh.Message{
		promptHistoryText57(t, 1, "older"),
		promptHistoryText57(t, 2, "again"),
		promptHistoryMessage57(t, 3, "retry", map[string]any{"type": "text", "text": "injected retry"}),
		promptHistoryText57(t, 4, "again"),
		promptHistoryMessage57(t, 5, "user", map[string]any{"type": "image", "attachment": map[string]any{"attachmentId": "old-image", "name": "old.png"}}),
		promptHistoryText57(t, 6, " \n\t"),
		promptHistoryMessage57(t, 7, "schedule", map[string]any{"type": "text", "text": "scheduled instruction"}),
		promptHistoryMessage57(t, 8, "compact-checkpoint", map[string]any{"type": "text", "text": "compacted context"}),
		promptHistoryMessage57(t, 9, "user", map[string]any{"type": "text", "text": "see "}, map[string]any{"type": "reasoning", "text": "private reasoning"}, map[string]any{"type": "text", "text": "@src/a.ts"}),
		{ID: "10", Role: "assistant", Raw: json.RawMessage(`{"type":"assistant/message","seq":10,"time":11,"data":{"message":{"role":"assistant","source":{"kind":"user"},"content":[{"type":"text","text":"assistant text"}]}}}`)},
	}
	f := newPromptHistoryFixture57(t, messages...)
	f.a.addMessage("local-echo", "user", "not a durable prompt", "", "")
	f.step(t, ui.KeyUp, true, "see @src/a.ts")
	if refs := f.a.composerDraftReferences(); len(refs) != 0 {
		t.Fatalf("history rebuilt reference atoms instead of plain text: %+v", refs)
	}
	f.step(t, ui.KeyUp, true, "again")
	f.step(t, ui.KeyUp, true, "older")
	f.step(t, ui.KeyUp, false, "older")
}

func TestPromptHistoryDraftEditsParity57(t *testing.T) {
	for _, change := range []string{"typed-before", "typed-after", "same-text-new-revision", "app-replacement"} {
		t.Run(change, func(t *testing.T) {
			f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "first"), promptHistoryText57(t, 20, "second"))
			if change == "typed-before" {
				f.a.setComposerDraftText("typed draft")
				f.step(t, ui.KeyUp, false, "typed draft")
				f.a.setComposerDraftText("")
				f.step(t, ui.KeyUp, true, "second")
				return
			}
			f.step(t, ui.KeyUp, true, "second")
			want := "second"
			switch change {
			case "typed-after":
				f.a.insertComposerDraftText(" edited")
				want += " edited"
			case "same-text-new-revision":
				doc := f.a.composerDraftDocument()
				doc.SetText(doc.Text())
			case "app-replacement":
				f.a.restoreComposerDraft(workspace.DraftSnapshot{Text: "replacement"})
				want = "replacement"
			}
			f.step(t, ui.KeyUp, false, want)
			f.step(t, ui.KeyDown, false, want)
			f.a.setComposerDraftText("")
			f.step(t, ui.KeyUp, true, "second")
		})
	}
}

func TestPromptHistoryUndoParity57(t *testing.T) {
	f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "first"), promptHistoryText57(t, 20, "second"))
	f.a.setComposerDraftText("") // A restored empty document has no older undo step.
	f.step(t, ui.KeyUp, true, "second")
	f.step(t, ui.KeyUp, true, "first")
	doc := f.a.composerDraftDocument()
	if !doc.CanUndo() {
		t.Fatal("recall did not leave an undo target")
	}
	doc.Undo()
	f.a.syncComposerDraftFromDocument()
	f.step(t, ui.KeyDown, false, "second")
	doc.Undo()
	f.a.syncComposerDraftFromDocument()
	if f.a.draft != "" {
		t.Fatalf("second undo draft=%q, want the original empty draft", f.a.draft)
	}
	f.step(t, ui.KeyUp, true, "second")
}

func TestPromptHistoryLiveWindowParity57(t *testing.T) {
	for _, update := range []string{"newest-append", "repeat-append", "older-prepend", "window-replaced", "late-arrival"} {
		t.Run(update, func(t *testing.T) {
			f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "A"), promptHistoryText57(t, 20, "B"))
			if update == "late-arrival" {
				f.a.showSession(dsh.Session{ID: "recall-a", CWD: f.a.project.Path})
				f.step(t, ui.KeyUp, false, "")
				f.event(t, promptHistoryText57(t, 30, "arrived later"))
				f.step(t, ui.KeyUp, true, "arrived later")
				return
			}
			f.step(t, ui.KeyUp, true, "B")
			switch update {
			case "newest-append":
				f.event(t, promptHistoryText57(t, 30, "C"))
				f.step(t, ui.KeyUp, true, "A")
				f.step(t, ui.KeyDown, true, "B")
				f.step(t, ui.KeyDown, true, "C")
			case "repeat-append":
				f.event(t, promptHistoryText57(t, 30, "B"))
				f.step(t, ui.KeyUp, true, "A")
			case "older-prepend":
				f.event(t, promptHistoryText57(t, 0, "older page"))
				f.step(t, ui.KeyUp, true, "A")
				f.step(t, ui.KeyUp, true, "older page")
			case "window-replaced":
				f.a.showSession(dsh.Session{ID: "recall-a", CWD: f.a.project.Path})
				f.step(t, ui.KeyUp, false, "B")
				f.step(t, ui.KeyDown, false, "B")
			}
		})
	}
}

func TestPromptHistoryArrowGuardsParity57(t *testing.T) {
	for _, guard := range []string{"caret-inside", "range-selection", "shift", "alt", "ctrl", "cmd", "composition", "sending", "command-submission"} {
		t.Run(guard, func(t *testing.T) {
			f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "first"), promptHistoryText57(t, 20, "second\nlast line"))
			f.step(t, ui.KeyUp, true, "second\nlast line")
			doc := f.a.composerDraftDocument()
			mods := ui.Modifiers(0)
			switch guard {
			case "caret-inside":
				doc.SetSelection(1, 1)
			case "range-selection":
				doc.SetSelection(0, doc.Text().Len())
			case "shift":
				mods = ui.Shift
			case "alt":
				mods = ui.Alt
			case "ctrl":
				mods = ui.Ctrl
			case "cmd":
				mods = ui.Cmd
			case "composition":
				f.a.composerComposing = true
			case "sending":
				f.a.sending[f.a.sessionID] = true
			case "command-submission":
				f.menu.submission = &hostCommandSubmission{owner: composerDraftKey{f.a.project.Path, f.a.sessionID}, completed: make(chan hostCommandSettlement)}
			}
			before := f.a.composerDraftSnapshot()
			for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown} {
				if f.a.composerRichKey(&f.menu, &f.keys, key, mods) || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), before) {
					t.Fatalf("%s arrow %v displaced the guarded draft: %+v", guard, key, f.a.composerDraftSnapshot())
				}
			}
		})
	}
}

func TestPromptHistoryPreviousCommandOwnerParity57(t *testing.T) {
	for _, previous := range []string{"other-session", "same-id-other-workspace"} {
		t.Run(previous, func(t *testing.T) {
			f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "current prompt"))
			owner := composerDraftKey{f.a.project.Path, "previous-session"}
			if previous == "same-id-other-workspace" {
				owner = composerDraftKey{t.TempDir(), f.a.sessionID}
			}
			submission := &hostCommandSubmission{owner: owner, completed: make(chan hostCommandSettlement)}
			f.menu.submission = submission
			f.step(t, ui.KeyUp, true, "current prompt")
			f.step(t, ui.KeyDown, true, "")
			if f.menu.submission != submission {
				t.Fatal("recall dropped the previous command owner's settlement")
			}
		})
	}
}

func TestPromptHistoryMenuPrecedenceParity57(t *testing.T) {
	f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "sent"))
	f.menu.open = true
	f.menu.items = []triggerItem{{name: "one"}, {name: "two"}, {name: "three"}}
	f.menu.highlight = 1
	if !f.a.composerRichKey(&f.menu, &f.keys, ui.KeyUp, 0) || f.menu.highlight != 0 || f.a.draft != "" {
		t.Fatalf("open menu did not own Up: highlight=%d draft=%q", f.menu.highlight, f.a.draft)
	}
	if !f.a.composerRichKey(&f.menu, &f.keys, ui.KeyDown, 0) || f.menu.highlight != 1 || f.a.draft != "" {
		t.Fatalf("open menu did not own Down: highlight=%d draft=%q", f.menu.highlight, f.a.draft)
	}
	f.menu.dismiss()
	f.step(t, ui.KeyUp, true, "sent")
}

func TestPromptHistoryKeepsAttachmentsParity57(t *testing.T) {
	const text = "see @[Reference](dsh-session:InJlZmVyZW5jZSI)"
	f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, text))
	attachment := &composerAttachment{Name: "keep.pdf", ReceiptID: "kept-receipt", Size: 7, MediaType: "application/pdf"}
	f.a.composerFiles = map[string][]*composerAttachment{f.a.sessionID: {attachment}}
	f.step(t, ui.KeyUp, true, text)
	if refs := f.a.composerDraftReferences(); len(refs) != 0 || f.a.composerPromptText() != text {
		t.Fatalf("recall reconstructed references: refs=%+v prompt=%q", refs, f.a.composerPromptText())
	}
	f.step(t, ui.KeyDown, true, "")
	if files := f.a.composerAttachmentList(); len(files) != 1 || files[0] != attachment || files[0].ReceiptID != "kept-receipt" {
		t.Fatalf("recall changed pending attachments: %+v", files)
	}
}

func TestPromptHistorySessionIsolationParity57(t *testing.T) {
	for _, destination := range []string{"different-session", "same-id-other-workspace"} {
		t.Run(destination, func(t *testing.T) {
			f := newPromptHistoryFixture57(t, promptHistoryText57(t, 10, "A older"), promptHistoryText57(t, 20, "A newest"))
			f.step(t, ui.KeyUp, true, "A newest")
			id := "recall-b"
			if destination == "same-id-other-workspace" {
				f.a.project = workspace.Project{Path: t.TempDir(), SessionID: "recall-a"}
				id = "recall-a"
			}
			if !f.a.activateComposerSession(id, false) {
				t.Fatal(f.a.notice)
			}
			f.a.showSession(dsh.Session{ID: id, CWD: f.a.project.Path, Messages: []dsh.Message{promptHistoryText57(t, 10, "B older"), promptHistoryText57(t, 20, "B newest")}})
			f.step(t, ui.KeyDown, false, "")
			f.step(t, ui.KeyUp, true, "B newest")
			f.step(t, ui.KeyUp, true, "B older")
			f.step(t, ui.KeyUp, false, "B older")
		})
	}
}

func TestPromptHistoryRunningTurnAndEmptyWindowParity57(t *testing.T) {
	f := newPromptHistoryFixture57(t)
	f.step(t, ui.KeyUp, false, "")
	f.event(t, promptHistoryText57(t, 10, "running prompt"))
	f.a.running[f.a.sessionID] = true // A running turn still accepts composer edits.
	f.step(t, ui.KeyUp, true, "running prompt")
}

func promptHistoryImage57(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_RECALL57_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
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
}
