package app

// refreshBrowserPanel reloads the live page or explicitly restores the last
// address when this tab has only a saved checkpoint.
func (a *desktop) refreshBrowserPanel(state *browserPanelState) bool {
	if state == nil || state.closed {
		return false
	}
	if state.page != nil {
		target := state.target
		if target == "" {
			target = state.restoreURL
		}
		state.address = target
		state.loading = true
		state.clearNotice()
		state.page.Reload()
		return true
	}
	target := state.target
	if target == "" {
		target = state.restoreURL
	}
	if target == "" {
		return false
	}
	state.navigate(a, target)
	return true
}
