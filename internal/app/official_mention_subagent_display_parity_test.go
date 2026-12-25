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

// Alpha2 session-reference/src/index.ts:99-103 searches both projected title and
// display title; :284-291 prefers the subagent label even when a title exists.
// ui-reference/src/client/index.ts:125-145 groups those already-matched rows.
func TestComposerMentionSubagentDisplayMatchesLabelAndTitle(t *testing.T) {
	const childID = "child-4fded9-opaque"
	const childLabel = "Schema review"
	for _, tc := range []struct {
		name, query string
		pointer     bool
	}{
		{name: "empty-menu"},
		{name: "label-keyboard", query: "Schema"},
		{name: "label-pointer", query: "schema", pointer: true},
		{name: "label-fuzzy", query: "sr"},
		{name: "title-alias", query: "parser"},
		{name: "opaque-id", query: "4fded9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, view := mentionSubagentDisplayFixture(t, []dsh.Session{
				{ID: childID, Title: "Build parser", Origin: subagentOrigin},
			}, []sessionSubagent{{ID: childID, Label: childLabel}}, tc.query)
			mentionSubagentDisplayScreenshot(t, view, tc.name+"-menu")
			items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: tc.query}, true)
			if len(items) != 1 || items[0].sessionID != childID {
				t.Fatalf("typed @%s must find its direct child by title or label; got %+v; visible=%v", tc.query, items, view.Texts())
			}
			if items[0].name != childLabel || items[0].section != sectionSubagents || !view.HasText(childLabel) {
				t.Errorf("title-backed direct child must display its label in Subagents: row=%+v visible=%v", items[0], view.Texts())
			}
			if tc.pointer {
				if err := view.Click(childLabel); err != nil {
					t.Fatalf("direct child label is not pointer-selectable: %v", err)
				}
			} else {
				view.Key(0, ui.KeyEnter)
			}
			view.Frame()
			mentionSubagentDisplayScreenshot(t, view, tc.name+"-selected")
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: childID, Title: childLabel})
		})
	}
}

// Candidate matching and relevance run before the source's cap; grouping must
// not promote an otherwise excluded child into the bounded list (index.ts:234-237).
func TestComposerMentionSubagentDisplayRetainsCapAndRank(t *testing.T) {
	for _, query := range []string{"CapNeedle", "Source"} {
		t.Run(query, func(t *testing.T) {
			sessions := make([]dsh.Session, 51)
			children := make([]sessionSubagent, 51)
			for i := range sessions {
				id := fmt.Sprintf("display-child-%02d", i+1)
				sessions[i] = dsh.Session{ID: id, Title: fmt.Sprintf("Source %02d", i+1), Origin: subagentOrigin}
				children[i] = sessionSubagent{ID: id, Label: fmt.Sprintf("Review CapNeedle %02d", i+1)}
			}
			children[50].Label = "CapNeedle leader"
			a, view := mentionSubagentDisplayFixture(t, sessions, children, query)
			mentionSubagentDisplayScreenshot(t, view, query+"-cap-menu")
			items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: query}, true)
			if len(items) != 50 {
				t.Fatalf("51 title/label matches must supply exactly 50 Session rows, got %d: %+v", len(items), items)
			}
			first, last := 0, 49
			if query == "CapNeedle" {
				// The last source row has a prefix label match; it precedes the
				// earlier substring matches and leaves source row 50 outside the cap.
				first, last = 50, 48
			}
			if items[0].sessionID != sessions[first].ID || items[49].sessionID != sessions[last].ID {
				t.Fatalf("title and label ranking must precede the 50-row cap: first=%+v last=%+v", items[0], items[49])
			}
			for i, item := range items {
				if item.section != sectionSubagents {
					t.Fatalf("ranked direct child %d left Subagents: %+v", i, item)
				}
			}
			view.Key(0, ui.KeyUp)
			view.Frame()
			mentionSubagentDisplayScreenshot(t, view, query+"-cap-last")
			if !view.HasText(children[last].Label) {
				t.Errorf("last retained child label must be rendered after keyboard wrap; visible=%v", view.Texts())
			}
			view.Key(0, ui.KeyEnter)
			view.Frame()
			mentionSubagentDisplayScreenshot(t, view, query+"-cap-selected")
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: sessions[last].ID, Title: children[last].Label})
		})
	}
}

func TestComposerMentionSubagentDisplayGroupsOnlyAfterCap(t *testing.T) {
	sessions := make([]dsh.Session, 0, 51)
	for i := 1; i <= 50; i++ {
		sessions = append(sessions, dsh.Session{ID: fmt.Sprintf("ordinary-%02d", i), Title: fmt.Sprintf("CapNeedle regular %02d", i)})
	}
	sessions = append(sessions, dsh.Session{ID: "lower-ranked-child", Title: "Unrelated title", Origin: subagentOrigin})
	a, view := mentionSubagentDisplayFixture(t, sessions, []sessionSubagent{{ID: "lower-ranked-child", Label: "Review CapNeedle low priority"}}, "CapNeedle")
	mentionSubagentDisplayScreenshot(t, view, "group-after-cap-menu")
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "CapNeedle"}, true)
	if len(items) != 50 {
		t.Fatalf("grouping must retain the 50 selected source rows, got %d", len(items))
	}
	for i, item := range items {
		if item.sessionID != sessions[i].ID || item.section != sectionSessions {
			t.Fatalf("Subagents grouping promoted a low-ranked child across the cap at row %d: %+v", i, item)
		}
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: sessions[0].ID, Title: sessions[0].Title})
}

func TestComposerMentionSubagentDisplayKeepsUnlabelledAndForeignRows(t *testing.T) {
	a, view := mentionSubagentDisplayFixture(t, []dsh.Session{
		{ID: "address-title", Title: "Address title", Origin: subagentOrigin},
		{ID: "address-opaque", Origin: subagentOrigin},
		{ID: "foreign-child", Title: "Foreign title", Origin: subagentOrigin},
	}, []sessionSubagent{{ID: "unlisted-direct-child", Label: "Current parent label"}}, "")
	a.team.parents = map[string]string{"address-title": a.sessionID, "address-opaque": a.sessionID, "foreign-child": "other-parent"}
	a.sessionMetas = map[string]*sessionMeta{"other-parent": {Subagents: []sessionSubagent{{ID: "foreign-child", Label: "Foreign catalog label"}}}}
	view.Frame()
	mentionSubagentDisplayScreenshot(t, view, "unlabelled-and-foreign-menu")
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@'}, true)
	if len(items) != 3 || items[0].name != "Address title" || items[1].name != "address-opaque" || items[2].sessionID != "foreign-child" {
		t.Fatalf("address-only children keep title/id, and the non-direct row keeps its own identity: %+v", items)
	}
	if items[0].section != sectionSubagents || items[1].section != sectionSubagents || items[2].section != sectionSessions || items[2].name == "Current parent label" {
		t.Fatalf("direct-child grouping or current-parent label isolation changed: rows=%+v visible=%v", items, view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: "address-title", Title: "Address title"})
}

func mentionSubagentDisplayFixture(t *testing.T, sessions []dsh.Session, children []sessionSubagent, query string) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "display-parent", sessions: sessions, focusInput: true}
	a.project.Path = t.TempDir()
	a.settings.locale = "en-US"
	a.sessionMeta.Subagents = children
	view := newComposerTester(a, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	view.Type("@" + query)
	view.Frame()
	return a, view
}

func mentionSubagentDisplayScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_MENTION_SUBAGENT_DISPLAY_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "mention-subagent-display")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, strings.ReplaceAll(name, "/", "-")+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("real composer ui.Tester frame: %s", path)
}
