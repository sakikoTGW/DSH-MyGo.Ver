package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func actionCardParityEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_CARDS_PARITY_EVIDENCE")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, name+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("native headless screenshot: %s", path)
}

// A completed Turn can contain an interrupted answer before its final answer.
// projection.ts:111-118 skips that message, rather than rejecting the whole Turn.
func TestActionCardParityInterruptedDurableAnswer(t *testing.T) {
	for _, interrupted := range []bool{true, false} {
		name := "interrupted-first"
		wantID, wantTitle, absentTitle := "card-B", "采用正常回答 B", "忽略中断回答 A"
		if !interrupted {
			name = "normal-first"
			wantID, wantTitle, absentTitle = "card-A", absentTitle, wantTitle
		}
		t.Run(name, func(t *testing.T) {
			previousDrafts := actionCardDrafts
			actionCardDrafts = map[string]*actionCardDraft{}
			t.Cleanup(func() { actionCardDrafts = previousDrafts })
			a := &desktop{sessionID: "parity-" + name}
			answer := func(title string) string {
				fields, err := json.Marshal(map[string]any{
					"action": "create_personalized_page", "title": title,
					"brief": "为当前任务建立页面", "details": map[string]any{"slot": "sidebar-right"},
				})
				if err != nil {
					t.Fatal(err)
				}
				return "已整理好建议。\n\n```action-card\n" + string(fields) + "\n```"
			}
			message := func(id, title string, stopped bool) map[string]any {
				return map[string]any{"turn": 1, "step": 1, "interrupted": stopped, "message": map[string]any{
					"id": id, "role": "assistant", "content": []any{map[string]any{"type": "text", "text": answer(title)}},
				}}
			}
			events := []struct {
				kind string
				data any
			}{
				{"turn/start", map[string]any{"turn": 1}},
				{"assistant/message", message("card-A", "忽略中断回答 A", interrupted)},
				{"assistant/message", message("card-B", "采用正常回答 B", false)},
				{"turn/end", map[string]any{"turn": 1, "reason": map[string]any{"kind": "stop"}}},
			}
			for index, event := range events {
				raw, err := json.Marshal(map[string]any{
					"seq": index + 1, "time": 1700000000000 + index*1000, "type": event.kind, "data": event.data,
				})
				if err != nil {
					t.Fatal(err)
				}
				a.sessionMeta.apply(raw)
				a.transcript.applyEvent(dsh.Event{Type: event.kind, Raw: raw})
			}
			if _, ended := a.sessionMeta.turnEnds[1]; !ended || a.sessionMeta.turnStopped[1] {
				t.Fatal("fixture must end the Turn normally after both durable answers")
			}
			closing := a.transcript.rows[len(a.transcript.rows)-1]
			card, ok := a.actionCardOf(closing, 1)
			if !ok || card.ID != wantID {
				t.Fatalf("admitted card = %#v, %v; want %s", card, ok, wantID)
			}
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(20).Children(func() { a.actionCardView(c, closing, 1) })
			}, 900, 700)
			view.SetLocale("zh-CN")
			view.Frame()
			if !view.HasText(wantTitle) || view.HasText(absentTitle) {
				t.Fatalf("wrong card rendered: %q", view.Texts())
			}
			if interrupted {
				actionCardParityEvidence(t, view, "interrupted-B-offer")
				if err := view.Click("创建方式与 token 消耗"); err != nil {
					t.Fatalf("collapse creation explanation: %v", err)
				}
				view.Frame()
				if view.HasText("用创造模式制作新页面，可随时移除") || !view.HasText(wantTitle) {
					t.Fatalf("the selected card disclosure did not toggle: %q", view.Texts())
				}
				actionCardParityEvidence(t, view, "interrupted-B-explanation-collapsed")
			}
		})
	}
}

// Intl.Segmenter in Card.tsx:53 counts complete graphemes, not Unicode scalars.
func TestActionCardParityGraphemeBoundaries(t *testing.T) {
	prefix := strings.Repeat("a", 259)
	for _, tc := range []struct {
		name, text, preview string
		folded              bool
	}{
		{"combining-exact", prefix + "e\u0301", "", false},
		{"combining-overflow", prefix + "e\u0301z", prefix + "e\u0301…", true},
		{"ZWJ-exact", prefix + "👩🏽‍💻", "", false},
		{"ZWJ-overflow", prefix + "👩🏽‍💻z", prefix + "👩🏽‍💻…", true},
		{"flag-overflow", prefix + "🇨🇳z", prefix + "🇨🇳…", true},
		{"CJK-combining-exact", strings.Repeat("a", 258) + "か\u3099", "", false},
		{"CJK-combining-overflow", prefix + "か\u3099", prefix + "…", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			preview, folded := actionCardPreview(tc.text)
			if preview != tc.preview || folded != tc.folded {
				t.Fatalf("preview = %q, folded = %v; want %q, %v", preview, folded, tc.preview, tc.folded)
			}
		})
	}
}

func TestActionCardParityGraphemeNativeDisclosure(t *testing.T) {
	// 259 Latin widths: the final combining sequence/ZWJ emoji occupies one.
	prefix := strings.Repeat("Task ", 51) + "fit "
	exact := actionCard{Title: "组合重音恰好 260 字素，不折叠", Brief: prefix + "e\u0301"}
	overflow := actionCard{Title: "超出边界时保留完整 emoji", Brief: prefix + "👩🏽‍💻 end"}
	wantPreview := prefix + "👩🏽‍💻…"
	var a desktop
	exactDraft, overflowDraft := &actionCardDraft{}, &actionCardDraft{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Gap(20).Children(func() {
			for index, card := range []actionCard{exact, overflow} {
				draft := exactDraft
				if index == 1 {
					draft = overflowDraft
				}
				ui.Column(c).FillWidth().Padding(20).Radius(actionCardRadius).
					Background(c.Theme().Surface).Children(func() { a.actionCardSummary(c, card, draft) })
			}
		})
	}, 900, 600)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText(exact.Brief) || !view.HasText(wantPreview) {
		t.Fatalf("graphemes were split or an exact-fit brief folded: %q", view.Texts())
	}
	expandCount := 0
	for _, item := range view.AccessAll() {
		if item.Role == ui.RoleButton && item.Name == "展开" {
			if item.Expanded || len(item.Controls) != 1 || item.Controls[0] != wantPreview || item.Bounds.X != 40 || item.Bounds.W > 60 {
				t.Fatalf("collapsed toggle must describe and align with its own preview: %+v", item)
			}
			expandCount++
		}
	}
	if expandCount != 1 {
		t.Fatalf("expand controls = %d; want only the overflowing card", expandCount)
	}
	actionCardParityEvidence(t, view, "unicode-graphemes-collapsed")
	if err := view.Click("展开"); err != nil {
		t.Fatalf("expand the emoji brief: %v", err)
	}
	view.Frame()
	if !view.HasText(overflow.Brief) || view.HasText(wantPreview) || !view.HasText("收起") {
		t.Fatalf("expansion did not preserve the original brief: %q", view.Texts())
	}
	if toggle, ok := view.AccessByRole(ui.RoleButton, "收起"); !ok || !toggle.Expanded || len(toggle.Controls) != 1 || toggle.Controls[0] != overflow.Brief {
		t.Fatalf("expanded summary missing from accessibility tree: %+v", toggle)
	}
	actionCardParityEvidence(t, view, "unicode-graphemes-expanded")
	if err := view.Click("收起"); err != nil {
		t.Fatalf("collapse the emoji brief: %v", err)
	}
	view.Frame()
	if !view.HasText(wantPreview) || view.HasText(overflow.Brief) {
		t.Fatalf("collapse did not restore the complete-grapheme preview: %q", view.Texts())
	}
}
