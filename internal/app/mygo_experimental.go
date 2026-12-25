package app

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/nativeplugin"
)

// mygoFeatureDomain and mygoFeatureSlot are a MyGo-native host extension used
// to contribute settings to a plugin's own card. They are not DSH Plugin
// Manager slots; the host renders them as content owned by the declaring plugin.
const (
	mygoFeatureDomain = "plugins"
	mygoFeatureSlot   = "plugins.features"
)

// mygoBandColor is MyGO!!!!!'s band colour (#3388BB), the brand mark these
// MyGo-only features carry. It stays a tint over the panel so it reads as a
// category, not as another state colour.
var mygoBandColor = ui.Hex("#3388BB")

// mygoFeatureArtworkSVG is the fallback MyGo.Ver artwork: one workspace tile
// wired to its own data cylinder. A contribution that declares no icon uses it.
const mygoFeatureArtworkSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="30" height="30" viewBox="0 0 30 30" fill="none">
  <rect x="3.25" y="3.25" width="12.5" height="12.5" rx="3.5" stroke="#3388BB" stroke-width="1.7"/>
  <path d="M16.25 6.75h3.75a2.25 2.25 0 0 1 2.25 2.25v3.75" stroke="#3388BB" stroke-width="1.7" stroke-linecap="round" opacity="0.45"/>
  <ellipse cx="20.75" cy="18.6" rx="5.5" ry="2.4" stroke="#3388BB" stroke-width="1.7"/>
  <path d="M15.25 18.6v6c0 1.33 2.46 2.4 5.5 2.4s5.5-1.07 5.5-2.4v-6" stroke="#3388BB" stroke-width="1.7" stroke-linecap="round"/>
</svg>`

var (
	mygoArtworkOnce sync.Once
	mygoArtwork     ui.ImageSource
)

func mygoFeatureArtwork() ui.ImageSource {
	mygoArtworkOnce.Do(func() {
		if svg, err := ui.ParseSVG([]byte(mygoFeatureArtworkSVG)); err == nil {
			mygoArtwork = svg
		}
	})
	return mygoArtwork
}

// The MyGo badge uses the same compact treatment as the experimental tag.
func mygoTag(c *ui.Context, label string) {
	ink := mygoBandColor
	if c.Theme().Dark {
		ink = ui.Hex("#78c8f6")
	}
	appText(c, label).FontSize(11).FontWeight(500).FixedLineHeight(18).Padding(0, 7).Height(18).Radius(9).
		Background(ink.Alpha(.12)).TextColor(ink).Shrink(0)
}

// mygoFeatureSettings draws one setting a plugin contributes through MyGo's
// `plugins.features` extension as content of the owning plugin's details.
// It has no independent artwork, identity badge or card. Until the host has a
// persisted value and a write path for this setting, its switch stays disabled.
func mygoFeatureSettings(c *ui.Context, feature nativeplugin.SlotContribution) {
	f := feature
	title := localizedText(c, f.DeclaredTitle, f.DeclaredTitleEN)
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
			appText(c, title).FontSize(13).FontWeight(500).FixedLineHeight(18).Grow(1).MinWidth(0)
			appText(c, localizedText(c, "不可用", "Unavailable")).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
			value := false
			tip := localizedText(c, f.Tooltip, f.TooltipEN)
			if tip == "" || tip == "敬请期待" || tip == "Coming soon" {
				tip = localizedText(c, "此版本尚未接入设置保存。", "Saving this setting is not available in this version.")
			}
			ui.Switch(c, &value).Disabled(true).Label(title).Tooltip(tip)
		})
		if description := localizedText(c, f.Description, f.DescriptionEN); description != "" {
			appText(c, description).FontSize(12).TextColor(c.Theme().TextMuted).
				FixedLineHeight(18).FillWidth()
		}
		small(c, localizedText(c, "此版本尚未接入设置保存。", "Saving this setting is not available in this version.")).
			FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
	})
}
