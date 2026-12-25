package genui

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSpecBareRootsPreserveComponentMeaning(t *testing.T) {
	for _, source := range []string{
		`{"type":"steps","title":"Workflow","steps":[{"title":"Build"}]}`,
		`{"type":"list","items":["First","Second"]}`,
		`{"type":"row","items":[{"type":"text","content":"Inline"}]}`,
		`{"type":"callout","title":"Own title","content":"Details"}`,
		`{"type":"callout","title":"Own title","content":"Details","panel":true,"append":true}`,
	} {
		specs := Specs("```dsh-ui\n" + source + "\n```")
		if len(specs) != 1 || len(specs[0].Items) != 1 {
			t.Fatalf("bare root was dropped or flattened: %s", source)
		}
		var raw struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(source), &raw); err != nil {
			t.Fatal(err)
		}
		var envelope struct {
			Panel  bool `json:"panel"`
			Append bool `json:"append"`
		}
		if err := json.Unmarshal([]byte(source), &envelope); err != nil {
			t.Fatal(err)
		}
		if specs[0].Panel != envelope.Panel || specs[0].Append != envelope.Append {
			t.Fatalf("bare-root panel routing dropped: %+v", specs[0])
		}
		if specs[0].Items[0].Type != raw.Type {
			t.Fatalf("root type = %s, want %s", specs[0].Items[0].Type, raw.Type)
		}
		if raw.Type == "steps" && specs[0].Title != "Workflow" {
			t.Fatal("bare steps title was lost")
		}
		if raw.Type == "callout" && specs[0].Title != "" {
			t.Fatal("component title was duplicated at surface level")
		}
	}
	if got := Specs("```dsh-ui\n{\"type\":\"unknown\",\"items\":[{\"type\":\"text\",\"content\":\"child\"}]}\n```"); len(got) != 0 {
		t.Fatal("unknown root silently rendered only its children")
	}
}

func TestSpecRootGapMatchesOfficial(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		gap         float32
	}{
		{"default", "", 16},
		{"zero", `,"gap":0`, 0},
		{"custom", `,"gap":32`, 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var spec Spec
			if err := json.Unmarshal([]byte(`{"items":[{"type":"text","content":"first"},{"type":"text","content":"second"}]`+tc.field+`}`), &spec); err != nil {
				t.Fatal(err)
			}
			tt := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{}) }, 400, 200)
			first, a := tt.Find("first")
			second, b := tt.Find("second")
			if !a || !b {
				t.Fatalf("missing root text: %v", tt.Texts())
			}
			if actual := second.Y - first.Y - first.H; math.Abs(float64(actual-tc.gap)) > 1 {
				t.Fatalf("gap = %g, want %g (first=%+v second=%+v)", actual, tc.gap, first, second)
			}
		})
	}
}
