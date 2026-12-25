package genui

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBasicsNativeCodePillIsIndivisibleAndPaintsBorder(t *testing.T) {
	var box basicsMathBox
	const source = "a long identifier"
	actual := ui.NewTester(func(c *ui.Context) {
		box = basicsInlineCode(c, source, 20, Options{}, false)
		basicsInline(c, "`"+source+"`", 20, c.Theme().Text, Options{}).Width(80).LineHeight(1.7)
	}, 260, 100)
	if got := basicsRect(t, actual, source); got.H > 45 || box.w < 150 {
		t.Fatalf("code split over lines instead of keeping one object: paragraph=%+v object=%+v", got, box)
	}
	paint := actual.Image()
	border := 0
	for y := 0; y < 40; y++ {
		for x := 4; x < int(box.w)-4; x++ {
			p := paint.RGBAAt(x, y)
			if p.R >= 200 && p.R <= 235 && p.G >= 200 && p.G <= 235 && p.B >= 200 && p.B <= 235 {
				border++
			}
		}
	}
	if border < 100 {
		t.Fatalf("native code border missing, matching pixels=%d", border)
	}
	plain := ui.NewTester(func(c *ui.Context) {
		ui.Text(c, source).Width(80).Font("Consolas").FontSize(18.4).Wrap().LineHeight(1.7)
	}, 260, 100)
	if bytes.Equal(paint.Pix, plain.Image().Pix) || basicsRect(t, plain, source).H <= basicsRect(t, actual, source).H {
		t.Fatal("wrapped plain-text negative control did not differ")
	}
}

func TestBasicsMetricUnitsHaveOfficialGapAndUntrackedType(t *testing.T) {
	for _, tc := range []struct {
		ratio, gap float32
		weight     int
	}{{.5, 3, 600}, {.44, 4, 650}} {
		actual := ui.NewTester(func(c *ui.Context) {
			owner := ui.Box(c)
			owner.Children(func() {
				basicsMetric(c, owner, "24 GB", 40, c.Theme().Text, false, Options{}, tc.ratio).FontWeight(700).LetterSpacing(-1.2).LineHeight(1.05)
			})
		}, 300, 80)
		reference := func(gap float32, tracked bool) *ui.Tester {
			return ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Children(func() {
					ui.RichText(c, ui.Span{Text: "24"}, ui.Span{Text: "GB", Size: 40 * tc.ratio, Weight: tc.weight, Color: c.Theme().TextMuted, PaddingStart: gap, NoLetterSpacing: !tracked}).FontSize(40).TextColor(c.Theme().Text).FontWeight(700).LetterSpacing(-1.2).LineHeight(1.05).Wrap()
				})
			}, 300, 80)
		}
		if !bytes.Equal(actual.Image().Pix, reference(tc.gap, false).Image().Pix) {
			t.Fatalf("unit geometry/ink does not match official gap=%g, ratio=%g, weight=%d", tc.gap, tc.ratio, tc.weight)
		}
		if bytes.Equal(actual.Image().Pix, reference(0, false).Image().Pix) || bytes.Equal(actual.Image().Pix, reference(tc.gap, true).Image().Pix) {
			t.Fatal("missing-gap or inherited-letterspacing negative control passed")
		}
	}
}

func TestBasicsThemeTokensSurfaceAndDarkBlockPixels(t *testing.T) {
	for _, tc := range []struct {
		source string
		dark   bool
		want   ui.Color
	}{
		{"var(--dsw-static-deepseek-400)", false, ui.RGB(122, 170, 255)},
		{"var(--dsw-alias-bg-layer-2)", false, ui.RGB(255, 255, 255)},
		{"var(--dsw-alias-bg-layer-2)", true, ui.RGB(44, 44, 46)},
		{"var(--missing, rgb(20 30 40))", false, ui.RGB(20, 30, 40)},
		{"color-mix(in srgb, red 25%, transparent)", false, ui.RGBA(255, 0, 0, .25)},
		{"color-mix(in srgb, rgb(100 150 200), white 20%)", false, ui.RGB(131, 171, 211)},
	} {
		if got := basicsResolveColor(tc.source, tc.dark, ui.Transparent, 0); got != tc.want {
			t.Errorf("%s dark=%v got=%v want=%v", tc.source, tc.dark, got, tc.want)
		}
	}
	for _, dark := range []bool{false, true} {
		theme := ui.LightTheme()
		if dark {
			theme = ui.DarkTheme()
		}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(theme)
			ui.Column(c).Fill().Background(theme.Background).Gap(12).Children(func() {
				cardView(c, Node{Items: []Node{{Type: "spacer", Fields: map[string]any{"height": 40.}}}}, Options{}).Label("Surface")
				basicsBlocks(c, Node{Fields: map[string]any{"id": "palette", "rows": []any{map[string]any{"cells": []any{map[string]any{"text": "Tone", "tone": "warning"}}}}}}, Options{State: NewState()})
			})
		}, 300, 180)
		img := tt.Image()
		surface := basicsRect(t, tt, "Surface")
		// Sample below the lit top edge: a default card must use its scoped
		// theme material, while explicitly authored CSS tokens above stay exact.
		got := basicsAt(img, surface, 20, surface.H-20)
		want := theme.Surface
		if dark {
			want = want.Mix(theme.Text, .04)
		}
		if got.R != want.R || got.G != want.G || got.B != want.B {
			t.Fatalf("surface dark=%v got=%v want=%v", dark, got, want)
		}
		blocks := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(theme)
			ui.Column(c).Fill().Background(theme.Background).Children(func() {
				basicsBlocks(c, Node{Fields: map[string]any{"id": "palette", "rows": []any{map[string]any{"cells": []any{map[string]any{"text": "Tone", "tone": "warning"}}}}}}, Options{State: NewState()})
			})
		}, 300, 80)
		r := basicsRect(t, blocks, "Tone")
		alpha := float32(.12)
		if dark {
			alpha = .28
		}
		reference := ui.Render(func(c *ui.Context) {
			ui.Box(c).Fill().Background(theme.Background).Children(func() { ui.Box(c).Fill().Background(theme.Warning.Alpha(alpha)) })
		}, 30, 30, 1)
		if got, want := basicsAt(blocks.Image(), r, 8, 8), reference.RGBAAt(8, 8); got != want {
			t.Fatalf("semantic block dark=%v wrong alpha: got=%v want=%v rect=%+v", dark, got, want, r)
		}
	}
}

func TestBasicsStatDeltaKeepsContentWidth(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		statView(c, Node{Fields: map[string]any{"label": "Requests", "value": "749", "delta": "+18%"}}, Options{})
	}, 300, 150)
	r := basicsRect(t, tt, "+18%")
	if r.X+r.W > 100 {
		t.Fatalf("delta caption expanded: %+v", r)
	}
	// Compare with the same card without a delta: an identical pixel proves the
	// badge tint stayed inside its own label instead of filling the surface.
	x, y := 180, int(r.Y+r.H/2)
	got := tt.Image().RGBAAt(x, y)
	if got.G > got.R+2 || got.G > got.B+2 {
		t.Fatalf("delta background stretched across the stat: got=%v", got)
	}
	tinted := tt.Image().RGBAAt(int(r.X+4), y)
	if tinted.G <= tinted.R+4 {
		t.Fatalf("delta tint itself is missing: %v", tinted)
	}
}

func TestBasicsHeroGradientUsesEllipticalRadii(t *testing.T) {
	paint := func(tone string) *image.RGBA {
		return ui.Render(func(c *ui.Context) {
			ui.Box(c).Size(400, 200).Draw(func(p *ui.Painter, r ui.Rect) { basicsHeroWash(p, r, ui.RGB(255, 0, 0), tone, 0) })
		}, 400, 200, 1)
	}
	img := paint("accent")
	for _, pt := range [][2]int{{304, 0}, {399, 56}, {210, 90}} {
		x, y := float64(pt[0])+.5, float64(pt[1])+.5
		distance := math.Hypot((400-x)/480, y/280)
		radial := .22 * math.Max(0, 1-distance/.58)
		linear := .07 * math.Max(0, 1-y/140)
		want := 255 * (1 - radial) * (1 - linear)
		if got := img.RGBAAt(pt[0], pt[1]); math.Abs(float64(got.G)-want) > 3 {
			t.Fatalf("hero radial ellipse pixel at %v=%v, expected green %.1f", pt, got, want)
		}
	}
	if bytes.Equal(img.Pix, paint("danger").Pix) {
		t.Fatal("hero danger wash ignored its lower official alpha")
	}
}
