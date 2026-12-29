package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

type officialShortcutSaveResult struct {
	Status, Error string
	Conflicts     []string
}

type officialShortcutEditor struct {
	target                     string
	revision                   uint64
	focused, blocked, captured bool
	held                       map[string]bool
	pending, candidate, retry  *officialShortcutBinding
	retrySet                   bool
	message                    string
	conflicts                  []string
}

// UI and keyboard callbacks own this state on MyGo's main loop. The accepted
// document is published only after the serialized atomic write succeeds.
type officialShortcutState struct {
	loaded                            bool
	path, platform, status, readError string
	document                          officialShortcutDocument
	usingDefaults                     bool
	revision                          uint64
	labelRevision                     uint64
	builtinLabels                     map[string]string
	editor                            officialShortcutEditor
	resetAll                          bool
	resetRevision                     uint64
	notice                            string
	focusSearch                       bool
	held                              map[string]bool
	consumed                          map[string]bool
	passthrough                       map[string]bool
	owner                             string
	pending                           []officialShortcutRequest
	suppressText, altGraph            bool
	settingsDialog, referenceDialog   ui.Handle
}

func (a *desktop) shortcutState() *officialShortcutState {
	s := &a.shortcuts
	if !s.loaded {
		s.loaded = true
		s.platform = officialShortcutPlatform()
		// stateDir is the MyGo-owned data directory; never use Electron userData,
		// the DSH runtime directory or the shared Host settings file.
		if a.stateDir != "" {
			s.path = filepath.Join(a.stateDir, "keybindings.json")
		}
		s.document, _ = parseOfficialShortcutDocument(nil)
		s.usingDefaults = true
		s.status = "ready"
		s.revision = 1
		s.read()
	}
	return s
}

func (s *officialShortcutState) read() {
	if s.path == "" {
		s.status = "unreadable"
		s.readError = "read"
		return
	}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		raw = nil
		err = nil
	}
	if err != nil {
		s.status = "unreadable"
		s.readError = "read"
		return
	}
	document, issue := parseOfficialShortcutDocument(raw)
	if issue != "" {
		s.status = "unreadable"
		s.readError = issue
		return
	}
	s.document = document
	s.status = "ready"
	s.readError = ""
	s.usingDefaults = raw == nil
}

func (a *desktop) shortcutRows() []officialShortcutRow {
	s := a.shortcutState()
	definitions := officialShortcutDefinitions(s.platform)
	definitions = append(definitions, a.nativeShortcutDefinitions()...)
	return effectiveOfficialShortcuts(definitions, s.document, s.platform)
}

func (a *desktop) shortcutBinding(id string) *officialShortcutBinding {
	for _, row := range a.shortcutRows() {
		if row.ID == id && row.Fixed == nil && row.Issue == "" && len(row.Conflicts) == 0 {
			return row.Binding
		}
	}
	return nil
}

func (a *desktop) shortcutKeysLabel(id string) string {
	s := a.shortcutState()
	// Search asks for several built-in hints every frame. Their displayed
	// bindings depend on the accepted document, not on live conflicts. Keep
	// plugin lookups and actual shortcut dispatch on the dynamic catalogue.
	if s.builtinLabels == nil || s.labelRevision != s.revision {
		defs := officialShortcutDefinitions(s.platform)
		s.builtinLabels = make(map[string]string, len(defs))
		for _, row := range effectiveOfficialShortcuts(defs, s.document, s.platform) {
			s.builtinLabels[row.ID] = officialShortcutLabel(row.Binding, s.platform)
		}
		s.labelRevision = s.revision
	}
	if label, ok := s.builtinLabels[id]; ok {
		return label
	}
	for _, row := range a.shortcutRows() {
		if row.ID == id {
			return officialShortcutLabel(row.Binding, s.platform)
		}
	}
	return ""
}

// shortcutKeyShortcuts exposes one effective binding to assistive technology
// (aria-keyshortcuts in the official client). Bindings this build cannot
// express on a Ui element report false instead of a guessed chord.
func (a *desktop) shortcutKeyShortcuts(id string) (ui.Modifiers, ui.Key, bool) {
	binding := a.shortcutBinding(id)
	if binding == nil || binding.SecondCode != "" {
		return 0, 0, false
	}
	code := binding.Code
	if len(code) != 4 || code[:3] != "Key" || code[3] < 'A' || code[3] > 'Z' {
		return 0, 0, false
	}
	key := ui.KeyA + ui.Key(code[3]-'A')
	var mods ui.Modifiers
	for _, modifier := range binding.Modifiers {
		switch modifier {
		case "primary":
			mods |= ui.Cmd
		case "control":
			mods |= ui.Ctrl
		case "alt":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		case "meta":
			mods |= ui.Super
		default:
			return 0, 0, false
		}
	}
	return mods, key, true
}

func (a *desktop) shortcutRecording() bool { return a.shortcutState().editor.target != "" }

func (a *desktop) resetShortcutInput() {
	s := a.shortcutState()
	s.held = map[string]bool{}
	s.consumed = map[string]bool{}
	s.passthrough = map[string]bool{}
	s.owner = ""
	s.editor.held = map[string]bool{}
	s.editor.pending = nil
	s.editor.candidate = nil
	s.editor.captured = false
	s.editor.blocked = false
}

// Ordinary edits preserve dormant IDs. Like editShortcutDocument, reset-all
// clears the complete current desktop profile and preserves every other profile.
func (a *desktop) editShortcut(kind, id string, binding *officialShortcutBinding, revision uint64) officialShortcutSaveResult {
	s := a.shortcutState()
	if s.status != "ready" {
		return officialShortcutSaveResult{Status: "not-ready", Error: s.readError}
	}
	if revision != s.revision {
		return officialShortcutSaveResult{Status: "stale"}
	}
	definitions := officialShortcutDefinitions(s.platform)
	definition := -1
	for index, row := range definitions {
		if row.ID == id {
			definition = index
			break
		}
	}
	if kind != "reset-all" && (definition < 0 || definitions[definition].Fixed != nil) {
		return officialShortcutSaveResult{Status: "invalid", Error: "reserved"}
	}
	if kind != "set" && kind != "reset" && kind != "reset-all" {
		return officialShortcutSaveResult{Status: "invalid", Error: "unsupported-key"}
	}
	var normal *officialShortcutBinding
	if kind == "set" && binding != nil {
		var err error
		normal, err = normalizeOfficialShortcut(binding, s.platform)
		if err != nil {
			return officialShortcutSaveResult{Status: "invalid", Error: "unsupported-key"}
		}
		if issue := officialShortcutBindingIssue(normal, s.platform); issue != "" {
			return officialShortcutSaveResult{Status: "invalid", Error: issue}
		}
	}
	next := officialShortcutCopyDocument(s.document)
	profile := "desktop:" + s.platform
	overrides := next.Profiles[profile]
	if overrides == nil {
		overrides = map[string]*officialShortcutBinding{}
		next.Profiles[profile] = overrides
	}
	switch kind {
	case "set":
		overrides[id] = normal
	case "reset":
		delete(overrides, id)
	case "reset-all":
		overrides = map[string]*officialShortcutBinding{}
		next.Profiles[profile] = overrides
	}
	rows := effectiveOfficialShortcuts(definitions, next, s.platform)
	for _, row := range rows {
		if row.Fixed == nil && (kind == "reset-all" || row.ID == id) && (row.Issue != "" || len(row.Conflicts) > 0) {
			return officialShortcutSaveResult{Status: "conflict", Error: row.Issue, Conflicts: row.Conflicts}
		}
	}
	// Explicit overrides displace defaults in the effective index, but the editor
	// must refuse to silently disable that other default (persistence.ts:99-103).
	if kind == "set" {
		for _, row := range rows {
			for _, conflict := range row.Conflicts {
				if conflict == id {
					return officialShortcutSaveResult{Status: "conflict", Conflicts: []string{row.ID}}
				}
			}
		}
	}
	if s.platform == "windows" || s.platform == "macos" {
		next.SchemaVersion = 2
	}
	encoded, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return officialShortcutSaveResult{Status: "write-failed"}
	}
	encoded = append(encoded, '\n')
	if err = writeOfficialShortcutFile(s.path, encoded); err != nil {
		return officialShortcutSaveResult{Status: "write-failed"}
	}
	s.document = next
	s.usingDefaults = false
	s.revision++
	a.publishNativeShortcuts()
	a.resetShortcutInput()
	return officialShortcutSaveResult{Status: "saved"}
}

func writeOfficialShortcutFile(path string, raw []byte) error {
	if path == "" {
		return os.ErrInvalid
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".keybindings-*")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(raw)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replaceOfficialShortcutFile(temporary, path)
}

func (a *desktop) beginShortcutEdit(id string) {
	s := a.shortcutState()
	if s.status != "ready" {
		return
	}
	for _, row := range a.shortcutRows() {
		if row.ID == id && row.Fixed == nil {
			a.resetShortcutInput()
			s.resetAll = false
			s.editor = officialShortcutEditor{target: id, revision: s.revision, held: map[string]bool{}}
			return
		}
	}
}

func (a *desktop) closeShortcutEditor() {
	a.resetShortcutInput()
	a.shortcutState().editor = officialShortcutEditor{}
	a.shortcutState().focusSearch = true
}

func (a *desktop) closeShortcutReference() {
	s := a.shortcutState()
	if s.resetAll {
		s.resetAll = false
		return
	}
	if s.editor.target != "" {
		a.closeShortcutEditor()
		return
	}
	a.settings.shortcutsOpen = false
	a.resetShortcutInput()
}

func (a *desktop) saveShortcutEditor(kind string, binding *officialShortcutBinding, revision uint64) {
	s := a.shortcutState()
	result := a.editShortcut(kind, s.editor.target, binding, revision)
	if result.Status == "saved" {
		a.closeShortcutEditor()
		s.notice = "saved"
		return
	}
	s.editor.retry = binding
	s.editor.retrySet = kind == "set"
	s.editor.message = result.Status
	if result.Error != "" {
		s.editor.message = result.Error
	}
	s.editor.conflicts = result.Conflicts
}
