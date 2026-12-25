package primitives

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestTooltipDelayOverridesTheThemeInsideThemed checks that a component's own
// half second reaches the native tooltip where the frame builds inside a theme
// of its own, as the right sidebar does, and that the theme around it keeps its
// delay: the anchor carries the override, the context's theme is never swapped.
func TestTooltipDelayOverridesTheThemeInsideThemed(t *testing.T) {
	themed := *ui.DarkTheme()
	themed.TooltipDelay = 2 * time.Second
	var themeSeen time.Duration
	var view *ui.Tester
	view = ui.NewTester(func(c *ui.Context) {
		ui.Themed(c, &themed).Padding(40).Gap(8).Children(func() {
			anchor := ui.ButtonBase(c).Label("打开右侧边栏").Padding(4, 8)
			WithTooltip(c, DarkPalette(), anchor, TooltipProps{
				Label: "提示内容",
				Delay: 250 * time.Millisecond,
			})
			themeSeen = c.Theme().TooltipDelay
		})
	}, 320, 200)

	view.Frame()
	info, ok := view.AccessByRole(ui.RoleButton, "打开右侧边栏")
	if !ok {
		t.Fatalf("anchor not found: %v", view.AccessAll())
	}
	view.Move(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	view.Frame()
	view.Advance(249 * time.Millisecond)
	if view.HasText("提示内容") {
		t.Fatal("the tooltip ignored the component's 250ms and appeared early")
	}
	view.Advance(time.Millisecond)
	if !view.HasText("提示内容") {
		t.Fatalf("the tooltip did not appear at the component's 250ms inside the themed frame: %v", view.Texts())
	}
	if themeSeen != 2*time.Second {
		t.Fatalf("the themed frame's tooltip delay = %v, want its own 2s", themeSeen)
	}
}
