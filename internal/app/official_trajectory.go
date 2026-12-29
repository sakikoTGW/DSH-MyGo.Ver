package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The trajectory view follows the official ui-trajectory client: a toolbar over
// a turn-aware event ledger, an overview timeline that selects a Turn, and a
// local inspector for the selected record. Durable envelopes are retained in a
// separate log so request facts and superseded surface records survive the chat
// projection; live rows continue to use the conversation stream.
const (
	trajectoryToolbarHeight   = float32(40)
	trajectoryTimelineHeight  = float32(34)
	trajectoryTableHeadHeight = float32(28)
	trajectoryTurnHeight      = float32(32)
	trajectoryRowHeight       = float32(30)
	trajectoryInspectorWidth  = float32(320)
	trajectoryInlineMaxHeight = float32(180)
	trajectoryTimeWidth       = float32(64)
	trajectoryKindWidth       = float32(44)
	trajectoryTurnWidth       = float32(72)
	trajectoryTokensWidth     = float32(78)
	trajectoryDurationWidth   = float32(52)
	trajectoryColumnGap       = float32(8)
	trajectoryPagePad         = float32(12)
)

// trajectoryViewState is the view's own state: the live search, the two fold
// controls and the inspector selection. It lives on the root element with
// ui.Local so the developer view needs no desktop fields and forgets all of it
// when the tab is left.
type trajectoryViewState struct {
	session       string
	query         string
	hideReasoning bool
	hideTools     bool
	selected      string
	expanded      map[string]bool
	list          ui.ListState
	scrollGroup   int
	scrollPending bool

	// Timeline interaction: viewport zoom, drag focus range, pan and hover.
	timelineDuration    bool
	timelineHandle      ui.Handle
	timelineActualTime  bool
	timeUnix            bool
	selectedRequest     string
	requestOffset       string
	requestError        string
	inspectorTab        string
	trees               map[string]*trajectoryTreeState
	collapsedTurns      map[int]bool
	collapsedCalls      map[string]bool
	timelineZoomStart   float64
	timelineZoomEnd     float64
	timelineFocusStart  float64
	timelineFocusEnd    float64
	timelineFocusSet    bool
	timelineFocusKeys   map[string]bool
	timelineDrag        bool
	timelineDragAnchor  float64
	timelineDragCurrent float64
	timelineDragAnchorX float32
	timelinePan         bool
	timelinePanAnchorX  float32
	timelinePanStart    float64
	timelineHover       float64
	timelineHoverOn     bool
}

// trajectoryEvent is one transcript row in its Turn.
type trajectoryEvent struct {
	message transcriptMessage
	turn    int
	step    int
	index   int
	seq, at int64
	raw     []json.RawMessage
	request *trajectoryRequestRecord
}

// trajectoryGroup is one Turn's slice of the transcript, or the rows whose
// Turn the loaded window does not know (turn -1, the official "between turns"
// section).
type trajectoryGroup struct {
	turn       int
	events     []trajectoryEvent
	elapsed    int64
	hasElapsed bool
	usage      turnTokenUsage
	hasUsage   bool
}

// trajectoryDisplayRow is one line of the virtualized ledger: a sticky Turn
// header or an event.
type trajectoryDisplayRow struct {
	key             string
	header          bool
	group           int
	count           int
	event           trajectoryEvent
	hasEvent        bool
	requestBoundary bool
	toolDepth       int
	parentCallID    string
	subcallNames    []string
}

// trajectoryView is the developer-only Trajectory tab. It replaces the
// placeholder that replayed the conversation: the same transcript is grouped by
// Turn, drawn as an event table, and inspected through the local panel below.
func (a *desktop) trajectoryView(c *ui.Context) {
	a.ensureTrajectorySession()
	root := ui.Column(c.Key("trajectory-view")).Fill().MinHeight(0).AlignItems(ui.Stretch)
	state := ui.Local(root, "trajectory-state", func() trajectoryViewState {
		return trajectoryViewState{scrollGroup: -1, expanded: make(map[string]bool)}
	})
	if state.session != a.sessionID {
		*state = trajectoryViewState{session: a.sessionID, scrollGroup: -1, expanded: map[string]bool{}}
	}
	groups := a.trajectoryGroups()
	rows, foldedReasoning, foldedTools := trajectoryRows(groups, state)
	root.Children(func() {
		a.trajectoryToolbar(c, state, groups, root.Bounds().W)
		a.trajectoryRequestNavigation(c, state, groups)
		if (state.hideReasoning || state.hideTools) && strings.TrimSpace(state.query) == "" {
			a.trajectoryFoldNote(c, state, foldedReasoning, foldedTools)
		}
		if a.trajectoryEventCount() == 0 {
			a.trajectoryEmptyState(c, officialStreamText(c, "轨迹为空", "Trajectory is empty"),
				officialStreamText(c, "当前会话还没有事件。", "This Session has no events yet."), "", nil)
			return
		}
		if len(rows) == 0 {
			switch {
			case strings.TrimSpace(state.query) != "":
				a.trajectoryEmptyState(c, officialText(c, "无结果"),
					fmt.Sprintf(officialStreamText(c, "没有匹配「%s」的事件。", "No events match \"%s\"."), state.query),
					officialText(c, "清除搜索"), func() { state.query = "" })
			case state.hideReasoning || state.hideTools:
				a.trajectoryEmptyState(c, officialStreamText(c, "没有可显示的事件", "Nothing to show"),
					officialStreamText(c, "思考与工具行已折叠。", "Reasoning and tool rows are folded."),
					officialStreamText(c, "展开全部", "Expand all"), func() {
						state.hideReasoning, state.hideTools = false, false
					})
			default:
				a.trajectoryEmptyState(c, officialStreamText(c, "轨迹为空", "Trajectory is empty"),
					officialStreamText(c, "当前会话还没有事件。", "This Session has no events yet."), "", nil)
			}
			return
		}

		if state.selected != "" && !trajectoryHasEventRow(rows, state.selected) {
			state.selected = ""
		}
		var selected *trajectoryDisplayRow
		for i := range rows {
			if rows[i].hasEvent && (rows[i].key == state.selected || (state.selectedRequest != "" && rows[i].event.request != nil && rows[i].event.request.key == state.selectedRequest)) {
				selected = &rows[i]
				break
			}
		}

		a.trajectoryTimelineInteractive(c, state, groups, rows)
		if state.scrollPending {
			for i := range rows {
				if rows[i].header && rows[i].group == state.scrollGroup {
					state.list.ScrollTo(i, ui.Start)
					break
				}
			}
			state.scrollPending = false
		}
		// A tool row's "view trajectory" action locates that exact record,
		// selects it and keeps the request until the row exists: a row still
		// loading must not lose the locate (official TrajectoryTable:2494-2531).
		if a.trajectoryFocus != "" {
			for i := range rows {
				if !rows[i].hasEvent || rows[i].event.message.ID != a.trajectoryFocus {
					continue
				}
				state.selected = rows[i].key
				state.list.ScrollTo(i, ui.Center)
				a.trajectoryFocus = ""
				break
			}
		}

		state.list.Key = func(i int) any { return rows[i].key }
		state.list.Header = func(i int) bool { return rows[i].header }
		state.list.Label = func(i int) string { return trajectoryRowLabel(a, c, groups, rows[i]) }
		// The ledger opens at its tail and follows appended records, pausing
		// while the reader scrolls up (official TrajectoryTable:2600-2668).
		state.list.FollowEnd = true

		ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				a.trajectoryTableHead(c)
				ui.List(c, &state.list, len(rows), func(i int) {
					a.trajectoryRowView(c, state, groups, rows[i])
				}).Grow(1).MinHeight(0).FillWidth().Label(officialStreamText(c, "轨迹事件", "Trajectory events"))
			})
			if selected != nil {
				a.trajectoryInspector(c, state, groups, *selected)
			}
		})
	})
}

// trajectoryGroups folds the loaded durable ledger and live display rows into
// Turn sections. Rows without a loaded Turn stay between turns.
func (a *desktop) trajectoryGroups() []trajectoryGroup {
	groups := trajectorySections(a.trajectorySourceEvents())
	for i := range groups {
		if groups[i].turn <= 0 {
			continue
		}
		groups[i].elapsed, groups[i].hasElapsed = a.sessionMeta.turnElapsedMs(groups[i].turn)
		groups[i].usage, groups[i].hasUsage = a.sessionMeta.turnUsage(groups[i].turn)
	}
	return groups
}

// trajectoryRows computes search matches over the complete ledger first. Active
// search bypasses kind, parent-call and Turn folding; clearing it restores those
// independent disclosure states. Without a query, fold counts report only rows
// actually removed by the kind controls.
func trajectoryRows(groups []trajectoryGroup, state *trajectoryViewState) ([]trajectoryDisplayRow, int, int) {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(state.query)))
	searching := len(terms) > 0
	hierarchy := trajectoryToolHierarchies(groups)
	var rows []trajectoryDisplayRow
	foldedReasoning, foldedTools := 0, 0
	seenRequests := map[string]bool{}
	for groupIndex := range groups {
		group := groups[groupIndex]
		visible := make([]trajectoryDisplayRow, 0, len(group.events))
		for _, event := range group.events {
			message := event.message
			if !trajectoryMatches(message, terms) {
				continue
			}
			if !searching {
				if state.hideReasoning && trajectoryReasoningRow(message) {
					foldedReasoning++
					continue
				}
				if state.hideTools && trajectoryToolRow(message) {
					foldedTools++
					continue
				}
			}
			info := hierarchy[message.Tool]
			if !searching && trajectoryToolAncestorCollapsed(info, state) {
				continue
			}
			visible = append(visible, trajectoryDisplayRow{
				key: trajectoryEventKey(event), group: groupIndex, event: event, hasEvent: true,
				toolDepth: info.depth, parentCallID: info.parent, subcallNames: info.descendants,
			})
		}
		if len(visible) == 0 {
			continue
		}
		key := "turn:" + strconv.Itoa(group.turn)
		if groupIndex > 0 {
			key += ":" + strconv.Itoa(groupIndex)
		}
		rows = append(rows, trajectoryDisplayRow{key: key, header: true, group: groupIndex, count: len(visible)})
		if !searching && state.collapsedTurns[group.turn] {
			continue
		}
		for _, row := range visible {
			request := row.event.request
			row.requestBoundary = request != nil && !seenRequests[request.key]
			if row.requestBoundary {
				seenRequests[request.key] = true
			}
			rows = append(rows, row)
		}
	}
	return rows, foldedReasoning, foldedTools
}

// trajectoryMatches is TrajectorySearchIndex.search: every term must appear in
// the row's searchable text. The empty query matches everything, as an
// unsearched ledger shows every record.
func trajectoryMatches(message transcriptMessage, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	var text strings.Builder
	text.WriteString(message.Text)
	text.WriteByte('\n')
	text.WriteString(message.Label)
	text.WriteByte('\n')
	text.WriteString(message.Kind)
	text.WriteByte('\n')
	text.WriteString(message.Role)
	for _, att := range message.Attachments {
		for _, value := range []string{att.Name, att.MediaType, att.ID} {
			text.WriteByte('\n')
			text.WriteString(value)
		}
	}
	if tool := message.Tool; tool != nil {
		for _, value := range []string{tool.Name, tool.CallID, tool.ParentCallID, tool.Status, tool.Summary, tool.Detail, tool.Path} {
			text.WriteByte('\n')
			text.WriteString(value)
		}
		text.WriteByte('\n')
		text.Write(tool.Args)
		text.WriteByte('\n')
		text.Write(tool.Result)
	}
	haystack := strings.ToLower(text.String())
	for _, term := range terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func trajectoryReasoningRow(message transcriptMessage) bool {
	return message.Kind == "reasoning"
}

func trajectoryToolRow(message transcriptMessage) bool {
	return message.Tool != nil || message.Role == "tool" || message.Kind == "tool"
}

func trajectoryHasEventRow(rows []trajectoryDisplayRow, key string) bool {
	for _, row := range rows {
		if row.hasEvent && row.key == key {
			return true
		}
	}
	return false
}

// trajectoryToolbar is TrajectoryToolbar: the title, the fold controls, the
// live search, and the honest note that this build has one loaded window. The
// official toolbar also has a recorded-duration switch; here the timeline uses
// recorded Turn durations whenever sessionMeta has both boundaries.
func (a *desktop) trajectoryToolbar(c *ui.Context, state *trajectoryViewState, groups []trajectoryGroup, width float32) {
	reasoning, tools := 0, 0
	for _, group := range groups {
		for _, event := range group.events {
			switch {
			case trajectoryReasoningRow(event.message):
				reasoning++
			case trajectoryToolRow(event.message):
				tools++
			}
		}
	}
	// Use the actual pane width. A sidebar or inspector can make the available
	// space much smaller than the native window.
	compact := width < 760
	summary := func() {
		if !compact {
			appText(c, officialText(c, "轨迹")).FontSize(13).FixedLineHeight(24).FontWeight(500).Shrink(0)
		}
		if width >= 450 || !a.trajectoryLoading && !a.trajectoryHasMore {
			small(c, fmt.Sprintf("%d %s · %d %s", len(groups), officialStreamText(c, "轮", "turns"),
				a.trajectoryEventCount(), officialStreamText(c, "条", "events"))).FontSize(11).SingleLine().MinWidth(0)
		}
		if a.trajectoryLoading {
			small(c, localizedText(c, "正在加载更早的历史…", "Loading earlier history…")).FontSize(11).SingleLine().MinWidth(0)
		} else if a.trajectoryHasMore {
			label := localizedText(c, "加载更早", "Load earlier")
			load := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).Shrink(0).
				Label(label).Tooltip(localizedText(c, "加载更早的历史", "Load earlier history")).
				Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
			if load.Hovered() {
				load.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			load.Children(func() {
				appText(c, label).FontSize(12).FixedLineHeight(24)
			})
			if load.Clicked() {
				a.loadOlderTrajectory()
			}
		}
		ui.Spacer(c)
	}
	controls := func() {
		modeLabel := officialStreamText(c, "等宽", "Equal")
		modeTip := officialStreamText(c, "按操作序号等宽显示", "Equal operation sequence")
		if state.timelineDuration {
			modeLabel = officialStreamText(c, "耗时", "Duration")
			modeTip = officialStreamText(c, "按记录时间显示", "Recorded time")
		}
		mode := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).Shrink(0).Label(modeLabel).
			Tooltip(modeTip).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if state.timelineDuration {
			mode.Background(c.Theme().Accent.Alpha(.12)).TextColor(c.Theme().Accent)
		} else if mode.Hovered() {
			mode.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		mode.Children(func() {
			appText(c, modeLabel).FontSize(12).FixedLineHeight(24)
		})
		if mode.Clicked() {
			state.timelineDuration = !state.timelineDuration
			state.timelineZoomStart, state.timelineZoomEnd = 0, 0
			c.Invalidate()
		}

		if a.trajectoryFoldToggle(c, officialText(c, "思考"), reasoning, state.hideReasoning,
			officialStreamText(c, "收起思考", "Fold reasoning"), officialStreamText(c, "展开思考", "Unfold reasoning")) {
			state.hideReasoning = !state.hideReasoning
		}
		if a.trajectoryFoldToggle(c, officialStreamText(c, "工具", "Tools"), tools, state.hideTools,
			officialStreamText(c, "收起工具", "Fold tool rows"), officialStreamText(c, "展开工具", "Unfold tool rows")) {
			state.hideTools = !state.hideTools
		}
		allCollapsed := state.hideReasoning && state.hideTools
		allLabel := officialStreamText(c, "收起全部", "Collapse all")
		if allCollapsed {
			allLabel = officialStreamText(c, "展开全部", "Expand all")
		}
		all := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).Shrink(0).Label(allLabel).
			Tooltip(allLabel).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if all.Hovered() {
			all.TextColor(c.Theme().Text).Background(c.Theme().SurfaceHover)
		}
		all.Children(func() {
			appText(c, allLabel).FontSize(12).FixedLineHeight(24).TextColor(c.Theme().TextMuted)
		})
		if all.Clicked() {
			state.hideReasoning, state.hideTools = !allCollapsed, !allCollapsed
		}
	}
	search := func() {
		if strings.TrimSpace(state.query) != "" {
			clear := iconButton(c, "close-outline-regular", localizedText(c, "清除搜索", "Clear search"))
			clear.Size(24, 24)
			if clear.Clicked() {
				state.query = ""
			}
		}
		glyph(c, "search-outline-regular", 12).TextColor(c.Theme().TextMuted)
		ui.TextInput(c.Key("trajectory-search"), &state.query).
			Label(localizedText(c, "搜索轨迹", "Search trajectory")).Placeholder(localizedText(c, "搜索", "Search")).
			Width(164).Height(26).FontSize(12).Radius(6).MinWidth(84).Shrink(1)
	}
	ui.Column(c).FillWidth().Shrink(0).Padding(0, trajectoryPagePad).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		ui.Row(c).FillWidth().Height(trajectoryToolbarHeight).Gap(trajectoryColumnGap).AlignItems(ui.Center).Children(func() {
			summary()
			if !compact {
				controls()
			}
			search()
		})
		if compact {
			ui.Row(c).Wrap().FillWidth().Gap(trajectoryColumnGap).AlignItems(ui.Center).Padding(0, 0, 6).Children(controls)
		}
		if a.trajectoryError != "" {
			small(c, a.trajectoryError).FillWidth().FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger).
				Wrap().MaxLines(2).Tooltip(a.trajectoryError).Role(ui.RoleAlert)
		}
	})
}

// trajectoryFoldToggle draws one pressed fold button. Its child label carries
// the count; the accessible name stays the plain kind name so assistive
// technology and the tests can find it exactly.
func (a *desktop) trajectoryFoldToggle(c *ui.Context, label string, count int, pressed bool, pressedTooltip, idleTooltip string) bool {
	tip := idleTooltip
	if pressed {
		tip = pressedTooltip
	}
	button := ui.ButtonBase(c).Row().Height(24).Padding(0, 8).Gap(4).Radius(6).Shrink(0).
		Label(label).Tooltip(tip).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	if pressed {
		button.Background(c.Theme().Accent.Alpha(.12)).TextColor(c.Theme().Accent)
	}
	if button.Hovered() && !pressed {
		button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
	}
	button.Children(func() {
		color := c.Theme().TextMuted
		if pressed {
			color = c.Theme().Accent
		}
		appText(c, label).FontSize(12).FixedLineHeight(24).TextColor(color).Shrink(0)
		if count > 0 {
			appText(c, strconv.Itoa(count)).FontSize(11).FixedLineHeight(24).TextColor(c.Theme().TextMuted).Shrink(0)
		}
	})
	return button.Clicked()
}

// trajectoryFoldNote reports what the two fold controls removed from the table,
// so a folded reasoning or tool section never reads as a missing event.
func (a *desktop) trajectoryFoldNote(c *ui.Context, state *trajectoryViewState, foldedReasoning, foldedTools int) {
	parts := make([]string, 0, 2)
	english := officialLanguageID(c.Locale()) == "en"
	if state.hideReasoning {
		if english {
			parts = append(parts, fmt.Sprintf("%d reasoning", foldedReasoning))
		} else {
			parts = append(parts, fmt.Sprintf("%d 条%s", foldedReasoning, officialText(c, "思考")))
		}
	}
	if state.hideTools {
		if english {
			parts = append(parts, fmt.Sprintf("%d tool", foldedTools))
		} else {
			parts = append(parts, fmt.Sprintf("%d 条%s", foldedTools, officialStreamText(c, "工具", "Tools")))
		}
	}
	prefix := "已折叠 "
	if english {
		prefix = "Folded "
	}
	ui.Row(c).FillWidth().Shrink(0).Height(26).Padding(0, trajectoryPagePad).Gap(6).
		AlignItems(ui.Center).Background(c.Theme().Surface.Alpha(.5)).Children(func() {
		glyph(c, "chevron-right-outline-regular", 12).TextColor(c.Theme().TextMuted)
		appText(c, prefix+strings.Join(parts, " · ")).
			FontSize(11).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
	})
}

// trajectoryTimeline is the overview track above the ledger: one segment per
// visible Turn, its flex weight the Turn's recorded duration (equal weights
// when no Turn in the loaded window has both boundaries). A click selects the
// Turn's first event and asks the list to scroll to its header, using the
// list's own ScrollTo rather than a private scrolling implementation.
func (a *desktop) trajectoryTimeline(c *ui.Context, state *trajectoryViewState, groups []trajectoryGroup, rows []trajectoryDisplayRow) {
	var headers []trajectoryDisplayRow
	for _, row := range rows {
		if row.header {
			headers = append(headers, row)
		}
	}
	if len(headers) == 0 {
		return
	}
	known := 0
	for _, header := range headers {
		if groups[header.group].hasElapsed {
			known++
		}
	}
	// The official timeline switches to equal widths when the loaded window
	// cannot time every Turn: one missing boundary must not leave the rest of
	// the track pretending to be a complete duration scale.
	equalWeights := known != len(headers)
	selectedGroup := -1
	for _, row := range rows {
		if row.hasEvent && row.key == state.selected {
			selectedGroup = row.group
			break
		}
	}
	bar := ui.Row(c).FillWidth().Shrink(0).Height(trajectoryTimelineHeight).
		Padding(0, trajectoryPagePad).Gap(2).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border)
	bar.Children(func() {
		appText(c, officialText(c, "轮次")).FontSize(11).FixedLineHeight(18).
			TextColor(c.Theme().TextMuted).Width(28).Shrink(0)
		for _, header := range headers {
			group := groups[header.group]
			weight := float32(1)
			if !equalWeights && group.hasElapsed {
				weight = float32(max(int64(1000), group.elapsed)) / 1000
			}
			if weight < .5 {
				weight = .5
			}
			text := "—"
			if group.turn > 0 {
				text = strconv.Itoa(group.turn)
			}
			description := trajectoryTurnLabel(c, group.turn) + " · " +
				fmt.Sprintf(officialStreamText(c, "%d 条", "%d events"), header.count)
			if group.hasElapsed {
				description += " · " + durationCompact(float64(group.elapsed))
			}
			segment := ui.ButtonBase(c).Row().Grow(weight).MinWidth(4).Height(18).Center().Radius(4).
				Background(c.Theme().Surface.Alpha(.6)).Label(description).Tooltip(description).Cursor(ui.CursorPointer)
			color := c.Theme().TextMuted
			if selectedGroup == header.group {
				segment.Background(c.Theme().Accent.Alpha(.18)).Border(.5, c.Theme().Accent)
				color = c.Theme().Text
			} else if segment.Hovered() {
				segment.Background(c.Theme().SurfacePressed)
				color = c.Theme().Text
			}
			segment.Children(func() {
				appText(c, text).FontSize(10).FixedLineHeight(18).TextColor(color).SingleLine()
			})
			if segment.Clicked() {
				state.scrollGroup = header.group
				state.scrollPending = true
				for _, candidate := range rows {
					if candidate.header && candidate.group == header.group {
						continue
					}
					if candidate.group == header.group && candidate.hasEvent {
						state.selected = candidate.key
						if candidate.event.message.Tool != nil {
							state.expanded[candidate.key] = true
						}
						break
					}
				}
			}
		}
	})
}

// trajectoryTableHead is the ledger's fixed column header. It sits outside the
// list so it costs no sticky layer; the Turn headers inside the list stay put
// through ListState.Header.
func (a *desktop) trajectoryTableHead(c *ui.Context) {
	ui.Row(c).FillWidth().Shrink(0).Height(trajectoryTableHeadHeight).
		Padding(0, trajectoryPagePad).Gap(trajectoryColumnGap).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		trajectoryHeadCell(c, officialText(c, "时间"), trajectoryTimeWidth, false, false)
		trajectoryHeadCell(c, officialText(c, "类型"), trajectoryKindWidth, false, false)
		trajectoryHeadCell(c, officialStreamText(c, "轮次/步骤", "Turn/Step"), trajectoryTurnWidth, false, false)
		trajectoryHeadCell(c, officialStreamText(c, "事件", "Event"), 0, true, false)
		trajectoryHeadCell(c, "Token", trajectoryTokensWidth, false, true)
		trajectoryHeadCell(c, officialText(c, "时长"), trajectoryDurationWidth, false, true)
	})
}

func trajectoryHeadCell(c *ui.Context, label string, width float32, grow, alignEnd bool) {
	cell := appText(c, label).FontSize(11).FixedLineHeight(trajectoryTableHeadHeight).
		TextColor(c.Theme().TextMuted).Shrink(0)
	if grow {
		cell.Grow(1).MinWidth(0)
		return
	}
	cell.Width(width)
	if alignEnd {
		cell.TextAlign(ui.End)
	} else {
		cell.TextAlign(ui.Start)
	}
}

// trajectoryRowView draws one Turn header or one event row. The whole event row
// is the selection target, so a click anywhere on it opens the inspector; a
// selected tool row also unfolds its arguments and result beneath the row.
func (a *desktop) trajectoryRowView(c *ui.Context, state *trajectoryViewState, groups []trajectoryGroup, row trajectoryDisplayRow) {
	if row.header {
		a.trajectoryTurnHeader(c, state, groups[row.group], row.count)
		return
	}
	message := row.event.message
	selected := state.selected == row.key
	container := ui.Column(c).FillWidth()
	if state.timelineFocusSet && !state.timelineFocusKeys[row.key] {
		container.Opacity(.35)
	}
	if selected {
		container.Background(c.Theme().Accent.Alpha(.1))
	}
	container.Children(func() {
		if row.requestBoundary {
			a.trajectoryRequestBoundary(c, state, row)
		}
		button := ui.ButtonBase(c).Row().Justify(ui.Start).FillWidth().Height(trajectoryRowHeight).
			Padding(0, trajectoryPagePad).Gap(trajectoryColumnGap).AlignItems(ui.Center).
			Label(trajectoryEventLabel(a, c, groups[row.group], message)).Cursor(ui.CursorPointer)
		button.Children(func() {
			a.trajectoryEventCells(c, state, groups[row.group], row, selected)
		})
		if button.Clicked() {
			state.selectedRequest = ""
			if state.selected == row.key {
				if message.Tool != nil {
					state.expanded[row.key] = !state.expanded[row.key]
				}
			} else {
				state.selected = row.key
				if message.Tool != nil {
					state.expanded[row.key] = true
				}
			}
			c.Invalidate()
		}
		if message.Tool != nil && state.expanded[row.key] {
			a.trajectoryToolBody(c, message.Tool)
		}
	})
}

// trajectoryTurnHeader is the sticky Turn separator: "Turn N" or "Between
// turns", with the visible record count and the Turn's usage and duration.
func (a *desktop) trajectoryTurnHeader(c *ui.Context, state *trajectoryViewState, group trajectoryGroup, count int) {
	ui.Row(c).FillWidth().Height(trajectoryTurnHeight).Padding(0, trajectoryPagePad).
		Gap(trajectoryColumnGap).AlignItems(ui.Center).Background(c.Theme().Background).
		BorderWidth(.5, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
		label := trajectoryTurnLabel(c, group.turn)
		toggle := ui.ButtonBase(c).Height(26).Label(label).Cursor(ui.CursorPointer)
		toggle.Children(func() { appText(c, label).FontSize(13).FixedLineHeight(24).FontWeight(500) })
		if toggle.Clicked() {
			if state.collapsedTurns == nil {
				state.collapsedTurns = map[int]bool{}
			}
			state.collapsedTurns[group.turn] = !state.collapsedTurns[group.turn]
			c.Invalidate()
		}
		small(c, fmt.Sprintf("%d %s", count, officialStreamText(c, "条", "events"))).FontSize(11)
		ui.Spacer(c)
		if group.hasUsage {
			small(c, exactTokens(group.usage.TotalTokens)+" tok").FontSize(11)
		}
		if group.hasElapsed {
			small(c, durationCompact(float64(group.elapsed))).FontSize(11)
		}
	})
}

// trajectoryEventCells is the row's six columns: time, kind, Turn, title and
// summary, Turn token usage and Turn duration. The Turn facts repeat on each
// row because a trajectory row is addressed on its own, not only through its
// section header.
func (a *desktop) trajectoryEventCells(c *ui.Context, state *trajectoryViewState, group trajectoryGroup, row trajectoryDisplayRow, selected bool) {
	event := row.event
	message := event.message
	timeText := "—"
	if ms, ok := trajectoryEventTimestamp(a, event); ok {
		timeText = trajectoryClockText(ms)
	}
	appText(c, timeText).FontSize(11).FixedLineHeight(trajectoryRowHeight).TextColor(c.Theme().TextMuted).
		Width(trajectoryTimeWidth).Shrink(0).SingleLine()

	kind, color := trajectoryKind(c, message)
	if trajectoryToolRow(message) {
		kind = officialStreamText(c, "主调用", "Tool")
		if row.toolDepth > 0 {
			kind = officialStreamText(c, "子调用", "Subtool")
		}
	}
	appText(c, kind).FontSize(11).FixedLineHeight(trajectoryRowHeight).TextColor(color).
		Width(trajectoryKindWidth).Shrink(0).SingleLine()

	turnText := "—"
	if group.turn > 0 {
		turnText = "T" + strconv.Itoa(group.turn)
		if step, ok := trajectoryStepOfEvent(group, message); ok {
			turnText += " · S" + strconv.Itoa(step)
		}
	}
	appText(c, turnText).FontSize(11).FixedLineHeight(trajectoryRowHeight).TextColor(c.Theme().TextMuted).
		Width(trajectoryTurnWidth).Shrink(0).Tooltip(trajectoryTurnLabel(c, group.turn))

	title, summary, status, statusColor := a.trajectoryEventText(c, message)
	searching := strings.TrimSpace(state.query) != ""
	if !searching && state.collapsedCalls[row.key] && len(row.subcallNames) > 0 {
		summary = trajectorySubcallSummary(c, row.subcallNames)
	}
	ui.Row(c).Grow(1).MinWidth(0).Padding(0, 0, 0, float32(row.toolDepth)*trajectorySubtoolIndent).
		Gap(6).AlignItems(ui.Center).Children(func() {
		if trajectoryToolRow(message) {
			if len(row.subcallNames) > 0 {
				label := officialStreamText(c, "收起子调用", "Collapse subcalls") + ": " + title
				icon := "chevron-down-outline-regular"
				if state.collapsedCalls[row.key] && !searching {
					label = officialStreamText(c, "展开子调用", "Expand subcalls") + ": " + title
					icon = "chevron-right-outline-regular"
				}
				toggle := ui.ButtonBase(c.Key(row.key+":subcalls")).Size(16, 24).Shrink(0).
					Label(label).Tooltip(label).Cursor(ui.CursorPointer)
				toggle.Children(func() { glyph(c, icon, 12).TextColor(c.Theme().TextMuted) })
				if toggle.Clicked() {
					if state.collapsedCalls == nil {
						state.collapsedCalls = map[string]bool{}
					}
					state.collapsedCalls[row.key] = !state.collapsedCalls[row.key]
					c.Invalidate()
				}
			} else {
				ui.Box(c).Size(16, 24).Shrink(0)
			}
		}
		appText(c, title).FontSize(13).FixedLineHeight(trajectoryRowHeight).TextColor(c.Theme().Text).
			Shrink(0).SingleLine()
		if summary != "" {
			ui.Box(c).Size(2, 2).Radius(1).Shrink(0).Background(c.Theme().TextMuted)
			appText(c, summary).FontSize(12).FixedLineHeight(trajectoryRowHeight).TextColor(c.Theme().TextMuted).
				SingleLine().Grow(1).MinWidth(0)
		}
		if status != "" {
			appText(c, status).FontSize(11).FixedLineHeight(trajectoryRowHeight).TextColor(statusColor).Shrink(0)
		}
		if message.Tool != nil {
			iconName := "chevron-down-outline-regular"
			if selected {
				iconName = "chevron-up-outline-regular"
			}
			glyph(c, iconName, 12).TextColor(c.Theme().TextMuted)
		}
	})

	tokens := "—"
	duration := "—"
	if trajectoryToolRow(message) {
		if elapsed, ok := trajectoryToolElapsed(row.event); ok {
			duration = durationCompact(float64(elapsed))
		}
	} else if message.Role == "assistant" && message.Tool == nil && !trajectoryReasoningRow(message) && row.event.request != nil {
		if total, ok := trajectoryRequestTokenTotal(row.event.request.usage); ok {
			tokens = exactTokens(total) + " tok"
		}
		if elapsed, ok := trajectoryRequestElapsed(row.event.request.started, row.event.request.completed); ok {
			duration = durationCompact(float64(elapsed))
		}
	}
	appText(c, tokens).FontSize(11).FixedLineHeight(trajectoryRowHeight).TextColor(c.Theme().TextMuted).
		Width(trajectoryTokensWidth).Shrink(0).SingleLine().TextAlign(ui.End)

	appText(c, duration).FontSize(11).FixedLineHeight(trajectoryRowHeight).TextColor(c.Theme().TextMuted).
		Width(trajectoryDurationWidth).Shrink(0).SingleLine().TextAlign(ui.End)
}

type trajectoryRecordUsageData struct {
	total, input, output, cacheRead, cacheWrite, reasoning                    int64
	available, hasInput, hasOutput, hasCacheRead, hasCacheWrite, hasReasoning bool
	inputIsUncached                                                           bool
}

func trajectoryRecordUsage(event trajectoryEvent) trajectoryRecordUsageData {
	if event.message.Role != "assistant" || event.message.Tool != nil || trajectoryReasoningRow(event.message) || event.request == nil || len(event.request.usage) == 0 {
		return trajectoryRecordUsageData{}
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(event.request.usage, &raw) != nil {
		return trajectoryRecordUsageData{}
	}
	var usage trajectoryRecordUsageData
	usage.input, usage.inputIsUncached = trajectoryUsageNumber(raw, "uncachedInputTokens")
	usage.hasInput = usage.inputIsUncached
	if !usage.hasInput {
		usage.input, usage.hasInput = trajectoryUsageNumber(raw, "inputTokens")
	}
	usage.output, usage.hasOutput = trajectoryUsageNumber(raw, "outputTokens")
	usage.cacheRead, usage.hasCacheRead = trajectoryUsageNumber(raw, "cacheReadTokens")
	usage.cacheWrite, usage.hasCacheWrite = trajectoryUsageNumber(raw, "cacheWriteTokens")
	usage.reasoning, usage.hasReasoning = trajectoryUsageNumber(raw, "reasoningTokens")
	if total, ok := trajectoryUsageNumber(raw, "totalTokens"); ok {
		usage.total = total
		usage.available = true
	} else if usage.hasInput || usage.hasOutput || usage.hasCacheRead || usage.hasCacheWrite {
		usage.total = usage.input + usage.output
		if usage.inputIsUncached {
			usage.total += usage.cacheRead + usage.cacheWrite
		}
		usage.available = true
	}
	return usage
}

func trajectoryUsageNumber(raw map[string]json.RawMessage, keys ...string) (int64, bool) {
	for _, key := range keys {
		var value int64
		if len(raw[key]) > 0 && json.Unmarshal(raw[key], &value) == nil {
			return value, true
		}
	}
	return 0, false
}

func trajectoryAvailableTokens(value int64, available bool) string {
	if !available {
		return "不可用"
	}
	return exactTokens(value)
}

func trajectoryRequestTokenTotal(raw json.RawMessage) (int64, bool) {
	event := trajectoryEvent{message: transcriptMessage{Role: "assistant"}, request: &trajectoryRequestRecord{usage: raw}}
	usage := trajectoryRecordUsage(event)
	return usage.total, usage.available
}

func trajectoryRequestElapsed(started, completed int64) (int64, bool) {
	if started <= 0 || completed < started {
		return 0, false
	}
	return completed - started, true
}

func trajectoryToolElapsed(event trajectoryEvent) (int64, bool) {
	var started, completed int64
	for _, raw := range event.raw {
		var envelope struct {
			Time int64  `json:"time"`
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &envelope) != nil || envelope.Time <= 0 {
			continue
		}
		switch envelope.Type {
		case "tool/call":
			started = envelope.Time
		case "tool/result":
			completed = envelope.Time
		}
	}
	if started <= 0 || completed < started {
		return 0, false
	}
	return completed - started, true
}

func trajectoryRecordElapsed(event trajectoryEvent) (int64, bool) {
	if trajectoryToolRow(event.message) {
		return trajectoryToolElapsed(event)
	}
	if event.message.Role == "assistant" && event.message.Tool == nil && !trajectoryReasoningRow(event.message) && event.request != nil {
		return trajectoryRequestElapsed(event.request.started, event.request.completed)
	}
	return 0, false
}

// trajectoryKind is the table's type column. Error rows carry Kind "error" from
// the bridge and workflow projections; tool rows are identified by their tool
// record, as the transcript uses Role and Kind inconsistently across adapters.
func trajectoryKind(c *ui.Context, message transcriptMessage) (string, ui.Color) {
	switch {
	case message.Kind == "error":
		return officialText(c, "错误"), c.Theme().Danger
	case trajectoryReasoningRow(message):
		return officialText(c, "思考"), c.Theme().TextMuted
	case trajectoryToolRow(message):
		return officialStreamText(c, "工具", "Tool"), c.Theme().Warning
	case message.Role == "user":
		return officialStreamText(c, "用户", "User"), c.Theme().Accent
	case message.Role == "assistant":
		return officialStreamText(c, "助手", "Assistant"), c.Theme().Text
	default:
		return officialStreamText(c, "事件", "Event"), c.Theme().TextMuted
	}
}

// trajectoryToolStatus is the localized toolRecord status the row, the unfolded
// payload and the inspector share. Unknown adapter statuses stay verbatim
// rather than claiming a state the transcript did not record.
func trajectoryToolStatus(c *ui.Context, tool *toolRecord) (string, ui.Color) {
	switch tool.Status {
	case "running", "preparing":
		return officialText(c, "运行中"), c.Theme().Accent
	case "pending":
		return officialText(c, "等待中"), c.Theme().Warning
	case "error":
		return officialText(c, "失败"), c.Theme().Danger
	case "stopped":
		return officialText(c, "已停止"), c.Theme().TextMuted
	case "done", "completed":
		return officialText(c, "已完成"), c.Theme().TextMuted
	default:
		return tool.Status, c.Theme().TextMuted
	}
}

// trajectoryEventText is the row's title and summary plus a tool's live status.
func (a *desktop) trajectoryEventText(c *ui.Context, message transcriptMessage) (title, summary, status string, statusColor ui.Color) {
	statusColor = c.Theme().TextMuted
	switch {
	case message.Kind == "error":
		title = officialText(c, "错误")
		summary = trajectorySummary(message.Text)
	case trajectoryReasoningRow(message):
		text, hidden := reasoningDisplayText(message.Text)
		title = officialText(c, "思考")
		if !hidden {
			summary = reasoningSummary(text, message.Live)
		}
	case message.Tool != nil:
		tool := message.Tool
		title = shortToolName(tool.Name)
		if title == "" {
			title = officialStreamText(c, "工具", "Tool")
		}
		summary = firstNonempty(trajectorySummary(tool.Summary), trajectorySummary(tool.Path),
			trajectorySummary(tool.Detail), trajectorySummary(string(tool.Args)))
		status, statusColor = trajectoryToolStatus(c, tool)
		if tool.Status == "done" {
			status = ""
		}
	case message.Role == "user":
		title = officialStreamText(c, "用户消息", "User message")
		summary = trajectorySummary(message.Text)
	case message.Role == "assistant":
		title = officialStreamText(c, "助手消息", "Assistant message")
		summary = trajectorySummary(message.Text)
	default:
		title = firstNonempty(message.Label, message.Kind, message.Role)
		if title == "" {
			title = officialStreamText(c, "事件", "Event")
		}
		summary = trajectorySummary(message.Text)
	}
	if summary == "" && len(message.Attachments) > 0 {
		names := make([]string, 0, len(message.Attachments))
		imageIndex := 0
		for _, att := range message.Attachments {
			if trajectoryAttachmentIsImage(att) {
				imageIndex++
			}
			names = append(names, trajectoryAttachmentName(c, att, imageIndex))
		}
		summary = trajectorySummary(strings.Join(names, " · "))
	}
	return title, summary, status, statusColor
}

// trajectoryClockText is the ledger's compact event clock: the second is the
// finest unit that still fits one column, while the inspector keeps the full
// date-aware message clock.
func trajectoryClockText(ms int64) string {
	stamp := time.UnixMilli(ms)
	return fmt.Sprintf("%02d:%02d:%02d", stamp.Hour(), stamp.Minute(), stamp.Second())
}

// trajectorySummary folds arbitrary text to a single short line for the table.
func trajectorySummary(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	line := strings.Join(fields, " ")
	runes := []rune(line)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return line
}

// trajectoryToolBody is the unfolded tool call: its arguments and its result,
// scrollable so a large payload never makes the row unusably tall. The
// inspector still holds the complete, unscrolled payload.
func (a *desktop) trajectoryToolBody(c *ui.Context, tool *toolRecord) {
	ui.Column(c).FillWidth().Padding(4, trajectoryPagePad, 8, trajectoryPagePad).Gap(6).Children(func() {
		toolHeading := officialStreamText(c, "工具", "Tool") + " · " + shortToolName(tool.Name)
		if status, _ := trajectoryToolStatus(c, tool); status != "" {
			toolHeading += " · " + status
		}
		appText(c, toolHeading).FontSize(11).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
		a.trajectoryCodeSection(c, officialStreamText(c, "参数", "Parameters"), trajectoryPrettyJSON(tool.Args),
			officialText(c, "未捕获参数"), trajectoryInlineMaxHeight)
		a.trajectoryCodeSection(c, officialText(c, "结果"), trajectoryPrettyJSON(tool.Result),
			officialText(c, "未捕获结果"), trajectoryInlineMaxHeight)
	})
}

// trajectoryInspector is the local event details panel: sequence, role, Turn,
// time, the complete text, the complete tool payload, and the Turn's token
// usage and duration. It is a sibling of the ledger and keeps its own close
// control rather than a global selection state on the desktop.
func (a *desktop) trajectoryInspector(c *ui.Context, state *trajectoryViewState, groups []trajectoryGroup, row trajectoryDisplayRow) {
	group := groups[row.group]
	message := row.event.message
	panel := ui.Column(c).Width(trajectoryInspectorWidth).Shrink(0).FillHeight().MinHeight(0).
		AlignItems(ui.Stretch).BorderWidth(0, 0, 0, .5).BorderColor(c.Theme().Border)
	panel.Children(func() {
		ui.Row(c).FillWidth().Height(38).Padding(0, trajectoryPagePad).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
			appText(c, officialText(c, "事件详情")).FontSize(13).FixedLineHeight(24).FontWeight(500).Grow(1)
			close := iconButton(c, "close-outline-regular", officialText(c, "关闭详情"))
			if close.Clicked() {
				state.selected = ""
				state.selectedRequest = ""
				c.Invalidate()
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, 12, 16).Gap(10).Children(func() {
				if state.selectedRequest != "" && row.event.request != nil {
					a.trajectoryRequestInspector(c, state, row)
					return
				}
				seq := trajectorySeq(message)
				if len(row.event.raw) > 0 {
					seq = strconv.FormatInt(row.event.seq, 10)
				}
				trajectoryDetailField(c, "seq", seq)
				trajectoryDetailField(c, "role", firstNonempty(message.Role, message.Kind, "—"))
				trajectoryDetailField(c, officialText(c, "轮次"), trajectoryTurnLabel(c, group.turn))
				if step, ok := trajectoryStepOfEvent(group, row.event.message); ok {
					trajectoryDetailField(c, officialText(c, "步骤"), strconv.Itoa(step))
				}
				ms, known := trajectoryEventTimestamp(a, row.event)
				a.trajectoryTimestampField(c, state, officialText(c, "时间"), ms, known)
				horizontalRule(c)

				trajectorySectionLabel(c, officialText(c, "内容"))
				text := message.Text
				if trajectoryReasoningRow(message) {
					text, _ = reasoningDisplayText(text)
				}
				if strings.TrimSpace(text) == "" {
					text = "—"
				}
				appText(c, text).FillWidth().FontSize(13).FixedLineHeight(20).Selectable()
				if message.Tool == nil && len(message.Attachments) > 0 {
					a.trajectoryAttachmentsView(c, message.Attachments)
				}

				if tool := message.Tool; tool != nil {
					horizontalRule(c)
					trajectorySectionLabel(c, officialStreamText(c, "工具", "Tool"))
					trajectoryDetailField(c, "name", firstNonempty(tool.Name, "—"))
					status, _ := trajectoryToolStatus(c, tool)
					trajectoryDetailField(c, officialText(c, "状态"), firstNonempty(status, "—"))
					if tool.Path != "" {
						trajectoryDetailField(c, officialStreamText(c, "路径", "Path"), tool.Path)
					}
					trajectorySectionLabel(c, officialStreamText(c, "参数", "Parameters"))
					a.trajectoryCodeBlock(c, trajectoryPrettyJSON(tool.Args), officialText(c, "未捕获参数"))
					trajectorySectionLabel(c, officialText(c, "结果"))
					a.trajectoryToolOutputView(c, message)
				}

				horizontalRule(c)
				trajectorySectionLabel(c, officialText(c, "用量"))
				usage := trajectoryRecordUsage(row.event)
				if usage.available {
					trajectoryDetailField(c, "Token", exactTokens(usage.total)+" tok")
					inputLabel := officialStreamText(c, "输入", "Input")
					if usage.inputIsUncached {
						inputLabel = officialText(c, "未缓存输入")
					}
					trajectoryDetailField(c, inputLabel, trajectoryAvailableTokens(usage.input, usage.hasInput))
					if usage.hasCacheRead {
						trajectoryDetailField(c, officialText(c, "缓存读取"), exactTokens(usage.cacheRead))
					}
					if usage.hasCacheWrite {
						trajectoryDetailField(c, officialText(c, "缓存写入"), exactTokens(usage.cacheWrite))
					}
					trajectoryDetailField(c, officialText(c, "输出"), trajectoryAvailableTokens(usage.output, usage.hasOutput))
					if usage.hasReasoning {
						trajectoryDetailField(c, officialText(c, "推理"), exactTokens(usage.reasoning))
					}
				} else {
					trajectoryDetailField(c, "Token", officialText(c, "不可用"))
				}
				if duration, ok := trajectoryRecordElapsed(row.event); ok {
					trajectoryDetailField(c, officialText(c, "时长"), durationCompact(float64(duration)))
				} else {
					trajectoryDetailField(c, officialText(c, "时长"), officialText(c, "不可用"))
				}

				horizontalRule(c)
				a.trajectoryInspectionTabs(c, state, row)
			})
		})
	})
}

func trajectorySectionLabel(c *ui.Context, label string) {
	appText(c, label).FontSize(12).FixedLineHeight(20).FontWeight(500).TextColor(c.Theme().TextMuted)
}

func trajectoryDetailField(c *ui.Context, label, value string) {
	if value == "" {
		value = "—"
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
		appText(c, label).Width(84).FontSize(11).FixedLineHeight(18).TextColor(c.Theme().TextMuted).Shrink(0)
		appText(c, value).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Text).Selectable().
			Grow(1).MinWidth(0)
	})
}

// trajectoryCodeSection is the unfolded inline payload: its label above a
// capped scroll view. The same block in the inspector is uncapped.
func (a *desktop) trajectoryCodeSection(c *ui.Context, label, value, empty string, maxHeight float32) {
	trajectorySectionLabel(c, label)
	if strings.TrimSpace(value) == "" {
		small(c, empty).FontSize(11)
		return
	}
	ui.Scroll(c).FillWidth().MaxHeight(maxHeight).Children(func() {
		ui.Column(c).FillWidth().Padding(8).Radius(8).Background(surfaceMenu(c.Theme().Dark)).Children(func() {
			appText(c, value).FillWidth().Font(a.chatFonts().codeFamily).FontSize(12).FixedLineHeight(18).Selectable()
		})
	})
}

func (a *desktop) trajectoryCodeBlock(c *ui.Context, value, empty string) {
	if strings.TrimSpace(value) == "" {
		small(c, empty).FontSize(11)
		return
	}
	ui.Column(c).FillWidth().Padding(8).Radius(8).Background(surfaceMenu(c.Theme().Dark)).Children(func() {
		appText(c, value).FillWidth().Font(a.chatFonts().codeFamily).FontSize(12).FixedLineHeight(18).Selectable()
	})
}

// trajectoryPrettyJSON re-indents a captured JSON payload. A non-JSON result is
// kept verbatim, as the official raw tabs do.
func trajectoryPrettyJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var out bytes.Buffer
	if json.Indent(&out, raw, "", "  ") == nil {
		return out.String()
	}
	return string(raw)
}

// trajectorySeq is the row's durable sequence prefix: assistant and tool result
// rows carry their event seq, live and workflow rows carry a stable synthetic
// id, and block rows append ":<block index>" after the seq.
func trajectorySeq(message transcriptMessage) string {
	id := message.ID
	if i := strings.IndexByte(id, ':'); i > 0 {
		if _, err := strconv.ParseInt(id[:i], 10, 64); err == nil {
			return id[:i]
		}
	}
	if id == "" {
		return "—"
	}
	return id
}

// trajectoryStepOfEvent resolves the Step recorded for a row in its Turn group.
func trajectoryStepOfEvent(group trajectoryGroup, message transcriptMessage) (int, bool) {
	for _, event := range group.events {
		if event.message.ID == message.ID && event.step > 0 {
			return event.step, true
		}
	}
	return 0, false
}

func trajectoryTurnLabel(c *ui.Context, turn int) string {
	if turn <= 0 {
		return officialText(c, "轮次之间")
	}
	return strings.ReplaceAll(officialText(c, "第 {turn} 轮"), "{turn}", strconv.Itoa(turn))
}

func trajectoryRowLabel(a *desktop, c *ui.Context, groups []trajectoryGroup, row trajectoryDisplayRow) string {
	if row.header {
		return trajectoryTurnLabel(c, groups[row.group].turn)
	}
	return trajectoryEventLabel(a, c, groups[row.group], row.event.message)
}

func trajectoryEventLabel(a *desktop, c *ui.Context, group trajectoryGroup, message transcriptMessage) string {
	kind, _ := trajectoryKind(c, message)
	title, summary, _, _ := a.trajectoryEventText(c, message)
	label := kind + " · " + title
	if group.turn > 0 {
		label += " · " + trajectoryTurnLabel(c, group.turn)
	}
	if summary != "" {
		label += " · " + summary
	}
	return label
}

// trajectoryEmptyState is the local empty frame: the official empty-state
// centered copy, with the action that leaves the state when one applies.
func (a *desktop) trajectoryEmptyState(c *ui.Context, title, body, action string, run func()) {
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Padding(24).Children(func() {
		glyph(c, "clock-outline-regular", 20).TextColor(c.Theme().TextMuted)
		appText(c, title).FontSize(13).FixedLineHeight(20).FontWeight(500).TextAlign(ui.Center)
		appText(c, body).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).
			TextAlign(ui.Center).MaxWidth(420)
		if action != "" && run != nil {
			button := ui.Button(c, action).Height(28).Padding(0, 12)
			if button.Clicked() {
				run()
				c.Invalidate()
			}
		}
	})
}

// ensureTrajectorySession resets the page loader when the conversation changes:
// older rows belong to one Session's durable log.
func (a *desktop) ensureTrajectorySession() {
	if a.trajectorySession == a.sessionID {
		return
	}
	a.trajectorySession = a.sessionID
	a.trajectoryOlder = nil
	a.trajectoryHasMore = a.sessionID != ""
	if hasMore, known := a.trajectoryLog.HasMore(); known {
		a.trajectoryHasMore = hasMore
	}
	a.trajectoryLoading = false
	a.trajectoryError = ""
}

func (a *desktop) trajectoryEventCount() int {
	return len(a.trajectorySourceEvents())
}

// trajectoryOldestSeq resolves the backwards-page cursor from the oldest loaded
// durable row. Rows are ordered oldest first; a live/stream row has no numeric
// seq and is skipped.
func (a *desktop) trajectoryOldestSeq() int64 {
	if events := a.trajectoryDurableEvents(); len(events) > 0 {
		return events[0].Seq
	}
	for _, message := range append(append([]transcriptMessage{}, a.trajectoryOlder...), a.transcript.rows...) {
		if seq := messageBoundarySeq(message.ID); seq > 0 {
			return seq
		}
	}
	return 0
}

// loadOlderTrajectory reads one Host history page before the loaded window and
// folds it into the trajectory's own row set. The ordinary conversation keeps
// its current window; only this developer view grows.
func (a *desktop) loadOlderTrajectory() {
	client, session := a.client, a.sessionID
	if client == nil || session == "" || a.trajectoryLoading || !a.trajectoryHasMore {
		return
	}
	before := a.trajectoryOldestSeq()
	generation := a.trajectoryLog.Generation()
	a.trajectoryLoading, a.trajectoryError = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 30*time.Second)
		defer cancel()
		page, err := client.PageHistory(ctx, session, before, 100)
		if a.window == nil {
			return
		}
		a.window.Update(func() {
			if a.sessionID != session || a.trajectoryLog.Generation() != generation {
				return
			}
			a.trajectoryLoading = false
			if err != nil {
				a.trajectoryError = err.Error()
				return
			}
			if page.HasMore && (len(page.Events) == 0 || (before > 0 && !trajectoryPagePrecedes(page.Events, before))) {
				a.trajectoryError = officialHistoryProgressError
				return
			}
			a.trajectoryHasMore = page.HasMore
			a.trajectoryLog.SetHasMore(page.HasMore)
			if len(page.Events) == 0 {
				return
			}
			seen := make(map[string]bool, len(a.trajectoryOlder)+len(a.transcript.rows))
			for _, message := range a.trajectoryOlder {
				seen[message.ID] = true
			}
			for _, message := range a.transcript.rows {
				seen[message.ID] = true
			}
			older := transcript{}
			for _, raw := range page.Events {
				a.applyTrajectoryEvent(raw)
				older.applyDurable(raw)
				a.sessionMeta.apply(raw)
			}
			added := make([]transcriptMessage, 0, len(older.rows))
			for _, message := range older.rows {
				if message.ID == "" || seen[message.ID] {
					continue
				}
				seen[message.ID] = true
				added = append(added, message)
			}
			a.trajectoryOlder = append(added, a.trajectoryOlder...)
		})
	}()
}

// trajectoryRawEvent exposes a display projection only for legacy or live rows
// whose original durable envelope has not been captured.
func trajectoryRawEvent(message transcriptMessage) string {
	payload := map[string]any{
		"id": message.ID, "role": message.Role, "kind": message.Kind,
		"label": message.Label, "text": message.Text, "live": message.Live,
	}
	if message.MessageID != "" {
		payload["messageId"] = message.MessageID
	}
	if tool := message.Tool; tool != nil {
		payload["tool"] = map[string]any{
			"callId": tool.CallID, "parentCallId": tool.ParentCallID,
			"name": tool.Name, "status": tool.Status, "summary": tool.Summary,
			"detail": tool.Detail, "path": tool.Path,
			"arguments": tool.Args, "result": tool.Result, "meta": tool.Meta,
			"added": tool.Added, "removed": tool.Removed,
		}
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return ""
	}
	return string(data)
}

// trajectoryDiffText renders the recorded per-call diff. Tool-private metadata
// is the fallback when the record carries no structured file diffs.
func trajectoryDiffText(c *ui.Context, tool *toolRecord) string {
	if tool == nil {
		return ""
	}
	var out strings.Builder
	for _, diff := range tool.Diffs {
		fmt.Fprintf(&out, "%s  (+%d -%d)\n", diff.Path, tool.Added, tool.Removed)
		if diff.OldText != nil {
			out.WriteString(officialStreamText(c, "旧：", "Before:") + "\n" + *diff.OldText + "\n")
		}
		out.WriteString(officialStreamText(c, "新：", "After:") + "\n" + diff.NewText + "\n")
	}
	if out.Len() > 0 {
		return out.String()
	}
	return trajectoryPrettyJSON(tool.Meta)
}

// ensureToolSchema reads one tool definition once per Session lifetime.
func (a *desktop) ensureToolSchema(name string) {
	if name == "" || a.client == nil {
		return
	}
	if len(a.toolSchemas[name]) > 0 || a.toolSchemaLoading[name] {
		return
	}
	if a.toolSchemaLoading == nil {
		a.toolSchemaLoading = make(map[string]bool)
	}
	if a.toolSchemaError == nil {
		a.toolSchemaError = make(map[string]string)
	}
	if a.toolSchemas == nil {
		a.toolSchemas = make(map[string]json.RawMessage)
	}
	a.toolSchemaLoading[name] = true
	client, session := a.client, a.sessionID
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		raw, found, err := client.ToolSchema(ctx, session, name)
		if a.window == nil {
			return
		}
		a.window.Update(func() {
			delete(a.toolSchemaLoading, name)
			switch {
			case err != nil:
				a.toolSchemaError[name] = err.Error()
			case !found:
				a.toolSchemaError[name] = "当前运行时没有提供此工具的 Schema"
			default:
				a.toolSchemas[name] = raw
			}
		})
	}()
}
