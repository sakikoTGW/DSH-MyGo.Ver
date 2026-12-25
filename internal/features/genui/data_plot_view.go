package genui

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

type dataPlotParam struct {
	key, name                                 string
	series                                    int
	initial, min, max, step, target, duration float64
	animated, loop                            bool
}

func dataPlotParams(node Node) []dataPlotParam {
	out := []dataPlotParam{}
	for si, raw := range dataArray(node.Any("series")) {
		if si >= 8 {
			break
		}
		for pi, entry := range dataArray(dataObject(raw)["params"]) {
			if pi >= 6 {
				break
			}
			p := dataObject(entry)
			name := dataString(p["name"])
			if len(name) != 1 || name[0] < 'a' || name[0] > 'z' || name == "x" {
				continue
			}
			lo, hi := dataN(p["min"], 0), dataN(p["max"], 10)
			if hi <= lo {
				hi = lo + 1
			}
			target, animated := dataNum(p["animateTo"])
			out = append(out, dataPlotParam{key: fmt.Sprintf("%d:%s", si, name), name: name, series: si, initial: dataN(p["value"], 1), min: lo, max: hi, step: max(0, dataN(p["step"], .1)), target: target, duration: max(0, dataN(p["durationMs"], 4000)), animated: animated, loop: dataBool(p["loop"])})
		}
	}
	return out
}

func dataPlotSample(node Node, st *dataPlotState, params []dataPlotParam) dataChartModel {
	m := dataChartModel{height: 280, numericX: true, explicitX: true, explicitY: true, xMin: st.xMin, xMax: st.xMax, yMin: st.yMin, yMax: st.yMax}
	for si, raw := range dataArray(node.Any("series")) {
		if si >= 8 {
			break
		}
		s := dataObject(raw)
		vars := map[string]float64{}
		for _, p := range params {
			if p.series == si {
				vars[p.name] = st.values[p.key]
			}
		}
		expr := dataString(s["expr"])
		label := dataString(s["label"])
		if label == "" {
			label = expr
		}
		fn, err := dataCompile(expr, vars)
		if err != nil {
			m.warnings = append(m.warnings, label+": "+err.Error())
			continue
		}
		kind := dataString(s["kind"])
		if kind != "area" && kind != "scatter" {
			kind = "line"
		}
		series := dataSeries{name: label, kind: kind, color: dataString(s["color"])}
		for i := 0; i <= 240; i++ {
			x := st.xMin + (st.xMax-st.xMin)*float64(i)/240
			y := fn(x)
			series.points = append(series.points, dataDatum{label: dataFmt(x), x: x, value: y, valid: !math.IsNaN(y) && !math.IsInf(y, 0)})
		}
		m.series = append(m.series, series)
	}
	return m
}

func dataPlotInitialize(st *dataPlotState, node Node, params []dataPlotParam) {
	st.xMin, st.xMax = dataN(node.Any("xMin"), -5), dataN(node.Any("xMax"), 5)
	if st.xMax <= st.xMin {
		st.xMax = st.xMin + 10
	}
	st.baseMin, st.baseMax = st.xMin, st.xMax
	for _, p := range params {
		st.values[p.key] = p.initial
		st.from[p.key] = p.initial
	}
	probe := dataPlotSample(node, st, params)
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range probe.series {
		for _, point := range s.points {
			if point.valid {
				lo, hi = min(lo, point.value), max(hi, point.value)
			}
		}
	}
	if math.IsInf(lo, 0) || math.IsInf(hi, 0) {
		lo, hi = -1, 1
	} else {
		if lo == hi {
			lo--
			hi++
		}
		pad := (hi - lo) * .08
		lo, hi = lo-pad, hi+pad
	}
	st.yMin, st.yMax = dataN(node.Any("yMin"), lo), dataN(node.Any("yMax"), hi)
	if st.yMax <= st.yMin {
		st.yMax = st.yMin + 2
	}
	st.initialized = true
}

func dataPlotAnimate(c *ui.Context, st *dataPlotState, params []dataPlotParam) bool {
	// PlotBlock chooses the first animateTo parameter, starts paused, and uses
	// easeOutCubic. Its Play button always starts a fresh declared-value cycle.
	for _, p := range params {
		if !p.animated {
			continue
		}
		if !st.playing {
			return true
		}
		if c.Preferences().ReduceMotion {
			st.values[p.key] = p.target
			st.playing, st.finished = false, true
			return true
		}
		st.elapsed = c.Now().Sub(st.began)
		progress := 1.0
		if p.duration > 0 {
			progress = min(1, max(0, float64(st.elapsed)/float64(time.Millisecond)/p.duration))
		}
		eased := 1 - math.Pow(1-progress, 3)
		// animateTo is an expression value, not a bounded slider position.
		st.values[p.key] = st.from[p.key] + (p.target-st.from[p.key])*eased
		if progress < 1 {
			c.AnimationFrame()
		} else if p.loop {
			st.values[p.key] = p.initial
			st.from[p.key] = p.initial
			st.elapsed = 0
			st.began = c.Now()
			c.AnimationFrame()
		} else {
			st.playing = false
			st.finished = true
		}
		return true
	}
	return false
}

func dataPlotInput(st *dataPlotState, ev ui.InputEvent) bool {
	plotWidth := max(20, st.width-72)
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		st.pressed = true
		st.moved = false
		st.dragX = ev.X
		st.dragMin, st.dragMax = st.xMin, st.xMax
		return true
	case ui.InputPointerMove:
		if !st.pressed {
			return false
		}
		dx := ev.X - st.dragX
		if abs32(dx) > 4 {
			st.moved = true
		}
		if st.moved {
			shift := float64(dx/plotWidth) * (st.dragMax - st.dragMin)
			st.xMin, st.xMax = st.dragMin-shift, st.dragMax-shift
		}
		return true
	case ui.InputPointerUp:
		if !st.pressed {
			return false
		}
		st.pressed = false
		if ev.Canceled {
			st.xMin, st.xMax = st.dragMin, st.dragMax
		}
		return true
	case ui.InputScroll:
		if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
			return false
		}
		factor := 1.15
		if ev.DY < 0 {
			factor = 1 / factor
		}
		dataPlotZoom(st, factor, ev.X)
		return true
	case ui.InputZoom:
		if ev.Scale <= 0 {
			return false
		}
		dataPlotZoom(st, 1/float64(ev.Scale), ev.X)
		return true
	}
	return false
}

func dataPlotZoom(st *dataPlotState, factor float64, x float32) {
	span := st.xMax - st.xMin
	fraction := min(1, max(0, float64((x-52)/max(20, st.width-72))))
	anchor := st.xMin + span*fraction
	next := min(1e12, max(1e-9, span*factor))
	st.xMin, st.xMax = anchor-next*fraction, anchor+next*(1-fraction)
}

func dataDrawPlot(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, chart *dataChartState) {
	plot := ui.Rect{X: r.X + 52, Y: r.Y + 15, W: max(20, r.W-72), H: max(20, r.H-50)}
	x := func(v float64) float32 { return plot.X + plot.W*float32((v-m.xMin)/(m.xMax-m.xMin)) }
	y := func(v float64) float32 { return plot.Y + plot.H*(1-float32((v-m.yMin)/(m.yMax-m.yMin))) }
	for i := 0; i <= 4; i++ {
		v := m.yMin + (m.yMax-m.yMin)*float64(i)/4
		yy := y(v)
		p.StrokePolyline([][2]float32{{plot.X, yy}, {plot.X + plot.W, yy}}, 1, p.Theme().Border.Alpha(.55))
		label := dataFmt(v)
		if len(label) > 7 {
			label = fmt.Sprintf("%.2g", v)
		}
		w, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
		p.Text(max(r.X+2, plot.X-10-w), yy-7, label, 12, p.Theme().TextMuted)
		v = m.xMin + (m.xMax-m.xMin)*float64(i)/4
		xx := x(v)
		label = dataFmt(v)
		if len(label) > 7 {
			label = fmt.Sprintf("%.2g", v)
		}
		w, _ = p.MeasureText(0, ui.Span{Text: label, Size: 12})
		p.Text(min(r.X+r.W-w-2, max(plot.X, xx-w/2)), plot.Y+plot.H+10, label, 12, p.Theme().TextMuted)
	}
	if m.yMin < 0 && m.yMax > 0 {
		p.Line(plot.X, y(0), plot.X+plot.W, y(0), 1, p.Theme().TextMuted.Alpha(.30))
	}
	p.Clip(plot, 0, func() {
		for si, s := range m.series {
			if chart.hidden[si] {
				continue
			}
			color := dataPalette(node, si, s.color)
			segment := [][2]float32{}
			flush := func() {
				if len(segment) == 0 {
					return
				}
				if s.kind == "area" {
					polygon := append([][2]float32{{segment[0][0], plot.Y + plot.H}}, segment...)
					polygon = append(polygon, [2]float32{segment[len(segment)-1][0], plot.Y + plot.H})
					dataPolygon(p, polygon, color.Alpha(.18))
				}
				if s.kind != "scatter" {
					p.StrokePolyline(segment, 2, color)
				}
				segment = nil
			}
			for _, point := range s.points {
				if !point.valid {
					flush()
					continue
				}
				xx, yy := x(point.x), y(point.value)
				// Keep extreme finite asymptotes from overflowing raster geometry.
				yy = min(plot.Y+plot.H*100, max(plot.Y-plot.H*100, yy))
				segment = append(segment, [2]float32{xx, yy})
				if s.kind == "scatter" {
					dataCircle(p, xx, yy, 2.6, color)
				}
				if yy >= plot.Y && yy <= plot.Y+plot.H {
					dataAddHit(chart, r, ui.Rect{X: xx - 5, Y: yy - 5, W: 10, H: 10}, s.name+" · x="+dataFmt(point.x)+" · y="+dataFmt(point.value))
				}
			}
			flush()
		}
	})
}

func dataPlotSurface(c *ui.Context, root ui.Element, node Node, opts Options, st *dataPlotState) {
	params := dataPlotParams(node)
	if !st.initialized {
		dataPlotInitialize(st, node, params)
	}
	hasAnimation := dataPlotAnimate(c, st, params)
	model := dataPlotSample(node, st, params)
	resetParams := func() {
		for _, p := range params {
			st.values[p.key] = p.initial
			st.from[p.key] = p.initial
		}
		st.playing, st.finished, st.elapsed = false, false, 0
	}
	parameter := func(p dataPlotParam, reset bool) {
		value := st.values[p.key]
		ui.Row(c).FillWidth().MinHeight(34).AlignItems(ui.Center).Gap(8).Children(func() {
			dataText(c, p.name+" = "+dataFmt(math.Floor(value*100+.5)/100), opts).FontSize(13 * opts.scale()).Width(76 * opts.scale()).NoWrap()
			v := ui.Local(root, "parameter:"+p.key, func() float64 { return value })
			*v = value
			slider := ui.Slider(c, v, p.min, p.max).Label("参数 " + p.name).Tooltip(fmt.Sprintf("系列 %d · %s … %s", p.series+1, dataFmt(p.min), dataFmt(p.max))).Grow(1).Basis(0).Disabled(opts.Disabled)
			designSliderInput(c, slider, v, p.min, p.max, 0, func() {
				n := *v
				if p.step > 0 {
					n = p.min + math.Round((n-p.min)/p.step)*p.step
				}
				st.values[p.key] = min(p.max, max(p.min, n))
			})
			if reset {
				controlsButtonLook(c, "重置", "ghost").FontWeight(450).TextColor(c.Theme().TextMuted).Label("重置参数").Tooltip("恢复全部参数").Disabled(opts.Disabled).OnClick(resetParams)
			}
		})
	}
	dataTitle(c, node, opts)
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(4).Children(func() {
		for i, s := range model.series[:min(2, len(model.series))] {
			i, s := i, s
			color := dataPalette(node, i, s.color)
			if st.chart.hidden[i] {
				color = c.Theme().TextMuted
			}
			controlsButtonLook(c, "", "ghost").Label("切换系列 "+s.name).Tooltip("显示或隐藏 "+s.name).Padding(6, 8).Disabled(opts.Disabled).OnClick(func() { st.chart.hidden[i] = !st.chart.hidden[i] }).Children(func() {
				ui.Box(c).Size(12, 16).Draw(func(p *ui.Painter, r ui.Rect) {
					box := ui.Rect{X: r.X + 2, Y: r.Y + 4, W: 8, H: 8}
					if st.chart.hidden[i] {
						p.Stroke(box, color, 4, 1.5)
					} else {
						p.Fill(box, color, 4)
					}
				})
				ui.Text(c, s.name).FontSize(13 * opts.scale()).TextColor(color).NoWrap()
			})
		}
		if len(model.series) > 2 {
			controlsButtonLook(c, fmt.Sprintf("曲线 (%d)", len(model.series)), "ghost").Label("全部函数曲线").Disabled(opts.Disabled).PopoverMenuButton(func(m *ui.Menu) {
				for i, s := range model.series {
					if m.Item(s.name).Checked(!st.chart.hidden[i]).Chosen() {
						st.chart.hidden[i] = !st.chart.hidden[i]
					}
				}
			})
		}
		if hasAnimation {
			label := "播放动画"
			if st.playing {
				label = "暂停动画"
			}
			controlsButtonLook(c, label, "ghost").TextColor(c.Theme().Accent).Disabled(opts.Disabled).OnClick(func() {
				if st.playing {
					st.elapsed = c.Now().Sub(st.began)
					st.playing = false
				} else {
					for _, p := range params {
						if p.animated {
							st.from[p.key], st.values[p.key] = p.initial, p.initial
							break
						}
					}
					st.elapsed, st.began, st.playing, st.finished = 0, c.Now(), true, false
				}
			})
		}
		ui.Box(c).Grow(1).MinWidth(8)
		controlsButtonLook(c, "视图", "ghost").FontWeight(500).TextColor(c.Theme().TextMuted).
			Border(1, c.Theme().Border).Background(c.Theme().Surface).Radius(8).Label("函数视图选项").Tooltip("缩放与操作方式").Disabled(opts.Disabled).PopoverMenuButton(func(m *ui.Menu) {
			if m.Item("放大横轴").Chosen() {
				dataPlotZoom(st, 1/1.5, st.width/2)
			}
			if m.Item("缩小横轴").Chosen() {
				dataPlotZoom(st, 1.5, st.width/2)
			}
			if m.Item("重置视图").Chosen() {
				st.xMin, st.xMax = st.baseMin, st.baseMax
			}
			m.Separator()
			m.Item(fmt.Sprintf("横轴 %s … %s · 纵轴 %s … %s", dataFmt(st.xMin), dataFmt(st.xMax), dataFmt(st.yMin), dataFmt(st.yMax))).Disabled(true)
			m.Item("拖动平移 · Ctrl/⌘ 滚轮缩放").Disabled(true)
		})
		if math.Abs(st.xMin-st.baseMin)+math.Abs(st.xMax-st.baseMax) > 1e-8 {
			controlsButtonLook(c, "重置视图", "ghost").TextColor(c.Theme().Accent).Disabled(opts.Disabled).OnClick(func() { st.xMin, st.xMax = st.baseMin, st.baseMax })
		}
		if len(params) > 2 {
			open := ui.Local(root, "plot:parameters-open", func() bool { return false })
			trigger := controlsButtonLook(c, fmt.Sprintf("其余参数 (%d)", len(params)-2), "ghost").Label("更多函数参数").Disabled(opts.Disabled).OnClick(func() { *open = !*open })
			ui.PopoverBase(c, trigger, open, func(panel ui.Element) {
				windowWidth, windowHeight := c.Size()
				panel.Column().Width(min(360, max(180, windowWidth-32))).Padding(12).Gap(8).Radius(14).Border(0, ui.Transparent).Background(c.Theme().Surface).BackdropBlur(16).Shadow(0, 8, 28, 0, ui.RGBA(30, 48, 76, .14)).AttachEdgeMargin(12).Children(func() {
					ui.Scroll(c).FillWidth().Height(min(320, max(100, windowHeight*.55))).Children(func() {
						ui.Column(c).FillWidth().Gap(8).Children(func() {
							for _, p := range params[2:] {
								parameter(p, false)
							}
						})
					})
				})
			})
		}
	})
	for i, p := range params[:min(2, len(params))] {
		parameter(p, i == 0)
	}
	if st.playing {
		progress := 0.0
		for _, p := range params {
			if p.animated {
				if p.duration > 0 {
					progress = min(1, max(0, float64(st.elapsed)/float64(time.Millisecond)/p.duration))
				}
				break
			}
		}
		ui.Box(c).FillWidth().Height(3).Label("动画进度").Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, p.Theme().Accent.Alpha(.10), 2)
			r.W *= float32(progress)
			p.Fill(r, p.Theme().Accent, 2)
		})
	}
	for _, warning := range model.warnings {
		dataText(c, warning, opts).TextColor(c.Theme().Danger)
	}
	plotHeight := float32(280)
	if len(params) > 1 {
		plotHeight = 248
	}
	area := ui.Box(c).FillWidth().Height(plotHeight * opts.scale()).Label("原生数据图").Description("函数图：拖动平移横轴，Ctrl/⌘ 滚轮或触控板手势缩放；纵轴保持初始范围。")
	area.HandleInput(func(ev ui.InputEvent) bool {
		if opts.Disabled {
			return false
		}
		if dataPlotInput(st, ev) {
			c.AnimationFrame()
			return true
		}
		if ev.Kind == ui.InputPointerMove {
			old := st.chart.tip
			st.chart.tip = ""
			for _, hit := range st.chart.hits {
				if dataHitContains(hit, ev.X, ev.Y) {
					st.chart.tip = hit.label
					break
				}
			}
			if old != st.chart.tip {
				c.AnimationFrame()
			}
		}
		return false
	})
	area.Draw(func(p *ui.Painter, r ui.Rect) {
		st.width = r.W
		st.chart.hits = st.chart.hits[:0]
		dataDrawPlot(p, r, node, model, &st.chart)
	})
	if st.chart.tip != "" {
		dataText(c, st.chart.tip, opts).FontSize(13 * opts.scale()).TextColor(c.Theme().Text)
	}
}
