package genui

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// Lighting stays attached to its original triangle when the BSP cuts a face.
// It never supplies partition planes, camera clipping or visibility decisions.
type advancedSceneShading struct {
	Vertices [3]advancedVec3
	Normals  [3]advancedVec3
}

func advancedSceneSmoothLighting(polygons []advancedScenePolygon) {
	type vertexKey struct {
		X, Y, Z int64
		Color   ui.Color
	}
	key := func(v advancedVec3, color ui.Color) vertexKey {
		return vertexKey{int64(math.Round(v.X * 1e7)), int64(math.Round(v.Y * 1e7)), int64(math.Round(v.Z * 1e7)), color}
	}
	neighbors := map[vertexKey][]advancedVec3{}
	for _, polygon := range polygons {
		for _, vertex := range polygon.Vertices {
			k := key(vertex, polygon.Color)
			neighbors[k] = append(neighbors[k], polygon.Normal)
		}
	}
	for i := range polygons {
		polygon := &polygons[i]
		lighting := advancedSceneShading{}
		smooth := false
		for j, vertex := range polygon.Vertices {
			normal := advancedVec3{}
			for _, adjacent := range neighbors[key(vertex, polygon.Color)] {
				// A crease remains a crease: box corners and cylinder caps
				// keep their face normals and their authored silhouette.
				if adjacent.dot(polygon.Normal) > .75 {
					normal = normal.add(adjacent)
				}
			}
			normal = normal.unit()
			lighting.Vertices[j], lighting.Normals[j] = vertex, normal
			smooth = smooth || normal.dot(polygon.Normal) < .99999
		}
		if smooth {
			polygon.Shading = &lighting
		}
	}
}

// The projected lighting plane interpolates neighboring vertex intensities.
// Every BSP fragment samples the same original plane, so a cut cannot add a
// shading seam. Fill and its opaque edge overlap use the same screen lighting.
func advancedScenePaintSmooth(p *ui.Painter, path *ui.Path, polygon advancedScenePolygon, camera func(advancedVec3) advancedVec3, project func(advancedVec3) ui.Point, eye, light advancedVec3, ambient float64) bool {
	if polygon.Shading == nil {
		return false
	}
	var points [3]ui.Point
	var intensity [3]float64
	for i, vertex := range polygon.Shading.Vertices {
		position := camera(vertex)
		if position.Z <= .1 {
			return false
		}
		points[i] = project(position)
		normal := polygon.Shading.Normals[i]
		rim := math.Pow(1-math.Abs(normal.dot(eye.sub(vertex).unit())), 3)
		intensity[i] = max(.08, min(1.2, ambient*.45+.65*max(0, normal.dot(light))+.04*rim))
	}
	x1, y1 := float64(points[1].X-points[0].X), float64(points[1].Y-points[0].Y)
	x2, y2 := float64(points[2].X-points[0].X), float64(points[2].Y-points[0].Y)
	determinant := x1*y2 - x2*y1
	if math.Abs(determinant) < 1e-6 {
		return false
	}
	d1, d2 := intensity[1]-intensity[0], intensity[2]-intensity[0]
	dx, dy := (d1*y2-d2*y1)/determinant, (x1*d2-x2*d1)/determinant
	length := math.Hypot(dx, dy)
	if length < 1e-8 {
		return false
	}
	colorAt := func(x, y float64) ui.Color {
		value := intensity[0] + dx*(x-float64(points[0].X)) + dy*(y-float64(points[0].Y))
		shade := func(channel uint8) uint8 { return uint8(max(0, min(255, float64(channel)*value))) }
		return ui.RGBA(shade(polygon.Color.R), shade(polygon.Color.G), shade(polygon.Color.B), float32(polygon.Color.A)/255)
	}
	gradient := func(r ui.Rect) ui.LinearGradient {
		x, y := float64(r.X+r.W/2), float64(r.Y+r.H/2)
		ux, uy := dx/length, dy/length
		half := (math.Abs(float64(r.W)*ux) + math.Abs(float64(r.H)*uy)) / 2
		return ui.LinearGradient{Angle: float32(math.Atan2(ux, -uy) * 180 / math.Pi), From: colorAt(x-ux*half, y-uy*half), To: colorAt(x+ux*half, y+uy*half)}
	}
	bounds := path.Bounds()
	if polygon.Color.A == 255 {
		p.StrokePathGradient(path, 1, gradient(ui.Rect{X: bounds.X - .5, Y: bounds.Y - .5, W: bounds.W + 1, H: bounds.H + 1}))
	}
	p.FillPathGradient(path, gradient(bounds))
	return true
}
