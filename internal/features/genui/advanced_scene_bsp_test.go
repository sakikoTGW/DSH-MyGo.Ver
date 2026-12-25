package genui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// This is deliberately an independent ray/triangle oracle: it never uses BSP
// planes, traversal order, polygon splitting, or projected-centroid depth.
func advancedSceneRayHit(eye, direction advancedVec3, triangle advancedTriangle) (float64, bool) {
	edge1, edge2 := triangle.B.sub(triangle.A), triangle.C.sub(triangle.A)
	if edge1.cross(edge2).dot(eye.sub(triangle.A)) <= 0 {
		return 0, false
	}
	h := direction.cross(edge2)
	det := edge1.dot(h)
	if math.Abs(det) < 1e-9 {
		return 0, false
	}
	s := eye.sub(triangle.A)
	u := s.dot(h) / det
	if u < 1e-7 || u > 1-1e-7 {
		return 0, false
	}
	q := s.cross(edge1)
	v := direction.dot(q) / det
	if v < 1e-7 || u+v > 1-1e-7 {
		return 0, false
	}
	depth := edge2.dot(q) / det
	return depth, depth > .1 && depth < 100
}

func TestAdvancedSceneBSPCutsIntersectingSurfacesAndPaintsCorrectDepth(t *testing.T) {
	red, green := ui.RGB(255, 0, 0), ui.RGB(0, 255, 0)
	triangles := []advancedTriangle{
		{advancedVec3{-1, -1, -.8}, advancedVec3{1, -1, .8}, advancedVec3{0, 1, 0}, red},
		{advancedVec3{-1, -1, .8}, advancedVec3{1, -1, -.8}, advancedVec3{0, 1, 0}, green},
	}
	tree := advancedSceneTree(triangles, false)
	fragments := 0
	tree.visit(advancedVec3{Z: 5}, func(p advancedScenePolygon) { fragments++ })
	if fragments <= len(triangles) {
		t.Fatal("intersecting polygons were ordered without actually being split")
	}
	orbit := advancedOrbit{Theta: math.Pi / 2, Phi: math.Pi / 2, Radius: 5}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(255, 255, 255)).Draw(func(p *ui.Painter, r ui.Rect) { advancedDrawSceneTree(p, r, tree, orbit, .8, ui.Color{}) })
	}, 400, 300)
	image := tt.Image()
	focal := 300 / (2 * math.Tan(25*math.Pi/180))
	samples, redVisible, greenVisible := 0, 0, 0
	for y := 100; y < 210; y += 3 {
		for x := 125; x < 275; x += 3 {
			if math.Abs(float64(x)-200) < 4 {
				continue
			}
			ray := advancedVec3{(float64(x) + .5 - 200) / focal, -(float64(y) + .5 - 150) / focal, -1}
			nearest := math.Inf(1)
			expected := ui.Color{}
			hits := 0
			for _, triangle := range triangles {
				if depth, ok := advancedSceneRayHit(advancedVec3{Z: 5}, ray, triangle); ok {
					hits++
					if depth < nearest {
						nearest = depth
						expected = triangle.Color
					}
				}
			}
			if hits != 2 {
				continue
			}
			pixel := image.RGBAAt(x, y)
			if expected == red {
				redVisible++
				if pixel.R < 40 || pixel.G > 20 {
					t.Fatalf("red front surface hidden at %d,%d: %+v", x, y, pixel)
				}
			} else {
				greenVisible++
				if pixel.G < 40 || pixel.R > 20 {
					t.Fatalf("green front surface hidden at %d,%d: %+v", x, y, pixel)
				}
			}
			samples++
		}
	}
	if samples < 300 || redVisible < 100 || greenVisible < 100 {
		t.Fatalf("insufficient two-sided overlap coverage: %d red, %d green", redVisible, greenVisible)
	}
	advancedEvidence(t, tt, "scene3d-intersecting-native-bsp")
}

func TestAdvancedSceneGridUsesProjectedSlantedVectorLines(t *testing.T) {
	const width, height = 400, 300
	orbit := advancedOrbit{Theta: .8, Phi: .6, Radius: 8}
	tree := advancedSceneTree(nil, true)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(255, 255, 255)).Draw(func(p *ui.Painter, r ui.Rect) { advancedDrawSceneTree(p, r, tree, orbit, .8, ui.RGB(30, 40, 50)) })
	}, width, height)
	eye := advancedVec3{orbit.Radius * math.Sin(orbit.Phi) * math.Cos(orbit.Theta), orbit.Radius * math.Cos(orbit.Phi), orbit.Radius * math.Sin(orbit.Phi) * math.Sin(orbit.Theta)}
	forward := eye.mul(-1).unit()
	right := forward.cross(advancedVec3{Y: 1}).unit()
	up := right.cross(forward).unit()
	focal := height / (2 * math.Tan(25*math.Pi/180))
	project := func(v advancedVec3) [2]float64 {
		relative := v.sub(eye)
		return [2]float64{width/2 + relative.dot(right)*focal/relative.dot(forward), height/2 - relative.dot(up)*focal/relative.dot(forward)}
	}
	var segments [][2][2]float64
	for i := -8; i <= 8; i++ {
		coord := float64(i) / 2
		segments = append(segments, [2][2]float64{project(advancedVec3{coord, 0, -4}), project(advancedVec3{coord, 0, 4})}, [2][2]float64{project(advancedVec3{-4, 0, coord}), project(advancedVec3{4, 0, coord})})
	}
	painted, offLine := 0, 0
	image := tt.Image()
	for y := 2; y < height-2; y++ {
		for x := 2; x < width-2; x++ {
			pixel := image.RGBAAt(x, y)
			if pixel.R > 220 {
				continue
			}
			painted++
			nearest := math.Inf(1)
			for _, segment := range segments {
				a, b := segment[0], segment[1]
				dx, dy := b[0]-a[0], b[1]-a[1]
				s := max(0, min(1, ((float64(x)+.5-a[0])*dx+(float64(y)+.5-a[1])*dy)/(dx*dx+dy*dy)))
				nearest = min(nearest, math.Hypot(float64(x)+.5-a[0]-s*dx, float64(y)+.5-a[1]-s*dy))
			}
			if nearest > 1.25 {
				offLine++
			}
		}
	}
	if painted < 1000 || offLine > 5 {
		t.Fatalf("native ground grid: %d painted pixels, %d outside independently projected line segments", painted, offLine)
	}
	advancedEvidence(t, tt, "scene3d-native-perspective-grid")
}

func TestAdvancedSceneBSPOrdersOverlappingMeshesFromOppositeCameras(t *testing.T) {
	sphere, _ := advancedMesh(Node{Fields: map[string]any{"shape": "sphere", "size": .9, "color": "#ff0000"}}, ui.Color{})
	box, _ := advancedMesh(Node{Fields: map[string]any{"shape": "box", "size": []any{1.4, 1.4, 1.4}, "rotation": []any{.4, .5, .3}, "color": "#00ff00"}}, ui.Color{})
	triangles := append(sphere, box...)
	tree := advancedSceneTree(triangles, false)
	checks := 0
	for _, eye := range []advancedVec3{{0, 0, 5}, {0, 0, -5}, {4, 3, 3}, {-3, 2, -4}} {
		forward := eye.mul(-1).unit()
		right := forward.cross(advancedVec3{Y: 1}).unit()
		up := right.cross(forward).unit()
		var ordered []advancedScenePolygon
		tree.visit(eye, func(p advancedScenePolygon) { ordered = append(ordered, p) })
		for y := -7; y <= 7; y++ {
			for x := -7; x <= 7; x++ {
				ray := forward.add(right.mul(float64(x) * .023)).add(up.mul(float64(y) * .023))
				nearest := math.Inf(1)
				expected := ui.Color{}
				actual := ui.Color{}
				lastDepth := math.Inf(1)
				for _, triangle := range triangles {
					if depth, ok := advancedSceneRayHit(eye, ray, triangle); ok && depth < nearest {
						nearest = depth
						expected = triangle.Color
					}
				}
				for _, polygon := range ordered {
					for i := 1; i+1 < len(polygon.Vertices); i++ {
						triangle := advancedTriangle{polygon.Vertices[0], polygon.Vertices[i], polygon.Vertices[i+1], polygon.Color}
						if depth, ok := advancedSceneRayHit(eye, ray, triangle); ok {
							if depth > lastDepth+1e-5 {
								t.Fatalf("BSP traversed near before far from %+v: %g then %g", eye, lastDepth, depth)
							}
							lastDepth = depth
							actual = polygon.Color
						}
					}
				}
				// The oracle excludes edge pixels; a split can move a ray into this margin,
				// so compare only samples that both independently classify as interiors.
				if actual != (ui.Color{}) && expected != (ui.Color{}) {
					checks++
					if actual != expected {
						t.Fatalf("opposite-camera visible material differs at %d,%d from %+v", x, y, eye)
					}
				}
			}
		}
	}
	if checks < 250 {
		t.Fatalf("insufficient independent occlusion checks: %d", checks)
	}
}
