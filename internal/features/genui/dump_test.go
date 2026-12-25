package genui

import (
	"encoding/json"
	"os"
	"testing"
)

// TestDumpSpec writes the showcase surface as the JSON the browser
// implementation renders too, so both sides read one document.
func TestDumpSpec(t *testing.T) {
	out := os.Getenv("GENUI_SPEC")
	if out == "" {
		t.Skip("set GENUI_SPEC to write the surface JSON")
	}
	data, err := json.MarshalIndent(DemoSpec(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
