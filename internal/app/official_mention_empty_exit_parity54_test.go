package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Exit gestures and navigation keys remain owned while a non-empty drilled menu is open.
func TestComposerMentionMenuExitParity54(t *testing.T) {
	for _, gesture := range []struct {
		name string
		key  ui.Key
		mods ui.Modifiers
	}{
		{name: "escape", key: ui.KeyEscape},
		{name: "shift-tab", key: ui.KeyTab, mods: ui.Shift},
	} {
		t.Run(gesture.name, func(t *testing.T) {
			a, view, consumed, _ := mentionMenuFixture54(t, "", "", []string{"child.txt"})
			if !view.HasText("工作区") || !view.HasText("child.txt") {
				t.Fatalf("non-empty drilled menu missing: %v", view.Texts())
			}
			mentionMenuImage54(t, view, "before-exit")
			*consumed = nil
			view.Key(gesture.mods, gesture.key)
			view.Frame()
			view.Frame()
			mentionMenuImage54(t, view, "after-exit")
			if len(*consumed) != 1 || !(*consumed)[0] {
				t.Errorf("open non-empty menu did not consume %s: keyboard observer=%v", gesture.name, *consumed)
			}
			if view.HasText("工作区") || view.HasText("child.txt") {
				t.Errorf("menu rows remained visible after %s: %v", gesture.name, view.Texts())
			}
			if !view.Focused("消息") {
				t.Error("menu exit moved keyboard focus away from the composer")
			}
			mentionMenuWantDraft54(t, a, "@empty/")

			if err := view.Click("其它输入"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			a.focusInput = true
			view.Frame()
			view.Key(ui.Cmd, ui.KeyEnd)
			for frame := 0; frame < 3; frame++ {
				view.Frame()
				if view.HasText("工作区") {
					t.Errorf("unchanged @empty/ reopened after focus return, frame %d", frame)
				}
			}
			mentionMenuWantDraft54(t, a, "@empty/")
		})
	}
}

func TestComposerMentionMenuTabDrillsWithoutSettlingParity54(t *testing.T) {
	a, view, _, _ := mentionMenuFixture54(t, "", "", []string{"nested/child.txt"})
	if !view.HasText("nested/") {
		t.Fatalf("nested folder missing from drilled menu: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab)
	view.Frame()
	view.Frame()
	if a.draft != "@empty/nested/" || len(a.composerDraftReferences()) != 0 || !view.HasText("child.txt") {
		t.Fatalf("Tab settled instead of drilling: draft=%q refs=%+v texts=%v", a.draft, a.composerDraftReferences(), view.Texts())
	}
}

func TestComposerMentionMenuEnterSettlesCandidateParity54(t *testing.T) {
	a, view, _, root := mentionMenuFixture54(t, "", "", []string{"child.txt"})
	if !view.HasText("child.txt") {
		t.Fatalf("file candidate missing from non-empty menu: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	wantRef := composerReference{Kind: "file", ID: filepath.Join(root, "empty", "child.txt"), Title: "child.txt"}
	assertComposerMentionReference(t, a, wantRef)
	if a.draft != "@"+wantRef.ID+" " {
		t.Fatalf("Enter settlement draft=%q want=%q", a.draft, "@"+wantRef.ID+" ")
	}
}

func TestComposerMentionMenuOwnsArrowsParity54(t *testing.T) {
	for _, gesture := range []struct {
		name, prefix, suffix string
		key                  ui.Key
	}{
		{name: "up", prefix: "previous line\n", key: ui.KeyUp},
		{name: "down", suffix: "\nnext line", key: ui.KeyDown},
	} {
		t.Run(gesture.name, func(t *testing.T) {
			a, view, consumed, _ := mentionMenuFixture54(t, gesture.prefix, gesture.suffix, []string{"alpha.txt", "beta.txt"})
			want := gesture.prefix + "@empty/" + gesture.suffix
			if !view.HasText("工作区") || !view.HasText("alpha.txt") || !view.HasText("beta.txt") {
				t.Fatalf("non-empty drilled menu missing before %s: %v", gesture.name, view.Texts())
			}
			doc := a.composerDraftDocument()
			anchor, caret := doc.Selection()
			*consumed = nil
			view.Key(0, gesture.key)
			view.Frame()
			view.Frame()
			if len(*consumed) != 1 || !(*consumed)[0] {
				t.Errorf("non-empty menu did not consume %s: keyboard observer=%v", gesture.name, *consumed)
			}
			if afterAnchor, afterCaret := doc.Selection(); afterAnchor != anchor || afterCaret != caret {
				t.Errorf("%s escaped the non-empty menu and moved editor caret: before=(%d,%d), after=(%d,%d)", gesture.name, anchor, caret, afterAnchor, afterCaret)
			}
			if !view.HasText("工作区") || !view.HasText("alpha.txt") || !view.HasText("beta.txt") {
				t.Errorf("arrow left the non-empty directory menu: %v", view.Texts())
			}
			mentionMenuWantDraft54(t, a, want)
		})
	}
}

func mentionMenuFixture54(t *testing.T, prefix, suffix string, entries []string) (*desktop, *ui.Tester, *[]bool, string) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "menu-parity54", focusInput: true}
	root := t.TempDir()
	a.project.Path = root
	folder := filepath.Join(root, "empty")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := filepath.Join(folder, filepath.FromSlash(entry))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var other string
	var consumed []bool
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.SetKeyboardObserver(func(input ui.InputEvent, prevented bool) bool {
			if input.Kind == ui.InputKeyDown {
				consumed = append(consumed, prevented)
			}
			return false
		})
		ui.Column(c).Fill().Padding(24).Background(c.Theme().Background).Children(func() {
			ui.TextInputBase(c, &other).FillWidth().Height(40).Label("其它输入")
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 1000, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Type(prefix + "@empty" + suffix)
	view.Frame()
	if suffix != "" {
		at := len([]rune(prefix + "@empty"))
		a.composerDraftDocument().SetSelection(at, at)
		view.Frame()
	}
	if !view.HasText("empty/") {
		t.Fatalf("empty directory candidate missing before drill: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab)
	view.Frame()
	view.Frame()
	mentionMenuWantDraft54(t, a, prefix+"@empty/"+suffix)
	if len(entries) > 0 {
		if !view.HasText("工作区") {
			t.Fatalf("non-empty drilled menu lost its breadcrumb: %v", view.Texts())
		}
	} else if view.HasText("工作区") {
		t.Fatalf("all-ready-empty menu stayed open after drill: %v", view.Texts())
	}
	return a, view, &consumed, root
}

func mentionMenuWantDraft54(t *testing.T, a *desktop, want string) {
	t.Helper()
	if got := a.composerDraftText(); got != want || a.draft != want || a.composerPromptText() != want {
		t.Errorf("menu changed the draft: display=%q doc=%q prompt=%q want=%q", a.draft, got, a.composerPromptText(), want)
	}
	if refs := a.composerDraftReferences(); len(refs) != 0 {
		t.Errorf("directory drill created references: %+v", refs)
	}
}

func mentionMenuImage54(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_MENTION_EMPTY_EXIT_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("native non-empty menu frame: %s", path)
}
