package app

import (
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// ui-reference/index.ts:127 groups local subagent-origin children only. An
// external catalog entry can outlive its run and share a later local Session id.
func TestComposerMentionCurrentParentExternalCatalogKeepsLocalIdentity(t *testing.T) {
	const sessionID = "reused-current-external-id"
	a, view := mentionProjectedLabelFixture50(t, []dsh.Session{
		{ID: sessionID, Title: "Local draft"},
	}, map[string][]sessionSubagent{
		"projected-current": {{ID: sessionID, Label: "ExternalOnly audit", Mode: "external"}},
	}, "ExternalOnly")
	triggerDismissImage51(t, view, "external-label-query")
	if rows := a.sessionCandidates("ExternalOnly"); len(rows) != 0 || view.HasText("ExternalOnly audit") {
		t.Errorf("an old external entry relabelled or matched an independent local Session: rows=%+v visible=%v", rows, view.Texts())
	}
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("@draft")
	view.Frame()
	triggerDismissImage51(t, view, "local-title-query")
	rows := a.sessionCandidates("draft")
	if len(rows) != 1 || rows[0].sessionID != sessionID || rows[0].name != "Local draft" || rows[0].section != sectionSessions || !view.HasText("Local draft") || view.HasText("Subagents") {
		t.Fatalf("external catalog identity must not rename or group a local Session: rows=%+v visible=%v", rows, view.Texts())
	}
	if err := view.Click("Local draft"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	triggerDismissImage51(t, view, "local-selected")
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: sessionID, Title: "Local draft"})
}

func TestComposerMentionCurrentParentLocalCatalogControls(t *testing.T) {
	for _, mode := range []string{"one-shot", "continuable", ""} {
		name := mode
		if name == "" {
			name = "legacy-mode"
		}
		t.Run(name, func(t *testing.T) {
			const childID = "actual-local-child"
			a, view := mentionProjectedLabelFixture50(t, []dsh.Session{
				{ID: childID, Title: "Original title", Origin: subagentOrigin},
			}, map[string][]sessionSubagent{
				"projected-current": {{ID: childID, Label: "Local child", Mode: mode}},
			}, "Local")
			triggerDismissImage51(t, view, "local-child-menu")
			rows := a.sessionCandidates("Local")
			if len(rows) != 1 || rows[0].name != "Local child" || rows[0].section != sectionSubagents || !view.HasText("Subagents") {
				t.Fatalf("a real local child lost its creation label or Subagents group: rows=%+v visible=%v", rows, view.Texts())
			}
			view.Key(0, ui.KeyEnter)
			view.Frame()
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: childID, Title: "Local child"})
		})
	}
}
