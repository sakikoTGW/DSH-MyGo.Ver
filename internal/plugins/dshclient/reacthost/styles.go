package reacthost

import (
	"encoding/json"
	"os"
	"strings"
)

// StyleTable maps a CSS module class ("ExpandButton.module.css#button") to the
// native style the compiler resolved for it at build time. The host applies it
// on create/commit, so a plugin's className styling lands on the control.
type StyleTable map[string]map[string]any

// LoadStyleTable reads the JSON the compiler's css command writes.
func LoadStyleTable(path string) (StyleTable, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var table StyleTable
	if err := json.Unmarshal(data, &table); err != nil {
		return nil, err
	}
	return table, nil
}

// For resolves the style of a className value (space separated class names).
func (t StyleTable) For(props map[string]any) map[string]any {
	if len(t) == 0 || props == nil {
		return nil
	}
	className, _ := props["className"].(string)
	if className == "" {
		return nil
	}
	var merged map[string]any
	for _, name := range strings.Fields(className) {
		style, ok := t[name]
		if !ok {
			continue
		}
		if merged == nil {
			merged = make(map[string]any, len(style))
		}
		for key, value := range style {
			merged[key] = value
		}
	}
	return merged
}

// number reads a JSON number from a style field.
func styleNumber(value any) (float32, bool) {
	switch typed := value.(type) {
	case float64:
		return float32(typed), true
	case int:
		return float32(typed), true
	}
	return 0, false
}

// edges reads a {top,right,bottom,left} style object.
func styleEdges(value any) ([4]float32, bool) {
	edges, ok := value.(map[string]any)
	if !ok {
		return [4]float32{}, false
	}
	var out [4]float32
	for index, side := range []string{"top", "right", "bottom", "left"} {
		if number, ok := styleNumber(edges[side]); ok {
			out[index] = number
		}
	}
	return out, true
}
