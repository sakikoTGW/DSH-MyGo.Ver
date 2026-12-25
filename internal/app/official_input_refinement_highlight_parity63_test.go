package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Alpha2 ui-input-trigger/core/menu.ts:96-120 retains the source/index through
// query refinement, validates it against settled rows, and resets on a new open.
func TestComposerMenuRefinementHighlightParity63(t *testing.T) {
	for _, kind := range []string{"rich", "plain"} {
		for _, tc := range []struct {
			name, start, next, want string
			down                    int
			dismiss                 bool
		}{
			{name: "valid-index", start: "a", next: "l", down: 1, want: "alpine.txt"},
			{name: "index-not-identity", start: "a", next: "r", down: 1, want: "archive.txt"},
			{name: "out-of-range", start: "a", next: "l", down: 3, want: "alpha.txt"},
			{name: "closed-reopens-at-first", start: "a", next: "l", down: 1, dismiss: true, want: "alpha.txt"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				a, view := composerMenuRefinementFixture63(t, kind == "rich")
				view.Type("@" + tc.start)
				view.Frame()
				for _, name := range []string{"alpha.txt", "alpine.txt", "archive.txt", "arrow.txt"} {
					if !view.HasText(name) {
						t.Fatalf("initial @ menu lacks %q: %v", name, view.Texts())
					}
				}
				for i := 0; i < tc.down; i++ {
					view.Key(0, ui.KeyDown)
					view.Frame()
				}
				captureComposerRefinement63(t, view, "before-refinement")
				if tc.dismiss {
					view.Key(0, ui.KeyEscape)
					view.Frame()
					if view.HasText("alpha.txt") {
						t.Fatal("Escape left the old menu open")
					}
				}
				view.Type(tc.next)
				view.Frame()
				captureComposerRefinement63(t, view, "after-refinement")
				view.Key(0, ui.KeyEnter)
				view.Frame()
				captureComposerRefinement63(t, view, "selected")
				want := composerReference{Kind: composerReferenceFile, ID: filepath.Join(a.project.Path, tc.want), Title: tc.want}
				if kind == "rich" {
					assertComposerMentionReference(t, a, want)
				}
				if got := a.composerPromptText(); got != composerReferenceMention(want)+" " {
					t.Fatalf("refining @%s%s settled %q; want retained valid index selecting %q", tc.start, tc.next, got, tc.want)
				}
			})
		}
	}
}

func TestComposerMenuRefinementSlashParity63(t *testing.T) {
	for _, kind := range []string{"rich", "plain"} {
		t.Run(kind, func(t *testing.T) {
			a, view := composerMenuRefinementFixture63(t, kind == "rich")
			previous := captureHostCommandCache()
			t.Cleanup(func() { restoreHostCommandCache(previous) })
			seedHostCommandCache(a.sessionID, []dsh.CommandDescriptor{
				{Name: "p63alpha", Input: &dsh.CommandInput{Hint: "message"}},
				{Name: "p63alpine", Input: &dsh.CommandInput{Hint: "message"}},
				{Name: "p63archive", Input: &dsh.CommandInput{Hint: "message"}},
			})
			view.Type("/p63a")
			view.Frame()
			if !view.HasText("p63alpha") || !view.HasText("p63alpine") {
				t.Fatalf("real Host command rows missing: %v", view.Texts())
			}
			view.Key(0, ui.KeyDown)
			view.Frame()
			captureComposerRefinement63(t, view, "before-refinement")
			view.Type("l")
			view.Frame()
			captureComposerRefinement63(t, view, "after-refinement")
			view.Key(0, ui.KeyEnter)
			view.Frame()
			captureComposerRefinement63(t, view, "claimed")
			if a.draft != "/p63alpine " || a.composerPromptText() != "/p63alpine " || len(a.composerDraftReferences()) != 0 {
				t.Fatalf("slash refinement claimed the wrong highlighted command: draft=%q prompt=%q refs=%+v", a.draft, a.composerPromptText(), a.composerDraftReferences())
			}
		})
	}
}

func TestComposerMenuRefinementSkipsUnavailableRowParity63(t *testing.T) {
	for _, kind := range []string{"rich", "plain"} {
		t.Run(kind, func(t *testing.T) {
			a, view := composerMenuRefinementFixture63(t, kind == "rich")
			previous := captureHostCommandCache()
			t.Cleanup(func() { restoreHostCommandCache(previous) })
			seedHostCommandCache(a.sessionID, []dsh.CommandDescriptor{{Name: "p63alpha", Input: &dsh.CommandInput{Hint: "message"}}})
			view.Type("/p63a")
			view.Frame()
			// A failed live directory refresh retains its last real snapshot and
			// prepends a non-interactive status row at the old highlight index.
			hostCommandsCache.Lock()
			hostCommandsCache.err = "directory unavailable"
			hostCommandsCache.Unlock()
			view.Type("l")
			view.Frame()
			captureComposerRefinement63(t, view, "unavailable-status")
			if !view.HasText("Host commands unavailable") || !view.HasText("p63alpha") {
				t.Fatalf("failed refresh must retain its real command and unavailable status: %v", view.Texts())
			}
			view.Key(0, ui.KeyEnter)
			view.Frame()
			if a.draft != "/p63alpha " {
				t.Fatalf("non-interactive refresh status captured Enter: draft=%q", a.draft)
			}
		})
	}
}

func composerMenuRefinementFixture63(t *testing.T, rich bool) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "refinement63", focusInput: true}
	a.settings.locale = "en-US"
	a.project.Path = t.TempDir()
	for _, name := range []string{"alpha.txt", "alpine.txt", "archive.txt", "arrow.txt"} {
		if err := os.WriteFile(filepath.Join(a.project.Path, name), []byte("file"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if rich {
		view := newComposerTester(a, 900, 700)
		view.SetLocale("en-US")
		view.Frame()
		return a, view
	}
	var input ui.Element
	var menu *composerTriggerMenu
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			ui.Spacer(c)
			card := ui.Column(c).FillWidth().Height(120).Children(func() {
				input = ui.TextAreaBase(c, &a.draft).Fill().Label("Message").AutoFocus()
				menu = ui.Local(input, "composer-trigger-menu", newComposerTriggerMenu)
				if menu.pick >= 0 {
					a.applyComposerTriggerPick(input, menu)
				}
				a.trackComposerTrigger(input, menu)
				_, _ = composerKeyGesture(input, menu)
			})
			a.composerTriggerMenuView(c, input, card, menu)
		})
	}, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	return a, view
}

func captureComposerRefinement63(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_MENTION63_EVIDENCE")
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
	t.Logf("parity63 native composer frame: %s", path)
}
