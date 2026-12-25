package reacthost

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// View materializes the shadow tree as MyGo widgets, once per frame.
func (h *Host) View(c *ui.Context) ui.Element {
	return h.build(c, h.root)
}

func (h *Host) build(c *ui.Context, n *Node) ui.Element {
	if n.Kind == KindText {
		return ui.Text(c, n.Text)
	}
	element := h.styled(n, h.buildElement(c, n))
	// A component that took a ref holds this node's handle through
	// getPublicInstance; binding it here is what lets focus() and select() reach
	// the control the frame draws. Native primitives bind it inside
	// buildNativePrimitive, where a field can point at its input.
	if !strings.HasPrefix(n.Type, "native:") {
		if ref := h.refs[n.ID]; ref != nil {
			element = element.Bind(ref)
		}
		h.reportInteractions(n, element)
		element = h.attachInput(n, element)
	}
	return element
}

// attachInput binds the pointer events a native control reports through a
// callback: a click and a double click. The rest reach the component as state
// changes (reportInteractions) or from the primitive's own actions.
//
// A click goes through OnClick, which runs after the build. A double click is
// read while building, as MyGo's own controls read it: the action element of a
// later pass no longer sees the press that made the pair.
func (h *Host) attachInput(n *Node, element ui.Element) ui.Element {
	key := n.EventKey()
	if n.HasEvent("onDoubleClick") && element.DoubleClicked() {
		h.dispatchEvent(key, "onDoubleClick")
	}
	if n.HasEvent("onClick") {
		element = element.OnClick(func() { h.dispatchEvent(key, "onClick") })
	}
	return element
}

// reportInteractions tells the component about the pointer and focus changes
// its control went through since the last frame, as onPointerEnter, onPointerLeave,
// onFocus and onBlur fire in the browser when they happen. The frame knows the
// state, so the ones whose handler the node carries are dispatched here.
func (h *Host) reportInteractions(n *Node, element ui.Element) {
	if !n.HasEvent("onPointerEnter") && !n.HasEvent("onPointerLeave") &&
		!n.HasEvent("onFocus") && !n.HasEvent("onBlur") {
		return
	}
	key := n.EventKey()
	previous := h.interactions[n.ID]
	hover, focus := element.Hovered(), element.Focused()
	if hover != previous.hover {
		event := "onPointerLeave"
		if hover {
			event = "onPointerEnter"
		}
		if n.HasEvent(event) {
			h.dispatchEvent(key, event)
		}
	}
	if focus != previous.focus {
		event := "onBlur"
		if focus {
			event = "onFocus"
		}
		if n.HasEvent(event) {
			h.dispatchEvent(key, event)
		}
	}
	h.interactions[n.ID] = interaction{hover: hover, focus: focus}
}

// dispatchEvent hands a native event to the component's handler in goja.
func (h *Host) dispatchEvent(key float64, kind string) {
	if h.Dispatch == nil || key == 0 {
		return
	}
	h.Dispatch(key, kind, "{}")
}

func (h *Host) buildElement(c *ui.Context, n *Node) ui.Element {
	if strings.HasPrefix(n.Type, "native:") {
		return h.buildNativePrimitive(c, n, strings.TrimPrefix(n.Type, "native:"))
	}
	switch n.Type {
	case "#root":
		return h.container(c, n, ui.Column)
	case "tooltip":
		// A tooltip is a presentation wrapper: its one child is the widget.
		if len(n.Children) == 1 {
			return h.build(c, n.Children[0])
		}
		return h.container(c, n, ui.Column)
	case "button":
		label := n.PropString("aria-label")
		if label == "" {
			label = n.PropString("label")
		}
		element := ui.ButtonBase(c).Label(label).Cursor(ui.CursorPointer)
		if n.PropBool("disabled") {
			element = element.Disabled(true)
		}
		if len(n.Children) > 0 {
			element.Children(func() {
				for _, child := range n.Children {
					h.build(c, child)
				}
			})
		}
		return element
	case "icon":
		return ui.Text(c, iconGlyph(n.PropString("name")))
	case "row", "list", "toolbar":
		return h.container(c, n, ui.Row)
	default:
		return h.container(c, n, ui.Column)
	}
}

func (h *Host) buildNativePrimitive(c *ui.Context, n *Node, name string) ui.Element {
	binding := &primitiveBinding{host: h, ctx: c, node: n}
	switch name {
	case "ButtonIcon":
		return ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() { binding.Children() })
	case "InputWrap":
		return ui.Row(c).AlignItems(ui.Center).Children(func() { binding.Children() })
	case "Tooltip", "HoverCard":
		if render := h.anchoredRenderers[name]; render != nil {
			var anchor ui.Element
			switch len(n.Children) {
			case 0:
				anchor = ui.Box(c).Size(0, 0)
			case 1:
				anchor = h.build(c, n.Children[0])
			default:
				anchor = ui.Row(c).Children(func() { binding.Children() })
			}
			return render(c, binding, anchor)
		}
	}
	if render := h.primitiveRenderers[name]; render != nil {
		element := render(c, binding)
		target := element
		if binding.focusTarget.Valid() {
			target = binding.focusTarget
		}
		if ref := h.refs[n.ID]; ref != nil {
			target.Bind(ref)
		}
		h.reportInteractions(n, target)
		return h.attachInput(n, element)
	}
	return ui.Text(c, "unsupported native primitive: "+name)
}

// styled applies the className's build-time style to one control.
func (h *Host) styled(n *Node, element ui.Element) ui.Element {
	if h.styles == nil {
		return element
	}
	style := h.styles.For(n.Props)
	if style == nil {
		return element
	}

	if display, ok := style["display"].(string); ok && display == "none" {
		element = element.Hidden(true)
	}
	if direction, ok := style["flexDirection"].(string); ok {
		if direction == "row" {
			element = element.Row()
		} else {
			element = element.Column()
		}
	}
	if align, ok := alignOf(style["alignItems"]); ok {
		element = element.AlignItems(align)
	}
	if align, ok := alignOf(style["justifyContent"]); ok {
		element = element.Justify(align)
	}
	if value, ok := styleNumber(style["width"]); ok {
		element = element.Width(value)
	}
	if value, ok := styleNumber(style["height"]); ok {
		element = element.Height(value)
	}
	if value, ok := styleNumber(style["minWidth"]); ok {
		element = element.MinWidth(value)
	}
	if value, ok := styleNumber(style["maxWidth"]); ok {
		element = element.MaxWidth(value)
	}
	if value, ok := styleNumber(style["minHeight"]); ok {
		element = element.MinHeight(value)
	}
	if value, ok := styleNumber(style["flexGrow"]); ok && value > 0 {
		element = element.Grow(value)
	}
	if value, ok := styleNumber(style["flexShrink"]); ok {
		element = element.Shrink(value)
	}
	if value, ok := styleNumber(style["gap"]); ok {
		element = element.Gap(value)
	}
	if value, ok := styleNumber(style["fontSize"]); ok {
		element = element.FontSize(value)
	}
	if value, ok := styleNumber(style["lineHeight"]); ok {
		element = element.LineHeight(value)
	}
	if value, ok := styleNumber(style["opacity"]); ok {
		element = element.Opacity(value)
	}
	if value, ok := styleNumber(style["radius"]); ok {
		element = element.Radius(value)
	}
	if edges, ok := styleEdges(style["padding"]); ok {
		element = element.Padding(edges[0], edges[1], edges[2], edges[3])
	}
	if edges, ok := styleEdges(style["margin"]); ok {
		element = element.Margin(edges[0], edges[1], edges[2], edges[3])
	}
	if color, ok := style["color"].(string); ok && color != "" {
		element = element.TextColor(ui.Hex(color))
	}
	if background, ok := style["background"].(string); ok && background != "" {
		element = element.Background(ui.Hex(background))
	}
	if border, ok := style["border"].(map[string]any); ok {
		width, hasWidth := styleNumber(border["width"])
		color, hasColor := border["color"].(string)
		if hasWidth && hasColor && width > 0 {
			element = element.Border(width, ui.Hex(color))
		}
	}
	if align, ok := alignOf(style["textAlign"]); ok {
		element = element.TextAlign(align)
	}
	if cursor, ok := style["cursor"].(string); ok && cursor == "pointer" {
		element = element.Cursor(ui.CursorPointer)
	}
	return element
}

// alignOf maps a CSS alignment keyword onto the ui alignment enum.
func alignOf(value any) (ui.Align, bool) {
	text, ok := value.(string)
	if !ok {
		return ui.Start, false
	}
	switch text {
	case "flex-start", "start", "left", "top":
		return ui.Start, true
	case "center":
		return ui.Center, true
	case "flex-end", "end", "right", "bottom":
		return ui.End, true
	case "stretch":
		return ui.Stretch, true
	case "baseline":
		return ui.Baseline, true
	case "space-between":
		return ui.SpaceBetween, true
	case "space-around":
		return ui.SpaceAround, true
	case "space-evenly":
		return ui.SpaceEvenly, true
	}
	return ui.Start, false
}

func (h *Host) container(c *ui.Context, n *Node, make func(*ui.Context) ui.Element) ui.Element {
	element := make(c)
	if len(n.Children) > 0 {
		element.Children(func() {
			for _, child := range n.Children {
				h.build(c, child)
			}
		})
	}
	return element
}

// iconGlyph maps an official artwork name to the glyph the native control draws.
// The full artwork set is a later step; a missing name falls back to a square.
func iconGlyph(name string) string {
	switch name {
	case "panel-left":
		return "◧"
	case "chevron-down":
		return "▾"
	case "close":
		return "✕"
	default:
		return "▣"
	}
}
