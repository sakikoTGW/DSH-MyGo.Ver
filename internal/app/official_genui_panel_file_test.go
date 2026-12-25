package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGenuiPanelReadonlyWithoutClientOpensNativeFileAndDoesNotSendRemoteButton(t *testing.T) {
	a := rightbarFixture(t)
	a.readOnlySession = true
	a.draft = "Preserve read-only composer draft"
	path := filepath.Join(a.project.Path, "readonly-panel.txt")
	if err := os.WriteFile(path, []byte("Native panel local file body\nSecond line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	message := genuiPanelMessage("10", `{"panel":true,"title":"Read-only panel navigation","items":[{"type":"text","content":"[Panel local file](./readonly-panel.txt)"},{"type":"button","label":"Blocked remote action","action":"must-not-send"}]}`)
	a.transcript.set([]transcriptMessage{message})
	view := genuiPanelNativeView(a, func() []transcriptMessage { return nil })
	if err := view.Click("展开 GenUI 面板"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Blocked remote action"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if len(a.transcript.rows) != 1 || a.draft != "Preserve read-only composer draft" || a.notice != "" {
		t.Fatalf("read-only native panel button attempted remote dispatch: rows=%d draft=%q notice=%q", len(a.transcript.rows), a.draft, a.notice)
	}
	// A rich paragraph and its only inline link share the same text. Target
	// the actual native link rather than the paragraph's full-width center.
	link, ok := view.AccessByRole(ui.RoleLink, "Panel local file")
	if !ok || link.Bounds.W <= 0 || link.Bounds.H <= 0 {
		t.Fatalf("read-only panel has no actionable native file link: %+v", view.AccessAll())
	}
	view.ClickAt(link.Bounds.X+link.Bounds.W/2, link.Bounds.Y+link.Bounds.H/2)
	view.Frame()
	opened := a.rightbarCurrentTab()
	if opened == nil || opened.kind != "text" || opened.resource != path || !view.HasText("Native panel local file body") {
		t.Fatalf("read-only panel local link without a DSH client failed to open the real native document: tab=%+v texts=%q", opened, view.Texts())
	}
	if a.draft != "Preserve read-only composer draft" || len(a.transcript.rows) != 1 {
		t.Fatal("local file navigation changed the conversation or composer")
	}
}
