package app

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketFluidHysteresisAndRecoil(t *testing.T) {
	now := time.Now()
	f := pocketFluid{joined: true}
	f.move(ui.Point{Y: 20}, now)
	if !f.joined {
		t.Fatal("separated before stretching")
	}
	f.move(ui.Point{Y: 56}, now)
	if f.joined || f.recoil(now) != 1 || f.recoil(now.Add(pocketRecoil)) != 0 {
		t.Fatal("break should retract once")
	}
	f.move(ui.Point{Y: 19}, now.Add(time.Second))
	if f.joined || f.recoil(now.Add(time.Second)) != 0 {
		t.Fatal("state flickered on the boundary")
	}
	f.move(ui.Point{Y: 14}, now.Add(time.Second))
	if !f.joined || !f.released.IsZero() {
		t.Fatal("did not merge on return")
	}
	if pocketSeparation(ui.Point{X: 40}) >= pocketSeparation(ui.Point{Y: 40}) {
		t.Fatal("sliding should preserve more contact")
	}
}

// Render the real caption joint and the native toolbar in the same headless
// surface for pixel checks. Windows normally composites them across HWNDs.
func TestPocketFluidSurfaces(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	p.barTop = true
	p.moving = true
	const x = 26
	type sample struct {
		name   string
		dx, dy float32
		joined bool
		age    time.Duration
	}
	scenes := []sample{
		{"rest", 0, 0, true, 0}, {"pull", 3, 5, true, 0}, {"bend", 5, 11, true, 0},
		{"arc", 9, 16, true, 0}, {"left", -16, 14, true, 0}, {"down", 0, 18, true, 0},
		{"break", 8, 23, false, 15 * time.Millisecond}, {"free", 17, 68, false, time.Second},
		{"return", 4, 19, false, 0}, {"join", 2, 2, true, 0},
	}
	var scene sample
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		s.app.applyClientPreferences(c)
		s.app.ensureHostDisplayLoaded()
		s.app.applyHostDisplayPalette(c)
		c.Root().Background(c.Theme().Background)
		if scene.age > 0 && p.fluid.released.IsZero() {
			p.fluid.released = c.Now().Add(-scene.age)
		}
		b := ui.ButtonBase(c).Absolute().Left(x).Top(6).Width(84).Height(28).Radius(6).Background(c.Theme().SurfaceHover).Row().Gap(6).Center()
		s.app.measurePocketCaption(c, b)
		s.pocketGlassJoint(c, b)
		b.Children(func() { pocketIcon(c, "shelf", 16); appText(c, "Pocket").FontSize(14) })
		ui.Column(c).Absolute().Left(x + scene.dx).Top(40 + scene.dy).Width(pocketBarWidth).Height(shelfBarHeight).Children(func() { s.drawPocketContent(c) })
	}, 356, 144)
	for _, scene = range scenes {
		p.fluid = pocketFluid{offset: ui.Point{X: scene.dx, Y: scene.dy}, joined: scene.joined}
		v.Frame()
		if v.HasText("松开接回 Pocket") || v.HasText("Release to dock Pocket") {
			t.Fatal("unexpected drop marker")
		}
		img := v.Image()
		background := img.RGBAAt(4, 50)
		band := func(y int) int {
			pixels := 0
			for i := x - 2; i < x+118; i++ {
				c := img.RGBAAt(i, y)
				if math.Abs(float64(c.R)-float64(background.R)) > 4 {
					pixels++
				}
			}
			return pixels
		}
		mid := band(int(37 + scene.dy/2))
		t.Logf("%s neck=%d top=%d", scene.name, mid, band(37))
		if scene.dy < 4 && mid == 0 {
			t.Fatal("liquid did not bridge the two edges", scene.name)
		}
		if scene.name == "free" && (mid != 0 || band(37) != 0) {
			t.Fatal("a residual ghost remained")
		}
		if scene.name == "break" && band(37) == 0 {
			t.Fatal("missing recoil")
		}
		if (scene.name == "arc" || scene.name == "down" || scene.name == "left") && (mid == 0 || mid > 4) {
			t.Errorf("%s: expected one fine curve, got %d pixels", scene.name, mid)
		}
		shelfTestImage(t, v, "fluid-"+scene.name)
	}
	if os.Getenv("MYGO_POCKET_FRAMES") == "" {
		return
	}
	v.SetScale(2)
	p.fluid = pocketFluid{joined: true}
	scene = sample{}
	for i := 0; i < 96; i++ {
		t0 := min(float32(i-8), float32(86-i))
		pull := unitPocket(t0 / 32)
		scene.dx = 40 * pull
		scene.dy = 50 * pull
		v.Advance(time.Second / 90)
		p.fluid.move(ui.Point{X: scene.dx, Y: scene.dy}, v.Now())
		shelfTestImage(t, v, fmt.Sprintf("glass-frame-%03d", i))
	}
}

func TestPocketContactConvergesAlongOneArc(t *testing.T) {
	for _, dx := range []float32{-16, 0, 16} {
		var x0, x1 float32
		for i := 0; i <= 24; i++ {
			u := float32(i) / 24
			l, r, h := pocketContact(84, dx, pocketJoin, u)
			if math.Abs(float64(l-r)) > .001 || h < 0 || h > 1 {
				t.Fatalf("residual second edge at %v: %v %v", u, l, r)
			}
			if i == 0 {
				x0 = l
			}
			if i == 24 {
				x1 = l
			}
		}
		if (dx < 0 && x1 >= x0) || (dx >= 0 && x1 <= x0) {
			t.Fatalf("wrong arc direction for %v", dx)
		}
	}
}
