package app

import (
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfLibraryCompactHeader(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en"} {
		t.Run(locale, func(t *testing.T) {
			s := shelfDesktopFixture(t)
			s.app.settings.locale = locale
			if !s.collect(shelf.Collection{shelf.Plain("Alpha"), shelf.Plain("Beta")}, false) {
				t.Fatal(s.status)
			}
			s.status = ""
			v := ui.NewTester(s.view, 320, shelfMinHeight)
			v.SetLocale(locale)
			v.Frame()
			summary := s.tr("已选 2", "2 selected")
			search := s.tr("搜索", "Search")
			field := s.tr("搜索内容和来源", "Search items and sources")
			if v.HasText(field) {
				t.Fatal("expanded search at rest")
			}
			for _, name := range []string{s.pocketCloseLabel(), summary, search, s.tr("新建", "New")} {
				b, ok := v.Find(name)
				if !ok || b.W < 18 || b.X < 0 || b.X+b.W > 320.1 {
					t.Fatalf("invalid target %q %v: %v", name, b, v.Texts())
				}
			}
			shelfClick(t, v, search)
			v.Frame()
			if !v.Focused(field) {
				t.Fatalf("search needs another click: %v", v.Texts())
			}
			v.SetClipboard("Alpha")
			v.Key(ui.Cmd, ui.KeyV)
			if len(s.visibleItems()) != 1 || len(s.selection) != 2 {
				t.Fatal("search changed selection")
			}
			shelfClick(t, v, s.tr("关闭搜索", "Close search"))
			if s.searchOpen || len(s.visibleItems()) != 2 || len(s.selection) != 2 {
				t.Fatal("closing search lost items")
			}
			shelfClick(t, v, summary)
			if !s.review {
				t.Fatal("selection is no longer reviewable")
			}
		})
	}
}
