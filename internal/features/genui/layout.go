package genui

import "github.com/egoist/mygo/ui"

func textView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	size, weight, lh := float32(14)*s, 400, float32(1.65)
	switch node.String("size") {
	case "display":
		size, weight, lh = 28*s, 800, 1.25
	case "h1":
		size, weight, lh = 24*s, 800, 1.25
	case "h2":
		size, weight, lh = 19*s, 700, 1.3
	case "h3":
		size, weight, lh = 16*s, 650, 1.45
	case "muted":
		size, lh = 13*s, 1.6
	case "caption":
		size, lh = 12*s, 1.6
	}
	color := c.Theme().Text
	if node.String("size") == "muted" || node.String("size") == "caption" {
		color = c.Theme().TextMuted
	}
	if tone := node.String("tone"); tone != "" {
		color = basicsTone(c, tone)
	}
	opts.basics.inlineWeight = weight
	e := basicsInline(c, node.String("content"), size, color, opts).FontWeight(weight).LineHeight(lh)
	if node.Bool("mono") {
		e = e.Font("Consolas").FontFeatures("tnum")
	}
	if node.String("align") == "center" || (node.String("align") == "" && node.Bool("center")) {
		e = e.TextAlign(ui.Center)
	} else if node.String("align") == "right" {
		e = e.TextAlign(ui.End)
	}
	return e
}
func rowView(c *ui.Context, node Node, opts Options) ui.Element {
	narrow := basicsNarrow(c, opts)
	row := basicsLayout(ui.Row(c).FillWidth().Gap(12*opts.scale()).AlignItems(ui.Center), node, opts)
	if narrow || node.Bool("wrap") {
		row = row.Wrap()
	}
	row.Children(func() {
		childOpts := opts
		childOpts.basics.inRow, childOpts.basics.rowNarrow = true, narrow
		for _, item := range node.Items {
			if !conditionMatches(item.Any("when"), opts.State) {
				continue
			}
			e := nodeView(c, item, childOpts)
			if narrow {
				e.FillWidth().BasisPercent(100).Grow(1).Shrink(1)
			} else {
				switch item.Type {
				case "card":
					e.Width(0).Basis(0).Grow(1).Shrink(1).AlignSelf(ui.Stretch)
				case "stat":
					e.Width(0).Basis(140 * opts.scale()).Grow(1).Shrink(1).AlignSelf(ui.Stretch)
				}
			}
		}
		if node.Bool("spacer") {
			ui.Box(c).Grow(1)
		}
	})
	return row
}
func colView(c *ui.Context, node Node, opts Options) ui.Element {
	col := basicsLayout(ui.Column(c).Gap(12*opts.scale()), node, opts)
	if width, ok := node.Number("width"); ok && width > 0 && !opts.basics.rowNarrow {
		col = col.WidthPercent(float32(basicsClamp(width, 1, 100))).BasisPercent(float32(basicsClamp(width, 1, 100))).Shrink(1)
	}
	childOpts := opts
	childOpts.basics.inRow, childOpts.basics.rowNarrow = false, false
	col.Children(func() {
		for _, item := range node.Items {
			if conditionMatches(item.Any("when"), opts.State) {
				nodeView(c, item, childOpts)
			}
		}
	})
	return col
}
func gridView(c *ui.Context, node Node, opts Options) ui.Element {
	cols := 2
	if n, ok := node.Number("cols"); ok {
		cols = int(basicsClamp(n, 1, 12))
	}
	if basicsNarrow(c, opts) {
		cols = 1
	}
	grid := basicsLayout(ui.Grid(c).FillWidth().Columns(cols).Gap(12*opts.scale()).AlignItems(ui.Start), node, opts)
	childOpts := opts
	childOpts.basics.inRow, childOpts.basics.rowNarrow = false, false
	grid.Children(func() {
		for _, item := range node.Items {
			if !conditionMatches(item.Any("when"), opts.State) {
				continue
			}
			span := 1
			if n, ok := item.Number("span"); ok {
				span = int(basicsClamp(n, 1, float64(cols)))
			}
			cell := ui.Column(c).FillWidth().ColumnSpan(span)
			cell.Children(func() { nodeView(c, item, childOpts) })
		}
	})
	return grid
}
func cardView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	color := c.Theme().Text
	card := ui.Column(c).FillWidth().Gap(12 * s)
	if len(node.Items) > 0 {
		card = basicsSurface(c, card.Padding(16*s), opts)
		if tone := node.String("tone"); tone != "" {
			color = basicsTone(c, tone)
			card = card.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, color.Alpha(.055), 14*s)
			})
		}
		if accent := node.String("accent"); accent != "" {
			color = basicsThemeColor(c, accent, color)
			card = card.Background(basicsSurfaceColor(c)).Border(1, c.Theme().Border.Mix(color, .18))
		}
		if node.Bool("flat") {
			card = card.Background(c.Theme().Text.Alpha(.025)).Border(1, c.Theme().Border).Draw(func(_ *ui.Painter, _ ui.Rect) {})
		}
	} else {
		card = card.Gap(4 * s)
	}
	card = basicsLayout(card, node, opts)
	childOpts := opts
	childOpts.basics.inCard, childOpts.basics.inRow, childOpts.basics.rowNarrow = true, false, false
	card.Children(func() {
		if eyebrow := node.String("eyebrow"); eyebrow != "" {
			basicsInline(c, eyebrow, 13*s, c.Theme().TextMuted, opts).FontWeight(500).FillWidth().Wrap()
		}
		if title := node.String("title"); title != "" {
			basicsInline(c, title, 16*s, color, opts).FontWeight(650).LetterSpacing(-.16 * s).FillWidth().Wrap()
		}
		for i, item := range node.Items {
			e := nodeView(c, item, childOpts)
			if i == len(node.Items)-1 {
				e.Grow(1).MinHeight(0)
				if item.Type == "col" || item.Type == "chart" {
					e.Justify(ui.Center)
				}
			}
		}
	})
	return card
}
func dividerView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	label := node.String("label")
	if label == "" {
		return ui.Box(c).FillWidth().Height(s).MarginY(4 * s).Background(c.Theme().Border)
	}
	row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12 * s).MarginY(24 * s)
	row.Children(func() {
		ui.Box(c).Height(s).Grow(1).Background(c.Theme().Border)
		basicsInline(c, label, 12.5*s, c.Theme().TextMuted, opts).FontWeight(600).TextAlign(ui.Center)
		ui.Box(c).Height(s).Grow(1).Background(c.Theme().Border)
	})
	return row
}
func heroView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	tone := node.String("tone")
	if tone == "" {
		tone = "accent"
	}
	color := basicsTone(c, tone)
	box := basicsLayout(basicsSurface(c, ui.Column(c).FillWidth().Padding(20*s).Gap(8*s).Clip(), opts), node, opts)
	box.Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(r, color.Alpha(.035), 14*s) })
	box.Children(func() {
		eyebrow, legacy := node.String("eyebrow"), node.String("label")
		if eyebrow == "" {
			eyebrow, legacy = legacy, ""
		}
		if eyebrow != "" {
			basicsInline(c, eyebrow, 13*s, c.Theme().TextMuted, opts).FontWeight(500).FillWidth().Wrap()
		}
		ui.Row(c).FillWidth().Gap(12 * s).AlignItems(ui.Baseline).Wrap().Children(func() {
			if value := node.String("value"); value != "" {
				basicsMetric(c, box, value, 52*s, c.Theme().Text, true, opts, .44).FontWeight(750).LineHeight(1).LetterSpacing(-52 * .028 * s).FontFeatures("tnum")
			}
			if delta := node.String("delta"); delta != "" {
				basicsDelta(c, delta, opts)
			}
			basicsSpark(c, node, color, opts)
		})
		if legacy != "" && legacy != eyebrow {
			basicsInline(c, legacy, 13.5*s, c.Theme().TextMuted, opts).FillWidth().Wrap()
		}
		if title := node.String("title"); title != "" {
			basicsInline(c, title, 19*s, c.Theme().Text, opts).FontWeight(700).LineHeight(1.3).LetterSpacing(-.19 * s).FillWidth().Wrap()
		}
		if sub := node.String("subtitle"); sub != "" {
			basicsInline(c, sub, 13.5*s, c.Theme().TextMuted, opts).LineHeight(1.6).FillWidth().Wrap()
		}
	})
	return box
}
func deltaColor(c *ui.Context, delta string) ui.Color {
	if len(delta) > 0 && (delta[0] == '-' || []rune(delta)[0] == '−') {
		return c.Theme().Danger
	}
	return c.Theme().Success
}
