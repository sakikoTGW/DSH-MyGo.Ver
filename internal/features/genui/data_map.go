package genui

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

type dataLocation struct {
	id, label, description string
	lon, lat               float64
}
type dataRoute struct {
	id, label string
	points    [][2]float64
}
type dataMapState struct {
	cx, cy, zoom   float64
	initialized    bool
	width, height  float32
	pressed, moved bool
	px, py         float32
	selected       string
	markers        []dataMapMarker
	tileStatus     string
	tileFailed     bool
}
type dataMapMarker struct {
	id   string
	x, y float32
}

func dataCoordinate(raw any) (lon, lat float64, ok bool) {
	a := dataArray(raw)
	if len(a) != 2 {
		return
	}
	for _, v := range a {
		switch v.(type) {
		case string, map[string]any:
			return 0, 0, false
		}
	}
	lon, lok := dataNum(a[0])
	lat, aok := dataNum(a[1])
	return lon, lat, lok && aok && lon >= -180 && lon <= 180 && lat >= -90 && lat <= 90
}
func dataMercator(lon, lat float64) (float64, float64) {
	lat = min(85.05112878, max(-85.05112878, lat))
	phi := lat * math.Pi / 180
	return (lon + 180) / 360, (1 - math.Log(math.Tan(phi)+1/math.Cos(phi))/math.Pi) / 2
}
func dataUnproject(x, y float64) (float64, float64) {
	x = x - math.Floor(x)
	return x*360 - 180, math.Atan(math.Sinh(math.Pi*(1-2*y))) * 180 / math.Pi
}
func dataMapWorld(st *dataMapState, lon, lat float64) (float32, float32) {
	x, y := dataMercator(lon, lat)
	dx := x - st.cx
	if dx > .5 {
		dx--
	}
	if dx < -.5 {
		dx++
	}
	size := 256 * math.Exp2(st.zoom)
	return st.width/2 + float32(dx*size), st.height/2 + float32((y-st.cy)*size)
}
func dataMapZoom(st *dataMapState, delta float64, x, y float32) {
	old := 256 * math.Exp2(st.zoom)
	zoom := min(20, max(0, st.zoom+delta))
	next := 256 * math.Exp2(zoom)
	st.cx += float64(x-st.width/2) * (1/old - 1/next)
	st.cy += float64(y-st.height/2) * (1/old - 1/next)
	st.cx = st.cx - math.Floor(st.cx)
	st.cy = min(1, max(0, st.cy))
	st.zoom = zoom
}
func dataMapLocations(node Node) ([]dataLocation, []dataRoute, int) {
	locations := []dataLocation{}
	routes := []dataRoute{}
	invalid := 0
	seen := map[string]bool{}
	for i, raw := range dataArray(node.Any("locations")) {
		if i >= 50 {
			invalid++
			continue
		}
		m := dataObject(raw)
		lon, lat, ok := dataCoordinate(m["coordinates"])
		id, idOK := dataMapID(m["id"])
		label, labelOK := dataMapLabel(m["label"])
		if !ok || !dataMapProjectable(lat) || !idOK || !labelOK || seen[id] {
			invalid++
			continue
		}
		seen[id] = true
		locations = append(locations, dataLocation{id, label, dataString(m["description"]), lon, lat})
	}
	seen = map[string]bool{}
	for i, raw := range dataArray(node.Any("routes")) {
		m := dataObject(raw)
		id, idOK := dataMapID(m["id"])
		label, labelOK := dataMapLabel(m["label"])
		coords := dataArray(m["coordinates"])
		if i >= 8 || !idOK || !labelOK || seen[id] || len(coords) < 2 || len(coords) > 500 {
			invalid++
			continue
		}
		route := dataRoute{id: id, label: label}
		valid := true
		for _, coord := range coords {
			lon, lat, ok := dataCoordinate(coord)
			if !ok || !dataMapProjectable(lat) {
				valid = false
				break
			}
			route.points = append(route.points, [2]float64{lon, lat})
		}
		if !valid {
			invalid++
			continue
		}
		seen[id] = true
		routes = append(routes, route)
	}
	return locations, routes, invalid
}
func dataMapWheel(st *dataMapState, ev ui.InputEvent) bool {
	if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
		return false
	}
	dataMapZoom(st, -float64(ev.DY)/180, ev.X, ev.Y)
	return true
}

func dataMap(c *ui.Context, node Node, opts Options) ui.Element {
	root := dataRoot(c, node).Gap(8)
	locations, routes, invalid := dataMapLocations(node)
	st := ui.Local(root, "map-camera", func() dataMapState {
		return dataMapState{cx: .5, cy: .5, zoom: 1, selected: node.String("selected")}
	})
	if node.String("id") != "" && opts.State != nil {
		st.selected = dataString(opts.State.value(node.String("id"), st.selected))
	}
	validSelection := st.selected == ""
	for _, l := range locations {
		if l.id == st.selected {
			validSelection = true
		}
	}
	if !validSelection {
		st.selected = ""
		if opts.State != nil && node.String("id") != "" {
			opts.State.set(node.String("id"), "")
		}
	}
	choose := func(id string) {
		if opts.Disabled {
			return
		}
		st.selected = id
		for _, location := range locations {
			if location.id == id {
				st.cx, st.cy = dataMercator(location.lon, location.lat)
				break
			}
		}
		dataChange(opts, node.String("id"), id)
	}
	tiles := dataMapDefaultTiles()
	root.Children(func() {
		dataTitle(c, node, opts)
		ui.Row(c).FillWidth().Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
			for _, step := range []int{1, -1} {
				step := step
				label := "放大"
				if step < 0 {
					label = "缩小"
				}
				controlsButtonLook(c, "", "ghost").Label(label).Tooltip(label).Size(34, 34).Padding(8).Disabled(opts.Disabled).OnClick(func() { dataMapZoom(st, float64(step), st.width/2, st.height/2) }).Children(func() {
					ui.Box(c).Size(16, 16).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Line(r.X+3, r.Y+8, r.X+13, r.Y+8, 1.5, p.Theme().Text)
						if step > 0 {
							p.Line(r.X+8, r.Y+3, r.X+8, r.Y+13, 1.5, p.Theme().Text)
						}
					})
				})
			}
			if len(locations) <= 3 {
				for _, l := range locations {
					l := l
					button := controlsButtonLook(c, l.label, "ghost").FontWeight(450).Label("选择地点 " + l.label).Disabled(opts.Disabled).OnClick(func() { choose(l.id) })
					if st.selected == l.id {
						button.TextColor(c.Theme().Accent).Background(c.Theme().Accent.Alpha(.10))
					}
				}
			} else {
				label := fmt.Sprintf("地点 (%d)", len(locations))
				for _, l := range locations {
					if st.selected == l.id {
						label = l.label
					}
				}
				controlsButtonLook(c, label, "ghost").FontWeight(450).Label("选择地图地点").TextColor(c.Theme().Accent).Disabled(opts.Disabled).PopoverMenuButton(func(m *ui.Menu) {
					for _, l := range locations {
						if m.Item(l.label).Checked(st.selected == l.id).Chosen() {
							choose(l.id)
						}
					}
				})
			}
			infoOpen := ui.Local(root, "map:information", func() bool { return false })
			trigger := controlsButtonLook(c, "更多", "ghost").FontWeight(450).TextColor(c.Theme().TextMuted).Label("地图选项").Tooltip("重置、清除与地图信息").OnClick(func() { *infoOpen = !*infoOpen })
			ui.PopoverBase(c, trigger, infoOpen, func(panel ui.Element) {
				windowWidth, windowHeight := c.Size()
				panel.Column().Width(min(340, max(180, windowWidth-32))).Padding(12).Gap(8).Radius(14).Border(0, ui.Transparent).Background(c.Theme().Surface).BackdropBlur(16).Shadow(0, 8, 28, 0, ui.RGBA(30, 48, 76, .14)).AttachEdgeMargin(12).Children(func() {
					ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
						controlsButtonLook(c, "重置地图", "ghost").FontWeight(450).Disabled(opts.Disabled).OnClick(func() { dataMapReset(st, node, locations, routes); *infoOpen = false })
						controlsButtonLook(c, "清除地点", "ghost").FontWeight(450).Disabled(opts.Disabled || st.selected == "").OnClick(func() { choose(""); *infoOpen = false })
					})
					dataText(c, "地图信息", opts).FontSize(13 * opts.scale()).Bold()
					ui.Scroll(c).FillWidth().Height(min(260, max(100, windowHeight*.5-52))).Children(func() {
						ui.Column(c).FillWidth().Gap(8).Children(func() {
							lon, lat := dataUnproject(st.cx, st.cy)
							dataText(c, fmt.Sprintf("中心 %.5f, %.5f · 缩放 %.2f", lon, lat, st.zoom), opts).TextColor(c.Theme().TextMuted)
							dataText(c, "拖动平移 · Ctrl/⌘ 滚轮或双指缩放", opts).TextColor(c.Theme().TextMuted)
							status := st.tileStatus
							if status == "" {
								status = "底图正在加载"
							}
							color := c.Theme().TextMuted
							if st.tileFailed {
								color = c.Theme().Danger
							}
							dataText(c, status, opts).TextColor(color)
							if tiles.template == dataMapTileURL {
								ui.Link(c, "© OpenStreetMap contributors · 版权与许可", "https://www.openstreetmap.org/copyright").FontSize(12 * opts.scale())
							}
							for _, l := range locations {
								dataText(c, l.label, opts).FontSize(13 * opts.scale()).Bold()
								if l.description != "" {
									dataText(c, l.description, opts)
								}
								dataText(c, fmt.Sprintf("%.6f, %.6f", l.lon, l.lat), opts).Selectable().TextColor(c.Theme().TextMuted)
							}
							for _, route := range routes {
								dataText(c, route.label+" · "+fmt.Sprint(len(route.points))+" 个坐标", opts)
							}
						})
					})
				})
			})
		})
		h := float32(min(640, max(200, dataN(node.Any("height"), 320))))
		area := ui.Box(c).FillWidth().Height(h * opts.scale()).Label("地图画布").Description("Web Mercator 真实瓦片地图；拖动平移，Ctrl/⌘ 滚轮缩放，点击地点选择。需联网加载未缓存底图。")
		area.HandleInput(func(ev ui.InputEvent) bool {
			if opts.Disabled {
				return false
			}
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				st.pressed = true
				st.moved = false
				st.px, st.py = ev.X, ev.Y
				return true
			case ui.InputPointerMove:
				if !st.pressed {
					return false
				}
				dx, dy := ev.X-st.px, ev.Y-st.py
				if abs32(dx)+abs32(dy) > 1 {
					st.moved = true
				}
				size := 256 * math.Exp2(st.zoom)
				st.cx -= float64(dx) / size
				st.cy -= float64(dy) / size
				st.cx = st.cx - math.Floor(st.cx)
				st.cy = min(1, max(0, st.cy))
				st.px, st.py = ev.X, ev.Y
				c.AnimationFrame()
				return true
			case ui.InputPointerUp:
				if !st.pressed {
					return false
				}
				st.pressed = false
				if !st.moved && !ev.Canceled {
					best := ""
					distance := float32(18 * 18)
					for _, mark := range st.markers {
						d := (mark.x-ev.X)*(mark.x-ev.X) + (mark.y-ev.Y)*(mark.y-ev.Y)
						if d < distance {
							best = mark.id
							distance = d
						}
					}
					if best != "" {
						choose(best)
					}
				}
				c.AnimationFrame()
				return true
			case ui.InputScroll:
				if !dataMapWheel(st, ev) {
					return false
				}
				c.AnimationFrame()
				return true
			case ui.InputZoom:
				if ev.Scale > 0 {
					dataMapZoom(st, math.Log2(float64(ev.Scale)), ev.X, ev.Y)
					c.AnimationFrame()
				}
				return true
			}
			return false
		})
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			st.width, st.height = r.W, r.H
			if !st.initialized {
				dataMapReset(st, node, locations, routes)
				st.initialized = true
				c.AnimationFrame()
			}
			st.markers = st.markers[:0]
			p.Clip(r, 0, func() {
				p.Fill(r, p.Theme().Surface, 0)
				dataMapDrawTiles(c, p, r, st, tiles)
				for i, route := range routes {
					pts := dataMapRoutePixels(st, route)
					for j := range pts {
						pts[j][0] += r.X
						pts[j][1] += r.Y
					}
					p.StrokePolyline(pts, 3, dataColor("", i))
				}
				for i, l := range locations {
					x, y := dataMapWorld(st, l.lon, l.lat)
					if x < -20 || x > r.W+20 || y < -20 || y > r.H+20 {
						continue
					}
					st.markers = append(st.markers, dataMapMarker{l.id, x, y})
					col := dataColor("", i)
					radius := float32(6)
					if st.selected == l.id {
						radius = 9
						dataCircle(p, r.X+x, r.Y+y, 16, col.Alpha(.16))
						p.Stroke(ui.Rect{X: r.X + x - 12, Y: r.Y + y - 12, W: 24, H: 24}, p.Theme().Surface, 12, 2)
					}
					dataCircle(p, r.X+x, r.Y+y, radius, col)
					label := l.label
					labelWidth, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
					for labelWidth > r.W-28 && len([]rune(label)) > 2 {
						runes := []rune(label)
						label = string(runes[:len(runes)-2]) + "…"
						labelWidth, _ = p.MeasureText(0, ui.Span{Text: label, Size: 12})
					}
					labelX := min(r.X+r.W-labelWidth-12, max(r.X+4, r.X+x+12))
					labelY := min(r.Y+r.H-46, max(r.Y+4, r.Y+y-12))
					p.Fill(ui.Rect{X: labelX, Y: labelY, W: labelWidth + 8, H: 22}, p.Theme().Surface, 6)
					p.Text(labelX+4, labelY+4, label, 12, p.Theme().Text)
				}
				attribution := tiles.attribution
				width, _ := p.MeasureText(0, ui.Span{Text: attribution, Size: 11})
				p.Fill(ui.Rect{X: r.X + 4, Y: r.Y + r.H - 22, W: min(r.W-8, width+12), H: 20}, ui.RGB(255, 255, 255), 2)
				p.Text(r.X+10, r.Y+r.H-19, attribution, 11, ui.RGB(35, 45, 55))
			})
		})
		if st.tileFailed {
			dataText(c, st.tileStatus, opts).MaxLines(2).Tooltip(st.tileStatus).TextColor(c.Theme().Warning)
		}
		if invalid > 0 {
			dataText(c, fmt.Sprintf("忽略 %d 项无效、重复、超限或极区地图数据", invalid), opts).TextColor(c.Theme().Warning)
		}
		if len(locations) == 0 && len(routes) == 0 {
			dataText(c, "无地点", opts).TextColor(c.Theme().TextMuted)
		}
	})
	return root
}
