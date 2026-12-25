package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func resetWindowChromeForNoticeTest(t *testing.T) {
	t.Helper()
	// windowChrome owns a mutex; reset fields under the lock instead of copying
	// the struct (go vet's copylocks).
	shellWindow.mu.Lock()
	tray := shellWindow.tray
	quitConfirmed, quitPending, hidePending := shellWindow.quitConfirmed, shellWindow.quitPending, shellWindow.hidePending
	stateDir, acknowledged := shellWindow.backgroundStateDir, shellWindow.backgroundAcknowledged
	quitEpoch, exclusiveQuit := shellWindow.quitEpoch, shellWindow.exclusiveQuit
	shellWindow.tray = nil
	shellWindow.quitConfirmed, shellWindow.quitPending, shellWindow.hidePending = false, false, false
	shellWindow.backgroundStateDir, shellWindow.backgroundAcknowledged = "", false
	shellWindow.quitEpoch, shellWindow.exclusiveQuit = 0, false
	shellWindow.mu.Unlock()
	t.Cleanup(func() {
		shellWindow.mu.Lock()
		shellWindow.tray = tray
		shellWindow.quitConfirmed, shellWindow.quitPending, shellWindow.hidePending = quitConfirmed, quitPending, hidePending
		shellWindow.backgroundStateDir, shellWindow.backgroundAcknowledged = stateDir, acknowledged
		shellWindow.quitEpoch, shellWindow.exclusiveQuit = quitEpoch, exclusiveQuit
		shellWindow.mu.Unlock()
	})
}

func TestBackgroundNoticeCancelLeavesWindowAndMarkerUntouched(t *testing.T) {
	resetWindowChromeForNoticeTest(t)
	dir := t.TempDir()
	if !shellWindow.beginBackgroundNotice(dir) {
		t.Fatal("first hide did not open the notice")
	}
	if open, gotDir := shellWindow.backgroundNotice(); !open || gotDir != dir {
		t.Fatalf("notice snapshot = open %v dir %q, want true and %q", open, gotDir, dir)
	}
	if shellWindow.beginBackgroundNotice(dir) {
		t.Fatal("repeated close stacked a second notice")
	}
	if !shellWindow.cancelBackgroundNotice() {
		t.Fatal("cancel did not close the notice")
	}
	if shellWindow.backgroundDone(dir) {
		t.Fatal("cancel recorded an acknowledgement")
	}
	if _, err := os.Stat(backgroundCloseMarker(dir)); !os.IsNotExist(err) {
		t.Fatalf("cancel created marker: %v", err)
	}
}

func TestBackgroundNoticeThemedDialogEscCancels(t *testing.T) {
	resetWindowChromeForNoticeTest(t)
	dir := t.TempDir()
	if !shellWindow.beginBackgroundNotice(dir) {
		t.Fatal("notice did not open")
	}
	a := &desktop{settings: settingsState{locale: "zh-CN"}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.backgroundNoticeView(c)
	}, 640, 420)
	view.SetLocale("zh-CN")
	if !view.HasText("正在运行的任务不会中断") {
		t.Fatalf("notice body missing: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "确认"); !ok {
		t.Fatalf("notice confirm missing: %v", view.AccessAll())
	}
	view.Key(0, ui.KeyEscape)
	if open, _ := shellWindow.backgroundNotice(); open {
		t.Fatal("Escape left the notice open")
	}
	if shellWindow.backgroundDone(dir) {
		t.Fatal("Escape acknowledged the notice")
	}
	if _, err := os.Stat(backgroundCloseMarker(dir)); !os.IsNotExist(err) {
		t.Fatalf("Escape created marker: %v", err)
	}
}

func TestBackgroundNoticeConfirmWritesMarkerOnceAndPreservesWork(t *testing.T) {
	resetWindowChromeForNoticeTest(t)
	dir := t.TempDir()
	if !shellWindow.beginBackgroundNotice(dir) {
		t.Fatal("notice did not open")
	}
	a := &desktop{
		settings: settingsState{locale: "zh-CN"},
		running:  map[string]bool{"chat": true},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.backgroundNoticeView(c)
	}, 640, 420)
	view.SetLocale("zh-CN")
	if err := view.Click("确认"); err != nil {
		t.Fatal(err)
	}
	if open, _ := shellWindow.backgroundNotice(); open {
		t.Fatal("confirmation left the notice open")
	}
	if !shellWindow.backgroundDone(dir) {
		t.Fatal("confirmation did not acknowledge the notice")
	}
	if !a.running["chat"] {
		t.Fatal("confirming the notice interrupted running work")
	}
	if _, err := os.Stat(backgroundCloseMarker(dir)); err != nil {
		t.Fatalf("confirmation did not write marker: %v", err)
	}
	if shellWindow.beginBackgroundNotice(dir) {
		t.Fatal("confirmation allowed a second notice in the same run")
	}
}
