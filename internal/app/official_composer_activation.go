package app

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// ui-reference openReference accepts only files. Sessions and folders keep the
// editor's selection behavior (src/client/index.ts:186-190).
func (a *desktop) openComposerFileReference(c *ui.Context, link string) {
	if !a.nativeWorkspaceAvailable() {
		return
	}
	for _, ref := range a.composerDraftReferences() {
		if ref.Kind != composerReferenceFile || !filepath.IsAbs(ref.ID) || composerReferenceMention(ref) != link {
			continue
		}
		a.rightbarOpenTab(c, "text")
		pane := a.nativeWorkspace.sessions[a.sessionID]
		if pane == nil {
			return
		}
		pane.file, pane.text, pane.fileErr, pane.loading = ref.ID, "", nil, false
		a.documentPreviewSync(ref.ID)
		c.Invalidate()
		return
	}
}

// openComposerSourceReference routes a plugged reference to the source that
// inserted it (ui-input-trigger/src/types.ts:233-239, controller.ts:360-373).
// A source-owned reference never falls through to the built-in file viewer.
func (a *desktop) openComposerSourceReference(link string) bool {
	service := a.nativePlugins.InputTriggers
	if service == nil {
		return false
	}
	for _, ref := range a.composerDraftReferences() {
		if ref.Source == "" || composerReferenceDraftText(ref) != link {
			continue
		}
		// A command chip is not a previewable reference: its claim owns Enter.
		if ref.Kind == composerReferenceCommand {
			continue
		}
		source := service.referenceOwner(ref.Source)
		if source == nil || source.openReference == nil {
			return true
		}
		var callbackErr error
		err := source.binding.Call(func() {
			vm := source.binding.VM()
			// The boolean only tells the official pipeline whether this owner
			// accepted the preview; a source-owned reference never falls back
			// to the built-in file viewer either way.
			_, callErr := source.openReference(source.object,
				vm.ToValue(map[string]any{"sessionId": a.sessionID}),
				vm.ToValue(map[string]any{"ref": ref.ID, "appearance": ref.Kind}))
			if callErr != nil {
				callbackErr = callErr
			}
		})
		if err != nil {
			callbackErr = err
		}
		if callbackErr != nil {
			a.notice = callbackErr.Error()
		}
		return true
	}
	return false
}
