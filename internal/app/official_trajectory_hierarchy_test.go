package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func trajectoryHierarchyDesktop() *desktop {
	a := &desktop{activeTab: "trajectory"}
	a.settings.developerTools = true
	a.transcript.rows = []transcriptMessage{
		{ID: "tool:parent", Kind: "tool", Role: "tool", Tool: &toolRecord{CallID: "parent", Name: "pwsh", Status: "done"}},
		{ID: "tool:child", Kind: "tool", Role: "tool", Tool: &toolRecord{CallID: "child", ParentCallID: "parent", Name: "read", Status: "done", Args: json.RawMessage(`{"path":"needle.go"}`)}},
		{ID: "tool:grandchild", Kind: "tool", Role: "tool", Tool: &toolRecord{CallID: "grandchild", ParentCallID: "child", Name: "grep", Status: "done"}},
		{ID: "tool:sibling", Kind: "tool", Role: "tool", Tool: &toolRecord{CallID: "sibling", ParentCallID: "parent", Name: "write", Status: "done"}},
		{ID: "tool:orphan", Kind: "tool", Role: "tool", Tool: &toolRecord{CallID: "orphan", ParentCallID: "outside-window", Name: "read_image", Status: "done"}},
	}
	a.sessionMeta.toolTurns = map[string]int{"parent": 1, "child": 1, "grandchild": 1, "sibling": 1, "orphan": 1}
	return a
}

func trajectoryEventRows(rows []trajectoryDisplayRow) []trajectoryDisplayRow {
	var events []trajectoryDisplayRow
	for _, row := range rows {
		if row.hasEvent {
			events = append(events, row)
		}
	}
	return events
}

func TestTrajectorySearchOverridesKindAndTurnFolding(t *testing.T) {
	a := trajectoryTestDesktop()
	state := &trajectoryViewState{hideReasoning: true, hideTools: true, collapsedTurns: map[int]bool{1: true}}
	for _, test := range []struct{ query, id string }{
		{"READ", "tool:c1"},
		{"先读", "2"},
		{"package main", "tool:c1"},
	} {
		state.query = test.query
		rows, reasoning, tools := trajectoryRows(a.trajectoryGroups(), state)
		events := trajectoryEventRows(rows)
		if len(events) != 1 || events[0].event.message.ID != test.id {
			t.Fatalf("query %q did not reveal folded match %q: %+v", test.query, test.id, events)
		}
		if len(rows) != 2 || !rows[0].header || rows[0].count != 1 || reasoning != 0 || tools != 0 {
			t.Fatalf("query %q gave misleading match/fold counts: rows=%+v folded=%d/%d", test.query, rows, reasoning, tools)
		}
	}
	state.query = ""
	rows, reasoning, tools := trajectoryRows(a.trajectoryGroups(), state)
	if trajectoryHasEventRow(rows, "event:2") || trajectoryHasEventRow(rows, "event:tool:c1") || trajectoryHasEventRow(rows, "event:1") {
		t.Fatalf("clearing search did not restore disclosure states: %+v", rows)
	}
	if reasoning != 1 || tools != 1 || !state.collapsedTurns[1] || !state.hideReasoning || !state.hideTools {
		t.Fatalf("search changed folding state/counts: reasoning=%d tools=%d state=%+v", reasoning, tools, state)
	}
}

func TestTrajectoryHierarchyResolvesOnlyRecordedParents(t *testing.T) {
	a := trajectoryHierarchyDesktop()
	// The existing resolver also handles a child arriving before its parent.
	a.transcript.rows[0], a.transcript.rows[1] = a.transcript.rows[1], a.transcript.rows[0]
	rows, _, _ := trajectoryRows(a.trajectoryGroups(), &trajectoryViewState{})
	want := map[string]struct {
		depth  int
		parent string
		count  int
	}{
		"parent": {0, "", 3}, "child": {1, "parent", 1}, "grandchild": {2, "child", 0},
		"sibling": {1, "parent", 0}, "orphan": {0, "", 0},
	}
	for _, row := range trajectoryEventRows(rows) {
		id := row.event.message.Tool.CallID
		expected := want[id]
		if row.toolDepth != expected.depth || row.parentCallID != expected.parent || len(row.subcallNames) != expected.count {
			t.Errorf("call %s depth/parent/descendants = %d/%q/%v, want %+v", id, row.toolDepth, row.parentCallID, row.subcallNames, expected)
		}
		delete(want, id)
	}
	if len(want) > 0 {
		t.Fatalf("tools disappeared from the ledger: %v", want)
	}
}

func TestTrajectoryMalformedParentsKeepEveryToolRenderable(t *testing.T) {
	t.Run("cycle", func(t *testing.T) {
		a := trajectoryHierarchyDesktop()
		a.transcript.rows = a.transcript.rows[:2]
		a.transcript.rows[0].Tool.ParentCallID = "child"
		rows, _, _ := trajectoryRows(a.trajectoryGroups(), &trajectoryViewState{})
		events := trajectoryEventRows(rows)
		if len(events) != 2 {
			t.Fatalf("cyclic parent IDs lost ledger records: %+v", events)
		}
		roots, children := 0, 0
		for _, row := range events {
			if row.toolDepth == 0 {
				roots++
			} else if row.toolDepth == 1 {
				children++
			} else {
				t.Fatalf("cycle produced an invalid indentation: %+v", row)
			}
		}
		if roots != 1 || children != 1 {
			t.Fatalf("cycle was not resolved as one renderable tree: roots=%d children=%d", roots, children)
		}
	})
	t.Run("duplicate call ID", func(t *testing.T) {
		a := trajectoryHierarchyDesktop()
		duplicate := transcriptMessage{ID: "tool:duplicate", Kind: "tool", Role: "tool", Tool: &toolRecord{CallID: "parent", Name: "duplicate", Status: "done"}}
		a.transcript.rows = append(a.transcript.rows, duplicate)
		rows, _, _ := trajectoryRows(a.trajectoryGroups(), &trajectoryViewState{})
		events := trajectoryEventRows(rows)
		if len(events) != 6 {
			t.Fatalf("duplicate call ID removed a ledger record: %+v", events)
		}
		for _, row := range events {
			if row.event.message.ID == "tool:parent" && len(row.subcallNames) != 3 {
				t.Fatalf("first call ID occurrence no longer owns its descendants: %+v", row)
			}
			if row.event.message.ID == "tool:duplicate" && (row.toolDepth != 0 || len(row.subcallNames) != 0) {
				t.Fatalf("duplicate ID acquired a synthetic tree relation: %+v", row)
			}
		}
	})
}

func TestTrajectorySearchRevealsCollapsedDescendants(t *testing.T) {
	a := trajectoryHierarchyDesktop()
	state := &trajectoryViewState{collapsedCalls: map[string]bool{"event:tool:parent": true, "event:tool:child": true}}
	rows, _, _ := trajectoryRows(a.trajectoryGroups(), state)
	if len(trajectoryEventRows(rows)) != 2 {
		t.Fatalf("parent disclosure did not hide exactly its three descendants: %+v", rows)
	}
	state.query, state.hideTools = "needle.go", true
	state.collapsedTurns = map[int]bool{1: true}
	rows, _, foldedTools := trajectoryRows(a.trajectoryGroups(), state)
	events := trajectoryEventRows(rows)
	if len(events) != 1 || events[0].event.message.Tool.CallID != "child" || events[0].toolDepth != 1 || events[0].parentCallID != "parent" || foldedTools != 0 {
		t.Fatalf("folded child match lost its recorded hierarchy: %+v, folded=%d", events, foldedTools)
	}
	state.query, state.hideTools = "", false
	state.collapsedTurns[1] = false
	rows, _, _ = trajectoryRows(a.trajectoryGroups(), state)
	if len(trajectoryEventRows(rows)) != 2 || !state.collapsedCalls["event:tool:parent"] || !state.collapsedCalls["event:tool:child"] {
		t.Fatalf("search did not preserve independent parent disclosures: %+v", rows)
	}
}

func TestTrajectoryBetweenTurnsRemainContinuousSections(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "unknown-a", Text: "before one"}, {ID: "unknown-b", Text: "before two"},
		{ID: "1", Role: "user", Text: "turn one"}, {ID: "unknown-c", Text: "between"},
		{ID: "2", Role: "user", Text: "turn two"}, {ID: "unknown-d", Text: "after"},
	}
	a.sessionMeta.messageTurns = map[int64]int{1: 1, 2: 2}
	groups := a.trajectoryGroups()
	if len(groups) != 5 {
		t.Fatalf("got %d sections, want five consecutive runs: %+v", len(groups), groups)
	}
	var order []string
	for i, group := range groups {
		wantTurn := []int{-1, 1, -1, 2, -1}[i]
		if group.turn != wantTurn {
			t.Errorf("section %d turn = %d, want %d", i, group.turn, wantTurn)
		}
		for _, event := range group.events {
			order = append(order, event.message.ID)
		}
	}
	if !reflect.DeepEqual(order, []string{"unknown-a", "unknown-b", "1", "unknown-c", "2", "unknown-d"}) {
		t.Fatalf("section grouping reordered the chronological ledger: %v", order)
	}
}

func TestTrajectoryCompactionsHaveIndependentBetweenTurnSections(t *testing.T) {
	first := &trajectoryRequestRecord{key: "compact-a", purpose: "compaction"}
	second := &trajectoryRequestRecord{key: "compact-b", purpose: "compaction"}
	groups := trajectorySections([]trajectoryEvent{
		{turn: -1, seq: 1}, {turn: -1, seq: 2, request: first}, {turn: -1, seq: 3, request: first},
		{turn: -1, seq: 4, request: second}, {turn: -1, seq: 5},
	})
	if len(groups) != 4 || len(groups[1].events) != 2 {
		t.Fatalf("independent compactions merged into another between-turn section: %+v", groups)
	}
	var seqs []int64
	for _, group := range groups {
		for _, event := range group.events {
			seqs = append(seqs, event.seq)
		}
	}
	if !reflect.DeepEqual(seqs, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("compaction sections changed source ordering: %v", seqs)
	}
}

func TestTrajectorySubcallDisclosureRendersIndentAndSummary(t *testing.T) {
	a := trajectoryHierarchyDesktop()
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()
	positions := map[string]ui.Rect{}
	for _, title := range []string{"pwsh", "read", "grep", "write", "read_image"} {
		bounds, found := view.Find(title)
		if !found {
			t.Fatalf("missing hierarchy row %s: %v", title, view.Texts())
		}
		positions[title] = bounds
	}
	for title, indent := range map[string]float32{"read": 26, "grep": 52, "write": 26, "read_image": 0} {
		if got := positions[title].X - positions["pwsh"].X; got != indent {
			t.Errorf("%s content inset = %.1fpx, want %.1fpx", title, got, indent)
		}
	}
	if !view.HasText("主调用") || !view.HasText("子调用") {
		t.Fatalf("main/subtool categories are missing: %v", view.Texts())
	}
	trajectoryParityCapture(t, view, "hierarchy-expanded")
	if err := view.Click("收起子调用: pwsh"); err != nil {
		t.Fatalf("click the parent subcall disclosure: %v", err)
	}
	view.Frame()
	for _, hidden := range []string{"read", "grep", "write"} {
		if _, present := view.Find(hidden); present {
			t.Errorf("folded parent still renders descendant %s: %v", hidden, view.Texts())
		}
	}
	if !view.HasText("3 个子调用：read, grep, write") || !view.HasText("pwsh") || !view.HasText("read_image") {
		t.Fatalf("parent fold lost its summary or hid an unrelated root: %v", view.Texts())
	}
	trajectoryParityCapture(t, view, "hierarchy-collapsed")
	if err := view.Click("展开子调用: pwsh"); err != nil {
		t.Fatalf("click the parent subcall disclosure again: %v", err)
	}
	view.Frame()
	for _, title := range []string{"read", "grep", "write"} {
		if _, present := view.Find(title); !present {
			t.Fatalf("expanding a parent did not restore descendant %s: %v", title, view.Texts())
		}
	}
}

func TestTrajectoryFoldedSearchRendersHeadlessly(t *testing.T) {
	a := trajectoryTestDesktop()
	view := trajectoryTestView(a)
	view.SetLocale("zh-CN")
	view.Frame()
	trajectoryClickRole(t, view, ui.RoleButton, "思考")
	view.Frame()
	trajectoryClickRole(t, view, ui.RoleButton, "工具")
	view.Frame()
	trajectoryClickRole(t, view, ui.RoleButton, "第 1 轮")
	view.Frame()
	field, ok := view.AccessByRole(ui.RoleTextField, "搜索轨迹")
	if !ok {
		t.Fatal("missing trajectory search input")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Frame()
	view.Type("main.go")
	view.Frame()
	if !view.HasText("先读 main.go 再回答") || !view.HasText("read") || view.HasText("无结果") {
		t.Fatalf("live search did not render matches behind kind and turn folds: %v", view.Texts())
	}
	trajectoryParityCapture(t, view, "folded-search-matches")
	trajectoryClickRole(t, view, ui.RoleButton, "清除搜索")
	view.Frame()
	if view.HasText("先读 main.go 再回答") || view.HasText("read") || view.HasText("请检查 main.go") {
		t.Fatalf("clearing live search discarded the prior fold state: %v", view.Texts())
	}
}
