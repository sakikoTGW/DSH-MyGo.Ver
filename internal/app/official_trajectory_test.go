package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// trajectoryTestDesktop builds two settled Turns: the first has a user row, a
// reasoning block, a tool call and an answer; the second has a user row and an
// answer. Turn 1 has both usage and a recorded duration, so the table and the
// inspector have a known token/duration value to show; Turn 2 has neither.
func trajectoryTestDesktop() *desktop {
	a := &desktop{activeTab: "trajectory"}
	a.settings.developerTools = true
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "请检查 main.go"},
		{ID: "2", Role: "assistant", Kind: "reasoning", Text: "先读 main.go 再回答"},
		{ID: "tool:c1", Role: "tool", Kind: "tool", Tool: &toolRecord{
			CallID: "c1", Name: "read", Status: "done", Summary: "main.go", Path: "main.go",
			Args:   json.RawMessage(`{"file_path":"main.go"}`),
			Result: json.RawMessage(`{"content":"package main"}`),
		}},
		{ID: "4", Role: "assistant", Kind: "text", Text: "已读取完成"},
		{ID: "5", Role: "user", Kind: "text", Text: "谢谢"},
		{ID: "6", Role: "assistant", Kind: "text", Text: "不客气"},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{1: 1, 2: 1, 4: 1, 5: 2, 6: 2},
		toolTurns:    map[string]int{"c1": 1},
		messageTimes: map[int64]int64{
			1: 1_700_000_001_000, 2: 1_700_000_002_000, 4: 1_700_000_004_000,
			5: 1_700_000_005_000, 6: 1_700_000_006_000,
		},
		turnStarts: map[int]int64{1: 1_000, 2: 20_000},
		turnEnds:   map[int]int64{1: 84_000, 2: 25_000},
		turnAttempts: map[int][]turnUsageAttempt{
			1: {{
				uncachedInput: 1_000, output: 536, total: 1_536,
				hasCacheRead: true, hasCacheWrite: true,
			}},
		},
	}
	return a
}

func trajectoryTestView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
}

func TestTrajectoryCompactSearchAndControls(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en"} {
		a := trajectoryTestDesktop()
		a.trajectoryHasMore = true
		v := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(520).FillHeight().Children(func() { a.trajectoryView(c) })
		}, 1100, 620)
		v.SetLocale(locale)
		v.Frame()
		label := localizedTextForLanguage(locale, "搜索轨迹", "Search trajectory")
		for _, query := range []string{"", "READ"} {
			field, ok := v.AccessByRole(ui.RoleTextField, label)
			if !ok || field.Bounds.W < 84 || field.Bounds.X+field.Bounds.W > 520 {
				t.Fatalf("%s field out of bounds: %+v", label, field.Bounds)
			}
			if query == "" {
				v.ClickAt(field.Bounds.X+12, field.Bounds.Y+10)
				v.Type("READ")
				v.Frame()
			}
		}
		for _, label := range []string{
			localizedTextForLanguage(locale, "清除搜索", "Clear search"),
			localizedTextForLanguage(locale, "收起全部", "Collapse all"),
			localizedTextForLanguage(locale, "加载更早", "Load earlier"),
		} {
			if b, ok := v.AccessByRole(ui.RoleButton, label); !ok || b.Bounds.X+b.Bounds.W > 520 || b.Offscreen {
				t.Errorf("%s missing or clipped: %+v", label, b.Bounds)
			}
		}
	}
}

func trajectoryTextIndex(texts []string, want string) int {
	for i, text := range texts {
		if text == want {
			return i
		}
	}
	return -1
}

func trajectoryClickRole(t *testing.T, view *ui.Tester, role ui.Role, name string) {
	t.Helper()
	info, ok := view.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no accessible %v named %q; texts: %v", role, name, view.Texts())
	}
	view.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
}

// TestTrajectoryGroupsByTurnAndFoldsRows covers the ledger's Turn sections, the
// per-row Turn facts, and the independent reasoning/tool folds plus the
// all-rows control. A selected tool row also unfolds its payload.
func TestTrajectoryGroupsByTurnAndFoldsRows(t *testing.T) {
	a := trajectoryTestDesktop()
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()

	texts := view.Texts()
	turn1 := trajectoryTextIndex(texts, "第 1 轮")
	reasoning := trajectoryTextIndex(texts, "先读 main.go 再回答")
	turn2 := trajectoryTextIndex(texts, "第 2 轮")
	if turn1 < 0 || reasoning < 0 || turn2 < 0 || !(turn1 < reasoning && reasoning < turn2) {
		t.Fatalf("Turn sections are not in transcript order (1=%d, reasoning=%d, 2=%d): %v",
			turn1, reasoning, turn2, texts)
	}
	for _, want := range []string{"read", "请检查 main.go", "已读取完成", "1,536 tok", "1m23s"} {
		if !view.HasText(want) {
			t.Fatalf("ledger is missing %q: %v", want, texts)
		}
	}

	// The reasoning fold hides only reasoning rows.
	trajectoryClickRole(t, view, ui.RoleButton, "思考")
	view.Frame()
	if view.HasText("先读 main.go 再回答") {
		t.Fatalf("the reasoning fold left its row visible: %v", view.Texts())
	}
	if !view.HasText("read") {
		t.Fatalf("the reasoning fold also hid the tool row: %v", view.Texts())
	}

	// The tool fold is independent and leaves the reasoning fold in place.
	trajectoryClickRole(t, view, ui.RoleButton, "工具")
	view.Frame()
	if view.HasText("read") {
		t.Fatalf("the tool fold left its row visible: %v", view.Texts())
	}

	// Unfolding reasoning brings it back without unfolding tools.
	trajectoryClickRole(t, view, ui.RoleButton, "思考")
	view.Frame()
	if !view.HasText("先读 main.go 再回答") {
		t.Fatalf("unfolding reasoning did not restore its row: %v", view.Texts())
	}
	if view.HasText("read") {
		t.Fatalf("unfolding reasoning unexpectedly restored the tool row: %v", view.Texts())
	}

	// Unfolding tools restores the tool row; selecting it unfolds its payload.
	trajectoryClickRole(t, view, ui.RoleButton, "工具")
	view.Frame()
	if err := view.Click("read"); err != nil {
		t.Fatalf("select the tool row: %v", err)
	}
	view.Frame()
	for _, want := range []string{"file_path", "package main"} {
		if !view.HasText(want) {
			t.Fatalf("the selected tool row did not unfold %q: %v", want, view.Texts())
		}
	}

	// Collapse all / expand all is one control over both folds.
	if err := view.Click("收起全部"); err != nil {
		t.Fatalf("collapse all: %v", err)
	}
	view.Frame()
	if view.HasText("先读 main.go 再回答") || view.HasText("read") {
		t.Fatalf("collapse all left rows visible: %v", view.Texts())
	}
	if err := view.Click("展开全部"); err != nil {
		t.Fatalf("expand all: %v", err)
	}
	view.Frame()
	for _, want := range []string{"先读 main.go 再回答", "read"} {
		if !view.HasText(want) {
			t.Fatalf("expand all did not restore %q: %v", want, view.Texts())
		}
	}
}

// TestTrajectorySearchFiltersRowsAndShowsEmptyState covers the live search:
// case-insensitive tool-name matching, Turn headers retained for matching
// sections only, and the localized no-result state with its clear action.
func TestTrajectorySearchFiltersRowsAndShowsEmptyState(t *testing.T) {
	a := trajectoryTestDesktop()
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()

	info, ok := view.AccessByRole(ui.RoleTextField, "搜索轨迹")
	if !ok {
		t.Fatalf("the search field has no accessible name: %v", view.Texts())
	}
	view.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	view.Frame()
	view.Type("READ")
	view.Frame()
	if !view.HasText("read") {
		t.Fatalf("case-insensitive tool-name search dropped the tool row: %v", view.Texts())
	}
	for _, absent := range []string{"用户消息", "助手消息", "第 2 轮"} {
		if view.HasText(absent) {
			t.Fatalf("search %q kept %q: %v", "READ", absent, view.Texts())
		}
	}

	view.Key(ui.Cmd, ui.KeyA)
	view.Type("zzz")
	view.Frame()
	if !view.HasText("无结果") {
		t.Fatalf("an unmatched search did not show the empty state: %v", view.Texts())
	}
	if err := view.Click("清除搜索"); err != nil {
		t.Fatalf("clear the unmatched search: %v", err)
	}
	view.Frame()
	for _, want := range []string{"用户消息", "read", "第 2 轮"} {
		if !view.HasText(want) {
			t.Fatalf("clearing the search did not restore %q: %v", want, view.Texts())
		}
	}
}

// TestTrajectoryInspectorShowsTurnUsageAndDuration covers selecting a ledger
// row: the local inspector opens with the row identity, Turn usage and Turn
// duration, and its close control removes the panel.
func TestTrajectoryInspectorShowsTurnUsageAndDuration(t *testing.T) {
	a := trajectoryTestDesktop()
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()

	if err := view.Click("助手消息"); err != nil {
		t.Fatalf("select the first assistant row: %v", err)
	}
	view.Frame()
	for _, want := range []string{"事件详情", "seq", "role", "第 1 轮", "用量", "Token", "不可用", "时长"} {
		if !view.HasText(want) {
			t.Fatalf("inspector is missing %q: %v", want, view.Texts())
		}
	}

	trajectoryClickRole(t, view, ui.RoleButton, "关闭详情")
	view.Frame()
	if view.HasText("事件详情") {
		t.Fatalf("the close control left the inspector open: %v", view.Texts())
	}
}

// trajectoryClickRolePrefix finds the first accessible control whose name
// starts with prefix. The timeline segments carry their Turn description as the
// accessible name, so a test can click a segment without guessing its width.
func trajectoryClickRolePrefix(t *testing.T, view *ui.Tester, role ui.Role, prefix string) {
	t.Helper()
	for _, info := range view.AccessAll() {
		if info.Role == role && strings.HasPrefix(info.Name, prefix) {
			view.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
			return
		}
	}
	t.Fatalf("no accessible %v named %q*; texts: %v", role, prefix, view.Texts())
}

// TestTrajectoryTimelineSelectsTurn covers the overview bar's click-to-record:
// clicking near a Turn's first span selects that event and opens the inspector.
func TestTrajectoryTimelineSelectsTurn(t *testing.T) {
	a := trajectoryTestDesktop()
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()

	track, ok := view.AccessByRole(ui.RoleGroup, "轨迹时间线")
	if !ok {
		t.Fatalf("timeline track is missing: %v", view.AccessAll())
	}
	clickAt := func(fraction float32) {
		view.ClickAt(track.Bounds.X+track.Bounds.W*fraction, track.Bounds.Y+track.Bounds.H/2)
		view.Frame()
	}
	clickAt(0.1)
	for _, want := range []string{"事件详情", "第 1 轮", "请检查 main.go"} {
		if !view.HasText(want) {
			t.Fatalf("Turn 1 click did not select its first event (%q missing): %v", want, view.Texts())
		}
	}

	clickAt(0.8)
	for _, want := range []string{"事件详情", "第 2 轮", "谢谢"} {
		if !view.HasText(want) {
			t.Fatalf("Turn 2 click did not select its first event (%q missing): %v", want, view.Texts())
		}
	}
}

// TestTrajectoryEmptyState covers a Session without transcript rows: the
// developer tab stays usable and says its own surface is empty instead of
// replaying a conversation that does not exist.
func TestTrajectoryEmptyState(t *testing.T) {
	a := &desktop{activeTab: "trajectory"}
	a.settings.developerTools = true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.timelineView(c)
	}, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	for _, want := range []string{"轨迹为空", "当前会话还没有事件。"} {
		if !view.HasText(want) {
			t.Fatalf("empty trajectory is missing %q: %v", want, view.Texts())
		}
	}
	if strings.Contains(strings.Join(view.Texts(), " "), "从这个项目开始") {
		t.Fatal("the empty trajectory fell back to the conversation empty state")
	}
}

// TestTrajectoryRendersLoadedOlderRows checks the backwards pager's folded
// window: rows fetched by loadOlderTrajectory render before the live window and
// the toolbar offers the next page until the Host says there is none.
func TestTrajectoryRendersLoadedOlderRows(t *testing.T) {
	a := trajectoryTestDesktop()
	a.sessionID = "s1"
	a.trajectorySession = "s1"
	a.trajectoryHasMore = true
	a.trajectoryOlder = []transcriptMessage{{ID: "0", Role: "assistant", Kind: "text", Text: "更早的回答"}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.trajectoryView(c)
	}, 1200, 700)
	view.SetLocale("zh-CN")
	if !view.HasText("更早的回答") {
		t.Fatalf("loaded older row is missing: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "加载更早"); !ok {
		t.Fatalf("the pager button is missing: %v", view.AccessAll())
	}
	a.trajectoryHasMore = false
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "加载更早"); ok {
		t.Fatal("the pager stayed visible after the Host returned hasMore=false")
	}
}

// TestTrajectoryShowsRecordedSteps checks the recorded assistant/message and
// tool/call Steps in the Turn/Step cell; rows without a Step keep the plain Turn.
func TestTrajectoryShowsRecordedSteps(t *testing.T) {
	a := trajectoryTestDesktop()
	a.sessionMeta.messageSteps = map[int64]int{2: 1, 4: 2, 6: 1}
	a.sessionMeta.toolSteps = map[string]int{"c1": 1}
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText("T1 · S2") {
		t.Fatalf("assistant step 2 is missing: %v", view.Texts())
	}
	if !view.HasText("T1 · S1") {
		t.Fatalf("tool/reasoning step 1 is missing: %v", view.Texts())
	}
}

// TestTrajectoryTimelineDragFocusesEvents covers the overview's pointer gesture:
// a horizontal drag commits a focus range and the ledger reports it.
func TestTrajectoryTimelineDragFocusesEvents(t *testing.T) {
	a := trajectoryTestDesktop()
	a.sessionID = "s1"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.trajectoryView(c)
	}, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	info, ok := view.AccessByRole(ui.RoleGroup, "轨迹时间线")
	if !ok {
		t.Fatalf("timeline track is missing: %v", view.AccessAll())
	}
	y := info.Bounds.Y + info.Bounds.H/2
	view.Press(info.Bounds.X+info.Bounds.W*0.2, y)
	view.Move(info.Bounds.X+info.Bounds.W*0.8, y)
	view.Release(info.Bounds.X+info.Bounds.W*0.8, y)
	view.Frame()
	focused := false
	for _, text := range view.Texts() {
		if strings.HasPrefix(text, "已聚焦") {
			focused = true
			break
		}
	}
	if !focused {
		t.Fatalf("drag did not commit a focus range: %v", view.Texts())
	}
}

// TestTrajectoryTimelineWheelZooms covers the overview's wheel zoom and reset.
func TestTrajectoryTimelineWheelZooms(t *testing.T) {
	a := trajectoryTestDesktop()
	a.sessionID = "s1"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.trajectoryView(c)
	}, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	info, ok := view.AccessByRole(ui.RoleGroup, "轨迹时间线")
	if !ok {
		t.Fatalf("timeline track is missing: %v", view.AccessAll())
	}
	view.Wheel(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2, 0, -120)
	view.Frame()
	zoomed := false
	for _, text := range view.Texts() {
		if strings.HasSuffix(text, "%") && text != "100%" {
			zoomed = true
			break
		}
	}
	if !zoomed {
		t.Fatalf("wheel did not zoom the timeline: %v", view.Texts())
	}
	if err := view.Click("重置缩放"); err != nil {
		t.Fatalf("reset zoom: %v", err)
	}
}

// TestTrajectoryInspectorShowsRawSchemaAndDiff covers the inspector sections
// added for the official Raw/Schema/Diff tabs. The tool call is selected from
// the timeline, then the inspector renders the raw record, the tool schema
// section (unavailable without a client) and the diff section.
func TestTrajectoryInspectorShowsRawSchemaAndDiff(t *testing.T) {
	a := trajectoryTestDesktop()
	a.sessionID = "s1"
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()
	track, ok := view.AccessByRole(ui.RoleGroup, "轨迹时间线")
	if !ok {
		t.Fatalf("timeline track is missing: %v", view.AccessAll())
	}
	view.ClickAt(track.Bounds.X+track.Bounds.W*0.42, track.Bounds.Y+track.Bounds.H/2)
	view.Frame()
	for _, want := range []string{"原始事件", "Schema", "差异"} {
		if !view.HasText(want) {
			t.Fatalf("inspector is missing %q: %v", want, view.Texts())
		}
	}
	raw := trajectoryRawEvent(transcriptMessage{
		ID: "7", Role: "tool", Kind: "tool",
		Tool: &toolRecord{CallID: "c7", Name: "read", Status: "done", Args: json.RawMessage([]byte("{\"path\":\"main.go\"}"))},
	})
	if !strings.Contains(raw, "callId") || !strings.Contains(raw, "main.go") {
		t.Fatalf("raw event lost the tool payload: %s", raw)
	}
}

// TestTrajectoryTimelineModeToggle covers the equal/duration projection switch.
func TestTrajectoryTimelineModeToggle(t *testing.T) {
	a := trajectoryTestDesktop()
	a.sessionID = "s1"
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "等宽"); !ok {
		t.Fatalf("equal mode button is missing: %v", view.AccessAll())
	}
	if err := view.Click("等宽"); err != nil {
		t.Fatalf("switch timeline mode: %v", err)
	}
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "耗时"); !ok {
		t.Fatalf("timeline did not switch to duration mode: %v", view.AccessAll())
	}
}
