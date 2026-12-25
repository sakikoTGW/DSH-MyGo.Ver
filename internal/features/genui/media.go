package genui

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// mediaView renders the media, inspection and time-planning vocabulary.
// Local widget state belongs to its native element and is disposed on removal.
func mediaView(c *ui.Context, node Node, opts Options) (ui.Element, bool) {
	switch node.Type {
	case "carousel":
		return mediaCarousel(c, node, opts), true
	case "image":
		return mediaImage(c, node, opts), true
	case "image-group":
		return mediaImageGroup(c, node, opts), true
	case "compare":
		return mediaCompare(c, node, opts), true
	case "audio", "video":
		return mediaPlayerView(c, node, opts), true
	case "file-tree":
		return mediaFileTree(c, node, opts), true
	case "breadcrumb":
		return mediaBreadcrumb(c, node, opts), true
	case "json":
		return mediaJSON(c, node, opts), true
	case "code":
		return mediaCode(c, node, opts), true
	case "diff":
		return mediaDiff(c, node, opts), true
	case "schedule", "gantt":
		return mediaSchedule(c, node, opts), true
	}
	return ui.Element{}, false
}

func mediaTitle(c *ui.Context, title string, opts Options) {
	if title != "" {
		ui.Text(c, title).FontSize(14 * opts.scale()).FontWeight(550).TextColor(c.Theme().Text).Wrap()
	}
}

var mediaIcons sync.Map

// These small control glyphs share one stroke weight across transport, trees
// and image tools. They stay native vector content rather than font symbols.
func mediaIconSVG(name string) *ui.SVG {
	if icon, ok := mediaIcons.Load(name); ok {
		return icon.(*ui.SVG)
	}
	paths := map[string]string{
		"play":    `<path d="m9 5 11 7-11 7Z"/>`,
		"pause":   `<path d="M8 5v14M16 5v14"/>`,
		"restart": `<path d="M5 9a8 8 0 1 1-1 6M5 3v6h6"/>`,
		"volume":  `<path d="M4 9h4l5-4v14l-5-4H4ZM17 8a6 6 0 0 1 0 8M20 5a10 10 0 0 1 0 14"/>`,
		"muted":   `<path d="M4 9h4l5-4v14l-5-4H4ZM17 9l5 6M22 9l-5 6"/>`,
		"expand":  `<path d="M14 4h6v6M20 4l-7 7M10 20H4v-6M4 20l7-7"/>`,
		"left":    `<path d="m14 6-6 6 6 6"/>`,
		"right":   `<path d="m10 6 6 6-6 6"/>`,
		"split":   `<path d="M3 12h18M7 8l-4 4 4 4M17 8l4 4-4 4"/>`,
		"folder":  `<path d="M3 7V5h6l2 3h10v12H3Z"/>`,
		"file":    `<path d="M6 3h8l4 4v14H6ZM14 3v5h4M9 12h6M9 16h6"/>`,
		"copy":    `<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 8V3H4v13h4"/>`,
		"check":   `<path d="m5 12 4 4L19 6"/>`,
		"close":   `<path d="m6 6 12 12M18 6 6 18"/>`,
	}
	icon, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths[name] + `</svg>`))
	if err != nil {
		return nil
	}
	actual, _ := mediaIcons.LoadOrStore(name, icon)
	return actual.(*ui.SVG)
}
func mediaIcon(c *ui.Context, name string, size float32, color ui.Color) ui.Element {
	return ui.Icon(c, mediaIconSVG(name)).Size(size, size).TextColor(color).IgnoreInput(true).AccessHidden(true)
}
func mediaButton(c *ui.Context, icon, text, label, tone string, opts Options) ui.Element {
	s := opts.scale()
	button := controlsButtonLook(c, text, tone).Label(label).
		MinHeight(34*s).Padding(7*s, 10*s).Gap(6 * s).Shrink(0)
	ink := c.Theme().Text
	if tone == "primary" {
		ink = c.Theme().AccentText
	}
	if text == "" {
		button.MinWidth(34 * s).Tooltip(label)
	} else {
		button.PaddingStart(32 * s)
	}
	button.DrawOver(func(p *ui.Painter, r ui.Rect) {
		x := r.X + 10*s
		if text == "" {
			x = r.X + (r.W-16*s)/2
		}
		p.SVG(mediaIconSVG(icon), ui.Rect{X: x, Y: r.Y + (r.H-16*s)/2, W: 16 * s, H: 16 * s}, 0, ink)
	})
	return button
}
func mediaFeedback(c *ui.Context, element ui.Element, selected bool, opts Options) ui.Element {
	t := c.Theme()
	fill := ui.Transparent
	if selected {
		fill = t.Accent.Alpha(.11)
	} else if element.Hovered() {
		fill = t.SurfaceHover
	}
	if element.Pressed() {
		fill = t.SurfacePressed
	}
	return element.Background(element.AnimateColor("media:face", fill, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})).Radius(8 * opts.scale())
}
func mediaWidth(e ui.Element) float32 {
	if w := e.Bounds().W; w > 0 {
		return w
	}
	return 560
}
func mediaContainerWidth(c *ui.Context, e ui.Element) float32 {
	if w := e.Bounds().W; w > 0 {
		return w
	}
	c.Invalidate()
	w, _ := c.Size()
	return max(1, w-28)
}
func mediaNumber(node Node, key string, fallback float64) float64 {
	if v, ok := node.Number(key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return fallback
}
func mediaString(value any) string {
	if value == nil {
		return "null"
	}
	return fmt.Sprint(value)
}

func mediaCarousel(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(8 * opts.scale())
	scroll := ui.Local(root, "carousel-scroll", func() ui.ScrollState { return ui.ScrollState{} })
	viewport := mediaContainerWidth(c, root)
	width := min(float32(min(640, max(80, mediaNumber(node, "itemWidth", 240))))*opts.scale(), viewport*.85)
	gap := float32(max(0, mediaNumber(node, "gap", 3))) * 4 * opts.scale()
	maximum := max(0, float32(len(node.Items))*width+float32(max(0, len(node.Items)-1))*gap-viewport)
	if scroll.MaxX > 0 {
		maximum = scroll.MaxX
	}
	root.Children(func() {
		if title := node.String("title"); title != "" || maximum > 1 {
			ui.Row(c).FillWidth().Gap(8 * opts.scale()).AlignItems(ui.Center).Children(func() {
				mediaTitle(c, title, opts)
				ui.Box(c).Grow(1)
				if len(node.Items) > 1 && maximum > 1 {
					first := max(0, int(math.Ceil(float64((scroll.X-.5)/(width+gap)))))
					last := min(len(node.Items)-1, int(math.Floor(float64((scroll.X+viewport-width+.5)/(width+gap)))))
					if last < first {
						first = max(0, int(math.Floor(float64(scroll.X/(width+gap)))))
						last = min(len(node.Items)-1, int(math.Ceil(float64((scroll.X+viewport)/(width+gap))))-1)
					}
					counter := fmt.Sprintf("%d / %d", first+1, len(node.Items))
					if last > first {
						counter = fmt.Sprintf("%d–%d / %d", first+1, last+1, len(node.Items))
					}
					ui.Text(c, counter).FontSize(12 * opts.scale()).FontFeatures("tnum").TextColor(c.Theme().TextMuted).Shrink(0).Tooltip("可见项目")
				}
				if maximum > 1 {
					if mediaButton(c, "left", "", "轮播上一项", "ghost", opts).Disabled(scroll.X <= 1).Clicked() {
						scroll.X = max(0, scroll.X-viewport*.85)
					}
					if mediaButton(c, "right", "", "轮播下一项", "ghost", opts).Disabled(scroll.X >= maximum-1).Clicked() {
						scroll.X = min(maximum, scroll.X+viewport*.85)
					}
				}
			})
		}
		if len(node.Items) == 0 {
			ui.Text(c, "暂无内容").TextColor(c.Theme().TextMuted)
			return
		}
		track := ui.ScrollHorizontal(c).FillWidth().Padding(0, 0, 10*opts.scale()).TrackScroll(scroll).Scrollbars(true).Focusable().Label("轮播轨道")
		track.Children(func() {
			ui.Row(c).Gap(gap).Children(func() {
				for i, child := range node.Items {
					c.Key(i)
					ui.Column(c).Width(width).Shrink(0).Children(func() { nodeView(c, child, opts) })
				}
			})
		})
		// Only the track owns these keys: nested inputs and sliders retain theirs.
		if track.Focused() {
			switch {
			case track.Shortcut(0, ui.KeyLeft):
				scroll.X = max(0, scroll.X-width-gap)
			case track.Shortcut(0, ui.KeyRight):
				scroll.X = min(maximum, scroll.X+width+gap)
			case track.Shortcut(0, ui.KeyHome):
				scroll.X = 0
			case track.Shortcut(0, ui.KeyEnd):
				scroll.X = maximum
			}
		}
	})
	return root
}
