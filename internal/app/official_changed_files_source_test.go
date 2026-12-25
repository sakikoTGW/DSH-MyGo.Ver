package app

import (
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func changedFilesFixture(t *testing.T, entry *changesSummaryEntry, summary *dsh.ChangesSummary) *desktop {
	t.Helper()
	previous := workspaceChanges
	t.Cleanup(func() { workspaceChanges = previous })
	session := "changed-files-test"
	a := &desktop{
		client: &dsh.Client{}, sessionID: session,
		settings: settingsState{drafts: map[string]map[string]any{"ui-theme": {}}},
		expanded: map[string]bool{},
	}
	if entry == nil {
		entry = &changesSummaryEntry{loaded: true, summary: summary}
	}
	workspaceChanges = changesIndex{
		session: session, byTurn: map[int]int64{1: 41}, loaded: true,
		summaries: map[int64]*changesSummaryEntry{41: entry}, diffs: map[string]*changesDiffEntry{},
	}
	return a
}

func addChangedFilesToolFixture(a *desktop, path string) {
	a.transcript.rows = append(a.transcript.rows, transcriptMessage{
		ID: "tool-row", Role: "tool", Tool: &toolRecord{
			CallID: "call-1", Added: 1, Removed: 0,
			Diffs: []fileDiff{{Path: path, NewText: "new"}},
		},
	})
	a.sessionMeta.toolTurns = map[string]int{"call-1": 1}
}

func renderChangedFilesCard(t *testing.T, a *desktop) {
	t.Helper()
	img := ui.Render(func(c *ui.Context) { a.changedFilesCard(c, 1) }, 560, 280, 1)
	if img == nil {
		t.Fatal("changedFilesCard rendered no image")
	}
}

func TestChangedFilesLoadingHidesCard(t *testing.T) {
	a := changedFilesFixture(t, &changesSummaryEntry{loading: true}, nil)
	addChangedFilesToolFixture(a, "tool-fallback.txt")
	if view := a.reviewChangedFilesView(1); view.status != changedFilesLoading || view.files != nil {
		t.Fatalf("pending Host summary view = %+v; want loading with no fallback files", view)
	}
	renderChangedFilesCard(t, a)
}

func TestChangedFilesMissingDoesNotFallbackToToolDiff(t *testing.T) {
	a := changedFilesFixture(t, nil, nil)
	addChangedFilesToolFixture(a, "tool-fallback.txt")
	if view := a.reviewChangedFilesView(1); view.status != changedFilesMissing || view.files != nil {
		t.Fatalf("missing Host summary view = %+v; want missing with no fallback files", view)
	}
	view := ui.NewTester(func(c *ui.Context) { a.changedFilesCard(c, 1) }, 560, 280)
	view.SetLocale("zh-CN")
	if !view.HasText("改动不可用") || view.HasText("tool-fallback.txt") {
		t.Fatalf("missing card did not stay unavailable: %q", view.Texts())
	}
	renderChangedFilesCard(t, a)
}

func TestChangedFilesErrorOffersRetry(t *testing.T) {
	a := changedFilesFixture(t, &changesSummaryEntry{loaded: true, err: "temporary failure"}, nil)
	view := ui.NewTester(func(c *ui.Context) { a.changedFilesCard(c, 1) }, 560, 280)
	view.SetLocale("zh-CN")
	if !view.HasText("读取失败") || !view.HasText("重试") {
		t.Fatalf("summary error has no retry UI: %q", view.Texts())
	}
	renderChangedFilesCard(t, a)
}

func TestChangedFilesUsesSummaryTotalsAndFileFlags(t *testing.T) {
	a := changedFilesFixture(t, nil, &dsh.ChangesSummary{
		Total: 9, Added: 21, Deleted: 7,
		Files: []dsh.ChangesFile{
			{Path: "binary.dat", Display: "binary.dat", Binary: true},
			{Path: "large.bin", Display: "large.bin", Oversized: true},
		},
	})
	view := a.reviewChangedFilesView(1)
	if view.total != 9 || view.added != 21 || view.deleted != 7 || len(view.files) != 2 {
		t.Fatalf("Host summary totals = %+v; want total 9, +21/-7, two listed rows", view)
	}
	tester := ui.NewTester(func(c *ui.Context) { a.changedFilesCard(c, 1) }, 560, 280)
	tester.SetLocale("zh-CN")
	for _, label := range []string{"已编辑 9 个文件", "+21", "−7", "二进制", "过大"} {
		if !tester.HasText(label) {
			t.Errorf("card missing %q; texts: %q", label, tester.Texts())
		}
	}
	renderChangedFilesCard(t, a)
}

func TestChangedFilesReviewIndexUsesHostOriginalIndex(t *testing.T) {
	a := changedFilesFixture(t, nil, &dsh.ChangesSummary{
		Total: 2,
		Files: []dsh.ChangesFile{
			{Path: "host-a.txt", Display: "host-a.txt"},
			{Path: "host-b.txt", Display: "host-b.txt"},
		},
	})
	addChangedFilesToolFixture(a, "unrelated-tool-file.txt")
	if got := a.reviewIndexFor(1, 1); got != 1 {
		t.Fatalf("Review index = %d; want summary original array index 1", got)
	}
}
