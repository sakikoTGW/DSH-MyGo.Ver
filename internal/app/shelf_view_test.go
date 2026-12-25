package app

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func shelfDesktopFixture(t *testing.T) *shelfController {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), client: &dsh.Client{}, sessionID: "session-a", sessionTitle: "版式调整"}
	a.settings.theme, a.settings.locale = "dark", "zh-CN"
	a.project.Path = t.TempDir()
	s := a.localShelf()
	if s.loadErr != nil {
		t.Fatal(s.loadErr)
	}
	t.Cleanup(s.dispose)
	return s
}

func shelfTestImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("MYGO_SHELF_TEST_IMAGES"); dir != "" {
		view.Frame()
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, view.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func shelfClick(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	if err := view.Click(label); err != nil {
		t.Fatalf("%s: %v\n%v", label, err, view.Texts())
	}
}

func TestShelfWindowPlacement(t *testing.T) {
	area := mygo.Rectangle{X: -1920, Y: -120, Width: 1920, Height: 1040}
	main := mygo.Rectangle{X: -1700, Y: 100, Width: 1410, Height: 710}
	for _, compact := range []bool{true, false} {
		for _, saved := range []mygo.Rectangle{{}, {X: 3200, Y: -700, Width: 1222, Height: 1444}, {X: -4200, Y: 1008, Width: 500, Height: 800}} {
			b := shelfPlacement(saved, main, area, compact)
			if b.X < area.X || b.Y < area.Y || b.Width < shelfMinWidth || b.X+b.Width > area.X+area.Width || b.Y+b.Height > area.Y+area.Height || (b.Height == shelfBarHeight) != compact {
				t.Fatalf("placement %v -> %v", saved, b)
			}
		}
	}
}

func TestShelfViewDraftAndSelection(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	a.draft = "草稿保留"
	doc := a.composerDraftDocument()
	doc.Edit(func(e *richtext.Edit) { e.Select(2, 0) })
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	shelfTestImage(t, v, "empty")
	if !v.HasText("拖入消息、图片或文件") {
		t.Fatalf("empty: %v", v.Texts())
	}
	items := shelf.Collection{
		{Kind: shelf.Message, Text: "两个面板并排，顶部对齐。", Origin: shelf.Origin{Role: "user", Session: "a", Conversation: "预约页布局"}},
		{Kind: shelf.Code, Text: "grid-template-columns: 280px 1fr;", Origin: shelf.Origin{Role: "assistant", Conversation: "响应式样式"}, Language: "css"},
		{Kind: shelf.Link, Text: "https://example.org/design", Pinned: true},
		{Kind: shelf.Text, Name: "验收要点", Text: "在小屏幕上自动上下排列。", Pinned: true},
	}
	if !s.collect(items, false) {
		t.Fatal(s.status)
	}
	s.selection = nil
	v.Frame()
	shelfClick(t, v, items[1].Title())
	shelfClick(t, v, items[0].Title())
	if len(s.selection) != 2 || s.selected()[0].Kind != shelf.Code {
		t.Fatal(s.selection, v.Texts())
	}
	shelfTestImage(t, v, "materials")
	shelfClick(t, v, "对比")
	if !strings.HasPrefix(a.draft, "草稿\n\n请对比") || !strings.HasSuffix(a.draft, "保留") || !strings.Contains(a.draft, "预约页布局") || strings.Index(a.draft, "响应式样式") > strings.Index(a.draft, "预约页布局") || a.sending[a.sessionID] {
		t.Fatal(a.draft, s.status)
	}
	doc.Undo()
	if doc.Text().String() != "草稿保留" {
		t.Fatal(doc.Text().String())
	}
	a.syncComposerDraftFromDocument()
	v.Key(ui.Cmd, ui.KeyN)
	if s.entry == nil {
		t.Fatal(v.Texts())
	}
	s.entry.Name = "把需求整理成验收清单"
	s.entry.Text = "将以下内容拆成可以验证的小步骤。\n\n{{内容}}\n\n标注每一步的预期结果。"
	v.Frame()
	shelfTestImage(t, v, "editor")
	shelfClick(t, v, "保存")
	if s.tab != shelfPrompts || s.entry != nil {
		t.Fatal(s.status, v.Texts())
	}
	v.Frame()
	shelfTestImage(t, v, "prompts")
	shelfClick(t, v, "把需求整理成验收清单")
	if !strings.Contains(a.draft, "标注每一步") || strings.Contains(a.draft, shelf.Placeholder) || !strings.Contains(a.draft, "grid-template-columns") {
		t.Fatal(a.draft, s.status)
	}
	shelfClick(t, v, "返回 Pocket")
	shelfClick(t, v, "收藏夹")
	if !v.HasText("验收要点") || v.HasText(items[0].Title()) {
		t.Fatal(v.Texts())
	}
	a.settings.theme = "light"
	v.SetSize(shelfMinWidth, shelfMinHeight)
	v.Frame()
	shelfTestImage(t, v, "pinned-light")
	shelfClick(t, v, "返回 Pocket")
	shelfClick(t, v, "暂存板")
	a.settings.locale = "en"
	v.Frame()
	shelfTestImage(t, v, "narrow-en")
	s.compact = true
	v.SetSize(shelfMinWidth, shelfBarHeight)
	shelfTestImage(t, v, "compact")
}

func TestShelfViewFileDropAndHistory(t *testing.T) {
	s := shelfDesktopFixture(t)
	path := filepath.Join(s.app.project.Path, "计划 甲.txt")
	if err := os.WriteFile(path, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	if !v.DropFiles(80, 212, path) || len(s.book.Items) != 1 || s.book.Items[0].Path != path {
		t.Fatal(s.status, v.Texts(), s.book.Items)
	}
	start := slices.Clone(s.selection)
	v.Key(0, ui.KeyDelete)
	if len(s.book.Items) != 0 {
		t.Fatal(s.book.Items)
	}
	v.Key(ui.Cmd, ui.KeyZ)
	if len(s.book.Items) != 1 || s.book.Items[0].ID != start[0] {
		t.Fatal(s.book.Items)
	}
	s.toggle(start[0])
	v.Frame() // Selection reveals the draft actions.
	shelfClick(t, v, "放入草稿")
	if !strings.Contains(s.app.draft, "计划 甲.txt") {
		t.Fatal(s.app.draft, s.status)
	}
	prev := s.app.draft
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	shelfClick(t, v, "放入草稿")
	if !s.problem || prev != s.app.draft {
		t.Fatal(s.app.draft, s.status)
	}
}

func TestShelfViewLockedDraftAndStaleTargets(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	original := a.shelfDestination()
	a.selectRevision++
	if a.shelfDestinationMatches(original) {
		t.Fatal("reopened target accepted stale work")
	}
	a.draft = "未写完"
	for _, field := range []*bool{&a.composerComposing, &a.opening, &a.connecting, &a.readOnlySession, &a.account.signOutOpen} {
		*field = true
		s.take(shelfDrag{items: shelf.Collection{shelf.Plain("text")}}, shelfIntent{insert: true})
		if !s.problem || a.draft != "未写完" {
			t.Fatal(s.status, a.draft)
		}
		*field = false
	}
}
