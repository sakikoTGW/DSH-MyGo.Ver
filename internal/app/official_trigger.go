package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Inline composer menus mirror ui-input-trigger's MenuView and its two built-in
// sources: the `@` reference menu (ui-reference/src/client/index.ts) and the `/`
// command menu (ui-commands/src/client/presentation.ts and service.ts). Sizes
// come from MenuView.module.css:51-136 — the panel is anchored 4px above the
// card, rows are 34px with 6/8 padding and a 12px radius, a section title is
// 11px/16px with a 23px row and 3px between sections, a name is capped at 40%,
// a command alias at 20%, and a description is right aligned at 12px/18px.
// Trigger detection follows ui-input-trigger/src/core/detect.ts and the `@`
// grammar of file-reference/src/grammar.ts.
const (
	composerMenuRowHeight        = float32(34)
	composerMenuSectionHeight    = float32(23)
	composerMenuSectionGap       = float32(3)
	composerMenuPadding          = float32(4)
	composerMenuRadius           = float32(16)
	composerMenuMaxHeight        = float32(400)
	composerMenuMaxRows          = 8
	composerMenuMaxResults       = 20
	composerMenuBreadcrumbHeight = float32(28)
)

// sessionReferenceCandidateLimit mirrors session-reference/src/config.ts:5-6.
const sessionReferenceCandidateLimit = 50

// composerMentionExcludedDirectories mirrors
// file-reference-local/src/search.ts:31-47: version-control and dependency
// stores plus build outputs are never offered nor traversed.
var composerMentionExcludedDirectories = map[string]struct{}{
	".git": {}, "node_modules": {}, "dist": {}, "build": {}, "out": {}, "coverage": {},
	"target": {}, ".next": {}, ".nuxt": {}, ".turbo": {}, ".venv": {}, "__pycache__": {},
	".pytest_cache": {}, ".mypy_cache": {}, ".gradle": {},
}

// inputTriggerHit is one live trigger token at the caret, in rune offsets.
// start is the trigger character and end is the caret, as detect.ts returns.
type inputTriggerHit struct {
	trigger    byte
	start, end int
	query      string
	quoted     bool
}

// triggerSection is one sticky heading of the menu. Candidate rows carry the
// section they belong to; the view draws the heading before the first row of
// each run (MenuView.tsx:144-160), so a typed query that mixes sources can
// still show where each group starts.
type triggerSection uint8

const (
	sectionNone triggerSection = iota
	// `@` reference sections, in the source's own order
	// (ui-reference/src/client/locales.ts:15-33): files and folders, then the
	// current Session's direct children as subagents, then sessions.
	sectionFiles
	sectionSubagents
	sectionSessions
	// `/` command sections in usage order
	// (ui-commands/src/client/presentation.ts:15-22): Add, then Commands, then
	// the app's own shortcut actions, which are not Host slash commands.
	sectionAdd
	sectionCommands
	sectionShortcuts
)

// triggerStatus marks a non-interactive row that states why a source is
// absent; the text is resolved through officialText at render time.
type triggerStatus uint8

const (
	statusNone triggerStatus = iota
	statusHostCommandsFailed
)

// triggerItem is one menu row. A reference row carries path/dir for insertion;
// a command row carries run for execution or claim for an argued Host command;
// a status row is rendered but never highlighted or picked.
type triggerItem struct {
	nativePick   *nativeInputTriggerPick
	source       string
	sourceIndex  int
	pending      bool
	sourceTitle  string
	sectionTitle string
	name         string
	alias        string
	description  string
	icon         string
	section      triggerSection
	path         string
	dir          bool
	// mention is ready-made insertion text (a session's plain `@title `).
	mention string
	// sessionID is the Session a reference row cites; the `@` Session source
	// reads it to tell the current Session's direct children from the rest
	// (ui-reference/src/client/index.ts:125-145).
	sessionID string
	// command is the canonical Host command name behind the row.
	command string
	// claim replaces the token with an argued command's `/name ` instead of
	// executing it; the Enter gesture submits the completed line.
	claim string
	// argued marks a Host command that declares an input hint.
	argued bool
	run    func()
	// activate lets official client commands retain their trigger until settlement.
	activate func(map[string]any)
	// disabled status rows state a failure and never run.
	disabled bool
	status   triggerStatus
	detail   string
}

// composerTriggerOwner binds a menu hit to one session's document revision.
// Restoring the same session can reuse its document but always advances revision.
type composerTriggerOwner struct {
	draft    composerDraftKey
	doc      *richtext.Document
	revision uint64
}

// composerTriggerMenu is the inline menu kept on the composer input element.
// It survives frames like the submit gesture's state does.
type composerTriggerMenu struct {
	scanned, scanOK  bool
	scanCaret        int
	scanVersion      uint64
	scanHit          inputTriggerHit
	nativeController *nativeInputTriggerController
	owner            composerTriggerOwner
	open             bool
	sticky           bool // opened by the composer's add control, without a draft token
	stickyFocused    bool // the sticky list has taken the composer focus at least once
	trigger          byte
	start, end       int
	query            string
	quoted           bool
	items            []triggerItem
	highlight        int
	pick             int  // row chosen by the keyboard or pointer, applied next frame
	drill            bool // Tab or the directory chevron keeps its literal descent token
	drilled          bool // the current listing was reached by a directory descent
	crumbPick        int  // breadcrumb chosen by the pointer, applied next frame
	dismissed        string
	list             ui.ListState
	// submitCommand adjudicates Enter on a leading Host command line. The
	// composer owns the draft, so the desktop binds this each frame.
	submitCommand     func() bool
	submitAccelerated bool
	// submission admits one immutable draft/attachment attempt; repeated Enter
	// cannot execute it again before the UI consumes its result.
	submission *hostCommandSubmission
}

func newComposerTriggerMenu() composerTriggerMenu { return composerTriggerMenu{pick: -1, crumbPick: 0} }

// resetInteraction drops callbacks and queued edits from an obsolete menu hit.
// Host command submissions have their own captured owner and must still settle.
func (m *composerTriggerMenu) resetInteraction() {
	m.stopNativeTrigger()
	submission := m.submission
	*m = newComposerTriggerMenu()
	m.submission = submission
}

// detectInputTrigger finds the live trigger token at caret. It mirrors
// core/detect.ts:48-75: `@"…"` first (an open quoted path may span
// whitespace), then an unquoted `@` that starts a token at start-of-draft or
// after whitespace, then `/` scanned backwards with the URL carve-outs.
func detectInputTrigger(draft string, caret int) (inputTriggerHit, bool) {
	runes := []rune(draft)
	if caret <= 0 || caret > len(runes) {
		return inputTriggerHit{}, false
	}
	if hit, ok := detectQuotedMention(runes, caret); ok {
		return hit, true
	}
	// Plain @: the token must begin at start-of-draft or after whitespace, as
	// grammar.ts:22's (?:^|\s)(@[^\s]*)$ requires.
	start := caret
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}
	if start < caret && runes[start] == '@' {
		return inputTriggerHit{trigger: '@', start: start, end: caret, query: string(runes[start+1 : caret])}, true
	}
	// Slash: find the nearest boundary-valid slash left of the caret before any
	// whitespace; slashes inside URLs are ordinary token characters.
	for i := caret - 1; i >= 0; i-- {
		if unicode.IsSpace(runes[i]) {
			return inputTriggerHit{}, false
		}
		if runes[i] != '/' {
			continue
		}
		if !slashBoundaryOK(runes, i) {
			continue
		}
		return inputTriggerHit{trigger: '/', start: i, end: caret, query: string(runes[i+1 : caret])}, true
	}
	return inputTriggerHit{}, false
}

// detectQuotedMention matches grammar.ts:18's (?:^|\s)(@"([^"]*))$: an `@"`
// opened at a token boundary with no closing quote before the caret.
func detectQuotedMention(runes []rune, caret int) (inputTriggerHit, bool) {
	found := -1
	for i := 0; i+1 < caret; i++ {
		if runes[i] != '@' || runes[i+1] != '"' {
			continue
		}
		if i > 0 && !unicode.IsSpace(runes[i-1]) {
			continue
		}
		found = i
	}
	if found < 0 {
		return inputTriggerHit{}, false
	}
	for _, r := range runes[found+2 : caret] {
		if r == '"' {
			return inputTriggerHit{}, false
		}
	}
	return inputTriggerHit{trigger: '@', start: found, end: caret, query: string(runes[found+2 : caret]), quoted: true}, true
}

// slashBoundaryOK is detect.ts:20-30's boundaryOk: start, whitespace, or a
// punctuation character opens a command; word characters do not. A second `/`
// and a `:` that follows a non-space (a URL scheme) keep the slash dead.
func slashBoundaryOK(runes []rune, index int) bool {
	if index == 0 {
		return true
	}
	previous := runes[index-1]
	if unicode.IsSpace(previous) {
		return true
	}
	if isTriggerWordRune(previous) {
		return false
	}
	if previous == '/' {
		return false
	}
	if previous == ':' && index >= 2 && !unicode.IsSpace(runes[index-2]) {
		return false
	}
	return true
}

func isTriggerWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_'
}

// triggerTokenKey identifies one token for dismissal, as controller.ts:24-37
// compares trigger, query, and both span bounds.
func triggerTokenKey(trigger byte, query string, start, end int) string {
	return string(trigger) + "\x00" + query + "\x00" + strconv.Itoa(start) + "\x00" + strconv.Itoa(end)
}

func (m *composerTriggerMenu) dismiss() {
	m.stopNativeTrigger()
	if m.trigger != 0 {
		m.dismissed = triggerTokenKey(m.trigger, m.query, m.start, m.end)
	}
	m.open, m.items, m.pick, m.highlight, m.sticky, m.drill = false, nil, -1, 0, false, false
	m.clearMentionNavigation()
}

// toggleCommandList opens the command list from the composer's add control and
// closes it from the same control, the way the official input bar's "+" toggles
// its command menu (InputBar.tsx:346-354, 509-518). The list reads the same
// sources as a typed `/` — the Host command catalog and the app's shortcut
// actions — so nothing is duplicated here.
func (a *desktop) toggleCommandList(input ui.Element, menu *composerTriggerMenu) {
	if menu.open && menu.sticky {
		menu.dismiss()
		return
	}
	_, caret := input.TextSelection()
	items := a.composerTriggerItems(inputTriggerHit{trigger: '/'}, tokenAtLeading(a.draft, caret))
	if len(items) == 0 {
		return
	}
	menu.open, menu.sticky, menu.trigger, menu.start, menu.end, menu.query = true, true, '/', caret, caret, ""
	menu.items, menu.highlight = items, 0
	input.Focus()
}

// moveHighlight cycles the shared highlight across the ready rows and scrolls
// the chosen row into view (menu.ts:130-142, MenuView.tsx:74-78). Status rows
// take no highlight.
func (m *composerTriggerMenu) moveHighlight(delta int) {
	if !m.open {
		return
	}
	next, ok := m.nextHighlight(delta)
	if !ok {
		return
	}
	m.highlight = next
	m.list.ScrollIntoView(m.displayRow(next))
}

// nextHighlight steps from the current item to the next selectable one in the
// requested direction, wrapping around.
func (m *composerTriggerMenu) nextHighlight(delta int) (int, bool) {
	if len(m.items) == 0 {
		return 0, false
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	index := m.highlight
	for tried := 0; tried < len(m.items); tried++ {
		index = (index + step + len(m.items)) % len(m.items)
		if !m.items[index].disabled && !m.items[index].pending {
			return index, true
		}
	}
	return 0, false
}

// displayRow maps an item index to its row in the rendered list, counting the
// section headings before it.
func (m *composerTriggerMenu) displayRow(item int) int {
	for index, row := range composerMenuDisplayRows(m.items) {
		if !row.header && row.item == item {
			return index
		}
	}
	return 0
}

// pickHighlighted queues the highlighted row, as controller.ts:287-296's Enter
// arbitration does. A status row never picks.
func (m *composerTriggerMenu) pickHighlighted() bool {
	if !m.open || len(m.items) == 0 || m.highlight < 0 || m.highlight >= len(m.items) {
		return false
	}
	if m.items[m.highlight].disabled || m.items[m.highlight].pending {
		return false
	}
	m.pick, m.drill = m.highlight, false
	m.crumbPick = 0
	return true
}

// trackComposerTrigger recomputes the live token and its candidates. A token
// the user dismissed with Escape stays closed until its trigger, query, or
// bounds change (controller.ts:150-157).
func (a *desktop) trackComposerTrigger(input ui.Element, menu *composerTriggerMenu) {
	// Enter on a leading Host command line is adjudicated here, before the
	// draft reaches the send path: the official client's matchEnter claims or
	// executes it through commands/execute (service.ts:321-368).
	menu.submitCommand = func() bool { return a.submitHostCommandLine(input, menu) }
	if a.settleHostCommandEnterAttempt(nil, input, menu) {
		return
	}
	beforeSettlement := a.draft
	if a.settleHostCommandSubmission(menu) {
		if a.draft != beforeSettlement {
			input.ReplaceText(0, len([]rune(beforeSettlement)), a.draft)
			menu.dismissed = ""
		}
		a.focusInput = true
		return
	}
	// A list opened by the add control has no draft token to track: it stays
	// open until a row is picked, Escape dismisses it, or the composer loses
	// the focus it took (the official menu closes when the pointer leaves).
	if menu.open && menu.sticky {
		if input.Focused() {
			menu.stickyFocused = true
			return
		}
		if menu.stickyFocused {
			menu.dismiss()
		}
		return
	}
	if a.draft == "" || !input.Focused() {
		menu.stopNativeTrigger()
		if a.draft == "" {
			menu.dismissed = ""
		}
		menu.open, menu.items, menu.pick, menu.highlight = false, nil, -1, 0
		return
	}
	_, caret := input.TextSelection()
	hit, ok := detectInputTrigger(a.draft, caret)
	if !ok {
		menu.stopNativeTrigger()
		menu.dismissed = ""
		menu.open, menu.items, menu.highlight = false, nil, 0
		return
	}
	if menu.dismissed == triggerTokenKey(hit.trigger, hit.query, hit.start, hit.end) {
		menu.stopNativeTrigger()
		menu.open, menu.items = false, nil
		return
	}
	menu.dismissed = ""
	items := a.composerTriggerItems(hit, tokenAtLeading(a.draft, hit.start))
	items = a.nativeTriggerItems(menu, hit, tokenAtLeading(a.draft, hit.start), composerBuiltinTriggerSources(items, hit.trigger))
	crumbs := composerMentionBreadcrumbs(hit.query, menu.drilled)
	if menu.drilled && len(crumbs) > 0 {
		for i := range items {
			if items[i].path != "" {
				items[i].description = ""
			}
		}
	}
	if len(items) == 0 {
		menu.open, menu.items, menu.highlight = false, nil, 0
		menu.clearMentionNavigation()
		return
	}
	menu.settleTriggerItems(hit, items)
}

// tokenAtLeading reports whether everything before the trigger token is
// whitespace. The official `/` source lists argued commands only while the
// draft starts with the token (service.ts:250: position === 'leading').
func tokenAtLeading(draft string, start int) bool {
	runes := []rune(draft)
	if start < 0 || start > len(runes) {
		return false
	}
	return strings.TrimSpace(string(runes[:start])) == ""
}

// composerTriggerItems resolves one token through the app's own sources: the
// workspace file list plus Session candidates for `@`, the Host slash-command
// catalog plus native shortcut actions for `/`.
func (a *desktop) composerTriggerItems(hit inputTriggerHit, leading bool) []triggerItem {
	switch hit.trigger {
	case '@':
		project := a.project.Path
		if project == "" {
			project = workingDirectory()
		}
		query := strings.ReplaceAll(hit.query, "\\", "/")
		var indexed []mentionEntry
		if query != "" && !strings.Contains(query, "/") {
			indexed = a.mentionIndex()
		}
		items := mentionCandidates(project, query, indexed)
		for i := range items {
			items[i].section = sectionFiles
		}
		if hit.quoted {
			return items
		}
		return append(items, a.sessionCandidates(hit.query)...)
	case '/':
		return a.slashMenuItems(hit.query, leading)
	}
	return nil
}

// slashMenuItems merges Host and native commands before applying the command
// menu order, then appends shortcut actions as a separate source.
func (a *desktop) slashMenuItems(query string, leading bool) []triggerItem {
	commands, loadErr := a.hostCommandSnapshot()
	items := hostSlashCandidates(commands, query, leading, menuLanguage(a), loadErr)
	items = a.mergeNativeSlashCommands(items, query)
	shortcuts := slots.ShortcutCommands(a)
	filtered := shortcuts[:0]
	for _, command := range shortcuts {
		if !strings.HasPrefix(command.ID, nativeCommandPrefix) {
			filtered = append(filtered, command)
		}
	}
	native := slashCandidates(filtered, query)
	for i := range native {
		if query == "" {
			native[i].section = sectionShortcuts
		}
	}
	for i := range items {
		// A bare Host command runs on pick; an argued one only claims its token
		// (ui-commands/src/client/service.ts:254-278).
		if items[i].command != "" && !items[i].argued && !items[i].disabled {
			name := items[i].command
			items[i].run = func() { a.runHostCommand(name) }
		}
	}
	items = append(items, native...)
	if len(items) > composerMenuMaxResults {
		items = items[:composerMenuMaxResults]
	}
	return items
}

// applyComposerTriggerPick settles one queued row: an immediate Host command
// replaces its token and runs, an argued one leaves its claim token in the
// draft, and a reference replaces the token with its mention text.
func (a *desktop) applyComposerTriggerPick(input ui.Element, menu *composerTriggerMenu) {
	index, drill := menu.pick, menu.drill
	menu.pick, menu.drill = -1, false
	if index < 0 || index >= len(menu.items) {
		return
	}
	item := menu.items[index]
	if item.disabled || item.pending {
		return
	}
	if a.pickNativeTrigger(item, menu, drill, input) {
		return
	}
	menu.stopNativeTrigger()
	start, end := menu.start, menu.end
	menu.dismissed = triggerTokenKey(menu.trigger, menu.query, start, end)
	menu.open, menu.items, menu.highlight, menu.sticky = false, nil, 0, false
	if item.activate != nil {
		item.activate(a.nativeCommandSegment(start, end))
		return
	}
	if item.claim != "" {
		input.ReplaceText(start, end, item.claim)
		a.composerDraftChanged()
		return
	}
	if item.run != nil {
		input.ReplaceText(start, end, "")
		a.composerDraftChanged()
		item.run()
		return
	}
	if item.path != "" && !(item.dir && drill) {
		if ref, ok := item.localReference(a.project.Path); ok {
			input.ReplaceText(start, end, composerReferenceMention(ref)+" ")
			a.composerDraftChanged()
		}
		return
	}
	if item.mention != "" {
		input.ReplaceText(start, end, item.mention)
		a.composerDraftChanged()
		return
	}
	text, ok := item.mentionText(menu.trigger == '@' && drill && menu.quoted)
	if !ok {
		text = ""
	}
	input.ReplaceText(start, end, text)
	a.composerDraftChanged()
}

// localReference fixes a settled path to the directory used by the menu; its
// identity survives later workspace/cwd changes (ui-reference/index.ts:160-169).
func (item triggerItem) localReference(project string) (composerReference, bool) {
	if item.path == "" || hasMentionControlRune(item.path) {
		return composerReference{}, false
	}
	path := filepath.FromSlash(item.path)
	if !filepath.IsAbs(path) {
		if project == "" {
			project = workingDirectory()
		}
		path = filepath.Join(project, path)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return composerReference{}, false
	}
	return composerLocalFileReference(path, item.dir), true
}

// mentionText spells a literal completion. A drilled directory keeps a
// trailing slash (open quote included) so the next frame lists it, as
// grammar.ts:35-45's formatFileMention does.
func (item triggerItem) mentionText(explicitQuote ...bool) (string, bool) {
	if item.path == "" {
		return "", false
	}
	path := item.path
	if item.dir {
		path += "/"
	}
	if hasMentionControlRune(path) {
		return "", false
	}
	if len(explicitQuote) > 0 && explicitQuote[0] && item.dir {
		return "@\"" + path, true
	}
	if strings.ContainsAny(path, " \t") {
		if item.dir {
			return "@\"" + path, true
		}
		return "@\"" + path + "\" ", true
	}
	if item.dir {
		return "@" + path, true
	}
	return "@" + path + " ", true
}

func hasMentionControlRune(text string) bool {
	for _, r := range text {
		if r == '"' || r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}

// mentionCandidates lists workspace entries for an `@` query. An empty query
// lists the root live; a query with a slash lists that directory live, as
// file-reference-local/src/search.ts:114-130 does. A non-empty bare query ranks
// the background index when ready and otherwise falls back to the workspace
// root. Entries mirror the official hidden-entry and excluded-directory rules.
func mentionCandidates(project, rawQuery string, indexed []mentionEntry) []triggerItem {
	if project == "" {
		return nil
	}
	query := strings.ReplaceAll(rawQuery, "\\", "/")
	directory, fragment := "", query
	if i := strings.LastIndexByte(query, '/'); i >= 0 {
		directory, fragment = query[:i+1], query[i+1:]
	}
	if query != "" && directory == "" && indexed != nil {
		entries := make([]mentionEntry, 0, len(indexed))
		for _, entry := range indexed {
			if !mentionVisibleForQuery(entry.path, fragment) {
				continue
			}
			entries = append(entries, entry)
		}
		return mentionItems(rankMentionEntries(entries, fragment))
	}
	if directory != "" {
		for _, segment := range strings.Split(strings.TrimRight(directory, "/"), "/") {
			if segment == "" || segment == "." {
				continue
			}
			if segment == ".." || hasMentionControlRune(segment) {
				return nil
			}
			if _, excluded := composerMentionExcludedDirectories[segment]; excluded {
				return nil
			}
		}
	}
	readDirectory := "."
	if directory != "" {
		if trimmed := strings.TrimRight(directory, "/"); trimmed != "" {
			readDirectory = trimmed
		}
	}
	contents := readNativeWorkspace(project, readDirectory, "")
	if contents.err != nil {
		return nil
	}
	entries := make([]mentionEntry, 0, len(contents.entries))
	for _, entry := range contents.entries {
		if strings.HasPrefix(entry.name, ".") && !strings.HasPrefix(fragment, ".") {
			continue
		}
		if hasMentionControlRune(entry.name) {
			continue
		}
		if entry.dir {
			if _, excluded := composerMentionExcludedDirectories[entry.name]; excluded {
				continue
			}
		}
		entries = append(entries, mentionEntry{path: directory + entry.name, name: entry.name, dir: entry.dir})
	}
	return mentionItems(rankMentionEntries(entries, fragment))
}

func mentionItems(ranked []mentionEntry) []triggerItem {
	items := make([]triggerItem, 0, len(ranked))
	for _, entry := range ranked {
		name := entry.name
		icon := "file"
		if entry.dir {
			name += "/"
			icon = "folder"
		}
		description := ""
		if i := strings.LastIndexByte(entry.path, '/'); i > 0 {
			description = entry.path[:i]
		}
		items = append(items, triggerItem{
			name: name, description: description, icon: icon, path: entry.path, dir: entry.dir,
		})
	}
	return items
}

// mentionVisibleForQuery is search.ts:307-310: hidden path segments stay out of
// a global query unless the user typed a dot.
func mentionVisibleForQuery(path, query string) bool {
	if strings.HasPrefix(query, ".") || strings.Contains(query, "/.") {
		return true
	}
	for _, segment := range strings.Split(path, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

// mentionIndexMaxEntries bounds one workspace index; it matches the official
// 50,000-entry cap.
const mentionIndexMaxEntries = 50000

// mentionIndexRefresh is how long a settled index answers before a background
// rebuild starts; the stale entries keep answering meanwhile, as
// search.ts:132-170 serves a stale generation.
const mentionIndexRefresh = 30 * time.Second

type mentionIndexCache struct {
	sync.Mutex
	project       string
	owner         *dsh.Client
	sessionID     string
	standalone    *composerDraft
	entries       []mentionEntry
	ready         bool
	building      bool
	built         time.Time
	generation    uint64
	invalidations uint64
	settledAt     uint64
}

var workspaceMentionIndex mentionIndexCache

// Tool results invalidate only their Agent's existing index, including errors
// (file-reference-local/src/index.ts:92-95). The next bare query starts refresh.
func (a *desktop) invalidateMentionIndexForEvent(source *dsh.Client, event dsh.Event) {
	if source == nil || event.Type != "tool/result" || event.SessionID == "" {
		return
	}
	cache := &workspaceMentionIndex
	cache.Lock()
	if cache.owner == source && cache.sessionID == event.SessionID {
		cache.invalidations++
	}
	cache.Unlock()
}

// mentionIndex returns the workspace index when one is ready and starts a
// background build otherwise. The build never blocks the composer frame.
func (a *desktop) mentionIndex() []mentionEntry {
	project := a.project.Path
	if project == "" {
		return nil
	}
	// A disconnected composer still has a distinct owner; nil clients must not
	// merge two windows' indexes. The draft token does not retain the desktop.
	var standalone *composerDraft
	if a.client == nil {
		standalone = a.composerDraftState()
	}
	cache := &workspaceMentionIndex
	cache.Lock()
	if cache.project != project || cache.owner != a.client || cache.sessionID != a.sessionID || cache.standalone != standalone {
		cache.project, cache.entries, cache.ready, cache.building = project, nil, false, false
		cache.owner, cache.sessionID, cache.standalone = a.client, a.sessionID, standalone
		cache.invalidations, cache.settledAt = 0, 0
	}
	entries, ready := cache.entries, cache.ready
	stale := ready && (cache.settledAt < cache.invalidations || time.Since(cache.built) > mentionIndexRefresh)
	if !cache.building && (!ready || stale) {
		cache.building = true
		cache.generation++
		a.buildMentionIndex(project, cache.generation)
	}
	cache.Unlock()
	if !ready {
		return nil
	}
	return entries
}

// The caller holds the index mutex while capturing this build's invalidations.
func (a *desktop) buildMentionIndex(project string, generation uint64) {
	startedAt := workspaceMentionIndex.invalidations
	win := a.window
	owner, sessionID := a.client, a.sessionID
	var standalone *composerDraft
	if owner == nil {
		standalone = a.composerDraftState()
	}
	go func() {
		entries, err := scanMentionWorkspaceWithError(project)
		cache := &workspaceMentionIndex
		cache.Lock()
		if cache.project == project && cache.generation == generation && cache.owner == owner && cache.sessionID == sessionID && cache.standalone == standalone {
			cache.building = false
			if err == nil {
				cache.entries, cache.ready = entries, true
				cache.built = time.Now()
				cache.settledAt = startedAt
			}
		}
		cache.Unlock()
		if win != nil {
			win.Update(func() {})
		}
	}()
}

// scanMentionWorkspace retains the entry-only helper used by existing callers.
// Index builds use scanMentionWorkspaceWithError so a failed root cannot settle.
func scanMentionWorkspace(project string) []mentionEntry {
	entries, _ := scanMentionWorkspaceWithError(project)
	return entries
}

// scanMentionWorkspaceWithError is file-reference-local/src/search.ts:201-232:
// a breadth-first read that skips excluded directory basenames and unreadable
// subtrees, indexes files and directories, and stops at the entry cap. A root
// OpenRoot, Open, or ReadDir failure rejects the scan (search.ts:211-217,284-288).
func scanMentionWorkspaceWithError(project string) ([]mentionEntry, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	type pendingDirectory struct{ relative, osPath string }
	directories := []pendingDirectory{{relative: "", osPath: "."}}
	entries := make([]mentionEntry, 0, 1024)
	for cursor := 0; cursor < len(directories) && len(entries) < mentionIndexMaxEntries; cursor++ {
		directory := directories[cursor]
		folder, err := root.Open(directory.osPath)
		if err != nil {
			if cursor == 0 {
				return nil, err
			}
			continue
		}
		list, err := folder.ReadDir(-1)
		folder.Close()
		if err != nil {
			if cursor == 0 {
				return nil, err
			}
			continue
		}
		for _, entry := range list {
			if len(entries) >= mentionIndexMaxEntries {
				break
			}
			name := entry.Name()
			if !entry.IsDir() && !entry.Type().IsRegular() {
				continue
			}
			if hasMentionControlRune(name) {
				continue
			}
			if entry.IsDir() {
				if _, excluded := composerMentionExcludedDirectories[name]; excluded {
					continue
				}
			}
			path := name
			if directory.relative != "" {
				path = directory.relative + "/" + name
			}
			entries = append(entries, mentionEntry{path: path, name: name, dir: entry.IsDir()})
			if entry.IsDir() {
				directories = append(directories, pendingDirectory{
					relative: path,
					osPath:   filepath.Join(directory.osPath, name),
				})
			}
		}
	}
	return entries, nil
}

type mentionEntry struct {
	path, name string
	dir        bool
}

type scoredMention struct {
	entry mentionEntry
	score int
}

// rankMentionEntries is search.ts:312-354: score by name exact/prefix/substring,
// then path substring, then a subsequence; directories win ties, shorter paths
// before longer ones for a non-empty query, then the path text.
func rankMentionEntries(entries []mentionEntry, query string) []mentionEntry {
	scored := make([]scoredMention, 0, len(entries))
	for _, entry := range entries {
		score, ok := mentionScore(entry, query)
		if !ok {
			continue
		}
		scored = append(scored, scoredMention{entry: entry, score: score})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		left, right := scored[i], scored[j]
		if left.score != right.score {
			return left.score > right.score
		}
		if left.entry.dir != right.entry.dir {
			return left.entry.dir
		}
		if query != "" && len(left.entry.path) != len(right.entry.path) {
			return len(left.entry.path) < len(right.entry.path)
		}
		return left.entry.path < right.entry.path
	})
	if len(scored) > composerMenuMaxResults {
		scored = scored[:composerMenuMaxResults]
	}
	out := make([]mentionEntry, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.entry)
	}
	return out
}

func mentionScore(entry mentionEntry, query string) (int, bool) {
	if query == "" {
		return 0, true
	}
	path := strings.ToLower(entry.path)
	name := strings.ToLower(entry.name)
	needle := strings.ToLower(query)
	bonus := 0
	if entry.dir {
		bonus = 25
	}
	switch {
	case name == needle:
		return 1000 + bonus, true
	case strings.HasPrefix(name, needle):
		return 900 + bonus, true
	case strings.Contains(name, needle):
		return 700 + bonus, true
	case strings.Contains(path, needle):
		return 500 + bonus, true
	}
	if score, ok := mentionSubsequenceScore(path, needle); ok {
		return 300 + score + bonus, true
	}
	return 0, false
}

func mentionSubsequenceScore(target, query string) (int, bool) {
	runes := []rune(target)
	cursor, gap := 0, 0
	for _, want := range query {
		found := -1
		for i := cursor; i < len(runes); i++ {
			if runes[i] == want {
				found = i
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		gap += found - cursor
		cursor = found + 1
	}
	return max(0, 100-gap), true
}

// Client search rule (packages/client/AGENTS.md#search-and-filter, implemented
// by util/text-search/src/index.ts:282-300): names, titles, and labels match as
// substrings or word-start fuzzy subsequences; paths and opaque ids only as
// substrings; case and width are ignored; every whitespace-separated term must
// match some key. Prefix beats substring beats fuzzy beats a path/id substring,
// and equal scores keep the list's own order. (The official filter also folds
// diacritics; this native one folds case and width only.)
type triggerSearchKeys struct {
	// fuzzy comments on util/text-search's SearchKeys.
	fuzzy     []string
	substring []string
}

const (
	searchPrefixScore    = 4_000_000
	searchSubstringScore = 3_000_000
	searchFuzzyScore     = 2_000_000
	searchTextScore      = 1_000_000
)

// foldSearchRune maps one rune to its case- and width-insensitive form. It is
// one-to-one, so a folded string keeps the original rune indexes for word-start
// tests.
func foldSearchRune(r rune) rune {
	switch {
	case r >= 0xFF01 && r <= 0xFF5E: // fullwidth ASCII variants
		return unicode.ToLower(r - 0xFEE0)
	case r == 0x3000: // ideographic space
		return ' '
	}
	switch r {
	case 'ø', 'Ø':
		return 'o'
	case 'ł', 'Ł':
		return 'l'
	case 'đ', 'Đ', 'ð', 'Ð':
		return 'd'
	case 'ı':
		return 'i'
	case 'ħ', 'Ħ':
		return 'h'
	case 'ŧ', 'Ŧ':
		return 't'
	}
	return unicode.ToLower(r)
}

func foldSearchText(text string) string {
	runes := []rune(text)
	for i, r := range runes {
		runes[i] = foldSearchRune(r)
	}
	return string(runes)
}

func isSearchWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func isUnspacedRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// searchWordStarts returns the rune indexes that begin a word: the first rune,
// a rune after a non-word rune, a camel-case hump, or one of the unspaced
// scripts' characters (text-search/src/index.ts:52-79).
func searchWordStarts(runes []rune) []int {
	starts := make([]int, 0, len(runes))
	for i, r := range runes {
		if i == 0 {
			starts = append(starts, i)
			continue
		}
		previous := runes[i-1]
		if !isSearchWordRune(previous) || isUnspacedRune(r) || unicode.IsUpper(r) && unicode.IsLower(previous) {
			starts = append(starts, i)
		}
	}
	return starts
}

// searchSubsequenceScore matches every term rune in order from a word start;
// the score grows as the gaps shrink (the fuzzysort ordering the official
// search keeps inside its fuzzy tier).
func searchSubsequenceScore(text string, term []rune) (int, bool) {
	if len(term) == 0 {
		return 0, false
	}
	runes := []rune(text)
	folded := make([]rune, len(runes))
	for i, r := range runes {
		folded[i] = foldSearchRune(r)
	}
	best := -1
	for _, start := range searchWordStarts(runes) {
		if start >= len(folded) || folded[start] != term[0] {
			continue
		}
		cursor, gap, matched := start+1, 0, true
		for _, want := range term[1:] {
			found := -1
			for i := cursor; i < len(folded); i++ {
				if folded[i] == want {
					found = i
					break
				}
			}
			if found < 0 {
				matched = false
				break
			}
			gap += found - cursor
			cursor = found + 1
		}
		if matched && (best < 0 || gap < best) {
			best = gap
		}
	}
	if best < 0 {
		return 0, false
	}
	return max(1, 1000-best), true
}

// searchTermScore scores one query term against one row's keys, best tier wins.
func searchTermScore(keys triggerSearchKeys, term string) (int, bool) {
	folded := []rune(foldSearchText(term))
	if len(folded) == 0 {
		return 0, true
	}
	needle := string(folded)
	best, found := 0, false
	take := func(score int) {
		if !found || score > best {
			best, found = score, true
		}
	}
	for _, text := range keys.fuzzy {
		foldedText := foldSearchText(text)
		switch index := strings.Index(foldedText, needle); {
		case index == 0:
			take(searchPrefixScore)
		case index > 0:
			take(searchSubstringScore)
		default:
			if score, ok := searchSubsequenceScore(text, folded); ok {
				take(searchFuzzyScore + score)
			}
		}
	}
	for _, text := range keys.substring {
		if strings.Contains(foldSearchText(text), needle) {
			take(searchTextScore)
		}
	}
	return best, found
}

// searchScore is the total score across every term; all of them must match.
func searchScore(keys triggerSearchKeys, query string) (int, bool) {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return 0, true
	}
	total := 0
	for _, term := range terms {
		score, ok := searchTermScore(keys, term)
		if !ok {
			return 0, false
		}
		total += score
	}
	return total, true
}

// hostCommandFace is the client-owned face of one built-in Host command
// (ui-commands/src/client/presentation.ts:24-48 and locale/zh.json). `model`
// is ordered in the Commands section but owns no face: it keeps the Host
// description and shows no glyph.
type hostCommandFace struct {
	label, description     string
	labelEn, descriptionEn string
	icon                   string
}

var hostCommandFaces = map[string]hostCommandFace{
	"goal":       {"目标", "设置或查看长期任务目标", "Goal", "Set or view the goal for a long-running task", "goal-outline-regular"},
	"plan":       {"计划", "进入或退出计划模式", "Plan", "Enter or leave plan mode", "plan-outline-regular"},
	"feedback":   {"反馈", "发送关于当前会话的反馈", "Feedback", "Record feedback about this session", "paper-plane-outline-regular"},
	"compact":    {"压缩", "压缩以上对话内容", "Compact", "Compact older conversation history", "compact-outline-regular"},
	"permission": {"权限", "切换权限预设（沙箱模式与审批策略）", "Permission", "Switch the permission preset (sandbox mode + approval policy)", "permission-full-access-regular"},
	"export":     {"下载日志", "将当前会话内容导出为 ZIP", "Export", "Download this Session log as a ZIP archive", "download-outline-regular"},
}

// hostMenuAddOrder and hostMenuCommandsOrder are presentation.ts:18-22's
// SECTION_ROWS: usage order inside each section. Catalog rows outside both
// lists close the Commands section in catalog order.
var (
	hostMenuAddOrder      = []string{"file", "goal", "plan", "feedback"}
	hostMenuCommandsOrder = []string{"compact", "permission", "model", "export"}
)

// Host command identities and localized claim tokens, exactly
// packages/interaction/commands/src/builtin.ts:4-20.
var (
	builtinCommandDefinitionIDs = map[string]string{
		"goal":       "@deepseek-ai/dsh-command-goal",
		"plan":       "@deepseek-ai/dsh-plan-mode",
		"feedback":   "@deepseek-ai/dsh-command-feedback",
		"compact":    "@deepseek-ai/dsh-command-compact",
		"permission": "@deepseek-ai/dsh-permission-presets",
		"export":     "@deepseek-ai/dsh-session-log-export",
	}
	builtinCommandTokens = map[string]string{
		"goal": "目标", "plan": "计划", "feedback": "反馈",
		"compact": "压缩", "permission": "权限", "export": "导出",
	}
)

// builtinCommandCapability identifies a first-party definition after scoped
// shadowing, as builtin.ts:27-30 does.
func builtinCommandCapability(descriptor dsh.CommandDescriptor) string {
	for capability, definitionID := range builtinCommandDefinitionIDs {
		if descriptor.DefinitionID == definitionID {
			return capability
		}
	}
	return ""
}

// hostCommandClaimToken is resolution.ts:12-15's menu-pick spelling: the
// localized token for a known first-party definition, the registered name
// otherwise.
func hostCommandClaimToken(descriptor dsh.CommandDescriptor, english bool) string {
	capability := builtinCommandCapability(descriptor)
	if capability == "" || english {
		return descriptor.Name
	}
	if token := builtinCommandTokens[capability]; token != "" {
		return token
	}
	return descriptor.Name
}

// sectionSlashCommandItems applies presentation.ts:74-85 to the combined
// Host and contribution rows. Unlisted rows keep catalog then registration order.
func sectionSlashCommandItems(items []triggerItem) []triggerItem {
	byName := make(map[string]triggerItem, len(items))
	ordered := make([]triggerItem, 0, len(items))
	for _, item := range items {
		if item.disabled {
			ordered = append(ordered, item)
		} else if item.command != "" {
			byName[item.command] = item
		}
	}
	taken := make(map[string]struct{}, len(items))
	appendName := func(name string) {
		item, ok := byName[name]
		if !ok {
			return
		}
		if _, done := taken[name]; done {
			return
		}
		taken[name] = struct{}{}
		item.section = hostCommandSection(name)
		ordered = append(ordered, item)
	}
	for _, name := range hostMenuAddOrder {
		appendName(name)
	}
	for _, name := range hostMenuCommandsOrder {
		appendName(name)
	}
	for _, item := range items {
		appendName(item.command)
	}
	return ordered
}

// slashCommandMenuItems ranks the complete command source by name and label;
// shortcuts stay outside this projection (ui-commands/service.ts:226-251).
func slashCommandMenuItems(items []triggerItem, query string) []triggerItem {
	if query == "" {
		return sectionSlashCommandItems(items)
	}
	var status []triggerItem
	ranked := make([]triggerItem, 0, len(items))
	scores := make([]int, 0, len(items))
	for _, item := range items {
		item.section = sectionNone
		if item.disabled {
			status = append(status, item)
			continue
		}
		score, ok := searchScore(triggerSearchKeys{fuzzy: []string{item.command, item.name}}, query)
		if !ok {
			continue
		}
		ranked = append(ranked, item)
		scores = append(scores, score)
	}
	stableSortByScore(ranked, scores)
	return append(status, ranked...)
}

// hostCommandSection is the section a catalog row belongs to: the Add block's
// names, else Commands (presentation.ts:74-86).
func hostCommandSection(name string) triggerSection {
	for _, add := range hostMenuAddOrder {
		if add == name {
			return sectionAdd
		}
	}
	return sectionCommands
}

// hostSlashCandidates composes the `/` source's Host rows. An empty query lists
// the Add and Commands sections in usage order; a typed query ranks every
// visible row by name and localized label through the client search rule and
// drops the headings, as ui-commands does (service.ts:226-252). A failed
// catalog read becomes an explicit status row rather than an empty menu.
func hostSlashCandidates(commands []dsh.CommandDescriptor, query string, leading bool, english bool, loadErr string) []triggerItem {
	items := make([]triggerItem, 0, len(commands)+1)
	for _, descriptor := range commands {
		if descriptor.Name == "" || !leading && descriptor.Input != nil {
			continue
		}
		face, hasFace := hostCommandFaces[builtinCommandCapability(descriptor)]
		label, description, icon := descriptor.Name, descriptor.Description, ""
		if hasFace {
			label, description, icon = face.label, face.description, face.icon
			if english {
				label, description = face.labelEn, face.descriptionEn
			}
		}
		item := triggerItem{
			name: label, description: description, icon: icon,
			section: hostCommandSection(descriptor.Name),
			command: descriptor.Name,
			argued:  descriptor.Input != nil,
		}
		if label != descriptor.Name {
			item.alias = descriptor.Name
		}
		if item.argued {
			item.claim = "/" + hostCommandClaimToken(descriptor, english) + " "
		}
		items = append(items, item)
	}
	items = slashCommandMenuItems(items, query)
	if loadErr != "" {
		title, detail := "Host 命令读取失败", loadErr
		if english {
			title = "Host commands unavailable"
		}
		items = append([]triggerItem{{
			name: title, description: detail, disabled: true, status: statusHostCommandsFailed,
			detail: loadErr, section: sectionCommands,
		}}, items...)
	}
	if len(items) > composerMenuMaxResults {
		items = items[:composerMenuMaxResults]
	}
	return items
}

// stableSortByScore orders rows by descending score, keeping the list's own
// order on ties (text-search/src/index.ts:298).
func stableSortByScore(items []triggerItem, scores []int) {
	indexes := make([]int, len(items))
	for i := range indexes {
		indexes[i] = i
	}
	sort.SliceStable(indexes, func(a, b int) bool { return scores[indexes[a]] > scores[indexes[b]] })
	ordered := make([]triggerItem, len(items))
	for target, source := range indexes {
		ordered[target] = items[source]
	}
	copy(items, ordered)
}

// sessionCandidates lists the live `@` Session source for the current project,
// split into the official Subagents and Sessions sections.
func (a *desktop) sessionCandidates(query string) []triggerItem {
	children := a.subagentChildren()
	labels := a.sessionCandidateDisplayLabels(children)
	rows := sessionCandidateItems(a.sessions, a.sessionID, a.project.Path, query, time.Now(), menuLanguage(a), labels)
	return groupSubagentCandidates(rows, children)
}

// groupSubagentCandidates places direct children before ordinary Sessions,
// preserving rank within both groups. Matching and the source limit already
// applied (session-reference/src/index.ts:234-237; ui-reference/src/client/index.ts:125-145).
func groupSubagentCandidates(rows []triggerItem, children map[string]string) []triggerItem {
	if len(children) == 0 {
		return rows
	}
	childRows := make([]triggerItem, 0, len(children))
	otherRows := make([]triggerItem, 0, len(rows))
	for _, row := range rows {
		_, child := children[row.sessionID]
		if !child {
			otherRows = append(otherRows, row)
			continue
		}
		row.section = sectionSubagents
		childRows = append(childRows, row)
	}
	if len(childRows) == 0 {
		return rows
	}
	return append(childRows, otherRows...)
}

// sessionCandidateItems searches titles and optional display labels before
// ranking and limiting the Session source (session-reference/src/index.ts:99-103,229-237).
// A known display label owns the row and mention text; otherwise the title or id
// does. groupSubagentCandidates partitions these bounded rows afterwards.
func sessionCandidateItems(sessions []dsh.Session, currentID, projectPath, query string, now time.Time, english bool, displayLabels ...map[string]string) []triggerItem {
	type scored struct {
		item     triggerItem
		affinity int
		score    int
	}
	var labels map[string]string
	if len(displayLabels) > 0 {
		labels = displayLabels[0]
	}
	ranked := make([]scored, 0, len(sessions))
	for _, session := range sessions {
		if session.ID == "" || session.ID == currentID {
			continue
		}
		title := strings.Join(strings.Fields(session.Title), " ")
		label := title
		if display := labels[session.ID]; display != "" {
			label = display
		}
		fuzzy := []string{}
		if title != "" {
			fuzzy = append(fuzzy, title)
		}
		if label != "" && label != title && label != session.ID {
			fuzzy = append(fuzzy, label)
		}
		if label == "" {
			label = session.ID
		}
		score, ok := searchScore(triggerSearchKeys{
			fuzzy:     fuzzy,
			substring: []string{session.ID, session.CWD},
		}, query)
		if !ok {
			continue
		}
		description := sessionAgeText(session.UpdatedAt, now, english)
		if session.CWD != "" && projectPath != "" && filepath.Clean(session.CWD) != filepath.Clean(projectPath) {
			location := session.CWD
			if description != "" {
				location += " · " + description
			}
			description = location
		}
		affinity := 2
		if session.CWD == "" {
			affinity = 1
		} else if projectPath != "" && session.CWD == projectPath {
			affinity = 0
		}
		ranked = append(ranked, scored{
			item: triggerItem{
				name: label, description: description, icon: "queue-outline-regular",
				section: sectionSessions, mention: "@" + label + " ", sessionID: session.ID,
			},
			affinity: affinity,
			score:    score,
		})
	}
	// session-reference/index.ts:234-237,474-477 compares exact directories
	// before text relevance, then bounds the complete ranked source.
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].affinity != ranked[j].affinity {
			return ranked[i].affinity < ranked[j].affinity
		}
		return ranked[i].score > ranked[j].score
	})
	if len(ranked) > sessionReferenceCandidateLimit {
		ranked = ranked[:sessionReferenceCandidateLimit]
	}
	items := make([]triggerItem, 0, len(ranked))
	for _, entry := range ranked {
		items = append(items, entry.item)
	}
	return items
}

// sessionAgeText is ui-primitives/src/relative-time.ts:25-36 with the
// ui-reference time.* words (ui-reference/src/client/locales.ts:28-32,61-63).
func sessionAgeText(updatedAt int64, now time.Time, english bool) string {
	if updatedAt <= 0 {
		return ""
	}
	const (
		minute = int64(60_000)
		hour   = int64(3_600_000)
		day    = int64(86_400_000)
	)
	diff := now.UnixMilli() - updatedAt
	if diff < 0 {
		diff = 0
	}
	type bucket struct {
		unit  string
		count int64
	}
	var value bucket
	switch {
	case diff < minute:
		value = bucket{"now", 0}
	case diff < hour:
		value = bucket{"minutes", diff / minute}
	case diff < day:
		value = bucket{"hours", diff / hour}
	case diff < 30*day:
		value = bucket{"days", diff / day}
	case diff < 365*day:
		value = bucket{"months", diff / (30 * day)}
	default:
		value = bucket{"years", diff / (365 * day)}
	}
	words := map[string][2]string{
		"now":     {"刚刚", "now"},
		"minutes": {"{n}分钟", "{n}min"},
		"hours":   {"{n}小时", "{n}h"},
		"days":    {"{n}天", "{n}d"},
		"months":  {"{n}个月", "{n}mo"},
		"years":   {"{n}年", "{n}y"},
	}
	word := words[value.unit][0]
	if english {
		word = words[value.unit][1]
	}
	if value.unit == "now" {
		return word
	}
	return strings.ReplaceAll(word, "{n}", strconv.FormatInt(value.count, 10))
}

// menuLanguage reports the active language used to build menu rows. The
// composer's render locale comes from the same setting (view.go: `Root().Lang`).
func menuLanguage(a *desktop) bool {
	return officialLanguageID(a.settings.locale) == "en"
}

// hostCommandRefresh bounds how long a ready catalog answers before a
// background reload; the official directory is invalidated by `commands/change`
// instead, which this native host does not forward to the conversation.
const hostCommandRefresh = 15 * time.Second

// hostCommandRetry is how soon a failed `commands/list` is asked again. The
// common failure is a Session that has not attached yet, so the retry must not
// wait for the full refresh window.
const hostCommandRetry = 2 * time.Second

// hostCommandCache is the per-session `commands/list` snapshot. Disconnecting
// keeps the last real catalog for local command refusal; changing Sessions or
// reattaching a live client invalidates it. Failed reads remain explicit.
type hostCommandCache struct {
	sync.Mutex
	sessionID  string
	source     *dsh.Client
	generation uint64
	commands   []dsh.CommandDescriptor
	loaded     bool
	loading    bool
	err        string
	fetchedAt  time.Time
}

var hostCommandsCache hostCommandCache

// invalidateHostCommands drops the cached catalog. Opening a Session changes
// which commands the Host offers it, so the menu must read again instead of
// showing the previous (or pre-attach) snapshot.
func invalidateHostCommands() {
	hostCommandsCache.Lock()
	hostCommandsCache.resetLocked()
	hostCommandsCache.Unlock()
}

func (cache *hostCommandCache) resetLocked() {
	cache.generation++
	cache.commands, cache.loaded = nil, false
	cache.loading, cache.err = false, ""
	cache.fetchedAt = time.Time{}
}

func (cache *hostCommandCache) publish(generation uint64, commands []dsh.CommandDescriptor, errText string) bool {
	cache.Lock()
	defer cache.Unlock()
	if cache.generation != generation {
		return false
	}
	cache.loading, cache.fetchedAt = false, time.Now()
	cache.commands, cache.loaded, cache.err = commands, errText == "", errText
	return true
}

// hostCommandSnapshot returns the session's Host command catalog, starting a
// background read when none is warm or the snapshot is stale. A read failure is
// returned as text and the status row names it; an in-flight first read returns
// neither rows nor an error.
func (a *desktop) hostCommandSnapshot() ([]dsh.CommandDescriptor, string) {
	commands, errText, _ := a.hostCommandSnapshotState()
	return commands, errText
}

// hostCommandSnapshotState reads the catalog and readiness under the same lock.
// A successful empty catalog is ready; a refresh keeps its old snapshot servable.
func (a *desktop) hostCommandSnapshotState() ([]dsh.CommandDescriptor, string, bool) {
	sessionID, client := a.sessionID, a.client
	cache := &hostCommandsCache
	cache.Lock()
	// Keep the real snapshot across disconnect. Clearing its source below
	// makes every live reattachment invalidate it, even if the client is reused.
	if cache.sessionID != sessionID || client != nil && cache.source != client {
		cache.sessionID, cache.source = sessionID, client
		cache.resetLocked()
	}
	if sessionID == "" {
		cache.Unlock()
		return nil, "", false
	}
	if client == nil {
		// No live connection can refresh the catalog; the last snapshot (if
		// any) stays readable and a pick reports the missing connection.
		cache.source = nil
		commands, loaded, errText := cache.commands, cache.loaded, cache.err
		cache.Unlock()
		return commands, errText, loaded
	}
	stale := cache.loaded && time.Since(cache.fetchedAt) > hostCommandRefresh
	// A failed read is retried sooner than a healthy snapshot goes stale: the
	// usual failure is a Session that had not attached yet, and the composer
	// must show its commands as soon as it does.
	retryAfter := hostCommandRefresh
	if cache.err != "" {
		retryAfter = hostCommandRetry
	}
	retry := cache.err == "" || time.Since(cache.fetchedAt) > retryAfter
	if !cache.loading && (stale || (!cache.loaded && retry)) {
		cache.loading = true
		a.fetchHostCommands(sessionID, client, cache.generation, menuLanguage(a))
	}
	commands, loaded, errText := cache.commands, cache.loaded, cache.err
	cache.Unlock()
	if !loaded {
		return nil, errText, false
	}
	return commands, errText, true
}

// fetchHostCommands reads `commands/list` off the UI thread. A winning read
// publishes all at once, as the official directory's epoch guard does
// (ui-commands/src/client/directory.ts:107-125).
func (a *desktop) fetchHostCommands(sessionID string, client *dsh.Client, generation uint64, english bool) {
	win := a.window
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		commands, err := client.ListCommands(ctx, sessionID)
		message := ""
		if err != nil {
			commands = nil
			message = hostCommandFailure(err, "list", english)
		}
		if hostCommandsCache.publish(generation, commands, message) && win != nil {
			win.Update(func() {})
		}
	}()
}

// hostCommandFailure names a read/execute failure explicitly; a native adapter
// that does not allow the operation must say so instead of rendering nothing.
func hostCommandFailure(err error, operation string, english bool) string {
	var requestError *dsh.RequestError
	if errors.As(err, &requestError) && requestError.Code == "native/method-not-allowed" {
		if english {
			return "The native host adapter does not expose commands/" + operation
		}
		return "原生 Host 适配器未开放 commands/" + operation
	}
	if english {
		return "commands/" + operation + " failed: " + err.Error()
	}
	return "commands/" + operation + " 调用失败：" + err.Error()
}

// resolveHostCommandToken resolves an exact scoped name first. A localized or
// English built-in alias only selects its actual first-party definition in the
// effective catalog (commands/src/builtin.ts:43-48).
func resolveHostCommandToken(commands []dsh.CommandDescriptor, token string) (dsh.CommandDescriptor, bool) {
	for _, command := range commands {
		if command.Name == token {
			return command, true
		}
	}
	capability := ""
	for name, localized := range builtinCommandTokens {
		if token == localized || token == name {
			capability = name
			break
		}
	}
	if capability == "" {
		return dsh.CommandDescriptor{}, false
	}
	definitionID := builtinCommandDefinitionIDs[capability]
	for _, command := range commands {
		if command.DefinitionID == definitionID {
			return command, true
		}
	}
	return dsh.CommandDescriptor{}, false
}

// splitCommandLine owns service.ts:327-333's String.trim and /\s/ boundary for
// both native contributions and Host commands. Keep the original argument
// separator; only the outer ECMAScript whitespace is trimmed.
func splitCommandLine(draft string) (token, args string, ok bool) {
	trimmed := strings.TrimFunc(draft, composerWhitespace)
	if !strings.HasPrefix(trimmed, "/") {
		return "", "", false
	}
	token = trimmed[1:]
	if boundary := strings.IndexFunc(token, composerWhitespace); boundary >= 0 {
		token, args = token[:boundary], token[boundary:]
	}
	return token, args, token != ""
}

// hostCommandLine resolves a complete command line through the effective
// directory. Bare commands with arguments stay on the normal send path
// (ui-commands/src/client/service.ts:345-367).
func hostCommandLine(draft string, commands []dsh.CommandDescriptor) (line, name string, ok bool) {
	token, args, parsed := splitCommandLine(draft)
	if !parsed {
		return "", "", false
	}
	return resolvedHostCommandLine(commands, token, args)
}

func resolvedHostCommandLine(commands []dsh.CommandDescriptor, token, args string) (line, name string, ok bool) {
	descriptor, found := resolveHostCommandToken(commands, token)
	if !found || descriptor.Input == nil && args != "" {
		return "", "", false
	}
	return "/" + descriptor.Name + args, descriptor.Name, true
}

// runHostCommand executes one bare command without the composer envelope.
func (a *desktop) runHostCommand(name string) {
	a.executeHostCommandLine("/"+name, name, nil)
}

func (a *desktop) refuseCommandAttachments(name string) {
	if menuLanguage(a) {
		a.notice = "/" + name + " does not accept attachments; remove them first"
	} else {
		a.notice = "/" + name + " 不接受附件，请先移除附件"
	}
}

// submitHostCommandLine is the composer's Enter adjudication for a Host
// command line. It reports whether it consumed the gesture; a line that is not
// a Host command stays with the normal send path.
func (a *desktop) submitHostCommandLine(input ui.Element, menu *composerTriggerMenu) bool {
	token, args, parsed := splitCommandLine(a.draft)
	if !parsed {
		return false
	}
	switch a.submitNativeCommandLine(token, args) {
	case nativeCommandSubmitHandled:
		return true
	case nativeCommandSubmitOrdinary:
		return false
	}
	if a.composerUploadsPending() {
		if menuLanguage(a) {
			a.notice = "Wait for attachments to upload; retry or remove failed uploads before running the command"
		} else {
			a.notice = "请等待附件上传完成，重试或移除失败的附件后再执行命令"
		}
		return true
	}
	commands, loadErr, ready := a.hostCommandSnapshotState()
	if loadErr != "" {
		// Failed directory reads cannot downgrade to a prompt or execute a
		// first-party descriptor guessed without the catalog (service.ts:344).
		a.notice = loadErr
		return true
	}
	if !ready && a.client != nil && a.sessionID != "" {
		// The official commands service awaits ensureReady before deciding whether
		// this Enter claims, executes, or falls through (service.ts:321-368).
		a.beginHostCommandEnterAttempt(menu)
		return true
	}
	line, name, ok := resolvedHostCommandLine(commands, token, args)
	if !ok {
		return false
	}
	descriptor, _ := resolveHostCommandToken(commands, name)
	if len(a.composerAttachmentList()) > 0 && (descriptor.Input == nil || !descriptor.Input.Attachments) {
		a.refuseCommandAttachments(token)
		return true
	}
	if descriptor.Input == nil {
		// Bare Enter consumes its guarded token before detached execution,
		// just like a bare menu pick (ui-commands/src/client/service.ts:363-366).
		if a.sessionID != "" && a.client != nil && !a.readOnlySession {
			a.consumeNativeCommandToken(a.sessionID, map[string]any{"via": "enter", "token": strings.TrimSpace(a.draft)})
		}
		a.runHostCommand(name)
		return true
	}
	a.executeHostCommandLine(line, name, menu)
	return true
}

// hostCommandClient is the two-operation Host command face the composer uses;
// *dsh.Client implements it, and the narrow interface keeps the call path
// testable without a live runtime.
type hostCommandClient interface {
	ListCommands(ctx context.Context, sessionID string) ([]dsh.CommandDescriptor, error)
	ExecuteCommand(ctx context.Context, sessionID, line string, attachments []dsh.AttachmentRef) (*dsh.CommandExecution, error)
}

// runHostCommandRequest sends one complete command line to the Host. The
// attachments are the composer's staged receipts, as the official client sends
// them with an argued command (commands/index.ts:360-403).
func runHostCommandRequest(ctx context.Context, client hostCommandClient, sessionID, line string, attachments []dsh.AttachmentRef) (*dsh.CommandExecution, error) {
	if client == nil {
		return nil, errors.New("dsh: no Host command client")
	}
	return client.ExecuteCommand(ctx, sessionID, line, attachments)
}

// executeHostCommandLine captures an input-claim envelope when menu is present.
// Bare commands run detached, without reading or consuming staged files.
// Settlement commits accepted Enter submissions on the UI thread.
func (a *desktop) executeHostCommandLine(line, name string, menu *composerTriggerMenu) {
	sessionID, client := a.sessionID, a.client
	english := menuLanguage(a)
	if sessionID == "" || client == nil {
		if english {
			a.notice = "DSH is not connected; cannot run " + line
		} else {
			a.notice = "未连接 DSH，无法执行 " + line
		}
		return
	}
	if a.readOnlySession {
		// The kernel never attached this Session, so every command would fail
		// with the same format error; say what the shell can actually do.
		a.notice = readOnlyCommandNotice(line, english)
		return
	}
	if menu != nil && menu.submission != nil {
		return
	}
	var submission *hostCommandSubmission
	var attachments []dsh.AttachmentRef
	if menu != nil {
		if a.composerUploadsPending() {
			if english {
				a.notice = "Wait for attachments to upload; retry or remove failed uploads before running the command"
			} else {
				a.notice = "请等待附件上传完成，重试或移除失败的附件后再执行命令"
			}
			return
		}
		submission, attachments = a.captureHostCommandSubmission()
		menu.submission = submission
	} else {
		submission = &hostCommandSubmission{
			owner:     composerDraftKey{a.project.Path, sessionID},
			client:    client,
			completed: make(chan hostCommandSettlement, 1),
		}
	}
	a.notice = ""
	win, appContext := a.window, a.appContext()
	go func() {
		ctx, cancel := context.WithTimeout(appContext, 30*time.Second)
		defer cancel()
		execution, err := runHostCommandRequest(ctx, client, sessionID, line, attachments)
		notice, accepted := hostCommandOutcome(execution, err, name, english, len(attachments) > 0)
		result := hostCommandSettlement{notice: notice, accepted: accepted}
		submission.completed <- result
		if win != nil {
			win.Update(func() {
				if menu != nil {
					a.settleHostCommandSubmission(menu)
				} else {
					a.completeHostCommandSubmission(submission, result, false)
				}
			})
		}
	}()
}

// hostCommandOutcome surfaces admission failures and attached handler errors.
// Admitted success and attachment-free handler errors render only in the durable
// command flow (ui-commands/src/client/service.ts:425-434,460-476).
func hostCommandOutcome(execution *dsh.CommandExecution, err error, name string, english, hasAttachments bool) (notice string, clear bool) {
	if err != nil {
		return hostCommandFailure(err, "execute", english), false
	}
	if execution == nil {
		if english {
			return "Unknown command: /" + name, false
		}
		return "未知命令：/" + name, false
	}
	if hasAttachments && execution.Result.Kind == "error" {
		if execution.Result.Text != "" {
			return execution.Result.Text, false
		}
		if english {
			return "/" + name + " failed", false
		}
		return "/" + name + " 执行失败", false
	}
	return "", true
}

// slashCandidates filters the native shortcut commands the same way the
// Plugins page's command palette does (MatchCommands), so `/` and that palette
// share one command catalog.
func slashCandidates(commands []slots.Command, query string) []triggerItem {
	matched := mygoui.MatchCommands(commands, query)
	if len(matched) > composerMenuMaxResults {
		matched = matched[:composerMenuMaxResults]
	}
	items := make([]triggerItem, 0, len(matched))
	for _, command := range matched {
		items = append(items, triggerItem{name: command.Label, description: command.Shortcut, run: command.Run})
	}
	return items
}

// composerMenuSectionTitle is one section's heading copy. The official `@`
// source publishes per-row sections from its own dictionary
// (ui-reference/src/client/locales.ts:18-20) and `/` uses the command
// dictionary (ui-commands/src/client/locales.ts:12-13). Both are 11px/16px rows
// in MenuView.module.css:74-87.
func composerMenuSectionTitle(c *ui.Context, section triggerSection) string {
	english := officialLanguageID(c.Locale()) == "en"
	switch section {
	case sectionFiles:
		if english {
			return "Files"
		}
		return "文件"
	case sectionSubagents:
		if english {
			return "Subagents"
		}
		return "子智能体"
	case sectionSessions:
		if english {
			return "Sessions"
		}
		return "对话"
	case sectionAdd:
		if english {
			return "Add"
		}
		return "添加"
	case sectionCommands:
		if english {
			return "Commands"
		}
		return "指令"
	case sectionShortcuts:
		// Native shortcut actions are this app's own commands, not Host slash
		// commands, so they get their own honest heading after the official two.
		if english {
			return "Shortcuts"
		}
		return "快捷命令"
	}
	return ""
}

// composerMenuDisplayRow is one built List row: a section heading or one
// candidate.
type composerMenuDisplayRow struct {
	header bool
	// first marks the menu's first heading; later headings carry the official
	// 3px top margin (MenuView.module.css:84-86).
	first   bool
	section triggerSection
	title   string
	item    int
}

// composerMenuDisplayRows expands candidates into section-heading and item
// rows. Breadcrumbs are rendered separately so list scrolling cannot move them.
func composerMenuDisplayRows(items []triggerItem, _ ...[]composerMentionCrumb) []composerMenuDisplayRow {
	rows := make([]composerMenuDisplayRow, 0, len(items)+4)
	previous, headings := sectionNone, 0
	previousSource, previousTitle := "", ""
	for index, item := range items {
		title := item.sectionTitle
		if title == "" {
			title = item.sourceTitle
		}
		newSource := item.source != previousSource
		if title != "" && (newSource || title != previousTitle) ||
			title == "" && item.section != sectionNone && (newSource || item.section != previous) {
			rows = append(rows, composerMenuDisplayRow{
				header: true, first: headings == 0, section: item.section, title: title,
			})
			headings++
		}
		previous, previousSource, previousTitle = item.section, item.source, title
		rows = append(rows, composerMenuDisplayRow{item: index})
	}
	return rows
}

// composerMenuVisibleMetrics reports the item rows' height and the headings'
// height for the first maxItems candidates. The panel keeps the official
// eight-row budget; headings sit on top of it.
func composerMenuVisibleMetrics(items []triggerItem, maxItems int) (listHeight, headingsHeight float32) {
	for _, row := range composerMenuDisplayRows(items[:max(0, min(len(items), maxItems))]) {
		if row.header {
			headingsHeight += composerMenuSectionHeight
			if !row.first {
				headingsHeight += composerMenuSectionGap
			}
		} else {
			listHeight += composerMenuRowHeight
		}
	}
	return listHeight, headingsHeight
}

// composerMenuBackground lifts the menu off the composer card: the official
// --dsw-specific-menu is a slightly raised surface over the input fill. Mixing
// the theme's text into its surface keeps that step in light and dark themes
// instead of hard-coding one palette.
func composerMenuBackground(c *ui.Context) ui.Color {
	return c.Theme().Surface.Mix(c.Theme().Text, 0.04)
}

// composerTriggerMenuView draws the menu card above the composer card, as
// MenuView.module.css:1-29 positions its overlay anchor: bottom 100% + 4px,
// z-index 100, 16px radius, 4px padding, and the prominent elevation. It is an
// Overlay panel attached to the input so the pointer reaches it outside the
// card's box and it flips inside the window (AttachTo).
func (a *desktop) composerTriggerMenuView(c *ui.Context, input, card ui.Element, menu *composerTriggerMenu) {
	crumbs := menu.mentionBreadcrumbs()
	if !menu.open || (len(menu.items) == 0 && len(crumbs) == 0) {
		return
	}
	cardBounds := card.Bounds()
	width := cardBounds.W
	if width <= 0 {
		width = a.conversationWidth(c) + 32
	}
	rows := composerMenuDisplayRows(menu.items)
	listHeight, headingsHeight := composerMenuVisibleMetrics(menu.items, composerMenuMaxRows)
	breadcrumbHeight := float32(0)
	if len(crumbs) > 0 {
		breadcrumbHeight = composerMenuBreadcrumbHeight
	}
	// MenuView.tsx:27-35 caps the list at 400px and clamps it to the room above
	// the composer, keeping the conversation header's 84px clear.
	available := cardBounds.Y - 4 - 84
	if cardBounds.Y <= 0 {
		if _, viewportHeight := c.Size(); viewportHeight > 0 {
			available = viewportHeight - 260
		}
	}
	available -= headingsHeight + breadcrumbHeight + 2*composerMenuPadding
	if available < composerMenuRowHeight {
		available = composerMenuRowHeight
	}
	maxListHeight := composerMenuMaxHeight - headingsHeight - breadcrumbHeight - 2*composerMenuPadding
	if maxListHeight < 0 {
		maxListHeight = 0
	}
	listHeight = min(listHeight, min(maxListHeight, available))
	panelHeight := listHeight + headingsHeight + breadcrumbHeight + 2*composerMenuPadding
	ui.Overlay(c, func() {
		panel := ui.Column(c).Width(width).Height(panelHeight).Padding(composerMenuPadding).
			Radius(composerMenuRadius).Background(composerMenuBackground(c)).
			Border(0.5, c.Theme().Border).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .35)).Clip().
			AttachTo(input, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0, 0, 12, 0)
		panel.Children(func() {
			if len(crumbs) > 0 {
				ui.Row(c).FillWidth().Height(composerMenuBreadcrumbHeight).Shrink(0).
					Padding(2, 4).Gap(3).AlignItems(ui.Center).Label(officialText(c, "目录导航")).Children(func() {
					for index, crumb := range crumbs {
						if index > 0 {
							appText(c, "›").FontSize(12).FixedLineHeight(18).TextColor(labelCaption).Shrink(0)
						}
						label := crumb.label
						if label == "工作区" {
							label = officialText(c, label)
						}
						if crumb.current {
							appText(c, label).FontSize(12).FixedLineHeight(18).SingleLine().
								Shrink(0).TextColor(labelCaption)
							continue
						}
						back := ui.ButtonBase(c).Row().Height(composerMenuBreadcrumbHeight-4).
							Padding(3, 6).AlignItems(ui.Center).KeepFocus().Radius(6).
							Cursor(ui.CursorPointer).Label(label)
						if back.Hovered() {
							back.Background(c.Theme().SurfaceHover)
						}
						back.Children(func() {
							appText(c, label).FontSize(12).FixedLineHeight(18).SingleLine().
								Shrink(0).TextColor(c.Theme().Text)
						})
						if back.Clicked() && menu.queueMentionCrumb(index) {
							c.Invalidate()
						}
					}
				})
			}
			if len(rows) == 0 {
				return
			}
			ui.List(c, &menu.list, len(rows), func(i int) {
				display := rows[i]
				if display.header {
					height := composerMenuSectionHeight
					top := float32(5)
					if !display.first {
						height += composerMenuSectionGap
						top += composerMenuSectionGap
					}
					ui.Row(c).Height(height).FillWidth().Shrink(0).
						Padding(top, 8, 2, 8).AlignItems(ui.Center).Children(func() {
						title := display.title
						if title == "" {
							title = composerMenuSectionTitle(c, display.section)
						}
						appText(c, title).FontSize(11).FontWeight(500).
							FixedLineHeight(16).TextColor(labelCaption).SingleLine()
					})
					return
				}
				item := menu.items[display.item]
				if item.disabled {
					// A status row says why a source is absent; it never runs,
					// never takes the highlight, and reads as supporting text.
					ui.Row(c).FillWidth().Height(composerMenuRowHeight).Padding(6, 8).Gap(6).
						AlignItems(ui.Center).Label(item.name).Children(func() {
						if item.icon != "" {
							glyph(c, item.icon, 14).TextColor(labelCaption)
						}
						appText(c, item.name).FontSize(13).FixedLineHeight(20).SingleLine().
							MaxWidthPercent(40).Shrink(0).TextColor(c.Theme().Text)
						if item.description != "" {
							appText(c, item.description).FontSize(12).FixedLineHeight(18).SingleLine().
								Grow(1).MinWidth(0).TextAlign(ui.End).TextColor(labelCaption)
						}
					})
					return
				}
				// KeepFocus is the combobox pattern: pressing an option must not
				// move the keyboard focus out of the textarea (MenuView.tsx:160-177).
				row := ui.ButtonBase(c).Row().Justify(ui.Start).FillWidth().Height(composerMenuRowHeight).Padding(6, 8).
					Gap(6).Radius(12).AlignItems(ui.Center).KeepFocus().
					Cursor(ui.CursorPointer).Label(item.name).Disabled(item.pending)
				hovered := row.Hovered()
				if hovered && menu.highlight != display.item {
					menu.highlight = display.item
				}
				if display.item == menu.highlight {
					row.Background(c.Theme().SurfaceHover)
				}
				drillClicked := false
				row.Children(func() {
					if item.icon != "" {
						glyph(c, item.icon, 14).TextColor(labelCaption)
					}
					appText(c, item.name).FontSize(13).FixedLineHeight(20).SingleLine().
						MaxWidthPercent(40).Shrink(0).TextColor(c.Theme().Text)
					if item.alias != "" {
						appText(c, item.alias).FontSize(12).FixedLineHeight(18).SingleLine().
							MaxWidthPercent(20).Shrink(0).TextColor(labelCaption)
					}
					if item.description != "" {
						appText(c, item.description).FontSize(12).FixedLineHeight(18).SingleLine().
							Grow(1).MinWidth(0).TextAlign(ui.End).TextColor(labelCaption)
					} else if item.dir {
						ui.Spacer(c)
						appText(c, officialText(c, "进入目录")).FontSize(11).FixedLineHeight(16).
							SingleLine().Shrink(0).TextColor(labelCaption)
					}
					if menu.trigger == '@' && item.dir {
						browseLabel := officialText(c, "进入目录")
						drill := ui.ButtonBase(c).Size(24, 24).Shrink(0).Center().KeepFocus().Radius(6).
							Cursor(ui.CursorPointer).Label(browseLabel + " " + item.name).Tooltip(browseLabel)
						if drill.Hovered() {
							drill.Background(c.Theme().SurfaceHover)
						}
						drill.Children(func() { glyph(c, "chevron-right-outline-regular", 14).TextColor(labelCaption) })
						if drill.Clicked() {
							drillClicked = true
							menu.highlight, menu.pick, menu.drill, menu.crumbPick = display.item, display.item, true, 0
							c.Invalidate()
						}
					}
				})
				if row.Clicked() && !drillClicked {
					menu.highlight, menu.pick, menu.drill, menu.crumbPick = display.item, display.item, false, 0
					c.Invalidate()
				}
			}).Height(listHeight + headingsHeight).FillWidth()
		})
	})
}
