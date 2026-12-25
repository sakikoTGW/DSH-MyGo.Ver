package app

// openRightbarFileNoContext opens one file in the docked document preview from a
// callback that has no build pass (a Markdown link's click), the official
// `openFile` destination. It reports whether the dock could take it; the caller
// falls back to the plain preview.
func (a *desktop) openRightbarFileNoContext(path string) bool {
	if path == "" || a.sessionID == "" || !a.nativeWorkspaceAvailable() {
		return false
	}
	tab := a.openRightbarRecord("text", path, false)
	if tab == nil {
		return false
	}
	state := a.rightbarPanelOwner()
	surface := a.rightbarDockSurface(state)
	surface.SetExpanded(true)
	if pane := a.nativeWorkspace.sessions[a.sessionID]; pane != nil {
		pane.file, pane.open = path, true
	}
	if a.window != nil {
		a.window.Update(func() {})
	}
	return true
}
