package genui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAdvancedXOfficialCounterStatesAndThreadSummary(t *testing.T) {
	n := Node{Type: "x-post", Fields: map[string]any{
		"author": map[string]any{"name": "Author"},
		"posts": []any{
			map[string]any{"text": "👩🏽‍💻"},
			map[string]any{"text": strings.Repeat("a", 281)},
			map[string]any{"text": "\ufeff"},
		},
	}}
	tt := advancedTestUI(t, &n, Options{State: NewState()}, 620, 1200)
	for _, label := range []string{"-1 · 超出 1 字（上限 280）", "加权字数 2/280 · X 会拒绝此帖子", "线程共 3 条，X 会拒绝其中 2 条"} {
		if !tt.HasText(label) {
			t.Fatalf("official rejection state %q missing before opening tools: %v", label, tt.Texts())
		}
	}
	if _, visible := tt.Find("加权字数 2/280"); visible {
		t.Fatal("valid-post metadata should initially be collapsed into its tools")
	}
	if _, visible := tt.Find("X 加权字数圆环"); visible {
		t.Fatal("valid-post counter ring should initially be collapsed into its tools")
	}
	advancedEvidence(t, tt, "x-official-counter-states")
	for _, tc := range []struct{ tools, position, counter string }{
		{"帖子 1 字数与线程", "第 1 条，共 3 条", "加权字数 2/280"},
		{"帖子 2 字数与线程", "第 2 条，共 3 条", "-1 · 超出 1 字（上限 280）"},
		{"帖子 3 字数与线程", "第 3 条，共 3 条", "加权字数 2/280 · X 会拒绝此帖子"},
	} {
		advancedClick(t, tt, tc.tools)
		if _, found := tt.Find(tc.position); !found {
			t.Fatalf("%s lost actual thread position: %v", tc.tools, tt.Texts())
		}
		if _, found := tt.Find(tc.counter); !found {
			t.Fatalf("%s lost official counter state %q: %v", tc.tools, tc.counter, tt.Texts())
		}
		if _, found := tt.Find("X 加权字数圆环"); !found {
			t.Fatalf("%s did not reveal its native counter ring", tc.tools)
		}
		advancedEvidence(t, tt, strings.ReplaceAll(tc.tools, " ", "-"))
		tt.Key(0, ui.KeyEscape)
		if tt.HasText(tc.position) {
			t.Fatalf("%s did not dismiss on Escape", tc.tools)
		}
	}
	if _, visible := tt.Find("加权字数 2/280"); visible {
		t.Fatal("valid-post metadata remained visible after its tools closed")
	}
}

func TestAdvancedXCounterRingUsesOfficialPermillage(t *testing.T) {
	colored := func(permillage int) int {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(5).Children(func() {
				advancedXCounterRing(c, advancedXStatus{Permillage: permillage}, ui.RGB(230, 30, 70), Options{})
			})
		}, 40, 40)
		image := tt.Image()
		count := 0
		for y := image.Rect.Min.Y; y < image.Rect.Max.Y; y++ {
			for x := image.Rect.Min.X; x < image.Rect.Max.X; x++ {
				pixel := image.RGBAAt(x, y)
				if pixel.R > 170 && pixel.G < 90 && pixel.B < 120 && pixel.A > 180 {
					count++
				}
			}
		}
		return count
	}
	empty, half, full, over := colored(0), colored(500), colored(1000), colored(1100)
	if empty != 0 || half < 20 || full < half*16/10 || over != full {
		t.Fatalf("native ring coverage empty=%d half=%d full=%d overflow=%d", empty, half, full, over)
	}
}
