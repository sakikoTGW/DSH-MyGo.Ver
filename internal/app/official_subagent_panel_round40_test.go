package app

import (
	"encoding/json"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func subagentPanelProjectionEvent(a *desktop, id string, seq int64, entries []sessionSubagent) {
	raw, err := json.Marshal(map[string]any{
		"type": "projection", "key": "subagentCatalog", "seq": seq, "value": entries,
	})
	if err != nil {
		panic(err)
	}
	a.applyEvent(dsh.Event{Type: "projection", SessionID: id, Raw: raw})
}

func TestSubagentPanelCatalogProjectionUpdatesVisibleTree(t *testing.T) {
	a := subagentPanelFixture()
	view := subagentPanelTester(a, 420)
	for _, label := range []string{"展开 Agent A", "展开 Agent B"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	if !view.HasText("Agent C") {
		t.Fatalf("fixture did not expand three levels: %v", view.Texts())
	}
	subagentPanelSave(t, view, "round40-before-projection")

	subagentPanelProjectionEvent(a, "parent", 10, []sessionSubagent{
		{ID: "a", Label: "Agent A renamed", Mode: "continuable"},
		{ID: "new", Label: "New direct child", Mode: "one-shot"},
	})
	subagentPanelProjectionEvent(a, "a", 11, []sessionSubagent{
		{ID: "b", Label: "Agent B renamed", Mode: "one-shot"},
		{ID: "sibling", Label: "New nested sibling", Mode: "continuable"},
	})
	subagentPanelProjectionEvent(a, "b", 12, []sessionSubagent{
		{ID: "new-grandchild", Label: "New grandchild", Mode: "one-shot"},
	})
	view.Frame()
	for _, label := range []string{"Agent A renamed", "Agent B renamed", "New direct child", "New nested sibling", "New grandchild"} {
		if !view.HasText(label) {
			t.Fatalf("projection update lost %q or collapsed a retained branch: %v", label, view.Texts())
		}
	}
	for _, stale := range []string{"Agent A", "Agent B", "Agent C", "External run"} {
		if _, found := view.AccessByRole(ui.RoleTreeItem, stale); found {
			t.Fatalf("removed or renamed catalog entry %q stayed visible: %v", stale, view.Texts())
		}
	}
	subagentPanelSave(t, view, "round40-after-projection-expanded")
	if err := view.Click("New grandchild"); err != nil {
		t.Fatal(err)
	}
	if a.sessionID != "parent" || a.team.parents["new-grandchild"] != "b" || a.team.modes["new-grandchild"] != "one-shot" {
		t.Fatalf("updated grandchild lost its direct address: session=%q parents=%v modes=%v", a.sessionID, a.team.parents, a.team.modes)
	}

	subagentPanelProjectionEvent(a, "parent", 13, []sessionSubagent{})
	view.Frame()
	if view.HasText("子智能体") || view.HasText("Agent A renamed") {
		t.Fatalf("an emptied catalog kept the section visible: %v", view.Texts())
	}
	subagentPanelSave(t, view, "round40-empty-projection")
}

func TestSubagentPanelBaselineRemovesStaleCatalogWithoutLosingExpansion(t *testing.T) {
	a := subagentPanelFixture()
	view := subagentPanelTester(a, 420)
	if err := view.Click("展开 Agent A"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("Agent B") {
		t.Fatal("fixture did not expand Agent A")
	}
	// Establish a projected catalog, then omit it from a newer complete baseline.
	subagentPanelProjectionEvent(a, "a", 10, a.sessionMetas["a"].Subagents)
	view.Frame()
	a.applyEvent(dsh.Event{Type: "projection-baseline", SessionID: "a", Raw: json.RawMessage(`{"type":"projection-baseline","projections":{"asOfSeq":11,"values":{}}}`)})
	view.Frame()
	if view.HasText("Agent B") {
		t.Fatalf("baseline removal retained a stale child: %v", view.Texts())
	}
	if _, ok := view.Find("收起 Agent A"); ok {
		t.Fatal("a removed catalog still exposes its disclosure")
	}
	subagentPanelProjectionEvent(a, "a", 12, []sessionSubagent{{ID: "replacement", Label: "Replacement child", Mode: "continuable"}})
	view.Frame()
	if !view.HasText("Replacement child") {
		t.Fatalf("restoring known membership lost the user's expanded branch: %v", view.Texts())
	}
	subagentPanelSave(t, view, "round40-baseline-replaced-expanded")
}

func TestSubagentPanelOnlyConfirmedMembershipExposesDisclosure(t *testing.T) {
	for _, loadState := range []string{"idle", "loading", "error", "ready", "migration-required"} {
		t.Run(loadState, func(t *testing.T) {
			a := subagentPanelFixture()
			delete(a.sessionMetas, "a")
			state := subagentPanelFor(a)
			subagentPanelLevelFor(a, state, "a").state = loadState
			view := subagentPanelTester(a, 360)
			if _, ok := view.Find("展开 Agent A"); ok {
				t.Fatalf("%s without known children exposes a disclosure", loadState)
			}
			if err := view.Click("Agent A"); err != nil {
				t.Fatal(err)
			}
			view.Key(0, ui.KeyRight)
			view.Frame()
			if _, ok := view.Find("收起 Agent A"); ok {
				t.Fatalf("ArrowRight expanded %s without known children", loadState)
			}
			if view.HasText("正在读取子会话…") || view.HasText("暂无子会话") {
				t.Fatalf("ArrowRight rendered an unconfirmed branch: %v", view.Texts())
			}
			if loadState == "idle" {
				subagentPanelSave(t, view, "round40-unconfirmed-no-disclosure")
			}
		})
	}
}

// Wire tests render the registered tree section alone so another section's
// background Host request cannot enter this test's native UI callback queue.
func subagentPanelRegisteredSectionTester(a *desktop, width int) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		for _, section := range sessionPanelSectionList() {
			if section.ID == "subagents" && section.Visible(a) {
				section.Render(a, c)
			}
		}
	}, width, 400)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func TestSubagentPanelUnconfirmedArrowRightDoesNotRead(t *testing.T) {
	a := subagentPanelFixture()
	delete(a.sessionMetas, "a")
	a.client = feedbackFakeBridge(t)
	callbacks := make(chan func(), 4)
	a.runtimeUI = func(fn func()) { callbacks <- fn }
	view := subagentPanelRegisteredSectionTester(a, 360)
	for attempts := 0; attempts < 10 && !view.Focused("Agent A"); attempts++ {
		view.Key(0, ui.KeyTab)
		view.Frame()
	}
	if !view.Focused("Agent A") {
		t.Fatal("Agent A did not receive native keyboard focus")
	}
	view.Key(0, ui.KeyRight)
	view.Frame()
	if view.HasText("正在读取子会话…") {
		t.Fatalf("ArrowRight started catalog discovery without confirmed membership: %v", view.Texts())
	}
	// A later explicit, confirmed expansion must still read through the real client.
	subagentPanelProjectionEvent(a, "a", 10, []sessionSubagent{{ID: "b", Label: "Confirmed child", Mode: "one-shot"}})
	view.Frame()
	if err := view.Click("展开 Agent A"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("Confirmed child") || a.sessionID != "parent" {
		t.Fatalf("confirmed disclosure did not expand without navigation: %v", view.Texts())
	}
	args := nextFeedbackCall(t, a.client, "remote", "invoke")
	var call struct {
		Namespace string `json:"namespace"`
		Method    string `json:"method"`
		Args      []struct {
			SessionID string `json:"sessionId"`
		} `json:"args"`
	}
	if len(args) != 1 || json.Unmarshal(args[0], &call) != nil || call.Namespace != "session" || call.Method != "projections" || len(call.Args) != 1 || call.Args[0].SessionID != "a" {
		t.Fatalf("confirmed expansion sent the wrong catalog request: %s", args)
	}
	select {
	case callback := <-callbacks:
		// A newer projection arrives before the older read can report its failure.
		subagentPanelProjectionEvent(a, "a", 11, []sessionSubagent{{ID: "latest", Label: "Latest streamed child", Mode: "continuable"}})
		callback()
	case <-time.After(10 * time.Second):
		t.Fatal("catalog read did not return to the native UI")
	}
	view.Frame()
	if !view.HasText("Latest streamed child") || view.HasText("Confirmed child") || view.HasText("读取失败") {
		t.Fatalf("a stale catalog read overwrote newer streamed membership or its ready state: %v", view.Texts())
	}
	subagentPanelSave(t, view, "round40-stream-wins-pending-read")
}

func TestSubagentPanelConfirmedChildrenRemainExpandableDuringRead(t *testing.T) {
	for _, loadState := range []string{"ready", "loading", "error"} {
		t.Run(loadState, func(t *testing.T) {
			a := subagentPanelFixture()
			state := subagentPanelFor(a)
			subagentPanelLevelFor(a, state, "a").state = loadState
			view := subagentPanelTester(a, 360)
			if err := view.Click("展开 Agent A"); err != nil {
				t.Fatalf("%s with known children has no disclosure: %v", loadState, err)
			}
			view.Frame()
			if !view.HasText("Agent B") || a.sessionID != "parent" {
				t.Fatalf("%s lost known children or navigated on disclosure: %v", loadState, view.Texts())
			}
			subagentPanelSave(t, view, "round40-confirmed-"+loadState)
		})
	}
}

func TestSubagentPanelEmptyCatalogErrorHasIndependentRetry(t *testing.T) {
	a := subagentPanelFixture()
	delete(a.sessionMetas, "a")
	a.client = feedbackFakeBridge(t)
	callbacks := make(chan func(), 4)
	a.runtimeUI = func(fn func()) { callbacks <- fn }
	state := subagentPanelFor(a)
	subagentPanelLevelFor(a, state, "a").state = "error"
	view := subagentPanelRegisteredSectionTester(a, 360)
	if _, ok := view.Find("展开 Agent A"); ok {
		t.Fatal("an empty failed catalog exposes a disclosure")
	}
	if !view.HasText("读取失败") {
		t.Fatalf("empty failed catalog lost its recovery notice: %v", view.Texts())
	}
	subagentPanelSave(t, view, "round40-unconfirmed-error-retry")
	if err := view.Click("重试"); err != nil {
		t.Fatalf("empty failed catalog has no independent retry: %v", err)
	}
	view.Frame()
	if a.sessionID != "parent" || view.HasText("Agent B") {
		t.Fatalf("retry opened a Session or invented child membership: %v", view.Texts())
	}
	_ = nextFeedbackCall(t, a.client, "remote", "invoke")
	select {
	case callback := <-callbacks:
		callback()
	case <-time.After(10 * time.Second):
		t.Fatal("retried catalog did not return to the native UI")
	}
	view.Frame()
	if !view.HasText("读取失败") {
		t.Fatalf("failed retry lost its recovery notice: %v", view.Texts())
	}
}
