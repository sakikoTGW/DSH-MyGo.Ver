package nativeplugin

import (
	"github.com/dop251/goja"
	"strings"
)

// setNativeHookState preserves raw ref writes and evaluates functional state
// updates before exporting their result to the runtime.
func setNativeHookState(vm *goja.Runtime, api LogicAPI, component string, slot int, value any) error {
	// A ref cell holds VM values (a handle object or a cleanup function) whose
	// identity the compiled code compares and calls. Exporting it would copy an
	// object into a fresh Go map on every write, so store the value as the VM
	// owns it.
	if runtime, ok := api.(*Runtime); ok && runtime.storeRefCell(component, slot, value) {
		return nil
	}
	if js, ok := value.(goja.Value); ok {
		if update, ok := goja.AssertFunction(js); ok {
			previous, err := api.State(component, slot)
			if err != nil {
				return err
			}
			next, err := update(goja.Undefined(), vm.ToValue(previous))
			if err != nil {
				return err
			}
			js = next
		}
		value = exportValue(js)
	}
	return api.SetState(component, slot, value)
}

func installNativeRefQueries(vm *goja.Runtime, object *goja.Object, handle *RefHandle) {
	if node := vm.Get("Node"); node != nil && !goja.IsUndefined(node) && !goja.IsNull(node) {
		_ = object.SetPrototype(node.ToObject(vm).Get("prototype").ToObject(vm))
	}
	_ = object.Set("ownerDocument", vm.Get("document"))
	_ = object.Set("matches", func(selector string) bool {
		if selector != ":focus-visible" {
			panic(vm.NewTypeError("native ref matches only supports :focus-visible"))
		}
		slot, err := handle.mountedSlot()
		if err != nil || slot.window == nil {
			return false
		}
		return slot.window.Resolve(slot.handle).FocusVisible()
	})
	_ = object.Set("contains", func(value goja.Value) bool {
		if value == nil || goja.IsNull(value) || goja.IsUndefined(value) || handle == nil || handle.slot == nil {
			return false
		}
		// Raw ref ids repeat across component occurrences (every list row has an
		// "r3"), so compare the unique mounted slot key the handle carries, not
		// the public id.
		target := value.ToObject(vm).Get(nativeRefKeyProperty)
		return target != nil && !goja.IsUndefined(target) && target.String() == handle.slot.tableKey
	})
}

func nativeControlEventValue(vm *goja.Runtime, event Event) goja.Value {
	object := vm.NewObject()
	value := event.Value
	if value == nil {
		value = ""
	}
	for name, value := range map[string]any{"type": event.Type, "node": event.Node, "key": event.Key, "value": value, "field": event.Field, "x": event.X, "y": event.Y, "index": event.Index} {
		_ = object.Set(name, value)
	}
	if event.CurrentTarget != nil {
		target := refHandleValue(vm, event.CurrentTarget)
		_ = object.Set("currentTarget", target)
		_ = object.Set("target", target)
	}
	_ = object.Set("pointerType", "mouse")
	if event.Type == EventBlur {
		document := vm.Get("document")
		if document != nil && !goja.IsUndefined(document) {
			_ = object.Set("relatedTarget", document.ToObject(vm).Get("activeElement"))
		}
	} else {
		_ = object.Set("relatedTarget", goja.Null())
	}
	_ = object.Set("defaultPrevented", false)
	_ = object.Set("preventDefault", func() { _ = object.Set("defaultPrevented", true) })
	_ = object.Set("stopPropagation", func() {})
	_ = object.Set("ctrlKey", false)
	_ = object.Set("altKey", false)
	_ = object.Set("metaKey", false)
	_ = object.Set("shiftKey", false)
	return object
}

func nativeEventName(name string) string { return strings.TrimPrefix(name, "on") }
