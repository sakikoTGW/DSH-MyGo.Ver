package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// systemPromptRecord is one system/message shown in the conversation: the
// request prompt an append introduced, or an update to it
// (ui-chat/src/client/conversation-nodes/request-prompt.ts:51-87,
// SystemPromptRow.tsx:25-50).
type systemPromptRecord struct {
	Turn, Step int
	Text       string
	// Update marks an append that follows an earlier non-empty prompt; the first
	// append is the original prompt.
	Update bool
}

// systemPromptEvents are the event types this projection consumes.
var systemPromptEvents = []string{"system/message"}

// applySystemMessage projects a system/message the way the official definition
// does: every non-empty append owns a card, and an update is an append that
// follows an earlier non-empty prompt (request-prompt.ts:54-86).
func (t *transcript) applySystemMessage(event sessionEvent) {
	var data struct {
		Turn    int         `json:"turn"`
		Step    int         `json:"step"`
		Message wireMessage `json:"message"`
	}
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	text := systemMessageText(data.Message)
	if strings.TrimSpace(text) == "" {
		return
	}
	update := false
	for _, row := range t.rows {
		if row.System != nil && strings.TrimSpace(row.System.Text) != "" {
			update = true
			break
		}
	}
	id := "system"
	if event.Seq != nil {
		id = "system:" + strconv.FormatInt(*event.Seq, 10)
	}
	t.upsert(transcriptMessage{
		ID: id, Role: "event", Kind: "system",
		System: &systemPromptRecord{Turn: data.Turn, Step: data.Step, Text: text, Update: update},
	})
}

// systemMessageText joins a SystemMessage's text blocks with a blank line, as
// inspectSystemPrompt extracts them (inspectSystemPrompt.ts:59-87).
func systemMessageText(message wireMessage) string {
	var parts []string
	for _, raw := range message.Content {
		var block struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &block) == nil && block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// systemPromptView is SystemPromptRow: a 24px disclosure row with the browse
// glyph and 「系统提示」/「系统提示更新」, whose body is the prompt text
// (SystemPromptRow.tsx:25-50).
func (a *desktop) systemPromptView(c *ui.Context, m transcriptMessage) {
	record := m.System
	if record == nil {
		return
	}
	key := "system:" + m.ID
	open := a.expanded[key]
	title := localizedText(c, "系统提示", "System prompt")
	if record.Update {
		title = localizedText(c, "系统提示更新", "System prompt update")
	}
	color := c.Theme().TextMuted
	header := ui.ButtonBase(c).Row().FillWidth().Height(24).Padding(0).Gap(6).
		AlignItems(ui.Center).Label(title).Cursor(ui.CursorPointer).TextColor(color)
	if header.Hovered() {
		color = c.Theme().Text
		header.TextColor(color)
	}
	header.Children(func() {
		glyph(c, "browse-outline-regular", 14).TextColor(color)
		appText(c, title).FontSize(13).FixedLineHeight(24).TextColor(color).Shrink(0)
		summary := firstLine(record.Text)
		if summary != "" {
			ui.Box(c).Size(2, 2).Radius(1).Shrink(0).Margin(8, 0, 8, 0).Background(c.Theme().TextMuted)
			appText(c, summary).FontSize(13).FixedLineHeight(24).TextColor(color).
				SingleLine().Grow(1).MinWidth(0)
		}
		chevron := "chevron-down-outline-regular"
		if open {
			chevron = "chevron-up-outline-regular"
		}
		glyph(c, chevron, 14).TextColor(color).Shrink(0)
	})
	if header.Clicked() {
		a.setExpanded(key, !open)
	}
	if !open {
		return
	}
	ui.Column(c).FillWidth().Padding(4, 0, 4, 22).Children(func() {
		appText(c, record.Text).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).
			FillWidth().Selectable()
	})
}

// firstLine is the row's collapsed summary: the prompt's first non-empty line.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
