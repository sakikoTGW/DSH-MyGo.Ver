package genui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDesignSharedMaterialAndAccessibilityFallbacks(t *testing.T) {
	paint := func(background ui.Color, preferences ui.Preferences) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			theme := *ui.LightTheme()
			theme.Background = background
			c.SetTheme(&theme)
			ui.Column(c).Fill().Padding(12).Background(background).Children(func() {
				Render(c, Spec{Items: []Node{{Type: "card", Fields: map[string]any{"title": "Material"}, Items: []Node{{Type: "spacer", Fields: map[string]any{"height": 48.}}}}}}, Options{})
			})
		}, 340, 220)
		tt.SetPreferences(preferences)
		return tt
	}
	red, blue := ui.Hex("#fa7060"), ui.Hex("#508cf0")
	for _, tc := range []struct {
		name        string
		preferences ui.Preferences
		opaque      bool
	}{
		{"glass", ui.Preferences{}, false},
		{"reduced-transparency", ui.Preferences{ReduceTransparency: true}, true},
		{"high-contrast", ui.Preferences{HighContrast: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := paint(red, tc.preferences).Image().RGBAAt(40, 96)
			b := paint(blue, tc.preferences).Image().RGBAAt(40, 96)
			if tc.opaque {
				if a != b || a.A != 255 {
					t.Fatalf("accessibility material leaked the backing color: red=%v blue=%v", a, b)
				}
			} else if int(a.R)-int(a.B) < 8 || int(b.B)-int(b.R) < 8 {
				t.Fatalf("shared card lost its translucent material behind an opaque fallback: red=%v blue=%v", a, b)
			}
		})
	}
}

func TestDesignButtonHoverKeepsGeometryAndDisabledAppearance(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		opts := Options{State: NewState(), Disabled: disabled, OnAction: func(Action) {}}
		spec := Spec{Items: []Node{{Type: "button", Fields: map[string]any{"label": "Action", "action": "run", "tone": "primary"}}}}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(16).Children(func() { Render(c, spec, opts) })
		}, 340, 180)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		r, found := tt.Find("Action")
		if !found {
			t.Fatal("native button missing")
		}
		before := dataTestClone(tt.Image())
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(180 * time.Millisecond)
		after, _ := tt.Find("Action")
		if r != after {
			t.Fatal("hover changed the control geometry")
		}
		difference := dataTestImageDiff(before, tt.Image())
		if !disabled && difference < 20 {
			t.Fatalf("hover feedback is not visible: %d changed pixels", difference)
		}
		if disabled && difference != 0 {
			t.Fatalf("disabled button displayed hover feedback: %d changed pixels", difference)
		}
	}
}

func TestDesignButtonMaterialPreservesCallerCircle(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Themed(c, designTheme(c.Theme())).Fill().Padding(16).Background(ui.Hex("#ffffff")).Children(func() {
			controlsButtonLook(c, "", "primary").Size(40, 40).Radius(999).Label("Circle")
		})
	}, 120, 100)
	r, found := tt.Find("Circle")
	if !found {
		t.Fatal("native circular control missing")
	}
	img := tt.Image()
	corner := img.RGBAAt(int(r.X+4), int(r.Y+4))
	center := img.RGBAAt(int(r.X+20), int(r.Y+20))
	if int(corner.B)-int(corner.R) > 15 || int(center.B)-int(center.R) < 90 {
		t.Fatalf("shared material squared the caller's circular control: corner=%v center=%v", corner, center)
	}
}
