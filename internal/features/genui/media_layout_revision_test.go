package genui

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMediaCarouselVisibleRangeAndLastCardAction(t *testing.T) {
	for _, width := range []int{390, 648} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			var spec Spec
			for _, entry := range Catalog() {
				if entry.Type == "carousel" {
					spec = entry.Spec
					break
				}
			}
			var actions []Action
			var scroll *ui.ScrollState
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(ui.LightTheme())
				ui.Column(c).FillWidth().Padding(14).Children(func() {
					root := mediaCarousel(c, spec.Items[0], Options{State: NewState(), OnAction: func(a Action) { actions = append(actions, a) }})
					scroll = ui.Local(root, "carousel-scroll", func() ui.ScrollState { t.Fatal("missing scroll"); return ui.ScrollState{} })
				})
			}, width, 420)
			tt.Frame()
			first, last := "1 / 3", "3 / 3"
			if width == 648 {
				first, last = "1–2 / 3", "2–3 / 3"
			}
			if !tt.HasText(first) {
				t.Fatalf("initial visible range %q missing: %v", first, tt.Texts())
			}
			if err := tt.Click("轮播下一项"); err != nil {
				t.Fatal(err)
			}
			// The wide fixture has less than one card of overflow: one click reaches
			// its end even though the first card remains partly visible.
			if width == 390 {
				if err := tt.Click("轮播下一项"); err != nil {
					t.Fatal(err)
				}
			}
			if !tt.HasText(last) {
				t.Fatalf("end visible range %q missing: x=%g max=%g texts=%v", last, scroll.X, scroll.MaxX, tt.Texts())
			}
			tail, ok := tt.Find("等一场日落")
			if !ok || tail.W <= 0 || tail.X < 14 || tail.X+tail.W > float32(width-14) {
				t.Fatalf("last card not fully reachable: %+v", tail)
			}
			// All card actions have the same visible label; activate the last card's
			// button through its actual geometry and require its own author action.
			tt.ClickAt(tail.X+40, tail.Y+72)
			if len(actions) != 1 || actions[0].ID != "catalog_carousel_review" {
				t.Fatalf("last card action: %+v", actions)
			}
			if err := tt.Click("轮播轨道"); err != nil {
				t.Fatal(err)
			}
			if !tt.Focused("轮播轨道") {
				t.Fatal("track did not receive keyboard focus")
			}
			tt.Key(0, ui.KeyHome)
			if !tt.HasText(first) || scroll.X != 0 {
				t.Fatalf("Home did not restore visible range: %v", tt.Texts())
			}
			tt.Key(0, ui.KeyEnd)
			if !tt.HasText(last) || math.Abs(float64(scroll.X-scroll.MaxX)) > 1 {
				t.Fatalf("End did not reveal tail: %v", tt.Texts())
			}
		})
	}
}

func TestBasicsStatSparkStaysInsideRoundedSurface(t *testing.T) {
	for _, size := range []string{"", "hero"} {
		t.Run(size, func(t *testing.T) {
			node := mediaTestNode(t, `{"type":"stat","label":"Requests","value":"128","spark":[0,1,0,2]}`)
			node.Fields["size"] = size
			var card ui.Rect
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(designTheme(ui.LightTheme()))
				ui.Column(c).FillWidth().Padding(20).Children(func() { card = statView(c, node, Options{}).Bounds() })
			}, 390, 300)
			tt.Frame()
			image := tt.Image()
			blue := func(x, y int) bool { p := image.RGBAAt(x, y); return int(p.B) > int(p.R)+35 && int(p.B) > int(p.G)+10 }
			leaked, inside := 0, 0
			for y := int(card.Y); y < int(card.Y+card.H); y++ {
				for x := int(card.X); x < int(card.X+card.W); x++ {
					if !blue(x, y) {
						continue
					}
					dx, dy := math.Min(float64(x)+.5-float64(card.X), float64(card.X+card.W)-float64(x)-.5), math.Min(float64(y)+.5-float64(card.Y), float64(card.Y+card.H)-float64(y)-.5)
					if dx < 14 && dy < 14 && (14-dx)*(14-dx)+(14-dy)*(14-dy) > 15*15 {
						leaked++
					} else {
						inside++
					}
				}
			}
			if leaked > 0 {
				t.Fatalf("trend paints %d accent pixels outside the rounded surface: %+v", leaked, card)
			}
			if inside < 50 {
				t.Fatalf("trend was hidden instead of clipped: %d accent pixels", inside)
			}
		})
	}
}
