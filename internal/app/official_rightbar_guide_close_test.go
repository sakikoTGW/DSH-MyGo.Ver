package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRightbarGuideCloseButton(t *testing.T) {
	for _, sole := range []bool{true, false} {
		name := "multiple tabs"
		if sole {
			name = "sole guide"
		}
		t.Run(name, func(t *testing.T) {
			a := rightbarFixture(t)
			state := a.rightbarPanel()
			if sole {
				for _, tab := range append([]*rightbarTabRecord(nil), state.tabs...) {
					a.removeRightbarRecord(state, tab.id)
				}
			}
			var retained *rightbarTabRecord
			if !sole {
				retained = state.tabs[0]
			}
			guide := a.openRightbarRecord("guide", "", false)
			view := ui.NewTester(a.view, 1600, 800)
			view.SetLocale("zh-CN")
			view.Frame()
			chip, found := view.AccessByRole(ui.RoleButton, "开始")
			if !found {
				t.Fatal("guide tab missing")
			}
			view.Move(chip.Bounds.X+chip.Bounds.W-12, chip.Bounds.Y+chip.Bounds.H/2)
			view.Frame()
			button, ok := view.Find("关闭标签页 · 开始")
			if !ok {
				t.Fatal("guide close button missing")
			}
			view.ClickAt(button.X+button.W/2, button.Y+button.H/2)
			view.Frame()
			if sole {
				if a.rightbarPaneOpen() || state.dock.Expanded() {
					t.Fatal("closing sole guide did not collapse sidebar")
				}
				if state.record(guide.id) != guide {
					t.Fatal("closing sole guide discarded its occurrence")
				}
				a.nativeSidebarRightSetExpanded(true)
				view.Frame()
				if !a.rightbarPaneOpen() || state.record(guide.id) != guide || !view.HasText("开始") {
					t.Fatal("reopening did not restore guide")
				}
			} else {
				if state.record(guide.id) != nil {
					t.Fatal("guide was not closed")
				}
				if state.record(retained.id) != retained || !a.rightbarPaneOpen() {
					t.Fatal("closing guide discarded another tab or collapsed sidebar")
				}
			}
		})
	}
}
