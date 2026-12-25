package app

import (
	"sort"
	"strings"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The right sidebar registers tab types and retains content occurrences per
// Session. DockKit owns pane positions, selections, floating hosts and mode;
// official_rightbar_dock.go renders that layout with native UI controls.
//
// Official sources:
//   - packages/client/ui-sidebar-right/src/client/index.ts:233-308 — the
//     `rightbar` domain, its `rightbar.session` child, and the two keyed seats a
//     tab type registers its body and title into
//     (`sidebar.right.pane.tab`, `sidebar.right.pane.tab.title`).
//   - packages/client/ui-sidebar-right/src/client/shell/SidebarRight.tsx:126-260
//     — the seat that draws the panel, the strip and the two strip-end controls.
//   - packages/client/ui-sidebar-right/src/client/shell/SidebarRight.module.css:37-55,185-217
//     — the panel box (a column, clipped, min-width 0) and the tab body.
//   - packages/client/ui-sidebar-right/README.zh.md:52 — the strip reads, left to
//     right: tab chips with their close control, the add control, the pane's
//     split control, then the two panel controls at the top-right cell's end.
//   - packages/client/ui-sidebar-right/README.zh.md:61 — the panel takes the
//     conversation area's background and body type; it is a column of the page,
//     not a card floating over it.
//   - packages/client/ui-sidebar-right/README.zh.md:76,153 — per-Session tab
//     layout; native persistence restores the same DockKit layout and id mint.
//
//   - packages/client/ui-dockkit/src/components/dockkit.module.css:239-250,357-391,448-528
//     and TabPanel.tsx:292-459 — the kit's strip: 28px chips under a 10px top
//     inset, the add control, the split control, and the strip-end icon buttons
//     the panel's own controls ride.
//   - each shipped type's title seat: ui-sidebar-files/src/client/FilesTitle.tsx,
//     ui-sidebar-terminal/src/client/TerminalTitle.tsx,
//     ui-sidebar-browser/src/client/view/BrowserTitle.tsx,
//     ui-sidebar-documentpreview/src/client/TextTitle.tsx — the chip glyph and,
//     for the browser and document tabs, the chip text.
//
// MyGo adaptation: the official panel is absolutely positioned over the frame's
// right column and its width is a layout-store value the user drags. Here the
// panel is the third column of view.go's row, the right track of
// ui-layout/columns.ts: the width and its divider live in
// official_rightbar_layout.go (rightbarPanelWidth, rightbarResizeHandle), and
// the strip is drawn with the native ui package. The tab *types* still register
// through the shared slots kernel (internal/slotsapi), so terminal, browser and
// document preview each add their own body from their own file instead of the
// strip hardcoding them.
//
// The pane uses ui-layout's single docked column. Split and fullscreen
// presentation require a dock tree; the guide, add, select and close controls
// operate on independent tab occurrences below.

// rightbarLocaleNamespace is the official `sidebarRight` dictionary namespace
// (ui-sidebar-right/src/client/index.ts:194, locales.ts NS).
const rightbarLocaleNamespace = "sidebarRight"

// The rightbar slot keys, exactly as ui-sidebar-right declares them.
const (
	// rightbarSlotKey is the root-scoped entry the frame renders
	// (index.ts:234-241: `children: { 'rightbar.session': { kind: 'single', scope: 'session' } }`).
	rightbarSlotKey = "rightbar"
	// rightbarSessionSlotKey is the single Session-scoped seat inside it
	// (index.ts:242-263).
	rightbarSessionSlotKey = "rightbar.session"
	// rightbarPaneTabSlotKey is the keyed, Session-scoped seat one tab type
	// registers its body into, keyed by the type's implementation id
	// (index.ts:246, 290-304).
	rightbarPaneTabSlotKey = "sidebar.right.pane.tab"
	// rightbarPaneTabTitleSlotKey is the optional per-tab title seat
	// (index.ts:247, 305-308).
	rightbarPaneTabTitleSlotKey = "sidebar.right.pane.tab.title"
)

// rightbarSlotMap is the declaration table the two registration stages below
// pass down: the tab system's slots, in Go form (slotsapi.SlotMap).
var rightbarSlotMap = slotsapi.SlotMap{
	rightbarSlotKey: {
		Kind:  slotsapi.KindSingle,
		Scope: slotsapi.ScopeRoot,
		Owner: "RightbarRoot: { width, viewportWidth, canShow, active, retainTab } (ui-sidebar-right/src/client/shell/RightbarRoot.tsx:15-24)",
	},
	rightbarSessionSlotKey: {
		Kind:  slotsapi.KindSingle,
		Scope: slotsapi.ScopeSession,
		Owner: "SidebarRightInjected: { syncPresentation, splitPane, toggleFullscreen, openTab, closeTab, measureRoom, occurrence, hooks } (index.ts:220-262)",
	},
	rightbarPaneTabSlotKey: {
		Kind:  slotsapi.KindKeyed,
		Scope: slotsapi.ScopeSession,
		KeyProps: map[string]any{
			"*": "useTabInfo(): { sidebar: { expanded, fullscreen }, panel: { id, isFloating }, tab: { id, visible, navigation, signal, actions } } (ui-sidebar-right/README.zh.md:86)",
		},
	},
	rightbarPaneTabTitleSlotKey: {
		Kind:  slotsapi.KindKeyed,
		Scope: slotsapi.ScopeSession,
	},
}

// Tab-strip geometry, from ui-dockkit: a 28px row under a 10px top inset
// (dockkit.module.css:239-250 .tabStrip), chips 100..190px wide with a 5px
// glyph gap (dockkit.module.css:353-391 .tab/.tabTitle), the 10px slot between
// two chips (:320-337), and 28px strip-end controls holding 15px glyphs
// (:448-462 .addTab, :508-528 .iconButton). The strip's own box is 38px — the
// 28px row plus its 10px top padding, which the content-box height at :244
// leaves inside the padding at :248 (the stylesheet counts no global border-box
// reset). The terminal body keeps 8px between the strip and its content
// (ui-sidebar-terminal/README.zh.md:50).
const (
	rightbarTabStripHeight = float32(38) // dockkit .tabStrip: 28px row + 10px inset
	rightbarTabChipHeight  = float32(28) // dockkit .tab height
	rightbarTabChipRadius  = float32(8)  // dockkit .tab border-radius (--dsw-radius-sm)
	// The chip's width limits are content-box in the stylesheet: 80px and 170px
	// of content plus the 10px + 10px inline padding (:362-365), so the box is
	// 100..190px (WIRING.md §6).
	rightbarTabChipMinWidth = float32(100) // dockkit .tab min-width 80 + 20 padding
	rightbarTabChipMaxWidth = float32(190) // dockkit .tab max-width 170 + 20 padding
	rightbarTabTitleGap     = float32(5)   // dockkit .tabTitle gap
	rightbarChromeGlyph     = float32(15)  // dockkit .iconButton svg
	rightbarTabStripPadTop  = float32(10)  // dockkit .tabStrip padding-block-start
	rightbarTabStripPadEnd  = float32(6)   // dockkit .tabStrip padding-inline-end
	rightbarTabStripGap     = float32(4)   // dockkit .tabStrip gap
	// The slot between two chips: a 10px box whose 0.5px hairline is 14px tall
	// (dockkit.module.css:320-337).
	rightbarTabSlotWidth = float32(10) // dockkit .slot width
	rightbarTabSlotRule  = float32(14) // dockkit .slot::before height
	rightbarTabBodyInset = float32(8)  // ui-sidebar-terminal/README.zh.md:50
)

// rightbarTabDefinition is one registered tab type: the official
// SidebarRightTabDefinition (ui-sidebar-right/src/client/tab-registry.ts) plus
// the Go renderer for its body.
type rightbarTabDefinition struct {
	// Multiple permits independent page occurrences (terminal and browser).
	Multiple bool
	// Kind is the tab kind the strip opens (`kind` in the official definition).
	Kind string
	// ID is this implementation's identity in the tab system (`id`), also the
	// key its body registers under (index.ts:243-246).
	ID string
	// Title is the strip text. The official `title(address)` is captured when
	// the tab opens; a resource type narrows it per open tab instead
	// (see rightbarTabTitle).
	Title string
	// Order is the guide entry order: terminal 20, browser 30
	// (ui-sidebar-terminal/src/client/index.ts:74, ui-sidebar-browser/src/client/definition.tsx:27-30).
	Order int
	// Priority is the official definition band for resource claims: `fallback`
	// is the plain viewer, `builtin` a shipped type, `extension` a narrower one
	// (ui-sidebar-right/README.zh.md:88). It is only informational for a kind.
	Priority string
	// GuideTitle and GuideDescription are the type's start-page capsule copy
	// (ui-sidebar-terminal/src/client/index.ts:74).
	GuideTitle       string
	GuideDescription string
	// RetainText is the tab chip text for the currently open content, e.g. the
	// document preview's basename (ui-sidebar-documentpreview/src/client/definition.ts:20-38).
	RetainText func(a *desktop, c *ui.Context) string
	// Body renders the tab body. It is the official keyed body seat.
	Body      func(a *desktop, c *ui.Context)
	TitleBody func(a *desktop, c *ui.Context, tab *rightbarTabRecord) bool
}

// rightbarTabRegistry holds the registered tab types. It is the two-stage
// official registration in one value: the `rightbar` domain declares
// `rightbar.session`, which declares the keyed body and title seats, and each
// tab type registers into the body seat keyed by its kind
// (ui-sidebar-right/src/client/index.ts:233-264, 290-308).
var rightbarTabRegistry = newRightbarTabRegistry()

// newRightbarTabRegistry declares the rightbar slots and returns the registry.
// A failure here is a wiring error in this file, so it panics as the official
// client throws on an undeclared slot (ui-sidebar-right/README.zh.md:95).
func newRightbarTabRegistry() *slotsapi.Registry {
	registry := slotsapi.NewRegistry()
	mustRegisterRightbarSlot := func(options slotsapi.RegisterOptions) func() {
		dispose, err := registry.Register(options, nil)
		if err != nil {
			panic("rightbar: declare " + options.Name + ": " + err.Error())
		}
		return dispose
	}
	rootChildren := slotsapi.SlotMap{rightbarSlotKey: rightbarSlotMap[rightbarSlotKey]}.Children()
	mustRegisterRightbarSlot(slotsapi.RegisterOptions{
		Name: "root", Children: rootChildren, Registrant: "dsh-mygo/rightbar",
	})
	domainChildren := slotsapi.SlotMap{rightbarSessionSlotKey: rightbarSlotMap[rightbarSessionSlotKey]}.Children()
	mustRegisterRightbarSlot(slotsapi.RegisterOptions{
		Name: rightbarSlotKey, Children: domainChildren, Registrant: "dsh-mygo/rightbar",
	})
	seatChildren := slotsapi.SlotMap{
		rightbarPaneTabSlotKey:      rightbarSlotMap[rightbarPaneTabSlotKey],
		rightbarPaneTabTitleSlotKey: rightbarSlotMap[rightbarPaneTabTitleSlotKey],
	}.Children()
	mustRegisterRightbarSlot(slotsapi.RegisterOptions{
		Name: rightbarSessionSlotKey, Children: seatChildren, Registrant: "dsh-mygo/rightbar",
	})
	return registry
}

// registerRightbarTab adds one tab type. The returned disposer removes only this
// registration and restores a shadowed one, as a Cordis effect does
// (ui-sidebar-right/README.zh.md:83: both stages live in the type's own effect).
func registerRightbarTab(def rightbarTabDefinition) (func(), error) {
	if def.Kind == "" || def.Body == nil {
		return func() {}, nil
	}
	priority := rightbarTabBandPriority(def.Priority)
	order := def.Order
	return rightbarTabRegistry.Register(slotsapi.RegisterOptions{
		Name:       rightbarPaneTabSlotKey,
		Key:        slotsapi.Ptr(def.Kind),
		Order:      &order,
		Priority:   &priority,
		Locale:     rightbarLocaleNamespace,
		Registrant: def.ID,
	}, def)
}

// rightbarTabBandPriority maps the official claim bands to the slots kernel's
// shadowing rank: a narrower extension type outranks a shipped builtin, which
// outranks the generic fallback viewer (ui-sidebar-right/README.zh.md:88).
func rightbarTabBandPriority(band string) int {
	switch band {
	case "extension":
		return 2
	case "builtin":
		return 1
	}
	return 0
}

// rightbarTabs lists the registered tab types in strip order: the definition
// order, then the kind, so the strip is stable against registration order.
func rightbarTabs() []rightbarTabDefinition {
	entries := rightbarTabRegistry.EntriesOfSlot(rightbarPaneTabSlotKey)
	defs := make([]rightbarTabDefinition, 0, len(entries))
	for _, entry := range entries {
		if def, ok := entry.Component.(rightbarTabDefinition); ok {
			defs = append(defs, def)
		}
	}
	sort.SliceStable(defs, func(i, j int) bool {
		if defs[i].Order != defs[j].Order {
			return defs[i].Order < defs[j].Order
		}
		return defs[i].Kind < defs[j].Kind
	})
	return defs
}

// rightbarTab returns the registered type for one kind.
func rightbarTab(kind string) (rightbarTabDefinition, bool) {
	for _, def := range rightbarTabs() {
		if def.Kind == kind {
			return def, true
		}
	}
	return rightbarTabDefinition{}, false
}

// rightbarTabTitle is the chip text: the open content's own title when the type
// narrows it (document preview: the basename, resolveTabTitle in the official
// registry), otherwise the type's fixed title captured at open time.
func rightbarTabTitle(c *ui.Context, a *desktop, def rightbarTabDefinition) string {
	if def.RetainText != nil {
		if text := strings.TrimSpace(def.RetainText(a, c)); text != "" {
			return text
		}
	}
	return officialText(c, def.Title)
}

// rightbarPanelState retains content records beside the authoritative DockKit layout.
// Its desktop owns the project/Session map; occurrence state survives tab
// switches without being shared with another desktop.
type rightbarPanelState struct {
	project          string
	session          string
	tab              string // active kind, retained for existing resource-open callers
	activeID         string
	tabs             []*rightbarTabRecord
	dock             *dockkit.Surface
	minter           *dockkit.IDMinter
	persistence      rightbarPersistenceState
	dockUI           rightbarDockUIState
	history          []nativeRightbarHistoryEntry
	historyIndex     int
	historyRestoring bool
	stripScroll      ui.ScrollState
	guideScroll      ui.ScrollState
	guideHeight      float32
	windowBounds     map[dockkit.PaneID]mygo.Rectangle
}

// rightbarPanel preserves a separate layout for every desktop/project/Session.
func (a *desktop) rightbarPanel() *rightbarPanelState {
	state := a.rightbarPanelOwner()
	if tab := a.rightbar.rendering; tab != nil && tab.kind == "guide" {
		// GuideBody owns a value ScrollState in its panel scope. Give each retained
		// guide a separate scope without changing its existing extension signature.
		if tab.guidePanel == nil {
			tab.guidePanel = &rightbarPanelState{}
		}
		scope := tab.guidePanel
		scope.project, scope.session = state.project, state.session
		scope.dock, scope.minter, scope.tabs = state.dock, state.minter, state.tabs
		scope.projectDockSelection()
		return scope
	}
	return state
}

func (a *desktop) rightbarPanelOwner() *rightbarPanelState {
	if a.detachedRightbar != nil {
		return a.detachedRightbar.owner
	}
	if a.rightbar.sessions == nil {
		a.rightbar.sessions = make(map[string]*rightbarPanelState)
	}
	key := a.project.Path + "\x00" + a.sessionID
	state := a.rightbar.sessions[key]
	if state == nil {
		state = &rightbarPanelState{project: a.project.Path, session: a.sessionID}
		a.rightbar.sessions[key] = state
		if a.restoreRightbarPanel(state) {
			a.syncRestoredRightbarPresentation(state)
		}
		a.rightbarDockSurface(state)
	}
	return state
}

// rightbarPaneOpen reports whether the docked column is open. The open flag is
// the files pane's, so the existing Ctrl+Alt+B toggle, the conversation header
// entry and the strip's collapse control all drive one state
// (official_native_workspace.go:79-98).
func (a *desktop) rightbarPaneOpen() bool {
	if a.nativeMainPanelKey != "" {
		return false
	}
	if shown, _, _, reported := a.nativeRightbarPresentation(); reported {
		return shown
	}
	return a.nativeRightbarOwnerExpanded()
}

func (a *desktop) nativeRightbarOwnerExpanded() bool {
	if !a.nativeWorkspacePaneAvailable() {
		return false
	}
	pane := a.nativeWorkspace.sessions[a.sessionID]
	return pane != nil && pane.open
}

// rightbarOpenTab opens the docked column on one tab kind, the official
// ctx.sidebarRight.openTab: "the panel expands, because content the user cannot
// see is not open" (ui-sidebar-right/README.zh.md:95).
func (a *desktop) rightbarOpenTab(c *ui.Context, kind string) {
	if !a.nativeWorkspacePaneAvailable() {
		return
	}
	resource := ""
	if kind == "text" {
		if pane := a.nativeWorkspace.sessions[a.sessionID]; pane != nil {
			resource = a.documentPreviewAbsolute(pane.file)
		}
	}
	a.openRightbarRecord(kind, resource, false)
	if !a.rightbarPaneOpen() {
		a.toggleNativeWorkspacePane(c)
	}
	c.Invalidate()
}

// A layout report can show the column while its saved dock is collapsed.
// A direct close must clear that report even if the saved flag is already off.
func (a *desktop) rightbarClosePane(c *ui.Context) {
	if !a.rightbarPaneOpen() {
		return
	}
	a.nativeSidebarRightSetExpanded(false)
	c.Invalidate()
}

// rightbarPane is the docked column: the strip across its top edge and the
// active tab's body below (SidebarRight.module.css:37-55,185-217). Its width is
// the frame's right track (official_rightbar_layout.go, ui-layout/columns.ts):
// the saved preference clamped between 300px and 70% of the frame, cut to what
// the centre's 400px floor leaves, and closed when not even the 300px floor fits.
func (a *desktop) rightbarPane(c *ui.Context) {
	a.nativeSidebarCaptureContext(c)
	if a.sessionID == "" && !a.rightbarPaneOpen() {
		return
	}
	a.rightbarApplyDockActions(c)
	if !a.rightbarPaneOpen() {
		return
	}
	width := a.rightbarColumnWidth(c)
	if width <= 0 {
		return
	}
	ui.Column(c.Key("rightbar-" + a.sessionID)).Width(width).FillHeight().Shrink(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		if a.rightbarIsFullscreen(c) {
			return
		}
		a.rightbarDrawPanel(c, width)
		a.rightbarResizeHandle(c, width)
	})
}

// rightbarActiveChipFill is the active chip's fill: `--dsw-alias-markdown-tag`
// (dockkit.module.css:480-484 .tabActive), the light neutral-bluish-75 and the
// dark neutral-bluish-850 (design-platform.css:71,73,272,424).
func rightbarActiveChipFill(dark bool) ui.Color {
	if dark {
		return ui.Hex("#2c2c2e")
	}
	return ui.Hex("#f1f3f5")
}

// rightbarTabStrip draws the strip: the registered tab chips in their own
// scrolling box (dockkit .tabStrip > .stripTabs, dockkit.module.css:239-271), the
// add control, then the panel's own controls at the end
// (ui-sidebar-right/README.zh.md:52: chips yield in a narrow cell, while the
// controls after them never shrink or clip).
func (a *desktop) rightbarTabStrip(c *ui.Context, state *rightbarPanelState) {
	surface := a.rightbarDockSurface(state)
	pane, err := dockkit.GetPane(surface.Layout(), surface.Layout().ActivePaneID.NodeID())
	if err == nil {
		a.rightbarDockStrip(c, state, pane, true, 0)
	}
}

// rightbarTabSlot is the official `.slot` between two chips: a 10px box with a
// 0.5px, 14px hairline down its centre (dockkit.module.css:320-337). The two
// slots beside the active chip go blank, so the row reads as the tab between
// bare chips (:339-345); the hairline takes the border token the pane's own
// start border uses (--dsw-alias-border-l4, :336).
func rightbarTabSlot(c *ui.Context, blank bool) {
	ui.Box(c).Size(rightbarTabSlotWidth, rightbarTabChipHeight).Center().Shrink(0).Children(func() {
		if blank {
			return
		}
		ui.Box(c).Width(.5).Height(rightbarTabSlotRule).Background(c.Theme().Border)
	})
}

// rightbarTabGlyph is the strip glyph per official tab type, taken from each
// type's title seat: the files sheet and the document sheet (FileTypeIcon,
// ui-sidebar-files/src/client/FilesTitle.tsx:14-24 and
// ui-sidebar-documentpreview/src/client/TextTitle.tsx:16-23), the terminal
// prompt (IconApiOutlineRegular, ui-sidebar-terminal/src/client/TerminalTitle.tsx:42)
// and the browser globe (IconGlobeOutlineRegular,
// ui-sidebar-browser/src/client/view/BrowserTitle.tsx:13-16).
func rightbarTabGlyph(kind string) string {
	switch kind {
	case "guide":
		return "rightbar-compass"
	case "terminal":
		return "api-outline-regular"
	case "browser":
		return "globe-outline-regular"
	case "text":
		return "rightbar-document"
	}
	return "folder"
}

// rightbarDefaultTabKind follows contract/seed.ts: open the only guide entry
// directly, or show the start page when there are zero or multiple entries.
func rightbarDefaultTabKind() string {
	var entries []rightbarTabDefinition
	for _, def := range rightbarTabs() {
		if def.GuideTitle != "" {
			entries = append(entries, def)
		}
	}
	if len(entries) == 1 {
		return entries[0].Kind
	}
	if _, ok := rightbarTab("guide"); ok {
		return "guide"
	}
	if tabs := rightbarTabs(); len(tabs) > 0 {
		return tabs[0].Kind
	}
	return ""
}

// rightbarTabBody renders the active tab's body. A kind with no registered type
// says so with the official copy instead of drawing an empty pane
// (ui-sidebar-right/src/client/locales.ts:48).
func (a *desktop) rightbarTabBody(c *ui.Context, state *rightbarPanelState) {
	if tab := state.active(); tab != nil {
		a.rightbarDrawRecord(c, state, tab)
	}
}

// rightbarNote is one quiet body message: the official `.unavailable`
// paragraph (SidebarRight.module.css:198-203: 12px padding, tertiary ink,
// 13px body type).
func (a *desktop) rightbarNote(c *ui.Context, text string) {
	appText(c, text).FillWidth().Shrink(0).Padding(12).FontSize(13).LineHeight(1.6).
		TextColor(c.Theme().TextMuted).Wrap()
}

// rightbarCopy states one MyGo-only note — a capability this build cannot carry
// (no embedded browser engine, no terminal controller) or a state the official
// surface never reaches — in both languages. Official copy goes through
// officialText instead, which reads official_locale.go's dictionaries; these
// notes have no official original to read.
func rightbarCopy(c *ui.Context, zh, en string) string {
	if officialLanguageID(c.Locale()) == "en" {
		if translated, ok := officialEnglishText(zh); ok {
			return translated
		}
		return en
	}
	return zh
}

// init registers the tab types this build ships. Each registration is its own
// file's: the files tab is the existing workspace navigator, terminal/browser/
// text come from official_terminal_panel.go, official_browser_panel.go and
// official_document_preview.go. Registering through the table (not the strip)
// is what lets a later provider add a kind without touching this file.
func init() {
	registerRightbarTab(rightbarTabDefinition{
		Kind:             "files",
		ID:               "@deepseek-ai/dsh-client-ui-sidebar-files",
		Title:            "文件",
		Order:            10,
		Priority:         "builtin",
		GuideTitle:       "工作区文件",
		GuideDescription: "浏览会话工作区的文件",
		Body:             rightbarFilesBody,
	})
}

// rightbarFilesBody keeps the Files page's tree shown. Picking a file opens a
// resource tab instead of replacing this page (pinned FilesBody.tsx:2-8,47-50).
func rightbarFilesBody(a *desktop, c *ui.Context) {
	if a.nativeWorkspace.sessions[a.sessionID] == nil {
		a.rightbarNote(c, officialText(c, "这个会话没有工作区目录。"))
		return
	}
	tab := a.rightbarCurrentTab()
	if tab == nil || tab.kind != "files" {
		return
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		a.sidebarFilesPage(c)
	})
}
