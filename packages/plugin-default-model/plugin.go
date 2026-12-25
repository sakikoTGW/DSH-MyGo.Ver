// Package defaultmodel is the first DSH-MyGo plugin: it contributes the global
// default-model picker to the Models settings page's official
// `settings.models.footer` slot.
package defaultmodel

import (
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/slots"
)

// ID is the plugin identity published in mygo.plugin.json.
const ID = "com.dsh.mygo.plugin.default-model"

// Register adds this plugin's settings.models.footer contribution. It runs from
// init so importers and tests share the same registration.
func init() { Register() }

func Register() {
	slots.RegisterModelsFooter(slots.ModelsFooterContribution{
		ID: ID,
		Render: func(c *ui.Context, host slots.ModelsFooterHost) {
			if !host.HostSettingsReady(c) {
				return
			}
			host.HostRenderDefaultModel(c)
		},
	})
}
