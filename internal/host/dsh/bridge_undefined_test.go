package dsh

import (
	"encoding/json"
	"testing"
)

func TestBridgeUndefinedRejectsMalformedMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		path      []string
		kind      string
		duplicate bool
	}{
		{"missing-value", "", []string{"value"}, "undefined", false},
		{"empty-path", "null", nil, "undefined", false},
		{"wrong-root", "null", []string{"event"}, "undefined", false},
		{"wrong-type", "null", []string{"value"}, "null", false},
		{"supplied-scalar", "1", []string{"value"}, "undefined", false},
		{"supplied-object-field", `{"field":null}`, []string{"value", "field"}, "undefined", false},
		{"supplied-array-item", `[1]`, []string{"value", "0"}, "undefined", false},
		{"missing-parent", `{}`, []string{"value", "missing", "field"}, "undefined", false},
		{"scalar-parent", `{"field":1}`, []string{"value", "field", "child"}, "undefined", false},
		{"out-of-range", `[]`, []string{"value", "0"}, "undefined", false},
		{"negative-index", `[null]`, []string{"value", "-1"}, "undefined", false},
		{"noncanonical-index", `[null]`, []string{"value", "00"}, "undefined", false},
		{"duplicate", `null`, []string{"value"}, "undefined", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := []bridgeUndefinedReference{{Path: tc.path, Type: tc.kind}}
			if tc.duplicate {
				metadata = append(metadata, metadata[0])
			}
			if _, err := decodeBridgeValue(json.RawMessage(tc.raw), nil, metadata...); err == nil {
				t.Fatal("malformed undefined metadata was accepted")
			}
		})
	}
	length := 1
	bytes := []bridgeBinaryReference{{Path: []string{"value", "bytes"}, Type: "Uint8Array", Encoding: "base64", ByteLength: &length}}
	if _, err := decodeBridgeValue(json.RawMessage(`{"bytes":"AA=="}`), bytes, bridgeUndefinedReference{Path: []string{"value", "bytes"}, Type: "undefined"}); err == nil {
		t.Fatal("overlapping binary and undefined metadata was accepted")
	}
}

func TestBridgeUndefinedTypedValueAndOrdinaryObjects(t *testing.T) {
	value, err := decodeBridgeValue(json.RawMessage(`{"items":[null,null],"ordinary":{"type":"undefined","undefined":[{"path":["value"]}]}}`), nil, bridgeUndefinedReference{Path: []string{"value", "field"}, Type: "undefined"}, bridgeUndefinedReference{Path: []string{"value", "items", "0"}, Type: "undefined"})
	if err != nil {
		t.Fatal(err)
	}
	object := value.(map[string]any)
	if _, ok := object["field"].(UndefinedValue); !ok {
		t.Fatalf("missing object field was not restored: %#v", object)
	}
	items := object["items"].([]any)
	if _, ok := items[0].(UndefinedValue); !ok || items[1] != nil {
		t.Fatalf("undefined/null array presence changed: %#v", items)
	}
	ordinary, ok := object["ordinary"].(map[string]any)
	if !ok || ordinary["type"] != "undefined" {
		t.Fatalf("ordinary object became a typed marker: %#v", object["ordinary"])
	}
	missing, err := decodeBridgeValue(nil, nil)
	if _, ok := missing.(UndefinedValue); err != nil || !ok {
		t.Fatalf("omitted root result: %#v, %v", missing, err)
	}
	explicit, err := decodeBridgeValue(json.RawMessage(`null`), nil)
	if err != nil || explicit != nil {
		t.Fatalf("explicit null changed: %#v, %v", explicit, err)
	}
}
