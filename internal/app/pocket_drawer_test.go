package app

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPocketDrawerFollowsZoomedCaption(t *testing.T) {
	a := shelfDesktopFixture(t).app
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.titleStripFrame(c, c.Theme().Background, true)
	}, 1800, 180)
	area := mygo.Rectangle{X: -1920, Y: -120, Width: 1920, Height: 1080}
	main := mygo.Rectangle{X: -1870, Y: -80, Width: 1800, Height: 980}
	for _, zoom := range []float32{1, 1.5, .8} {
		v.SetZoom(zoom)
		v.Frame() // Bounds observes the preceding layout.
		button, ok := v.AccessByRole(ui.RoleButton, "Pocket")
		if !ok {
			t.Fatal("missing caption button")
		}
		cap := a.pocketCaption
		if math.Abs(float64(button.Bounds.X)-float64(cap.X)) > 1 || math.Abs(float64(button.Bounds.W)-float64(cap.Width)) > 1 ||
			math.Abs(float64(cap.Y)-float64(40*zoom)) > 1 {
			t.Fatalf("zoom %v: button %+v, caption %+v", zoom, button.Bounds, cap)
		}
		for _, height := range []int{shelfBarHeight, pocketMusicHeight, shelfHeight} {
			got := pocketDrawerRect(main, cap, area, pocketBarWidth, height)
			want := mygo.Rectangle{X: main.X + cap.X, Y: main.Y + cap.Y, Width: pocketBarWidth, Height: height}
			if got != want {
				t.Fatalf("zoom %v: got %+v, want %+v", zoom, got, want)
			}
		}
	}
}

func TestPocketDrawerPlacementAndReturnTarget(t *testing.T) {
	area := mygo.Rectangle{X: -1200, Width: 1200, Height: 900}
	main := mygo.Rectangle{X: -700, Y: 100, Width: pocketBarWidth + 44, Height: 700}
	a := &desktop{pocketCaption: mygo.Rectangle{X: 166, Y: 40, Width: 88, Height: 40}}
	target := a.dockTarget(main.Width)
	drawer := pocketDrawerRect(main, a.pocketCaption, area, pocketBarWidth, shelfHeight)
	if drawer.X+drawer.Width > main.X+main.Width || drawer.X != main.X+target.X || drawer.Y != main.Y+target.Y {
		t.Fatalf("narrow window: drawer %+v, target %+v", drawer, target)
	}
	var liquid pocketFluid
	now := time.Now()
	for _, sample := range []struct {
		x, y float32
		dock bool
	}{
		{0, 76, false}, {0, 42, false}, {8, 12, true}, {12, 18, true},
		{20, 53, false}, {0, 19, false}, {0, 14, true}, {90, 6, false}, {0, -24, true},
	} {
		liquid.move(ui.Point{X: sample.x, Y: sample.y}, now)
		if liquid.joined != sample.dock {
			t.Fatalf("wrong attachment at %v", sample)
		}
	}
	main.Y = area.Height - shelfMinHeight - target.Y
	if got := pocketDrawerRect(main, a.pocketCaption, area, pocketBarWidth, shelfHeight); got.Y != main.Y+target.Y || got.Height != shelfMinHeight {
		t.Fatalf("drawer covered the caption instead of using the space below it: %+v", got)
	}
	main.X, main.Y = -32, 850
	got := pocketDrawerRect(main, a.pocketCaption, area, pocketBarWidth, shelfBarHeight)
	if got.X+got.Width > area.X+area.Width || got.Y+got.Height > area.Y+area.Height {
		t.Fatalf("drawer escaped work area: %+v", got)
	}
}

func TestPocketDrawerLegacyLayoutAndWindowOptions(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.book.Topmost = true
	const legacy = `{"apps":["music","shelf","prompts","favorites"],"dock":["music"],"folded":true,"position":{"X":-512,"Y":75}}`
	if err := os.MkdirAll(s.files.dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.files.dir, "pocket.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	s.launchPocket()
	l := s.pocket.layout
	if s.pocket.layoutErr != nil || l.Detached || !s.compact || s.pocketHeight() != shelfBarHeight ||
		!slices.Equal(l.Dock, []string{"music"}) || l.Apps[0] != "music" {
		t.Fatalf("legacy coordinates must not detach or reset the bar: %+v, %v", l, s.pocket.layoutErr)
	}
	for _, detached := range []bool{false, true} {
		l.Detached = detached
		s.setPocketLayout(l)
		saved, err := s.files.loadPocketLayout()
		if err != nil || saved.Detached != detached || !saved.Folded || !slices.Equal(saved.Dock, l.Dock) {
			t.Fatalf("attachment state lost: %+v, %v", saved, err)
		}
		for _, key := range []string{"home", "shelf", "music"} {
			s.selectPocketPage(key)
			r := mygo.Rectangle{X: -1000, Y: 140, Width: s.pocketWidth(), Height: s.pocketHeight()}
			opt := s.windowOptions(r)
			if !opt.Frameless || !opt.Transparent || !opt.Hidden || !opt.SkipTaskbar || !opt.DisableMaximize || !opt.DisableShadow ||
				opt.AlwaysOnTop != detached || opt.DisableResize != (!detached || key != "shelf") ||
				opt.MinWidth > r.Width || opt.MinHeight > r.Height || opt.Height != r.Height {
				t.Fatalf("detached=%t page=%q: fixed=%t topmost=%t minimum=%dx%d", detached, key,
					opt.DisableResize, opt.AlwaysOnTop, opt.MinWidth, opt.MinHeight)
			}
		}
	}
}

func TestPocketMotionRemotionCurves(t *testing.T) {
	for name, curve := range map[string]*pocketCurve{
		"reveal": &pocketReveal, "retract": &pocketRetract, "shift": &pocketShift, "lift": &pocketLift, "land": &pocketLand,
	} {
		if curve.at(-1) != 0 || curve.at(0) != 0 || curve.at(1) != 1 || curve.at(2) != 1 {
			t.Fatalf("%s did not clamp to its endpoints", name)
		}
		for i := 1; i < len(curve); i++ {
			mid := curve.at((float32(i) - .5) / float32(len(curve)-1))
			if math.Abs(float64(mid-(curve[i]+curve[i-1])*.5)) > .00001 || math.IsNaN(float64(mid)) {
				t.Fatalf("%s did not interpolate sample %d", name, i)
			}
			if name != "lift" && name != "land" && curve[i] < curve[i-1] {
				t.Fatalf("%s reversed direction at sample %d", name, i)
			}
		}
	}
	if pocketReveal.at(.5) <= .5 || pocketRetract.at(.5) >= .5 || slices.Max(pocketLift[:]) <= 1 || slices.Max(pocketLand[:]) <= 1 {
		t.Fatal("lost reveal, retract or spring timing")
	}
}

func TestPocketMotionFoldAndReducedMotion(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.initPocket()
	s.pocket.barTop = true
	s.selectPocketPage("prompts")
	s.editPrompt("保留我的提示词")
	m := &s.pocket.motion
	m.start("fold")
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	v.Advance(60 * time.Millisecond)
	if m.kind != "fold" || s.entry == nil {
		t.Fatal("fold committed before the panel finished closing")
	}
	v.Advance(180 * time.Millisecond)
	if m.kind != "" || s.pocket.page != "home" || s.pocketHeight() != shelfBarHeight || s.entry != nil {
		t.Fatal("fold did not settle on the single bar")
	}
	s.selectPocketPage("prompts")
	if s.entry == nil || s.entry.Text != "保留我的提示词" {
		t.Fatal("fold lost the prompt being edited")
	}
	v.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	for _, kind := range []string{"show", "expand", "switch", "land", "fold"} {
		m.start(kind)
		v.Frame()
		if m.kind != "" {
			t.Fatalf("reduced motion left %s animating", kind)
		}
	}
	if _, ok := v.Find("关闭 Pocket"); !ok || s.pocket.page != "home" {
		t.Fatal("reduced motion left a blank surface after folding")
	}
}
