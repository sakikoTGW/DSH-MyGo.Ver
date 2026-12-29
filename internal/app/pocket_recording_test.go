package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestPocketNoteLiveAndDrop(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.initPocket()
	s.selectPocketPage("shelf")
	const raw = "## 核对格式\n\n**日期**与 *地点*\n"
	s.editItem(shelf.Item{Kind: shelf.Text, Name: "发布前检查", Text: raw})
	v := ui.NewTester(s.view, 366, 435)
	v.SetLocale("zh-CN")
	v.Frame()
	v.Frame()
	if s.editPages.live == nil || len(s.editPages.live.state.LineStyles()) == 0 || s.editPages.live.state.LineStyles()[0].Font.Size < 18 || len(s.editPages.live.state.Replacements()) < 5 || v.HasText("插入材料标记") {
		t.Fatal("note did not use the inline editor", v.Texts())
	}
	shelfClick(t, v, "内容")
	st := &s.editPages.live.state
	st.Select(len(raw), len(raw))
	v.Type("*111*\n")
	v.Frame()
	v.Frame()
	if len(st.Replacements()) < 7 {
		t.Fatalf("emphasis did not render after leaving the line: %v", st.Replacements())
	}
	path := pocketNoteTestFile(t, s.app.project.Path, "校对规则.pdf")
	pocketNoteDropFiles(t, v, "内容", path)
	pocketNoteDropFiles(t, v, "内容", path)
	if !v.HasText("校对规则.pdf") || len(s.entry.Sources()) != 1 || len(s.book.Items) != 0 || s.entry.Text != raw+"*111*\n" {
		t.Fatal("dropped file or note changed", s.status, s.entry, v.Texts())
	}
	shelfTestImage(t, v, "note-live")
	shelfClick(t, v, "保存")
	v.Frame()
	if s.entry != nil || len(s.book.Items) != 1 || len(s.book.Items[0].Sources()) != 1 {
		t.Fatal(s.status, v.Texts())
	}
	n := s.book.Items[0]
	s.previewID = n.ID
	v.Frame()
	v.Frame()
	if !v.HasText("查看材料 校对规则.pdf") {
		t.Fatal(v.Texts())
	}
	shelfTestImage(t, v, "note-preview")
	s.editItem(n)
	v.Frame()
	pocketNoteDropFiles(t, v, "内容", pocketNoteTestFile(t, s.app.project.Path, "演示.jpg"))
	if len(s.entry.Sources()) != 2 || s.entry.Sources()[1].Kind != shelf.Image {
		t.Fatal(s.entry, v.Texts())
	}
	shelfClick(t, v, "取消")
	if len(s.book.Items[0].Sources()) != 1 {
		t.Fatal("cancel mutated stored attachment")
	}
	s.take(shelfDrag{items: shelf.Collection{n}}, shelfIntent{insert: true})
	if !strings.Contains(s.app.draft, "校对规则.pdf") || !strings.Contains(s.app.draft, "*111*") {
		t.Fatal(s.app.draft, s.status)
	}
	before := s.app.draft
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.take(shelfDrag{items: shelf.Collection{n}}, shelfIntent{insert: true})
	if !s.problem || s.app.draft != before {
		t.Fatal("missing file partially inserted")
	}
}

func TestPocketPromptDropIntoEditor(t *testing.T) {
	s, v := pocketPromptFixture(t, "检查 {{内容}}", nil)
	file := pocketNoteTestFile(t, s.app.project.Path, "参考图.jpg")
	pocketNoteDropFiles(t, v, "内容", file)
	if len(s.entry.Sources()) != 1 || s.entry.Sources()[0].Path != file || !v.HasText("参考图.jpg") {
		t.Fatal(s.status, v.Texts())
	}
	shelfClick(t, v, "保存")
	if len(s.book.Items[0].Sources()) != 1 {
		t.Fatal(s.status, v.Texts())
	}
}

func pocketNoteTestFile(t *testing.T, workspace, name string) string {
	t.Helper()
	path := filepath.Join(workspace, name)
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("note attachment"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pocketNoteDropFiles(t *testing.T, v *ui.Tester, label string, paths ...string) {
	t.Helper()
	editor, ok := v.Find(label)
	if !ok || !v.DropFiles(editor.X+editor.W/2, editor.Y+10, paths...) {
		t.Fatal("note editor did not receive files", editor, v.Texts())
	}
	v.Frame()
	v.Frame()
}
