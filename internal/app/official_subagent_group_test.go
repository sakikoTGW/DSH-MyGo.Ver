package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// groupRowNames names the rows one `@` section holds, in menu order.
func groupRowNames(items []triggerItem, section triggerSection) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		if item.section == section {
			names = append(names, item.name)
		}
	}
	return names
}

// The `@` Session source splits the current Session's direct children into the
// Subagents section ahead of every other row. The official source maps its
// candidates to `child ? section.subagents : section.sessions` and returns
// child rows first (ui-reference/src/client/index.ts:125-145); the parent edge
// here comes from the address map, because dsh.Session carries no parentId
// (internal/dsh/dsh.go:77-94).
func TestTriggerSubagentSectionLeadsWithCurrentChildren(t *testing.T) {
	a := &desktop{sessionID: "p1"}
	a.sessions = []dsh.Session{
		{ID: "plain", Title: "旧会话"},
		{ID: "nephew", Title: "别人会话的子任务", Origin: subagentOrigin},
		{ID: "child-b", Title: "子任务 B", Origin: subagentOrigin},
		{ID: "child-a", Origin: subagentOrigin},
	}
	// Two direct children of the Session on screen, and one child of another
	// Session: only the first two belong to the Subagents section.
	a.team.parents = map[string]string{"child-a": "p1", "child-b": "p1", "nephew": "p2"}
	items := a.sessionCandidates("")
	if got, want := triggerItemNames(items), []string{"子任务 B", "child-a", "旧会话", "别人会话的子任务"}; !equalStrings(got, want) {
		t.Fatalf("session rows = %v; want the children hoisted ahead of the ranked list", got)
	}
	if got, want := groupRowNames(items, sectionSubagents), []string{"子任务 B", "child-a"}; !equalStrings(got, want) {
		t.Fatalf("Subagents rows = %v; want the current Session's direct children", got)
	}
	if got, want := groupRowNames(items, sectionSessions), []string{"旧会话", "别人会话的子任务"}; !equalStrings(got, want) {
		t.Fatalf("Sessions rows = %v; want the ordinary rows, another Session's child included", got)
	}
	if items[0].icon != "queue-outline-regular" {
		t.Fatalf("child row icon = %q; want the official session glyph", items[0].icon)
	}
	if items[0].mention != "@子任务 B " || items[1].mention != "@child-a " {
		t.Fatalf("child mentions = %q, %q; want the plain title mention", items[0].mention, items[1].mention)
	}
}

// A child the list left untitled is labelled by the label its parent's subtree
// catalog carries, which is the official `displayTitle ?? label` fallback
// (ui-reference/src/client/index.ts:130-132). The catalog also discovers the
// child when no navigation ever recorded the address (sessionMeta.Subagents,
// session_meta.go:767-768).
func TestTriggerSubagentSectionNamesCatalogChildren(t *testing.T) {
	a := &desktop{sessionID: "p1"}
	a.sessions = []dsh.Session{
		{ID: "c1", Origin: subagentOrigin},
		{ID: "plain", Title: "普通会话"},
	}
	a.sessionMetas = map[string]*sessionMeta{"p1": {
		Subagents: []sessionSubagent{{ID: "c1", Label: "子任务 A"}},
	}}
	items := a.sessionCandidates("")
	if got, want := triggerItemNames(items), []string{"子任务 A", "普通会话"}; !equalStrings(got, want) {
		t.Fatalf("session rows = %v; want the catalog-named child first", got)
	}
	if items[0].section != sectionSubagents || items[0].mention != "@子任务 A " {
		t.Fatalf("catalog child row = %+v; want the Subagents section and its catalog label", items[0])
	}
	if items[1].section != sectionSessions {
		t.Fatalf("ordinary row section = %v; want Sessions", items[1].section)
	}
}

// With no known child the menu draws no Subagents section at all: every row
// stays in Sessions, and only a heading the rows ask for is rendered
// (MenuView.tsx:158-160). The heading copy still exists in the official
// dictionary (ui-reference/src/client/locales.ts:19,50), so the missing section
// is a grouping fact rather than a missing title.
func TestTriggerSubagentSectionAbsentWithoutChildren(t *testing.T) {
	a := &desktop{sessionID: "p1"}
	a.sessions = []dsh.Session{{ID: "s1", Title: "会话一"}, {ID: "s2", Title: "会话二"}}
	items := a.sessionCandidates("")
	if len(items) != 2 {
		t.Fatalf("session rows = %d; want both ordinary Sessions", len(items))
	}
	for _, item := range items {
		if item.section != sectionSessions {
			t.Fatalf("row %q section = %v; want Sessions with no parent edge", item.name, item.section)
		}
	}
	for _, row := range composerMenuDisplayRows(items) {
		if row.header && row.section == sectionSubagents {
			t.Fatalf("the menu drew a Subagents heading with no child: %+v", composerMenuDisplayRows(items))
		}
	}
	var subagents, sessions string
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		subagents = composerMenuSectionTitle(c, sectionSubagents)
		sessions = composerMenuSectionTitle(c, sectionSessions)
	}, 300, 100)
	view.Frame()
	if subagents != "子智能体" || sessions != "对话" {
		t.Fatalf("section titles = %q, %q; want the ui-reference dictionary", subagents, sessions)
	}
}

// The Session on screen never cites itself (session-reference/src/index.ts:227
// excludes `record.header.id === agent.id`). A child Session's own menu lists
// its parent and siblings as ordinary Sessions: they are not its children, so
// no Subagents section appears.
func TestTriggerSubagentSectionExcludesCurrentSession(t *testing.T) {
	a := &desktop{sessionID: "c1"}
	a.sessions = []dsh.Session{
		{ID: "p1", Title: "主任务"},
		{ID: "c1", Title: "子任务 A", Origin: subagentOrigin},
		{ID: "c2", Title: "子任务 B", Origin: subagentOrigin},
	}
	a.team.parents = map[string]string{"c1": "p1", "c2": "p1"}
	if children := a.subagentChildren(); len(children) != 0 {
		t.Fatalf("children of a child Session = %v; want only its own direct children", children)
	}
	items := a.sessionCandidates("")
	if got, want := triggerItemNames(items), []string{"主任务", "子任务 B"}; !equalStrings(got, want) {
		t.Fatalf("session rows = %v; want the current Session excluded", got)
	}
	for _, item := range items {
		if item.section != sectionSessions {
			t.Fatalf("row %q section = %v; want Sessions for a parent and a sibling", item.name, item.section)
		}
	}
}

// The rendered `@` menu puts the Subagents heading between the official Files
// and Sessions groups, with the child row above the ordinary row, and picking
// it still inserts the plain mention.
func TestTriggerMenuRendersSubagentSection(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{sessionID: "p1"}
	a.project.Path = dir
	a.focusInput = true
	a.sessions = []dsh.Session{
		{ID: "p1", Title: "主任务"},
		{ID: "child", Title: "子任务 A", Origin: subagentOrigin},
		{ID: "plain", Title: "旧会话"},
	}
	a.team.parents = map[string]string{"child": "p1"}
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	files, filesOK := view.Find("文件")
	subagents, subagentsOK := view.Find("子智能体")
	sessionsHeading, sessionsOK := view.Find("对话")
	child, childOK := view.Find("子任务 A")
	plain, plainOK := view.Find("旧会话")
	if !filesOK || !subagentsOK || !sessionsOK || !childOK || !plainOK {
		t.Fatalf("menu rows missing (files=%v subagents=%v sessions=%v child=%v plain=%v): %v",
			filesOK, subagentsOK, sessionsOK, childOK, plainOK, view.Texts())
	}
	if !(files.Y < subagents.Y && subagents.Y < child.Y && child.Y < sessionsHeading.Y && sessionsHeading.Y < plain.Y) {
		t.Fatalf("menu order files=%v subagents=%v child=%v sessions=%v plain=%v; want the official section order",
			files.Y, subagents.Y, child.Y, sessionsHeading.Y, plain.Y)
	}
	view.Press(child.X+child.W/2, child.Y+child.H/2)
	view.Frame()
	view.Release(child.X+child.W/2, child.Y+child.H/2)
	view.Frame()
	if a.draft != "@子任务 A " {
		t.Fatalf("a child pick inserted %q; want the plain mention", a.draft)
	}
}

// The official workspace tree never shows a subagent child as a row: the tree
// filters `origin === 'subagent'` out (ui-workspace/src/client/tree.ts:235-254)
// and keeps children out of the session search index (tree.ts:561-564). The
// sidebar owns that rule; this guards it against the `@` grouping that reads the
// same child set.
func TestSidebarTreeKeepsSubagentChildrenOut(t *testing.T) {
	a := &desktop{}
	sessions := []dsh.Session{
		{ID: "p1", Title: "主任务", UpdatedAt: 2},
		{ID: "c1", Title: "子任务 A", Origin: subagentOrigin, UpdatedAt: 1},
	}
	rows := a.sidebarSessions("", sessions, "项目")
	if len(rows) != 1 || rows[0].ID != "p1" {
		t.Fatalf("sidebar rows = %+v; want only the top-level Session", rows)
	}
	if sessionMatches(sessions, "子任务") {
		t.Fatal("a subagent child's title kept its workspace group matched")
	}
	if !sessionMatches(sessions, "主任务") {
		t.Fatal("the top-level Session title stopped matching its group")
	}
}
