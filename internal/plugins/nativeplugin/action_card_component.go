package nativeplugin

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

// NativeComponent is a compiled component owned by one plugin execution generation.
// It never executes a JavaScript function as if its return value were native UI.
type NativeComponent struct {
	runtime *Runtime
	binding *ServiceBinding
	id      string
}

// NativeComponent resolves the compiler-emitted component id in this VM's IR.
func (b *ServiceBinding) NativeComponent(value goja.Value) (*NativeComponent, error) {
	if b == nil || !b.active() || value == nil {
		return nil, fmt.Errorf("nativeplugin: component binding is unavailable")
	}
	id, ok := value.Export().(string)
	if !ok || id == "" {
		return nil, fmt.Errorf("nativeplugin: Body must be a compiled native component id")
	}
	runtime, ok := b.host.api.(*Runtime)
	if !ok {
		return nil, fmt.Errorf("nativeplugin: component has no native runtime")
	}
	runtime.mu.Lock()
	_, found := runtime.ir.Components[id]
	runtime.mu.Unlock()
	if !found {
		return nil, fmt.Errorf("nativeplugin: Body component %q is absent from the IR", id)
	}
	return &NativeComponent{runtime: runtime, binding: b, id: id}, nil
}

// RenderAt draws the actual IR component, with independent hooks at each card.
// Closed or reloaded VM generations cannot render a previously retained body.
func (body *NativeComponent) RenderAt(c *ui.Context, props map[string]any, identity, locale string) bool {
	if body == nil || !body.binding.active() || body.runtime.isClosed() {
		return false
	}
	body.runtime.noteComponentLocale(body.id, locale)
	props = body.runtime.slotLocaleProps(SlotContribution{Component: body.id, Locale: locale}, props)
	body.runtime.renderComponentAt(c, body.id, props, "action-card/"+identity)
	return true
}

// NativeRenderContent is a host-owned native subtree that a compiled card body
// places as summary/fallback or renders through its Folded component prop.
type NativeRenderContent struct {
	render func(*ui.Context, map[string]any)
}

// NewNativeRenderContent binds a frame's content without drawing it prematurely.
func NewNativeRenderContent(render func(*ui.Context, map[string]any)) *NativeRenderContent {
	return &NativeRenderContent{render: render}
}

func init() {
	RegisterPrimitive("NativeRenderContent", func(binding *PrimitiveBinding) ui.Element {
		value, _ := binding.Attr("content")
		content, ok := value.(*NativeRenderContent)
		if !ok || content == nil || content.render == nil {
			binding.frame.fail(&Error{Code: CodeInvalidProp, Path: "nodes." + binding.id, Detail: "native render content is not owned by the card frame"})
			return ui.Element{}
		}
		binding.props["__nativeKey"] = binding.Key()
		content.render(binding.Context(), binding.props)
		return ui.Element{}
	})
}
