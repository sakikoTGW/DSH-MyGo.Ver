package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/features/genui"
	"github.com/egoist/mygo/ui"
)

func TestGenuiPanelDesktopFrameFindsPanelsWhileTrajectoryIsVisible(t *testing.T) {
	a := rightbarFixture(t)
	a.shellEstablished = true
	a.activeTab = "trajectory"
	a.transcript.set([]transcriptMessage{genuiPanelMessage("10", `{"panel":true,"title":"Offscreen native panel","items":[{"type":"text","content":"Panel from offscreen chat"}]}`)})
	view := ui.NewTester(a.view, 1600, 900)
	view.Frame()
	if genuiPanelTabFor(t, a) == nil || !view.HasText("Offscreen native panel") {
		t.Fatalf("the actual desktop frame did not discover panels outside Chat view: %v", view.Texts())
	}
}

func TestGenuiPanelNativePendingAppendDiagnosticClearsWhenEarlierBaseArrives(t *testing.T) {
	a := genuiPanelFixture(t)
	append := genuiPanelMessage("20", `{"panel":true,"append":true,"computed":[{"id":"answer","expr":"base+1"}],"items":[{"type":"text","content":"Answer {{answer}}"}]}`)
	a.transcript.set([]transcriptMessage{append})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return []transcriptMessage{append} })
	view.Frame()
	if !view.HasText("dsh-ui") {
		t.Fatalf("pending unresolved append lost its raw-code diagnostic: %q", view.Texts())
	}
	a.transcript.upsert(genuiPanelMessage("10", `{"panel":true,"computed":[{"id":"base","expr":"amount*2"}],"items":[{"type":"input","id":"amount","inputType":"number","value":"3"}]}`))
	view.Frame()
	if view.HasText("dsh-ui") {
		t.Fatalf("resolved append kept a stale diagnostic/code block: %q", view.Texts())
	}
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("Answer 7") {
		t.Fatalf("late earlier base failed to compute and render pending append: %q", view.Texts())
	}
}

func TestGenuiPanelBudgetRejectionKeepsOriginalCodeAndNeverRendersInline(t *testing.T) {
	a := genuiPanelFixture(t)
	base := genui.Spec{Panel: true, Title: "Full panel"}
	for index := 0; index < 200; index++ {
		base.Items = append(base.Items, genui.Node{Type: "text", Fields: map[string]any{"type": "text", "content": fmt.Sprintf("node %d", index)}})
	}
	encoded, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	append := genuiPanelMessage("20", `{"panel":true,"append":true,"items":[{"type":"input","id":"rejected","label":"Rejected panel field"}]}`)
	a.transcript.set([]transcriptMessage{genuiPanelMessage("10", string(encoded)), append})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return []transcriptMessage{append} })
	view.Frame()
	if !view.HasText("dsh-ui") || !strings.Contains(strings.Join(view.Texts(), " "), "已达上限") {
		t.Fatalf("budget rejection was silent or discarded original code: %q", view.Texts())
	}
	if _, visible := view.Find("Rejected panel field"); visible {
		t.Fatal("a rejected panel was silently rendered as an inline input")
	}
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	if snapshot := a.genuiPanelStore().Snapshot(key); snapshot == nil || len(snapshot.Items) != 200 {
		t.Fatal("budget rejection damaged the prior valid panel")
	}
	// An earlier replace reduces the sorted base and lets this operation fit.
	// The raw fallback/overflow alert must disappear without a new source.
	a.transcript.upsert(genuiPanelMessage("15", `{"panel":true,"title":"Smaller earlier base","items":[{"type":"text","content":"small"}]}`))
	view.Frame()
	if view.HasText("dsh-ui") || strings.Contains(strings.Join(view.Texts(), " "), "已达上限") {
		t.Fatal("re-folded overflow operation kept stale error UI")
	}
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if _, visible := view.Find("Rejected panel field"); !visible {
		t.Fatal("earlier replace did not recover the once-rejected append in the native dock")
	}
}

func TestGenuiPanelMultipleFencesInOneDurableTextBlockUseSameSourceDuringDiscoveryAndRender(t *testing.T) {
	a := genuiPanelFixture(t)
	message := transcriptMessage{ID: "10:3", Role: "assistant", Kind: "text", Text: "Intro\n\n```dsh-ui\n{\"panel\":true,\"items\":[{\"type\":\"text\",\"content\":\"base\"}]}\n```\n\nBetween fences\n\n```dsh-ui\n{\"panel\":true,\"append\":true,\"items\":[{\"type\":\"text\",\"content\":\"once\"}]}\n```\n\nTail"}
	a.transcript.set([]transcriptMessage{message})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return []transcriptMessage{message} })
	for index := 0; index < 3; index++ {
		view.Frame()
	}
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	if snapshot := a.genuiPanelStore().Snapshot(key); snapshot == nil || len(snapshot.Items) != 2 || snapshot.Items[1].String("content") != "once" {
		t.Fatalf("discovery and markdown callback disagreed on fence identity: %+v", snapshot)
	}
	for _, text := range []string{"Intro", "Between fences", "Tail"} {
		if !view.HasText(text) {
			t.Fatalf("routing multiple panel fences hid surrounding text %q", text)
		}
	}
}

func TestGenuiPanelComputedOnlyBaseTraversesParserStoreAndActualDesktopDock(t *testing.T) {
	a := rightbarFixture(t)
	a.shellEstablished = true
	a.activeTab = "trajectory"
	base := genuiPanelMessage("10", `{"panel":true,"title":"Computed-only base","computed":[{"id":"base","expr":"6"}]}`)
	a.transcript.set([]transcriptMessage{base})
	view := ui.NewTester(a.view, 1600, 900)
	view.Frame()
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	snapshot := a.genuiPanelStore().Snapshot(key)
	if snapshot == nil || len(snapshot.Items) != 0 || len(snapshot.Computed) != 1 || !view.HasText("Computed-only base") {
		t.Fatalf("computed-only fence failed the production parser/discovery/dock path: snapshot=%+v texts=%q", snapshot, view.Texts())
	}
	identity := a.genuiPanelStore().StateKey(key)
	a.transcript.upsert(genuiPanelMessage("20", `{"panel":true,"append":true,"title":"Later title","computed":[{"id":"answer","expr":"base+1"}],"items":[{"type":"text","content":"Computed-only result {{answer}}"}]}`))
	view.Frame()
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	snapshot = a.genuiPanelStore().Snapshot(key)
	if !view.HasText("Computed-only result 7") || snapshot == nil || len(snapshot.Computed) != 2 || len(snapshot.Items) != 1 || snapshot.Title != "Computed-only base" {
		t.Fatalf("native dependent append lost its computed-only base: snapshot=%+v texts=%q", snapshot, view.Texts())
	}
	if a.genuiPanelStore().StateKey(key) != identity {
		t.Fatal("append after a computed-only base reset its panel interaction identity")
	}
}

func TestGenuiPanelNativeCloseCoversLaterHistoryBlockedByOverflowAcrossReopen(t *testing.T) {
	a := genuiPanelFixture(t)
	a.stateDir = t.TempDir()
	a.genuiPanelStore().SetLimits(genui.PanelLimits{MaxNodes: 1})
	history := []transcriptMessage{
		genuiPanelMessage("10", `{"panel":true,"items":[{"type":"text","content":"Base before overflow"}]}`),
		genuiPanelMessage("20", `{"panel":true,"append":true,"items":[{"type":"text","content":"Overflow"}]}`),
		genuiPanelMessage("30", `{"panel":true,"append":true,"items":[{"type":"text","content":"Blocked later history"}]}`),
	}
	a.transcript.set(history)
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	if err := view.Click("关闭 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.storageError != "" {
		t.Fatal(a.storageError)
	}
	reopened := genuiPanelFixture(t)
	reopened.project, reopened.sessionID, reopened.stateDir = a.project, a.sessionID, a.stateDir
	reopened.transcript.set(history)
	restored := genuiPanelNativeView(reopened, func() []transcriptMessage { return nil })
	restored.Frame()
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	if snapshot := reopened.genuiPanelStore().Snapshot(key); snapshot != nil {
		t.Fatalf("replay resurrected history previously blocked by overflow after explicit native close: %+v", snapshot)
	}
	for _, tab := range reopened.rightbarPanelOwner().tabs {
		if tab.kind == genuiPanelTabKind {
			t.Fatal("previously blocked history recreated the closed native dock")
		}
	}
	reopened.transcript.upsert(genuiPanelMessage("31", `{"panel":true,"append":true,"items":[{"type":"text","content":"New panel after close"}]}`))
	restored.Frame()
	if err := restored.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if !restored.HasText("New panel after close") || restored.HasText("Blocked later history") {
		t.Fatal("the persisted close barrier rejected new work or retained old blocked content")
	}
}
