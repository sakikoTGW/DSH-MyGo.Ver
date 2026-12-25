package app

import (
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// rectsIntersect reports whether two boxes share any area.
func rectsIntersect(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// TestSessionPanelContentTopFollowsHeader pins the overlay's containing top to
// the header the Chat view renders: the titled 76px header, and the blank
// Session's 40px title row (ConversationRoot.module.css:17-45).
func TestSessionPanelContentTopFollowsHeader(t *testing.T) {
	a := nativeViewFixture()
	if got := a.sessionPanelContentTop(); got != sessionPanelHeaderHeight {
		t.Fatalf("titled Session content top = %v, want the 76px header", got)
	}
	a.transcript.set(nil)
	if got := a.sessionPanelContentTop(); got != sessionPanelBlankHeaderHeight {
		t.Fatalf("blank Session content top = %v, want the 40px title row", got)
	}
}

// The card should sit immediately below the utilities while leaving them clickable.
func TestSessionPanelOverlayClearsHeaderToggle(t *testing.T) {
	a := nativeViewFixture()
	a.sessionID = "session-panel-geometry"
	a.sessionPanel = sessionPanelState{session: a.sessionID, overlay: true}

	view := ui.NewTester(a.view, 1170, 838)
	toggle, ok := view.Find("隐藏会话面板")
	if !ok {
		t.Fatalf("header session-panel toggle missing: %v", view.Texts())
	}
	panel, ok := view.Find("会话面板")
	if !ok {
		t.Fatalf("overlay panel missing while open: %v", view.Texts())
	}
	t.Logf("toggle=%+v panel=%+v", toggle, panel)
	if toggle.W != 28 || toggle.H != 28 {
		t.Fatalf("toggle = %+v, want the official 28x28 header control", toggle)
	}
	if rectsIntersect(panel, toggle) {
		t.Fatalf("overlay %+v covers the header toggle %+v; the panel must start below the header", panel, toggle)
	}
	if gap := panel.Y - toggle.Y - toggle.H; gap < 4 || gap > 10 {
		t.Fatalf("overlay gap from toggle = %v, want 4..10", gap)
	}
	// The bug was a pointer press that landed on the panel: a real click must
	// reach the toggle and close the overlay.
	if err := view.Click("隐藏会话面板"); err != nil {
		t.Fatalf("pointer press cannot reach the header toggle: %v", err)
	}
	view.Frame()
	if _, open := view.Find("会话面板"); open {
		t.Fatal("the overlay stayed open after its toggle was pressed")
	}
}

func TestSessionPanelDockFollowsRightbar(t *testing.T) {
	oldWidth, oldDrag := rightbarWidthPreference, rightbarDragState
	t.Cleanup(func() { rightbarWidthPreference, rightbarDragState = oldWidth, oldDrag })
	rightbarWidthPreference = rightbarWidthState{px: 570, set: true}
	rightbarDragState = rightbarDrag{}
	a := nativeViewFixture()
	const frame = 2000
	view := ui.NewTester(a.view, frame, 960)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	check := func(wantWidth float32) {
		t.Helper()
		view.Frame()
		panel, ok := view.Find("会话面板")
		if ok != (wantWidth > 0) || ok && panel.W != wantWidth {
			t.Fatalf("panel = %+v visible=%v, want width %v, rightbar=%+v", panel, ok, wantWidth, rightbarWidthPreference)
		}
		if ok && wantWidth >= sessionPanelMinWidth {
			composer, found := view.Find("消息")
			if !found || composer.X+composer.W > panel.X {
				t.Fatalf("docked card %+v does not leave the composer clear: %+v", panel, composer)
			}
		}
		if ok && wantWidth == sessionPanelOverlayW {
			if chat, found := view.Find("会话内容"); !found || rectsIntersect(chat, panel) {
				t.Fatalf("manual panel %+v covers messages in %+v", panel, chat)
			}
		}
	}
	click("显示会话面板")
	check(sessionPanelMaxWidth)
	click("展开右侧边栏")
	check(0)
	before, _ := view.Find("消息")
	click("显示会话面板")
	check(sessionPanelOverlayW)
	if after, ok := view.Find("消息"); !ok || before != after {
		t.Fatalf("composer moved when opening a temporary card: %+v -> %+v", before, after)
	}
	click("隐藏会话面板")
	check(0)
	drag := func(width float32) {
		view.Press(frame-rightbarWidthPreference.px, 450)
		view.Move(frame-width, 450)
		view.Release(frame-width, 450)
	}
	drag(360)
	check(sessionPanelMinWidth)
	drag(570)
	check(0)
	drag(360)
	check(sessionPanelMinWidth)
}

func TestSessionPanelEnvironmentUsesActiveSession(t *testing.T) {
	a := nativeViewFixture()
	a.sessions = []dsh.Session{{ID: "other", CWD: "other-folder"}, {ID: a.sessionID, CWD: a.project.Path + `\子目录`}}
	a.sessionMeta.ModelSelection = &sessionModelSelection{Next: &sessionSelectedModel{Model: "Panel-Test-Model"}}
	a.sessionMeta.PermissionPreset = "workspace-write"
	a.sessionMeta.toolTurns = map[string]int{"edit-1": 3}
	a.sessionMetas = map[string]*sessionMeta{a.sessionID: &a.sessionMeta}
	view := ui.NewTester(a.view, 1170, 838)
	if err := view.Click("显示会话面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	panel, ok := view.Find("会话面板")
	if !ok {
		t.Fatal("missing session panel")
	}
	for _, label := range []string{"子目录", "模型", "权限", "第 3 轮改动"} {
		if box, exists := view.Find(label); !exists || !rectsIntersect(box, panel) {
			t.Fatalf("missing %q inside panel %+v (bounds %+v), texts: %v", label, panel, box, view.Texts())
		}
	}
	if err := view.Click("第 3 轮改动"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.Find("会话面板"); ok || a.activeTab != "changes" || a.reviewState().Turn != 3 {
		t.Fatalf("open=%v, tab=%q, review=%+v", ok, a.activeTab, a.reviewState())
	}
}

func TestSessionPanelReadingWhileOpen(t *testing.T) {
	a := readingDesktop(t, readingMessages(60))
	view := ui.NewTester(a.view, 858, 800)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("显示会话面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !a.timeline.AtEnd() {
		t.Fatal("opening the panel lost the end of the chat")
	}
	scrollReading(t, view, -1600)
	if _, ok := view.Find("会话面板"); !ok || a.timeline.AtEnd() {
		t.Fatal("unable to scroll up beside the panel")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if _, ok := view.Find("会话面板"); ok || a.timeline.AtEnd() {
		t.Fatal("dismissing the panel lost the reading position")
	}
}
