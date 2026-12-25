package genui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMediaImageViewportFrameAndFallbackName(t *testing.T) {
	source := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACAAAAAYCAIAAAAUMWhjAAAAJklEQVR4nGJ5xkBbwARjjFowasGoBaMWjFowasGoBaMWDG4LAAMAKdEBGf7hrr8AAAAASUVORK5CYII="
	tester := mediaTestUI(t, Node{Type: "image", Fields: map[string]any{"src": source}})
	for _, size := range []struct {
		width, height int
		want          float32
	}{{800, 800, 436.5}, {800, 300, 210}, {320, 800, 166.5}} {
		tester.SetSize(size.width, size.height)
		tester.Frame()
		tester.Frame()
		frame, ok := tester.Find("查看图片 图片")
		if !ok || frame.H < size.want-.1 || frame.H > size.want+.1 {
			t.Fatalf("%dx%d frame=%+v want height=%v", size.width, size.height, frame, size.want)
		}
	}
	if err := tester.Click("查看图片 图片"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("关闭") {
		t.Fatal("single-image modal did not open")
	}
	tester.Key(0, ui.KeyEscape)
	if tester.HasText("关闭") {
		t.Fatal("single-image modal did not close")
	}
}

func TestMediaJSONCopiesValuesPathsAndPrettyRoot(t *testing.T) {
	node := mediaTestNode(t, `{"type":"json","value":{"items":[{"odd.key":"raw\nvalue"}],"enabled":true}}`)
	tester := mediaTestUI(t, node)
	if err := tester.Click("复制 JSON"); err != nil {
		t.Fatal(err)
	}
	if tester.Clipboard() != mediaJSONText(node.Any("value"), true) {
		t.Fatalf("root copy=%q", tester.Clipboard())
	}
	if err := tester.RightClick("enabled: true"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("复制路径"); err != nil {
		t.Fatal(err)
	}
	if tester.Clipboard() != "$.enabled" {
		t.Fatalf("path=%q", tester.Clipboard())
	}
	if got := mediaJSONPath("$.items[0]", "odd.key"); got != `$.items[0]["odd.key"]` {
		t.Fatalf("quoted path=%q", got)
	}
	if err := tester.RightClick("enabled: true"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("复制值"); err != nil {
		t.Fatal(err)
	}
	if tester.Clipboard() != "true" {
		t.Fatalf("value copy=%q", tester.Clipboard())
	}
}

func TestMediaJSONLongStringsExpandRawAndCollapse(t *testing.T) {
	value := strings.Repeat("long-value-", 40) + "\nline two\nline three\nlast line"
	node := Node{Type: "json", Fields: map[string]any{"value": map[string]any{"note": value}}}
	tester := mediaTestUI(t, node)
	tester.SetSize(360, 700)
	tester.Frame()
	tester.Frame()
	if err := tester.RightClick("JSON字符串预览 $.note"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("复制值"); err != nil {
		t.Fatal(err)
	}
	if tester.Clipboard() != value {
		t.Fatal("string value copy lost literal newlines")
	}
	if err := tester.Click("展开JSON字符串 $.note"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.Find("JSON原始字符串 $.note"); !ok {
		t.Fatal("raw multiline viewer missing")
	}
	if err := tester.Click("JSON字符串换行 $.note"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("收起JSON字符串 $.note"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.Find("JSON原始字符串 $.note"); ok {
		t.Fatal("raw multiline viewer did not collapse")
	}
}

func TestMediaDiffBoundedEditsClipboardAndMiddleFold(t *testing.T) {
	changes := []Node{mediaTestNode(t, `{"path":"a.go","oldText":"a\nb\nc\n","newText":"a\nB\nc\nd\n"}`)}
	rows := mediaDiffRows(changes)
	if got, want := mediaDiffText(rows), "a.go\n  a\n- b\n+ B\n  c\n+ d"; got != want {
		t.Fatalf("patch=%q want=%q", got, want)
	}
	cases := [][2]string{{"", ""}, {"a", ""}, {"", "b"}, {"same", "same"}, {"a\nb\nc", "A\nb\nC"}, {"a\na\nb", "a\nb\nb"}}
	for _, pair := range cases {
		var old, next []string
		for _, row := range mediaLineEdits(mediaContentLines(pair[0]), mediaContentLines(pair[1])) {
			if row.Kind != "add" {
				old = append(old, row.Text)
			}
			if row.Kind != "del" {
				next = append(next, row.Text)
			}
		}
		if strings.Join(old, "\n") != pair[0] || strings.Join(next, "\n") != pair[1] {
			t.Fatalf("edit graph did not preserve both texts: %q -> %q, %q -> %q", pair[0], pair[1], strings.Join(old, "\n"), strings.Join(next, "\n"))
		}
	}
	var old, next []string
	for i := 0; i < 30; i++ {
		old = append(old, fmt.Sprintf("old-%02d", i))
		next = append(next, fmt.Sprintf("new-%02d", i))
	}
	node := Node{Type: "diff", Fields: map[string]any{"diffs": []any{map[string]any{"path": "large.ts", "oldText": strings.Join(old, "\n"), "newText": strings.Join(next, "\n")}}}}
	tester := ui.NewTester(func(c *ui.Context) { mediaDiff(c, node, Options{}) }, 800, 1800)
	if !tester.HasText("展开中间 45 行") || tester.HasText("− old-20") {
		t.Fatalf("middle fold missing: %v", tester.Texts())
	}
	if err := tester.Click("复制差异"); err != nil {
		t.Fatal(err)
	}
	copied := tester.Clipboard()
	if !strings.Contains(copied, "- old-20\n") || !strings.Contains(copied, "+ new-20\n") {
		t.Fatalf("copy omitted folded changes: %q", copied)
	}
	if err := tester.Click("展开全部差异"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("收起中间行") {
		t.Fatal("full native diff not expanded")
	}
	if err := tester.Click("收起全部差异"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("展开中间 45 行") {
		t.Fatal("fold state did not return")
	}
}

func TestMediaDiffRowsKeepOriginalSourceLinesBeforeFolding(t *testing.T) {
	longOld, longNew := make([]string, 320), make([]string, 320)
	for i := range longOld {
		longOld[i] = fmt.Sprintf("old-%03d", i)
		longNew[i] = fmt.Sprintf("new-%03d", i)
	}
	context := strings.Split(strings.Repeat("unchanged\n", 30), "\n")
	context[1], context[28] = "first changed", "last changed"
	changes := []Node{
		{Fields: map[string]any{"path": "same.ts", "oldText": "/*\nold\n*/\nconst count = 1", "newText": "// inserted\n/*\nnew\n*/\nconst count = 2"}},
		{Fields: map[string]any{"path": "same.ts", "oldText": strings.Repeat("unchanged\n", 30), "newText": strings.Join(context, "\n")}},
		{Fields: map[string]any{"path": "fallback.ps1", "oldText": strings.Join(longOld, "\n"), "newText": strings.Join(longNew, "\n")}},
	}
	rows := mediaDiffRows(changes)
	seenChanges := make(map[int]bool)
	seenTail, seenGap := false, false
	for _, row := range rows {
		if row.Kind == "gap" || row.Kind == "path" {
			if row.SourceLine != -1 {
				t.Fatalf("non-code row has a source line: %+v", row)
			}
			seenGap = seenGap || row.Kind == "gap"
			continue
		}
		seenChanges[row.ChangeIndex] = true
		field := "newText"
		if row.UseOld {
			field = "oldText"
		}
		if (row.Kind == "del") != row.UseOld {
			t.Fatalf("wrong source side: %+v", row)
		}
		source := mediaContentLines(changes[row.ChangeIndex].String(field))
		if row.SourceLine < 0 || row.SourceLine >= len(source) || source[row.SourceLine] != row.Text {
			t.Fatalf("row lost original source position: %+v", row)
		}
		seenTail = seenTail || row.ChangeIndex == 1 && row.SourceLine > 25
	}
	if len(seenChanges) != len(changes) || !seenTail || !seenGap {
		t.Fatalf("missing multiple-change/context-gap/fallback coverage: changes=%v tail=%v gap=%v", seenChanges, seenTail, seenGap)
	}
}

func TestMediaDiffSourceUpdatesInvalidateFoldedRowsAndCopy(t *testing.T) {
	source := func(prefix string, count int) string {
		lines := make([]string, count)
		for i := range lines {
			lines[i] = fmt.Sprintf("%s-%02d", prefix, i)
		}
		return strings.Join(lines, "\n")
	}
	change := map[string]any{"path": "live.ts", "oldText": source("old", 30), "newText": source("new", 30)}
	node := Node{Type: "diff", Fields: map[string]any{"diffs": []any{change}}}
	tester := ui.NewTester(func(c *ui.Context) { mediaDiff(c, node, Options{}) }, 800, 1000)
	if !tester.HasText("展开中间 45 行") {
		t.Fatal("initial diff was not folded")
	}
	change["newText"] = source("replacement", 31)
	tester.Frame()
	if !tester.HasText("展开中间 46 行") || !tester.HasText("差异代码 0 add 30") || tester.HasText("差异代码 0 add 22") {
		t.Fatalf("folded rows retained stale source: %v", tester.Texts())
	}
	if err := tester.Click("复制差异"); err != nil {
		t.Fatal(err)
	}
	if copied := tester.Clipboard(); !strings.Contains(copied, "+ replacement-30") || strings.Contains(copied, "+ new-29") {
		t.Fatalf("clipboard retained stale source: %q", copied)
	}
}

func TestMediaScheduleCustomColorFormatsReachBarPixels(t *testing.T) {
	for _, source := range []string{
		"#0c0", "#00cc00", "#00cc0080", "rgb(0, 204, 0)", "rgba(0 204 0 / 75%)",
		"hsl(120, 100%, 40%)", "var(--dsw-alias-state-success-primary)", "var(--dsw-unknown, #00cc00)",
	} {
		t.Run(source, func(t *testing.T) {
			node := Node{Type: "schedule", Fields: map[string]any{
				"view": "timeline", "axis": map[string]any{"start": "09:00", "end": "10:00"},
				"rows": []any{map[string]any{"label": "Green event", "start": "09:15", "end": "09:45", "color": source}},
			}}
			tester := mediaTestUI(t, node)
			box, ok := tester.Find("Green event 09:15 – 09:45")
			if !ok {
				t.Fatal("colored schedule event missing")
			}
			pixel := tester.Image().RGBAAt(int(box.X+box.W/2), int(box.Y+box.H-5))
			if int(pixel.G) <= int(pixel.R)+8 || int(pixel.G) <= int(pixel.B)+8 {
				t.Fatalf("custom color %q did not reach native bar pixels: %v", source, pixel)
			}
		})
	}
}
