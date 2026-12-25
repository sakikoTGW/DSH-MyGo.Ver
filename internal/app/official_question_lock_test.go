package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func questionLockedFixture(t *testing.T, multi bool) (*desktop, *interaction, *ui.Tester, *int) {
	t.Helper()
	payload, err := json.Marshal([]map[string]any{{
		"id": "scope", "header": "验收范围", "question": "先验证哪一部分？", "multiSelect": multi,
		"options": []map[string]string{{"label": "已有选择"}, {"label": "另一项"}},
	}, {"id": "notes", "question": "还有什么补充？"}})
	if err != nil {
		t.Fatal(err)
	}
	p := questionInteraction("question-locked", payload)
	a := &desktop{sessionID: "question-locked", pending: map[string]*interaction{"question-locked": p}}
	submissions := 0
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			a.questionFormCardView(c, p, func() { submissions++ })
		})
	}, 620, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	return a, p, view, &submissions
}

// Official QuestionComposer.tsx:210-216,580,661,675 freezes both answer
// surfaces; :505,514 also disables collapse and dismissal while busy.
func TestQuestionSubmittingLocksDraftAndHeader(t *testing.T) {
	for _, multi := range []bool{false, true} {
		name := "single"
		if multi {
			name = "multi"
		}
		t.Run(name, func(t *testing.T) {
			_, p, view, submissions := questionLockedFixture(t, multi)
			if err := view.Click("补充回答"); err != nil {
				t.Fatal(err)
			}
			view.TypeKey(0, ui.KeyA, "发送前草稿")
			p.Questions[0].Options[0].Selected = true
			p.Submitting = true
			view.Frame()
			// A field focused before submission must freeze too; disabling only
			// pointer input would still allow keyboard edits at this focus.
			view.TypeKey(0, ui.KeyB, "不能插入")
			view.Key(0, ui.KeyBackspace)
			view.Key(ui.Shift, ui.KeyEnter)
			view.Key(0, ui.KeyEnter)
			for _, target := range []string{"另一项", "补充回答", "下一题", "收起问题卡片", "收起问题面板", "跳过"} {
				// Disabled controls may be rejected by the tester before dispatch;
				// their observable draft/page state must remain unchanged either way.
				_ = view.Click(target)
				view.Frame()
			}
			q := &p.Questions[0]
			if q.Custom != "发送前草稿" || !q.Options[0].Selected || q.Options[1].Selected || q.Skipped || p.Page != 0 || p.Hidden || p.Minimized || *submissions != 0 {
				t.Fatalf("sending draft changed: custom=%q selected=%v/%v page=%d hidden=%v minimized=%v submits=%d", q.Custom, q.Options[0].Selected, q.Options[1].Selected, p.Page, p.Hidden, p.Minimized, *submissions)
			}
			writeQuestionRound40Image(t, "question-submitting-"+name+".png", view)
			// An error/continued reply re-enables the same draft, rather than
			// permanently freezing controls after the first send attempt.
			p.Submitting = false
			view.Frame()
			if err := view.Click("补充回答"); err != nil {
				t.Fatal(err)
			}
			view.Key(ui.Cmd, ui.KeyA)
			view.TypeKey(0, ui.KeyC, "重新编辑")
			if q.Custom != "重新编辑" {
				t.Fatalf("field did not unlock: %q", q.Custom)
			}
			if err := view.Click("另一项"); err != nil {
				t.Fatal(err)
			}
			if !q.Options[1].Selected || (!multi && p.Page != 1) || (multi && p.Page != 0) {
				t.Fatalf("choice did not unlock: selected=%v page=%d", q.Options[1].Selected, p.Page)
			}
		})
	}
}

// Official QuestionComposer.tsx:551-553 uses MarkdownText for detail;
// overflowing descriptions remain fully readable through their disclosure.
func TestQuestionFullDetailAndDescriptionScroll(t *testing.T) {
	a, p, _, _ := questionLockedFixture(t, false)
	p.Questions[0].Detail = "## 详情标题\n\n" + strings.Repeat("这是需要完整阅读的详情段落。\n\n", 10) + "详情末尾标记"
	p.Questions[0].Options[0].Description = "描述第一行\n描述第二行\n描述第三行\n描述末尾标记"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() { a.questionFormCardView(c, p, func() {}) })
	}, 620, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText("详情标题") || view.HasText("## 详情标题") {
		t.Fatalf("detail not rendered as Markdown: %q", view.Texts())
	}
	writeQuestionRound40Image(t, "question-full-detail-top.png", view)
	view.Scroll(300, 220, 0, 10000)
	view.Frame()
	for _, text := range []string{"详情末尾标记", "描述末尾标记", "补充回答", "跳过"} {
		if !view.HasText(text) {
			t.Fatalf("scroll lost full answer copy %q: %q", text, view.Texts())
		}
	}
	if box, ok := view.Find("详情末尾标记"); !ok || box.Y < 20 || box.Y+box.H > 470 {
		t.Fatalf("detail beyond old six-line cap cannot be reached by scrolling: %+v found=%v", box, ok)
	}
	if err := view.Click("展开"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if box, ok := view.Find("描述第一行\n描述第二行\n描述第三行\n描述末尾标记"); !ok || box.H < 80 {
		t.Fatalf("expanded four-line description was truncated: %+v found=%v", box, ok)
	}
	writeQuestionRound40Image(t, "question-full-detail-scrolled.png", view)
}

func writeQuestionRound40Image(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_INTERACTION_ROUND40_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("native question screenshot: %s", path)
}
