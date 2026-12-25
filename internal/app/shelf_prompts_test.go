package app

import (
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfFavoriteDirectDrop(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	v.Key(ui.Cmd, ui.KeyN)
	if s.entry == nil {
		t.Fatal(v.Texts())
	}
	s.entry.Name = "拆成验收步骤"
	s.entry.Text = "把输入整理成可核对的清单。"
	v.Frame()
	shelfClick(t, v, "插入材料标记")
	if !strings.Contains(s.entry.Text, shelf.Placeholder) {
		t.Fatal(s.entry.Text, v.Texts())
	}
	shelfClick(t, v, "保存")
	shelfClick(t, v, "固定为快捷提示词")
	if len(s.favorites()) != 1 {
		t.Fatal(s.status)
	}
	extra := shelf.Item{Kind: shelf.Message, Text: "调整窄屏间距", Origin: shelf.Origin{Conversation: "页面布局", Role: "user"}}
	if !s.collect(shelf.Collection{extra, shelf.Plain("无关片段")}, false) {
		t.Fatal(s.status)
	}
	s.selection = s.selection[1:]
	v.Frame()
	shelfTestImage(t, v, "quick-prompt")
	shelfTestDrag(t, v, extra.Title(), "套用 拆成验收步骤")
	if !strings.Contains(a.draft, extra.Text) || !strings.Contains(a.draft, "页面布局") || !strings.Contains(a.draft, "可核对") || strings.Contains(a.draft, "无关") || strings.Contains(a.draft, shelf.Placeholder) || len(s.selection) != 1 {
		t.Fatal(a.draft, s.selection, s.status)
	}
	s.dispose()
	a.shelf = nil
	restored := a.localShelf()
	defer restored.dispose()
	if len(restored.favorites()) != 1 || len(restored.book.Items) != 1 {
		t.Fatal(restored.book.Items)
	}
}

func TestShelfFavoriteLimitAndPendingEdits(t *testing.T) {
	s := shelfDesktopFixture(t)
	for i := 0; i <= shelfFavoriteLimit; i++ {
		if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Name: fmt.Sprint(i), Text: "检查问题"}) {
			t.Fatal(s.status)
		}
		s.pin(s.book.Items[0])
	}
	if !s.problem || s.book.Items[0].Pinned || len(s.favorites()) != shelfFavoriteLimit {
		t.Fatal(s.book.Items)
	}
	s.editPrompt("首个提示词")
	s.entry.Text = "输入了一半"
	s.take(shelfDrag{items: shelf.Collection{shelf.Plain("新片段")}}, shelfIntent{makePrompt: true})
	if !s.problem || s.entry.Text != "输入了一半" {
		t.Fatal(s.entry, s.status)
	}
	s.releaseViews()
	if s.entry == nil || s.entry.Text != "输入了一半" {
		t.Fatal("editor lost on close")
	}
}
