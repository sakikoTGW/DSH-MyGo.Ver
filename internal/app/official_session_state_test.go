package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// testSidebarDesktop is the smallest desktop that renders the session list: one
// selected project whose sessions come from the in-memory list.
func testSidebarDesktop(t *testing.T) *desktop {
	t.Helper()
	project := workspace.Project{Path: filepath.Join(t.TempDir(), "workspace"), Name: "样例工作区"}
	return &desktop{
		stateDir: t.TempDir(),
		project:  project,
		projects: []workspace.Project{project},
	}
}

func renderSidebar(a *desktop) *ui.Tester {
	// A wide window keeps the expanded sidebar: under 1024px it collapses to the
	// icon rail unless the narrow layout is expanded explicitly. The workbench
	// theme is what the shell sets, so row colors match the running app.
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.sidebar(c)
	}, 1280, 800)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func TestSidebarSessionStatePersistsAcrossReload(t *testing.T) {
	stateDir := t.TempDir()
	a := &desktop{stateDir: stateDir}
	a.loadSessionState()
	a.pinnedSessions["session-pinned"] = true
	a.archivedSessions["session-archived"] = true
	a.sessionNames["session-pinned"] = "置顶后的名字"
	a.saveSessionState()

	path := filepath.Join(stateDir, "session-state.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var saved struct {
		PinnedSessions   []string          `json:"pinnedSessions"`
		ArchivedSessions []string          `json:"archivedSessions"`
		SessionNames     map[string]string `json:"sessionNames"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if len(saved.PinnedSessions) != 1 || saved.PinnedSessions[0] != "session-pinned" {
		t.Fatalf("pinnedSessions = %v", saved.PinnedSessions)
	}
	if len(saved.ArchivedSessions) != 1 || saved.ArchivedSessions[0] != "session-archived" {
		t.Fatalf("archivedSessions = %v", saved.ArchivedSessions)
	}
	if saved.SessionNames["session-pinned"] != "置顶后的名字" {
		t.Fatalf("sessionNames = %v", saved.SessionNames)
	}

	reloaded := &desktop{stateDir: stateDir}
	reloaded.loadSessionState()
	if !reloaded.pinnedSessions["session-pinned"] || reloaded.pinnedSessions["session-archived"] {
		t.Fatalf("pinned state did not reload exactly: %v", reloaded.pinnedSessions)
	}
	if !reloaded.archivedSessions["session-archived"] || reloaded.archivedSessions["session-pinned"] {
		t.Fatalf("archived state did not reload exactly: %v", reloaded.archivedSessions)
	}
	if reloaded.sessionNames["session-pinned"] != "置顶后的名字" {
		t.Fatalf("session names did not reload: %v", reloaded.sessionNames)
	}

	// Un-pinning removes the entry from the document instead of storing false.
	reloaded.pinnedSessions["session-pinned"] = false
	reloaded.saveSessionState()
	cleared := &desktop{stateDir: stateDir}
	cleared.loadSessionState()
	if cleared.pinnedSessions["session-pinned"] {
		t.Fatal("unpinned session stayed in the saved state")
	}
	if !cleared.archivedSessions["session-archived"] {
		t.Fatal("rewriting pins dropped the archived state")
	}
}

func TestSidebarSessionStateIgnoresMalformedFile(t *testing.T) {
	stateDir := t.TempDir()
	path := filepath.Join(stateDir, "session-state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{stateDir: stateDir}
	a.loadSessionState()
	if a.notice == "" {
		t.Fatal("a malformed session state file should be reported")
	}
	if len(a.pinnedSessions) != 0 || len(a.archivedSessions) != 0 || len(a.sessionNames) != 0 {
		t.Fatalf("malformed state leaked into the maps: pinned=%v archived=%v names=%v",
			a.pinnedSessions, a.archivedSessions, a.sessionNames)
	}
	// The damaged file is left in place until a gesture replaces it.
	if got, err := os.ReadFile(path); err != nil || string(got) != "{not json" {
		t.Fatalf("malformed file was rewritten: %q, %v", got, err)
	}
}

func TestSidebarOpeningSessionClearsUnread(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{
		{ID: "chat-open", Title: "已经打开的会话"},
		{ID: "chat-other", Title: "另一个会话"},
	}
	a.sessionID = "chat-open"
	a.completedSessions = map[string]bool{"chat-open": true, "chat-other": true}
	a.failedSessions = map[string]bool{"chat-open": true}
	renderSidebar(a)

	if a.completedSessions["chat-open"] || a.failedSessions["chat-open"] {
		t.Fatalf("opening the session left it unread: completed=%v failed=%v", a.completedSessions, a.failedSessions)
	}
	if !a.completedSessions["chat-other"] {
		t.Fatalf("another session's unread completion was cleared: %v", a.completedSessions)
	}
}

func TestSidebarSubagentActivitySignatureTracksChildren(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessionID = "chat-parent"
	a.running = map[string]bool{"chat-parent": true}
	if got := a.subagentActivitySignature(); got != "" {
		t.Fatalf("the open session itself must not ask for a list: %q", got)
	}
	a.running["child-1"] = true
	first := a.subagentActivitySignature()
	if first == "" {
		t.Fatal("a running child did not sign the live child set")
	}
	a.running["child-2"] = true
	if second := a.subagentActivitySignature(); second == first {
		t.Fatalf("a second running child kept the same signature %q", first)
	}
	delete(a.running, "child-1")
	delete(a.running, "child-2")
	if got := a.subagentActivitySignature(); got != "" {
		t.Fatalf("finished children left a signature %q", got)
	}
}

func TestSidebarPinGestureSavesState(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{{ID: "chat-pin", Title: "待置顶会话"}}
	a.sessionID = "chat-pin"
	a.sessionMenu = "chat-pin"
	view := renderSidebar(a)
	if err := view.Click("置顶会话"); err != nil {
		t.Fatalf("click pin: %v; texts: %q", err, view.Texts())
	}
	if !a.pinnedSessions["chat-pin"] {
		t.Fatal("the pin gesture did not reach the session state")
	}
	reloaded := &desktop{stateDir: a.stateDir}
	reloaded.loadSessionState()
	if !reloaded.pinnedSessions["chat-pin"] {
		t.Fatal("the pin gesture did not persist")
	}

	a.sessionMenu = "chat-pin"
	view.Frame()
	if err := view.Click("取消置顶"); err != nil {
		t.Fatalf("click unpin: %v; texts: %q", err, view.Texts())
	}
	if a.pinnedSessions["chat-pin"] {
		t.Fatal("the unpin gesture did not reach the session state")
	}
	unpinned := &desktop{stateDir: a.stateDir}
	unpinned.loadSessionState()
	if unpinned.pinnedSessions["chat-pin"] {
		t.Fatal("the unpin gesture did not persist")
	}
}

func TestSidebarPinnedOrderNewestFirstPersists(t *testing.T) {
	a := testSidebarDesktop(t)
	// The saved pin order is the Manual-mode layout; Last updated sorts both
	// partitions by recency instead (official workspace README:38).
	a.workspaceSort = "manual"
	a.sessions = []dsh.Session{
		{ID: "chat-a", Title: "甲会话", UpdatedAt: 3000},
		{ID: "chat-b", Title: "乙会话", UpdatedAt: 2000},
		{ID: "chat-c", Title: "丙会话", UpdatedAt: 1000},
	}
	resetHoverCardRest()
	view := renderSidebar(a)

	pin := func(id string) {
		t.Helper()
		a.sessionMenu = id
		view.Frame()
		if err := view.Click("置顶会话"); err != nil {
			t.Fatalf("pin %s: %v; texts: %q", id, err, view.Texts())
		}
		view.Advance(200 * time.Millisecond)
	}
	pin("chat-a")
	pin("chat-b")
	if got := strings.Join(a.pinnedOrder, ","); got != "chat-b,chat-a" {
		t.Fatalf("pinned order after pinning A then B = %q, want chat-b,chat-a", got)
	}
	b, ok := view.Find("乙会话")
	if !ok {
		t.Fatalf("pinned B row missing; texts: %q", view.Texts())
	}
	aRow, ok := view.Find("甲会话")
	if !ok {
		t.Fatalf("pinned A row missing; texts: %q", view.Texts())
	}
	if !(b.Y < aRow.Y) {
		t.Fatalf("pinned rows render A at y=%.1f above B at y=%.1f; want B first", aRow.Y, b.Y)
	}

	// The saved order survives a restart: a fresh desktop reads B before A even
	// though the session list still lists A first.
	reloaded := &desktop{
		stateDir: a.stateDir,
		project:  a.project,
		projects: a.projects,
		sessions: a.sessions,
	}
	reloaded.loadSessionState()
	if got := strings.Join(reloaded.pinnedOrder, ","); got != "chat-b,chat-a" {
		t.Fatalf("pinned order after reload = %q, want chat-b,chat-a", got)
	}
	restarted := renderSidebar(reloaded)
	rb, ok := restarted.Find("乙会话")
	if !ok {
		t.Fatalf("reloaded B row missing; texts: %q", restarted.Texts())
	}
	ra, ok := restarted.Find("甲会话")
	if !ok {
		t.Fatalf("reloaded A row missing; texts: %q", restarted.Texts())
	}
	if !(rb.Y < ra.Y) {
		t.Fatalf("reloaded pinned rows render A at y=%.1f above B at y=%.1f; want B first", ra.Y, rb.Y)
	}

	// Unpinning A removes it from the order; only B stays pinned.
	reloaded.sessionMenu = "chat-a"
	restarted.Frame()
	if err := restarted.Click("取消置顶"); err != nil {
		t.Fatalf("unpin A: %v; texts: %q", err, restarted.Texts())
	}
	restarted.Frame()
	if got := strings.Join(reloaded.pinnedOrder, ","); got != "chat-b" {
		t.Fatalf("pinned order after unpinning A = %q, want chat-b", got)
	}
	if reloaded.pinnedSessions["chat-a"] {
		t.Fatal("unpinned A stayed in the pin set")
	}
	afterUnpin := &desktop{stateDir: a.stateDir, project: a.project, projects: a.projects, sessions: a.sessions}
	afterUnpin.loadSessionState()
	if got := strings.Join(afterUnpin.pinnedOrder, ","); got != "chat-b" {
		t.Fatalf("pinned order after unpin and reload = %q, want chat-b", got)
	}
}

func TestSidebarRendersRunningSubagentBadge(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{{
		ID:                   "chat-parent",
		Title:                "并行子智能体的会话",
		SubagentCount:        2,
		RunningSubagentCount: 1,
	}}
	a.sessionID = "chat-parent"
	view := renderSidebar(a)
	badge, ok := view.Find("1")
	if !ok {
		t.Fatalf("no running-subagent count badge; texts: %q", view.Texts())
	}
	title, ok := view.Find("并行子智能体的会话")
	if !ok {
		t.Fatalf("session title missing; texts: %q", view.Texts())
	}
	// The 280px sidebar row puts the title's grown cell before the badge, so the
	// badge lands in the row's right half instead of beside the leading slot.
	if title.X >= badge.X || badge.X < 140 || badge.X+badge.W > 280 {
		t.Fatalf("badge rect %.1f..%.1f does not sit right of the title at %.1f", badge.X, badge.X+badge.W, title.X)
	}
	writeSidebarShot(t, view, "sidebar-subagent-badge.png")

	// No running child means the official indicator is absent.
	a.sessions[0].RunningSubagentCount = 0
	view.Frame()
	if _, ok := view.Find("1"); ok {
		t.Fatalf("badge stayed without a running subagent; texts: %q", view.Texts())
	}
}

// The sidebar never lists a subagent child as a top-level row: the official
// tree hides `origin === 'subagent'` (tree.ts sessionVisible).
func TestSidebarHidesSubagentSessions(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{
		{ID: "chat-parent", Title: "父会话"},
		{ID: "chat-child", Title: "子智能体会话", Origin: "subagent"},
	}
	a.sessionID = "chat-parent"
	view := renderSidebar(a)
	if !view.HasText("父会话") {
		t.Fatalf("parent row missing; texts: %q", view.Texts())
	}
	if view.HasText("子智能体会话") {
		t.Fatalf("subagent child listed as a top-level row; texts: %q", view.Texts())
	}
	// The child must not make its group match a search either.
	a.workspaceQuery = "子智能体"
	view.Frame()
	if view.HasText("父会话") || view.HasText("子智能体会话") {
		t.Fatalf("a hidden child matched the workspace search; texts: %q", view.Texts())
	}
}

// A pinned row leads its section, but an archived row never does: tree.ts
// sectionMembers leads `!archived && pinned`, and sessionNode's pinned flag
// excludes archives, so pinning an archived Session leaves it in place.
func TestSidebarArchivedPinnedSessionKeepsItsSlot(t *testing.T) {
	a := testSidebarDesktop(t)
	a.showArchived = true
	a.sessions = []dsh.Session{
		{ID: "chat-a", Title: "甲会话", UpdatedAt: 3000},
		{ID: "chat-b", Title: "乙会话", UpdatedAt: 1000},
		{ID: "chat-c", Title: "丙会话", UpdatedAt: 2000},
	}
	a.pinnedSessions = map[string]bool{"chat-b": true, "chat-c": true}
	a.archivedSessions = map[string]bool{"chat-c": true}
	view := renderSidebar(a)
	pinned, ok := view.Find("乙会话")
	if !ok {
		t.Fatalf("pinned row missing; texts: %q", view.Texts())
	}
	ordinary, ok := view.Find("甲会话")
	if !ok {
		t.Fatalf("ordinary row missing; texts: %q", view.Texts())
	}
	archived, ok := view.Find("丙会话")
	if !ok {
		t.Fatalf("archived row missing; texts: %q", view.Texts())
	}
	if !(pinned.Y < ordinary.Y && ordinary.Y < archived.Y) {
		t.Fatalf("section order y = pinned %.1f, ordinary %.1f, archived %.1f; want the pin lead, then recency, with the archived pin in place",
			pinned.Y, ordinary.Y, archived.Y)
	}
}

// The row's hover card waits for a pointer dwell instead of opening on entry,
// as Rows.tsx's grouped HoverCard does, then shows the official status lines.
func TestSidebarHoverCardWaitsForDwell(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{{
		ID: "chat-hover", Title: "悬停会话", CWD: "C:\\hover-work",
		UpdatedAt: 1700000000000, SubagentCount: 2, RunningSubagentCount: 1,
	}}
	a.sessionID = "chat-hover"
	resetHoverCardRest()
	view := renderSidebar(a)
	row, ok := view.Find("悬停会话")
	if !ok {
		t.Fatalf("session row missing; texts: %q", view.Texts())
	}
	// The working directory and the status line exist on the card only: the row
	// keeps its own count pill, labelled with the same status text.
	if view.HasText("C:\\hover-work") {
		t.Fatalf("the row already showed the card's path; texts: %q", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	if view.HasText("C:\\hover-work") {
		t.Fatalf("hover card opened on entry; texts: %q", view.Texts())
	}
	view.Advance(hoverCardDelay - time.Millisecond)
	if view.HasText("C:\\hover-work") {
		t.Fatalf("hover card opened before the dwell elapsed; texts: %q", view.Texts())
	}
	view.Advance(time.Millisecond)
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card did not open after the dwell; texts: %q", view.Texts())
	}
	if got := countText(view.Texts(), "1 个子智能体运行中"); got != 2 {
		t.Fatalf("hover card status line count = %d, want the row pill plus the card line; texts: %q", got, view.Texts())
	}
	writeSidebarShot(t, view, "sidebar-hover-card.png")

	// Leaving the row starts the pointer grace: the card stays long enough for
	// the pointer to cross onto it, then closes after hoverCardLinger.
	view.Move(2, 2)
	view.Frame()
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card closed as soon as the pointer left the row, before the grace; texts: %q", view.Texts())
	}
	view.Advance(hoverCardLinger + time.Millisecond)
	// The closing frame sets the state; settle the frame it asked for.
	view.Frame()
	if view.HasText("C:\\hover-work") {
		t.Fatalf("hover card stayed after the pointer grace; texts: %q", view.Texts())
	}
	if hoverRest.session != "" {
		t.Fatalf("hover rest state survived the pointer leaving: %q", hoverRest.session)
	}
}

// The card is a portal, not a row decoration: the pointer may cross from the
// row onto the card, rest there, and come back within the grace without the
// card closing.
func TestSidebarHoverCardStaysOverCardAndLingers(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{{
		ID: "chat-hover", Title: "悬停会话", CWD: "C:\\hover-work", UpdatedAt: 1700000000000,
	}}
	a.sessionID = "chat-hover"
	resetHoverCardRest()
	view := renderSidebar(a)
	row, ok := view.Find("悬停会话")
	if !ok {
		t.Fatalf("session row missing; texts: %q", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Advance(hoverCardDelay)
	path, ok := view.Find("C:\\hover-work")
	if !ok {
		t.Fatalf("hover card did not open; texts: %q", view.Texts())
	}
	cardX, cardY := path.X+path.W/2, path.Y+path.H/2

	// Onto the card: leaving the row alone must not dismiss it.
	view.Move(cardX, cardY)
	view.Frame()
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card closed when the pointer moved onto it; texts: %q", view.Texts())
	}
	view.Advance(2 * hoverCardLinger)
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card closed while the pointer rested on it; texts: %q", view.Texts())
	}

	// Leaving both keeps the card through the grace; coming back within it
	// restarts the grace.
	view.Move(2, 2)
	view.Frame()
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card closed before the pointer grace ran out; texts: %q", view.Texts())
	}
	view.Advance(hoverCardLinger / 2)
	view.Move(cardX, cardY)
	view.Frame()
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card closed although the pointer returned within the grace; texts: %q", view.Texts())
	}
	view.Advance(2 * hoverCardLinger)
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("hover card closed after the pointer returned to it; texts: %q", view.Texts())
	}

	// Out of both for longer than the grace closes it.
	view.Move(2, 2)
	view.Frame()
	view.Advance(hoverCardLinger + time.Millisecond)
	// The closing frame sets the state; settle the frame it asked for.
	view.Frame()
	if view.HasText("C:\\hover-work") {
		t.Fatalf("hover card stayed after the pointer grace; texts: %q", view.Texts())
	}
}

// The card's title and path are selectable while it is held open.
func TestSidebarHoverCardTextIsSelectable(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = []dsh.Session{{
		ID: "chat-hover", Title: "悬停会话", CWD: "C:\\hover-work", UpdatedAt: 1700000000000,
	}}
	a.sessionID = "chat-hover"
	resetHoverCardRest()
	view := renderSidebar(a)
	row, ok := view.Find("悬停会话")
	if !ok {
		t.Fatalf("session row missing; texts: %q", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Advance(hoverCardDelay)
	path, ok := view.Find("C:\\hover-work")
	if !ok {
		t.Fatalf("hover card did not open; texts: %q", view.Texts())
	}
	// The title line sits 20px and an 8px gap above the path, both inside the
	// card's 12px padding.
	titleY := path.Y - 18
	view.Move(path.X+path.W/2, path.Y+path.H/2)
	view.Frame()
	view.Press(path.X+1, titleY)
	view.Move(path.X+path.W-2, path.Y+path.H/2)
	view.Release(path.X+path.W-2, path.Y+path.H/2)
	view.Key(ui.Cmd, ui.KeyC)
	copied := view.Clipboard()
	if !strings.Contains(copied, "悬停会话") || !strings.Contains(copied, "C:\\hover-work") {
		t.Fatalf("selecting the card's title and path copied %q; texts: %q", copied, view.Texts())
	}
	if !view.HasText("C:\\hover-work") {
		t.Fatalf("copying from the card dismissed it; texts: %q", view.Texts())
	}
}

// An archived row's card opens like any other but suppresses the idle line
// (Rows.tsx SessionHoverContent filters archived statuses).
func TestSidebarArchivedHoverCardOmitsIdleLine(t *testing.T) {
	a := testSidebarDesktop(t)
	a.showArchived = true
	a.sessions = []dsh.Session{{ID: "chat-arch", Title: "归档会话", CWD: "C:\\arch-work", UpdatedAt: 1700000000000}}
	a.archivedSessions = map[string]bool{"chat-arch": true}
	resetHoverCardRest()
	view := renderSidebar(a)
	row, ok := view.Find("归档会话")
	if !ok {
		t.Fatalf("archived row missing; texts: %q", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Advance(hoverCardDelay)
	if !view.HasText("C:\\arch-work") {
		t.Fatalf("archived hover card did not open; texts: %q", view.Texts())
	}
	if view.HasText("空闲") {
		t.Fatalf("archived hover card kept the idle line; texts: %q", view.Texts())
	}
	writeSidebarShot(t, view, "sidebar-hover-card-archived.png")
}

// countText counts the labels exactly equal to text in one frame.
func countText(texts []string, text string) int {
	count := 0
	for _, label := range texts {
		if label == text {
			count++
		}
	}
	return count
}

// writeSidebarShot records one rendered sidebar for visual review.
func writeSidebarShot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	shot, err := os.Create(filepath.Join(t.ArtifactDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
}
