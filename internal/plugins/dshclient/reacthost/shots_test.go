package reacthost

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// shotsDir is where the screenshots go, beside the other research evidence.
const shotsDir = "../../../../.research/reacthost"

// TestExpandButtonShots renders the official ExpandButton through the native
// primitives and writes screenshots of it, at rest and with its tooltip. It
// writes only when asked, so a normal run leaves the tree alone:
//
//	REACTHOST_SHOTS=1 go test ./internal/plugins/dshclient/reacthost -run TestExpandButtonShots
func TestExpandButtonShots(t *testing.T) {
	if os.Getenv("REACTHOST_SHOTS") == "" {
		t.Skip("set REACTHOST_SHOTS=1 to write the screenshots")
	}
	host, rt := testRuntime(t)
	seat := expandSeat()
	seat.Locale["chrome.expand"] = "打开右侧边栏"
	seat.Locale["chrome.expandAria"] = "打开右侧边栏"
	if err := rt.RenderSeat(expandButton, "ExpandButton", seat); err != nil {
		t.Fatal(err)
	}
	if err := rt.Drain(100); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTesterWith(func(c *ui.Context) { host.View(c) }, 240, 80, ui.TesterOptions{Dark: true})
	view.SetScale(2)
	view.Frame()
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string) {
		t.Helper()
		file, err := os.Create(filepath.Join(shotsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, view.Image()); err != nil {
			t.Fatal(err)
		}
	}
	save("expand-button-rest.png")
	button, ok := view.AccessByRole(ui.RoleButton, "打开右侧边栏")
	if !ok {
		t.Fatalf("button not found: %v", view.AccessAll())
	}
	view.Move(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	view.Frame()
	view.Advance(600 * time.Millisecond)
	view.Frame()
	if !view.HasText("打开右侧边栏") {
		t.Fatalf("the tooltip did not show: %v", view.Texts())
	}
	save("expand-button-tooltip.png")
}
