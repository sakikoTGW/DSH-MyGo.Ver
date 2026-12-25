package app

import (
	"os"

	"github.com/egoist/mygo/ui"
)

// openConversationFile follows the official openFile → sidebarRight.openResource
// → document preview flow, sharing the file menu's session and workspace checks.
func (a *desktop) openConversationFile(c *ui.Context, path string) {
	abs := a.resolveToolPath(path)
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		if err := openExternalPath(abs); err != nil {
			a.notice = err.Error()
		}
		return
	}
	if a.nativeWorkspaceAvailable() {
		a.fileMenuOpenResource(c, fileActionSource{
			Path:        abs,
			SessionID:   a.sessionID,
			ProjectPath: a.project.Path,
		}, false)
		return
	}
	// Keep the legacy preview available outside a live conversation workspace.
	a.openFilePreview(abs)
}
