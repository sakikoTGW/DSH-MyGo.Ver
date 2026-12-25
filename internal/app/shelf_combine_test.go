package app

import (
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfCombineAtMessage(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	a.draft = "待续"
	m := transcriptMessage{ID: "m1", Role: "assistant", Text: "这两个框需要并排"}
	ref := shelf.Item{Kind: shelf.Text, ID: "doc1", Text: "参考图 A"}
	prompt := shelf.Item{Kind: shelf.Prompt, Text: "按以下内容核对 {{内容}} 并列出原因", Name: "核对间距"}.WithSources(shelf.Collection{ref})
	s.gather(shelfDrag{items: shelf.Collection{shelf.Plain("无关选中项")}})
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Padding(36).Gap(12).Children(func() {
			appText(c, m.Text)
			a.messageActions(c, m, 16)
			b := ui.ButtonBase(c).Size(130, 36).Label("核对间距")
			a.shelfSource(b, shelf.Collection{prompt})
			a.shelfCodeAction(c, m, "css", "display: grid")
		})
	}, 680, 310)
	x, y := shelfTestCenter(t, v, "核对间距")
	v.Press(x, y)
	v.Move(x+9, y)
	x, y = shelfTestCenter(t, v, "暂存消息")
	v.Move(x, y)
	v.Move(x+1, y)
	v.Frame()
	if !v.HasText("用提示词准备草稿 · 核对间距") || a.draft != "待续" {
		t.Fatal("no preview or edited before dropping", v.Texts(), a.draft)
	}
	shelfTestImage(t, v, "combine-prompt")
	if hint, ok := v.Find("用提示词准备草稿 · 核对间距"); !ok || hint.X <= x {
		t.Fatal("hover hint should leave source text clear", hint)
	}
	v.Release(x+1, y)
	v.Frame()
	if !strings.Contains(a.draft, "待续") || !strings.Contains(a.draft, "参考图 A") || !strings.Contains(a.draft, "按以下内容核对") || !strings.Contains(a.draft, "并列出原因") || strings.Count(a.draft, m.Text) != 1 || strings.Contains(a.draft, "无关选中项") || strings.Contains(a.draft, shelf.Placeholder) || len(s.selection) != 1 {
		t.Fatal(a.draft, s.status)
	}
	a.setComposerDraftText("")
	shelfTestDrag(t, v, "暂存代码", "暂存消息")
	if !strings.Contains(a.draft, "display: grid") || strings.Count(a.draft, m.Text) != 1 || len(s.book.Items) != 1 {
		t.Fatal(a.draft, s.status)
	}
	before := a.draft
	shelfTestDrag(t, v, "暂存消息", "暂存消息")
	if a.draft != before {
		t.Fatal("drop back on source must cancel")
	}
}

func TestShelfCombineDuplicateAndPromptSources(t *testing.T) {
	s := shelfDesktopFixture(t)
	v := shelf.Item{Kind: shelf.Message, Text: "only once", Origin: s.app.shelfOrigin()}
	s.gather(shelfDrag{items: shelf.Collection{shelf.Plain("first"), v}})
	s.combineHere(v, shelfDrag{items: s.selected()})
	if strings.Count(s.app.draft, v.Text) != 1 || strings.Index(s.app.draft, "first") > strings.Index(s.app.draft, v.Text) {
		t.Fatal(s.app.draft)
	}
	s.app.setComposerDraftText("")
	p := shelf.Item{Kind: shelf.Prompt, Text: "Check", Name: "Review"}.WithSources(s.selected())
	s.combineHere(v, shelfDrag{items: shelf.Collection{p}})
	if strings.Count(s.app.draft, v.Text) != 1 || !strings.Contains(s.app.draft, "Check") {
		t.Fatal(s.app.draft)
	}
}
