package app

import (
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

const questionCopyParity61Title = "请根据当前工作区的实际改动安排验证顺序，保留已有草稿并说明需要再次确认的内容。"
const questionCopyParity61Description = "先检查用户能够看到的操作结果，再验证键盘操作与草稿保留，最后核对截图中的完整说明。"

type questionCopyParity61Fixture struct {
	pending   *interaction
	view      *ui.Tester
	responses int
	padding   float32
}

func newQuestionCopyParity61Fixture(t *testing.T, width int, title, description string) *questionCopyParity61Fixture {
	t.Helper()
	f := &questionCopyParity61Fixture{padding: 24}
	raw, err := json.Marshal([]map[string]any{
		{"id": "scope", "header": "问题文案验收", "question": title, "options": []map[string]string{{"label": "按当前顺序执行", "description": description}, {"label": "重新安排"}}},
		{"id": "notes", "header": "第二道问题", "question": title, "options": []map[string]string{{"label": "保留验收记录", "description": description}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.pending = questionInteraction("question-copy-parity61", raw)
	a := &desktop{sessionID: f.pending.ID}
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24, f.padding).Children(func() {
			a.questionFormCardView(c, f.pending, func() { f.responses++ })
		})
	}, width, 760)
	f.view.SetLocale("zh-CN")
	f.settle(t)
	return f
}

func (f *questionCopyParity61Fixture) settle(t *testing.T) {
	t.Helper()
	// A missing committed width may take one follow-up build. Never advance
	// wall-clock time or hide a view that continuously invalidates itself.
	for range 3 {
		f.view.Frame()
	}
	if f.view.FramePending() {
		t.Fatal("question copy did not settle after the bounded layout follow-up")
	}
}

func questionCopyParity61Buttons(view *ui.Tester, label string) []ui.AccessInfo {
	var buttons []ui.AccessInfo
	for _, control := range view.AccessAll() {
		if control.Role == ui.RoleButton && control.Name == label {
			buttons = append(buttons, control)
		}
	}
	return buttons
}

func (f *questionCopyParity61Fixture) button(t *testing.T, label string, index int) ui.AccessInfo {
	t.Helper()
	buttons := questionCopyParity61Buttons(f.view, label)
	if index >= len(buttons) {
		t.Fatalf("missing copy action %q at %d; got %d; access=%v", label, index, len(buttons), f.view.AccessAll())
	}
	return buttons[index]
}

func (f *questionCopyParity61Fixture) click(t *testing.T, label string, index int) {
	t.Helper()
	button := f.button(t, label, index)
	f.view.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	f.settle(t)
}

func (f *questionCopyParity61Fixture) focus(t *testing.T, label string, index int) {
	t.Helper()
	for range 40 {
		if f.button(t, label, index).Focused {
			return
		}
		f.view.Key(0, ui.KeyTab)
	}
	t.Fatalf("Tab did not reach copy action %q at %d", label, index)
}

func (f *questionCopyParity61Fixture) footer(t *testing.T) ui.Rect {
	t.Helper()
	bounds := f.button(t, "跳过", 0).Bounds
	if bounds.Y < 0 || bounds.Y+bounds.H > 760 {
		t.Fatalf("copy disclosure moved the footer outside the viewport: %+v", bounds)
	}
	return bounds
}

func questionCopyParity61Image(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_QUESTION_COPY61_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".png")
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
	t.Logf("native question copy screenshot: %s", path)
}

// The official 3/2-line budgets show in full until they actually overflow;
// overflowing title/description copy then leaves 2/1 lines beside a 24px control.
func TestQuestionCopyParity61Disclosure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{{"narrow", 440}, {"wide", 900}} {
		t.Run(tc.name, func(t *testing.T) {
			title := strings.Repeat(questionCopyParity61Title, 5)
			description := strings.Repeat(questionCopyParity61Description, 4)
			f := newQuestionCopyParity61Fixture(t, tc.width, title, description)
			if len(questionCopyParity61Buttons(f.view, "展开")) != 2 || len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
				t.Fatalf("soft-wrapped question and description need separate compact disclosures: %v", f.view.AccessAll())
			}
			questionBounds, ok := f.view.Find(title)
			if !ok {
				t.Fatal("question title lost its full accessible text")
			}
			titleToggle := f.button(t, "展开", 0).Bounds
			descriptionToggle := f.button(t, "展开", 1).Bounds
			for _, bounds := range []ui.Rect{titleToggle, descriptionToggle} {
				if math.Abs(float64(bounds.W-24)) > .5 || math.Abs(float64(bounds.H-24)) > .5 {
					t.Fatalf("copy control is not the compact 24px chevron: %+v", bounds)
				}
			}
			if titleToggle.Y < questionBounds.Y+20 || titleToggle.Y > questionBounds.Y+45 {
				t.Fatalf("overflowing title control must sit beside the second visible line: title=%+v toggle=%+v", questionBounds, titleToggle)
			}
			descriptionBounds, ok := f.view.Find(description)
			if !ok || math.Abs(float64(descriptionToggle.Y-descriptionBounds.Y)) > 5 {
				t.Fatalf("overflowing description control must sit beside its first visible line: copy=%+v toggle=%+v", descriptionBounds, descriptionToggle)
			}
			compactFooter := f.footer(t)
			questionCopyParity61Image(t, tc.name+"-compact", f.view)
			f.click(t, "展开", 0)
			if len(questionCopyParity61Buttons(f.view, "收起")) != 1 || len(questionCopyParity61Buttons(f.view, "展开")) != 1 {
				t.Fatal("expanding the question changed the option's disclosure")
			}
			expandedToggle := f.button(t, "收起", 0).Bounds
			fullTitle, _ := f.view.Find(title)
			if expandedToggle.Y < fullTitle.Y+fullTitle.H-2 {
				t.Fatalf("expanded title's control did not move below the full text: title=%+v toggle=%+v", fullTitle, expandedToggle)
			}
			f.footer(t)
			questionCopyParity61Image(t, tc.name+"-expanded", f.view)
			f.click(t, "收起", 0)
			if restored := f.footer(t); math.Abs(float64(restored.Y-compactFooter.Y)) > 1 {
				t.Fatalf("collapsing the question did not restore the compact layout: before=%+v after=%+v", compactFooter, restored)
			}
			questionCopyParity61Image(t, tc.name+"-recollapsed", f.view)
			f.click(t, "展开", 1)
			fullDescription, ok := f.view.Find(description)
			if !ok {
				t.Fatal("expanded description lost its full accessible text")
			}
			if below := f.button(t, "收起", 0).Bounds; below.Y < fullDescription.Y+fullDescription.H-2 {
				t.Fatalf("expanded description's control did not take its own bottom line: copy=%+v toggle=%+v", fullDescription, below)
			}
			f.footer(t)
			questionCopyParity61Image(t, tc.name+"-description-expanded", f.view)
			f.click(t, "收起", 0)
		})
	}
}

func TestQuestionCopyParity61BudgetsAndResize(t *testing.T) {
	t.Run("exact-budget", func(t *testing.T) {
		title, description := "第一行问题。\n第二行问题。\n第三行问题。", "第一行说明。\n第二行说明。"
		f := newQuestionCopyParity61Fixture(t, 900, title, description)
		if len(questionCopyParity61Buttons(f.view, "展开"))+len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
			t.Fatal("copy within the three/two-line budget acquired an unnecessary disclosure")
		}
		for text, height := range map[string]float32{title: 66, description: 40} {
			bounds, ok := f.view.Find(text)
			if !ok || math.Abs(float64(bounds.H-height)) > 1 {
				t.Fatalf("copy within its full budget was clipped: got=%+v wantHeight=%v", bounds, height)
			}
		}
		questionCopyParity61Image(t, "short-copy-no-toggle", f.view)
	})
	t.Run("soft-wrap-resize", func(t *testing.T) {
		f := newQuestionCopyParity61Fixture(t, 1040, strings.Repeat(questionCopyParity61Title, 2), strings.Repeat(questionCopyParity61Description, 2))
		if len(questionCopyParity61Buttons(f.view, "展开")) != 0 {
			t.Fatal("wide copy within its budget was folded")
		}
		f.view.SetSize(440, 760)
		f.settle(t)
		if len(questionCopyParity61Buttons(f.view, "展开")) != 2 {
			t.Fatal("narrowing the viewport did not disclose the two genuinely overflowing fields")
		}
		f.footer(t)
		f.view.SetSize(1040, 760)
		f.settle(t)
		if len(questionCopyParity61Buttons(f.view, "展开"))+len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
			t.Fatal("widening the viewport retained unnecessary disclosures")
		}
		// Parent layout changes can change text width without resizing the window.
		f.padding = 320
		f.settle(t)
		if len(questionCopyParity61Buttons(f.view, "展开")) != 2 {
			t.Fatal("a narrower committed parent box was ignored")
		}
		f.padding = 24
		f.settle(t)
		if len(questionCopyParity61Buttons(f.view, "展开")) != 0 {
			t.Fatal("restoring the committed parent width left stale copy controls")
		}
	})
}

func TestQuestionCopyParity61StateLifetime(t *testing.T) {
	f := newQuestionCopyParity61Fixture(t, 900, strings.Repeat(questionCopyParity61Title, 5), strings.Repeat(questionCopyParity61Description, 4))
	f.click(t, "展开", 0)
	f.click(t, "收起问题卡片", 0)
	f.click(t, "展开问题卡片", 0)
	if len(questionCopyParity61Buttons(f.view, "收起")) != 1 {
		t.Fatal("minimizing and restoring the same page discarded its expanded copy")
	}
	f.click(t, "下一题", 0)
	if f.pending.Page != 1 || len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
		t.Fatal("the next question inherited expanded copy")
	}
	f.click(t, "上一题", 0)
	if f.pending.Page != 0 || len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
		t.Fatal("returning to an earlier page restored stale expansion")
	}
	f.click(t, "展开", 0)
	replacement := *f.pending
	f.pending = &replacement
	f.settle(t)
	if len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
		t.Fatal("a replacement request object with the same ID inherited expanded copy")
	}
	f.click(t, "展开", 0)
	f.click(t, "收起问题卡片", 0)
	f.pending.Page = 1
	f.settle(t)
	f.pending.Page = 0
	f.settle(t)
	f.click(t, "展开问题卡片", 0)
	if len(questionCopyParity61Buttons(f.view, "收起")) != 0 {
		t.Fatal("page changes while the whole card was minimized retained old expansion")
	}
}

type questionCopyParity61AnswerState struct {
	page                int
	submitting, engaged bool
	continued           bool
	responses           int
	custom              []string
	selected            [][]bool
	skipped             []bool
}

func (f *questionCopyParity61Fixture) answers() questionCopyParity61AnswerState {
	p := f.pending
	state := questionCopyParity61AnswerState{page: p.Page, submitting: p.Submitting, engaged: p.Engaged, continued: p.Continued, responses: f.responses}
	for _, question := range p.Questions {
		state.custom = append(state.custom, question.Custom)
		state.skipped = append(state.skipped, question.Skipped)
		choices := make([]bool, len(question.Options))
		for i, option := range question.Options {
			choices[i] = option.Selected
		}
		state.selected = append(state.selected, choices)
	}
	return state
}

func TestQuestionCopyParity61ToggleDoesNotAnswer(t *testing.T) {
	for _, multi := range []bool{false, true} {
		kind := "single"
		if multi {
			kind = "multi"
		}
		for _, gesture := range []string{"click", "enter", "space"} {
			t.Run(kind+"-"+gesture, func(t *testing.T) {
				f := newQuestionCopyParity61Fixture(t, 900, strings.Repeat(questionCopyParity61Title, 5), strings.Repeat(questionCopyParity61Description, 4))
				f.pending.Questions[0].MultiSelect = multi
				f.pending.Questions[0].Custom = "保留当前页草稿"
				f.pending.Questions[1].Custom = "保留后页草稿"
				f.pending.Questions[0].Options[1].Selected = true
				f.settle(t)
				for _, submitting := range []bool{false, true} {
					f.pending.Submitting = submitting
					f.settle(t)
					before := f.answers()
					for _, copyIndex := range []int{0, 1} {
						if gesture == "click" {
							f.click(t, "展开", copyIndex)
						} else {
							f.focus(t, "展开", copyIndex)
							key := ui.KeyEnter
							if gesture == "space" {
								key = ui.KeySpace
							}
							f.view.Key(0, key)
							f.settle(t)
						}
						if len(questionCopyParity61Buttons(f.view, "收起")) != 1 {
							t.Fatalf("the focused disclosure did not expand its copy; submitting=%v", submitting)
						}
						if after := f.answers(); !reflect.DeepEqual(after, before) {
							t.Fatalf("%s on a copy disclosure changed answers or wait disposition: before=%+v after=%+v", gesture, before, after)
						}
						f.click(t, "收起", 0)
						if after := f.answers(); !reflect.DeepEqual(after, before) {
							t.Fatalf("collapsing copy changed answers or wait disposition: before=%+v after=%+v", before, after)
						}
					}
				}
				f.pending.Submitting = false
				f.settle(t)
				before := f.answers()
				f.click(t, "按当前顺序执行", 0)
				if !f.pending.Questions[0].Options[0].Selected || !f.pending.Engaged || f.responses != 0 {
					t.Fatal("the choice button lost its normal answer action beside the disclosure")
				}
				if !multi && (f.pending.Page != 1 || f.pending.Questions[0].Custom != "" || f.pending.Questions[0].Options[1].Selected) {
					t.Fatal("single choice no longer cleared the old draft and advanced to the next question")
				}
				if multi && (f.pending.Page != 0 || f.pending.Questions[0].Custom != before.custom[0] || !f.pending.Questions[0].Options[1].Selected) {
					t.Fatal("multi choice no longer retained the other answer drafts")
				}
			})
		}
	}
}
