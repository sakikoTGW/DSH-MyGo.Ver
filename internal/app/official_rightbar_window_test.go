package app

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestRightbarNativeWindowKeepsOwnerWhenMainSessionAndProjectChange(t *testing.T) {
	a := rightbarFixture(t)
	owner := a.rightbarPanelOwner()
	browser := owner.tabs[2]
	browser.browser.address = "https://original.example/retained"
	rect := dockkit.FloatRect{X: 60, Y: 80, Width: 500, Height: 400}
	pane, err := owner.dock.FloatTab(dockkit.TabID(browser.id), &rect)
	if err != nil {
		t.Fatal(err)
	}
	w := &rightbarNativeWindow{app: a, owner: owner, pane: pane, tab: browser}
	w.host = a.newRightbarWindowHost(w)
	original := a.project
	a.project = workspace.Project{Path: t.TempDir(), Name: "Other workspace"}
	a.sessionID = "different-session"
	a.nativeWorkspace = nativeWorkspaceState{project: a.project.Path, sessions: map[string]*nativeWorkspaceSession{}}
	other := a.rightbarPanelOwner()
	if w.host.project.Path != original.Path || w.host.sessionID != owner.session || w.host.rightbarPanelOwner() != owner {
		t.Fatal("detached window followed main window selection")
	}
	view := ui.NewTester(w.view, 600, 450)
	view.SetLocale("zh-CN")
	view.Frame()
	if address, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址"); !ok || address.Value != "https://original.example/retained" {
		t.Fatalf("original browser draft missing: %+v", address)
	}
	if w.host.rightbarPanel().record(browser.id) != browser || other.record(browser.id) != nil {
		t.Fatal("detached render replaced the occurrence or crossed into another Session")
	}
	if a.project.Path == original.Path || a.sessionID == owner.session {
		t.Fatal("detached render changed main selection")
	}
}

func TestRightbarNativeWindowTracksReplacementBrowserForDocking(t *testing.T) {
	a := rightbarFixture(t)
	owner := a.rightbarPanelOwner()
	original := owner.tabs[2]
	original.browser.address = "https://original.example/"
	paneID, err := owner.dock.FloatTab(dockkit.TabID(original.id), nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &rightbarNativeWindow{app: a, owner: owner, pane: paneID, tab: original}
	w.host = a.newRightbarWindowHost(w)
	view := ui.NewTester(w.view, 600, 450)
	view.SetLocale("zh-CN")
	view.Frame()

	// Use the public service's replacement flow: the floating pane survives,
	// but the original occurrence is disposed and a new browser owns its body.
	if err := a.nativeSidebarRightService().openPageIn(owner, "browser", map[string]any{"replaceTab": original.id}); err != nil {
		t.Fatal(err)
	}
	pane, err := dockkit.GetPane(owner.dock.Layout(), paneID.NodeID())
	if err != nil {
		t.Fatal(err)
	}
	replacement := owner.record(string(pane.ActiveTabID))
	if pane.Host != dockkit.HostFloat || replacement == nil || replacement == original || replacement.kind != "browser" || owner.record(original.id) != nil {
		t.Fatal("replacement did not retain the floating pane with a fresh browser occurrence")
	}
	replacement.browser.address = "https://replacement.example/retained"
	view.Frame()
	if address, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址"); !ok || address.Value != replacement.browser.address {
		t.Fatalf("replacement browser body was not rendered: %+v", address)
	}
	// API docking and undo migrate the last rendered occurrence before closing
	// its native host; retaining the disposed original would skip that move.
	if w.tab != replacement || w.owner.record(w.tab.id) != replacement {
		t.Fatal("native host retained the disposed browser instead of its rendered replacement for docking")
	}
}

func TestRightbarNativeWindowGuideChoiceKeepsFloatingPane(t *testing.T) {
	for _, kind := range []string{"browser", "files", "terminal"} {
		t.Run(kind, func(t *testing.T) {
			a := rightbarFixture(t)
			owner := a.rightbarPanelOwner()
			guide := a.openRightbarRecord("guide", "", false)
			home, err := dockkit.FindTabPane(owner.dock.Layout(), dockkit.TabID(guide.id))
			if err != nil {
				t.Fatal(err)
			}
			rect := dockkit.FloatRect{X: 700, Y: 120, Width: 640, Height: 480}
			paneID, err := owner.dock.FloatTab(dockkit.TabID(guide.id), &rect)
			if err != nil {
				t.Fatal(err)
			}
			w := &rightbarNativeWindow{app: a, owner: owner, pane: paneID, tab: guide}
			w.host = a.newRightbarWindowHost(w)
			// Another window can own focus while this guide is being rendered.
			mainTab := owner.tabs[2]
			owner.selectTab(mainTab.id)
			a.rightbar.rendering = mainTab
			before := len(owner.tabs)
			replacement := w.host.openRightbarRecord(kind, "", true)
			if a.rightbarCurrentTab() != mainTab {
				t.Fatal("floating guide choice changed the main window's current content")
			}
			a.rightbar.rendering = nil
			if a.rightbarCurrentTab() != mainTab {
				t.Fatal("main window followed the focused floating window outside a frame")
			}
			if replacement == nil || replacement.kind != kind {
				t.Fatalf("guide did not open %s: %+v", kind, replacement)
			}
			pane, err := dockkit.FindTabPane(owner.dock.Layout(), dockkit.TabID(replacement.id))
			if err != nil || pane.ID != paneID || pane.Host != dockkit.HostFloat || pane.Rect == nil || *pane.Rect != rect {
				t.Fatalf("guide choice left its native window: %+v, %v", pane, err)
			}
			if owner.record(guide.id) != nil || len(owner.tabs) != before {
				t.Fatal("guide was not replaced by exactly one page")
			}
			if err := owner.dock.DockPaneHome(paneID); err != nil {
				t.Fatal(err)
			}
			pane, err = dockkit.FindTabPane(owner.dock.Layout(), dockkit.TabID(replacement.id))
			if err != nil || pane.ID != home.ID || pane.Host != dockkit.HostDock {
				t.Fatalf("explicit docking lost the guide's original home: %+v, %v", pane, err)
			}
		})
	}
}

// TestRightbarGuideChoiceKeepsAnotherFloatingWindow reproduces the native
// two-window flow: a Files tab is already detached, then a second detached
// guide opens Browser. Replacing the guide must not disturb the other float.
func TestRightbarGuideChoiceKeepsAnotherFloatingWindow(t *testing.T) {
	a := rightbarFixture(t)
	owner := a.rightbarPanelOwner()
	mainPane := dockkit.FirstDockPaneID(owner.dock.Layout())
	// First detached window: its guide becomes Files, as the native choices do.
	firstGuide := a.openRightbarRecord("guide", "", false)
	firstRect := dockkit.FloatRect{X: 40, Y: 60, Width: 520, Height: 420}
	firstPane, err := owner.dock.FloatTab(dockkit.TabID(firstGuide.id), &firstRect)
	if err != nil {
		t.Fatal(err)
	}
	first := &rightbarNativeWindow{app: a, owner: owner, pane: firstPane, tab: firstGuide}
	first.host = a.newRightbarWindowHost(first)
	owner.selectTab(owner.tabs[0].id)
	first.host.rightbar.rendering = firstGuide
	files := first.host.openRightbarRecord("files", "", true)
	first.host.rightbar.rendering = nil
	if files == nil || owner.record(firstGuide.id) != nil {
		t.Fatalf("first guide did not become Files: %+v", files)
	}
	filesPane, err := dockkit.FindTabPane(owner.dock.Layout(), dockkit.TabID(files.id))
	if err != nil || filesPane.ID != firstPane {
		t.Fatalf("Files left its first floating window: %+v, %v", filesPane, err)
	}
	// Second detached window keeps the first float alive while it replaces itself.
	if _, err := owner.dock.FocusPane(mainPane); err != nil {
		t.Fatal(err)
	}
	guide := a.openRightbarRecord("guide", "", false)
	guideRect := dockkit.FloatRect{X: 700, Y: 120, Width: 640, Height: 480}
	guidePane, err := owner.dock.FloatTab(dockkit.TabID(guide.id), &guideRect)
	if err != nil {
		t.Fatal(err)
	}
	w := &rightbarNativeWindow{app: a, owner: owner, pane: guidePane, tab: guide}
	w.host = a.newRightbarWindowHost(w)
	// The main window keeps drawing another tab while this floating guide runs.
	mainTab := owner.tabs[2]
	owner.selectTab(mainTab.id)
	a.rightbar.rendering = mainTab
	replacement := w.host.openRightbarRecord("browser", "", true)
	a.rightbar.rendering = nil
	if replacement == nil || replacement.kind != "browser" {
		t.Fatalf("guide did not open Browser: %+v", replacement)
	}
	if pane, err := dockkit.FindTabPane(owner.dock.Layout(), dockkit.TabID(replacement.id)); err != nil || pane.ID != guidePane {
		t.Fatalf("Browser left the guide's floating pane: %+v, %v", pane, err)
	}
	pane, err := dockkit.GetPane(owner.dock.Layout(), filesPane.NodeID())
	if err != nil || pane.Host != dockkit.HostFloat || len(pane.Tabs) != 1 || string(pane.Tabs[0]) != files.id {
		t.Fatalf("opening Browser changed the other floating Files pane: %+v, %v", pane, err)
	}
	if owner.record(files.id) != files {
		t.Fatal("opening Browser disposed the other floating Files occurrence")
	}
	found := false
	for _, id := range owner.dock.Layout().Floats {
		found = found || id == filesPane.ID
	}
	if !found {
		t.Fatalf("opening Browser dropped the other float from the z-order: %v", owner.dock.Layout().Floats)
	}
}

func TestRightbarNativeWindowScreenBoundsSurviveRestartOutsideMain(t *testing.T) {
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "original-session")
	pane := dockkit.FirstDockPaneID(owner.dock.Layout())
	tab := rightbarPersistenceAdd(t, owner, pane, "browser", "", "sidebar://browser")
	float, err := owner.dock.FloatTab(tab, nil)
	if err != nil {
		t.Fatal(err)
	}
	outside := mygo.Rectangle{X: -1450, Y: 150, Width: 700, Height: 520}
	owner.windowBounds = map[dockkit.PaneID]mygo.Rectangle{float: outside}
	a.persistRightbarPanel(owner)
	restarted := rightbarPersistenceDesktop(t, dir)
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !restarted.restoreRightbarPanel(restored) {
		t.Fatalf("restore failed: %v", restored.persistence.err)
	}
	if restored.windowBounds[float] != outside {
		t.Fatalf("screen bounds lost or clamped to main window: %+v", restored.windowBounds)
	}
	// DockKit's layout remains in its own coordinate space. Only the native host
	// remembers monitor coordinates, including negative positions on a left display.
	if err := restored.dock.DockPane(float, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := snapshotRightbarPanel(restored)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Windows) != 0 {
		t.Fatal("a docked pane retained a stale native window checkpoint")
	}
}

func TestRightbarNativeWindowRejectsCorruptScreenGeometry(t *testing.T) {
	owner := rightbarPersistencePanel(t.TempDir(), "original-session")
	pane := dockkit.FirstDockPaneID(owner.dock.Layout())
	tab := rightbarPersistenceAdd(t, owner, pane, "browser", "", "sidebar://browser")
	float, err := owner.dock.FloatTab(tab, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := snapshotRightbarPanel(owner)
	if err != nil {
		t.Fatal(err)
	}
	saved.Windows = map[dockkit.PaneID]mygo.Rectangle{float: {X: 0, Y: 0, Width: 1 << 30, Height: 500}}
	wire, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var decoded rightbarSavedPanel
	if err := decodeRightbarSnapshot(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, _, err := decoded.restore(); err == nil {
		t.Fatal("unsafe native window bounds accepted")
	}
}
