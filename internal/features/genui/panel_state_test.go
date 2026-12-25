package genui

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGenuiPanelInteractionCheckpointRetainsEditsAndDropsSecretsHiddenAndRemovedFields(t *testing.T) {
	spec := panelTestSpec(t, `{"items":[{"type":"input","id":"name","label":"Name"},{"type":"input","id":"secret","label":"Secret","inputType":"password"},{"type":"input","id":"hidden","label":"Hidden","when":{"field":"name","op":"eq","value":"visible"}},{"type":"input","id":"removed","label":"Removed"}]}`)
	state := NewState()
	view := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: state}) }, 500, 400)
	if err := view.Click("Name"); err != nil {
		t.Fatal(err)
	}
	view.Type("visible")
	if err := view.Click("Hidden"); err != nil {
		t.Fatal(err)
	}
	view.Type("old hidden value")
	if err := view.Click("Removed"); err != nil {
		t.Fatal(err)
	}
	view.Type("old removed value")
	if err := view.Click("Name"); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Ctrl, ui.KeyA)
	view.Type("Ada")
	if err := view.Click("Secret"); err != nil {
		t.Fatal(err)
	}
	view.Type("never persist this password")
	// A document replacement removes the last field. Hidden and removed
	// values must be absent from both persistence and future submission.
	spec.Items = spec.Items[:3]
	view.Frame()
	saved := CapturePanelInteractionState(spec, state)
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved.Values["name"]) != `"Ada"` || len(saved.Values) != 1 {
		t.Fatalf("wrong checkpoint membership: %s", data)
	}
	restored := RestorePanelInteractionState(saved)
	reopened := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: restored}) }, 500, 400)
	if err := reopened.Click("Name"); err != nil {
		t.Fatal(err)
	}
	reopened.Key(ui.Ctrl, ui.KeyA)
	reopened.Key(ui.Ctrl, ui.KeyC)
	if reopened.Clipboard() != "Ada" {
		t.Fatal("native reopened control did not receive its persisted draft")
	}
	if err := reopened.Click("Secret"); err != nil {
		t.Fatal(err)
	}
	reopened.Key(ui.Ctrl, ui.KeyA)
	reopened.Key(ui.Ctrl, ui.KeyC)
	if reopened.Clipboard() == "never persist this password" {
		t.Fatal("password crossed the persisted panel boundary")
	}
}
