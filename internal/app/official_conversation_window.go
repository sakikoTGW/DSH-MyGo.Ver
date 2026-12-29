package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// A long Session is materialised in windows: the newest window renders on open
// and older ones are folded in only when the reader scrolls to the top. The
// cost of opening a Session therefore depends on the window, not on how many
// messages it accumulated.
const (
	// conversationInitialWindow is how many trailing messages the first frame
	// renders.
	conversationInitialWindow = 120
	// conversationOlderWindow is how many older messages one scroll-to-top
	// folds in. Each load projects one batch and reindexes the displayed rows.
	conversationOlderWindow = 80
)

// A window of metadata or hidden tool events can have no visible rows even
// though the session has older messages. Keep the conversation and its pager.
func (a *desktop) hasChatHistory() bool {
	return len(a.transcript.rows) != 0 || a.hasOlderHistory() ||
		len(a.queueDockRows()) != 0 || len(a.pendingSteering()) != 0
}

func (a *desktop) hasOlderHistory() bool {
	return len(a.historyBacklog) != 0 || a.historyBefore > 0
}

// loadOlderHistoryAtTop folds the next older window in when the reader has
// reached the top. It runs before this frame's rows are built, so the newly
// materialised messages are part of the list that is about to render.
func (a *desktop) loadOlderHistoryAtTop() {
	if !a.hasOlderHistory() || !a.chatLaidOut || a.historyPageError || a.historyCancel != nil {
		return
	}
	first, _ := a.timeline.Visible()
	if first > 1 || a.timeline.AtEnd() {
		return
	}
	a.loadOlderHistory()
}

// A short page has no upward scroll gesture. Offer the same operation at the
// start of the list even when all recent events were hidden by projection.
func (a *desktop) earlierHistoryButton(c *ui.Context) {
	label := officialStreamText(c, "加载更早的消息", "Load earlier messages")
	if a.historyCancel != nil {
		label = officialStreamText(c, "正在加载…", "Loading…")
	} else if a.historyPageError {
		label = officialStreamText(c, "加载失败，点击重试", "Could not load. Retry")
	}
	button := ui.ButtonBase(c.Key("earlier-history")).Height(32).Padding(0, 12).Radius(16).
		AlignSelf(ui.Center).Center().Label(label).Cursor(ui.CursorPointer).Disabled(a.historyCancel != nil)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() { appText(c, label).FontSize(13).TextColor(c.Theme().Accent) })
	if button.Clicked() {
		a.loadOlderHistory()
		c.Invalidate()
	}
}

const (
	chatBottomSize   = 34
	chatBottomOffset = 16
	chatEdgeInset    = 12
	chatSideGutter   = chatEdgeInset + chatBottomSize + 2
)

// chatTailStamp identifies the latest assistant reply we have shown at the
// live tail. Stream text grows under one live ID; the settled row replaces it
// with a durable ID. History paging and disclosure changes leave it untouched.
type chatTailStamp struct {
	id          string
	length      int
	messageID   string
	attachments int
	live        bool
}

func (a *desktop) latestChatTailStamp() chatTailStamp {
	for i := len(a.transcript.rows) - 1; i >= 0; i-- {
		m := a.transcript.rows[i]
		if m.Role != "assistant" || m.Kind != "text" || (m.Text == "" && len(m.Attachments) == 0) {
			continue
		}
		return chatTailStamp{
			id: m.ID, length: len(m.Text), messageID: m.MessageID,
			attachments: len(m.Attachments), live: m.Live,
		}
	}
	return chatTailStamp{}
}

// updateChatTailNotice tracks a new reply arriving while the reader is away
// from the live tail. It is called before the list draws so the scroll-to-bottom
// control can show the pending reply in the same frame that receives it.
func (a *desktop) updateChatTailNotice() {
	if a.chatTailSession != a.sessionID || a.chatTailProject != a.project.Path {
		a.chatTailSession = a.sessionID
		a.chatTailProject = a.project.Path
		a.chatTailSeen = a.latestChatTailStamp()
		a.chatTailUnread = false
		return
	}
	tail := a.latestChatTailStamp()
	if a.chatTailUnread {
		// A view can be rebuilt before the list consumes ScrollToInset. Until
		// the new position is laid out, AtEnd can still refer to the last chat.
		if _, _, ready := a.timeline.VisibleAnchor(); !a.chatLaidOut || !ready {
			return
		}
	}
	if !a.chatLaidOut || a.timeline.AtEnd() {
		a.chatTailSeen = tail
		a.chatTailUnread = false
		return
	}
	if a.chatTailSeen != tail && tail.id != "" {
		a.chatTailSeen = tail
		a.chatTailUnread = true
	}
}

// chatReadingWidth mirrors the centered row's cap and the two rail gutters.
func (a *desktop) chatReadingWidth(c *ui.Context) float32 {
	width, _ := c.Size()
	width -= a.sidebarWidth(c) + a.rightbarColumnWidth(c)
	if a.sessionPanel.overlay {
		width -= a.sessionPanelLayout(c).inset
	}
	return max(0, min(a.conversationWidth(c), width-2*chatSideGutter))
}

func (a *desktop) returnToBottom(c *ui.Context, bounds ui.Rect) {
	if a.timeline.AtEnd() || bounds.H < chatBottomOffset+chatBottomSize {
		return
	}
	label := officialStreamText(c, "回到底部", "Scroll to bottom")
	unread := a.chatTailUnread
	// Prefer the gutter so the button doesn't cover the last line of a
	// right-aligned question. Leave room for the scrollbar in narrow panes.
	gutter := max(float32(chatSideGutter), (bounds.W-a.conversationWidth(c))/2)
	showLabel := false
	labelText := ""
	pillWidth := float32(chatBottomSize)
	if unread {
		labelText = officialStreamText(c, "有新回复", "New reply")
		fonts := a.chatFonts()
		w, _ := ui.ShapeText(labelText, ui.Font{Family: fonts.textFamily, Size: 12, LineHeight: 20.0 / 12}, 1_000_000).Size()
		pillWidth = 12 + 16 + 6 + w + 12 + 8
		if gutter >= pillWidth+2*chatEdgeInset {
			showLabel = true
		} else {
			pillWidth = chatBottomSize
		}
	}
	tooltip := label
	if unread {
		tooltip = officialStreamText(c, "回到底部 · 有新回复", "Scroll to bottom · New reply")
	}
	inset := max(float32(chatEdgeInset), gutter-pillWidth-chatEdgeInset)
	button := ui.ButtonBase(c.Key("chat-bottom")).Absolute().Right(inset).Bottom(chatBottomOffset).
		Height(chatBottomSize).MinWidth(chatBottomSize).Radius(chatBottomSize/2).Cursor(ui.CursorPointer).Label(label).Tooltip(tooltip).
		Background(c.Theme().Surface).Border(.5, officialBorderL2(c.Theme().Dark)).
		Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, .15))
	if showLabel {
		button.Width(pillWidth).Row().Gap(6).Padding(0, 12).AlignItems(ui.Center).Justify(ui.Center)
	} else {
		button.Size(chatBottomSize, chatBottomSize).Center()
	}
	if unread {
		button.Description(tooltip)
	}
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		glyph(c, "chevron-down-outline-regular", 16).TextColor(c.Theme().Text)
		if showLabel {
			appText(c, labelText).FontSize(12).FontWeight(500).FixedLineHeight(20).TextColor(c.Theme().Text).SingleLine().Shrink(0)
		}
		if unread && !showLabel {
			ui.Box(c).Size(8, 8).Radius(4).Absolute().Right(6).Top(6).Background(c.Theme().Accent)
		}
	})
	if button.Clicked() {
		a.chatTailUnread = false
		a.chatTailSeen = a.latestChatTailStamp()
		a.timeline.ScrollToEnd()
	}
}

// loadOlderHistory prepends the next older window while the keyed list keeps
// the reader's position on the same row.
func (a *desktop) loadOlderHistory() bool {
	for len(a.historyBacklog) > 0 {
		start := max(0, len(a.historyBacklog)-conversationOlderWindow)
		batch := a.historyBacklog[start:]
		a.historyBacklog = a.historyBacklog[:start]

		// Project the older messages separately so their metadata cannot
		// replace the Session's current state.
		var older transcript
		older.set(nil)
		older.actionCardInheritedEventCount = a.transcript.actionCardInheritedEventCount
		meta := a.sessionState()
		for _, message := range batch {
			older.applyHistory(message)
			a.applyTrajectoryEvent(message.Raw)
			meta.recordHistoryEvent(message.Raw)
		}
		// This slice is owned by the backlog. A shorter slice alone would
		// keep every consumed Raw event alive in its backing array.
		clear(batch)
		if start == 0 {
			a.historyBacklog = nil
		}
		a.syncSessionState(meta)
		if a.transcript.prependHistory(older) {
			return true
		}
	}
	if a.historyBefore > 0 && a.historyCancel == nil && a.client != nil {
		a.requestHistoryPage()
	}
	return false
}

// Check the exclusive boundary before committing any part of a page. A stale
// or non-advancing cursor must never start a scroll-triggered retry loop.
func conversationPage(page dsh.HistoryPage, before int64) ([]dsh.Message, int64, error) {
	messages := make([]dsh.Message, 0, len(page.Events))
	var next int64
	last := int64(-1)
	for _, raw := range page.Events {
		var row struct {
			Seq *int64 `json:"seq"`
		}
		if json.Unmarshal(raw, &row) != nil || row.Seq == nil || *row.Seq <= last || *row.Seq >= before {
			return nil, 0, errors.New(officialHistoryProgressError)
		}
		last = *row.Seq
		if len(messages) == 0 && page.HasMore {
			next = last
		}
		messages = append(messages, dsh.Message{ID: strconv.FormatInt(last, 10), Raw: raw})
	}
	if page.HasMore && next == 0 {
		return nil, 0, errors.New(officialHistoryProgressError)
	}
	return messages, next, nil
}

func (a *desktop) requestHistoryPage() {
	client, id, before := a.client, a.sessionID, a.historyBefore
	generation := a.trajectoryLog.Generation()
	ctx, cancel := context.WithTimeout(a.appContext(), 25*time.Second)
	a.historyCancel, a.historyPageError = cancel, false
	go func() {
		defer cancel()
		page, err := client.PageHistory(ctx, id, before, 24)
		var batch []dsh.Message
		var next int64
		if err == nil {
			batch, next, err = conversationPage(page, before)
		}
		a.updateRuntimeUI(func() {
			if a.trajectoryLog.Generation() != generation || a.sessionID != id || a.historyBefore != before {
				return
			}
			a.historyCancel = nil
			if err != nil || client != a.client {
				a.historyPageError = true
				return
			}
			// Stop after one remote page even if it contains only hidden
			// records. Another page requires a new scroll or button gesture.
			a.historyBacklog, a.historyBefore = batch, 0
			a.loadOlderHistory()
			a.historyBefore = next
		})
	}()
}

// splitHistoryWindow keeps the newest window for the first frame and returns
// the older messages that stay pending.
func splitHistoryWindow(messages []dsh.Message) (shown, backlog []dsh.Message) {
	if len(messages) <= conversationInitialWindow {
		return messages, nil
	}
	cut := len(messages) - conversationInitialWindow
	return messages[cut:], append([]dsh.Message(nil), messages[:cut]...)
}

// resetHistoryWindow drops any pending older window; opening another Session or
// starting a new one must not leak the previous Session's backlog.
func (a *desktop) resetHistoryWindow() {
	if a.historyCancel != nil {
		a.historyCancel()
		a.historyCancel = nil
	}
	a.historyBefore, a.historyPageError = 0, false
	a.historyBacklog = nil
	a.chatLaidOut = false
}
