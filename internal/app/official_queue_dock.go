package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The queue dock reproduces ui-conversation's QueueDock: the pending next-turn
// messages the Host keeps in the inbox, with edit, remove and steer actions
// (QueueDock.tsx:96-260; QueueDock.module.css:1-17,44-250). The wire value is
// the official inbox projection, so no local queue is invented.

// sessionQueuedItem is one pending user message in the inbox projection.
type sessionQueuedItem struct {
	ID         string
	Text       string
	RPCID      string
	SourceKind string
	Pending    bool // local submission or steer, awaiting the Host projection
	NonText    bool
	// Images and Files count attachment blocks; the dock shows their count
	// instead of loading thumbnails, which need the session attachment reader.
	Images, Files int
	Names         []string
	Attachments   []attachmentRecord
}

func (item sessionQueuedItem) matches(id, rpcID string) bool {
	return id != "" && item.ID == id || rpcID != "" && item.RPCID == rpcID
}

func queueContains(rows []sessionQueuedItem, id, rpcID string) bool {
	return slices.ContainsFunc(rows, func(row sessionQueuedItem) bool { return row.matches(id, rpcID) })
}

func (item sessionQueuedItem) preview(c *ui.Context) string {
	if item.Text != "" {
		return item.Text
	}
	if len(item.Names) != 0 {
		return strings.Join(item.Names, "、")
	}
	return officialText(c, "排队消息图片")
}

// Host edits replace the whole message and accept only text. Even an
// unfamiliar block must survive, so only plain-text messages can be edited.
func (item sessionQueuedItem) editable() bool {
	return item.Text != "" && !item.NonText && item.Images == 0 && item.Files == 0
}

// sessionInbox is the decoded inbox projection. The dock reads next-turn only,
// as the official QueueDock does (QueueDock.tsx:116).
type sessionInbox struct {
	NextTurn []sessionQueuedItem
	NextStep []sessionQueuedItem
}

type sessionInboxWire struct {
	NextTurn []sessionQueuedWire `json:"next-turn"`
	NextStep []sessionQueuedWire `json:"next-step"`
}

type sessionQueuedWire struct {
	ID      string         `json:"id"`
	RPCID   string         `json:"rpcId"`
	Content []contentBlock `json:"content"`
	Source  struct {
		Kind  string `json:"kind"`
		RPCID string `json:"rpcId"`
	} `json:"source"`
}

func decodeSessionInbox(raw json.RawMessage) (*sessionInbox, bool) {
	if string(raw) == "null" {
		return nil, true
	}
	var wire sessionInboxWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, false
	}
	inbox := &sessionInbox{}
	for _, row := range wire.NextTurn {
		inbox.NextTurn = append(inbox.NextTurn, queuedItemFromWire(row))
	}
	for _, row := range wire.NextStep {
		inbox.NextStep = append(inbox.NextStep, queuedItemFromWire(row))
	}
	return inbox, true
}

func queuedItemFromWire(row sessionQueuedWire) sessionQueuedItem {
	item := sessionQueuedItem{ID: row.ID, RPCID: row.Source.RPCID, SourceKind: row.Source.Kind}
	if item.RPCID == "" {
		item.RPCID = row.RPCID
	}
	var text strings.Builder
	for _, block := range row.Content {
		if block.Type != "text" {
			item.NonText = true
		}
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "image", "file":
			if block.Type == "image" {
				item.Images++
			} else {
				item.Files++
			}
			if block.Attachment.Name != "" {
				item.Names = append(item.Names, block.Attachment.Name)
			}
			if att, ok := block.attachment(nil); ok {
				item.Attachments = append(item.Attachments, att)
			}
		}
	}
	item.Text = strings.TrimSpace(text.String())
	return item
}

// A durable user/message can arrive before the queue removal projection.
// Remove that occurrence only. Another client may have queued the same text.
func (m *sessionMeta) retireDeliveredQueueItem(data json.RawMessage) {
	if m.Inbox == nil || len(m.Inbox.NextTurn)+len(m.Inbox.NextStep) == 0 {
		return
	}
	var message inboxIdentity
	if json.Unmarshal(data, &message) != nil || message.Source.Kind != "user" {
		return
	}
	delivered := func(item sessionQueuedItem) bool { return item.matches(message.ID, message.Source.RPCID) }
	next := *m.Inbox
	if i := slices.IndexFunc(next.NextTurn, delivered); i >= 0 {
		next.NextTurn = slices.Delete(slices.Clone(next.NextTurn), i, i+1)
	} else if i := slices.IndexFunc(next.NextStep, delivered); i >= 0 {
		next.NextStep = slices.Delete(slices.Clone(next.NextStep), i, i+1)
	} else {
		return
	}
	m.Inbox = &next
}

func (t *transcript) forgetSteer(id, rpcID string) bool {
	for i, item := range t.steering {
		if item.matches(id, rpcID) {
			t.steering = slices.Delete(t.steering, i, i+1)
			return true
		}
	}
	return false
}

func (t *transcript) admitQueuedEchoes(previous, inbox *sessionInbox) {
	// A steer removes the next-turn item before inserting it into next-step.
	// Keep the click visible across that gap. An aborted turn can requeue it.
	t.steering = slices.DeleteFunc(t.steering, func(item sessionQueuedItem) bool {
		if queueContains(inbox.NextStep, item.ID, item.RPCID) {
			return true
		}
		return queueContains(inbox.NextTurn, item.ID, item.RPCID) &&
			(previous == nil || !queueContains(previous.NextTurn, item.ID, item.RPCID))
	})
	for i := len(t.echoes) - 1; i >= 0; i-- {
		echo := t.echoes[i]
		if index, ok := t.index[echo.id]; !ok || t.rows[index].Kind != "queued" {
			continue
		}
		if queueContains(inbox.NextTurn, "", echo.rpcID) || queueContains(inbox.NextStep, "", echo.rpcID) {
			t.dropEcho(echo.id)
		}
	}
}

// ChatFlow shows pending user steers after the live step. Keep them separate
// from the transcript so a streaming answer can still update its tail in place.
func (a *desktop) pendingSteering() []sessionQueuedItem {
	t := &a.transcript
	inbox := a.sessionMeta.Inbox
	if inbox == nil || len(inbox.NextStep) == 0 {
		return t.steering
	}
	var rows []sessionQueuedItem
	for _, item := range inbox.NextStep {
		// A direct composer steer already has a visible submission echo.
		if item.SourceKind != "user" || slices.ContainsFunc(t.echoes, func(e transcriptEcho) bool {
			return item.matches("", e.rpcID)
		}) {
			continue
		}
		rows = append(rows, item)
	}
	return append(rows, t.steering...)
}

// Both Chat and the compact dock use the same queue. Until the Host publishes
// an occurrence, show its local content without an editable Host ID.
func (a *desktop) queueDockRows() []sessionQueuedItem {
	var rows []sessionQueuedItem
	if inbox := a.sessionMeta.Inbox; inbox != nil {
		rows = inbox.NextTurn
		rows = rows[:len(rows):len(rows)]
	}
	t := &a.transcript
	if len(t.steering) != 0 && len(rows) != 0 {
		rows = slices.DeleteFunc(slices.Clone(rows), func(row sessionQueuedItem) bool {
			return queueContains(t.steering, row.ID, row.RPCID)
		})
	}
	for _, echo := range t.echoes {
		i, ok := t.index[echo.id]
		if !ok {
			continue
		}
		if t.rows[i].Kind != "queued" {
			// An idle send can briefly pass through next-turn too.
			for j, row := range rows {
				if row.RPCID == echo.rpcID {
					rows = slices.Delete(slices.Clone(rows), j, j+1)
					break
				}
			}
			continue
		}
		item := sessionQueuedItem{ID: echo.id, RPCID: echo.rpcID, Text: echo.text, Pending: true,
			SourceKind: "user", Attachments: t.rows[i].Attachments}
		for _, att := range t.rows[i].Attachments {
			item.Files++
			item.Names = append(item.Names, att.Name)
		}
		rows = append(rows, item)
	}
	return rows
}

func (item sessionQueuedItem) chatKey() string {
	if item.RPCID != "" {
		return "pending:rpc:" + item.RPCID
	}
	return "pending:id:" + item.ID
}

func (a *desktop) pendingInputView(c *ui.Context, item sessionQueuedItem, queued bool, state *queueDockState, mutable bool) {
	editable := queued && mutable && state != nil && !item.Pending
	if queued && item.SourceKind != "" && item.SourceKind != "user" {
		// Other inbox sources must not be presented as the user's words.
		if state != nil {
			a.queueDockRow(c, state, item, true, editable)
		}
		return
	}
	if editable && state.EditingID == item.ID {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			a.queueEditControls(c, state, item)
		})
		return
	}
	m := transcriptMessage{ID: item.chatKey(), Role: "user", Text: item.Text, Attachments: item.Attachments}
	if len(m.Attachments) == 0 {
		m.Text = item.preview(c)
	}
	a.userBubble(c, m, func() {
		ui.Row(c).Height(28).AlignItems(ui.Center).Gap(4).Children(func() {
			label := localizedText(c, "等待下一步处理", "Waiting for the next step")
			if item.Pending {
				label = localizedText(c, "发送中…", "Sending…")
			} else if queued {
				label = localizedText(c, "已排队", "Queued")
			}
			small(c, label).FontSize(12).FixedLineHeight(28).TextColor(c.Theme().TextMuted)
			if editable {
				a.queueActions(c, state, item)
			}
		})
	})
}

func (a *desktop) queueControls(root ui.Element, rows []sessionQueuedItem) (*queueDockState, bool) {
	state := ui.Local(root, "queue-dock/"+a.sessionID, func() queueDockState { return queueDockState{} })
	mutable := a.client != nil && a.sessionID != "" && !a.readOnlySession && a.canManageQueue()
	if state != nil && state.EditingID != "" {
		valid := false
		for _, item := range rows {
			if item.ID == state.EditingID && mutable && item.editable() {
				valid = true
				break
			}
		}
		if !valid {
			state.EditingID, state.EditText = "", ""
		}
	}
	return state, mutable
}

func (a *desktop) queueDock(c *ui.Context) {
	rows := a.queueDockRows()
	if len(rows) == 0 {
		return
	}
	root := ui.Column(c).Key("queue-dock/"+a.sessionID).FillWidth().Padding(0, 16)
	state, mutable := a.queueControls(root, rows)
	if state == nil {
		return
	}
	interacting := state.EditingID != "" || state.Busy != ""
	expanded := len(rows) == 1 || state.Expanded || interacting

	root.Children(func() {
		panel := ui.Column(c).FillWidth().MaxWidth(a.composerCardWidth(c)-32).
			AlignSelf(ui.Center).Padding(2, 0).Radius(16).
			Background(c.Theme().Surface).Border(.5, c.Theme().Border)
		panel.Children(func() {
			if len(rows) > 1 {
				countText := strings.ReplaceAll(officialText(c, "{n} 条排队消息"), "{n}", strconv.Itoa(len(rows)))
				header := ui.ButtonBase(c).Row().FillWidth().Height(36).Padding(4, 12).Gap(10).
					AlignItems(ui.Center).Label(countText).Cursor(ui.CursorPointer).Disabled(interacting)
				header.Children(func() {
					glyph(c, "queue-outline-regular", 14)
					appText(c, countText).FontSize(13).FontWeight(500).FixedLineHeight(24).Grow(1).MinWidth(0)
					arrow := "chevron-up-outline-regular"
					if expanded {
						arrow = "chevron-down-outline-regular"
					}
					glyph(c, arrow, 14).TextColor(c.Theme().TextMuted)
				})
				if header.Clicked() {
					state.Expanded = !state.Expanded
				}
			}
			if !expanded {
				return
			}
			limit := max(float32(44), min(float32(200), c.Root().Bounds().H/4))
			ui.Scroll(c).FillWidth().MaxHeight(limit).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for _, item := range rows {
						a.queueDockRow(c, state, item, len(rows) == 1, mutable && !item.Pending)
					}
				})
			})
		})
	})
}

func (a *desktop) queueDockRow(c *ui.Context, state *queueDockState, item sessionQueuedItem, single, mutable bool) {
	row := ui.Row(c).Key("queue-row-"+item.ID).FillWidth().MinHeight(36).Padding(4, 5, 4, 12).
		Gap(10).AlignItems(ui.Center)
	if !single {
		row.BorderWidth(.5, 0, 0, 0).BorderColor(c.Theme().Border)
	}
	row.Children(func() {
		if single {
			glyph(c, "queue-outline-regular", 14).TextColor(c.Theme().TextMuted)
		}
		if state.EditingID == item.ID {
			a.queueEditControls(c, state, item)
			return
		}
		if attachments := item.Images + item.Files; attachments > 0 {
			glyph(c, "paperclip-outline-regular", 14).TextColor(c.Theme().TextMuted)
			appText(c, strconv.Itoa(attachments)).FontSize(12).TextColor(c.Theme().TextMuted).Shrink(0)
		}
		preview := item.preview(c)
		var reason string
		if mutable && !item.editable() {
			reason = localizedText(c, "仅支持编辑纯文字消息", "Only plain text messages can be edited.")
		}
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			appText(c, preview).FontSize(13).FixedLineHeight(24).TextColor(labelSecondary).FillWidth().SingleLine()
			if reason != "" {
				small(c, reason).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).FillWidth()
			}
		})
		if item.Pending {
			small(c, localizedText(c, "发送中…", "Sending…")).TextColor(c.Theme().TextMuted).Shrink(0)
		} else if mutable {
			a.queueActions(c, state, item)
		}
	})
}

func (a *desktop) queueEditControls(c *ui.Context, state *queueDockState, item sessionQueuedItem) {
	ui.TextInput(c, &state.EditText).Label(officialText(c, "编辑排队消息")).
		FillWidth().Height(32).Grow(1).MinWidth(0).Disabled(state.Busy != "")
	actionButton(c, "check-outline-regular", officialText(c, "保存排队消息"), state.Busy != "" || strings.TrimSpace(state.EditText) == "", func() {
		if !item.editable() || state.Busy != "" || strings.TrimSpace(state.EditText) == "" {
			return
		}
		editingID, editText := state.EditingID, state.EditText
		a.updateQueuedItem(state, item, map[string]any{
			"kind":    "edit",
			"content": []any{map[string]any{"type": "text", "text": state.EditText}},
		}, officialText(c, "保存排队消息"), editingID, editText, func() {
			a.transcript.editEcho(item.RPCID, editText)
		})
	})
	actionButton(c, "close-outline-regular", officialText(c, "取消编辑"), state.Busy != "", func() {
		if state.Busy == "" {
			state.EditingID, state.EditText = "", ""
		}
	})
}

func (a *desktop) queueActions(c *ui.Context, state *queueDockState, item sessionQueuedItem) {
	edit := actionButton(c, "edit-outline-regular", officialText(c, "编辑排队消息"), !item.editable() || state.Busy != "", func() {
		if state.Busy != "" {
			return
		}
		state.EditingID, state.EditText = item.ID, item.Text
	})
	if !item.editable() {
		edit.Description(localizedText(c, "仅支持编辑纯文字消息", "Only plain text messages can be edited."))
	}
	actionButton(c, "trash-outline-regular", officialText(c, "删除排队消息"), state.Busy != "", func() {
		a.updateQueuedItem(state, item, map[string]any{"kind": "remove"}, officialText(c, "删除排队消息"), "", "", func() {
			a.transcript.dropQueuedEcho(item.RPCID)
		})
	})
	running := a.running[a.sessionID]
	actionButton(c, "send-outline-regular", officialText(c, "插话发送"), !running || state.Busy != "", func() {
		if state.Busy == "" {
			a.updateQueuedItem(state, item, map[string]any{"kind": "steer"}, officialText(c, "插话发送失败，请重试。"), "", "", nil)
			c.Invalidate()
		}
	})
}

type queueDockState struct {
	Expanded  bool
	EditingID string
	EditText  string
	Busy      string
}

func clearQueueEditIfUnchanged(state *queueDockState, editingID, editText string) {
	if state != nil && state.EditingID == editingID && state.EditText == editText {
		state.EditingID, state.EditText = "", ""
	}
}

// Only move the row visually. The original queued occurrence is steered by
// one QueueAction and must never be resubmitted as a second prompt.
func (a *desktop) updateQueuedItem(state *queueDockState, item sessionQueuedItem, action map[string]any, failure, editingID, editText string, onSuccess func()) {
	client, session, path := a.client, a.sessionID, a.project.Path
	if client == nil || session == "" || item.ID == "" || state.Busy != "" {
		return
	}
	steer := action["kind"] == "steer"
	if steer {
		a.transcript.ensureInitialized()
		item.Pending = true
		a.transcript.steering = append(a.transcript.steering, item)
		a.timeline.ScrollToEnd()
	}
	state.Busy = item.ID
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		err := client.UpdateQueue(ctx, session, item.ID, action)
		a.updateRuntimeUI(func() {
			state.Busy = ""
			if a.client != client || a.sessionID != session || a.project.Path != path {
				return
			}
			if err == nil {
				if onSuccess != nil {
					onSuccess()
				}
				clearQueueEditIfUnchanged(state, editingID, editText)
				return
			}
			if steer && !a.transcript.forgetSteer(item.ID, item.RPCID) {
				return // Already admitted or delivered before a late failure.
			}
			a.notice = failure + "：" + err.Error()
		})
	}()
}

func actionButton(c *ui.Context, icon, label string, disabled bool, action func()) ui.Element {
	button := ui.ButtonBase(c).Size(28, 28).Center().Shrink(0).Radius(14).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).TextColor(labelCaption).Disabled(disabled)
	if !disabled && button.Hovered() {
		button.Background(c.Theme().SurfaceHover).TextColor(labelSecondary)
	}
	button.Children(func() { glyph(c, icon, 14) })
	if button.Clicked() && !disabled {
		action()
	}
	return button
}
