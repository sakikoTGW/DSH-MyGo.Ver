package genui

import "github.com/egoist/mygo/ui"

// Native color roles and treatments port theme.ts directly. With no explicit
// variant, live MyGo theme roles take the place of the official host CSS tokens.
type advancedDiagramPalette struct {
	Paper, Paper2, Ink, Muted, Soft, Rule, Accent, AccentTint, Link ui.Color
}
type advancedDiagramTreatment struct {
	Fill, Stroke ui.Color
	Dashed       bool
}

func advancedDiagramColors(n Node, host *ui.Theme) advancedDiagramPalette {
	p := advancedDiagramPalette{Paper: host.Surface, Paper2: host.SurfaceHover, Ink: host.Text, Muted: host.TextMuted, Soft: host.TextMuted, Rule: host.Border, Accent: host.Accent, AccentTint: host.Accent.Alpha(.10), Link: host.Accent}
	if n.String("variant") != "" {
		p = advancedDiagramPalette{Paper: ui.Hex("#f5f5f5"), Paper2: ui.Hex("#ececec"), Ink: ui.Hex("#2d3142"), Muted: ui.Hex("#4f5d75"), Soft: ui.Hex("#7a8399"), Rule: ui.RGBA(45, 49, 66, .12), Accent: ui.Hex("#eb6c36"), AccentTint: ui.RGBA(235, 108, 54, .08), Link: ui.Hex("#2e5aa8")}
		if n.String("variant") == "dark" {
			p = advancedDiagramPalette{Paper: ui.Hex("#2d3142"), Paper2: ui.Hex("#393e53"), Ink: ui.Hex("#f5f5f5"), Muted: ui.Hex("#bfc0c0"), Soft: ui.Hex("#8e98ac"), Rule: ui.RGBA(245, 245, 245, .12), Accent: ui.Hex("#f08a59"), AccentTint: ui.RGBA(240, 138, 89, .10), Link: ui.Hex("#6a95d8")}
		}
	}
	theme := advancedObject(n, "theme")
	for _, item := range []struct {
		Key   string
		Color *ui.Color
	}{{"paper", &p.Paper}, {"paper-2", &p.Paper2}, {"ink", &p.Ink}, {"muted", &p.Muted}, {"soft", &p.Soft}, {"rule", &p.Rule}, {"accent", &p.Accent}, {"accent-tint", &p.AccentTint}, {"link", &p.Link}} {
		*item.Color = advancedColor(theme.String(item.Key), *item.Color)
	}
	return p
}
func advancedDiagramNodeTreatment(kind string, p advancedDiagramPalette) advancedDiagramTreatment {
	switch kind {
	case "focal":
		return advancedDiagramTreatment{Fill: p.AccentTint, Stroke: p.Accent}
	case "store":
		return advancedDiagramTreatment{Fill: p.Ink.Alpha(.05), Stroke: p.Muted}
	case "external":
		return advancedDiagramTreatment{Fill: p.Ink.Alpha(.03), Stroke: p.Ink.Alpha(.30)}
	case "input":
		return advancedDiagramTreatment{Fill: p.Muted.Alpha(.10), Stroke: p.Soft}
	case "optional":
		return advancedDiagramTreatment{Fill: p.Ink.Alpha(.02), Stroke: p.Ink.Alpha(.20), Dashed: true}
	case "security":
		return advancedDiagramTreatment{Fill: p.Accent.Alpha(.05), Stroke: p.Accent.Alpha(.50), Dashed: true}
	default:
		return advancedDiagramTreatment{Fill: p.Paper, Stroke: p.Ink}
	}
}

type advancedDiagramLegendItem struct{ Label, Kind string }

func advancedDiagramLegend(g advancedGraph) (items []advancedDiagramLegendItem, cols int, height float32) {
	for _, item := range []advancedDiagramLegendItem{{"焦点", "focal"}, {"后端", "backend"}, {"存储", "store"}, {"外部", "external"}, {"可选", "optional"}, {"安全", "security"}} {
		for _, node := range g.Nodes {
			kind := node.Type
			if kind == "" {
				kind = "backend"
			}
			if kind == item.Kind {
				items = append(items, item)
				break
			}
		}
	}
	cols = max(1, int((g.Width-40)/150))
	rows := max(1, (len(items)+cols-1)/cols)
	return items, cols, float32(24 + rows*22 + 12)
}
func advancedDiagramDrawLegend(p *ui.Painter, g advancedGraph, items []advancedDiagramLegendItem, cols int, colors advancedDiagramPalette) {
	y := g.Height + 8
	p.Line(40, y, max(120, g.Width-40), y, .8, colors.Ink.Alpha(.10))
	p.Text(40, y+6, "图例", 8, colors.Soft)
	for i, item := range items {
		treatment := advancedDiagramNodeTreatment(item.Kind, colors)
		x, yy := 40+float32(i%cols)*150, y+32+float32(i/cols)*22
		r := ui.Rect{X: x, Y: yy, W: 14, H: 10}
		p.Fill(r, treatment.Fill, 2)
		if treatment.Dashed {
			p.StrokeDashed(r, treatment.Stroke, 2, 1)
		} else {
			p.Stroke(r, treatment.Stroke, 2, 1)
		}
		p.Text(x+20, yy, item.Label, 8.5, colors.Soft)
	}
}
