package storeapi

import "reflect"

// ShallowEqual mirrors zustand/shallow, the equality the official package
// exports for selector slices: values are equal when they are the same fact, or
// when they are both non-nil containers of the same kind with the same own keys
// whose values are each the same fact.
//
// One level is compared; nested references compare by identity, so two
// structurally equal but distinct nested objects are not shallowly equal. For
// selector slices this is the intended behavior: a selector that rebuilds the
// object it returns re-renders, and a selector that returns the same branch
// reference does not.
//
// Go mapping of the JavaScript cases:
//
//   - Object.is(a, b) for primitives, the same pointer, the same map, the same
//     slice data, the same shared nested reference.
//   - Arrays and slices: same length and an identical element at every index.
//   - Maps: same size, every key present on both sides, and an identical value
//     per key.
//   - Objects and structs: the same type with an identical value per field. A
//     pointer root is compared through its pointee, mirroring a caller that
//     passes the object itself.
//   - nil equals nil and nothing else.
//
// Value structs and arrays have no reference identity in Go, so a field or
// element of those kinds compares field-wise rather than by reference; nested
// pointers, maps, and slices still compare by identity. Callers that need the
// JavaScript object behavior should keep nested objects behind pointers.
func ShallowEqual(a, b any) bool {
	if sameValue(a, b) {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	left := ownKeysValue(reflect.ValueOf(a))
	right := ownKeysValue(reflect.ValueOf(b))
	if !left.IsValid() || !right.IsValid() || left.Type() != right.Type() {
		return false
	}
	switch left.Kind() {
	case reflect.Map:
		if left.IsNil() || right.IsNil() || left.Len() != right.Len() {
			return false
		}
		iter := left.MapRange()
		for iter.Next() {
			value := right.MapIndex(iter.Key())
			if !value.IsValid() || !identical(iter.Value(), value) {
				return false
			}
		}
		return true
	case reflect.Slice, reflect.Array:
		if left.Len() != right.Len() {
			return false
		}
		for i := 0; i < left.Len(); i++ {
			if !identical(left.Index(i), right.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := 0; i < left.NumField(); i++ {
			if !identical(left.Field(i), right.Field(i)) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// sameValue is Object.is for two erased values.
func sameValue(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return identical(reflect.ValueOf(a), reflect.ValueOf(b))
}

// ownKeysValue follows one pointer level, so a caller may pass either a value or
// a pointer to it as the object whose own keys are compared.
func ownKeysValue(value reflect.Value) reflect.Value {
	if value.Kind() == reflect.Pointer && !value.IsNil() {
		return value.Elem()
	}
	return value
}
