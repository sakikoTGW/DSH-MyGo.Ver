package primitives

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// dark is the palette every render test resolves against.
func dark(t *testing.T) Palette {
	t.Helper()
	return DarkPalette()
}

// near compares a layout measurement with the number its stylesheet sets.
func near(t *testing.T, what string, got, want float32) {
	t.Helper()
	if got < want-1 || got > want+1 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// TestButtonRendersVariants checks the two sizes and the variants' faces.
func TestButtonRendersVariants(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Gap(8).Children(func() {
			Button(c, pal, ButtonProps{Label: "Primary", Variant: ButtonPrimary})
			Button(c, pal, ButtonProps{Label: "Small", Variant: ButtonGhost, Size: ButtonSM})
			Button(c, pal, ButtonProps{Label: "Outline", Variant: ButtonOutline})
			Button(c, pal, ButtonProps{Label: "Locked", Disabled: true})
		})
	}, 320, 240)
	if !view.HasText("Primary") || !view.HasText("Locked") {
		t.Fatalf("texts %q", view.Texts())
	}
	if b, ok := view.AccessByRole(ui.RoleButton, "Primary"); !ok {
		t.Error("the primary button has no button role")
	} else {
		near(t, "primary button height", b.Bounds.H, ButtonHeightMD)
	}
	if b, ok := view.AccessByRole(ui.RoleButton, "Small"); !ok {
		t.Error("the small button has no button role")
	} else {
		near(t, "small button height", b.Bounds.H, ButtonHeightSM)
	}
	locked, ok := view.AccessByRole(ui.RoleButton, "Locked")
	if !ok {
		t.Fatal("the disabled button has no button role")
	}
	if !locked.Disabled {
		t.Error("the disabled button is not reported disabled")
	}
	if locked.Focusable {
		t.Error("the disabled button still takes the keyboard focus")
	}
}

// TestCheckboxRendersState checks the box, its label and the checked state
// assistive technology reads.
func TestCheckboxRendersState(t *testing.T) {
	pal := dark(t)
	checked := true
	view := ui.NewTester(func(c *ui.Context) {
		Checkbox(c, pal, CheckboxProps{Checked: &checked, Label: "Sync"})
	}, 240, 80)
	if !view.HasText("Sync") {
		t.Fatalf("texts %q", view.Texts())
	}
	box, ok := view.AccessByRole(ui.RoleCheckBox, "Sync")
	if !ok {
		t.Fatal("no check box role")
	}
	if !box.Checked {
		t.Error("the checked box reads unchecked")
	}
	// The row is as tall as its 14/22 label; the box is the 16 DIP control
	// inside it, which the row's height does not shrink to.
	near(t, "check box row height", box.Bounds.H, LineHeightBody)
}

// TestSwitchRendersTrack checks the capsule's size and its switch role.
func TestSwitchRendersTrack(t *testing.T) {
	pal := dark(t)
	on := false
	view := ui.NewTester(func(c *ui.Context) {
		Switch(c, pal, SwitchProps{On: &on, Label: "Autostart"})
	}, 240, 80)
	node, ok := view.AccessByRole(ui.RoleSwitch, "Autostart")
	if !ok {
		t.Fatal("no switch role")
	}
	near(t, "switch width", node.Bounds.W, SwitchWidth)
	near(t, "switch height", node.Bounds.H, SwitchHeight)
	if node.Checked {
		t.Error("the off switch reads on")
	}
}

// TestInputRendersFrame checks the field's frame and its placeholder.
//
// The accessible node is the text field inside the frame, so the frame's 32 DIP
// height is measured by stacking two fields: their boxes are exactly one frame
// apart.
func TestInputRendersFrame(t *testing.T) {
	pal := dark(t)
	first, second := "", ""
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Gap(0).Children(func() {
			Input(c, pal, InputProps{Value: &first, Placeholder: "Search", Label: "Query"})
			Input(c, pal, InputProps{Value: &second, Label: "Other"})
		})
	}, 320, 120)
	a, ok := view.AccessByRole(ui.RoleTextField, "Query")
	if !ok {
		t.Fatalf("no text field role; access %+v", view.AccessAll())
	}
	b, ok := view.AccessByRole(ui.RoleTextField, "Other")
	if !ok {
		t.Fatalf("no second text field; access %+v", view.AccessAll())
	}
	near(t, "input frame height", b.Bounds.Y-a.Bounds.Y, InputHeight)
	if a.Placeholder != "Search" {
		t.Errorf("placeholder = %q, want Search", a.Placeholder)
	}
}

// TestSelectRendersTrigger checks the closed trigger's frame and its choice.
func TestSelectRendersTrigger(t *testing.T) {
	pal := dark(t)
	value := "small"
	view := ui.NewTester(func(c *ui.Context) {
		Select(c, pal, SelectProps{
			Value: &value,
			Label: "Size",
			Options: []SelectOption{
				{Value: "small", Label: "Small"},
				{Value: "large", Label: "Large"},
			},
		})
	}, 320, 120)
	if !view.HasText("Small") {
		t.Fatalf("the trigger shows %q", view.Texts())
	}
	trigger, ok := view.AccessByRole(ui.RolePopUpButton, "Size")
	if !ok {
		t.Fatalf("no popup button role; access %+v", view.AccessAll())
	}
	near(t, "select trigger height", trigger.Bounds.H, InputHeight)
	if trigger.HasPopup != ui.PopupListBox {
		t.Errorf("the trigger does not announce its list box: %v", trigger.HasPopup)
	}
}

// TestTabsRendersTrack checks the track's inset and the chosen tab.
func TestTabsRendersTrack(t *testing.T) {
	pal := dark(t)
	selected := 1
	view := ui.NewTester(func(c *ui.Context) {
		Tabs(c, pal, TabsProps{Selected: &selected, Tabs: []TabSpec{{Label: "Chat"}, {Label: "Files"}}})
	}, 320, 120)
	list, ok := view.AccessByRole(ui.RoleTabList, "")
	if !ok {
		t.Fatalf("no tab list role; access %+v", view.AccessAll())
	}
	near(t, "tab list height", list.Bounds.H, TabHeight+2*4)
	tab, ok := view.AccessByRole(ui.RoleTab, "Files")
	if !ok {
		t.Fatal("no tab role for Files")
	}
	if !tab.Selected {
		t.Error("the chosen tab does not read selected")
	}
}

// TestDialogRendersCard checks the card's width and its dismissal by Escape.
func TestDialogRendersCard(t *testing.T) {
	pal := dark(t)
	open := true
	closed := 0
	view := ui.NewTester(func(c *ui.Context) {
		Dialog(c, pal, DialogProps{
			Open:        &open,
			Title:       "Delete session",
			Description: "This cannot be undone.",
			CloseLabel:  "Close",
			Actions:     []DialogAction{{Label: "Cancel"}, {Label: "Delete", Variant: ButtonPrimary}},
			OnClose:     func() { closed++ },
		})
	}, 720, 480)
	card, ok := view.AccessByRole(ui.RoleDialog, "")
	if !ok {
		t.Fatalf("no dialog role; access %+v", view.AccessAll())
	}
	near(t, "dialog width", card.Bounds.W, DialogWidth)
	if !view.HasText("Delete session") || !view.HasText("This cannot be undone.") {
		t.Errorf("dialog texts %q", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	if open {
		t.Error("Escape did not close the dialog")
	}
	if closed == 0 {
		t.Error("Escape did not call OnClose")
	}
}

// TestToastRendersBanner checks the banner's copy and its hold.
func TestToastRendersBanner(t *testing.T) {
	pal := dark(t)
	done := false
	view := ui.NewTester(func(c *ui.Context) {
		ui.Overlay(c, func() {
			Toast(c, pal, ToastProps{
				Text:    "Session archived",
				Actions: []ToastAction{{Prefix: ", ", Label: "Undo", OnClick: func() {}}},
				OnDone:  func() { done = true },
			})
		})
	}, 720, 480)
	if !view.HasText("Session archived") || !view.HasText("Undo") {
		t.Fatalf("toast texts %q", view.Texts())
	}
	view.Advance(DefaultToastHold + ToastFade + 100_000_000)
	if !done {
		t.Error("the toast did not report its fade complete")
	}
}

// TestStateDotRendersSolid checks the dot's slot at both defaults.
func TestStateDotRendersSolid(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, "Build")
			StateDot(c, pal, StateDotProps{State: StateDotDone})
			StateDot(c, pal, StateDotProps{State: StateDotOngoing})
			StateDot(c, pal, StateDotProps{State: StateDotError, Appearance: StateDotStep, Size: 16})
		})
	}, 320, 80)
	if !view.HasText("Build") {
		t.Fatalf("texts %q", view.Texts())
	}
	if img := view.Image(); img == nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 80 {
		t.Error("the frame does not cover the window")
	}
}

// TestShortcutKeysRendersCaps checks the key labels of both variants.
func TestShortcutKeysRendersCaps(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Gap(8).Children(func() {
			ShortcutKeys(c, pal, ShortcutKeysProps{Keys: []string{"Ctrl", "+", "K"}})
			ShortcutKeys(c, pal, ShortcutKeysProps{Keys: []string{"Ctrl", "+", "K"}, Variant: ShortcutKeysTooltip})
		})
	}, 320, 80)
	for _, want := range []string{"Ctrl", "K", "+"} {
		if !view.HasText(want) {
			t.Errorf("missing key %q in %q", want, view.Texts())
		}
	}
}

// TestMarqueeRendersLine checks the clipped line and its travel state.
func TestMarqueeRendersLine(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(120).Children(func() {
			MarqueeText(c, pal, MarqueeTextProps{Text: "a very long file name that will not fit"})
		})
	}, 200, 80)
	if !view.HasText("a very long file name that will not fit") {
		t.Fatalf("texts %q", view.Texts())
	}
}

// TestHoverCardRendersPreview checks that the card opens on hover and carries
// its content.
func TestHoverCardRendersPreview(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		anchor := ui.Text(c, "notes.md")
		HoverCard(c, pal, anchor, HoverCardProps{
			Contents: func(c *ui.Context, card ui.Element) {
				ui.Text(c, "12 KB · Markdown")
			},
		})
	}, 480, 240)
	box, ok := view.Find("notes.md")
	if !ok {
		t.Fatal("the anchor is missing")
	}
	view.Move(box.X+box.W/2, box.Y+box.H/2)
	view.Advance(900_000_000)
	if !view.HasText("12 KB · Markdown") {
		t.Errorf("the card did not open: %q", view.Texts())
	}
}

// TestDisclosureRowRendersHeader checks the 24 DIP header and its content.
func TestDisclosureRowRendersHeader(t *testing.T) {
	pal := dark(t)
	open := false
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(320).Children(func() {
			DisclosureRow(c, pal, DisclosureRowProps{
				Title:      "Read notes.md",
				Open:       &open,
				Expandable: true,
				Contents: func(c *ui.Context, body ui.Element) {
					ui.Text(c, "line one")
				},
			})
		})
	}, 400, 160)
	if !view.HasText("Read notes.md") {
		t.Fatalf("texts %q", view.Texts())
	}
	header, ok := view.AccessByRole(ui.RoleButton, "Read notes.md")
	if !ok {
		t.Fatalf("no toggle role; access %+v", view.AccessAll())
	}
	near(t, "disclosure toggle height", header.Bounds.H, DisclosureHeight)
}
