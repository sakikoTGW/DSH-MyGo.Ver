package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestPocketPromptLongDraftAndOffscreenFence(t *testing.T) {
	prefix := strings.Repeat("- 检查**日期**和地点\n", 900)
	src := prefix + "~~~\n" + strings.Repeat("# 原文\n", 40) + "{"
	s, v := pocketPromptFixture(t, src, nil)
	st := &s.editPages.live.state
	shelfClick(t, v, "内容")
	st.Select(len(src), len(src))
	v.Frame()
	v.Frame()
	v.Type("{内容}}")
	v.Frame()
	if !s.editPages.live.hasSlot || v.HasText("插入材料标记") {
		t.Fatal("slot across edits not detected")
	}
	if first, _ := st.VisibleLines(); first < 910 || len(st.Replacements()) != 0 {
		t.Fatalf("expected unformatted source inside offscreen fence at line %d", first)
	}
	s.selectPocketPage("shelf")
	s.selectPocketPage("prompts")
	v.Frame()
	shelfClick(t, v, "保存")
	if s.entry != nil || s.book.Items[0].Text != src+"{内容}}" {
		t.Fatalf("lost pending draft on page change: %s", s.status)
	}
}

func pocketPromptFixture(t *testing.T, src string, items shelf.Collection) (*shelfController, *ui.Tester) {
	t.Helper()
	s := shelfDesktopFixture(t)
	s.pocket.layout = defaultPocketLayout()
	s.pocket.barTop, s.pocket.loaded = true, true
	s.selectPocketPage("prompts")
	p := (shelf.Item{ID: "draft", Kind: shelf.Prompt, Name: "校对", Text: src}).WithSources(items)
	s.book.Items = shelf.Collection{p}
	s.editItem(p)
	s.entryFocus = false
	v := ui.NewTester(s.view, 366, 435)
	v.SetLocale("zh-CN")
	v.Frame()
	v.Frame()
	return s, v
}

func TestPocketPromptLiveMarkdown(t *testing.T) {
	const src = "## 核对要点\r\n\r\n- 对照**日期**和地点\r\n~~~\r\n# **原样显示**\r\n~~~\r\n{{内容}}"
	s, v := pocketPromptFixture(t, src, nil)
	st := &s.editPages.live.state
	raw := st.Buffer.String()
	if styles := st.LineStyles(); len(styles) == 0 || styles[0].Line != 0 || styles[0].Font.Size <= st.Font.Size {
		t.Fatalf("missing heading style: %v", styles)
	}
	hidden := func() string {
		var b strings.Builder
		for _, r := range st.Replacements() {
			b.WriteString(raw[r.Start:r.End])
		}
		return b.String()
	}
	if got := hidden(); got != "## -****" || s.entry.Text != src {
		t.Fatalf("unexpected replacements %q or changed original %q", got, s.entry.Text)
	}
	shelfClick(t, v, "内容")
	pos := strings.Index(raw, "日期") + len("日")
	st.Select(pos, pos)
	v.Frame()
	v.Frame()
	if got := hidden(); got != "## -" {
		t.Fatalf("markers under caret should be editable, hidden %q", got)
	}
	v.Compose("shi", 3)
	if !st.Composing() || s.editedEntry().Text != src {
		t.Fatal("composition changed source")
	}
	v.Type("时")
	v.Frame()
	if got := s.editedEntry().Text; got != strings.Replace(src, "日期", "日时期", 1) {
		t.Fatalf("commit changed Markdown or line endings: %q", got)
	}
	v.Command("undo")
	v.Frame()
	if got := s.editedEntry().Text; got != src {
		t.Fatalf("undo: %q", got)
	}
	shelfClick(t, v, "保存")
	if s.entry != nil || s.editPages.live != nil || s.book.Items[0].Text != src {
		t.Fatal("save did not preserve the original document or release the editor")
	}
}

func TestPocketPromptTaskAndSlot(t *testing.T) {
	s, v := pocketPromptFixture(t, "- [ ] 核对日期", nil)
	shelfClick(t, v, "标记为完成")
	v.Frame()
	if s.editedEntry().Text != "- [x] 核对日期" {
		t.Fatalf("check: %q", s.entry.Text)
	}
	shelfClick(t, v, "标记为未完成")
	v.Frame()
	if s.editedEntry().Text != "- [ ] 核对日期" {
		t.Fatalf("uncheck: %q", s.entry.Text)
	}
	shelfClick(t, v, "内容")
	st := &s.editPages.live.state
	pos := len("- [ ] 核对")
	st.Select(pos, pos)
	v.Frame()
	shelfClick(t, v, "插入材料标记")
	v.Frame()
	if s.entry.Text != "- [ ] 核对{{内容}}日期" || st.Buffer.String() != s.entry.Text {
		t.Fatalf("slot: %q", s.entry.Text)
	}
}

func TestPocketPromptFileTiles(t *testing.T) {
	var items shelf.Collection
	dir := t.TempDir()
	for i := range 32 {
		items = append(items, shelf.Item{ID: fmt.Sprint(i), Kind: shelf.File, Path: filepath.Join(dir, fmt.Sprintf("规则%02d.pdf", i))})
	}
	s, v := pocketPromptFixture(t, "检查{{内容}}", items)
	if !v.HasText("规则00.pdf") || !v.HasText("规则01.pdf") || v.HasText("规则31.pdf") {
		t.Fatalf("unexpected visible files: %v", v.Texts())
	}
	for _, label := range v.Texts() {
		if strings.Contains(label, "仅保存本地路径") || strings.Contains(label, "预览 Markdown") {
			t.Fatalf("unexpected caption %q", label)
		}
	}
	x, y := shelfTestCenter(t, v, "规则00.pdf")
	v.Move(x, y)
	v.Frame()
	shelfClick(t, v, "取消附带 规则00.pdf")
	if got := s.entry.Sources(); len(got) != 31 || got[0].ID != "1" || len(s.book.Items[0].Sources()) != 32 {
		t.Fatal("removing a file should affect the draft reference only")
	}
	v.Frame()
	v.Scroll(x, y, 0, 3000)
	v.Frame()
	if last, ok := v.Find("规则31.pdf"); !ok || y < last.Y || y > last.Y+last.H {
		t.Fatalf("could not scroll to the last attachment: %v, %v", last, v.Texts())
	}
}

func TestPocketPromptSectionsKeepMarkdownBlocks(t *testing.T) {
	fence := "~~~md\n" + strings.Repeat("# 示例\n\n", 180) + "~~~\n"
	src := strings.Repeat("- [ ] 报名材料\n", 300) + "\n" + fence + "\n## 结果\n"
	sections := promptSections(src)
	if len(sections) < 3 || strings.Join(sections, "") != src {
		t.Fatal("expected lossless paging")
	}
	for _, part := range sections {
		if strings.Count(part, "~~~") == 1 {
			t.Fatal("split a fenced code block")
		}
	}
	if len(promptSections(src+"\n[来源]: https://example.org")) != 1 {
		t.Fatal("split a reference definition from its document")
	}
}
