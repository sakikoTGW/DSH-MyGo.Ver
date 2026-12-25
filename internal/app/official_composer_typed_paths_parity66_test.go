package app

import (
	"strings"
	"testing"
)

// The @path scan follows decorations.ts pathEnd: an unquoted token keeps a
// separator or extension after trailing punctuation is trimmed, a quoted token
// runs through its closing quote, and a mid-word trigger never matches.
func TestComposerTypedPathDecorationParity66(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	draft := `see @docs/readme.md, and @"my notes.txt" then x@a/b`
	view.Type(draft)
	view.Frame()
	text := a.composerDraftDocument().Text()
	start := strings.Index(draft, "@docs/readme.md")
	if start < 0 {
		t.Fatal("bad fixture")
	}
	if got := text.AttributesAt(start).Link; got != typedPathLink("docs/readme.md") {
		t.Fatalf("unquoted path link = %q", got)
	}
	if got := text.AttributesAt(start + len("@docs/readme.md")).Link; got != "" {
		t.Fatalf("trailing punctuation was decorated: %q", got)
	}
	quoted := strings.Index(draft, `@"my notes.txt"`)
	if got := text.AttributesAt(quoted).Link; got != typedPathLink("my notes.txt") {
		t.Fatalf("quoted path link = %q", got)
	}
	if got := text.AttributesAt(quoted + len(`@"my notes.txt"`)).Link; got != "" {
		t.Fatalf("text after the closing quote was decorated: %q", got)
	}
	mid := strings.Index(draft, "@a/b")
	if got := text.AttributesAt(mid).Link; got != "" {
		t.Fatalf("mid-word @path was decorated: %q", got)
	}
	if !a.openComposerTypedPath(nil, typedPathLink("docs/readme.md")) {
		t.Fatal("typed path link did not route")
	}
	inputTriggerPNG64(t, view, "typed-paths")
}
