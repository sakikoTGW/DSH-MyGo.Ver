package app

import (
	"math"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

const (
	pocketBarRadius    = 18
	pocketPanelRadius  = 21
	pocketPlayerRadius = 24
)

func pocketGlassEnabled(c *ui.Context) bool {
	return !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency
}

func (s *shelfController) pocketRadius() float32 {
	p := &s.pocket
	switch p.motion.kind {
	case "morph":
		return p.motion.shape.radius
	case "expand", "fold":
		return pocketBarRadius + (pocketPanelRadius-pocketBarRadius)*p.motion.drawer
	}
	switch {
	case p.mini || p.deck:
		return pocketPlayerRadius
	case s.compact || p.page == "home":
		return pocketBarRadius
	default:
		return pocketPanelRadius
	}
}

// Refraction of MyGo content belongs to the main scene. The separate
// Pocket window can repaint lyrics, progress or a text caret independently.
func (s *shelfController) hasPocketBackdrop() bool {
	p := &s.pocket
	return s.window != nil && s.app.window != nil && p.last.Width > 0 && !p.layout.Detached && p.trayArea.Width == 0 &&
		!p.moving && !p.fluid.landing && p.motion.kind == ""
}

type pocketBackdrop struct{}

func (pocketBackdrop) PaintMaterial(g *ui.Painter, r ui.Rect, radii [4]float32) {
	surface := g.Theme().Surface
	if !g.Accelerated() && r.H > 120 {
		// Avoid full-drawer software blur when the host is scrolling.
		g.FillRadii(r, radii, surface.Alpha(.89))
		return
	}
	glass.Glass{Style: glass.Regular, Tint: surface.Alpha(.18)}.PaintMaterial(g, r, radii)
}

func (s *shelfController) drawPocketBackdrop(c *ui.Context, zoom float32) {
	// The drawer can be clamped at a screen edge, independently of the
	// caption. Use its settled client position instead of a nominal width.
	r := s.pocket.last
	main := s.app.window.ContentBounds()
	radius := s.pocketRadius() / zoom
	pane := ui.Box(c).Absolute().Left(float32(r.X-main.X)/zoom).Top(float32(r.Y-main.Y)/zoom).
		Size(float32(r.Width)/zoom, float32(r.Height)/zoom).Radius(0, radius, radius, radius).PassThrough()
	pane.Shadow(0, 5, 16, 0, ui.Hex("#061120").Alpha(.17)).Material(pocketBackdrop{})
}

// The narrow glass bends the light painted beneath it. The much taller
// drawers keep their own scene cheap even on a software renderer.
type pocketStripGlass struct{ tint ui.Color }

func (m pocketStripGlass) PaintMaterial(g *ui.Painter, r ui.Rect, radii [4]float32) {
	if g.Accelerated() && r.H <= 2*pocketMiniHeight {
		glass.Glass{Style: glass.Clear, Tint: m.tint}.PaintMaterial(g, r, radii)
		return
	}
	g.FillRadii(r, radii, m.tint)
}

func (s *shelfController) pocketFrame(c *ui.Context) ui.Element {
	p := &s.pocket
	separation := float32(0)
	if p.moving || p.fluid.landing {
		separation = unitPocket(pocketSeparation(p.fluid.offset) / 13)
	} else if p.layout.Detached || p.trayArea.Width > 0 {
		separation = 1
	}
	radius := s.pocketRadius()
	radii := []float32{radius * separation, radius, radius, radius}
	pane := func() ui.Element {
		return ui.Box(c).Absolute().Fill().Radius(radii...).PassThrough()
	}
	fill := c.Theme().Surface
	fill.A = 255
	base := pane()
	frame := ui.Column(c).Fill().Radius(radii...).TextColor(c.Theme().Text).ZIndex(1).Clip()
	if !pocketGlassEnabled(c) {
		base.Background(fill).Border(1, c.Theme().Border)
		return frame
	}

	// Use the drawable panel, not the larger HWND reserved during a fold.
	w, h := c.Size()
	if r := frame.Bounds(); r.W > 0 && r.H > 0 {
		w, h = r.W, r.H
	}
	w, h = max(1, w), max(1, h)
	dx, dy := float32(0), float32(0)
	if !c.Preferences().ReduceMotion {
		if x, y, ok := frame.PointerPosition(); ok {
			dx, dy = x/w-.5, y/h-.5
		}
	}
	panel := float32(1)
	switch p.motion.kind {
	case "expand", "fold":
		panel = p.motion.drawer
	case "morph":
		panel = unitPocket((p.motion.shape.height - pocketMiniHeight) / pocketMiniHeight)
	default:
		if p.page == "home" || s.compact || p.mini {
			panel = 0
		}
	}
	player := p.playerGlassWeight()
	tint := c.Theme().Accent.Mix(ui.Hex("#81bced"), .62)
	if p.page == "music" {
		if p.album.tint.A != 0 {
			tint = p.album.tint
		}
		if b := p.browser; b != nil && (b.page == musicAccounts || b.page == musicCloudLists) {
			tint = ui.Hex("#c26877")
		}
	}
	white, ice, shade := ui.Hex("#ffffff"), ui.Hex("#abdbff"), ui.Hex("#091b32")
	backed := s.hasPocketBackdrop()
	opacity, light := float32(.49), float32(.47)
	if c.Theme().Dark {
		opacity, light = .61, .19
	}
	if backed {
		opacity = .14
	}
	middle := float32(.84)
	if backed {
		middle = .54
	}
	opacity += (middle - opacity) * panel
	top, bottom := opacity-.20*panel, opacity-.18*panel
	start, end := float32(.24), float32(.74)
	if panel > 0 && !p.mini && !p.deck && p.motion.kind != "morph" {
		// Only the host scene can blur its own content. The drawer can float
		// over unblurred text, including while moving away from that scene.
		// Keep at most 4/255 of that contrast under the reading area. Bring
		// the backing in before drawPocketDrawer reveals text at .28.
		opacity += (251.0/255 - opacity) * unitPocket(panel/.28)
		start = min(8/h, .24)
		end = 1 - start
	}
	surface := fill.Mix(ice, .073)
	base.LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{At: 0, Color: surface.Alpha(top)},
		{At: start, Color: surface.Alpha(opacity)},
		{At: end, Color: surface.Alpha(opacity)},
		{At: 1, Color: surface.Alpha(bottom)},
	}})
	if p.deck && p.album.wash != nil {
		amount := float32(.34)
		if !c.Theme().Dark {
			amount = .22
		}
		ui.Image(c, p.album.wash).Absolute().Fill().Fit(ui.Cover).Radius(radii...).Opacity(amount * panel).PassThrough()
	}
	// Reflected colour comes from the current palette or jacket. The
	// second reflection travels in the opposite direction to the key light.
	glow := func(x, y, r float32, colour ui.Color) {
		pane().RadialGradient(ui.RadialGradient{
			Center: ui.Point{X: x, Y: y}, Radius: r,
			Stops: []ui.GradientStop{{At: 0, Color: colour}, {At: 1, Color: colour.Alpha(0)}},
		})
	}
	chroma := .26 + .22*player
	if p.deck {
		chroma += .16 * panel
	}
	glow(.03+.13*panel, .95-.89*panel, min(w*.53, 112+155*panel), tint.Alpha(chroma))
	glow(.92-.12*dx, 1.4-.39*panel, min(w*.62, 140+92*panel), ice.Alpha(.30-.13*panel))
	glow(.39+.54*dx, (-.41+.42*dy)*(1-.80*panel), min(w*.71, 142+85*panel), white.Alpha(light))
	// A grazing reflection shifts along the far edge. Its narrow core
	// and faint warm fringe keep the two corners from reading as a bevel.
	glow(.85-.32*dx, 1.08+.10*dy, min(w*.36, 60+46*panel), ui.Hex("#ffedd6").Alpha(.18))
	if !backed && panel < 1 {
		pane().Material(pocketStripGlass{tint: fill.Alpha(.16)}).Opacity(.25 * (1 - panel))
	}
	if (p.mini || p.deck || p.dailyOnAir()) && p.motion.kind == "" && p.lyricEditor == pocketLyricsOff &&
		p.playing && !c.Preferences().ReduceMotion && len(p.rhythm.sections) != 0 {
		// Keep the progress hit area, drag margin and glass outline fixed.
		pane().Draw(func(g *ui.Painter, r ui.Rect) {
			beat := p.playbackBeat(g.Now())
			if beat.power == 0 {
				return
			}
			if g.Accelerated() {
				g.AnimationFrameRate(24)
			}
			paintPocketWave(g, r, beat, tint, p.mini)
		})
	}
	// A specular rim belongs above the album wash and below hit targets.
	// Leave the centre clear; a uniform inner glow looks like an outline.
	pane().InsetShadow(-1, -1, 7, 0, shade.Alpha(.21)).
		InsetShadow(1, 1, 3, 0, white.Alpha(.34)).
		InsetShadow(-1, -1, 2, 0, white.Alpha(.22)).
		Border(1, ui.Transparent).BorderConicGradient(pocketGlassEdge(w, h, dx, dy))
	return frame
}

// Aim the bright reflections at opposite arcs, even as the same pane
// stretches from a narrow strip into a portrait drawer.
func pocketGlassEdge(w, h, dx, dy float32) ui.ConicGradient {
	white, cool := ui.Hex("#ffffff"), ui.Hex("#b8dcff")
	arc := float32(math.Atan2(float64(h), float64(w)) / (2 * math.Pi))
	peak := .25 + arc
	return ui.ConicGradient{
		Center: ui.Point{X: .5 + .32*dx, Y: .5 + .30*dy},
		Stops: []ui.GradientStop{
			{At: 0, Color: white.Alpha(.45)}, {At: .25 - arc, Color: cool.Alpha(.09)},
			{At: .25, Color: white.Alpha(.21)}, {At: peak, Color: white.Alpha(.97)},
			{At: .5, Color: cool.Alpha(.32)}, {At: .75 - arc, Color: cool.Alpha(.09)},
			{At: .75, Color: white.Alpha(.38)}, {At: .5 + peak, Color: white},
			{At: 1, Color: white.Alpha(.45)},
		},
	}
}

func pocketGlassLens(c *ui.Context, b ui.Element, play bool) {
	white := ui.Hex("#ffffff")
	tint, shadow := c.Theme().Accent.Alpha(.09), float32(.13)
	if play {
		tint, shadow = white.Alpha(.16), .22
	}
	b.Material(glass.Glass{Style: glass.Clear, Interactive: play && !c.Preferences().ReduceMotion, Tint: tint}).
		Shadow(0, 2, 5, 0, ui.Hex("#102335").Alpha(shadow)).
		InsetShadow(0, 2, 5, 0, white.Alpha(.25)).
		InsetShadow(0, -1, 2, 0, white.Alpha(.25)).
		Border(1, ui.Transparent).BorderConicGradient(pocketGlassEdge(1, 1, 0, 0))
}

func pocketRule(c *ui.Context) ui.Color {
	if !pocketGlassEnabled(c) {
		return c.Theme().Border
	}
	return c.Theme().Text.Alpha(.095)
}

// Keep the native text editor and its focus, validation and IME handling.
func pocketField(c *ui.Context, e ui.Element) ui.Element {
	if !pocketGlassEnabled(c) {
		return e
	}
	t := c.Theme()
	if t.Dark {
		e.Background(ui.Hex("#090f1a").Alpha(.26))
	} else {
		e.Background(ui.Hex("#ffffff").Alpha(.42))
	}
	return e.BorderColor(t.Text.Alpha(.12)).InsetShadow(0, 1, 2, 0, ui.Hex("#081831").Alpha(.07))
}

func pocketInput(c *ui.Context, value *string) ui.Element {
	return pocketField(c, ui.TextInput(c, value)).Radius(12)
}

// Repeated controls pick up a soft reflection without allocating one
// backdrop pass per row. Drag feedback can still replace their fill.
func pocketSelection(c *ui.Context, row ui.Element) {
	if !pocketGlassEnabled(c) {
		row.Background(shelfTint(c))
		return
	}
	t := c.Theme()
	row.Gradient(t.Accent.Alpha(.17), t.Accent.Alpha(.075), 115).
		InsetShadow(0, 1, 1, 0, ui.Hex("#ffffff").Alpha(.14))
}

func pocketButton(c *ui.Context, label string, primary bool) ui.Element {
	b := shelfButton(c, label, primary)
	if !pocketGlassEnabled(c) {
		return b
	}
	b.Radius(12)
	ink := c.Theme().Text
	white := ui.Hex("#ffffff")
	shade := ui.Hex("#081831")
	if primary {
		return b.Gradient(ink.Mix(c.Theme().Accent, .12), ink, 145).
			InsetShadow(0, 1, 2, 0, white.Alpha(.20)).
			Shadow(0, 2, 4, 0, shade.Alpha(.11))
	}
	if b.Pressed() {
		return b.InsetShadow(0, 1, 3, 0, shade.Alpha(.13))
	}
	power := float32(.43)
	if c.Theme().Dark {
		power = .105
	}
	if b.Hovered() {
		power *= 1.75
	}
	return b.Gradient(white.Alpha(power), white.Alpha(.44*power), 163).
		InsetShadow(0, 1, 1, 0, white.Alpha(.22)).
		Shadow(0, 1, 3, 0, shade.Alpha(.12))
}
