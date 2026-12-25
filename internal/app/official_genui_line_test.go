package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/genui"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestGenuiFileLinkRevealsWrappedSourceLineInNativePreview(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "source file.go")
	var source strings.Builder
	// Astral text before the target exercises UTF-16 caret positions; the long
	// first source line ensures source-line * line-height is the wrong offset.
	source.WriteString("// " + strings.Repeat("🙂 wrapped prefix ", 60) + "\r\n")
	for line := 2; line <= 120; line++ {
		fmt.Fprintf(&source, "// source line %03d\r\n", line)
	}
	if err := os.WriteFile(path, []byte(source.String()), 0600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{ctx: context.Background(), project: workspace.Project{Path: project}, sessionID: "file-owner", readOnlySession: true}
	owner := genuiSurfaceKey{Project: project, Session: a.sessionID}
	// Local file navigation works in a read-only transcript without sending a
	// model message or requiring a connected runtime.
	a.sendGenuiAction(owner, nil, genui.Action{Kind: "open-file", ID: path, Form: map[string]any{"line": int64(60)}})
	state := a.rightbarDocument()
	if state.file != path || state.revealLine != 60 || state.loading || state.err != nil {
		t.Fatalf("line request lost during initial tab/read setup: file=%q pending=%d loading=%v err=%v", state.file, state.revealLine, state.loading, state.err)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { documentPreviewText(a, c) })
	}, 300, 260)
	view.Frame()
	view.Frame()
	fonts := a.chatFonts()
	if state.revealLine != 0 || state.scroll.Y <= 59*fonts.codeSize*1.5+100 || state.scroll.Y >= state.scroll.MaxY {
		t.Fatalf("native wrapped-text reveal did not use actual geometry: pending=%d scroll=%+v font=%v", state.revealLine, state.scroll, fonts.codeSize)
	}
	previous := state.scroll.Y
	// A second click on the same already-loaded file must reveal again.
	a.sendGenuiAction(owner, nil, genui.Action{Kind: "open-file", ID: path, Form: map[string]any{"line": 3}})
	view.Frame()
	view.Frame()
	if state.revealLine != 0 || state.scroll.Y >= previous {
		t.Fatalf("second file-line click did not update native scroll: before=%v after=%v pending=%d", previous, state.scroll.Y, state.revealLine)
	}
	// A callback from another conversation must not navigate the current one.
	owner.Session = "other"
	a.sendGenuiAction(owner, nil, genui.Action{Kind: "open-file", ID: path, Form: map[string]any{"line": 100}})
	if state.revealLine != 0 {
		t.Fatal("stale conversation callback navigated current file")
	}
}

func TestGenuiFileLineMarkdownAnchorUsesContainingNativeBlock(t *testing.T) {
	source := "# Intro\n\nFirst paragraph.\n\n## Target\n\nTarget paragraph\ncontinued.\n\nLast paragraph.\n"
	document := parser.Parse(source)
	for _, tc := range []struct {
		anchor string
		text   string
	}{
		{"L5", "Target"},
		{"L8", "Target paragraph"},
		{"L999999", "Last paragraph"},
	} {
		index := documentPreviewLineBlock(document, tc.anchor)
		if index < 1 {
			t.Fatalf("%s has no native Markdown anchor block", tc.anchor)
		}
		block := document.Block(index)
		if !strings.Contains(source[block.Start:block.End], tc.text) {
			t.Fatalf("%s anchored wrong source block: %q", tc.anchor, source[block.Start:block.End])
		}
	}
	if documentPreviewLineBlock(document, "invalid") != -1 {
		t.Fatal("invalid line anchor was accepted")
	}
}
