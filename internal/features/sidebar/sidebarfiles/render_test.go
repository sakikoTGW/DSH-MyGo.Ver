package sidebarfiles

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// fakeGlyph draws a blank box of the icon's size, so a drawing keeps its
// metrics without the official artwork.
func fakeGlyph(c *ui.Context, name string, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0)
}

// treeDeps is a Deps whose presses are recorded.
type treeDeps struct {
	Deps
	toggled []TreeEntry
	expand  []bool
	opened  []string
	reloads int
	retries int
}

func newTreeDeps() *treeDeps {
	deps := &treeDeps{}
	deps.Theme = ui.LightTheme()
	deps.Glyph = fakeGlyph
	deps.Toggle = func(entry TreeEntry, expand bool) {
		deps.toggled = append(deps.toggled, entry)
		deps.expand = append(deps.expand, expand)
	}
	deps.Open = func(entry TreeEntry) { deps.opened = append(deps.opened, entry.Path) }
	deps.Reload = func() { deps.reloads++ }
	deps.RetrySearch = func() { deps.retries++ }
	return deps
}

func renderTree(t *testing.T, deps *treeDeps, input TreeInput, width, height int) *ui.Tester {
	t.Helper()
	return ui.NewTester(func(c *ui.Context) { Tree(c, deps.Deps, input, &TreeView{}) }, width, height)
}

func TestTreeDrawsRowsWithTheOfficialMetrics(t *testing.T) {
	deps := newTreeDeps()
	input := TreeInput{
		Root: "/w",
		Entries: []TreeEntry{
			{Path: "/w/src/main.go", Name: "main.go"},
			{Path: "/w/README.md", Name: "README.md"},
		},
		Expanded: []string{"/w", "/w/src"},
	}
	view := renderTree(t, deps, input, 320, 240)
	for _, name := range []string{"src", "main.go", "README.md"} {
		if !view.HasText(name) {
			t.Fatalf("%q is not drawn: %v", name, view.Texts())
		}
	}
	src, ok := view.Find("src")
	if !ok {
		t.Fatal("src row has no box")
	}
	main, ok := view.Find("main.go")
	if !ok {
		t.Fatal("main.go row has no box")
	}
	readme, ok := view.Find("README.md")
	if !ok {
		t.Fatal("README.md row has no box")
	}
	// A child row starts one LevelIndent further right.
	if got := main.X - src.X; got != LevelIndent {
		t.Fatalf("child indent = %v, want %v", got, LevelIndent)
	}
	// Rows abut: one row later is one RowHeight down.
	if got := main.Y - src.Y; got != RowHeight {
		t.Fatalf("row pitch = %v, want %v", got, RowHeight)
	}
	if got := readme.Y - src.Y; got != 2*RowHeight {
		t.Fatalf("second row pitch = %v, want %v", got, 2*RowHeight)
	}
	// The root level sits flush.
	if readme.X != src.X {
		t.Fatalf("sibling indent = %v vs %v, want flush", readme.X, src.X)
	}
}

func TestTreeHidesCollapsedChildren(t *testing.T) {
	deps := newTreeDeps()
	input := TreeInput{
		Root:     "/w",
		Entries:  []TreeEntry{{Path: "/w/src/main.go", Name: "main.go"}},
		Expanded: []string{"/w"},
	}
	view := renderTree(t, deps, input, 320, 240)
	if view.HasText("main.go") {
		t.Fatalf("a collapsed directory drew its children: %v", view.Texts())
	}
	if !view.HasText("src") {
		t.Fatalf("the directory row is missing: %v", view.Texts())
	}
}

func TestTreeDrawsNotes(t *testing.T) {
	deps := newTreeDeps()
	cases := []struct {
		name  string
		state DirectoryState
		text  string
	}{
		{"loading", DirectoryState{Loading: true}, "正在读取…"},
		{"empty", DirectoryState{}, "空目录"},
		{"hidden", DirectoryState{Omitted: OmittedHidden}, "隐藏项未显示"},
		{"failed", DirectoryState{Failure: "读取失败：boom"}, "读取失败：boom"},
		{"truncated", DirectoryState{Truncated: true}, "条目太多，只显示了一部分。"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input := TreeInput{
				Root:        "/w",
				Expanded:    []string{"/w"},
				Directories: map[string]DirectoryState{"/w": test.state},
			}
			view := renderTree(t, deps, input, 320, 240)
			if !view.HasText(test.text) {
				t.Fatalf("%q is not drawn: %v", test.text, view.Texts())
			}
		})
	}
}

func TestTreePressesToggleAndOpens(t *testing.T) {
	deps := newTreeDeps()
	input := TreeInput{
		Root: "/w",
		Entries: []TreeEntry{
			{Path: "/w/src/main.go", Name: "main.go"},
			{Path: "/w/README.md", Name: "README.md"},
		},
		Expanded: []string{"/w"},
	}
	view := renderTree(t, deps, input, 320, 240)
	if err := view.Click("src"); err != nil {
		t.Fatalf("clicking the directory row: %v", err)
	}
	if len(deps.toggled) != 1 || deps.toggled[0].Path != "/w/src" || !deps.expand[0] {
		t.Fatalf("toggled = %+v expand = %+v, want an expand of /w/src", deps.toggled, deps.expand)
	}
	if err := view.Click("README.md"); err != nil {
		t.Fatalf("clicking the file row: %v", err)
	}
	if len(deps.opened) != 1 || deps.opened[0] != "/w/README.md" {
		t.Fatalf("opened = %+v, want /w/README.md", deps.opened)
	}
}

func TestTreeMarksTheMatchInAName(t *testing.T) {
	deps := newTreeDeps()
	input := TreeInput{
		Root:      "/w",
		Entries:   []TreeEntry{{Path: "/w/main.go", Name: "main.go"}},
		Expanded:  []string{"/w"},
		Highlight: "MAIN",
	}
	view := renderTree(t, deps, input, 320, 240)
	// The matched run is drawn as its own text, so it is findable on its own.
	if _, ok := view.Find("main"); !ok {
		t.Fatalf("the matched run is not drawn: %v", view.Texts())
	}
	if _, ok := view.Find(".go"); !ok {
		t.Fatalf("the text after the match is not drawn: %v", view.Texts())
	}
}

func TestPageWithoutAWorkspace(t *testing.T) {
	deps := newTreeDeps()
	view := ui.NewTester(func(c *ui.Context) {
		Page(c, deps.Deps, PageInput{Navigator: NavigatorInput{Page: true}})
	}, 360, 240)
	if !view.HasText("这个会话没有工作区目录。") {
		t.Fatalf("the no-workspace line is missing: %v", view.Texts())
	}
}

func TestPageDrawsHeaderAndNavigator(t *testing.T) {
	deps := newTreeDeps()
	input := TreeInput{Root: "/w", Entries: []TreeEntry{{Path: "/w/src/main.go", Name: "main.go"}}}
	view := ui.NewTester(func(c *ui.Context) {
		Page(c, deps.Deps, PageInput{
			Workspace: "/w",
			Navigator: NavigatorInput{
				Page:          true,
				SearchBarOpen: true,
				Tree:          &input,
				Query:         new(string),
			},
		})
	}, 420, 320)
	if !view.HasText("/w") {
		t.Fatalf("the workspace path is missing: %v", view.Texts())
	}
	if !view.HasText("src") {
		t.Fatalf("the tree is missing below the header: %v", view.Texts())
	}
	if !view.HasText("搜索文件") {
		t.Fatalf("the search control's label is missing: %v", view.Texts())
	}
	// The header's path sits on the header's own 38px row.
	path, ok := view.Find("/w")
	if !ok {
		t.Fatal("the path row has no box")
	}
	if path.Y < 0 || path.Y+path.H > HeaderHeight+RowHeight {
		t.Fatalf("path box = %+v, want it inside the header row", path)
	}
	if err := view.Click("重新读取"); err != nil {
		t.Fatalf("clicking reload: %v", err)
	}
	if deps.reloads != 1 {
		t.Fatalf("reloads = %d, want one", deps.reloads)
	}
}

func TestNavigatorDrawsSearchResultsAndRetries(t *testing.T) {
	deps := newTreeDeps()
	failed := SearchFailureOf("needle", RemoteFailure{Code: "gateway/internal", Message: "boom"})
	view := ui.NewTester(func(c *ui.Context) {
		Navigator(c, deps.Deps, NavigatorInput{
			Page:   true,
			Search: &FilesSearchState{Result: &failed},
		})
	}, 420, 320)
	if !view.HasText("搜索失败：读取失败：boom") {
		t.Fatalf("the failure line is missing: %v", view.Texts())
	}
	if err := view.Click("重试"); err != nil {
		t.Fatalf("clicking retry: %v", err)
	}
	if deps.retries != 1 {
		t.Fatalf("retries = %d, want one", deps.retries)
	}
}

func TestNavigatorDrawsTheMatchTreeAndNotes(t *testing.T) {
	deps := newTreeDeps()
	result := SearchResultOf("main", "/w", WorkspaceSearchAnswer{
		Matches:   []SearchMatch{{Path: "src/main.go", Kind: KindFile}},
		Truncated: true,
	}, DefaultSearchPreferences())
	searchTree := SearchTreeInput(*result.Tree, result.Query, "/w/src/main.go", false)
	view := ui.NewTester(func(c *ui.Context) {
		Navigator(c, deps.Deps, NavigatorInput{
			Page:       true,
			Search:     &FilesSearchState{Result: &result},
			SearchTree: &searchTree,
		})
	}, 420, 320)
	// The query splits the matched name into drawn runs, so the match and the
	// text after it are separate texts.
	for _, text := range []string{"src", "main", ".go", "1 个结果", "只显示前 1 个结果，请缩小搜索范围。"} {
		if !view.HasText(text) {
			t.Fatalf("%q is missing from the results: %v", text, view.Texts())
		}
	}
}

func TestNavigatorEmptySearchExplainsItsFilters(t *testing.T) {
	deps := newTreeDeps()
	// Hidden entries shown and ignore files not respected leaves the exclusion
	// rules as the only filter that can hide a match.
	preferences := DefaultSearchPreferences()
	preferences.ShowHidden = true
	preferences.RespectGitignore = false
	empty := SearchResultOf("zzz", "/w", WorkspaceSearchAnswer{}, preferences)
	view := ui.NewTester(func(c *ui.Context) {
		Navigator(c, deps.Deps, NavigatorInput{
			Page:   true,
			Search: &FilesSearchState{Result: &empty},
		})
	}, 420, 320)
	if !view.HasText("没有匹配项") {
		t.Fatalf("the empty line is missing: %v", view.Texts())
	}
	if !view.HasText("排除的文件和目录不会显示。") {
		t.Fatalf("the filter hint is missing: %v", view.Texts())
	}
}

func TestNavigatorShowsTheTreeBeforeASearchSettles(t *testing.T) {
	deps := newTreeDeps()
	input := TreeInput{Root: "/w", Entries: []TreeEntry{{Path: "/w/README.md", Name: "README.md"}}}
	view := ui.NewTester(func(c *ui.Context) {
		Navigator(c, deps.Deps, NavigatorInput{
			Page:   true,
			Tree:   &input,
			Search: &FilesSearchState{Pending: true},
		})
	}, 420, 320)
	if view.HasText("README.md") {
		t.Fatalf("a search under way drew the tree: %v", view.Texts())
	}
	if !view.HasText("正在读取…") {
		t.Fatalf("a search under way draws the loading line: %v", view.Texts())
	}
}

// TestFileTreeMetricsMatchTheSheet pins the numbers the rows are built from
// (FileTree.module.css:8-10 nested indent 18px; `.action` padding 5px 10px and
// gap 6px; `.note` padding 3px 10px at 12px; `--dsw-radius-md`; FilesBody.module.css:
// `.header` 38px, `.tool` 28px with a 15px glyph, `--files-search-bar-height: 42px`, `.body` 8px 0 8px 8px).
func TestFileTreeMetricsMatchTheSheet(t *testing.T) {
	cases := []struct {
		name string
		got  float32
		want float32
	}{
		{"row height", RowHeight, 30},
		{"row inset", RowPaddingX, 10},
		{"glyph gap", RowGap, 6},
		{"level indent", LevelIndent, 18},
		{"glyph size", GlyphSize, 16},
		{"name font size", NameFontSize, 13},
		{"name line height", NameLineHeight, 20},
		{"note font size", NoteFontSize, 12},
		{"note padding x", NotePaddingX, 10},
		{"note padding y", NotePaddingY, 3},
		{"row radius", RadiusMD, 8},
		{"header height", HeaderHeight, 38},
		{"header padding left", HeaderPaddingLeft, 16},
		{"header gap", HeaderGap, 4},
		{"path margin right", PathMarginRight, 12},
		{"tool size", ToolSize, 28},
		{"tool glyph", ToolGlyph, 15},
		{"toggle glyph", ToggleGlyph, 16},
		{"search bar height", SearchBarHeight, 42},
		{"search tool size", SearchToolSize, 24},
		{"body padding left", BodyPaddingLeft, 8},
	}
	for _, test := range cases {
		if test.got != test.want {
			t.Errorf("%s = %v, want %v", test.name, test.got, test.want)
		}
	}
}

func TestTitleAndToggle(t *testing.T) {
	deps := newTreeDeps()
	view := ui.NewTester(func(c *ui.Context) {
		Title(c, deps.Deps, "文件")
		NavigatorToggle(c, deps.Deps, true)
	}, 240, 80)
	if !view.HasText("文件") || !view.HasText("隐藏文件树") {
		t.Fatalf("title and toggle copy are missing: %v", view.Texts())
	}
	closed := ui.NewTester(func(c *ui.Context) {
		NavigatorToggle(c, deps.Deps, false)
	}, 240, 80)
	if !closed.HasText("显示文件树") {
		t.Fatalf("a closed navigator must offer to show it: %v", closed.Texts())
	}
}

// TestLevelIndentMatchesOfficialFileTree guards the 18px nested level from
// FileTree.module.css:8-10.
func TestLevelIndentMatchesOfficialFileTree(t *testing.T) {
	if LevelIndent != 18 {
		t.Fatalf("nested indent = %vpx, want official 18px", LevelIndent)
	}
}

// TestFileTreeUsesOpenAndClosedFolderGlyphs verifies FileTree.tsx:230-233's
// expansion-specific folder glyphs and ensures directories bypass file artwork.
func TestFileTreeUsesOpenAndClosedFolderGlyphs(t *testing.T) {
	deps := newTreeDeps()
	var glyphs []string
	var fileIcons []string
	deps.Glyph = func(c *ui.Context, name string, size float32) ui.Element {
		glyphs = append(glyphs, name)
		return fakeGlyph(c, name, size)
	}
	deps.FileIcon = func(path string, size float32) ui.Element {
		fileIcons = append(fileIcons, path)
		return ui.Element{}
	}
	input := TreeInput{
		Root: "/w",
		Entries: []TreeEntry{
			{Path: "/w/closed", Name: "closed", Meta: DirectoryKind()},
			{Path: "/w/open", Name: "open", Meta: DirectoryKind()},
			{Path: "/w/README.md", Name: "README.md"},
		},
		Expanded: []string{"/w", "/w/open"},
	}
	_ = renderTree(t, deps, input, 320, 240)
	want := map[string]bool{"folder-close-regular": false, "folder-open-regular": false}
	for _, glyph := range glyphs {
		if _, known := want[glyph]; known {
			want[glyph] = true
		}
	}
	for glyph, seen := range want {
		if !seen {
			t.Errorf("folder glyph %q was not drawn; glyphs=%v", glyph, glyphs)
		}
	}
	if len(fileIcons) != 1 || fileIcons[0] != "/w/README.md" {
		t.Fatalf("file-type icons = %v, want only the file path", fileIcons)
	}
}

// TestSearchTreeUsesItsOwnToggleCallback proves FileNavigator.tsx:265-270
// routes result expansion separately from the ordinary FileTree callback.
func TestSearchTreeUsesItsOwnToggleCallback(t *testing.T) {
	deps := newTreeDeps()
	result := SearchResultOf("main", "/w", WorkspaceSearchAnswer{
		Matches: []SearchMatch{{Path: "src/main.go", Kind: KindFile}},
	}, DefaultSearchPreferences())
	state := NewFilesState()
	state.Start("pane", "/w")
	state.Toggled("pane", "/w/src")
	state.Pane("pane").Search = &FilesSearchState{Result: &result}
	deps.SearchToggle = func(entry TreeEntry) { state.SearchToggled("pane", entry.Path) }
	searchTree := SearchTreeInput(*result.Tree, result.Query, "", false)
	view := ui.NewTester(func(c *ui.Context) {
		Navigator(c, deps.Deps, NavigatorInput{
			Page:       true,
			Search:     state.Pane("pane").Search,
			SearchTree: &searchTree,
		})
	}, 420, 320)
	if err := view.Click("src"); err != nil {
		t.Fatalf("clicking the search result directory: %v", err)
	}
	if containsPath(result.Tree.Expanded, "/w/src") {
		t.Fatalf("search directory remained expanded after its click: %v", result.Tree.Expanded)
	}
	tree, _ := state.Tree("pane")
	if !containsPath(tree.Expanded, "/w/src") {
		t.Fatalf("search toggle changed ordinary tree expansion: %v", tree.Expanded)
	}
	if len(deps.toggled) != 0 {
		t.Fatalf("search result called ordinary toggle: %v", deps.toggled)
	}

	normal := TreeInput{
		Root:     "/w",
		Entries:  []TreeEntry{{Path: "/w/src", Name: "src", Meta: DirectoryKind()}},
		Expanded: []string{"/w"},
	}
	before := append([]string(nil), result.Tree.Expanded...)
	normalView := renderTree(t, deps, normal, 320, 240)
	if err := normalView.Click("src"); err != nil {
		t.Fatalf("clicking the ordinary tree directory: %v", err)
	}
	if len(deps.toggled) != 1 || deps.toggled[0].Path != "/w/src" {
		t.Fatalf("ordinary toggles = %v, want /w/src", deps.toggled)
	}
	if !slices.Equal(before, result.Tree.Expanded) {
		t.Fatalf("ordinary toggle changed search expansion: %v -> %v", before, result.Tree.Expanded)
	}
}

// TestNavigatorShowsZeroSearchCount and TestSearchStatusPendingUsesStateDot
// cover FileNavigator.tsx:392-396's count and pending status presentation.
func TestNavigatorShowsZeroSearchCount(t *testing.T) {
	deps := newTreeDeps()
	result := SearchResultOf("missing", "/w", WorkspaceSearchAnswer{}, DefaultSearchPreferences())
	view := ui.NewTester(func(c *ui.Context) {
		Navigator(c, deps.Deps, NavigatorInput{Page: true, Search: &FilesSearchState{Result: &result}})
	}, 420, 320)
	if !view.HasText("0 个结果") {
		t.Fatalf("zero-result count is missing: %v", view.Texts())
	}
}

func TestSearchStatusPendingUsesStateDot(t *testing.T) {
	deps := newTreeDeps()
	view := ui.NewTester(func(c *ui.Context) {
		SearchStatus(c, deps.Deps, 0, false, true)
	}, 120, 24)
	if view.HasText("…") {
		t.Fatalf("pending status is text instead of a state dot: %v", view.Texts())
	}
	img := view.Image()
	background := img.RGBAAt(0, 0)
	painted := false
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y && !painted; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if img.RGBAAt(x, y) != background {
				painted = true
				break
			}
		}
	}
	if !painted {
		t.Fatal("pending state dot did not paint any pixels")
	}
}
