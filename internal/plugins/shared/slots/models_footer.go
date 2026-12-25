package slots

import (
	"github.com/egoist/mygo/ui"
)

// ModelsFooterHost is the native migration adapter for a `settings.models.footer`
// contribution. It is not a field-for-field mirror of the official client's
// empty footer owner props. The adapter adds access to host-owned rendering while
// a contribution still renders after the Models page's cards, not in its body.
type ModelsFooterHost interface {
	// HostSettingsReady reports whether the settings describe snapshot is readable.
	HostSettingsReady(c *ui.Context) bool
	// HostRenderDefaultModel is a native migration helper, not official footer
	// owner data; it renders the default-model picker owned by the host.
	HostRenderDefaultModel(c *ui.Context)
}

// ModelsFooterContribution is one registered footer contribution.
type ModelsFooterContribution struct {
	ID       string
	Owner    string
	Order    int
	Priority int
	Render   func(c *ui.Context, host ModelsFooterHost)
}

var modelsFooter registry[ModelsFooterContribution]

// RegisterModelsFooter registers one footer contribution and returns an
// idempotent cleanup for this registration only. Higher priority wins for the
// same ID; at equal priority the later registration wins. Removing a winner
// restores any still-registered contribution it shadowed.
func RegisterModelsFooter(contribution ModelsFooterContribution) func() {
	if contribution.ID == "" || contribution.Render == nil {
		return noopCleanup
	}
	return modelsFooter.register(contribution, contribution.ID, contribution.Order, contribution.Priority)
}

// ModelsFooter returns an independent snapshot, stably sorted by Order.
func ModelsFooter() []ModelsFooterContribution {
	return registeredValues(modelsFooter.snapshot())
}
