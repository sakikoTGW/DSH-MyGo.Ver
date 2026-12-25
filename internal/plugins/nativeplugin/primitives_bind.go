package nativeplugin

import (
	"sync"

	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

// primitives_bind.go is the one-way bridge to the native implementations of the
// official ui-primitives components: this package imports
// internal/plugins/shared/primitives, never the other way round.
//
// The primitives package names its surface with its own Binding interface, which
// *PrimitiveBinding satisfies structurally, so neither package imports the
// other's runtime types. A primitive that wraps another element (Tooltip,
// HoverCard) comes from AnchoredRenderers and receives the element the node's
// children built.
//
// BindPrimitives installs the tables and the artwork resolver. A host calls it
// once at startup with its icon set; init installs an icon-less table so a test
// or a headless run still gets the components.

var (
	primitiveTablesMu     sync.RWMutex
	primitiveByPalette    map[bool]map[string]primitives.Renderer
	anchoredByPalette     map[bool]map[string]primitives.AnchoredRenderer
	primitiveIconSetValue *primitives.IconSet
)

func init() {
	installPrimitiveTables(nil)
}

// BindPrimitives installs the official component renderers for both palettes
// and points the runtime's icon resolution at the official artwork set.
func BindPrimitives(icons *primitives.IconSet) {
	installPrimitiveTables(icons)
	if icons == nil || !icons.Valid() {
		return
	}
	SetIconResolver(func(name string) *ui.SVG {
		svg, err := icons.Resolve(name)
		if err != nil {
			return nil
		}
		return svg
	})
}

// Icons returns the installed artwork set, or nil.
func Icons() *primitives.IconSet {
	primitiveTablesMu.RLock()
	defer primitiveTablesMu.RUnlock()
	return primitiveIconSetValue
}

func installPrimitiveTables(icons *primitives.IconSet) {
	dark := primitives.PaletteFor(true)
	light := primitives.PaletteFor(false)
	primitiveTablesMu.Lock()
	primitiveByPalette = map[bool]map[string]primitives.Renderer{
		true:  primitives.Renderers(dark, icons),
		false: primitives.Renderers(light, icons),
	}
	anchoredByPalette = map[bool]map[string]primitives.AnchoredRenderer{
		true:  primitives.AnchoredRenderers(dark, icons),
		false: primitives.AnchoredRenderers(light, icons),
	}
	primitiveIconSetValue = icons
	primitiveTablesMu.Unlock()
}

// builtinPrimitive reports whether the primitives package renders this tag.
func builtinPrimitive(name string) bool {
	primitiveTablesMu.RLock()
	defer primitiveTablesMu.RUnlock()
	if _, ok := primitiveByPalette[true][name]; ok {
		return true
	}
	if _, ok := primitiveByPalette[false][name]; ok {
		return true
	}
	_, ok := anchoredByPalette[true][name]
	return ok
}

// builtinRenderer returns the renderer for the palette this frame uses.
func builtinRenderer(dark bool, name string) primitives.Renderer {
	primitiveTablesMu.RLock()
	defer primitiveTablesMu.RUnlock()
	return primitiveByPalette[dark][name]
}

// builtinAnchored returns the anchored renderer for this frame.
func builtinAnchored(dark bool, name string) primitives.AnchoredRenderer {
	primitiveTablesMu.RLock()
	defer primitiveTablesMu.RUnlock()
	return anchoredByPalette[dark][name]
}
