package genui

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestParseFence extracts the surface from a reply and rejects a broken one.
func TestParseFence(t *testing.T) {
	ok := "前文\n\n```dsh-ui\n{\"title\":\"T\",\"items\":[{\"type\":\"text\",\"content\":\"hi\"}]}\n```\n\n后文"
	specs := Specs(ok)
	if len(specs) != 1 || specs[0].Title != "T" || len(specs[0].Items) != 1 {
		t.Fatalf("specs = %+v", specs)
	}
	if got := Strip(ok); got == ok || contains(got, "dsh-ui") {
		t.Fatalf("Strip left the fence: %q", got)
	}
	broken := "```dsh-ui\n{\"items\":[{\"type\":\"nope\"}]}\n```"
	if specs := Specs(broken); len(specs) != 0 {
		t.Fatalf("unknown type accepted: %+v", specs)
	}
	if !HasSurface(ok) || HasSurface("没有围栏") {
		t.Fatal("HasSurface misread the reply")
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}

// TestPreview writes the MyGo rendering of the showcase surface into a PNG for
// visual comparison against the browser implementation.
func TestPreview(t *testing.T) {
	out := os.Getenv("GENUI_PREVIEW")
	if out == "" {
		t.Skip("set GENUI_PREVIEW to write a preview PNG")
	}
	spec := DemoSpec()
	img := ui.Render(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(16).Background(c.Theme().Background).Children(func() {
			Render(c, spec, Options{})
		})
	}, 620, 900, 2)
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}
