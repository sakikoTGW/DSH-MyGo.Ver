package genui

import (
	"math"
	"sort"

	"github.com/egoist/mygo/ui"
)

// A BSP partitions actual world-space polygons. Straddling polygons are cut at
// the partition plane, so intersections and cyclic overlap have an exact
// back-to-front ordering from every camera position. No projected-centroid
// sort, image, browser surface, or approximate per-object depth is involved.
type advancedScenePolygon struct {
	Vertices []advancedVec3
	Normal   advancedVec3
	Color    ui.Color
	Grid     bool
	Shading  *advancedSceneShading
}
type advancedScenePlane struct {
	Normal advancedVec3
	Offset float64
}
type advancedSceneBSP struct {
	Plane       advancedScenePlane
	Polygons    []advancedScenePolygon
	Front, Back *advancedSceneBSP
}

const advancedSceneEpsilon = 1e-7

func (plane advancedScenePlane) distance(v advancedVec3) float64 {
	return plane.Normal.dot(v) - plane.Offset
}
func advancedSceneSide(polygon advancedScenePolygon, plane advancedScenePlane) int {
	side := 0
	for _, v := range polygon.Vertices {
		d := plane.distance(v)
		if d > advancedSceneEpsilon {
			side |= 1
		} else if d < -advancedSceneEpsilon {
			side |= 2
		}
	}
	return side
}
func advancedSceneSplit(polygon advancedScenePolygon, plane advancedScenePlane) (advancedScenePolygon, advancedScenePolygon) {
	front, back := polygon, polygon
	front.Vertices = nil
	back.Vertices = nil
	if len(polygon.Vertices) == 2 {
		a, b := polygon.Vertices[0], polygon.Vertices[1]
		da, db := plane.distance(a), plane.distance(b)
		cut := a.add(b.sub(a).mul(da / (da - db)))
		if da > 0 {
			front.Vertices = []advancedVec3{a, cut}
			back.Vertices = []advancedVec3{cut, b}
		} else {
			back.Vertices = []advancedVec3{a, cut}
			front.Vertices = []advancedVec3{cut, b}
		}
		return front, back
	}
	for i, a := range polygon.Vertices {
		b := polygon.Vertices[(i+1)%len(polygon.Vertices)]
		da, db := plane.distance(a), plane.distance(b)
		if da >= -advancedSceneEpsilon {
			front.Vertices = append(front.Vertices, a)
		}
		if da <= advancedSceneEpsilon {
			back.Vertices = append(back.Vertices, a)
		}
		if da > advancedSceneEpsilon && db < -advancedSceneEpsilon || da < -advancedSceneEpsilon && db > advancedSceneEpsilon {
			cut := a.add(b.sub(a).mul(da / (da - db)))
			front.Vertices = append(front.Vertices, cut)
			back.Vertices = append(back.Vertices, cut)
		}
	}
	return front, back
}

func advancedScenePartition(polygons []advancedScenePolygon) advancedScenePlane {
	// Surface planes remove coplanar faces. Spatial median candidates keep a
	// smooth convex mesh from degenerating into one long chain of tangent planes.
	candidates := make([]advancedScenePlane, 0, 27)
	stride := max(1, len(polygons)/24)
	for i := 0; i < len(polygons); i += stride {
		polygon := polygons[i]
		candidates = append(candidates, advancedScenePlane{polygon.Normal, polygon.Normal.dot(polygon.Vertices[0])})
	}
	for axis := range 3 {
		values := make([]float64, len(polygons))
		for i, polygon := range polygons {
			for _, v := range polygon.Vertices {
				switch axis {
				case 0:
					values[i] += v.X
				case 1:
					values[i] += v.Y
				case 2:
					values[i] += v.Z
				}
			}
			values[i] /= float64(len(polygon.Vertices))
		}
		sort.Float64s(values)
		normal := advancedVec3{}
		switch axis {
		case 0:
			normal.X = 1
		case 1:
			normal.Y = 1
		case 2:
			normal.Z = 1
		}
		candidates = append(candidates, advancedScenePlane{normal, values[len(values)/2]})
	}
	best := candidates[0]
	bestScore := math.MaxInt
	for _, candidate := range candidates {
		front, back, split, coplanar := 0, 0, 0, 0
		for _, polygon := range polygons {
			switch advancedSceneSide(polygon, candidate) {
			case 0:
				coplanar++
			case 1:
				front++
			case 2:
				back++
			case 3:
				split++
				front++
				back++
			}
		}
		// A partition must consume at least one polygon or reduce both subsets.
		if coplanar == 0 && (front == len(polygons) || back == len(polygons)) {
			continue
		}
		score := split*3 + max(front, back)
		if score < bestScore {
			bestScore = score
			best = candidate
		}
	}
	return best
}
func advancedBuildSceneBSP(polygons []advancedScenePolygon) *advancedSceneBSP {
	if len(polygons) == 0 {
		return nil
	}
	plane := advancedScenePartition(polygons)
	node := &advancedSceneBSP{Plane: plane}
	var front, back []advancedScenePolygon
	for _, polygon := range polygons {
		switch advancedSceneSide(polygon, plane) {
		case 0:
			node.Polygons = append(node.Polygons, polygon)
		case 1:
			front = append(front, polygon)
		case 2:
			back = append(back, polygon)
		case 3:
			a, b := advancedSceneSplit(polygon, plane)
			front = append(front, a)
			back = append(back, b)
		}
	}
	node.Front = advancedBuildSceneBSP(front)
	node.Back = advancedBuildSceneBSP(back)
	return node
}
func advancedSceneInsertGrid(node **advancedSceneBSP, polygon advancedScenePolygon) {
	if *node == nil {
		*node = &advancedSceneBSP{Polygons: []advancedScenePolygon{polygon}}
		return
	}
	tree := *node
	if tree.Plane.Normal.dot(tree.Plane.Normal) == 0 {
		tree.Polygons = append(tree.Polygons, polygon)
		return
	}
	switch advancedSceneSide(polygon, tree.Plane) {
	case 0:
		tree.Polygons = append(tree.Polygons, polygon)
	case 1:
		advancedSceneInsertGrid(&tree.Front, polygon)
	case 2:
		advancedSceneInsertGrid(&tree.Back, polygon)
	case 3:
		front, back := advancedSceneSplit(polygon, tree.Plane)
		advancedSceneInsertGrid(&tree.Front, front)
		advancedSceneInsertGrid(&tree.Back, back)
	}
}
func advancedSceneTree(triangles []advancedTriangle, includeGrid bool) *advancedSceneBSP {
	polygons := make([]advancedScenePolygon, 0, len(triangles))
	for _, triangle := range triangles {
		normal := triangle.B.sub(triangle.A).cross(triangle.C.sub(triangle.A)).unit()
		if normal.dot(normal) < .5 {
			continue
		}
		polygons = append(polygons, advancedScenePolygon{Vertices: []advancedVec3{triangle.A, triangle.B, triangle.C}, Normal: normal, Color: triangle.Color})
	}
	advancedSceneSmoothLighting(polygons)
	tree := advancedBuildSceneBSP(polygons)
	if includeGrid {
		for i := -8; i <= 8; i++ {
			coord := float64(i) / 2
			for _, line := range [][2]advancedVec3{{{coord, 0, -4}, {coord, 0, 4}}, {{-4, 0, coord}, {4, 0, coord}}} {
				advancedSceneInsertGrid(&tree, advancedScenePolygon{Vertices: []advancedVec3{line[0], line[1]}, Grid: true})
			}
		}
	}
	return tree
}
func (tree *advancedSceneBSP) visit(eye advancedVec3, draw func(advancedScenePolygon)) {
	if tree == nil {
		return
	}
	far, near := tree.Back, tree.Front
	if tree.Plane.distance(eye) < 0 {
		far, near = near, far
	}
	far.visit(eye, draw)
	for _, polygon := range tree.Polygons {
		draw(polygon)
	}
	near.visit(eye, draw)
}

func advancedSceneClip(vertices []advancedVec3, z float64, near bool) []advancedVec3 {
	result := make([]advancedVec3, 0, len(vertices)+1)
	for i, current := range vertices {
		previous := vertices[(i+len(vertices)-1)%len(vertices)]
		inCurrent, inPrevious := current.Z >= z, previous.Z >= z
		if !near {
			inCurrent, inPrevious = !inCurrent, !inPrevious
		}
		if inCurrent != inPrevious {
			result = append(result, previous.add(current.sub(previous).mul((z-previous.Z)/(current.Z-previous.Z))))
		}
		if inCurrent {
			result = append(result, current)
		}
	}
	return result
}

func advancedDrawSceneTree(p *ui.Painter, r ui.Rect, tree *advancedSceneBSP, orbit advancedOrbit, ambient float64, grid ui.Color) {
	eye := advancedVec3{orbit.Radius * math.Sin(orbit.Phi) * math.Cos(orbit.Theta), orbit.Radius * math.Cos(orbit.Phi), orbit.Radius * math.Sin(orbit.Phi) * math.Sin(orbit.Theta)}
	forward := eye.mul(-1).unit()
	right := forward.cross(advancedVec3{Y: 1}).unit()
	up := right.cross(forward).unit()
	focal := float64(r.H) / (2 * math.Tan(25*math.Pi/180))
	camera := func(v advancedVec3) advancedVec3 {
		v = v.sub(eye)
		return advancedVec3{v.dot(right), v.dot(up), v.dot(forward)}
	}
	project := func(v advancedVec3) ui.Point {
		return ui.Point{X: r.X + r.W/2 + float32(v.X*focal/v.Z), Y: r.Y + r.H/2 - float32(v.Y*focal/v.Z)}
	}
	light := advancedVec3{4, 6, 3}.unit()
	rim := advancedVec3{-4, -2, -4}.unit()
	ambient = max(0, min(2, ambient))
	tree.visit(eye, func(polygon advancedScenePolygon) {
		if polygon.Grid {
			a, b := camera(polygon.Vertices[0]), camera(polygon.Vertices[1])
			for _, bound := range []struct {
				z    float64
				near bool
			}{{.1, true}, {100, false}} {
				da, db := a.Z-bound.z, b.Z-bound.z
				insideA, insideB := da >= 0, db >= 0
				if !bound.near {
					insideA, insideB = !insideA, !insideB
				}
				if !insideA && !insideB {
					return
				}
				if insideA != insideB {
					cut := a.add(b.sub(a).mul(da / (da - db)))
					if insideA {
						b = cut
					} else {
						a = cut
					}
				}
			}
			x, y := project(a), project(b)
			path := &ui.Path{}
			path.MoveTo(x.X, x.Y)
			path.LineTo(y.X, y.Y)
			p.StrokePath(path, 1, grid.Alpha(.55))
			return
		}
		if polygon.Normal.dot(eye.sub(polygon.Vertices[0])) <= 0 {
			return
		}
		vertices := make([]advancedVec3, len(polygon.Vertices))
		for i, v := range polygon.Vertices {
			vertices[i] = camera(v)
		}
		vertices = advancedSceneClip(vertices, .1, true)
		vertices = advancedSceneClip(vertices, 100, false)
		if len(vertices) < 3 {
			return
		}
		intensity := max(.08, min(1.2, ambient*.45+math.Max(0, polygon.Normal.dot(light))*.65))
		rimValue := math.Max(0, polygon.Normal.dot(rim)) * .12
		shade := func(value uint8, extra float64) uint8 { return uint8(max(0, min(255, float64(value)*intensity+extra))) }
		color := ui.RGBA(shade(polygon.Color.R, 0), shade(polygon.Color.G, rimValue*30), shade(polygon.Color.B, rimValue*80), float32(polygon.Color.A)/255)
		path := &ui.Path{}
		point := project(vertices[0])
		path.MoveTo(point.X, point.Y)
		for _, v := range vertices[1:] {
			point = project(v)
			path.LineTo(point.X, point.Y)
		}
		path.Close()
		if advancedScenePaintSmooth(p, path, polygon, camera, project, eye, light, ambient) {
			return
		}
		// Each face has its own antialiased coverage mask. Opaque neighbors
		// need a subpixel overlap so their shared edges do not expose the
		// background between masks; translucent authored materials keep their
		// original single-pass alpha. BSP order and projected vertices stay exact.
		if color.A == 255 {
			p.StrokePath(path, 1, color)
		}
		p.FillPath(path, color)
	})
}

func advancedDrawScene(p *ui.Painter, r ui.Rect, triangles []advancedTriangle, orbit advancedOrbit, ambient float64, grid ui.Color) {
	advancedDrawSceneTree(p, r, advancedSceneTree(triangles, true), orbit, ambient, grid)
}
