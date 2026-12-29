package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Drive the in-process surface with its own clock. Include a pause after
// crossing the drag threshold so hover-only action targets can be rebuilt.
func dragChatTo(t *testing.T, view *ui.Tester, x, y, tx, ty float32) {
	t.Helper()
	dragChatFrames(t, view, x, y, tx, ty, false)
}

func dragChatFrames(t *testing.T, view *ui.Tester, x, y, tx, ty float32, capture bool) {
	t.Helper()
	view.Move(x, y)
	view.Frame()
	if capture {
		readingShot(t, view, "drag-00")
	}
	view.Press(x, y)
	view.Advance(30 * time.Millisecond)
	view.Move(x+8, y)
	for i := 1; i <= 12; i++ {
		view.Advance(20 * time.Millisecond)
		f := float32(i) / 12
		view.Move(x+8+(tx-x-8)*f, y+(ty-y)*f)
		if capture {
			readingShot(t, view, fmt.Sprintf("drag-%02d", i))
		}
	}
	view.Frame()
}

func TestChatDragMessageIntoDraft(t *testing.T) {
	for _, width := range []int{1024, 420} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := readingDesktop(t, dragExampleMessages())
			a.sessionTitle = "核对发布材料"
			s := a.localShelf()
			t.Cleanup(s.dispose)
			const draft = "按这条建议改一下封面。"
			a.setComposerDraftText(draft)
			view := readingView(a, width, 760)
			view.SetClipboard("不改剪贴板")
			var source ui.Rect
			for _, button := range view.AccessAll() {
				if button.Role == ui.RoleButton && button.Name == "复制" && button.Bounds.X < float32(width)/2 {
					source = button.Bounds
				}
			}
			if source.W == 0 {
				t.Fatalf("missing assistant copy control: %v", view.Texts())
			}
			x, y := source.X+source.W/2, source.Y+source.H/2
			tx, ty := shelfTestCenter(t, view, "消息")
			dragChatTo(t, view, x, y, tx, ty)
			readingShot(t, view, fmt.Sprintf("draft-%d", width))
			if !view.HasText("松开放入草稿") || a.composerDraftText() != draft {
				t.Fatalf("wrong hover: %q %v", a.draft, view.Texts())
			}
			view.Key(0, ui.KeyEscape)
			view.Release(tx, ty)
			view.Frame()
			if a.composerDraftText() != draft || view.HasText("松开放入草稿") || len(s.book.Items) != 0 {
				t.Fatal("cancel performed an action")
			}
			dragChatFrames(t, view, x, y, tx, ty, width == 420)
			view.Release(tx, ty)
			view.Frame()
			if width == 420 {
				readingShot(t, view, "drag-13")
			}
			readingShot(t, view, fmt.Sprintf("inserted-%d", width))
			editor, editorOK := view.Find("消息")
			send, sendOK := view.Find("发送消息 · Ctrl+Enter")
			// The button row is independently inset from the same card. The
			// editor must wrap before its right padding, including after a drop.
			wantRight := send.X + send.W + composerRowSidePad - composerDraftRightPad
			if !editorOK || !sendOK || editor.X+editor.W != wantRight {
				t.Fatalf("draft extends to %v, want %v (editor %+v, send %+v)", editor.X+editor.W, wantRight, editor, send)
			}
			if !strings.HasPrefix(a.composerDraftText(), draft) || strings.Count(a.draft, "主体保持在画面中央") != 1 || view.Clipboard() != "不改剪贴板" || len(s.book.Items) != 0 || view.HasText("松开放入草稿") {
				t.Fatalf("gesture copied, stored or inserted incorrectly: %q, %q", a.draft, view.Clipboard())
			}
			a.composerDraftDocument().Undo()
			if a.composerDraftText() != draft {
				t.Fatal("one undo should restore the original draft")
			}
		})
	}
}

func TestChatDragSidebarWholeRow(t *testing.T) {
	for _, right := range []bool{false, true} {
		s := shelfDesktopFixture(t)
		a := s.app
		a.setComposerDraftText("保留开头")
		session := dsh.Session{ID: a.sessionID, Title: "核对发布材料"}
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Background(c.Theme().Background).Padding(12).Gap(18).Children(func() {
				a.composerAttachmentIntake(c, c.Root())
				ui.Column(c).Width(290).Children(func() { a.workspaceSession(c, a.project.Path, session) })
				ui.Row(c).Children(func() {
					a.copyMessageAction(c, transcriptMessage{ID: "a", Role: "assistant", Text: "附件已更新"}, 16)
				})
			})
		}, 360, 220)
		view.SetLocale("zh-CN")
		view.Frame()
		r, ok := view.AccessByRole(ui.RoleTreeItem, session.Title)
		if !ok {
			t.Fatal(view.Texts())
		}
		x, y := shelfTestCenter(t, view, "暂存消息")
		tx, ty := r.Bounds.X+5, r.Bounds.Y+r.Bounds.H/2
		if right {
			tx = r.Bounds.X + r.Bounds.W - 6
		}
		dragChatTo(t, view, x, y, tx, ty)
		over, ok := view.AccessByRole(ui.RoleTreeItem, session.Title)
		if !ok || over.Description != "松开后引用到草稿" || over.Bounds != r.Bounds || view.HasText("引用到草稿") || view.HasText(over.Description) {
			t.Fatalf("the whole row should accept a quick drop without an inline instruction: %+v %v", over, view.Texts())
		}
		view.Release(tx, ty)
		view.Frame()
		if strings.Count(a.composerDraftText(), "附件已更新") != 1 || !strings.Contains(a.draft, a.sessionTitle) || !strings.HasPrefix(a.draft, "保留开头") || len(s.book.Items) != 0 {
			t.Fatalf("wrong destination or action: %q", a.draft)
		}
	}
}

func TestChatDragNewDraftLocalFiles(t *testing.T) {
	a := readingDesktop(t, nil)
	a.sessionID = ""
	_, paths := writeComposerTestFiles(t, "导出清单.pdf", "尺寸表.csv")
	a.setComposerDraftText("请检查这两份材料")
	view := newComposerTester(a, 720, 560)
	view.Frame()
	if !view.DropFiles(200, 150, paths...) {
		t.Fatal("no drop target")
	}
	view.Frame()
	if refs := a.composerDraftReferences(); len(refs) != 2 || refs[0].ID != paths[0] || refs[1].ID != paths[1] || a.opening || a.sessionID != "" || a.notice != "" {
		t.Fatalf("local files should not require an open session: %v %q", refs, a.notice)
	}
	a.composerDraftDocument().Undo()
	if a.composerDraftText() != "请检查这两份材料" {
		t.Fatal("undo lost draft")
	}
}

func dragExampleMessages() []dsh.Message {
	return []dsh.Message{
		{ID: "1", Role: "user", Text: "准备发版了，帮我检查一下导出的图片。"},
		{ID: "2", Role: "assistant", Text: "海报和预览图都可以用。封面是正方形，放到横版卡片里会裁掉上下两端。"},
		{ID: "3", Role: "user", Text: "封面怎么改才能保留完整的图标？"},
		{ID: "4", Role: "assistant", Text: "把画布改成 2∶1，主体保持在画面中央，向左右延展背景。这样也能给标题留出空间。"},
	}
}

func TestChatDragFileHint(t *testing.T) {
	a := readingDesktop(t, dragExampleMessages())
	a.sessionTitle = "核对发布材料"
	view := readingView(a, 980, 680)
	for i := 1; i <= 5; i++ {
		view.Advance(time.Millisecond * 20)
		view.DragFilesOver(float32(i*80), float32(i*55))
	}
	view.Frame()
	readingShot(t, view, "files")
	title, _ := attachmentdrop.Chinese().DropOverlay(true, attachmentdrop.DefaultLimits())
	if !view.HasText(title) {
		t.Fatal(view.Texts())
	}
	a.sending[a.sessionID] = true
	view.Frame()
	_, paths := writeComposerTestFiles(t, "清单.txt")
	reason := "当前无法添加附件，请稍后再试"
	if !view.HasText(reason) || view.HasText(title) {
		t.Fatal(view.Texts())
	}
	view.DropFiles(400, 275, paths...)
	if len(a.composerDraftReferences()) != 0 || a.notice != reason || a.composerDrag.Active() {
		t.Fatalf("locked draft changed or lost its reason: %q %q", a.draft, a.notice)
	}
	a.sending[a.sessionID] = false
	view.DragFilesOver(120, 120)
	a.readOnlySession = true
	view.Frame()
	if a.composerDrag.Active() || view.HasText(title) || view.DropFiles(120, 120, paths...) {
		t.Fatal("read-only view kept the drop target")
	}
}

func TestChatDragNewDraftMixedFiles(t *testing.T) {
	a := readingDesktop(t, nil)
	client, log := composerWireBridge(t)
	a.client, a.runtimes[a.project.Path].client = client, client
	updates := composerAsync65(t, a)
	if !a.activateComposerSession("", false) {
		t.Fatal(a.notice)
	}
	a.sessionID = ""
	a.setComposerDraftText("我写到这里")
	_, paths := writeComposerTestFiles(t, "清单.md", "预览.png")
	stubComposerAttachments(t, nil, "test-image")
	a.addComposerFiles(nil, paths)
	timeout := time.After(5 * time.Second)
	for a.opening {
		select {
		case fn := <-updates:
			fn()
		case <-timeout:
			t.Fatal("timed out waiting for draft")
		}
	}
	files := a.composerFiles[a.sessionID]
	if a.sessionID != "composer-created" || len(files) != 1 || files[0].ReceiptID != "test-image" || len(a.composerDraftReferences()) != 1 || !strings.HasPrefix(a.composerDraftText(), "我写到这里") {
		t.Fatalf("wrong new draft %q %q %v %q", a.sessionID, a.draft, files, a.notice)
	}
	a.addComposerFiles(nil, paths[1:])
	if a.notice != "图片已在草稿中" || len(a.composerFiles[a.sessionID]) != 1 {
		t.Fatal(a.notice)
	}
	a.addComposerFiles(nil, []string{paths[1], paths[0] + ".missing"})
	if !strings.Contains(a.notice, ".missing") {
		t.Fatalf("duplicate hid a missing file: %q", a.notice)
	}
	wire, err := os.ReadFile(log)
	if err != nil || strings.Count(string(wire), `"op":"create"`) != 1 || strings.Contains(string(wire), `"op":"send"`) {
		t.Fatalf("unexpected bridge operations: %v %s", err, wire)
	}
}

func TestChatDragToDifferentConversation(t *testing.T) {
	a := readingDesktop(t, dragExampleMessages())
	a.sidebarCollapsed, a.welcomeDismissed = false, true
	a.sessionTitle = "核对发布材料"
	a.setComposerDraftText("保留当前草稿")
	a.sessions = []dsh.Session{{ID: a.sessionID, Title: a.sessionTitle}, {ID: "other", Title: "准备发布文案"}}
	a.workspaceSessions[a.project.Path] = a.sessions
	s := a.localShelf()
	t.Cleanup(s.dispose)
	view := ui.NewTester(a.view, 1150, 720)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Frame()
	target, ok := view.AccessByRole(ui.RoleTreeItem, "准备发布文案")
	if !ok {
		t.Fatalf("missing destination: %v", view.Texts())
	}
	var source ui.Rect
	for _, b := range view.AccessAll() {
		if b.Role == ui.RoleButton && b.Name == "复制" && b.Bounds.X < 600 {
			source = b.Bounds
		}
	}
	if source.W == 0 {
		t.Fatalf("missing copy control: %v", view.Texts())
	}
	tx, ty := target.Bounds.X+target.Bounds.W-8, target.Bounds.Y+target.Bounds.H/2
	dragChatTo(t, view, source.X+source.W/2, source.Y+source.H/2, tx, ty)
	readingShot(t, view, "sidebar")
	const hint = "松开后引用到草稿"
	if view.HasText(hint) || view.HasText("引用到草稿") || view.HasText("松开放入草稿") || view.HasText("存为提示词") {
		t.Fatalf("ambiguous destination: %v", view.Texts())
	}
	view.Advance(sidebarQuoteDelay)
	readingShot(t, view, "sidebar-pause")
	tip, ok := view.Find(hint)
	if !ok || tip.X < target.Bounds.X+target.Bounds.W || tip.X+tip.W > 1150 || tip.Y < target.Bounds.Y || tip.Y+tip.H > target.Bounds.Y+target.Bounds.H {
		t.Fatalf("expected an unobtrusive hint outside the sidebar, got %+v by %+v", tip, target.Bounds)
	}
	view.Key(0, ui.KeyEscape)
	view.Release(tx, ty)
	view.Frame()
	if a.opening || a.sessionID != "reading" || a.composerDraftText() != "保留当前草稿" || view.HasText(hint) || view.HasText("引用到草稿") {
		t.Fatalf("cancelling changed the conversation or draft: %v %q %q %v", a.opening, a.sessionID, a.composerDraftText(), view.Texts())
	}
	a.settings.theme = "light"
	defer func() {
		a.settings.theme = "dark"
		view.Frame()
	}()
	view.Move(830, 202)
	view.Frame()
	dragChatTo(t, view, source.X+source.W/2, source.Y+source.H/2, tx, ty)
	readingShot(t, view, "sidebar-light")
	view.Key(0, ui.KeyEscape)
	view.Release(tx, ty)
	view.Frame()
	view.DragFilesOver(830, 202)
	view.Advance(30 * time.Millisecond)
	view.DragFilesOver(550, 422)
	view.Frame()
	readingShot(t, view, "files-light")
	view.DragFilesLeave()
	if a.composerDrag.Active() || a.composerDraftText() != "保留当前草稿" {
		t.Fatal("leaving the window edited the draft or kept the cue")
	}
}

func TestChatDragQuoteBlocked(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	a.setComposerDraftText("保留这份草稿")
	session := dsh.Session{ID: "archived", Title: "上周的发布计划"}
	a.archivedSessions = map[string]bool{session.ID: true}
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(12).Gap(60).Children(func() {
			a.composerAttachmentIntake(c, c.Root())
			a.workspaceSession(c, a.project.Path, session)
			ui.Row(c).Children(func() {
				a.copyMessageAction(c, transcriptMessage{ID: "a", Role: "assistant", Text: "只供参考"}, 16)
			})
		})
	}, 320, 210)
	v.SetLocale("zh-CN")
	v.Frame()
	r, ok := v.AccessByRole(ui.RoleTreeItem, session.Title)
	if !ok {
		t.Fatal(v.Texts())
	}
	tx, ty := r.Bounds.X+20, r.Bounds.Y+r.Bounds.H/2
	x, y := shelfTestCenter(t, v, "暂存消息")
	dragChatTo(t, v, x, y, tx, ty)
	v.Advance(sidebarQuoteDelay)
	const reason = "此会话不可编辑"
	tip, ok := v.Find(reason)
	if !ok || tip.Y < r.Bounds.Y+r.Bounds.H || tip.X < 0 || tip.X+tip.W > 320 {
		t.Fatalf("unavailable destination hint covers target or is clipped: %+v by %+v", tip, r.Bounds)
	}
	v.Release(tx, ty)
	v.Frame()
	if a.opening || a.notice != reason || a.composerDraftText() != "保留这份草稿" || v.HasText(reason) {
		t.Fatalf("drop on archived session: %q %q %v", a.notice, a.draft, v.Texts())
	}
}

func TestChatDragQuoteLongTitle(t *testing.T) {
	a := readingDesktop(t, dragExampleMessages())
	a.sidebarCollapsed, a.welcomeDismissed = false, true
	a.sidebarSetWidth(sidebarMinWidth)
	a.sessionTitle = "核对发布材料"
	const title = "准备发布文案和应用商店的预览图，核对最后一版"
	a.sessions = []dsh.Session{{ID: a.sessionID, Title: a.sessionTitle}, {ID: "other", Title: title, UpdatedAt: time.Now().Add(-time.Hour).UnixMilli()}}
	a.workspaceSessions[a.project.Path] = a.sessions
	s := a.localShelf()
	t.Cleanup(s.dispose)
	view := ui.NewTester(a.view, 1030, 650)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Frame()
	target, ok := view.AccessByRole(ui.RoleTreeItem, title)
	if !ok {
		t.Fatal(view.Texts())
	}
	x, y := shelfTestCenter(t, view, "暂存消息")
	tx, ty := target.Bounds.X+target.Bounds.W/2, target.Bounds.Y+target.Bounds.H/2
	dragChatTo(t, view, x, y, tx, ty)
	readingShot(t, view, "sidebar-long")
	const hint = "松开后引用到草稿"
	hover, ok := view.AccessByRole(ui.RoleTreeItem, title)
	if !ok || hover.Description != hint || hover.Bounds != target.Bounds || view.HasText(hint) || view.HasText("引用到草稿") || view.HasText("会话选项") {
		t.Fatalf("title or actions changed on drag: %+v / %+v %v", hover, target, view.Texts())
	}
	view.Advance(sidebarQuoteDelay)
	if !view.HasText(hint) {
		t.Fatal("missing delayed hint")
	}
	view.Move(tx, ty+34)
	view.Frame()
	if view.HasText(hint) {
		t.Fatal("previous hint followed the pointer to another row")
	}
	view.Move(tx, ty)
	view.Frame()
	if view.HasText(hint) {
		t.Fatal("returning to a row should restart the dwell")
	}
	view.Key(0, ui.KeyEscape)
	view.Release(tx, ty)
	view.Advance(time.Second)
	if view.HasText(hint) || a.opening || a.composerDraftText() != "" {
		t.Fatal("stale hint or quote after cancelling")
	}
}
