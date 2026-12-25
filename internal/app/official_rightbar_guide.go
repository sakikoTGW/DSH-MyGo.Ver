package app

import "github.com/egoist/mygo/ui"

// rightbarGuideBody mirrors GuideBody, including safe centering and the
// shrinking 10% bottom spacer that lifts the entries by 5% of their own pane.
func rightbarGuideBody(a *desktop, c *ui.Context) {
	state := a.rightbarPanel()
	entries := []rightbarTabDefinition{}
	for _, def := range rightbarTabs() {
		if def.GuideTitle != "" {
			entries = append(entries, def)
		}
	}
	heroInk := ui.Hex("#e5e5e5")
	if c.Theme().Dark {
		heroInk = ui.Hex("#3c3c3d")
	}
	_, border, _ := newSessionColors(c.Theme().Dark)
	viewport := ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).TrackScroll(&state.guideScroll)
	height := viewport.LayoutBounds().H
	if height == 0 || height != state.guideHeight {
		state.guideHeight = height
		c.Invalidate()
	}
	// Scroll content has no definite percentage height in the native layout.
	// Measure this viewport, including split and floating panes, instead.
	minimum := float32(28 + 56 + 16 + 14)
	for _, def := range entries {
		entryHeight := float32(56)
		if len(entries) <= 4 && def.GuideDescription != "" {
			entryHeight = 67
		}
		minimum += entryHeight + 14
	}
	// Keep all actions in view in a small tool window. Drop decoration first,
	// then descriptions. The scroll container still serves very short splits.
	compact := height > 0 && height < minimum
	gap, padding, tileHeight := float32(14), float32(14), float32(56)
	describe := len(entries) <= 4
	if compact {
		gap, padding, tileHeight = 8, 8, 55
		if height < 28+float32(len(entries))*(tileHeight+gap)-gap {
			describe = false
			padding, tileHeight = 6, 40
		}
	}
	lift := max(float32(0), min(height*.1, height-minimum))
	viewport.Children(func() {
		ui.Column(c).FillWidth().MinHeight(height).Padding(14, 24).Gap(gap).Center().Children(func() {
			if !compact {
				glyph(c, "rightbar-compass", 56).Shrink(0).TextColor(heroInk).Margin(0, 0, 16, 0)
			}
			for _, def := range entries {
				described := describe && def.GuideDescription != ""
				entry := ui.ButtonBase(c.Key(def.Kind)).Row().FillWidth().MaxWidth(380).MinHeight(tileHeight).Shrink(0).
					Padding(padding, 20).Gap(14).AlignItems(ui.Center).Radius(20).
					Border(.5, border).Background(ui.Hex(sessionPanelLayer1(c.Theme().Dark))).
					Label(officialText(c, def.GuideTitle))
				if entry.Hovered() {
					entry = entry.Background(c.Theme().SurfaceHover)
				}
				entry.Children(func() {
					ui.Box(c).Size(26, 26).Shrink(0).Center().Children(func() {
						size := float32(22)
						if described {
							size = 26
						}
						rightbarGuideEntryGlyph(c, def.Kind, size)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						appText(c, officialText(c, def.GuideTitle)).FontSize(14).FixedLineHeight(19.6).SingleLine()
						if described {
							appText(c, officialText(c, def.GuideDescription)).FontSize(11).FixedLineHeight(15.4).TextColor(c.Theme().TextMuted).SingleLine()
						}
					})
				})
				if entry.Clicked() {
					tab := a.openRightbarRecord(def.Kind, "", true)
					if tab != nil && def.Kind == "terminal" {
						a.startTerminalRecord(tab)
					}
					c.Invalidate()
				}
			}
			if !compact {
				ui.Box(c).Height(lift).Shrink(1)
			}
		})
	})
}

func rightbarGuideEntryGlyph(c *ui.Context, kind string, size float32) ui.Element {
	switch kind {
	case "files":
		return glyph(c, "rightbar-guide-files", size)
	case "browser":
		return glyph(c, "rightbar-guide-browser", size)
	case "terminal":
		return glyph(c, "rightbar-guide-terminal", size)
	default:
		return glyph(c, "rightbar-guide-cube", size).TextColor(c.Theme().TextMuted)
	}
}

func init() {
	registerRightbarTab(rightbarTabDefinition{Kind: "guide", ID: "@deepseek-ai/dsh-client-ui-sidebar-right/guide", Title: "开始", Priority: "builtin", Body: rightbarGuideBody})
}
