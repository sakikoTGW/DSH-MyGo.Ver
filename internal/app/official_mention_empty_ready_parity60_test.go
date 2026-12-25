package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposerMentionAllReadyEmptyClosesParity60(t *testing.T) {
	for _, kind := range []string{"rich", "plain"} {
		t.Run(kind, func(t *testing.T) {
			a, view, root := mentionEmptyReadyFixture60(t, kind == "rich")
			captureMentionEmptyReady60(t, view, kind+"-before-drill.png")
			if !view.HasText("empty/") {
				t.Fatalf("empty directory candidate missing before drill: %v", view.Texts())
			}

			view.Key(0, ui.KeyTab)
			view.Frame()
			view.Frame()
			captureMentionEmptyReady60(t, view, kind+"-after-empty-drill.png")

			want := "@empty/"
			if a.draft != want || a.composerPromptText() != want {
				t.Fatalf("empty drill draft=%q prompt=%q; want literal %q (workspace %s)", a.draft, a.composerPromptText(), want, root)
			}
			if refs := a.composerDraftReferences(); len(refs) != 0 {
				t.Fatalf("empty directory drill inserted references: %+v", refs)
			}
			if view.HasText("工作区") || view.HasText("empty/") {
				t.Fatalf("all-ready-empty menu or breadcrumbs remained visible: %v", view.Texts())
			}
		})
	}
}

func mentionEmptyReadyFixture60(t *testing.T, rich bool) (*desktop, *ui.Tester, string) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &desktop{sessionID: "empty-ready-parity60", focusInput: true}
	a.project.Path = root
	if rich {
		view := newComposerTester(a, 900, 700)
		view.SetLocale("zh-CN")
		view.Frame()
		view.Type("@empty")
		view.Frame()
		return a, view, root
	}

	var input ui.Element
	var menu *composerTriggerMenu
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			var other string
			ui.TextInputBase(c, &other).FillWidth().Height(40).Label("其它输入")
			ui.Spacer(c)
			card := ui.Column(c).FillWidth().Height(120).Children(func() {
				input = ui.TextAreaBase(c, &a.draft).Fill().Label("消息").AutoFocus()
				menu = ui.Local(input, "composer-trigger-menu", newComposerTriggerMenu)
				if menu.pick >= 0 {
					a.applyComposerTriggerPick(input, menu)
				}
				a.trackComposerTrigger(input, menu)
				_, _ = composerKeyGesture(input, menu)
			})
			a.composerTriggerMenuView(c, input, card, menu)
		})
	}, 1000, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Type("@empty")
	view.Frame()
	return a, view, root
}

func captureMentionEmptyReady60(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_INPUT60_EVIDENCE")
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
	t.Logf("parity60 native composer frame: %s", path)
}
