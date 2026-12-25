// Package genui renders the dsh-ui fence: a model-authored JSON component tree
// that the assistant reply draws inline (omdsh-dev/dsh-genui, SKILL.md «组件词汇»).
//
// The package is a MyGo UI plugin: the host imports it and calls Specs on the
// reply text, then Render for each accepted spec. It owns parsing, the node
// model and the native rendering of every supported type; the host owns where
// the surface sits in the conversation.
package genui

import (
	"encoding/json"
	"strings"
)

// Fence is the language marker that opens one surface: ```dsh-ui.
const Fence = "dsh-ui"

// Spec is one accepted surface: the optional title and its component tree.
type Spec struct {
	Title    string               `json:"title"`
	Gap      *float64             `json:"gap,omitempty"`
	Computed []ComputedDefinition `json:"computed,omitempty"`
	Panel    bool                 `json:"panel,omitempty"`
	Append   bool                 `json:"append,omitempty"`
	Items    []Node               `json:"items"`
}

// Node is one component of the tree. Fields keeps every author field so a
// renderer reads only what its type declares and an unknown type can still be
// reported with its content.
type Node struct {
	Type   string         `json:"type"`
	Items  []Node         `json:"items"`
	Fields map[string]any `json:"-"`
	Raw    json.RawMessage
}

// UnmarshalJSON keeps both the typed children and the full field map.
func (n *Node) UnmarshalJSON(data []byte) error {
	var probe struct {
		Type  string          `json:"type"`
		Items json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	fields := map[string]any{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	n.Type = probe.Type
	n.Items = nil
	// `items` also names list strings, choice records and image records. Only
	// layout containers own component children; those records are not nodes.
	if componentItems(probe.Type) && len(probe.Items) > 0 {
		if err := json.Unmarshal(probe.Items, &n.Items); err != nil {
			return err
		}
	}
	n.Fields = fields
	n.Raw = append(json.RawMessage(nil), data...)
	return nil
}

// MarshalJSON writes the node back as the author wrote it, so one surface can
// be handed to another renderer (the browser implementation) unchanged.
func (n Node) MarshalJSON() ([]byte, error) {
	if n.Fields != nil {
		return json.Marshal(n.Fields)
	}
	type alias Node
	return json.Marshal(alias(n))
}

// String reads one author field as a string.
func (n Node) String(key string) string {
	if value, ok := n.Fields[key].(string); ok {
		return value
	}
	return ""
}

// Number reads one author field as a float64.
func (n Node) Number(key string) (float64, bool) {
	return conditionNumber(n.Fields[key])
}

// Bool reads one author field as a boolean.
func (n Node) Bool(key string) bool {
	value, _ := n.Fields[key].(bool)
	return value
}

// Any reads one author field.
func (n Node) Any(key string) any { return n.Fields[key] }

// Strings reads one author field as a string slice.
func (n Node) Strings(key string) []string {
	raw, ok := n.Fields[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if text, ok := entry.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// Objects reads one author field as a list of field maps.
func (n Node) Objects(key string) []Node {
	raw, ok := n.Fields[key].([]any)
	if !ok {
		return nil
	}
	out := make([]Node, 0, len(raw))
	for _, entry := range raw {
		if fields, ok := entry.(map[string]any); ok {
			// Keep resolved computed cells typed through tabs and other records.
			// A JSON round trip would erase their raw-number/display identity.
			out = append(out, computedNode(fields))
			continue
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		var node Node
		if json.Unmarshal(encoded, &node) == nil {
			out = append(out, node)
		}
	}
	return out
}

// Specs extracts every accepted surface from one assistant reply, in order.
// A block that is not valid JSON, has no items, or names an unsupported type is
// skipped: a malformed surface must never fail the whole answer.
func Specs(text string) []Spec {
	var specs []Spec
	for _, block := range fences(text) {
		var marker struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(block), &marker) != nil {
			continue
		}
		var spec Spec
		if marker.Type != "" && marker.Type != "genui" {
			// A component discriminator wins even when its data is named items.
			// Otherwise steps/list records can be mistaken for root components.
			var node Node
			if json.Unmarshal([]byte(block), &node) != nil {
				continue
			}
			spec.Items = []Node{node}
			spec.Panel, spec.Append = node.Bool("panel"), node.Bool("append")
			if !componentHasTitle(node.Type) {
				spec.Title = node.String("title")
			}
		} else if json.Unmarshal([]byte(block), &spec) != nil {
			continue
		}
		if len(spec.Items) == 0 && len(spec.Computed) == 0 || !validate(spec.Items) {
			continue
		}
		if err := ValidateComputedSpec(spec, spec.Panel && spec.Append); err != nil {
			continue
		}
		specs = append(specs, spec)
	}
	return specs
}

// componentHasTitle follows the canonical schema: other bare-root titles belong
// to the enclosing surface, while these components render their own title.
func componentHasTitle(kind string) bool {
	switch kind {
	case "callout", "card", "carousel", "image-group", "choices", "compare", "diagram", "echart", "blocks", "map", "svg", "visual", "plot", "schedule", "gantt", "scene3d", "hero":
		return true
	default:
		return false
	}
}

// componentItems distinguishes child nodes from similarly named data records.
func componentItems(kind string) bool {
	switch kind {
	case "row", "col", "grid", "card", "carousel", "popover":
		return true
	default:
		return false
	}
}

// validate also visits tab/accordion panels: an unknown nested component must
// never disappear while its containing surface appears to have succeeded.
func validate(nodes []Node) bool {
	for _, node := range nodes {
		if !supported[node.Type] || !validate(node.Items) {
			return false
		}
		var panels []Node
		switch node.Type {
		case "tabs":
			panels = node.Objects("tabs")
		case "accordion":
			panels = node.Objects("items")
		}
		for _, panel := range panels {
			for _, field := range []string{"items", "content"} {
				if children, ok := panel.Any(field).([]any); ok {
					for _, raw := range children {
						data, err := json.Marshal(raw)
						if err != nil {
							return false
						}
						var child Node
						if json.Unmarshal(data, &child) != nil || !validate([]Node{child}) {
							return false
						}
					}
				}
			}
		}
	}
	return true
}

// fences returns the contents of the ```dsh-ui blocks, in text order.
func fences(text string) []string {
	var found []string
	var content *[]string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if content == nil {
			if opensFence(trimmed) {
				lines := []string{}
				content = &lines
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			found = append(found, strings.Join(*content, "\n"))
			content = nil
			continue
		}
		*content = append(*content, line)
	}
	if content != nil {
		found = append(found, strings.Join(*content, "\n"))
	}
	return found
}

// opensFence reports whether a line opens a dsh-ui block, case-insensitively.
func opensFence(line string) bool {
	if !strings.HasPrefix(line, "```") {
		return false
	}
	info := strings.TrimSpace(strings.TrimPrefix(line, "```"))
	return strings.EqualFold(info, Fence)
}

// HasSurface reports whether a reply carries at least one drawable surface; the
// host uses it to skip the fence text in the markdown body.
func HasSurface(text string) bool { return len(Specs(text)) > 0 }

// Strip removes the dsh-ui blocks from a reply body so the raw JSON never
// renders as a code block beside the drawn surface.
func Strip(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	skipping := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !skipping {
			if opensFence(trimmed) {
				skipping = true
				continue
			}
			out = append(out, line)
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			skipping = false
		}
	}
	return strings.Join(out, "\n")
}
