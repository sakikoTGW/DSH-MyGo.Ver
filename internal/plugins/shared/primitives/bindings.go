package primitives

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Binding is the subset of the native plugin runtime's primitive binding that
// the renderers in this file read.
//
// The runtime owns the IR and its binding type; this package does not import it,
// so the interface names no runtime type and a runtime binding satisfies it
// structurally, as Go interfaces do. Every method here is one the runtime
// publishes: the attributes of the node, its events, children and styles, the
// per-instance part state, and the interaction flags.
type Binding interface {
	// Name is the IR tag the node was built from.
	Name() string
	// Attr reads one static attribute; ok is false when it is absent.
	Attr(name string) (value any, ok bool)
	// String reads a string attribute, or def when absent.
	String(name, def string) string
	// Bool reads a boolean attribute, or def when absent.
	Bool(name string, def bool) bool
	// Float reads a number attribute, or def when absent.
	Float(name string, def float64) float64
	// Strings reads a string array attribute, or nil when absent.
	Strings(name string) []string
	// Bind wires one event of the node ("onClick", "onChange", "onToggle") to
	// the element, through the logic engine's error isolation.
	Bind(event string, el ui.Element) ui.Element
	// Children renders the node's IR children into the element currently
	// being built; call it inside a ui.Children callback.
	Children()
	// Style applies the node's IR styles, including its hover, focus and
	// disabled states.
	Style(el ui.Element) ui.Element
	// Hovered, Focused and Pressed report the element's interaction state.
	Hovered() bool
	Focused() bool
	Pressed() bool
	// State reads the part state of this plugin instance, and SetState writes
	// it and asks for the next frame.
	State(key string) any
	SetState(key string, value any)
	// Disabled reports whether the node is disabled.
	Disabled() bool
}

// Renderer renders one IR node through its binding. The *ui.Context is the
// frame's, which the runtime holds while it walks the tree.
type Renderer func(c *ui.Context, b Binding) ui.Element

// EventDispatcher is the optional half of a runtime binding: it sends one of
// the node's events from a control the primitive drew inside its own element,
// such as the save control of a settings form. Bind cannot carry that event:
// the runtime dispatches a click from the element the primitive returns, and
// the save control is a child of it.
//
// The runtime's own binding does not implement it yet. A binding that does not
// still renders the whole component; the control inside it has no handler.
type EventDispatcher interface {
	// Dispatch reports the node's named event, as Bind does for the ones it
	// can attach to the element the primitive returns.
	Dispatch(event string)
}

// ChangeValueDispatcher is the optional event bridge for controlled primitives.
// The value is the checked state, selected text or tab index requested by the
// native control.
type ChangeValueDispatcher interface {
	DispatchChange(event string, value any)
}

// ControlledPropsBinding marks a host whose prop values remain authoritative
// after a user interaction. React-host controls use this because a component may
// reject a change without updating its props; the renderer must then restore the
// displayed value from the next render rather than retaining optimistic state.
// It covers every controlled value a renderer reads this way: a check box's or
// switch's state, a field's text, and a tab row's index.
type ControlledPropsBinding interface {
	ControlledProps() bool
}

// FieldCommitter is the optional half of a runtime binding: it hands the text a
// field staged to the plugin's logic, which reads it as the event's value. The
// runtime's own text input already reports its change that way (materialize.go
// dispatches it with Event.Value set). A binding without this interface still
// reports changes through Bind, but without the field text.
type FieldCommitter interface {
	// CommitField dispatches the named field's change with the text the user
	// staged, as `<input onChange>` does on the web.
	CommitField(id, value string)
}

// FocusTargetSetter is the optional half of a runtime binding whose control
// sits inside the element its renderer returns: a field's input inside its
// frame, for instance. A ref focused on the node goes to that control, as the
// official component's ref names the `<input>` rather than the frame around it.
type FocusTargetSetter interface {
	// SetFocusTarget names the element inside the rendered one that takes the
	// keyboard focus.
	SetFocusTarget(el ui.Element)
}

// AnchoredRenderer renders a node that wraps another element, such as a
// tooltip's anchor; the runtime passes the element the node's children built.
type AnchoredRenderer func(c *ui.Context, b Binding, anchor ui.Element) ui.Element

// Renderers returns the renderers this package implements, keyed by the IR tag
// the official component was imported as.
//
// A tag that is absent is not implemented here: the runtime's HTML whitelist
// covers the plain tags, and the components listed as unsupported in
// .research/native-plugin/primitives.md fail at compile time instead.
//
// The runtime registers them after it loads, so that its registry owns the tag
// table:
//
//	for tag, render := range primitives.Renderers(palette, icons) {
//		nativeplugin.RegisterPrimitive(tag, func(b *nativeplugin.PrimitiveBinding) ui.Element {
//			return render(b.Context(), b)
//		})
//	}
func Renderers(pal Palette, icons *IconSet) map[string]Renderer {
	renderers := map[string]Renderer{}
	renderers["Button"] = func(c *ui.Context, b Binding) ui.Element {
		el := Button(c, pal, ButtonProps{
			Variant:  ButtonVariant(b.String("variant", "")),
			Size:     ButtonSize(b.String("size", "")),
			Disabled: b.Disabled() || b.Bool("disabled", false),
			Tooltip:  b.String("title", ""),
		})
		return finishButtonLike(c, b, el)
	}
	renderers["Checkbox"] = func(c *ui.Context, b Binding) ui.Element {
		checked := bindBool(b, "checked", b.Bool("checked", false))
		props := CheckboxProps{
			Checked: checked, Label: b.String("label", ""),
			Disabled: b.Disabled() || b.Bool("disabled", false), Title: b.String("title", ""),
		}
		if dispatcher, ok := b.(ChangeValueDispatcher); ok {
			props.OnChange = func(next bool) { dispatcher.DispatchChange("onChange", next) }
		}
		el := Checkbox(c, pal, props)
		if _, ok := b.(ChangeValueDispatcher); ok {
			return b.Style(el)
		}
		return b.Style(b.Bind("onChange", el))
	}
	renderers["Switch"] = func(c *ui.Context, b Binding) ui.Element {
		on := bindBool(b, "checked", b.Bool("checked", false))
		props := SwitchProps{
			On: on, Label: b.String("label", ""),
			Disabled: b.Disabled() || b.Bool("disabled", false), Title: b.String("title", ""),
		}
		if dispatcher, ok := b.(ChangeValueDispatcher); ok {
			props.OnChange = func(next bool) { dispatcher.DispatchChange("onChange", next) }
		}
		el := Switch(c, pal, props)
		if _, ok := b.(ChangeValueDispatcher); ok {
			return b.Style(el)
		}
		return b.Style(b.Bind("onChange", el))
	}
	renderers["Input"] = func(c *ui.Context, b Binding) ui.Element {
		value := bindString(b, "value", b.String("value", ""))
		props := InputProps{
			Value: value, Placeholder: b.String("placeholder", ""), Label: b.String("label", ""),
			Disabled: b.Disabled() || b.Bool("disabled", false), Invalid: b.Bool("invalid", false),
		}
		if committer, ok := b.(FieldCommitter); ok {
			props.OnChange = func(next string) { committer.CommitField(b.String("id", ""), next) }
		}
		props.Field = func(field ui.Element) { setFocusTarget(b, field) }
		el := Input(c, pal, props)
		if _, ok := b.(FieldCommitter); ok {
			return b.Style(el)
		}
		return b.Style(b.Bind("onChange", el))
	}
	renderers["Select"] = func(c *ui.Context, b Binding) ui.Element {
		value := bindString(b, "value", b.String("value", ""))
		options, _ := b.Attr("options")
		props := SelectProps{
			Value:       value,
			Options:     selectOptions(options),
			Label:       b.String("label", ""),
			Placeholder: b.String("placeholder", ""),
			Disabled:    b.Disabled() || b.Bool("disabled", false),
		}
		if dispatcher, ok := b.(ChangeValueDispatcher); ok {
			props.OnChange = func(next string) { dispatcher.DispatchChange("onChange", next) }
		}
		el := Select(c, pal, props)
		if _, ok := b.(ChangeValueDispatcher); ok {
			return b.Style(el)
		}
		return b.Style(b.Bind("onChange", el))
	}
	renderers["Tabs"] = func(c *ui.Context, b Binding) ui.Element {
		selected := bindInt(b, "selected", int(b.Float("selected", 0)))
		tabs, _ := b.Attr("tabs")
		props := TabsProps{
			Selected: selected,
			Tabs:     tabSpecs(tabs),
			Small:    b.String("size", "") == "sm",
		}
		if dispatcher, ok := b.(ChangeValueDispatcher); ok {
			props.OnChange = func(next int) { dispatcher.DispatchChange("onChange", next) }
		}
		el := Tabs(c, pal, props)
		if _, ok := b.(ChangeValueDispatcher); ok {
			return b.Style(el)
		}
		return b.Style(b.Bind("onChange", el))
	}
	renderers["Icon"] = func(c *ui.Context, b Binding) ui.Element {
		el, err := Icon(c, icons, IconProps{
			Glyph:  b.String("name", b.Name()),
			Weight: IconWeight(b.String("weight", "")),
			Size:   float32(b.Float("size", 0)),
			Label:  b.String("label", ""),
		})
		if err != nil {
			return b.Style(IconPlaceholder(c, pal, float32(b.Float("size", 14))))
		}
		return b.Style(el)
	}
	renderers["StateDot"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(StateDot(c, pal, StateDotProps{
			State:      StateDotState(b.String("state", "")),
			Size:       float32(b.Float("size", 0)),
			Appearance: StateDotAppearance(b.String("appearance", "")),
		}))
	}
	renderers["ShortcutKeys"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ShortcutKeys(c, pal, ShortcutKeysProps{
			Keys:    b.Strings("keys"),
			Variant: ShortcutKeysVariant(b.String("variant", "")),
		}))
	}
	renderers["MarqueeText"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(MarqueeText(c, pal, MarqueeTextProps{
			Text:     b.String("text", ""),
			Hold:     b.Bool("hold", false),
			FontSize: float32(b.Float("fontSize", 0)),
		}))
	}
	renderers["DisclosureRow"] = func(c *ui.Context, b Binding) ui.Element {
		open := bindBool(b, "open", b.Bool("open", false))
		el := DisclosureRow(c, pal, DisclosureRowProps{
			Title:            b.String("title", ""),
			Open:             open,
			Expandable:       b.Bool("expandable", false),
			ExpandOnRowClick: b.Bool("expandOnRowClick", false),
			PreviewChevron:   b.Bool("previewChevron", false),
			Contents:         func(_ *ui.Context, _ ui.Element) { b.Children() },
		})
		return b.Style(b.Bind("onToggle", el))
	}
	renderers["SettingsForm"] = func(c *ui.Context, b Binding) ui.Element {
		el := SettingsForm(c, pal, SettingsFormProps{
			Labels:   settingsFormLabels(b),
			State:    settingsFormState(b),
			OnSave:   func() { dispatchEvent(b, "onClick") },
			Contents: func(_ *ui.Context, _ ui.Element) { b.Children() },
		})
		return b.Style(el)
	}
	renderers["SettingsValueField"] = func(c *ui.Context, b Binding) ui.Element {
		id := b.String("id", "")
		text := bindString(b, "text", b.String("text", ""))
		el := SettingsValueField(c, pal, SettingsValueFieldProps{
			ID:              id,
			Label:           b.String("label", ""),
			Text:            text,
			Hint:            b.String("hint", ""),
			Placeholder:     b.String("placeholder", ""),
			Disabled:        b.Disabled() || b.Bool("disabled", false),
			Invalid:         b.Bool("invalid", false),
			InvalidLabel:    b.String("invalidLabel", ""),
			Overridden:      b.Bool("overridden", false),
			OverriddenLabel: b.String("overriddenLabel", ""),
			ResetLabel:      b.String("resetLabel", ""),
			OnEdit:          func(value string) { commitField(b, id, value) },
		})
		// The field reports the text itself when the binding can carry it;
		// binding the change as well would dispatch it twice.
		if _, ok := b.(FieldCommitter); ok {
			return b.Style(el)
		}
		return b.Style(b.Bind("onChange", el))
	}
	imageAt := func(c *ui.Context, b Binding, maxWidth, maxHeight float32) ui.Element {
		src := b.String("src", b.String("path", ""))
		alt := b.String("alt", "")
		if src != "" {
			if data, err := os.ReadFile(src); err == nil {
				if source, err := ui.DecodeImage(data); err == nil {
					return ui.Image(c, source).MaxWidth(maxWidth).MaxHeight(maxHeight).Fit(ui.Contain)
				}
			}
		}
		return ui.Box(c).Width(maxWidth).Height(maxHeight).Center().Background(pal.BgLayer1).
			Border(.5, pal.BorderL1).Radius(8).Children(func() {
			label := alt
			if label == "" {
				label = src
			}
			if label == "" {
				label = "image"
			}
			ui.Text(c, label).FontSize(12).TextColor(pal.LabelTertiary)
		})
	}
	renderers["ImagePreview"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(imageAt(c, b, 320, 240))
	}
	renderers["DraggableImage"] = renderers["ImagePreview"]
	renderers["ImageLightbox"] = func(c *ui.Context, b Binding) ui.Element {
		if !b.Bool("open", true) {
			return b.Style(ui.Box(c).Size(0, 0))
		}
		return b.Style(ui.Box(c).Fill().Background(ui.RGBA(0, 0, 0, .7)).Center().Children(func() {
			imageAt(c, b, 920, 720)
		}))
	}
	renderers["CodeToolbar"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Row(c).FillWidth().Height(30).Padding(0, 8).Gap(8).AlignItems(ui.Center).Children(func() {
			if label := b.String("label", b.String("language", "")); label != "" {
				ui.Text(c, label).FontSize(12).TextColor(pal.LabelSecondary)
			}
			ui.Text(c, b.String("copyLabel", "Copy")).FontSize(12).TextColor(pal.LabelTertiary).Grow(1)
		}))
	}
	iconWrapper := func(symbol string) Renderer {
		return func(c *ui.Context, b Binding) ui.Element {
			return b.Style(ui.Text(c, symbol).FontSize(14).TextColor(pal.LabelSecondary))
		}
	}
	renderers["LinkIcon"] = iconWrapper("↗")
	renderers["PermissionIcon"] = iconWrapper("⛨")
	renderers["SiteGlyph"] = iconWrapper("◍")
	renderers["FishLogo"] = iconWrapper("◆")
	renderers["BrandWordmark"] = func(c *ui.Context, b Binding) ui.Element {
		label := b.String("label", "DeepSeek")
		return b.Style(ui.Text(c, label).FontSize(16).FontWeight(600).TextColor(pal.LabelPrimary))
	}
	renderers["ConnectionIndicator"] = func(c *ui.Context, b Binding) ui.Element {
		label := b.String("label", b.String("status", ""))
		return b.Style(ui.Row(c).Height(20).Gap(6).AlignItems(ui.Center).Children(func() {
			StateDot(c, pal, StateDotProps{State: StateDotDone})
			if label != "" {
				ui.Text(c, label).FontSize(12).TextColor(pal.LabelSecondary)
			}
		}))
	}
	fileIcon := func(c *ui.Context, b Binding) ui.Element {
		name := b.String("name", b.String("path", ""))
		glyphName := "file"
		switch strings.ToLower(filepath.Ext(name)) {
		case ".go", ".ts", ".tsx", ".js", ".mjs", ".py", ".rs", ".java":
			glyphName = "code"
		case ".md", ".txt":
			glyphName = "document"
		case ".json", ".yaml", ".yml", ".toml":
			glyphName = "settings"
		}
		return b.Style(ui.Text(c, glyphName).FontSize(13).TextColor(pal.LabelSecondary))
	}
	renderers["CodeFileIcon"] = fileIcon
	renderers["FileTypeIcon"] = fileIcon
	renderers["AnimatedRows"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Gap(2).Children(func() { b.Children() }))
	}
	renderers["Menu"] = func(c *ui.Context, b Binding) ui.Element {
		items := make([]MenuItemSpec, 0)
		if raw, ok := b.Attr("items"); ok {
			if list, ok := raw.([]any); ok {
				for _, entry := range list {
					item, _ := entry.(map[string]any)
					if item == nil {
						continue
					}
					label, _ := item["label"].(string)
					shortcut := []string{}
					if values, ok := item["shortcut"].([]any); ok {
						for _, value := range values {
							if text, ok := value.(string); ok {
								shortcut = append(shortcut, text)
							}
						}
					}
					items = append(items, MenuItemSpec{
						Label: label, Shortcut: shortcut,
						Disabled: boolValue(item["disabled"]), Danger: boolValue(item["danger"]),
						Checked: boolValue(item["checked"]), SeparatorBefore: boolValue(item["separatorBefore"]),
					})
				}
			}
		}
		el := Menu(c, pal, MenuProps{
			Items: items, Label: b.String("label", ""), Compact: b.Bool("compact", false),
			MinWidth: float32(b.Float("minWidth", 0)),
		})
		return b.Style(el)
	}
	menuSurface := func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Padding(6).Gap(2).Radius(12).
			Background(pal.Surface).Border(.5, pal.BorderL2).Children(func() { b.Children() }))
	}
	renderers["MenuSurface"] = menuSurface
	renderers["SubmenuPanel"] = menuSurface
	renderers["MenuGroup"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Gap(2).Children(func() {
			if label := b.String("label", b.String("title", "")); label != "" {
				ui.Text(c, label).FontSize(12).TextColor(pal.LabelTertiary).Padding(4, 8)
			}
			b.Children()
		}))
	}
	renderers["MenuRow"] = func(c *ui.Context, b Binding) ui.Element {
		row := ui.ButtonBase(c).Row().FillWidth().Height(32).Padding(0, 8).Gap(8).
			Radius(8).AlignItems(ui.Center).Label(b.String("label", "")).Cursor(ui.CursorPointer)
		if b.Disabled() {
			row.Disabled(true)
		}
		if row.Hovered() && !b.Disabled() {
			row.Background(pal.InteractiveBgHover)
		}
		row.Children(func() { b.Children() })
		return b.Style(b.Bind("onClick", row))
	}
	renderers["ConfigField"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Gap(4).Children(func() {
			if label := b.String("label", b.String("title", "")); label != "" {
				ui.Text(c, label).FontSize(13).TextColor(pal.LabelPrimary)
			}
			if hint := b.String("hint", b.String("description", "")); hint != "" {
				ui.Text(c, hint).FontSize(12).TextColor(pal.LabelTertiary)
			}
			b.Children()
		}))
	}
	renderers["DetailDocument"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() { b.Children() }))
	}
	renderers["QuotePreview"] = func(c *ui.Context, b Binding) ui.Element {
		text := b.String("text", b.String("body", ""))
		return b.Style(ui.Row(c).FillWidth().Padding(4, 10).Gap(6).AlignItems(ui.Stretch).
			BorderWidth(0, 0, 0, 2).BorderColor(pal.Accent).Background(pal.BgLayer1).Children(func() {
			if text != "" {
				ui.Text(c, text).FontSize(12).TextColor(pal.LabelSecondary).SingleLine()
			}
			b.Children()
		}))
	}
	renderers["InlineEditor"] = func(c *ui.Context, b Binding) ui.Element {
		value := b.String("value", "")
		field := Input(c, pal, InputProps{Value: &value, Label: b.String("label", ""), Placeholder: b.String("placeholder", "")})
		return b.Style(b.Bind("onChange", field))
	}
	renderers["RiskConfirmation"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Padding(12).Gap(8).Radius(10).
			Background(pal.BgLayer1).Border(.5, pal.StateErrorPrimary).Children(func() {
			if title := b.String("title", b.String("label", "")); title != "" {
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(pal.StateErrorPrimary)
			}
			b.Children()
		}))
	}
	renderers["ZoomControls"] = func(c *ui.Context, b Binding) ui.Element {
		zoom := b.Float("zoom", 1)
		return b.Style(ui.Row(c).Height(28).Padding(0, 8).Gap(6).Radius(6).
			Background(pal.Surface).Border(.5, pal.BorderL1).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "-").FontSize(13).TextColor(pal.LabelSecondary)
			ui.Text(c, fmt.Sprintf("%d%%", int(zoom*100))).FontSize(12).TextColor(pal.LabelPrimary)
			ui.Text(c, "+").FontSize(13).TextColor(pal.LabelSecondary)
		}))
	}
	blockRenderer := func(c *ui.Context, b Binding) ui.Element {
		title := b.String("title", b.String("label", ""))
		return b.Style(ui.Column(c).FillWidth().Gap(6).Padding(10).Radius(8).
			Background(pal.BgLayer1).Border(.5, pal.BorderL1).Children(func() {
			if title != "" {
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(pal.LabelPrimary).SingleLine()
			}
			b.Children()
		}))
	}
	renderers["SearchField"] = func(c *ui.Context, b Binding) ui.Element {
		value := b.String("value", "")
		el := Input(c, pal, InputProps{
			Value: &value, Placeholder: b.String("placeholder", ""),
			Label: b.String("label", b.String("aria-label", "")), Disabled: b.Disabled(),
		})
		return b.Style(b.Bind("onChange", el))
	}
	renderers["ReadBlock"] = blockRenderer
	renderers["WebBlock"] = blockRenderer
	renderers["SearchBlock"] = blockRenderer
	renderers["TerminalBlock"] = blockRenderer
	renderers["Modal"] = func(c *ui.Context, b Binding) ui.Element {
		if !b.Bool("open", true) {
			return b.Style(ui.Box(c).Size(0, 0))
		}
		backdrop := ui.Box(c).Fill().Background(ui.RGBA(0, 0, 0, .55)).Center().Children(func() {
			panel := ui.Column(c).Width(420).MaxWidthPercent(90).Padding(18).Gap(12).Radius(16).
				Background(pal.Surface).Border(.5, pal.BorderL2)
			if b.Hovered() {
				panel.Background(pal.BgLayer1)
			}
			panel.Children(func() { b.Children() })
		})
		return b.Style(b.Bind("onClose", backdrop))
	}
	renderers["FoldToggle"] = func(c *ui.Context, b Binding) ui.Element {
		expanded := b.Bool("expanded", false)
		hidden := int(b.Float("hidden", 0))
		label := fmt.Sprintf("展开 %d 项", hidden)
		if expanded {
			label = "收起"
		}
		if labels, ok := b.Attr("labels"); ok {
			if table, ok := labels.(map[string]any); ok {
				if expanded {
					if text, ok := table["collapse"].(string); ok && text != "" {
						label = text
					}
				} else if text, ok := table["expand"].(string); ok && text != "" {
					label = fmt.Sprintf(text, hidden)
				}
			}
		}
		el := ui.ButtonBase(c).Row().Height(24).Padding(0, 8).Gap(4).Radius(6).AlignItems(ui.Center).
			Label(label).Cursor(ui.CursorPointer).TextColor(pal.LabelSecondary)
		if el.Hovered() {
			el.Background(pal.InteractiveBgHover)
		}
		el.Children(func() {
			glyph := "▾"
			if expanded {
				glyph = "▴"
			}
			ui.Text(c, glyph).FontSize(12).TextColor(pal.LabelTertiary)
			ui.Text(c, label).FontSize(12).TextColor(pal.LabelSecondary)
		})
		return b.Style(b.Bind("onToggle", el))
	}
	renderers["JsonTree"] = func(c *ui.Context, b Binding) ui.Element {
		var data any
		if raw, ok := b.Attr("data"); ok {
			data = raw
		}
		return b.Style(ui.Column(c).FillWidth().Padding(8).Gap(2).Children(func() {
			renderJSONTree(c, pal, data, 0)
		}))
	}
	renderers["DiffBlock"] = func(c *ui.Context, b Binding) ui.Element {
		var hunks []any
		if raw, ok := b.Attr("diffs"); ok {
			hunks, _ = raw.([]any)
		}
		return b.Style(ui.Column(c).FillWidth().Gap(6).Children(func() {
			for _, raw := range hunks {
				hunk, _ := raw.(map[string]any)
				if hunk == nil {
					continue
				}
				path, _ := hunk["path"].(string)
				oldText, _ := hunk["oldText"].(string)
				newText, _ := hunk["newText"].(string)
				ui.Column(c).FillWidth().Gap(1).Padding(8).Radius(8).
					Background(pal.BgLayer1).Border(.5, pal.BorderL1).Children(func() {
					if path != "" {
						ui.Text(c, path).FontSize(12).TextColor(pal.LabelSecondary).SingleLine()
					}
					for _, line := range strings.Split(oldText, "\n") {
						if line != "" {
							ui.Text(c, "- "+line).FontSize(12).TextColor(pal.StateErrorPrimary).SingleLine()
						}
					}
					for _, line := range strings.Split(newText, "\n") {
						if line != "" {
							ui.Text(c, "+ "+line).FontSize(12).TextColor(pal.StateSuccessPrimary).SingleLine()
						}
					}
				})
			}
		}))
	}
	renderers["Pill"] = func(c *ui.Context, b Binding) ui.Element {
		active := b.Bool("active", false)
		el := ui.ButtonBase(c).Row().Height(24).Padding(0, 10).Gap(4).
			Radius(12).AlignItems(ui.Center).Label(b.String("label", "")).Cursor(ui.CursorPointer)
		if active {
			el.Background(pal.Accent.Alpha(.14)).TextColor(pal.Accent)
		} else {
			el.Background(pal.BgLayer1).TextColor(pal.LabelSecondary)
		}
		el.Children(func() { b.Children() })
		return b.Style(b.Bind("onClick", el))
	}
	renderers["Tag"] = func(c *ui.Context, b Binding) ui.Element {
		el := ui.Row(c).Height(20).Padding(0, 6).Gap(4).Radius(6).AlignItems(ui.Center)
		switch b.String("tone", "outline") {
		case "solid":
			el.Background(pal.Text).TextColor(pal.Canvas)
		case "neutral":
			el.Background(pal.BgLayer2).TextColor(pal.LabelSecondary)
		case "success":
			el.Background(pal.StateSuccessPrimary.Alpha(.14)).TextColor(pal.StateSuccessPrimary)
		case "info":
			el.Background(pal.BrandPrimary.Alpha(.14)).TextColor(pal.BrandPrimary)
		case "warning":
			el.Background(pal.StateWarnPrimary.Alpha(.14)).TextColor(pal.StateWarnLabel)
		case "danger":
			el.Background(pal.StateErrorPrimary.Alpha(.14)).TextColor(pal.StateErrorPrimary)
		case "quiet":
			el.TextColor(pal.LabelTertiary)
		default:
			el.TextColor(pal.LabelTertiary).Border(.5, pal.BorderL2)
		}
		el.Children(func() { b.Children() })
		return b.Style(el)
	}
	renderers["CommandText"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Text(c, b.String("text", "")).FontSize(12).
			TextColor(pal.LabelPrimary).SingleLine())
	}
	renderers["PathLabel"] = func(c *ui.Context, b Binding) ui.Element {
		path := b.String("path", "")
		slash := strings.LastIndexAny(path, "/\\")
		dir, base := "", path
		if slash >= 0 {
			dir, base = path[:slash+1], path[slash+1:]
		}
		return b.Style(ui.Row(c).Gap(0).AlignItems(ui.Center).Children(func() {
			if dir != "" {
				ui.Text(c, dir).FontSize(12).TextColor(pal.LabelTertiary).SingleLine()
			}
			ui.Text(c, base).FontSize(12).TextColor(pal.LabelPrimary).SingleLine()
		}))
	}
	renderers["UserMessageBubble"] = func(c *ui.Context, b Binding) ui.Element {
		return b.Style(ui.Column(c).FillWidth().Padding(10, 12).Radius(12).
			Background(pal.BgLayer1).Children(func() { b.Children() }))
	}
	renderers["TextShimmer"] = func(c *ui.Context, b Binding) ui.Element {
		if text := b.String("text", ""); text != "" {
			return b.Style(ui.Text(c, text).FontSize(13).TextColor(pal.LabelSecondary))
		}
		return b.Style(ui.Row(c).AlignItems(ui.Center).Children(func() { b.Children() }))
	}
	renderers["Toast"] = func(c *ui.Context, b Binding) ui.Element {
		// Static: the IR binds no `onDone` event, so a timed banner would
		// fade out with nobody to unmount it and the plugin's own state
		// would still say it shows.
		return b.Style(Toast(c, pal, ToastProps{
			Text:   b.String("text", ""),
			Tone:   ToastTone(b.String("tone", "")),
			Hold:   time.Duration(b.Float("holdMs", 0)) * time.Millisecond,
			Static: true,
		}))
	}
	return renderers
}

// renderJSONTree draws one value of a parsed JSON document. It is read-only and
// bounded by the caller's data; no expander state is invented without an IR
// event to carry it.
func renderJSONTree(c *ui.Context, pal Palette, value any, depth int) {
	if depth > 8 {
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
				ui.Text(c, key).FontSize(12).TextColor(pal.LabelTertiary)
				if scalar, ok := child.(string); ok {
					ui.Text(c, scalar).FontSize(12).TextColor(pal.LabelPrimary)
					return
				}
				renderJSONTree(c, pal, child, depth+1)
			})
		}
	case []any:
		for index, child := range typed {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
				ui.Text(c, fmt.Sprintf("[%d]", index)).FontSize(12).TextColor(pal.LabelTertiary)
				renderJSONTree(c, pal, child, depth+1)
			})
		}
	default:
		ui.Text(c, fmt.Sprint(typed)).FontSize(12).TextColor(pal.LabelPrimary)
	}
}

func boolValue(value any) bool {
	flag, _ := value.(bool)
	return flag
}

// commitField hands one staged value to a runtime that can carry it. A binding
// without FieldCommitter reports the change through Bind instead, without the
// text.
func commitField(b Binding, id, value string) {
	if committer, ok := b.(FieldCommitter); ok {
		committer.CommitField(id, value)
	}
}

// setFocusTarget names the control inside a rendered element that takes the
// focus when a runtime focuses the node, such as a field's input.
func setFocusTarget(b Binding, el ui.Element) {
	if setter, ok := b.(FocusTargetSetter); ok {
		setter.SetFocusTarget(el)
	}
}

// dispatchEvent reports one of the node's events from a control inside the
// element the primitive returns.
func dispatchEvent(b Binding, event string) {
	if dispatcher, ok := b.(EventDispatcher); ok {
		dispatcher.Dispatch(event)
	}
}

// settingsFormLabels decodes SettingsForm's `labels` attribute.
func settingsFormLabels(b Binding) SettingsFormLabels {
	fields := objectAttr(b, "labels")
	return SettingsFormLabels{
		Unavailable: attrString(fields, "unavailable", ""),
		ReadOnly:    attrString(fields, "readOnly", ""),
		SaveFailed:  attrString(fields, "saveFailed", ""),
		Save:        attrString(fields, "save", ""),
		Saving:      attrString(fields, "saving", ""),
	}
}

// settingsFormState decodes SettingsForm's `state` attribute.
//
// Availability and writability default to true when the object does not state
// them: the official form model always carries both, so an absent flag means
// the runtime could not evaluate the model, and blanking a plugin's settings
// page — or claiming a read-only deployment — over that is worse than drawing
// the controls the plugin did send.
func settingsFormState(b Binding) SettingsFormState {
	fields := objectAttr(b, "state")
	return SettingsFormState{
		Available: attrBool(fields, "available", true),
		Writable:  attrBool(fields, "writable", true),
		Dirty:     attrBool(fields, "dirty", false),
		Invalid:   attrBool(fields, "invalid", false),
		Saving:    attrBool(fields, "saving", false),
		Failed:    attrBool(fields, "failed", false),
	}
}

// AnchoredRenderers returns the renderers for the tags that wrap another
// element. The runtime builds the node's children into one element and passes
// it here.
func AnchoredRenderers(pal Palette, icons *IconSet) map[string]AnchoredRenderer {
	return map[string]AnchoredRenderer{
		"Tooltip": func(c *ui.Context, b Binding, anchor ui.Element) ui.Element {
			return WithTooltip(c, pal, anchor, TooltipProps{
				Label:        b.String("label", ""),
				ShortcutKeys: b.Strings("shortcutKeys"),
				Side:         TooltipSide(b.String("side", "")),
				Disabled:     b.Disabled() || b.Bool("disabled", false),
				MaxWidth:     float32(b.Float("maxWidth", 0)),
				Delay:        time.Duration(b.Float("delayMs", 0) * float64(time.Millisecond)),
			})
		},
		"HoverCard": func(c *ui.Context, b Binding, anchor ui.Element) ui.Element {
			return HoverCard(c, pal, anchor, HoverCardProps{
				Preview:  b.Bool("preview", false),
				Width:    float32(b.Float("width", 0)),
				Disabled: b.Disabled() || b.Bool("disabled", false),
			})
		},
	}
}

// finishButtonLike renders a button's label, children, click and styles.
func finishButtonLike(c *ui.Context, b Binding, el ui.Element) ui.Element {
	if label := b.String("label", ""); label != "" {
		el = el.Label(label)
	}
	el = el.Children(func() { b.Children() })
	return b.Style(b.Bind("onClick", el))
}

// boolState, stringState and intState hold a controlled value across frames.
//
// The IR carries the value as an attribute and the runtime echoes a user change
// back through it; keeping both the value and the last attribute seen lets a
// change show at once and still follow an external reset.
type boolState struct{ value, seen bool }

type stringState struct{ value, seen string }

type intState struct{ value, seen int }

// controlledProps reports whether the binding's prop values stay authoritative
// after a user interaction. A binding that says so gets a fresh value from its
// attributes on every frame instead of the value kept from the last one: a
// component that rejects a change by not updating its props — as React-host's
// do — then shows the value it still holds, not the one the control asked for.
func controlledProps(b Binding) bool {
	controlled, ok := b.(ControlledPropsBinding)
	return ok && controlled.ControlledProps()
}

// bindBool returns the value a controlled boolean shows this frame.
func bindBool(b Binding, key string, attr bool) *bool {
	if controlledProps(b) {
		value := attr
		return &value
	}
	if s, ok := b.State(key).(*boolState); ok {
		if s.seen != attr {
			s.value, s.seen = attr, attr
		}
		return &s.value
	}
	s := &boolState{value: attr, seen: attr}
	b.SetState(key, s)
	return &s.value
}

// bindString returns the value a controlled string shows this frame.
func bindString(b Binding, key string, attr string) *string {
	if controlledProps(b) {
		value := attr
		return &value
	}
	if s, ok := b.State(key).(*stringState); ok {
		if s.seen != attr {
			s.value, s.seen = attr, attr
		}
		return &s.value
	}
	s := &stringState{value: attr, seen: attr}
	b.SetState(key, s)
	return &s.value
}

// bindInt returns the value a controlled index shows this frame.
func bindInt(b Binding, key string, attr int) *int {
	if controlledProps(b) {
		value := attr
		return &value
	}
	if s, ok := b.State(key).(*intState); ok {
		if s.seen != attr {
			s.value, s.seen = attr, attr
		}
		return &s.value
	}
	s := &intState{value: attr, seen: attr}
	b.SetState(key, s)
	return &s.value
}

// selectOptions decodes an `options` attribute: the typed slice a caller may
// pass straight through, or the JSON array of objects the IR carries.
func selectOptions(value any) []SelectOption {
	switch options := value.(type) {
	case []SelectOption:
		return options
	case []any:
		decoded := make([]SelectOption, 0, len(options))
		for _, entry := range options {
			fields, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			decoded = append(decoded, SelectOption{
				Value:    attrString(fields, "value", ""),
				Label:    attrString(fields, "label", ""),
				Disabled: attrBool(fields, "disabled", false),
			})
		}
		return decoded
	}
	return nil
}

// tabSpecs decodes a `tabs` attribute the same way.
func tabSpecs(value any) []TabSpec {
	switch tabs := value.(type) {
	case []TabSpec:
		return tabs
	case []any:
		decoded := make([]TabSpec, 0, len(tabs))
		for _, entry := range tabs {
			switch tab := entry.(type) {
			case string:
				decoded = append(decoded, TabSpec{Label: tab})
			case map[string]any:
				decoded = append(decoded, TabSpec{
					Label:    attrString(tab, "label", ""),
					Disabled: attrBool(tab, "disabled", false),
				})
			}
		}
		return decoded
	}
	return nil
}

// objectAttr reads an attribute holding a decoded JSON object, such as the
// `labels` and `state` a settings form is handed.
func objectAttr(b Binding, name string) map[string]any {
	value, _ := b.Attr(name)
	fields, _ := value.(map[string]any)
	return fields
}

// attrString reads a string field of a decoded JSON object.
func attrString(fields map[string]any, name, def string) string {
	if v, ok := fields[name].(string); ok {
		return v
	}
	return def
}

// attrBool reads a boolean field of a decoded JSON object.
func attrBool(fields map[string]any, name string, def bool) bool {
	if v, ok := fields[name].(bool); ok {
		return v
	}
	return def
}
