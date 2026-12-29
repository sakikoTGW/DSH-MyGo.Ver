package app

import (
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfActionsPromptPickerKeepsSelectionAndQuestion(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en"} {
		t.Run(locale, func(t *testing.T) {
			s := shelfDesktopFixture(t)
			s.app.settings.locale = locale
			if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Name: "检查顺序", Text: "逐项检查以下内容。"}) ||
				!s.collect(shelf.Collection{shelf.Plain("第一份材料"), shelf.Plain("第二份材料")}, false) {
				t.Fatal(s.status)
			}
			slices.Reverse(s.selection)
			order := slices.Clone(s.selection)
			s.app.draft, s.question = "先保留这句", "还有一个问题"
			pick := s.tr("选择提示词", "Choose prompt")
			actions := s.tr("快捷操作", "Actions")
			compare := s.tr("对比", "Compare")
			insert := s.tr("放入草稿", "Insert")
			v := ui.NewTester(s.view, shelfMinWidth, shelfMinHeight)
			for _, review := range []bool{false, true} {
				s.review = review
				v.Frame()
				var right float32
				for _, name := range []string{pick, compare, actions} {
					box, ok := v.Find(name)
					if !ok || box.W <= 0 || box.X < right || box.X+box.W > shelfMinWidth || box.Y+box.H > shelfMinHeight {
						t.Fatalf("invalid %q at %v in %v", name, box, v.Texts())
					}
					right = box.X + box.W
				}
				shelfClick(t, v, pick)
				if s.tab != shelfPrompts || s.review || !v.HasText("检查顺序") || !v.HasText(insert) || v.HasText(pick) || v.HasText(actions) || v.HasText(compare) {
					t.Fatal(v.Texts())
				}
				if !slices.Equal(s.selection, order) || s.app.draft != "先保留这句" || s.question != "还有一个问题" {
					t.Fatal(s.selection, s.app.draft, s.question)
				}
				if !review {
					s.openPocket("shelf")
				}
			}
			shelfClick(t, v, "检查顺序")
			draft := s.app.draft
			if !strings.Contains(draft, "先保留这句") || !strings.Contains(draft, "逐项检查") ||
				!strings.Contains(draft, "第二份材料") || strings.Index(draft, "第二份材料") >= strings.Index(draft, "第一份材料") ||
				s.question != "还有一个问题" || s.app.sending[s.app.sessionID] {
				t.Fatal(draft, s.question)
			}
		})
	}
}

func TestShelfActionsMenuAndPendingQuestion(t *testing.T) {
	s := shelfDesktopFixture(t)
	if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Name: "核对清单", Text: "请逐条核对。"}) {
		t.Fatal(s.status)
	}
	s.pin(s.book.Items[0])
	if !s.collect(shelf.Collection{shelf.Plain("一份材料")}, false) {
		t.Fatal(s.status)
	}
	s.question = "问题只写了一半"
	v := ui.NewTester(s.view, shelfMinWidth, shelfMinHeight)
	for _, name := range []string{"总结", "翻译", "解释", "对比", "核对清单"} {
		if v.HasText(name) {
			t.Fatal(v.Texts())
		}
	}
	shelfClick(t, v, "快捷操作")
	for _, name := range []string{"总结", "翻译", "解释", "对比", "套用 核对清单"} {
		if !slices.Contains(v.Menu(), name) {
			t.Fatalf("missing %s in %v", name, v.Menu())
		}
	}
	if err := v.ChooseMenuItem("套用 核对清单"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.app.draft, "请逐条核对") || !strings.Contains(s.app.draft, "一份材料") ||
		s.question != "问题只写了一半" || s.app.sending[s.app.sessionID] {
		t.Fatal(s.app.draft, s.question)
	}
	s.clearSelection()
	v.Frame()
	if v.HasText("选择提示词") || v.HasText("快捷操作") || !v.HasText("放入草稿") || s.question != "问题只写了一半" {
		t.Fatal(v.Texts(), s.question)
	}
	shelfClick(t, v, "放入草稿")
	if s.question != "" || slices.Contains(v.Texts(), "放入草稿") || !strings.Contains(s.app.draft, "问题只写了一半") {
		t.Fatal(s.app.draft, s.question, v.Texts())
	}
}

func TestShelfActionsDragWithoutSelection(t *testing.T) {
	s := shelfDesktopFixture(t)
	if !s.collect(shelf.Collection{shelf.Plain("只拖动这条")}, false) {
		t.Fatal(s.status)
	}
	s.clearSelection()
	v := ui.NewTester(s.view, shelfMinWidth, shelfMinHeight)
	if v.HasText("放入草稿") || v.HasText("翻译") {
		t.Fatal(v.Texts())
	}
	shelfTestDrag(t, v, "只拖动这条", "翻译")
	if !strings.Contains(s.app.draft, "请将以下内容翻译") || strings.Count(s.app.draft, "只拖动这条") != 1 ||
		v.HasText("翻译") || slices.Contains(v.Texts(), "放入草稿") || s.app.sending[s.app.sessionID] {
		t.Fatal(s.app.draft, v.Texts())
	}
}

func TestShelfActionsCancelDragKeepsSelectionAndDraft(t *testing.T) {
	s := shelfDesktopFixture(t)
	if !s.collect(shelf.Collection{shelf.Plain("保留这条")}, false) {
		t.Fatal(s.status)
	}
	s.question, s.app.draft = "还没写完", "原草稿"
	v := ui.NewTester(s.view, shelfMinWidth, shelfMinHeight)
	x, y := shelfTestCenter(t, v, "保留这条")
	v.Press(x, y)
	v.Move(x+8, y)
	for _, label := range []string{"总结", "翻译", "解释", "对比"} {
		if !v.HasText(label) {
			t.Fatal(v.Texts())
		}
	}
	v.Move(-5, -5)
	v.Release(-5, -5)
	v.Frame()
	if v.HasText("翻译") || !v.HasText("选择提示词") || len(s.selection) != 1 || s.question != "还没写完" || s.app.draft != "原草稿" {
		t.Fatal(v.Texts(), s.selection, s.question, s.app.draft)
	}
}

func TestShelfActionsDragFromReview(t *testing.T) {
	s := shelfDesktopFixture(t)
	if !s.collect(shelf.Collection{shelf.Plain("第一条材料"), shelf.Plain("第二条材料")}, false) {
		t.Fatal(s.status)
	}
	s.review, s.question = true, "稍后补充"
	order := slices.Clone(s.selection)
	v := ui.NewTester(s.view, shelfMinWidth, shelfMinHeight)
	shelfTestDrag(t, v, "预览 第一条材料", "解释")
	draft := s.app.draft
	if !strings.Contains(draft, "请用通俗的语言解释") || !strings.Contains(draft, "第一条材料") || strings.Contains(draft, "第二条材料") {
		t.Fatal(draft)
	}
	shelfTestDrag(t, v, "复制全部", "总结")
	if !strings.Contains(s.app.draft, "请总结") || strings.Count(s.app.draft, "第一条材料") != 2 || strings.Count(s.app.draft, "第二条材料") != 1 ||
		s.question != "稍后补充" || !slices.Equal(order, s.selection) || s.app.sending[s.app.sessionID] {
		t.Fatal(s.app.draft, s.selection, s.question)
	}
}
