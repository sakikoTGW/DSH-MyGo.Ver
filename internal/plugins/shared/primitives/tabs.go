package primitives

import "github.com/egoist/mygo/ui"

// TabSpec is one tab of a Tabs row.
type TabSpec struct {
	// Label is the tab's text.
	Label string
	// Disabled leaves the tab out of the keys' and the pointer's way.
	Disabled bool
}

// TabsProps is the IR attribute subset Tabs reads.
type TabsProps struct {
	// Selected is "selected", the index of the tab chosen.
	Selected *int
	// Tabs are the tabs, in order.
	Tabs []TabSpec
	// Small is "size": `sm` gives 30 DIP tabs on a 2 DIP inset.
	Small bool
	// OnChange is "onChange", called with the newly chosen index.
	OnChange func(int)
}

// Tabs renders ui-primitives/src/SegmentedTabs.tsx.
//
// A track on `bg-module-platform` with a 4 DIP inset and 16 DIP corners (2 and
// 14 at the small size), holding 34 DIP tabs (30 small) of equal width with 12
// DIP side padding and 12 DIP corners, 14/20 in `label-secondary`. The chosen
// tab takes `bg-layer-3` over a 0.5 DIP `border-l3` stroke and
// `label-primary` at weight 500.
//
// The official control slides one indicator behind the row over 180ms; a tab
// here holds its own selected face, which is where that indicator rests. Clicks,
// the arrow keys, Home and End choose a tab, as the official tab list does.
func Tabs(c *ui.Context, pal Palette, p TabsProps) ui.Element {
	parts := ui.TabsBase(c, p.Selected, len(p.Tabs))
	inset := float32(4)
	radius := RadiusLG
	height := TabHeight
	if p.Small {
		inset, radius, height = 2, RadiusMD+2, TabHeightSM
	}
	track := parts.List.Gap(0).Padding(inset).Radius(radius).
		Background(pal.BgModulePlatform).Shrink(0)
	track.Children(func() {
		for i, spec := range p.Tabs {
			tab := parts.Tab(i).Grow(1).Height(height).Padding(0, 12).
				Radius(RadiusMD).Center().Gap(0).
				FontSize(FontSizeBody).FixedLineHeight(LineHeightLabel).
				Cursor(ui.CursorPointer).FocusRingOffset(-2)
			selected := p.Selected != nil && *p.Selected == i
			switch {
			case selected:
				tab = tab.Background(pal.BgLayer3).Border(0.5, pal.BorderL3).
					TextColor(pal.LabelPrimary).FontWeight(500)
			default:
				tab = tab.Background(ui.Transparent).TextColor(pal.LabelSecondary)
				if tab.Hovered() {
					tab = tab.TextColor(pal.LabelPrimary)
				}
			}
			if spec.Disabled {
				tab = tab.Disabled(true).DimDisabled(false).Opacity(0.4).
					Cursor(ui.CursorNotAllowed)
			}
			label := spec.Label
			tab.Children(func() { ui.Text(c, label) })
		}
	})
	if p.Selected != nil && parts.List.Changed() && p.OnChange != nil {
		p.OnChange(*p.Selected)
	}
	return track
}
