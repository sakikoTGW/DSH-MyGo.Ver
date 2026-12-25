package app

import (
	"encoding/json"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestConversationDeliverablesFoldPresentedEvents checks the official
// `deliverables/presented` declaration fold: turn + callId + files, validated
// like presented.ts:72-77.
func TestConversationDeliverablesFoldPresentedEvents(t *testing.T) {
	meta := &sessionMeta{}
	meta.apply(json.RawMessage(`{"type":"deliverables/presented","seq":5,"time":1000,"data":{"turn":2,"callId":"c1","files":[{"path":"report.md","description":"报告"},{"path":"chart.png"}]}}`))
	meta.apply(json.RawMessage(`{"type":"deliverables/presented","seq":6,"time":1100,"data":{"turn":2,"callId":"c1","files":[{"path":"appendix.md"}]}}`))
	meta.apply(json.RawMessage(`{"type":"deliverables/presented","seq":7,"time":1200,"data":{"turn":0,"callId":"","files":[{"path":"ignored.md"}]}}`))
	reset := &sessionMeta{}
	reset.apply(json.RawMessage(`{"type":"deliverables/presented","seq":8,"time":1300,"data":{"turn":2,"callId":"c2","files":[{"path":"  "}]}}`))
	if len(reset.Presented) != 0 {
		t.Fatalf("invalid declaration contributed %+v", reset.Presented)
	}
	if len(meta.Presented) != 3 {
		t.Fatalf("presented files = %+v; want 3", meta.Presented)
	}
	if meta.Presented[0].Turn != 2 || meta.Presented[0].Path != "report.md" || meta.Presented[0].Description != "报告" {
		t.Fatalf("first delivery = %+v", meta.Presented[0])
	}

	a := &desktop{sessionID: "s1"}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	if files := a.turnPresentedFiles(2); len(files) != 3 {
		t.Fatalf("turnPresentedFiles(2) = %+v", files)
	}
	if files := a.turnPresentedFiles(1); files != nil {
		t.Fatalf("turnPresentedFiles(1) = %+v; want none", files)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.deliverablesView(c, 2)
	}, 900, 400)
	view.Frame()
	for _, want := range []string{"report.md", "报告", "chart.png", "appendix.md"} {
		if !view.HasText(want) {
			t.Fatalf("delivery cards are missing %q: %v", want, view.Texts())
		}
	}
	if box, ok := view.Find("report.md"); !ok {
		t.Fatalf("the delivery card has no box: %v", view.Texts())
	} else if box.H < 59 || box.H > 61 {
		t.Fatalf("delivery card height = %v; want the official 60px", box.H)
	}
	// The two historical cards must paint their own category artwork even
	// when the original files are unavailable. Check the tile, not the label.
	img := view.Image()
	for path, ink := range map[string]color.RGBA{
		"chart.png": {139, 118, 246, 255},
		"report.md": {65, 118, 230, 255},
	} {
		box, ok := view.Find(path)
		if !ok {
			t.Fatalf("missing delivery card %q", path)
		}
		// Only sample below the folded corner. The white mark and the
		// colored paper must both be visible in the same 20px glyph.
		paper, mark := 0, 0
		cx, cy := int(box.X+deliveryCardPadX+deliveryTile/2), int(box.Y+box.H/2)
		for y := cy - 3; y < cy+8; y++ {
			for x := cx - 8; x < cx+8; x++ {
				p := img.RGBAAt(x, y)
				if p == ink {
					paper++
				} else if p.R > 220 && p.G > 220 && p.B > 220 {
					mark++
				}
			}
		}
		if paper < 10 || mark < 3 {
			t.Errorf("%s: file-type icon missing paper (%d pixels) or mark (%d pixels)", path, paper, mark)
		}
	}
}

// TestConversationDeliverablesEmptyStateRendersNothing checks the official empty
// state: a Turn that declares no delivered file draws no section
// (Deliverables.tsx:46-50).
func TestConversationDeliverablesEmptyStateRendersNothing(t *testing.T) {
	a := &desktop{sessionID: "s1"}
	meta := &sessionMeta{}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.deliverablesView(c, 3)
	}, 900, 300)
	view.Frame()
	if len(view.Texts()) != 0 {
		t.Fatalf("an empty delivery section drew %v", view.Texts())
	}
}

// TestConversationReviewTabFrame draws the review tab over a recorded edit:
// the "第 1 轮改动" Turn label, the selected file, its +N/−N counts, and the
// three 28x28 review tools (ReviewTab.tsx:69-165, ReviewTab.module.css:1-27).
func TestConversationReviewTabFrame(t *testing.T) {
	oldText := "a\nb\n"
	a := &desktop{sessionID: "s1"}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "改一下"},
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{
			CallID: "c1", Name: "edit", Status: "done", Added: 1, Removed: 1, Path: "a.go",
			Diffs: []fileDiff{{Path: "C:\\proj\\a.go", OldText: &oldText, NewText: "a\nc\n"}},
		}},
		{ID: "2", Role: "assistant", Kind: "text", Text: "完成"},
	}
	meta := &sessionMeta{toolTurns: map[string]int{"c1": 1}}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	a.project.Path = `C:\proj`
	if !a.sessionHasChangedFiles() {
		t.Fatalf("sessionChangedTurns() = %v", a.sessionChangedTurns())
	}
	a.openReviewTab(1, 0)
	if a.activeTab != "changes" {
		t.Fatalf("openReviewTab set tab %q", a.activeTab)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 500)
	view.Frame()
	for _, want := range []string{"第 1 轮改动", "a.go", "左右对比", "自动换行", "打开整个文件"} {
		if !view.HasText(want) {
			t.Fatalf("review tab is missing %q: %v", want, view.Texts())
		}
	}
	for _, tool := range []string{"左右对比", "自动换行", "打开整个文件"} {
		box, ok := view.Find(tool)
		if !ok {
			t.Fatalf("%q has no box: %v", tool, view.Texts())
		}
		if box.W != 28 || box.H != 28 {
			t.Fatalf("%q = %vx%v; want 28x28", tool, box.W, box.H)
		}
	}
	if err := view.Click("自动换行"); err != nil {
		t.Fatalf("click the wrap tool: %v", err)
	}
	view.Frame()
	if state := a.sessionMeta.Review; state == nil || !state.Wrap {
		t.Fatalf("wrap toggle did not stick: %+v", state)
	}
}

// TestConversationReviewSelectionFallsBack checks the review tab's selection
// fallbacks: an unknown Turn picks the latest, an out-of-range file picks the
// first (ReviewTab.tsx:99-103).
func TestConversationReviewSelectionFallsBack(t *testing.T) {
	old := "x\n"
	a := &desktop{sessionID: "s1"}
	a.transcript.rows = []transcriptMessage{
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{
			CallID: "c1", Name: "edit", Status: "done", Added: 1, Removed: 1,
			Diffs: []fileDiff{{Path: "one.go", OldText: &old, NewText: "y\n"}, {Path: "two.go", OldText: &old, NewText: "z\n"}},
		}},
	}
	meta := &sessionMeta{toolTurns: map[string]int{"c1": 4}, Review: &reviewState{Turn: 99, Index: 9}}
	a.sessionMetas = map[string]*sessionMeta{"s1": meta}
	a.sessionMeta = *meta
	turn, files, index, ok := a.reviewSelection()
	if !ok || turn != 4 || len(files) != 2 || index != 0 {
		t.Fatalf("reviewSelection = %v/%v/%v/%v", turn, files, index, ok)
	}
}
