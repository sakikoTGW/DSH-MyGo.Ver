package genui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"
)

func TestGenuiShikiRegistryResolvers(t *testing.T) {
	registry := genuiHighlightRegistryData()
	for alias, name := range registry.Aliases {
		for _, candidate := range []string{alias, strings.ToUpper(alias)} {
			language := genuiHighlightLanguage(candidate)
			if language == nil || language.Name != name || language.Highlighter == nil {
				t.Fatalf("alias %q: %+v, want official %q", candidate, language, name)
			}
		}
	}
	for extension, name := range registry.Extensions {
		for _, path := range []string{"folder/file." + extension, `C:\folder\FILE.` + strings.ToUpper(extension)} {
			language := genuiHighlightLanguageFor(path)
			if language == nil || language.Name != name {
				t.Fatalf("extension %q: %+v, want %q", path, language, name)
			}
		}
	}
	if genuiHighlightLanguage(" typescript") != nil || genuiHighlightLanguage("unsupported") != nil || genuiHighlightLanguageFor("Makefile") != nil {
		t.Fatal("unknown official language must remain unknown")
	}
	t.Logf("all %d aliases and %d extensions preserve official resolution", len(registry.Aliases), len(registry.Extensions))
}

func waitGenuiHighlight(t *testing.T, h *genuiAsyncHighlighter, changed <-chan struct{}, last int) {
	t.Helper()
	guard := time.NewTimer(time.Minute)
	defer guard.Stop()
	for !h.Highlight(last, 0) {
		select {
		case <-changed:
		case <-guard.C:
			t.Fatal("highlighter worker did not publish requested native tokens")
		}
	}
}

func TestGenuiShikiAsyncEditCacheAndHunkRestart(t *testing.T) {
	changed := make(chan struct{}, 16)
	invalidate := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	before := editor.NewBuffer("/* open comment\nexport const answer = 42;").Snapshot()
	h := newGenuiAsyncHighlighter("typescript", before, invalidate)
	waitGenuiHighlight(t, h, changed, 1)
	old, ready := h.Tokens(1, before.Line(1), nil)
	if !ready || len(old) != 1 || old[0].Kind != editor.TokenComment {
		t.Fatalf("multiline state missing: %v/%v", old, ready)
	}
	tokenizer := h.tokenizer
	old[0].Kind = editor.TokenInvalid
	cached, ready := h.Tokens(1, before.Line(1), nil)
	if !ready || cached[0].Kind != editor.TokenComment || h.tokenizer != tokenizer {
		t.Fatalf("cached tokens mutated or recreated: %v", cached)
	}
	after := editor.NewBuffer("/* closed */\nexport const answer = 42;").Snapshot()
	h.Edit(before, after, nil)
	waitGenuiHighlight(t, h, changed, 1)
	got, ready := h.Tokens(1, after.Line(1), nil)
	expected, _ := newGenuiHighlightTokenizer("typescript").Tokenize(after.Line(1), 0, nil)
	if !ready || !reflect.DeepEqual(got, expected) || h.tokenizer == tokenizer {
		t.Fatalf("edit reused stale comment cache: got %v want %v", got, expected)
	}
	files, err := editor.ParsePatch("--- a/app.ts\n+++ b/app.ts\n@@ -1,1 +1,1 @@\n-/* old open\n+/* new open\n@@ -20,1 +20,1 @@\n-export const answer = 1;\n+export const answer = 42;\n")
	if err != nil || len(files) != 1 {
		t.Fatalf("patch: %v", err)
	}
	diff := &editor.DiffState{}
	diff.SetPatch(files[0])
	snapshot := diff.New.Snapshot()
	if !reflect.DeepEqual(snapshot.Restarts(), []int{0, 1}) {
		t.Fatalf("real patch restart fixture: %v", snapshot.Restarts())
	}
	hunks := newGenuiAsyncHighlighter("typescript", snapshot, invalidate)
	waitGenuiHighlight(t, hunks, changed, 1)
	tokens, ready := hunks.Tokens(1, snapshot.Line(1), nil)
	if !ready || !reflect.DeepEqual(tokens, expected) {
		t.Fatalf("TextMate state crossed real patch hunk: got %v want %v", tokens, expected)
	}
	t.Log("native asynchronous tokens retain multiline state, cache immutably, invalidate after edits, and reset at real patch hunk boundaries")
}
