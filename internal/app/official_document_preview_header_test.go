package app

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDocumentPreviewHeaderSeparatesNameFromFolder(t *testing.T) {
	for _, width := range []int{320, 720} {
		name := fmt.Sprintf("file-header-%d", width)
		t.Run(name, func(t *testing.T) {
			a := &desktop{}
			a.project.Path = t.TempDir()
			const file = "验收记录与多工作区升级检查报告-最终版-2026.md"
			const folder = "文档/发布说明"
			path := filepath.Join(a.project.Path, folder, file)
			v := ui.NewTester(func(c *ui.Context) {
				if width == 320 {
					c.SetTheme(ui.LightTheme())
				} else {
					c.SetTheme(workbenchTheme)
				}
				c.Root().Background(c.Theme().Background)
				documentPreviewHeader(a, c, path)
			}, width, 92)
			v.SetLocale("zh-CN")
			v.Frame()
			v.Frame()
			readingShot(t, v, name)
			base, ok := v.Find(file)
			reload, found := v.Find("重新读取文件")
			if !ok || !found || base.W < 64 || base.X+base.W > reload.X || reload.X+reload.W > float32(width) {
				t.Errorf("file header overlap: name %+v reload %+v", base, reload)
			}
			if _, duplicate := v.Find(folder + "/" + file); duplicate {
				t.Error("folder repeats the file name")
			}
			if width == 720 {
				if dir, ok := v.Find(folder); !ok || dir.X+dir.W > reload.X {
					t.Errorf("missing parent directory: %+v", dir)
				}
			}
			if _, ok := v.Find(path); !ok {
				t.Error("full path is no longer accessible")
			}
		})
	}
}
