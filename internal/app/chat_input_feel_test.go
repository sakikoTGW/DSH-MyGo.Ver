package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestChatInputHistorySurvivesPathDecoration(t *testing.T) {
	const older, newer = "整理会议纪要", "请检查 @notes.md 的内容"
	f := newPromptHistoryFixture57(t, promptHistoryText57(t, 1, older), promptHistoryText57(t, 2, newer))
	f.a.focusInput = true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		f.a.composerCard(c)
	}, 760, 280)
	view.SetLocale("zh-CN")
	view.Frame()

	// Render between arrows so link decoration runs just as it does for a
	// recalled draft in the composer. Calling recallComposerPrompt alone
	// would skip that change to the document revision.
	step := func(key ui.Key, want string) {
		t.Helper()
		view.Key(0, key)
		view.Frame()
		if got := f.a.composerDraftText(); got != want {
			t.Fatalf("history key %v: got %q, want %q", key, got, want)
		}
	}
	step(ui.KeyUp, newer)
	if len(f.a.typedRefs) != 1 {
		t.Fatal("expected the recalled path to receive a link")
	}
	step(ui.KeyUp, older)
	step(ui.KeyDown, newer)
	step(ui.KeyDown, "")

	// An actual edit must still leave history browsing, even though the
	// existing link will be decorated again on that frame.
	step(ui.KeyUp, newer)
	const suffix = "，先给我提纲"
	view.Type(suffix)
	view.Frame()
	step(ui.KeyDown, newer+suffix)
}
