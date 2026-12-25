package app

import (
	"context"
	"time"
)

// The file header, workspace command and session menu share one lookup per
// window. A failed lookup stays settled until a new gesture asks to retry.
func (a *desktop) loadDirectoryApplications(state *fileHeaderDirectoryApps) {
	win, parent := a.window, a.appContext()
	if state.pending || state.ready || win == nil || win.IsDestroyed() || parent.Err() != nil {
		return
	}
	a.ensureBridge()
	opener := a.bridge.OpenIn
	if opener == nil {
		opener = unavailableBridge{}
	}
	state.pending = true
	go func() {
		// The local registry probe has its own two-second budget and returns
		// partial matches. Leave time to publish those before the outer limit.
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		apps, err := opener.List(ctx)
		cancel()
		if parent.Err() != nil || win.IsDestroyed() {
			return
		}
		a.updateRuntimeUI(func() {
			if parent.Err() != nil || a.window != win || win.IsDestroyed() || a.fileActions.directories != state {
				return
			}
			state.pending, state.ready = false, true
			// Distinguish a successful empty catalog from a failed request.
			state.apps = nil
			if err == nil {
				state.apps = append([]openApp{}, apps...)
			}
			source := state.openAfterLoad
			state.openAfterLoad = nil
			if source == nil || source.SessionID != a.sessionID || source.ProjectPath != a.project.Path {
				return
			}
			if app, ok := state.preferred(a.settings.openInAppChoice); ok {
				a.fileLaunchDirectory(*source, app, state, officialTextForLocale("打开失败，请重试"), false)
			} else {
				a.notice = officialTextForLocale("打开失败，请重试")
			}
		})
	}()
}
