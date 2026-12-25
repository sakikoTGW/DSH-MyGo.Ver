package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// applyStreamEvent feeds one durable event frame into a sessionMeta exactly as
// cacheSessionMetadata does on the live path.
func applyStreamEvent(t *testing.T, meta *sessionMeta, frame string) {
	t.Helper()
	meta.apply(json.RawMessage(frame))
}

func streamEventFrame(t *testing.T, eventType string, seq int64, at int64, data string) string {
	t.Helper()
	raw := map[string]any{
		"type": eventType,
		"seq":  seq,
		"time": at,
		"data": json.RawMessage(data),
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal %s frame: %v", eventType, err)
	}
	return string(encoded)
}

// TestStreamTurnUsageFoldsAttempts checks the per-Turn token accounting the tail
// pill renders against token-meter's aggregate rules
// (packages/llm/token-meter/src/turn-usage.ts:81-159).
func TestStreamTurnUsageFoldsAttempts(t *testing.T) {
	meta := &sessionMeta{}
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/start", 1, 1000, `{"turn":1}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "assistant/message", 2, 2000, `{
		"turn":1,"step":1,
		"usage":{"inputTokens":1000,"outputTokens":500,"cacheReadTokens":200,"cacheWriteTokens":100,"reasoningTokens":50},
		"message":{"role":"assistant","source":{"provider":"deepseek","model":"flash"},"content":[{"type":"text","text":"a"}]}
	}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "assistant/message", 3, 3000, `{
		"turn":1,"step":2,
		"usage":{"inputTokens":2000,"outputTokens":300,"totalTokens":2800,"cacheReadTokens":500,"cacheWriteTokens":0},
		"message":{"role":"assistant","source":{"provider":"deepseek","model":"flash"},"content":[{"type":"text","text":"b"}]}
	}`))
	usage, ok := meta.turnUsage(1)
	if !ok {
		t.Fatal("turnUsage(1) unavailable; want two normalized attempts")
	}
	if usage.UncachedInputTokens != 3000 || usage.OutputTokens != 800 || usage.TotalTokens != 4600 {
		t.Fatalf("usage totals = %+v; want uncached 3000, output 800, total 4600", usage)
	}
	if !usage.HasCacheRead || usage.CacheReadTokens != 700 {
		t.Fatalf("cache read = %v/%v; want present 700", usage.HasCacheRead, usage.CacheReadTokens)
	}
	if !usage.HasCacheWrite || usage.CacheWriteTokens != 100 {
		t.Fatalf("cache write = %v/%v; want present 100", usage.HasCacheWrite, usage.CacheWriteTokens)
	}
	if usage.HasReasoning {
		t.Fatal("reasoning bucket is absent from the second attempt; the aggregate must omit it")
	}
	if len(usage.Routes) != 1 || usage.Routes[0] != "deepseek/flash" {
		t.Fatalf("routes = %v; want the one shared route", usage.Routes)
	}
}

// TestStreamTurnUsageRequiresProvableAccounting checks the invalid paths: a
// retried attempt, a missing bucket when no exact total is given, and a
// reasoning count above the output.
func TestStreamTurnUsageRequiresProvableAccounting(t *testing.T) {
	base := `{"turn":2,"step":1,"usage":%s,"message":{"role":"assistant","content":[{"type":"text","text":"x"}]}}`
	cases := []struct {
		name  string
		usage string
		valid bool
	}{
		{"retry", "", false},
		{"missing cache buckets without total", `{"inputTokens":10,"outputTokens":5}`, false},
		{"both buckets without total", `{"inputTokens":10,"outputTokens":5,"cacheReadTokens":2,"cacheWriteTokens":1}`, true},
		{"reasoning above output", `{"inputTokens":10,"outputTokens":5,"totalTokens":15,"reasoningTokens":6}`, false},
		{"prompt contradicts buckets", `{"inputTokens":10,"outputTokens":5,"totalTokens":20,"cacheReadTokens":2,"cacheWriteTokens":1}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := &sessionMeta{}
			applyStreamEvent(t, meta, streamEventFrame(t, "turn/start", 1, 1000, `{"turn":2}`))
			if tc.name == "retry" {
				applyStreamEvent(t, meta, streamEventFrame(t, "assistant/attempt", 2, 1500, `{"turn":2,"step":1,"stream":[]}`))
			} else {
				applyStreamEvent(t, meta, streamEventFrame(t, "assistant/message", 2, 1500,
					strings.Replace(base, "%s", tc.usage, 1)))
			}
			_, ok := meta.turnUsage(2)
			if ok != tc.valid {
				t.Fatalf("turnUsage available = %v; want %v", ok, tc.valid)
			}
		})
	}
}

// TestStreamTurnDurationAndTitle checks the process header's "已完成，用时"
// caption (TurnProcessNodeView.tsx:22-33) and that stopped/failed turns keep
// their outcome instead of a duration.
func TestStreamTurnDurationAndTitle(t *testing.T) {
	meta := &sessionMeta{}
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/start", 1, 1_000, `{"turn":1}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/end", 2, 84_000, `{"turn":1,"reason":{"kind":"stop"}}`))
	if ms, ok := meta.turnElapsedMs(1); !ok || ms != 83_000 {
		t.Fatalf("turnElapsedMs = %v/%v; want 83000", ms, ok)
	}
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/start", 3, 10_000, `{"turn":2}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/end", 4, 10_100, `{"turn":2,"reason":{"kind":"stop"}}`))
	if ms, _ := meta.turnElapsedMs(2); ms != 1_000 {
		t.Fatalf("turnElapsedMs floor = %v; want the official 1000ms minimum", ms)
	}
	turnStopped := &sessionMeta{}
	applyStreamEvent(t, turnStopped, streamEventFrame(t, "turn/start", 1, 1_000, `{"turn":1}`))
	applyStreamEvent(t, turnStopped, streamEventFrame(t, "turn/end", 2, 9_000, `{"turn":1,"reason":{"kind":"aborted"}}`))
	if !turnStopped.turnStopped[1] {
		t.Fatal("aborted turn not marked stopped")
	}
	turnFailed := &sessionMeta{}
	applyStreamEvent(t, turnFailed, streamEventFrame(t, "turn/start", 1, 1_000, `{"turn":1}`))
	applyStreamEvent(t, turnFailed, streamEventFrame(t, "turn/end", 2, 9_000, `{"turn":1,"reason":{"kind":"error"}}`))
	if !turnFailed.turnFailed[1] {
		t.Fatal("error turn not marked failed")
	}
}

// TestStreamRunDurationParts checks message-chrome.ts:49-64's unit ladder.
func TestStreamRunDurationParts(t *testing.T) {
	cases := []struct {
		ms   int64
		want string
	}{
		{1_000, "1秒"},
		{83_000, "1分23秒"},
		{3_723_000, "1小时2分3秒"},
	}
	for _, tc := range cases {
		var text strings.Builder
		for _, part := range runDurationParts(tc.ms, false) {
			text.WriteString(part.text)
		}
		if got := text.String(); got != tc.want {
			t.Fatalf("runDurationParts(%d) = %q; want %q", tc.ms, got, tc.want)
		}
	}
	var english strings.Builder
	for _, part := range runDurationParts(83_000, true) {
		english.WriteString(part.text)
	}
	if got := english.String(); got != "1m 23s" {
		t.Fatalf("English duration = %q; want %q", got, "1m 23s")
	}
}

// TestStreamCacheHitPercent checks token-format.ts:67-97: a partial hit never
// rounds up to 100%.
func TestStreamCacheHitPercent(t *testing.T) {
	cases := []struct {
		cacheRead, prompt int64
		want              string
		ok                bool
	}{
		{0, 0, "", false},
		{1000, 1000, "100", true},
		{200, 1000, "20", true},
		{999, 1000, "99.9", true},
		{9999, 10_000, "99.99", true},
	}
	for _, tc := range cases {
		got, ok := cacheHitPercent(tc.cacheRead, tc.prompt)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("cacheHitPercent(%d, %d) = %q/%v; want %q/%v", tc.cacheRead, tc.prompt, got, ok, tc.want, tc.ok)
		}
	}
}

// TestStreamTurnTailOwnership checks that only the Turn's last settled text row
// owns the footer, and that a window without Turn events still keeps the last
// reply's actions (the test fixture the rest of the conversation suite uses).
func TestStreamTurnTailOwnership(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "one"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "first"},
		{ID: "3", Role: "user", Kind: "text", Text: "two"},
		{ID: "4", Role: "assistant", Kind: "text", Text: "second"},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{2: 1, 4: 2},
		turnStarts:   map[int]int64{1: 1000, 2: 2000},
		turnEnds:     map[int]int64{1: 5000, 2: 6000},
	}
	if turn, ok := a.turnTailTurn(a.transcript.rows[1]); !ok || turn != 1 {
		t.Fatalf("the first Turn's reply = %d/%v; want its own tail on turn 1", turn, ok)
	}
	if turn, ok := a.turnTailTurn(a.transcript.rows[3]); !ok || turn != 2 {
		t.Fatalf("the latest Turn's reply = %d/%v; want turn 2", turn, ok)
	}
	if a.isLatestTurn(1) || !a.isLatestTurn(2) {
		t.Fatal("latest Turn detection is wrong")
	}
	// A running turn (no turn/end) has no footer yet.
	a.sessionMeta.turnEnds = map[int]int64{1: 5000}
	if _, ok := a.turnTailTurn(a.transcript.rows[3]); ok {
		t.Fatal("an open Turn must not show its footer")
	}
	// No Turn metadata at all: the last settled reply keeps its icon actions.
	a.sessionMeta = sessionMeta{}
	if turn, ok := a.turnTailTurn(a.transcript.rows[3]); !ok || turn != -1 {
		t.Fatalf("fallback tail = %d/%v; want -1/true", turn, ok)
	}
}

// TestStreamChangedFilesGroupsToolDiffs checks the card's projection: one row
// per path, line counts summed from the recorded tool diffs.
func TestStreamChangedFilesGroupsToolDiffs(t *testing.T) {
	old := "a\nb\n"
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c1", Name: "edit", Status: "done", Added: 2, Removed: 1,
			Diffs: []fileDiff{{Path: "C:\\proj\\a.go", OldText: &old, NewText: "a\nc\n"}}}},
		{ID: "tool:c2", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c2", Name: "write", Status: "done", Added: 5, Removed: 0,
			Diffs: []fileDiff{{Path: "C:\\proj\\a.go", NewText: "x\ny\n"}}}},
	}
	a.sessionMeta = sessionMeta{toolTurns: map[string]int{"c1": 3, "c2": 3}}
	files := a.turnChangedFiles(3)
	if len(files) != 1 {
		t.Fatalf("changed files = %+v; want one grouped path", files)
	}
	if files[0].added != 7 || files[0].removed != 1 {
		t.Fatalf("counts = +%d/−%d; want +7/−1", files[0].added, files[0].removed)
	}
	if files[0].display != "C:\\proj\\a.go" {
		t.Fatalf("display path = %q", files[0].display)
	}
}

// TestStreamChatNodeSeatDeclaresOfficialSlot checks the Go form of the official
// keyed slot declaration (ui-chat/src/client/apply.ts:246): keyed, session
// scoped, with the official kind set registered on the host seat.
func TestStreamChatNodeSeatDeclaresOfficialSlot(t *testing.T) {
	spec, ok := officialChatNodeChildren.Lookup("conversation.chat.node")
	if !ok {
		t.Fatal("conversation.chat.node is not declared")
	}
	if spec.Kind != slotsapi.KindKeyed || spec.Scope != slotsapi.ScopeSession {
		t.Fatalf("slot spec = %+v; want keyed/session", spec)
	}
	for _, kind := range []ChatNodeKind{
		ChatNodeUser, ChatNodeAssistantStep, ChatNodeToolCall, ChatNodeTurnProcess,
		ChatNodeTurnTail, ChatNodeTurnError, ChatNodeUnknown,
	} {
		renderer, ok := officialChatNodeRenderers[kind]
		if !ok || renderer.Render == nil || renderer.Source == "" {
			t.Fatalf("host seat has no renderer/source for %q", kind)
		}
	}
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{{ID: "1", Role: "user", Kind: "text"}, {ID: "2", Role: "assistant", Kind: "text"}}
	if got := a.nodeForMessage(a.transcript.rows[0], false, false).Kind; got != ChatNodeUser {
		t.Fatalf("user row mapped to %q", got)
	}
	if got := a.nodeForMessage(a.transcript.rows[1], false, false).Kind; got != ChatNodeAssistantStep {
		t.Fatalf("assistant row mapped to %q", got)
	}
}

// fakeSlotSource is a nativeSlotSource fixture: it proves plugin slot bodies
// reach the conversation stream through the same public catalog the host reads.
type fakeSlotSource struct {
	conversation []nativeplugin.SlotContribution
}

func (f fakeSlotSource) Sidebar() []nativeplugin.SlotContribution { return nil }
func (f fakeSlotSource) Conversation() []nativeplugin.SlotContribution {
	return f.conversation
}
func (f fakeSlotSource) Tool() []nativeplugin.SlotContribution         { return nil }
func (f fakeSlotSource) Root() []nativeplugin.SlotContribution         { return nil }
func (f fakeSlotSource) Domain(string) []nativeplugin.SlotContribution { return nil }

// TestStreamPluginTurnTailRenders checks that a native plugin's
// `conversation.chat.turnTail` contribution is drawn at the official footer
// position (TurnTailNodeView.tsx:49) without naming the plugin anywhere in the
// stream.
func TestStreamPluginTurnTailRenders(t *testing.T) {
	previous := nativeSlots
	nativeSlots = fakeSlotSource{conversation: []nativeplugin.SlotContribution{{
		Plugin: "@deepseek-ai/dsh-client-ui-action-cards",
		Name:   "conversation.chat.turnTail",
		Render: func(c *ui.Context, props map[string]any) {
			turn, _ := props["turn"].(float64)
			ui.Text(c, "卡片 turn="+strconv.FormatFloat(turn, 'f', 0, 64)).FontSize(13)
		},
	}}}
	t.Cleanup(func() { nativeSlots = previous })

	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "hi"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "ok"},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{2: 1},
		turnStarts:   map[int]int64{1: 1000},
		turnEnds:     map[int]int64{1: 5000},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	if !view.HasText("卡片 turn=1") {
		t.Fatalf("plugin turn-tail contribution did not render: %v", view.Texts())
	}
}

// TestStreamPluginChatNodeGapIsReported checks the superset rule's failure path:
// a `conversation.chat.node` contribution that the native plugin IR cannot key
// is reported visibly instead of being dropped.
func TestStreamPluginChatNodeGapIsReported(t *testing.T) {
	previous := nativeSlots
	nativeSlots = fakeSlotSource{conversation: []nativeplugin.SlotContribution{{
		Plugin:    "@deepseek-ai/dsh-client-ui-user-questions",
		Name:      "conversation.chat.node",
		Component: "QuestionReplyView",
		Render:    func(c *ui.Context, props map[string]any) {},
	}}}
	t.Cleanup(func() { nativeSlots = previous })

	gaps := chatNodeSeatGap()
	if len(gaps) != 1 || !strings.Contains(gaps[0], "QuestionReplyView") {
		t.Fatalf("chatNodeSeatGap = %v; want the unkeyed contribution", gaps)
	}
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{{ID: "1", Role: "user", Kind: "text", Text: "hi"}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	joined := strings.Join(view.Texts(), "")
	if !strings.Contains(joined, "插件消息节点未注册键") || !strings.Contains(joined, "QuestionReplyView") {
		t.Fatalf("unkeyed plugin chat node was silently dropped: %v", view.Texts())
	}
}

// TestStreamTerminalToolCard draws a shell call's expanded card and checks the
// command banner and output (TerminalBlock.module.css:1-207).
func TestStreamTerminalToolCard(t *testing.T) {
	a := &desktop{}
	// Verbose keeps the settled Turn's process rows in the flow, and the tool
	// row itself is expanded explicitly: ToolRow starts collapsed (ui-tool
	// ToolRow.tsx), and this test draws the card the reader opens.
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "verbose"}}
	a.expanded = map[string]bool{"tool:tool:c1": true}
	a.transcript.rows = []transcriptMessage{{
		ID: "tool:c1", Role: "tool", Kind: "tool",
		Tool: &toolRecord{CallID: "c1", Name: "pwsh", Status: "done",
			Args: json.RawMessage(`{"command":"go test ./..."}`), Detail: "ok dsh-mygo"},
	}}
	a.sessionMeta = sessionMeta{toolTurns: map[string]int{"c1": 1}, turnStarts: map[int]int64{1: 1000}, turnEnds: map[int]int64{1: 5000}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	for _, want := range []string{"go test ./...", "ok dsh-mygo", "查看完整输出"} {
		if !view.HasText(want) {
			t.Fatalf("terminal card is missing %q: %v", want, view.Texts())
		}
	}
}

// TestStreamTurnTailFrame draws a settled Turn and checks the visible footer:
// the Turn's usage pill, its clock, and the changed-files card title.
func TestStreamTurnTailFrame(t *testing.T) {
	now := time.Now()
	previousClockNow := messageClockNow
	messageClockNow = func() time.Time { return now }
	t.Cleanup(func() { messageClockNow = previousClockNow })
	at := time.Date(now.Year(), now.Month(), now.Day(), 9, 6, 0, 0, time.Local)

	meta := &sessionMeta{}
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/start", 1, at.Add(-2*time.Minute).UnixMilli(), `{"turn":1}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "user/message", 2, at.Add(-time.Minute).UnixMilli(), `{"source":{"kind":"user"},"content":[{"type":"text","text":"你好"}]}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "tool/call", 3, at.Add(-30*time.Second).UnixMilli(), `{"turn":1,"step":1,"callId":"c1","name":"edit","arguments":"{}"}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "assistant/message", 4, at.UnixMilli(), `{"turn":1,"step":1,"usage":{"inputTokens":700,"outputTokens":500,"totalTokens":1500,"cacheReadTokens":200,"cacheWriteTokens":100},"message":{"role":"assistant","source":{"provider":"deepseek","model":"flash"},"content":[{"type":"text","text":"收到"}]}}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/end", 5, at.Add(time.Minute).UnixMilli(), `{"turn":1,"reason":{"kind":"stop"}}`))

	old := "a\nb\n"
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "2", Role: "user", Kind: "text", Text: "你好"},
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c1", Name: "edit", Status: "done", Added: 2, Removed: 1,
			Diffs: []fileDiff{{Path: "C:\\proj\\a.go", OldText: &old, NewText: "a\nc\n"}}}},
		{ID: "4", Role: "assistant", Kind: "text", Text: "收到"},
	}
	a.sessionMeta = *meta
	view := ui.NewTester(func(c *ui.Context) { a.timelineView(c) }, 900, 700)
	view.Frame()
	for _, want := range []string{"用量 1.5K tok", "09:06", "已编辑 a.go", "复制"} {
		if !view.HasText(want) {
			t.Fatalf("turn footer is missing %q: %v", want, view.Texts())
		}
	}
}

// TestStreamAssistantMarkdownThemeMatchesOfficial checks the assistant body's
// Markdown ladder against MarkdownText.module.css:45-301 and the font tokens in
// ui-theme/src/styles/gradient-shadow-text.css:65-183.
func TestStreamAssistantMarkdownThemeMatchesOfficial(t *testing.T) {
	theme := markdown.Theme{Text: ui.Hex("#f9fafb"), Muted: ui.Hex("#adb2b8")}
	officialStreamMarkdownTheme(&theme, true, 14, 11)
	nearly := func(name string, got, want float32) {
		t.Helper()
		if diff := float64(got - want); diff < -0.0001 || diff > 0.0001 {
			t.Fatalf("%s = %v; want %v", name, got, want)
		}
	}
	nearly("BlockSpacing", theme.BlockSpacing, 16.0/14.0)
	nearly("ItemSpacing", theme.ItemSpacing, 6.0/14.0)
	nearly("ListIndent", theme.ListIndent, 18.0/14.0)
	nearly("CodeSize", theme.CodeSize, 12.0/14.0)
	nearly("CodeLineHeight", theme.CodeLineHeight, 19.0/11.0)
	if theme.CodeBlockRadius != 16 {
		t.Fatalf("code block radius = %v; want the official 16px radius-lg", theme.CodeBlockRadius)
	}
	nearly("CodeBlockPadding", theme.CodeBlockPadding, 16.0/14.0)
	nearly("h1 size", theme.Headings[0].Size, 21.0/14.0)
	nearly("h2 size", theme.Headings[1].Size, 19.0/14.0)
	nearly("h3 size", theme.Headings[2].Size, 18.0/14.0)
	nearly("h1 top", theme.Headings[0].Top, 32.0/14.0)
	nearly("h1 bottom", theme.Headings[0].Bottom, 16.0/14.0)
	if theme.TableCellPadding != [2]float32{16.0 / 14.0, 10.0 / 14.0} {
		t.Fatalf("table cell padding = %v; want 16/10px", theme.TableCellPadding)
	}
	if theme.QuoteBarWidth != 2 {
		t.Fatalf("quote bar = %v; want the official 2px", theme.QuoteBarWidth)
	}
}

// TestStreamTimelineScreenshot is a diagnostic: with CONV_STREAM_SHOT=1 it
// renders a realistic settled Turn and writes the frame under .research/tmp so a
// reviewer can inspect the footer, markdown ladder, tool cards and hover rows
// without the GUI lock. It is skipped in ordinary runs.
func TestStreamTimelineScreenshot(t *testing.T) {
	if os.Getenv("CONV_STREAM_SHOT") == "" {
		t.Skip("set CONV_STREAM_SHOT=1 to write the diagnostic frame")
	}
	now := time.Now()
	previousClockNow := messageClockNow
	messageClockNow = func() time.Time { return now }
	t.Cleanup(func() { messageClockNow = previousClockNow })
	at := time.Date(now.Year(), now.Month(), now.Day(), 9, 6, 0, 0, time.Local)
	a := &desktop{}
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "verbose"}}
	oldA := "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"
	newA := "package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "帮我改一下入口，顺便解释代码结构。"},
		{ID: "10", Role: "assistant", Kind: "reasoning", Text: "先看看 main.go 的结构。\n\n然后修改输出。"},
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c1", Name: "read", Status: "done",
			Path: "C:\\proj\\main.go", Summary: "C:\\proj\\main.go", Detail: "package main"}},
		{ID: "tool:c2", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c2", Name: "edit", Status: "done", Added: 1, Removed: 1,
			Path: "C:\\proj\\main.go", Diffs: []fileDiff{{Path: "C:\\proj\\main.go", OldText: &oldA, NewText: newA}}}},
		{ID: "20", Role: "assistant", Kind: "text", Text: "# 修改说明\n\n把 `println(\"hi\")` 改成了 `println(\"hello\")`。\n\n- 入口函数未变\n- 输出文案更新\n\n```go\nfunc main() {\n\tprintln(\"hello\")\n}\n```\n\n> 继续可以直接运行验证。"},
	}
	a.sessionMeta = sessionMeta{
		messageTimes: map[int64]int64{1: at.Add(-2 * time.Minute).UnixMilli(), 20: at.UnixMilli()},
		messageTurns: map[int64]int{10: 1, 20: 1},
		toolTurns:    map[string]int{"c1": 1, "c2": 1},
		turnStarts:   map[int]int64{1: at.Add(-2 * time.Minute).UnixMilli()},
		turnEnds:     map[int]int64{1: at.Add(30 * time.Second).UnixMilli()},
		turnAttempts: map[int][]turnUsageAttempt{1: {{
			uncachedInput: 12800, output: 3400, total: 17600,
			cacheRead: 51200, hasCacheRead: true, cacheWrite: 1024, hasCacheWrite: true,
			reasoning: 900, hasReasoning: true, route: "deepseek/flash",
		}}},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	dir := filepath.Join(".research", "tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, "conv-stream-frame.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	t.Logf("wrote %s", path)
}

// TestStreamTurnMaxTokensNotice checks the turn-max-tokens node: a max-tokens
// turn/end reason renders the official warning row under the reply
// (MessageItem.tsx:149-162, session types.ts:229-230).
func TestStreamTurnMaxTokensNotice(t *testing.T) {
	meta := &sessionMeta{}
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/start", 1, 1000, `{"turn":1}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "assistant/message", 2, 2000, `{"turn":1,"step":1,"message":{"role":"assistant","content":[{"type":"text","text":"截断"}]}}`))
	applyStreamEvent(t, meta, streamEventFrame(t, "turn/end", 3, 3000, `{"turn":1,"reason":{"kind":"max-tokens"}}`))
	if !meta.turnMaxTokens[1] {
		t.Fatal("max-tokens turn not recorded")
	}
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{{ID: "2", Role: "assistant", Kind: "text", Text: "截断"}}
	a.sessionMeta = *meta
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	joined := strings.Join(view.Texts(), "")
	if !strings.Contains(joined, "已达到输出 token 上限") || !strings.Contains(joined, "发送“继续”") {
		t.Fatalf("max-tokens notice missing: %v", view.Texts())
	}
}

// TestStreamEarlierUserActionsRevealOnHover checks the official hover reveal:
// earlier user rows keep their actions row in layout but hide it at rest
// (MessageIconActions.module.css:39-61). The clock text is measured as painted
// ink before and after the pointer enters the row.
func TestStreamEarlierUserActionsRevealOnHover(t *testing.T) {
	now := time.Now()
	previousClockNow := messageClockNow
	messageClockNow = func() time.Time { return now }
	t.Cleanup(func() { messageClockNow = previousClockNow })
	first := time.Date(now.Year(), now.Month(), now.Day(), 9, 5, 0, 0, time.Local)
	second := time.Date(now.Year(), now.Month(), now.Day(), 9, 6, 0, 0, time.Local)
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "第一条消息"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "收到"},
		{ID: "3", Role: "user", Kind: "text", Text: "第二条消息"},
	}
	a.sessionMeta = sessionMeta{messageTimes: map[int64]int64{1: first.UnixMilli(), 3: second.UnixMilli()}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	clock, ok := view.Find("09:05")
	if !ok {
		t.Fatalf("the earlier row's clock is missing from layout: %v", view.Texts())
	}
	ink := func() int {
		pixels := view.Image()
		count := 0
		for y := int(clock.Y); y < int(clock.Y+clock.H); y++ {
			for x := int(clock.X); x < int(clock.X+clock.W); x++ {
				if x < 0 || y < 0 || x >= pixels.Bounds().Max.X || y >= pixels.Bounds().Max.Y {
					continue
				}
				c := pixels.RGBAAt(x, y)
				if int(c.R)+int(c.G)+int(c.B) > 120 {
					count++
				}
			}
		}
		return count
	}
	if before := ink(); before != 0 {
		t.Fatalf("the earlier row's clock painted %d ink pixels at rest; want hidden", before)
	}
	bubble, ok := view.Find("第一条消息")
	if !ok {
		t.Fatalf("the earlier row is missing: %v", view.Texts())
	}
	view.Move(bubble.X+bubble.W/2, bubble.Y+bubble.H/2)
	view.Frame()
	if after := ink(); after == 0 {
		t.Fatal("hovering the earlier user row did not reveal its actions row")
	}
}

// TestStreamReasoningHeaderSticksInConversationScroll checks the expanded
// ReasoningRow header against ReasoningRow.module.css:15-22: the header stays
// at the top of the conversation scrollport while its body scrolls under it.
// MyGo's ui.Sticky gives the same position:sticky behaviour inside the List, so
// the header need not leave the scrolling row.
func TestStreamReasoningHeaderSticksInConversationScroll(t *testing.T) {
	a := &desktop{}
	// The reasoning row is expanded explicitly: ReasoningRow owns an initially
	// collapsed disclosure, so this exercise targets the open ReasoningRow
	// rather than the process fold that usually holds it.
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "verbose"}}
	a.expanded = map[string]bool{"reasoning:r1": true}
	body := "推理起点标记\n\n" + strings.Repeat("展开后的推理正文，用来把行头推出滚动视口。\n\n", 80) + "推理终点标记"
	a.transcript.rows = []transcriptMessage{
		{ID: "u1", Role: "user", Kind: "text", Text: "看一下"},
		{ID: "r1", Role: "assistant", Kind: "reasoning", Text: body},
		{ID: "a1", Role: "assistant", Kind: "text", Text: "完成"},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	area, ok := view.AccessByRole(ui.RoleList, "会话内容")
	if !ok {
		t.Fatalf("the conversation scrollport is missing: %v", view.Texts())
	}
	// Show the expanded reasoning row from its top, then scroll far enough that
	// its own header would leave the scrollport without sticky positioning.
	a.timeline.ScrollTo(1, ui.Start)
	view.Frame()
	view.Frame()
	header, ok := view.AccessByRole(ui.RoleButton, "思考")
	if !ok {
		t.Fatalf("the expanded reasoning row is missing its header: %v", view.Texts())
	}
	if _, ok := view.Find("推理起点标记"); !ok {
		t.Fatalf("the reasoning body did not render: %v", view.Texts())
	}
	scroll := func(dy float32) {
		view.Scroll(area.Bounds.X+area.Bounds.W/2, area.Bounds.Y+area.Bounds.H/2, 0, dy)
		view.Frame()
	}
	// Snapshot the pixels under the header before the scroll: the body must
	// visibly move under the pinned row for this to be a sticky exercise.
	before := append([]byte(nil), view.Image().Pix...)
	scroll(120)
	after := view.Image()
	changed := 0
	for y := int(area.Bounds.Y) + 30; y < int(area.Bounds.Y)+190; y++ {
		for x := int(area.Bounds.X); x < int(area.Bounds.X+area.Bounds.W); x++ {
			i := after.PixOffset(x, y)
			if before[i] != after.Pix[i] || before[i+1] != after.Pix[i+1] || before[i+2] != after.Pix[i+2] {
				changed++
			}
		}
	}
	if changed < 200 {
		t.Fatalf("the body under the header moved only %d pixels for a 120px scroll", changed)
	}
	header, ok = view.AccessByRole(ui.RoleButton, "思考")
	if !ok {
		t.Fatalf("the reasoning header left the frame: %v", view.Texts())
	}
	if header.Bounds.H < 23 {
		t.Fatalf("the reasoning header is clipped to %+v while its body scrolls; want the full 24px row pinned at the scrollport top", header.Bounds)
	}
	if d := header.Bounds.Y - area.Bounds.Y; d < -1 || d > 1 {
		t.Fatalf("the expanded reasoning header is at y=%v, scrollport top y=%v; want it pinned to the top", header.Bounds.Y, area.Bounds.Y)
	}
	// More scrolling keeps the same header in place.
	scroll(300)
	header, ok = view.AccessByRole(ui.RoleButton, "思考")
	if !ok || header.Bounds.H < 23 {
		t.Fatalf("the reasoning header left after further scrolling: %+v (%v)", header.Bounds, ok)
	}
	if d := header.Bounds.Y - area.Bounds.Y; d < -1 || d > 1 {
		t.Fatalf("after further scrolling the header is at y=%v, scrollport top y=%v; want it still pinned", header.Bounds.Y, area.Bounds.Y)
	}
}

// TestStreamReasoningHeaderLeavesAtBlockEnd checks the sticky header stops at
// its own reasoning block (ReasoningRow.module.css:1-4, :15-22): inside one
// process group the next block's header takes the pinned place instead of both
// headers stacking at the scrollport top.
func TestStreamReasoningHeaderLeavesAtBlockEnd(t *testing.T) {
	a := &desktop{}
	body := strings.Repeat("第二块推理正文，用来把第一块的行头推出滚动视口。\n\n", 60)
	a.transcript.rows = []transcriptMessage{
		{ID: "u1", Role: "user", Kind: "text", Text: "开始"},
		{ID: "r1", Role: "assistant", Kind: "reasoning", Text: "第一块推理。\n\n它很短。"},
		{ID: "r2", Role: "assistant", Kind: "reasoning", Text: body},
		{ID: "a1", Role: "assistant", Kind: "text", Text: "完成"},
	}
	a.expanded = map[string]bool{"process:r1": true, "reasoning:r1": true, "reasoning:r2": true}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.Frame()
	area, ok := view.AccessByRole(ui.RoleList, "会话内容")
	if !ok {
		t.Fatalf("the conversation scrollport is missing: %v", view.Texts())
	}
	a.timeline.ScrollTo(1, ui.Start)
	view.Frame()
	view.Frame()
	view.Scroll(area.Bounds.X+area.Bounds.W/2, area.Bounds.Y+area.Bounds.H/2, 0, 220)
	view.Frame()
	pinned, above := 0, 0
	for _, node := range view.AccessAll() {
		if node.Role != ui.RoleButton || node.Name != "思考" {
			continue
		}
		if d := node.Bounds.Y - area.Bounds.Y; d >= -1 && d <= 1 {
			pinned++
		} else if node.Bounds.Y < area.Bounds.Y-20 {
			above++
		}
	}
	if pinned != 1 {
		t.Fatalf("%d reasoning headers are pinned at the scrollport top after the first block ended; want only the second block's header", pinned)
	}
	if above == 0 {
		t.Fatal("the first block's header stays in the scrollport after its block ended; its sticky containment is the whole process group")
	}
}

// TestStreamReasoningFadeCoversRightEdge checks ReasoningRow.module.css:59-66:
// a streaming summary fades its last 48px into the conversation surface. The
// row sits on a white parent so the theme-background scrim is measurable even
// where the summary has no glyph; a settled row paints no scrim.
func TestStreamReasoningFadeCoversRightEdge(t *testing.T) {
	message := transcriptMessage{ID: "r1", Role: "assistant", Kind: "reasoning", Live: true,
		Text: "流式推理片段正在逐步输出\n\n下一段"}
	render := func(live bool) (*ui.Tester, ui.Rect) {
		m := message
		m.Live = live
		a := &desktop{}
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Padding(16, 32).Background(ui.RGB(255, 255, 255)).
				Font(workbenchTheme.Font).FontSize(14).Children(func() {
				a.reasoningView(c, m)
			})
		}, 600, 120)
		view.Frame()
		row, ok := view.AccessByRole(ui.RoleButton, "思考")
		if !ok {
			t.Fatalf("the reasoning row is missing (live=%v): %v", live, view.Texts())
		}
		return view, row.Bounds
	}
	// ink sums an RGB pixel; the white parent is 765 and the theme background is
	// the scrim's opaque end.
	sample := func(view *ui.Tester, x, y int) int {
		r, g, b, _ := view.Image().At(x, y).RGBA()
		return int(r>>8) + int(g>>8) + int(b>>8)
	}
	bg := workbenchTheme.Background
	bgInk := int(bg.R) + int(bg.G) + int(bg.B)
	stream, bounds := render(true)
	y := int(bounds.Y) + 3
	right := int(bounds.X + bounds.W)
	outer := sample(stream, right-49, y)
	edge := sample(stream, right-47, y)
	middle := sample(stream, right-24, y)
	inner := sample(stream, right-2, y)
	if outer < 755 {
		t.Fatalf("the pixel 49px from the right edge is %d, want the white parent (765): the fade must be 48px wide", outer)
	}
	if !(edge > middle && middle > inner) {
		t.Fatalf("the streaming summary has no right-edge gradient: 47px=%d, 24px=%d, 2px=%d", edge, middle, inner)
	}
	if middle > 700 || inner > bgInk+24 {
		t.Fatalf("the streaming gradient does not reach the conversation background: 24px=%d, 2px=%d, background=%d", middle, inner, bgInk)
	}
	settled, bounds := render(false)
	y = int(bounds.Y) + 3
	right = int(bounds.X + bounds.W)
	for _, offset := range []int{49, 47, 24, 2} {
		if ink := sample(settled, right-offset, y); ink < 755 {
			t.Fatalf("the settled summary painted a scrim %dpx from its right edge (%d); only a streaming row fades", offset, ink)
		}
	}
}

// TestStreamProcessHeaderShowsDuration draws a settled process group and checks
// the official "已完成，用时 1分23秒" caption.
func TestStreamProcessHeaderShowsDuration(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "10", Role: "assistant", Kind: "reasoning", Text: "想一想"},
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c1", Name: "read", Status: "done", Detail: "ok"}},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{10: 1},
		toolTurns:    map[string]int{"c1": 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 84_000},
	}
	view := ui.NewTester(func(c *ui.Context) { a.timelineView(c) }, 900, 700)
	view.Frame()
	joined := strings.Join(view.Texts(), "")
	if !strings.Contains(joined, "已完成，用时 1分23秒") {
		t.Fatalf("process header = %q; want 已完成，用时 1分23秒", joined)
	}
}
