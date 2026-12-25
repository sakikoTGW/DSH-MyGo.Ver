package genui

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

type advancedVec3 struct{ X, Y, Z float64 }

func (a advancedVec3) add(b advancedVec3) advancedVec3 {
	return advancedVec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z}
}
func (a advancedVec3) sub(b advancedVec3) advancedVec3 {
	return advancedVec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z}
}
func (a advancedVec3) mul(v float64) advancedVec3 { return advancedVec3{a.X * v, a.Y * v, a.Z * v} }
func (a advancedVec3) dot(b advancedVec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a advancedVec3) cross(b advancedVec3) advancedVec3 {
	return advancedVec3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X}
}
func (a advancedVec3) unit() advancedVec3 {
	length := math.Sqrt(a.dot(a))
	if length < 1e-10 {
		return advancedVec3{}
	}
	return a.mul(1 / length)
}

type advancedTriangle struct {
	A, B, C advancedVec3
	Color   ui.Color
}
type advancedOrbit struct {
	Theta, Phi, Radius   float64
	Dragging             bool
	X, Y                 float32
	StartTheta, StartPhi float64
}

func advancedDefaultOrbit() advancedOrbit { return advancedOrbit{Theta: .8, Phi: .6, Radius: 5.5} }

func advancedScene(c *ui.Context, n Node, o Options) ui.Element {
	box := ui.Column(c).FillWidth().Gap(12 * o.scale())
	orbit := ui.Local(box, "orbit", advancedDefaultOrbit)
	lightViewport := ui.Local(box, "light-viewport", func() bool { return false })
	showGrid := ui.Local(box, "show-grid", func() bool { return true })
	showHelp := ui.Local(box, "show-help", func() bool { return false })
	// The immutable author geometry is cached independently from camera changes.
	type geometry struct {
		Source      string
		Triangles   []advancedTriangle
		Tree        *advancedSceneBSP
		Unsupported []string
	}
	geom := ui.Local(box, "geometry", func() geometry { return geometry{} })
	source := fmt.Sprint(n.Fields)
	if geom.Source != source {
		geom.Source = source
		geom.Triangles = nil
		geom.Unsupported = nil
		for i, mesh := range n.Objects("meshes") {
			if i >= 50 {
				geom.Unsupported = append(geom.Unsupported, "超过 50 个网格的部分")
				break
			}
			triangles, ok := advancedMesh(mesh, c.Theme().Accent)
			if !ok {
				geom.Unsupported = append(geom.Unsupported, mesh.String("shape"))
				continue
			}
			geom.Triangles = append(geom.Triangles, triangles...)
		}
		geom.Tree = advancedSceneTree(geom.Triangles, true)
	}
	box.Children(func() {
		advancedTitle(c, n.String("title"), o)
		bg := advancedColor(n.String("background"), c.Theme().Background)
		if *lightViewport {
			bg = c.Theme().Background
		}
		ui.Box(c).FillWidth().Height(280 * o.scale()).Radius(14 * o.scale()).Background(bg).Clip().Children(func() {
			canvas := ui.Box(c).FillWidth().Height(240*o.scale()).Margin(40*o.scale(), 0, 0, 0).Label("3D 场景：拖动旋转，滚轮缩放").Focusable().Disabled(o.State == nil || o.Disabled)
			canvas.HandleInput(func(ev ui.InputEvent) bool {
				switch ev.Kind {
				case ui.InputPointerDown:
					if ev.Button != 0 {
						return false
					}
					orbit.Dragging = true
					orbit.X, orbit.Y = ev.X, ev.Y
					orbit.StartTheta, orbit.StartPhi = orbit.Theta, orbit.Phi
					return true
				case ui.InputPointerMove:
					if !orbit.Dragging {
						return false
					}
					orbit.Theta += float64(ev.X-orbit.X) * .01
					orbit.Phi = max(.1, min(math.Pi-.1, orbit.Phi-float64(ev.Y-orbit.Y)*.01))
					orbit.X, orbit.Y = ev.X, ev.Y
					return true
				case ui.InputPointerUp:
					if !orbit.Dragging {
						return false
					}
					orbit.Dragging = false
					if ev.Canceled {
						orbit.Theta, orbit.Phi = orbit.StartTheta, orbit.StartPhi
					}
					return true
				case ui.InputScroll:
					orbit.Radius = max(2.5, min(14, orbit.Radius+float64(ev.DY)*.005))
					return true
				case ui.InputZoom:
					if ev.Scale > 0 {
						orbit.Radius = max(2.5, min(14, orbit.Radius/float64(ev.Scale)))
					}
					return true
				case ui.InputKeyDown:
					switch ev.Key {
					case ui.KeyLeft:
						orbit.Theta -= .1
					case ui.KeyRight:
						orbit.Theta += .1
					case ui.KeyUp:
						orbit.Phi = max(.1, orbit.Phi-.1)
					case ui.KeyDown:
						orbit.Phi = min(math.Pi-.1, orbit.Phi+.1)
					case ui.KeyHome:
						*orbit = advancedDefaultOrbit()
					default:
						return false
					}
					return true
				}
				return false
			})
			canvas.Draw(func(p *ui.Painter, r ui.Rect) {
				grid := c.Theme().Border
				if int(bg.R)+int(bg.G)+int(bg.B) < 384 {
					grid = c.Theme().TextMuted
				}
				if !*showGrid {
					grid = ui.Transparent
				}
				p.Clip(r, 0, func() {
					advancedDrawSceneTree(p, r, geom.Tree, *orbit, advancedNumber(n, "ambient", .8), grid)
				})
			})
			advancedToolbar(c, o).Children(func() {
				if controlsButtonLook(c, "重置视角", "ghost").MinHeight(30*o.scale()).Padding(6*o.scale(), 10*o.scale()).Disabled(o.State == nil || o.Disabled).Clicked() {
					*orbit = advancedDefaultOrbit()
				}
				controlsButtonLook(c, "工具", "ghost").Label("3D 工具").Tooltip("缩放、网格与操作帮助").MinHeight(30*o.scale()).Padding(6*o.scale(), 10*o.scale()).Disabled(o.State == nil || o.Disabled).PopoverMenuButton(func(m *ui.Menu) {
					if m.Item("放大 3D").Disabled(orbit.Radius <= 2.5).Chosen() {
						orbit.Radius = max(2.5, orbit.Radius-.5)
					}
					if m.Item("缩小 3D").Disabled(orbit.Radius >= 14).Chosen() {
						orbit.Radius = min(14, orbit.Radius+.5)
					}
					m.Separator()
					if m.Item("显示网格").Checked(*showGrid).Chosen() {
						*showGrid = !*showGrid
					}
					if m.Item("浅色视口").Checked(*lightViewport).Chosen() {
						*lightViewport = !*lightViewport
					}
					if m.Item("操作帮助").Checked(*showHelp).Chosen() {
						*showHelp = !*showHelp
					}
				}, advancedMenuLook(c, o))
			})
		})
		if *showHelp {
			ui.Text(c, "拖动旋转 · 滚轮或双指缩放 · 方向键旋转 · Home 重置").FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted).Wrap()
		}
		for _, missing := range geom.Unsupported {
			advancedError(c, "3D 未绘制："+missing, o)
		}
		if len(geom.Triangles) == 0 {
			advancedError(c, "场景没有可绘制网格", o)
		}
	})
	return box
}

func advancedTriple(value any, fallback advancedVec3) advancedVec3 {
	if list, ok := value.([]any); ok && len(list) >= 3 {
		values := [3]float64{fallback.X, fallback.Y, fallback.Z}
		for i := range 3 {
			if v, ok := list[i].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
				values[i] = max(-1000, min(1000, v))
			}
		}
		return advancedVec3{values[0], values[1], values[2]}
	}
	if number, ok := value.(float64); ok && !math.IsNaN(number) && !math.IsInf(number, 0) {
		number = max(-1000, min(1000, number))
		return advancedVec3{number, number, number}
	}
	return fallback
}
func advancedRotate(v, r advancedVec3) advancedVec3 {
	// THREE's default XYZ Euler matrix is Rx*Ry*Rz, applied right to left.
	sx, cx := math.Sincos(r.X)
	sy, cy := math.Sincos(r.Y)
	sz, cz := math.Sincos(r.Z)
	v = advancedVec3{v.X*cz - v.Y*sz, v.X*sz + v.Y*cz, v.Z}
	v = advancedVec3{v.X*cy + v.Z*sy, v.Y, -v.X*sy + v.Z*cy}
	return advancedVec3{v.X, v.Y*cx - v.Z*sx, v.Y*sx + v.Z*cx}
}
func advancedMesh(n Node, fallback ui.Color) ([]advancedTriangle, bool) {
	size := advancedTriple(n.Any("size"), advancedVec3{1, 1, 1})
	scale := advancedTriple(n.Any("scale"), advancedVec3{1, 1, 1})
	position := advancedTriple(n.Any("position"), advancedVec3{})
	rotation := advancedTriple(n.Any("rotation"), advancedVec3{})
	color := advancedColor(n.String("color"), fallback)
	transform := func(v advancedVec3) advancedVec3 {
		return advancedRotate(advancedVec3{v.X * scale.X, v.Y * scale.Y, v.Z * scale.Z}, rotation).add(position)
	}
	var triangles []advancedTriangle
	triangle := func(a, b, c advancedVec3) {
		triangles = append(triangles, advancedTriangle{transform(a), transform(b), transform(c), color})
	}
	quad := func(a, b, c, d advancedVec3) { triangle(a, b, c); triangle(a, c, d) }
	switch n.String("shape") {
	case "box":
		x, y, z := size.X/2, size.Y/2, size.Z/2
		v := []advancedVec3{{-x, -y, -z}, {x, -y, -z}, {x, y, -z}, {-x, y, -z}, {-x, -y, z}, {x, -y, z}, {x, y, z}, {-x, y, z}}
		for _, f := range [][4]int{{4, 5, 6, 7}, {1, 0, 3, 2}, {0, 4, 7, 3}, {5, 1, 2, 6}, {7, 6, 2, 3}, {0, 1, 5, 4}} {
			quad(v[f[0]], v[f[1]], v[f[2]], v[f[3]])
		}
	case "sphere":
		radius := size.X
		point := func(lat, lon float64) advancedVec3 {
			return advancedVec3{radius * math.Sin(lat) * math.Cos(lon), radius * math.Cos(lat), radius * math.Sin(lat) * math.Sin(lon)}
		}
		for y := 0; y < 24; y++ {
			for x := 0; x < 32; x++ {
				a, b := float64(y)*math.Pi/24, float64(y+1)*math.Pi/24
				c, d := float64(x)*2*math.Pi/32, float64(x+1)*2*math.Pi/32
				quad(point(a, c), point(a, d), point(b, d), point(b, c))
			}
		}
	case "cylinder", "cone":
		radius, height := size.X, size.Y
		if _, ok := n.Any("size").([]any); !ok {
			height = radius * 2
		}
		topRadius := radius
		if n.String("shape") == "cone" {
			topRadius = 0
		}
		for i := 0; i < 32; i++ {
			a, b := float64(i)*2*math.Pi/32, float64(i+1)*2*math.Pi/32
			v1, v2 := advancedVec3{radius * math.Cos(a), -height / 2, radius * math.Sin(a)}, advancedVec3{radius * math.Cos(b), -height / 2, radius * math.Sin(b)}
			v3, v4 := advancedVec3{topRadius * math.Cos(b), height / 2, topRadius * math.Sin(b)}, advancedVec3{topRadius * math.Cos(a), height / 2, topRadius * math.Sin(a)}
			quad(v1, v4, v3, v2)
			triangle(advancedVec3{Y: -height / 2}, v1, v2)
			if topRadius != 0 {
				triangle(advancedVec3{Y: height / 2}, v3, v4)
			}
		}
	case "torus":
		radius, tube := size.X, size.Y
		if _, ok := n.Any("size").([]any); !ok {
			tube = radius * .4
		}
		point := func(u, v float64) advancedVec3 {
			return advancedVec3{(radius + tube*math.Cos(v)) * math.Cos(u), (radius + tube*math.Cos(v)) * math.Sin(u), tube * math.Sin(v)}
		}
		for i := 0; i < 48; i++ {
			for j := 0; j < 16; j++ {
				a, b := float64(i)*2*math.Pi/48, float64(i+1)*2*math.Pi/48
				c, d := float64(j)*2*math.Pi/16, float64(j+1)*2*math.Pi/16
				quad(point(a, c), point(b, c), point(b, d), point(a, d))
			}
		}
	default:
		return nil, false
	}
	return triangles, true
}
