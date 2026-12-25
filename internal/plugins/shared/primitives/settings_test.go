package primitives

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSettingsFormRendersFrame checks the frame's parts: the read-only notice,
// the plugin's own controls, the failure line and the blocked save control.
func TestSettingsFormRendersFrame(t *testing.T) {
	pal := dark(t)
	saves := 0
	view := ui.NewTester(func(c *ui.Context) {
		SettingsForm(c, pal, SettingsFormProps{
			Labels: SettingsFormLabels{
				ReadOnly:   "Settings are read-only here.",
				SaveFailed: "The save was not accepted.",
				Save:       "Save",
				Saving:     "Saving…",
			},
			State:  SettingsFormState{Available: true, Writable: false, Failed: true},
			OnSave: func() { saves++ },
			Contents: func(c *ui.Context, form ui.Element) {
				ui.Text(c, "Timeout")
			},
		})
	}, 480, 240)
	for _, want := range []string{"Settings are read-only here.", "The save was not accepted.", "Timeout"} {
		if !view.HasText(want) {
			t.Fatalf("text %q missing from %q", want, view.Texts())
		}
	}
	notice, ok := view.AccessByRole(ui.RoleStatus, "Settings are read-only here.")
	if !ok {
		t.Errorf("the read-only notice is not a status line; access %+v", view.AccessAll())
	} else if notice.Bounds.H > LineHeightSmall+1 {
		t.Errorf("the notice's line box is %v, want %v", notice.Bounds.H, LineHeightSmall)
	}
	save, ok := view.AccessByRole(ui.RoleButton, "Save")
	if !ok {
		t.Fatalf("no save control; access %+v", view.AccessAll())
	}
	if !save.Disabled {
		t.Error("the save control is enabled with nothing staged")
	}
	// padding 5/5 around the 13/20 line box.
	near(t, "save control height", save.Bounds.H, LineHeightLabel+2*SettingsSavePadY)
	if err := view.Click("Save"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if saves != 0 {
		t.Errorf("a blocked save ran its handler %d times", saves)
	}
}

// TestSettingsFormSavesStagedEdits checks that a staged edit enables the save
// control and that pressing it reports the save.
func TestSettingsFormSavesStagedEdits(t *testing.T) {
	pal := dark(t)
	saves := 0
	view := ui.NewTester(func(c *ui.Context) {
		SettingsForm(c, pal, SettingsFormProps{
			Labels: SettingsFormLabels{Save: "Save", Saving: "Saving…"},
			State:  SettingsFormState{Available: true, Writable: true, Dirty: true},
			OnSave: func() { saves++ },
		})
	}, 480, 160)
	save, ok := view.AccessByRole(ui.RoleButton, "Save")
	if !ok {
		t.Fatalf("no save control; access %+v", view.AccessAll())
	}
	if save.Disabled {
		t.Fatal("the save control is blocked with a valid staged edit")
	}
	if err := view.Click("Save"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if saves != 1 {
		t.Errorf("saves = %d, want 1", saves)
	}
}

// TestSettingsFormSavingReadsItsOwnCopy checks the label a save in flight shows.
func TestSettingsFormSavingReadsItsOwnCopy(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		SettingsForm(c, pal, SettingsFormProps{
			Labels: SettingsFormLabels{Save: "Save", Saving: "Saving…"},
			State:  SettingsFormState{Available: true, Writable: true, Dirty: true, Saving: true},
		})
	}, 480, 160)
	if !view.HasText("Saving…") || view.HasText("Save") {
		t.Errorf("the saving control reads %q", view.Texts())
	}
	control, ok := view.AccessByRole(ui.RoleButton, "Saving…")
	if !ok {
		t.Fatalf("no save control; access %+v", view.AccessAll())
	}
	if !control.Disabled {
		t.Error("the save control is enabled while a save crosses the wire")
	}
}

// TestSettingsFormUnavailableReplacesControls checks that a namespace the Host
// stopped serving draws its line instead of fields nothing would accept.
func TestSettingsFormUnavailableReplacesControls(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		SettingsForm(c, pal, SettingsFormProps{
			Labels: SettingsFormLabels{Unavailable: "These settings are unavailable.", Save: "Save"},
			State:  SettingsFormState{},
			Contents: func(c *ui.Context, form ui.Element) {
				ui.Text(c, "Timeout")
			},
		})
	}, 480, 160)
	if !view.HasText("These settings are unavailable.") {
		t.Fatalf("texts %q", view.Texts())
	}
	if view.HasText("Timeout") {
		t.Error("the controls render for a namespace nothing serves")
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "Save"); ok {
		t.Error("the save control renders for a namespace nothing serves")
	}
}

// TestSettingsFormRendererReadsItsProps checks the IR path: the `labels` and
// `state` objects, the children, and the save click reported to the node.
func TestSettingsFormRendererReadsItsProps(t *testing.T) {
	pal := dark(t)
	b := newFake("SettingsForm", map[string]any{
		"labels": map[string]any{
			"unavailable": "unavailable", "readOnly": "Read-only here",
			"saveFailed": "Not accepted", "save": "Save", "saving": "Saving…",
		},
		"state": map[string]any{
			"available": true, "writable": false, "dirty": true,
			"invalid": false, "saving": false, "failed": true,
		},
	})
	view := ui.NewTester(func(c *ui.Context) {
		b.children = func() { ui.Text(c, "Timeout") }
		Renderers(pal, nil)["SettingsForm"](c, b)
	}, 480, 240)
	for _, want := range []string{"Read-only here", "Not accepted", "Timeout", "Save"} {
		if !view.HasText(want) {
			t.Fatalf("text %q missing from %q", want, view.Texts())
		}
	}
	if err := view.Click("Save"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if len(b.dispatched) != 1 || b.dispatched[0] != "onClick" {
		t.Errorf("dispatched = %v, want [onClick]", b.dispatched)
	}
}

// TestSettingsValueFieldRendersField checks the field's geometry, its label,
// its draft and the hint under it.
func TestSettingsValueFieldRendersField(t *testing.T) {
	pal := dark(t)
	text := "3000"
	view := ui.NewTester(func(c *ui.Context) {
		SettingsValueField(c, pal, SettingsValueFieldProps{
			ID:          "plugin-config-shell-timeout",
			Label:       "Timeout",
			Text:        &text,
			Hint:        "Milliseconds before a request gives up.",
			Placeholder: "3000",
		})
	}, 400, 200)
	if !view.HasText("Timeout") || !view.HasText("Milliseconds before a request gives up.") {
		t.Fatalf("texts %q", view.Texts())
	}
	field, ok := view.AccessByRole(ui.RoleTextField, "Timeout")
	if !ok {
		t.Fatalf("no text field role; access %+v", view.AccessAll())
	}
	near(t, "field height", field.Bounds.H, SettingsInputHeight)
	if field.Value != "3000" {
		t.Errorf("the field reads %q, want 3000", field.Value)
	}
	if field.Disabled || field.Invalid {
		t.Errorf("a valid, enabled field reads disabled %v invalid %v", field.Disabled, field.Invalid)
	}
	label, ok := view.Find("Timeout")
	if !ok {
		t.Fatal("the label is missing")
	}
	if label.H < LineHeightLabel-1 || label.H > LineHeightLabel+2 {
		t.Errorf("label line box = %v, want about %v", label.H, LineHeightLabel)
	}
}

// TestSettingsValueFieldDisabledAndInvalid checks the two states the field
// reports to assistive technology and the copy each one shows.
func TestSettingsValueFieldDisabledAndInvalid(t *testing.T) {
	pal := dark(t)
	text := "abc"
	view := ui.NewTester(func(c *ui.Context) {
		SettingsValueField(c, pal, SettingsValueFieldProps{
			ID:           "plugin-config-shell-parallel",
			Label:        "Parallel",
			Text:         &text,
			Hint:         "How many run at once.",
			Invalid:      true,
			InvalidLabel: "Enter a number.",
			Disabled:     true,
		})
	}, 400, 200)
	field, ok := view.AccessByRole(ui.RoleTextField, "Parallel")
	if !ok {
		t.Fatalf("no text field role; access %+v", view.AccessAll())
	}
	if !field.Disabled {
		t.Error("the disabled field reads enabled")
	}
	if !field.Invalid {
		t.Error("the invalid field reads valid")
	}
	if !view.HasText("Enter a number.") {
		t.Errorf("the invalid copy is missing from %q", view.Texts())
	}
	if view.HasText("How many run at once.") {
		t.Error("the hint shows in place of the invalid copy")
	}
}

// TestSettingsValueFieldOverriddenStagesReset checks the overridden badge and
// the reset that stages a clear.
func TestSettingsValueFieldOverriddenStagesReset(t *testing.T) {
	pal := dark(t)
	text := "3000"
	resets := 0
	view := ui.NewTester(func(c *ui.Context) {
		SettingsValueField(c, pal, SettingsValueFieldProps{
			ID:              "plugin-config-shell-timeout",
			Label:           "Timeout",
			Text:            &text,
			Overridden:      true,
			OverriddenLabel: "Override",
			ResetLabel:      "Reset",
			OnReset:         func() { resets++ },
		})
	}, 400, 200)
	if !view.HasText("Override") || !view.HasText("Reset") {
		t.Fatalf("texts %q", view.Texts())
	}
	badge, ok := view.Find("Override")
	if !ok {
		t.Fatal("the overridden badge is missing")
	}
	near(t, "badge line box", badge.H, LineHeightTag)
	if err := view.Click("Reset"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if resets != 1 {
		t.Errorf("resets = %d, want 1", resets)
	}
}

// TestSettingsValueFieldCommitsTheDraft checks the IR path: the value typed
// into the field reaches the runtime as one committed change, keyed by the
// field's id, and the change is not dispatched a second time.
func TestSettingsValueFieldCommitsTheDraft(t *testing.T) {
	pal := dark(t)
	b := newFake("SettingsValueField", map[string]any{
		"id":    "plugin-config-shell-timeout",
		"label": "Timeout",
		"text":  "",
	})
	view := ui.NewTester(func(c *ui.Context) {
		Renderers(pal, nil)["SettingsValueField"](c, b)
	}, 400, 200)
	focus(t, view, ui.RoleTextField, "Timeout")
	view.Type("2500")
	if got := b.state["text"].(*stringState).value; got != "2500" {
		t.Errorf("the field's own state = %q, want 2500", got)
	}
	if len(b.commits) != 1 {
		t.Fatalf("commits = %+v, want one", b.commits)
	}
	if want := (fieldCommit{id: "plugin-config-shell-timeout", value: "2500"}); b.commits[0] != want {
		t.Errorf("commit = %+v, want %+v", b.commits[0], want)
	}
	if len(b.bound) != 0 {
		t.Errorf("the committed change was bound as well: %v", b.bound)
	}
}

// TestSettingsValueFieldWithoutCommitterBindsTheChange covers a binding that
// cannot carry the text, as the runtime's own does today: the change is still
// reported, through Bind, and the primitive does not pretend to have committed
// a value.
func TestSettingsValueFieldWithoutCommitterBindsTheChange(t *testing.T) {
	pal := dark(t)
	b := newFake("SettingsValueField", map[string]any{"id": "field", "label": "Timeout", "text": ""})
	plain := plainBinding{Binding: b}
	view := ui.NewTester(func(c *ui.Context) {
		Renderers(pal, nil)["SettingsValueField"](c, plain)
	}, 400, 200)
	focus(t, view, ui.RoleTextField, "Timeout")
	view.Type("2500")
	if len(b.commits) != 0 {
		t.Errorf("a binding with no FieldCommitter recorded %+v", b.commits)
	}
	if len(b.bound) == 0 || b.bound[0] != "onChange" {
		t.Errorf("bound events = %v, want onChange", b.bound)
	}
}

// focus clicks the center of the named control, for a page whose label is a
// text run of its own rather than the control's accessible name.
func focus(t *testing.T, view *ui.Tester, role ui.Role, name string) {
	t.Helper()
	control, ok := view.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %v named %q; access %+v", role, name, view.AccessAll())
	}
	view.ClickAt(control.Bounds.X+control.Bounds.W/2, control.Bounds.Y+control.Bounds.H/2)
}

// TestToastRendererRendersText checks the static banner the IR path draws: its
// copy, its place at the top of the layer, and no clock of its own.
func TestToastRendererRendersText(t *testing.T) {
	pal := dark(t)
	b := newFake("Toast", map[string]any{"text": "Settings saved"})
	view := ui.NewTester(func(c *ui.Context) {
		ui.Overlay(c, func() { Renderers(pal, nil)["Toast"](c, b) })
	}, 720, 320)
	if !view.HasText("Settings saved") {
		t.Fatalf("texts %q", view.Texts())
	}
	if view.FramePending() {
		t.Error("the static banner keeps asking for frames")
	}
	text, ok := view.Find("Settings saved")
	if !ok {
		t.Fatal("the banner copy is missing")
	}
	// `.toast` sits at `top: 40px` with `padding: 12px 16px`.
	if text.Y < ToastTop+12-1 || text.Y > ToastTop+12+2 {
		t.Errorf("banner text y = %v, want about %v", text.Y, ToastTop+12)
	}
	if text.X < 0 || text.X+text.W > 720 {
		t.Errorf("the banner is outside the window: %+v", text)
	}
}

// TestToastStaticHoldsItsOpacity checks the static banner's own path in Toast:
// no fade timer, so no OnDone and no frame request.
func TestToastStaticHoldsItsOpacity(t *testing.T) {
	pal := dark(t)
	done := false
	view := ui.NewTester(func(c *ui.Context) {
		ui.Overlay(c, func() {
			Toast(c, pal, ToastProps{Text: "Settings saved", Static: true, OnDone: func() { done = true }})
		})
	}, 720, 320)
	if !view.HasText("Settings saved") {
		t.Fatalf("texts %q", view.Texts())
	}
	if view.FramePending() {
		t.Error("the static banner keeps asking for frames")
	}
	view.Advance(DefaultToastHold + ToastFade + 100_000_000)
	if done {
		t.Error("the static banner reported a fade it never ran")
	}
}

// TestToastFadesToNothing checks the timed banner's end state: after the hold
// and the fade it reads fully transparent instead of snapping back to opaque.
func TestToastFadesToNothing(t *testing.T) {
	pal := dark(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Overlay(c, func() {
			Toast(c, pal, ToastProps{Text: "Settings saved"})
		})
	}, 720, 320)
	visible := view.Image()
	if visible == nil {
		t.Fatal("no frame")
	}
	// The banner is centered across the window; a point at the layer's left
	// edge shows what covers the window when the banner is gone.
	const bannerY = int(ToastTop + 22)
	if sameColor(visible, 360, bannerY, 20, bannerY) {
		t.Fatal("the banner is not painted before the fade")
	}
	view.Advance(DefaultToastHold + ToastFade + 100_000_000)
	after := view.Image()
	if after == nil {
		t.Fatal("no frame after the fade")
	}
	if !sameColor(after, 360, bannerY, 20, bannerY) {
		t.Error("the banner is still painted after its fade")
	}
	if view.FramePending() {
		t.Error("the faded banner keeps asking for frames")
	}
}

// sameColor reports whether two points of img paint the same pixel.
func sameColor(img image.Image, ax, ay, bx, by int) bool {
	if img == nil {
		return false
	}
	bounds := img.Bounds()
	for _, point := range [][2]int{{ax, ay}, {bx, by}} {
		if point[0] < bounds.Min.X || point[0] >= bounds.Max.X ||
			point[1] < bounds.Min.Y || point[1] >= bounds.Max.Y {
			return false
		}
	}
	left := color.RGBAModel.Convert(img.At(ax, ay)).(color.RGBA)
	right := color.RGBAModel.Convert(img.At(bx, by)).(color.RGBA)
	return left == right
}
