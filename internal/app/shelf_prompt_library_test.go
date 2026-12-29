package app

import (
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfPromptLibraryExcerpt(t *testing.T) {
	full := "请根据以下三份材料\n帮我写一封发给团队成员的邮件，说明下周要做的事情和交付日期。"
	for _, tc := range []struct{ title, body, want string }{
		{"总结", "总结", ""},
		{"会议纪要", "会议纪要：\n列出结论\n和截止日期", "列出结论 和截止日期"},
		{"Review", "Review\r\nCheck assumptions.", "Check assumptions."},
		{"翻译", "翻译以下段落。", "翻译以下段落。"},
		{shelf.Preview(full, 24), full, "…" + strings.TrimPrefix(shelf.Preview(full, 112), strings.TrimSuffix(shelf.Preview(full, 24), "…"))},
	} {
		if got := promptLibraryExcerpt(tc.title, tc.body); got != tc.want {
			t.Errorf("excerpt for %q: want %q, got %q", tc.title, tc.want, got)
		}
	}
}

func promptLibraryFixture(t *testing.T) (*shelfController, shelf.Item) {
	t.Helper()
	s := shelfDesktopFixture(t)
	v := shelf.Item{Kind: shelf.Prompt, Name: "整理会议纪要", Text: "整理会议纪要\n列出待办和负责人。{{内容}}"}
	if !s.saveEntry(v.WithSources(shelf.Collection{{ID: "saved", Kind: shelf.Text, Text: "本周进展"}})) {
		t.Fatal(s.status)
	}
	return s, s.book.Items[0]
}

func TestShelfPromptLibraryLayoutAndKeyboard(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en"} {
		t.Run(locale, func(t *testing.T) {
			s, p := promptLibraryFixture(t)
			s.app.settings.locale = locale
			view := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Padding(12).Children(func() { s.itemRow(c, p) })
			}, shelfMinWidth, 160)
			apply := s.tr("套用提示词", "Apply prompt") + " " + p.Name
			for _, width := range []float32{320, shelfMinWidth, 580} {
				view.SetSize(int(width), 160)
				view.Frame()
				row, ok := view.Find(apply)
				title, titled := view.Find(p.Name)
				count, counted := view.Find(s.tr("1 项材料", "1 source"))
				more, shown := view.Find(s.tr("更多操作", "More actions"))
				if !ok || !titled || !counted || !shown || title.X+title.W > count.X || count.X+count.W > row.X+row.W ||
					row.X+row.W > more.X || more.X+more.W > width || !view.HasText("列出待办和负责人。{{内容}}") {
					t.Fatalf("width %v: %v %v %v %v, %v", width, row, title, count, more, view.Texts())
				}
			}
			view.Key(0, ui.KeyTab)
			if !view.Focused(apply) {
				t.Fatal("first tab stop must be the prompt")
			}
			view.Key(0, ui.KeyEnter)
			if !strings.Contains(s.app.draft, "本周进展") || strings.Contains(s.app.draft, shelf.Placeholder) || s.app.sending[s.app.sessionID] {
				t.Fatal(s.app.draft, s.status)
			}
		})
	}
}

func TestShelfPromptLibraryActions(t *testing.T) {
	s, p := promptLibraryFixture(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(12).Children(func() { s.itemRow(c, s.book.Items[0]) })
	}, shelfMinWidth, shelfHeight)
	shelfClick(t, view, "更多操作")
	menu := view.Menu()
	for _, option := range []string{"查看内容", "编辑", "从暂存板移除", "放入常用栏", "固定为快捷提示词"} {
		if !slices.Contains(menu, option) {
			t.Errorf("option %q missing: %v", option, menu)
		}
	}
	if err := view.ChooseMenuItem("固定为快捷提示词"); err != nil || !s.book.Items[0].Pinned {
		t.Fatal(err, s.status)
	}
	if err := view.RightClick(p.Name); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), "取消固定") {
		t.Fatal(view.Menu())
	}
	if err := view.ChooseMenuItem("编辑"); err != nil {
		t.Fatal(err)
	}
	if s.entry == nil || s.entry.ID != p.ID || s.app.draft != "" {
		t.Fatal(s.entry, s.app.draft)
	}
}

func TestShelfPromptLibraryDrag(t *testing.T) {
	s, p := promptLibraryFixture(t)
	var received shelf.Collection
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Gap(8).Padding(12).Children(func() {
			s.itemRow(c, p)
			source := ui.Box(c).Height(44).FillWidth().Label("输入材料")
			s.app.shelfSource(source, shelf.Collection{shelf.Plain("新材料")})
			target := ui.Box(c).Height(44).FillWidth().Label("接收区")
			if d, ok := ui.Drop[shelfDrag](target); ok {
				received = d.items
			}
		})
	}, shelfMinWidth, 240)
	shelfTestDrag(t, view, p.Name, p.Name)
	if s.app.draft != "" {
		t.Fatalf("dragging a prompt onto itself changed the draft: %q", s.app.draft)
	}
	shelfTestDrag(t, view, p.Name, "接收区")
	if len(received) != 1 || received[0] != p || s.app.draft != "" {
		t.Fatalf("outgoing drag: %v, draft: %q", received, s.app.draft)
	}
	shelfTestDrag(t, view, "输入材料", p.Name)
	draft := s.app.draft
	if strings.Count(draft, "本周进展") != 1 || strings.Count(draft, "新材料") != 1 ||
		strings.Index(draft, "本周进展") > strings.Index(draft, "新材料") || strings.Contains(draft, shelf.Placeholder) || s.app.sending[s.app.sessionID] {
		t.Fatal(draft, s.status)
	}
}
