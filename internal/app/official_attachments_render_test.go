package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestAttachmentsViewRenders proves the gallery and file-card layout build
// without a window: a message run mixes two images (one tile group) and a file.
func TestAttachmentsViewRenders(t *testing.T) {
	a := &desktop{}
	atts := []attachmentRecord{
		{Name: "shot-a.png", MediaType: "image/png", Path: `C:\tmp\shot-a.png`, Width: 800, Height: 600},
		{Name: "shot-b.png", MediaType: "image/png", Path: `C:\tmp\shot-b.png`, Width: 300, Height: 500},
		{Name: "notes.txt", MediaType: "text/plain", Bytes: 2048},
	}
	img := ui.Render(func(c *ui.Context) {
		a.attachmentsView(c, atts, ui.Start)
	}, 640, 480, 1)
	if img == nil {
		t.Fatal("attachmentsView rendered nothing")
	}
}
