package genui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func advancedDiagramCountPixels(img *image.RGBA, r ui.Rect, predicate func(color.RGBA) bool) int {
	count := 0
	for y := max(0, int(r.Y)); y < min(img.Rect.Max.Y, int(r.Y+r.H)); y++ {
		for x := max(0, int(r.X)); x < min(img.Rect.Max.X, int(r.X+r.W)); x++ {
			if predicate(img.RGBAAt(x, y)) {
				count++
			}
		}
	}
	return count
}
func advancedDiagramAccentPixel(c color.RGBA) bool {
	return c.R > 180 && c.G > 45 && c.G < 170 && c.B < 110
}

func TestAdvancedDiagramNativeTreatmentsLegendAndFocalBudget(t *testing.T) {
	n := advancedTestNode(t, `{"type":"diagram","kind":"architecture","variant":"light","title":"Native semantic treatments","nodes":[{"id":"a","label":"Focal one","type":"focal","x":40,"y":40,"w":128,"h":64},{"id":"b","label":"Focal two","type":"focal","x":218,"y":40,"w":128,"h":64},{"id":"c","label":"Focal three","type":"focal","x":396,"y":40,"w":128,"h":64},{"id":"d","label":"Store","type":"store","x":40,"y":144,"w":128,"h":64},{"id":"e","label":"External","type":"external","x":218,"y":144,"w":128,"h":64},{"id":"f","label":"Optional","type":"optional","x":396,"y":144,"w":128,"h":64},{"id":"g","label":"Security","type":"security","x":40,"y":248,"w":128,"h":64},{"id":"h","label":"Input","type":"input","x":218,"y":248,"w":128,"h":64},{"id":"i","label":"Backend","x":396,"y":248,"w":128,"h":64}],"edges":[]}`)
	tt := advancedTestUI(t, &n, Options{}, 680, 620)
	for _, label := range []string{"Focal one", "Focal two", "Focal three"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("native node %s absent", label)
		}
		ink := advancedDiagramCountPixels(tt.Image(), ui.Rect{X: r.X + 8, Y: r.Y - 1, W: r.W - 16, H: 3}, advancedDiagramAccentPixel)
		if label == "Focal three" && ink != 0 {
			t.Fatalf("third focal retained accent: %d pixels", ink)
		}
		if label != "Focal three" && ink < 70 {
			t.Fatalf("focal accent missing: %s %d pixels", label, ink)
		}
	}
	// Count continuous stroke fragments along the real native rectangle, away
	// from text and rounded corners. Optional/security must contain actual gaps.
	for _, label := range []string{"External", "Optional", "Security"} {
		r, _ := tt.Find(label)
		segments, wasInk := 0, false
		for x := int(r.X + 9); x < int(r.X+r.W-9); x++ {
			ink := false
			for y := int(r.Y - 1); y < int(r.Y+2); y++ {
				c := tt.Image().RGBAAt(x, y)
				if c.R < 230 || c.G < 220 || c.B < 220 {
					ink = true
				}
			}
			if ink && !wasInk {
				segments++
			}
			wasInk = ink
		}
		if label == "External" && segments != 1 {
			t.Fatalf("external must be continuous: %d segments", segments)
		}
		if label != "External" && segments < 4 {
			t.Fatalf("%s native dashed border missing: %d segments", label, segments)
		}
	}
	g := advancedDiagramLayout(n)
	items, cols, height := advancedDiagramLegend(g)
	if len(items) != 6 || items[0].Label != "焦点" || cols != 3 || height != 80 {
		t.Fatalf("official legend wrapping differs: %v %d %v", items, cols, height)
	}
	canvas, found := tt.Find("图解画布")
	if !found {
		t.Fatal("native diagram canvas absent")
	}
	for _, item := range items {
		label, found := tt.Find(item.Label)
		if !found || label.Y < canvas.Y+canvas.H || label.Y+label.H > 620 {
			t.Errorf("legend %s is absent, inside the scrolling canvas or clipped: %+v", item.Kind, label)
			continue
		}
		ink := func(c color.RGBA) bool { return c.R < 220 || c.G < 220 || c.B < 220 }
		textPixels := advancedDiagramCountPixels(tt.Image(), label, ink)
		swatch := ui.Rect{X: label.X - 22, Y: label.Y + (label.H-10)/2, W: 16, H: 10}
		swatchPixels := advancedDiagramCountPixels(tt.Image(), swatch, ink)
		if textPixels < 20 || swatchPixels < 8 {
			t.Errorf("legend %s text or swatch missing: text=%d swatch=%d", item.Kind, textPixels, swatchPixels)
		}
	}
	advancedEvidence(t, tt, "diagram-official-native-treatments-legend")
	if tt.HasText("9 个节点") || tt.HasText("选择节点查看说明") {
		t.Fatal("diagram metadata/help should initially be collapsed into tools")
	}
	advancedClick(t, tt, "图解工具")
	for _, command := range []string{"重置布局", "显示图例", "操作帮助", "9 个节点 · 0 条连接"} {
		if !tt.HasText(command) {
			t.Errorf("diagram tools lost command/information %q", command)
		}
	}
	advancedClick(t, tt, "显示图例")
	for _, item := range items {
		if _, found := tt.Find(item.Label); found {
			t.Errorf("hide legend left %s visible", item.Kind)
		}
	}
	advancedClick(t, tt, "图解工具")
	advancedClick(t, tt, "显示图例")
	for _, item := range items {
		if _, found := tt.Find(item.Label); !found {
			t.Errorf("show legend did not restore %s", item.Kind)
		}
	}
	advancedClick(t, tt, "图解工具")
	advancedClick(t, tt, "操作帮助")
	if !tt.HasText("选择节点查看说明 · 拖动调整位置 · 方向键微调 · 超出范围可滚动") {
		t.Fatal("diagram tools did not reveal complete native interaction help")
	}
}

func TestAdvancedDiagramNativeShortBoxesFitOfficialWrappedText(t *testing.T) {
	n := advancedTestNode(t, `{"type":"diagram","kind":"architecture","variant":"light","title":"Authored short boxes retain geometry","theme":{"paper":"#ffffff","ink":"#ff0000","soft":"#0000ff"},"nodes":[{"id":"a","label":"Short official node title must wrap to two lines and end with an ellipsis","sub":"A single sublabel line with enough text to require ellipsis","tag":"A long tag with an ellipsis","x":40,"y":40,"w":150,"h":20},{"id":"b","label":"This official node title must wrap to two lines and end with an ellipsis","sub":"A single sublabel line with enough text to require ellipsis","tag":"A long tag with an ellipsis","x":40,"y":130,"w":150,"h":76}],"edges":[]}`)
	g := advancedDiagramLayout(n)
	for _, node := range g.Nodes {
		if len(node.Text.Name) != 2 || !strings.HasSuffix(node.Text.Name[1].Text, "…") || node.Text.Sub == nil || !strings.HasSuffix(node.Text.Sub.Text, "…") || node.Text.Tag == nil {
			t.Fatalf("official text wrapping absent: %+v", node.Text)
		}
	}
	tt := advancedTestUI(t, &n, Options{}, 580, 470)
	advancedEvidence(t, tt, "diagram-official-native-shortbox-text")
	for i, node := range g.Nodes {
		r, ok := tt.Find(node.Label)
		if !ok || r.W != node.Box.W || r.H != node.Box.H {
			t.Fatalf("authored node geometry changed: %+v", r)
		}
		// A 20px authored box deliberately scales 56px of text to 16px.
		// Its subpixel glyph coverage is pale but must retain the requested hue.
		red := func(c color.RGBA) bool { return int(c.R) > int(c.G)+20 && int(c.R) > int(c.B)+20 }
		blue := func(c color.RGBA) bool { return int(c.B) > int(c.R)+20 && int(c.B) > int(c.G)+20 }
		inner := ui.Rect{X: r.X + 8, Y: r.Y + 2, W: r.W - 16, H: r.H - 4}
		redPixels, bluePixels := advancedDiagramCountPixels(tt.Image(), inner, red), advancedDiagramCountPixels(tt.Image(), inner, blue)
		if redPixels < 4 || bluePixels < 2 {
			t.Fatalf("name/sub native glyphs missing in box %d: red=%d blue=%d rect=%+v", i, redPixels, bluePixels, r)
		}
		for _, outside := range []ui.Rect{{X: r.X + 8, Y: r.Y - 7, W: r.W - 16, H: 5}, {X: r.X + 8, Y: r.Y + r.H + 2, W: r.W - 16, H: 6}} {
			if n := advancedDiagramCountPixels(tt.Image(), outside, func(c color.RGBA) bool { return red(c) || blue(c) }); n != 0 {
				t.Fatalf("node %d glyphs overflow explicit box: %d pixels", i, n)
			}
		}
	}
}

func TestAdvancedDiagramNativeKeyboardSelectionAndLocalDetails(t *testing.T) {
	for _, persistent := range []bool{false, true} {
		t.Run(fmt.Sprint(persistent), func(t *testing.T) {
			n := advancedTestNode(t, `{"type":"diagram","id":"keyboard-diagram","kind":"sequence","variant":"light","nodes":[{"id":"a","label":"Keyboard Alpha","description":"Alpha details"},{"id":"b","label":"Keyboard Beta","description":"Beta details"}],"edges":[{"from":"a","to":"b","label":"next"}]}`)
			opts := Options{}
			if persistent {
				opts.State = NewState()
			}
			events := []Action{}
			opts.OnAction = func(a Action) { events = append(events, a) }
			tt := advancedTestUI(t, &n, opts, 580, 520)
			for i := 0; i < 8 && !tt.Focused("Keyboard Alpha"); i++ {
				tt.Key(0, ui.KeyTab)
			}
			if !tt.Focused("Keyboard Alpha") {
				t.Fatal("first native node not reachable by Tab")
			}
			tt.Key(0, ui.KeyEnter)
			if !tt.HasText("Alpha details") {
				t.Fatalf("Enter did not select: %v", tt.Texts())
			}
			tt.Key(0, ui.KeyTab)
			if !tt.Focused("Keyboard Beta") {
				t.Fatal("second node not in keyboard order")
			}
			tt.Key(0, ui.KeySpace)
			if !tt.HasText("Beta details") || tt.HasText("Alpha details") {
				t.Fatal("Space did not change native details")
			}
			if persistent && opts.State.value("keyboard-diagram", "") != "b" {
				t.Fatal("keyboard selection not persisted")
			}
			if len(events) != 2 || events[0].Value != "a" || events[1].Value != "b" {
				t.Fatalf("keyboard change events lost: %+v", events)
			}
			before, _ := tt.Find("Keyboard Beta")
			tt.Key(0, ui.KeyRight)
			after, _ := tt.Find("Keyboard Beta")
			if after.X-before.X != 4 {
				t.Fatalf("arrow move changed: %+v %+v", before, after)
			}
			advancedEvidence(t, tt, fmt.Sprintf("diagram-official-native-keyboard-%v", persistent))
		})
	}
}

func TestAdvancedDiagramNativeRemovedSelectionClearsState(t *testing.T) {
	n := advancedTestNode(t, `{"type":"diagram","id":"replaceable-diagram","kind":"sequence","nodes":[{"id":"a","label":"Selected Alpha","description":"Selected Alpha details"},{"id":"b","label":"Remaining Beta"}],"edges":[{"from":"a","to":"b"}]}`)
	state := NewState()
	actions := []Action{}
	tt := advancedTestUI(t, &n, Options{State: state, OnAction: func(a Action) { actions = append(actions, a) }}, 580, 520)
	advancedClick(t, tt, "Selected Alpha")
	if state.value("replaceable-diagram", "") != "a" || !tt.HasText("Selected Alpha details") {
		t.Fatal("fixture selection did not persist")
	}
	n.Fields["nodes"] = []any{map[string]any{"id": "b", "label": "Remaining Beta"}}
	n.Fields["edges"] = []any{}
	tt.Frame()
	if value := state.value("replaceable-diagram", "missing"); value != "" {
		t.Fatalf("removed selected ID remained a valid field: %#v", value)
	}
	if tt.HasText("Selected Alpha details") {
		t.Fatal("removed selected node retained details")
	}
	if len(actions) != 1 {
		t.Fatalf("state reconciliation synthesized a node action: %+v", actions)
	}
	advancedClick(t, tt, "Remaining Beta")
	if state.value("replaceable-diagram", "") != "b" {
		t.Fatal("remaining node no longer selectable")
	}
}

func TestAdvancedDiagramNativeZoneLabelAndUnicodeEvidence(t *testing.T) {
	want := map[string]bool{"architecture/zones-authored-partial": true, "tree/cycle-self-loop": true, "timeline/long-labels-duplicates": true, "flowchart/chain-shuffled": true, "architecture/unicode-graphemes": true}
	for _, test := range advancedLoadDiagramOracle(t).Cases {
		if !want[test.Name] {
			continue
		}
		t.Run(test.Name, func(t *testing.T) {
			n := test.Spec
			n.Fields["variant"] = "light"
			g := advancedDiagramLayout(n)
			tt := advancedTestUI(t, &n, Options{}, int(g.Width)+28, 800)
			if g.Error != "" || len(g.Edges) == 0 {
				t.Fatalf("official native graph unavailable: %s", g.Error)
			}
			for i, e := range g.Edges {
				if e.Path != "" && e.NativePath == nil {
					t.Fatalf("edge %d lacks native path", i)
				}
			}
			advancedEvidence(t, tt, "diagram-native-"+strings.ReplaceAll(test.Name, "/", "-"))
		})
	}
}

func TestAdvancedDiagramAllKindsNativeCanvasEvidence(t *testing.T) {
	corpus := advancedLoadDiagramOracle(t)
	for _, test := range corpus.Cases {
		if !strings.HasSuffix(test.Name, "/branch-tree") {
			continue
		}
		t.Run(test.Spec.String("kind"), func(t *testing.T) {
			n := test.Spec
			n.Fields["variant"] = "light"
			g := advancedDiagramLayout(n)
			if g.Error != "" {
				t.Fatal(g.Error)
			}
			tt := advancedTestUI(t, &n, Options{State: NewState()}, int(g.Width)+28, 800)
			if len(g.Nodes) != 7 {
				t.Fatalf("oracle branch fixture nodes=%d", len(g.Nodes))
			}
			first := g.Nodes[0]
			r, ok := tt.Find(first.Label)
			if !ok {
				t.Fatal("native interactive node absent")
			}
			if r.W != first.Box.W || r.H != first.Box.H {
				t.Fatalf("native canvas ignored official boxes: %+v %+v", r, first.Box)
			}
			advancedEvidence(t, tt, "diagram-kind-"+n.String("kind"))
			_, _, legendHeight := advancedDiagramLegend(g)
			if g.Height+legendHeight > 600 {
				tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, g.Height+legendHeight)
				tt.Frame()
				last := g.Nodes[len(g.Nodes)-1]
				lastRect, found := tt.Find(last.Label)
				canvasTop := r.Y - first.Box.Y
				if !found || lastRect.Y+lastRect.H > canvasTop+600 {
					t.Fatalf("last node unavailable after scrolling: %+v viewportY=%v", lastRect, canvasTop)
				}
				advancedEvidence(t, tt, "diagram-kind-"+n.String("kind")+"-bottom")
			}
		})
	}
}
