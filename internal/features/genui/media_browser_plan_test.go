package genui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

type mediaBrowserStep struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	X, Y    float32
	Key     string `json:"key,omitempty"`
	Action  string `json:"action,omitempty"`
	Changed bool   `json:"changed,omitempty"`
}
type mediaBrowserSyntax struct {
	Name       string `json:"name"`
	X, Y, W, H float32
	Color      [3]int `json:"color"`
	MinPixels  int    `json:"minPixels"`
}

type mediaBrowserCase struct {
	Name          string `json:"name"`
	Width, Height int
	Spec          Spec                 `json:"spec"`
	Steps         []mediaBrowserStep   `json:"steps"`
	Syntax        []mediaBrowserSyntax `json:"syntax,omitempty"`
}

// A recorded native hit plan drives actual Edge mouse/keyboard input against
// the production WASM renderer. The coordinates come from the same tree and
// wrapper as cmd/genui-browser, rather than hand-picked screenshot guesses.
func TestMediaBrowserInteractionPlan(t *testing.T) {
	output := os.Getenv("GENUI_MEDIA_BROWSER_PLAN")
	if output == "" {
		t.Skip("set GENUI_MEDIA_BROWSER_PLAN to record the real-browser hit plan")
	}
	red, blue := mediaTestImage(t, color.RGBA{230, 0, 0, 255}), mediaTestImage(t, color.RGBA{0, 0, 230, 255})
	parse := func(value map[string]any) Node { data, _ := json.Marshal(value); return mediaTestNode(t, string(data)) }
	var diffOld, diffNew []string
	for i := 0; i < 26; i++ {
		diffOld = append(diffOld, fmt.Sprintf("const previous_%d = \"old\";", i))
		diffNew = append(diffNew, fmt.Sprintf("const current_%d = \"new\";", i))
	}
	diffNew[14] = "/*"
	for i := 15; i < 22; i++ {
		diffNew[i] = fmt.Sprintf("const hidden_%d = \"still a comment\";", i)
	}
	diffNew[22], diffNew[23], diffNew[24], diffNew[25] = "*/", "function greet(name: string) {", "  return \"ready\" + name;", "}"
	type scenario struct {
		name          string
		width, height int
		node          Node
		run           func(*ui.Tester, func(string, bool, string), func(string, ui.Key, bool))
	}
	cases := []scenario{
		{"diff", 800, 1000, parse(map[string]any{"type": "diff", "diffs": []any{map[string]any{"path": "multiline.ts", "oldText": strings.Join(diffOld, "\n"), "newText": strings.Join(diffNew, "\n")}}}), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("差异换行", true, "")
			click("展开全部差异", true, "")
			click("收起全部差异", true, "")
		}},
		{"json", 440, 720, parse(map[string]any{"type": "json", "value": map[string]any{"note": strings.Repeat("long-value-", 40) + "\nline two\nline three\nlast line", "settings": map[string]any{"enabled": true}}}), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("settings: {1}", true, "")
			key("ArrowLeft", ui.KeyLeft, true)
			click("展开JSON字符串 $.note", true, "")
			click("JSON字符串换行 $.note", true, "")
			click("收起JSON字符串 $.note", true, "")
		}},
		{"image", 640, 720, parse(map[string]any{"type": "image", "src": red, "caption": "Image proof caption"}), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("查看图片 图片", true, "")
			key("Escape", ui.KeyEscape, true)
		}},
		{"carousel", 640, 720, mediaTestNode(t, `{"type":"carousel","title":"Carousel proof","items":[{"type":"text","content":"slide one"},{"type":"text","content":"slide two"},{"type":"text","content":"slide three"},{"type":"text","content":"slide four"}]}`), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("轮播下一项", true, "")
			click("轮播轨道", false, "")
			key("Home", ui.KeyHome, true)
			key("End", ui.KeyEnd, true)
		}},
		{"gallery", 640, 720, parse(map[string]any{"type": "image-group", "title": "Gallery proof", "items": []any{map[string]any{"src": red, "alt": "red-tile"}, map[string]any{"src": blue, "alt": "blue-tile"}, map[string]any{"src": red, "alt": "last-red"}}}), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("blue-tile", true, "")
			key("End", ui.KeyEnd, true)
			key("ArrowRight", ui.KeyRight, false)
			key("Home", ui.KeyHome, true)
			key("ArrowLeft", ui.KeyLeft, false)
			key("Escape", ui.KeyEscape, true)
		}},
		{"compare-wide", 800, 1000, parse(map[string]any{"type": "compare", "before": map[string]any{"src": red}, "after": map[string]any{"src": blue}}), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("查看对比图片 改动后", true, "")
			key("Escape", ui.KeyEscape, true)
		}},
		{"compare-narrow", 350, 1000, parse(map[string]any{"type": "compare", "before": map[string]any{"src": red}, "after": map[string]any{"src": blue}}), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("查看对比图片 改动前", true, "")
			key("Escape", ui.KeyEscape, true)
		}},
		{"schedule", 800, 700, mediaTestNode(t, `{"type":"schedule","view":"timeline","axis":{"start":"09:00","end":"18:00"},"rows":[{"group":"Monday","items":[{"label":"Design","start":"09:00","end":"11:00","hint":"Review prototype","color":"hsl(120,100%,40%)","action":"review"},{"label":"Build","start":"10:00","end":"12:00"}]}]}`), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("Design 09:00 – 11:00", false, "review")
			click("Build 10:00 – 12:00", true, "")
			click("关闭详情", true, "")
		}},
		{"gantt", 800, 700, mediaTestNode(t, `{"type":"gantt","axis":{"start":"2026-12-01","end":"2026-12-30"},"rows":[{"group":"Team","items":[{"label":"Early","start":"2026-12-01","end":"2026-12-02","progress":45},{"label":"Late","start":"2026-12-29","end":"2026-12-30","action":"open-late"}]}]}`), func(tt *ui.Tester, click func(string, bool, string), key func(string, ui.Key, bool)) {
			click("跳转到任务 Late", true, "")
			click("Late 2026-12-29 – 2026-12-30", false, "open-late")
			click("切换分组 Team", true, "")
			click("切换分组 Team", true, "")
			click("时间轴", false, "")
			key("Home", ui.KeyHome, true)
		}},
	}
	var recorded []mediaBrowserCase
	for _, item := range cases {
		current := mediaBrowserCase{Name: item.name, Width: item.width, Height: item.height, Spec: Spec{Items: []Node{item.node}}}
		state := NewState()
		var action Action
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() { Render(c, current.Spec, Options{State: state, OnAction: func(a Action) { action = a }}) })
			})
		}, item.width, item.height)
		tt.Frame()
		tt.Frame()
		if item.name == "diff" {
			for _, check := range []struct {
				label, name string
				color       [3]int
			}{
				{"差异代码 0 del 0", "head-keyword", [3]int{207, 34, 46}},
				{"差异代码 0 add 18", "tail-multiline-comment", [3]int{110, 119, 129}},
				{"差异代码 0 add 24", "tail-keyword-after-comment", [3]int{207, 34, 46}},
			} {
				box, ok := tt.Find(check.label)
				if !ok {
					t.Fatalf("missing syntax proof row %s", check.label)
				}
				current.Syntax = append(current.Syntax, mediaBrowserSyntax{Name: check.name, X: box.X, Y: box.Y, W: box.W, H: box.H, Color: check.color, MinPixels: 10})
			}
		}
		click := func(name string, changed bool, expected string) {
			box, ok := tt.Find(name)
			if !ok {
				t.Fatalf("%s missing %s", item.name, name)
			}
			current.Steps = append(current.Steps, mediaBrowserStep{Name: name, Kind: "click", X: box.X + box.W/2, Y: box.Y + box.H/2, Action: expected, Changed: changed})
			if err := tt.Click(name); err != nil {
				t.Fatal(item.name, err)
			}
			if expected != "" && action.ID != expected {
				t.Fatalf("action=%+v want=%s", action, expected)
			}
			tt.Frame()
		}
		key := func(name string, key ui.Key, changed bool) {
			current.Steps = append(current.Steps, mediaBrowserStep{Name: name, Kind: "key", Key: name, Changed: changed})
			tt.Key(0, key)
			tt.Frame()
		}
		item.run(tt, click, key)
		recorded = append(recorded, current)
	}
	data, err := json.MarshalIndent(recorded, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0644); err != nil {
		t.Fatal(err)
	}
}
