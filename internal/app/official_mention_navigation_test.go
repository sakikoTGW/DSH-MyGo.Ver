package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestComposerMentionBreadcrumbsExposeRootAndAncestors(t *testing.T) {
	crumbs := composerMentionBreadcrumbs("src/deep/", true)
	if len(crumbs) != 3 {
		t.Fatalf("crumb count=%d, want root + 2 ancestors: %+v", len(crumbs), crumbs)
	}
	if crumbs[0].label != "工作区" || crumbs[0].query != "" || crumbs[0].current {
		t.Fatalf("root crumb=%+v", crumbs[0])
	}
	if crumbs[1].label != "src" || crumbs[1].query != "src/" || crumbs[1].current {
		t.Fatalf("ancestor crumb=%+v", crumbs[1])
	}
	if crumbs[2].label != "deep" || crumbs[2].query != "src/deep/" || !crumbs[2].current {
		t.Fatalf("current crumb=%+v", crumbs[2])
	}
	menu := composerTriggerMenu{open: true, trigger: '@', query: "src/deep/", drilled: true}
	if !menu.queueMentionCrumb(1) || menu.crumbPick != 2 {
		t.Fatalf("queue ancestor: ok=%v crumbPick=%d", menu.crumbPick == 2, menu.crumbPick)
	}
	if menu.queueMentionCrumb(2) {
		t.Fatal("current crumb must not be selectable")
	}
}

func TestInputComposerMentionPointerReturnsToRootAndAncestor(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, "src", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "util.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@src/")
	view.Frame()
	view.Key(0, ui.KeyTab)
	view.Frame()
	if a.draft != "@src/deep/" || !view.HasText("util.go") {
		t.Fatalf("drill setup draft=%q texts=%v", a.draft, view.Texts())
	}
	if !view.HasText("工作区") || !view.HasText("src") || !view.HasText("deep") {
		t.Fatalf("breadcrumb labels missing: %v", view.Texts())
	}
	if err := view.Click("src"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "@src/" || !view.HasText("deep/") {
		t.Fatalf("ancestor return draft=%q texts=%v", a.draft, view.Texts())
	}
	if err := view.Click("工作区"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "@" || !view.HasText("src/") {
		t.Fatalf("root return draft=%q texts=%v", a.draft, view.Texts())
	}
}

func TestInputComposerMentionPointerChevronDrillsWithoutSettling(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "src")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "main.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	chevron, ok := view.Find("进入目录 src/")
	if !ok {
		t.Fatalf("directory chevron missing: %v", view.Texts())
	}
	view.Press(chevron.X+chevron.W/2, chevron.Y+chevron.H/2)
	view.Frame()
	view.Release(chevron.X+chevron.W/2, chevron.Y+chevron.H/2)
	view.Frame()
	if err := os.MkdirAll(filepath.Join(".research", "evidence", "parity-round33", "mentions"), 0o755); err != nil {
		t.Fatal(err)
	}
	shot, err := os.Create(filepath.Join(".research", "evidence", "parity-round33", "mentions", "chevron-drilled.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
	if a.draft != "@src/" || !view.HasText("main.go") || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("chevron settled instead of drilling: draft=%q refs=%v texts=%v", a.draft, a.composerDraftReferences(), view.Texts())
	}
}
func TestInputComposerMentionChineseSpacedDirectoryAndChild(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "中文 项目")
	child := filepath.Join(folder, "子 文件.txt")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@中文")
	view.Frame()
	if !view.HasText("中文 项目/") {
		t.Fatalf("Chinese spaced folder missing: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab)
	view.Frame()
	wantOpen := "@\"中文 项目/"
	if a.draft != wantOpen || !view.HasText("子 文件.txt") || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("Chinese spaced drill draft=%q refs=%v texts=%v", a.draft, a.composerDraftReferences(), view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: child, Title: "子 文件.txt"})
	want := "@\"" + child + "\" "
	if a.draft != want {
		t.Fatalf("Chinese spaced child draft=%q want=%q", a.draft, want)
	}
}

func TestInputComposerMentionBreadcrumbsStayPinnedAboveScrollingCandidates(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "src")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 24; i++ {
		name := filepath.Join(folder, fmt.Sprintf("file-%02d.txt", i))
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(folder, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	view.Type("@src")
	view.Frame()
	view.Key(0, ui.KeyTab)
	view.Frame()
	root, ok := view.Find("Workspace")
	if !ok {
		t.Fatalf("workspace breadcrumb missing: %v", view.Texts())
	}
	ancestor, ok := view.Find("src")
	if !ok || root.Y+root.H/2 != ancestor.Y+ancestor.H/2 {
		t.Fatalf("breadcrumbs are not one pinned horizontal row: root=%+v src=%+v texts=%v", root, ancestor, view.Texts())
	}
	if !view.HasText("Browse folder") {
		t.Fatalf("directory drill hint is not localized in English: %v", view.Texts())
	}
	before := root
	firstCandidate, ok := view.Find("file-00.txt")
	if !ok {
		t.Fatalf("candidate missing before scroll: %v", view.Texts())
	}
	view.Scroll(firstCandidate.X+firstCandidate.W/2, firstCandidate.Y+firstCandidate.H/2, 0, 420)
	view.Frame()
	rootAfter, ok := view.Find("Workspace")
	if !ok || rootAfter.Y != before.Y {
		t.Fatalf("breadcrumb moved while candidate list scrolled: before=%+v after=%+v texts=%v", before, rootAfter, view.Texts())
	}
	_ = saveMentionScreenshot(t, view, "breadcrumbs-pinned-en.png")
}

func TestInputComposerMentionBreadcrumbsCloseWhenDrilledDirectoryIsEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Type("@empty")
	view.Frame()
	if !view.HasText("empty/") {
		t.Fatalf("empty directory candidate missing before drill: %v", view.Texts())
	}
	view.Key(0, ui.KeyTab)
	view.Frame()
	view.Frame()
	if a.draft != "@empty/" || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("empty drill changed or settled its literal draft: draft=%q refs=%+v", a.draft, a.composerDraftReferences())
	}
	if view.HasText("工作区") || view.HasText("empty/") {
		t.Fatalf("all-ready-empty menu or breadcrumbs remained visible: %v", view.Texts())
	}
	_ = saveMentionScreenshot(t, view, "empty-directory-menu-closed-zh.png")
}

func TestInputComposerQuotedMentionSuppressesSessionCandidates(t *testing.T) {
	dir := t.TempDir()
	a := &desktop{sessions: []dsh.Session{{ID: "other-session", Title: "Other session"}}}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	view.Type("@\"")
	view.Frame()
	if view.HasText("Other session") {
		t.Fatalf("quoted file hit included a Session candidate: %v", view.Texts())
	}
}

func TestInputComposerQuotedMentionRetainsExplicitQuoteWhenDrilling(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, "src", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "util.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Type("@\"src/")
	view.Frame()
	view.Key(0, ui.KeyTab)
	view.Frame()
	if want := "@\"src/deep/"; a.draft != want || !view.HasText("util.go") {
		t.Fatalf("quoted drill draft=%q want=%q texts=%v", a.draft, want, view.Texts())
	}
}

func TestInputComposerMentionBreadcrumbsDoNotRepeatCandidateLocation(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.project.Path, a.focusInput = dir, true
	view := newComposerTester(a, 900, 700)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Type("@src")
	view.Frame()
	view.Key(0, ui.KeyTab)
	view.Frame()
	if !view.HasText("main.go") {
		t.Fatalf("drilled candidate missing: %v", view.Texts())
	}
	count := 0
	for _, text := range view.Texts() {
		if text == "src" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("candidate location repeats breadcrumb (src count=%d): %v", count, view.Texts())
	}
}

func TestComposerMentionDrillLabelUsesLocaleCatalog(t *testing.T) {
	for _, test := range []struct{ locale, want string }{{"zh-CN", "进入目录"}, {"en-US", "Browse folder"}} {
		got := officialTextForLanguage(test.locale, "", "进入目录")
		if got != test.want {
			t.Errorf("locale %q drill label=%q want %q", test.locale, got, test.want)
		}
	}
}

func saveMentionScreenshot(t *testing.T, view *ui.Tester, name string) string {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_MENTION_EVIDENCE")
	if dir == "" {
		dir = filepath.Join(".research", "evidence", "parity-round34")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	shot, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
