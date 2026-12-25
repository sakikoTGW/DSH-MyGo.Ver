package nativeplugin

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// passthrough.go renders official components the compiler keeps as component
// references but that no native implementation covers yet, as the smallest
// native shape that keeps their text and children visible.
//
// These are PARTIAL by definition and are reported as such: they never win over
// a renderer from internal/plugins/shared/primitives or a host registration, they
// carry no official visual styling, and SettingsValueField does not edit a value
// yet. They exist so a compiled plugin renders its tree and copy instead of
// failing on one wrapper component; np-primitives replacing them is the fix.

// passthroughPrimitive returns a fallback renderer for a known official wrapper,
// or nil when the reference is something else entirely (which is a load error).
func passthroughPrimitive(name string) PrimitiveFunc {
	switch name {
	case "SettingsForm":
		return func(p *PrimitiveBinding) ui.Element {
			return p.Style(ui.Column(p.Context()).Key(p.Key()).Gap(8).FillWidth().Children(func() {
				p.Children()
			}))
		}
	case "SettingsValueField":
		return func(p *PrimitiveBinding) ui.Element {
			return p.Style(ui.Column(p.Context()).Key(p.Key()).Gap(2).FillWidth().Children(func() {
				if label := p.String("label", ""); label != "" {
					ui.Text(p.Context(), label).FontSize(13).IgnoreInput(true).Cache()
				}
				if hint := p.String("hint", ""); hint != "" {
					ui.Text(p.Context(), hint).FontSize(12).TextColor(p.Context().Theme().TextMuted).IgnoreInput(true).Cache()
				}
			}))
		}
	case "Toast":
		return func(p *PrimitiveBinding) ui.Element {
			return p.Style(ui.Row(p.Context()).Key(p.Key()).Padding(8, 12).Radius(8).
				Background(p.Context().Theme().Surface).Children(func() {
				ui.Text(p.Context(), p.String("text", "")).FontSize(13).IgnoreInput(true).Cache()
			}))
		}
	}
	if icon := iconNameOfComponent(name); icon != "" {
		return func(p *PrimitiveBinding) ui.Element {
			return renderIconElement(p, icon)
		}
	}
	return nil
}

// iconNameOfComponent maps an official icon component reference such as
// IconInfoOutlineRegular to the artwork name info-outline-regular. The official
// icon package exports one component per glyph, and the compiler keeps those
// references rather than lowering them to svgUse nodes.
func iconNameOfComponent(name string) string {
	if !strings.HasPrefix(name, "Icon") || len(name) <= len("Icon") {
		return ""
	}
	rest := name[len("Icon"):]
	var builder strings.Builder
	for i, r := range rest {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				builder.WriteByte('-')
			}
			builder.WriteByte(byte(r - 'A' + 'a'))
			continue
		}
		builder.WriteRune(r)
	}
	icon := builder.String()
	if icon == "" {
		return ""
	}
	return icon
}

// renderIconElement draws one artwork at the size the node asks for.
func renderIconElement(p *PrimitiveBinding, icon string) ui.Element {
	size := float32(defaultIconSize)
	if value := p.Float("size", float64(defaultIconSize)); value > 0 {
		size = float32(value)
	}
	if svg := resolveIcon(icon); svg != nil {
		return ui.Image(p.Context(), svg).Key(p.Key()).Fit(ui.Contain).Size(size, size).Shrink(0)
	}
	p.frame.rt.noteMissingIcon(icon)
	return ui.Box(p.Context()).Key(p.Key()).Size(size, size).Shrink(0)
}

// passthroughIsKnown reports whether a component name is one of these wrappers,
// so IR validation accepts it instead of failing the whole document.
func passthroughIsKnown(name string) bool {
	return passthroughPrimitive(name) != nil
}

// notePartial records that one official component rendered through a fallback,
// so the coverage report says "partial" instead of implying it is implemented.
func (r *Runtime) notePartial(name string) {
	r.mu.Lock()
	if r.partials == nil {
		r.partials = make(map[string]bool)
	}
	r.partials[name] = true
	r.mu.Unlock()
}

// Partials lists the official components that rendered as fallbacks.
func (r *Runtime) Partials() []string {
	r.mu.Lock()
	names := make([]string, 0, len(r.partials))
	for name := range r.partials {
		names = append(names, name)
	}
	r.mu.Unlock()
	return sortedStrings(names)
}
