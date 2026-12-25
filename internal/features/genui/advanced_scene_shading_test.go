package genui

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func advancedSceneFlatLighting(tree *advancedSceneBSP) {
	if tree == nil {
		return
	}
	for i := range tree.Polygons {
		tree.Polygons[i].Shading = nil
	}
	advancedSceneFlatLighting(tree.Front)
	advancedSceneFlatLighting(tree.Back)
}

func advancedSceneLightingView(tree *advancedSceneBSP, background ui.Color) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(background).Draw(func(p *ui.Painter, r ui.Rect) {
			advancedDrawSceneTree(p, r, tree, advancedOrbit{Theta: .8, Phi: .9, Radius: 5.5}, .9, ui.Transparent)
		})
	}, 400, 300)
}

// Count abrupt changes inside the actual colored surface, away from its
// silhouette. A flat-shaded negative control must retain visible face steps;
// smooth output must remove most of those steps on the same triangle geometry.
func advancedSceneLightingBands(img *image.RGBA) (steps, samples int) {
	inside := func(x, y int) bool {
		p := img.RGBAAt(x, y)
		return int(p.R)-int(p.G) > 12 && int(p.G)-int(p.B) > 12 || int(p.G)-int(p.R) > 12 && int(p.G)-int(p.B) > 5
	}
	abs := func(value int) int {
		if value < 0 {
			return -value
		}
		return value
	}
	for y := 3; y < img.Rect.Max.Y-3; y++ {
		for x := 3; x < img.Rect.Max.X-3; x++ {
			if !inside(x, y) || !inside(x-3, y) || !inside(x+3, y) || !inside(x, y-3) || !inside(x, y+3) {
				continue
			}
			center, left, right := img.RGBAAt(x, y), img.RGBAAt(x-1, y), img.RGBAAt(x+1, y)
			top, bottom := img.RGBAAt(x, y-1), img.RGBAAt(x, y+1)
			xCurve := abs(int(left.R)+int(right.R)-2*int(center.R)) + abs(int(left.G)+int(right.G)-2*int(center.G)) + abs(int(left.B)+int(right.B)-2*int(center.B))
			yCurve := abs(int(top.R)+int(bottom.R)-2*int(center.R)) + abs(int(top.G)+int(bottom.G)-2*int(center.G)) + abs(int(top.B)+int(bottom.B)-2*int(center.B))
			if max(xCurve, yCurve) > 12 {
				steps++
			}
			samples++
		}
	}
	return steps, samples
}

func TestAdvancedSceneSmoothLightingReducesCurvedFaceBands(t *testing.T) {
	for _, tc := range []struct{ shape, color string }{{"sphere", "#cf9a55"}, {"torus", "#5c9c89"}} {
		t.Run(tc.shape, func(t *testing.T) {
			n := Node{Fields: map[string]any{"shape": tc.shape, "color": tc.color, "size": 1.0}}
			triangles, ok := advancedMesh(n, ui.RGB(90, 130, 180))
			if !ok {
				t.Fatal("curved mesh absent")
			}
			smoothTree, flatTree := advancedSceneTree(triangles, false), advancedSceneTree(triangles, false)
			advancedSceneFlatLighting(flatTree)
			smooth, flat := advancedSceneLightingView(smoothTree, ui.RGB(255, 255, 255)), advancedSceneLightingView(flatTree, ui.RGB(255, 255, 255))
			smoothSteps, smoothSamples := advancedSceneLightingBands(smooth.Image())
			flatSteps, flatSamples := advancedSceneLightingBands(flat.Image())
			t.Logf("actual %s lighting face steps: smooth=%d/%d flat-negative=%d/%d", tc.shape, smoothSteps, smoothSamples, flatSteps, flatSamples)
			advancedEvidence(t, smooth, "scene3d-"+tc.shape+"-smooth-lighting")
			advancedEvidence(t, flat, "scene3d-"+tc.shape+"-flat-negative")
			if smoothSamples < 1000 || flatSamples < 1000 || flatSteps < 50 || smoothSteps*100 >= flatSteps*70 {
				t.Fatalf("smooth lighting failed to reduce visible face bands: smooth=%d/%d flat=%d/%d", smoothSteps, smoothSamples, flatSteps, flatSamples)
			}
		})
	}
}

func TestAdvancedSceneSmoothLightingPreservesHardEdgesAndAuthoredAlpha(t *testing.T) {
	cube, _ := advancedMesh(Node{Fields: map[string]any{"shape": "box", "color": "#6684bc", "size": 1.5}}, ui.RGB(90, 130, 180))
	smoothTree, flatTree := advancedSceneTree(cube, false), advancedSceneTree(cube, false)
	advancedSceneFlatLighting(flatTree)
	smoothCube, flatCube := advancedSceneLightingView(smoothTree, ui.RGB(255, 255, 255)), advancedSceneLightingView(flatTree, ui.RGB(255, 255, 255))
	if !bytes.Equal(smoothCube.Image().Pix, flatCube.Image().Pix) {
		t.Fatal("smoothing rounded or changed the cube's authored hard faces")
	}
	advancedEvidence(t, smoothCube, "scene3d-cube-hard-edges")
	triangles, _ := advancedMesh(Node{Fields: map[string]any{"shape": "sphere", "size": 1.0}}, ui.RGBA(0, 120, 60, .5))
	smoothTree, flatTree = advancedSceneTree(triangles, false), advancedSceneTree(triangles, false)
	advancedSceneFlatLighting(flatTree)
	white := advancedSceneLightingView(smoothTree, ui.RGB(255, 255, 255))
	black := advancedSceneLightingView(smoothTree, ui.RGB(0, 0, 0))
	flatWhite := advancedSceneLightingView(flatTree, ui.RGB(255, 255, 255))
	flatBlack := advancedSceneLightingView(flatTree, ui.RGB(0, 0, 0))
	advancedEvidence(t, white, "scene3d-sphere-authored-alpha")
	advancedEvidence(t, flatWhite, "scene3d-sphere-alpha-flat-negative")
	whiteImage, blackImage := white.Image(), black.Image()
	flatWhiteImage, flatBlackImage := flatWhite.Image(), flatBlack.Image()
	fullyCovered, samples, maxAlphaDifference := 0, 0, 0
	abs := func(value int) int {
		if value < 0 {
			return -value
		}
		return value
	}
	for y := 125; y < 175; y++ {
		for x := 175; x < 225; x++ {
			w, b := whiteImage.RGBAAt(x, y), blackImage.RGBAAt(x, y)
			fw, fb := flatWhiteImage.RGBAAt(x, y), flatBlackImage.RGBAAt(x, y)
			// Authored red is zero in both paths, so the red channel measures
			// only background transmission, without RGB blend rounding. Check
			// the original antialiased triangle seams as well as face interiors.
			smoothTransmission, flatTransmission := int(w.R)-int(b.R), int(fw.R)-int(fb.R)
			maxAlphaDifference = max(maxAlphaDifference, abs(smoothTransmission-flatTransmission))
			if flatTransmission >= 124 && flatTransmission <= 131 {
				fullyCovered++
			}
			samples++
		}
	}
	t.Logf("authored alpha: %d/%d fully covered flat-control pixels; smooth vs flat maximum background-transmission difference=%d/255", fullyCovered, samples, maxAlphaDifference)
	if fullyCovered < 1000 || maxAlphaDifference > 2 {
		t.Fatalf("smooth lighting changed authored alpha or original BSP coverage: covered=%d/%d max difference=%d/255", fullyCovered, samples, maxAlphaDifference)
	}
}
