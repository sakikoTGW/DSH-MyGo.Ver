package genui

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"strings"
)

func basicsList(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	box := basicsLayout(ui.Column(c).FillWidth().Gap(12*s), node, opts)
	items := basicsArray(node.Any("items"))
	if len(items) == 0 {
		for _, item := range node.Items {
			items = append(items, item)
		}
	}
	filter := ""
	if key := node.String("filter"); key != "" {
		if v := opts.State.value(key, ""); v != nil {
			filter = strings.ToLower(fmt.Sprint(v))
		}
	}
	shown := 0
	box.Children(func() {
		for _, raw := range items {
			item, object := basicsNode(raw)
			text, _ := raw.(string)
			search := text
			if object {
				search = basicsRecordText(item)
			}
			if filter != "" && !strings.Contains(strings.ToLower(search), filter) {
				continue
			}
			shown++
			ui.Row(c).FillWidth().Padding(4*s, 0).Gap(10 * s).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(4*s, 4*s).Margin(8*s, 0, 0).Radius(2 * s).Background(c.Theme().Accent)
				ui.Column(c).Grow(1).Gap(2 * s).Children(func() {
					if object && item.Type != "" {
						if supported[item.Type] {
							nodeView(c, item, opts)
						}
						return
					}
					if object {
						text = item.String("title")
					}
					basicsInline(c, text, 14*s, c.Theme().Text, opts).FontWeight(650).LineHeight(1.5).FillWidth()
					if desc := item.String("desc"); desc != "" {
						basicsInline(c, desc, 13*s, c.Theme().TextMuted, opts).LineHeight(1.55).FillWidth()
					}
				})
			})
		}
		if filter != "" {
			ui.Text(c, fmt.Sprintf("%d / %d", shown, len(items))).FontSize(13 * s).TextColor(c.Theme().TextMuted).Role(ui.RoleStatus)
		}
	})
	return box
}
func basicsRecordText(n Node) string {
	var parts []string
	for _, key := range []string{"title", "desc", "content", "label", "value", "subtitle", "name"} {
		if text := n.String(key); text != "" {
			parts = append(parts, text)
		}
	}
	for _, child := range n.Items {
		parts = append(parts, basicsRecordText(child))
	}
	return strings.Join(parts, " ")
}
func basicsSteps(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	steps := basicsArray(node.Any("steps"))
	current := float64(len(steps))
	if n, ok := node.Number("current"); ok {
		current = n
	}
	box := basicsLayout(ui.Column(c).FillWidth().Gap(12*s), node, opts)
	box.Children(func() {
		for index, raw := range steps {
			step, object := basicsNode(raw)
			title, _ := raw.(string)
			if object {
				title = step.String("title")
			}
			done, active := float64(index) < current, float64(index) == current
			markerColor, fill, border := c.Theme().TextMuted, c.Theme().Surface, c.Theme().Text.Alpha(.12)
			if done {
				markerColor = c.Theme().Success
				fill = markerColor.Alpha(.18)
				border = markerColor.Alpha(.55)
			} else if active {
				markerColor = c.Theme().Accent
				fill = markerColor.Alpha(.14)
				border = markerColor
			}
			row := ui.Row(c).FillWidth().Gap(12 * s).AlignItems(ui.Start)
			if index < len(steps)-1 {
				rail := c.Theme().Border
				if done {
					rail = c.Theme().Success.Alpha(.45)
				}
				row.Draw(func(p *ui.Painter, r ui.Rect) { p.Line(r.X+12*s, r.Y+27*s, r.X+12*s, r.Y+r.H+12*s, s, rail) })
			}
			row.Children(func() {
				ui.Box(c).Size(24*s, 24*s).Shrink(0).Radius(12*s).Background(fill).Border(s, border).Center().Children(func() {
					if done {
						basicsGlyph(c, "Check", 13*s, markerColor)
					} else {
						ui.Text(c, fmt.Sprint(index+1)).FontSize(13 * s).FontWeight(700).TextColor(markerColor)
					}
				})
				ui.Column(c).Grow(1).Gap(2*s).Padding(2*s, 0, 0).Children(func() {
					titleColor, weight := c.Theme().TextMuted, 500
					if done {
						titleColor, weight = c.Theme().Text, 600
					} else if active {
						titleColor, weight = c.Theme().Accent, 600
					}
					basicsInline(c, title, 14*s, titleColor, opts).FontWeight(weight).LineHeight(1.45).FillWidth()
					if desc := step.String("desc"); desc != "" {
						basicsInline(c, desc, 13*s, c.Theme().TextMuted, opts).LineHeight(1.55).FillWidth()
					}
				})
			})
		}
	})
	return box
}
func basicsTimeline(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	items := node.Objects("items")
	box := basicsLayout(ui.Column(c).FillWidth(), node, opts)
	box.Children(func() {
		for index, item := range items {
			last := index == len(items)-1
			color := c.Theme().Accent
			if tone := item.String("tone"); tone != "" {
				color = basicsTone(c, tone)
			}
			ui.Row(c).FillWidth().Gap(12 * s).AlignItems(ui.Stretch).Children(func() {
				ui.Box(c).Width(10 * s).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
					x, y := r.X+r.W/2, r.Y+9.5*s
					if !last {
						p.Line(x, y+8.5*s, x, r.Y+r.H, s, c.Theme().Border)
					}
					p.FillPath(new(ui.Path).Circle(x, y, 7.5*s), color.Alpha(.16))
					p.FillPath(new(ui.Path).Circle(x, y, 4.5*s), color)
				})
				col := ui.Column(c).Grow(1).Gap(3 * s)
				if !last {
					col = col.Padding(0, 0, 18*s)
				}
				col.Children(func() {
					ui.Row(c).FillWidth().Gap(12 * s).AlignItems(ui.Baseline).Children(func() {
						basicsInlineLabel(c, item.String("title"), 14*s, c.Theme().Text, opts).FontWeight(600).LineHeight(1.45).Shrink(1)
						if stamp := item.String("time"); stamp != "" {
							basicsInline(c, stamp, 12*s, c.Theme().TextMuted, opts).FontFeatures("tnum").NoWrap().Shrink(0)
						}
					})
					if desc := item.String("desc"); desc != "" {
						basicsInline(c, desc, 13*s, c.Theme().TextMuted, opts).LineHeight(1.55).FillWidth()
					}
				})
			})
		}
	})
	return box
}
