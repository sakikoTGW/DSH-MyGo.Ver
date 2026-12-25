package genui

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"strings"
)

func basicsBlocks(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	box := basicsLayout(ui.Column(c).FillWidth().Gap(8*s), node, opts)
	rows := node.Objects("rows")
	columns := 0
	if n, ok := node.Number("columns"); ok {
		columns = int(basicsClamp(n, 1, 64))
	}
	hasLabels := false
	labelWidth := float32(0)
	for _, row := range rows {
		if row.Any("label") != nil {
			hasLabels = true
			w, _ := ui.ShapeText(row.String("label"), ui.Font{Size: 12.5 * s}, 0).Size()
			labelWidth = max(labelWidth, w)
		}
	}
	width := box.LayoutBounds().W
	if width <= 0 {
		width = basicsSurfaceWidth(c, opts)
	}
	labelWidth = min(labelWidth, width*.5)
	stateKey := node.String("id")
	if stateKey == "" {
		stateKey = "blocks:" + node.String("title") + ":" + node.String("caption")
	}
	selected := opts.State.value(stateKey, node.Any("selected"))
	box.Children(func() {
		if title := node.String("title"); title != "" {
			basicsInline(c, title, 13.5*s, c.Theme().Text, opts).FontWeight(650).LetterSpacing(-.135 * s)
		}
		ui.Column(c).FillWidth().Gap(4 * s).Children(func() {
			for rowIndex, row := range rows {
				cells := basicsArray(row.Any("cells"))
				if len(cells) == 0 {
					for _, cell := range row.Items {
						cells = append(cells, cell)
					}
				}
				count := len(cells)
				if columns > 0 {
					count = columns
				}
				if count == 0 {
					continue
				}
				ui.Row(c).FillWidth().Gap(8 * s).AlignItems(ui.Center).Children(func() {
					if hasLabels {
						basicsInline(c, row.String("label"), 12.5*s, c.Theme().TextMuted, opts).FontFeatures("tnum").Width(labelWidth).Shrink(0)
					}
					ui.Grid(c).Columns(count).Width(0).Grow(1).Gap(4 * s).Children(func() {
						for colIndex := 0; colIndex < count; colIndex++ {
							var raw any
							if colIndex < len(cells) {
								raw = cells[colIndex]
							}
							if raw == nil {
								ui.Box(c).FillWidth().Height(32 * s)
								continue
							}
							cell, object := basicsNode(raw)
							text, _ := raw.(string)
							if object {
								text = cell.String("text")
								if text == "" {
									text = cell.String("label")
								}
							}
							sub := cell.String("sub")
							color := basicsThemeColor(c, row.String("color"), c.Theme().Accent)
							if tone := cell.String("tone"); tone != "" {
								color = basicsTone(c, tone)
							}
							color = basicsThemeColor(c, cell.String("color"), color)
							variant := row.String("variant")
							emphasized := cell.String("tone") != "" || cell.String("color") != ""
							fillAlpha, tintAlpha, borderAlpha := float32(.14), float32(.12), float32(.3)
							if c.Theme().Dark {
								fillAlpha, tintAlpha, borderAlpha = .28, .28, .5
							}
							fill, border, ink := c.Theme().Accent.Alpha(fillAlpha), ui.Transparent, c.Theme().Text
							switch variant {
							case "outline":
								fill, border = ui.Transparent, c.Theme().Border
							case "plain":
								fill, border = ui.Transparent, ui.Transparent
							}
							if cell.String("tone") != "" {
								fill, border = color.Alpha(tintAlpha), color.Alpha(borderAlpha)
								if variant == "plain" {
									border = ui.Transparent
								}
							}
							literal := cell.String("color")
							if literal == "" && !emphasized && variant != "outline" && variant != "plain" {
								literal = row.String("color")
							}
							if literal != "" {
								fill = basicsThemeColor(c, literal, fill)
								ink = basicsReadableInk(fill, c.Theme().Text)
							}
							id := cell.String("id")
							if id == "" {
								id = fmt.Sprintf("%d:%d", rowIndex, colIndex)
							}
							isSelected := fmt.Sprint(selected) == id || (selected == nil && cell.Bool("selected"))
							borderWidth := float32(1)
							if border.A == 0 {
								borderWidth = 0
							}
							if isSelected {
								if literal == "" {
									fill = color.Alpha(.28)
									border = color
								} else {
									border = c.Theme().Accent
								}
								borderWidth = 2
							}
							ui.Column(c).FillWidth().Gap(4 * s).AlignItems(ui.Center).Children(func() {
								tile := ui.Box(c).FillWidth().MinHeight(32*s).Padding(6*s, 4*s).Radius(6*s).Background(fill).Border(borderWidth*s, border).Center()
								fontSize := float32(12.5)
								if variant == "plain" {
									fontSize = 19
									tile = tile.Padding(2*s, 0)
									if emphasized {
										tile = tile.Radius(10 * s)
									}
								}
								action := cell.String("action")
								if action == "" {
									action = node.String("action")
								}
								actionable := action != "" || node.String("id") != "" || cell.String("id") != ""
								disabled := opts.Disabled || opts.State == nil || cell.Bool("disabled") || !conditionMatches(cell.Any("enableWhen"), opts.State)
								if actionable {
									tile = tile.Focusable().Role(ui.RoleButton).Label(strings.TrimSpace(text + " " + sub)).Disabled(disabled)
								}
								tile.Children(func() {
									basicsInline(c, text, fontSize*s, ink, opts).FontWeight(650).LineHeight(1.2).TextAlign(ui.Center).IgnoreInput(true)
								})
								if actionable && !disabled && tile.Clicked() {
									opts.State.set(stateKey, id)
									c.Invalidate()
									if opts.OnAction != nil {
										value := cell.Any("value")
										if value == nil {
											value = id
										}
										if action != "" {
											opts.OnAction(Action{Kind: "action", ID: action, Value: value})
										} else {
											opts.OnAction(Action{Kind: "change", ID: node.String("id"), Value: value})
										}
									}
								}
								if sub != "" {
									basicsInline(c, sub, 12*s, c.Theme().TextMuted, opts).LineHeight(1.3).TextAlign(ui.Center)
								}
							})
						}
					})
				})
			}
		})
		if caption := strings.TrimSpace(node.String("caption")); caption != "" {
			basicsInline(c, caption, 12.5*s, c.Theme().TextMuted, opts).LineHeight(1.55)
		}
	})
	return box
}
