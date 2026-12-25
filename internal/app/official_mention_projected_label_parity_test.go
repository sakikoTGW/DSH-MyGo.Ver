package app

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Alpha2 session-reference/src/index.ts:279-291 labels every candidate from
// projections. ui-reference/src/client/index.ts:125-145 uses parentage only for
// grouping. A loaded parent catalog carries the same local child's creation
// label (subagent/src/catalog.ts:149-162); no new discovery read is required.
func TestComposerMentionProjectedLabelOtherParentSearchAndPick(t *testing.T) {
	const childID = "foreign-4fded9-opaque"
	const childLabel = "Schema review"
	for _, tc := range []struct {
		name, query string
		pointer     bool
	}{
		{name: "label-keyboard", query: "Schema"},
		{name: "label-fuzzy", query: "sr"},
		{name: "title-pointer", query: "parser", pointer: true},
		{name: "opaque-id", query: "4fded9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, view := mentionProjectedLabelFixture50(t, []dsh.Session{
				{ID: "other-parent", Title: "Earlier parent"},
				{ID: childID, Title: "Build parser", Origin: subagentOrigin},
			}, map[string][]sessionSubagent{
				"other-parent": {{ID: childID, Label: childLabel, Mode: "continuable"}},
			}, tc.query)
			mentionProjectedLabelSave50(t, view, "menu")
			items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: tc.query}, true)
			if len(items) != 1 || items[0].sessionID != childID || items[0].name != childLabel || items[0].section != sectionSessions || !view.HasText(childLabel) {
				t.Fatalf("@%s must find another parent's loaded child label while retaining its Sessions section: rows=%+v visible=%v", tc.query, items, view.Texts())
			}
			if view.HasText("Subagents") {
				t.Fatal("another parent's child acquired the current Session's Subagents heading")
			}
			if tc.pointer {
				if err := view.Click(childLabel); err != nil {
					t.Fatal(err)
				}
			} else {
				view.Key(0, ui.KeyEnter)
			}
			view.Frame()
			mentionProjectedLabelSave50(t, view, "selected")
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: childID, Title: childLabel})
		})
	}
}

func TestComposerMentionProjectedLabelGroupsDirectChildrenAndKeepsFallbacks(t *testing.T) {
	a, view := mentionProjectedLabelFixture50(t, []dsh.Session{
		{ID: "other-parent", Title: "Earlier parent"},
		{ID: "foreign-child", Title: "Foreign title", Origin: subagentOrigin},
		{ID: "plain", Title: "Ordinary session"},
		{ID: "direct-child", Title: "Direct title", Origin: subagentOrigin},
		{ID: "foreign-titled", Title: "Fallback title", Origin: subagentOrigin},
		{ID: "foreign-unnamed", Origin: subagentOrigin},
	}, map[string][]sessionSubagent{
		"projected-current": {{ID: "direct-child", Label: "Direct review", Mode: "continuable"}},
		"other-parent": {
			{ID: "foreign-child", Mode: "one-shot"},
			{ID: "foreign-titled", Mode: "one-shot"},
			{ID: "foreign-unnamed", Mode: "one-shot"},
			{ID: "catalog-only", Label: "Catalog ghost", Mode: "continuable"},
		},
	}, "")
	mentionProjectedLabelSave50(t, view, "groups")
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@'}, true)
	want := []string{"Direct review", "Earlier parent", "Foreign title", "Ordinary session", "Fallback title", "foreign-unnamed"}
	if !equalStrings(triggerItemNames(items), want) {
		t.Fatalf("loaded labels must not change candidate membership or title/id fallback: got=%v want=%v", triggerItemNames(items), want)
	}
	for _, row := range items {
		wantSection := sectionSessions
		if row.sessionID == "direct-child" {
			wantSection = sectionSubagents
		}
		if row.section != wantSection {
			t.Fatalf("label lookup changed direct-parent grouping: %+v", row)
		}
	}
	direct, directOK := view.Find("Direct review")
	foreign, foreignOK := view.Find("Foreign title")
	subagents, subagentsOK := view.Find("Subagents")
	sessions, sessionsOK := view.Find("Sessions")
	if !directOK || !foreignOK || !subagentsOK || !sessionsOK || !(subagents.Y < direct.Y && direct.Y < sessions.Y && sessions.Y < foreign.Y) {
		t.Fatalf("rendered headings must keep only the direct child ahead of ordinary Sessions: visible=%v", view.Texts())
	}
	if view.HasText("Catalog ghost") {
		t.Fatal("a catalog-only identity became a Session candidate")
	}
	if err := view.Click("Foreign title"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	mentionProjectedLabelSave50(t, view, "foreign-selected")
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: "foreign-child", Title: "Foreign title"})
}

func TestComposerMentionProjectedLabelRemovesUnavailableCatalog(t *testing.T) {
	a, view := mentionProjectedLabelFixture50(t, []dsh.Session{
		{ID: "other-parent", Title: "Earlier parent"},
		{ID: "foreign-child", Title: "Build parser", Origin: subagentOrigin},
	}, map[string][]sessionSubagent{
		"other-parent": {{ID: "foreign-child", Label: "Schema review", Mode: "continuable"}},
	}, "Schema")
	mentionProjectedLabelSave50(t, view, "before-baseline")
	if !view.HasText("Schema review") {
		t.Errorf("a served foreign parent catalog must answer the initial label query: %v", view.Texts())
	}
	// The same complete baseline path used by the real SDK removes unavailable
	// catalog keys. A delayed older projection must not resurrect the label.
	a.applyEvent(dsh.Event{Type: "projection-baseline", SessionID: "other-parent", Raw: []byte(`{"type":"projection-baseline","projections":{"asOfSeq":11,"values":{}}}`)})
	subagentPanelProjectionEvent(a, "other-parent", 10, []sessionSubagent{{ID: "foreign-child", Label: "Schema review", Mode: "continuable"}})
	view.Frame()
	mentionProjectedLabelSave50(t, view, "after-baseline")
	if items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "Schema"}, true); len(items) != 0 || view.HasText("Schema review") {
		t.Fatalf("an unavailable catalog kept a stale label: rows=%+v visible=%v", items, view.Texts())
	}
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("@parser")
	view.Frame()
	mentionProjectedLabelSave50(t, view, "title-fallback")
	if !view.HasText("Build parser") {
		t.Fatalf("removing a catalog lost the Session's still-available title: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: "foreign-child", Title: "Build parser"})
}

func TestComposerMentionProjectedLabelRanksAndCapsBeforeGrouping(t *testing.T) {
	for _, query := range []string{"CapNeedle", "Source"} {
		t.Run(query, func(t *testing.T) {
			sessions := []dsh.Session{{ID: "other-parent", Title: "Earlier parent"}}
			entries := make([]sessionSubagent, 51)
			for i := range entries {
				id := fmt.Sprintf("foreign-cap-%02d", i+1)
				sessions = append(sessions, dsh.Session{ID: id, Title: fmt.Sprintf("Source %02d", i+1), Origin: subagentOrigin})
				entries[i] = sessionSubagent{ID: id, Label: fmt.Sprintf("Review CapNeedle %02d", i+1), Mode: "continuable"}
			}
			entries[50].Label = "CapNeedle leader"
			sessions = append(sessions, dsh.Session{ID: "low-direct", Title: "Unrelated title", Origin: subagentOrigin})
			a, view := mentionProjectedLabelFixture50(t, sessions, map[string][]sessionSubagent{
				"other-parent":      entries,
				"projected-current": {{ID: "low-direct", Label: "Review CapNeedle low", Mode: "continuable"}},
			}, query)
			mentionProjectedLabelSave50(t, view, "ranked-menu")
			items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: query}, true)
			first, last := 0, 49
			if query == "CapNeedle" {
				first, last = 50, 48
			}
			if len(items) != 50 || items[0].sessionID != entries[first].ID || items[49].sessionID != entries[last].ID {
				t.Fatalf("foreign title and label matches must rank before the 50-row cap: rows=%+v", items)
			}
			for _, item := range items {
				if item.section != sectionSessions || item.sessionID == "low-direct" {
					t.Fatalf("grouping promoted an excluded direct child or reclassified a foreign child: %+v", item)
				}
			}
			view.Key(0, ui.KeyUp)
			view.Frame()
			mentionProjectedLabelSave50(t, view, "last-retained")
			if !view.HasText(entries[last].Label) || view.HasText("Subagents") {
				t.Fatalf("keyboard wrap must render the last retained foreign label in Sessions: %v", view.Texts())
			}
			view.Key(0, ui.KeyEnter)
			view.Frame()
			mentionProjectedLabelSave50(t, view, "last-selected")
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: entries[last].ID, Title: entries[last].Label})
		})
	}
}

// A disposed external run leaves its catalog identity available to a later
// named local Session (session-controller/src/agent.ts:348-351). Its external
// label must not become that independently created Session's display or alias.
func TestComposerMentionProjectedLabelKeepsExternalCatalogIdentitySeparate(t *testing.T) {
	const sessionID = "reused-external-id"
	a, view := mentionProjectedLabelFixture50(t, []dsh.Session{
		{ID: "external-parent", Title: "Earlier parent"},
		{ID: sessionID, Title: "Local draft"},
	}, map[string][]sessionSubagent{
		"external-parent": {{ID: sessionID, Label: "ExternalOnly audit", Mode: "external"}},
	}, "ExternalOnly")
	mentionProjectedLabelSave50(t, view, "external-label-query")
	if items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "ExternalOnly"}, true); len(items) != 0 || view.HasText("ExternalOnly audit") {
		t.Fatalf("an external execution's label matched the unrelated local Session: rows=%+v visible=%v", items, view.Texts())
	}
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("@draft")
	view.Frame()
	mentionProjectedLabelSave50(t, view, "local-title-query")
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "draft"}, true)
	if len(items) != 1 || items[0].sessionID != sessionID || items[0].name != "Local draft" || items[0].section != sectionSessions || !view.HasText("Local draft") || view.HasText("Subagents") {
		t.Fatalf("the local Session must retain its own title and Sessions section: rows=%+v visible=%v", items, view.Texts())
	}
	if err := view.Click("Local draft"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	mentionProjectedLabelSave50(t, view, "local-selected")
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: sessionID, Title: "Local draft"})
}

func mentionProjectedLabelFixture50(t *testing.T, sessions []dsh.Session, catalogs map[string][]sessionSubagent, query string) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "projected-current", focusInput: true}
	a.sessions = append([]dsh.Session{{ID: a.sessionID, Title: "Current session"}}, sessions...)
	a.project.Path = t.TempDir()
	a.settings.locale = "en-US"
	for parent, entries := range catalogs {
		// This existing helper delivers the SDK's actual projection frame
		// through applyEvent -> cacheSessionMetadata -> sessionMeta.apply.
		subagentPanelProjectionEvent(a, parent, 10, entries)
	}
	view := newComposerTester(a, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	view.Type("@" + query)
	view.Frame()
	return a, view
}

func mentionProjectedLabelSave50(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_MENTION_PROJECTED_LABEL_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "mention-projected-label")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("real composer ui.Tester frame: %s", path)
}
