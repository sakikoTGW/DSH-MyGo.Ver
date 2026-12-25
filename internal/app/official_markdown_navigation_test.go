package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestChatMarkdownLinkRevealsFileLine(t *testing.T) {
	for _, tc := range []struct{ label, text string }{
		{"src/main.go:80", "`src/main.go:80`"},
		{"line 80", "[line 80](src/main.go#L80)"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a := shelfSourceDesktop(t)
			path := filepath.Join(a.project.Path, "src", "main.go")
			if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(strings.Repeat("// code\n", 120)), 0600); err != nil {
				t.Fatal(err)
			}
			msg := transcriptMessage{Role: "assistant", Kind: "text", Text: tc.text}
			view := shelfSourceView("zh-CN", func(c *ui.Context) { a.assistantNodeView(c, msg, false) })
			r, ok := view.Find("\uFFFC\u2060" + tc.label)
			if !ok {
				t.Fatal(view.Texts())
			}
			view.ClickAt(r.X+24, r.Y+r.H/2)
			state := a.rightbarDocument()
			if state.file != path || state.revealLine != 80 || state.err != nil {
				t.Fatalf("clicked %q: file=%q line=%d err=%v", tc.text, state.file, state.revealLine, state.err)
			}
		})
	}
}

func TestDocumentMarkdownUsesItsDirectory(t *testing.T) {
	a := shelfSourceDesktop(t)
	dir := filepath.Join(a.project.Path, "docs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"README.md":      "![图](chart.svg)",
		"docs/README.md": "[指南](guide.md#L2)\n\n![图](chart.svg)",
		"guide.md":       "root guide", "docs/guide.md": "heading\ndocs guide",
		"chart.svg":      `<svg xmlns="http://www.w3.org/2000/svg" width="30" height="120"><rect width="30" height="120" fill="#1c3930"/></svg>`,
		"docs/chart.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="30"><rect width="120" height="30" fill="#1c3930"/></svg>`,
	} {
		if err := os.WriteFile(filepath.Join(a.project.Path, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	open := func(folder string) *ui.Tester {
		t.Helper()
		path := filepath.Join(folder, "README.md")
		if !a.openRightbarFileNoContext(path) {
			t.Fatal("missing document tab")
		}
		a.documentPreviewSync(path)
		v := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); documentPreviewMarkdown(a, c) }, 800, 600)
		v.SetLocale("zh-CN")
		v.Frame()
		return v
	}
	// Prime the image cache with the same source name under a different base.
	waitForLocalMarkdownImage(t, open(a.project.Path), "图", .25)
	v := open(dir)
	waitForLocalMarkdownImage(t, v, "图", 4)
	r, ok := v.Find("\uFFFC\u2060指南")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.RightClickAt(r.X+24, r.Y+r.H/2)
	if err := v.ChooseMenuItem("添加到对话"); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "guide.md")
	if refs := a.composerDraftReferences(); len(refs) != 1 || refs[0].ID != want {
		t.Fatalf("wrong file reference: %+v", refs)
	}
	v.ClickAt(r.X+24, r.Y+r.H/2)
	if state := a.rightbarDocument(); state.file != want || state.revealLine != 2 {
		t.Fatalf("selected file=%q line=%d", state.file, state.revealLine)
	}
}
