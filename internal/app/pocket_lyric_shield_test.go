package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPocketLyricEditorGeometry(t *testing.T) {
	var text string
	var input mygo.Rectangle
	var locked bool
	view := ui.NewTester(func(c *ui.Context) {
		input = pocketInputRect(ui.FocusedTextBounds(c), c.Zoom())
		ui.TextInput(c, &text).Label("target").Width(180).Height(36).ReadOnly(locked)
	}, 480, 120)
	view.SetZoom(1.5)
	if err := view.Click("target"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if input.Width != 270 || input.Height != 54 {
		t.Fatalf("focused input at 150%%: %+v", input)
	}
	locked = true
	view.Frame()
	view.Frame()
	if input != (mygo.Rectangle{}) {
		t.Fatalf("read only input protected: %+v", input)
	}
	box := pocketInputRect(ui.Rect{X: -0.7, Y: 11.5, W: 151, H: 30.4}, 1.5)
	want := mygo.Rectangle{X: -1040, Y: 117, Width: 190, Height: 46}
	if got := pocketInputOnScreen(box, mygo.Rectangle{X: -1040, Y: 100, Width: 190, Height: 140}); got != want {
		t.Fatalf("clipped zoomed input: got %+v want %+v", got, want)
	}
}

func TestPocketLyricEditorComposer(t *testing.T) {
	a := &desktop{}
	var query, draft string
	view := ui.NewTester(func(c *ui.Context) {
		a.pocketInput = pocketInputRect(ui.FocusedTextBounds(c), c.Zoom())
		ui.Column(c).Fill().Children(func() {
			ui.TextInput(c, &query).Label("search").Width(150).Height(32)
			card := ui.Column(c).Width(300).Height(110).Padding(10)
			a.shelfComposerTarget(c, card)
			card.Children(func() {
				ui.TextArea(c, &draft).Label("composer").Width(260).Height(50)
			})
		})
	}, 480, 300)
	for _, tc := range []struct {
		focus         string
		width, height int
	}{{"", 300, 110}, {"search", 150, 32}, {"composer", 300, 110}} {
		if tc.focus != "" {
			if err := view.Click(tc.focus); err != nil {
				t.Fatal(err)
			}
		}
		view.Frame()
		if got := a.pocketInput; got.Width != tc.width || got.Height != tc.height {
			t.Fatalf("focus %q, wrong protected area %+v", tc.focus, got)
		}
	}
}

func TestPocketLyricShieldBands(t *testing.T) {
	var editor ui.Rect
	l := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		pocketShieldLyrics(c, editor, func(dim bool) {
			color := ui.Hex("#ffffff")
			if dim {
				color = ui.Hex("#707070").Alpha(.055)
			}
			ui.Box(c).Fill().Background(color)
		})
	}, 160, 80)
	for _, r := range []ui.Rect{
		{X: 47, Y: 18, W: 70, H: 41}, {X: -20, Y: 10, W: 200, H: 40}, {X: 30, Y: -10, W: 40, H: 150},
		{X: 60, Y: 30, W: 180, H: 80}, {X: -60, Y: -10, W: 260, H: 130}, {X: 160, Y: 10, W: 60, H: 40}, {},
	} {
		editor = r
		l.Frame()
		img := l.Image()
		for y := 0; y < 80; y++ {
			for x := 0; x < 160; x++ {
				col := img.RGBAAt(x, y)
				u, v := float32(x)+.5, float32(y)+.5
				dist := max(r.X-u, u-r.X-r.W, r.Y-v, v-r.Y-r.H)
				if dist < 0 && (col.A < 8 || col.A > 20 || int(col.R)*3 >= int(col.A)*2) {
					t.Fatalf("opaque or bright overlap %+v at %v,%v: %v", r, x, y, col)
				}
				if dist >= 6 && col.A < 254 {
					t.Fatalf("outside clipped %+v at %v,%v: %v", r, x, y, col)
				}
			}
		}
	}
}

func TestPocketLyricShieldGlyphs(t *testing.T) {
	for _, mode := range []pocketLyricMode{pocketLyricsScroll, pocketLyricsStage} {
		p := pocketPlayerState{duration: 16000, desktopLyrics: mode}
		p.album.lines = pocketLyrics("[00:00]Before\n[00:02]Through the open window\n[00:02]穿过敞开的窗户\n[00:08]After")
		v := p.verseAt(1)
		var editor ui.Rect
		l := ui.NewTester(func(c *ui.Context) {
			c.Root().Background(ui.Transparent)
			p.paintDesktopVerse(c, v, 6500, c.Preferences().ReduceMotion, editor)
		}, 800, 132)
		l.Advance(time.Second)
		for _, still := range []bool{false, true} {
			l.SetPreferences(ui.Preferences{ReduceMotion: still})
			editor = ui.Rect{}
			l.Frame()
			base := l.Image()
			editor = ui.Rect{X: 400, Y: 20, W: 265, H: 95}
			l.Frame()
			img := l.Image()
			in, out := 0, 0
			for y := 0; y < 132; y++ {
				for x := 0; x < 800; x++ {
					a, b := base.RGBAAt(x, y), img.RGBAAt(x, y)
					if x >= 400 && x < 665 && y >= 20 && y < 115 {
						if b.A > 52 {
							t.Fatalf("mode %v still %v ink over input at %d,%d: %v", mode, still, x, y, b)
						}
						if a.A > 160 && b.A > 0 {
							in++
						}
					} else if x < 390 && a.A > 160 {
						if b.A < 145 {
							t.Fatalf("mode %v still %v lost uncovered ink at %d,%d: %v -> %v", mode, still, x, y, a, b)
						}
						out++
					}
				}
			}
			if in < 50 || out < 50 {
				t.Fatalf("missing comparison glyphs, mode %d still %v: %d/%d", mode, still, in, out)
			}
		}
	}
}
