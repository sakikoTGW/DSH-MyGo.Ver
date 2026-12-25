package genui

import (
	"bytes"
	"fmt"
	"github.com/egoist/mygo/ui"
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestBasicsContainerQueryUsesSurfaceAndReflowsAfterResize(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"grid","cols":3,"items":[{"type":"text","content":"Bento A","span":2},{"type":"text","content":"Bento B"}]},{"type":"row","items":[{"type":"col","width":25,"items":[{"type":"text","content":"Column A"}]},{"type":"col","width":50,"items":[{"type":"text","content":"Column B"}]}]}]}`)
	pane := float32(400)
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Width(pane).Children(func() { Render(c, spec, Options{}) }) }, 1200, 400)
	check := func(narrow bool) {
		t.Helper()
		a, b := basicsRect(t, tt, "Bento A"), basicsRect(t, tt, "Bento B")
		x, y := basicsRect(t, tt, "Column A"), basicsRect(t, tt, "Column B")
		if narrow {
			if b.Y <= a.Y || y.Y <= x.Y || !basicsNear(a.W, pane) || !basicsNear(x.W, pane) {
				t.Fatalf("surface %g must be one column despite wide window: grid=%+v/%+v row=%+v/%+v", pane, a, b, x, y)
			}
		} else {
			if !basicsNear(a.Y, b.Y) || a.W < b.W*1.9 || !basicsNear(x.Y, y.Y) || !basicsNear(x.W, pane*.25) {
				t.Fatalf("wide surface did not restore spans/percent columns: grid=%+v/%+v row=%+v/%+v", a, b, x, y)
			}
		}
		if tt.FramePending() {
			t.Fatal("stable query container keeps requesting frames")
		}
	}
	check(true)
	pane = 800
	tt.Frame()
	check(false)
	pane = 560
	tt.Frame()
	check(true)
	pane = 561
	tt.Frame()
	check(false)
}
func TestBasicsDisabledRowPreservesHorizontalGeometry(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"row","wrap":true,"items":[{"type":"badge","label":"Badge","enableWhen":{"field":"ready","value":true}},{"type":"text","content":"Text","enableWhen":{"field":"ready","value":true}},{"type":"button","label":"Button","action":"go","enableWhen":{"field":"ready","value":true}}]}]}`)
	events := 0
	tt := ui.NewTester(basicsTestView(spec, Options{State: NewState(), OnAction: func(Action) { events++ }}), 800, 120)
	a, b, d := basicsRect(t, tt, "Badge"), basicsRect(t, tt, "Text"), basicsRect(t, tt, "Button")
	if !basicsNear(a.Y+a.H/2, b.Y+b.H/2) || !basicsNear(b.Y+b.H/2, d.Y+d.H/2) || b.X < a.X+a.W || d.X < b.X+b.W {
		t.Fatalf("disabled wrapper stretches or stacks row: %+v %+v %+v", a, b, d)
	}
	_ = tt.Click("Button")
	if events != 0 {
		t.Fatal("disabled button emitted action")
	}
}
func TestBasicsArrowInlineAndProgressMetadataConditions(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		arrowView(c, Node{Fields: map[string]any{"dir": "right", "length": 72., "label": "Continue"}}, Options{}).Label("Arrow")
	}, 300, 100)
	a, label := basicsRect(t, tt, "Arrow"), basicsRect(t, tt, "Continue")
	if label.X < a.X+72 || !basicsNear(label.Y+label.H/2, a.Y+a.H/2) || a.H > 24 {
		t.Fatalf("right-arrow caption must sit beside shaft: arrow=%+v label=%+v", a, label)
	}
	plain := ui.NewTester(func(c *ui.Context) {
		progressView(c, Node{Fields: map[string]any{"value": 37.}}, Options{}).Label("Gauge")
	}, 300, 80)
	if strings.Join(plain.Texts(), "|") != "Gauge" || !basicsNear(basicsRect(t, plain, "Gauge").H, 8) {
		t.Fatalf("absent metadata added percentage/row: texts=%v height=%g", plain.Texts(), basicsRect(t, plain, "Gauge").H)
	}
	labeled := ui.NewTester(basicsTestView(basicsTestSpec(t, `{"items":[{"type":"progress","value":37,"label":"Completed","valueLabel":"37 of 100"}]}`), Options{}), 300, 100)
	basicsRect(t, labeled, "Completed")
	basicsRect(t, labeled, "37 of 100")
	if strings.Contains(strings.Join(labeled.Texts(), "|"), "37%") {
		t.Fatal("bar invented a percentage despite supplied metadata")
	}
}
func TestBasicsFileLinkDecoderAndNativeClick(t *testing.T) {
	for _, tc := range []struct {
		source, path string
		line         int64
	}{{"src/main.ts#L24-L30", "src/main.ts", 24}, {"a%20b.go", "a b.go", 0}, {"C%3A%5Cwork%5Cmain.go#L2", "C:\\work\\main.go", 2}, {"../README.md", "../README.md", 0}, {"readme.md", "readme.md", 0}} {
		got, ok := basicsParseFileLink(tc.source)
		if !ok || got.path != tc.path || got.line != tc.line {
			t.Fatalf("decode %q=%+v/%v", tc.source, got, ok)
		}
	}
	for _, source := range []string{"//server/a", "\\\\server\\a", "a?x=1", "javascript:alert(1)", "file:///a", "a#L0", "a#L5-L3", "a#L9007199254740992", "bad%Q0", "a%00b", "a#other"} {
		if _, ok := basicsParseFileLink(source); ok {
			t.Errorf("accepted invalid file destination %q", source)
		}
	}
	var events []Action
	view := func(source string) func(*ui.Context) {
		return func(c *ui.Context) {
			basicsInline(c, source, 16, c.Theme().Text, Options{OnAction: func(a Action) { events = append(events, a) }})
		}
	}
	tt := ui.NewTester(view(`[source](src/a%20b.go#L24-L30)`), 400, 80)
	tt.ClickAt(12, 8)
	if len(events) != 1 || events[0].ID != "src/a b.go" || events[0].Value != "src/a b.go" || events[0].Form["line"] != int64(24) {
		t.Fatalf("native file click lost decoded path/line: %+v", events)
	}
	events = nil
	bad := ui.NewTester(view(`[source](javascript:bad)`), 400, 80)
	bad.ClickAt(12, 8)
	if len(events) != 0 {
		t.Fatal("invalid link emitted action")
	}
}
func basicsAt(img *image.RGBA, r ui.Rect, dx, dy float32) color.RGBA {
	return img.RGBAAt(int(r.X+dx), int(r.Y+dy))
}
func TestBasicsSemanticFillsAndCardAncestorPixels(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"blocks","id":"palette","columns":2,"rows":[{"variant":"outline","cells":[{"id":"tint","text":"Tint","tone":"warning"},{"id":"empty","text":"Clear"}]},{"variant":"plain","cells":[{"id":"plain-tone","text":"Plain tint","tone":"warning"},{"id":"plain","text":"Plain"}]}]}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{State: NewState()}), 600, 180)
	tint, clear, plain := basicsRect(t, tt, "Tint"), basicsRect(t, tt, "Clear"), basicsRect(t, tt, "Plain tint")
	if tint.H < 32 || plain.H < 32 {
		t.Fatal("blocks cells lost official minimum height")
	}
	img := tt.Image()
	if basicsAt(img, tint, 8, 8) == basicsAt(img, clear, 8, 8) {
		t.Fatal("outline tone failed to paint its semantic fill")
	}
	if basicsAt(img, plain, 0, plain.H/2) != basicsAt(img, plain, 3, plain.H/2) {
		t.Fatal("plain tone still has an outline")
	}
	renderCallout := func(tone string) *image.RGBA {
		return ui.NewTester(func(c *ui.Context) {
			calloutView(c, Node{Fields: map[string]any{"content": "Notice", "tone": tone}}, Options{})
		}, 300, 100).Image()
	}
	if !bytes.Equal(renderCallout("").Pix, renderCallout("info").Pix) || bytes.Equal(renderCallout("").Pix, renderCallout("error").Pix) {
		t.Fatal("default callout does not match info semantics")
	}
	card := basicsTestSpec(t, `{"items":[{"type":"card","items":[{"type":"row","items":[{"type":"stat","label":"Total","value":"42"},{"type":"stat","label":"Peak","value":"99"}]}]}]}`)
	ct := ui.NewTester(basicsTestView(card, Options{}), 800, 180)
	total, peak := basicsRect(t, ct, "Total"), basicsRect(t, ct, "Peak")
	if !basicsNear(total.X, 17) || !basicsNear(total.Y, 17) || !basicsNear(total.Y, peak.Y) {
		t.Fatalf("nested stat retained its own shell/padding: total=%+v peak=%+v", total, peak)
	}
}
func TestBasicsAvatarOpaqueColorAndWhiteInitial(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		avatarView(c, Node{Fields: map[string]any{"name": "Ada", "color": "#123456"}}, Options{})
	}, 80, 80)
	r := basicsRect(t, tt, "Ada")
	img := tt.Image()
	p := basicsAt(img, r, 7, 16)
	if p.R != 0x12 || p.G != 0x34 || p.B != 0x56 {
		t.Fatalf("avatar literal fill tinted: %v", p)
	}
	white := 0
	for y := int(r.Y + 7); y < int(r.Y+25); y++ {
		for x := int(r.X + 7); x < int(r.X+25); x++ {
			p := img.RGBAAt(x, y)
			if p.R > 235 && p.G > 235 && p.B > 235 {
				white++
			}
		}
	}
	if white < 8 {
		t.Fatal("avatar initial is not white ink")
	}
	if basicsIconSize(Node{Fields: map[string]any{"size": 18.}}) != 20 {
		t.Fatal("icon tie does not preserve official 20px preference")
	}
}
func TestBasicsDefaultGapsDividerSpacerAndTimeline(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"col","items":[{"type":"text","content":"First"},{"type":"text","content":"Second"}]},{"type":"divider","label":"Chapter"},{"type":"spacer"},{"type":"timeline","items":[{"title":"Event","time":"12:00","desc":"Description"}]}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{}), 800, 350)
	a, b := basicsRect(t, tt, "First"), basicsRect(t, tt, "Second")
	if !basicsNear(b.Y-a.Y-a.H, 12) {
		t.Fatalf("default column gap=%g", b.Y-a.Y-a.H)
	}
	h, stamp := basicsRect(t, tt, "Event"), basicsRect(t, tt, "12:00")
	if stamp.X <= h.X || !basicsNear(h.Y+h.H*.8, stamp.Y+stamp.H*.8) && stamp.Y > h.Y+h.H/2 {
		t.Fatalf("timeline timestamp is not on heading row: %+v %+v", h, stamp)
	}
	if text := strings.Join(tt.Texts(), "|"); !strings.Contains(text, "Chapter") {
		t.Fatal(fmt.Sprintf("divider label missing: %s", text))
	}
}
