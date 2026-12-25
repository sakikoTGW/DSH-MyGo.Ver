package genui

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func basicsInkRows(img *image.RGBA, x0, x1, y0, y1 int) int {
	count := 0
	for y := max(0, y0); y < min(img.Rect.Dy(), y1); y++ {
		for x := max(0, x0); x < min(img.Rect.Dx(), x1); x++ {
			p := img.RGBAAt(x, y)
			if p.R < 140 && p.G < 150 && p.B < 160 {
				count++
			}
		}
	}
	return count
}
func TestBasicsMathFractionRootAndScriptsHaveNativeGeometry(t *testing.T) {
	const size = float32(28)
	frac, err := basicsMathGeometry(`\frac{1}{2}`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	var bar *basicsMathOp
	for i := range frac.ops {
		if len(frac.ops[i].points) == 2 {
			bar = &frac.ops[i]
			break
		}
	}
	if bar == nil || len(frac.ops) < 3 || frac.h < 20 || frac.d < 8 {
		t.Fatalf("fraction not laid out: %+v", frac)
	}
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(120, 100).Draw(func(p *ui.Painter, r ui.Rect) { frac.draw(p, r, ui.RGB(20, 30, 40)) })
	}, 120, 100, 1)
	barY := int(math.Round(float64(frac.h + bar.y + bar.points[0].Y)))
	w := int(frac.w)
	if n := basicsInkRows(img, 1, w-1, barY-1, barY+2); n < w-3 {
		t.Fatalf("fraction bar pixels=%d width=%d y=%d", n, w, barY)
	}
	if basicsInkRows(img, 0, w, 0, barY-2) < 5 || basicsInkRows(img, 0, w, barY+2, int(frac.h+frac.d)+1) < 5 {
		t.Fatal("fraction numerator and denominator are not visible on opposite sides")
	}
	root, err := basicsMathGeometry(`\sqrt{x}`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	foundRoot := false
	for _, op := range root.ops {
		if len(op.points) >= 5 && op.points[2].Y > op.points[3].Y+size*.4 {
			foundRoot = true
		}
	}
	if !foundRoot {
		t.Fatal("root has no radical diagonal and roof")
	}
	rootImg := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(120, 100).Draw(func(p *ui.Painter, r ui.Rect) { root.draw(p, r, ui.RGB(20, 30, 40)) })
	}, 120, 100, 1)
	if basicsInkRows(rootImg, 1, int(math.Ceil(float64(size*.6))), 0, int(root.h+root.d)) < 20 {
		t.Fatal("root path is not visible")
	}
	for _, test := range []struct {
		source string
		sup    bool
	}{{`x^2`, true}, {`x_2`, false}} {
		b, err := basicsMathGeometry(test.source, size, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(b.ops) != 2 {
			t.Fatalf("%s: ops=%d", test.source, len(b.ops))
		}
		base, script := b.ops[0], b.ops[1]
		baseBaseline := base.y + base.text.Lines()[0].Baseline
		scriptBaseline := script.y + script.text.Lines()[0].Baseline
		if test.sup && scriptBaseline >= baseBaseline-size*.3 || !test.sup && scriptBaseline <= baseBaseline+size*.15 {
			t.Fatalf("%s is on the text baseline: base=%v script=%v", test.source, baseBaseline, scriptBaseline)
		}
		paint := ui.Render(func(c *ui.Context) {
			ui.Box(c).Size(100, 100).Draw(func(p *ui.Painter, r ui.Rect) { b.draw(p, r, ui.RGB(20, 30, 40)) })
		}, 100, 100, 1)
		if basicsInkRows(paint, int(script.x), int(b.w)+1, 0, int(b.h+b.d)+1) < 5 {
			t.Fatalf("%s script glyph missing", test.source)
		}
		// A flat "x2" must fail both the baseline rule and the image comparison.
		flat := basicsMathGlyph("x2", "mi", basicsMathStyle{size: size})
		negative := ui.Render(func(c *ui.Context) {
			ui.Box(c).Size(100, 100).Draw(func(p *ui.Painter, r ui.Rect) { flat.draw(p, r, ui.RGB(20, 30, 40)) })
		}, 100, 100, 1)
		if bytes.Equal(paint.Pix, negative.Pix) {
			t.Fatalf("%s is plain source text", test.source)
		}
	}
	matrix, err := basicsMathGeometry(`\begin{pmatrix}a&b\\c&d\end{pmatrix}`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	stretch := false
	for _, op := range matrix.ops {
		if len(op.points) > 10 && op.points[len(op.points)-1].Y-op.points[0].Y > size {
			stretch = true
		}
	}
	if !stretch {
		t.Fatal("matrix parentheses did not stretch around both rows")
	}
	cached, err := basicsMathGeometry(`\frac{1}{2}`, size, false)
	if err != nil || cached.ops[0].text != frac.ops[0].text {
		t.Fatal("shaped formula was not reused")
	}
	if _, err := basicsMathGeometry(`\notARealMacro{a}`, size, false); err == nil {
		t.Fatal("unknown TeX silently accepted")
	}
	if _, err := basicsMathLayout(&basicsMathNode{tag: "unimplemented"}, basicsMathStyle{size: size}, 0); err == nil {
		t.Fatal("unsupported MathML silently accepted")
	}
}
func TestBasicsInlineRichTextMathAndLiteralFences(t *testing.T) {
	source := "**Bold** and `code` ==highlight $x_i$==\n[guide](https://example.com)"
	spec := basicsTestSpec(t, `{"items":[{"type":"text","content":"**Bold** and `+"`code`"+` ==highlight $x_i$==\n[guide](https://example.com)"}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{}), 420, 180)
	shown := strings.Join(tt.Texts(), "|")
	if strings.Contains(shown, "**") || strings.Contains(shown, "==") || strings.Contains(shown, "$x_i$") || !strings.Contains(shown, "Bold and code highlight") || !strings.Contains(shown, "guide") {
		t.Fatalf("raw markup or missing content: %q", shown)
	}
	plain := ui.NewTester(func(c *ui.Context) { ui.Text(c, "Bold and code highlight xi\nguide").FontSize(14) }, 420, 180)
	if bytes.Equal(tt.Image().Pix, plain.Image().Pix) {
		t.Fatal("rich text/math paints exactly like plain text")
	}
	var object bool
	for _, run := range basicsInlineRuns(source) {
		if run.math && run.text == "x_i" && run.mark {
			object = true
		}
	}
	if !object {
		t.Fatal("math inside highlight not parsed")
	}
	literal := "```sh\n**unchanged** $x$\n```\n\\$5 and \\(x^2\\)"
	runs := basicsInlineRuns(literal)
	if len(runs) < 3 || runs[0].text != "```sh\n**unchanged** $x$\n```" || runs[0].math || runs[0].bold {
		t.Fatalf("fence was interpreted: %+v", runs)
	}
	for _, unclosed := range []string{"$x", "$$x", "\\(x", "**open", "`open"} {
		if len(basicsInlineRuns(unclosed)) == 0 {
			t.Fatalf("lost unclosed source %q", unclosed)
		}
	}
	var action Action
	link := ui.NewTester(func(c *ui.Context) {
		basicsInline(c, "[source](/repo/main.go)", 14, c.Theme().Text, Options{OnAction: func(a Action) { action = a }})
	}, 300, 100)
	link.ClickAt(10, 8)
	if action.Kind != "open-file" || action.ID != "/repo/main.go" {
		t.Fatalf("inline file link did not report its target: %+v", action)
	}
}
func TestBasicsMetricCountUpUnitsAndReducedMotion(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"hero","value":"64%","title":"Hero"},{"type":"stat","size":"hero","label":"Hero metric","value":"12.50 GB"},{"type":"stat","label":"Regular","value":"42"}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{}), 500, 400)
	joined := func() string { return strings.Join(tt.Texts(), "|") }
	if !strings.Contains(joined(), "0%") || !strings.Contains(joined(), "0.00GB") || !strings.Contains(joined(), "42") {
		t.Fatalf("count-up did not start at zero, or regular stat animated: %s", joined())
	}
	tt.Advance(360 * time.Millisecond)
	tt.Frame()
	if !strings.Contains(joined(), "56%") || !strings.Contains(joined(), "10.94GB") {
		t.Fatalf("720ms cubic animation midpoint wrong: %s", joined())
	}
	tt.Advance(360 * time.Millisecond)
	tt.Frame()
	if !strings.Contains(joined(), "64%") || !strings.Contains(joined(), "12.50GB") {
		t.Fatalf("count-up did not finish exactly: %s", joined())
	}
	if tt.FramePending() {
		t.Fatal("completed metrics keep requesting frames")
	}
	reduced := ui.NewTesterWith(basicsTestView(spec, Options{}), 500, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if text := strings.Join(reduced.Texts(), "|"); !strings.Contains(text, "64%") || !strings.Contains(text, "12.50GB") || reduced.FramePending() {
		t.Fatalf("reduced motion not final on mount: %s", text)
	}
	for _, value := range []string{"v0.9.9", "1,6328", "1e3", "−4"} {
		if basicsSplitMetric(value).numeric {
			t.Fatalf("ambiguous/version value animated: %q", value)
		}
	}
	unit := basicsSplitMetric("1,632.80 GB")
	if !unit.numeric || unit.target != 1632.8 || unit.decimals != 2 || unit.unit != "GB" {
		t.Fatalf("grouped value wrong: %+v", unit)
	}
}
func TestBasicsLightSurfaceKeepsHostBackground(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"badge","text":"Ready"}]}`)
	for _, background := range []ui.Color{ui.Hex("#ffffff"), ui.Hex("#e8f0e9")} {
		view := func(withComponent bool) func(*ui.Context) {
			return func(c *ui.Context) {
				c.SetTheme(ui.LightTheme())
				ui.Column(c).Fill().Background(background).Children(func() {
					if withComponent {
						Render(c, spec, Options{})
					}
				})
			}
		}
		actual := ui.NewTester(view(true), 360, 90)
		reference := ui.NewTester(view(false), 360, 90)
		for _, point := range []image.Point{{X: 300, Y: 10}, {X: 300, Y: 22}} {
			if got, want := actual.Image().RGBAAt(point.X, point.Y), reference.Image().RGBAAt(point.X, point.Y); got != want {
				t.Fatalf("atomic component paints an unwanted background strip at %v: got=%v host=%v", point, got, want)
			}
		}
	}
}

func TestBasicsOfficialHeadingTypographyIsPainted(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"text","size":"h2","content":"Clear title","tone":"info"}]}`)
	actual := ui.NewTester(basicsTestView(spec, Options{}), 360, 90)
	reference := func(weight int) *ui.Tester {
		return ui.NewTester(func(c *ui.Context) {
			ui.Themed(c, designTheme(c.Theme())).FillWidth().Background(ui.Transparent).Children(func() {
				ui.Text(c, "Clear title").FontSize(19).FontWeight(weight).LineHeight(1.3).TextColor(c.Theme().Accent)
			})
		}, 360, 90)
	}
	want := reference(700)
	if a, b := basicsRect(t, actual, "Clear title"), basicsRect(t, want, "Clear title"); !basicsNear(a.H, b.H) || !bytes.Equal(actual.Image().Pix, want.Image().Pix) {
		t.Fatalf("h2 does not paint as the official 19px/700/1.3 reference: actual=%+v expected=%+v", a, b)
	}
	if bytes.Equal(actual.Image().Pix, reference(400).Image().Pix) {
		t.Fatal("plain-weight negative control passed")
	}
	card := basicsTestSpec(t, `{"items":[{"type":"card","title":"Card title","eyebrow":"Section","tone":"info","items":[{"type":"text","content":"Body"}]}]}`)
	ct := ui.NewTester(basicsTestView(card, Options{}), 360, 200)
	eyebrow, title, body := basicsRect(t, ct, "Section"), basicsRect(t, ct, "Card title"), basicsRect(t, ct, "Body")
	if !basicsNear(eyebrow.X, 16) || !basicsNear(eyebrow.Y, 16) || !basicsNear(title.Y-eyebrow.Y-eyebrow.H, 12) || !basicsNear(body.Y-title.Y-title.H, 12) {
		t.Fatalf("card does not preserve padding16, gap12 and authored case: eyebrow=%+v title=%+v body=%+v", eyebrow, title, body)
	}
}
func TestBasicsBlocksLiteralFillSelectionAndReadOnly(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"blocks","id":"palette","columns":2,"rows":[{"variant":"outline","cells":[{"id":"dark","text":"Dark","color":"#101010","selected":true},{"id":"light","text":"Light","color":"yellow"}]}]}]}`)
	state := NewState()
	var actions []Action
	tt := ui.NewTester(basicsTestView(spec, Options{State: state, OnAction: func(a Action) { actions = append(actions, a) }}), 400, 100)
	before := append([]byte(nil), tt.Image().Pix...)
	dark, light := basicsRect(t, tt, "Dark"), basicsRect(t, tt, "Light")
	darkPixel := tt.Image().RGBAAt(int(dark.X+5), int(dark.Y+5))
	lightPixel := tt.Image().RGBAAt(int(light.X+5), int(light.Y+5))
	if darkPixel.R > 30 || darkPixel.G > 30 || lightPixel.R < 240 || lightPixel.G < 240 || lightPixel.B > 10 {
		t.Fatalf("literal colors were tinted or ignored: dark=%v light=%v", darkPixel, lightPixel)
	}
	if err := tt.Click("Light"); err != nil {
		t.Fatal(err)
	}
	if state.value("palette", nil) != "light" || len(actions) != 1 || bytes.Equal(before, tt.Image().Pix) {
		t.Fatalf("selection did not change its state and visible ring: state=%v actions=%v", state.values, actions)
	}
	actions = nil
	readOnly := ui.NewTester(basicsTestView(spec, Options{OnAction: func(a Action) { actions = append(actions, a) }}), 400, 100)
	_ = readOnly.Click("Light")
	if len(actions) != 0 {
		t.Fatal("nil-state read-only blocks emitted action")
	}
}

func TestBasicsMathSemanticsPreview(t *testing.T) {
	out := os.Getenv("GENUI_BASICS_MATH_SEMANTICS_PREVIEW")
	if out == "" {
		t.Skip("set GENUI_BASICS_MATH_SEMANTICS_PREVIEW")
	}
	spec := basicsTestSpec(t, `{"title":"Native MathML semantics","items":[{"type":"card","title":"Aligned equation groups","items":[{"type":"text","content":"$$\\begin{aligned}a&=b & c&=d & e&=f\\\\g&=h & i&=j & k&=l\\end{aligned}$$"}]},{"type":"card","title":"Solid, dashed and exterior array rules","items":[{"type":"text","content":"$$\\begin{array}{|c:c||r|}\\hline a&b&c\\\\\\hdashline d&e&f\\\\\\hline\\end{array}$$"}]},{"type":"card","title":"Phasor angle and actuarial enclosure","items":[{"type":"text","content":"$\\phase{x+y}\\qquad \\angl{x+y}$"}]},{"type":"card","title":"Stretching fences retain comma and semicolon","items":[{"type":"text","content":"$\\left(\\frac{a}{b},\\frac{c}{d};e\\right)$"}]},{"type":"text","content":"[Source at safe-integer maximum](source.go#L9007199254740991)"}]}`)
	preview := ui.NewTester(basicsTestView(spec, Options{State: NewState(), OnAction: func(Action) {}}), 700, 650)
	preview.SetScale(1.5)
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, preview.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestBasicsRichPreview(t *testing.T) {
	out := os.Getenv("GENUI_BASICS_RICH_PREVIEW")
	if out == "" {
		t.Skip("set GENUI_BASICS_RICH_PREVIEW")
	}
	spec := basicsTestSpec(t, `{"title":"Native inline text and formulas","items":[{"type":"text","size":"h1","content":"**Strong** · `+"`code`"+` · ==highlight=="},{"type":"text","content":"A fraction $\\frac{x+1}{y}$, a root $\\sqrt{x^2+1}$ and scripts $x_i^2$ share one text line."},{"type":"text","content":"$$\\sum_{i=1}^{n} i = \\frac{n(n+1)}{2}$$"},{"type":"text","content":"A matrix $\\begin{pmatrix}a&b\\\\c&d\\end{pmatrix}$ and $\\int_0^1 x^2\\,dx$"},{"type":"hero","label":"Animated value","value":"99.96%","title":"Count-up reaches its exact target","subtitle":"720 ms · respects reduced motion"},{"type":"stat","size":"hero","label":"Data transferred","value":"6.8 GB","spark":[2,6,4,9]}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{State: NewState()}), 700, 650)
	tt.Advance(time.Second)
	tt.SetScale(1.5)
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
