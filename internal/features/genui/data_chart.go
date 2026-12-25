package genui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

type dataLink struct {
	source, target string
	value          float64
}
type dataChartModel struct {
	series                              []dataSeries
	categories, yCategories             []string
	links                               []dataLink
	horizontal, stacked, numericX, zoom bool
	xMin, xMax, yMin, yMax              float64
	explicitX, explicitY                bool
	indicators                          []string
	maxima                              []float64
	warnings                            []string
	height                              float32
	zoomStart, zoomEnd                  float64
}
type dataHit struct {
	x, y, w, h           float32
	label                string
	cx, cy, inner, outer float32
	start, end           float64
}
type dataChartState struct {
	tip        string
	hits       []dataHit
	hidden     map[int]bool
	start, end float64
}

func dataChart(c *ui.Context, node Node, opts Options) ui.Element {
	model := dataChartModel{height: 280, horizontal: node.Bool("horizontal"), stacked: node.Bool("stacked")}
	kind := node.String("kind")
	if kind == "" {
		kind = "bars"
	}
	model.series = dataSimpleSeries(node, kind, dataBound(opts, node.String("filter")))
	dataAlign(&model)
	if kind == "donut" && len(model.series) > 1 {
		model.series = model.series[:1]
	}
	return dataChartView(c, node, opts, model)
}
func dataSimpleSeries(node Node, kind, needle string) []dataSeries {
	out := []dataSeries{}
	needle = strings.ToLower(strings.TrimSpace(needle))
	read := func(name, color string, raw any) {
		points := dataDatums(raw)
		filtered := points[:0]
		for _, p := range points {
			if needle == "" || strings.Contains(strings.ToLower(p.label), needle) {
				filtered = append(filtered, p)
			}
		}
		out = append(out, dataSeries{name: name, color: color, kind: kind, points: filtered})
	}
	// DonutChart reads chart.data even when cartesian series are also supplied.
	if kind == "donut" {
		read("", "", node.Any("data"))
		return out
	}
	if raw := dataArray(node.Any("series")); len(raw) > 0 {
		for _, entry := range raw {
			m := dataObject(entry)
			read(dataString(m["label"]), dataString(m["color"]), m["data"])
		}
	} else {
		read("", "", node.Any("data"))
	}
	return out
}

// Align by label plus occurrence, preserving repeated observations and gaps.
func dataAlign(m *dataChartModel) {
	if len(m.series) == 1 {
		m.categories = nil
		for _, d := range m.series[0].points {
			m.categories = append(m.categories, d.label)
		}
		return
	}
	keys := []string{}
	labels := map[string]string{}
	seriesKeys := make([][]string, len(m.series))
	values := make([]map[string]dataDatum, len(m.series))
	for si, series := range m.series {
		counts := map[string]int{}
		values[si] = map[string]dataDatum{}
		for _, point := range series.points {
			key := fmt.Sprintf("%s\x00%d", point.label, counts[point.label])
			counts[point.label]++
			labels[key] = point.label
			seriesKeys[si] = append(seriesKeys[si], key)
			values[si][key] = point
		}
	}
	indexOf := func(key string) int {
		for i, value := range keys {
			if value == key {
				return i
			}
		}
		return -1
	}
	counts := map[string]int{}
	for _, label := range m.categories {
		key := fmt.Sprintf("%s\x00%d", label, counts[label])
		counts[label]++
		keys = append(keys, key)
		labels[key] = label
	}
	for _, series := range seriesKeys {
		for i, key := range series {
			if indexOf(key) >= 0 {
				continue
			}
			at, found := len(keys), false
			for _, following := range series[i+1:] {
				if j := indexOf(following); j >= 0 {
					at, found = j, true
					break
				}
			}
			if !found {
				for j := i - 1; j >= 0; j-- {
					if prior := indexOf(series[j]); prior >= 0 {
						at = prior + 1
						break
					}
				}
			}
			keys = append(keys, "")
			copy(keys[at+1:], keys[at:])
			keys[at] = key
		}
	}
	m.categories = make([]string, len(keys))
	for i, key := range keys {
		m.categories[i] = labels[key]
	}
	for si := range m.series {
		s := &m.series[si]
		if s.kind == "pie" || s.kind == "donut" || s.kind == "radar" || s.kind == "gauge" || s.kind == "funnel" || s.kind == "treemap" || s.kind == "wordCloud" || s.kind == "graph" || s.kind == "sankey" {
			continue
		}
		points := make([]dataDatum, len(keys))
		for i, key := range keys {
			if point, ok := values[si][key]; ok {
				points[i] = point
			} else {
				points[i].label = labels[key]
			}
		}
		s.points = points
	}
}
func dataHas(a []string, s string) bool {
	for _, v := range a {
		if v == s {
			return true
		}
	}
	return false
}
func dataChartView(c *ui.Context, node Node, opts Options, m dataChartModel) ui.Element {
	root := dataRoot(c, node).Gap(8)
	st := ui.Local(root, "native-chart", func() dataChartState {
		end := m.zoomEnd
		if end <= m.zoomStart {
			end = 100
		}
		return dataChartState{hidden: map[int]bool{}, start: m.zoomStart, end: end}
	})
	if m.height <= 0 {
		m.height = 300
	}
	if n, ok := node.Number("height"); ok {
		m.height = float32(min(900, max(150, n)))
	}
	root.Children(func() {
		dataTitle(c, node, opts)
		ui.Row(c).FillWidth().Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
			if len(m.series) > 1 {
				for i, s := range m.series[:min(2, len(m.series))] {
					i, s := i, s
					label := s.name
					if label == "" {
						label = fmt.Sprintf("系列 %d", i+1)
					}
					accessible := "● " + label
					color := dataPalette(node, i, s.color)
					if st.hidden[i] {
						accessible, color = "○ "+label, c.Theme().TextMuted
					}
					controlsButtonLook(c, "", "ghost").Label(accessible).Tooltip("显示或隐藏 "+label).Padding(6, 8).Disabled(opts.Disabled).OnClick(func() { st.hidden[i] = !st.hidden[i] }).Children(func() {
						ui.Box(c).Size(12, 16).Draw(func(p *ui.Painter, r ui.Rect) {
							box := ui.Rect{X: r.X + 2, Y: r.Y + 4, W: 8, H: 8}
							if st.hidden[i] {
								p.Stroke(box, color, 4, 1.5)
							} else {
								p.Fill(box, color, 4)
							}
						})
						ui.Text(c, label).FontSize(13 * opts.scale()).TextColor(color).NoWrap()
					})
				}
			}
			if len(m.series) > 2 {
				controlsButtonLook(c, fmt.Sprintf("系列 (%d)", len(m.series)), "ghost").Label("全部图表系列").Disabled(opts.Disabled).PopoverMenuButton(func(menu *ui.Menu) {
					for i, s := range m.series {
						label := s.name
						if label == "" {
							label = fmt.Sprintf("系列 %d", i+1)
						}
						if menu.Item(label).Checked(!st.hidden[i]).Chosen() {
							st.hidden[i] = !st.hidden[i]
						}
					}
				})
			}
			open := ui.Local(root, "chart:data-open", func() bool { return false })
			trigger := controlsButtonLook(c, "数据", "ghost").FontWeight(500).TextColor(c.Theme().TextMuted).
				Border(1, c.Theme().Border).Background(c.Theme().Surface).Radius(8).Label("图表数据").OnClick(func() { *open = !*open })
			ui.PopoverBase(c, trigger, open, func(panel ui.Element) {
				windowWidth, windowHeight := c.Size()
				panel.Column().Width(min(360, max(180, windowWidth-32))).Padding(12).Radius(14).Border(0, ui.Transparent).Background(c.Theme().Surface).BackdropBlur(16).Shadow(0, 8, 28, 0, ui.RGBA(30, 48, 76, .14)).AttachEdgeMargin(12).Children(func() {
					ui.Scroll(c).FillWidth().Height(min(320, max(100, windowHeight*.55))).Children(func() {
						ui.Column(c).FillWidth().Gap(8).Children(func() {
							for _, s := range m.series {
								if s.name != "" {
									dataText(c, s.name, opts).FontSize(13 * opts.scale()).Bold()
								}
								for i, d := range s.points {
									if !d.valid {
										continue
									}
									label := d.label
									if label == "" {
										label = fmt.Sprint(i + 1)
									}
									dataText(c, label+": "+dataFmt(d.value), opts).FontSize(13 * opts.scale()).Selectable()
								}
							}
						})
					})
				})
			})
		})
		for _, warning := range m.warnings {
			dataText(c, "兼容限制: "+warning, opts).TextColor(c.Theme().Warning)
		}
		if m.zoom {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				dataText(c, "范围起点", opts)
				startSlider := ui.Slider(c, &st.start, 0, 99).Label("图表范围起点").Grow(1)
				designSliderInput(c, startSlider, &st.start, 0, 99, 0, func() { st.start = min(st.start, st.end-1) })
				dataText(c, "终点", opts)
				endSlider := ui.Slider(c, &st.end, 1, 100).Label("图表范围终点").Grow(1)
				designSliderInput(c, endSlider, &st.end, 1, 100, 0, func() { st.end = max(st.start+1, st.end) })
			})
		}
		area := ui.Box(c).FillWidth().Height(m.height * opts.scale()).Label("原生数据图").Description(dataChartDescription(m))
		area.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerDown {
				old := st.tip
				st.tip = ""
				for i := len(st.hits) - 1; i >= 0; i-- {
					h := st.hits[i]
					if dataHitContains(h, ev.X, ev.Y) {
						st.tip = h.label
						break
					}
				}
				if old != st.tip {
					c.AnimationFrame()
				}
				return ev.Kind == ui.InputPointerDown
			}
			return false
		})
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			st.hits = st.hits[:0]
			p.Clip(r, 0, func() {
				kind := ""
				if len(m.series) > 0 {
					kind = m.series[0].kind
				}
				switch kind {
				case "pie", "donut":
					dataDrawPie(p, r, node, m, st)
				case "radar":
					dataDrawRadar(p, r, node, m, st)
				case "gauge":
					dataDrawGauge(p, r, node, m, st)
				case "funnel":
					dataDrawFunnel(p, r, node, m, st)
				case "treemap":
					dataDrawTree(p, r, node, m, st)
				case "sankey", "graph":
					dataDrawNetwork(p, r, node, m, st, kind)
				case "wordCloud":
					dataDrawWords(p, r, node, m, st)
				case "heatmap":
					dataDrawHeatmap(p, r, node, m, st)
				default:
					dataDrawCartesian(p, r, node, m, st)
				}
			})
		})
		if st.tip != "" {
			dataText(c, st.tip, opts).FontSize(13 * opts.scale()).Bold()
		}
		if len(m.series) == 1 && (m.series[0].kind == "bars" || m.series[0].kind == "bar") {
			return
		}
		// Labels and values remain selectable and accessible, including marks too
		// small to hit on a high density chart.
		ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
			count := 0
			for si, s := range m.series {
				if st.hidden[si] {
					continue
				}
				limit := 24
				if s.kind == "donut" || s.kind == "pie" {
					limit = 60
				}
				for pi, d := range s.points {
					if !d.valid || count >= limit {
						continue
					}
					label := d.label
					if label == "" {
						label = fmt.Sprint(pi + 1)
					}
					if s.name != "" {
						label = s.name + " / " + label
					}
					text, color := label+": "+dataFmt(d.value), dataPalette(node, si, s.color)
					if s.kind == "donut" || s.kind == "pie" {
						sum := 0.0
						for _, point := range s.points {
							if point.valid && point.value > 0 {
								sum += point.value
							}
						}
						pct := 0.0
						if sum > 0 && d.value > 0 {
							pct = d.value / sum * 100
						}
						text += " · " + dataFmt(pct) + "%"
						color = dataPalette(node, pi, d.color)
					}
					dataText(c, text, opts).TextColor(color)
					count++
				}
			}
		})
	})
	return root
}
func dataChartDescription(m dataChartModel) string {
	n := 0
	for _, s := range m.series {
		for _, p := range s.points {
			if p.valid {
				n++
			}
		}
	}
	return fmt.Sprintf("%d 个系列，%d 个有效数据点", len(m.series), n)
}
func dataAddHit(st *dataChartState, r, box ui.Rect, label string) {
	st.hits = append(st.hits, dataHit{x: box.X - r.X, y: box.Y - r.Y, w: max(4, box.W), h: max(4, box.H), label: label})
}
func dataDrawCartesian(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	t := p.Theme()
	plot := ui.Rect{X: r.X + 52, Y: r.Y + 15, W: max(20, r.W-72), H: max(20, r.H-50)}
	lo, hi := 0.0, 0.0
	xlo, xhi := math.Inf(1), math.Inf(-1)
	n := len(m.categories)
	if n == 0 {
		for _, s := range m.series {
			n = max(n, len(s.points))
		}
	}
	first, last := 0, n
	if m.zoom && n > 0 {
		first = int(float64(n) * st.start / 100)
		last = max(first+1, min(n, int(math.Ceil(float64(n)*st.end/100))))
	}
	pos, neg := map[string]float64{}, map[string]float64{}
	for si, s := range m.series {
		if st.hidden[si] {
			continue
		}
		for i, d := range s.points {
			if !d.valid || i < first || i >= last {
				continue
			}
			lo = min(lo, d.value)
			hi = max(hi, d.value)
			xlo = min(xlo, d.x)
			xhi = max(xhi, d.x)
			if m.stacked || s.stack != "" {
				key := fmt.Sprintf("%s:%d", s.stack, i)
				if d.value < 0 {
					neg[key] += d.value
					lo = min(lo, neg[key])
				} else {
					pos[key] += d.value
					hi = max(hi, pos[key])
				}
			}
		}
	}
	if m.explicitY {
		lo, hi = m.yMin, m.yMax
	}
	if hi <= lo {
		hi = lo + 1
	}
	if !m.explicitY {
		pad := (hi - lo) * .08
		if lo < 0 {
			lo -= pad
		}
		hi += pad
	}
	tickCount := 4
	if !m.explicitY {
		raw := (hi - lo) / 4
		magnitude := math.Pow(10, math.Floor(math.Log10(raw)))
		step := magnitude * 10
		for _, unit := range []float64{1, 2, 2.5, 5, 10} {
			if raw <= unit*magnitude {
				step = unit * magnitude
				break
			}
		}
		lo, hi = math.Floor(lo/step)*step, math.Ceil(hi/step)*step
		tickCount = max(1, int(math.Round((hi-lo)/step)))
	}
	if m.numericX {
		if m.explicitX {
			xlo, xhi = m.xMin, m.xMax
		}
		if math.IsInf(xlo, 0) {
			xlo, xhi = 0, 1
		}
		if xhi <= xlo {
			xhi = xlo + 1
		}
	}
	y := func(v float64) float32 { return plot.Y + plot.H*(1-float32((v-lo)/(hi-lo))) }
	valueX := func(v float64) float32 { return plot.X + plot.W*float32((v-lo)/(hi-lo)) }
	x := func(i int, d dataDatum) float32 {
		if m.numericX {
			return plot.X + plot.W*float32((d.x-xlo)/(xhi-xlo))
		}
		return plot.X + plot.W*(float32(i-first)+.5)/float32(max(1, last-first))
	}
	for i := 0; i <= tickCount; i++ {
		v := lo + (hi-lo)*float64(i)/float64(tickCount)
		label := dataFmt(v)
		if len(label) > 7 {
			label = fmt.Sprintf("%.2g", v)
		}
		w, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
		if m.horizontal {
			xx := valueX(v)
			p.Line(xx, plot.Y, xx, plot.Y+plot.H, 1, t.Border.Alpha(.55))
			p.Text(min(r.X+r.W-w-2, max(plot.X, xx-w/2)), plot.Y+plot.H+8, label, 12, t.TextMuted)
		} else {
			yy := y(v)
			p.Line(plot.X, yy, plot.X+plot.W, yy, 1, t.Border.Alpha(.55))
			p.Text(max(r.X+2, plot.X-w-10), yy-7, label, 12, t.TextMuted)
		}
	}
	maxLabelWidth := float32(32)
	for _, label := range m.categories {
		w, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
		maxLabelWidth = max(maxLabelWidth, min(w, 96))
	}
	labelCapacity := max(1, int(plot.W/(maxLabelWidth+12)))
	if m.horizontal {
		labelCapacity = max(1, int(plot.H/24))
	}
	step := max(1, (last-first+labelCapacity-1)/labelCapacity)
	for i := first; i < last; i += step {
		label := fmt.Sprint(i + 1)
		if i < len(m.categories) {
			label = m.categories[i]
		}
		if len([]rune(label)) > 12 {
			label = string([]rune(label)[:11]) + "…"
		}
		if m.horizontal {
			yy := plot.Y + plot.H*(float32(i-first)+.5)/float32(max(1, last-first))
			for {
				w, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
				if w <= plot.X-r.X-10 || len([]rune(label)) <= 2 {
					break
				}
				runes := []rune(label)
				label = string(runes[:len(runes)-2]) + "…"
			}
			p.Text(r.X+2, yy-7, label, 12, t.TextMuted)
		} else {
			xx := x(i, dataDatum{x: xlo + (xhi-xlo)*float64(i)/float64(max(1, n-1))})
			if m.numericX {
				label = dataFmt(xlo + (xhi-xlo)*float64(i)/float64(max(1, n-1)))
			}
			w, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
			p.Text(min(r.X+r.W-w-2, max(r.X+2, xx-w/2)), plot.Y+plot.H+10, label, 12, t.TextMuted)
		}
	}
	bars := 0
	for si, s := range m.series {
		if !st.hidden[si] && (s.kind == "bars" || s.kind == "bar") {
			bars++
		}
	}
	bars = max(1, bars)
	barIndex := 0
	pos, neg = map[string]float64{}, map[string]float64{}
	p.Clip(plot, 0, func() {
		for si, s := range m.series {
			if st.hidden[si] {
				continue
			}
			col := dataPalette(node, si, s.color)
			path := [][2]float32{}
			flush := func() {
				if len(path) > 1 {
					if s.kind == "area" {
						poly := append([][2]float32{{path[0][0], y(0)}}, path...)
						poly = append(poly, [2]float32{path[len(path)-1][0], y(0)})
						dataPolygon(p, poly, col.Alpha(.18))
					}
					p.StrokePolyline(path, 2, col)
				}
				path = nil
			}
			for i, d := range s.points {
				if i < first || i >= last {
					continue
				}
				if !d.valid {
					flush()
					continue
				}
				cx, cy := x(i, d), y(d.value)
				label := d.label + ": " + dataFmt(d.value)
				if m.numericX {
					label = "(" + dataFmt(d.x) + ", " + dataFmt(d.value) + ")"
				}
				if s.name != "" {
					label = s.name + " / " + label
				}
				switch s.kind {
				case "bars", "bar":
					start, end := 0.0, d.value
					stack := m.stacked || s.stack != ""
					if stack {
						key := fmt.Sprintf("%s:%d", s.stack, i)
						if d.value < 0 {
							start = neg[key]
							neg[key] += d.value
							end = neg[key]
						} else {
							start = pos[key]
							pos[key] += d.value
							end = pos[key]
						}
					}
					width := plot.W / float32(max(1, last-first)) * .72
					box := ui.Rect{}
					if m.horizontal {
						width = plot.H / float32(max(1, last-first)) * .72
						yy := plot.Y + plot.H*(float32(i-first)+.14)/float32(max(1, last-first))
						if !stack {
							width /= float32(bars)
							yy += width * float32(barIndex)
						}
						a, b := valueX(start), valueX(end)
						box = ui.Rect{X: min(a, b), Y: yy, W: max(1, abs32(b-a)), H: max(1, width-1)}
					} else {
						xx := cx - width/2
						if !stack {
							width /= float32(bars)
							xx += width * float32(barIndex)
						}
						a, b := y(start), y(end)
						box = ui.Rect{X: xx, Y: min(a, b), W: max(1, width-1), H: max(1, abs32(b-a))}
					}
					markColor := col
					if d.color != "" {
						markColor = dataColor(d.color, si)
					}
					p.Fill(box, markColor, 4)
					dataAddHit(st, r, box, label)
					if bars == 1 && !stack && last-first <= 12 {
						text := dataFmt(d.value)
						w, _ := p.MeasureText(0, ui.Span{Text: text, Size: 12})
						if m.horizontal {
							xx := min(plot.X+plot.W-w-2, box.X+box.W+6)
							p.Text(xx, box.Y+box.H/2-7, text, 12, t.Text)
						} else if w+4 < plot.W/float32(max(1, last-first)) {
							yy := max(plot.Y+2, box.Y-18)
							if d.value < 0 {
								yy = min(plot.Y+plot.H-16, box.Y+box.H+4)
							}
							p.Text(box.X+box.W/2-w/2, yy, text, 12, t.Text)
						}
					}
				case "heatmap":
					xx := plot.X + plot.W*float32(d.x)/float32(max(1, len(m.categories)))
					yy := plot.Y + plot.H*float32(d.y)/float32(max(1, len(m.yCategories)))
					box := ui.Rect{X: xx, Y: yy, W: plot.W/float32(max(1, len(m.categories))) - 2, H: plot.H/float32(max(1, len(m.yCategories))) - 2}
					p.Fill(box, col.Alpha(float32(.12+.88*(d.value-lo)/(hi-lo))), 2)
					if box.W > 34 && box.H > 19 {
						p.Text(box.X+4, box.Y+4, dataFmt(d.value), 11, t.Text)
					}
					dataAddHit(st, r, box, label)
				case "scatter":
					dataCircle(p, cx, cy, 4, col)
					dataAddHit(st, r, ui.Rect{X: cx - 7, Y: cy - 7, W: 14, H: 14}, label)
				default:
					path = append(path, [2]float32{cx, cy})
					if len(s.points) < 120 {
						dataCircle(p, cx, cy, 3, col)
					}
					dataAddHit(st, r, ui.Rect{X: cx - 6, Y: cy - 6, W: 12, H: 12}, label)
				}
			}
			flush()
			if s.kind == "bar" || s.kind == "bars" {
				barIndex++
			}
		}
	})
	if len(m.yCategories) > 0 {
		for i, label := range m.yCategories {
			p.Text(r.X+2, plot.Y+plot.H*(float32(i)+.5)/float32(len(m.yCategories))-5, label, 10, t.TextMuted)
		}
	}
}
func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
func dataDrawPie(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	if len(m.series) == 0 {
		return
	}
	s := m.series[0]
	sum := 0.0
	for _, d := range s.points {
		if d.valid && d.value > 0 {
			sum += d.value
		}
	}
	if sum <= 0 {
		p.Text(r.X+12, r.Y+12, "无正值，无法计算占比", 12, p.Theme().TextMuted)
		return
	}
	rad := min(r.W*.34, r.H*.43)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	inner := float32(0)
	if s.kind == "donut" || s.radius > 0 {
		inner = rad * .58
	}
	angle := -math.Pi / 2
	for i, d := range s.points {
		if !d.valid || d.value <= 0 {
			continue
		}
		end := angle + 2*math.Pi*d.value/sum
		dataArc(p, cx, cy, rad, inner, angle, end, dataPalette(node, i, d.color))
		a := (angle + end) / 2
		label := d.label + ": " + dataFmt(d.value) + " (" + dataFmt(d.value/sum*100) + "%)"
		st.hits = append(st.hits, dataHit{cx: cx - r.X, cy: cy - r.Y, inner: inner, outer: rad, start: angle, end: end, label: label})
		if end-angle > .3 {
			p.Text(cx+rad*.9*float32(math.Cos(a))-12, cy+rad*.9*float32(math.Sin(a)), d.label, 11, p.Theme().Text)
		}
		angle = end
	}
	if inner > 0 {
		p.Text(cx-inner*.6, cy-6, dataFmt(sum), 16, p.Theme().Text)
	}
}
func dataDrawRadar(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	n := len(m.indicators)
	if n == 0 && len(m.series) > 0 {
		n = len(m.series[0].points)
	}
	if n < 3 {
		p.Text(r.X+10, r.Y+10, "雷达图至少需要三个指标", 12, p.Theme().Warning)
		return
	}
	cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, min(r.W*.34, r.H*.34)
	maxV := 1.0
	for _, s := range m.series {
		for _, d := range s.points {
			if d.valid {
				maxV = max(maxV, d.value)
			}
		}
	}
	at := func(i int, v float64) [2]float32 {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
		return [2]float32{cx + rad*float32(v*math.Cos(a)), cy + rad*float32(v*math.Sin(a))}
	}
	for ring := 1; ring <= 4; ring++ {
		pts := [][2]float32{}
		for i := 0; i <= n; i++ {
			pts = append(pts, at(i%n, float64(ring)/4))
		}
		p.StrokePolyline(pts, 1, p.Theme().Border)
	}
	for i := 0; i < n; i++ {
		pt := at(i, 1)
		p.Line(cx, cy, pt[0], pt[1], 1, p.Theme().Border)
		label := fmt.Sprint(i + 1)
		if i < len(m.indicators) {
			label = m.indicators[i]
		} else if len(m.series) > 0 && i < len(m.series[0].points) {
			label = m.series[0].points[i].label
		}
		a := at(i, 1.15)
		p.Text(a[0]-15, a[1]-5, label, 11, p.Theme().TextMuted)
	}
	for si, s := range m.series {
		if st.hidden[si] {
			continue
		}
		pts := [][2]float32{}
		complete := true
		for i, d := range s.points {
			if i >= n {
				break
			}
			if !d.valid {
				complete = false
				break
			}
			maxVal := maxV * 1.1
			if i < len(m.maxima) && m.maxima[i] > 0 {
				maxVal = m.maxima[i]
			}
			pt := at(i, d.value/maxVal)
			pts = append(pts, pt)
			dataAddHit(st, r, ui.Rect{X: pt[0] - 7, Y: pt[1] - 7, W: 14, H: 14}, s.name+" / "+d.label+": "+dataFmt(d.value))
		}
		if complete && len(pts) == n {
			col := dataPalette(node, si, s.color)
			dataPolygon(p, pts, col.Alpha(.15))
			pts = append(pts, pts[0])
			p.StrokePolyline(pts, 2, col)
		}
	}
}
func dataDrawGauge(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	points := []dataDatum{}
	for _, s := range m.series {
		points = append(points, s.points...)
	}
	n := min(4, len(points))
	for i, d := range points[:n] {
		if !d.valid {
			continue
		}
		w := r.W / float32(n)
		rad := min(w*.4, r.H*.38)
		cx, cy := r.X+w*(float32(i)+.5), r.Y+r.H*.5
		lo, hi := 0.0, max(100, d.value)
		if len(m.series) > i && m.series[i].max > m.series[i].min {
			lo, hi = m.series[i].min, m.series[i].max
		}
		start, end := math.Pi*5/6, math.Pi*13/6
		dataArc(p, cx, cy, rad, rad-12, start, end, p.Theme().Border)
		dataArc(p, cx, cy, rad, rad-12, start, start+(end-start)*min(1, max(0, (d.value-lo)/(hi-lo))), dataPalette(node, i, d.color))
		p.Text(cx-rad*.4, cy-10, dataFmt(d.value), 20, p.Theme().Text)
		p.Text(cx-rad*.5, cy+28, d.label, 12, p.Theme().TextMuted)
		dataAddHit(st, r, ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, d.label+": "+dataFmt(d.value))
	}
}
func dataDrawFunnel(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	if len(m.series) == 0 {
		return
	}
	ds := append([]dataDatum(nil), m.series[0].points...) // ECharts funnel defaults to descending values.
	for i := 0; i < len(ds); i++ {
		for j := i + 1; j < len(ds); j++ {
			if ds[j].value > ds[i].value {
				ds[i], ds[j] = ds[j], ds[i]
			}
		}
	}
	hi := 0.0
	for _, d := range ds {
		if d.valid {
			hi = max(hi, d.value)
		}
	}
	if hi <= 0 {
		return
	}
	h := (r.H - 20) / float32(max(1, len(ds)))
	for i, d := range ds {
		if !d.valid {
			continue
		}
		top := r.W * .84 * float32(max(0, d.value)/hi)
		bottom := float32(0)
		if i+1 < len(ds) {
			bottom = r.W * .84 * float32(max(0, ds[i+1].value)/hi)
		}
		cy := r.Y + 10 + h*float32(i)
		cx := r.X + r.W/2
		pts := [][2]float32{{cx - top/2, cy}, {cx + top/2, cy}, {cx + bottom/2, cy + h - 2}, {cx - bottom/2, cy + h - 2}}
		dataPolygon(p, pts, dataPalette(node, i, d.color))
		label := d.label + ": " + dataFmt(d.value)
		p.Text(cx-min(top, bottom)/2+5, cy+h*.35, label, 12, p.Theme().Text)
		dataAddHit(st, r, ui.Rect{X: cx - top/2, Y: cy, W: top, H: h}, label)
	}
}
func dataDrawTree(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	if len(m.series) == 0 {
		return
	}
	var draw func([]dataDatum, ui.Rect, int)
	draw = func(ds []dataDatum, box ui.Rect, depth int) {
		sum := 0.0
		for _, d := range ds {
			if d.valid && d.value > 0 {
				sum += d.value
			}
		}
		if sum <= 0 {
			return
		}
		offset := float32(0)
		for i, d := range ds {
			if !d.valid || d.value <= 0 {
				continue
			}
			share := float32(d.value / sum)
			b := box
			if box.W >= box.H {
				b.X += offset
				b.W = box.W * share
				offset += b.W
			} else {
				b.Y += offset
				b.H = box.H * share
				offset += b.H
			}
			b.X += 1
			b.Y += 1
			b.W = max(0, b.W-2)
			b.H = max(0, b.H-2)
			col := dataPalette(node, i+depth, d.color)
			p.Fill(b, col.Alpha(.75), 2)
			label := d.label + ": " + dataFmt(d.value)
			if b.W > 45 && b.H > 20 {
				p.Text(b.X+4, b.Y+4, label, 11, p.Theme().Text)
			}
			dataAddHit(st, r, b, label)
			if len(d.children) > 0 && depth < 8 {
				child := b
				child.Y += 20
				child.H -= 20
				draw(d.children, child, depth+1)
			}
		}
	}
	draw(m.series[0].points, ui.Rect{X: r.X + 8, Y: r.Y + 8, W: r.W - 16, H: r.H - 16}, 0)
}
func dataDrawNetwork(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState, kind string) {
	names := []string{}
	if len(m.series) > 0 {
		for _, d := range m.series[0].points {
			if !dataHas(names, d.label) {
				names = append(names, d.label)
			}
		}
	}
	for _, l := range m.links {
		if !dataHas(names, l.source) {
			names = append(names, l.source)
		}
		if !dataHas(names, l.target) {
			names = append(names, l.target)
		}
	}
	if len(names) == 0 {
		return
	}
	positions := map[string][2]float32{}
	weights := map[string]float64{}
	degree := map[string]int{}
	for _, l := range m.links {
		weights[l.source] += l.value
		weights[l.target] += l.value
		degree[l.source]++
		degree[l.target]++
	}
	levels := map[string]int{}
	if kind == "sankey" {
		for iter := 0; iter < len(names); iter++ {
			changed := false
			for _, l := range m.links {
				if levels[l.target] <= levels[l.source] && levels[l.source] < len(names)-1 {
					levels[l.target] = levels[l.source] + 1
					changed = true
				}
			}
			if !changed {
				break
			}
		}
		maxLevel := 0
		for _, v := range levels {
			maxLevel = max(maxLevel, v)
		}
		counts, seen := map[int]int{}, map[int]int{}
		for _, name := range names {
			counts[levels[name]]++
		}
		for _, name := range names {
			lv := levels[name]
			positions[name] = [2]float32{r.X + 25 + (r.W-70)*float32(lv)/float32(max(1, maxLevel)), r.Y + 20 + (r.H-40)*(float32(seen[lv])+.5)/float32(counts[lv])}
			seen[lv]++
		}
	} else {
		for i, name := range names {
			a := 2 * math.Pi * float64(i) / float64(len(names))
			positions[name] = [2]float32{r.X + r.W/2 + (r.W*.36)*float32(math.Cos(a)), r.Y + r.H/2 + (r.H*.36)*float32(math.Sin(a))}
		}
	}
	maxWeight := 1.0
	for _, v := range weights {
		maxWeight = max(maxWeight, v)
	}
	for i, l := range m.links {
		a, b := positions[l.source], positions[l.target]
		width := float32(1.5)
		if kind == "sankey" {
			width = max(2, 22*float32(l.value/maxWeight))
		}
		p.Line(a[0]+6, a[1], b[0]-6, b[1], width, dataPalette(node, i, "").Alpha(.42))
		dataAddHit(st, r, ui.Rect{X: min(a[0], b[0]), Y: min(a[1], b[1]) - width/2, W: abs32(b[0] - a[0]), H: max(8, abs32(b[1]-a[1]))}, l.source+" → "+l.target+": "+dataFmt(l.value))
	}
	for i, name := range names {
		pt := positions[name]
		if kind == "sankey" {
			h := max(12, 40*float32(weights[name]/maxWeight))
			p.Fill(ui.Rect{X: pt[0] - 6, Y: pt[1] - h/2, W: 12, H: h}, dataPalette(node, i, ""), 2)
		} else {
			dataCircle(p, pt[0], pt[1], float32(8+min(12, degree[name]*2)), dataPalette(node, i, ""))
		}
		p.Text(pt[0]+10, pt[1]-7, name, 11, p.Theme().Text)
		dataAddHit(st, r, ui.Rect{X: pt[0] - 14, Y: pt[1] - 14, W: 28, H: 28}, name+" · 连接 "+fmt.Sprint(degree[name]))
	}
}
func dataDrawWords(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	if len(m.series) == 0 {
		return
	}
	ds := append([]dataDatum(nil), m.series[0].points...)
	for i := 0; i < len(ds); i++ {
		for j := i + 1; j < len(ds); j++ {
			if ds[j].value > ds[i].value {
				ds[i], ds[j] = ds[j], ds[i]
			}
		}
	}
	hi := 1.0
	for _, d := range ds {
		if d.valid {
			hi = max(hi, d.value)
		}
	}
	x, y, rowH := r.X+12, r.Y+12, float32(0)
	for i, d := range ds {
		if !d.valid || d.value < 0 {
			continue
		}
		size := float32(14 + 38*math.Sqrt(d.value/hi))
		w, h := p.MeasureText(r.W-24, ui.Span{Text: d.label, Size: size})
		if x+w > r.X+r.W-12 {
			x = r.X + 12
			y += rowH + 8
			rowH = 0
		}
		if y+h > r.Y+r.H-8 {
			break
		}
		p.Text(x, y, d.label, size, dataPalette(node, i, d.color))
		dataAddHit(st, r, ui.Rect{X: x, Y: y, W: w, H: h}, d.label+": "+dataFmt(d.value))
		x += w + 14
		rowH = max(rowH, h)
	}
}

// Whole-slice polar hits exclude the hole and the space beyond the outer arc.
func dataHitContains(h dataHit, x, y float32) bool {
	if h.outer <= 0 {
		return x >= h.x && x <= h.x+h.w && y >= h.y && y <= h.y+h.h
	}
	dx, dy := x-h.cx, y-h.cy
	distance := dx*dx + dy*dy
	if distance < h.inner*h.inner || distance > h.outer*h.outer {
		return false
	}
	angle := math.Mod(math.Atan2(float64(dy), float64(dx))-h.start+4*math.Pi, 2*math.Pi)
	return angle <= h.end-h.start+1e-9
}
