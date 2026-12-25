package primitives

import "github.com/egoist/mygo/ui"

// DisclosureRowProps is the IR attribute subset DisclosureRow reads.
//
// DisclosureRow.tsx is the shared 24 DIP process row: a leading icon, a title,
// an optional header accessory and the content it discloses.
type DisclosureRowProps struct {
	// Title is the row's text, and the accessible name of its toggle.
	Title string
	// Open is "open", whether the content shows.
	Open *bool
	// Expandable is "expandable": the row has a toggle at all.
	Expandable bool
	// Icon is the leading icon, replaced by a chevron while the row is open.
	Icon *ui.SVG
	// ExpandOnRowClick makes the whole title row the disclosure target
	// instead of the leading 16 DIP box.
	ExpandOnRowClick bool
	// PreviewChevron keeps the down chevron while the row is collapsed instead
	// of the icon, as the official hover preview does.
	PreviewChevron bool
	// CollapsedContent builds the extra content shown beside the title while
	// the row is collapsed.
	CollapsedContent func(c *ui.Context, row ui.Element)
	// HeaderAccessory builds an independent action beside the title.
	HeaderAccessory func(c *ui.Context, header ui.Element)
	// Contents builds the disclosed content, shown while Open.
	Contents func(c *ui.Context, body ui.Element)
	// OnToggle is "onToggle", called when the toggle is activated, after Open
	// has taken the new value.
	OnToggle func()
}

// DisclosureRow renders ui-primitives/src/DisclosureRow.tsx.
//
// A column holding a 24 DIP header: a 16 DIP leading box 6 DIPs before the
// title, the title at 13/24 in `label-tertiary` turning to `label-secondary`
// while the pointer is on the row, and an 8 DIP gap to the header accessory. The
// leading box shows the up chevron while the row is open and the down chevron
// while it is closed, at 14 DIPs inside its 16 DIP box; a row that is not
// expandable shows its icon there instead. A click on the leading box — or on the
// title row when ExpandOnRowClick is set — toggles it, as do Enter and Space
// while it has the focus; the content follows while Open.
//
// The running shimmer (`TextShimmer`) is not reproduced: a running row is drawn
// in the same colors without the animation. The chevron's hover cross-fade is a
// redraw rather than a CSS opacity transition.
func DisclosureRow(c *ui.Context, pal Palette, p DisclosureRowProps) ui.Element {
	open := p.Open != nil && *p.Open
	toggled := false
	root := ui.Column(c).WidthPercent(100).Shrink(0)
	root.Children(func() {
		header := ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0)
		color := pal.LabelTertiary
		if header.Hovered() {
			color = pal.LabelSecondary
		}
		header.Children(func() {
			leading := func() {
				switch {
				case p.Expandable && open:
					glyphBox(c, glyphChevronUp, 14, color)
				case p.Icon != nil && !p.PreviewChevron:
					ui.Icon(c, p.Icon).Size(14, 14)
				case p.Expandable:
					glyphBox(c, glyphChevronDown, 14, color)
				}
			}
			if p.Expandable && !p.ExpandOnRowClick {
				button := ui.ButtonBase(c).Size(16, DisclosureHeight).Shrink(0).
					Padding(0).Margin(0, 6, 0, 0).Radius(RadiusXS).Label(p.Title).
					Cursor(ui.CursorPointer)
				button.Children(leading)
				if button.Clicked() {
					toggled = true
				}
			} else {
				ui.Box(c).Size(16, DisclosureHeight).Shrink(0).
					Margin(0, 6, 0, 0).Center().Children(leading)
			}
			if p.ExpandOnRowClick && p.Expandable {
				target := ui.ButtonBase(c).Grow(1).Height(DisclosureHeight).
					Padding(0).Radius(RadiusXS).Label(p.Title).
					Cursor(ui.CursorPointer).AlignItems(ui.Center).Gap(4)
				target.Children(func() { disclosureTitle(c, p, color) })
				if target.Clicked() {
					toggled = true
				}
			} else {
				disclosureTitle(c, p, color)
			}
			if p.HeaderAccessory != nil {
				accessory := ui.Row(c).Shrink(0)
				accessory.Children(func() { p.HeaderAccessory(c, accessory) })
			}
		})
	})
	if toggled && p.Open != nil {
		*p.Open = !*p.Open
		open = *p.Open
		if p.OnToggle != nil {
			p.OnToggle()
		}
	}
	if open && p.Contents != nil {
		root.Children(func() {
			body := ui.Column(c).WidthPercent(100).Shrink(0)
			body.Children(func() { p.Contents(c, body) })
		})
	}
	return root
}

// disclosureTitle builds the title and the collapsed content of a disclosure
// row: 13/24 text with a 4 DIP gap before the collapsed extra content.
func disclosureTitle(c *ui.Context, p DisclosureRowProps, color ui.Color) ui.Element {
	row := ui.Row(c).Shrink(1).Height(DisclosureHeight).
		AlignItems(ui.Center).Gap(4)
	row.Children(func() {
		ui.Text(c, p.Title).FontSize(FontSizeLabel).
			FixedLineHeight(DisclosureHeight).TextColor(color)
		if p.CollapsedContent != nil {
			collapsed := ui.Row(c).Shrink(1)
			collapsed.Children(func() { p.CollapsedContent(c, collapsed) })
		}
	})
	return row
}
