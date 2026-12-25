package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func composerIntakeFailureView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.installOfficialShortcuts(c)
		ui.Column(c).Fill().Children(func() {
			if a.notice != "" {
				a.noticeBanner(c)
			}
			ui.Button(c, "outside composer").OnClick(func() {})
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 900, 700)
}

func TestComposerPasteRemovedFileReportsFailureAndPreservesDraft(t *testing.T) {
	for _, route := range []string{"editor-key", "window-key", "window-command"} {
		t.Run(route, func(t *testing.T) {
			root, paths := writeComposerTestFiles(t, "已删除的报告.txt")
			stubComposerAttachments(t, paths, "must-not-upload")
			imageReads := 0
			composerClipboardImage = func() []byte { imageReads++; return nil }
			a := &desktop{sessionID: "s1", focusInput: true}
			a.project.Path = root
			a.setComposerDraftText("保留选中的正文")
			doc := a.composerDraftDocument()
			doc.SetSelection(2, 5)
			beforeAnchor, beforeCaret := doc.Selection()
			existing := &composerAttachment{Path: filepath.Join(root, "staged.png"), Name: "staged.png", ReceiptID: "ready-receipt"}
			a.composerFiles = map[string][]*composerAttachment{"s1": {existing}}
			view := composerIntakeFailureView(a)
			view.Frame()
			view.SetClipboardData(transfer.TextData("must not replace the selection"))
			if route != "editor-key" {
				if err := view.Click("outside composer"); err != nil {
					t.Fatal(err)
				}
			}

			// The file list was copied while the file existed; the file disappears
			// before the user pastes. Only this test-owned absolute path is removed.
			if err := os.Remove(paths[0]); err != nil {
				t.Fatal(err)
			}
			if route == "window-command" {
				view.Command("paste")
			} else {
				view.Key(ui.Cmd, ui.KeyV)
			}
			// Do not force a frame: window capture must request its own redraw.
			afterAnchor, afterCaret := doc.Selection()
			if a.draft != "保留选中的正文" || a.composerPromptText() != "保留选中的正文" || afterAnchor != beforeAnchor || afterCaret != beforeCaret {
				t.Errorf("failed file paste changed draft/selection: draft=%q prompt=%q selection=%d,%d", a.draft, a.composerPromptText(), afterAnchor, afterCaret)
			}
			if items := a.composerAttachmentList(); len(items) != 1 || items[0] != existing || items[0].ReceiptID != "ready-receipt" || items[0].Err != "" {
				t.Errorf("failed file paste changed existing attachments: %+v", items)
			}
			if len(a.composerDraftReferences()) != 0 {
				t.Error("failed file paste inserted a reference to the removed file")
			}
			if imageReads != 0 {
				t.Errorf("failed file paste fell through to bitmap clipboard: reads=%d", imageReads)
			}
			if !strings.Contains(a.notice, filepath.Base(paths[0])) || !view.HasText(a.notice) {
				t.Errorf("removed-file failure was not visible: notice=%q texts=%q", a.notice, view.Texts())
			}
		})
	}
}

func TestComposerRemovedFileWindowCommandRequestsRedraw(t *testing.T) {
	root, paths := writeComposerTestFiles(t, "已删除.txt")
	stubComposerAttachments(t, paths, "must-not-upload")
	a := &desktop{sessionID: "s1"}
	a.project.Path = root
	var view *ui.Tester
	var handled, pendingBefore, pendingAfter bool
	view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.SetKeyboardCapture(func(input ui.InputEvent) bool {
			if input.Kind != ui.InputCommand || input.Text != "paste" {
				return false
			}
			// Unlike key-down, this command enters capture without a queued
			// frame. Observe before Tester's unconditional settle can hide it.
			pendingBefore = view.FramePending()
			handled = a.captureComposerClipboard(c, input)
			pendingAfter = view.FramePending()
			return handled
		})
		if a.notice != "" {
			a.noticeBanner(c)
		} else {
			ui.Text(c, "outside composer")
		}
	}, 900, 120)
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	view.Command("paste")
	if !handled || pendingBefore || !pendingAfter {
		t.Errorf("failure-only paste must request its own frame: handled=%v pending before=%v after=%v", handled, pendingBefore, pendingAfter)
	}
	if !strings.Contains(a.notice, filepath.Base(paths[0])) || !view.HasText(a.notice) {
		t.Errorf("capture failure was not rendered: notice=%q texts=%q", a.notice, view.Texts())
	}
}

func TestComposerPasteMixedRemovedFileKeepsValidReference(t *testing.T) {
	for _, removedFirst := range []bool{true, false} {
		name := "removed-last"
		if removedFirst {
			name = "removed-first"
		}
		t.Run(name, func(t *testing.T) {
			root, paths := writeComposerTestFiles(t, "仍然有效.txt", "已删除.txt")
			clipboard := append([]string(nil), paths...)
			if removedFirst {
				clipboard[0], clipboard[1] = clipboard[1], clipboard[0]
			}
			stubComposerAttachments(t, clipboard, "must-not-upload")
			a := &desktop{sessionID: "s1", focusInput: true}
			a.project.Path = root
			a.setComposerDraftText("原有正文")
			a.composerDraftDocument().SetSelection(0, 0)
			view := composerIntakeFailureView(a)
			view.Frame()
			if err := os.Remove(paths[1]); err != nil {
				t.Fatal(err)
			}
			view.Key(ui.Cmd, ui.KeyV)
			refs := a.composerDraftReferences()
			if len(refs) != 1 || refs[0].ID != paths[0] || !strings.HasSuffix(a.draft, "原有正文") || strings.Contains(a.draft, paths[1]) {
				t.Errorf("mixed file paste lost valid input or referenced a missing file: draft=%q refs=%+v", a.draft, refs)
			}
			if len(a.composerAttachmentList()) != 0 {
				t.Error("ordinary text file paste created an upload card")
			}
			if !strings.Contains(a.notice, filepath.Base(paths[1])) || !view.HasText(a.notice) {
				t.Errorf("mixed file paste failure was not visible: notice=%q texts=%q", a.notice, view.Texts())
			}
		})
	}
}
