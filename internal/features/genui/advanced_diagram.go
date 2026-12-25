package genui

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type advancedGraphNode struct {
	ID, Label, Sub, Description, Type, Tag, Shape string
	Box                                           ui.Rect
	Text                                          advancedDiagramText
}
type advancedGraphEdge struct {
	From, To, Label, Kind, Route string
	Path                         string
	LabelBox                     *ui.Rect
	NativePath                   *ui.Path
	ArrowEnd, ArrowPrevious      ui.Point
}
type advancedGraph struct {
	Kind, Direction, Title string
	Nodes                  []advancedGraphNode
	Edges                  []advancedGraphEdge
	Zones                  []Node
	Width, Height          float32
	Error                  string
}
type advancedGraphState struct {
	Source     string
	Positions  map[string]ui.Point
	Selected   string
	ShowLegend bool
	ShowHelp   bool
}

func advancedDiagram(c *ui.Context, n Node, o Options) ui.Element {
	g := advancedDiagramLayout(n)
	colors := advancedDiagramColors(n, c.Theme())
	theme := *c.Theme()
	theme.Background, theme.Surface, theme.Text, theme.TextMuted, theme.Border, theme.Accent = colors.Paper, colors.Paper, colors.Ink, colors.Muted, colors.Rule, colors.Accent
	element := ui.Themed(c, &theme).FillWidth()
	element.Children(func() { advancedGraphView(c, n, g, o, colors) })
	return element
}
func advancedDiagramLayout(n Node) advancedGraph {
	return advancedDiagramMovedLayout(n, nil)
}
func advancedDiagramMovedLayout(n Node, positions map[string]ui.Point) advancedGraph {
	g := advancedGraph{Kind: n.String("kind"), Title: n.String("title"), Zones: n.Objects("zones")}
	g.Zones = g.Zones[:min(3, len(g.Zones))]
	layout, err := advancedResolveDiagram(n, positions)
	if err != nil {
		g.Error = "官方图解布局失败：" + err.Error()
		return g
	}
	g.Width, g.Height = layout.Width, layout.Height
	for _, placed := range layout.Nodes {
		v := placed.Node
		g.Nodes = append(g.Nodes, advancedGraphNode{ID: v.String("id"), Label: v.String("label"), Sub: v.String("sub"), Description: v.String("description"), Type: advancedNodeType(v), Tag: v.String("tag"), Box: placed.Box, Text: placed.Text})
	}
	for _, routed := range layout.Edges {
		e := routed.Edge
		edge := advancedGraphEdge{From: routed.FromID, To: routed.ToID, Label: e.String("label"), Kind: e.String("kind"), Route: e.String("route"), Path: routed.Path, LabelBox: routed.LabelBox}
		if routed.Path != "" {
			edge.NativePath, err = ui.ParsePath(routed.Path)
			if err != nil {
				g.Error = "官方图解连接路径无效：" + err.Error()
				return g
			}
			edge.ArrowEnd, edge.ArrowPrevious = advancedDiagramPathEnd(routed.Path)
		}
		g.Edges = append(g.Edges, edge)
	}
	return g
}

func advancedGraphView(c *ui.Context, n Node, g advancedGraph, o Options, colors advancedDiagramPalette) ui.Element {
	palette := c.Theme()
	box := ui.Column(c).FillWidth().Gap(12 * o.scale())
	raw, _ := json.Marshal([]any{n.Fields, g})
	st := ui.Local(box, "graph", func() advancedGraphState {
		return advancedGraphState{Positions: map[string]ui.Point{}, ShowLegend: true}
	})
	if st.Source != string(raw) {
		st.Source = string(raw)
		st.Positions = map[string]ui.Point{}
		st.Selected = ""
	}
	if n.String("id") != "" {
		if value, ok := o.State.value(n.String("id"), st.Selected).(string); ok {
			st.Selected = value
		}
	}
	if st.Selected != "" {
		selectedExists := false
		for _, node := range g.Nodes {
			if node.ID == st.Selected {
				selectedExists = true
				break
			}
		}
		if !selectedExists {
			st.Selected = ""
			if id := n.String("id"); id != "" {
				o.State.set(id, "")
			}
		}
	}
	if len(st.Positions) > 0 {
		g = advancedDiagramMovedLayout(n, st.Positions)
	}
	box.Children(func() {
		ui.Row(c).FillWidth().Gap(12 * o.scale()).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Children(func() { advancedTitle(c, g.Title, o) })
			controlsButtonLook(c, "工具", "ghost").Label("图解工具").Tooltip("重置布局、图例与操作帮助").Disabled(o.Disabled).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("重置布局").Disabled(len(st.Positions) == 0).Chosen() {
					st.Positions = map[string]ui.Point{}
				}
				if m.Item("显示图例").Checked(st.ShowLegend).Chosen() {
					st.ShowLegend = !st.ShowLegend
				}
				if m.Item("操作帮助").Checked(st.ShowHelp).Chosen() {
					st.ShowHelp = !st.ShowHelp
				}
				m.Separator()
				m.Item(fmt.Sprintf("%d 个节点 · %d 条连接", len(g.Nodes), len(g.Edges))).Disabled(true)
			}, advancedMenuLook(c, o))
		})
		if g.Error != "" {
			advancedError(c, g.Error, o)
			return
		}
		if len(g.Nodes) == 0 {
			advancedError(c, "图解没有可绘制节点", o)
			return
		}
		if st.ShowHelp {
			ui.Text(c, "选择节点查看说明 · 拖动调整位置 · 方向键微调 · 超出范围可滚动").FontSize(12 * o.scale()).TextColor(palette.TextMuted).Wrap()
		}
		legendItems, _, _ := advancedDiagramLegend(g)
		canvasHeight := g.Height
		height := min(canvasHeight*o.scale(), 600*o.scale())
		ui.ScrollBoth(c).FillWidth().Height(height).Radius(14 * o.scale()).Background(colors.Paper).Label("图解画布").Children(func() {
			canvas := ui.Box(c).Width(g.Width * o.scale()).Height(canvasHeight * o.scale()).Background(colors.Paper)
			canvas.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Clip(r, 0, func() {
					for y := float32(12); y < r.H; y += 22 * o.scale() {
						for x := float32(12); x < r.W; x += 22 * o.scale() {
							p.Fill(ui.Rect{X: r.X + x, Y: r.Y + y, W: 1, H: 1}, colors.Ink.Alpha(.035), 0)
						}
					}
					for i, z := range g.Zones {
						if i >= 3 {
							break
						}
						zr := ui.Rect{X: r.X + float32(advancedNumber(z, "x", 0))*o.scale(), Y: r.Y + float32(advancedNumber(z, "y", 0))*o.scale(), W: float32(advancedNumber(z, "w", 100)) * o.scale(), H: float32(advancedNumber(z, "h", 100)) * o.scale()}
						p.Fill(zr, colors.Ink.Alpha(.02), 8)
						p.Stroke(zr, colors.Ink.Alpha(.10), 8, .8*o.scale())
						label := z.String("label")
						titleWidth := float32(advancedUTF16Length(label)*7+12) * o.scale()
						title := ui.Rect{X: zr.X + (zr.W-titleWidth)/2, Y: zr.Y + 4*o.scale(), W: titleWidth, H: 12 * o.scale()}
						p.Fill(title, colors.Paper, 2)
						advancedDiagramTextAt(p, title.X+6*o.scale(), title.Y, label, 7*o.scale(), title.W-12*o.scale(), colors.Ink.Alpha(.4))
					}
					p.Transform(ui.Translation(r.X, r.Y), 0, 0, func() {
						p.Transform(ui.Scaling(o.scale(), o.scale()), 0, 0, func() {
							for _, edge := range g.Edges {
								if edge.NativePath == nil {
									continue
								}
								color, width := colors.Muted, float32(1.2)
								if edge.Kind == "accent" {
									color, width = colors.Accent, 1.4
								}
								if edge.Kind == "link" {
									color = colors.Link
								}
								path := edge.NativePath
								if edge.Kind == "dashed" {
									path = path.Dash(0, 5, 4)
								}
								p.StrokePath(path, width, color)
								advancedDiagramArrow(p, edge.ArrowEnd, edge.ArrowPrevious, width, color)
							}
							// Official routing allocates all masks together after all paths.
							for _, edge := range g.Edges {
								if edge.LabelBox == nil {
									continue
								}
								b := *edge.LabelBox
								p.Fill(b, colors.Paper, 2)
								advancedDiagramTextAt(p, b.X+4, b.Y, edge.Label, 9.5, b.W-8, colors.Soft)
							}
						})
					})
				})
			})
			canvas.Children(func() {
				focalSeen := 0
				for i := range g.Nodes {
					gn := &g.Nodes[i]
					b := gn.Box
					selected := st.Selected == gn.ID
					effectiveType := gn.Type
					if gn.Type == "focal" {
						if focalSeen >= 2 {
							effectiveType = "backend"
						}
						focalSeen++
					}
					treatment := advancedDiagramNodeTreatment(effectiveType, colors)
					color, width := treatment.Stroke, float32(1)
					if selected {
						color, width = colors.Accent, 2.5
					}
					nodeBox := ui.Box(c).Absolute().Left(b.X * o.scale()).Top(b.Y * o.scale()).Width(b.W * o.scale()).Height(b.H * o.scale()).Focusable().Role(ui.RoleButton).Label(gn.Label).Disabled(o.Disabled)
					fill := treatment.Fill
					if nodeBox.Hovered() || nodeBox.FocusWithin() {
						fill = fill.Mix(colors.AccentTint, .35)
						if !selected {
							color = color.Mix(colors.Accent, .4)
						}
					}
					fill = nodeBox.AnimateColor("diagram:fill", fill, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})
					color = nodeBox.AnimateColor("diagram:edge", color, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})
					nodeBox.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, colors.Paper, 10*o.scale())
						p.Fill(r, fill, 10*o.scale())
						if treatment.Dashed {
							p.StrokeDashed(r, color, 10*o.scale(), width*o.scale())
						} else {
							p.Stroke(r, color, 10*o.scale(), width*o.scale())
						}
						advancedDiagramNodeText(p, r, gn.Text, colors.Ink, colors.Soft, treatment.Stroke, o.scale())
					})
					if nodeBox.Clicked() || nodeBox.Shortcut(0, ui.KeyEnter) || nodeBox.Shortcut(0, ui.KeySpace) {
						st.Selected = gn.ID
						if n.String("id") != "" {
							o.State.set(n.String("id"), gn.ID)
							if o.OnAction != nil {
								o.OnAction(Action{Kind: "change", ID: n.String("id"), Value: gn.ID})
							}
						}
					}
					dx, dy, dragged := nodeBox.Dragged()
					if dragged && (dx != 0 || dy != 0) {
						gn.Box.X = max(0, b.X+dx/o.scale())
						gn.Box.Y = max(0, b.Y+dy/o.scale())
						st.Positions[gn.ID] = ui.Point{X: gn.Box.X, Y: gn.Box.Y}
						st.Selected = gn.ID
					}
					move := float32(0)
					vertical := false
					switch {
					case nodeBox.Shortcut(0, ui.KeyLeft):
						move = -4
					case nodeBox.Shortcut(0, ui.KeyRight):
						move = 4
					case nodeBox.Shortcut(0, ui.KeyUp):
						move = -4
						vertical = true
					case nodeBox.Shortcut(0, ui.KeyDown):
						move = 4
						vertical = true
					}
					if move != 0 {
						if vertical {
							gn.Box.Y = max(0, gn.Box.Y+move)
						} else {
							gn.Box.X = max(0, gn.Box.X+move)
						}
						st.Positions[gn.ID] = ui.Point{X: gn.Box.X, Y: gn.Box.Y}
					}
				}
			})
		})
		if st.ShowLegend && len(legendItems) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(16 * o.scale()).Children(func() {
				for _, item := range legendItems {
					treatment := advancedDiagramNodeTreatment(item.Kind, colors)
					ui.Row(c).Gap(6 * o.scale()).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(16*o.scale(), 10*o.scale()).Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(r, treatment.Fill, 3*o.scale())
							if treatment.Dashed {
								p.StrokeDashed(r, treatment.Stroke, 3*o.scale(), o.scale())
							} else {
								p.Stroke(r, treatment.Stroke, 3*o.scale(), o.scale())
							}
						})
						ui.Text(c, item.Label).FontSize(12 * o.scale()).TextColor(colors.Muted)
					})
				}
			})
		}
		for _, gn := range g.Nodes {
			if gn.ID == st.Selected {
				ui.Column(c).FillWidth().Padding(12 * o.scale()).Gap(4 * o.scale()).Background(palette.Accent.Alpha(.07)).Radius(10 * o.scale()).Children(func() {
					ui.Text(c, gn.Label).FontSize(14 * o.scale()).FontWeight(600)
					description := gn.Description
					if description == "" {
						description = gn.Sub
					}
					if description != "" {
						ui.Text(c, description).FontSize(14 * o.scale()).LineHeight(1.5).Wrap()
					}
				})
				break
			}
		}
	})
	return box
}

func advancedDrawNodeShape(p *ui.Painter, r ui.Rect, shape string, fill, stroke ui.Color, width float32) {
	path := &ui.Path{}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	switch shape {
	case "diamond":
		path.MoveTo(cx, r.Y).LineTo(r.X+r.W, cy).LineTo(cx, r.Y+r.H).LineTo(r.X, cy).Close()
	case "circle":
		rx, ry := r.W/2, r.H/2
		const k = float32(.55228475)
		path.MoveTo(cx+rx, cy).CubeTo(cx+rx, cy+k*ry, cx+k*rx, cy+ry, cx, cy+ry).CubeTo(cx-k*rx, cy+ry, cx-rx, cy+k*ry, cx-rx, cy).CubeTo(cx-rx, cy-k*ry, cx-k*rx, cy-ry, cx, cy-ry).CubeTo(cx+k*rx, cy-ry, cx+rx, cy-k*ry, cx+rx, cy).Close()
	case "store":
		capHeight := min(float32(14), r.H/4)
		path.MoveTo(r.X, r.Y+capHeight).CubeTo(r.X, r.Y-capHeight/3, r.X+r.W, r.Y-capHeight/3, r.X+r.W, r.Y+capHeight).LineTo(r.X+r.W, r.Y+r.H-capHeight).CubeTo(r.X+r.W, r.Y+r.H+capHeight/3, r.X, r.Y+r.H+capHeight/3, r.X, r.Y+r.H-capHeight).Close()
	}
	p.FillPath(path, fill)
	p.StrokePath(path, width, stroke)
	if shape == "store" {
		capHeight := min(float32(14), r.H/4)
		cap := (&ui.Path{}).MoveTo(r.X, r.Y+capHeight).CubeTo(r.X, r.Y+capHeight*2, r.X+r.W, r.Y+capHeight*2, r.X+r.W, r.Y+capHeight)
		p.StrokePath(cap, width, stroke)
	}
}

// Official paths use only absolute M/L/H/V/Q commands. Keep their exact
// rounded geometry; the last segment supplies the native arrow marker tangent.
func advancedDiagramPathEnd(d string) (end, previous ui.Point) {
	fields := strings.Fields(d)
	point := ui.Point{}
	for i := 0; i < len(fields); {
		command := fields[i]
		i++
		count := map[string]int{"M": 2, "L": 2, "H": 1, "V": 1, "Q": 4}[command]
		if count == 0 || i+count > len(fields) {
			return end, previous
		}
		values := make([]float32, count)
		for j := range values {
			v, _ := strconv.ParseFloat(fields[i+j], 32)
			values[j] = float32(v)
		}
		i += count
		previous = point
		switch command {
		case "M", "L":
			point = ui.Point{X: values[0], Y: values[1]}
		case "H":
			point.X = values[0]
		case "V":
			point.Y = values[0]
		case "Q":
			previous = ui.Point{X: values[0], Y: values[1]}
			point = ui.Point{X: values[2], Y: values[3]}
		}
		end = point
	}
	return
}
func advancedDiagramArrow(p *ui.Painter, end, previous ui.Point, width float32, color ui.Color) {
	dx, dy := end.X-previous.X, end.Y-previous.Y
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length == 0 {
		return
	}
	dx /= length
	dy /= length
	// Match the official 8x6 marker, refX=7/refY=3, in stroke-width units.
	front := ui.Point{X: end.X + dx*width, Y: end.Y + dy*width}
	back := ui.Point{X: end.X - dx*7*width, Y: end.Y - dy*7*width}
	head := (&ui.Path{}).MoveTo(front.X, front.Y).LineTo(back.X-dy*3*width, back.Y+dx*3*width).LineTo(back.X+dy*3*width, back.Y-dx*3*width).Close()
	p.FillPath(head, color)
}

func advancedDiagramNodeText(p *ui.Painter, r ui.Rect, text advancedDiagramText, ink, soft, stroke ui.Color, scale float32) {
	tagHeight := float32(0)
	if text.Tag != nil {
		tagHeight = 14
	}
	contentHeight := tagHeight + float32(len(text.Name))*15
	if text.Sub != nil {
		contentHeight += 14
	}
	if contentHeight == 0 {
		return
	}
	k := scale * min(float32(1), (r.H/scale-4)/contentHeight)
	top := r.Y + (r.H-contentHeight*k)/2
	cx := r.X + r.W/2
	nameY := top + (tagHeight+12)*k
	if text.Tag != nil {
		width := min(r.W/scale-12, text.Tag.Width+6) * k
		tag := ui.Rect{X: r.X + 6*scale, Y: top, W: width, H: 12 * k}
		p.Stroke(tag, stroke.Alpha(.4), 2, .8*scale)
		advancedDiagramTextAt(p, tag.X+(tag.W-text.Tag.Width*k)/2, top, text.Tag.Text, 8*k, text.Tag.Width*k, stroke.Alpha(.85))
	}
	for i, line := range text.Name {
		advancedDiagramTextAt(p, cx-line.Width*k/2, nameY+(float32(i)*15-12)*k, line.Text, 12*k, line.Width*k, ink)
	}
	if text.Sub != nil {
		// The authored sub-label is the node's second line of information, not
		// a footnote: keep it large enough to read at the rendered scale.
		y := nameY + (float32(len(text.Name)-1)*15+14-10.5)*k
		advancedDiagramTextAt(p, cx-text.Sub.Width*k/2, y, text.Sub.Text, 10.5*k, text.Sub.Width*k, soft)
	}
}

// Match SVG textLength without substituting a raster: shape native text once,
// then scale its glyph run to the exact official geometric advance.
func advancedDiagramTextAt(p *ui.Painter, x, y float32, text string, size, width float32, color ui.Color) {
	measured, _ := p.MeasureText(10000, ui.Span{Text: text, Size: size})
	if measured <= 0 || width <= 0 {
		return
	}
	p.Transform(ui.Scaling(width/measured, 1), x, y, func() { p.Text(x, y, text, size, color) })
}

// The protocol's node type lives in Fields for manually constructed records too.
func advancedNodeType(n Node) string {
	if n.Type != "" {
		return n.Type
	}
	return strings.TrimSpace(n.String("type"))
}
