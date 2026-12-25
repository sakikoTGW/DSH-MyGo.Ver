package app

import (
	"slices"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func collectShelfParagraph(t *testing.T, v *ui.Tester, text string) {
	t.Helper()
	row, ok := v.AccessByRole(ui.RoleText, text)
	if !ok {
		t.Fatalf("missing selectable paragraph: %v", v.Texts())
	}
	r := row.Bounds
	y := r.Y + r.H/2
	v.Press(r.X+1, y)
	v.Move(r.X+r.W-1, y)
	v.Release(r.X+r.W-1, y)
	v.Frame()
	shelfClick(t, v, "暂存")
}

func TestShelfContextUserParagraph(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
	}{
		{"plain", "新需求：保留中文和 emoji 🍎", "新需求：保留中文和 emoji 🍎"},
		{"revealed", "前文 https://a:secret@host/path 后文", "前文 https://a:******@host/path 后文"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := shelfSourceDesktop(t)
			m := transcriptMessage{ID: "7", Role: "user", Kind: "text", Text: tc.text}
			a.transcript.rows = []transcriptMessage{m}
			v := shelfSourceView("zh-CN", func(c *ui.Context) { a.userNodeView(c, m) })
			if tc.text != tc.want {
				pressSecret(t, v, "显示凭据", 0)
				requireSecretBubble(t, v, tc.text)
			}
			collectShelfParagraph(t, v, tc.text)
			got := collectedShelfSource(t, a, shelf.Text)
			if got.Text != tc.want || got.Origin.Role != "user" || got.Origin.Message != m.ID {
				t.Fatalf("selection lost context or exposed a credential: %+v", got)
			}
		})
	}
}

func TestShelfContextToolOutput(t *testing.T) {
	for _, name := range []string{"pwsh", "other"} {
		t.Run(name, func(t *testing.T) {
			a := shelfSourceDesktop(t)
			tool := &toolRecord{Name: name, CallID: "local", Summary: "command", Detail: "output https://a:secret@host/path end"}
			v := shelfSourceView("zh-CN", func(c *ui.Context) { a.toolDetailsView(c, tool, nil, false) })
			collectShelfParagraph(t, v, tool.Detail)
			if got := collectedShelfSource(t, a, shelf.Text); got.Text != "output https://a:******@host/path end" || got.Origin.Role != "tool" {
				t.Fatalf("expected only masked output: %+v", got)
			}
		})
	}
}

func TestShelfContextBrowserExternalButton(t *testing.T) {
	opened := externalOpenSpy(t, nil)
	a := shelfSourceDesktop(t)
	const current = "https://example.org/current?q=1"
	const label = "在系统浏览器中打开"
	state := &browserPanelState{target: current, address: "https://example.org/unsubmitted"}
	v := shelfSourceView("zh-CN", func(c *ui.Context) { browserPanelToolbar(a, c, state) })
	shelfClick(t, v, label)
	if !slices.Equal(*opened, []string{current}) || a.shelf != nil {
		t.Fatalf("primary click did not open just the active URL: %v", *opened)
	}
	if err := v.RightClick(label); err != nil {
		t.Fatal(err)
	}
	if err := v.ChooseMenuItem("暂存网页链接"); err != nil {
		t.Fatal(err)
	}
	item := collectedShelfSource(t, a, shelf.Link)
	if item.Text != current || len(*opened) != 1 {
		t.Fatalf("context action navigated or collected address draft: %+v, %v", item, *opened)
	}
	data, err := a.shelfData(shelf.Collection{item})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := data.Read(transfer.Text)
	if err != nil || string(raw) != current || !slices.Equal(data.Formats(), []transfer.Format{transfer.Text}) {
		t.Fatalf("external payload should contain only URL text: %v, %q, %v", data.Formats(), raw, err)
	}
}

func TestShelfContextBrowserDragRequiresSafeURL(t *testing.T) {
	// Observe the source directly. The headless native drag does not send
	// external drop events or expose the desktop clipboard.
	for _, tc := range []struct {
		raw     string
		allowed bool
	}{{"https://example.org/page", true}, {"https://a:secret@example.org/page", false}, {"file:///private.txt", false}} {
		a := shelfSourceDesktop(t)
		dragging := false
		v := shelfSourceView("zh-CN", func(c *ui.Context) {
			b := ui.ButtonBase(c).Size(28, 28).Label("link")
			a.shelfBrowserLink(c, b, tc.raw)
			dragging = b.Dragging()
		})
		r, ok := v.Find("link")
		if !ok {
			t.Fatal("missing link button")
		}
		v.RightClickAt(r.X+10, r.Y+10)
		if got := slices.Contains(v.Menu(), "暂存网页链接"); got != tc.allowed {
			t.Fatalf("link menu offered=%t, want %t", got, tc.allowed)
		}
		v.Key(0, ui.KeyEscape)
		v.Press(r.X+10, r.Y+10)
		v.Move(r.X+35, r.Y+20)
		v.Frame()
		if dragging != tc.allowed {
			t.Fatalf("link dragging=%t, want %t", dragging, tc.allowed)
		}
		v.Key(0, ui.KeyEscape)
	}
}

func TestShelfContextDraftSelectionToPromptPreservesEditor(t *testing.T) {
	a := shelfSourceDesktop(t)
	const original = "前文请概括选段后文"
	a.setComposerDraftText(original)
	a.focusInput = true
	doc := a.composerDraftDocument()
	v := shelfSourceView("zh-CN", a.composerCard)
	doc.SetSelection(7, 2)
	v.Frame()
	r, ok := v.Find("消息")
	if !ok {
		t.Fatalf("missing draft: %v", v.Texts())
	}
	v.RightClickAt(r.X+50, r.Y+12)
	menu := v.Menu()
	for _, label := range []string{"复制", "粘贴", "全选", "暂存选中文字", "选区存为提示词"} {
		if !slices.Contains(menu, label) {
			t.Fatalf("missing %q in %v", label, menu)
		}
	}
	if err := v.ChooseMenuItem("选区存为提示词"); err != nil {
		t.Fatal(err)
	}
	s := a.shelf
	if s == nil || s.entry == nil || s.entry.Kind != shelf.Prompt || s.entry.Text != "请概括选段" || len(s.book.Items) != 0 {
		t.Fatal("expected only the selected text in an unsaved prompt")
	}
	editor := ui.NewTester(s.view, shelfWidth, shelfHeight)
	editor.Frame()
	shelfClick(t, editor, "保存")
	if len(s.book.Items) != 1 || s.book.Items[0].Kind != shelf.Prompt || s.book.Items[0].Text != "请概括选段" {
		t.Fatalf("unexpected saved prompt: %+v", s.book.Items)
	}
	if anchor, caret := doc.Selection(); anchor != 7 || caret != 2 || a.draft != original || doc.Text().String() != original || a.sending[a.sessionID] {
		t.Fatalf("draft changed: %q, %d:%d", a.draft, anchor, caret)
	}
}
