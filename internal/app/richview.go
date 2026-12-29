package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"dsh-mygo/internal/features/genui"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// Chat uses process groups over the same ordered nodes as the official
// ui-chat/conversation-nodes/process-groups.ts: reasoning and tools are process
// content; an ordinary reply or user message ends the process group. The
// trajectory view keeps each node independently inspectable.
type flowRow struct {
	key          string
	messages     []transcriptMessage
	process      bool
	turnHeader   bool
	open         bool
	turnBody     bool
	contextGroup bool
	stepGroup    bool
	stepClosed   bool
	stepFlat     bool
	// response marks an Assistant answer row (ChatView.module.css:89-98 keeps
	// its `data-chat-group-part="response"` gap at 12px; every other flow row
	// takes the 4px default, and the Turn header keeps 16px).
	response bool
}

func chatFlow(messages []transcriptMessage, trajectory bool) []flowRow {
	var rows []flowRow
	stackRows := assistantStackContent(messages)
	if trajectory {
		stackRows = make([]assistantStackRow, len(messages))
		for i, message := range messages {
			stackRows[i] = assistantStackRow{key: message.ID, message: message}
		}
	}
	for _, stackRow := range stackRows {
		rows = appendChatRow(rows, stackRow, !trajectory && isProcessMessage(stackRow.message), false)
	}
	return rows
}

// timelineView renders the conversation flow. The official ChatFlow keeps a
// keyed item list over the same ordered conversation nodes and re-renders the
// streaming seat on every frame (ui-chat/src/client/chat/ChatFlow.tsx,
// use-chat-scroll/use-scroll-follow). This renderer keeps that model with MyGo's
// own primitives: ui.List holds the stable keyed rows (a long session materializes
// only the rows in view), streaming deltas patch the one live row's text
// (transcript.applyChunk) instead of rebuilding the flow, and the Markdown body
// is drawn by the native renderer, so no DOM or CSS engine runs per token.
func (a *desktop) timelineView(c *ui.Context) {
	// The review tab replaces the flow with one Turn's changed files
	// (ui-deliverables ReviewTab.tsx:69-165); the composer below stays, so the
	// Session remains usable while reviewing. A Session without recorded
	// changes has no review tab and falls back to the conversation.
	if a.activeTab == "changes" && a.sessionHasChangedFiles() {
		a.reviewTabView(c)
		return
	}
	a.closeHiddenTrajectory()
	if a.activeTab == "trajectory" {
		a.trajectoryView(c)
		return
	}
	if a.shelf != nil && a.shelf.jump != nil {
		a.shelfHistoryFrame(c)
	} else {
		a.loadOlderHistoryAtTop()
	}
	rows := a.chatRows()
	steers := a.pendingSteering()
	queued := a.queueDockRows()
	count := len(rows) + len(steers) + len(queued)
	marks := a.transcript.chat.marks
	a.updateChatTailNotice()
	if count == 0 {
		ui.Column(c).Grow(1).FillWidth().MinHeight(0).Center().Gap(12).Children(func() {
			if a.hasOlderHistory() {
				a.earlierHistoryButton(c)
				return
			}
			appText(c, officialText(c, "从这个项目开始")).FontSize(26).Bold()
			small(c, officialText(c, "描述任务、提出问题，或继续上次的工作。"))
		})
		return
	}
	// Pending inputs follow the live reply without becoming part of its turn.
	// Keep the same list key as a local submission becomes an inbox item.
	pending := func(i int) (sessionQueuedItem, bool) {
		i -= len(rows)
		if i < len(steers) {
			return steers[i], false
		}
		return queued[i-len(steers)], true
	}
	a.timeline.Key = func(i int) any {
		if i < len(rows) {
			return rows[i].key
		}
		item, _ := pending(i)
		return item.chatKey()
	}
	a.timeline.FollowEnd = true
	a.timeline.FollowAnimation = &chatFollowAnimation
	if c.WindowHidden() || c.Preferences().ReduceMotion {
		a.timeline.FollowAnimation = nil
	}
	a.chatLaidOut = true
	if gaps := chatNodeSeatGap(); len(gaps) > 0 {
		a.chatNodeSeatDiagnostics(c, gaps)
	}
	// A tall decision card can leave less than the list's own padding.
	// Do not let the last message paint into the card's top clearance.
	area := ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Clip()
	var controls *queueDockState
	var mutable bool
	if len(queued) != 0 {
		controls, mutable = a.queueControls(area, queued)
	}
	if a.sessionPanel.overlay {
		area.Margin(0, a.sessionPanelLayout(c).inset, 0, 0)
	}
	area.Children(func() {
		// The rail and jump button share one gutter. Reserve it symmetrically
		// so the conversation stays centered on the draft, even at the tail.
		ui.List(c, &a.timeline, count, func(i int) {
			if i >= len(rows) {
				item, inQueue := pending(i)
				gap := float32(12)
				if i > len(rows) {
					gap = 4
				}
				ui.Column(c).FillWidth().MaxWidth(a.conversationWidth(c)).AlignSelf(ui.Center).Margin(gap, 0, 0, 0).
					Children(func() { a.pendingInputView(c, item, inQueue, controls, mutable) })
				return
			}
			row := rows[i]
			box := ui.Column(c).FillWidth().MaxWidth(a.conversationWidth(c)).AlignSelf(ui.Center).Gap(6).
				Margin(conversationRowGap(rows, i), 0, 0, 0)
			if row.stepFlat {
				box.Gap(4)
			}
			a.markShelfOrigin(c, box, row)
			box.Children(func() {
				if i == 0 && a.hasOlderHistory() {
					a.earlierHistoryButton(c)
				}
				switch {
				case row.stepGroup:
					a.chatStepGroupView(c, row)
				case row.turnHeader:
					a.renderChatNode(c, chatNode{Kind: ChatNodeTurnProcess, Row: row, Open: row.open})
				case row.stepFlat:
					for _, m := range row.messages {
						a.messageView(c, m, false)
					}
				case row.turnBody:
					a.chatStepGroupView(c, row)
				case row.process:
					a.processView(c, row)
				default:
					for _, m := range row.messages {
						a.messageView(c, m, false)
					}
					// Flat history has no turn tail for an earlier answer. Give
					// it the same hover actions and separation before the next
					// question, without inventing a turn or plugin contributions.
					if row.response && i+1 < len(rows) && rows[i+1].messages[0].Role == "user" {
						m := row.messages[len(row.messages)-1]
						if _, known := a.sessionMeta.turnOfMessage(m); !known && !m.Live && m.Text != "" {
							metrics := a.messageMetrics()
							actions := ui.Row(c).Height(metrics.button).Gap(feedbackRowGap).AlignItems(ui.Center).
								Margin(turnTailGap-6, 0, 0, turnTailActionsLeft)
							if !box.Hovered() && !box.FocusWithin() {
								actions.Opacity(0)
							}
							actions.Children(func() { a.copyMessageAction(c, m, metrics.glyph) })
						}
					}
				}
			})
		}).Grow(1).MinHeight(0).Padding(16, chatSideGutter).Label(officialText(c, "会话内容"))
		// The turn rail rides the transcript's trailing edge rather than the
		// start edge the newer upstream CSS uses: the requested reference puts
		// the ticks beside the scrollbar, out of the reading column's way.
		a.turnNavigator(c, rows, marks, area.Bounds())
		a.returnToBottom(c, area.Bounds())
	})
}

// The whole-turn disclosure needs more space than individual steps.
func conversationRowGap(rows []flowRow, index int) float32 {
	if index <= 0 {
		return 0
	}
	// ChatView.module.css:86-98,140-144: the flow gap defaults to 4px, a response
	// row takes 12px, and the Turn header (turn-process) keeps 16px from its
	// input and from the content that follows it.
	if rows[index].turnHeader || rows[index-1].turnHeader {
		return 16
	}
	if rows[index].response || rows[index-1].response {
		return 12
	}
	return 4
}

// messageView dispatches one transcript row through the official
// `conversation.chat.node` seat (official_chat_node.go). The row projection
// stays in this file; the seat owns which renderer draws a row kind, so a plugin
// contribution can replace a built-in kind without a branch here.
func (a *desktop) messageView(c *ui.Context, m transcriptMessage, trajectory bool) {
	// Official ToolCallTree draws a call and its subcalls as one tree: a child is
	// rendered under its parent, never again at the flow's top level
	// (ToolCallTree.tsx:62-103). The trajectory keeps the flat list.
	if m.Tool != nil && !trajectory {
		if m.Tool.ParentCallID != "" {
			return
		}
		if a.transcript.toolParents[m.Tool.CallID] > 0 {
			if root := a.toolTreeRootFor(m); root != nil {
				a.toolTreeView(c, root, 0)
				return
			}
		}
	}
	node := a.nodeForMessage(m, trajectory, false)
	if !a.renderChatNode(c, node) {
		a.unknownNodeView(c, "")
	}
}

// userNodeView renders the right-aligned message and its actions.
func (a *desktop) userNodeView(c *ui.Context, m transcriptMessage) {
	a.userBubble(c, m, nil)
}

func (a *desktop) userBubble(c *ui.Context, m transcriptMessage, footer func()) {
	// userRow gap 6 with the actions row, userStack gap 8 between bubble and
	// attachments, bubble width min(chatWidth * .702, 82%)
	// (MessageItem.module.css:3-21, UserMessageBubble.module.css:1-11).
	row := ui.Column(c).FillWidth().AlignItems(ui.End).Gap(6)
	// Let flex put the actions beside plain questions when they fit and
	// wrap them below otherwise. Keep the message first for screen readers.
	// Queued sends, files and references still own their full-width stack.
	inline := footer == nil && len(m.Attachments) == 0 && m.Text != "" &&
		!strings.ContainsAny(m.Text, "\r\n") && len(referenceLabels(m.Text)) == 0
	if inline {
		row.Row().Reverse().Wrap().AlignItems(ui.Center)
	}
	row.Children(func() {
		bubble := func() {
			if m.Text != "" {
				ui.Box(c).MaxWidth(a.conversationWidth(c)*.702).MaxWidthPercent(82).Padding(10, 16).Radius(20).Background(a.userBubbleBackground(c)).Children(func() {
					a.userTextView(c, m)
				})
			}
		}
		if inline {
			bubble()
		} else {
			ui.Column(c).FillWidth().AlignItems(ui.End).Gap(8).Children(func() {
				a.attachmentsView(c, m.Attachments, ui.End)
				bubble()
				a.referenceSummaryView(c, m)
			})
		}
		if footer != nil {
			footer()
			return
		}
		// Opacity preserves the row and its Tab stop while earlier
		// messages await hover or focus within (MessageIconActions.module.css:39-61).
		actions := a.userActionsRow(c, m)
		if (inline || !a.isLastUserMessage(m)) && c.Preferences().AnyHover() && !row.Hovered() && !row.FocusWithin() {
			actions.Opacity(0)
		}
	})
}

// assistantNodeView is AssistantNodeView + AssistantMarkdown: the reply body,
// its attachments, then the Turn footer once the Turn ended.
func (a *desktop) assistantNodeView(c *ui.Context, m transcriptMessage, trajectory bool) {
	if trajectory {
		small(c, officialText(c, "助手回复")).FontSize(12)
	}
	// ChatView.module.css:82-98 separates a response row from its neighbours by
	// 12px; the Turn tail's own 4px action offset then adds up to the official
	// 16px between the reply body and its icon row.
	body := ui.Column(c).FillWidth().Gap(12)
	reveal := body.Hovered() || body.FocusWithin()
	body.Children(func() {
		if m.Text != "" {
			cached := ui.Local(body, "image-stack-markdown", func() assistantStackMarkdownCache { return assistantStackMarkdownCache{} })
			if cached.input != m.Text {
				cached.input, cached.output = m.Text, assistantStackMarkdown(m.Text)
			}
			source := cached.output
			if m.Live {
				a.renderAssistantMarkdown(c, m, source, true)
			} else {
				ui.Column(c).FillWidth().Children(func() { a.renderAssistantMarkdown(c, m, source, false) })
			}
		}
		a.attachmentsView(c, m.Attachments, ui.Start)
		// A Turn's footer is its own chat node after the closing reply and only
		// once the Turn ended (conversation-nodes/turn-tail.ts:63-101). The
		// latest Turn keeps its actions visible. Earlier Turns reserve the
		// same space and reveal on hover or focus within (TurnTailNodeView.tsx:61).
		if turn, ok := a.turnTailTurn(m); ok {
			a.renderChatNode(c, chatNode{Kind: ChatNodeTurnTail, Message: m, Turn: turn,
				Open: a.isLatestTurn(turn) || reveal})
		}
	})
}

// userActionsRow puts the user clock before the copy and Pocket controls.
func (a *desktop) userActionsRow(c *ui.Context, m transcriptMessage) ui.Element {
	metrics := a.messageMetrics()
	row := ui.Row(c).Height(metrics.button).Gap(8).AlignItems(ui.Center).Shrink(0)
	row.Children(func() {
		a.messageClockLabel(c, a.messageClock(c, m), metrics, false)
		a.copyMessageAction(c, m, metrics.glyph-1)
	})
	return row
}

// turnErrorView is ui-chat's TurnErrorItem (MessageItem.tsx:132-147): a 3-column
// row with a 10px error state dot, the 13px/20px copy, and an optional code.
// Title and message share the line; the title is the error tone and 600 weight.
func (a *desktop) turnErrorView(c *ui.Context, m transcriptMessage) {
	if m.Label == "已停止" && m.Text == m.Label {
		appText(c, officialStreamText(c, "已停止", "Stopped")).FontSize(13).FixedLineHeight(24).TextColor(c.Theme().TextMuted)
		return
	}
	ui.Row(c).FillWidth().Padding(2, 0).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Margin(5, 0, 0, 0).Background(c.Theme().Danger)
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
			title := m.Label
			switch m.Label {
			case "", "运行失败":
				title = officialStreamText(c, "本轮运行失败", "Turn failed")
			case "运行中断":
				title = officialStreamText(c, "任务已停止", "Task stopped")
			}
			if title != "" {
				appText(c, title).FontSize(13).FixedLineHeight(20).FontWeight(600).
					TextColor(c.Theme().Danger).Margin(0, 6, 0, 0).Shrink(0)
			}
			appText(c, failureMessageText(c, m)).FontSize(13).FixedLineHeight(20).
				TextColor(labelSecondary).Grow(1).MinWidth(0).Selectable()
			// MessageItem.tsx:132-146 carries the runtime error code beside the
			// message, in the code family at the caption size.
			if m.ErrorCode != "" && m.ErrorCode != "INTERRUPTED" {
				appText(c, m.ErrorCode).Font(a.chatFonts().codeFamily).FontSize(11).
					FixedLineHeight(20).TextColor(c.Theme().TextMuted).Shrink(0).Margin(8, 0, 0, 0)
			}
		})
	})
}

// Keep diagnostics on the transcript, but use ui-chat's failure dictionary
// for the user-facing message (MessageItem.tsx, failureMessage).
func failureMessageText(c *ui.Context, m transcriptMessage) string {
	switch m.ErrorCode {
	case "QUOTA", "ACCOUNT_QUOTA":
		return quotaMessage(c)
	case "AUTH":
		return officialTextFrom(c, "dsh-client-ui-chat", "API 密钥无效")
	case "ACCOUNT_SIGNED_OUT":
		return officialTextFrom(c, "dsh-client-ui-chat", "任务已因退出 DeepSeek 登录而停止。")
	case "ACCOUNT_SIGN_IN_REQUIRED":
		return officialTextFrom(c, "dsh-client-ui-chat", "请先登录 DeepSeek，并确认请求地址支持账号认证。")
	case "INTERRUPTED":
		return officialTextFrom(c, "dsh-client-ui-chat", "DSH 进程在本轮完成前退出（例如被强制结束、崩溃或关闭超时），重新启动后本轮已中止。未完成的工具调用结果未知。")
	}
	return m.Text
}

// messageActions draws the official IconActions row under a message: 28px tall,
// 8px gap, one 28x28 button with 8px corners (MessageIconActions.module.css:5-94).
// The user clock (13px) comes before the copy control; the assistant tail clock
// (12px) follows it inside the end-info group. Fork stays absent because the
// Host bridge exposes no fork operation (see the block report).
func (a *desktop) messageActions(c *ui.Context, m transcriptMessage, glyphSize float32) {
	metrics := a.messageMetrics()
	ui.Row(c).Height(metrics.button).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		if m.Role == "user" {
			a.messageClockLabel(c, a.messageClock(c, m), metrics, false)
		}
		a.copyMessageAction(c, m, glyphSize+metrics.glyph-16)
		if m.Role != "user" {
			ui.Row(c).Margin(0, 0, 0, 8).AlignItems(ui.Center).Children(func() {
				a.messageClockLabel(c, a.messageClock(c, m), metrics, true)
			})
		}
	})
}

func (a *desktop) copyMessageAction(c *ui.Context, m transcriptMessage, glyphSize float32) {
	raw := m.replyCopy
	if raw == "" {
		raw = m.Text
	}
	if strings.TrimSpace(raw) == "" {
		return
	}
	buttonSize := glyphSize + 12
	if m.Role == "user" {
		buttonSize++
	}
	button := ui.ButtonBase(c).Size(buttonSize, buttonSize).Center().Shrink(0).Radius(8).
		KeepFocus().Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	text := raw
	if m.Role == "assistant" {
		text = shelfVisibleMessage(button, m.Role, raw)
		if text == "" {
			button.Hidden(true)
			return
		}
	}
	_, copied, failed := chatCopyControl(c, button, "copy-flash:"+a.sessionID+":"+m.ID,
		func() string { return text }, officialText(c, "复制"), officialText(c, "已复制"))
	if button.Hovered() && !button.Dragging() {
		button.Background(c.Theme().SurfaceHover).TextColor(labelSecondary)
	}
	button.Children(func() {
		if button.Dragging() {
			glyph(c, messageDragGrip, 20).TextColor(labelSecondary)
		} else if failed {
			glyph(c, "warning-outline-regular", glyphSize).TextColor(c.Theme().Warning)
		} else if copied {
			glyph(c, "check-outline-regular", glyphSize).TextColor(c.Theme().Success)
		} else {
			glyph(c, "copy-outline-regular", glyphSize)
		}
	})
	a.shelfMessageAction(c, button, m, raw, !copied && !failed)
}

// repaintAfter rebuilds the window when transient feedback ends.
func (a *desktop) repaintAfter(d time.Duration) {
	if a.window == nil {
		return
	}
	time.AfterFunc(d, func() { a.window.Update(func() {}) })
}

// isLastUserMessage reports the one user row whose actions the official UI keeps
// visible at rest; older rows reveal them on hover only
// (MessageIconActions.module.css:42-60).
func (a *desktop) isLastUserMessage(m transcriptMessage) bool {
	if m.Role != "user" {
		return false
	}
	for i := len(a.transcript.rows) - 1; i >= 0; i-- {
		if a.transcript.rows[i].Role == "user" {
			return a.transcript.rows[i].ID == m.ID
		}
	}
	return false
}

// isConversationTail reports the settled assistant reply that owns the Turn's
// tail actions row (TurnTailNodeView.tsx:57-78).
func (a *desktop) isConversationTail(m transcriptMessage) bool {
	if m.Role != "assistant" || m.Kind != "text" || m.Live || a.isRunning() {
		return false
	}
	rows := a.transcript.rows
	return len(rows) > 0 && rows[len(rows)-1].ID == m.ID
}

// setExpanded records one row's explicit open state. The table is created by the
// view before any row builds; this keeps the rows usable on their own too.
func (a *desktop) setExpanded(key string, open bool) {
	if a.expanded == nil {
		a.expanded = map[string]bool{}
	}
	a.expanded[key] = open
}

// Apply the changed row height in the click frame. Holding the list one
// frame earlier would let follow-end move the header out from under the mouse.
func (a *desktop) toggleChatDetail(key string, open bool) bool {
	if !open {
		a.timeline.HoldPlace()
	}
	a.setExpanded(key, !open)
	return !open
}

func (a *desktop) processView(c *ui.Context, row flowRow) {
	// A running Turn has no process control (TurnProcessNodeView.tsx:18
	// returns null until the Turn closes): its closed step rows stay in the
	// flow, each its own initially collapsed disclosure. Only the settled Turn
	// folds them behind the control.
	key := "process:" + row.key
	open := a.chatDetailOpen(key, row.messages)
	_, explicit := a.expanded[key]
	turn, _ := a.processTurn(row.messages)
	showSteps := open && !explicit && !a.sessionMeta.turnStopped[turn] && !a.sessionMeta.turnFailed[turn]
	if showSteps || a.processRowRunning(row) {
		for _, message := range row.messages {
			a.messageView(c, message, false)
		}
		return
	}
	// A closed process keeps its header even if the detailed view defaults
	// to expanded, so a failed or stopped turn never loses its outcome.
	a.renderChatNode(c, chatNode{Kind: ChatNodeTurnProcess, Row: row, Open: open})
	if !a.chatDetailOpen(key, row.messages) {
		return
	}
	ui.Column(c).FillWidth().Gap(4).Padding(4, 0, 8, 0).Children(func() {
		for _, m := range row.messages {
			a.messageView(c, m, false)
		}
	})
}

// A gap between a tool result and the next step still belongs to the open
// turn. Older completed turns stay collapsed while a later one is running.
func (a *desktop) processRowRunning(row flowRow) bool {
	if turn, known := a.processTurn(row.messages); known {
		if _, ended := a.sessionMeta.turnEnds[turn]; ended {
			return false
		}
		if a.isRunning() && a.isLatestTurn(turn) {
			return true
		}
	}
	for _, message := range row.messages {
		if message.Live {
			return true
		}
		if message.Tool != nil && (message.Tool.Status == "running" || message.Tool.Status == "preparing") {
			return true
		}
	}
	return false
}

func (a *desktop) processHeader(c *ui.Context, row flowRow, open bool) {
	key := "process:" + row.key
	label, _ := a.processTitle(c, row.messages)
	button := ui.ButtonBase(c).Row().Justify(ui.Start).FillWidth().Height(33).
		Padding(0, 0, 8, 0).AlignItems(ui.Center).Gap(4).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).
		Cursor(ui.CursorPointer).Label(label)
	hovered := button.Hovered()
	color := disclosureColor(c, hovered)
	button.TextColor(color)
	button.Children(func() {
		a.processTitleView(c, row.messages, color)
		glyph(c, "chevron-down-outline-regular", disclosureGlyph).TextColor(color).
			Rotate(180 * chatTransition(c, button, "details", open))
	})
	if button.Clicked() {
		a.toggleChatDetail(key, open)
	}
}

// processLabel is the whole-Turn caption (TurnProcessNodeView.tsx:20-33): the
// stopped or failed outcome, otherwise "已完成". A duration is unavailable
// because the transcript keeps no Turn start time.
func processLabel(messages []transcriptMessage) string {
	for _, m := range messages {
		if m.Tool != nil && (m.Tool.Status == "running" || m.Tool.Status == "preparing") {
			return "正在处理"
		}
	}
	for _, m := range messages {
		if m.Tool == nil {
			continue
		}
		switch m.Tool.Status {
		case "error":
			return "处理失败"
		case "stopped":
			return "已停止"
		}
	}
	return "已完成"
}
func toolActivity(name string) (string, string) {
	switch shortToolName(name) {
	case "read", "read_image", "glob", "grep":
		if shortToolName(name) == "glob" || shortToolName(name) == "grep" {
			return "搜索代码", "search"
		}
		return "读取文件", "tool-read"
	case "write", "edit":
		return "修改文件", "tool-write"
	case "pwsh", "bash", "exec", "exec_command":
		return "执行命令", "terminal"
	case "web_search", "web_fetch":
		return "搜索资料", "search"
	case "todo_write":
		return "更新计划", "tasks"
	case "create_goal", "update_goal", "get_goal":
		return "更新目标", "goal"
	case "subagent", "subagent_fork", "spawn_teammate", "send_message":
		return "协作", "users"
	default:
		return "调用工具", "terminal"
	}
}
func (a *desktop) displayToolPath(path string) string {
	if filepath.IsAbs(path) && a.project.Path != "" {
		if relative, err := filepath.Rel(a.project.Path, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return relative
		}
	}
	return path
}
func shortToolName(name string) string {
	if p := strings.LastIndexAny(name, "./:"); p >= 0 {
		return name[p+1:]
	}
	return name
}
func (a *desktop) reasoningView(c *ui.Context, m transcriptMessage) {
	text, hidden := reasoningDisplayText(m.Text)
	if hidden {
		return
	}
	key := "reasoning:" + m.ID
	// ReasoningRow owns an initially collapsed disclosure (ui-chat
	// use-disclosure.ts:11-21): the transcript mode only decides whether the
	// closed row previews its summary, never whether it starts open.
	open := a.expanded[key]
	// Only the modes the presentation policy marks settledReasoningPreview show a
	// collapsed preview; a running row always previews
	// (presentation-policy.ts:25-54, ReasoningRow.tsx:66-67).
	preview := m.Live || a.chatTranscriptMode() != "compact"
	var summary string
	if !open && preview {
		summary = reasoningSummary(text, m.Live)
	}
	// ReasoningRow's .root wraps the header and the body in one column
	// (ReasoningRow.module.css:1-4), which bounds a sticky header: once this
	// reasoning block ends, the next process row pushes the header out. MyGo has
	// no CSS, but ui.Element.Sticky has the same containing-block rule against
	// its parent's content box, so rebuilding .root keeps that behaviour.
	root := ui.Column(c).FillWidth()
	root.Children(func() {
		// ReasoningRow + DisclosureRow: 24px row, 16px leading box, 13px/24px
		// title, then a 2x2 dot and the 13px/20px collapsed preview
		// (ReasoningRow.module.css:6-77, DisclosureRow.module.css:30-109).
		row := ui.ButtonBase(c).Row().Justify(ui.Start).FillWidth().Height(disclosureRowHeight).
			Padding(0).Gap(0).AlignItems(ui.Center).TextColor(c.Theme().TextMuted).
			Label("思考").Cursor(ui.CursorPointer)
		if open {
			// ReasoningRow.module.css:15-22 pins the expanded row's header with
			// position:sticky, top:0, z-index:1 over the bg-base surface. MyGo's
			// ui.Sticky is the equivalent for a List's scrollport: the header
			// stays in flow at 24px, shifts no further than .root's content box,
			// and paints above the body, so the collapse toggle stays reachable
			// while the Markdown scrolls under it.
			row.Sticky().Top(0).ZIndex(1).Background(c.Theme().Background)
		}
		hovered := row.Hovered()
		color := disclosureColor(c, hovered)
		row.TextColor(color)
		row.Children(func() {
			disclosureLeadingBox(c, "think", open, hovered, color)
			disclosureTitle(c, "思考", color)
			if summary != "" {
				disclosureSummary(c, summary, color)
				if m.Live {
					// ReasoningRow.module.css:59-66 masks a streaming summary
					// with linear-gradient(to right, black calc(100% - 48px),
					// transparent). MyGo text has no mask-image, so the same
					// pixels come from an absolute 48px scrim over the row's
					// right edge; it takes no layout room, as the mask doesn't.
					reasoningStreamFadeLayer(c, c.Theme().Background)
				}
			}
		})
		if row.Clicked() {
			open = a.toggleChatDetail(key, open)
		}
		if open {
			// .thinkBody indents under the title: padding 4px 0 4px 22px.
			ui.Column(c).FillWidth().Padding(4, 0, 4, 22).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					if m.Live {
						markdown.Stream(c, text, a.markdownStyle())
					} else {
						markdown.View(c, text, a.markdownStyle())
					}
				})
			})
		}
	})
}
func (a *desktop) toolView(c *ui.Context, m transcriptMessage) {
	tool := m.Tool
	if tool == nil {
		tool = &toolRecord{Name: m.Label, Detail: m.Text, Status: "done"}
	}
	name := shortToolName(tool.Name)
	category, icon := toolActivity(name)
	verb := category
	switch name {
	case "write":
		verb = "写入"
	case "edit":
		verb = "修改"
	case "read":
		verb = "读取"
	case "glob", "grep":
		verb = "搜索"
	case "pwsh", "bash", "exec", "exec_command":
		verb = "执行"
	case "todo_write":
		verb = "更新计划"
	case "ask_user_question":
		verb = "提问"
		icon = "question-outline-regular"
	case "office_render", "office_convert", "office_recalculate":
		verb = "Office"
		icon = "browse-outline-regular"
	}
	askPending := a.pendingQuestionFor(tool.CallID)
	status := tool.Status
	isError := status == "error"
	stopped := status == "stopped"
	running := status == "running" || status == "preparing"
	key := "tool:" + m.ID
	// ToolRow starts collapsed too (ui-tool ToolRow.tsx useDisclosure); the
	// transcript mode does not open a call the reader has not expanded.
	open := a.expanded[key]
	// ToolRow's summary line: [16 leading] 6 [13px/24px title] 8 [2x2 dot] 8
	// [13px/24px summary, truncated] (ui-tool/src/client/tool/components/
	// ToolRow.module.css:1-42, DisclosureRow.module.css:30-109).
	row := ui.ButtonBase(c).Row().Justify(ui.Start).FillWidth().Height(disclosureRowHeight).
		Padding(0).Gap(0).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Label(toolLabel(tool)).TextColor(c.Theme().TextMuted)
	hovered := row.Hovered()
	color := disclosureColor(c, hovered)
	row.TextColor(color)
	row.Children(func() {
		disclosureLeadingBox(c, icon, open, hovered, color)
		disclosureTitle(c, verb, color)
		disclosureDot(c)
		if tool.Path != "" {
			// ToolRow.tsx:235-241 turns the collapsed path into a control that
			// opens the file; here it opens the same preview the file cards use.
			path := a.resolveToolPath(tool.Path)
			// The path owns only its label. The remaining space belongs to the
			// disclosure, so clicking past a short name cannot open the file.
			pathButton := ui.ButtonBase(c).Height(disclosureRowHeight).Shrink(1).MinWidth(0).
				Justify(ui.Start).Padding(0).Label(tool.Path).Tooltip(path).Cursor(ui.CursorPointer)
			pathColor := color
			if pathButton.Hovered() {
				pathColor = c.Theme().Text
			}
			pathButton.Children(func() {
				appText(c, a.displayToolPath(tool.Path)).FontSize(disclosureTitleSize).
					FixedLineHeight(disclosureRowHeight).TextColor(pathColor).SingleLine().
					Shrink(1).MinWidth(0).Underline()
			})
			ui.Spacer(c)
			if pathButton.Clicked() {
				a.openConversationFile(c, path)
			}
		} else {
			detail := tool.Summary
			if detail == "" && isTerminalTool(tool.Name) {
				// ToolRow's collapsed terminal summary is the command's first
				// line (ToolRow.tsx normalSummary -> terminal description).
				if command := strings.TrimSpace(toolCommand(tool)); command != "" {
					detail, _, _ = strings.Cut(command, "\n")
				}
			}
			if askPending != nil {
				// QuestionToolRow: a pending call summarizes its wait state and
				// carries the panel entry point on the collapsed row.
				if askPending.Continued {
					detail = "已继续工作，仍可回答"
				} else {
					detail = "等待回答"
				}
			} else if summary := askedSummary(c, tool); summary != "" {
				// A settled question set keeps its recorded answers visible.
				detail = summary
			}
			// office-row.tsx:21-51 and todo-row.tsx:30-75: these rows carry their
			// own summary instead of the flattened call text.
			if name == "todo_write" {
				if items := todoToolItems(tool); items != nil {
					if summary := todoToolPlanSummary(items); summary != "" {
						detail = summary
					}
				}
			}
			if strings.HasPrefix(name, "office_") {
				if summary := officeToolSummary(tool); summary != "" {
					detail = summary
				}
			}
			// ToolRow.tsx:58-59, :226-229: a failed call's collapsed row shows
			// the first line of its failure instead of the call's summary, in the
			// danger tone.
			detailColor := color
			if isError {
				if failure := toolErrorSummary(tool); failure != "" {
					detail = failure
				}
				detailColor = c.Theme().Danger
			}
			if detail == "" {
				detail = tool.Name
			}
			appText(c, detail).FontSize(disclosureTitleSize).FixedLineHeight(disclosureRowHeight).
				TextColor(detailColor).SingleLine().Grow(1).MinWidth(0)
		}
		if askPending != nil {
			answer := ui.ButtonBase(c).Height(22).Padding(0, 8).Shrink(0).Radius(6).
				Margin(8, 0, 0, 0).Border(0.5, officialBorderL2(c.Theme().Dark)).
				Label("回答").Cursor(ui.CursorPointer)
			if answer.Hovered() {
				answer.Background(c.Theme().SurfaceHover)
			}
			answer.Children(func() {
				appText(c, officialText(c, "回答")).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Text)
			})
			if answer.Clicked() {
				a.revealQuestionInteraction(a.sessionID, askPending)
				c.Invalidate()
			}
		}
		if (name == "write" || name == "edit") && !isError && status != "stopped" {
			if n := toolContentSize(tool); n > 0 {
				small(c, fmt.Sprintf("%dKB", n)).FontSize(12).Shrink(0).Margin(8, 0, 0, 0)
			}
			if len(tool.Diffs) > 0 {
				// The +/- totals take their semantic colors only while the row is
				// hovered or open (ToolRow.module.css:70-88).
				added, removed := color, color
				if hovered || open {
					added, removed = c.Theme().Success, c.Theme().Danger
				}
				appText(c, fmt.Sprintf("+%d", tool.Added)).FontSize(11).TextColor(added).Shrink(0).Margin(10, 0, 0, 0)
				appText(c, fmt.Sprintf("−%d", tool.Removed)).FontSize(11).TextColor(removed).Shrink(0).Margin(6, 0, 0, 0)
			}
		}
		// ToolRow.tsx:443-452: a hovering row offers its trajectory.
		if hovered && !running {
			inspect := ui.ButtonBase(c).Size(20, 20).Shrink(0).Margin(8, 0, 0, 0).Radius(4).
				Label("查看轨迹").Tooltip("查看轨迹").Cursor(ui.CursorPointer)
			if inspect.Hovered() {
				inspect.Background(c.Theme().SurfaceHover)
			}
			inspect.Children(func() { glyph(c, "code-outline-regular", 13).TextColor(c.Theme().TextMuted) })
			if inspect.Clicked() {
				a.showTrajectoryOrSettings(m.ID)
				c.Invalidate()
			}
		}
		if isError {
			small(c, officialText(c, "失败")).TextColor(c.Theme().Danger).Shrink(0).Margin(8, 0, 0, 0)
		} else if stopped {
			// ToolRow.tsx:232-234 keeps an interrupted call in the amber stopped
			// state instead of the error tone.
			small(c, officialText(c, "已停止")).TextColor(c.Theme().Warning).Shrink(0).Margin(8, 0, 0, 0)
		} else if running {
			// ToolRow's running row shimmers; the native row pulses its caption.
			label := small(c, officialText(c, "运行中"))
			if c.WindowHidden() || c.Preferences().ReduceMotion {
				return
			}
			pulse := label.Keyframes("tool-running-pulse", []ui.Keyframe{
				{At: 0, Value: 0.4},
				{At: 600 * time.Millisecond, Value: 1},
				{At: 1200 * time.Millisecond, Value: 0.4},
			}, ui.KeyframeOptions{Repeat: ui.RepeatForever, NonMotion: true})
			label.Opacity(pulse)
		}
	})
	if row.Clicked() {
		open = a.toggleChatDetail(key, open)
	}
	if !open {
		return
	}
	a.toolDetailsView(c, tool, m.Attachments, running)
}

// resolveToolPath resolves a recorded tool path against the workspace root, as
// the official file link resolves against the live Session directory.
func (a *desktop) resolveToolPath(path string) string {
	path = filepath.FromSlash(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(a.project.Path, path)
}

// toolErrorSummary is ToolRow.tsx:58-59's errorSummary: the first non-empty line
// of a failed call's output, which the collapsed row shows in place of the call's
// summary so the failure is readable without expanding.
func toolErrorSummary(tool *toolRecord) string {
	for _, line := range strings.Split(tool.Detail, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
func toolLabel(t *toolRecord) string {
	if t.Path != "" {
		return shortToolName(t.Name) + " · " + t.Path
	}
	if t.Summary != "" {
		return t.Summary
	}
	return t.Name
}
func toolContentSize(t *toolRecord) int {
	var args map[string]any
	if json.Unmarshal(t.Args, &args) != nil {
		return 0
	}
	count := 0
	for _, key := range []string{"content", "old_string", "new_string"} {
		if s, ok := args[key].(string); ok {
			count += len(utf16.Encode([]rune(s)))
		}
	}
	return (count + 1023) / 1024
}

func (a *desktop) taskDock(c *ui.Context) {
	tasks := a.transcript.tasks
	if len(tasks) == 0 {
		return
	}
	done, running, pending := 0, 0, 0
	for _, task := range tasks {
		switch task.Status {
		case "completed":
			done++
		case "in_progress":
			running++
		default:
			pending++
		}
	}
	var segments []string
	if done > 0 {
		segments = append(segments, fmt.Sprintf("%d %s", done, officialStreamText(c, "已完成", "completed")))
	}
	if running > 0 {
		segments = append(segments, fmt.Sprintf("%d %s", running, officialStreamText(c, "进行中", "in progress")))
	}
	if pending > 0 {
		segments = append(segments, fmt.Sprintf("%d %s", pending, officialStreamText(c, "待处理", "pending")))
	}
	progress := strings.Join(segments, "\u2002·\u2002")

	// TodoPanel.module.css: Windows menu material, 16px radius, 6px 12px
	// inset, and the 24px header with the official 13/24 medium title.
	panel := composerContextSurface(c, ui.Column(c).FillWidth().Padding(6, 12).Gap(8), 16)
	panel.Children(func() {
		header := ui.ButtonBase(c).Row().FillWidth().Height(24).AlignItems(ui.Center).Gap(10).
			Label(officialText(c, "任务")).Description(progress).Expanded(a.tasksExpanded).Cursor(ui.CursorPointer)
		header.Children(func() {
			glyph(c, "checklist-outline-regular", 16).TextColor(settingsMenuTertiary(c))
			appText(c, officialText(c, "任务")).FontSize(13).FontWeight(500).FixedLineHeight(24).Shrink(0)
			appText(c, progress).FontSize(13).FixedLineHeight(20).TextColor(settingsMenuTertiary(c)).SingleLine().Grow(1).MinWidth(0)
			arrow := "chevron-up-outline-regular"
			if a.tasksExpanded {
				arrow = "chevron-down-outline-regular"
			}
			glyph(c, arrow, 14).TextColor(settingsMenuTertiary(c)).Shrink(0)
		})
		if header.Clicked() {
			a.tasksExpanded = !a.tasksExpanded
		}
		if a.tasksExpanded {
			ui.Scroll(c).FillWidth().MaxHeight(180).Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					for _, task := range tasks {
						ui.Row(c).FillWidth().Height(20).Gap(10).AlignItems(ui.Center).Children(func() {
							taskDockStatus(c, task.Status)
							appText(c, task.Content).FontSize(13).FixedLineHeight(20).TextColor(hostDisplayAliases(c.Theme().Dark).LabelSecondary).
								SingleLine().Grow(1).MinWidth(0)
						})
					}
				})
			})
		}
	})
}

func taskDockStatus(c *ui.Context, status string) {
	switch status {
	case "completed":
		ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(c.Theme().Success)
		})
	case "in_progress":
		ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
			if ring := composerStatusRing(c.Theme().Dark); ring != nil {
				spinner := ui.Image(c, ring).Size(14, 14).Shrink(0).
					Label(officialStreamText(c, "进行中", "In progress"))
				if !c.Preferences().ReduceMotion {
					rotation := spinner.Keyframes("task-status-spinner", []ui.Keyframe{
						{At: 0, Value: 0},
						{At: 1500 * time.Millisecond, Value: 360},
					}, ui.KeyframeOptions{Repeat: ui.RepeatForever})
					spinner.Rotate(rotation)
				}
			}
		})
	default:
		color := ui.Hex("#d4d4d4")
		if c.Theme().Dark {
			color = ui.Hex("#545557")
		}
		ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(color)
		})
	}
}

// A code span naming a file becomes a link, as the chat's CodeLink does.
func markdownCodeFileLink(code string) (string, bool) {
	path, line, ok := codeFilePath(code)
	if !ok {
		return "", false
	}
	return codeFileLink(path, line), true
}

func (a *desktop) markdownStyle() *markdown.Options {
	return a.markdownStyleForWindow(a.clientTheme() != "light")
}

func (a *desktop) markdownStyleForWindow(dark bool) *markdown.Options {
	if a.markdownOptions == nil {
		a.markdownOptions = &markdown.Options{LanguageNamed: genui.HighlightLanguage, LoadImage: markdown.FileImages(a.project.Path), CodeLink: markdownCodeFileLink, LinkIcon: markdownFileIcon, LinkTarget: a.markdownLinkTarget, OnLink: a.openMarkdownLink}
	}
	fonts := a.chatFonts()
	theme := markdownTheme
	a.ensureHostDisplayLoaded()
	if colors, err := hostDisplayColors(a.hostDisplay.Palette, dark); err == nil {
		theme.Text = ui.Hex(colors.Text)
		theme.Muted = ui.Hex(colors.Muted)
		theme.Link = ui.Hex(colors.Accent)
		theme.Code = ui.Hex(colors.Text)
		theme.CodeBackground = ui.Hex(colors.Surface)
		blockAlpha := float32(1)
		if a.nativeTransparencyAtLaunch && a.nativeOpacityAtLaunch < 100 && !a.nativeSidebarOnlyAtLaunch {
			blockAlpha = float32(a.nativeOpacityAtLaunch) / 100
		}
		theme.CodeBlockBackground = ui.Hex(colors.Panel).Alpha(blockAlpha)
		if colors.Border != "" {
			theme.CodeBlockBorder = ui.Hex(colors.Border)
		} else {
			theme.CodeBlockBorder = ui.Hex(colors.Panel).Alpha(0.18)
		}
	}
	theme.FontSize, theme.Font, theme.CodeFont = fonts.textSize, fonts.textFamily, fonts.codeFamily
	theme.LineHeight = (fonts.textSize + 10) / fonts.textSize
	// The official markdown ladder (16px block gap, heading scale, code block
	// 16px radius/padding, 18px list indent) replaces the generic spacing.
	officialStreamMarkdownTheme(&theme, dark, fonts.textSize, fonts.codeSize)
	a.markdownOptions.Theme = &theme
	a.markdownOptions.CodeBlock = a.markdownCodeBlock
	return a.markdownOptions
}

// attachmentView renders one attachment outside a message run: an image frame,
// or the official 240x64 file card. A message run uses attachmentsView, which
// groups consecutive images into one gallery.
func (a *desktop) attachmentView(c *ui.Context, att attachmentRecord) {
	if isImageAttachment(att) {
		a.imageAttachmentView(c, att, false)
		return
	}
	a.fileAttachmentView(c, att)
}

// attachmentsView retains message order: consecutive images share a deck,
// a lone image keeps its 240px frame, and a non-image keeps its 240x64 file card.
// A file separates image runs; images are never collected across body content.
func (a *desktop) attachmentsView(c *ui.Context, atts []attachmentRecord, align ui.Align) {
	if len(atts) == 0 {
		return
	}
	images := make([]attachmentRecord, 0, len(atts))
	flush := func() {
		if len(images) == 0 {
			return
		}
		a.imageGalleryView(c, images, align)
		images = images[:0]
	}
	for _, att := range atts {
		if !isImageAttachment(att) {
			flush()
			a.fileAttachmentView(c, att)
			continue
		}
		images = append(images, att)
	}
	flush()
}

// imageGalleryView keeps the existing single-image frame and gives each run
// of multiple images a compact deck with an on-demand horizontal strip.
func (a *desktop) imageGalleryView(c *ui.Context, atts []attachmentRecord, align ui.Align) {
	if len(atts) > 1 {
		a.imageStackGalleryView(c, atts, align)
		return
	}
	ui.Row(c).FillWidth().Gap(10).Justify(align).AlignItems(ui.Start).Children(func() {
		for _, att := range atts {
			a.imageAttachmentView(c, att, false)
		}
	})
}

// imageAttachmentView is one gallery entry. A lone image keeps MessageImage's
// 240px long-edge frame; an image among several is a 64px cover-cropped tile
// (MessageImage.tsx:31-48, :174).
func (a *desktop) imageAttachmentView(c *ui.Context, att attachmentRecord, tile bool) {
	a.requestImage(att.Path)
	if image := a.images[att.Path]; image != nil && a.imageErrors[att.Path] == "" {
		width, height := float32(64), float32(64)
		if !tile {
			width, height = singleImageFit(ui.ImageSize(image))
		}
		a.attachmentImageView(c, att, image, width, height, tile)
		return
	}
	width, height := float32(64), float32(64)
	if !tile {
		width, height = 240, 120
	}
	a.imageAttachmentPlaceholder(c, att, width, height, a.imageErrors[att.Path] != "")
}

// imageAttachmentPlaceholder keeps a loading or failed entry in the frame the
// official gallery reserves: a tile never grows past its 64px cell, and a
// failed thumbnail is the retry control (MessageImage.module.css:46-69,
// MessageImage.tsx:119-132).
func (a *desktop) imageAttachmentPlaceholder(c *ui.Context, att attachmentRecord, width, height float32, failed bool) {
	label := officialStreamText(c, "图片加载中", "Loading image")
	if failed {
		label = officialStreamText(c, "图片未能加载，点击重试", "Image could not be loaded. Click to retry")
	}
	box := ui.ButtonBase(c).Size(width, height).Shrink(0).Radius(20).Clip().
		Border(.5, officialBorderL2(c.Theme().Dark)).Background(c.Theme().SurfaceHover).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	box.Children(func() {
		if failed {
			glyph(c, "refresh-outline-regular", 20).TextColor(c.Theme().TextMuted)
			return
		}
		small(c, officialStreamText(c, "加载中", "Loading")).FontSize(12)
	})
	if box.Clicked() && failed {
		if att.Path == "" {
			a.notice = officialStreamText(c, "附件尚未在当前会话中解析。", "This attachment is not available in the current Session.")
		} else {
			delete(a.imageErrors, att.Path)
			a.requestImage(att.Path)
		}
		c.Invalidate()
	}
}

// fileAttachmentView is the official FileCard without its remove control: a
// 240x64 card holding the type glyph, the name and the extension+size line
// (MessageItem.module.css:316-360, UserContent.tsx:34-43).
func (a *desktop) fileAttachmentView(c *ui.Context, att attachmentRecord) {
	name := att.Name
	if name == "" {
		name = officialStreamText(c, "附件", "Attachment")
	}
	card := ui.ButtonBase(c).Row().Width(240).MinHeight(64).Padding(8, 12).Gap(10).
		AlignItems(ui.Center).Radius(16).Border(.5, officialBorderL2(c.Theme().Dark)).
		Label(name).Tooltip(name).Cursor(ui.CursorPointer)
	if a.stateDir != "" && att.Path != "" {
		a.mountFileActionMenu(c, card, fileActionSource{Path: att.Path, MediaType: att.MediaType, Name: name})
	}
	card.Children(func() {
		fileTypeIcon(c, att.Name, 28)
		ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
			appText(c, name).FontSize(14).FontWeight(500).FixedLineHeight(22).SingleLine()
			meta := attachmentdrop.FileCardMeta(att.Name, att.Bytes)
			if meta == "" {
				meta = att.MediaType
			}
			if meta == "" {
				meta = officialStreamText(c, "文件", "File")
			}
			small(c, meta).FontSize(12).FixedLineHeight(15).SingleLine()
		})
	})
	if card.Clicked() {
		if att.Path != "" {
			if err := openExternalPath(att.Path); err != nil {
				a.notice = err.Error()
			}
		} else {
			a.notice = "附件尚未在当前会话中解析。"
		}
	}
}

// isImageAttachment reports whether an attachment renders as an image: an image
// media type with a resolved local path.
func isImageAttachment(att attachmentRecord) bool {
	return strings.HasPrefix(att.MediaType, "image/") && att.Path != ""
}

// singleImageFit is MessageImage.tsx:31-48's lone-image box: the long edge is
// 240px, the displayed aspect ratio is clamped to [0.25, 4] (the overflow is
// cropped by cover), and the image never scales past its natural size.
func singleImageFit(width, height float32) (float32, float32) {
	if width <= 0 || height <= 0 {
		return 240, 240
	}
	natural := width / height
	ratio := min(float32(4), max(float32(.25), natural))
	boxWidth, boxHeight := float32(240), float32(240)/ratio
	if ratio < 1 {
		boxWidth, boxHeight = 240*ratio, 240
	}
	scale := min(float32(1), width/boxWidth, height/boxHeight)
	return max(float32(1), boxWidth*scale), max(float32(1), boxHeight*scale)
}
func (a *desktop) requestImage(path string) {
	if a.images == nil {
		a.images = map[string]ui.ImageSource{}
	}
	if a.imagePending == nil {
		a.imagePending = map[string]bool{}
	}
	if a.imageErrors == nil {
		a.imageErrors = map[string]string{}
	}
	if a.images[path] != nil || a.imagePending[path] || a.imageErrors[path] != "" {
		return
	}
	a.imagePending[path] = true
	load := func() (ui.ImageSource, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ui.DecodeImage(data)
	}
	apply := func(image ui.ImageSource, err error) {
		delete(a.imagePending, path)
		if err != nil {
			a.imageErrors[path] = err.Error()
		} else {
			delete(a.imageErrors, path)
			a.images[path] = image
		}
	}
	if a.window == nil {
		image, err := load()
		apply(image, err)
		return
	}
	go func() { image, err := load(); a.window.Update(func() { apply(image, err) }) }()
}
func (a *desktop) showDiff(diff fileDiff, _ int) {
	old := ""
	if diff.OldText != nil {
		old = *diff.OldText
	}
	a.previewTitle = diff.Path
	a.previewText = ""
	a.previewOpen = true
	a.previewDiff = &editor.DiffState{Old: editor.NewBuffer(old), New: editor.NewBuffer(diff.NewText), Layout: editor.DiffUnified, Wrap: true, ContextLines: 3, Font: ui.Font{Family: a.chatFonts().codeFamily, Size: a.chatFonts().codeSize}}
}
func (a *desktop) openFilePreview(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		a.notice = err.Error()
		return
	}
	if len(data) > 2*1024*1024 {
		if err := openExternalPath(path); err != nil {
			a.notice = err.Error()
		}
		return
	}
	a.previewTitle = path
	a.previewText = string(data)
	a.previewDiff = nil
	a.previewOpen = true
}
func (a *desktop) previewView(c *ui.Context) {
	pageDialogBase(c, &a.previewOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 100.0/255.0))
		height := c.Root().Bounds().H
		if height == 0 {
			height = 838
		}
		panel.Column().Width(920).MaxWidthPercent(92).Height(min(float32(680), height*.8)).Radius(16).Background(c.Theme().Background).Border(0.5, c.Theme().Border).Label(officialText(c, "内容预览"))
		ui.Row(c).FillWidth().Height(52).Padding(0, 16).AlignItems(ui.Center).Gap(12).Children(func() {
			fileTypeImage(c, "other", 16)
			appText(c, a.previewTitle).SingleLine().Grow(1).MinWidth(0)
			if iconButton(c, "close-outline-regular", "关闭预览").Clicked() {
				a.previewOpen = false
			}
		})
		horizontalRule(c)
		if a.previewDiff != nil {
			a.previewDiff.Font = ui.Font{Family: a.chatFonts().codeFamily, Size: a.chatFonts().codeSize}
			editor.DiffView(c, a.previewDiff).Grow(1).MinHeight(0).FillWidth()
		} else {
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&a.previewScroll).Children(func() {
				appText(c, a.previewText).Font(a.chatFonts().codeFamily).FontSize(a.chatFonts().codeSize).Selectable().FillWidth().Padding(16).LineHeight(1.5)
			})
		}
		horizontalRule(c)
		ui.Row(c).FillWidth().Height(44).Padding(0, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			small(c, officialText(c, "Esc 关闭")).FontSize(12)
			ui.Spacer(c)
			if ui.Button(c, officialText(c, "复制")).Height(28).Clicked() {
				text := a.previewText
				if a.previewDiff != nil {
					text = a.previewDiff.New.String()
				}
				mygo.Clipboard.WriteText(text)
			}
		})
	})
}

// userBubbleBackground follows UserMessageBubble.module.css: the bubble is
// --dsw-specific-bubble (dark = --dsw-static-neutral-bluish-850, rgb(44,44,46)),
// radius --dsw-radius-xl = 20px, padding 10px 16px, 14/22 label-primary.
func (a *desktop) userBubbleBackground(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#2c2c2e")
	}
	if a.hostDisplay.Palette == "" || a.hostDisplay.Palette == "default" {
		return ui.Hex("#edf3fe") // --dsw-specific-bubble: deepseek-50 in light mode
	}
	return c.Theme().Surface
}
