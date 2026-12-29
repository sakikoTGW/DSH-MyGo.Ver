package app

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfMaterialContextAndSearch(t *testing.T) {
	s := shelfDesktopFixture(t)
	origin := shelf.Origin{Conversation: "发布计划", Session: "private-session-id", Role: "assistant", Turn: 12}
	alias := shelf.Item{Kind: shelf.File, Name: "交付包", Path: filepath.Join(s.app.project.Path, "release-v2.zip")}
	for _, tc := range []struct {
		item shelf.Item
		want string
	}{
		{shelf.Plain("一条原句"), ""},
		{shelf.Item{Kind: shelf.Text, Name: "标题重复", Text: "标题重复"}, ""},
		{shelf.Item{Kind: shelf.Text, Name: "检查清单", Text: "保留设置"}, "保留设置"},
		{shelf.Item{Kind: shelf.Code, Text: "return true", Language: "go"}, "go"},
		{shelf.Item{Kind: shelf.Message, Text: "发布计划", Origin: origin}, "第 12 轮 · 助手"},
		{alias, alias.Path},
	} {
		if _, got := s.materialDetail(tc.item, tc.item.Title()); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.item.Title(), got, tc.want)
		}
	}
	s.book.Items = shelf.Collection{
		{ID: "msg", Kind: shelf.Message, Text: "先验收", Origin: origin, Pinned: true},
		{ID: "plain", Kind: shelf.Text, Text: "随手记"},
	}
	for _, query := range []string{"助手", "第 12 轮", " Assistant ", "turn 12", "发布计划"} {
		s.search = query
		if rows := s.visibleItems(); len(rows) != 1 || rows[0].ID != "msg" {
			t.Fatalf("source query %q returned %v", query, rows)
		}
	}
	s.search = origin.Session
	if len(s.visibleItems()) != 0 {
		t.Fatal("private session ID appeared in search")
	}
}

func TestShelfMaterialLayoutIsStable(t *testing.T) {
	s := shelfDesktopFixture(t)
	pic := shelf.Item{ID: "pic", Kind: shelf.Image, Name: "屏幕预览.png"}
	file := shelf.Item{ID: "file", Kind: shelf.File, Path: filepath.Join(s.app.project.Path, strings.Repeat("release-", 10)+"v1.0.zip")}
	msg := shelf.Item{ID: "msg", Kind: shelf.Message, Text: "核对一下这句话", Pinned: true, Origin: shelf.Origin{Session: "session-a", Conversation: "发布记录"}}
	s.book.Items = shelf.Collection{pic, file, msg}
	s.pictures.remember(shelfPicture{id: pic.ID}, false)
	v := ui.NewTester(func(c *ui.Context) {
		s.pictures.visible = 0
		ui.Column(c).Fill().Children(func() {
			for _, item := range s.book.Items {
				s.itemRow(c.Key(item.ID), item)
			}
		})
	}, shelfMinWidth, shelfMinHeight)
	position := func(label string) ui.Rect {
		t.Helper()
		r, ok := v.Find(label)
		if !ok || r.X < 0 || r.W <= 0 || r.X+r.W > shelfMinWidth {
			t.Fatalf("invalid bounds for %q: %+v in %v", label, r, v.Texts())
		}
		return r
	}
	beforePic, beforeFile := position(pic.Title()), position(file.Title())
	s.pictures.forget([]string{pic.ID})
	s.pictures.remember(shelfPicture{id: pic.ID, bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 50)))}, false)
	s.toggle(file.ID)
	s.toggle(pic.ID)
	v.Frame()
	if position(pic.Title()) != beforePic || position(file.Title()) != beforeFile {
		t.Fatal("selection or thumbnail completion moved the contents")
	}
	if position("1").Y < position("2").Y {
		t.Fatal("selection numbers followed display order")
	}
	position("取消选择 " + pic.Title())
	s.tab = shelfPinned
	v.Frame()
	position("回到来源对话 " + msg.Title())
	s.app.settings.locale = "en"
	v.Frame()
	position("Open source conversation " + msg.Title())
	position("More actions")
}
