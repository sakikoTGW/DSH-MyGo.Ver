package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func trajectoryRequestLabel(c *ui.Context, request *trajectoryRequestRecord) string {
	label := fmt.Sprintf(officialStreamText(c, "请求 #%d", "Request #%d"), request.number)
	if request.purpose == "compaction" {
		label += " · " + officialStreamText(c, "压缩", "Compaction")
	}
	return label
}

func (a *desktop) trajectoryRequestBoundary(c *ui.Context, state *trajectoryViewState, row trajectoryDisplayRow) {
	request := row.event.request
	if request == nil {
		return
	}
	label := trajectoryRequestLabel(c, request)
	b := ui.ButtonBase(c).Row().FillWidth().Height(24).Padding(0, trajectoryPagePad).Gap(8).
		BorderWidth(.5, 0, 0, 0).BorderColor(c.Theme().Border).Label(label).Cursor(ui.CursorPointer)
	if state.selectedRequest == request.key {
		b.Background(c.Theme().Accent.Alpha(.12))
	}
	b.Children(func() {
		glyph(c, "chevron-right-outline-regular", 10).TextColor(c.Theme().TextMuted)
		appText(c, label).FontSize(11).FixedLineHeight(24).TextColor(c.Theme().Accent)
		small(c, fmt.Sprintf("T%d · S%d · seq %d", request.turn, request.step, request.seq)).FontSize(10)
		ui.Spacer(c)
		small(c, request.status).FontSize(10)
	})
	if b.Clicked() {
		state.selected = row.key
		state.selectedRequest = request.key
		state.inspectorTab = "raw"
		c.Invalidate()
	}
}

func trajectoryFirstRequestRows(groups []trajectoryGroup) []trajectoryDisplayRow {
	rows, _, _ := trajectoryRows(groups, &trajectoryViewState{})
	result := []trajectoryDisplayRow{}
	for _, row := range rows {
		if row.requestBoundary {
			result = append(result, row)
		}
	}
	return result
}

func (a *desktop) trajectorySelectRequest(state *trajectoryViewState, groups []trajectoryGroup, row trajectoryDisplayRow) {
	state.selected, state.selectedRequest = row.key, row.event.request.key
	if state.collapsedTurns != nil {
		delete(state.collapsedTurns, groups[row.group].turn)
	}
	visible, _, _ := trajectoryRows(groups, state)
	for i, candidate := range visible {
		if candidate.key == row.key {
			state.list.ScrollTo(i, ui.Center)
			break
		}
	}
}

func (a *desktop) trajectoryRequestNavigation(c *ui.Context, state *trajectoryViewState, groups []trajectoryGroup) {
	requests := trajectoryFirstRequestRows(groups)
	if len(requests) == 0 {
		return
	}
	ui.Row(c).FillWidth().Height(28).Shrink(0).Padding(0, trajectoryPagePad).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		small(c, fmt.Sprintf(officialStreamText(c, "%d 个请求", "%d requests"), len(requests))).FontSize(11)
		for _, delta := range []int{-1, 1} {
			label := officialStreamText(c, "下一请求", "Next request")
			if delta < 0 {
				label = officialStreamText(c, "上一请求", "Previous request")
			}
			b := ui.ButtonBase(c).Height(24).Padding(0, 6).Label(label).Cursor(ui.CursorPointer)
			b.Children(func() { appText(c, label).FontSize(11).FixedLineHeight(24) })
			if b.Clicked() {
				index := -1
				for i, row := range requests {
					if row.event.request.key == state.selectedRequest {
						index = i
						break
					}
				}
				if index < 0 {
					if delta < 0 {
						index = len(requests)
					} else {
						index = -1
					}
				}
				index = max(0, min(len(requests)-1, index+delta))
				a.trajectorySelectRequest(state, groups, requests[index])
				c.Invalidate()
			}
		}
		ui.TextInput(c.Key("trajectory-request-offset"), &state.requestOffset).Width(116).Height(24).FontSize(11).
			Label(officialStreamText(c, "请求定位", "Locate request")).Placeholder(officialStreamText(c, "#序号 / ±偏移", "#number / ±offset"))
		goButton := ui.ButtonBase(c).Height(24).Padding(0, 6).Label(officialStreamText(c, "定位请求", "Locate request")).Cursor(ui.CursorPointer)
		goButton.Children(func() { small(c, officialStreamText(c, "定位", "Go")).FontSize(11) })
		if goButton.Clicked() {
			text := strings.TrimSpace(state.requestOffset)
			number, err := strconv.Atoi(strings.TrimPrefix(text, "#"))
			if err == nil && (strings.HasPrefix(text, "+") || strings.HasPrefix(text, "-")) {
				current := 0
				for i, row := range requests {
					if row.event.request.key == state.selectedRequest {
						current = i + 1
						break
					}
				}
				number += current
			}
			if err != nil || number < 1 || number > len(requests) {
				state.requestError = officialStreamText(c, "请求超出已加载范围", "Request is outside loaded history")
			} else {
				state.requestError = ""
				a.trajectorySelectRequest(state, groups, requests[number-1])
			}
			c.Invalidate()
		}
		if state.requestError != "" {
			small(c, state.requestError).FontSize(10).TextColor(c.Theme().Danger)
		}
		ui.Spacer(c)
		mode := officialStreamText(c, "压缩空闲", "Compress idle")
		if state.timelineActualTime {
			mode = officialStreamText(c, "完整时间", "Complete time")
		}
		b := ui.ButtonBase(c).Height(24).Padding(0, 6).Label(mode).Cursor(ui.CursorPointer)
		b.Children(func() { small(c, mode).FontSize(11) })
		if b.Clicked() {
			state.timelineActualTime = !state.timelineActualTime
			state.timelineZoomStart, state.timelineZoomEnd = 0, 0
			state.timelineFocusSet = false
			state.timelineFocusKeys = nil
			c.Invalidate()
		}
	})
}

func (a *desktop) trajectoryRequestInspector(c *ui.Context, state *trajectoryViewState, row trajectoryDisplayRow) {
	request := row.event.request
	trajectorySectionLabel(c, trajectoryRequestLabel(c, request))
	trajectoryDetailField(c, "seq", strconv.FormatInt(request.seq, 10))
	trajectoryDetailField(c, officialStreamText(c, "用途", "Purpose"), request.purpose)
	trajectoryDetailField(c, officialText(c, "状态"), request.status)
	trajectoryDetailField(c, officialStreamText(c, "轮次/步骤", "Turn/Step"), fmt.Sprintf("T%d · S%d", request.turn, request.step))
	a.trajectoryTimestampField(c, state, officialStreamText(c, "开始", "Started"), request.started, true)
	if duration, ok := trajectoryRequestElapsed(request.started, request.completed); ok {
		trajectoryDetailField(c, officialText(c, "时长"), durationCompact(float64(duration)))
	} else {
		trajectoryDetailField(c, officialText(c, "时长"), officialText(c, "不可用"))
	}
	if request.completed > 0 {
		a.trajectoryTimestampField(c, state, officialStreamText(c, "结束", "Completed"), request.completed, true)
	}
	trajectoryDetailField(c, officialStreamText(c, "重试次数", "Retries"), strconv.Itoa(request.retryCount))
	if request.retryLimit > 0 {
		trajectoryDetailField(c, officialStreamText(c, "重试上限", "Retry limit"), strconv.Itoa(request.retryLimit))
	}
	if request.retryDelayMS > 0 {
		trajectoryDetailField(c, officialStreamText(c, "重试延迟", "Retry delay"), durationCompact(float64(request.retryDelayMS)))
	}
	if request.lastError != "" {
		trajectoryDetailField(c, officialStreamText(c, "最后错误", "Last error"), request.lastError)
	}
	horizontalRule(c)
	trajectorySectionLabel(c, officialStreamText(c, "请求用量", "Request usage"))
	if total, ok := trajectoryRequestTokenTotal(request.usage); ok {
		trajectoryDetailField(c, "Token", exactTokens(total)+" tok")
	} else {
		trajectoryDetailField(c, "Token", officialText(c, "不可用"))
	}
	horizontalRule(c)
	trajectorySectionLabel(c, officialStreamText(c, "请求头", "Request header"))
	a.trajectoryJSONTree(c, state, request.key+":prompt", request.prompt, officialStreamText(c, "未捕获请求头", "Request header was not captured"))
	horizontalRule(c)
	trajectorySectionLabel(c, officialStreamText(c, "JSON 差异", "JSON diff"))
	if len(request.previous) > 0 {
		a.trajectoryJSONTree(c, state, request.key+":diff", trajectoryJSONDiff(request.previous, request.prompt), "—")
	} else {
		small(c, officialStreamText(c, "没有可比较的前一请求", "No preceding request to compare")).FontSize(11)
	}
	horizontalRule(c)
	trajectorySectionLabel(c, officialStreamText(c, "原始事件", "Raw event"))
	a.trajectoryJSONTree(c, state, request.key+":raw", trajectoryJSONBytes(request.raw), "—")
}
