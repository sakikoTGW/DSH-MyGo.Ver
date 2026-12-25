// Command webview-probe checks whether a web view can be created in this
// host's native window, with no plugin code in the way.
//
//	go run ./cmd/webview-probe
package main

import (
	"embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed page.html
var frontend embed.FS

func main() {
	mygo.App.SetName("webview-probe")
	mygo.SetFrontend(frontend)
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title:    "webview probe",
			Width:    900,
			Height:   600,
			MinWidth: 400,
			Content: ui.View(func(c *ui.Context) {
				ui.Column(c).Fill().Padding(16).Children(func() {
					ui.Text(c, "native half")
				})
			}),
		})
		web, err := window.NewWebView(mygo.WebViewOptions{URL: "/page.html"})
		if err != nil {
			log.Printf("web view unavailable: %v", err)
			return
		}
		_ = web
		window.Invalidate()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
