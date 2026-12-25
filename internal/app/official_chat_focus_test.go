package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOfficialChatActionsFocusWithinKeepsLayout(t *testing.T) {
	a := &desktop{}
	rows := []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "First question"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "First answer"},
		{ID: "3", Role: "user", Kind: "text", Text: "Next question"},
		{ID: "4", Role: "assistant", Kind: "text", Text: "Next answer"},
	}
	a.transcript.rows = rows
	a.sessionMeta = sessionMeta{
		messageTimes: map[int64]int64{1: 60_000, 2: 120_000, 3: 180_000, 4: 240_000},
		messageTurns: map[int64]int{2: 1, 4: 2},
		turnStarts:   map[int]int64{1: 60_000, 2: 180_000},
		turnEnds:     map[int]int64{1: 120_000, 2: 240_000},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Gap(12).Background(ui.RGB(255, 255, 255)).Children(func() {
			for _, m := range rows {
				if m.Role == "user" {
					a.userNodeView(c, m)
				} else {
					a.assistantNodeView(c, m, false)
				}
			}
		})
	}, 720, 500)
	view.SetLocale("zh-CN")
	view.Move(4, 4) // Keep hover outside all four rows throughout keyboard navigation.

	type actionBounds struct{ button, clock ui.Rect }
	var initial [4]actionBounds
	check := func(focused int) {
		t.Helper()
		var buttons []ui.AccessInfo
		for _, node := range view.AccessAll() {
			if node.Role == ui.RoleButton && node.Name == "复制" {
				buttons = append(buttons, node)
			}
		}
		if len(buttons) != len(rows) {
			t.Fatalf("focus %d: expected a mounted copy button per message, got %d", focused, len(buttons))
		}
		img := view.Image()
		bg := img.RGBAAt(4, 4)
		// Sample the glyph inside the button, excluding any keyboard focus ring.
		// The clock independently checks that the whole actions row is revealed.
		hasInk := func(r ui.Rect, inset int) bool {
			for y := int(r.Y) + inset; y < int(r.Y+r.H)-inset; y++ {
				for x := int(r.X) + inset; x < int(r.X+r.W)-inset; x++ {
					if img.RGBAAt(x, y) != bg {
						return true
					}
				}
			}
			return false
		}
		for i, button := range buttons {
			if button.Focused != (i == focused) {
				t.Fatalf("expected focus on row %d, row %d focused=%v", focused, i, button.Focused)
			}
			ms := a.sessionMeta.messageTimes[int64(i+1)]
			clock, ok := view.Find(messageClockText(ms, messageClockNow(), false))
			if !ok || clock.W <= 0 || button.Bounds.W != 28 || button.Bounds.H != 28 {
				t.Fatalf("row %d lost its reserved actions: copy=%+v clock=%+v", i, button.Bounds, clock)
			}
			bounds := actionBounds{button.Bounds, clock}
			if focused == -1 {
				initial[i] = bounds
			} else if bounds != initial[i] {
				t.Fatalf("focus %d moved row %d actions from %+v to %+v", focused, i, initial[i], bounds)
			}
			want := i >= 2 || i == focused
			iconInk, clockInk := hasInk(button.Bounds, 5), hasInk(clock, 1)
			if iconInk != want || clockInk != want {
				t.Fatalf("focus %d, row %d: copy visible=%v clock visible=%v, want both %v", focused, i, iconInk, clockInk, want)
			}
		}
	}

	check(-1)
	for _, i := range []int{0, 1, 2} {
		view.Key(0, ui.KeyTab)
		check(i)
	}
	view.Key(ui.Shift, ui.KeyTab)
	check(1)
}
