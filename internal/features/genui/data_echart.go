package genui

import "github.com/egoist/mygo/ui"

// EChart renders the complete official ECharts option and original presets as
// live SVG geometry, drawn by MyGo and hit-tested by the retained chart engine.
func dataEchart(c *ui.Context, node Node, opts Options) ui.Element {
	return dataEchartsNative(c, node, opts)
}
