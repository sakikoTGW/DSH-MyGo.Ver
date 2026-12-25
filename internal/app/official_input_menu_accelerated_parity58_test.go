package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// input58Evidence records production richtext composer frames only when the
// parity runner requests image evidence. The selector is the composer card's
// richtext editor/menu surface, rendered by desktop.composerCard.
func input58Evidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_INPUT58_EVIDENCE")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(root, name+".png"))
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
}

func input58ComposerView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Background(c.Theme().Background).Children(func() {
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 900, 520)
}

// Alpha.2 keymap.ts:330-340 routes Enter through menu arbitration before the
// accelerated submit path. With a highlighted @ file, Cmd/Ctrl+Enter must pick
// the reference, close the menu, and never start a send.
func TestComposerMenuAcceleratedPickParity58(t *testing.T) {
	client, _ := composerWireBridge(t)
	dir := t.TempDir()
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := &desktop{
		ctx: context.Background(), client: client, sessionID: "input58-menu",
		sending: map[string]bool{}, focusInput: true,
		runtimeUI: func(_ func()) {},
	}
	a.project.Path = dir
	view := input58ComposerView(a)
	view.Frame()
	view.Type("@")
	view.Frame()
	input58Evidence(t, view, "menu-open")
	if !view.HasText("alpha.txt") || !view.HasText("beta.txt") {
		t.Fatalf("@ menu did not render both candidates: %v", view.Texts())
	}

	view.Key(ui.Cmd, ui.KeyEnter)
	view.Frame()
	view.Frame()
	input58Evidence(t, view, "cmd-enter-picked")
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(dir, "alpha.txt"), Title: "alpha.txt"})
	if a.sending[a.sessionID] {
		t.Fatal("Cmd/Ctrl+Enter sent while the @ menu had a highlighted candidate")
	}
	// beta.txt is menu-only: the selected alpha chip remains visible, but the
	// second candidate must disappear once the menu is settled.
	if view.HasText("beta.txt") {
		t.Fatalf("accelerated pick left the @ menu open: %v", view.Texts())
	}
}
