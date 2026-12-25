package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// commandRecord is one command's lifecycle: the run event opens it and the done
// event settles it (interaction/commands/src/types.ts:93-117).
type commandRecord struct {
	ID     string
	Name   string
	Args   string
	Status string // running, success, error
	Text   string
	Seq    int64
}

// inheritedRecord marks where a forked session's inherited history ends
// (conversation-nodes/inherited-history.ts:12-31).
type inheritedRecord struct {
	Seq int64
}

// applyCommandRun opens a command row.
func (t *transcript) applyCommandRun(event sessionEvent) {
	var data struct {
		CommandID string `json:"commandId"`
		Name      string `json:"name"`
		Args      string `json:"args"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.CommandID == "" || data.Name == "" {
		return
	}
	if t.commands == nil {
		t.commands = map[string]*commandRecord{}
	}
	record := t.commands[data.CommandID]
	if record == nil {
		record = &commandRecord{ID: data.CommandID, Name: data.Name, Status: "running"}
		t.commands[data.CommandID] = record
	}
	record.Name, record.Args = data.Name, data.Args
	if event.Seq != nil {
		record.Seq = *event.Seq
	}
	t.setCommandRow(record)
}

// applyCommandDone settles a command row; the summary text comes from the done
// event (command.ts:21-71).
func (t *transcript) applyCommandDone(event sessionEvent) {
	var data struct {
		CommandID string `json:"commandId"`
		Kind      string `json:"kind"`
		Text      string `json:"text"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.CommandID == "" {
		return
	}
	record := t.commands[data.CommandID]
	if record == nil {
		record = &commandRecord{ID: data.CommandID, Status: "success"}
		t.commands[data.CommandID] = record
	}
	if record.Seq == 0 && event.Seq != nil {
		// A done-only window anchors the row at the done event (command.ts:60).
		record.Seq = *event.Seq
	}
	if data.Kind == "error" {
		record.Status = "error"
	} else {
		record.Status = "success"
	}
	record.Text = data.Text
	t.setCommandRow(record)
}

// setCommandRow keeps the command's row in place; the row id is the command id,
// so a run and its later done never draw two rows. A row a compaction merged
// into stays a manual-compaction row when its done event arrives afterwards.
func (t *transcript) setCommandRow(record *commandRecord) {
	row := transcriptMessage{
		ID: "command:" + record.ID, Role: "event", Kind: "command", Command: record,
	}
	if i, ok := t.index[row.ID]; ok {
		previous := t.rows[i]
		if previous.Kind == "manual-compaction" {
			row.Kind = "manual-compaction"
			row.Compaction = previous.Compaction
		}
	}
	t.upsert(row)
}

// applyInheritedHistory records the newest inherited-history marker of a forked
// session (inherited-history.ts:5-31).
func (t *transcript) applyInheritedHistory(event sessionEvent) {
	var data struct {
		Inherited bool `json:"inherited"`
	}
	if json.Unmarshal(event.Data, &data) != nil || !data.Inherited {
		return
	}
	seq := int64(0)
	if event.Seq != nil {
		seq = *event.Seq
	}
	id := "inherited"
	if seq > 0 {
		id = "inherited:" + strconv.FormatInt(seq, 10)
	}
	// Only the newest cut shows: older markers are dropped.
	for _, row := range append([]transcriptMessage(nil), t.rows...) {
		if row.Inherited != nil && row.ID != id {
			t.removeRow(row.ID)
		}
	}
	t.upsert(transcriptMessage{ID: id, Role: "event", Kind: "inherited", Inherited: &inheritedRecord{Seq: seq}})
}

// commandStatusCopy is the collapsed row's state copy.
func commandStatusCopy(c *ui.Context, record *commandRecord) string {
	switch record.Status {
	case "error":
		return localizedText(c, "失败", "Failed")
	case "success":
		return localizedText(c, "已完成", "Done")
	default:
		return localizedText(c, "运行中", "Running")
	}
}

// commandView is the generic CommandNodeView: a disclosure row with the command
// name and its output summary, whose body is the multi-line output
// (GenericCommandCard.tsx:7-15,29-73).
func (a *desktop) commandView(c *ui.Context, m transcriptMessage) {
	record := m.Command
	if record == nil {
		return
	}
	key := "command:" + record.ID
	open := a.expanded[key]
	fonts := a.chatFonts()
	// A done event can arrive without its run in the loaded window; the row
	// then names itself by the command id (command.ts:125-147).
	name := record.Name
	if name == "" {
		name = record.ID
	}
	color := c.Theme().TextMuted
	header := ui.ButtonBase(c).Row().FillWidth().Height(24).Padding(0).Gap(6).
		AlignItems(ui.Center).Label(name).Cursor(ui.CursorPointer).TextColor(color)
	if header.Hovered() {
		color = c.Theme().Text
		header.TextColor(color)
	}
	header.Children(func() {
		glyph(c, "api-outline-regular", 14).TextColor(color)
		appText(c, name).Font(fonts.textFamily).FontSize(13).FixedLineHeight(24).TextColor(color).Shrink(0)
		summary := firstLine(record.Text)
		if summary == "" {
			summary = commandStatusCopy(c, record)
		}
		ui.Box(c).Size(2, 2).Radius(1).Shrink(0).Margin(8, 0, 8, 0).Background(c.Theme().TextMuted)
		statusColor := color
		if record.Status == "error" {
			statusColor = c.Theme().Danger
		}
		appText(c, summary).Font(fonts.textFamily).FontSize(13).FixedLineHeight(24).
			TextColor(statusColor).SingleLine().Grow(1).MinWidth(0)
		if strings.Contains(record.Text, "\n") {
			chevron := "chevron-down-outline-regular"
			if open {
				chevron = "chevron-up-outline-regular"
			}
			glyph(c, chevron, 14).TextColor(color).Shrink(0)
		}
	})
	if strings.Contains(record.Text, "\n") && header.Clicked() {
		a.setExpanded(key, !open)
	}
	if !open {
		return
	}
	ui.Scroll(c).FillWidth().MaxHeight(260).Children(func() {
		ui.Column(c).FillWidth().Padding(12, 16).Children(func() {
			appText(c, record.Text).Font(fonts.codeFamily).FontSize(fonts.codeSize).
				FixedLineHeight(18).TextColor(c.Theme().TextMuted).Selectable().FillWidth()
		})
	})
}

// inheritedHistoryView is the inherited-history divider: a hairline, the branch
// glyph and the locale label (MessageItem.tsx:394-405).
func (a *desktop) inheritedHistoryView(c *ui.Context, m transcriptMessage) {
	if m.Inherited == nil {
		return
	}
	color := c.Theme().TextMuted
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(2, 0, 20, 0).Children(func() {
		ui.Box(c).Height(0.5).Grow(1).Background(c.Theme().Border)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			glyph(c, "branch-outline-regular", 14).TextColor(color)
			appText(c, localizedText(c, "以上为继承的历史消息", "Inherited history above")).
				FontSize(13).FixedLineHeight(24).TextColor(color)
		})
		ui.Box(c).Height(0.5).Grow(1).Background(c.Theme().Border)
	})
}
