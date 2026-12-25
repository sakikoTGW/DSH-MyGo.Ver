package app

import "dsh-mygo/internal/features/sidebar/sidebarfiles"

// loadFilesSearchPreferences restores one root-owned book. Panes read this book
// directly, including panes retained by another dock or floating window.
func (a *desktop) loadFilesSearchPreferences(stored map[string]any) {
	owner := a.rightbarWindowRoot()
	if owner.searchPrefs == nil {
		owner.searchPrefs = make(map[string]sidebarfiles.SearchPreferences, len(stored))
	}
	for root, value := range stored {
		key := sidebarfiles.WorkspaceKey(root)
		if _, exists := owner.searchPrefs[key]; !exists {
			owner.searchPrefs[key] = sidebarfiles.ReadSearchPreferences(value)
		}
	}
}

// savedFilesSearchPreferences shares the client-preferences writer so ordinary
// appearance/settings saves preserve the Files book as well.
func (a *desktop) savedFilesSearchPreferences() map[string]any {
	stored := map[string]any{}
	for root, preferences := range a.rightbarWindowRoot().searchPrefs {
		if changed, ok := sidebarfiles.ChangedSearchPreferences(preferences); ok {
			stored[root] = changed
		}
	}
	return stored
}
