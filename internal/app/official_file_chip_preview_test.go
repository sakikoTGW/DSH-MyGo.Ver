package app

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestFileMentionChipPreview renders a user bubble with file chips into a PNG
// for visual inspection. It skips unless MYGO_CHIP_PREVIEW names the output.
func TestFileMentionChipPreview(t *testing.T) {
	out := os.Getenv("MYGO_CHIP_PREVIEW")
	if out == "" {
		t.Skip("set MYGO_CHIP_PREVIEW to write a preview PNG")
	}
	a := &desktop{}
	img := ui.Render(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(16).Children(func() {
			a.userTextView(c, transcriptMessage{
				ID:   "m1",
				Role: "user",
				Text: "看 @internal/app/richview.go 和 @docs 这两个，再看 @\"C:\\Program Files\\a b.txt\" 这个带空格的路径，用 /review 过一遍，参考 @[上一轮会话](dsh-session:abc)。",
			})
		})
	}, 640, 140, 2)
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}
