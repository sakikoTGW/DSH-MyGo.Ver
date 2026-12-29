package markdown

import (
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"testing"
)

func TestInlineFileLinkNativeDrag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "集成 学习.ipynb")
	calls, opened := 0, 0
	source := "See [集成 学习.ipynb](file:///example.ipynb) for the details."
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Selectable().Children(func() {
			View(c, source, &Options{ShareSelection: true, OnLink: func(string) { opened++ }, LinkTarget: func(c *ui.Context, target ui.Element, dest string) {
				target.DragDataFrom(func() transfer.Data {
					calls++
					d, err := transfer.FileData(path)
					if err != nil {
						t.Fatal(err)
					}
					return d
				}, transfer.DragOptions{Operations: transfer.Copy})
			}})
		})
	}, 600, 200)
	r, ok := tt.Find("集成 学习.ipynb")
	if !ok {
		t.Fatal("file link missing")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x+40, y+30)
	tt.Frame()
	if calls != 1 || opened != 0 {
		t.Fatalf("drag calls=%d opened=%d", calls, opened)
	}
}
