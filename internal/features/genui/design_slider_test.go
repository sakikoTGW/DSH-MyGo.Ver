package genui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDesignSliderKeyboardDoesNotConsumeAnUnrelatedPointerRelease(t *testing.T) {
	for _, base := range []bool{false, true} {
		for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
			t.Run(fmt.Sprintf("base=%v/key=%v", base, key), func(t *testing.T) {
				value, commits := 50.0, 0
				tester := ui.NewTester(func(c *ui.Context) {
					ui.Column(c).Padding(12).Gap(20).Children(func() {
						ui.Button(c, "Outside").Width(100)
						var slider ui.Element
						if base {
							slider = ui.SliderBase(c, &value, 0, 100).Height(24).FillWidth().Label("Value")
							designSliderBaseInput(c, slider, &value, 0, 100, 5, func() { commits++ })
						} else {
							slider = ui.Slider(c, &value, 0, 100).Step(5).FillWidth().Label("Value")
							designSliderInput(c, slider, &value, 0, 100, 5, func() { commits++ })
						}
					})
				}, 360, 180)
				outside, ok := tester.Find("Outside")
				if !ok {
					t.Fatal("outside press target is absent")
				}
				slider, ok := tester.AccessByRole(ui.RoleSlider, "Value")
				if !ok {
					t.Fatal("slider is absent")
				}
				tester.Press(outside.X+outside.W/2, outside.Y+outside.H/2)
				tester.Move(slider.Bounds.X+slider.Bounds.W*.85, slider.Bounds.Y+slider.Bounds.H/2)
				tester.Release(slider.Bounds.X+slider.Bounds.W*.85, slider.Bounds.Y+slider.Bounds.H/2)
				if value != 50 || commits != 0 {
					t.Fatalf("unrelated release changed slider: value=%g commits=%d", value, commits)
				}
				tester.Key(0, ui.KeyTab)
				focused, ok := tester.AccessByRole(ui.RoleSlider, "Value")
				if !ok || !focused.Focused {
					t.Fatal("Tab did not focus slider")
				}
				tester.Key(0, key)
				if value != 50 || commits != 0 {
					t.Fatalf("keyboard click consumed stale pointer: value=%g commits=%d", value, commits)
				}
				tester.Key(0, ui.KeyEnd)
				if value != 100 || commits != 1 {
					t.Fatalf("End must still commit exactly once: value=%g commits=%d", value, commits)
				}
			})
		}
	}
}
