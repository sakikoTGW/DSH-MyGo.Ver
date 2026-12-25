package nativeplugin

import (
	"encoding/json"
	"github.com/dop251/goja"
)

// nativeWireValue preserves the JSON wire contract. Official stores can freeze
// the ordinary JavaScript objects produced here, unlike Go map/slice proxies.
func nativeWireValue(vm *goja.Runtime, value any) (goja.Value, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var decoded any
	if err = json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}
	return nativeWireObject(vm, preserveNativeWireBytes(value, decoded))
}

// CallValue returns ordinary maps/slices plus typed values at trusted transport
// paths. Keep bytes and undefined while JSON-normalizing all ordinary values.
func preserveNativeWireBytes(original, normalized any) any {
	if value, ok := original.(interface{ IsBridgeUndefined() bool }); ok && value.IsBridgeUndefined() {
		return original
	}
	switch value := original.(type) {
	case []byte:
		if value != nil {
			return append([]byte{}, value...)
		}
	case map[string]any:
		if object, ok := normalized.(map[string]any); ok {
			for key, item := range value {
				if child, exists := object[key]; exists {
					object[key] = preserveNativeWireBytes(item, child)
				}
			}
		}
	case []any:
		if items, ok := normalized.([]any); ok {
			for index, item := range value {
				if index < len(items) {
					items[index] = preserveNativeWireBytes(item, items[index])
				}
			}
		}
	}
	return normalized
}

func nativeWireObject(vm *goja.Runtime, value any) (goja.Value, error) {
	if marker, ok := value.(interface{ IsBridgeUndefined() bool }); ok && marker.IsBridgeUndefined() {
		return goja.Undefined(), nil
	}
	switch data := value.(type) {
	case []byte:
		return vm.New(vm.Get("Uint8Array"), vm.ToValue(vm.NewArrayBuffer(append([]byte{}, data...))))
	case map[string]any:
		object := vm.NewObject()
		for key, item := range data {
			child, err := nativeWireObject(vm, item)
			if err != nil {
				return nil, err
			}
			if err = object.DefineDataProperty(key, child, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE); err != nil {
				return nil, err
			}
		}
		return object, nil
	case []any:
		items := make([]any, len(data))
		for index, item := range data {
			child, err := nativeWireObject(vm, item)
			if err != nil {
				return nil, err
			}
			items[index] = child
		}
		return vm.NewArray(items...), nil
	default:
		return vm.ToValue(value), nil
	}
}
