package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func shelfSourceDesktop(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), sessionID: "source", sessionTitle: "测试来源"}
	a.project.Path = t.TempDir()
	t.Cleanup(func() {
		if a.shelf != nil {
			a.shelf.dispose()
		}
	})
	return a
}

func shelfSourceView(locale string, draw func(c *ui.Context)) *ui.Tester {
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(64, 24).Children(func() { draw(c) })
	}, 800, 460)
	v.SetLocale(locale)
	v.Frame()
	return v
}

func collectedShelfSource(t *testing.T, a *desktop, kind shelf.Kind) shelf.Item {
	t.Helper()
	if a.shelf == nil {
		t.Fatal("source did not open the shelf")
	}
	if items := a.shelf.book.Items; len(items) != 1 || items[0].Kind != kind || items[0].Origin.Session != a.sessionID || items[0].Origin.Project != a.project.Path {
		t.Fatalf("expected one %s from current conversation, got %+v", kind, items)
	}
	return a.shelf.book.Items[0]
}

func TestShelfSourceUserMessageMasksRevealedCredential(t *testing.T) {
	a := shelfSourceDesktop(t)
	const raw = "前文 https://a:secret@host/path 保留"
	m := transcriptMessage{ID: "1", Role: "user", Kind: "text", Text: raw}
	a.transcript.rows = []transcriptMessage{m}
	v := shelfSourceView("zh-CN", func(c *ui.Context) { a.userNodeView(c, m) })
	pressSecret(t, v, "显示凭据", 0)
	requireSecretBubble(t, v, raw)
	if err := v.Click("暂存消息"); err != nil {
		t.Fatal(err)
	}
	got := collectedShelfSource(t, a, shelf.Message)
	if got.Text != "前文 https://a:******@host/path 保留" || got.Origin.Message != m.ID || got.Origin.Role != m.Role || got.Origin.Conversation != a.sessionTitle {
		t.Fatalf("unexpected shelf message: %+v", got)
	}
	if err := v.Click("复制"); err != nil || v.Clipboard() != raw || a.transcript.rows[0].Text != raw {
		t.Fatalf("collect mutated the original message or its copy behavior: %v", err)
	}
}

func TestShelfSourceAssistantMessageMenuUsesCompleteReply(t *testing.T) {
	a := shelfSourceDesktop(t)
	m := transcriptMessage{ID: "2:1", Role: "assistant", Kind: "text", Text: "最后一段", replyCopy: "**结论**\n\n最后一段"}
	v := shelfSourceView("zh-CN", func(c *ui.Context) { a.turnTailView(c, m, 1, true) })
	if err := v.RightClick("暂存消息"); err != nil {
		t.Fatal(err)
	}
	if got := v.Menu(); !slices.Equal(got, []string{"加入暂存板", "存为提示词", "带来源引用"}) {
		t.Fatalf("shelf actions: %v", got)
	}
	if err := v.ChooseMenuItem("加入暂存板"); err != nil {
		t.Fatal(err)
	}
	if got := collectedShelfSource(t, a, shelf.Message); got.Text != m.replyCopy || got.Origin.Message != m.ID || got.Origin.Role != m.Role {
		t.Fatalf("partial reply collected: %+v", got)
	}
}

func TestShelfSourceCodeExcludesActionCard(t *testing.T) {
	a := shelfSourceDesktop(t)
	m := transcriptMessage{ID: "3", Role: "assistant", Kind: "text", Text: "```go\nvar n = 1\n```\n\n```ACTION-CARD\nhidden-payload\n```"}
	v := shelfSourceView("en-US", func(c *ui.Context) { a.renderAssistantMarkdown(c, m, m.Text, false) })
	n := 0
	for _, node := range v.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "Collect code" {
			n++
		}
	}
	if n != 1 || v.HasText("hidden-payload") {
		t.Fatalf("expected only the Go fence to expose an action, got %d: %v", n, v.Texts())
	}
	if err := v.Click("Collect code"); err != nil {
		t.Fatal(err)
	}
	if got := collectedShelfSource(t, a, shelf.Code); got.Language != "go" || got.Text != "var n = 1\n" || got.Origin.Message != m.ID {
		t.Fatalf("collected wrong code: %+v", got)
	}
}

func TestShelfSourceWholeReplyOmitsHiddenActionCard(t *testing.T) {
	a := shelfSourceDesktop(t)
	m := transcriptMessage{ID: "3:1", Role: "assistant", Kind: "text", Text: "尾注",
		replyCopy: "公开说明\n\n```ACTION-CARD\n{\"action\":\"hidden-payload\"}\n```\n\n尾注"}
	v := shelfSourceView("zh-CN", func(c *ui.Context) { a.turnTailView(c, m, 1, true) })
	if err := v.Click("暂存消息"); err != nil {
		t.Fatal(err)
	}
	text := collectedShelfSource(t, a, shelf.Message).Text
	if !strings.Contains(text, "公开说明") || !strings.Contains(text, "尾注") || strings.Contains(text, "hidden-payload") || strings.Contains(strings.ToLower(text), "action-card") {
		t.Fatalf("hidden action-card or lost prose: %q", text)
	}
	m.Text, m.replyCopy = "~~~action-card\nhidden-payload\n~~~", ""
	v.Frame()
	if _, ok := v.AccessByRole(ui.RoleButton, "暂存消息"); ok {
		t.Fatal("action-card alone should not expose a collectable message")
	}
}

func TestShelfSourceSelectionCollectsOnlyDraggedParagraph(t *testing.T) {
	parts := []ui.SelectedText{
		{Text: "前🍎甲\uFFFC乙\uFFFC\u2060后", Start: 1, End: 7},
		{Text: "invalid", Start: -1, End: 1},
		{Text: "短", End: 2},
		{Text: "第二段", Start: 1, End: 3},
	}
	if got := shelfSelectionText(parts); got != "🍎甲乙\n\n二段" {
		t.Fatalf("selection offsets must count runes and omit inline objects: %q", got)
	}
	a := shelfSourceDesktop(t)
	m := transcriptMessage{ID: "4", Role: "assistant", Kind: "text", Text: "Before\n\nChoose only this\n\nAfter"}
	v := shelfSourceView("zh-CN", func(c *ui.Context) { a.renderAssistantMarkdown(c, m, m.Text, false) })
	r, ok := v.Find("Choose only this")
	if !ok {
		t.Fatal("missing paragraph")
	}
	y := r.Y + r.H/2
	v.Press(r.X+1, y)
	v.Move(r.X+r.W-1, y)
	v.Release(r.X+r.W-1, y)
	v.Frame()
	if err := v.Click("暂存"); err != nil {
		t.Fatalf("selection toolbar: %v, %v", err, v.Texts())
	}
	if got := collectedShelfSource(t, a, shelf.Text); got.Text != "Choose only this" || got.Origin.Message != m.ID {
		t.Fatalf("wrong selection: %+v", got)
	}
}

func TestShelfSourceFileMenuKeepsImageActions(t *testing.T) {
	a := shelfSourceDesktop(t)
	const name = "示例 图.png"
	path := filepath.Join(a.project.Path, name)
	if err := os.WriteFile(path, composerClipboardTestPNG(t), 0600); err != nil {
		t.Fatal(err)
	}
	v := deliveredFileActionView(a, name)
	v.SetLocale("zh-CN")
	v.Frame()
	if err := v.RightClick(name); err != nil {
		t.Fatal(err)
	}
	want := []string{"在侧边栏打开", "在浮窗中打开", "在文件夹显示", "使用默认应用打开", "复制文件路径", "-", "复制图片", "下载", "另存为…", "-", "添加到对话", "-", "加入暂存板"}
	if got := v.Menu(); !slices.Equal(got, want) {
		t.Fatalf("file menu: %v", got)
	}
	if err := v.ChooseMenuItem("加入暂存板"); err != nil {
		t.Fatal(err)
	}
	if got := collectedShelfSource(t, a, shelf.Image); got.Asset != "" || got.Path != path {
		t.Fatalf("local image should remain a borrowed path: %+v", got)
	}
}

func TestShelfSourceWebLinkDoesNotStartFileProvider(t *testing.T) {
	a := shelfSourceDesktop(t)
	source := fileActionSource{Name: "说明.pdf", URL: "https://example.org/notes.pdf"}
	v := shelfSourceView("zh-CN", func(c *ui.Context) {
		b := ui.ButtonBase(c).Size(140, 36).Label("报告")
		a.mountFileActionMenu(c, b, source)
	})
	x, y := shelfTestCenter(t, v, "报告")
	v.Move(x, y)
	v.Frame()
	if a.fileActions.originals != nil {
		t.Fatal("hover initialized remote original file provider")
	}
	if err := v.RightClick("报告"); err != nil {
		t.Fatal(err)
	}
	if err := v.ChooseMenuItem("加入暂存板"); err != nil {
		t.Fatal(err, v.Menu())
	}
	if got := collectedShelfSource(t, a, shelf.Link); got.Text != source.URL || a.fileActions.originals != nil {
		t.Fatal("expected only a web link", got)
	}
	source.URL = "https://name:private@example.org/notes.pdf"
	if d := a.shelfFilePayload(source); d.original != nil || len(d.items) > 0 {
		t.Fatal("credentialed URL was offered")
	}
	source.ResourceAddress = "dsh-resource://local/file"
	if d := a.shelfFilePayload(source); d.original == nil {
		t.Fatal("authorized DSH provider was bypassed")
	}
}

func TestShelfSourceMissingFileCannotBeCollected(t *testing.T) {
	a := shelfSourceDesktop(t)
	v := deliveredFileActionView(a, "missing.png")
	v.SetLocale("zh-CN")
	v.Frame()
	if err := v.RightClick("missing.png"); err != nil {
		t.Fatal(err)
	}
	if err := v.ChooseMenuItem("加入暂存板"); err == nil || a.shelf != nil {
		t.Fatal("unavailable file offered an active shelf action")
	}
}

func TestShelfSourceCaptionOnlyInWorkspace(t *testing.T) {
	for _, tc := range []struct {
		width         int
		locale, title string
	}{{520, "en-US", "Pocket"}, {1024, "zh-CN", "Pocket"}} {
		t.Run(tc.locale, func(t *testing.T) {
			a := shelfSourceDesktop(t)
			workspace := false
			v := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				a.titleStripFrame(c, railChromeBackground, workspace)
			}, tc.width, 200)
			v.SetLocale(tc.locale)
			v.Frame()
			if _, ok := v.AccessByRole(ui.RoleButton, tc.title); ok {
				t.Fatal("shelf leaked into onboarding")
			}
			workspace = true
			v.Frame()
			item, ok := v.AccessByRole(ui.RoleButton, tc.title)
			if !ok || item.Bounds.H != 28 || item.Bounds.Y != 6 || a.shelf != nil {
				t.Fatalf("unexpected caption or eager initialization: %+v", item)
			}
			if err := v.Click(tc.title); err != nil || a.shelf == nil {
				t.Fatalf("caption click did not open shelf: %v", err)
			}
			path := filepath.Join(a.project.Path, "标题栏 拖入.txt")
			if err := os.WriteFile(path, []byte("local"), 0600); err != nil {
				t.Fatal(err)
			}
			r := item.Bounds
			if !v.DropFiles(r.X+r.W/2, r.Y+r.H/2, path) {
				t.Fatal("caption did not accept file drop")
			}
			got := a.shelf.book.Items
			if len(got) != 1 || got[0].Kind != shelf.File || got[0].Path != path || got[0].Origin != (shelf.Origin{}) {
				t.Fatalf("external drop used wrong path or inherited a conversation: %+v", got)
			}
		})
	}
}

func TestShelfSourceShortcutHonorsModalAndSavedRebinding(t *testing.T) {
	a := shelfSourceDesktop(t)
	view := func(app *desktop) *ui.Tester {
		return shelfSourceView("zh-CN", func(c *ui.Context) { app.installOfficialShortcuts(c) })
	}
	v := view(a)
	a.paletteOpen = true
	v.KeyAt(ui.Cmd|ui.Shift, ui.KeyB)
	if a.shelf != nil {
		t.Fatal("shortcut opened shelf over a modal")
	}
	a.paletteOpen = false
	v.KeyAt(ui.Cmd|ui.Shift, ui.KeyB)
	if a.shelf == nil || a.sidebarCollapsed {
		t.Fatal("default shortcut did not open shelf independently of the sidebar")
	}
	custom := &officialShortcutBinding{Code: "KeyJ", Modifiers: []string{"primary", "shift"}}
	if result := a.editShortcut("set", "mygo.shelf", custom, a.shortcutState().revision); result.Status != "saved" {
		t.Fatalf("rebind failed: %+v", result)
	}
	next := shelfSourceDesktop(t)
	next.stateDir = a.stateDir
	v = view(next)
	v.KeyAt(ui.Cmd|ui.Shift, ui.KeyB)
	if next.shelf != nil {
		t.Fatal("old shortcut survived rebinding")
	}
	v.KeyAt(ui.Cmd|ui.Shift, ui.KeyJ)
	if next.shelf == nil {
		t.Fatal("saved shortcut did not survive restart")
	}
}
