package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
)

// importDropped handles folders dragged onto the picker. A folder that holds a
// sessions/ directory is another client's home and is added to the list to sniff;
// any other folder is a project and is added as a workspace directly.
func (a *desktop) importDropped(paths []string) {
	if a.importBusy {
		return
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(path, "sessions")); err == nil {
			home, err := importer.ScanHome(path)
			if err != nil || home.Sessions == 0 {
				continue
			}
			a.addImportHome(home)
			a.importError = ""
			continue
		}
		if a.store == nil {
			continue
		}
		if _, err := a.store.Add(path); err != nil {
			continue
		}
		a.projects = a.store.Snapshot().Projects
	}
}

func (a *desktop) addImportHome(home importer.Home) {
	for _, existing := range a.importHomes {
		if importHomeKey(existing.Path) == importHomeKey(home.Path) {
			return
		}
	}
	a.importHomes = append(a.importHomes, home)
}

// Unlike dropping a project, choosing a folder here only looks for sessions.
// A cancelled or invalid choice must never add a workspace or start an import.
func (a *desktop) chooseImportHome(c *ui.Context) {
	w, generation := a.window, a.importGeneration
	if w == nil || a.importBusy || a.importLoading || !a.importOpen {
		return
	}
	title := localizedText(c, "选择 DSH 数据文件夹", "Choose a DSH data folder")
	empty := localizedText(c, "没有找到会话，请选择包含 sessions 的上级文件夹。", "No sessions found. Choose the folder that contains sessions.")
	a.importLoading = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Directory: true, Title: title})
		var home importer.Home
		if err == nil && len(paths) > 0 {
			home, err = importer.ScanHome(paths[0])
		}
		w.Update(func() {
			a.finishImportHomeChoice(generation, home, err, empty)
		})
	}()
}

func (a *desktop) finishImportHomeChoice(generation uint64, home importer.Home, err error, empty string) {
	if !a.importOpen || generation != a.importGeneration {
		return
	}
	a.importLoading = false
	switch {
	case err != nil:
		a.importError = err.Error()
	case home.Path == "":
		return // Cancelled. Keep the previous result.
	case home.Sessions == 0:
		a.importError = empty
	default:
		a.importError = ""
		a.addImportHome(home)
	}
}

// openImport sniffs the homes on this machine and shows them in the import
// overlay. The scan runs off the UI thread: a home of a thousand sessions takes
// about 90ms, and a home on a slow disk must never freeze the window.
func (a *desktop) openImport() {
	if a.importOpen || a.importBusy {
		return
	}
	a.importOpen = true
	a.importLoading = true
	a.importError = ""
	a.importHomes = nil
	a.importOutcome = nil
	a.importRecovery = nil
	a.importExpanded = map[string]bool{}
	a.importInfos = map[string]map[string]importer.SessionInfo{}
	a.importLoadingKeys = map[string]bool{}
	a.importSelected = map[string]bool{}
	a.importGeneration++
	generation := a.importGeneration
	go func() {
		source := importer.HomeSource{
			IDName:    "dsh-home",
			LabelName: "DSH home",
			Roots:     importRoots(a.stateDir),
		}
		homes, err := source.Discover()
		message := ""
		if err != nil {
			message = err.Error()
		}
		mygo.RunOnMain(func() {
			// A reopened overlay starts a new scan; an older one must not land.
			if generation != a.importGeneration {
				return
			}
			a.importLoading = false
			a.importError = message
			// Merge instead of replace: a folder dropped while the scan ran has
			// to survive the results arriving.
			for _, home := range homes {
				a.addImportHome(home)
			}
			if a.window != nil {
				a.window.Invalidate()
			}
		})
	}()
}

// importRoots lists candidate homes on this machine. A client keeps its assets
// under a directory called .dsh or *dsh-home*, so the sniffer looks for those
// names under the user profile and one level under each fixed drive — the two
// places a desktop client's data actually lives.
func importRoots(exclude string) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" {
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return
		}
		key := strings.ToLower(filepath.Clean(absolute))
		if exclude != "" {
			if skipped, err := filepath.Abs(exclude); err == nil && strings.ToLower(filepath.Clean(skipped)) == key {
				return
			}
		}
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, absolute)
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".dsh"))
	}
	for _, letter := range "CDEFGH" {
		drive := string(letter) + ":\\"
		if _, err := os.Stat(drive); err != nil {
			continue
		}
		entries, err := os.ReadDir(drive)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			lower := strings.ToLower(entry.Name())
			if lower == ".dsh" || strings.Contains(lower, "dsh-home") {
				add(filepath.Join(drive, entry.Name()))
			}
		}
	}
	sort.Strings(roots)
	return roots
}

func importHomeKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

func importWorkspaceKey(path, key string) string {
	return importHomeKey(path) + "\x00" + key
}

// toggleImportExpand opens one home or one workspace. A workspace's headers are
// read the first time it opens: its sessions need a real cwd before they can be
// imported anywhere, and reading them lazily keeps the picker instant.
func (a *desktop) toggleImportExpand(key string, load func()) {
	if a.importExpanded == nil {
		a.importExpanded = map[string]bool{}
	}
	a.importExpanded[key] = !a.importExpanded[key]
	if a.importExpanded[key] && load != nil {
		load()
	}
}

func (a *desktop) loadImportWorkspace(home importer.Home, workspace importer.Workspace) {
	key := importWorkspaceKey(home.Path, workspace.Key)
	if a.importInfos == nil {
		a.importInfos = map[string]map[string]importer.SessionInfo{}
	}
	if a.importLoadingKeys == nil {
		a.importLoadingKeys = map[string]bool{}
	}
	if _, loaded := a.importInfos[key]; loaded || a.importLoadingKeys[key] {
		return
	}
	a.importLoadingKeys[key] = true
	generation := a.importGeneration
	logs := make([]string, 0, len(workspace.Sessions))
	for _, session := range workspace.Sessions {
		logs = append(logs, session.Log)
	}
	go func() {
		infos, _ := (importer.LogHeaders{}).ReadSessionInfos(context.Background(), logs)
		mygo.RunOnMain(func() {
			if generation != a.importGeneration {
				return
			}
			a.importInfos[key] = infos
			if a.importExpanded == nil {
				a.importExpanded = map[string]bool{}
			}
			// The default picker shows main sessions. Their checkboxes still
			// include the whole tree, and the disclosure allows exclusions.
			for _, info := range infos {
				if parent := info.Header.Parent; parent != "" {
					a.importExpanded[importChildrenKey(parent)] = true
				}
			}
			a.importLoadingKeys[key] = false
			if a.window != nil {
				a.window.Invalidate()
			}
		})
	}()
}

// importSelectionState reports 0 (none), 1 (some) or 2 (all) of a set of logs.
func (a *desktop) importSelectionState(logs []string) int {
	if len(logs) == 0 {
		return 0
	}
	selected := 0
	for _, logPath := range logs {
		if a.importSelected[logPath] {
			selected++
		}
	}
	switch selected {
	case 0:
		return 0
	case len(logs):
		return 2
	default:
		return 1
	}
}

func (a *desktop) importToggle(logs []string, state int) {
	if a.importBusy {
		return
	}
	a.importRecovery = nil
	a.importOutcome = nil
	if a.importSelected == nil {
		a.importSelected = map[string]bool{}
	}
	for _, logPath := range logs {
		if state == 2 {
			delete(a.importSelected, logPath)
		} else {
			a.importSelected[logPath] = true
		}
	}
}

func importHomeLogs(home importer.Home) []string {
	var logs []string
	for _, workspace := range home.Workspaces {
		for _, session := range workspace.Sessions {
			logs = append(logs, session.Log)
		}
	}
	return logs
}

func importWorkspaceLogs(workspace importer.Workspace) []string {
	logs := make([]string, 0, len(workspace.Sessions))
	for _, session := range workspace.Sessions {
		logs = append(logs, session.Log)
	}
	return logs
}

// importOverlay draws the picker: homes, the workspaces inside them, and the
// sessions inside those, with a checkbox at every level.
func (a *desktop) importOverlay(c *ui.Context) {
	if !a.importOpen {
		return
	}
	open := true
	pageDialogBase(c.Key("official-import-dialog"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .4))
		panel.Column().Width(680).MaxWidthPercent(94).MaxHeightPercent(86).Padding(20).Gap(10).Radius(14).
			Background(c.Theme().Surface).Border(0.5, officialBorderL1(c.Theme().Dark)).
			Label(officialText(c, "导入")).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				appText(c, officialText(c, "导入")).FontSize(16).FontWeight(600).Grow(1).MinWidth(0)
				if iconButton(c, "close-outline-regular", "关闭").Disabled(a.importBusy).Clicked() && !a.importBusy {
					open = false
				}
			})
			if !a.importLoading && a.importError != "" {
				appText(c, localizedText(c, "读取失败：", "Could not read folder: ")+a.importError).FontSize(13).TextColor(c.Theme().Danger).
					FillWidth().Wrap().MaxLines(3).Tooltip(a.importError).Role(ui.RoleAlert)
			}
			switch {
			case a.importLoading:
				appText(c, localizedText(c, "正在查找会话…", "Looking for sessions…")).FontSize(13).TextColor(c.Theme().TextMuted)
			case len(a.importHomes) == 0:
				if a.importError == "" {
					appText(c, localizedText(c, "本机未找到可导入的 DSH 会话。", "No local DSH sessions found.")).FontSize(13).TextColor(c.Theme().TextMuted)
				}
				appText(c, localizedText(c, "将包含 sessions 的 DSH 数据文件夹拖到这里。", "Drop the DSH data folder containing sessions here.")).
					FontSize(14).FixedLineHeight(22).FillWidth().Wrap()
				if ui.Button(c, localizedText(c, "选择文件夹", "Choose folder")).Height(32).Clicked() {
					a.chooseImportHome(c)
				}
			default:
				a.importSortBar(c)
				ui.Scroll(c).Key("import-tree").FillWidth().MinWidth(0).Grow(1).MinHeight(120).MaxHeight(420).
					TrackScroll(&a.importScroll).Children(func() {
					for _, home := range a.importHomes {
						a.importHomeView(c, home)
					}
				})
				a.importFooterView(c)
			}
		})
		// The whole dialog is the drop target: a folder dropped anywhere on it
		// adds its sessions, so there is no separate strip to aim at.
		if files := panel.DroppedFiles(); len(files) > 0 {
			a.importDropped(files)
		}
	})
	if !open && !a.importBusy {
		a.importOpen = false
		a.importRecovery = nil
		a.importGeneration++
	}
}

// Keep the end of a long path visible. Multiple DSH homes often share the
// same long parent. Measure the actual font so CJK and Latin paths both fit.
func importPathLabel(c *ui.Context, path string, reserved float32) string {
	width, _ := c.Size()
	available := max(52, min(680, width*.94)-40-reserved)
	fits := func(s string) bool {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Font: c.Theme().Font, Size: 13, Weight: 500})
		return w <= available
	}
	if fits(path) {
		return path
	}
	runes := []rune(path)
	prefix := filepath.VolumeName(path)
	if len(prefix) > 2 {
		prefix = ""
	}
	prefix += `\…`
	i := sort.Search(len(runes), func(i int) bool { return fits(prefix + string(runes[i:])) })
	if i < len(runes) {
		if at := strings.IndexAny(string(runes[i:]), `\/`); at > 0 && at <= 12 {
			return prefix + string(runes[i:])[at:]
		}
	}
	return prefix + string(runes[i:])
}

func (a *desktop) importHomeView(c *ui.Context, home importer.Home) {
	key := importHomeKey(home.Path)
	expanded := a.importExpanded[key]
	logs := importHomeLogs(home)
	a.importRow(c, 0, logs, home.Path, fmt.Sprintf(officialText(c, "%d 个工作区 · %d 个会话"), len(home.Workspaces), home.Sessions), expanded, func() {
		a.toggleImportExpand(key, nil)
	}, nil)
	if !expanded {
		return
	}
	mode := a.importSortMode()
	for _, workspace := range importWorkspaceOrder(home.Workspaces, a.importInfos, home.Path, mode) {
		a.importWorkspaceView(c, home, workspace)
	}
}

// importSortBar is the picker's sort control: three chips, the active one
// filled. The mode decides both the order of the tree and what each session
// row's right column reports.
func (a *desktop) importSortBar(c *ui.Context) {
	mode := a.importSortMode()
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		appText(c, officialText(c, "排序")).FontSize(12).TextColor(c.Theme().TextMuted).Margin(0, 2, 0, 0)
		for _, option := range []struct{ mode, label string }{
			{importSortName, "名字"},
			{importSortCreated, "创建时间"},
			{importSortInteracted, "交互时间"},
		} {
			active := option.mode == mode
			chip := ui.ButtonBase(c).Key("import-sort-"+option.mode).Height(24).Padding(0, 10).Radius(6).
				Label(officialText(c, option.label)).Cursor(ui.CursorPointer)
			if active {
				chip.Background(c.Theme().Accent)
			} else {
				chip.Border(0.5, officialBorderL1(c.Theme().Dark))
				if chip.Hovered() {
					chip.Background(c.Theme().SurfaceHover)
				}
			}
			chip.Children(func() {
				text := appText(c, officialText(c, option.label)).FontSize(12)
				if active {
					text.TextColor(c.Theme().Background)
				}
				text.Tooltip(officialText(c, "排序方式：") + officialText(c, option.label))
			})
			if chip.Clicked() {
				a.importSort = option.mode
			}
		}
		ui.Spacer(c)
		appText(c, fmt.Sprintf(officialText(c, "%d 个工作区"), importWorkspaceCount(a.importHomes))).FontSize(12).TextColor(c.Theme().TextMuted)
	})
}

// importWorkspaceCount is the number of workspaces across every home shown.
func importWorkspaceCount(homes []importer.Home) int {
	total := 0
	for _, home := range homes {
		total += len(home.Workspaces)
	}
	return total
}

func (a *desktop) importWorkspaceView(c *ui.Context, home importer.Home, workspace importer.Workspace) {
	key := importWorkspaceKey(home.Path, workspace.Key)
	expanded := a.importExpanded[key]
	logs := importWorkspaceLogs(workspace)
	label := workspace.Label
	version := 0
	if infos := a.importInfos[key]; len(infos) > 0 {
		for _, session := range workspace.Sessions {
			if info, ok := infos[session.Log]; ok {
				if info.Header.CWD != "" && label == workspace.Label {
					label = info.Header.CWD
				}
				if info.Header.Version > 0 {
					version = info.Header.Version
					break
				}
			}
		}
	}
	detail := fmt.Sprintf(officialText(c, "%d 个会话"), len(workspace.Sessions))
	if infos := a.importInfos[key]; len(infos) == len(workspace.Sessions) {
		children := 0
		for _, info := range infos {
			if info.Header.IsSubagent() {
				children++
			}
		}
		if children > 0 {
			detail = fmt.Sprintf(localizedText(c, "%d 个主会话 · %d 个子会话", "%d conversations · %d child sessions"), len(workspace.Sessions)-children, children)
		}
	}
	if version > 0 {
		detail = fmt.Sprintf("v%d · %s", version, detail)
	}
	a.importRow(c, 20, logs, label, detail, expanded, func() {
		a.toggleImportExpand(key, func() { a.loadImportWorkspace(home, workspace) })
	}, func(row ui.Element) {
		a.importWorkspaceHoverCard(c, row, home, workspace)
	})
	if !expanded {
		return
	}
	if a.importLoadingKeys[key] {
		return
	}
	for _, row := range a.importSessionRows(workspace, a.importInfos[key]) {
		a.importSessionView(c, key, row)
	}
}

// importSessionView draws one session row: its title when the log has one, its
// id otherwise, indented under the session that spawned it, with the fact the
// picker's sort mode reports on the right. Every row is selectable: a parent's
// box speaks for the whole tree it started, and a spawned session's box selects
// only that session and what it spawned — so part of a tree can be imported.
func (a *desktop) importSessionView(c *ui.Context, workspaceKey string, row importSessionRow) {
	session := row.Session
	label := importSessionLabel(session, row.Info, row.Known)
	detail := importSessionDetail(session, row.Info, row.Known, a.importSortMode())
	indent := float32(40 + 16*row.Depth)
	ui.Row(c).FillWidth().Height(26).Padding(0, 0, 0, indent).MinWidth(0).Children(func() {
		logs := importRowSelection(row)
		a.importCheckbox(c, label, a.importSelectionState(logs), func() {
			a.importToggle(logs, a.importSelectionState(logs))
		})
		body := ui.Row(c).Grow(1).MinWidth(0).Gap(6).Padding(0, 6).AlignItems(ui.Center)
		if row.Children > 0 {
			chevron := "chevron-right-outline-regular"
			if !row.Collapsed {
				chevron = "chevron-down-outline-regular"
			}
			toggle := ui.ButtonBase(c).Key("import-children-"+session.ID).Size(14, 14).Center().Shrink(0).
				Label(officialText(c, "展开或收起子会话")).Cursor(ui.CursorPointer)
			toggle.Children(func() { glyph(c, chevron, 12).TextColor(c.Theme().TextMuted) })
			if toggle.Clicked() {
				a.toggleImportExpand(importChildrenKey(session.ID), nil)
			}
		}
		body.Children(func() {
			text := appText(c, label).FontSize(12.5).Grow(1).MinWidth(0).SingleLine()
			if row.Depth > 0 || row.Known && row.Info.Header.IsSubagent() {
				text.TextColor(c.Theme().TextMuted)
			}
			if row.Children > 0 {
				appText(c, fmt.Sprintf("%d", row.Children)).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			appText(c, detail).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		if body.Hovered() || body.FocusVisible() {
			body.Background(c.Theme().SurfaceHover)
		}
		a.importSessionHoverCard(c, body, workspaceKey, row)
	})
}

// importRow draws one home or workspace row: a checkbox, a disclosure chevron,
// a label and a count. The chevron area toggles expansion; the checkbox toggles
// selection, so the two gestures never fight. card, when set, hangs that row's
// hover card off it.
func (a *desktop) importRow(c *ui.Context, indent float32, logs []string, label, detail string, expanded bool, toggle func(), card func(ui.Element)) {
	state := a.importSelectionState(logs)
	ui.Row(c).FillWidth().Height(30).Padding(0, 0, 0, indent).MinWidth(0).Children(func() {
		a.importCheckbox(c, label, state, func() { a.importToggle(logs, state) })
		row := ui.ButtonBase(c).Row().Grow(1).MinWidth(0).Height(28).Padding(0, 6).Gap(6).Radius(6)
		if row.Hovered() {
			row.Background(c.Theme().SurfaceHover)
		}
		row.Children(func() {
			chevron := "chevron-right-outline-regular"
			if expanded {
				chevron = "chevron-down-outline-regular"
			}
			glyph(c, chevron, 12).TextColor(c.Theme().TextMuted)
			detailWidth, _ := c.MeasureText(0, ui.Span{Text: detail, Font: c.Theme().Font, Size: 12})
			short := importPathLabel(c, label, indent+68+detailWidth)
			appText(c, short).FontSize(13).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
			if short != label && card == nil {
				row.Tooltip(label)
			}
			appText(c, detail).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
		})
		if row.Clicked() {
			toggle()
		}
		if card != nil {
			card(row)
		}
	})
}

// importCheckbox draws a 14px box. The partial state keeps the fill at half
// opacity, so "some children are checked" reads at a glance.
func (a *desktop) importCheckbox(c *ui.Context, label string, state int, toggle func()) {
	button := ui.ButtonBase(c).Width(22).Height(22).Row().AlignItems(ui.Center).Disabled(a.importBusy).
		Role(ui.RoleCheckBox).Label(localizedText(c, "选择 ", "Select ") + label).Checked(state == 2)
	if state == 1 {
		button.Mixed()
	}
	button.Children(func() {
		box := ui.Row(c).Width(14).Height(14).Radius(4).Border(1, c.Theme().TextMuted)
		switch state {
		case 2:
			box.Background(c.Theme().Accent).BorderColor(c.Theme().Accent).Children(func() {
				glyph(c, "check-outline-regular", 10).TextColor(c.Theme().Background)
			})
		case 1:
			box.Background(c.Theme().Accent).BorderColor(c.Theme().Accent).Opacity(.45).Children(func() {
				glyph(c, "check-outline-regular", 10).TextColor(c.Theme().Background)
			})
		}
	})
	if button.Clicked() {
		toggle()
	}
}

// importFooterView shows the selection count, any explicit recovery choice and
// the import action. Missing source directories are never redirected silently.
func (a *desktop) importFooterView(c *ui.Context) {
	selected := len(a.importSelected)
	status := fmt.Sprintf(localizedText(c, "已选 %d 个会话", "%d sessions selected"), selected)
	outcome := a.importOutcome
	switch {
	case a.importBusy:
		status = localizedText(c, "正在导入…", "Importing…")
	case outcome != nil && outcome.empty && outcome.detached > 0:
		status = localizedText(c, "请一起选择所属主会话，子会话无法单独打开", "Select the parent conversation too. Child sessions cannot open independently.")
	case outcome != nil && outcome.empty:
		status = localizedText(c, "无法读取所选会话的工作区路径", "Cannot read the selected workspace paths")
	case outcome != nil && outcome.missingWorkspaces > 0:
		status = fmt.Sprintf(localizedText(c, "%d 个源工作区无法访问", "%d workspaces unavailable"), outcome.missingWorkspaces)
	case outcome != nil:
		status = fmt.Sprintf(localizedText(c, "已导入 %d 个会话", "Imported %d sessions"), outcome.copied)
		if outcome.skipped > 0 {
			status += fmt.Sprintf(localizedText(c, "，跳过 %d 个已有会话", ", %d already present"), outcome.skipped)
		}
		if outcome.children > 0 {
			status += fmt.Sprintf(localizedText(c, "，随附 %d 个子会话", ", %d child sessions included"), outcome.children)
		}
		if outcome.detached > 0 {
			status += fmt.Sprintf(localizedText(c, "，跳过 %d 个缺少父级的子会话", ", skipped %d child sessions without parents"), outcome.detached)
		}
		if outcome.attachments > 0 {
			status += fmt.Sprintf(localizedText(c, "，附件 %d", ", %d attachments"), outcome.attachments)
		}
		if outcome.unresolved > 0 {
			status += fmt.Sprintf(localizedText(c, "，%d 条记录信息不完整", ", %d incomplete records"), outcome.unresolved)
		}
		if outcome.unregistered > 0 {
			status += fmt.Sprintf(localizedText(c, "，%d 个项目未能登记", ", %d projects not registered"), outcome.unregistered)
		}
		if outcome.failure != "" {
			problem := outcome.failure
			if outcome.missing > 0 {
				problem = fmt.Sprintf(localizedText(c, "缺少 %d 个附件。请选择包含原附件的数据目录后重试。", "%d attachments missing. Retry with the original data folder."), outcome.missing)
			}
			appText(c, problem).FontSize(13).TextColor(c.Theme().Danger).Role(ui.RoleAlert).FillWidth().Wrap().MaxLines(3).Tooltip(outcome.failure)
		}
	}
	if a.importRecovery != nil {
		choiceLabel := localizedText(c, "将缺失工作区的会话导入到当前工作区", "Move affected sessions to this workspace")
		destination := a.importRecovery.destination
		choice := ui.ButtonBase(c).Row().FillWidth().Height(50).Padding(0, 8).Gap(8).Radius(6).AlignItems(ui.Center).
			Role(ui.RoleCheckBox).Checked(a.importRecovery.confirmed).Label(choiceLabel).Tooltip(destination).Cursor(ui.CursorPointer)
		if choice.Hovered() {
			choice.Background(c.Theme().SurfaceHover)
		}
		choice.Children(func() {
			box := ui.Row(c).Width(15).Height(15).Radius(4).Border(1, c.Theme().TextMuted)
			if a.importRecovery.confirmed {
				box.Background(c.Theme().Accent).BorderColor(c.Theme().Accent).Children(func() { glyph(c, "check-outline-regular", 10).TextColor(c.Theme().Background) })
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				appText(c, choiceLabel).FontSize(13).FillWidth().SingleLine()
				appText(c, importPathLabel(c, destination, 44)).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().SingleLine()
			})
		})
		if choice.Clicked() && !a.importBusy {
			a.importRecovery.confirmed = !a.importRecovery.confirmed
		}
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		appText(c, status).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).Wrap().MaxLines(3).Tooltip(status)
		cancel := ui.ButtonBase(c).Height(28).Padding(0, 12).Radius(8).Label(officialText(c, "取消")).Cursor(ui.CursorPointer).Disabled(a.importBusy).
			Border(0.5, officialBorderL1(c.Theme().Dark))
		cancel.Children(func() { appText(c, officialText(c, "取消")).FontSize(12.5) })
		if cancel.Clicked() && !a.importBusy {
			a.importOpen = false
			a.importRecovery = nil
		}
		buttonLabel := officialText(c, "导入")
		needsConsent := a.importRecovery != nil
		if needsConsent {
			buttonLabel = localizedText(c, "导入到当前工作区", "Import here")
		}
		apply := ui.ButtonBase(c).Height(28).Padding(0, 14).Radius(8).Label(buttonLabel)
		apply.Background(c.Theme().Accent).Disabled(selected == 0 || a.importBusy || needsConsent && !a.importRecovery.confirmed)
		apply.Children(func() { appText(c, buttonLabel).FontSize(12.5).TextColor(c.Theme().Background).SingleLine() })
		if apply.Clicked() && selected > 0 && !a.importBusy && (!needsConsent || a.importRecovery.confirmed) {
			a.runImport()
		}
	})
}

// importPick is one ticked session with whatever the picker already knows about
// it. A home can be ticked without its workspaces ever being expanded, so the
// info is often absent and resolved off the UI thread at import time.
type importPick struct {
	home    string
	session importer.Session
	info    importer.SessionInfo
	known   bool
}

// importPicks snapshots exactly the checked rows on the UI thread. A parent
// checkbox can select its subtree, but a child unchecked afterward must stay
// excluded; the import worker never expands the user's selection again.
func (a *desktop) importPicks() []importPick {
	var picks []importPick
	for _, home := range a.importHomes {
		for _, workspace := range home.Workspaces {
			infos := a.importInfos[importWorkspaceKey(home.Path, workspace.Key)]
			for _, session := range workspace.Sessions {
				if !a.importSelected[session.Log] {
					continue
				}
				pick := importPick{home: home.Path, session: session}
				if info, ok := infos[session.Log]; ok {
					pick.info = info
					pick.known = true
				}
				picks = append(picks, pick)
			}
		}
	}
	return picks
}

// resolveImportPicks turns the selection into copy items. A header the picker
// has not read yet is read here, so selecting a home does not silently drop the
// sessions inside workspaces nobody expanded. A session without a cwd cannot be
// placed and is counted instead. Parent and child rows use their own headers
// and remain independently selectable.
func resolveImportPicks(ctx context.Context, picks []importPick, reader importer.InfoReader) (items []importer.Item, unresolved int) {
	var missing []string
	for _, pick := range picks {
		if !pick.known {
			missing = append(missing, pick.session.Log)
		}
	}
	loaded := make(map[string]importer.SessionInfo, len(missing))
	if len(missing) > 0 {
		// Resolving a pick needs the header only: reading titles for a whole
		// home would scan half a megabyte per session just to place a file.
		if batch, ok := reader.(interface {
			ReadHeaders(context.Context, []string) (map[string]importer.Header, error)
		}); ok {
			if headers, err := batch.ReadHeaders(ctx, missing); err == nil {
				for logPath, header := range headers {
					loaded[logPath] = importer.SessionInfo{Header: header}
				}
			}
		} else {
			for _, logPath := range missing {
				info, err := reader.ReadSessionInfo(ctx, logPath)
				if err != nil {
					continue
				}
				loaded[logPath] = info
			}
		}
	}

	for _, pick := range picks {
		info, ok := pick.info, pick.known
		if !ok {
			info, ok = loaded[pick.session.Log]
		}
		if !ok {
			unresolved++
			continue
		}
		if strings.TrimSpace(info.Header.CWD) == "" || info.Header.ID != "" && info.Header.ID != pick.session.ID {
			unresolved++
			continue
		}
		parent := strings.TrimSpace(info.Header.Parent)
		if info.Header.IsSubagent() && parent == "" {
			unresolved++
			continue
		}
		items = append(items, importer.Item{Home: pick.home, CWD: info.Header.CWD, Session: pick.session, ParentSession: parent})
	}
	return items, unresolved
}

type importRecovery struct {
	items       []importer.Item
	destination string
	unresolved  int
	missing     map[string]bool
	confirmed   bool
}

// importOutcome is the last import's result, kept as numbers so the footer can
// format it in the reader's language instead of storing a sentence.
type importOutcome struct {
	children, detached                                int
	failure                                           string
	copied, skipped, attachments, missing, unresolved int
	missingWorkspaces                                 int
	unregistered                                      int
	empty                                             bool
}

// runImport resolves the frozen selection, then refuses to silently redirect a
// Session whose original workspace is gone. The user can explicitly choose the
// current workspace in the picker and retry the unchanged selection.
func (a *desktop) runImport() {
	if a.importBusy || a.importRecovery != nil && !a.importRecovery.confirmed {
		return
	}
	picks := a.importPicks()
	if len(picks) == 0 {
		a.importOutcome = &importOutcome{empty: true}
		return
	}
	current, recovery := a.project.Path, a.importRecovery
	a.importBusy, a.importOutcome, a.importRecovery = true, nil, nil
	ctx, cancel := context.WithTimeout(a.appContext(), 2*time.Minute)
	go func() {
		defer cancel()
		var items []importer.Item
		var unresolved int
		if recovery == nil {
			items, unresolved = resolveImportPicks(ctx, picks, importer.LogHeaders{})
		} else {
			items = append([]importer.Item(nil), recovery.items...)
			unresolved = recovery.unresolved
		}
		// Resolve each original path once per attempt. An approval covers only
		// the missing directories and exact destination shown in the picker.
		resolved := make(map[string]string)
		missing := make(map[string]bool)
		approved := recovery != nil
		for i := range items {
			if ctx.Err() != nil {
				break
			}
			item := &items[i]
			key := importHomeKey(item.CWD)
			cwd, checked := resolved[key]
			if !checked {
				cwd, _ = canonicalImportWorkspace(item.CWD)
				resolved[key] = cwd
			}
			item.TargetCWD = ""
			if cwd == "" {
				missing[key] = true
				approved = approved && recovery.missing[key]
			} else if item.CWD != cwd {
				item.TargetCWD = cwd
			}
		}
		var destination string
		if len(missing) > 0 {
			destination, _ = canonicalImportWorkspace(current)
			approved = approved && destination == recovery.destination
		}
		timedOut := ctx.Err() != nil
		a.updateRuntimeUI(func() {
			a.importBusy = false
			outcome := &importOutcome{unresolved: unresolved}
			a.importOutcome = outcome
			switch {
			case timedOut:
				outcome.failure = "读取所选会话超时或已取消。"
			case len(items) == 0:
				outcome.empty = true
			case len(missing) > 0 && (destination == "" || a.project.Path != current):
				outcome.failure = "当前工作区已变更或无法访问，请重新选择后导入。"
			case len(missing) > 0 && !approved:
				a.importRecovery = &importRecovery{items: items, destination: destination, missing: missing, unresolved: unresolved}
				outcome.missingWorkspaces = len(missing)
			default:
				for i := range items {
					if missing[importHomeKey(items[i].CWD)] {
						items[i].TargetCWD = destination
					}
				}
				a.importBusy, a.importOutcome = true, nil
				a.performImport(items, unresolved)
			}
		})
	}()
}

// canonicalImportWorkspace confirms that a recorded CWD is a real directory
// and resolves aliases before it is used as either a storage key or route.
func canonicalImportWorkspace(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	absolute, err := filepath.Abs(resolved)
	if err != nil {
		return "", false
	}
	return filepath.Clean(absolute), true
}

// performImport copies each CWD group to its configured DSH home. It only
// registers projects and restores archived state for sessions Copy actually
// completed, so a failed or unattempted tail cannot masquerade as imported.
func (a *desktop) performImport(items []importer.Item, unresolved int) {
	ctx, store := a.appContext(), a.store
	go func() {
		byCWD := map[string][]importer.Item{}
		var order []string
		for _, item := range items {
			cwd := item.CWD
			if item.TargetCWD != "" {
				cwd = item.TargetCWD
			}
			if _, exists := byCWD[cwd]; !exists {
				order = append(order, cwd)
			}
			byCWD[cwd] = append(byCWD[cwd], item)
		}
		var total importer.Result
		detached := 0
		var failure string
		var registered, visibleIDs []string
		unregistered := 0
		for _, cwd := range order {
			target := a.workspaceHome(cwd)
			list := connectedImportItems(ctx, byCWD[cwd], target, cwd)
			detached += len(byCWD[cwd]) - len(list)
			if len(list) == 0 {
				continue
			}
			if err := dsh.EnsureIsolatedHome(target); err != nil {
				failure = err.Error()
				break
			}
			result, err := importer.Copy(ctx, list, target)
			total.Copied += result.Copied - result.CopiedChildren
			total.Skipped += result.Skipped - result.SkippedChildren
			total.CopiedChildren += result.CopiedChildren
			total.Attachments += result.Attachments
			total.MissingAttachments += result.MissingAttachments
			// Copy stops at the first failure. Only the successful prefix can
			// be registered, including sessions repaired during a retry.
			if n := result.Copied + result.Skipped; n > 0 {
				if store == nil {
					unregistered++
				} else if project, registerErr := store.Add(cwd); registerErr != nil {
					unregistered++
				} else {
					registered = append(registered, project.Path)
					for _, item := range list[:n] {
						if item.ParentSession == "" {
							visibleIDs = append(visibleIDs, item.ID)
						}
					}
				}
			}
			if err != nil {
				failure = err.Error()
				break
			}
		}
		a.updateRuntimeUI(func() {
			a.importBusy = false
			if store != nil {
				a.projects = store.Snapshot().Projects
			}
			a.restoreImportedSessions(visibleIDs)
			// Invalidate even cached empty previews. The sidebar will read the
			// newly published rows for each inactive workspace on its next frame.
			for _, path := range registered {
				if !strings.EqualFold(path, a.project.Path) {
					delete(a.workspaceSessions, path)
				}
			}
			switch {
			case a.window == nil:
			case failure == "" && unregistered == 0 && unresolved == 0 && len(registered) == 1 && !strings.EqualFold(filepath.Clean(registered[0]), filepath.Clean(a.project.Path)):
				a.selectProject(registered[0])
			default:
				for _, path := range registered {
					if strings.EqualFold(filepath.Clean(path), filepath.Clean(a.project.Path)) {
						a.refreshSessionList()
						break
					}
				}
			}
			a.importOutcome = &importOutcome{
				children: total.CopiedChildren, detached: detached,
				empty:   detached > 0 && detached == len(items),
				failure: failure, copied: total.Copied, skipped: total.Skipped,
				attachments: total.Attachments, missing: total.MissingAttachments,
				unresolved: unresolved, unregistered: unregistered,
			}
		})
	}()
}

// restoreImportedSessions clears the archived flag of every session an import
// just brought in. The sidebar draws no archived row, so an imported session
// that was archived here — or that arrived with its flag set from this app's own
// state file — otherwise stays invisible and reads as a failed import.
func (a *desktop) restoreImportedSessions(ids []string) {
	a.loadSessionState()
	restored := false
	for _, id := range ids {
		if id == "" {
			continue
		}
		if a.archivedSessions[id] {
			delete(a.archivedSessions, id)
			restored = true
		}
	}
	if restored {
		a.saveSessionState()
	}
}

// boolState turns the current membership into the state importToggle expects.
func boolState(selected bool) int {
	if selected {
		return 2
	}
	return 0
}
