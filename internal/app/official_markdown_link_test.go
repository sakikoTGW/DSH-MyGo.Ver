package app

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestMarkdownFilePath(t *testing.T) {
	for dest, want := range map[string]string{
		"dist/新%20包.ZIP#download":         "dist/新 包.ZIP",
		"src/file%23a.go#L7":              "src/file#a.go",
		"file:dist/a%2520b.zip":           "dist/a%20b.zip",
		codeFileLink("src/100%20.go", 15): "src/100%20.go",
	} {
		if got, ok := markdownFilePath(dest); !ok || got != filepath.FromSlash(want) {
			t.Errorf("%q resolved to %q, %v, want %q", dest, got, ok, want)
		}
	}
	for _, dest := range []string{"", "#part", "?next=a.zip", "https://host/a.zip", "mailto:a@b.com", "custom:a.zip",
		"file://server/share/a.zip", "//server/a.zip", "bad%00.zip", "dsh-file:https%3A%2F%2Fhost%2Fa.zip"} {
		if path, ok := markdownFilePath(dest); ok {
			t.Errorf("unexpected local file for %q: %q", dest, path)
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	for _, dest := range []string{"E:/新%20包.zip", "E:\\新 包.zip", "/E:/新%20包.zip",
		"file:///E:/新%20包.zip", "file://localhost/E:/新%20包.zip", "file://E:/新%20包.zip", "file:E:/新%20包.zip"} {
		if got, ok := markdownFilePath(dest); !ok || got != "E:\\新 包.zip" {
			t.Errorf("%q resolved to %q, %v", dest, got, ok)
		}
	}
	for _, dest := range []string{"C:a.zip", "\\\\server\\share\\a.zip", "%2F%2Fhost/share/a.zip",
		"file:////server/share/a.zip", "file:///%5C%5C?%5CC:/a.zip", "C:/x.txt:stream"} {
		if path, ok := markdownFilePath(dest); ok {
			t.Errorf("unexpected Windows file for %q: %q", dest, path)
		}
	}
}

func TestMarkdownFileLinkActions(t *testing.T) {
	const label = "example-autofill-0.8.0.zip"
	const icon = "\uFFFC\u2060"
	for _, live := range []bool{false, true} {
		a := shelfSourceDesktop(t)
		path := filepath.Join(a.project.Path, "安装 包#1.zip")
		if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		link := "[" + label + "](" + url.PathEscape(filepath.Base(path)) + ")"
		if !live {
			link = "## 新包\n\n" + link + "\n\n"
		}
		text := link + " [网页](https://example.org/archive.zip)\n\n" +
			"[失效文件](missing.zip) 与 `src/app.go:12`"
		message := transcriptMessage{Role: "assistant", Kind: "text", Text: text, Live: live}
		a.markdownStyle().Reveal = &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
		view := shelfSourceView("zh-CN", func(c *ui.Context) {
			a.assistantNodeView(c, message, false)
		})
		r, ok := view.Find(icon + label)
		if !ok {
			t.Fatalf("stream=%v missing inline icon and filename: %q", live, view.Texts())
		}
		// For a standalone link the matching paragraph spans the whole
		// row. Hit the icon and the filename, not the whitespace after it.
		for i, x := range []float32{r.X + 5, r.X + 60} {
			view.RightClickAt(x, r.Y+r.H/2)
			for _, action := range []string{"在文件夹显示", "复制文件路径", "另存为…", "添加到对话"} {
				if !slices.Contains(view.Menu(), action) {
					t.Fatalf("stream=%v right-click at %v: menu=%q", live, x, view.Menu())
				}
			}
			if tab := a.rightbarCurrentTab(); a.previewOpen || (tab != nil && tab.kind == "text") {
				t.Fatal("right-click opened a file preview")
			}
			if i == 0 {
				view.CloseMenu()
			}
		}
		if err := view.ChooseMenuItem("添加到对话"); err != nil {
			t.Fatal(err)
		}
		if refs := a.composerDraftReferences(); len(refs) != 1 || refs[0].ID != path || refs[0].Kind != "file" {
			t.Fatalf("wrong file target: %+v", refs)
		}
		for _, target := range []string{"失效文件", "src/app.go:12"} {
			if err := view.RightClick(icon + target); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(view.Menu(), "复制文件路径") || view.ChooseMenuItem("添加到对话") == nil {
				t.Fatalf("missing file allowed an action or lost file menu: %q", view.Menu())
			}
			view.CloseMenu()
		}
		if err := view.RightClick("网页"); err != nil {
			t.Fatal(err)
		}
		if got := view.Menu(); !slices.Contains(got, "复制为 Markdown") || slices.Contains(got, "复制文件路径") {
			t.Fatalf("web URL picked up the file menu: %q", got)
		}
		view.CloseMenu()
		view.ClickAt(r.X+5, r.Y+r.H/2)
		if tab := a.rightbarCurrentTab(); tab == nil || tab.kind != "text" || tab.resource != path {
			t.Fatalf("left click did not open %q in the document tab", path)
		}
	}
}
