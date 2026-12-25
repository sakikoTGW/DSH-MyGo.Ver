package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDeliveredFileMenuRejectsRemovedFileReferenceInActiveSession(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "已删除的交付.txt")
	if err := os.WriteFile(path, []byte("delivered bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{sessionID: "s1"}
	a.project.Path = root
	a.setComposerDraftText("保留正文")
	view := deliveredFileActionView(a, filepath.Base(path))
	// The card survives after the delivered file is deleted on disk.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := view.RightClick(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("添加到对话"); err == nil {
		t.Error("a removed delivered file remained addable in an active session")
	}
	if a.draft != "保留正文" || len(a.composerDraftReferences()) != 0 {
		t.Errorf("missing file menu changed draft: draft=%q refs=%+v", a.draft, a.composerDraftReferences())
	}
}

func TestFileMenuReferenceRechecksCapturedSource(t *testing.T) {
	for _, kind := range []string{"existing-file", "removed-file", "replaced-by-directory"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "交付.txt")
			if err := os.WriteFile(path, []byte("delivered bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &desktop{sessionID: "s1"}
			a.project.Path = root
			a.setComposerDraftText("保留选中的正文")
			doc := a.composerDraftDocument()
			doc.SetSelection(2, 5)
			beforeAnchor, beforeCaret := doc.Selection()
			source := fileActionSource{Path: path, SessionID: "s1", ProjectPath: root}
			if _, available := a.fileActionPath(source); !available {
				t.Fatal("source was unavailable before the menu action")
			}
			var ctx *ui.Context
			ui.NewTester(func(c *ui.Context) { ctx = c; c.SetTheme(workbenchTheme) }, 400, 120)
			if kind != "existing-file" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if kind == "replaced-by-directory" {
					if err := os.Mkdir(path, 0o700); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !a.runFileMenuAction(ctx, source, "addToChat") {
				t.Fatal("file reference action was not handled")
			}
			refs := a.composerDraftReferences()
			if kind == "existing-file" {
				if len(refs) != 1 || refs[0].ID != path || refs[0].Kind != "file" || !strings.Contains(a.draft, "保留") || a.notice != "" || !a.focusInput {
					t.Errorf("valid file reference failed: draft=%q refs=%+v notice=%q focus=%v", a.draft, refs, a.notice, a.focusInput)
				}
				return
			}
			afterAnchor, afterCaret := doc.Selection()
			if a.draft != "保留选中的正文" || len(refs) != 0 || afterAnchor != beforeAnchor || afterCaret != beforeCaret || a.focusInput {
				t.Errorf("unavailable captured source changed draft: draft=%q refs=%+v selection=%d,%d focus=%v", a.draft, refs, afterAnchor, afterCaret, a.focusInput)
			}
			if a.notice != "无法添加文件，请返回对话后重试" {
				t.Errorf("unavailable captured source had no failure notice: %q", a.notice)
			}
		})
	}
}
