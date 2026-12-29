package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// This file reproduces the official Turn footer and the official Turn-process
// header from ui-chat. Numbers and copy are taken from the shipped sources:
//
//   - TurnTailNodeView.tsx:57-80 + TurnTailNodeView.module.css:1-12: the footer
//     is a column with a 16px gap; its actions row adds margin-top 4px and
//     margin-left -6px to MessageIconActions.
//   - MessageIconActions.tsx:45-90 + MessageIconActions.module.css:5-94: a 28px
//     row with an 8px gap. Copy comes first; the end-info group (8px gap, 8px
//     left margin) holds the optional Turn-usage pill and then the 12px clock.
//   - TurnUsagePanel.module.css:1-79 + TurnUsagePanel.tsx:31-109: a 28px,
//     6px/8px pill (12px text, 15px data glyph, tabular digits) that opens a
//     300px stat dialog (stat-dialog.module.css:1-104).
//   - TurnProcessNodeView.tsx:20-58 + .module.css:1-62: the 33px header's
//     "已完成，用时 1分23秒" label. Numbers render in the code family; stopped
//     and failed turns replace the duration (ui-chat/src/client/locale.ts:71-73,
//     message-chrome.ts:49-64).
//   - ui-deliverables/src/client/ChangedFiles.tsx + ChangedFiles.module.css:
//     the Turn's changed-files card (60px header, 40px tile, 24px file rows,
//     fold after 4 rows).
const (
	// turnTailGap is TurnTailNodeView.module.css:1-5 root gap.
	turnTailGap = float32(16)
	// turnTailActionsTop and turnTailActionsLeft are its .actions offsets.
	// The previous body supplies 12px, or a preceding delivery supplies
	// 16px. TurnTailNodeView adds 4px in either case.
	turnTailActionsTop  = float32(4)
	turnTailActionsLeft = float32(-6)

	// Usage pill geometry from TurnUsagePanel.module.css:17-47.
	usagePillPadX = float32(8)
	usagePillPadY = float32(6)
	usagePillGap  = float32(4)

	// Usage dialog from stat-dialog.module.css:1-104.
	usageDialogWidth   = float32(300)
	usageDialogPadding = float32(16)
	usageDialogTitleLh = float32(18)
	usageDialogFont    = float32(12)

	// Changed-files card from ChangedFiles.module.css:1-47.
	changedCardHeaderHeight = float32(60)
	changedCardTileSize     = float32(40)
	changedCardRadius       = float32(16)
	changedCardTitleSize    = float32(13)
	changedCardTitleLine    = float32(20)
	changedCardStatSize     = float32(10)
	changedCardStatLine     = float32(16)
	changedCardRowMinHeight = float32(24)
	changedCardRowPathSize  = float32(12)
	changedCardRowCountSize = float32(11)
	// changedCardFoldRows is ChangedFiles.tsx's COLLAPSED_ROWS.
	changedCardFoldRows = 4
)

// officialStreamText picks the English copy when the locale is English; the
// strings are the official ui-chat / ui-deliverables dictionaries
// (ui-chat/src/client/locale.ts, ui-deliverables/src/client/locales.ts).
func officialStreamText(c *ui.Context, zh, en string) string {
	return localizedText(c, zh, en)
}

// officialBorderL1 is --dsw-alias-border-l1 (design-platform.css:195, :347).
func officialBorderL1(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.06)
	}
	return ui.RGBA(0, 0, 0, 0.04)
}

// officialBorderL2 is --dsw-alias-border-l2 (design-platform.css:197, :349).
func officialBorderL2(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.12)
	}
	return ui.RGBA(0, 0, 0, 0.10)
}

// officialCardLayer1 is --dsw-alias-bg-layer-1: neutral-bluish-875 in dark,
// neutral-bluish-00 in light (design-platform.css:333, :181 with :74, :56).
func officialCardLayer1(dark bool) ui.Color {
	if dark {
		return ui.Hex("#232324")
	}
	return ui.Hex("#ffffff")
}

// officialCardFill is --dsw-alias-card-fill: neutral-850 / neutral-50
// (design-platform.css:372, :220).
func officialCardFill(dark bool) ui.Color {
	if dark {
		return ui.Hex("#212123")
	}
	return ui.Hex("#fafafa")
}

// officialCardTileFill is --dsw-alias-card-tile-fill, a 5% white wash in dark
// and a 50% white wash in light (design-platform.css:374, :222).
func officialCardTileFill(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.05)
	}
	return ui.RGBA(255, 255, 255, 0.5)
}

// officialCodeBlockSurface is --dsw-alias-markdown-code-block:
// neutral-bluish-900 in dark and neutral-bluish-50 in light
// (design-platform.css:419, :267 with :75, :65).
func officialCodeBlockSurface(dark bool) ui.Color {
	if dark {
		return ui.Hex("#1b1b1c")
	}
	return ui.Hex("#f9fafb")
}

// runDurationPart is one piece of formatRunDuration's output
// (ui-chat/src/client/chat/message-chrome.ts:49-64): numeric pieces render in
// the code family (TurnProcessNodeView.module.css:52-55).
type runDurationPart struct {
	text    string
	numeric bool
}

// runDurationParts is formatRunDuration: whole seconds, no leading zero units,
// minutes from 60 seconds and hours from 60 minutes.
func runDurationParts(elapsedMs int64, english bool) []runDurationPart {
	total := elapsedMs / 1000
	if total < 0 {
		total = 0
	}
	hours := total / 3600
	minutes := total / 60 % 60
	seconds := total % 60
	units := [3]string{"秒", "分", "小时"}
	if english {
		// en's minute/hour units carry a trailing space (locale.ts:423-425).
		units = [3]string{"s", "m ", "h "}
	}
	parts := make([]runDurationPart, 0, 6)
	if hours > 0 {
		parts = append(parts, runDurationPart{strconv.FormatInt(hours, 10), true}, runDurationPart{units[2], false})
	}
	if total >= 60 {
		parts = append(parts, runDurationPart{strconv.FormatInt(minutes, 10), true}, runDurationPart{units[1], false})
	}
	parts = append(parts, runDurationPart{strconv.FormatInt(seconds, 10), true}, runDurationPart{units[0], false})
	return parts
}

// A tool can fail and be retried successfully, or finish before a turn is
// cancelled. Prefer the recorded turn outcome over the individual tool states.
func (a *desktop) processTitle(c *ui.Context, messages []transcriptMessage) (string, []runDurationPart) {
	turn, known := a.processTurn(messages)
	if _, closed := a.sessionMeta.turnEnds[turn]; !known || !closed {
		return officialText(c, processLabel(messages)), nil
	}
	if a.sessionMeta.turnStopped[turn] {
		return officialStreamText(c, "已停止", "Stopped"), nil
	}
	if a.sessionMeta.turnFailed[turn] {
		return officialStreamText(c, "处理失败", "Failed"), nil
	}
	if ms, ok := a.sessionMeta.turnElapsedMs(turn); ok {
		return officialStreamText(c, "已完成，用时 ", "Completed in "),
			runDurationParts(ms, officialLanguageID(c.Locale()) == "en")
	}
	return officialStreamText(c, "已完成", "Completed"), nil
}

// processTurn resolves the Turn a process group belongs to. Tool rows are the
// usual first row of a group and carry a call id; reasoning rows carry their
// assistant/message seq. A group that spans Turns cannot happen (a reply or a
// user row closes it), so the first known Turn is authoritative.
func (a *desktop) processTurn(messages []transcriptMessage) (int, bool) {
	for _, message := range messages {
		if turn, ok := a.sessionMeta.turnOfMessage(message); ok {
			return turn, true
		}
	}
	return 0, false
}

// processTitleView applies processTitle to a 33px header label, rendering the
// duration numbers in the code family as TurnProcessNodeView.module.css:52-55
// does.
func (a *desktop) processTitleView(c *ui.Context, messages []transcriptMessage, color ui.Color) ui.Element {
	title, parts := a.processTitle(c, messages)
	fonts := a.chatFonts()
	row := ui.Row(c).AlignItems(ui.Center).Shrink(1).MinWidth(0)
	row.Children(func() {
		appText(c, title).FontSize(14).FixedLineHeight(disclosureRowHeight).TextColor(color).
			SingleLine().Shrink(1).MinWidth(0)
		for _, part := range parts {
			text := appText(c, part.text).FontSize(14).FixedLineHeight(disclosureRowHeight).TextColor(color).Shrink(0)
			if part.numeric {
				text.Font(fonts.codeFamily)
			}
			text.SingleLine()
		}
	})
	return row
}

// turnMaxTokensView is TurnMaxTokensItem (MessageItem.tsx:149-162): the same
// 10px-dot row as a Turn error, with the warning tone title and the "continue"
// hint under it.
func (a *desktop) turnMaxTokensView(c *ui.Context) {
	ui.Row(c).FillWidth().Padding(2, 0).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Margin(5, 0, 0, 0).Background(c.Theme().Warning)
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
			appText(c, officialStreamText(c, "已达到输出 token 上限", "Output token limit reached")).
				FontSize(13).FixedLineHeight(20).FontWeight(600).
				TextColor(c.Theme().Warning).Margin(0, 6, 0, 0).Shrink(0)
			appText(c, officialStreamText(c, "回答被截断，已有输出保留在对话中。发送“继续”可让模型接着输出。",
				"The reply was cut off; earlier output is preserved in the conversation. Send \"continue\" to let the model resume.")).
				FontSize(13).FixedLineHeight(20).TextColor(labelSecondary).Grow(1).MinWidth(0)
		})
	})
}

// turnTailTurn identifies the turn tail row: the Turn's last settled assistant
// text row, once the Turn has ended. Official turn-tail is its own node built on
// turn/end with the last content-bearing Assistant as its closing message
// (conversation-nodes/turn-tail.ts:63-101); a row-attached tail is this
// renderer's equivalent and keeps the same trigger conditions.
func (a *desktop) turnTailTurn(message transcriptMessage) (int, bool) {
	if message.Role != "assistant" || message.Kind != "text" || message.Live {
		return 0, false
	}
	turn, ok := a.sessionMeta.turnOfMessage(message)
	if !ok {
		// A window loaded without its Turn events (older history, or a snapshot
		// cut before turn/start) still shows the icon actions under its last
		// settled reply; usage, duration and the changed-files card need Turn
		// facts and stay absent.
		rows := a.transcript.rows
		return -1, len(rows) > 0 && rows[len(rows)-1].ID == message.ID
	}
	if _, closed := a.sessionMeta.turnEnds[turn]; !closed {
		return 0, false
	}
	rows := a.transcript.rows
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row.Role != "assistant" || row.Kind != "text" || row.Live {
			continue
		}
		rowTurn, known := a.sessionMeta.turnOfMessage(row)
		if !known {
			continue
		}
		if rowTurn == turn {
			return turn, row.ID == message.ID
		}
		if rowTurn < turn {
			return 0, false
		}
	}
	return 0, false
}

// isLatestTurn reports whether the Turn is the timeline's last one, which is
// TurnTailNodeView's endsWithResponse condition for always-visible actions
// (TurnTailNodeView.tsx:36-42, :61). Earlier turns reveal them on hover
// (MessageIconActions.module.css:39-61).
func (a *desktop) isLatestTurn(turn int) bool {
	if turn < 0 {
		// A tail without Turn metadata can only be the window's last reply.
		return true
	}
	latest := 0
	for candidate := range a.sessionMeta.turnStarts {
		if candidate > turn {
			return false
		}
		latest = max(latest, candidate)
	}
	// A partial history may contain the newest response without its start.
	// Paging an older start into view must not move the active turn back.
	for i := len(a.transcript.rows) - 1; i >= 0; i-- {
		if candidate, ok := a.sessionMeta.turnOfMessage(a.transcript.rows[i]); ok {
			latest = max(latest, candidate)
			break
		}
	}
	return latest != 0 && turn == latest
}

// turnTailView draws one Turn's footer: plugin turn-tail contributions, the
// changed-files card, then the icon actions row. reveal hides the actions for
// earlier Turns until the row is hovered.
func (a *desktop) turnTailView(c *ui.Context, message transcriptMessage, turn int, reveal bool) {
	seq := message.ID
	if i := strings.IndexByte(seq, ':'); i >= 0 {
		seq = seq[:i]
	}
	root := ui.Column(c).FillWidth().Gap(turnTailGap)
	root.Children(func() {
		if turn >= 0 {
			// Flow order in the official ChatView: the max-tokens notice is its own
			// node before turn-tail, whose contributions (the changed-files card)
			// come before the icon actions (register-node-renderers.ts:88-101).
			if a.sessionMeta.turnMaxTokens[turn] {
				a.renderChatNode(c, chatNode{Kind: ChatNodeTurnMaxTokens})
			}
			a.turnTailContributions(c, turn, seq)
			// 官方：Card.tsx:97-127 —— 本轮以最终回答结束且轮次已结束时，卡片出现在
			// 回答下方；它是 turnTail 的贡献之一（mount.ts:42-53），排在改动文件卡
			// 之前。
			a.actionCardView(c, message, turn)
			// Deliverables order in the official turn tail: submitted plan cards
			// (ui-plan PlanCard.tsx:43-60) and delivery cards sit beside the
			// changed-files card; each section renders only from recorded data.
			a.planCardsView(c, turn)
			a.changedFilesCard(c, turn)
			a.deliverablesView(c, turn)
		}
		metrics := a.messageMetrics()
		actions := ui.Row(c).MinHeight(metrics.button).Wrap().GapX(feedbackRowGap).GapY(2).AlignItems(ui.Center).Shrink(0).
			Margin(turnTailActionsTop, 0, 0, turnTailActionsLeft)
		if !reveal {
			actions.Opacity(0)
		}
		actions.Children(func() {
			a.copyMessageAction(c, message, metrics.glyph)
			// The Like/Dislike pair sits between copy and the extra actions
			// (MessageFeedbackActions.tsx:1-8, MessageIconActions.tsx:65).
			a.messageFeedbackActions(c, message, metrics)
			a.messageExtraActions(c, message)
			a.branchMessageAction(c, message, turn, metrics)
			usage, hasUsage := a.sessionMeta.turnUsage(turn)
			showUsage := hasUsage && a.performanceUsageDetailed()
			clock := a.messageClock(c, message)
			if !showUsage && clock == "" {
				return
			}
			// Wrap the metadata together. A wrapped date must never disappear
			// into the navigation rail or leave a partial year on screen.
			ui.Row(c).MaxWidthPercent(100).MinWidth(0).Gap(8).Padding(0, 0, 0, 8).AlignItems(ui.Center).Children(func() {
				if showUsage {
					a.turnUsageAction(c, message, usage, metrics, clock)
				}
				a.messageClockLabel(c, clock, metrics, true)
			})
		})
	})
}

// Recency only controls visibility. A historical response can fork at its
// own turn/end when it closed the turn (TurnTailNodeView.tsx:60-79).
func (a *desktop) branchMessageAction(c *ui.Context, message transcriptMessage, turn int, metrics messageActionMetrics) {
	boundary, eligible := a.sessionMeta.replyForkBoundary(turn, message)
	available := eligible && a.client != nil && !a.opening
	label := officialText(c, "在新对话中分支")
	if !available {
		label = officialText(c, "仅可从已完成轮次的最后一条消息分支")
	} else if a.forkingSession(a.sessionID) {
		available = false
		label = officialStreamText(c, "正在创建分支…", "Creating branch…")
	}
	button := ui.ButtonBase(c).Size(metrics.button, metrics.button).Center().Shrink(0).Radius(8).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted).Disabled(!available)
	if available && button.Hovered() {
		button.Background(c.Theme().SurfaceHover).TextColor(labelSecondary)
	}
	button.Children(func() {
		glyph(c, "branch-outline-regular", metrics.glyph)
	})
	if button.Clicked() && available {
		attributes := map[string]any{
			"session_id": a.sessionID, "parent_session_id": a.sessionID, "click_position": "footer",
		}
		if message.MessageID != "" {
			attributes["parent_message_id"] = message.MessageID
		}
		a.trackProductEvent("branch_session_click", attributes)
		a.forkSessionAt(a.sessionID, boundary)
	}
}

// performanceUsageDetailed is the ui-chat setting's mode
// (chat-settings.ts:58-65): detailed shows the Turn usage pill, compact does
// not. Absence is detailed, the official default.
func (a *desktop) performanceUsageDetailed() bool {
	return a.chatPreference("performanceUsage") != "compact"
}

// turnTailContributions renders the official `conversation.chat.turnTail` list
// seat (ui-chat/src/client/contract/slots.ts:506) from installed native plugins.
// The owner props are TurnTailOwnerProps {turn, seq} (TurnTailNodeView.tsx:48);
// openFile is a callback the native runtime cannot carry across the JS boundary
// yet, so a contribution that requires it receives none.
func (a *desktop) turnTailContributions(c *ui.Context, turn int, seq string) {
	for _, contribution := range nativeSlots.Conversation() {
		if contribution.Name != "conversation.chat.turnTail" || contribution.Render == nil {
			continue
		}
		contribution.Render(c, map[string]any{"turn": chatNodeTurnProp(turn), "seq": chatNodeSeqProp(seq)})
	}
}

// messageExtraActions renders `conversation.chat.assistant-actions` list entries
// between the copy control and the end-info group, the place official
// MessageIconActions.tsx:65 reserves for `extraActions`. Its owner props are
// {messageId} (ui-chat/src/client/contract/slots.ts:507-512).
func (a *desktop) messageExtraActions(c *ui.Context, message transcriptMessage) {
	// Anonymous partials have no durable target. A row key is an event
	// position and must never be sent to a per-message plugin as an ID.
	if message.MessageID == "" {
		return
	}
	for _, contribution := range nativeSlots.Conversation() {
		if contribution.Name != "conversation.chat.assistant-actions" || contribution.Render == nil {
			continue
		}
		contribution.Render(c, map[string]any{"messageId": message.MessageID})
	}
}

// exactTokenCount is token-format.ts:23-30 with the Chinese dictionary's ","
// group separator (ui-chat/src/client/locale.ts:80). The compact form is
// compactTokenCount (official_footer.go), whose rounding is token-format.ts:9-15.
func exactTokenCount(value int64) string {
	digits := strconv.FormatInt(value, 10)
	var groups []string
	for end := len(digits); end > 0; end -= 3 {
		start := end - 3
		if start < 0 {
			start = 0
		}
		groups = append([]string{digits[start:end]}, groups...)
	}
	return strings.Join(groups, ",")
}

// tokenCountLabel is t('message.turnUsage.count', {count}) — "{count} tok"
// (ui-chat/src/client/locale.ts:205).
func tokenCountLabel(count string) string { return count + " tok" }

// turnUsageAction is TurnUsagePanel: a 28px pill that opens the 300px stat
// dialog. The pill label is t('message.turnUsage.consumed', {total}) = "用量
// {total}" (locale.ts:196-205).
func (a *desktop) turnUsageAction(c *ui.Context, message transcriptMessage, usage turnTokenUsage, metrics messageActionMetrics, clock string) {
	key := "usage:" + message.ID
	open := a.expanded[key]
	total := tokenCountLabel(compactTokenCount(usage.TotalTokens))
	label := officialStreamText(c, "用量 ", "Usage ") + total
	// Reserve a complete timestamp. Remove the redundant prefix before
	// dropping the reading, and keep the full value on the control.
	visible := label
	available := a.chatReadingWidth(c) - turnTailActionsLeft
	if available < 480 {
		measure := func(text string) float32 {
			w, _ := c.MeasureText(0, ui.Span{Text: text, Size: metrics.secondary - 1})
			return w
		}
		available -= 8 + 2*usagePillPadX + metrics.glyph - 1 + usagePillGap
		if clock != "" {
			available -= 8 + measure(clock)
		}
		if measure(label) > available {
			visible = total
			if measure(total) > available {
				visible = ""
			}
		}
	}
	pill := ui.ButtonBase(c).Height(metrics.button).Padding(usagePillPadY, usagePillPadX).
		Gap(usagePillGap).Row().AlignItems(ui.Center).Radius(8).MinWidth(metrics.glyph + 2*usagePillPadX).Shrink(1).Tooltip(label).
		TextColor(c.Theme().TextMuted).Label(officialStreamText(c, "本轮用量", "Turn usage")).Cursor(ui.CursorPointer)
	if pill.Hovered() || open {
		pill.Background(c.Theme().SurfaceHover)
	}
	pill.Children(func() {
		glyph(c, "database-outline-regular", metrics.glyph-1).Shrink(0)
		if visible != "" {
			appText(c, visible).FontSize(metrics.secondary - 1).FixedLineHeight(metrics.line).SingleLine().MinWidth(0).Shrink(1)
		}
	})
	if pill.Clicked() {
		a.setExpanded(key, !open)
		open = !open
	}
	ui.PopoverBase(c, pill, &open, func(panel ui.Element) {
		a.turnUsageDialog(c, panel, usage)
	})
	if open != a.expanded[key] {
		a.setExpanded(key, open)
	}
}

// turnUsageDialog draws stat-dialog.module.css's panel: heading row with the
// exact total, a hairline, then label/value rows.
func (a *desktop) turnUsageDialog(c *ui.Context, panel ui.Element, usage turnTokenUsage) {
	panel.Column().Width(usageDialogWidth).Padding(usageDialogPadding).Radius(changedCardRadius).
		Background(surfaceMenu(c.Theme().Dark)).Border(0.5, officialBorderL1(c.Theme().Dark)).
		TextColor(c.Theme().TextMuted).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Gap(16).Margin(0, 0, 8, 0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				glyph(c, "database-outline-regular", 14).TextColor(c.Theme().TextMuted)
				appText(c, officialStreamText(c, "本轮用量", "Turn usage")).FontSize(usageDialogFont).
					FixedLineHeight(usageDialogTitleLh).FontWeight(500).TextColor(c.Theme().Text)
			})
			appText(c, tokenCountLabel(exactTokenCount(usage.TotalTokens))).FontSize(usageDialogFont).
				FixedLineHeight(usageDialogTitleLh).FontWeight(500).TextColor(c.Theme().Text).Shrink(0)
		})
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(c.Theme().Dark)).Margin(0, 0, 10, 0)
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			if len(usage.Routes) > 0 {
				usageDialogRouteRow(c, officialStreamText(c, "提供方 / 模型", "Provider / model"), strings.Join(usage.Routes, ", "))
			}
			if usage.HasCacheRead && usage.TotalTokens-usage.OutputTokens > 0 {
				if percent, ok := cacheHitPercent(usage.CacheReadTokens, usage.TotalTokens-usage.OutputTokens); ok {
					usageDialogRow(c, officialStreamText(c, "缓存命中", "Cache hit"), percent+"%")
				}
			}
			usageDialogRow(c, officialStreamText(c, "未缓存输入", "Uncached input"), tokenCountLabel(exactTokenCount(usage.UncachedInputTokens)))
			if usage.HasCacheRead {
				usageDialogRow(c, officialStreamText(c, "缓存读取", "Cached input"), tokenCountLabel(exactTokenCount(usage.CacheReadTokens)))
			}
			if usage.HasCacheWrite {
				usageDialogRow(c, officialStreamText(c, "缓存写入", "Cache write"), tokenCountLabel(exactTokenCount(usage.CacheWriteTokens)))
			}
			reasoning := ""
			if usage.HasReasoning {
				reasoning = officialStreamText(c, "（其中推理 "+tokenCountLabel(exactTokenCount(usage.ReasoningTokens))+"）",
					" ("+tokenCountLabel(exactTokenCount(usage.ReasoningTokens))+" reasoning)")
			}
			usageDialogRowWithSuffix(c, officialStreamText(c, "输出", "Output"), tokenCountLabel(exactTokenCount(usage.OutputTokens)), reasoning)
		})
	})
}

func usageDialogRow(c *ui.Context, label, value string) {
	usageDialogRowWithSuffix(c, label, value, "")
}

func usageDialogRouteRow(c *ui.Context, label, value string) {
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
		appText(c, label).FontSize(usageDialogFont).FixedLineHeight(usageDialogTitleLh).
			TextColor(c.Theme().TextMuted).Shrink(0).MinWidth(76)
		ui.Spacer(c)
		appText(c, value).FontSize(usageDialogFont).FixedLineHeight(usageDialogTitleLh).
			TextColor(labelSecondary).MaxWidth(usageDialogWidth - 2*usageDialogPadding - 92)
	})
}

func usageDialogRowWithSuffix(c *ui.Context, label, value, suffix string) {
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
		appText(c, label).FontSize(usageDialogFont).FixedLineHeight(usageDialogTitleLh).
			TextColor(c.Theme().TextMuted).Shrink(0).MinWidth(76)
		ui.Spacer(c)
		ui.Row(c).Gap(0).AlignItems(ui.End).Shrink(0).Children(func() {
			appText(c, value).FontSize(usageDialogFont).FixedLineHeight(usageDialogTitleLh).
				TextColor(labelSecondary)
			if suffix != "" {
				appText(c, suffix).FontSize(usageDialogFont).FixedLineHeight(usageDialogTitleLh).
					TextColor(c.Theme().TextMuted).Shrink(0)
			}
		})
	})
}

// cacheHitPercent mirrors formatCacheHitPercent's one-decimal mode
// (token-format.ts:33-97): a partial hit never rounds up to 100%, so a hit that
// would print 100.0 keeps enough nines to stay honest.
func cacheHitPercent(cacheReadTokens, promptTokens int64) (string, bool) {
	if promptTokens <= 0 {
		return "", false
	}
	missed := promptTokens - cacheReadTokens
	if missed <= 0 {
		return "100", true
	}
	units := roundedPercentUnits(cacheReadTokens, promptTokens, 1)
	if units < 1000 {
		return strconv.FormatFloat(float64(units)/10, 'f', -1, 64), true
	}
	places := 1
	gap := missed * 200
	for gap <= promptTokens/10 {
		gap *= 10
		places++
	}
	loss := int64(5)
	for n := int64(1); n < 5; n++ {
		factor := 2*n + 1
		threshold := factor*(promptTokens/10) + factor*(promptTokens%10)/10
		if gap <= threshold {
			loss = n
			break
		}
	}
	return "99." + strings.Repeat("9", places-1) + strconv.FormatInt(10-loss, 10), true
}

// roundedPercentUnits is token-format.ts:33-50's binary search in integer math.
func roundedPercentUnits(cacheReadTokens, denominator int64, decimalPlaces int) int64 {
	unitsPerPercent := int64(1)
	if decimalPlaces == 1 {
		unitsPerPercent = 10
	}
	scale := unitsPerPercent * 100
	doubledScale := scale * 2
	quotient, remainder := denominator/doubledScale, denominator%doubledScale
	lower, upper := int64(0), scale
	for lower < upper {
		candidate := (lower + upper + 1) / 2
		factor := candidate*2 - 1
		threshold := factor*quotient + (factor*remainder+doubledScale-1)/doubledScale
		if cacheReadTokens >= threshold {
			lower = candidate
		} else {
			upper = candidate - 1
		}
	}
	return lower
}

// changedFile is one row of the Turn's changed-files card.
type changedFile struct {
	path          string
	display       string
	added         int
	removed       int
	diff          *fileDiff
	binary        bool
	oversized     bool
	originalIndex int
	seq           int64
	state         string
}

// turnChangedFiles is the card's fallback when the Host announced no
// workspace/changes summary for the Turn: one row per path from the recorded
// tool diffs, line counts summed (presentation.go's fileDiff). A Host summary
// wins whenever one covers the Turn (reviewChangedFiles).
func (a *desktop) turnChangedFiles(turn int) []changedFile {
	var files []changedFile
	for i := range a.transcript.rows {
		row := a.transcript.rows[i]
		if row.Tool == nil || len(row.Tool.Diffs) == 0 {
			continue
		}
		rowTurn, ok := a.sessionMeta.turnOfMessage(row)
		if !ok || rowTurn != turn {
			continue
		}
		for index := range row.Tool.Diffs {
			diff := &row.Tool.Diffs[index]
			display := a.displayToolPath(diff.Path)
			found := false
			for j := range files {
				if files[j].display == display {
					files[j].added += row.Tool.Added
					files[j].removed += row.Tool.Removed
					found = true
					break
				}
			}
			if found {
				continue
			}
			added, removed := row.Tool.Added, row.Tool.Removed
			if len(row.Tool.Diffs) > 1 {
				// Several hunks in one call: count each path's own lines.
				oldText := ""
				if diff.OldText != nil {
					oldText = *diff.OldText
				}
				added, removed = lineChanges(oldText, diff.NewText)
			}
			files = append(files, changedFile{path: diff.Path, display: display, added: added, removed: removed, diff: diff, originalIndex: len(files)})
		}
	}
	return files
}

// changedFilesCard is ui-deliverables' ChangedFiles card: a filled 60px header
// (40px tile, 13px title, 10px line counts that give way to the preview hint on
// hover), a 0.5px l2 divider, 24px file rows, and a fold control after four
// rows (ChangedFiles.module.css:1-47, ChangedFiles.tsx:19-108).
func (a *desktop) changedFilesCard(c *ui.Context, turn int) {
	view := a.reviewChangedFilesView(turn)
	if view.status == changedFilesLoading {
		return
	}
	if view.status == changedFilesMissing {
		appText(c, officialStreamText(c, "改动不可用", "Changes unavailable")).
			FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
		return
	}
	if view.status == changedFilesError {
		ui.Row(c).FillWidth().Margin(4, 0, 0, 0).Padding(8, 10).Gap(8).
			AlignItems(ui.Center).Children(func() {
			appText(c, officialStreamText(c, "读取失败", "Failed to read changes")).
				FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).Grow(1)
			if ui.Button(c, officialStreamText(c, "重试", "Retry")).Height(28).Clicked() {
				a.retryChangedFiles(turn)
			}
		})
		return
	}
	files := view.files
	if len(files) == 0 {
		return
	}
	dark := c.Theme().Dark
	key := "changes:" + strconv.Itoa(turn)
	expanded := a.expanded[key]
	foldable := len(files) > changedCardFoldRows
	rows := files
	if foldable && !expanded {
		rows = files[:changedCardFoldRows]
	}
	single := view.total == 1 && len(files) == 1
	card := ui.Column(c).FillWidth().Margin(4, 0, 0, 0).Clip().
		Border(0.5, officialBorderL2(dark)).Radius(changedCardRadius).
		Background(officialCardLayer1(dark)).TextColor(c.Theme().Text)
	if single {
		card.BorderColor(officialBorderL1(dark))
	}
	added, removed := view.added, view.deleted
	card.Children(func() {
		header := ui.ButtonBase(c).Row().FillWidth().Height(changedCardHeaderHeight).
			Padding(8, 10).Gap(10).AlignItems(ui.Center).Background(officialCardFill(dark)).
			Cursor(ui.CursorPointer).Label(officialStreamText(c, "本轮改动", "Turn changes"))
		if header.Hovered() {
			header.Background(officialCardFillHover(dark))
		}
		header.Children(func() {
			ui.Box(c).Size(changedCardTileSize, changedCardTileSize).Shrink(0).Center().
				Border(0.5, officialBorderL1(dark)).Radius(10).Background(officialCardTileFill(dark)).Children(func() {
				fileTypeImage(c, "other", 20).TextColor(c.Theme().TextMuted)
			})
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				title := ""
				if single {
					title = officialStreamText(c, "已编辑 "+fileBaseName(files[0].display), "Edited "+fileBaseName(files[0].display))
				} else {
					title = officialStreamText(c, fmt.Sprintf("已编辑 %d 个文件", view.total), fmt.Sprintf("Edited %d files", view.total))
				}
				appText(c, title).FontSize(changedCardTitleSize).FixedLineHeight(changedCardTitleLine).
					FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if single {
						changedFileStateLabels(c, files[0])
					}
					if header.Hovered() {
						appText(c, officialStreamText(c, "在侧边栏预览", "Preview in sidebar")).FontSize(changedCardStatSize).
							FixedLineHeight(changedCardStatLine).TextColor(c.Theme().TextMuted).SingleLine()
						return
					}
					a.changedCounts(c, added, removed, changedCardStatSize, changedCardStatLine)
				})
			})
		})
		if header.Clicked() {
			a.openReviewTab(turn, 0)
		}
		if single {
			a.shelfChangedFile(c, header, files[0])
			a.changedFileHover(c, header, turn, 0, card.Bounds().W, files[0])
			return
		}
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
		for index, file := range rows {
			index, file := index, file
			row := ui.ButtonBase(c).Row().FillWidth().MinHeight(changedCardRowMinHeight).
				Padding(7, 18, 7, 14).Gap(10).AlignItems(ui.Center).Label(file.display).Cursor(ui.CursorPointer)
			if row.Hovered() {
				row.Background(c.Theme().SurfaceHover)
			}
			row.Children(func() {
				appText(c, file.display).FontSize(changedCardRowPathSize).FixedLineHeight(18).
					SingleLine().Grow(1).MinWidth(0)
				changedFileStateLabels(c, file)
				a.changedCounts(c, file.added, file.removed, changedCardRowCountSize, 18)
			})
			if row.Clicked() {
				a.openReviewTab(turn, index)
			}
			a.shelfChangedFile(c, row, file)
			a.changedFileHover(c, row, turn, index, card.Bounds().W, file)
		}
		if !foldable {
			return
		}
		toggle := ui.ButtonBase(c).Row().FillWidth().Padding(10, 18, 10, 14).Gap(4).
			AlignItems(ui.Center).TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer).
			Label(officialStreamText(c, "全部改动文件", "All changed files"))
		if toggle.Hovered() {
			toggle.Background(c.Theme().SurfaceHover)
		}
		toggle.Children(func() {
			text := officialStreamText(c, fmt.Sprintf("全部 %d 个文件", view.total), fmt.Sprintf("All %d files", view.total))
			if expanded {
				text = officialStreamText(c, "收起", "Collapse")
			}
			appText(c, text).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
			if expanded {
				glyph(c, "chevron-up-outline-regular", 14).TextColor(c.Theme().TextMuted)
			} else {
				glyph(c, "chevron-down-outline-regular", 14).TextColor(c.Theme().TextMuted)
			}
		})
		if toggle.Clicked() {
			a.setExpanded(key, !expanded)
		}
	})
}

// init installs the skill tool row after the seat's own registrations.
//
// 官方：ui-skill/src/client/index.ts 把 SkillRow 注册为 `skill` 工具的 toolview，
// ui-tool 的 tool-call 键在同一位置渲染其余工具（official_stream_nodes.go:136-140
// 对应 ToolCallTree）。Go 的 init 顺序按文件名，本文件的 init 在
// official_stream_nodes.go 之后运行，所以这里是覆盖 tool-call 键的唯一位置：
// `skill` 调用走专用行，其余原样交回 toolView（richview.go 归 conv-stream 块，
// 本块不改它）。
func init() { installSkillToolRow() }

// officialCardFillHover is --dsw-alias-card-fill-hover: neutral-800 / neutral-100
// (design-platform.css:373, :221).
func officialCardFillHover(dark bool) ui.Color {
	if dark {
		return ui.Hex("#2a2a2c")
	}
	return ui.Hex("#f0f0f1")
}

func changedFileStateLabels(c *ui.Context, file changedFile) {
	if file.binary {
		appText(c, officialStreamText(c, "二进制", "Binary")).FontSize(11).
			FixedLineHeight(16).TextColor(c.Theme().TextMuted).SingleLine().Shrink(0)
	}
	if file.oversized {
		appText(c, officialStreamText(c, "过大", "Oversized")).FontSize(11).
			FixedLineHeight(16).TextColor(c.Theme().TextMuted).SingleLine().Shrink(0)
	}
}

// changedCounts draws the +N / −N pair in the card's semantic colors
// (ChangedFiles.module.css:29-31): success green and error red, code family.
func (a *desktop) changedCounts(c *ui.Context, added, removed int, size, line float32) {
	fonts := a.chatFonts()
	ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
		appText(c, fmt.Sprintf("+%d", added)).Font(fonts.codeFamily).FontSize(size).FixedLineHeight(line).
			TextColor(c.Theme().Success).Shrink(0)
		appText(c, fmt.Sprintf("−%d", removed)).Font(fonts.codeFamily).FontSize(size).FixedLineHeight(line).
			TextColor(c.Theme().Danger).Shrink(0)
	})
}

// fileBaseName is the card title's file name, from turn-deliverables.ts basename.
func fileBaseName(path string) string {
	if index := strings.LastIndexAny(path, "\\/"); index >= 0 {
		return path[index+1:]
	}
	return path
}

// previewChangedFile opens the recorded diff in the existing preview dialog's
// editor.DiffView, the review surface this build already has (richview.go's
// showDiff).
func (a *desktop) previewChangedFile(file changedFile) {
	if file.diff == nil {
		return
	}
	a.showDiff(*file.diff, 0)
}
