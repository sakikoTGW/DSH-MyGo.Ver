package genui

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

type mediaPlayerBrowserCase struct {
	Type   string    `json:"type"`
	Spec   Spec      `json:"spec"`
	Play   ui.Point  `json:"play"`
	Volume ui.Point  `json:"volume"`
	Mute   ui.Point  `json:"mute"`
	Pause  *ui.Point `json:"pause,omitempty"`
}

// Export the transport controls of the catalog's real players. The browser
// proof decodes actual media with them, so a moved or renamed control cannot
// keep passing on stale coordinates.
func TestMediaPlayerBrowserPlan(t *testing.T) {
	output := os.Getenv("GENUI_MEDIA_PLAYER_PLAN")
	if output == "" {
		t.Skip("set GENUI_MEDIA_PLAYER_PLAN to an absolute browser-plan output path")
	}
	if !filepath.IsAbs(output) {
		t.Fatal("GENUI_MEDIA_PLAYER_PLAN must be an absolute path")
	}
	var plans []mediaPlayerBrowserCase
	for _, kind := range []string{"audio", "video"} {
		t.Run(kind, func(t *testing.T) {
			var spec Spec
			for _, entry := range Catalog() {
				if entry.Type == kind {
					spec = entry.Spec
					break
				}
			}
			if len(spec.Items) == 0 {
				t.Fatalf("missing catalog %s", kind)
			}
			state := NewState()
			poster := mediaAnchorSource(t, 640, 360, color.RGBA{30, 60, 90, 255})
			tt := ui.NewTester(func(c *ui.Context) {
				theme := *ui.LightTheme()
				theme.Background = ui.Hex("#f8fafc")
				c.SetTheme(&theme)
				ui.Scroll(c).Fill().Children(func() {
					ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
						Render(c, spec, Options{State: state, MediaURL: func(reference string) string {
							if reference == "assets/cover-a.png" {
								return poster
							}
							return reference
						}})
					})
				})
			}, 640, 720)
			tt.Frame()
			tt.Frame()
			button := func(name string) ui.Rect {
				info, ok := tt.AccessByRole(ui.RoleButton, name)
				if !ok {
					t.Fatalf("%s: missing transport button %q: %v", kind, name, tt.Texts())
				}
				return info.Bounds
			}
			center := func(r ui.Rect) ui.Point {
				return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
			}
			plan := mediaPlayerBrowserCase{Type: kind, Spec: spec}
			plan.Play = center(button(kind + " 播放"))
			plan.Volume = center(button("音量"))
			if err := tt.Click("音量"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			mute := button("静音")
			if mute.W <= 0 {
				t.Fatalf("%s: mute control is not reachable from the volume panel", kind)
			}
			plan.Mute = center(mute)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			plans = append(plans, plan)
		})
	}
	if t.Failed() {
		return
	}
	data, err := json.MarshalIndent(plans, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("exported %d player transport plans to %s", len(plans), output)
}
