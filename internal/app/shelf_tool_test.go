package app

import (
	"encoding/json"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfToolOutput(t *testing.T) {
	for _, name := range []string{"pwsh", "custom", "edit", "office_convert"} {
		t.Run(name, func(t *testing.T) {
			a := shelfSourceDesktop(t)
			a.sessionMeta.toolTurns = map[string]int{"call": 4}
			const body = "处理完成\nhttps://user:secret@example.org/"
			tool := &toolRecord{Name: name, CallID: "call", Status: "done", Summary: "private summary",
				Detail: body, Args: json.RawMessage(`{"command":"private command","input":"source.docx"}`),
				Meta: json.RawMessage(`{"private":"metadata"}`), Result: toolCardTextContent(t, "unshown text")}
			switch name {
			case "edit":
				tool.Diffs = []fileDiff{{Path: "private.txt", NewText: "hidden patch"}}
			case "office_convert":
				tool.Detail = "flattened data"
				tool.Result = toolCardJSON(t, []map[string]string{
					{"type": "text", "text": body}, {"type": "image", "text": "hidden image"}})
			}
			v := shelfSourceView("zh-CN", func(c *ui.Context) { a.toolDetailsView(c, tool, nil, false) })
			shelfClick(t, v, "暂存工具输出")
			got := collectedShelfSource(t, a, shelf.Text)
			if got.Text != "处理完成\nhttps://user:******@example.org/" || got.Origin.Role != "tool" ||
				got.Origin.Message != "tool:call" || got.Origin.Turn != 4 || got.Origin.Conversation != a.sessionTitle {
				t.Fatalf("unexpected tool result or origin: %+v", got)
			}
			if a.previewOpen || a.draft != "" || len(a.shelf.selection) != 1 {
				t.Fatal("collecting changed the draft or opened a preview")
			}
			if name == "pwsh" {
				shelfClick(t, v, "查看完整输出")
				if !a.previewOpen || a.previewText != body {
					t.Fatal("output inspector changed")
				}
			}
		})
	}
}

func TestShelfToolOutputDrag(t *testing.T) {
	a := shelfSourceDesktop(t)
	tool := &toolRecord{Name: "custom", CallID: "one", Detail: "old", Status: "done"}
	var dropped shelfDrag
	v := shelfSourceView("en-US", func(c *ui.Context) {
		a.toolDetailsView(c, tool, nil, false)
		target := ui.ButtonBase(c).Label("target").Size(90, 32)
		if payload, ok := ui.Drop[shelfDrag](target); ok {
			dropped = payload
		}
	})
	tool.Detail, tool.CallID = "output https://a:key@host", "two"
	v.Frame()
	shelfTestDrag(t, v, "Collect tool output", "target")
	if len(dropped.items) != 1 || dropped.items[0].Origin.Message != "tool:two" ||
		dropped.items[0].Text != "output https://a:***@host" || a.shelf != nil {
		t.Fatalf("drag used stale, unmasked or accidental click data: %+v", dropped)
	}
}

func TestShelfToolOutputClipping(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows int
	}{{"custom", 16}, {"bash", 400}} {
		t.Run(tc.name, func(t *testing.T) {
			a := shelfSourceDesktop(t)
			visible := strings.Repeat("一行 🍎\n", tc.rows-1) + "最后一行"
			tool := &toolRecord{Name: tc.name, Detail: visible + "\nprivate tail"}
			v := cardView(t, a, tool, nil)
			shelfClick(t, v, "暂存工具输出")
			if got := collectedShelfSource(t, a, shelf.Text); got.Text != visible+"…" {
				t.Fatalf("expected %d rows without the tail, got %d bytes", tc.rows, len(got.Text))
			}
		})
	}
	t.Run("soft wrap", func(t *testing.T) {
		a := shelfSourceDesktop(t)
		tool := &toolRecord{Name: "custom", Detail: strings.Repeat("一段中文🍎 ", 900) + "private tail"}
		v := cardView(t, a, tool, nil)
		shelfClick(t, v, "暂存工具输出")
		got := collectedShelfSource(t, a, shelf.Text)
		if !strings.HasPrefix(got.Text, "一段中文🍎 ") || !strings.HasSuffix(got.Text, "…") || strings.Contains(got.Text, "private") {
			t.Fatalf("incorrect visible output: %d bytes", len(got.Text))
		}
	})
}

func TestShelfToolReadWindow(t *testing.T) {
	a := shelfSourceDesktop(t)
	tool := readCardFixture(t)
	v := cardView(t, a, tool, nil)
	shelfClick(t, v, "暂存工具输出")
	first := collectedShelfSource(t, a, shelf.Text)
	if first.Text != "line 41\nline 42\nline 43\nline 44\n…\nline 47\nline 48\nline 49\nline 50" || first.Origin.Message != "tool:c1" {
		t.Fatalf("fold did not match the visible read card: %+v", first)
	}
	shelfClick(t, v, "… 其余 2 行")
	v.Frame()
	shelfClick(t, v, "暂存工具输出")
	got := a.shelf.selected()
	if len(got) != 2 || got[1].Text != strings.Replace(first.Text, "…", "line 45\nline 46", 1) {
		t.Fatalf("expanded selection: %+v", got)
	}
}

func TestShelfToolNoResult(t *testing.T) {
	a := shelfSourceDesktop(t)
	for _, tool := range []*toolRecord{
		{Name: "pwsh", Args: json.RawMessage(`{"command":"not output"}`)},
		{Name: "custom", Status: "pending", Detail: "approval"},
		{Name: "custom", Detail: " \t\n"},
	} {
		v := cardView(t, a, tool, nil)
		if _, ok := v.Find("暂存工具输出"); ok {
			t.Fatalf("unexpected output action on %+v", tool)
		}
	}
}

func TestShelfToolMaskBeforeClipping(t *testing.T) {
	const begin = "-----BEGIN PRIVATE KEY-----"
	const end = "-----END PRIVATE KEY-----"
	a := shelfSourceDesktop(t)
	tool := &toolRecord{Name: "custom", Status: "done", Detail: strings.Repeat("行\r\n", 14) +
		begin + "\r\n私密内容🍎\r\n" + end}
	v := cardView(t, a, tool, nil)
	shelfClick(t, v, "暂存工具输出")
	if got := collectedShelfSource(t, a, shelf.Text); !strings.HasSuffix(got.Text, "*****…") || strings.Contains(got.Text, "私密") {
		t.Fatalf("multiline credential escaped: %q", got.Text)
	}
	// A folded read result hides BEGIN but still shows the last key line.
	a = shelfSourceDesktop(t)
	tool = readCardFixture(t)
	tool.Meta = json.RawMessage(strings.NewReplacer("line 46", begin, "line 47", "hidden-key-body", "line 48", end).Replace(string(tool.Meta)))
	v = cardView(t, a, tool, nil)
	shelfClick(t, v, "暂存工具输出")
	if got := collectedShelfSource(t, a, shelf.Text); strings.Contains(got.Text, "hidden-key") || strings.Contains(got.Text, begin) || !strings.Contains(got.Text, "****") {
		t.Fatalf("credential escaped read fold: %q", got.Text)
	}
	if got := shelfToolPrefix("raw\nvalue", "x", ui.Font{Size: 11}, 64, 1); got != "" {
		t.Fatalf("misaligned credential mask accepted: %q", got)
	}
}
