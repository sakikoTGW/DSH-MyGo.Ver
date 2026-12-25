package app

import (
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/slots"
)

// settingsModelsFooter is the native counterpart of the installed shell's
// `renderSlot('settings.models.footer')`. The page only renders registered
// contributions; individual features live in plugin packages.
func (a *desktop) settingsModelsFooter(c *ui.Context) {
	for _, contribution := range slots.ModelsFooter() {
		contribution.Render(c, a)
	}
}

// HostSettingsReady and HostRenderDefaultModel implement slots.ModelsFooterHost
// for the default-model plugin package.
func (a *desktop) HostSettingsReady(c *ui.Context) bool { return a.settingsLoadState(c) }

func (a *desktop) HostRenderDefaultModel(c *ui.Context) { a.globalDefaultModelEditor(c) }
