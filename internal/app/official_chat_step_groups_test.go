package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func liveStepFixture(t *testing.T) (*desktop, func(string, int64, string)) {
	t.Helper()
	a := readingDesktop(t, historyMessages(1))
	a.client = nil
	apply := func(kind string, seq int64, data string) {
		a.applyEvent(dsh.Event{SessionID: a.sessionID, Type: kind, Raw: json.RawMessage(streamEventFrame(t, kind, seq, seq*1000, data))})
	}
	return a, apply
}

func stepGroupHasContextAndTool(rows []flowRow) bool {
	for _, row := range rows {
		if !row.stepGroup {
			continue
		}
		hasContext, hasTool := false, false
		for _, message := range row.messages {
			if message.Context != nil {
				hasContext = true
			}
			if message.Tool != nil {
				hasTool = true
			}
		}
		if hasContext && hasTool {
			return true
		}
	}
	return false
}

func onlyPureContextGroups(rows []flowRow) int {
	count := 0
	for _, row := range rows {
		if row.contextGroup {
			count++
		}
	}
	return count
}

func stepGroupRows(rows []flowRow) int {
	count := 0
	for _, row := range rows {
		if row.stepGroup {
			count++
		}
	}
	return count
}

func hasExactText(view *ui.Tester, text string) bool {
	for _, label := range view.Texts() {
		if label == text {
			return true
		}
	}
	return false
}

func TestChatStepRunningGroupTitles(t *testing.T) {
	a, apply := liveStepFixture(t)
	apply("turn/start", 1, `{"turn":1}`)
	apply("user/message", 2, `{"source":{"kind":"skill-invocation","name":"导出检查"},"content":[{"type":"text","text":"技能正文"}]}`)
	apply("assistant/message", 3, `{"turn":1,"step":1,"message":{"id":"a1","content":[{"type":"reasoning","text":"先核对文件"}]}}`)
	apply("tool/call", 4, `{"turn":1,"step":1,"callId":"read1","name":"read","arguments":"{\"file_path\":\"exports.json\"}"}`)
	a.running[a.sessionID] = true
	for _, tc := range []struct {
		mode, title string
		group       bool
	}{
		{"compact", "正在读取文件", true},
		{"standard", "正在读取文件 · exports.json", true},
		{"detailed", "", false},
	} {
		a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": tc.mode}}
		a.expanded = map[string]bool{}
		view := readingView(a, 1000, 700)
		view.Frame()
		rows := a.chatRows()
		if tc.group {
			if _, ok := view.AccessByRole(ui.RoleButton, tc.title); !ok {
				t.Fatalf("%s running group title %q missing: %q", tc.mode, tc.title, view.Texts())
			}
			if view.HasText("上下文注入") || hasExactText(view, "exports.json") {
				t.Fatalf("%s running group started open: %q", tc.mode, view.Texts())
			}
			if stepGroupRows(rows) != 1 || onlyPureContextGroups(rows) != 0 || !stepGroupHasContextAndTool(rows) {
				t.Fatalf("%s did not merge context with tools: %+v", tc.mode, rows)
			}
			readingShot(t, view, "step-running-"+tc.mode+"-folded")
			if tc.mode == "standard" {
				if header, ok := view.AccessByRole(ui.RoleButton, tc.title); ok {
					view.Move(header.Bounds.X+header.Bounds.W/2, header.Bounds.Y+header.Bounds.H/2)
					view.Frame()
					view.Frame()
					readingShot(t, view, "step-running-standard-hover")
				}
			}
			if err := view.Click(tc.title); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			view.Frame()
			if !view.HasText("上下文注入") || !hasExactText(view, "exports.json") {
				t.Fatalf("%s running group lost children after opening: %q", tc.mode, view.Texts())
			}
			if tc.mode == "standard" {
				view.Advance(500 * time.Millisecond)
				view.Frame()
				readingShot(t, view, "step-running-standard-shimmer")
			}
		} else {
			if _, ok := view.AccessByRole(ui.RoleButton, "正在读取文件"); ok {
				t.Fatalf("detailed current turn showed a process group header: %q", view.Texts())
			}
			if _, ok := view.AccessByRole(ui.RoleButton, "正在读取文件 · exports.json"); ok {
				t.Fatalf("detailed current turn showed a process group title: %q", view.Texts())
			}
			if !view.HasText("上下文注入") || !hasExactText(view, "exports.json") || !view.HasText("思考") {
				t.Fatalf("detailed current turn did not render flat process rows: %q", view.Texts())
			}
			if stepGroupRows(rows) != 0 {
				t.Fatalf("detailed current turn unexpectedly grouped process rows: %+v", rows)
			}
		}
		readingShot(t, view, "step-running-"+tc.mode)
	}
}

func TestChatStepRunningCompletedGroupUsesDoneTitle(t *testing.T) {
	a, apply := liveStepFixture(t)
	apply("turn/start", 1, `{"turn":1}`)
	apply("user/message", 2, `{"source":{"kind":"user"},"content":[{"type":"text","text":"核对导出"}]}`)
	apply("assistant/message", 3, `{"turn":1,"step":1,"message":{"id":"a1","content":[{"type":"reasoning","text":"先核对文件"}]}}`)
	apply("tool/call", 4, `{"turn":1,"step":1,"callId":"read1","name":"read","arguments":"{\"file_path\":\"exports.json\"}"}`)
	apply("tool/result", 5, `{"message":{"source":{"kind":"tool","callId":"read1"},"content":[{"type":"text","text":"ok"}]}}`)
	apply("assistant/message", 6, `{"turn":1,"step":2,"message":{"id":"a2","content":[{"type":"text","text":"还在继续核对"}]}}`)
	a.running[a.sessionID] = true
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "standard"}}
	view := readingView(a, 1000, 700)
	view.Frame()
	if !view.HasText("已读取文件") || view.HasText("正在读取文件") {
		t.Fatalf("a finished group in a running turn must use its closed title: %q", view.Texts())
	}
	if view.HasText("思考") || view.HasText("exports.json") {
		t.Fatalf("a closed group started open: %q", view.Texts())
	}
}

func TestChatStepGroupCappedBodyScroll(t *testing.T) {
	events := [][2]string{{"turn/start", `{"turn":1}`}}
	for i := 0; i < 30; i++ {
		argsRaw, _ := json.Marshal(map[string]string{"file_path": fmt.Sprintf("file-%02d.txt", i)})
		eventRaw, _ := json.Marshal(map[string]any{
			"turn": 1, "step": 1, "callId": fmt.Sprintf("c%d", i), "name": "read", "arguments": string(argsRaw),
		})
		events = append(events,
			[2]string{"tool/call", string(eventRaw)},
			[2]string{"tool/result", fmt.Sprintf(
				`{"message":{"source":{"kind":"tool","callId":"c%d"},"content":[{"type":"text","text":"ok"}]}}`, i)},
		)
	}
	events = append(events,
		[2]string{"assistant/message", `{"turn":1,"step":2,"message":{"id":"a1","content":[{"type":"text","text":"全部完成"}]}}`},
		[2]string{"turn/end", `{"turn":1,"reason":{"kind":"stop"}}`},
	)
	a := readingDesktop(t, chatFixtureEvents(t, events...))
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "standard"}}
	view := readingView(a, 1200, 1600)
	view.Frame()
	var outer ui.AccessInfo
	found := false
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, "已完成") {
			outer = node
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing completed-turn header: %q", view.Texts())
	}
	view.ClickAt(outer.Bounds.X+30, outer.Bounds.Y+outer.Bounds.H/2)
	view.Frame()
	view.Frame()
	group, ok := view.AccessByRole(ui.RoleButton, "已读取文件")
	if !ok {
		t.Fatalf("missing capped process group: %q", view.Texts())
	}
	if err := view.Click("已读取文件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()
	final, ok := view.Find("全部完成")
	if !ok {
		t.Fatalf("final reply disappeared below the capped group: %q", view.Texts())
	}
	if gap := final.Y - group.Bounds.Y; gap > 520 {
		t.Fatalf("process group body is not capped: header=%v final=%v gap=%v", group.Bounds, final, gap)
	}
	readingShot(t, view, "step-group-capped")
}

func TestChatStepExpandedTurnMergesContextWithTools(t *testing.T) {
	a := readingDesktop(t, chatFixtureEvents(t,
		[2]string{"turn/start", `{"turn":1}`},
		[2]string{"user/message", `{"source":{"kind":"skill-invocation","name":"导出检查"},"content":[{"type":"text","text":"技能正文"}]}`},
		[2]string{"assistant/message", `{"turn":1,"step":1,"message":{"id":"a1","content":[{"type":"reasoning","text":"先核对文件"}]}}`},
		[2]string{"tool/call", `{"turn":1,"step":1,"callId":"read1","name":"read","arguments":"{\"file_path\":\"exports.json\"}"}`},
		[2]string{"tool/result", `{"message":{"source":{"kind":"tool","callId":"read1"},"content":[{"type":"text","text":"ok"}]}}`},
		[2]string{"assistant/message", `{"turn":1,"step":2,"message":{"id":"a2","content":[{"type":"text","text":"核对完成"}]}}`},
		[2]string{"turn/end", `{"turn":1,"reason":{"kind":"stop"}}`},
	))
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "standard"}}
	view := readingView(a, 1000, 760)
	view.Frame()
	readingShot(t, view, "step-mixed-folded")
	if view.HasText("已注入上下文") || view.HasText("上下文注入") || view.HasText("exports.json") {
		t.Fatalf("folded turn exposed its process group: %q", view.Texts())
	}
	var disclosure ui.AccessInfo
	clicked := false
	for _, node := range view.AccessAll() {
		if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, "已完成") {
			disclosure = node
			clicked = true
			break
		}
	}
	if !clicked {
		t.Fatalf("missing completed-turn disclosure: %q", view.Texts())
	}
	view.ClickAt(disclosure.Bounds.X+30, disclosure.Bounds.Y+disclosure.Bounds.H/2)
	view.Frame()
	view.Frame()
	readingShot(t, view, "step-mixed-outer-open")
	if !view.HasText("已读取文件") || view.HasText("已注入上下文") {
		t.Fatalf("expanded turn did not replace context group with mixed step title: %q", view.Texts())
	}
	if view.HasText("上下文注入") || view.HasText("exports.json") {
		t.Fatalf("expanded mixed group started open: %q", view.Texts())
	}
	if err := view.Click("已读取文件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()
	readingShot(t, view, "step-mixed-open")
	if !view.HasText("上下文注入") || !view.HasText("exports.json") {
		t.Fatalf("expanded mixed group lost a child after opening: %q", view.Texts())
	}
	rows := a.chatRows()
	if !stepGroupHasContextAndTool(rows) || onlyPureContextGroups(rows) != 0 {
		t.Fatalf("mixed members were not grouped: %+v", rows)
	}
}
