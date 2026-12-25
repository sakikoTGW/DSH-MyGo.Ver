package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Turn deliverables reproduce ui-deliverables' review tab and delivery cards:
//
//   - ReviewTab.tsx:69-165 + ReviewTab.module.css:1-27 + FileDiff.module.css:1-3:
//     one Turn's changed files behind a 38px header: a 28px file selector
//     (0 6px 0 8px padding, 4px gap, 8px radius, 12px/20px), the +N/−N counts in
//     the code family, and three 28x28 tools on the right (split, wrap, open the
//     whole file). The body is the selected file's comparison.
//   - Deliverables.tsx:69-131 + Deliverables.module.css:1-33: explicitly
//     declared files as 60px cards in a two-column grid (one column for a single
//     file), folded after four, opening the file preview. A Turn that declares
//     none renders nothing (Deliverables.tsx:46-50).
//
// This build's Host does not mount the `workspace-changes` or
// `deliverable-file-references` rows, so there is no `workspace/changes`
// summary and no `deliverables/presented` producer by default. The cards keep
// the official data requirement: the review tab reads the recorded tool diffs
// (the same projection official turn-deliverables.ts derives from mutations)
// and deliveries render only from real `deliverables/presented` events, which
// the transcript records when a Host serves them.
const (
	// FileDiff.module.css:3 header geometry.
	reviewHeaderHeight = float32(38)
	reviewHeaderPadL   = float32(8)
	reviewHeaderPadR   = float32(6)
	reviewHeaderGap    = float32(6)

	// ReviewTab.module.css:5-6 selector button.
	reviewSelectorHeight = float32(28)
	reviewSelectorPadL   = float32(8)
	reviewSelectorPadR   = float32(6)
	reviewSelectorGap    = float32(4)
	reviewSelectorFont   = float32(12)
	reviewSelectorLine   = float32(20)

	// ReviewTab.module.css:14-27 counts and tools.
	reviewCountFont = float32(12)
	reviewCountLine = float32(20)
	reviewToolSize  = float32(28)
	reviewToolGlyph = float32(15)
	// reviewMenuRowMin is the menu row height (Menu.module.css:205-220).
	reviewMenuRowMin = float32(34)

	// Deliverables.module.css:2-19 cards.
	deliveryGap         = float32(10)
	deliveryCardHeight  = float32(60)
	deliveryCardPadX    = float32(10)
	deliveryCardPadY    = float32(8)
	deliveryCardGap     = float32(10)
	deliveryCardRadius  = float32(16)
	deliveryTile        = float32(40)
	deliveryTitleFont   = float32(13)
	deliveryTitleLine   = float32(20)
	deliveryCaptionFont = float32(10)
	deliveryCaptionLine = float32(16)
	deliveryFoldCount   = 4
)

// reviewState is one Session's review tab selection: which Turn, which file
// index, and the two presentation toggles (review-store.ts:1-40; the split/wrap
// defaults are unified + no wrap).
type reviewState struct {
	Turn     int
	Index    int
	Split    bool
	Wrap     bool
	Menu     bool
	TurnMenu bool
	// Folded records the delivery card fold toggle.
	Folded bool
}

// presentedDelivery is one validated `deliverables/presented` declaration
// (packages/client/ui-deliverables/src/presented.ts:72-77: turn, callId,
// files[{path, description}]).
type presentedDelivery struct {
	Turn        int
	CallID      string
	Path        string
	Description string
}

// changesIndex is this Session's Host-backed turn-changes projection: the
// `workspace/changes` announcements found in the log plus lazily read summaries
// and per-file comparisons. The official client reaches these through the
// Host's `/api/changes.summary` and `/api/changes.diff` routes; the bridge runs
// in the same process and reads the same `ctx.workspaceChanges` methods, so the
// changed-files card and review tab show the Host's file list and diffs, not a
// client-side re-derivation, whenever the projection is mounted.
//
// The projection lives on the Host only while the Session does: a missing
// summary is the official "contents are no longer available" answer, never a
// reason to fall back to a guess.
type changesIndex struct {
	session string
	// byTurn maps a summarized Turn to the sequence of its announcement.
	byTurn  map[int]int64
	loaded  bool
	loading bool
	// turnEnds is the number of closed turns the index was last read at: a
	// later turn/end means the recorder may have appended a new announcement.
	turnEnds int
	err      string

	summaries map[int64]*changesSummaryEntry
	diffs     map[string]*changesDiffEntry
}

// changesSummaryEntry is one announcement's summary read state; a loaded nil
// summary means the Host no longer serves those coordinates.
type changesSummaryEntry struct {
	loading bool
	loaded  bool
	summary *dsh.ChangesSummary
	err     string
}

// changesDiffEntry is one listed file's comparison read state and the cached
// viewer built from it (its scroll position survives re-frames).
type changesDiffEntry struct {
	loading bool
	loaded  bool
	diff    *dsh.ChangesDiff
	err     string
	view    *editor.DiffState
}

var workspaceChanges changesIndex

// ensureChangesIndex returns the Session's index, re-reading the announcements
// when a Turn closed since the last read. A nil desktop or runtime keeps the
// recorded tool-diff fallback.
func (a *desktop) ensureChangesIndex() *changesIndex {
	if a == nil || a.client == nil || a.sessionID == "" {
		return nil
	}
	index := &workspaceChanges
	if index.session != a.sessionID {
		*index = changesIndex{session: a.sessionID}
	}
	if index.byTurn == nil {
		index.byTurn = map[int]int64{}
		index.summaries = map[int64]*changesSummaryEntry{}
		index.diffs = map[string]*changesDiffEntry{}
	}
	if !index.loading && (!index.loaded || index.turnEnds != len(a.sessionMeta.turnEnds)) {
		index.load(a)
	}
	return index
}

// load reads the Session's `workspace/changes` announcements off the main
// thread. The event carries only the turn, so this index is what lets the card
// address the Host's summary and comparison.
func (index *changesIndex) load(a *desktop) {
	client, sessionID := a.client, a.sessionID
	index.loading = true
	index.turnEnds = len(a.sessionMeta.turnEnds)
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		changes, err := client.ChangesEvents(ctx, sessionID)
		a.window.Update(func() {
			if workspaceChanges.session != sessionID {
				return
			}
			index := &workspaceChanges
			index.loading = false
			index.loaded = true
			if err != nil {
				index.err = err.Error()
			} else {
				index.err = ""
				index.byTurn = map[int]int64{}
				for _, change := range changes {
					index.byTurn[change.Turn] = change.Seq
				}
			}
			a.window.Invalidate()
		})
	}()
}

// summaryFor returns one announcement's summary entry, starting its read once.
func (index *changesIndex) summaryFor(a *desktop, seq int64) *changesSummaryEntry {
	entry := index.summaries[seq]
	if entry == nil {
		entry = &changesSummaryEntry{}
		index.summaries[seq] = entry
	}
	if entry.loading || entry.loaded {
		return entry
	}
	client, sessionID := a.client, a.sessionID
	entry.loading = true
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		summary, err := client.ChangesSummary(ctx, sessionID, seq)
		a.window.Update(func() {
			if workspaceChanges.session != sessionID {
				return
			}
			entry.loading = false
			entry.loaded = true
			entry.summary = summary
			entry.err = ""
			if err != nil {
				entry.err = err.Error()
			}
			a.window.Invalidate()
		})
	}()
	return entry
}

// diffFor returns one listed file's comparison entry, starting its read once.
func (index *changesIndex) diffFor(a *desktop, seq int64, fileIndex int) *changesDiffEntry {
	key := fmt.Sprintf("%d/%d", seq, fileIndex)
	entry := index.diffs[key]
	if entry == nil {
		entry = &changesDiffEntry{}
		index.diffs[key] = entry
	}
	if entry.loading || entry.loaded {
		return entry
	}
	client, sessionID := a.client, a.sessionID
	entry.loading = true
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		diff, err := client.ChangesDiff(ctx, sessionID, seq, fileIndex)
		a.window.Update(func() {
			if workspaceChanges.session != sessionID {
				return
			}
			entry.loading = false
			entry.loaded = true
			entry.diff = diff
			entry.view = nil
			if err != nil {
				entry.err = err.Error()
			}
			a.window.Invalidate()
		})
	}()
	return entry
}

// changedFilesFromSummary projects the Host summary into the card's rows. The
// path is resolved against the summary's recorded cwd so opening the whole file
// works after the Session moved; display keeps the Host's ordering label.
func changedFilesFromSummary(summary *dsh.ChangesSummary) []changedFile {
	if summary == nil {
		return nil
	}
	files := make([]changedFile, 0, len(summary.Files))
	for originalIndex, file := range summary.Files {
		path := file.Path
		if !filepath.IsAbs(path) && summary.CWD != "" {
			path = filepath.Join(summary.CWD, path)
		}
		display := file.Display
		if display == "" {
			display = file.Path
		}
		state := ""
		if file.Binary {
			state = "binary"
		} else if file.Oversized {
			state = "oversized"
		}
		files = append(files, changedFile{
			path: path, display: display, added: file.Added, removed: file.Deleted,
			binary: file.Binary, oversized: file.Oversized, originalIndex: originalIndex, state: state,
		})
	}
	return files
}

// deliverablePatch is the official comparison as the editor's FilePatch:
// `DiffState.SetPatch` renders the Host's hunks and line numbers without
// recomputing a comparison from partial texts.
func deliverablePatch(diff *dsh.ChangesDiff) editor.FilePatch {
	patch := editor.FilePatch{OldName: diff.Path, NewName: diff.Path}
	for _, hunk := range diff.Hunks {
		patch.Hunks = append(patch.Hunks, editor.PatchHunk{
			OldStart: hunk.OldStart, OldLines: hunk.OldLines,
			NewStart: hunk.NewStart, NewLines: hunk.NewLines, Lines: hunk.Lines,
		})
	}
	return patch
}

// turnPresentedFiles returns one Turn's declared deliveries in event order.
func (a *desktop) turnPresentedFiles(turn int) []presentedDelivery {
	var files []presentedDelivery
	for _, delivery := range a.sessionMeta.Presented {
		if delivery.Turn == turn {
			files = append(files, delivery)
		}
	}
	return files
}

// sessionChangedTurns lists the Turns with recorded file mutations, ascending.
// A mounted workspace-changes projection contributes every announced Turn, so a
// turn whose files were only changed by shell commands still gets a review tab;
// without the projection the recorded tool diffs remain the source.
func (a *desktop) sessionChangedTurns() []int {
	seen := map[int]bool{}
	var turns []int
	if index := a.ensureChangesIndex(); index != nil {
		for turn := range index.byTurn {
			if seen[turn] {
				continue
			}
			seen[turn] = true
			turns = append(turns, turn)
		}
	}
	for i := range a.transcript.rows {
		row := a.transcript.rows[i]
		if row.Tool == nil || len(row.Tool.Diffs) == 0 {
			continue
		}
		turn, ok := a.sessionMeta.turnOfMessage(row)
		if !ok || seen[turn] {
			continue
		}
		seen[turn] = true
		turns = append(turns, turn)
	}
	for i := 1; i < len(turns); i++ {
		for j := i; j > 0 && turns[j] < turns[j-1]; j-- {
			turns[j], turns[j-1] = turns[j-1], turns[j]
		}
	}
	return turns
}

// sessionHasChangedFiles reports whether the review tab has anything to show.
func (a *desktop) sessionHasChangedFiles() bool {
	return len(a.sessionChangedTurns()) > 0
}

// reviewSelection resolves the selected Turn and file against the current
// transcript. A Turn that no longer has files falls back to the latest one; a
// file index out of range falls back to the first (ReviewTab.tsx:99-103).
func (a *desktop) reviewSelection() (turn int, files []changedFile, index int, ok bool) {
	turns := a.sessionChangedTurns()
	if len(turns) == 0 {
		return 0, nil, 0, false
	}
	state := a.reviewState()
	turn = state.Turn
	found := false
	for _, candidate := range turns {
		if candidate == turn {
			found = true
			break
		}
	}
	if !found {
		turn = turns[len(turns)-1]
	}
	files = a.reviewChangedFiles(turn)
	if len(files) == 0 {
		return turn, nil, 0, false
	}
	index = state.Index
	if index < 0 || index >= len(files) {
		index = 0
	}
	return turn, files, index, true
}

// reviewChangedFiles is the review tab's row list, projected by the shared
// Host-first changed-files view.
func (a *desktop) reviewChangedFiles(turn int) []changedFile {
	return a.reviewChangedFilesView(turn).files
}

// turnSubmissionChanges returns the announced Host summary view and whether a
// workspace/changes announcement addressed this Turn. Pending, missing and
// failed reads are handled states; none may fall back to partial tool diffs.
func (a *desktop) turnSubmissionChanges(turn int) (changedFilesView, bool) {
	index := a.ensureChangesIndex()
	if index == nil {
		return changedFilesView{}, false
	}
	if index.loading || !index.loaded {
		return changedFilesView{status: changedFilesLoading}, true
	}
	if index.err != "" {
		return changedFilesView{status: changedFilesError}, true
	}
	seq, announced := index.byTurn[turn]
	if !announced {
		return changedFilesView{}, false
	}
	entry := index.summaryFor(a, seq)
	view := changedFilesView{seq: seq}
	if entry.loading || !entry.loaded {
		view.status = changedFilesLoading
		return view, true
	}
	if entry.err != "" {
		view.status = changedFilesError
		return view, true
	}
	if entry.summary == nil {
		view.status = changedFilesMissing
		return view, true
	}
	view.files = changedFilesFromSummary(entry.summary)
	view.total, view.added, view.deleted = entry.summary.Total, entry.summary.Added, entry.summary.Deleted
	for i := range view.files {
		view.files[i].seq = seq
	}
	view.status = changedFilesDone
	return view, true
}

// turnChangesLoading reports whether the Turn's Host summary read is in
// flight, so the review tab shows a loading line rather than "unavailable".
func (a *desktop) turnChangesLoading(turn int) bool {
	return a.reviewChangedFilesView(turn).status == changedFilesLoading
}

// retryChangedFiles reloads whichever Host projection failed: the event index
// or the summary for this Turn.
func (a *desktop) retryChangedFiles(turn int) {
	index := a.ensureChangesIndex()
	if index == nil {
		return
	}
	if index.err != "" {
		index.loaded = false
		index.err = ""
		index.load(a)
		return
	}
	seq, ok := index.byTurn[turn]
	if !ok {
		return
	}
	delete(index.summaries, seq)
	index.summaryFor(a, seq)
}

// openReviewTab opens the review surface on one Turn's file, the official
// `openReview(index)` from the changed-files card (ChangedFiles.tsx:37-52).
func (a *desktop) openReviewTab(turn, index int) {
	if a.sessionID == "" {
		return
	}
	meta := a.sessionState()
	state := meta.reviewTab()
	if turn > 0 {
		state.Turn = turn
	}
	if index >= 0 {
		// The conversation card addresses its own tool-diff rows; the review
		// tab may list the Host summary's rows instead. Resolve the same file
		// by path so the click opens the file it named.
		state.Index = a.reviewIndexFor(turn, index)
	}
	a.syncSessionState(meta)
	a.activeTab = "changes"
	a.panel = ""
}

// reviewIndexFor maps a card row index onto the review tab's file list. The
// two lists agree unless the Host summary supplied the review rows, in which
// case the card's file is found by path.
func (a *desktop) reviewIndexFor(turn, cardIndex int) int {
	if cardIndex <= 0 {
		cardIndex = 0
	}
	view := a.reviewChangedFilesView(turn)
	if view.status == changedFilesDone && view.seq != 0 && cardIndex < len(view.files) {
		return view.files[cardIndex].originalIndex
	}
	cardFiles := a.turnChangedFiles(turn)
	if cardIndex >= len(cardFiles) {
		return cardIndex
	}
	target := cardFiles[cardIndex]
	for _, file := range view.files {
		if file.path == target.path || file.display == target.display {
			return file.originalIndex
		}
	}
	return cardIndex
}

// reviewState is the Session's review selection owner. The record is created
// once and published to the rendered copy immediately, so a first-frame click
// is visible to the next frame.
func (a *desktop) reviewState() *reviewState {
	m := a.sessionState()
	state := m.reviewTab()
	a.sessionMeta.Review = state
	return state
}

// reviewTabLabel is the conversation tab's copy; the official tab title is
// review.title ("第 {turn} 轮改动", ui-deliverables/locales.ts:45).
func reviewTabLabel(c *ui.Context, turn int) string {
	if turn <= 0 {
		return officialStreamText(c, "改动", "Changes")
	}
	return strings.ReplaceAll(officialText(c, "第 {turn} 轮改动"), "{turn}", fmt.Sprint(turn))
}

// reviewTabView draws the review tab body: the file selector, counts and tools
// over the selected file's comparison.
func (a *desktop) reviewTabView(c *ui.Context) {
	turn, files, index, ok := a.reviewSelection()
	if !ok {
		ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Children(func() {
			glyph(c, "files-diff-outline-regular", 22).TextColor(c.Theme().TextMuted)
			text := officialStreamText(c, "这轮改动的内容已不可用", "The contents of this turn’s changes are no longer available")
			if a.turnChangesLoading(turn) {
				text = rightbarCopy(c, "正在读取本轮改动…", "Reading this turn’s changes…")
			}
			appText(c, text).FontSize(13).TextColor(c.Theme().TextMuted).Wrap()
			if index := a.ensureChangesIndex(); index != nil && index.loaded && index.err != "" {
				// The runtime mounts no workspace-changes projection: the turn
				// tail keeps the recorded tool-diff merge, and the review tab
				// says which Host projection is missing instead of guessing.
				appText(c, rightbarCopy(c,
					"改动投影未接入：运行时没有 workspaceChanges 服务（缺 workspace/changes 事件与 summary/diff）。",
					"The changes projection is not wired: the runtime serves no workspaceChanges service (no workspace/changes events, summary, or diff).")).
					FontSize(12).TextColor(c.Theme().TextMuted).Wrap().MaxWidth(360)
			}
		})
		return
	}
	state := a.reviewState()
	file := files[index]
	dark := c.Theme().Dark
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Row(c).FillWidth().Height(reviewHeaderHeight).Shrink(0).
			Padding(0, reviewHeaderPadR, 0, reviewHeaderPadL).Gap(reviewHeaderGap).
			AlignItems(ui.Center).BorderWidth(0, 0, .5, 0).BorderColor(officialBorderL3(dark)).Children(func() {
			a.reviewTurnSelector(c, turn)
			a.reviewFileSelector(c, files, index)
			a.changedCounts(c, file.added, file.removed, reviewCountFont, reviewCountLine)
			ui.Spacer(c)
			a.reviewToolButton(c, "compare-split-outline-regular", "切换为左右对比", "左右对比", state.Split, func() {
				state.Split = !state.Split
			})
			icon, label, aria := "wrap-fill-regular", "开启自动换行", "自动换行"
			if state.Wrap {
				icon, label = "nowrap-fill-regular", "关闭自动换行"
			}
			a.reviewToolButton(c, icon, label, aria, state.Wrap, func() {
				state.Wrap = !state.Wrap
			})
			a.nativePluginReviewFileActions(c, file.path)
			if a.reviewToolButton(c, "inspect-outline-regular", "在侧边栏打开整个文件", "打开整个文件", false, nil).Clicked() {
				a.openFilePreview(file.path)
			}
		})
		a.reviewDiffBody(c, turn, index, file, state)
	})
}

// reviewDiffBody draws the selected file's comparison. When the Turn has a
// mounted `workspace/changes` projection, the Host's turn-start/turn-end
// comparison is authoritative: its hunks feed the editor's patch view (with the
// file's real line numbers), and binary/oversized files show the official
// notice. A Turn with no projection keeps the recorded tool diff.
func (a *desktop) reviewDiffBody(c *ui.Context, turn, index int, file changedFile, state *reviewState) {
	index0 := a.ensureChangesIndex()
	if index0 != nil {
		if seq, announced := index0.byTurn[turn]; announced {
			entry := index0.diffFor(a, seq, index)
			if !entry.loaded {
				if file.diff == nil {
					reviewDiffNotice(c, rightbarCopy(c, "正在读取本轮改动…", "Reading this turn’s changes…"))
					return
				}
			} else if entry.err == "" && entry.diff == nil {
				reviewDiffNotice(c, officialStreamText(c, "这轮改动的内容已不可用", "The contents of this turn’s changes are no longer available"))
				return
			} else if entry.err == "" {
				switch entry.diff.Kind {
				case "binary":
					reviewDiffNotice(c, officialStreamText(c, "二进制文件，无法显示改动", "Binary file; changes cannot be shown"))
					return
				case "oversized":
					reviewDiffNotice(c, officialStreamText(c, "文件过大，无法显示改动", "File too large; changes cannot be shown"))
					return
				default:
					layout := editor.DiffUnified
					if state.Split {
						layout = editor.DiffSplit
					}
					view := entry.view
					if view == nil || view.Layout != layout || view.Wrap != state.Wrap {
						view = &editor.DiffState{
							Layout: layout, Wrap: state.Wrap, ContextLines: 3,
							Font: ui.Font{Family: a.chatFonts().codeFamily, Size: a.chatFonts().codeSize},
						}
						view.SetPatch(deliverablePatch(entry.diff))
						entry.view = view
					}
					editor.DiffView(c, view).Grow(1).MinHeight(0).FillWidth()
					return
				}
			}
		}
	}
	diff := reviewDiffState(file, state.Split, state.Wrap, a.chatFonts().codeFamily, a.chatFonts().codeSize)
	editor.DiffView(c, diff).Grow(1).MinHeight(0).FillWidth()
}

// reviewDiffNotice is the review body's quiet message for a loading, missing,
// binary, or oversized comparison.
func reviewDiffNotice(c *ui.Context, text string) {
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Children(func() {
		glyph(c, "files-diff-outline-regular", 22).TextColor(c.Theme().TextMuted)
		appText(c, text).FontSize(13).TextColor(c.Theme().TextMuted).Wrap()
	})
}

// reviewDiffState builds the editor comparison for one recorded file change.
func reviewDiffState(file changedFile, split, wrap bool, family string, size float32) *editor.DiffState {
	old := ""
	if file.diff != nil && file.diff.OldText != nil {
		old = *file.diff.OldText
	}
	text := ""
	if file.diff != nil {
		text = file.diff.NewText
	}
	layout := editor.DiffUnified
	if split {
		layout = editor.DiffSplit
	}
	return &editor.DiffState{
		Old: editor.NewBuffer(old), New: editor.NewBuffer(text),
		Layout: layout, Wrap: wrap, ContextLines: 3,
		Font: ui.Font{Family: family, Size: size},
	}
}

// reviewTurnSelector is the "第 N 轮改动" label; with more than one Turn it
// opens the Turn menu, which is this build's stand-in for one official tab per
// Turn (review-definition.ts:38-50).
func (a *desktop) reviewTurnSelector(c *ui.Context, turn int) {
	turns := a.sessionChangedTurns()
	label := reviewTabLabel(c, turn)
	button := ui.ButtonBase(c).Row().Height(reviewSelectorHeight).
		Padding(0, reviewSelectorPadR, 0, reviewSelectorPadL).Gap(reviewSelectorGap).
		Radius(8).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).
		TextColor(c.Theme().Text)
	if button.Hovered() || a.sessionMeta.Review != nil && a.sessionMeta.Review.TurnMenu {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		appText(c, label).FontSize(reviewSelectorFont).FixedLineHeight(reviewSelectorLine).SingleLine()
		if len(turns) > 1 {
			glyph(c, "chevron-down-outline-regular", 12).TextColor(c.Theme().TextMuted)
		}
	})
	if len(turns) <= 1 {
		return
	}
	if button.Clicked() {
		meta := a.sessionState()
		state := meta.reviewTab()
		state.TurnMenu = !state.TurnMenu
		a.syncSessionState(meta)
	}
	meta := a.sessionState()
	state := meta.reviewTab()
	open := state.TurnMenu
	ui.PopoverBase(c, button, &open, func(panel ui.Element) {
		panel.Column().Width(220).Padding(4).Gap(2).Radius(12).
			Background(surfaceMenu(c.Theme().Dark)).Border(.5, c.Theme().Border).Children(func() {
			for _, candidate := range turns {
				candidate := candidate
				row := ui.ButtonBase(c).Row().FillWidth().Height(reviewMenuRowMin).
					Padding(6, 8).Gap(6).Radius(12).AlignItems(ui.Center).
					Label(reviewTabLabel(c, candidate)).Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(c.Theme().SurfaceHover)
				}
				row.Children(func() {
					appText(c, reviewTabLabel(c, candidate)).FontSize(13).FixedLineHeight(20).
						TextColor(c.Theme().Text).Grow(1).MinWidth(0)
					if candidate == turn {
						glyph(c, "check-outline-regular", 14).TextColor(c.Theme().Accent)
					}
				})
				if row.Clicked() {
					state.Turn = candidate
					state.Index = 0
					state.TurnMenu = false
					a.syncSessionState(meta)
				}
			}
		})
	})
	if open != state.TurnMenu {
		state.TurnMenu = open
		a.syncSessionState(meta)
	}
}

// reviewFileSelector is the 28px file picker (ReviewTab.module.css:5-13). The
// selected file's path sits before a 12px chevron; the menu lists every file
// with its own line counts.
func (a *desktop) reviewFileSelector(c *ui.Context, files []changedFile, index int) ui.Element {
	file := files[index]
	button := ui.ButtonBase(c).Row().Height(reviewSelectorHeight).
		Padding(0, reviewSelectorPadR, 0, reviewSelectorPadL).Gap(reviewSelectorGap).
		Radius(8).AlignItems(ui.Center).Label(file.display).Tooltip(file.display).
		Cursor(ui.CursorPointer).TextColor(c.Theme().Text)
	if button.Hovered() || a.sessionMeta.Review != nil && a.sessionMeta.Review.Menu {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		appText(c, file.display).FontSize(reviewSelectorFont).FixedLineHeight(reviewSelectorLine).
			SingleLine().Shrink(1).MinWidth(0)
		glyph(c, "chevron-down-outline-regular", 12).TextColor(c.Theme().TextMuted)
	})
	if button.Clicked() {
		meta := a.sessionState()
		state := meta.reviewTab()
		state.Menu = !state.Menu
		a.syncSessionState(meta)
	}
	meta := a.sessionState()
	state := meta.reviewTab()
	open := state.Menu
	ui.PopoverBase(c, button, &open, func(panel ui.Element) {
		panel.Column().Width(360).MaxWidthPercent(90).Padding(4).Gap(2).Radius(12).
			Background(surfaceMenu(c.Theme().Dark)).Border(.5, c.Theme().Border).Children(func() {
			for at := range files {
				at := at
				entry := files[at]
				row := ui.ButtonBase(c).Row().FillWidth().MinHeight(reviewMenuRowMin).
					Padding(6, 8).Gap(12).Radius(12).AlignItems(ui.Center).
					Label(entry.display).Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(c.Theme().SurfaceHover)
				}
				row.Children(func() {
					appText(c, entry.display).FontSize(13).FixedLineHeight(20).Grow(1).MinWidth(0).SingleLine()
					a.changedCounts(c, entry.added, entry.removed, 12, 20)
				})
				if row.Clicked() {
					state.Index = at
					state.Menu = false
					a.syncSessionState(meta)
				}
			}
		})
	})
	if open != state.Menu {
		state.Menu = open
		a.syncSessionState(meta)
	}
	return button
}

// reviewToolButton is one 28x28 review tool with a pressed state
// (ReviewTab.module.css:19-26; the split glyph rotates 90 degrees while split).
func (a *desktop) reviewToolButton(c *ui.Context, icon, label, aria string, pressed bool, click func()) ui.Element {
	button := ui.ButtonBase(c).Size(reviewToolSize, reviewToolSize).Center().Shrink(0).
		Padding(6).Radius(8).Label(aria).Tooltip(label).Cursor(ui.CursorPointer).
		TextColor(labelSecondary)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
	}
	button.Children(func() {
		if strings.HasPrefix(icon, "compare-split") && pressed {
			glyph(c, icon, reviewToolGlyph).Rotate(90)
			return
		}
		glyph(c, icon, reviewToolGlyph)
	})
	if pressed {
		button.Background(c.Theme().SurfaceHover)
	}
	if button.Clicked() && click != nil {
		click()
	}
	return button
}

// deliverablesView draws one Turn's declared delivery cards. No declaration
// means no section, the official empty state (Deliverables.tsx:46-50); a Host
// that serves the events gets the same 60px cards, two per row, folded after
// four (Deliverables.module.css:1-33).
func (a *desktop) deliverablesView(c *ui.Context, turn int) {
	files := a.turnPresentedFiles(turn)
	if len(files) == 0 {
		return
	}
	meta := a.sessionState()
	state := meta.reviewTab()
	collapsible := len(files) > deliveryFoldCount
	rows := files
	if collapsible && !state.Folded {
		rows = files[:deliveryFoldCount]
	}
	dark := c.Theme().Dark
	ui.Column(c).FillWidth().Gap(deliveryGap).Margin(4, 0, 0, 0).Children(func() {
		for start := 0; start < len(rows); start += 2 {
			ui.Row(c).FillWidth().Gap(deliveryGap).AlignItems(ui.Stretch).Children(func() {
				for at := start; at < min(start+2, len(rows)); at++ {
					a.deliveredFileCard(c, rows[at], dark)
				}
				if start+1 >= len(rows) {
					ui.Box(c).Grow(1)
				}
			})
		}
		if !collapsible {
			return
		}
		toggle := ui.ButtonBase(c).AlignSelf(ui.Center).Row().Padding(1, 11).Gap(4).
			Radius(8).Label(officialStreamText(c, "全部交付文件", "All delivered files")).
			Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if toggle.Hovered() {
			toggle.Background(c.Theme().SurfaceHover)
		}
		toggle.Children(func() {
			label := fmt.Sprintf("全部 %d 个文件", len(files))
			if officialLanguageID(c.Locale()) == "en" {
				label = fmt.Sprintf("All %d files", len(files))
			}
			if state.Folded {
				label = officialStreamText(c, "收起", "Collapse")
			}
			appText(c, label).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
			if state.Folded {
				glyph(c, "chevron-up-outline-regular", 14).TextColor(c.Theme().TextMuted)
			} else {
				glyph(c, "chevron-down-outline-regular", 14).TextColor(c.Theme().TextMuted)
			}
		})
		if toggle.Clicked() {
			state.Folded = !state.Folded
			a.syncSessionState(meta)
		}
	})
}

// deliveredFileCard is one 60px delivery card: a 40px icon tile, the 13px file
// name, the 10px description (the extension or "文件"), and the preview hint on
// hover (PresentedFileCard.tsx:18-58, Deliverables.module.css:9-31).
func (a *desktop) deliveredFileCard(c *ui.Context, file presentedDelivery, dark bool) {
	name := fileBaseName(file.Path)
	description := strings.TrimSpace(file.Description)
	if description == "" {
		description = strings.ToUpper(fileExtension(name))
	}
	if description == "" {
		description = officialStreamText(c, "文件", "File")
	}
	card := ui.ButtonBase(c).Row().Grow(1).Height(deliveryCardHeight).
		Padding(deliveryCardPadY, deliveryCardPadX).Gap(deliveryCardGap).AlignItems(ui.Center).
		Border(0.5, officialBorderL1(dark)).Radius(deliveryCardRadius).
		Background(officialCardFill(dark)).TextColor(c.Theme().Text).
		Label(file.Path).Tooltip(file.Path).Cursor(ui.CursorPointer)
	a.mountFileActionMenu(c, card, fileActionSource{Path: file.Path})
	if card.Hovered() {
		card.Background(officialCardFillHover(dark))
	}
	card.Children(func() {
		ui.Box(c).Size(deliveryTile, deliveryTile).Shrink(0).Center().
			Border(0.5, officialBorderL1(dark)).Radius(10).Background(officialCardTileFill(dark)).Children(func() {
			fileTypeIcon(c, file.Path, 20)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			appText(c, name).FontSize(deliveryTitleFont).FixedLineHeight(deliveryTitleLine).
				FontWeight(500).SingleLine().Grow(1).MinWidth(0)
			appText(c, description).FontSize(deliveryCaptionFont).FixedLineHeight(deliveryCaptionLine).
				TextColor(c.Theme().TextMuted).SingleLine()
		})
		a.nativePluginFileActions(c, file.Path)
	})
	if card.RightClicked() {
		a.fileContextOpen = true
		a.fileContextPath = file.Path
	}
	a.nativeFileContextMenu(c, card, file.Path)
	if card.Clicked() {
		a.openConversationFile(c, file.Path)
	}
}

// fileExtension is ui-primitives' fileExtension (PresentedFileCard.tsx:34).
func fileExtension(name string) string {
	if index := strings.LastIndexByte(name, '.'); index >= 0 && index < len(name)-1 {
		return name[index+1:]
	}
	return ""
}

// recordPresentedEvent folds one `deliverables/presented` declaration into the
// Session's delivery list. `presented.ts:72-77` validates the envelope; an
// invalid declaration contributes nothing.
func (m *sessionMeta) recordPresentedEvent(data json.RawMessage) {
	var event struct {
		Turn   int    `json:"turn"`
		CallID string `json:"callId"`
		Files  []struct {
			Path        string `json:"path"`
			Description string `json:"description"`
		} `json:"files"`
	}
	if json.Unmarshal(data, &event) != nil || event.Turn < 1 || event.CallID == "" {
		return
	}
	for _, file := range event.Files {
		if strings.TrimSpace(file.Path) == "" {
			continue
		}
		m.Presented = append(m.Presented, presentedDelivery{
			Turn: event.Turn, CallID: event.CallID, Path: file.Path, Description: file.Description,
		})
	}
}
