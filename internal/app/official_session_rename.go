package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *desktop) sessionRenameOverlay(c *ui.Context) {
	// Keep the dialog at the shell root: the sidebar may be collapsed or absent,
	// but a shortcut/menu action must still have a visible modal surface.
	a.sessionRenameDialog(c)
}

// sessionRenameDialog edits one session's real title through the Host session
// controller (SessionMenu 重命名); the desktop label is only a fallback when no
// runtime is attached.
func (a *desktop) sessionRenameDialog(c *ui.Context) {
	if a.renameSessionID == "" {
		return
	}
	viewportWidth, _ := c.Size()
	open := true
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .5))
		panel.Column().Width(min(float32(400), viewportWidth-48)).Padding(24).Gap(16).Radius(16).
			Background(a.adaptiveSurface(c, "#252527")).Border(.5, c.Theme().Border).Label(officialText(c, "重命名会话")).Children(func() {
			appText(c, officialText(c, "重命名会话")).FontSize(16).FontWeight(500)
			input := ui.TextInput(c, &a.renameDraft).Label(officialText(c, "会话名称")).
				Placeholder(officialText(c, "输入会话名称")).FillWidth().Height(36).Disabled(a.renameSaving)
			input.AutoFocus()
			if a.renameError != "" {
				appText(c, a.renameError).FontSize(12).FixedLineHeight(17).TextColor(c.Theme().Danger).FillWidth()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(12).Children(func() {
				if accountButton(c, "取消", false).Clicked() && !a.renameSaving {
					a.renameSessionID, a.renameError = "", ""
				}
				label := "保存"
				if a.renameSaving {
					label = "保存中…"
				}
				save := accountButton(c, label, true).Disabled(stringsTrimSpace(a.renameDraft) == "" || a.renameSaving)
				if save.Clicked() {
					a.commitSessionRename(stringsTrimSpace(a.renameDraft))
				}
			})
		})
	})
	if !open && !a.renameSaving {
		a.renameSessionID, a.renameError = "", ""
	}
}

// commitSessionRename writes the title through the Host; a failure keeps the
// dialog open with the reason instead of saving a local-only label.
func (a *desktop) commitSessionRename(title string) {
	title = stringsTrimSpace(title)
	sessionID := a.renameSessionID
	if sessionID == "" || title == "" || a.renameSaving {
		return
	}
	client := a.client
	a.existsOrInitSessionState()
	if a.sessionNames == nil {
		a.sessionNames = map[string]string{}
	}
	if client == nil {
		// No runtime: keep the desktop label, the previous behavior.
		a.sessionNames[sessionID] = title
		a.renameSessionID = ""
		a.saveSessionState()
		return
	}
	a.renameSaving, a.renameError = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		accepted, err := client.RenameSession(ctx, sessionID, title)
		apply := func() {
			a.renameSaving = false
			if err != nil {
				a.renameError = err.Error()
				return
			}
			if accepted == "" {
				accepted = title
			}
			a.sessionNames[sessionID] = accepted
			a.renameSessionID = ""
			a.saveSessionState()
		}
		if a.window != nil {
			a.window.Update(apply)
			return
		}
		apply()
	}()
}

// stringsTrimSpace trims surrounding whitespace without pulling the package in
// every call site.
func stringsTrimSpace(value string) string {
	start, end := 0, len(value)
	for start < end && (value[start] == ' ' || value[start] == '\t' || value[start] == '\n' || value[start] == '\r') {
		start++
	}
	for end > start && (value[end-1] == ' ' || value[end-1] == '\t' || value[end-1] == '\n' || value[end-1] == '\r') {
		end--
	}
	return value[start:end]
}
