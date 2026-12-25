package genui

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestGenuiPanelNavigationCheckpointRestoresNativeTabsAndAccordion(t *testing.T) {
	spec := panelTestSpec(t, `{"items":[{"type":"tabs","id":"pages","tabs":[{"label":"First page","items":[{"type":"text","content":"First panel"}]},{"label":"Second page","items":[{"type":"text","content":"Second panel"}]}]},{"type":"accordion","id":"details","items":[{"title":"First section","items":[{"type":"text","content":"First detail"}]},{"title":"Second section","items":[{"type":"text","content":"Second detail"}]}]}]}`)
	state := NewState()
	view := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: state}) }, 500, 600)
	if err := view.Click("Second page"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Second section"); err != nil {
		t.Fatal(err)
	}
	view.Advance(300 * time.Millisecond)
	if !view.HasText("Second panel") || !view.HasText("Second detail") || view.HasText("First panel") || view.HasText("First detail") {
		t.Fatalf("native navigation fixture did not change actual content: %q", view.Texts())
	}
	data, err := json.Marshal(CapturePanelInteractionState(spec, state))
	if err != nil {
		t.Fatal(err)
	}
	var saved PanelInteractionState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	restored := RestorePanelInteractionState(saved)
	reopened := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: restored}) }, 500, 600)
	reopened.Frame()
	if !reopened.HasText("Second panel") || !reopened.HasText("Second detail") || reopened.HasText("First panel") || reopened.HasText("First detail") {
		t.Fatalf("native navigation returned to the wrong selection after JSON checkpoint: %q checkpoint=%s", reopened.Texts(), data)
	}
	if err := reopened.Click("First page"); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Click("Second section"); err != nil {
		t.Fatal(err)
	}
	reopened.Advance(300 * time.Millisecond)
	if !reopened.HasText("First panel") || reopened.HasText("Second detail") {
		t.Fatalf("restored native controls stopped responding: %q", reopened.Texts())
	}
}
