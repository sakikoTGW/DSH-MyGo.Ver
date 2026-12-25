package app

import (
	"fmt"
	"strings"

	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

type officialShortcutRequest struct {
	id, session, project string
	focusID              uint64
}

// Capture runs before text fields, terminals and the toolkit's local bindings.
// Commands run in the next view pass, where element and focus queries are valid.
func (a *desktop) installOfficialShortcuts(c *ui.Context) {
	s := a.shortcutState()
	if provider := a.nativeShortcutProvider; provider != nil {
		provider.observeModal(a.shortcutModal(c))
	}
	c.SetKeyboardObserver(func(input ui.InputEvent, prevented bool) bool {
		if open, _ := shellWindow.backgroundNotice(); open {
			return prevented
		}
		prevented = a.observeNativePluginWindowInput(c, input, prevented)
		editable := ui.ClipboardPasteOwned(c)
		region := "page"
		if a.composerFocused {
			region = "composer"
		}
		var modal any
		currentModal := a.shortcutModal(c)
		if provider := a.nativeShortcutProvider; provider != nil {
			provider.observeModal(currentModal)
		}
		if currentModal != "" {
			modal = currentModal
		}
		return a.nativeShortcutInput(input, map[string]any{"source": "keyboard", "region": region, "modal": modal, "target": map[string]any{"editable": editable, "form": editable, "selectLike": false}}, prevented) || prevented
	})
	c.SetKeyboardCapture(func(input ui.InputEvent) bool {
		if open, _ := shellWindow.backgroundNotice(); open {
			a.resetShortcutInput()
			key := input.Key
			if key == ui.KeyUnknown {
				key = input.PhysicalKey
			}
			if input.Kind == ui.InputKeyDown && (input.Mods == 0 && key == ui.KeyEscape || input.Mods == ui.Cmd && key == ui.KeyW) {
				shellWindow.cancelBackgroundNotice()
				c.Invalidate()
				return true
			}
			return false // DialogBase owns Escape, Enter and focus while the notice is open.
		}
		if a.captureTitleMenuInput(input) {
			c.Invalidate()
			return true
		}
		if a.captureNativePluginWindowInput(c, input, false) {
			return true
		}
		if provider := a.nativeShortcutProvider; provider != nil && provider.isRecording() {
			a.resetShortcutInput()
			a.resetStopShortcut()
			return false
		}
		if a.captureComposerClipboard(c, input) {
			return true
		}
		switch input.Kind {
		case ui.InputBlur, ui.InputFocus:
			a.resetShortcutInput()
			a.resetStopShortcut()
			s.suppressText, s.altGraph = false, false
			if input.Kind == ui.InputBlur {
				a.composerComposing = false
			}
			return false
		case ui.InputCompose:
			a.resetShortcutInput()
			a.resetStopShortcut()
			s.suppressText = false
			// The rich text editor owns its IME state; the shell only needs to
			// know whether a preedit is showing above the draft placeholder.
			if a.composerFocused {
				a.composerComposing = input.Text != ""
			}
			return false
		case ui.InputText:
			a.resetStopShortcut()
			return s.suppressText || a.shortcutRecording() && s.editor.focused
		case ui.InputKeyDown, ui.InputKeyUp:
		default:
			return false
		}
		if input.Kind == ui.InputKeyDown {
			if input.Key != ui.KeyEscape || input.Mods != 0 || input.Repeat || input.Composing {
				a.resetStopShortcut()
			}
			s.suppressText = false
		}
		event := officialShortcutEventFromUI(input)
		forwarded := input.Code == ui.CodeUnknown
		if forwarded {
			// Embedded pages supply an explicitly physical key, never Key. Their
			// native forwarding has no key-up, so it cannot retain held keys.
			event.Code = officialShortcutForwardedCode(input.PhysicalKey)
			a.resetShortcutInput()
		}
		if event.Code == "" {
			return false
		}
		if s.passthrough[event.Code] {
			if !event.Down {
				delete(s.passthrough, event.Code)
				s.suppressText = false
			}
			return false
		}
		if event.Code == "AltRight" && s.platform != "macos" && s.platform != "darwin" {
			s.altGraph = event.Down && input.Mods&(ui.Ctrl|ui.Alt) == ui.Ctrl|ui.Alt
		}
		event.AltGraph = s.altGraph
		event.Owner = fmt.Sprintf("%d/%s/%s/%s", input.FocusID, a.project.Path, a.sessionID, a.panel)
		if s.owner != event.Owner {
			a.resetStopShortcut()
		}
		result := a.shortcutEvent(event)
		if !result.Consumed {
			if !event.Down {
				s.suppressText = false
			}
			return false
		}
		if event.Down {
			s.suppressText = true
		} else {
			s.suppressText = false
		}
		if result.CommandID != "" && !result.Blocked && !result.Repeat {
			if result.CommandID == "sidebar.left.toggle" && a.shortcutModal(c) != "" {
				if s.passthrough == nil {
					s.passthrough = map[string]bool{}
				}
				s.passthrough[event.Code] = true
				delete(s.consumed, event.Code)
				s.suppressText = false
				return false
			}
			s.pending = append(s.pending, officialShortcutRequest{result.CommandID, a.sessionID, a.project.Path, input.FocusID})
		}
		c.Invalidate()
		return true
	})
	pending := s.pending
	s.pending = nil
	for _, request := range pending {
		if request.session == a.sessionID && request.project == a.project.Path {
			a.runOfficialShortcut(c, request.id, request.focusID)
		}
	}
}

func officialShortcutForwardedCode(key ui.Key) string {
	letters := []ui.Key{ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM, ui.KeyN, ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ}
	for i, k := range letters {
		if key == k {
			return fmt.Sprintf("Key%c", 'A'+rune(i))
		}
	}
	return map[ui.Key]string{
		ui.KeyEnter: "Enter", ui.KeyTab: "Tab", ui.KeySpace: "Space", ui.KeyEscape: "Escape",
		ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete",
		ui.KeyComma: "Comma", ui.KeyPeriod: "Period", ui.KeySlash: "Slash",
		ui.KeyBackslash: "Backslash", ui.KeyMinus: "Minus", ui.KeyEqual: "Equal",
		ui.KeyBracketLeft: "BracketLeft", ui.KeyBracketRight: "BracketRight",
		ui.KeyBackquote: "Backquote", ui.KeySemicolon: "Semicolon", ui.KeyQuote: "Quote",
		ui.KeyF1: "F1", ui.KeyF2: "F2", ui.KeyF3: "F3", ui.KeyF4: "F4", ui.KeyF5: "F5",
		ui.KeyF6: "F6", ui.KeyF7: "F7", ui.KeyF8: "F8", ui.KeyF9: "F9", ui.KeyF10: "F10",
		ui.KeyF11: "F11", ui.KeyF12: "F12",
		ui.Key0: "Digit0", ui.Key1: "Digit1", ui.Key2: "Digit2", ui.Key3: "Digit3",
		ui.Key4: "Digit4", ui.Key5: "Digit5", ui.Key6: "Digit6", ui.Key7: "Digit7",
		ui.Key8: "Digit8", ui.Key9: "Digit9",
		ui.KeyLeft: "ArrowLeft", ui.KeyRight: "ArrowRight", ui.KeyUp: "ArrowUp", ui.KeyDown: "ArrowDown",
	}[key]
}

func (a *desktop) shortcutModal(c *ui.Context) string {
	s := a.shortcutState()
	if c.HasOpenPopover() || a.account.menuOpen || a.moreMenuOpen || a.sessionMenu != "" || a.titleMenuOpen != "" {
		return "menu"
	}
	if c.HasOpenDialog() {
		if a.settings.shortcutsOpen && c.IsTopDialog(s.referenceDialog) {
			return "shortcuts"
		}
		if a.settings.dialogOpen && c.IsTopDialog(s.settingsDialog) {
			return "settings"
		}
		return "other"
	}
	if a.settings.shortcutsOpen {
		return "shortcuts"
	}
	if a.platform.page != "" {
		return "platform"
	}
	if a.settings.dialogOpen || a.panel == "settings" {
		return "settings"
	}
	if a.paletteOpen || a.globalSearch.open {
		return "other"
	}
	return ""
}

func (a *desktop) runOfficialShortcut(c *ui.Context, id string, focusID uint64) {
	modal := a.shortcutModal(c)
	if modal != "" {
		switch id {
		case "page.close":
		case "settings.open":
			if modal != "settings" {
				return
			}
		case "shortcuts.open":
			if modal != "settings" && modal != "shortcuts" {
				return
			}
		case "sidebar.left.toggle", "session.rename", "session.toggleRead":
			return
		default:
			// Desktop Windows/macOS priority bypasses catalog modal/region
			// filters; the individual resolvers above still own their guards.
			if a.shortcutState().platform == "linux" {
				return
			}
		}
	}
	switch id {
	case "mygo.search":
		if mygoExtras && modal == "" && !a.awaitingStartup() {
			a.openGlobalSearch()
		}
	case "mygo.shelf":
		if mygoExtras && modal == "" && !a.awaitingStartup() {
			a.localShelf().togglePocket()
		}
	case "shortcuts.open":
		if a.settings.shortcutsOpen {
			a.closeShortcutReference()
		} else {
			a.settings.shortcutsOpen = true
			a.settings.shortcutsQuery = ""
			a.closeShortcutEditor()
			a.shortcutState().notice = ""
		}
	case "settings.open":
		if modal == "settings" {
			a.closeSettings()
		} else {
			a.openSettings("")
		}
	case "sidebar.left.toggle":
		a.toggleSidebar(c)
	case "sidebar.right.toggle", "workspace.files", "browser.new", "terminal.new":
		// A settings modal does not remove the underlying main Session.
		panel := a.panel
		a.panel = ""
		if id == "sidebar.right.toggle" {
			a.toggleNativeWorkspacePane(c)
		} else if id == "workspace.files" {
			a.workspaceFilesShortcut(c)
		} else {
			kind := map[string]string{"workspace.files": "files", "browser.new": "browser", "terminal.new": "terminal"}[id]
			a.rightbarOpenTab(c, kind)
		}
		a.panel = panel
	case "pane.split":
		a.rightbarPageCommand(c, "split")
	case "pane.fullscreen.toggle":
		a.rightbarPageCommand(c, "fullscreen")
	case "page.refresh":
		a.rightbarPageCommand(c, "refresh")
	case "page.close":
		// An unregistered foreground menu blocks closing a background dialog/window.
		if modal == "menu" {
			return
		}
		if modal == "shortcuts" {
			a.closeShortcutReference()
			return
		}
		if modal != "" && modal != "platform" && c.DismissTopDialog() {
			return
		}
		a.closePage(c)
	case "workspace.add":
		if a.store != nil {
			a.pickProject()
		}
	case "session.search":
		a.openSessionSearch(c)
	case "session.new":
		a.newSession()
	case "session.rename":
		if a.shortcutMainSession() {
			a.loadSessionState()
			a.renameSessionID = a.sessionID
			a.renameDraft = a.sessionTitle
			if name := a.sessionNames[a.sessionID]; name != "" {
				a.renameDraft = name
			}
		}
	case "session.fork":
		if a.sessionID != "" && a.client != nil {
			a.forkSession(a.sessionID)
		}
	case "session.archive":
		if modal == "" && a.shortcutMainSession() && !a.rightbarIsFullscreen(c) {
			a.requestSessionArchive(a.sessionID)
		}
	case "workspace.openLocal":
		if a.project.Path != "" {
			a.openWorkspaceInPreferredApp()
		}
	case "session.toggleRead":
		a.toggleActiveSessionRead()
	case "response.stop":
		a.handleStopShortcut(c)
	default:
		a.nativeShortcutsMu.Lock()
		shortcut, ok := a.pluginShortcuts[id]
		a.nativeShortcutsMu.Unlock()
		if ok && shortcut.registration.Run != nil {
			shortcut.registration.Run()
		}
	}
}

func (a *desktop) shortcutMainSession() bool {
	return a.sessionID != "" && a.client != nil && !a.opening && a.panel == "" && a.nativeMainPanelKey == "" && a.activeTab == ""
}

// Command-palette hints share the same effective binding as dispatch.
func (a *desktop) HostShortcutLabel(command string) (string, bool) {
	id := map[string]string{mygoui.CommandOpenWorkspace: "workspace.add", mygoui.CommandNewSession: "session.new", mygoui.CommandOpenSettings: "settings.open", mygoui.CommandToggleSidebar: "sidebar.left.toggle", mygoui.CommandToggleWorkspace: "sidebar.right.toggle"}[command]
	if id != "" {
		return a.shortcutKeysLabel(id), true
	}
	return "", false
}

func (a *desktop) shortcutHint(c *ui.Context, label, id string) string {
	label = officialText(c, label)
	if hint := a.shortcutKeysLabel(id); hint != "" {
		return strings.TrimSpace(label) + " · " + hint
	}
	return label
}
