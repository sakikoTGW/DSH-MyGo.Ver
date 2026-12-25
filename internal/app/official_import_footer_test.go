package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/importer"
)

// importTallHome is a home whose workspace list is longer than the window: the
// picker opens it collapsed, but expanding it has to keep the footer reachable.
func importTallHome() importer.Home {
	home := importer.Home{Path: `E:\DSH-Home`, Sessions: 0}
	for i := 0; i < 18; i++ {
		sessions := []importer.Session{{
			ID:       fmt.Sprintf("session-%02d", i),
			Log:      fmt.Sprintf(`E:\DSH-Home\sessions\--E-W%d--\a\session.v4.jsonl.zstd`, i),
			Bytes:    12,
			Modified: time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local),
		}}
		home.Workspaces = append(home.Workspaces, importer.Workspace{
			Key:      fmt.Sprintf("--E-W%d--", i),
			Label:    fmt.Sprintf("E-W%d", i),
			Sessions: sessions,
		})
		home.Sessions += len(sessions)
	}
	return home
}

// TestImportFooterStaysInsideTheWindow expands a long home and checks the 导入
// button still lands inside the window: a tree that pushes the footer off it
// leaves no way to apply the import.
func TestImportFooterStaysInsideTheWindow(t *testing.T) {
	home := importTallHome()
	a := &desktop{
		importOpen:     true,
		importHomes:    []importer.Home{home},
		importExpanded: map[string]bool{importHomeKey(home.Path): true},
	}
	const width, height = 1280, 820
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, width, height)
	view.Frame()

	rect, ok := view.Find("导入")
	if !ok {
		t.Fatalf("the picker drew no 导入 button: %q", view.Texts())
	}
	if rect.Y < 0 || rect.Y+rect.H > height {
		t.Fatalf("the 导入 button sits at y=%.0f..%.0f, outside the %dpx window", rect.Y, rect.Y+rect.H, height)
	}
	if rect.X < 0 || rect.X+rect.W > width {
		t.Fatalf("the 导入 button sits at x=%.0f..%.0f, outside the %dpx window", rect.X, rect.X+rect.W, width)
	}
}
