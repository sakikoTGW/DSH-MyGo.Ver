package sidebarfiles

import (
	"strconv"

	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

// Row and chrome metrics, from FileTree.module.css and FilesBody.module.css.
const (
	// RowHeight is one tree row: the `.action` 5px 10px inset around a 20px
	// line at the page's 13px body type (FilesBody.module.css `.page`
	// line-height 1.5).
	RowHeight float32 = 30
	// RowPaddingX is the row's left and right inset (`.action` padding 5px 10px).
	RowPaddingX float32 = 10
	// RowGap is the room between a row's glyph and its name (`.action` gap 6px).
	RowGap float32 = 6
	// LevelIndent is one nested level's indent: FileTree.module.css:8-10 sets
	// the padding to 18px for every nested level.
	LevelIndent float32 = 18
	// GlyphSize is the row glyph: the folder sheet and the 16px type sheet.
	GlyphSize float32 = 16
	// NameFontSize and NameLineHeight are one row's name.
	NameFontSize   float32 = 13
	NameLineHeight float32 = 20
	// NoteFontSize, NoteLineHeight, NotePaddingX and NotePaddingY are one note
	// line (`.note`: padding 3px 10px, font-size 12px).
	NoteFontSize   float32 = 12
	NoteLineHeight float32 = 18
	NotePaddingX   float32 = 10
	NotePaddingY   float32 = 3
	// RadiusMD is `--dsw-radius-md`, the row's and the search field's corner.
	RadiusMD float32 = 8
	// RadiusLG is `--dsw-radius-lg`, the navigator card's corner.
	RadiusLG float32 = 10

	// HeaderHeight, HeaderPaddingLeft, HeaderPaddingRight and HeaderGap are the
	// files page's header row (`.header`: height 38px, padding 0 6px 0 16px,
	// gap 4px).
	HeaderHeight       float32 = 38
	HeaderPaddingLeft  float32 = 16
	HeaderPaddingRight float32 = 6
	HeaderGap          float32 = 4
	// PathMarginRight keeps the path 16px clear of reload (`.path`
	// margin-right 12px plus the header's 4px gap).
	PathMarginRight float32 = 12
	// ToolSize, ToolGlyph and ToolRadius are the header's 28px icon button
	// around a 15px glyph (`.tool`).
	ToolSize   float32 = 28
	ToolGlyph  float32 = 15
	ToolRadius float32 = 6
	// ToggleGlyph is the landscape folder's 16px slot in the navigator toggle
	// (`.tool[data-files-navigator-toggle] svg`).
	ToggleGlyph float32 = 16

	// SearchBarHeight is the search bar's box, which also places anything drawn
	// below it (`--files-search-bar-height: 42px`).
	SearchBarHeight float32 = 42
	// SearchToolSize and SearchToolGlyph are the bar's icon controls inside the
	// field (`.searchTool`: 24px, 14px glyph).
	SearchToolSize  float32 = 24
	SearchToolGlyph float32 = 14
	// SearchStatusMinHeight and SearchStatusPaddingLeft are the results status
	// line (`.searchStatus`: min-height 18px, padding 2px 18px 0).
	SearchStatusMinHeight   float32 = 18
	SearchStatusPaddingLeft float32 = 18
	// BodyPaddingTop, BodyPaddingBottom and BodyPaddingLeft are the tree body's
	// inset (`.body`: padding 8px 0 8px 8px).
	BodyPaddingTop    float32 = 8
	BodyPaddingBottom float32 = 8
	BodyPaddingLeft   float32 = 8
	// StatusPaddingX and StatusPaddingY are the no-workspace status block
	// (`.status`: padding 12px 10px).
	StatusPaddingX float32 = 10
	StatusPaddingY float32 = 12
)

// Colors are the semantic aliases the official sheets paint with
// (FileTree.module.css: the `--dsw-alias-*` custom properties).
type Colors struct {
	// Primary is `--dsw-alias-label-primary`, the page's ink.
	Primary ui.Color
	// Secondary is `--dsw-alias-label-secondary`, a hidden row's ink.
	Secondary ui.Color
	// Tertiary is `--dsw-alias-label-tertiary`, the folder glyph's, a note
	// line's, and an inactive row's ink.
	Tertiary ui.Color
	// Hover is `--dsw-alias-interactive-bg-hover`, a hovered row's fill.
	Hover ui.Color
	// Active is `--dsw-alias-interactive-bg-active`, the current file's fill.
	Active ui.Color
	// Match is `--dsw-alias-state-business-primary`, a highlighted run's ink.
	Match ui.Color
}

// ThemeColors maps the native theme onto those aliases, so a drawing needs only
// the current theme.
func ThemeColors(theme *ui.Theme) Colors {
	if theme == nil {
		theme = ui.LightTheme()
	}
	return Colors{
		Primary:   theme.Text,
		Secondary: theme.TextMuted,
		Tertiary:  theme.TextMuted,
		Hover:     theme.SurfaceHover,
		Active:    theme.SurfacePressed,
		Match:     theme.Accent,
	}
}

// Deps is everything a drawing needs from the application shell: the current
// theme and icon set, the copy, and the callbacks a press makes. It carries no
// shell type, so the same drawing runs in the window and in tests.
type Deps struct {
	// List reads one directory's entries, as the Host's `workspaceFiles.list`
	// answers: the entries in the endpoint's order and whether the listing hit
	// its cap (face.ts:82-93). A nil List lists nothing.
	List func(dir string) (DirLevel, error)
	// Watch reports changes under one directory until the returned stop runs;
	// `changed` may arrive on another goroutine (face.ts:44-80). A nil Watch
	// watches nothing.
	Watch func(dir string, changed func()) (stop func(), err error)
	// Theme is the current theme; nil draws the light theme.
	Theme *ui.Theme
	// Colors overrides the theme's aliases when the shell keeps the official
	// `--dsw-alias-*` table itself; nil derives them from Theme.
	Colors *Colors
	// FileIcon draws the official file-type sheet for a path, or the colored folder
	// for the literal "folder": the type artwork the files page shows.
	FileIcon func(path string, size float32) ui.Element
	// Glyph draws one icon by name: `folder`, `folder-close-regular`,
	// `folder-open-regular`, `file`, `refresh-outline-regular`,
	// `search-outline-regular`, `close-outline-regular`,
	// `eye-outline-regular`, and `eye-off-outline-regular`. A nil Glyph draws
	// an empty glyph slot, which keeps the row's metrics.
	Glyph func(c *ui.Context, name string, size float32) ui.Element
	// Text resolves the namespace's copy; nil reads the Chinese dictionary.
	Text Text
	// Toggle asks to open or collapse one directory in the workspace tree;
	// expand says the press asks to expand it (FileTree.tsx:88-93, `onToggle`).
	Toggle func(entry TreeEntry, expand bool)
	// SearchToggle changes only the search result tree's expansion state
	// (FileNavigator.tsx:265-270; store.go:413-432).
	SearchToggle func(entry TreeEntry)
	// Open asks to open one file (FileTree.tsx:94-98, `onOpen`).
	Open func(entry TreeEntry)
	// FileMenu and DirectoryMenu bind the current frame's context to their row targets.
	// Inactive and other-kind rows do not expose either contribution.
	FileMenu      func(c *ui.Context, target ui.Element, entry TreeEntry)
	DirectoryMenu func(c *ui.Context, target ui.Element, entry TreeEntry)
	// Reload rereads the open directory tree (FilesBody.tsx:86-97).
	Reload func()
	// SetAutoRefresh changes the pane's automatic reread setting
	// (FilesBody.tsx:79-84).
	SetAutoRefresh func(enabled bool)
	// FocusSearch shows the search bar and gives its field the keyboard
	// (FilesBody.tsx:99-113).
	FocusSearch func()
	// SetSearchBarOpen changes the header search toggle without requesting focus.
	SetSearchBarOpen func(open bool)
	// ClearSearch empties the search text (FileNavigator.tsx:282-285).
	ClearSearch func()
	// ToggleHiddenEntries flips whether hidden entries are listed
	// (FileNavigator.tsx:375-381).
	ToggleHiddenEntries func()
	// OpenSearchSettings opens the search-settings panel
	// (FileNavigator.tsx:349-361).
	OpenSearchSettings func()
	// FocusTree moves the keyboard focus into the tree's first row
	// (sidebar-files README:88).
	FocusTree func()
	// RetrySearch runs a failed search again (FileNavigator.tsx:151-162).
	RetrySearch func()
	// Redraw asks for another frame after a press changed state.
	Redraw func()
}

// colors returns the aliases this drawing paints with.
func (d Deps) colors() Colors {
	if d.Colors != nil {
		return *d.Colors
	}
	return ThemeColors(d.Theme)
}

// text returns the copy resolver this drawing reads.
func (d Deps) text() Text { return textOr(d.Text) }

// glyph draws one icon, or an empty slot that keeps the metrics.
func (d Deps) glyph(c *ui.Context, name string, size float32) ui.Element {
	if d.Glyph != nil {
		return d.Glyph(c, name, size)
	}
	return ui.Box(c).Size(size, size).Shrink(0)
}

// redraw asks for another frame, when the shell asked for one.
func (d Deps) redraw() {
	if d.Redraw != nil {
		d.Redraw()
	}
}

// themeBorder returns the hairline color the sheets draw rules with.
func (d Deps) themeBorder() ui.Color {
	if d.Theme != nil {
		return d.Theme.Border
	}
	return ui.LightTheme().Border
}

// themeBackground returns the surface the navigator sits on.
func (d Deps) themeBackground() ui.Color {
	if d.Theme != nil {
		return d.Theme.Background
	}
	return ui.LightTheme().Background
}

// TreeView is one drawing's place in a tree: the rows the list built last and
// the heights it measured, kept from frame to frame. Each tree keeps its own,
// because the tree itself and a search's matches are two lists, and one
// ui.ListState shown by two lists in one frame is a defect.
type TreeView struct {
	list ui.ListState
	host string
}

// NewTreeView returns the view of one tree.
func NewTreeView() *TreeView { return &TreeView{} }

// Tree draws the whole tree from its root, as the official component returns
// the root level's list (FileTree.tsx:301-312).
//
// Rows are drawn flat with their level's indent, which is how a native column
// lays out the official nested lists: a child's row starts one LevelIndent
// further right, and a note line starts at its own level's inset.
//
// The rows are a virtualized list: ui.List builds the rows in its window and a
// few beyond, so a directory of thousands of entries costs the rows on screen
// and a scrolled frame measures only what scrolls in.
func Tree(c *ui.Context, deps Deps, in TreeInput, view *TreeView, host ...string) ui.Element {
	return TreeWithNotes(c, deps, in, nil, view, host...)
}

// TreeWithNotes draws the tree's rows and then the lines a search adds below
// them, in one list, so the lines scroll with the rows as the official body
// draws them after the matches' tree (FileNavigator.tsx:397-422).
func TreeWithNotes(c *ui.Context, deps Deps, in TreeInput, notes []string, view *TreeView, host ...string) ui.Element {
	colors, text := deps.colors(), deps.text()
	if view == nil {
		view = &TreeView{}
	}
	lines := VisibleRows(in, text)
	hostKey := ""
	if len(host) > 0 {
		hostKey = host[0]
	}
	visibleIndex := -1
	var visibleKey any
	if hostKey != "" && view.host != "" && hostKey != view.host {
		visibleIndex, _ = view.list.Visible()
		if visibleIndex >= 0 && view.list.Key != nil {
			visibleKey = view.list.Key(visibleIndex)
		}
	}
	first := -1
	for row, line := range lines {
		if line.Kind != RowNote && !line.Inactive && (line.Node.Kind == KindDirectory || line.Node.Kind == KindFile) {
			first = row
			break
		}
	}
	if in.FocusList && first >= 0 {
		view.list.ScrollTo(first, ui.Start)
	}
	keyFor := func(row int) any {
		switch {
		case row < 0:
			return ""
		case row < len(lines):
			if lines[row].Kind == RowNote {
				return "sidebarfiles/note-row/" + strconv.Itoa(row)
			}
			return rowKey(lines[row])
		default:
			return "sidebarfiles/note/" + strconv.Itoa(row-len(lines))
		}
	}
	view.list.Key = keyFor
	if visibleKey != nil {
		target := -1
		for row := range lines {
			if keyFor(row) == visibleKey {
				target = row
				break
			}
		}
		if target < 0 && len(lines) > 0 {
			target = max(0, min(visibleIndex, len(lines)-1))
		}
		if target >= 0 {
			view.list.ScrollTo(target, ui.Start)
		}
	}
	if hostKey != "" {
		view.host = hostKey
	}
	list := ui.List(c, &view.list, len(lines)+len(notes), func(row int) {
		if row >= len(lines) {
			noteLine(c, colors, notes[row-len(lines)])
			return
		}
		line := lines[row]
		if line.Kind == RowNote {
			note(c, deps, colors, line)
			return
		}
		entryRow(c, deps, colors, in.Highlight, line, row == first, in.FocusList && row == first)
	}).Grow(1).MinHeight(0).FillWidth().
		Padding(BodyPaddingTop, 0, BodyPaddingBottom, BodyPaddingLeft)
	return list
}

// entryRow draws one entry (FileTree.tsx:219-271, `Entry`). first marks the
// list's first actionable row, whose Up key returns to the search field.
func entryRow(c *ui.Context, deps Deps, colors Colors, highlight string, line Row, first, focus bool) {
	indent := RowPaddingX + float32(line.Depth)*LevelIndent
	// A directory toggles and an openable file opens; both take a press. An
	// entry that opens nothing keeps the row's metrics without a pointer.
	pressable := !line.Inactive && (line.Node.Kind == KindDirectory || line.Node.Kind == KindFile)
	var box ui.Element
	if pressable {
		box = ui.ButtonBase(c).Key(rowKey(line)).Cursor(ui.CursorPointer)
	} else {
		box = ui.Row(c).Key(rowKey(line))
	}
	if focus && pressable {
		box.Focus()
	}
	box.Row().FillWidth().Shrink(0).Height(RowHeight).Radius(RadiusMD).Gap(RowGap).AlignItems(ui.Center).
		Padding(0, RowPaddingX, 0, indent)
	if pressable {
		if line.Node.Kind == KindFile && deps.FileMenu != nil {
			deps.FileMenu(c, box, line.Node.Entry)
		} else if line.Node.Kind == KindDirectory && deps.DirectoryMenu != nil {
			deps.DirectoryMenu(c, box, line.Node.Entry)
		}
	}
	switch {
	case line.Inactive:
		// `.inactive:hover` stays transparent.
		box.Tooltip(line.Title)
	case line.Current:
		// The current file keeps its fill while hovered (`.current`,
		// `.current:hover`).
		box.Background(colors.Active)
	case box.Hovered():
		box.Background(colors.Hover)
	}
	box.Children(func() {
		icon, iconInk := "", colors.Tertiary
		switch line.Node.Kind {
		case KindDirectory:
			icon = "folder-close-regular"
			if line.Expanded {
				icon = "folder-open-regular"
			}
		case KindFile:
			// The type's coloured sheet, at the folder glyph's 16px slot.
			icon, iconInk = "file", colors.Secondary
		}
		// FileTree.tsx:230-233 renders open/closed folder glyphs according to
		// expansion; directory rows must not be routed through the file-type icon.
		if line.Node.Kind == KindDirectory {
			deps.glyph(c, icon, GlyphSize).TextColor(iconInk)
		} else if deps.FileIcon != nil {
			deps.FileIcon(line.Node.Entry.Path, GlyphSize)
		} else if icon != "" {
			deps.glyph(c, icon, GlyphSize).TextColor(iconInk)
		}
		nameInk := colors.Primary
		switch {
		case line.Inactive:
			nameInk = colors.Tertiary
		case line.Hidden:
			nameInk = colors.Secondary
		}
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
			for _, part := range NameParts(line.Node.Entry.Name, highlight) {
				run := ui.Text(c, part.Text).FontSize(NameFontSize).FixedLineHeight(NameLineHeight).SingleLine()
				if part.Match {
					run.TextColor(colors.Match)
					continue
				}
				run.TextColor(nameInk)
			}
		})
	})
	// Tree keys (sidebar-files README:88): Right opens a closed directory, Left
	// closes an open one, and Up on the first row returns to the search field.
	// One handler, because an element keeps its last one.
	if pressable {
		box.HandleInput(func(input ui.InputEvent) bool {
			if input.Kind != ui.InputKeyDown {
				return false
			}
			switch input.Key {
			case ui.KeyUp:
				if first && input.Mods == 0 && !input.Composing && deps.FocusSearch != nil {
					deps.FocusSearch()
					deps.redraw()
					return true
				}
			case ui.KeyLeft:
				if line.Node.Kind == KindDirectory && line.Expanded && deps.Toggle != nil {
					deps.Toggle(line.Node.Entry, false)
					deps.redraw()
					return true
				}
			case ui.KeyRight:
				if line.Node.Kind == KindDirectory && !line.Expanded && deps.Toggle != nil {
					deps.Toggle(line.Node.Entry, true)
					deps.redraw()
					return true
				}
			}
			return false
		})
	}
	if !pressable || !box.Clicked() {
		return
	}
	if line.Node.Kind == KindDirectory {
		if deps.Toggle != nil {
			deps.Toggle(line.Node.Entry, !line.Expanded)
		}
		deps.redraw()
		return
	}
	if deps.Open != nil {
		deps.Open(line.Node.Entry)
	}
	deps.redraw()
}

// note draws one note line (FileTree.tsx:285-296).
func note(c *ui.Context, deps Deps, colors Colors, line Row) {
	indent := NotePaddingX + float32(line.Depth)*LevelIndent
	ui.Text(c, line.Text).FontSize(NoteFontSize).FixedLineHeight(NoteLineHeight).FillWidth().Shrink(0).
		Padding(NotePaddingY, NotePaddingX, NotePaddingY, indent).TextColor(colors.Tertiary)
}

// rowKey is one row's stable identity, so a rebuild keeps its focus.
func rowKey(line Row) string { return "sidebarfiles/" + line.Node.Entry.Path }

// Title draws the files type's chip title: the folder sheet before the type's
// label (FilesTitle.tsx:17-24).
func Title(c *ui.Context, deps Deps, title string) ui.Element {
	box := ui.Row(c).Gap(RowGap).AlignItems(ui.Center)
	box.Children(func() {
		deps.glyph(c, "folder-close-regular", GlyphSize)
		ui.Text(c, title).FontSize(NameFontSize)
	})
	return box
}

// HeaderInput is what the files page's header draws (FilesBody.tsx:73-118).
type HeaderInput struct {
	// Path is the workspace root's absolute path.
	Path string
	// AutoRefresh is the pane's setting, nil before its tree is listed. The
	// official auto-refresh control is drawn inside a hidden span, so it takes
	// no room and is not drawn here.
	AutoRefresh *bool
	// SearchOpen says whether the search bar is drawn.
	SearchOpen bool
	// Actions draws the directory-actions seat after the search toggle
	// (FilesBody.tsx:115-117); nil draws nothing.
	Actions func(c *ui.Context)
}

// Header draws the files page's header: the root's path, the reload control,
// the search-bar toggle, and the directory-actions seat
// (FilesBody.tsx:73-118).
func Header(c *ui.Context, deps Deps, in HeaderInput) ui.Element {
	colors, text := deps.colors(), deps.text()
	row := ui.Row(c).Height(HeaderHeight).FillWidth().Shrink(0).Gap(HeaderGap).AlignItems(ui.Center).
		Padding(0, HeaderPaddingRight, 0, HeaderPaddingLeft).
		BorderWidth(0, 0, 0.5, 0).BorderColor(deps.themeBorder())
	row.Children(func() {
		path := ui.Text(c, in.Path).FontSize(NameFontSize).FixedLineHeight(NameLineHeight).SingleLine().
			Grow(1).MinWidth(0).Margin(0, PathMarginRight, 0, 0).
			TextColor(colors.Secondary).Tooltip(in.Path)
		if deps.DirectoryMenu != nil {
			deps.DirectoryMenu(c, path, TreeEntry{Path: in.Path, Name: in.Path, Meta: DirectoryKind()})
		}
		if toolButton(c, deps, colors, "refresh-outline-regular", text(KeyReload), false) {
			if deps.Reload != nil {
				deps.Reload()
			}
			deps.redraw()
		}
		if toolButton(c, deps, colors, "search-outline-regular", text(KeySearchPlaceholder), in.SearchOpen) {
			if in.SearchOpen && deps.SetSearchBarOpen != nil {
				deps.SetSearchBarOpen(false)
			} else if deps.FocusSearch != nil {
				deps.FocusSearch()
			}
			deps.redraw()
		}
		if in.Actions != nil {
			in.Actions(c)
		}
	})
	return row
}

// toolButton draws one header icon button and reports whether it was pressed
// (`.tool`: a 28px circle around a 15px glyph).
func toolButton(c *ui.Context, deps Deps, colors Colors, icon, label string, pressed bool) bool {
	button := ui.ButtonBase(c).Size(ToolSize, ToolSize).Center().Radius(ToolRadius).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	switch {
	case pressed:
		button.Background(colors.Hover).TextColor(colors.Primary)
	case button.Hovered():
		button.Background(colors.Hover).TextColor(colors.Primary)
	default:
		button.TextColor(colors.Secondary)
	}
	button.Children(func() { deps.glyph(c, icon, ToolGlyph) })
	return button.Clicked()
}

// NavigatorToggle draws the navigator's show/hide control: a 28px control whose
// label and folder glyph say whether the tree is shown
// (NavigatorToggle.tsx:37-66).
func NavigatorToggle(c *ui.Context, deps Deps, open bool) ui.Element {
	text := deps.text()
	label := text(KeyNavigatorShow)
	icon := "folder-close-regular"
	if open {
		label, icon = text(KeyNavigatorHide), "folder-open-regular"
	}
	colors := deps.colors()
	box := ui.ButtonBase(c).Size(ToolSize, ToolSize).Shrink(0).Center().Radius(ToolRadius).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).TextColor(colors.Secondary)
	if open || box.Hovered() {
		box.Background(colors.Hover).TextColor(colors.Primary)
	}
	box.Children(func() { deps.glyph(c, icon, ToggleGlyph) })
	return box
}

// SearchBar draws the navigator's search bar: the field, the hidden-entry
// control, and the clear control in one bordered box
// (FileNavigator.tsx:349-391).
func SearchBar(c *ui.Context, deps Deps, query *string, showHidden bool) ui.Element {
	return searchBar(c, deps, query, showHidden, false)
}

func searchBar(c *ui.Context, deps Deps, query *string, showHidden, focus bool) ui.Element {
	colors, text := deps.colors(), deps.text()
	bar := ui.Box(c).Height(SearchBarHeight).FillWidth().Shrink(0).Padding(8, 8, 4, 8)
	bar.Children(func() {
		field := ui.Row(c).Height(SearchBarHeight-8-4).FillWidth().Gap(2).AlignItems(ui.Center).Padding(0, 2, 0, 2).
			Radius(RadiusMD).BorderWidth(0.5, 0.5, 0.5, 0.5).BorderColor(deps.themeBorder())
		field.Children(func() {
			if query != nil {
				field := ui.TextInput(c, query).Grow(1).MinWidth(0).FontSize(NameFontSize).
					Placeholder(text(KeySearchPlaceholder)).Label(text(KeySearchPlaceholder))
				if focus {
					field.Focus()
				}
				// Unmodified Down enters the first row; modified arrows stay in
				// the text input (alpha.2 FileNavigator.tsx:100-108).
				field.HandleInput(func(input ui.InputEvent) bool {
					if input.Kind == ui.InputKeyDown && input.Mods == 0 && !input.Composing && input.Key == ui.KeyDown && deps.FocusTree != nil {
						deps.FocusTree()
						deps.redraw()
						return true
					}
					return false
				})
			}
			showHiddenIcon := "eye-off-outline-regular"
			if showHidden {
				showHiddenIcon = "eye-outline-regular"
			}
			// The settings control opens the rules/ignore panel
			// (FileNavigator.tsx:349-361).
			if searchTool(c, deps, colors, "settings-outline-regular", text(KeySearchSettings), false) {
				if deps.OpenSearchSettings != nil {
					deps.OpenSearchSettings()
				}
				deps.redraw()
			}
			if searchTool(c, deps, colors, showHiddenIcon, text(KeySearchShowHidden), showHidden) {
				if deps.ToggleHiddenEntries != nil {
					deps.ToggleHiddenEntries()
				}
				deps.redraw()
			}
			if query != nil && *query != "" {
				if searchTool(c, deps, colors, "close-outline-regular", text(KeySearchClear), false) {
					if deps.ClearSearch != nil {
						deps.ClearSearch()
					}
					deps.redraw()
				}
			}
		})
	})
	return bar
}

// searchTool draws one of the bar's 24px icon controls and reports whether it
// was pressed (`.searchTool`).
func searchTool(c *ui.Context, deps Deps, colors Colors, icon, label string, pressed bool) bool {
	button := ui.ButtonBase(c).Size(SearchToolSize, SearchToolSize).Center().Radius(RadiusMD).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	switch {
	case pressed:
		button.Background(colors.Hover)
	case button.Hovered():
		button.Background(colors.Hover)
	}
	button.Children(func() { deps.glyph(c, icon, SearchToolGlyph) })
	return button.Clicked()
}

// SearchStatus draws the results line between the bar and the results: the
// count, and a mark while a search is under way
// (FileNavigator.tsx:392-396).
func SearchStatus(c *ui.Context, deps Deps, count int, hasResult, pending bool) ui.Element {
	colors, text := deps.colors(), deps.text()
	line := ui.Row(c).FillWidth().Shrink(0).MinHeight(SearchStatusMinHeight).Gap(RowGap).AlignItems(ui.Center).
		Padding(2, 8, 0, SearchStatusPaddingLeft)
	line.Children(func() {
		// FileNavigator.tsx:392-396 always renders the settled count, including zero.
		if hasResult {
			ui.Text(c, text(KeySearchResults, KV{Name: "count", Value: strconv.Itoa(count)})).FontSize(NoteFontSize).
				FixedLineHeight(NoteLineHeight).SingleLine().TextColor(colors.Tertiary)
		}
		// FileNavigator.tsx:392-396 uses the shared StateDot for an in-flight search.
		if pending {
			dark := deps.Theme != nil && deps.Theme.Dark
			primitives.StateDot(c, primitives.PaletteFor(dark), primitives.StateDotProps{State: primitives.StateDotOngoing})
		}
	})
	return line
}

// NavigatorInput is everything one pane's navigator draws
// (FileNavigator.tsx:169-431).
type NavigatorInput struct {
	// Page says the navigator is drawn for the files page: always shown and
	// filling the page, so it takes no width preference and no card margins.
	Page bool
	// Width is the pane's width preference, clamped through NavigatorGeometry.
	Width float32
	// RowWidth is the measured width of the row the navigator shares; nil
	// before it is measured.
	RowWidth *float32
	// Query is the search field's text; nil draws no field.
	Query *string
	// ShowHidden says hidden entries are drawn.
	ShowHidden bool
	// SearchBarOpen says the bar is drawn above the tree.
	SearchBarOpen bool
	// FocusSearch asks the rendered search input to take keyboard focus.
	FocusSearch bool
	// ViewHost identifies the page or inline preview that currently parents the
	// shared list; changing hosts restores its first visible row by entry key.
	ViewHost string
	// Search is the pane's search, drawn instead of the tree once its query is
	// not blank.
	Search *FilesSearchState
	// Tree is the tree's input, nil until the tree is started.
	Tree *TreeInput
	// TreeView keeps the tree's place and measured rows from frame to frame;
	// nil draws it without keeping them.
	TreeView *TreeView
	// SearchTree is the matches' input, when the settled search found some.
	SearchTree *TreeInput
	// SearchTreeView is the same for the matches' tree, which is a list of its
	// own.
	SearchTreeView *TreeView
}

// Navigator draws one pane's navigator: the search bar, the results line, and
// the tree or the search results (FileNavigator.tsx:286-430).
func Navigator(c *ui.Context, deps Deps, in NavigatorInput) ui.Element {
	colors, text := deps.colors(), deps.text()
	pane := ui.Column(c).MinWidth(0).MinHeight(0).Background(deps.themeBackground())
	if in.Page {
		pane.Grow(1).FillWidth()
	} else {
		geometry := NavigatorGeometry(in.RowWidth, in.Width)
		pane.Shrink(0).Width(geometry.Width).Radius(RadiusLG).
			BorderWidth(0, 0, 0, 0.5).BorderColor(deps.themeBorder())
	}
	pane.Children(func() {
		if in.SearchBarOpen {
			searchBar(c, deps, in.Query, in.ShowHidden, in.FocusSearch)
		}
		// The results line is only mounted while a search is drawn, as the
		// official drawing zeroes it while idle (FileNavigator.tsx:392-396,
		// `.searchStatusIdle`).
		if in.Search != nil {
			hasResult := in.Search.Result != nil && in.Search.Result.Kind == SearchFound
			count := 0
			if hasResult {
				count = in.Search.Result.Count
			}
			SearchStatus(c, deps, count, hasResult, in.Search.Pending)
		}
		body(c, deps, colors, text, in)
	})
	return pane
}

// body draws what sits below the status line: the tree, the search results, or
// the note that says why neither is there (FileNavigator.tsx:397-422).
//
// A tree is a virtualized list of its own, so it fills the body and scrolls
// itself; the lines a search adds draw after the matches' tree, in that same
// list.
func body(c *ui.Context, deps Deps, colors Colors, text Text, in NavigatorInput) {
	switch {
	case in.Search == nil && in.Tree == nil:
		noteBody(c, func() { loadingNote(c, colors, text) })
	case in.Search == nil:
		Tree(c, deps, *in.Tree, in.TreeView, in.ViewHost)
	case in.Search.Result == nil:
		noteBody(c, func() { loadingNote(c, colors, text) })
	case in.Search.Result.Kind == SearchFailed:
		noteBody(c, func() { searchFailure(c, deps, colors, text, in.Search.Result) })
	default:
		lines := searchNoteLines(*in.Search.Result, text)
		if in.SearchTree == nil {
			noteBody(c, func() { noteLines(c, colors, lines) })
			return
		}
		// A search result tree has a separate expansion store. FileNavigator.tsx:265-270
		// routes its toggle through SearchToggled instead of the workspace tree.
		searchDeps := deps
		searchDeps.Toggle = nil
		if deps.SearchToggle != nil {
			searchDeps.Toggle = func(entry TreeEntry, _ bool) { deps.SearchToggle(entry) }
		}
		TreeWithNotes(c, searchDeps, *in.SearchTree, lines, in.SearchTreeView, in.ViewHost)
	}
}

// noteBody draws a note in the body's scroll, for what no list virtualizes.
func noteBody(c *ui.Context, draw func()) {
	scroll := ui.Scroll(c).Grow(1).MinHeight(0).FillWidth()
	scroll.Children(func() {
		list := ui.Column(c).FillWidth().Shrink(0).
			Padding(BodyPaddingTop, 0, BodyPaddingBottom, BodyPaddingLeft)
		list.Children(draw)
	})
}

// loadingNote draws the tree's "being read" line where the tree is not known
// yet (FileNavigator.tsx:406-407).
func loadingNote(c *ui.Context, colors Colors, text Text) {
	ui.Text(c, text(KeyLoading)).FontSize(NoteFontSize).FixedLineHeight(NoteLineHeight).
		Padding(NotePaddingY, NotePaddingX, NotePaddingY, NotePaddingX).TextColor(colors.Tertiary)
}

// searchNoteLines returns what the results area says below a search's tree:
// that nothing matched, why something may still be hidden, that only the first
// matches are drawn, and that the result may be incomplete
// (FileNavigator.tsx:114-142).
func searchNoteLines(result FilesSearchResult, t Text) []string {
	t = textOr(t)
	var lines []string
	if result.Count == 0 {
		lines = append(lines, t(KeySearchEmpty))
		if hint := EmptySearchHint(result.HiddenLeftOut, result.Excluded, result.Ignored); hint != "" {
			lines = append(lines, t(hint))
		}
	}
	if result.Truncated {
		lines = append(lines, t(KeySearchTruncated, KV{Name: "count", Value: strconv.Itoa(result.Count)}))
	}
	if result.Incomplete {
		lines = append(lines, t(KeySearchIncomplete))
	}
	return lines
}

// noteLines draws note lines one above the other.
func noteLines(c *ui.Context, colors Colors, lines []string) {
	for _, line := range lines {
		noteLine(c, colors, line)
	}
}

// noteLine draws one note that wraps at the body's edge (`.note`, the search
// notes' copy in FilesBody.module.css).
func noteLine(c *ui.Context, colors Colors, line string) {
	ui.Text(c, line).FontSize(NoteFontSize).FixedLineHeight(NoteLineHeight).FillWidth().Wrap().
		Padding(NotePaddingY, NotePaddingX, NotePaddingY, NotePaddingX).TextColor(colors.Tertiary)
}

// searchFailure draws what the results area says for a search the Host could
// not run, and the control that runs it again
// (FileNavigator.tsx:144-162).
func searchFailure(c *ui.Context, deps Deps, colors Colors, text Text, result *FilesSearchResult) {
	line := text(KeySearchFailed)
	if result.Failure != nil {
		line = text(KeySearchFailed, KV{Name: "message", Value: FailureLine(*result.Failure, text)})
	}
	column := ui.Column(c).FillWidth().Shrink(0).Gap(RowGap).
		Padding(BodyPaddingTop, 0, BodyPaddingBottom, BodyPaddingLeft)
	column.Children(func() {
		ui.Text(c, line).FontSize(NoteFontSize).FixedLineHeight(NoteLineHeight).FillWidth().Wrap().
			Padding(NotePaddingY, NotePaddingX, NotePaddingY, NotePaddingX).TextColor(colors.Tertiary)
		retry := ui.ButtonBase(c).Height(RowHeight).Padding(0, RowPaddingX, 0, RowPaddingX).Radius(RadiusMD).
			Margin(0, 0, 0, NotePaddingX).Label(text(KeySearchRetry)).Tooltip(text(KeySearchRetry)).
			Cursor(ui.CursorPointer)
		if retry.Hovered() {
			retry.Background(colors.Hover)
		}
		retry.Children(func() {
			ui.Text(c, text(KeySearchRetry)).FontSize(NameFontSize).FixedLineHeight(NameLineHeight)
		})
		if retry.Clicked() {
			if deps.RetrySearch != nil {
				deps.RetrySearch()
			}
			deps.redraw()
		}
	})
}

// PageInput is what the files page draws (FilesBody.tsx:40-121).
type PageInput struct {
	// Workspace is the Session's working directory; empty draws the
	// no-workspace line instead of the page.
	Workspace string
	// AutoRefresh is the pane's automatic reread setting; nil before a tree is
	// listed.
	AutoRefresh *bool
	// Actions draws the directory-opening contribution in the header.
	Actions func(c *ui.Context)
	// Navigator is the pane's navigator, filling the page below the header.
	Navigator NavigatorInput
}

// Page draws the files page: the workspace line when there is no directory,
// else the header above the navigator (FilesBody.tsx:40-121).
func Page(c *ui.Context, deps Deps, in PageInput) ui.Element {
	colors, text := deps.colors(), deps.text()
	if in.Workspace == "" {
		status := ui.Column(c).FillWidth().Padding(StatusPaddingY, StatusPaddingX, StatusPaddingY, StatusPaddingX)
		status.Children(func() {
			ui.Text(c, text(KeyNoWorkspace)).FontSize(NameFontSize).LineHeight(1.6).Wrap().TextColor(colors.Secondary)
		})
		return status
	}
	page := ui.Column(c).FillWidth().Grow(1).MinWidth(0)
	page.Children(func() {
		header := HeaderInput{Path: in.Workspace, AutoRefresh: in.AutoRefresh, SearchOpen: in.Navigator.SearchBarOpen, Actions: in.Actions}
		Header(c, deps, header)
		// The content row stretches its child, so the navigator takes the page's
		// remaining height instead of its own content height.
		content := ui.Row(c).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Stretch)
		content.Children(func() {
			navigator := in.Navigator
			navigator.Page = true
			Navigator(c, deps, navigator)
		})
	})
	return page
}
