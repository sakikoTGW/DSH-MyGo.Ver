package primitives

import "github.com/egoist/mygo/ui"

// ButtonVariant is the visual family of a Button: `variant` in the IR node,
// mapping to ui-primitives/src/Button.tsx's ButtonVariant.
type ButtonVariant string

// The variants of Button.tsx, each backed by its `--dsw-alias-button-*` family.
const (
	// ButtonPrimary fills with the brand color (Button.module.css `.primary`).
	ButtonPrimary ButtonVariant = "primary"
	// ButtonGhost has no face until hovered (`.ghost`); it is the default.
	ButtonGhost ButtonVariant = "ghost"
	// ButtonOutline draws a hairline stroke (`.outline`).
	ButtonOutline ButtonVariant = "outline"
	// ButtonToolbar is the translucent face of a toolbar control (`.toolbar`).
	ButtonToolbar ButtonVariant = "toolbar"
)

// ButtonSize is `size` in the IR node: `md` (36 DIP, 12 DIP corners) or `sm`
// (28 DIP, 8 DIP corners).
type ButtonSize string

// The sizes of Button.tsx.
const (
	ButtonMD ButtonSize = "md"
	ButtonSM ButtonSize = "sm"
)

// ButtonProps is the IR attribute subset Button reads.
//
// It maps Button.tsx's props one for one: `label`/children become Label, and
// `variant`, `size`, `disabled` and `onClick` keep their names. The IR node's
// `icon` child, an svgUse node, is resolved by the caller and passed as Icon.
type ButtonProps struct {
	// Label is the button's visible text, and its accessible name when the
	// button shows an icon alone ("label").
	Label string
	// Variant is "variant": primary, ghost, outline or toolbar.
	Variant ButtonVariant
	// Size is "size": md (default) or sm.
	Size ButtonSize
	// Disabled is "disabled": the control refuses input and fades to 0.4.
	Disabled bool
	// Icon is the optional leading 16 DIP icon node.
	Icon *ui.SVG
	// Tooltip is "title", the hover text.
	Tooltip string
	// OnClick is "onClick"; nil for a button that only reports through the
	// runtime's event binding.
	OnClick func()
}

// Button renders ui-primitives/src/Button.tsx.
//
// Geometry and colors follow Button.module.css: an inline row centered on its
// content with a 4 DIP gap, 14/22 text (12/18 and 10 DIP side padding at the
// small size), 12 DIP corners (8 at the small size), and a 0.5 DIP inset
// hairline for the outline variant. Hover, pressed and disabled states replace
// the face as the stylesheet's `:hover`, `:active` and `:disabled` rules do.
// Enter and Space activate it while it has the keyboard focus, as the native
// `<button>` does.
func Button(c *ui.Context, pal Palette, p ButtonProps) ui.Element {
	size := p.Size
	if size != ButtonSM {
		size = ButtonMD
	}
	variant := p.Variant
	if variant == "" {
		variant = ButtonGhost
	}
	b := ui.ButtonBase(c).Shrink(0).Gap(4).Radius(RadiusMD)
	if size == ButtonSM {
		b = b.Height(ButtonHeightSM).Padding(0, 10).FontSize(FontSizeSmall).
			Radius(RadiusSM).FixedLineHeight(LineHeightSmall)
	} else {
		b = b.Height(ButtonHeightMD).Padding(0, 14).FontSize(FontSizeBody).
			FixedLineHeight(LineHeightBody)
	}
	foreground := pal.LabelPrimary
	background := ui.Transparent
	hover := ui.Transparent
	switch variant {
	case ButtonPrimary:
		background = pal.ButtonPrimaryFill
		hover = pal.ButtonPrimaryHover
		foreground = pal.LabelPrimaryForeground
	case ButtonOutline:
		b = b.Border(0.5, ui.Transparent).
			InsetShadow(0, 0, 0, 0.5, pal.BorderL3)
		hover = pal.InteractiveBgHover
	case ButtonToolbar:
		background = pal.ButtonToolbarFill
		hover = pal.ButtonToolbarHover
	default:
		hover = pal.InteractiveBgHover
	}
	if p.Disabled {
		b = b.Disabled(true).DimDisabled(false).Opacity(0.4).Cursor(ui.CursorNotAllowed)
	} else {
		b = b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			background = hover
		}
		if variant == ButtonGhost && b.Pressed() {
			background = pal.InteractiveBgActive
		}
	}
	b = b.Background(background).TextColor(foreground)
	if p.Label != "" {
		b = b.Label(p.Label)
	}
	if p.Tooltip != "" {
		b = b.Tooltip(p.Tooltip)
	}
	b.Children(func() {
		if p.Icon != nil {
			ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
				ui.Icon(c, p.Icon).Size(16, 16)
			})
		}
		if p.Label != "" {
			ui.Text(c, p.Label)
		}
	})
	if !p.Disabled && p.OnClick != nil && b.Clicked() {
		p.OnClick()
	}
	return b
}
