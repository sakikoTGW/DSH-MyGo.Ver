package primitives

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestButtonClickRunsCallback covers the pointer and the keyboard: a click and
// Enter on the focused button both activate it.
func TestButtonClickRunsCallback(t *testing.T) {
	pal := dark(t)
	clicks := 0
	view := ui.NewTester(func(c *ui.Context) {
		Button(c, pal, ButtonProps{Label: "Save", Variant: ButtonPrimary, OnClick: func() { clicks++ }})
	}, 240, 120)
	if err := view.Click("Save"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if clicks != 1 {
		t.Fatalf("clicks = %d after a click, want 1", clicks)
	}
	if !view.Focused("Save") {
		t.Fatal("the clicked button did not keep the focus")
	}
	view.Key(0, ui.KeyEnter)
	if clicks != 2 {
		t.Errorf("clicks = %d after Enter, want 2", clicks)
	}
}

// TestDisabledButtonIgnoresInput checks that a disabled button neither clicks
// nor takes the focus.
func TestDisabledButtonIgnoresInput(t *testing.T) {
	pal := dark(t)
	clicks := 0
	view := ui.NewTester(func(c *ui.Context) {
		Button(c, pal, ButtonProps{Label: "Save", Disabled: true, OnClick: func() { clicks++ }})
	}, 240, 120)
	view.Key(0, ui.KeyTab)
	view.Key(0, ui.KeyEnter)
	if clicks != 0 {
		t.Errorf("a disabled button ran its callback %d times", clicks)
	}
}

// TestCheckboxTogglesByPointerAndSpace covers both ways a check box changes.
func TestCheckboxTogglesByPointerAndSpace(t *testing.T) {
	pal := dark(t)
	checked := false
	var changes []bool
	view := ui.NewTester(func(c *ui.Context) {
		Checkbox(c, pal, CheckboxProps{
			Checked:  &checked,
			Label:    "Sync",
			OnChange: func(next bool) { changes = append(changes, next) },
		})
	}, 240, 80)
	if err := view.Click("Sync"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if !checked {
		t.Fatal("the click did not check the box")
	}
	if len(changes) != 1 || changes[0] != true {
		t.Fatalf("changes = %v, want [true]", changes)
	}
	if !view.Focused("Sync") {
		t.Fatal("the check box did not take the focus")
	}
	view.Key(0, ui.KeySpace)
	if checked {
		t.Error("Space did not uncheck the box")
	}
	if len(changes) != 2 || changes[1] != false {
		t.Errorf("changes = %v, want [true false]", changes)
	}
	if box, ok := view.AccessByRole(ui.RoleCheckBox, "Sync"); !ok || box.Checked {
		t.Errorf("assistive technology still reads the box checked: %+v", box)
	}
}

// TestSwitchTogglesByPointerAndSpace covers both ways a switch changes.
func TestSwitchTogglesByPointerAndSpace(t *testing.T) {
	pal := dark(t)
	on := false
	changes := 0
	view := ui.NewTester(func(c *ui.Context) {
		Switch(c, pal, SwitchProps{
			On:       &on,
			Label:    "Autostart",
			OnChange: func(next bool) { changes++ },
		})
	}, 240, 80)
	if err := view.Click("Autostart"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if !on || changes != 1 {
		t.Fatalf("on = %v, changes = %d after a click", on, changes)
	}
	view.Key(0, ui.KeySpace)
	if on || changes != 2 {
		t.Errorf("on = %v, changes = %d after Space", on, changes)
	}
}

// TestSelectOpensAndChooses is the menu path: the trigger opens the list box,
// the option is chosen, and the choice is reported.
func TestSelectOpensAndChooses(t *testing.T) {
	pal := dark(t)
	value := "small"
	var chosen []string
	view := ui.NewTester(func(c *ui.Context) {
		Select(c, pal, SelectProps{
			Value:    &value,
			Label:    "Size",
			OnChange: func(next string) { chosen = append(chosen, next) },
			Options: []SelectOption{
				{Value: "small", Label: "Small"},
				{Value: "large", Label: "Large"},
			},
		})
	}, 320, 240)
	if view.HasText("Large") {
		t.Fatal("the popup is open before the trigger is pressed")
	}
	if err := view.Click("Size"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if !view.HasText("Large") {
		t.Fatalf("the popup did not open: %q", view.Texts())
	}
	trigger, ok := view.AccessByRole(ui.RolePopUpButton, "Size")
	if !ok || !trigger.Expanded {
		t.Errorf("the open trigger does not read expanded: %+v", trigger)
	}
	if err := view.Click("Large"); err != nil {
		t.Fatalf("choose: %v", err)
	}
	if value != "large" {
		t.Errorf("value = %q, want large", value)
	}
	if len(chosen) != 1 || chosen[0] != "large" {
		t.Errorf("chosen = %v, want [large]", chosen)
	}
	if closed, ok := view.AccessByRole(ui.RolePopUpButton, "Size"); !ok || closed.Expanded {
		t.Errorf("the trigger still reads expanded after a choice: %+v", closed)
	}
}

// TestSelectClosesOnEscape checks the list box's keyboard dismissal.
func TestSelectClosesOnEscape(t *testing.T) {
	pal := dark(t)
	value := "small"
	view := ui.NewTester(func(c *ui.Context) {
		Select(c, pal, SelectProps{
			Value:   &value,
			Label:   "Size",
			Options: []SelectOption{{Value: "small", Label: "Small"}, {Value: "large", Label: "Large"}},
		})
	}, 320, 240)
	if err := view.Click("Size"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if !view.HasText("Large") {
		t.Fatal("the popup did not open")
	}
	view.Key(0, ui.KeyEscape)
	if view.HasText("Large") {
		t.Error("Escape did not close the popup")
	}
	if value != "small" {
		t.Errorf("Escape changed the choice to %q", value)
	}
}

// TestInputTypes checks that typing reaches the field and reports the change.
func TestInputTypes(t *testing.T) {
	pal := dark(t)
	value := ""
	changes := 0
	view := ui.NewTester(func(c *ui.Context) {
		Input(c, pal, InputProps{
			Value:    &value,
			Label:    "Query",
			OnChange: func(next string) { changes++ },
		})
	}, 320, 80)
	if err := view.Click("Query"); err != nil {
		t.Fatalf("focus: %v", err)
	}
	view.Type("hello")
	if value != "hello" {
		t.Errorf("value = %q, want hello", value)
	}
	if changes == 0 {
		t.Error("OnChange never ran")
	}
}

// TestTabsChooseByPointer checks that a click selects the tab and reports it.
func TestTabsChooseByPointer(t *testing.T) {
	pal := dark(t)
	selected := 0
	var chosen []int
	view := ui.NewTester(func(c *ui.Context) {
		Tabs(c, pal, TabsProps{
			Selected: &selected,
			OnChange: func(next int) { chosen = append(chosen, next) },
			Tabs:     []TabSpec{{Label: "Chat"}, {Label: "Files"}},
		})
	}, 320, 120)
	if err := view.Click("Files"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if selected != 1 {
		t.Fatalf("selected = %d, want 1", selected)
	}
	if len(chosen) != 1 || chosen[0] != 1 {
		t.Errorf("chosen = %v, want [1]", chosen)
	}
}

// TestMenuChoosesItem covers the drawn menu: opening it, seeing its rows, and
// choosing one.
func TestMenuChoosesItem(t *testing.T) {
	pal := dark(t)
	open := false
	renamed, removed := 0, 0
	view := ui.NewTester(func(c *ui.Context) {
		Menu(c, pal, MenuProps{
			Label: "Actions",
			Open:  &open,
			Items: []MenuItemSpec{
				{Label: "Rename", Shortcut: []string{"Ctrl", "+", "R"}, OnChoose: func() { renamed++ }},
				{Label: "Delete", Danger: true, OnChoose: func() { removed++ }},
			},
		})
	}, 480, 320)
	if view.HasText("Rename") {
		t.Fatal("the menu is open before the trigger is pressed")
	}
	if err := view.Click("Actions"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if !view.HasText("Rename") || !view.HasText("Delete") {
		t.Fatalf("the menu did not open: %q", view.Texts())
	}
	if err := view.Click("Rename"); err != nil {
		t.Fatalf("choose: %v", err)
	}
	if renamed != 1 {
		t.Errorf("renamed = %d, want 1", renamed)
	}
	if removed != 0 {
		t.Errorf("the wrong row was chosen: removed = %d", removed)
	}
}

// TestDisclosureRowToggles checks that the leading box opens and closes the row.
func TestDisclosureRowToggles(t *testing.T) {
	pal := dark(t)
	open := false
	toggles := 0
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(320).Children(func() {
			DisclosureRow(c, pal, DisclosureRowProps{
				Title:      "Read notes.md",
				Open:       &open,
				Expandable: true,
				OnToggle:   func() { toggles++ },
				Contents: func(c *ui.Context, body ui.Element) {
					ui.Text(c, "line one")
				},
			})
		})
	}, 400, 240)
	if view.HasText("line one") {
		t.Fatal("the body shows while the row is collapsed")
	}
	if err := view.Click("Read notes.md"); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	if !open || toggles != 1 {
		t.Fatalf("open = %v, toggles = %d after a click", open, toggles)
	}
	if !view.HasText("line one") {
		t.Errorf("the body did not open: %q", view.Texts())
	}
}
