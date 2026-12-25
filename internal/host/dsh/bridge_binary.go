package dsh

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
)

// UndefinedValue is a JavaScript undefined restored only from transport-owned
// result metadata. Its JSON projection stays null for existing JSON consumers.
// The marker method lets a VM adapter recognize the typed value without importing
// the Host client; ordinary JSON objects cannot implement it.
type UndefinedValue struct{}

func (UndefinedValue) IsBridgeUndefined() bool      { return true }
func (UndefinedValue) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

// bridgeBinaryReference describes a byte value by its envelope path. Bytes use
// standard base64 JSON, which also unmarshals directly into a typed []byte field.
// Metadata is separate so an application object or string cannot become bytes.
type bridgeBinaryReference struct {
	Path       []string `json:"path"`
	Type       string   `json:"type"`
	Encoding   string   `json:"encoding"`
	ByteLength *int     `json:"byteLength"`
}
type bridgeUndefinedReference struct {
	Path []string `json:"path"`
	Type string   `json:"type"`
}

func decodeBridgeValue(raw json.RawMessage, binary []bridgeBinaryReference, undefined ...bridgeUndefinedReference) (any, error) {
	if len(raw) == 0 {
		if len(binary) > 0 || len(undefined) > 0 {
			return nil, fmt.Errorf("typed result metadata has no value")
		}
		return UndefinedValue{}, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(binary)+len(undefined))
	remember := func(path []string) error {
		if len(path) == 0 || path[0] != "value" {
			return fmt.Errorf("invalid typed result path")
		}
		key, _ := json.Marshal(path)
		if seen[string(key)] {
			return fmt.Errorf("duplicate typed result path")
		}
		seen[string(key)] = true
		return nil
	}
	for _, reference := range binary {
		if reference.Type != "Uint8Array" || reference.Encoding != "base64" || reference.ByteLength == nil || *reference.ByteLength < 0 {
			return nil, fmt.Errorf("invalid binary result metadata")
		}
		if err := remember(reference.Path); err != nil {
			return nil, err
		}
		var err error
		value, err = restoreBridgeBinary(value, reference.Path[1:], *reference.ByteLength)
		if err != nil {
			return nil, err
		}
	}
	for _, reference := range undefined {
		if reference.Type != "undefined" {
			return nil, fmt.Errorf("invalid undefined result metadata")
		}
		if err := remember(reference.Path); err != nil {
			return nil, err
		}
		var err error
		value, err = restoreBridgeUndefined(value, reference.Path[1:])
		if err != nil {
			return nil, err
		}
	}
	return value, nil
}

func restoreBridgeBinary(value any, path []string, length int) (any, error) {
	if len(path) == 0 {
		encoded, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("binary result path must reference a base64 string")
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || base64.StdEncoding.EncodeToString(data) != encoded || len(data) != length {
			return nil, fmt.Errorf("invalid binary result base64 or byte length")
		}
		return data, nil
	}
	switch object := value.(type) {
	case map[string]any:
		child, ok := object[path[0]]
		if !ok {
			return nil, fmt.Errorf("binary result path does not exist")
		}
		restored, err := restoreBridgeBinary(child, path[1:], length)
		if err != nil {
			return nil, err
		}
		object[path[0]] = restored
	case []any:
		index, err := bridgeArrayIndex(path[0], len(object))
		if err != nil {
			return nil, err
		}
		restored, err := restoreBridgeBinary(object[index], path[1:], length)
		if err != nil {
			return nil, err
		}
		object[index] = restored
	default:
		return nil, fmt.Errorf("binary result path traverses a scalar")
	}
	return value, nil
}

func restoreBridgeUndefined(value any, path []string) (any, error) {
	if len(path) == 0 {
		if value != nil {
			return nil, fmt.Errorf("undefined result root or array slot must be null")
		}
		return UndefinedValue{}, nil
	}
	switch object := value.(type) {
	case map[string]any:
		child, exists := object[path[0]]
		if len(path) == 1 {
			if exists {
				return nil, fmt.Errorf("undefined result object field must be absent")
			}
			object[path[0]] = UndefinedValue{}
			return value, nil
		}
		if !exists {
			return nil, fmt.Errorf("undefined result parent does not exist")
		}
		restored, err := restoreBridgeUndefined(child, path[1:])
		if err != nil {
			return nil, err
		}
		object[path[0]] = restored
	case []any:
		index, err := bridgeArrayIndex(path[0], len(object))
		if err != nil {
			return nil, err
		}
		restored, err := restoreBridgeUndefined(object[index], path[1:])
		if err != nil {
			return nil, err
		}
		object[index] = restored
	default:
		return nil, fmt.Errorf("undefined result path traverses a scalar")
	}
	return value, nil
}

func bridgeArrayIndex(value string, length int) (int, error) {
	index, err := strconv.Atoi(value)
	if err != nil || index < 0 || index >= length || strconv.Itoa(index) != value {
		return 0, fmt.Errorf("invalid typed result array index")
	}
	return index, nil
}
