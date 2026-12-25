package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// Alpha2 controller.ts:126-157 clears a dismissal when an editable hit changes
// or disappears. service.client.spec.ts:1001-1011 re-enters the original token.
func TestComposerTriggerDismissRearmsAfterLeavingToken(t *testing.T) {
	for _, plain := range []bool{false, true} {
		for _, departure := range []string{"empty", "plain-text", "changed-query"} {
			name := "rich-" + departure
			if plain {
				name = "plain-" + departure
			}
			t.Run(name, func(t *testing.T) {
				a, view := triggerDismissFixture51(t, plain)
				view.Type("@alph")
				view.Frame()
				if !view.HasText("alpha.txt") {
					t.Fatalf("initial file menu missing: %v", view.Texts())
				}
				view.Key(0, ui.KeyEscape)
				view.Frame()
				view.Frame()
				if view.HasText("alpha.txt") || a.draft != "@alph" {
					t.Fatalf("Escape must retain its unchanged token without reopening: draft=%q visible=%v", a.draft, view.Texts())
				}
				triggerDismissImage51(t, view, "dismissed")
				switch departure {
				case "empty":
					view.Key(ui.Cmd, ui.KeyA)
					view.Key(0, ui.KeyBackspace)
					view.Frame()
					if a.draft != "" {
						t.Fatalf("delete did not leave the token: %q", a.draft)
					}
					view.Type("@alph")
				case "plain-text":
					view.Key(ui.Cmd, ui.KeyA)
					view.Type("plain text")
					view.Frame()
					if a.draft != "plain text" {
						t.Fatalf("plain-text departure changed another editor: %q", a.draft)
					}
					view.Key(ui.Cmd, ui.KeyA)
					view.Type("@alph")
				case "changed-query":
					view.Type("a")
					view.Frame()
					if !view.HasText("alpha.txt") {
						t.Fatal("changing the dismissed query did not open its matching menu")
					}
					view.Key(0, ui.KeyBackspace)
				}
				view.Frame()
				triggerDismissImage51(t, view, "original-token-reentered")
				if !view.HasText("alpha.txt") {
					t.Fatalf("returning to the original token after %s must re-arm the menu: draft=%q visible=%v", departure, a.draft, view.Texts())
				}
				view.Key(0, ui.KeyEnter)
				view.Frame()
				triggerDismissImage51(t, view, "picked")
				if plain {
					want := "@" + filepath.Join(a.project.Path, "alpha.txt") + " "
					if a.draft != want {
						t.Fatalf("re-armed plain menu picked a different reference: %q; want %q", a.draft, want)
					}
				} else {
					assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceFile, ID: filepath.Join(a.project.Path, "alpha.txt"), Title: "alpha.txt"})
				}
			})
		}
	}
}

func TestComposerTriggerDismissPreservesUnchangedTokenAfterFocusReturn(t *testing.T) {
	for _, plain := range []bool{false, true} {
		name := "rich"
		if plain {
			name = "plain"
		}
		t.Run(name, func(t *testing.T) {
			a, view := triggerDismissFixture51(t, plain)
			view.Type("@alph")
			view.Frame()
			view.Key(0, ui.KeyEscape)
			view.Frame()
			if err := view.Click("其它输入"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			view.Type("search")
			view.Frame()
			if err := view.Click("消息"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			triggerDismissImage51(t, view, "same-token-focus-return")
			if a.draft != "@alph" || view.HasText("alpha.txt") {
				t.Fatalf("a bare focus return reopened the same dismissed token: draft=%q visible=%v", a.draft, view.Texts())
			}
		})
	}
}

func TestComposerTriggerDismissReopensRepeatedShortcut(t *testing.T) {
	runs := 0
	remove := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: t.Name(), Owner: t.Name(), Order: -100,
		Provide: func(slots.CommandHost) []slots.Command {
			return []slots.Command{{ID: t.Name() + "/shortcut", Label: "p51repeat shortcut", Run: func() { runs++ }}}
		},
	})
	t.Cleanup(remove)
	a, view := triggerDismissFixture51(t, false)
	for attempt := 1; attempt <= 2; attempt++ {
		view.Type("/p51repeat")
		view.Frame()
		triggerDismissImage51(t, view, "shortcut-menu-"+string(rune('0'+attempt)))
		if err := view.Click("p51repeat shortcut"); err != nil {
			t.Fatalf("same shortcut must be selectable on attempt %d: %v; visible=%v", attempt, err, view.Texts())
		}
		view.Frame()
		if runs != attempt || a.composerDraftText() != "" {
			t.Fatalf("shortcut attempt %d did not consume its own token exactly once: runs=%d draft=%q", attempt, runs, a.composerDraftText())
		}
	}
	triggerDismissImage51(t, view, "shortcut-twice-selected")
}

func TestComposerTriggerDismissRearmsAfterHostSettlement(t *testing.T) {
	f := commandCatalogFixture49(t)
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Background(c.Theme().Background).Children(func() {
			if f.a.notice != "" {
				appText(c.Key("async-command-notice"), f.a.notice)
			}
			ui.Spacer(c)
			f.a.composerCard(c.Key("async-command-composer"))
		})
	}, 1000, 700)
	f.view.SetLocale("zh-CN")
	f.a.focusInput = true
	f.view.Frame()
	f.commands(dsh.CommandDescriptor{Name: "p51again", Input: &dsh.CommandInput{}})
	for attempt := 1; attempt <= 2; attempt++ {
		f.view.Type("/p51again")
		f.view.Frame()
		triggerDismissImage51(t, f.view, "host-menu-"+string(rune('0'+attempt)))
		if !f.view.HasText("p51again") {
			t.Fatalf("Host receipt did not re-arm the same token on attempt %d: %v", attempt, f.view.Texts())
		}
		f.view.Key(0, ui.KeyEscape)
		f.view.Frame()
		f.view.Key(0, ui.KeyEnter)
		f.view.Frame()
		commandCleanupWait(t, f.view, func() bool { return f.a.draft == "" })
		if calls := commandCleanupExecuteCalls(t, f.bridge); calls != attempt {
			t.Fatalf("Host command attempt %d executed %d times", attempt, calls)
		}
		// Intentionally type again without an intervening empty-input frame.
	}
	triggerDismissImage51(t, f.view, "host-receipts-settled")
}

func triggerDismissFixture51(t *testing.T, plain bool) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "trigger-dismiss-session", focusInput: true}
	a.project.Path = t.TempDir()
	if err := os.WriteFile(filepath.Join(a.project.Path, "alpha.txt"), []byte("file candidate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var search string
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() {
			ui.TextInputBase(c, &search).FillWidth().Height(40).Label("其它输入")
			ui.Spacer(c)
			if !plain {
				a.composerCard(c)
				return
			}
			var input ui.Element
			var menu *composerTriggerMenu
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
	view.Frame()
	return a, view
}

func triggerDismissImage51(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_TRIGGER_DISMISS_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "trigger-dismiss")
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
	t.Logf("native trigger menu frame: %s", path)
}
