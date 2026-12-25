package app

import (
	"encoding/json"
	"image/png"
	"os"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

func subagentPanelFixture() *desktop {
	return &desktop{
		sessionID: "parent",
		project:   workspace.Project{Path: "workspace"},
		sessionMeta: sessionMeta{Subagents: []sessionSubagent{
			{ID: "a", Label: "Agent A", Mode: "continuable", CreatedAt: 1},
			{ID: "external", Label: "External run", Mode: "external", CreatedAt: 2},
		}},
		sessionMetas: map[string]*sessionMeta{
			"a": {Subagents: []sessionSubagent{{ID: "b", Label: "Agent B", Mode: "one-shot", CreatedAt: 3}}},
			"b": {Subagents: []sessionSubagent{{ID: "c", Label: "Agent C", Mode: "continuable", CreatedAt: 4}}},
		},
		running: map[string]bool{},
	}
}

func subagentPanelTester(a *desktop, width int) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.sessionPanelSections(c, 620)
	}, width, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func subagentPanelSave(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MYGO_INTERACTION_EVIDENCE_DIR")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.CreateTemp(dir, "subagent-tree-"+name+"-*.png")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("native screenshot: %s", file.Name())
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSubagentPanelRecursiveTreeAddressAndDisclosure(t *testing.T) {
	a := subagentPanelFixture()
	var section *sessionPanelSection
	for _, candidate := range sessionPanelSectionList() {
		if candidate.ID == "subagents" {
			section = &candidate
			break
		}
	}
	if section == nil || section.Order != 200 || !section.Visible(a) {
		t.Fatalf("subagent section missing or not visible: %+v", section)
	}
	view := subagentPanelTester(a, 520)
	if !view.HasText("Agent A") || view.HasText("Agent B") {
		t.Fatalf("initial tree should show direct children only: %v", view.Texts())
	}
	if _, ok := view.Find("Agent A"); !ok {
		t.Fatal("Agent A row is missing")
	}
	subagentPanelSave(t, view, "root-collapsed")
	if err := view.Click("展开 Agent A"); err != nil {
		t.Fatalf("expand Agent A: %v", err)
	}
	view.Frame()
	if !view.HasText("Agent B") || view.HasText("Agent C") || a.sessionID != "parent" {
		t.Fatalf("expanding A must reveal B without navigation: session=%q texts=%v", a.sessionID, view.Texts())
	}
	subagentPanelSave(t, view, "root-expanded-one-level")
	if _, ok := view.Find("Agent B"); !ok {
		t.Fatal("Agent B row is missing after A expanded")
	}
	if err := view.Click("展开 Agent B"); err != nil {
		t.Fatalf("expand Agent B: %v", err)
	}
	view.Frame()
	if !view.HasText("Agent C") || a.sessionID != "parent" {
		t.Fatalf("expanding B must reveal C without navigation: session=%q texts=%v", a.sessionID, view.Texts())
	}
	subagentPanelSave(t, view, "root-expanded-three-levels")
	if err := view.Click("Agent C"); err != nil {
		t.Fatalf("open grandchild: %v", err)
	}
	if a.team.parents["c"] != "b" || a.team.modes["c"] != "continuable" || a.sessionID != "parent" {
		t.Fatalf("grandchild address/mode = parent %q mode %q; foreground should await Host open", a.team.parents["c"], a.team.modes["c"])
	}
}

func TestSubagentPanelTreeExternalAndFoldLimits(t *testing.T) {
	a := subagentPanelFixture()
	state := subagentPanelFor(a)
	entries := make([]sessionSubagent, 6)
	for i := range entries {
		entries[i] = sessionSubagent{ID: string(rune('a' + i)), Mode: "continuable", CreatedAt: int64(i)}
	}
	subagentPanelProjectionEvent(a, a.sessionID, 1, entries)
	shown, foldable := subagentPanelRootEntries(a, state)
	if foldable || len(shown) != 6 {
		t.Fatalf("six entries should stay unfolded: shown=%d foldable=%v", len(shown), foldable)
	}
	entries = append(entries, sessionSubagent{ID: "g", Mode: "continuable", CreatedAt: 7})
	subagentPanelProjectionEvent(a, a.sessionID, 2, entries)
	shown, foldable = subagentPanelRootEntries(a, state)
	if !foldable || len(shown) != 5 {
		t.Fatalf("seven entries should fold after five: shown=%d foldable=%v", len(shown), foldable)
	}
	view := subagentPanelTester(a, 420)
	if _, ok := view.Find("Agent A"); ok {
		t.Fatal("root fixture replacement should hide Agent A")
	}

}

func TestSubagentPanelExternalRowCannotOpen(t *testing.T) {
	a := subagentPanelFixture()
	view := subagentPanelTester(a, 520)
	if err := view.Click("External run"); err != nil {
		// A disabled native row may be omitted from the pointer target index.
		if _, found := view.Find("External run"); found {
			t.Fatalf("external row could not be clicked despite being visible: %v", err)
		}
	}
	if a.team.parents["external"] != "" || a.team.modes["external"] != "" {
		t.Fatalf("external row registered an address: parents=%v modes=%v", a.team.parents, a.team.modes)
	}
}

func TestSubagentPanelRowOpenDoesNotToggleBranch(t *testing.T) {
	a := subagentPanelFixture()
	state := subagentPanelFor(a)
	view := subagentPanelTester(a, 520)
	if err := view.Click("Agent A"); err != nil {
		t.Fatalf("open Agent A: %v", err)
	}
	if a.team.parents["a"] != "parent" || a.team.modes["a"] != "continuable" {
		t.Fatalf("row open address = parent %q mode %q", a.team.parents["a"], a.team.modes["a"])
	}
	if state.expanded["a"] || view.HasText("Agent B") {
		t.Fatal("opening a row also toggled its disclosure")
	}
}

func TestSubagentPanelTreeKeyboardExpansionAndCollapse(t *testing.T) {
	a := subagentPanelFixture()
	view := subagentPanelTester(a, 520)
	if err := view.Click("Agent A"); err != nil {
		t.Fatalf("focus Agent A: %v", err)
	}
	view.Key(0, ui.KeyRight)
	view.Frame()
	if !view.HasText("Agent B") || a.sessionID != "parent" {
		t.Fatalf("Right should expand A without opening it: session=%q texts=%v", a.sessionID, view.Texts())
	}
	view.Key(0, ui.KeyLeft)
	view.Frame()
	if view.HasText("Agent B") {
		t.Fatalf("Left should collapse A: %v", view.Texts())
	}
}

func TestSubagentPanelActivityGlyphUsesOfficialCompletion(t *testing.T) {
	a := subagentPanelFixture()
	entry := sessionSubagent{ID: "a", Mode: "continuable"}
	if got := subagentPanelActivityGlyph(a, entry); got != "" {
		t.Fatalf("inactive child without completion fact got icon %q", got)
	}
	var meta sessionMeta
	meta.apply(json.RawMessage(`{"type":"projection","key":"subagentTiming","seq":1,"value":{"settledMs":1200,"lastTurnCompleted":true}}`))
	if meta.SubagentTiming == nil || !meta.SubagentTiming.LastTurnCompleted {
		t.Fatalf("completion projection did not decode: %+v", meta.SubagentTiming)
	}
	a.sessionMetas["a"].SubagentTiming = meta.SubagentTiming
	if got := subagentPanelActivityGlyph(a, entry); got != "check-circle-outline-regular" {
		t.Fatalf("completed child icon = %q", got)
	}
	a.running["a"] = true
	if got := subagentPanelActivityGlyph(a, entry); got != "loading-outline-regular" {
		t.Fatalf("running child icon = %q", got)
	}
	if got := subagentPanelActivityGlyph(a, sessionSubagent{ID: "external", Mode: "external"}); got != "globe-outline-regular" {
		t.Fatalf("external child icon = %q", got)
	}
}

func TestNestedSubagentParentNavigationPreservesMode(t *testing.T) {
	a := &desktop{
		sessionID:   "child",
		sessionMeta: sessionMeta{ParentSession: "parent"},
		sessionMetas: map[string]*sessionMeta{
			"parent":      {ParentSession: "grandparent"},
			"grandparent": {Subagents: []sessionSubagent{{ID: "parent", Mode: "one-shot"}}},
		},
	}
	a.openParentSession("parent")
	if a.team.parents["parent"] != "grandparent" || a.team.modes["parent"] != "one-shot" {
		t.Fatalf("restored parent address = parent %q mode %q", a.team.parents["parent"], a.team.modes["parent"])
	}
}

func TestNestedSubagentParentNavigationUsesUnknownWithoutCatalog(t *testing.T) {
	a := &desktop{
		sessionID:   "child",
		sessionMeta: sessionMeta{ParentSession: "parent"},
		sessionMetas: map[string]*sessionMeta{
			"parent": {ParentSession: "grandparent"},
		},
	}
	a.openParentSession("parent")
	if a.team.parents["parent"] != "grandparent" || a.team.modes["parent"] != "unknown" {
		t.Fatalf("restored parent address = parent %q mode %q", a.team.parents["parent"], a.team.modes["parent"])
	}
}
