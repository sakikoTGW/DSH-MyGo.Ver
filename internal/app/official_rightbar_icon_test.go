package app

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRightbarTabIconUsesFileResource(t *testing.T) {
	a := rightbarFixture(t)
	render := func(draw func(*ui.Context)) []byte {
		return ui.NewTester(draw, 16, 16).Image().Pix
	}
	for _, path := range []string{`C:\文档\报告.PDF`, "src/main.go", "pack.ZIP", "file.unknown"} {
		tab := &rightbarTabRecord{kind: "text", resource: path, title: "Display name.txt"}
		got := render(func(c *ui.Context) { a.rightbarTabIcon(c, tab).TextColor(c.Theme().TextMuted) })
		want := render(func(c *ui.Context) { fileTypeIcon(c, path, 16) })
		if !bytes.Equal(got, want) {
			t.Errorf("tab icon differs from the file tree for %q", path)
		}
	}
	for _, tab := range []*rightbarTabRecord{{kind: "text"}, {kind: "browser", resource: "https://example.org/main.go"}} {
		got := render(func(c *ui.Context) { a.rightbarTabIcon(c, tab) })
		want := render(func(c *ui.Context) { glyph(c, rightbarTabGlyph(tab.kind), 16) })
		if !bytes.Equal(got, want) {
			t.Errorf("%s tab lost its default icon", tab.kind)
		}
	}
	a.nativeWorkspace.sessions[a.sessionID].file = "dist/package.zip"
	got := render(func(c *ui.Context) { a.rightbarTabIcon(c, &rightbarTabRecord{kind: "text"}) })
	want := render(func(c *ui.Context) { fileTypeIcon(c, "package.zip", 16) })
	if !bytes.Equal(got, want) {
		t.Error("document tab did not follow the workspace preview file")
	}
}
