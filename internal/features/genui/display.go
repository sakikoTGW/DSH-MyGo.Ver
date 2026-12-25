package genui

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"sort"
	"strings"
	"unicode/utf16"
)

func statView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	hero := node.String("size") == "hero"
	box := ui.Column(c).FillWidth().Gap(4 * s)
	if !opts.basics.inCard {
		box = basicsSurface(c, box, opts).Clip()
		if hero {
			box = box.Padding(18*s, 20*s, 20*s)
		} else {
			box = box.Padding(14*s, 16*s, 15*s)
		}
	}
	box = basicsLayout(box, node, opts)
	box.Children(func() {
		labelSize := float32(12.5)
		if hero {
			labelSize = 13.5
		}
		if label := node.String("label"); label != "" {
			basicsInline(c, label, labelSize*s, c.Theme().TextMuted, opts).LineHeight(1.4).FillWidth()
		}
		size, ratio := float32(34), float32(.5)
		if hero {
			size, ratio = 44, .46
		}
		lh := float32(1.05)
		if hero {
			lh = 1.02
		}
		basicsMetric(c, box, node.String("value"), size*s, c.Theme().Text, hero, opts, ratio).FontWeight(700).LineHeight(lh).LetterSpacing(-size * .03 * s).FontFeatures("tnum")
		if delta := node.String("delta"); delta != "" {
			basicsDelta(c, delta, opts).AlignSelf(ui.Start)
		}
		basicsSpark(c, node, c.Theme().Accent, opts)
	})
	return box
}
func basicsDelta(c *ui.Context, delta string, opts Options) ui.Element {
	color := deltaColor(c, delta)
	s := opts.scale()
	e := ui.Row(c).AlignSelf(ui.Start).Background(color.Alpha(.08)).Radius(99*s).Padding(2*s, 7*s)
	e.Children(func() { basicsInline(c, delta, 12.5*s, color, opts).FontWeight(600) })
	return e
}
func badgeView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	color := basicsTone(c, node.String("tone"))
	if node.String("tone") == "" {
		color = c.Theme().TextMuted
	}
	badge := basicsLayout(ui.Row(c).Padding(3*s, 9*s).Gap(5*s).Radius(99*s).Background(color.Alpha(.09)).AlignItems(ui.Center), node, opts)
	if !opts.basics.inRow {
		badge.AlignSelf(ui.Start)
	}
	badge.Children(func() {
		if icon := node.String("icon"); icon != "" {
			if basicsIconSVG(icon) != nil {
				basicsGlyph(c, icon, 12.5*s, color)
			} else {
				ui.Text(c, icon).FontSize(12.5 * s).TextColor(color)
			}
		}
		basicsInlineLabel(c, node.String("label"), 12.5*s, color, opts).FontWeight(500).LineHeight(1.5).LetterSpacing(.125 * s)
	})
	return badge
}
func progressView(c *ui.Context, node Node, opts Options) ui.Element {
	value, _ := node.Number("value")
	value = basicsClamp(value, 0, 100)
	s := opts.scale()
	label, valueLabel := node.String("label"), node.String("valueLabel")
	hasLabel, hasValue := node.Any("label") != nil, node.Any("valueLabel") != nil
	if node.String("variant") == "ring" {
		row := ui.Row(c).Gap(12*s).AlignItems(ui.Center).Role(ui.RoleProgress).Range(0, 100, value).Label(label)
		row.Children(func() {
			basicsRing(c, value, opts)
			if hasLabel || hasValue {
				ui.Column(c).Gap(2 * s).Children(func() {
					if hasLabel {
						basicsInlineLabel(c, label, 14.5*s, c.Theme().Text, opts).FontWeight(650)
					}
					if hasValue {
						basicsInline(c, valueLabel, 12.5*s, c.Theme().TextMuted, opts)
					}
				})
			}
		})
		return row
	}
	box := ui.Column(c).FillWidth().Gap(8*s).Role(ui.RoleProgress).Range(0, 100, value).Label(label)
	box.Children(func() {
		if hasLabel || hasValue {
			ui.Row(c).FillWidth().Gap(12 * s).AlignItems(ui.Center).Children(func() {
				basicsInline(c, label, 12.5*s, c.Theme().TextMuted, opts).Grow(1)
				if hasValue {
					basicsInline(c, valueLabel, 13*s, c.Theme().Text, opts).FontFeatures("tnum").FontWeight(550)
				}
			})
		}
		basicsProgressTrack(c, node, value, opts)
		if target, ok := node.Number("target"); ok {
			ui.Text(c, fmt.Sprintf("目标 %g%%", basicsClamp(target, 0, 100))).FontSize(12 * s).TextColor(c.Theme().TextMuted).AlignSelf(ui.End).FontFeatures("tnum")
		}
	})
	return box
}
func listView(c *ui.Context, node Node, opts Options) ui.Element { return basicsList(c, node, opts) }
func keyValueView(c *ui.Context, node Node, opts Options) ui.Element {
	pairs := node.Objects("pairs")
	if len(pairs) == 0 {
		if fields, ok := node.Any("pairs").(map[string]any); ok {
			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				pairs = append(pairs, Node{Fields: map[string]any{"key": key, "value": fmt.Sprint(fields[key])}})
			}
		}
	}
	s := opts.scale()
	box := basicsLayout(ui.Column(c).FillWidth(), node, opts)
	box.Children(func() {
		for _, pair := range pairs {
			key := pair.String("key")
			if key == "" {
				key = pair.String("label")
			}
			ui.Row(c).FillWidth().Padding(8*s, 0).Gap(16 * s).AlignItems(ui.Baseline).Children(func() {
				basicsInline(c, key, 13*s, c.Theme().TextMuted, opts).Width(116 * s).Shrink(0).FontWeight(500)
				basicsInline(c, pair.String("value"), 14*s, c.Theme().Text, opts).Grow(1).FontWeight(500).LineHeight(1.5).FontFeatures("tnum")
			})
		}
	})
	return box
}
func calloutView(c *ui.Context, node Node, opts Options) ui.Element {
	tone := node.String("tone")
	if tone == "" {
		tone = "info"
	}
	s := opts.scale()
	color := basicsTone(c, tone)
	box := ui.Column(c).FillWidth().Padding(14*s, 16*s).Gap(5 * s).Radius(12 * s).Background(color.Alpha(.065))
	box = basicsLayout(box, node, opts)
	box.Children(func() {
		if node.Any("title") != nil {
			basicsInline(c, node.String("title"), 14*s, color, opts).FontWeight(650).LetterSpacing(-.08 * s).FillWidth().LineHeight(1.65)
		}
		basicsInline(c, node.String("content"), 13.5*s, c.Theme().TextMuted, opts).FillWidth().LineHeight(1.65)
	})
	return box
}
func stepsView(c *ui.Context, node Node, opts Options) ui.Element { return basicsSteps(c, node, opts) }
func timelineView(c *ui.Context, node Node, opts Options) ui.Element {
	return basicsTimeline(c, node, opts)
}
func blocksView(c *ui.Context, node Node, opts Options) ui.Element {
	return basicsBlocks(c, node, opts)
}
func avatarView(c *ui.Context, node Node, opts Options) ui.Element {
	name := node.String("name")
	initial := "?"
	if runes := []rune(name); len(runes) > 0 {
		initial = strings.ToUpper(string(runes[0]))
	}
	s := opts.scale()
	size := float32(32) * s
	if n, ok := node.Number("size"); ok {
		size = float32(basicsClamp(n, 16, 128)) * s
	}
	palette := []ui.Color{ui.RGB(122, 170, 255), ui.RGB(86, 134, 254), ui.RGB(77, 147, 248), ui.RGB(78, 209, 126), ui.RGB(247, 173, 49), ui.RGB(242, 90, 90), ui.RGB(183, 200, 254), ui.RGB(173, 178, 184)}
	hash := uint32(0)
	for _, r := range utf16.Encode([]rune(name)) {
		hash = hash*31 + uint32(r)
	}
	color := basicsThemeColor(c, node.String("color"), palette[int(hash)%len(palette)])
	box := ui.Box(c).Size(size, size).Shrink(0).Radius(size/2).Background(color).Border(s, ui.RGBA(255, 255, 255, .14)).Center().Clip().Role(ui.RoleImage).Label(name)
	var image ui.ImageSource
	if src := node.String("src"); src != "" {
		image, _ = mediaLoadImage(c, box, opts.mediaURL(src))
	}
	box.Children(func() {
		if image != nil {
			ui.Image(c, image).Fill().Fit(ui.Cover).IgnoreInput(true)
		} else {
			ui.Text(c, initial).FontSize(13.5 * s).FontWeight(700).TextColor(ui.RGB(255, 255, 255))
		}
	})
	return box
}
func iconView(c *ui.Context, node Node, opts Options) ui.Element {
	size := basicsIconSize(node) * opts.scale()
	color := basicsTone(c, node.String("tone"))
	label := strings.TrimSpace(node.String("label"))
	glyph := func() {
		if basicsIconSVG(node.String("name")) == nil {
			ui.Box(c).Size(size*.4, size*.4).Radius(size * .2).Background(color.Alpha(.55))
		} else {
			basicsGlyph(c, node.String("name"), size, color)
		}
	}
	box := ui.Box(c).Size(size, size).Center()
	if node.Bool("tile") {
		box = box.Size(size+14*opts.scale(), size+14*opts.scale()).Radius(10 * opts.scale()).Background(color.Alpha(basicsTint(c)))
	}
	if label != "" {
		box = box.Role(ui.RoleImage).Label(label)
	} else {
		box = box.Role(ui.RoleNone).IgnoreInput(true)
	}
	box.Children(glyph)
	return box
}
