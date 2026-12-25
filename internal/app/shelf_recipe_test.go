package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestShelfRecipeSaveAndDrop(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	base := shelf.Collection{
		{Kind: shelf.Message, Text: "正文与侧栏之间留 24 像素", Origin: shelf.Origin{Role: "user", Conversation: "排版要求"}},
		{Kind: shelf.Code, Language: "css", Text: "grid-template-columns: 280px 1fr;"},
	}
	if !s.collect(base, false) {
		t.Fatal(s.status)
	}
	s.question = "请按原要求检查新版，列出不一致的地方。"
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	shelfClick(t, v, "已选 2")
	shelfClick(t, v, "连同材料存为提示词")
	if s.entry == nil || len(s.entry.Sources()) != 2 || s.entry.Text != s.question {
		t.Fatal(s.entry)
	}
	s.entry.Name = "检查布局"
	v.Frame()
	shelfTestImage(t, v, "recipe")
	shelfClick(t, v, "取消附带 "+base[0].Title())
	if len(s.entry.Sources()) != 1 {
		t.Fatal(s.entry)
	}
	shelfClick(t, v, "取消")
	shelfClick(t, v, "连同材料存为提示词")
	s.entry.Name = "检查布局"
	v.Frame()
	shelfClick(t, v, "保存")
	shelfClick(t, v, "固定为快捷提示词")
	p := s.favorites()[0]
	if len(p.Sources()) != 2 {
		t.Fatal(p)
	}
	external, err := a.shelfData(shelf.Collection{p})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := external.Read(transfer.Text)
	text := string(raw)
	if err != nil || text != p.Text {
		t.Fatal("template leaked sources to an external application", text, err)
	}
	s.usePrompt(p)
	if strings.Count(a.draft, base[0].Text) != 1 || strings.Count(a.draft, base[1].Text) != 1 {
		t.Fatal("duplicate selected sources", a.draft)
	}
	s.dispose()
	a.shelf = nil
	a.draft = ""
	a.composerState = nil
	s = a.localShelf()
	defer s.dispose()
	if len(s.book.Items) != 1 || s.loadErr != nil {
		t.Fatal(s.book.Items, s.loadErr)
	}
	if !s.collect(shelf.Collection{shelf.Plain("新版间距改为 18 像素"), shelf.Plain("另一份无关草稿")}, false) {
		t.Fatal(s.status)
	}
	s.selection = s.selection[1:]
	v = ui.NewTester(s.view, shelfWidth, shelfHeight)
	shelfTestImage(t, v, "recipe-action")
	shelfTestDrag(t, v, "新版间距改为 18 像素", "套用 检查布局 · 含 2 项")
	if !strings.Contains(a.draft, p.Text) || !strings.Contains(a.draft, "排版要求") || !strings.Contains(a.draft, "新版间距") || strings.Contains(a.draft, "无关") || strings.Index(a.draft, base[1].Text) > strings.Index(a.draft, "新版间距") {
		t.Fatal(a.draft, s.status)
	}
}

func TestShelfRecipeKeepsOnlySavedReferences(t *testing.T) {
	s := shelfDesktopFixture(t)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	d := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, buf.Bytes())))
	s.take(shelfDrag{external: d}, shelfIntent{})
	m := s.selected()
	if len(m) != 1 || m[0].Asset == "" {
		t.Fatal(m, s.status)
	}
	path := s.files.path(m[0])
	if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Name: "布局复核", Text: "对比新旧布局"}.WithSources(m)) {
		t.Fatal(s.status)
	}
	s.remove(s.selection)
	s.dispose()
	s.app.shelf = nil
	s = s.app.localShelf()
	defer s.dispose()
	if len(s.book.Items) != 1 || s.files.path(s.book.Items[0].Sources()[0]) != path {
		t.Fatal(s.book.Items, s.loadErr)
	}
	checkShelfObject(t, path, buf.Bytes())
	s.previewID = s.book.Items[0].ID
	w := ui.NewTester(s.view, shelfWidth, shelfHeight)
	if s.pictures.preview.bitmap != nil || len(s.pictures.rows) > 0 {
		t.Fatal("prompt eagerly decoded attached images")
	}
	shelfClick(t, w, "查看材料 image.png")
	if p, ok := s.currentPreview(); !ok || p.ID != m[0].ID || s.pictures.preview.bitmap == nil {
		t.Fatal("lost saved image preview", p, ok)
	}
	w.Key(0, ui.KeyEscape)
	if s.previewPart != "" || s.previewID == "" || s.pictures.preview.bitmap != nil {
		t.Fatal("failed to return to recipe")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.usePrompt(s.book.Items[0])
	if !s.problem || s.app.draft != "" {
		t.Fatal("missing reference wrote a partial draft", s.status, s.app.draft)
	}
}
