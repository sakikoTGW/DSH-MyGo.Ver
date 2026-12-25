package app

import (
	"path/filepath"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

func commandByID(t *testing.T, a *desktop, id string) slots.Command {
	t.Helper()
	for _, command := range a.paletteActions() {
		if command.ID == id {
			return command
		}
	}
	t.Fatalf("command %q missing from current palette", id)
	return slots.Command{}
}

func noCommandID(t *testing.T, a *desktop, id string) {
	t.Helper()
	for _, command := range a.paletteActions() {
		if command.ID == id {
			t.Fatalf("stale command %q remained visible", id)
		}
	}
}

// openCommandPalette opens the palette from its Plugins page entry: the
// installed client has no global palette, and Ctrl+K searches sessions.
func openCommandPalette(t *testing.T, a *desktop, view *ui.Tester) {
	t.Helper()
	a.panel = "plugins"
	view.Frame()
	if err := view.Click("命令面板"); err != nil {
		t.Fatalf("plugins page command entry: %v; visible: %q", err, view.Texts())
	}
	if !a.paletteOpen || !view.HasText("查找命令") {
		t.Fatalf("plugins page command entry did not open the palette: %q", view.Texts())
	}
}

func commandPaletteQuery(t *testing.T, a *desktop, view *ui.Tester, query string) {
	t.Helper()
	openCommandPalette(t, a, view)
	if err := view.Click("查找命令"); err != nil {
		t.Fatal(err)
	}
	view.Type(query)
}

// The command palette belongs to the Plugins page now: its row opens the one
// palette surface, a command runs through the shared slots.ShortcutCommands
// catalog, and the palette closes when a row is picked or Escape is pressed.
func TestPluginPageCommandPaletteEntryOpensRunsAndCloses(t *testing.T) {
	a := pluginHomeFixture()
	a.loadClientPreferences()
	enabled := true
	a.settings.codeView = &enabled
	view := ui.NewTester(a.view, 1168, 794)
	view.SetLocale("zh-CN")
	a.panel = "plugins"
	view.Frame()
	if _, ok := view.Find("命令面板"); !ok {
		t.Fatalf("plugins page lost its command entry: %q", view.Texts())
	}
	openCommandPalette(t, a, view)
	if err := view.Click("显示轨迹"); err != nil {
		t.Fatalf("running a command from the plugins page palette: %v; visible: %q", err, view.Texts())
	}
	if a.paletteOpen {
		t.Fatal("the palette stayed open after running a command")
	}
	if a.activeTab != "trajectory" || a.panel != "" {
		t.Fatalf("the palette command did not run: tab=%q panel=%q", a.activeTab, a.panel)
	}
	a.panel = "plugins"
	view.Frame()
	openCommandPalette(t, a, view)
	view.Key(0, ui.KeyEscape)
	if a.paletteOpen {
		t.Fatal("Escape did not close the palette opened from the plugins page")
	}
}

func TestOfficialCommandsRefreshRealHostTargets(t *testing.T) {
	a := &desktop{}
	noCommandID(t, a, mygoui.CommandNewSession)
	noCommandID(t, a, mygoui.CommandFocusComposer)
	store, err := workspace.Open(filepath.Join(t.TempDir(), "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.store = store
	commandByID(t, a, mygoui.CommandOpenWorkspace)
	a.project = workspace.Project{Path: filepath.Join(t.TempDir(), "project"), Name: "Project"}
	commandByID(t, a, mygoui.CommandConnect)
	a.connecting = true
	noCommandID(t, a, mygoui.CommandConnect)
	a.connecting = false
	a.client = &dsh.Client{}
	commandByID(t, a, mygoui.CommandNewSession)
	noCommandID(t, a, mygoui.CommandConnect)
	a.sessionID = "session-one"
	commandByID(t, a, mygoui.CommandFocusComposer)
	a.projects = []workspace.Project{{Path: "project-one", Name: "One"}}
	a.sessions = []dsh.Session{{ID: "session-one", Title: "First"}}
	if got := commandByID(t, a, mygoui.CommandSelectSession+":session-one").Label; got != "会话 · First" {
		t.Fatalf("session title missing: %q", got)
	}
	commandByID(t, a, mygoui.CommandSelectWorkspace+":project-one")
	a.projects = []workspace.Project{{Path: "project-two", Name: "Two"}}
	a.sessions = []dsh.Session{{ID: "session-two", Title: "Second"}}
	noCommandID(t, a, mygoui.CommandSelectSession+":session-one")
	noCommandID(t, a, mygoui.CommandSelectWorkspace+":project-one")
	commandByID(t, a, mygoui.CommandSelectSession+":session-two")
	commandByID(t, a, mygoui.CommandSelectWorkspace+":project-two")
}

func TestOfficialPaletteRegisteredOverrideRunsAndRestores(t *testing.T) {
	a := nativeViewFixture()
	a.stateDir = t.TempDir()
	// 显示轨迹 is the developer-tools destination (richview.go gates it); these
	// tests use it as the marker that a palette row actually ran.
	a.settings.developerTools = true
	overrideLabel := "验收替代对话动作"
	remove := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: t.Name(), Owner: t.Name(), Priority: 100,
		Provide: func(host slots.CommandHost) []slots.Command {
			return []slots.Command{{
				ID: mygoui.CommandShowConversation, Label: overrideLabel,
				Run: func() { host.HostRunCommand(mygoui.CommandShowTrajectory, "") },
			}}
		},
	})
	t.Cleanup(remove)
	view := ui.NewTester(a.view, 1448, 838)
	commandPaletteQuery(t, a, view, "验收替代")
	if !view.HasText(overrideLabel) {
		t.Fatal("registered override is not rendered")
	}
	if err := view.Click(overrideLabel); err != nil {
		t.Fatal(err)
	}
	if a.paletteOpen || a.activeTab != "trajectory" {
		t.Fatal("click did not close palette and execute the registered action")
	}
	remove()
	remove()
	commandPaletteQuery(t, a, view, "显示对话")
	if view.HasText(overrideLabel) || !view.HasText("显示对话") {
		t.Fatal("disposal did not restore the built-in command")
	}
	view.Key(0, ui.KeyEnter)
	if a.paletteOpen || a.activeTab != "" {
		t.Fatal("restored command did not execute by Enter")
	}
	if !view.HasText("以官方源码为准，用 Go 重写前端。") {
		t.Fatal("restored conversation content is not visible")
	}
}

func TestOfficialPaletteRegisteredRowsKeyboardAndSearch(t *testing.T) {
	a := nativeViewFixture()
	a.stateDir = t.TempDir()
	// 显示轨迹 is the developer-tools destination (richview.go gates it); these
	// tests use it as the marker that a palette row actually ran.
	a.settings.developerTools = true
	remove := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: t.Name(), Owner: t.Name(), Order: -100,
		Provide: func(host slots.CommandHost) []slots.Command {
			return []slots.Command{
				{ID: t.Name() + "/conversation", Label: "验收动作 第一项", Shortcut: "Ctrl+Shift+F12", Keywords: []string{"native-probe"}, Run: func() { host.HostRunCommand(mygoui.CommandShowConversation, "") }},
				{ID: t.Name() + "/trajectory", Label: "验收动作 第二项", Keywords: []string{"native-probe"}, Run: func() { host.HostRunCommand(mygoui.CommandShowTrajectory, "") }},
			}
		},
	})
	t.Cleanup(remove)
	view := ui.NewTester(a.view, 1448, 838)
	commandPaletteQuery(t, a, view, "  NATIVE-PROBE  ")
	if !view.HasText("验收动作 第一项") || !view.HasText("验收动作 第二项") {
		t.Fatal("keyword search did not find registered rows")
	}
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyUp)
	view.Key(0, ui.KeyEnter)
	if a.paletteOpen || a.activeTab != "" {
		t.Fatal("Down, Up, Enter did not execute the first row")
	}
	commandPaletteQuery(t, a, view, "验收动作")
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyEnter)
	if a.paletteOpen || a.activeTab != "trajectory" {
		t.Fatal("Down, Enter did not execute the second row")
	}
	commandPaletteQuery(t, a, view, "ctrl+shift+f12")
	if !view.HasText("验收动作 第一项") || view.HasText("验收动作 第二项") {
		t.Fatal("shortcut search returned the wrong rows")
	}
	view.Key(0, ui.KeyEscape)
	commandPaletteQuery(t, a, view, "no-match-"+t.Name())
	if !view.HasText("没有匹配项") {
		t.Fatal("negative search has no empty state")
	}
	view.Key(0, ui.KeyEnter)
	if !a.paletteOpen {
		t.Fatal("Enter on an empty result unexpectedly executed or dismissed")
	}
	remove()
	remove()
	view.Frame()
	view.Key(0, ui.KeyEscape)
	commandPaletteQuery(t, a, view, "验收动作")
	if !view.HasText("没有匹配项") {
		t.Fatal("disposed contribution remained visible")
	}
	view.Key(0, ui.KeyEscape)
}
