package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposerDrillRefinementParity59(t *testing.T) {
	t.Run("matching query retains and uses ancestor navigation", func(t *testing.T) {
		a, view := composerDrillFixture59(t, true)
		captureComposerDrill59(t, view, "matching-before-refinement.png")

		view.Type("c")
		view.Frame()
		captureComposerDrill59(t, view, "matching-after-refinement.png")
		if a.draft != "@src/nested/c" || !view.HasText("child.txt") {
			t.Fatalf("refined listing draft=%q texts=%v", a.draft, view.Texts())
		}
		if !view.HasText("工作区") || !view.HasText("src") || !view.HasText("nested") {
			t.Fatalf("drill breadcrumbs disappeared after query refinement: %v", view.Texts())
		}
		if err := view.Click("src"); err != nil {
			t.Fatalf("click src ancestor after refinement: %v; texts=%v", err, view.Texts())
		}
		view.Frame()
		if a.draft != "@src/" || !view.HasText("nested/") {
			t.Fatalf("ancestor navigation draft=%q texts=%v; want @src/ with nested/", a.draft, view.Texts())
		}
	})

	t.Run("escape closes the drilled menu", func(t *testing.T) {
		a, view := composerDrillFixture59(t, true)
		view.Key(0, ui.KeyEscape)
		view.Frame()
		captureComposerDrill59(t, view, "escape-closes-menu.png")
		if a.draft != "@src/nested/" || view.HasText("工作区") || view.HasText("nested") || view.HasText("child.txt") {
			t.Fatalf("Escape did not close the menu while preserving the draft: draft=%q texts=%v", a.draft, view.Texts())
		}
	})

	t.Run("session or workspace changes clear drill navigation", func(t *testing.T) {
		for _, owner := range []string{"session", "workspace"} {
			t.Run(owner, func(t *testing.T) {
				a, view := composerDrillFixture59(t, true)
				if owner == "session" {
					a.sessionID = "parity59-new-session"
				} else {
					newRoot := t.TempDir()
					newNested := filepath.Join(newRoot, "src", "nested")
					if err := os.MkdirAll(newNested, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(newNested, "replacement.txt"), []byte("x"), 0o644); err != nil {
						t.Fatal(err)
					}
					a.project.Path = newRoot
				}
				view.Frame()
				if view.HasText("工作区") {
					t.Fatalf("drill navigation crossed %s owner: texts=%v", owner, view.Texts())
				}
				if owner == "workspace" && !view.HasText("replacement.txt") {
					t.Fatalf("new workspace listing missing after owner change: %v", view.Texts())
				}
			})
		}
	})
}

func composerDrillFixture59(t *testing.T, withChild bool) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	root := t.TempDir()
	nested := filepath.Join(root, "src", "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if withChild {
		if err := os.WriteFile(filepath.Join(nested, "child.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &desktop{sessionID: "parity59-session", focusInput: true}
	a.project.Path = root
	view := newComposerTester(a, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Type("@src/")
	view.Frame()
	if !view.HasText("nested/") {
		t.Fatalf("src directory candidate missing before drill: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab)
	view.Frame()
	view.Frame()
	if a.draft != "@src/nested/" {
		t.Fatalf("Tab drill draft=%q; want @src/nested/", a.draft)
	}
	if !view.HasText("工作区") || !view.HasText("src") || !view.HasText("nested") {
		t.Fatalf("initial drill breadcrumbs missing: %v", view.Texts())
	}
	if withChild && !view.HasText("child.txt") {
		t.Fatalf("nested child missing after drill: %v", view.Texts())
	}
	return a, view
}

func captureComposerDrill59(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_INPUT59_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("parity59 composer frame: %s", path)
}
