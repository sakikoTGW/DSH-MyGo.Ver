package app

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestMarkdownLocalFileDragNativeOffer(t *testing.T) {
	for _, tc := range []struct {
		name                string
		withPocket, deleted bool
	}{
		{name: "standalone-native", withPocket: false},
		{name: "with-pocket", withPocket: true},
		{name: "removed-after-render", withPocket: true, deleted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{window: &mygo.Window{}}
			if tc.withPocket {
				a.stateDir = t.TempDir()
			}
			a.project.Path = t.TempDir()
			const filename = "编程作业07 集成学习#1.ipynb"
			path := filepath.Join(a.project.Path, filename)
			if err := os.WriteFile(path, []byte("test-notebook"), 0600); err != nil {
				t.Fatal(err)
			}
			opens := 0
			v := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(10).Selectable().Children(func() {
					markdown.View(c, "[notebook.ipynb]("+url.PathEscape(filename)+")", &markdown.Options{ShareSelection: true, LinkIcon: markdownFileIcon, LinkTarget: a.markdownLinkTarget, OnLink: func(string) { opens++ }})
				})
			}, 600, 200)
			r, ok := v.Find("\uFFFC\u2060notebook.ipynb")
			if !ok {
				t.Fatalf("missing notebook link: %v", v.Texts())
			}
			if tc.deleted {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			// Pointer starts on the actual filename, not paragraph whitespace.
			x, y := r.X+45, r.Y+r.H/2
			v.Move(x, y)
			v.Press(x, y)
			v.Move(x+75, y+40)
			v.Frame()
			data := v.NativeDragData()
			if tc.deleted {
				if slices.Contains(data.Formats(), transfer.FileList) {
					t.Fatal("deleted file was advertised as a native file")
				}
				if a.notice == "" {
					t.Fatal("missing failure notice")
				}
				return
			}
			files, err := data.Files()
			if err != nil || !slices.Equal(files, []string{path}) || !slices.Contains(data.Formats(), transfer.FileList) {
				t.Fatalf("native file offer %v %v %v", files, data.Formats(), err)
			}
			if opens != 0 {
				t.Fatal("drag opened file instead of offering it")
			}
			v.Key(0, ui.KeyEscape)
		})
	}
}
