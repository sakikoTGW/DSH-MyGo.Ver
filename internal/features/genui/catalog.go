package genui

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// CatalogEntry is one focused example in the shared official/native catalog.
// Type names the demonstrated component; a few examples include supporting
// controls or a layout parent when that is necessary to show its behavior.
type CatalogEntry struct {
	Group  string `json:"group"`
	Type   string `json:"type"`
	Label  string `json:"label"`
	Height int    `json:"height"`
	Spec   Spec   `json:"spec"`
}

//go:embed catalog.json
var catalogJSON []byte

// Catalog returns the shared examples with independent mutable state. Decoding
// the embedded source on every call also copies every nested map, slice and
// Node.Raw buffer; neither a renderer nor a caller can contaminate later calls.
func Catalog() []CatalogEntry {
	var entries []CatalogEntry
	if err := json.Unmarshal(catalogJSON, &entries); err != nil {
		panic(fmt.Sprintf("genui: invalid embedded component catalog: %v", err))
	}
	return entries
}
