package genui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

type mediaImageBrowserProbe struct {
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Expected [3]int `json:"expected"`
}

type mediaImageBrowserStep struct {
	Name        string                  `json:"name"`
	Kind        string                  `json:"kind"`
	X           float32                 `json:"x,omitempty"`
	Y           float32                 `json:"y,omitempty"`
	Value       string                  `json:"value,omitempty"`
	Events      int                     `json:"events"`
	ModalOpen   *bool                   `json:"modalOpen,omitempty"`
	CloseButton *ui.Rect                `json:"closeButton,omitempty"`
	PixelProbe  *mediaImageBrowserProbe `json:"pixelProbe,omitempty"`
}

type mediaImageBrowserCase struct {
	Name          string                  `json:"name"`
	Type          string                  `json:"type"`
	Width         int                     `json:"width"`
	Height        int                     `json:"height"`
	Spec          Spec                    `json:"spec"`
	Frame         ui.Rect                 `json:"frame"`
	Image         ui.Rect                 `json:"image"`
	Tool          *ui.Rect                `json:"tool,omitempty"`
	BeforeLabel   *ui.Rect                `json:"beforeLabel,omitempty"`
	AfterLabel    *ui.Rect                `json:"afterLabel,omitempty"`
	BeforeCaption *ui.Rect                `json:"beforeCaption,omitempty"`
	AfterCaption  *ui.Rect                `json:"afterCaption,omitempty"`
	Steps         []mediaImageBrowserStep `json:"steps"`
}

// Export CPU-verified pointer/key input for the production browser canvas.
// The wire round trip keeps the author fields, including Node.Type, intact.
func TestMediaImageAnchorBrowserPlan(t *testing.T) {
	output := os.Getenv("GENUI_IMAGE_ANCHOR_PLAN")
	if output == "" {
		t.Skip("set GENUI_IMAGE_ANCHOR_PLAN to an absolute browser-plan output path")
	}
	if !filepath.IsAbs(output) {
		t.Fatal("GENUI_IMAGE_ANCHOR_PLAN must be an absolute path")
	}
	var plans []mediaImageBrowserCase
	for _, kind := range []string{"image", "compare"} {
		for _, width := range []int{390, 648} {
			for _, source := range []struct {
				name          string
				width, height int
			}{{"landscape", 600, 325}, {"portrait", 120, 240}, {"panorama", 640, 120}} {
				name := fmt.Sprintf("%s-%d-%s", kind, width, source.name)
				t.Run(name, func(t *testing.T) {
					red := mediaAnchorSource(t, source.width, source.height, color.RGBA{220, 20, 30, 255})
					fields := map[string]any{"type": kind, "src": red, "alt": "anchored-image", "caption": "authored caption"}
					if kind == "compare" {
						blue := mediaAnchorSource(t, source.width, source.height, color.RGBA{20, 40, 220, 255})
						fields = map[string]any{"type": kind, "title": "Authored compare", "mode": "slider", "height": 240,
							"before": map[string]any{"src": red, "alt": "before-source", "label": "之前", "caption": "封面 A"},
							"after":  map[string]any{"src": blue, "alt": "after-source", "label": "之后", "caption": "封面 B"}}
					}
					wire, err := json.Marshal(map[string]any{"items": []any{fields}})
					if err != nil {
						t.Fatal(err)
					}
					var spec Spec
					if err = json.Unmarshal(wire, &spec); err != nil {
						t.Fatal(err)
					}
					if len(spec.Items) != 1 || spec.Items[0].Type != kind || spec.Items[0].String("type") != kind {
						t.Fatal("wire spec lost its component discriminator")
					}
					plan := mediaImageBrowserCase{Name: name, Type: kind, Width: width, Height: 560, Spec: spec}
					tt := mediaAnchorTester(spec, width, plan.Height)
					// The shared geometry tester intentionally has no host callback.
					// Replay a second real renderer with one to observe zero events.
					state := NewState()
					events := 0
					eventTester := ui.NewTester(func(c *ui.Context) {
						theme := *ui.LightTheme()
						theme.Background = ui.Hex("#f8fafc")
						c.SetTheme(&theme)
						ui.Scroll(c).Fill().Children(func() {
							ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
								Render(c, spec, Options{State: state, OnAction: func(Action) { events++ }})
							})
						})
					}, width, plan.Height)
					eventTester.SetPreferences(ui.Preferences{ReduceMotion: true})
					eventTester.Frame()
					eventTester.Frame()
					testers := []*ui.Tester{tt, eventTester}
					find := func(label string) ui.Rect {
						r, ok := tt.Find(label)
						if !ok {
							t.Fatalf("missing %s: %v", label, tt.Texts())
						}
						other, ok := eventTester.Find(label)
						if !ok || r != other {
							t.Fatalf("host callback changed %s geometry: %+v / %+v", label, r, other)
						}
						return r
					}
					record := func(step mediaImageBrowserStep) {
						if events != 0 {
							t.Fatalf("local media input emitted %d host events", events)
						}
						step.Events = events
						plan.Steps = append(plan.Steps, step)
					}
					click := func(x, y float32) {
						for _, current := range testers {
							current.ClickAt(x, y)
							current.Frame()
						}
					}
					key := func(value ui.Key) {
						for _, current := range testers {
							current.Key(0, value)
							current.Frame()
						}
					}
					label := "查看图片 anchored-image"
					if kind == "compare" {
						label = "拖动前后图片分割线"
					}
					plan.Frame = find(label)
					plan.Image = mediaAnchorExpected(plan.Frame, float32(source.width), float32(source.height))
					if kind == "image" {
						if want := float32(width-28) * 9 / 16; math.Abs(float64(plan.Frame.H-want)) > .1 {
							t.Fatalf("image lost its 16:9 frame: %+v", plan.Frame)
						}
						tool := ui.Rect{X: plan.Image.X + plan.Image.W - 40, Y: plan.Image.Y + plan.Image.H - 40, W: 32, H: 32}
						plan.Tool = &tool
						pixel := tt.Image().RGBAAt(int(tool.X+16), int(tool.Y+2))
						if pixel.R < 190 || pixel.G < 190 || pixel.B < 190 {
							t.Fatalf("expand tool is missing at the source-image anchor: %v", pixel)
						}
						x, y := plan.Frame.X+2, plan.Frame.Y+plan.Frame.H/2
						if plan.Image.Y > plan.Frame.Y+1 {
							x, y = plan.Frame.X+plan.Frame.W/2, plan.Frame.Y+2
						}
						if x >= plan.Image.X && x < plan.Image.X+plan.Image.W && y >= plan.Image.Y && y < plan.Image.Y+plan.Image.H {
							t.Fatal("opening point must exercise the outer frame's letterbox")
						}
						click(x, y)
						closeButton := find("关闭")
						if closeButton.W <= 0 || closeButton.H <= 0 || closeButton.X < 0 || closeButton.Y < 0 || closeButton.X+closeButton.W > float32(width) || closeButton.Y+closeButton.H > float32(plan.Height) {
							t.Fatalf("lightbox close button is not visible: %+v", closeButton)
						}
						open := true
						record(mediaImageBrowserStep{Name: "open-from-letterbox", Kind: "click", X: x, Y: y, ModalOpen: &open, CloseButton: &closeButton})
						key(ui.KeyEscape)
						for _, current := range testers {
							if current.HasText("关闭") || !current.Focused(label) {
								t.Fatal("Escape did not close the lightbox and restore image focus")
							}
						}
						closed := false
						record(mediaImageBrowserStep{Name: "escape-restores-focus", Kind: "key", Value: "Escape", ModalOpen: &closed, CloseButton: &closeButton})
					} else {
						if plan.Frame.H != 240 {
							t.Fatalf("compare frame height changed: %+v", plan.Frame)
						}
						beforeLabel, afterLabel := find("之前"), find("之后")
						beforeCaption, afterCaption := find("封面 A"), find("封面 B")
						plan.BeforeLabel, plan.AfterLabel = &beforeLabel, &afterLabel
						plan.BeforeCaption, plan.AfterCaption = &beforeCaption, &afterCaption
						if beforeLabel.X < plan.Image.X+9 || beforeLabel.Y < plan.Image.Y+9 || afterLabel.X+afterLabel.W > plan.Image.X+plan.Image.W-9 || afterLabel.Y < plan.Image.Y+9 {
							t.Fatal("compare labels escaped the actual source image")
						}
						if math.Abs(float64(beforeCaption.X-plan.Image.X)) > 1 || math.Abs(float64(afterCaption.X+afterCaption.W-plan.Image.X-plan.Image.W)) > 1 {
							t.Fatal("compare captions do not align to the source image edges")
						}
						probe := func(expected [3]int) *mediaImageBrowserProbe {
							p := &mediaImageBrowserProbe{X: int(plan.Image.X + plan.Image.W*.35), Y: int(plan.Image.Y + plan.Image.H*.65), Expected: expected}
							want := color.RGBA{uint8(expected[0]), uint8(expected[1]), uint8(expected[2]), 255}
							for _, current := range testers {
								if got := current.Image().RGBAAt(p.X, p.Y); got != want || !current.Focused(label) {
									t.Fatalf("compare source pixel or focus mismatch: got=%v wanted=%v focused=%v", got, want, current.Focused(label))
								}
							}
							return p
						}
						x, y := plan.Frame.X+plan.Frame.W/2, plan.Frame.Y+plan.Frame.H-4
						click(x, y)
						record(mediaImageBrowserStep{Name: "focus-frame-bottom", Kind: "click", X: x, Y: y, PixelProbe: probe([3]int{220, 20, 30})})
						key(ui.KeyEnd)
						record(mediaImageBrowserStep{Name: "show-before", Kind: "key", Value: "End", PixelProbe: probe([3]int{220, 20, 30})})
						key(ui.KeyHome)
						record(mediaImageBrowserStep{Name: "show-after", Kind: "key", Value: "Home", PixelProbe: probe([3]int{20, 40, 220})})
					}
					plans = append(plans, plan)
				})
			}
		}
	}
	if t.Failed() {
		return
	}
	if len(plans) != 12 {
		t.Fatalf("incomplete image browser plan: %d cases", len(plans))
	}
	data, err := json.MarshalIndent(plans, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var replay []mediaImageBrowserCase
	if err = json.Unmarshal(data, &replay); err != nil {
		t.Fatal(err)
	}
	for _, plan := range replay {
		if len(plan.Spec.Items) != 1 || plan.Spec.Items[0].Type != plan.Type || plan.Spec.Items[0].String("type") != plan.Type {
			t.Fatalf("exported spec lost the type for %s", plan.Name)
		}
	}
	if err = os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("exported %d CPU-verified browser cases to %s", len(plans), output)
}
