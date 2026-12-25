package genui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func panelTestSpec(t *testing.T, source string) Spec {
	t.Helper()
	var spec Spec
	if err := json.Unmarshal([]byte(source), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func panelTextSpec(content string) Spec {
	return Spec{Items: []Node{{Type: "text", Fields: map[string]any{"type": "text", "content": content}}}}
}

func panelTestOperation(id string, seq int64, mode PanelMode, spec Spec) PanelOperation {
	return PanelOperation{SourceID: id, Order: PanelOrder{seq, 0, 0}, Mode: mode, Spec: spec}
}

func panelContents(spec *Spec) []string {
	if spec == nil {
		return nil
	}
	out := []string{}
	for _, node := range spec.Items {
		if node.Type == "text" {
			out = append(out, node.String("content"))
		}
	}
	return out
}

func TestGenuiPanelMergeTabsByLabelAndPlainTailWithoutMutatingSource(t *testing.T) {
	base := panelTestSpec(t, `{"title":"Base","gap":8,"computed":[{"id":"first","expr":"2"}],"items":[{"type":"tabs","tabs":[{"label":"A","items":[{"type":"text","content":"a1"}]},{"label":"B","items":[{"type":"text","content":"b1"}]}]}]}`)
	delta := panelTestSpec(t, `{"title":"Other","gap":24,"computed":[{"id":"last","expr":"first+1"}],"items":[{"type":"tabs","tabs":[{"label":"B","items":[{"type":"text","content":"b2"}]},{"label":"C","items":[{"type":"text","content":"c1"}]}]}]}`)
	beforeBase, _ := json.Marshal(base)
	beforeDelta, _ := json.Marshal(delta)
	merged := MergePanelSpecs(&base, delta)
	if merged.Title != "Base" || merged.Gap == nil || *merged.Gap != 8 || len(merged.Computed) != 2 || merged.Computed[1].Expr != "first+1" {
		t.Fatalf("append lost prior title/layout/computed chain: %+v", merged)
	}
	tabs := merged.Items[0].Objects("tabs")
	labels := []string{}
	for _, tab := range tabs {
		labels = append(labels, tab.String("label"))
	}
	if !reflect.DeepEqual(labels, []string{"A", "B", "C"}) || len(controlsChildren(tabs[1])) != 2 || controlsChildren(tabs[1])[1].String("content") != "b2" {
		t.Fatalf("tabs did not merge by stable label: %v", tabs)
	}
	// Changing a returned tree must not modify the author's read-only clone.
	merged.Items[0].Fields["tabs"] = nil
	afterBase, _ := json.Marshal(base)
	afterDelta, _ := json.Marshal(delta)
	if string(beforeBase) != string(afterBase) || string(beforeDelta) != string(afterDelta) {
		t.Fatal("panel merge mutated an original input")
	}
	plain := MergePanelSpecs(nil, panelTextSpec("first"))
	plain = MergePanelSpecs(&plain, panelTextSpec("second"))
	if !reflect.DeepEqual(panelContents(&plain), []string{"first", "second"}) {
		t.Fatalf("plain append replaced content: %+v", panelContents(&plain))
	}
	computedOnly := panelTestSpec(t, `{"computed":[{"id":"first","expr":"2"}],"items":[]}`)
	if merged := MergePanelSpecs(&computedOnly, delta); len(merged.Computed) != 2 {
		t.Fatal("empty item list discarded existing computed definitions")
	}
}

func TestGenuiPanelFoldUsesStableMessageBlockAndFenceOrder(t *testing.T) {
	ops := []PanelOperation{
		panelTestOperation("old", 1, PanelReplace, panelTextSpec("old")),
		panelTestOperation("replace", 5, PanelReplace, panelTextSpec("base")),
		{SourceID: "later-block", Order: PanelOrder{6, 2, 0}, Mode: PanelAppend, Spec: panelTextSpec("block")},
		{SourceID: "earlier-fence", Order: PanelOrder{6, 1, 1}, Mode: PanelAppend, Spec: panelTextSpec("fence1")},
		{SourceID: "later-fence", Order: PanelOrder{6, 1, 2}, Mode: PanelAppend, Spec: panelTextSpec("fence2")},
	}
	// Every arrival permutation drives the actual production fold, including
	// append-before-base history loads and replacements arriving last.
	var visit func(int)
	runs := 0
	visit = func(index int) {
		if index == len(ops) {
			store := NewPanelStore()
			for _, op := range ops {
				if status := store.Apply("session", op); status != PanelAccepted {
					t.Fatalf("%s: %s", op.SourceID, status)
				}
			}
			if got := panelContents(store.Snapshot("session")); !reflect.DeepEqual(got, []string{"base", "fence1", "fence2", "block"}) {
				t.Fatalf("arrival order changed panel: %+v => %v", ops, got)
			}
			runs++
			return
		}
		for next := index; next < len(ops); next++ {
			ops[index], ops[next] = ops[next], ops[index]
			visit(index + 1)
			ops[index], ops[next] = ops[next], ops[index]
		}
	}
	visit(0)
	if runs != 120 {
		t.Fatalf("expected all 120 histories, got %d", runs)
	}
}

func TestGenuiPanelSourceDedupAndStateIdentitySurviveAppendAndReplace(t *testing.T) {
	store := NewPanelStore()
	base := panelTestOperation("base", 1, PanelReplace, panelTextSpec("first"))
	store.Apply("s", base)
	identity := store.StateKey("s")
	append := panelTestOperation("append", 2, PanelAppend, panelTextSpec("same"))
	store.Apply("s", append)
	if store.StateKey("s") != identity {
		t.Fatal("append reset the form identity")
	}
	for replay := 0; replay < 3; replay++ {
		changed := append
		changed.Spec = panelTextSpec("must not replace a settled source")
		if status := store.Apply("s", changed); status != PanelIdempotent {
			t.Fatalf("same source accepted again: %s", status)
		}
	}
	if status := store.Apply("s", panelTestOperation("different-source", 3, PanelAppend, panelTextSpec("same"))); status != PanelAccepted {
		t.Fatal(status)
	}
	if got := panelContents(store.Snapshot("s")); !reflect.DeepEqual(got, []string{"first", "same", "same"}) {
		t.Fatalf("dedup used content rather than source: %v", got)
	}
	store.Apply("s", panelTestOperation("fresh", 4, PanelReplace, panelTextSpec("fresh")))
	if store.StateKey("s") == identity || !reflect.DeepEqual(panelContents(store.Snapshot("s")), []string{"fresh"}) {
		t.Fatal("replace kept appended content or stale state identity")
	}
	if store.Apply("s", append) != PanelIdempotent || store.Apply("s", base) != PanelIdempotent {
		t.Fatal("replace forgot consumed source identities")
	}
	store.Apply("s", panelTestOperation("same-base-again", 5, PanelReplace, base.Spec))
	if store.StateKey("s") != identity {
		t.Fatal("same replacement document lost its durable interaction identity")
	}
	copy := store.Snapshot("s")
	copy.Items[0].Fields["content"] = "mutated"
	if got := panelContents(store.Snapshot("s")); !reflect.DeepEqual(got, []string{"first"}) {
		t.Fatal("a snapshot caller mutated the stored panel")
	}
}

func TestGenuiPanelNodeBudgetHasOverflowBarrierAndEarlierReplaceCanRefold(t *testing.T) {
	store := NewPanelStore()
	large := panelTextSpec("node0")
	for i := 1; i < 199; i++ {
		large.Items = append(large.Items, panelTextSpec(fmt.Sprintf("node%d", i)).Items[0])
	}
	if store.Apply("s", panelTestOperation("large", 10, PanelReplace, large)) != PanelAccepted || CountPanelNodes(*store.Snapshot("s"), 201) != 199 {
		t.Fatal("199-node initial panel rejected")
	}
	if store.Apply("s", panelTestOperation("fit", 20, PanelAppend, panelTextSpec("fit"))) != PanelAccepted || CountPanelNodes(*store.Snapshot("s"), 201) != 200 {
		t.Fatal("200th node rejected")
	}
	overflow := panelTestOperation("overflow", 30, PanelAppend, panelTextSpec("overflow"))
	if got := store.Apply("s", overflow); got != PanelOverflow {
		t.Fatalf("201st node must overflow, got %s", got)
	}
	later := panelTestOperation("later", 40, PanelAppend, panelTextSpec("later"))
	if got := store.Apply("s", later); got != PanelBlocked || CountPanelNodes(*store.Snapshot("s"), 201) != 200 {
		t.Fatalf("overflow changed valid panel or failed to block later append: %s", got)
	}
	// Earlier history changes the sorted base; keep the rejected operation so
	// it can now fit, instead of irreversibly losing it by arrival order.
	store.Apply("s", panelTestOperation("smaller-earlier-replace", 15, PanelReplace, panelTextSpec("small")))
	if got := panelContents(store.Snapshot("s")); !reflect.DeepEqual(got, []string{"small", "fit", "overflow"}) {
		t.Fatalf("earlier replace did not refold overflow: %v", got)
	}
	if store.Apply("s", overflow) != PanelIdempotent || store.Apply("s", later) != PanelAccepted {
		t.Fatal("refold lost source dedup or left a dead overflow barrier")
	}
}

func TestGenuiPanelAppendBudgetIs200AndReplaceResetsIt(t *testing.T) {
	store := NewPanelStore()
	store.Apply("s", panelTestOperation("base", 0, PanelReplace, panelTextSpec("base")))
	for i := 1; i <= 200; i++ {
		// Empty deltas exercise the operation cap without hitting node cap.
		if got := store.Apply("s", panelTestOperation(fmt.Sprintf("a%d", i), int64(i), PanelAppend, Spec{Items: []Node{}})); got != PanelAccepted {
			t.Fatalf("append %d/%d rejected: %s", i, 200, got)
		}
	}
	if got := store.Apply("s", panelTestOperation("excess", 201, PanelAppend, Spec{Items: []Node{}})); got != PanelOverflow {
		t.Fatalf("201st append accepted: %s", got)
	}
	store.Apply("s", panelTestOperation("reset", 300, PanelReplace, panelTextSpec("new")))
	if got := store.Apply("s", panelTestOperation("after-reset", 301, PanelAppend, panelTextSpec("allowed"))); got != PanelAccepted {
		t.Fatalf("replace failed to reset append budget/barrier: %s", got)
	}
	if got := panelContents(store.Snapshot("s")); !reflect.DeepEqual(got, []string{"new", "allowed"}) {
		t.Fatalf("replace retained old panel: %v", got)
	}
}

func TestGenuiPanelComputedBudgetChecksMergedDocumentWithoutTruncation(t *testing.T) {
	store := NewPanelStore()
	base := panelTextSpec("base")
	for i := 0; i < 49; i++ {
		base.Computed = append(base.Computed, ComputedDefinition{ID: fmt.Sprintf("field%d", i), Expr: "1"})
	}
	store.Apply("s", panelTestOperation("base", 1, PanelReplace, base))
	delta := panelTextSpec("{{last}}")
	delta.Computed = []ComputedDefinition{{ID: "last", Expr: "2"}}
	if store.Apply("s", panelTestOperation("fit", 2, PanelAppend, delta)) != PanelAccepted {
		t.Fatal("50th merged computed definition rejected")
	}
	delta.Computed = []ComputedDefinition{{ID: "excess", Expr: "3"}}
	delta.Items[0].Fields["content"] = "{{excess}}"
	if store.Apply("s", panelTestOperation("overflow", 3, PanelAppend, delta)) != PanelOverflow {
		t.Fatal("51st merged computed definition was not rejected")
	}
	snapshot := store.Snapshot("s")
	if len(snapshot.Computed) != 50 || len(snapshot.Items) != 2 || snapshot.Computed[49].ID != "last" {
		t.Fatal("overflow truncated or corrupted the previously valid panel")
	}
}

func TestGenuiPanelCloseBarrierAndSessionIsolation(t *testing.T) {
	store := NewPanelStore()
	store.Apply("project1\x00session", panelTestOperation("seed", 10, PanelReplace, panelTextSpec("one")))
	store.Apply("project2\x00session", panelTestOperation("seed", 10, PanelReplace, panelTextSpec("two")))
	if err := store.SetLocal("project1\x00session", nil); err != nil {
		t.Fatal(err)
	}
	if store.Snapshot("project1\x00session") != nil || !reflect.DeepEqual(panelContents(store.Snapshot("project2\x00session")), []string{"two"}) {
		t.Fatal("clearing one project leaked into another session")
	}
	if got := store.Apply("project1\x00session", panelTestOperation("unseen-old-history", 9, PanelReplace, panelTextSpec("resurrected"))); got != PanelBlocked {
		t.Fatalf("close barrier allowed old unseen history: %s", got)
	}
	if got := store.Apply("project1\x00session", panelTestOperation("new", 11, PanelAppend, panelTextSpec("new"))); got != PanelAccepted {
		t.Fatal(got)
	}
	if got := panelContents(store.Snapshot("project1\x00session")); !reflect.DeepEqual(got, []string{"new"}) {
		t.Fatalf("new append resurrected cleared base: %v", got)
	}
}

func TestGenuiPanelCheckpointRestoresPendingAppendAndCloseRemainsFinal(t *testing.T) {
	store := NewPanelStore()
	delta := panelTestSpec(t, `{"panel":true,"append":true,"computed":[{"id":"answer","expr":"base+1"}],"items":[{"type":"text","content":"{{answer}}"}]}`)
	append := panelTestOperation("append", 2, PanelAppend, delta)
	if got := store.Apply("s", append); got != PanelInvalid || store.OperationError("s", "append") == "" {
		t.Fatalf("unresolved append was not retained with a diagnostic: %s", got)
	}
	store.Apply("s", panelTestOperation("extra", 3, PanelAppend, panelTextSpec("extra")))
	data, err := store.Checkpoint("s")
	if err != nil {
		t.Fatal(err)
	}
	reopened := NewPanelStore()
	if err := reopened.Restore("s", data); err != nil {
		t.Fatal(err)
	}
	if reopened.OperationError("s", "append") == "" || !reflect.DeepEqual(panelContents(reopened.Snapshot("s")), []string{"extra"}) {
		t.Fatal("reopening dropped pending diagnostic or valid later append")
	}
	base := panelTestSpec(t, `{"computed":[{"id":"base","expr":"amount*2"}],"items":[{"type":"input","id":"amount","inputType":"number","value":"3"}]}`)
	if reopened.Apply("s", panelTestOperation("base", 1, PanelReplace, base)) != PanelAccepted || reopened.OperationError("s", "append") != "" {
		t.Fatal("late earlier replace did not resolve the pending append")
	}
	if snapshot := reopened.Snapshot("s"); snapshot == nil || len(snapshot.Computed) != 2 || len(snapshot.Items) != 3 || snapshot.Items[2].String("content") != "extra" {
		t.Fatalf("pending append did not merge after its base: %+v", snapshot)
	}
	if reopened.Apply("s", append) != PanelIdempotent {
		t.Fatal("reopened pending append applied twice")
	}
	if err := reopened.SetLocal("s", nil); err != nil {
		t.Fatal(err)
	}
	cleared, _ := reopened.Checkpoint("s")
	final := NewPanelStore()
	if err := final.Restore("s", cleared); err != nil {
		t.Fatal(err)
	}
	if final.Apply("s", append) != PanelBlocked || final.Snapshot("s") != nil {
		t.Fatal("persisted explicit close was resurrected by history replay")
	}
}

func TestGenuiPanelCheckpointUsesSnapshotAsNewAppendBaseAndRejectsBadHistoryBarrier(t *testing.T) {
	store := NewPanelStore()
	store.Apply("s", panelTestOperation("base", 10, PanelReplace, panelTextSpec("base")))
	store.Apply("s", panelTestOperation("append", 20, PanelAppend, panelTextSpec("append")))
	data, _ := store.Checkpoint("s")
	reopened := NewPanelStore()
	if err := reopened.Restore("s", data); err != nil {
		t.Fatal(err)
	}
	if reopened.StateKey("s") != store.StateKey("s") || reopened.Apply("s", panelTestOperation("old-unseen", 15, PanelReplace, panelTextSpec("old"))) != PanelBlocked {
		t.Fatal("snapshot hydration lost identity or its replay barrier")
	}
	reopened.Apply("s", panelTestOperation("new", 21, PanelAppend, panelTextSpec("new")))
	if got := panelContents(reopened.Snapshot("s")); !reflect.DeepEqual(got, []string{"base", "append", "new"}) {
		t.Fatalf("append discarded restored snapshot base: %v", got)
	}
	invalid := strings.Replace(string(data), `"type":"text"`, `"type":"unknown"`, 1)
	bad := NewPanelStore()
	if bad.Restore("s", []byte(invalid)) == nil || bad.Apply("s", panelTestOperation("repair-by-history", 1, PanelReplace, panelTextSpec("rebuilt"))) != PanelAccepted {
		t.Fatal("invalid saved snapshot left a barrier that prevents history repair")
	}
}

func TestGenuiPanelNodeCountChargesRenderedChildrenButNotDataRecords(t *testing.T) {
	spec := panelTestSpec(t, `{"items":[{"type":"tabs","tabs":[{"label":"A","items":[{"type":"card","items":[{"type":"text","content":"a"}]}]}]},{"type":"accordion","items":[{"title":"B","items":[{"type":"text","content":"b"}]}]},{"type":"list","items":["record",{"title":"record"},{"type":"text","content":"node"}]},{"type":"file-tree","items":[{"type":"file","name":"a"},{"type":"folder","name":"b","children":[{"type":"file","name":"c"}]}]}]}`)
	if got := CountPanelNodes(spec, 201); got != 8 {
		t.Fatalf("rendered-node budget counted data records or skipped descendants: %d", got)
	}
	if got := CountPanelNodes(spec, 4); got != 4 {
		t.Fatalf("node count ignored traversal cap: %d", got)
	}
}
