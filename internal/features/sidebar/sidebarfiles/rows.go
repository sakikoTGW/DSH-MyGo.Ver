package sidebarfiles

// DirectoryState is what the caller knows about one directory's listing
// besides its entries; every field is zero-value off
// (FileTree.tsx:48-63, `TreeDirectoryState`).
type DirectoryState struct {
	// Loading means the listing is not known yet: the directory shows a
	// loading line instead of its entries.
	Loading bool
	// Failure is why the directory could not be listed, already localized; the
	// entries known so far still show.
	Failure string
	// Truncated means entries are missing from the listing.
	Truncated bool
	// Omitted says the caller left entries out, which changes what the
	// directory says while none is drawn: OmittedHidden says its hidden entries
	// are not shown, and OmittedUnmatched, for a selection such as search
	// matches, says nothing instead of that it is empty.
	Omitted Omitted
}

// Omitted is which entries a caller left out of a directory's listing
// (FileTree.tsx:56-62).
type Omitted uint8

const (
	// OmittedNone means nothing was left out.
	OmittedNone Omitted = iota
	// OmittedHidden means the directory's hidden entries are not drawn.
	OmittedHidden
	// OmittedUnmatched means the directory is a selection, such as search
	// matches, so an empty level says nothing.
	OmittedUnmatched
)

// TreeInput is the tree's data: everything `FileTreeInput` carries except the
// callbacks, which a drawing reads from Deps (FileTree.tsx:65-112).
type TreeInput struct {
	// Root is the root's key; the root itself has no row and its entries are
	// always shown.
	Root string
	// Entries are every entry the caller knows, in any order, each path once.
	Entries []TreeEntry
	// Expanded holds the keys of the expanded directories.
	Expanded []string
	// Directories is the listing state by directory key, root included; a
	// directory absent from it is listed and complete.
	Directories map[string]DirectoryState
	// Highlight is the text whose occurrences inside each name are marked,
	// ignoring case; nothing is marked when it is empty.
	Highlight string
	// Current is the key of the file to mark as current, when it is drawn.
	Current string
	// FocusList reveals and focuses the first actionable row for this frame
	// (sidebar-files README:88: Down in the search field enters the first row).
	FocusList bool
	// CanOpen reports whether a file opens; a file it refuses is drawn inactive
	// and titled with the localized no-viewer line. A nil CanOpen opens every
	// file (FileTree.tsx:99-104).
	CanOpen func(TreeEntry) bool
}

// RowKind is whether a row is an entry or a note (FileTree.tsx:285-296).
type RowKind uint8

const (
	// RowEntry is one entry: a directory, a file, or something else.
	RowEntry RowKind = iota
	// RowNote is one line a level says instead of, or beside, its entries.
	RowNote
)

// NoteKind is which line a note draws (FileTree.tsx:285-296).
type NoteKind uint8

const (
	// NoteLoading is a directory's "being read" line, drawn in place of its
	// entries.
	NoteLoading NoteKind = iota
	// NoteFailed is why a directory could not be listed.
	NoteFailed
	// NoteEmpty is an empty directory.
	NoteEmpty
	// NoteHiddenOnly is a directory whose every entry is hidden and not drawn.
	NoteHiddenOnly
	// NoteTruncated is entries missing from a listing that hit its cap.
	NoteTruncated
)

// String returns the official `data-files-row` value
// (FileTree.tsx:285-296: loading, failed, empty, hidden-only, truncated).
func (n NoteKind) String() string {
	switch n {
	case NoteFailed:
		return "failed"
	case NoteEmpty:
		return "empty"
	case NoteHiddenOnly:
		return "hidden-only"
	case NoteTruncated:
		return "truncated"
	}
	return "loading"
}

// Row is one drawn line: an entry at a depth, or a note.
type Row struct {
	// Kind is whether the row is an entry or a note.
	Kind RowKind
	// Node is the entry, for RowEntry (FileTree.tsx:220-271).
	Node TreeNode
	// Depth is the level the row sits at: 0 for a row of the root's level, one
	// more under each expanded directory.
	Depth int
	// Expanded says an entry's directory is open (FileTree.tsx:226,230).
	Expanded bool
	// Current says the row is the caller's current file (FileTree.tsx:242-246).
	Current bool
	// Hidden draws the row in the secondary ink (FileTree.tsx:223, css.hidden).
	Hidden bool
	// Inactive says the row opens nothing: a file the caller refused, or an
	// entry that is neither a file nor a directory (FileTree.tsx:258-266).
	Inactive bool
	// Title is the inactive row's tooltip: the localized no-viewer or other line.
	Title string
	// Note is which line a RowNote draws.
	Note NoteKind
	// Text is a RowNote's localized text: the failure line, or the dictionary's
	// loading, empty, emptyHidden, or truncated copy (FileTree.tsx:285-296).
	Text string
}

// VisibleRows walks the tree from its root and returns the rows a drawing
// shows, in display order and flattened depth-first
// (FileTree.tsx:220-299, `Entry` and `Level`).
//
// A level that is still loading draws one note and nothing else. Otherwise it
// draws its failure note, its empty note when it has no entries and no
// failure and its omission is not `unmatched`, its entries in display order
// with each expanded directory's level below it, and its truncated note last.
func VisibleRows(in TreeInput, t Text) []Row {
	text := textOr(t)
	levels := LevelsOf(in.Entries, in.Root)
	expanded := make(map[string]bool, len(in.Expanded))
	for _, path := range in.Expanded {
		expanded[path] = true
	}
	rows := make([]Row, 0, len(in.Entries)+4)
	var level func(path string, depth int)
	level = func(path string, depth int) {
		state, known := in.Directories[path]
		if known && state.Loading {
			rows = append(rows, Row{Kind: RowNote, Note: NoteLoading, Text: text(KeyLoading), Depth: depth})
			return
		}
		children := levels[path]
		order := OrderOf(children)
		if state.Failure != "" {
			rows = append(rows, Row{Kind: RowNote, Note: NoteFailed, Text: state.Failure, Depth: depth})
		}
		if len(children) == 0 && state.Failure == "" && state.Omitted != OmittedUnmatched {
			if state.Omitted == OmittedHidden {
				rows = append(rows, Row{Kind: RowNote, Note: NoteHiddenOnly, Text: text(KeyEmptyHidden), Depth: depth})
			} else {
				rows = append(rows, Row{Kind: RowNote, Note: NoteEmpty, Text: text(KeyEmpty), Depth: depth})
			}
		}
		for _, index := range order {
			node := children[index]
			open := node.Kind == KindDirectory && expanded[node.Entry.Path]
			row := Row{
				Kind:     RowEntry,
				Node:     node,
				Depth:    depth,
				Expanded: open,
				Hidden:   node.Entry.Meta.Hidden,
			}
			if node.Kind == KindFile {
				row.Current = node.Entry.Path == in.Current
				if in.CanOpen != nil && !in.CanOpen(node.Entry) {
					row.Inactive = true
					row.Title = text(KeyEntryNoViewer)
				}
			}
			if node.Kind == KindOther {
				row.Inactive = true
				row.Title = text(KeyEntryOther)
			}
			rows = append(rows, row)
			if open {
				level(node.Entry.Path, depth+1)
			}
		}
		if state.Truncated {
			rows = append(rows, Row{Kind: RowNote, Note: NoteTruncated, Text: text(KeyTruncated), Depth: depth})
		}
	}
	level(in.Root, 0)
	return rows
}
