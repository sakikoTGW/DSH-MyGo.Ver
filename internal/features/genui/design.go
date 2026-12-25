package genui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// designTheme is scoped to a GenUI surface; it never changes the desktop theme.
// Content stays legible on a quiet, thick material. Thin glass belongs to the
// floating controls and popovers above it, not behind paragraphs or chart ink.
func designTheme(host *ui.Theme) *ui.Theme {
	t := *ui.LightTheme()
	if host != nil {
		t.Font = host.Font
	}
	t.Background = ui.Hex("#f8fafc")
	t.Surface = ui.RGBA(255, 255, 255, .90)
	t.SurfaceHover = ui.Hex("#eff5fe")
	t.SurfacePressed = ui.Hex("#e0ecfc")
	t.Border = ui.Hex("#d1ddeb")
	t.Text = ui.Hex("#253044")
	t.TextMuted = ui.Hex("#58677d")
	t.Accent = ui.Hex("#2563d9")
	t.AccentHover = ui.Hex("#2866d9")
	t.AccentPressed = ui.Hex("#1e52bd")
	t.AccentText = ui.Hex("#ffffff")
	t.InactiveAccent = t.Accent
	t.Success = ui.Hex("#247858")
	t.Warning = ui.Hex("#886313")
	t.Danger = ui.Hex("#b1434c")
	t.Selection = t.Accent.Alpha(.18)
	t.Focus = t.Accent
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	t.Radius = 10
	t.Spacing = 4
	t.FontSize = 14
	t.Scrollbar = ui.RGBA(69, 85, 111, .35)
	t.ScrollbarWidth = 5
	return &t
}

// designColor and designAmount keep feedback short and interruptible. Reduced
// motion shows the new state immediately; there is no idle animation channel.
func designColor(c *ui.Context, e ui.Element, key string, target ui.Color) ui.Color {
	if c.Preferences().ReduceMotion || e.IsDisabled() {
		return target
	}
	return e.AnimateColor(key, target, ui.Animation{Duration: 130 * time.Millisecond, Ease: ui.EaseOut, Oklab: true, NonMotion: true})
}

func designAmount(c *ui.Context, e ui.Element, key string, target float32) float32 {
	if c.Preferences().ReduceMotion || e.IsDisabled() {
		return e.Jump(key, target)
	}
	return e.AnimateTo(key, target, ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true})
}

func designInteraction(c *ui.Context, e ui.Element) (hover, press float32) {
	if e.Hovered() {
		hover = 1
	}
	if e.Pressed() {
		press = 1
	}
	return designAmount(c, e, "genui:material-hover", hover), designAmount(c, e, "genui:material-press", press)
}

// designSheen paints inside the existing box, below its content. The light is
// fixed at the top edge; it never sweeps across labels or changes their color.
func designSheen(p *ui.Painter, r ui.Rect, radius, light float32, edge ui.Color) {
	prefs := p.Preferences()
	if prefs.HighContrast {
		p.Stroke(r, p.Theme().TextMuted, radius, 1.5)
		return
	}
	p.Stroke(r, edge, radius, .75)
	if prefs.ReduceTransparency || light <= 0 {
		return
	}
	white := ui.Hex("#ffffff")
	p.FillGradient(r, ui.LinearGradient{From: white.Alpha(light), To: ui.Transparent, Angle: 180, End: .6}, radius)
	p.Clip(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: min(12, r.H/2)}, 0, func() {
		p.Stroke(r, white.Alpha(min(.85, .25+light)), radius, 1)
	})
}

// designSurface decorates an existing content surface without replacing its
// authored fill or putting blur behind its text. The caller owns Background.
func designSurface(c *ui.Context, e ui.Element, scale float32) ui.Element {
	if scale <= 0 {
		scale = 1
	}
	e.Radius(14*scale).Border(0, ui.Transparent).NoShadow()
	if !c.Preferences().HighContrast {
		e.Shadow(0, scale, 3*scale, 0, ui.RGBA(34, 61, 102, .075)).
			Shadow(0, 6*scale, 20*scale, 0, ui.RGBA(34, 61, 102, .085))
	}
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		designSheen(p, r, 14*scale, .12, p.Theme().Border.Alpha(.45))
	})
}

// designFloating is the thinner material for transient controls above content.
// Its contact shadow and wider ambient shadow distinguish it from the page.
func designFloating(c *ui.Context, e ui.Element) ui.Element {
	prefs := c.Preferences()
	fill, blur := ui.RGBA(255, 255, 255, .88), float32(20)
	if prefs.ReduceTransparency || prefs.HighContrast {
		fill, blur = ui.Hex("#ffffff"), 0
	}
	e.Background(fill).BackdropBlur(blur).Radius(14).Border(0, ui.Transparent).NoShadow()
	if !prefs.HighContrast {
		e.Shadow(0, 2, 6, 0, ui.RGBA(34, 61, 102, .09)).
			Shadow(0, 10, 30, 0, ui.RGBA(34, 61, 102, .14))
	}
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		designSheen(p, r, 14, .22, p.Theme().Border.Alpha(.55))
	})
}

// designField retains the native input's error/focus border, caret and text
// painting. Only the interior receives a slight hover tint and a top light.
func designField(c *ui.Context, e ui.Element) ui.Element {
	t := c.Theme()
	border := t.Border
	if c.Preferences().HighContrast {
		border = border.Mix(t.Text, .45)
	}
	if e.Hovered() {
		border = border.Mix(t.Accent, .45)
	}
	if e.FocusWithin() && !e.IsDisabled() {
		border = t.Accent
	}
	hover := float32(0)
	if e.Hovered() {
		hover = 1
	}
	hover = designAmount(c, e, "genui:field-hover", hover)
	fill := t.Surface
	if c.Preferences().ReduceTransparency || c.Preferences().HighContrast {
		fill = fill.Over(t.Background)
	}
	e.Radius(10).Background(fill).FocusRingColor(t.Accent).
		Border(1, designColor(c, e, "genui:field-edge", border))
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		if e.IsDisabled() {
			return
		}
		// Stay inside the native one-DIP border, including its error state.
		inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}
		p.Fill(inner, t.Accent.Alpha(.035*hover), 9)
		if !p.Preferences().HighContrast && !p.Preferences().ReduceTransparency {
			p.Clip(ui.Rect{X: inner.X, Y: inner.Y, W: inner.W, H: min(10, inner.H/2)}, 0, func() {
				p.Stroke(inner, ui.RGBA(255, 255, 255, .8), 9, 1)
			})
		}
	})
}

// designFeedback acknowledges state through light, not a scale transform: the
// control, its labels and its pointer target all keep exactly the same bounds.
// Draw deliberately leaves DrawOver free for image controls' existing tools.
func designFeedback(c *ui.Context, e ui.Element) ui.Element {
	t := c.Theme()
	hover, press := designInteraction(c, e)
	return e.FocusRingColor(t.Accent).Draw(func(p *ui.Painter, r ui.Rect) {
		// Some callers disable the element after this helper returns. Check
		// the completed tree while painting so no stale hover/press is shown.
		if e.IsDisabled() {
			return
		}
		amount := max(hover*.28, press)
		if amount <= 0 {
			return
		}
		radius := min(t.Radius, r.H/2)
		p.Fill(r, t.Accent.Alpha(.055*press), radius)
		edge := t.Accent.Alpha(.20 * amount)
		if p.Preferences().HighContrast {
			edge = t.Accent
		}
		p.Stroke(r, edge, radius, 1)
	})
}

// designButtonFace owns only the surface painting. Button still owns keyboard,
// pointer, focus, accessibility, its children and all click dispatch.
func designButtonFace(c *ui.Context, button ui.Element, tone string) ui.Element {
	t, prefs := c.Theme(), c.Preferences()
	base, hoverFill, pressFill, ink := t.Surface, t.SurfaceHover, t.SurfacePressed, t.Text
	switch tone {
	case "primary":
		base, hoverFill, pressFill, ink = t.Accent, t.AccentHover, t.AccentPressed, t.AccentText
	case "danger":
		base, hoverFill, pressFill, ink = t.Danger.Alpha(.09), t.Danger.Alpha(.14), t.Danger.Alpha(.20), t.Danger
	case "success":
		base, hoverFill, pressFill, ink = t.Success.Alpha(.09), t.Success.Alpha(.14), t.Success.Alpha(.20), t.Success
	case "ghost":
		base = ui.Transparent
	}
	if prefs.ReduceTransparency || prefs.HighContrast {
		solid := t.Surface.Over(t.Background)
		if tone != "ghost" {
			base = base.Over(solid)
		}
		hoverFill, pressFill = hoverFill.Over(solid), pressFill.Over(solid)
	}
	target := base
	if button.Hovered() {
		target = hoverFill
	}
	if button.Pressed() {
		target = pressFill
	}
	face := designColor(c, button, "genui:face", target)
	hover, press := designInteraction(c, button)
	button.Background(face).TextColor(ink).FocusRingColor(t.Accent)
	if prefs.HighContrast {
		return button.Border(1, t.TextMuted)
	}
	if tone == "ghost" {
		return button
	}
	light := float32(.20)
	if tone == "primary" {
		light = .045
	}
	if prefs.ReduceTransparency {
		light = 0
	}
	// Native fills, gradients and shadows use the final element radius. A
	// caller may turn this button into a circle after the shared look returns.
	return button.LinearGradient(ui.LinearGradient{
		From: face.Mix(ui.Hex("#ffffff"), light*(1-press*.75)), To: face, Angle: 180, End: .65,
	}).Shadow(0, 1, 3, 0, ui.RGBA(34, 61, 102, .11)).
		Shadow(0, 3+hover*(1-press), 9+hover*3, 0, ui.RGBA(34, 61, 102, .08+hover*.04)).
		InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, light*2)).
		InsetShadow(0, -1, 0, 0, t.Border.Alpha(.24))
}
