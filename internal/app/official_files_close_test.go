package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Open a file through the real workspace tree, keeping just the two tabs a
// user sees after selecting a file from a fresh Files page.
func fileCloseView(t *testing.T, width float32) *ui.Tester {
	t.Helper()
	previous := rightbarWidthPreference
	a := rightbarFixture(t)
	a.rightbar = rightbarDesktopState{}
	a.openRightbarRecord("files", "", false)
	a.transcript.set([]transcriptMessage{
		{ID: "u", Role: "user", Kind: "text", Text: "帮我看一下工作区里的文件。"},
	})
	rightbarWidthPreference = rightbarWidthState{px: width, set: true}
	t.Cleanup(func() { filesParity64Close(a); rightbarWidthPreference = previous })
	writeFiles(t, a.project.Path, map[string]string{
		"ops/claim.ps1":  strings.Repeat("$items = Get-ChildItem -LiteralPath $root\nforeach ($item in $items) {\n    Write-Output $item.Name\n}\n\n", 10),
		"ops/status.ps1": "Write-Output 'ready'",
	})
	v := ui.NewTester(a.view, 1707, 1019)
	v.SetLocale("zh-CN")
	v.SetDark(true)
	v.SetScale(1.5)
	filesParity64ClickRow(t, v, "ops")
	filesParity64ClickRow(t, v, "claim.ps1")
	v.Frame()
	return v
}

func TestFilesCloseTreeTabFirst(t *testing.T) {
	v := fileCloseView(t, 720)
	if _, ok := v.AccessByRole(ui.RoleGroup, "文件导航"); !ok {
		t.Fatalf("wide preview did not show the tree: %q", v.Texts())
	}
	clickNativeWorkspace(t, v, "关闭标签页 · 文件")
	v.Frame()
	filesParity64SavePNG(t, v, "files-tab-closed.png")
	if _, ok := v.AccessByRole(ui.RoleGroup, "文件导航"); ok || !v.HasText("Write-Output $item.Name") || !v.HasText("显示文件树") {
		t.Errorf("closing Files should leave only the document: %q", v.Texts())
	}
	clickNativeWorkspace(t, v, "关闭标签页 · claim.ps1")
	v.Frame()
	if v.HasText("收起右侧边栏") || !v.HasText("展开右侧边栏") {
		t.Error("closing the last document left the sidebar open")
	}
}

func TestFilesCloseDocumentTabFirst(t *testing.T) {
	v := fileCloseView(t, 569)
	filesParity64SavePNG(t, v, "file-opened.png")
	if _, ok := v.AccessByRole(ui.RoleGroup, "文件导航"); ok {
		t.Error("a narrow preview opened a second tree and squeezed the code")
	}
	clickNativeWorkspace(t, v, "关闭标签页 · claim.ps1")
	v.Frame()
	filesParity64SavePNG(t, v, "document-tab-closed.png")
	if v.HasText("Write-Output $item.Name") || v.HasText("关闭标签页 · claim.ps1") || !filesParity64HasRow(v, "status.ps1") {
		t.Fatalf("closing the document did not return to the expanded directory: %q", v.Texts())
	}
	clickNativeWorkspace(t, v, "关闭标签页 · 文件")
	v.Frame()
	if v.HasText("收起右侧边栏") || !v.HasText("展开右侧边栏") {
		t.Error("closing the last Files page left the sidebar open")
	}
}

func TestFilesCloseTreeChoiceSurvivesReopen(t *testing.T) {
	v := fileCloseView(t, 720)
	clickNativeWorkspace(t, v, "隐藏文件树")
	v.Frame()
	if v.HasText("文件导航") || !v.HasText("显示文件树") {
		t.Fatal("the tree toggle did not hide the navigator")
	}
	clickNativeWorkspace(t, v, "文件")
	v.Frame()
	filesParity64ClickRow(t, v, "status.ps1")
	v.Frame()
	if v.HasText("文件导航") || !v.HasText("Write-Output 'ready'") {
		t.Errorf("picking a second file overrode the hidden tree: %q", v.Texts())
	}
	clickNativeWorkspace(t, v, "收起右侧边栏")
	v.Frame()
	if !v.HasText("展开右侧边栏") || v.HasText("Write-Output 'ready'") {
		t.Fatal("collapse did not hide the preview")
	}
	clickNativeWorkspace(t, v, "展开右侧边栏")
	v.Frame()
	if !v.HasText("Write-Output 'ready'") || !v.HasText("显示文件树") {
		t.Fatal("reopening did not restore just the selected document")
	}
}

func TestFilesCloseInlineControls(t *testing.T) {
	for _, tc := range []struct {
		name             string
		width            float32
		fullscreen, push bool
	}{
		{"fill", 320, false, false},
		{"overlay", 480, false, false},
		{"beside", 569, false, true},
		{"fullscreen", 700, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := fileCloseView(t, tc.width)
			if tc.fullscreen {
				v.SetSize(700, 720)
				requireNativeWorkspaceText(t, v, "右侧边栏全屏", true)
			}
			clickNativeWorkspace(t, v, "显示文件树")
			v.Frame()
			nav, found := v.AccessByRole(ui.RoleGroup, "文件导航")
			closeTree, ok := v.Find("收起文件树")
			if !found || !ok || closeTree.X < nav.Bounds.X || closeTree.X+closeTree.W > nav.Bounds.X+nav.Bounds.W || closeTree.W < 24 || closeTree.H < 24 {
				t.Fatalf("unreachable close button: tree=%+v button=%+v", nav.Bounds, closeTree)
			}
			if tc.push && nav.Bounds.Y+nav.Bounds.H > 1019-7 {
				t.Errorf("navigator bottom clipped: y=%v height=%v within 1019", nav.Bounds.Y, nav.Bounds.H)
			}
			if tc.name == "beside" || tc.fullscreen {
				filesParity64SavePNG(t, v, tc.name+"-tree.png")
			}
			clickNativeWorkspace(t, v, "收起文件树")
			v.Frame()
			if v.HasText("文件导航") || !v.HasText("Write-Output $item.Name") || !v.HasText("关闭标签页 · 文件") {
				t.Fatal("closing the embedded tree did not keep both tabs and the full preview")
			}
			clickNativeWorkspace(t, v, "显示文件树")
			filesParity64ClickRow(t, v, "status.ps1")
			v.Frame()
			if !v.HasText("Write-Output 'ready'") || v.HasText("文件导航") != tc.push {
				t.Fatalf("selecting a file did not expose its contents: tree=%v want=%v", v.HasText("文件导航"), tc.push)
			}
			clickNativeWorkspace(t, v, "关闭预览")
			v.Frame()
			if v.HasText("关闭预览") || v.HasText("关闭标签页 · status.ps1") || !filesParity64HasRow(v, "claim.ps1") {
				t.Fatal("close preview did not leave the expanded Files page")
			}
		})
	}
}

func TestFilesCloseLongPathAtMinimumWidth(t *testing.T) {
	previous := rightbarWidthPreference
	a := rightbarFixture(t)
	a.rightbar = rightbarDesktopState{}
	a.openRightbarRecord("files", "", false)
	rightbarWidthPreference = rightbarWidthState{px: rightbarMinWidth, set: true}
	t.Cleanup(func() { filesParity64Close(a); rightbarWidthPreference = previous })
	const name = "工作区状态说明和本周更新记录-2026-12-14-release-notes-for-the-desktop-client.txt"
	writeFiles(t, a.project.Path, map[string]string{name: "Long path preview"})
	v := ui.NewTester(a.view, 1280, 720)
	v.SetLocale("zh-CN")
	filesParity64ClickRow(t, v, name)
	v.Frame()
	requireNativeWorkspaceText(t, v, "Long path preview", true)
	for _, button := range []string{"关闭预览", "显示文件树"} {
		bounds, found := v.Find(button)
		if !found || bounds.W < 24 || bounds.X < 1280-rightbarMinWidth || bounds.X+bounds.W > 1280 {
			t.Fatalf("%s obstructed by a long path: %+v", button, bounds)
		}
	}
	filesParity64SavePNG(t, v, "long-path.png")
	closeTab, ok := v.Find("关闭标签页 · " + name)
	add, addOK := v.Find("新标签页")
	if !ok || !addOK || closeTab.W < 24 || closeTab.X+closeTab.W > add.X {
		t.Fatalf("long filename pushed close outside the strip: close=%+v add=%+v", closeTab, add)
	}
	v.ClickAt(closeTab.X+closeTab.W/2, closeTab.Y+closeTab.H/2)
	v.Frame()
	if v.HasText("关闭预览") || !filesParity64HasRow(v, name) {
		t.Fatal("clicking the long filename tab close did not return to Files")
	}
	filesParity64ClickRow(t, v, name)
	v.Frame()
	clickNativeWorkspace(t, v, "显示文件树")
	clickNativeWorkspace(t, v, "关闭预览")
	v.Frame()
	if !filesParity64HasRow(v, name) || v.HasText("关闭预览") || v.HasText("文件导航") {
		t.Fatal("closing a preview with a covering tree must return to the Files page")
	}
}

func TestFilesCloseCommandLastTab(t *testing.T) {
	a := rightbarFixture(t)
	a.rightbar = rightbarDesktopState{}
	tab := a.openRightbarRecord("files", "", false)
	v := ui.NewTester(a.view, 1448, 800)
	v.SetLocale("zh-CN")
	t.Cleanup(func() { filesParity64Close(a) })
	clickNativeWorkspace(t, v, "文件")
	s := a.nativeSidebarRightService()
	target := s.commandTarget(nil)
	if target["tabId"] != tab.id {
		t.Fatalf("wrong command target: %v", target)
	}
	if outcome, err := s.closeTarget(target); err != nil || outcome != "closed" {
		t.Fatalf("close command: %s, %v", outcome, err)
	}
	v.Frame()
	if a.rightbarPaneOpen() || len(a.rightbarPanel().tabs) != 0 || v.HasText("收起右侧边栏") {
		t.Fatalf("closing the final tab via command reopened the dock: %q", v.Texts())
	}
}

func TestFilesCloseReportedPanel(t *testing.T) {
	for _, action := range []string{"button", "shortcut"} {
		t.Run(action, func(t *testing.T) {
			a := rightbarFixture(t)
			a.nativeSidebarRightSetExpanded(false)
			a.reportNativeRightbarPresentation(true, true, false)
			v := ui.NewTester(a.view, 1600, 800)
			v.SetLocale("zh-CN")
			t.Cleanup(func() { filesParity64Close(a) })
			requireNativeWorkspaceText(t, v, "收起右侧边栏", true)
			if action == "button" {
				clickNativeWorkspace(t, v, "收起右侧边栏")
			} else {
				v.KeyAt(ui.Cmd|ui.Alt, ui.KeyB)
			}
			v.Frame()
			if a.rightbarPaneOpen() || a.rightbarPanel().dock.Expanded() || v.HasText("收起右侧边栏") {
				t.Fatal("visible panel stayed open when its last layout report differed from the dock")
			}
			v.KeyAt(ui.Cmd|ui.Alt, ui.KeyB)
			v.Frame()
			requireNativeWorkspaceText(t, v, "notes.md", true)
		})
	}
}
