package app

import (
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// TestTurnRailRidesTrailingEdge pins where the TurnNavigator sits: the ticks
// ride the conversation's trailing edge beside the scrollbar, one per Turn, and
// a single-Turn conversation keeps no rail (TurnNavigator.tsx:227).
func TestTurnRailRidesTrailingEdge(t *testing.T) {
	fixture := func(turns int) *ui.Tester {
		a := &desktop{}
		for i := 0; i < turns; i++ {
			key := string(rune('a' + i))
			a.transcript.rows = append(a.transcript.rows,
				transcriptMessage{ID: "u" + key, Role: "user", Kind: "text", Text: "问题 " + key},
				transcriptMessage{ID: "a" + key, Role: "assistant", Kind: "text", Text: "回答 " + key},
			)
		}
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Children(func() { a.timelineView(c) })
		}, 1448, 620)
		view.SetLocale("zh-CN")
		view.Frame()
		return view
	}
	view := fixture(2)
	mark, ok := view.Find("第 1 轮")
	if !ok || !view.HasText("第 2 轮") {
		t.Fatalf("two Turns lost their rail marks: %q", view.Texts())
	}
	if mark.X < 1448/2 {
		t.Fatalf("the rail sits on the reading side at x=%v; want the trailing edge", mark.X)
	}
	if single := fixture(1); single.HasText("第 1 轮") {
		t.Fatalf("a single-Turn conversation kept a rail: %q", single.Texts())
	}
}

// TestConversationHeaderMatchesOfficialChrome pins the installed header: the
// caption owns the sidebar toggle, the title row starts with the Session title
// and its read-only preset, and the corner seat carries the collapsed right
// sidebar's expand button (ConversationHeader/ConversationSessionHeader).
func TestConversationHeaderMatchesOfficialChrome(t *testing.T) {
	a := &desktop{
		project:      workspace.Project{Path: t.TempDir(), Name: "probe"},
		sessionID:    "conversation-header",
		sessionTitle: "问候",
	}
	a.transcript.rows = []transcriptMessage{{ID: "u1", Role: "user", Kind: "text", Text: "你好"}}
	a.settings.presetsLoaded = true
	a.settings.presets = []agentPresetView{{ID: "standard", IsDefault: true, Name: "标准模式"}}
	a.sessionMeta.AgentPreset = "standard"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.conversationHeader(c) })
	}, 1200, 120)
	view.SetLocale("zh-CN")
	view.Frame()
	for _, unwanted := range []string{"切换侧边栏", "智能体团队", "打开当前工作区"} {
		if view.HasText(unwanted) {
			t.Fatalf("conversation header keeps %q: %q", unwanted, view.Texts())
		}
	}
	if !view.HasText("问候") || !view.HasText("标准模式") {
		t.Fatalf("conversation header lost its title or preset label: %q", view.Texts())
	}
	title, titleOK := view.Find("问候")
	tab, tabOK := view.Find("对话")
	// Find returns the whole tab button, including 10px hit padding.
	if !titleOK || !tabOK || title.X != tab.X+10 {
		t.Errorf("title and tab must share the same left edge: %+v %+v", title, tab)
	}
	if err := view.Click("展开右侧边栏"); err != nil {
		t.Fatalf("collapsed right sidebar has no expand button: %v; %q", err, view.Texts())
	}
	if !a.rightbarPaneOpen() {
		t.Fatal("the corner expand button did not open the right sidebar")
	}
}

// TestDurationCompactMatchesStatsPills pins StatsPills.formatDuration:
// one decimal below a minute, whole minutes plus seconds above it.
func TestDurationCompactMatchesStatsPills(t *testing.T) {
	for _, tc := range []struct {
		ms   float64
		want string
	}{
		{1200, "1.2s"},
		{45200, "45.2s"},
		{162000, "2m42s"},
		{60000, "1m0s"},
	} {
		if got := durationCompact(tc.ms); got != tc.want {
			t.Fatalf("durationCompact(%v) = %q; want %q", tc.ms, got, tc.want)
		}
	}
}

// TestExactTokensGroupsThousands pins the tabular headline value format used by
// the Usage dialog (StatsPills.formatExactTokens).
func TestExactTokensGroupsThousands(t *testing.T) {
	for _, tc := range []struct {
		value int64
		want  string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{10600, "10,600"},
		{1234567, "1,234,567"},
		{-4200, "-4,200"},
	} {
		if got := exactTokens(tc.value); got != tc.want {
			t.Fatalf("exactTokens(%d) = %q; want %q", tc.value, got, tc.want)
		}
	}
}

// TestTurnPreviewTextTrimsToFirstLine pins the rail's hover preview copy.
func TestTurnPreviewTextTrimsToFirstLine(t *testing.T) {
	if got := turnPreviewText("  hello world\nsecond line  "); got != "hello world" {
		t.Fatalf("preview = %q", got)
	}
	long := ""
	for i := 0; i < 70; i++ {
		long += "a"
	}
	got := turnPreviewText(long)
	if len([]rune(got)) != 61 || []rune(got)[60] != '…' {
		t.Fatalf("long preview = %q", got)
	}
}

// TestContextRingSVGCoversEveryPercent pins the ring geometry inputs: every
// percentage resolves to a parsed SVG and the cache returns the same handle.
func TestContextRingSVGCoversEveryPercent(t *testing.T) {
	for percent := 0; percent <= 100; percent++ {
		svg := contextRingSVG(percent, true)
		if svg == nil {
			t.Fatalf("percent %d produced no SVG", percent)
		}
		if again := contextRingSVG(percent, true); again != svg {
			t.Fatalf("percent %d was not cached", percent)
		}
		if light := contextRingSVG(percent, false); light == nil || light == svg {
			t.Fatalf("light meter must have its own visible track at %d%%", percent)
		}
	}
	if contextRingSVG(-5, true) == nil || contextRingSVG(150, true) == nil {
		t.Fatal("out-of-range percentages must clamp instead of failing")
	}
}

func TestBlankConversationRightbarOpensWorkspace(t *testing.T) {
	for _, name := range []string{"new", "archived"} {
		t.Run(name, func(t *testing.T) {
			var messages []dsh.Message
			if name == "archived" {
				messages = readingMessages(1)
			}
			a := readingDesktop(t, messages)
			a.sidebarCollapsed = false
			a.settings.modelsClient = a.client
			if name == "archived" {
				a.sessions = []dsh.Session{{ID: a.sessionID, State: "ready"}}
				a.requestSessionArchive(a.sessionID)
				if a.sessionID != "" {
					t.Fatal("archive retained session")
				}
			}
			writeNativeWorkspaceFixture(t, a.project.Path, "hero-sidebar.txt", "workspace content")
			id := a.sessionID
			a.setComposerDraftText("draft stays")
			view := ui.NewTester(a.view, 1266, 812)
			view.SetLocale("zh-CN")
			view.Frame()
			if id == "" && a.rightbar.sessions[a.project.Path+"\x00"] != nil {
				t.Fatal("blank view eagerly created rightbar state")
			}
			if b, ok := view.Find("展开右侧边栏"); !ok || b.X < 1166 || b.Y > 90 {
				t.Fatalf("missing top-right control on %s draft: %v", name, b)
			}
			readingShot(t, view, "hero-"+name)
			clickNativeWorkspace(t, view, "展开右侧边栏")
			view.Frame()
			requireNativeWorkspaceText(t, view, "展开右侧边栏", false)
			chooseNativeWorkspaceFiles(t, view)
			requireNativeWorkspaceText(t, view, "hero-sidebar.txt", true)
			clickNativeWorkspace(t, view, "hero-sidebar.txt")
			requireNativeWorkspaceText(t, view, "workspace content", true)
			readingShot(t, view, "hero-sidebar-"+name)
			clickNativeWorkspace(t, view, "收起右侧边栏")
			requireNativeWorkspaceText(t, view, "展开右侧边栏", true)
			if a.sessionID != id || a.composerDraftText() != "draft stays" {
				t.Fatal("browsing the workspace changed the active Session or draft")
			}
		})
	}
}
