package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestOfficeToolFile covers the input aliases and their explicit precedence;
// output fields and tool.Path must never replace the input file navigation.
func TestOfficeToolFile(t *testing.T) {
	cases := []struct {
		name, args, want string
	}{
		{"file_path", `{"file_path":"C:\\docs\\report.docx"}`, `C:\docs\report.docx`},
		{"path", `{"path":"docs/report.xlsx"}`, "docs/report.xlsx"},
		{"input", `{"input":"slides.pptx"}`, "slides.pptx"},
		{"file", `{"file":"report.pdf"}`, "report.pdf"},
		{"priority", `{"file_path":"input.docx","path":"second.docx","input":"third.docx","file":"fourth.docx"}`, "input.docx"},
		{"empty aliases", `{"file_path":" ","path":"","input":" first.docx ","file":"last.docx"}`, "first.docx"},
		{"wrong type", `{"file_path":42,"path":null,"input":"valid.docx"}`, "valid.docx"},
		{"output is not input", `{"output":"converted.pdf"}`, ""},
		{"missing", `{}`, ""},
		{"partial", `{"file_path":`, ""},
		{"null", `null`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := &toolRecord{Args: json.RawMessage(tc.args), Path: "unrelated-output.png"}
			if got := officeToolFile(tool); got != tc.want {
				t.Errorf("officeToolFile = %q, want %q", got, tc.want)
			}
		})
	}
	if got := officeToolFile(nil); got != "" {
		t.Errorf("officeToolFile(nil) = %q", got)
	}
}

// TestOfficeToolText proves only message text blocks reach the details, in
// order with one newline between blocks, while legacy text remains readable.
func TestOfficeToolText(t *testing.T) {
	cases := []struct {
		name, result, want string
	}{
		{"message", `{"content":[{"type":"text","text":"Rendered 3 pages"},{"type":"image","text":"hidden-image-label","data":"hidden"},{"type":"text","text":"Saved report.pdf"}]}`, "Rendered 3 pages\nSaved report.pdf"},
		{"persisted content array", `[{"type":"text","text":"first"},{"type":"attachment","text":"hidden"},{"type":"text","text":"second"}]`, "first\nsecond"},
		{"empty text block", `{"content":[{"type":"text","text":"first"},{"type":"text","text":""},{"type":"text","text":"last"}]}`, "first\n\nlast"},
		{"JSON string", `"Converted\nreport.xlsx"`, "Converted\nreport.xlsx"},
		{"plain text", "Calculated 12 formulas\nSaved workbook", "Calculated 12 formulas\nSaved workbook"},
		{"images only", `{"content":[{"type":"image","text":"do not display"}]}`, ""},
		{"empty content", `{"content":[]}`, ""},
		{"no content", `{}`, ""},
		{"null", `null`, ""},
		{"empty", ``, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := &toolRecord{Result: json.RawMessage(tc.result), Detail: "generic output must not enter the Office card"}
			if got := officeToolText(tool); got != tc.want {
				t.Errorf("officeToolText = %q, want %q", got, tc.want)
			}
		})
	}
	if got := officeToolText(nil); got != "" {
		t.Errorf("officeToolText(nil) = %q", got)
	}
}

func TestOfficeToolSummary(t *testing.T) {
	tool := &toolRecord{Args: json.RawMessage(`{"input":"source.docx"}`), Summary: "Recorded generic summary"}
	if got := officeToolSummary(tool); got != "source.docx" {
		t.Fatalf("summary = %q, want input path", got)
	}
	tool.Args = json.RawMessage(`{}`)
	if got := officeToolSummary(tool); got != tool.Summary {
		t.Fatalf("summary without input = %q, want %q", got, tool.Summary)
	}
	if got := officeToolSummary(nil); got != "" {
		t.Errorf("summary of nil = %q", got)
	}
}

// TestOfficeToolDetailsRender exercises the real native render path for all
// three tools and asserts that arguments and image labels stay out of the body.
func TestOfficeToolDetailsRender(t *testing.T) {
	a := &desktop{}
	for _, name := range []string{"office_render", "office_convert", "office_recalculate"} {
		t.Run(name, func(t *testing.T) {
			tool := &toolRecord{Name: name, Args: json.RawMessage(`{"input":"source.docx","output":"hidden-output.pdf"}`),
				Result: json.RawMessage(`{"content":[{"type":"text","text":"Office result body"},{"type":"image","text":"hidden-image"}]}`)}
			drew := false
			view := func(c *ui.Context) { drew = a.officeToolDetails(c, tool) }
			if img := ui.Render(view, 520, 260, 1); !drew || img == nil {
				t.Fatalf("officeToolDetails = %v, image nil = %v", drew, img == nil)
			}
			scene := ui.NewTester(view, 520, 260)
			for _, text := range []string{name, "source.docx", "Office result body"} {
				if !scene.HasText(text) {
					t.Errorf("missing %q in %q", text, scene.Texts())
				}
			}
			for _, text := range []string{"hidden-image", "hidden-output.pdf"} {
				if scene.HasText(text) {
					t.Errorf("non-text/argument %q entered Office details", text)
				}
			}
		})
	}
}

// TestOfficeToolDetailsNoText verifies the caller receives false for generic
// fallback, including an image-only result with a non-empty flattened Detail.
func TestOfficeToolDetailsNoText(t *testing.T) {
	a := &desktop{}
	for _, raw := range []string{``, `null`, `{}`, `{"content":[]}`, `{"content":[{"type":"image","text":"hidden"}]}`, `{"content":[{"type":"text","text":" \n\t"}]}`} {
		tool := &toolRecord{Name: "office_render", Result: json.RawMessage(raw), Detail: "generic fallback"}
		drew := true
		ui.Render(func(c *ui.Context) { drew = a.officeToolDetails(c, tool) }, 320, 120, 1)
		if drew {
			t.Errorf("officeToolDetails(%q) = true, want generic fallback", raw)
		}
	}
	if a.officeToolDetails(nil, nil) {
		t.Error("nil Office tool did not decline to generic fallback")
	}
}
