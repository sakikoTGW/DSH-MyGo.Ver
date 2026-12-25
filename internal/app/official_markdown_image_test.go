package app

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func waitForLocalMarkdownImage(t *testing.T, view *ui.Tester, name string, aspect float32) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if image, ok := view.AccessByRole(ui.RoleImage, name); ok && image.Bounds.H > 0 {
			if ratio := image.Bounds.W / image.Bounds.H; math.Abs(float64(ratio-aspect)) < .15 {
				return
			}
		}
		if time.Now().After(deadline) {
			for _, node := range view.AccessAll() {
				if node.Role == ui.RoleImage {
					t.Logf("image: name=%q bounds=%v", node.Name, node.Bounds)
				}
			}
			t.Fatalf("Markdown displayed local image %q as a placeholder: %q", name, view.Texts())
		}
		view.Frame()
		time.Sleep(time.Millisecond)
	}
}

func TestChatAssistantMarkdownLoadsLocalImage(t *testing.T) {
	const localImage = `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="30"><rect width="120" height="30" fill="#1c3930"/></svg>`
	a := readingDesktop(t, []dsh.Message{
		{ID: "1", Role: "user", Text: "看一下这张图。"},
		{ID: "2", Role: "assistant", Text: "![本地图片](local-image.svg)"},
	})
	if err := os.WriteFile(filepath.Join(a.project.Path, "local-image.svg"), []byte(localImage), 0o600); err != nil {
		t.Fatal(err)
	}
	view := readingView(a, 1000, 720)
	waitForLocalMarkdownImage(t, view, "本地图片", 4)
}

func TestRightbarMarkdownLoadsLocalImage(t *testing.T) {
	const localImage = `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="30"><rect width="120" height="30" fill="#1c3930"/></svg>`
	a := rightbarFixture(t)
	if err := os.WriteFile(filepath.Join(a.project.Path, "local-image.svg"), []byte(localImage), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.project.Path, "notes.md"), []byte("![本地图片](local-image.svg)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tab := a.openRightbarRecord("text", "notes.md", false)
	a.rightbarPanel().selectTab(tab.id)
	a.documentPreviewSync(a.documentPreviewAbsolute("notes.md"))
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		documentPreviewMarkdown(a, c)
	}, 800, 600)
	view.SetLocale("zh-CN")
	view.Frame()
	waitForLocalMarkdownImage(t, view, "本地图片", 4)
}
