package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestInputDeliveryModeRespectsPreferenceAndSteeringCapability(t *testing.T) {
	for _, tc := range []struct {
		name, preferred, parent, parentMode string
		running, accelerated                bool
		want                                string
	}{
		{"idle plain", "steer", "", "", false, false, "queue"},
		{"idle accelerated", "queue", "", "", false, true, "queue"},
		{"root default", "", "", "", true, false, "queue"},
		{"root queue", "queue", "", "", true, false, "queue"},
		{"root queue accelerated", "queue", "", "", true, true, "steer"},
		{"root steer", "steer", "", "", true, false, "steer"},
		{"root steer accelerated", "steer", "", "", true, true, "queue"},
		{"unknown child", "steer", "parent", "", true, false, "queue"},
		{"unknown child accelerated", "queue", "parent", "unknown", true, true, "queue"},
		{"oneshot child", "steer", "parent", "oneshot", true, false, "queue"},
		{"oneshot child accelerated", "queue", "parent", "oneshot", true, true, "queue"},
		{"continuable child", "steer", "parent", "continuable", true, false, "steer"},
		{"continuable child accelerated", "queue", "parent", "continuable", true, true, "steer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{sessionID: "session", running: map[string]bool{"session": tc.running}}
			a.sessionMeta.ParentSession = tc.parent
			if tc.parentMode != "" {
				a.sessionMetas = map[string]*sessionMeta{tc.parent: {Subagents: []sessionSubagent{{ID: "session", Mode: tc.parentMode}}}}
			}
			a.settings.drafts = map[string]map[string]any{"ui-conversation": {"busyEnter": tc.preferred}}
			if got := a.inputDeliveryMode(tc.accelerated); got != tc.want {
				t.Fatalf("delivery mode = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestInputDeliveryModeUsesEffectiveValueThenDraft(t *testing.T) {
	a := &desktop{sessionID: "session", running: map[string]bool{"session": true}}
	a.settings.namespaces = []settingsNamespaceView{{NS: "ui-conversation", Value: json.RawMessage(`{"busyEnter":"steer"}`)}}
	if got := a.inputDeliveryMode(false); got != "steer" {
		t.Fatalf("effective busyEnter was ignored: %s", got)
	}
	a.settings.drafts = map[string]map[string]any{"ui-conversation": {"busyEnter": "queue"}}
	if got := a.inputDeliveryMode(false); got != "queue" {
		t.Fatalf("draft busyEnter did not override the effective value: %s", got)
	}
}

func TestComposerSubmitGestureEnterShiftAndAccelerated(t *testing.T) {
	draft := ""
	plain, accelerated := 0, 0
	view := ui.NewTester(func(c *ui.Context) {
		input := ui.TextAreaBase(c, &draft).Fill().Label("消息").AutoFocus()
		if submit, fast := composerSubmitGesture(input); submit {
			if fast {
				accelerated++
			} else {
				plain++
			}
		}
	}, 400, 160)
	view.Frame()
	view.Type("hello")
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if plain != 1 || accelerated != 0 || draft != "hello" {
		t.Fatalf("plain Enter: sends=%d accelerated=%d draft=%q", plain, accelerated, draft)
	}
	view.Key(ui.Shift, ui.KeyEnter)
	view.Frame()
	if plain != 1 || accelerated != 0 || draft != "hello\n" {
		t.Fatalf("Shift+Enter: sends=%d accelerated=%d draft=%q", plain, accelerated, draft)
	}
	view.Key(ui.Cmd, ui.KeyEnter)
	view.Frame()
	if plain != 1 || accelerated != 1 || draft != "hello\n" {
		t.Fatalf("Cmd+Enter: sends=%d accelerated=%d draft=%q", plain, accelerated, draft)
	}
}

func TestComposerSubmitGestureDoesNotSendDuringIMEComposition(t *testing.T) {
	draft := ""
	sends := 0
	composing := false
	view := ui.NewTester(func(c *ui.Context) {
		input := ui.TextAreaBase(c, &draft).Fill().Label("消息").AutoFocus()
		if submit, _ := composerSubmitGesture(input); submit {
			sends++
		}
		composing = input.Composing()
	}, 400, 160)
	view.Frame()
	view.Compose("你", 1)
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if sends != 0 || draft != "" || !composing {
		t.Fatalf("IME Enter sent or changed draft: sends=%d draft=%q composing=%v", sends, draft, composing)
	}
	view.Type("你")
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if sends != 1 || draft != "你" || composing {
		t.Fatalf("committed Enter did not send normally: sends=%d draft=%q composing=%v", sends, draft, composing)
	}
}

func newComposerTester(a *desktop, width, height int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, width, height)
}

func TestInputComposerMentionMenuKeyboardPicksRow(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &desktop{}
	a.project.Path = dir
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	if !view.HasText("alpha.txt") || !view.HasText("beta.txt") {
		t.Fatalf("typing @ did not open the candidate list: %v", view.Texts())
	}
	view.Key(0, ui.KeyDown)
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Frame()
	want := "@" + filepath.Join(dir, "beta.txt") + " "
	if a.draft != want || a.composerPromptText() != want {
		t.Fatalf("Down+Enter draft=%q prompt=%q; want %q", a.draft, a.composerPromptText(), want)
	}
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(dir, "beta.txt"), Title: "beta.txt"})
	view.Key(ui.Cmd, ui.KeyZ)
	view.Frame()
	if a.draft != "@" || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("one undo left draft=%q refs=%+v; want the original token", a.draft, a.composerDraftReferences())
	}
	// The pick left the editable token; undo re-enters it (controller.ts:140-157).
	if !view.HasText("alpha.txt") {
		t.Fatalf("undo did not re-arm the restored token's menu: %v", view.Texts())
	}

	// Escape closes the menu without editing the draft.
	escaped := &desktop{}
	escaped.project.Path = dir
	escaped.focusInput = true
	escapeView := newComposerTester(escaped, 900, 700)
	escapeView.Frame()
	escapeView.Type("@")
	escapeView.Frame()
	if !escapeView.HasText("alpha.txt") {
		t.Fatalf("the second composer did not open the menu: %v", escapeView.Texts())
	}
	escapeView.Key(0, ui.KeyEscape)
	escapeView.Frame()
	if escapeView.HasText("alpha.txt") {
		t.Fatalf("Escape did not dismiss the menu: %v", escapeView.Texts())
	}
	if escaped.draft != "@" {
		t.Fatalf("Escape changed the draft to %q", escaped.draft)
	}
}

func TestInputComposerMentionMenuPointerPickKeepsComposerFocus(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path = dir
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	row, ok := view.Find("alpha.txt")
	if !ok {
		t.Fatalf("the file row is missing: %v", view.Texts())
	}
	view.Press(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Release(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	want := "@" + filepath.Join(dir, "alpha.txt") + " "
	if a.draft != want {
		t.Fatalf("a pointer pick inserted %q; want %q", a.draft, want)
	}
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(dir, "alpha.txt"), Title: "alpha.txt"})
	// The row must not take the keyboard focus, or the next keystroke would be
	// lost to the menu instead of continuing the draft.
	view.Type("!")
	view.Frame()
	if a.draft != want+"!" {
		t.Fatalf("the composer lost focus after a row press: %q", a.draft)
	}
}

func TestInputComposerMentionQuotesSpacedName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a b.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path = dir
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@a")
	view.Frame()
	if !view.HasText("a b.txt") {
		t.Fatalf("the spaced file is missing: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	want := "@\"" + filepath.Join(dir, "a b.txt") + "\" "
	if a.draft != want || a.composerPromptText() != want {
		t.Fatalf("a spaced name draft=%q prompt=%q; want %q", a.draft, a.composerPromptText(), want)
	}
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(dir, "a b.txt"), Title: "a b.txt"})
}

func TestInputComposerMentionDirectoryTabDrillsIntoNextLevel(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"src/main.go", "src/deep/util.go"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &desktop{}
	a.project.Path = dir
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@src/")
	view.Frame()
	if !view.HasText("deep/") || !view.HasText("main.go") {
		t.Fatalf("the src listing is missing: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab)
	view.Frame()
	if a.draft != "@src/deep/" {
		t.Fatalf("picking the directory inserted %q; want @src/deep/ (open drill)", a.draft)
	}
	if !view.HasText("util.go") || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("the drilled directory must stay literal and list children: refs=%+v texts=%v", a.composerDraftReferences(), view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(dir, "src", "deep", "util.go"), Title: "util.go"})
	view.Key(ui.Cmd, ui.KeyZ)
	view.Frame()
	if a.draft != "@src/deep/" || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("one undo must restore the drilled token, got %q / %+v", a.draft, a.composerDraftReferences())
	}
}

func assertComposerMentionReference(t *testing.T, a *desktop, want composerReference) {
	t.Helper()
	refs := a.composerDraftReferences()
	if len(refs) != 1 || refs[0] != want {
		t.Fatalf("settled references=%+v; want %+v", refs, want)
	}
	atoms := 0
	for _, paragraph := range a.composerDraftDocument().Text().Paragraphs() {
		for _, run := range paragraph.Runs {
			if ref, ok := attachmentReference(run.Attributes.Attachment); ok {
				atoms++
				if run.Text != string(richtext.ObjectReplacement) || ref != want || run.Attributes.Attachment.Name != want.Title {
					t.Fatalf("settled atom text=%q ref=%+v label=%q; want %+v", run.Text, ref, run.Attributes.Attachment.Name, want)
				}
				if want.Kind == "file" && run.Attributes.Link != composerReferenceMention(want) {
					t.Fatalf("file chip link=%q; want its absolute mention", run.Attributes.Link)
				}
			}
		}
	}
	if atoms != 1 {
		t.Fatalf("settled draft has %d atoms; want one", atoms)
	}
}

func TestInputComposerMentionDirectoryEnterAndPointerSettleFolder(t *testing.T) {
	for _, name := range []string{"src", "my project"} {
		for _, pointer := range []bool{false, true} {
			mode := "Enter"
			if pointer {
				mode = "pointer"
			}
			t.Run(name+"/"+mode, func(t *testing.T) {
				dir := t.TempDir()
				folder := filepath.Join(dir, name)
				if err := os.Mkdir(folder, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(folder, "child.txt"), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
				a := &desktop{}
				a.project.Path, a.focusInput = dir, true
				view := newComposerTester(a, 900, 700)
				view.Frame()
				before := "查看 @" + name[:1]
				view.Type(before)
				view.Frame()
				if !view.HasText(name + "/") {
					t.Fatalf("folder row missing: %v", view.Texts())
				}
				if pointer {
					if err := view.Click(name + "/"); err != nil {
						t.Fatal(err)
					}
				} else {
					view.Key(0, ui.KeyEnter)
				}
				view.Frame()
				wantRef := composerReference{Kind: "folder", ID: folder, Title: name + "/"}
				assertComposerMentionReference(t, a, wantRef)
				mention := "@" + folder + "/"
				if name == "my project" {
					mention = "@\"" + folder + "/\""
				}
				want := "查看 " + mention + " "
				if a.draft != want || a.composerPromptText() != want || view.HasText("child.txt") {
					t.Fatalf("folder settle draft=%q prompt=%q texts=%v; want %q and a closed menu", a.draft, a.composerPromptText(), view.Texts(), want)
				}
				// The reference keeps the original target after both workspace and
				// process cwd move; neither its basename nor a relative path is identity.
				a.project.Path = t.TempDir()
				t.Chdir(a.project.Path)
				if got := a.composerPromptText(); got != want {
					t.Fatalf("cwd change retargeted folder to %q; want %q", got, want)
				}
				assertComposerMentionReference(t, a, wantRef)
				view.Key(ui.Cmd, ui.KeyZ)
				view.Frame()
				if a.draft != before || len(a.composerDraftReferences()) != 0 {
					t.Fatalf("one undo left folder draft=%q refs=%+v; want %q", a.draft, a.composerDraftReferences(), before)
				}
			})
		}
	}
}

func TestInputComposerMentionSpacedDirectoryTabKeepsOpenQuote(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "my project")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "child.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@my")
	view.Frame()
	view.Key(0, ui.KeyTab)
	view.Frame()
	if a.draft != "@\"my project/" || !view.HasText("child.txt") || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("Tab must retain an open quoted descent: draft=%q refs=%+v texts=%v", a.draft, a.composerDraftReferences(), view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(folder, "child.txt"), Title: "child.txt"})
}

func TestInputComposerMentionResolvesCurrentWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cwd.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	a := &desktop{focusInput: true}
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@cwd")
	view.Frame()
	if !view.HasText("cwd.txt") {
		t.Fatalf("cwd candidate missing without a project: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab) // A file settles on Tab, too.
	view.Frame()
	want := composerReference{Kind: "file", ID: filepath.Join(dir, "cwd.txt"), Title: "cwd.txt"}
	assertComposerMentionReference(t, a, want)
	prompt := a.composerPromptText()
	t.Chdir(t.TempDir())
	assertComposerMentionReference(t, a, want)
	if got := a.composerPromptText(); got != prompt {
		t.Fatalf("cwd change retargeted file: %q -> %q", prompt, got)
	}
}

func TestInputComposerMentionAfterReferenceKeepsEarlierAtomAndSuffix(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "alpha.txt", "beta.txt")
	a := &desktop{focusInput: true}
	a.project.Path = dir
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@al")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Frame()
	view.Type("查看 @be 后续")
	view.Frame()
	doc := a.composerDraftDocument()
	at := len([]rune(string(richtext.ObjectReplacement) + " 查看 @be"))
	doc.SetSelection(at, at)
	view.Frame()
	if !view.HasText("beta.txt") {
		t.Fatalf("a trigger after an atom did not find the second file: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	refs := a.composerDraftReferences()
	if len(refs) != 2 || refs[0].ID != paths[0] || refs[1].ID != paths[1] {
		t.Fatalf("second pick replaced the earlier atom or lost its own identity: %+v", refs)
	}
	want := "@" + paths[0] + " 查看 @" + paths[1] + "  后续"
	if got := a.composerPromptText(); got != want {
		t.Fatalf("second pick prompt=%q; want %q", got, want)
	}
	view.Key(ui.Cmd, ui.KeyZ)
	view.Frame()
	if got := a.composerPromptText(); got != "@"+paths[0]+" 查看 @be 后续" || len(a.composerDraftReferences()) != 1 {
		t.Fatalf("one undo must restore only the second token: prompt=%q refs=%+v", got, a.composerDraftReferences())
	}
}

func TestInputComposerSlashMenuRunsNativeCommand(t *testing.T) {
	a := &desktop{}
	a.draft = "/设置"
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	if !view.HasText("命令") || !view.HasText("设置") {
		t.Fatalf("the slash menu is missing: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if a.draft != "" {
		t.Fatalf("the slash token was not consumed: %q", a.draft)
	}
	if a.panel != "settings" {
		t.Fatalf("Enter did not run the native command: panel=%q", a.panel)
	}
}

// The composer card and its controls follow InputBar.module.css: the card
// fill is --dsw-specific-input-major, the draft keeps its 36px floor, and the
// row pads 4/8/8 around two 32px round controls.
func TestInputComposerCardMatchesOfficialInputBar(t *testing.T) {
	const cardWidth = float32(720)
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.composerCard(c) })
	}, int(cardWidth), 240)
	view.Frame()

	draft, ok := view.Find("消息")
	if !ok {
		t.Fatalf("the composer draft is missing: %v", view.Texts())
	}
	if draft.H != composerDraftMinHeight {
		t.Fatalf("draft height = %v; want the official %vpx floor", draft.H, composerDraftMinHeight)
	}
	if want := cardWidth - composerDraftLeftPad - composerDraftRightPad; draft.W != want {
		t.Fatalf("editor width = %v, want %v after both input insets", draft.W, want)
	}
	// Find reports the draft's box: EditorBase lays text at its own origin, so
	// the official .input insets (4px 8px 0 14px) are the draft's margin and its
	// box starts that far inside the card.
	cardX := draft.X - composerDraftLeftPad
	cardY := draft.Y - composerCardTopPad - composerDraftTopPad

	add, ok := view.Find("打开命令菜单")
	if !ok {
		t.Fatalf("the add control is missing: %v", view.Texts())
	}
	if add.W != composerControlSize || add.H != composerControlSize {
		t.Fatalf("add control = %vx%v; want %vx%v", add.W, add.H, composerControlSize, composerControlSize)
	}
	if add.X != cardX+composerRowSidePad {
		t.Fatalf("add control x = %v; want the row's %vpx inset from the card at %v", add.X, composerRowSidePad, cardX)
	}
	if want := draft.Y + draft.H + composerCardGap + composerRowTopPad; add.Y != want {
		t.Fatalf("add control y = %v; want %v (card gap %v + row top pad %v)", add.Y, want, composerCardGap, composerRowTopPad)
	}

	send, ok := view.Find("发送消息 · Ctrl+Enter")
	if !ok {
		t.Fatalf("the send control is missing: %v", view.Texts())
	}
	if send.W != composerControlSize || send.H != composerControlSize {
		t.Fatalf("send control = %vx%v; want %vx%v", send.W, send.H, composerControlSize, composerControlSize)
	}
	if send.Y != add.Y {
		t.Fatalf("send control y = %v; want it level with the add control at %v", send.Y, add.Y)
	}
	if want := cardX + cardWidth - composerRowSidePad; send.X+send.W != want {
		t.Fatalf("send control right edge = %v; want the row's %vpx inset from the card at %v", send.X+send.W, composerRowSidePad, cardX+cardWidth)
	}

	// The card's own 8px top pad paints --dsw-specific-input-major; the theme's
	// Surface is a different token, which the card must not read.
	pixel := view.Image().RGBAAt(int(cardX+320), int(cardY+composerCardTopPad/2))
	if pixel.R != 0x2c || pixel.G != 0x2c || pixel.B != 0x2e || pixel.A != 0xff {
		t.Fatalf("card fill = %v; want #2c2c2e (--dsw-specific-input-major dark)", pixel)
	}
	// The 32px add chip is a round selector fill: its left-middle point sits
	// inside the circle, clear of the 14px plus glyph.
	chip := view.Image().RGBAAt(int(add.X+2), int(add.Y+composerControlSize/2))
	if chip.R != 0x35 || chip.G != 0x36 || chip.B != 0x38 {
		t.Fatalf("add chip fill = %v; want #353638 (--dsw-specific-selector dark)", chip)
	}
}

// The send/stop fill is --dsw-alias-button-info-fill, which differs by palette:
// deepseek-500 in light and deepseek-400 in dark, swapped on hover. It is not
// the theme accent (design-platform.css:212-213,364-365).
func TestInputComposerSendTokensFollowOfficialTheme(t *testing.T) {
	if got := composerInputSurface(false); got != ui.Hex("#ffffff") {
		t.Fatalf("light composer fill = %v; want #ffffff (--dsw-specific-input-major)", got)
	}
	if got := composerInputSurface(true); got != ui.Hex("#2c2c2e") {
		t.Fatalf("dark composer fill = %v; want #2c2c2e (--dsw-specific-input-major)", got)
	}
	if got := composerSendFill(false); got != ui.Hex("#4176e6") {
		t.Fatalf("light send fill = %v; want #4176e6 (--dsw-alias-button-info-fill)", got)
	}
	if got := composerSendFill(true); got != ui.Hex("#7aaaff") {
		t.Fatalf("dark send fill = %v; want #7aaaff (--dsw-alias-button-info-fill)", got)
	}
	if got := composerSendHover(false); got != ui.Hex("#7aaaff") {
		t.Fatalf("light send hover = %v; want #7aaaff (--dsw-alias-button-info-hover)", got)
	}
	if got := composerSendHover(true); got != ui.Hex("#4176e6") {
		t.Fatalf("dark send hover = %v; want #4176e6 (--dsw-alias-button-info-hover)", got)
	}
	if composerSendInk != ui.Hex("#ffffff") {
		t.Fatalf("send ink = %v; want #ffffff (--dsw-alias-label-on-color)", composerSendInk)
	}
}

// The docked composer pads 0 16px 4px around the card, as InputBar's root does
// (InputBar.module.css:2-11, --dsh-composer-side-clearance 16 at
// ConversationRoot.module.css:519), and centers the card at the transcript
// width + 32px (ConversationRoot.module.css:518).
func TestInputComposerRootClearance(t *testing.T) {
	const rootWidth = float32(1448)
	a := &desktop{}
	var available, cardWidth, conversation, sidebar float32
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		sidebar = a.sidebarWidth(c)
		available = c.Root().Bounds().W - sidebar
		cardWidth = a.composerCardWidth(c)
		conversation = a.conversationWidth(c)
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(sidebar).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Spacer(c)
				a.composer(c)
			})
		})
	}, int(rootWidth), 800)
	view.Frame()
	draft, ok := view.Find("消息")
	if !ok {
		t.Fatalf("the composer draft is missing: %v", view.Texts())
	}
	cardX := draft.X - composerDraftLeftPad
	wantX := sidebar + (available-2*composerSideClearance-cardWidth)/2 + composerSideClearance
	if diff := cardX - wantX; diff > 0.6 || diff < -0.6 {
		t.Fatalf("card x = %v; want %v (centered in %v minus two %vpx clearances)", cardX, wantX, available, composerSideClearance)
	}
	if want := conversation + 2*composerSideClearance; cardWidth != min(want, available-2*composerSideClearance) {
		t.Fatalf("card width = %v; want the transcript column + 32px (%v)", cardWidth, want)
	}

	status, _ := a.statusText()
	footer, ok := view.Find(status)
	if !ok {
		t.Fatalf("the composer footer is missing: %v", view.Texts())
	}
	send, ok := view.Find("发送消息 · Ctrl+Enter")
	if !ok {
		t.Fatalf("the send control is missing: %v", view.Texts())
	}
	if gap := footer.Y - (send.Y + send.H + composerRowBottomPad); gap != composerRootBottomPad {
		t.Fatalf("composer-to-footer gap = %v; want the official %vpx", gap, composerRootBottomPad)
	}
}

// InputBar's placeholder is an inset single line in the docked bar and clamps
// at two lines in the hero (InputBar.module.css:235-269). A MyGo text area's
// own placeholder wraps, so the composer draws this one as an overlay.
func TestInputComposerPlaceholderStaysOneLine(t *testing.T) {
	const cardWidth = float32(300)
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{{ID: "1", Role: "assistant", Kind: "text", Text: "已有回复"}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.composerCard(c) })
	}, int(cardWidth), 240)
	view.Frame()
	placeholder, ok := view.Find("发消息或创建任务")
	if !ok {
		t.Fatalf("the composer placeholder is missing: %v", view.Texts())
	}
	if placeholder.H != fontsLineHeightForTest(14) {
		t.Fatalf("placeholder height = %v; want one 24px line", placeholder.H)
	}
	if maxWidth := cardWidth - composerDraftLeftPad - composerDraftRightPad; placeholder.W > maxWidth {
		t.Fatalf("placeholder width = %v; want it inside the draft's %vpx text column", placeholder.W, maxWidth)
	}
	// The overlay ignores input, so a click through it still focuses the draft.
	if err := view.Click("消息"); err != nil {
		t.Fatalf("click the draft through its placeholder: %v", err)
	}
	view.Frame()
	if !view.Focused("消息") {
		t.Fatalf("the draft did not take focus through the placeholder: %v", view.Texts())
	}
	view.Type("你好")
	view.Frame()
	if a.draft != "你好" {
		t.Fatalf("typing through the placeholder wrote %q", a.draft)
	}
	if view.HasText("发消息或创建任务") {
		t.Fatal("the placeholder stayed after the draft got text")
	}
	a.draft = ""
	view.Frame()
	if !view.HasText("发消息或创建任务") {
		t.Fatal("the placeholder did not come back when the draft emptied")
	}
}

// TestInputComposerPlaceholderHidesDuringComposition renders the whole shell so
// the keyboard capture tracks the editor's input-method composition: the
// placeholder must not paint under a preedit, and must return when it ends.
func TestInputComposerPlaceholderHidesDuringComposition(t *testing.T) {
	a := &desktop{
		project:   workspace.Project{Path: t.TempDir(), Name: "probe"},
		sessionID: "composer-ime",
	}
	view := ui.NewTester(a.view, 900, 640)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("消息"); err != nil {
		t.Fatalf("focus the composer: %v", err)
	}
	view.Frame()
	heroPlaceholder := "描述你想要构建的内容, / 调用指令, @ 文件或对话"
	if !view.HasText(heroPlaceholder) {
		t.Fatalf("the hero placeholder is missing before composing: %q", view.Texts())
	}
	view.Compose("ni", 2)
	view.Frame()
	if view.HasText(heroPlaceholder) {
		t.Fatalf("the placeholder painted under the IME composition: %q", view.Texts())
	}
	view.Compose("", 0)
	view.Frame()
	if !view.HasText(heroPlaceholder) {
		t.Fatalf("the placeholder did not return after the composition: %q", view.Texts())
	}
}

// fontsLineHeightForTest is the composer's line box for the default 14px
// content size (InputBar.module.css:77-78, 24px at the default).
func fontsLineHeightForTest(size float32) float32 { return size + 10 }

// The hero keeps InputBar's 52px two-line draft floor while the docked
// composer collapses to 36px (InputBar.module.css:186-202,255-259).
func TestInputHeroComposerKeepsTwoLineFloor(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.composerCardHero(c) })
	}, 640, 240)
	view.Frame()
	draft, ok := view.Find("消息")
	if !ok {
		t.Fatalf("the hero draft is missing: %v", view.Texts())
	}
	if draft.H != composerHeroDraftMin {
		t.Fatalf("hero draft height = %v; want the official %vpx floor", draft.H, composerHeroDraftMin)
	}
	// The hero placeholder clamps at two lines (InputBar.module.css:261-269).
	narrow := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.composerCardHero(c) })
	}, 300, 240)
	narrow.Frame()
	ph, ok := narrow.Find("描述你想要构建的内容, / 调用指令, @ 文件或对话")
	if !ok {
		t.Fatalf("the hero placeholder is missing: %v", narrow.Texts())
	}
	if ph.H != 2*fontsLineHeightForTest(14) {
		t.Fatalf("hero placeholder height = %v; want the official two-line clamp (%v)", ph.H, 2*fontsLineHeightForTest(14))
	}
}

// useHoverMarquee measures scrollWidth - clientWidth and travels at 30px/s,
// rounded to whole milliseconds, ignoring overflow of at most 8px
// (ui-primitives/src/Marquee.tsx:10-15,37-44).
func TestInputMarqueeTravelMatchesHoverHook(t *testing.T) {
	for _, tc := range []struct {
		name       string
		text, cell float32
		distance   float32
		duration   time.Duration
		moving     bool
	}{
		{"official 320 in 180", 320, 180, 140, 4667 * time.Millisecond, true},
		{"official held 300 in 200", 300, 200, 100, 3333 * time.Millisecond, true},
		{"fits exactly", 180, 180, 0, 0, false},
		{"exactly 8px overflow stays", 188, 180, 0, 0, false},
		{"9px overflow moves", 189, 180, 9, 300 * time.Millisecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			distance, duration, moving := marqueeTravel(tc.text, tc.cell)
			if distance != tc.distance || duration != tc.duration || moving != tc.moving {
				t.Fatalf("marqueeTravel(%v, %v) = %v, %v, %v; want %v, %v, %v",
					tc.text, tc.cell, distance, duration, moving, tc.distance, tc.duration, tc.moving)
			}
		})
	}
}

// While the owning row is hovered the clipped title travels left to its far
// edge; leaving returns it to the start in one step (Marquee.tsx:57-93,
// Marquee.module.css:26-34). The travelled position is a paint transform, so
// the assertion reads the rendered pixels of the clipping cell.
func TestInputMarqueeScrollsHoveredTitle(t *testing.T) {
	const cell = float32(120)
	style := marqueeTextStyle{Font: "Segoe UI", Size: 13, Weight: 400, Color: ui.Hex("#f9fafb")}
	render := func(title string) (*ui.Tester, func() uint64, func() (ui.Rect, bool)) {
		var cellRect ui.Rect
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Padding(10).Children(func() {
				row := ui.ButtonBase(c).Row().Height(24).Label("marquee-row")
				row.Children(func() {
					cellRect = hoverMarquee(c, title, cell, 24, row.Hovered(), style).Bounds()
				})
			})
		}, 400, 100)
		view.Frame()
		hash := func() uint64 {
			img := view.Image()
			box := img.Bounds()
			var sum uint64
			for y := max(int(cellRect.Y), 0); y < int(cellRect.Y+cellRect.H) && y < box.Max.Y; y++ {
				for x := max(int(cellRect.X), 0); x < int(cellRect.X+cellRect.W) && x < box.Max.X; x++ {
					pixel := img.RGBAAt(x, y)
					sum = sum*31 + uint64(pixel.R) + uint64(pixel.G)*7 + uint64(pixel.B)*13 + uint64(pixel.A)*17
				}
			}
			return sum
		}
		return view, hash, func() (ui.Rect, bool) { return view.Find("marquee-row") }
	}

	view, hash, rowRect := render(strings.Repeat("很长的会话标题", 8))
	start := hash()
	row, ok := rowRect()
	if !ok {
		t.Fatalf("the marquee row is missing: %v", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Advance(400 * time.Millisecond)
	moving := hash()
	if moving == start {
		t.Fatal("the hovered title did not travel")
	}
	view.Advance(5 * time.Second)
	if held := hash(); held == moving {
		t.Fatal("the title did not keep travelling toward its far edge")
	}
	view.Move(390, 90)
	view.Frame()
	if rested := hash(); rested != start {
		t.Fatal("the title did not snap back to its start after the pointer left")
	}

	// Text that fits its cell, or overflows it by at most 8px, stays put: the
	// official hook measures scrollWidth - clientWidth and ignores small tails.
	short, shortHash, shortRow := render("短标题")
	shortStart := shortHash()
	row, ok = shortRow()
	if !ok {
		t.Fatalf("the short marquee row is missing: %v", short.Texts())
	}
	short.Move(row.X+row.W/2, row.Y+row.H/2)
	short.Frame()
	short.Advance(400 * time.Millisecond)
	if got := shortHash(); got != shortStart {
		t.Fatal("a title that fits its cell travelled")
	}
}

// hostCommandFixture is the effective Host catalog a full profile serves: one
// name-sorted row per command with its first-party definition id
// (packages/interaction/commands/src/builtin.ts:4-11; commands/src/index.ts:
// 309-320). model is not a first-party built-in: it keeps the catalog
// description and owns no client face (ui-commands/src/client/presentation.ts:
// 19-48).
func hostCommandFixture() []dsh.CommandDescriptor {
	return []dsh.CommandDescriptor{
		{Name: "compact", DefinitionID: "@deepseek-ai/dsh-command-compact", Description: "Compact older conversation history"},
		{Name: "export", DefinitionID: "@deepseek-ai/dsh-session-log-export", Description: "Download this Session log as a ZIP archive"},
		{Name: "feedback", DefinitionID: "@deepseek-ai/dsh-command-feedback", Description: "Record feedback about this session", Input: &dsh.CommandInput{Hint: "<text>"}},
		{Name: "goal", DefinitionID: "@deepseek-ai/dsh-command-goal", Description: "Set or view the goal for a long-running task", Input: &dsh.CommandInput{Hint: "[<objective>|clear]"}},
		{Name: "model", Description: "Choose the model that answers"},
		{Name: "permission", DefinitionID: "@deepseek-ai/dsh-permission-presets", Description: "Switch the permission preset", Input: &dsh.CommandInput{Hint: "<preset>"}},
		{Name: "plan", DefinitionID: "@deepseek-ai/dsh-plan-mode", Description: "Enter or leave plan mode", Input: &dsh.CommandInput{Hint: "[off|message]"}},
		{Name: "review", Description: "Review the workspace changes"},
	}
}

func triggerItemNames(items []triggerItem) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.name)
	}
	return names
}

func triggerCommandNames(items []triggerItem) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.command)
	}
	return names
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// The `/` menu's Host rows follow presentation.ts:66-86: Add (File, Goal, Plan,
// Feedback) then Commands (Compact, Permission, Model, Export), each in usage
// order with its localized face and command-name alias, and catalog rows the
// official order does not name close the Commands section.
func TestTriggerSlashMenuHostSectionsFollowOfficialOrder(t *testing.T) {
	items := hostSlashCandidates(hostCommandFixture(), "", true, false, "")
	if got, want := triggerCommandNames(items), []string{"goal", "plan", "feedback", "compact", "permission", "model", "export", "review"}; !equalStrings(got, want) {
		t.Fatalf("Host command order = %v; want the official Add then Commands order %v", got, want)
	}
	for index, item := range items {
		wantSection := sectionCommands
		if index < 3 {
			wantSection = sectionAdd
		}
		if item.section != wantSection {
			t.Fatalf("row %q section = %v; want %v", item.command, item.section, wantSection)
		}
	}
	face := items[0]
	if face.name != "目标" || face.alias != "goal" || face.icon != "goal-outline-regular" ||
		face.description != "设置或查看长期任务目标" {
		t.Fatalf("goal row face = %+v; want the ui-commands localized face", face)
	}
	if !face.argued || face.claim != "/目标 " {
		t.Fatalf("goal row claim = %q, argued=%v; want the localized claim token", face.claim, face.argued)
	}
	compact := items[3]
	if compact.name != "压缩" || compact.icon != "compact-outline-regular" || compact.argued || compact.claim != "" {
		t.Fatalf("compact row = %+v; want a bare command with its own glyph", compact)
	}
	model := items[5]
	if model.name != "model" || model.alias != "" || model.icon != "" || model.description != "Choose the model that answers" {
		t.Fatalf("model row = %+v; want the catalog description and no client face", model)
	}
	if items[7].name != "review" || items[7].description != "Review the workspace changes" {
		t.Fatalf("unlisted row = %+v; want the catalog description", items[7])
	}
	if got := triggerItemNames(hostSlashCandidates(hostCommandFixture(), "", false, false, "")); len(got) != 4 {
		t.Fatalf("inline rows = %v; want only the bare commands outside a leading token", got)
	}
}

// A typed query ranks by name and localized label with the client search rule
// and drops the headings; descriptions never match (service.ts:226-252).
func TestTriggerSlashMenuQueryMatchesNameAndLabelOnly(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		want        string
	}{
		{"name prefix", "comp", "compact"},
		{"word-start fuzzy", "cpt", "compact"},
		{"localized label", "压缩", "compact"},
		{"fullwidth name", "ＣＯＭＰＡＣＴ", "compact"},
		{"catalog name", "review", "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := hostSlashCandidates(hostCommandFixture(), tc.query, true, false, "")
			if len(items) == 0 || items[0].command != tc.want {
				t.Fatalf("query %q -> %v; want %s first", tc.query, triggerCommandNames(items), tc.want)
			}
			if items[0].section != sectionNone {
				t.Fatalf("query %q kept section %v; the official typed menu has no headings", tc.query, items[0].section)
			}
		})
	}
	if items := hostSlashCandidates(hostCommandFixture(), "Choose", true, false, ""); len(items) != 0 {
		t.Fatalf("a description-only query matched %v; descriptions stay unmatched", triggerCommandNames(items))
	}
}

// Enter resolves the localized claim spellings the menu inserts, executes
// argued commands tolerantly, and leaves a bare command with arguments to the
// normal send path (service.ts:321-368; commands/src/builtin.ts:32-49).
func TestTriggerHostCommandLineResolvesClaimsAndBareRules(t *testing.T) {
	for _, tc := range []struct {
		name, draft, wantLine, wantName string
		ok                              bool
	}{
		{"canonical argued", "/goal ship it", "/goal ship it", "goal", true},
		{"localized claim", "/目标 ", "/goal", "goal", true},
		{"bare no-input", "/compact", "/compact", "compact", true},
		{"no-input keeps arguments for send", "/compact now", "", "", false},
		{"unknown name", "/not-a-command", "", "", false},
		{"not a command", "hello /compact", "", "", false},
		{"unresolved definition alias", "/计划", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := hostCommandFixture()
			if tc.name == "unresolved definition alias" {
				commands = nil
			}
			line, name, ok := hostCommandLine(tc.draft, commands)
			if line != tc.wantLine || name != tc.wantName || ok != tc.ok {
				t.Fatalf("hostCommandLine(%q) = %q, %q, %v; want %q, %q, %v", tc.draft, line, name, ok, tc.wantLine, tc.wantName, tc.ok)
			}
		})
	}
}

type fakeHostCommandClient struct {
	executedSession, executedLine string
	executedAttachments           []dsh.AttachmentRef
	execution                     *dsh.CommandExecution
	err                           error
}

func (f *fakeHostCommandClient) ListCommands(context.Context, string) ([]dsh.CommandDescriptor, error) {
	return hostCommandFixture(), nil
}

func (f *fakeHostCommandClient) ExecuteCommand(_ context.Context, sessionID, line string, attachments []dsh.AttachmentRef) (*dsh.CommandExecution, error) {
	f.executedSession, f.executedLine, f.executedAttachments = sessionID, line, attachments
	return f.execution, f.err
}

// TestTriggerHostCommandCarriesComposerAttachments proves the composer's staged
// receipts travel with the command line, as the official client sends them
// (commands/index.ts:360-403).
func TestTriggerHostCommandCarriesComposerAttachments(t *testing.T) {
	client := &fakeHostCommandClient{execution: &dsh.CommandExecution{
		CommandID: "cmd-1", Result: dsh.CommandResult{Kind: "success"},
	}}
	attachments := []dsh.AttachmentRef{{Type: "file", ReceiptID: "receipt-1"}}
	if _, err := runHostCommandRequest(context.Background(), client, "session-1", "/goal 做点什么", attachments); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(client.executedAttachments) != 1 || client.executedAttachments[0].ReceiptID != "receipt-1" {
		t.Fatalf("attachments = %+v, want the staged receipt", client.executedAttachments)
	}
}

// The menu's execution path sends the completed line through commands/execute.
// Admitted results render in durable flow; only attached handler errors and
// admission failures reach the composer notice.
func TestTriggerHostCommandExecuteCallsHost(t *testing.T) {
	client := &fakeHostCommandClient{execution: &dsh.CommandExecution{
		CommandID: "cmd-1", Result: dsh.CommandResult{Kind: "success"},
	}}
	execution, err := runHostCommandRequest(context.Background(), client, "session-1", "/compact", nil)
	if err != nil || execution == nil || execution.CommandID != "cmd-1" {
		t.Fatalf("commands/execute call = %+v, %v", execution, err)
	}
	if client.executedSession != "session-1" || client.executedLine != "/compact" {
		t.Fatalf("commands/execute addressed %q with %q; want the session and the complete line", client.executedSession, client.executedLine)
	}

	successText := &dsh.CommandExecution{Result: dsh.CommandResult{Kind: "success", Text: "command output"}}
	handlerError := &dsh.CommandExecution{Result: dsh.CommandResult{Kind: "error", Text: "unknown preset \"x\""}}
	emptyError := &dsh.CommandExecution{Result: dsh.CommandResult{Kind: "error"}}
	missing := &dsh.RequestError{Code: "native/method-not-allowed", Message: "not allowed"}
	for _, tc := range []struct {
		name       string
		execution  *dsh.CommandExecution
		err        error
		english    bool
		attached   bool
		wantNotice string
		wantClear  bool
	}{
		{"success", execution, nil, false, false, "", true},
		{"attached-success", execution, nil, false, true, "", true},
		{"success-text", successText, nil, false, false, "", true},
		{"attached-success-text", successText, nil, false, true, "", true},
		{"handler-error", handlerError, nil, false, false, "", true},
		{"attached-handler-error", handlerError, nil, false, true, "unknown preset \"x\"", false},
		{"handler-error-no-text", emptyError, nil, false, false, "", true},
		{"attached-handler-error-no-text", emptyError, nil, false, true, "/compact 执行失败", false},
		{"english-handler-error-no-text", emptyError, nil, true, false, "", true},
		{"english-attached-handler-error-no-text", emptyError, nil, true, true, "/compact failed", false},
		{"admission-miss", nil, nil, false, false, "未知命令：/compact", false},
		{"attached-admission-miss", nil, nil, false, true, "未知命令：/compact", false},
		{"refused-call", nil, missing, false, false, "原生 Host 适配器未开放 commands/execute", false},
		{"attached-refused-call", nil, missing, false, true, "原生 Host 适配器未开放 commands/execute", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notice, clear := hostCommandOutcome(tc.execution, tc.err, "compact", tc.english, tc.attached)
			if notice != tc.wantNotice || clear != tc.wantClear {
				t.Fatalf("outcome = %q, clear=%v; want %q, clear=%v", notice, clear, tc.wantNotice, tc.wantClear)
			}
		})
	}
}

// A failed catalog read is an explicit disabled row, never an empty Host
// section, and it can never be highlighted or picked.
func TestTriggerHostCommandFailureIsExplicit(t *testing.T) {
	items := hostSlashCandidates(nil, "", true, false, "原生 Host 适配器未开放 commands/list")
	if len(items) != 1 || !items[0].disabled || items[0].status != statusHostCommandsFailed {
		t.Fatalf("failed catalog rows = %+v; want one disabled status row", items)
	}
	if !strings.Contains(items[0].description, "commands/list") {
		t.Fatalf("status row detail = %q; want the adapter failure named", items[0].description)
	}
	menu := composerTriggerMenu{open: true, items: items}
	if menu.pickHighlighted() {
		t.Fatal("a status row was pickable")
	}
	if _, ok := menu.nextHighlight(1); ok {
		t.Fatal("a status row took the highlight")
	}
}

// The `@` Session source excludes the current Session, labels an untitled one
// by its opaque id, dates rows like ui-reference, and matches titles fuzzily
// and ids as substrings with the client search rule.
func TestTriggerSessionCandidatesFilterAndMention(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.Local)
	sessions := []dsh.Session{
		{ID: "s1", Title: "重构输入菜单", UpdatedAt: now.Add(-2 * time.Hour).UnixMilli()},
		{ID: "s2", Title: "Fix Casing", UpdatedAt: now.Add(-3 * 24 * time.Hour).UnixMilli()},
		{ID: "s3", Title: "  ", UpdatedAt: 0},
		{ID: "cur", Title: "当前会话", UpdatedAt: now.UnixMilli()},
	}
	all := sessionCandidateItems(sessions, "cur", "", "", now, false)
	if got, want := triggerItemNames(all), []string{"重构输入菜单", "Fix Casing", "s3"}; !equalStrings(got, want) {
		t.Fatalf("session rows = %v; want %v (self excluded, untitled labelled by id)", got, want)
	}
	if all[0].section != sectionSessions || all[0].icon != "queue-outline-regular" ||
		all[0].mention != "@重构输入菜单 " {
		t.Fatalf("session row = %+v; want the Sessions section, session glyph, and plain mention", all[0])
	}
	if all[0].description != "2小时" || all[1].description != "3天" || all[2].description != "" {
		t.Fatalf("session ages = %q, %q, %q; want the ui-reference buckets", all[0].description, all[1].description, all[2].description)
	}
	if english := sessionCandidateItems(sessions, "cur", "", "", now, true); english[0].description != "2h" {
		t.Fatalf("english age = %q; want 2h", english[0].description)
	}
	for _, tc := range []struct {
		name, query string
		want        []string
	}{
		{"title substring", "输入", []string{"重构输入菜单"}},
		{"word-start fuzzy", "fc", []string{"Fix Casing"}},
		{"fullwidth title", "ｃａｓｉｎｇ", []string{"Fix Casing"}},
		{"opaque id substring", "s2", []string{"Fix Casing"}},
		{"no match", "不存在", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sessionCandidateItems(sessions, "cur", "", tc.query, now, false)
			if !equalStrings(triggerItemNames(got), tc.want) {
				t.Fatalf("query %q -> %v; want %v", tc.query, triggerItemNames(got), tc.want)
			}
		})
	}
}

// Enter on a Host command line with no live connection is consumed and states
// why nothing ran; it never falls through to sending the command as a prompt.
func TestInputComposerHostCommandEnterReportsDisconnected(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.commands(dsh.CommandDescriptor{Name: "compact"})
	f.view.Frame()
	f.view.Type("/compact")
	// Enter adjudicates a known Host command after its menu is dismissed.
	// An empty session has no catalog and cannot identify a Host command.
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	f.a.client = nil
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	if f.a.draft != "/compact" {
		t.Fatalf("the disconnected command line was consumed as %q; want the draft kept for retry", f.a.draft)
	}
	if !strings.Contains(f.a.notice, "未连接 DSH") {
		t.Fatalf("notice = %q; want the explicit disconnected reason", f.a.notice)
	}
}

// hostCommandCacheSnapshot is one field-level copy of the global Host command
// cache. Saving the cache by value would copy its mutex (go vet copylocks).
type hostCommandCacheSnapshot struct {
	sessionID string
	source    *dsh.Client
	commands  []dsh.CommandDescriptor
	loaded    bool
	loading   bool
	err       string
	fetchedAt time.Time
}

func captureHostCommandCache() hostCommandCacheSnapshot {
	hostCommandsCache.Lock()
	defer hostCommandsCache.Unlock()
	return hostCommandCacheSnapshot{
		sessionID: hostCommandsCache.sessionID,
		source:    hostCommandsCache.source,
		commands:  hostCommandsCache.commands,
		loaded:    hostCommandsCache.loaded,
		loading:   hostCommandsCache.loading,
		err:       hostCommandsCache.err,
		fetchedAt: hostCommandsCache.fetchedAt,
	}
}

func restoreHostCommandCache(snapshot hostCommandCacheSnapshot) {
	hostCommandsCache.Lock()
	defer hostCommandsCache.Unlock()
	hostCommandsCache.sessionID = snapshot.sessionID
	hostCommandsCache.source = snapshot.source
	hostCommandsCache.commands = snapshot.commands
	hostCommandsCache.loaded = snapshot.loaded
	hostCommandsCache.loading = snapshot.loading
	hostCommandsCache.err = snapshot.err
	hostCommandsCache.fetchedAt = snapshot.fetchedAt
}

// seedHostCommandCache installs a warm catalog for one test session without a
// live client; the tests restore the previous snapshot with defer.
func seedHostCommandCache(sessionID string, commands []dsh.CommandDescriptor) {
	hostCommandsCache.Lock()
	defer hostCommandsCache.Unlock()
	hostCommandsCache.sessionID = sessionID
	hostCommandsCache.source = nil
	hostCommandsCache.commands = commands
	hostCommandsCache.loaded = true
	hostCommandsCache.loading = false
	hostCommandsCache.err = ""
	hostCommandsCache.fetchedAt = time.Now()
}

func TestInvalidatedHostCommandsCannotReplaceCurrentMenu(t *testing.T) {
	previous := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previous) })
	seedHostCommandCache("session", nil)
	a := desktop{sessionID: "session"}
	cache := &hostCommandsCache
	cache.Lock()
	stale := cache.generation
	cache.Unlock()

	invalidateHostCommands()
	cache.Lock()
	current := cache.generation
	cache.Unlock()
	cache.publish(current, []dsh.CommandDescriptor{{Name: "current"}}, "")
	cache.publish(stale, []dsh.CommandDescriptor{{Name: "stale"}}, "")
	commands, errText := a.hostCommandSnapshot()
	if len(commands) != 1 || commands[0].Name != "current" || errText != "" {
		t.Fatalf("late response replaced the current command catalog: %v %q", commands, errText)
	}

	cache.publish(stale, nil, "attach failed")
	commands, errText = a.hostCommandSnapshot()
	if len(commands) != 1 || commands[0].Name != "current" || errText != "" {
		t.Fatalf("late error replaced the current command catalog: %v %q", commands, errText)
	}
}

// Picking a bare Host command runs its row action; picking an argued one only
// leaves its localized claim token in the draft for the Enter adjudication.
func TestTriggerHostCommandPickRunsOrClaims(t *testing.T) {
	previous := captureHostCommandCache()
	defer restoreHostCommandCache(previous)
	seedHostCommandCache("session", hostCommandFixture())
	a := &desktop{sessionID: "session"}
	items := a.slashMenuItems("", true)
	var compact, goal *triggerItem
	for index := range items {
		switch items[index].command {
		case "compact":
			compact = &items[index]
		case "goal":
			goal = &items[index]
		}
	}
	if compact == nil || goal == nil {
		t.Fatalf("the Host rows are missing: %v", triggerItemNames(items))
	}
	if compact.run == nil {
		t.Fatal("a bare Host command row has no run action")
	}
	compact.run()
	if !strings.Contains(a.notice, "未连接 DSH") || !strings.Contains(a.notice, "/compact") {
		t.Fatalf("bare pick notice = %q; want the explicit /compact failure", a.notice)
	}
	if goal.run != nil {
		t.Fatal("an argued Host command row runs instead of claiming its token")
	}
	if goal.claim != "/目标 " {
		t.Fatalf("argued row claim = %q; want /目标 ", goal.claim)
	}
	// The source order is the official Add then Commands sections, and the
	// app's own shortcut actions close the menu under their own heading.
	var sections []triggerSection
	for _, item := range items {
		if len(sections) == 0 || sections[len(sections)-1] != item.section {
			sections = append(sections, item.section)
		}
	}
	if want := []triggerSection{sectionAdd, sectionCommands, sectionShortcuts}; len(sections) != len(want) ||
		sections[0] != want[0] || sections[1] != want[1] || sections[2] != want[2] {
		t.Fatalf("menu sections = %v; want Add, Commands, then the app shortcuts", sections)
	}
}

// The rendered `/` menu draws the official Add and Commands headings above
// their rows, with the localized title, its command-name alias, the official
// description, and the 34px row pitch (MenuView.module.css:51-136).
func TestTriggerMenuRendersHostCommandSections(t *testing.T) {
	previous := captureHostCommandCache()
	defer restoreHostCommandCache(previous)
	seedHostCommandCache("session", hostCommandFixture())
	a := &desktop{sessionID: "session"}
	a.draft = "/"
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	if !view.HasText("添加") || !view.HasText("指令") {
		t.Fatalf("the Host command headings are missing: %v", view.Texts())
	}
	add, ok := view.Find("添加")
	if !ok || add.H != 16 {
		t.Fatalf("Add heading box = %+v (found %v); want the official 11/16 line", add, ok)
	}
	goal, ok := view.Find("目标")
	if !ok {
		t.Fatalf("the goal row is missing: %v", view.Texts())
	}
	if _, ok := view.Find("goal"); !ok {
		t.Fatalf("the goal row alias is missing: %v", view.Texts())
	}
	if _, ok := view.Find("设置或查看长期任务目标"); !ok {
		t.Fatalf("the goal row description is missing: %v", view.Texts())
	}
	feedback, ok := view.Find("反馈")
	if !ok {
		t.Fatalf("the feedback row is missing: %v", view.Texts())
	}
	// Goal and feedback are two Add rows apart (plan sits between them), so the
	// pitch proves the official 34px row height.
	if pitch := feedback.Y - goal.Y; pitch != 2*composerMenuRowHeight {
		t.Fatalf("two-row pitch = %v; want twice the official %vpx row", pitch, composerMenuRowHeight)
	}
}

// Picking a Session row replaces its token with an atom and separator in one
// undo step (ui-reference/src/client/index.ts:173-183).
func TestInputComposerMentionMenuPicksSessionCandidate(t *testing.T) {
	dir := t.TempDir()
	a := &desktop{}
	a.project.Path = dir
	a.focusInput = true
	a.sessions = []dsh.Session{{ID: "s1", Title: "旧对话", UpdatedAt: time.Now().Add(-time.Hour).UnixMilli()}}
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@旧")
	view.Frame()
	if !view.HasText("对话") || !view.HasText("旧对话") {
		t.Fatalf("the Session candidate section is missing: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if a.draft != "@旧对话 " {
		t.Fatalf("picking the Session inserted %q; want the plain mention", a.draft)
	}
	if view.HasText("旧对话") {
		t.Fatalf("the menu stayed open after the Session pick: %v", view.Texts())
	}
	assertComposerMentionReference(t, a, composerReference{Kind: "session", ID: "s1", Title: "旧对话"})
	if got := a.composerPromptText(); got != "@[旧对话](dsh-session:InMxIg) " {
		t.Fatalf("Session prompt=%q; want its canonical mention and separator", got)
	}
	view.Key(ui.Cmd, ui.KeyZ)
	view.Frame()
	if a.draft != "@旧" || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("one undo left Session draft=%q refs=%+v", a.draft, a.composerDraftReferences())
	}
}

// stubComposerAttachments replaces the composer's clipboard, staging and upload
// seams for one test: the native clipboard and the Host bridge need a running
// application, and an upload answer from another goroutine would arrive after
// the assertion.
func stubComposerAttachments(t *testing.T, clipboard []string, receipt string) {
	t.Helper()
	oldClipboard, oldImage, oldStage, oldRun := composerClipboardFiles, composerClipboardImage, composerStageUpload, composerRunUpload
	t.Cleanup(func() {
		composerClipboardFiles, composerClipboardImage, composerStageUpload, composerRunUpload = oldClipboard, oldImage, oldStage, oldRun
	})
	composerClipboardFiles = func() ([]string, error) { return clipboard, nil }
	composerClipboardImage = func() []byte { return nil }
	composerStageUpload = func(context.Context, *dsh.Client, string, string) (composerUpload, error) {
		return composerUpload{ReceiptID: receipt}, nil
	}
	composerRunUpload = func(run func()) { run() }
}

// writeComposerTestFiles creates files named by name in a fresh directory.
func writeComposerTestFiles(t *testing.T, names ...string) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	paths := make([]string, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return dir, paths
}

// Ctrl+V uses the actual desktop path bridge semantics: a copied local text
// file becomes an inline @absolute-path reference, never an upload card. Plain
// text paste remains owned by richtext after the file intake declines it.
func TestComposerPasteAddsClipboardFiles(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "报告.txt")
	stubComposerAttachments(t, paths, "must-not-upload")
	a := &desktop{sessionID: "s1"}
	a.project.Path = dir
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Key(ui.Cmd, ui.KeyV)
	view.Frame()

	if list := a.composerAttachmentList(); len(list) != 0 {
		t.Fatalf("local text-file paste uploaded %+v; desktop must reference its path", list)
	}
	want := "@" + paths[0] + " "
	if a.composerPromptText() != want {
		t.Fatalf("pasted prompt=%q; want %q", a.composerPromptText(), want)
	}
	if refs := a.composerDraftReferences(); len(refs) != 1 || refs[0].Title != "报告.txt" || refs[0].ID != paths[0] {
		t.Fatalf("pasted local reference=%+v", refs)
	}

	// No file formats: richtext pastes ordinary text at the current caret.
	stubComposerAttachments(t, nil, "")
	view.SetClipboardData(transfer.TextData("你好"))
	view.Key(ui.Cmd, ui.KeyV)
	view.Frame()
	if a.composerPromptText() != want+"你好" {
		t.Fatalf("plain text paste lost/replaced the path: %q", a.composerPromptText())
	}
	if len(a.composerAttachmentList()) != 0 {
		t.Fatal("plain text paste added an upload card")
	}
}

// A file dropped anywhere in the window lands in the composer, as the official
// document-level listeners take it (drop-events.ts:71-81), not only over the
// card.
func TestComposerDropAnywhereInWindowAddsTheFile(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "a.pdf")
	stubComposerAttachments(t, nil, "receipt-drop")
	a := &desktop{sessionID: "s1"}
	a.project.Path = dir
	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	// Far above the composer card, over the transcript that would be there.
	if !view.DropFiles(450, 200, paths[0]) {
		t.Fatalf("the window took no files dropped outside the composer card")
	}
	view.Frame()
	list := a.composerAttachmentList()
	refs := a.composerDraftReferences()
	if len(list) != 0 || len(refs) != 1 || refs[0].ID != paths[0] {
		t.Fatalf("desktop drop rail=%+v refs=%+v; want one absolute file reference for %q", list, refs, paths[0])
	}
	if a.composerDrag != nil && a.composerDrag.Active() {
		t.Fatal("the drop left the drag overlay up")
	}
}

// The rail adds, dedupes, removes and clears one Session's staged files.
func TestComposerAttachmentRailAddsDedupesRemovesAndClears(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "a.png", "b.gif")
	stubComposerAttachments(t, nil, "receipt")
	a := &desktop{sessionID: "s1"}
	missing := filepath.Join(dir, "missing.txt")
	a.addComposerFiles(nil, []string{paths[0], paths[0], dir, missing, paths[1]})
	list := a.composerAttachmentList()
	if len(list) != 2 || list[0].Path != paths[0] || list[1].Path != paths[1] {
		t.Fatalf("rail=%+v; want a.png then b.gif, with the repeated image and missing file omitted", list)
	}
	if refs := a.composerDraftReferences(); len(refs) != 1 || refs[0].ID != dir || refs[0].Kind != "folder" {
		t.Fatalf("the dropped folder must be an inline reference, not skipped: %+v", refs)
	}
	if a.composerUploading() {
		t.Fatal("the staged uploads did not settle")
	}
	if receipts := a.readyComposerReceipts(); len(receipts) != 2 || receipts[0] != "receipt" || receipts[1] != "receipt" {
		t.Fatalf("ready receipts = %v; want both staged receipts in rail order", receipts)
	}
	a.removeComposerAttachment(nil, list[0])
	if kept := a.composerAttachmentList(); len(kept) != 1 || kept[0].Path != paths[1] {
		t.Fatalf("after removing the first card the rail holds %+v", kept)
	}
	a.clearComposerAttachments("s1")
	if kept := a.composerAttachmentList(); kept != nil {
		t.Fatalf("the settled send left the rail holding %+v", kept)
	}
}

// The send control follows InputBar's `empty`/`uploadsPending` gate
// (InputBar.tsx:97, 381-382): an attachment-only draft can send, an upload in
// flight holds it, and an upload failure's receipt never binds.
func TestComposerSendGateHoldsUploadsAndAcceptsAttachmentsOnly(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "a.pdf")
	a := &desktop{sessionID: "s1", client: &dsh.Client{}, sending: map[string]bool{}}
	a.project.Path = dir
	if !a.composerEmpty() || a.composerSendable() {
		t.Fatalf("an empty composer: empty=%v sendable=%v; want true, false", a.composerEmpty(), a.composerSendable())
	}
	item := &composerAttachment{Path: paths[0], Name: "a.pdf", Size: 1, ReceiptID: "r1"}
	a.composerFiles = map[string][]*composerAttachment{"s1": {item}}
	if a.composerEmpty() {
		t.Fatal("a staged attachment left the composer empty")
	}
	if !a.composerSendable() {
		t.Fatal("an attachment-only draft cannot send")
	}
	if receipts := a.readyComposerReceipts(); len(receipts) != 1 || receipts[0] != "r1" {
		t.Fatalf("ready receipts = %v; want [r1]", receipts)
	}

	// An upload in flight holds the send, as uploadsPending does.
	item.Uploading = true
	if a.composerSendable() {
		t.Fatal("a pending upload left the send control on")
	}
	if receipts := a.readyComposerReceipts(); len(receipts) != 0 {
		t.Fatalf("a pending upload staged %v", receipts)
	}
	a.draft = "看看这个"
	a.sendWithGesture(false)
	if a.notice != "附件上传中，请稍候" {
		t.Fatalf("a send during an upload said %q; want the upload notice", a.notice)
	}
	if a.sending["s1"] {
		t.Fatal("a send started while an upload was pending")
	}

	// A failed upload holds the gate exactly as an in-flight one does
	// (InputBar.tsx:99-104: a failed draft is retried or removed, never
	// silently dropped), and it never binds its receipt.
	item.Uploading, item.Err = false, "boom"
	if a.composerSendable() {
		t.Fatal("a failed upload left the send control on")
	}
	if receipts := a.readyComposerReceipts(); len(receipts) != 0 {
		t.Fatalf("a failed upload staged %v", receipts)
	}
}

func composerRailTestDesktop(names ...string) *desktop {
	a := &desktop{sessionID: "rail-test", composerFiles: map[string][]*composerAttachment{}}
	for _, name := range names {
		a.composerFiles[a.sessionID] = append(a.composerFiles[a.sessionID], &composerAttachment{Name: name, Path: name, ReceiptID: name, Size: 1024})
	}
	return a
}

func composerRailTextBounds(t *testing.T, view *ui.Tester, name string) ui.Rect {
	t.Helper()
	info, ok := view.Access(name)
	if !ok {
		t.Fatalf("attachment %q is missing from the accessibility tree", name)
	}
	return info.Bounds
}

func assertComposerRailEdges(t *testing.T, view *ui.Tester, left, right bool) {
	t.Helper()
	_, gotLeft := view.Find("向左滚动附件")
	_, gotRight := view.Find("向右滚动附件")
	if gotLeft != left || gotRight != right {
		t.Fatalf("rail edges = left:%v right:%v; want left:%v right:%v", gotLeft, gotRight, left, right)
	}
}

func TestComposerAttachmentRailRespondsToAvailableWidth(t *testing.T) {
	a := composerRailTestDesktop("alpha.png", "beta.png", "gamma.png")
	sidebar := float32(0)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(sidebar).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { a.composerAttachmentRail(c) })
		})
	}, 1000, 100)
	assertComposerRailEdges(t, view, false, false)

	// The window and item count stay fixed: only a panel takes viewport space.
	sidebar = 500
	view.Frame()
	assertComposerRailEdges(t, view, false, true)
	arrow, _ := view.Find("向右滚动附件")
	rail := composerRailTextBounds(t, view, "待发送附件")
	if arrow.W != 24 || arrow.H != 24 || arrow.X != rail.X+rail.W-28 || arrow.Y != rail.Y+20 {
		t.Fatalf("edge arrow = %+v; want a 24x24 circle inset 4px and centered in rail %+v", arrow, rail)
	}
	first := composerRailTextBounds(t, view, "alpha.png")
	second := composerRailTextBounds(t, view, "beta.png")
	if second.X-first.X != 250 {
		t.Fatalf("card pitch = %v; want 240px cards plus the 10px gap", second.X-first.X)
	}

	view.SetSize(1300, 100)
	assertComposerRailEdges(t, view, false, false)
	view.SetSize(900, 100)
	assertComposerRailEdges(t, view, false, true)
	a.removeComposerAttachment(nil, a.composerAttachmentList()[2])
	a.removeComposerAttachment(nil, a.composerAttachmentList()[1])
	view.Frame()
	assertComposerRailEdges(t, view, false, false)
}

func TestComposerAttachmentRailPagesByViewport(t *testing.T) {
	for name, width := range map[string]int{"narrow": 240, "wide": 500} {
		t.Run(name, func(t *testing.T) {
			a := composerRailTestDesktop("alpha.png", "beta.png", "gamma.png", "delta.png", "epsilon.png", "zeta.png")
			view := ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				a.composerAttachmentRail(c)
			}, width, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			assertComposerRailEdges(t, view, false, true)
			before := composerRailTextBounds(t, view, "alpha.png")
			if err := view.Click("向右滚动附件"); err != nil {
				t.Fatal(err)
			}
			after := composerRailTextBounds(t, view, "alpha.png")
			wantPage := max(float32(width)-64, 200)
			if before.X-after.X != wantPage {
				t.Fatalf("page = %v; want %v for a %vpx rail", before.X-after.X, wantPage, width)
			}
			assertComposerRailEdges(t, view, true, true)
			// Reach the end via the controls, rather than setting scroll state.
			for i := 0; i < 10; i++ {
				if _, ok := view.Find("向右滚动附件"); !ok {
					break
				}
				if err := view.Click("向右滚动附件"); err != nil {
					t.Fatal(err)
				}
			}
			assertComposerRailEdges(t, view, true, false)
			before = composerRailTextBounds(t, view, "alpha.png")
			if err := view.Click("向左滚动附件"); err != nil {
				t.Fatal(err)
			}
			after = composerRailTextBounds(t, view, "alpha.png")
			if after.X-before.X != wantPage {
				t.Fatalf("left page = %v; want %v", after.X-before.X, wantPage)
			}
		})
	}
}

func TestComposerAttachmentRailWheelPansExclusively(t *testing.T) {
	a := composerRailTestDesktop("alpha.png", "beta.png", "gamma.png", "delta.png")
	var conversation ui.ScrollState
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Scroll(c).Column().Fill().TrackScroll(&conversation).Children(func() {
			a.composerAttachmentRail(c)
			ui.Box(c).Height(1000).Shrink(0)
		})
	}, 400, 160)
	before := composerRailTextBounds(t, view, "alpha.png")
	rail := composerRailTextBounds(t, view, "待发送附件")
	view.Wheel(rail.X+100, rail.Y+32, 0, 240)
	after := composerRailTextBounds(t, view, "alpha.png")
	if moved := before.X - after.X; moved != 60 || conversation.Y != 0 {
		t.Fatalf("vertical wheel moved rail %vpx and conversation %vpx; want 60 and 0", moved, conversation.Y)
	}
	before = after
	view.Scroll(100, 32, 18, 80)
	after = composerRailTextBounds(t, view, "alpha.png")
	if moved := before.X - after.X; moved != 18 || conversation.Y != 0 {
		t.Fatalf("diagonal wheel moved rail %vpx and conversation %vpx; want 18 and 0", moved, conversation.Y)
	}
	before = after
	view.Scroll(100, 32, 20, 0)
	after = composerRailTextBounds(t, view, "alpha.png")
	if before.X-after.X != 20 {
		t.Fatalf("horizontal trackpad pan = %v; want 20", before.X-after.X)
	}
	view.Scroll(100, 32, 10000, 0)
	assertComposerRailEdges(t, view, true, false)
	view.Wheel(100, 32, 0, 120)
	if conversation.Y != 0 {
		t.Fatalf("a wheel at the rail end scrolled the conversation to %v", conversation.Y)
	}
	view.Scroll(100, 32, -10000, 0)
	view.Scroll(100, 32, 1, 0)
	assertComposerRailEdges(t, view, false, true)
	view.Scroll(100, 32, 1, 0)
	assertComposerRailEdges(t, view, true, true)
}

func TestComposerAttachmentRailGrowthAndMounts(t *testing.T) {
	a := composerRailTestDesktop("alpha.png", "beta.png", "gamma.png")
	current := a
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		current.composerAttachmentRail(c)
	}, 400, 100)
	first := composerRailTextBounds(t, view, "alpha.png")
	assertComposerRailEdges(t, view, false, true)
	a.composerFiles[a.sessionID] = append(a.composerFiles[a.sessionID], &composerAttachment{Name: "delta.png", Path: "delta.png"})
	view.Frame()
	atEnd := composerRailTextBounds(t, view, "alpha.png")
	if first.X-atEnd.X != 606 {
		t.Fatalf("new attachment revealed at offset %v; want the new 1006px extent minus 400px", first.X-atEnd.X)
	}
	assertComposerRailEdges(t, view, true, false)

	// Switching away and back mounts an existing draft at its start.
	a.composerFiles["other"] = a.composerFiles[a.sessionID]
	a.sessionID = "other"
	view.Frame()
	assertComposerRailEdges(t, view, false, true)
	a.sessionID = "rail-test"
	view.Frame()
	assertComposerRailEdges(t, view, false, true)
	back := composerRailTextBounds(t, view, "alpha.png")
	if back.X != first.X {
		t.Fatalf("held draft starts at %v; want %v", back.X, first.X)
	}

	// An independent desktop cannot inherit this desktop's scrolling.
	view.Scroll(100, 32, 60, 0)
	assertComposerRailEdges(t, view, true, true)
	current = composerRailTestDesktop("alpha.png", "beta.png", "gamma.png")
	view.Frame()
	assertComposerRailEdges(t, view, false, true)
	held := current.composerAttachmentList()
	current.clearComposerAttachments(current.sessionID)
	view.Frame()
	assertComposerRailEdges(t, view, false, false)
	current.composerFiles[current.sessionID] = held
	view.Frame()
	assertComposerRailEdges(t, view, false, true)
}

func TestComposerAttachmentRailPagingGlides(t *testing.T) {
	a := composerRailTestDesktop("alpha.png", "beta.png", "gamma.png", "delta.png")
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.composerAttachmentRail(c)
	}, 400, 100)
	before := composerRailTextBounds(t, view, "alpha.png")
	if err := view.Click("向右滚动附件"); err != nil {
		t.Fatal(err)
	}
	start := composerRailTextBounds(t, view, "alpha.png")
	if start.X != before.X {
		t.Fatal("normal paging jumped before the animation clock advanced")
	}
	view.Advance(time.Second)
	after := composerRailTextBounds(t, view, "alpha.png")
	if distance := before.X - after.X; distance < 335.9 || distance > 336.1 {
		t.Fatalf("smooth page = %v; want 336px within 0.1px", distance)
	}
}

// A drag over the transcript must reach the window-level intake. The cue
// stays directly above the composer and goes away without consuming a drop.
func TestComposerDropOverlayIsWindowLevel(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.DragFilesOver(14, 14)
	view.Frame()
	title, desc := attachmentdrop.Chinese().DropOverlay(true, attachmentdrop.DefaultLimits())
	if title == "" || desc == "" || !view.HasText(title) || !view.HasText(desc) {
		t.Fatalf("the drop invitation did not draw %q and %q: %v", title, desc, view.Texts())
	}
	editor, ok := view.Find("消息")
	rect, drawn := view.Find(title)
	if !ok || !drawn || rect.Y+rect.H >= editor.Y || editor.Y-rect.Y > 120 || rect.X < 0 || rect.X+rect.W > 900 {
		t.Fatalf("drop cue %+v should be just above editor %+v", rect, editor)
	}
	view.DragFilesLeave()
	view.Frame()
	if view.HasText(title) || a.composerDrag.Active() {
		t.Fatal("the invitation stayed up after the drag ended")
	}
}

// With the right panel open, the composer card is narrower than the formula's
// transcript cap; the official container query cuts the permission label on
// the row's own 460px content box. The model trigger then stays inside the
// card instead of being clipped at its edge.
func TestInputComposerNarrowRowWithRightbarStaysInsideCard(t *testing.T) {
	a := &desktop{}
	a.project.Path = `C:\project`
	a.sessionID = "narrow-row"
	a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{
		a.sessionID: {id: a.sessionID, open: true},
	}
	a.settings.models = settingsModelCatalog(t, 1)
	a.settings.modelsLoaded = true
	a.sessionMeta.PermissionPreset = "workspace-write"
	previous := rightbarWidthPreference
	rightbarWidthPreference = rightbarWidthState{px: 854, set: true}
	t.Cleanup(func() { rightbarWidthPreference = previous })

	var cardWidth float32
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		sidebar := a.sidebarWidth(c)
		right := a.rightbarColumnWidth(c)
		cardWidth = a.composerCardWidth(c)
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(sidebar).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Spacer(c)
				a.composer(c)
			})
			ui.Box(c).Width(right).Shrink(0)
		})
	}, 1624, 800)
	view.Frame()

	draft, ok := view.Find("消息")
	if !ok {
		t.Fatalf("the composer draft is missing: %v", view.Texts())
	}
	if cardWidth > composerCompactCardWidth {
		t.Fatalf("card width = %v; want the narrow column at this frame", cardWidth)
	}
	permission, ok := view.Find("工作区内修改")
	if !ok {
		t.Fatalf("the permission trigger is missing: %v", view.Texts())
	}
	if permission.W > 64 {
		t.Fatalf("permission trigger width = %v in a %vpx card; want the icon-only 460px rule", permission.W, cardWidth)
	}
	model, ok := view.Find("选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High")
	if !ok {
		t.Fatalf("the model trigger is missing: %v", view.Texts())
	}
	cardX := draft.X - composerDraftLeftPad
	if want := cardX + cardWidth - composerRowSidePad; model.X+model.W > want+0.5 {
		t.Fatalf("model trigger right edge = %v; want it inside the row's %vpx edge", model.X+model.W, want)
	}
	add, ok := view.Find("打开命令菜单")
	if !ok {
		t.Fatalf("the add control is missing: %v", view.Texts())
	}
	send, ok := view.Find("发送消息 · Ctrl+Enter")
	if !ok {
		t.Fatalf("the send control is missing: %v", view.Texts())
	}
	if send.Y != add.Y || model.Y < add.Y || model.Y+model.H > add.Y+add.H {
		t.Fatalf("controls wrapped or left the row: add %+v model %+v send %+v", add, model, send)
	}
}

// ModelSelect replaces the expanded model name with its glyph when the row
// cannot hold it, instead of letting the trigger run under the right panel.
func TestInputComposerModelCollapsesToGlyphWhenNarrow(t *testing.T) {
	a := &desktop{}
	a.project.Path = `C:\project`
	a.sessionID = "glyph-row"
	// The ordinary model fits at this width until the Stop and Queue
	// buttons both need space. Verify both states on the very same row.
	a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{
		a.sessionID: {id: a.sessionID, open: true},
	}
	a.settings.models = settingsModelCatalog(t, 1)
	a.settings.modelsLoaded = true
	a.sessionMeta.PermissionPreset = "workspace-write"
	previous := rightbarWidthPreference
	rightbarWidthPreference = rightbarWidthState{px: 700, set: true}
	t.Cleanup(func() { rightbarWidthPreference = previous })

	var cardWidth float32
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		cardWidth = a.composerCardWidth(c)
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(a.sidebarWidth(c)).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Spacer(c)
				a.composer(c)
			})
			ui.Box(c).Width(a.rightbarColumnWidth(c)).Shrink(0)
		})
	}, 1400, 800)
	view.Frame()

	if expanded, ok := view.Find("选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High"); !ok || expanded.W < 100 {
		t.Fatalf("model must stay expanded before the busy actions appear: %+v", expanded)
	}
	a.running = map[string]bool{a.sessionID: true}
	a.draft = "请补充导出尺寸"
	view.Frame()
	model, ok := view.Find("选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High")
	if !ok {
		t.Fatalf("the model trigger is missing: %v", view.Texts())
	}
	if model.W > 60 {
		t.Fatalf("model trigger width = %v; want the glyph trigger in a narrow row", model.W)
	}
	draft, ok := view.Find("消息")
	if !ok {
		t.Fatalf("the composer draft is missing: %v", view.Texts())
	}
	cardX := draft.X - composerDraftLeftPad
	if want := cardX + cardWidth - composerRowSidePad; model.X+model.W > want+0.5 {
		t.Fatalf("glyph trigger right edge = %v; want it inside the row's %vpx edge", model.X+model.W, want)
	}
}

// The official control row measures the expanded demand, not a fixed width:
// a long model name at the 360px cap must collapse even when the row is wider
// than the old 410px threshold.
func TestInputComposerLongModelCollapsesFromDemand(t *testing.T) {
	a := &desktop{}
	a.project.Path = `C:\project`
	a.sessionID = "long-model-row"
	a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{
		a.sessionID: {id: a.sessionID, open: true},
	}
	catalog := settingsModelCatalog(t, 1)
	name := strings.Repeat("超长模型名称", 30)
	catalog.Groups[0].Models[0].Name = name
	a.settings.models = catalog
	a.settings.modelsLoaded = true
	a.sessionMeta.PermissionPreset = "workspace-write"
	previous := rightbarWidthPreference
	rightbarWidthPreference = rightbarWidthState{px: 700, set: true}
	t.Cleanup(func() { rightbarWidthPreference = previous })

	var cardWidth float32
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		cardWidth = a.composerCardWidth(c)
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(a.sidebarWidth(c)).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Spacer(c)
				a.composer(c)
			})
			ui.Box(c).Width(a.rightbarColumnWidth(c)).Shrink(0)
		})
	}, 1438, 800)
	view.Frame()

	if cardWidth < 420 || cardWidth > 432 {
		t.Fatalf("card width = %v; want the 426px row in the counterexample", cardWidth)
	}
	model, ok := view.Find("选择模型，当前 " + name + "，推理等级 High")
	if !ok {
		t.Fatalf("the model trigger is missing: %v", view.Texts())
	}
	if model.W > 60 {
		t.Fatalf("long model trigger width = %v; want the glyph compact trigger", model.W)
	}
	draft, ok := view.Find("消息")
	if !ok {
		t.Fatalf("the composer draft is missing: %v", view.Texts())
	}
	cardX := draft.X - composerDraftLeftPad
	if want := cardX + cardWidth - composerRowSidePad; model.X+model.W > want+0.5 {
		t.Fatalf("long model trigger right edge = %v; want it inside the row's %vpx edge", model.X+model.W, want)
	}
}

// The same 426px card shows the ordinary model name: demand measurement must
// not collapse every narrow row.
func TestInputComposerNormalModelStaysTextAtNarrowRow(t *testing.T) {
	a := &desktop{}
	a.project.Path = `C:\project`
	a.sessionID = "normal-model-row"
	a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{
		a.sessionID: {id: a.sessionID, open: true},
	}
	a.settings.models = settingsModelCatalog(t, 1)
	a.settings.modelsLoaded = true
	a.sessionMeta.PermissionPreset = "workspace-write"
	previous := rightbarWidthPreference
	rightbarWidthPreference = rightbarWidthState{px: 700, set: true}
	t.Cleanup(func() { rightbarWidthPreference = previous })

	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(a.sidebarWidth(c)).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Spacer(c)
				a.composer(c)
			})
			ui.Box(c).Width(a.rightbarColumnWidth(c)).Shrink(0)
		})
	}, 1438, 800)
	view.Frame()
	model, ok := view.Find("选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High")
	if !ok {
		t.Fatalf("the model trigger is missing: %v", view.Texts())
	}
	if model.W < 100 {
		t.Fatalf("normal model trigger width = %v; want the expanded label", model.W)
	}
}
