package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// compactionRecord is one automatic context compaction: the lifecycle events
// that describe it and the checkpoint that committed it
// (compaction/compaction/src/types.ts:19-72, checkpoint.ts:18-40).
type compactionRecord struct {
	ID              string
	SourceCommandID string
	Turn            *int
	StartSeq        int64
	SummarySeq      int64
	CheckpointSeq   int64
	Status          string // running, done, error
	Error           string
	// Summary is the checkpoint's Markdown text, joined from the summary
	// event's text blocks.
	Summary string
	// ShadowedCount and ShadowedTokens stay nil when the event omitted them or
	// carried an invalid value: the row must not pretend a count it lacks
	// (compaction.ts:46-79).
	ShadowedCount  *int
	ShadowedTokens *int
}

// compactionTitle is the row's caption: the official `message.compaction`
// dictionary ("上下文已压缩", ui-chat/src/client/locale.ts:155-185).
func compactionTitle(c *ui.Context) string {
	return localizedText(c, "上下文已压缩", "Context compacted")
}

// compactionSummaryText is the row's summary: the shadowed history count and its
// approximate tokens, the parts that are known.
func compactionSummaryText(c *ui.Context, record *compactionRecord) string {
	if record == nil {
		return ""
	}
	switch {
	case record.ShadowedCount != nil && record.ShadowedTokens != nil:
		return fmt.Sprintf(localizedText(c, "已压缩 %d 条历史记录（约 %d tokens）", "Compacted %d history items (~%d tokens)"),
			*record.ShadowedCount, *record.ShadowedTokens)
	case record.ShadowedCount != nil:
		return fmt.Sprintf(localizedText(c, "已压缩 %d 条历史记录", "Compacted %d history items"), *record.ShadowedCount)
	case record.ShadowedTokens != nil:
		return fmt.Sprintf(localizedText(c, "约 %d tokens", "~%d tokens"), *record.ShadowedTokens)
	}
	return ""
}

// compactionEvents are the event types this projection consumes; the bridge
// whitelist and the dispatcher are checked against this list.
var compactionEvents = []string{"compaction/start", "compaction/summary", "compaction/end"}

// applyCompactionStart opens one compaction transaction. The row appears only
// when its checkpoint commits it, so this only records the lifecycle.
func (t *transcript) applyCompactionStart(event sessionEvent) {
	var data struct {
		CompactionID    string `json:"compactionId"`
		SourceCommandID string `json:"sourceCommandId"`
		Turn            *int   `json:"turn"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.CompactionID == "" {
		return
	}
	t.ensureCompactions()
	record := t.compactions[data.CompactionID]
	if record == nil {
		record = &compactionRecord{ID: data.CompactionID, Status: "running"}
		t.compactions[data.CompactionID] = record
	}
	if data.SourceCommandID != "" {
		record.SourceCommandID = data.SourceCommandID
	}
	record.SourceCommandID = data.SourceCommandID
	record.Turn = data.Turn
	if event.Seq != nil {
		record.StartSeq = *event.Seq
	}
}

// applyCompactionSummary records the summary a compaction produced. The text
// comes from the event's text blocks; the counts from shadowedSeqs and
// shadowedTokenCount.
func (t *transcript) applyCompactionSummary(event sessionEvent) {
	var data struct {
		CompactionID       string            `json:"compactionId"`
		SourceCommandID    string            `json:"sourceCommandId"`
		Summary            []json.RawMessage `json:"summary"`
		ShadowedSeqs       []int64           `json:"shadowedSeqs"`
		ShadowedTokenCount *int64            `json:"shadowedTokenCount"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.CompactionID == "" {
		return
	}
	t.ensureCompactions()
	record := t.compactions[data.CompactionID]
	if record == nil {
		record = &compactionRecord{ID: data.CompactionID, Status: "running"}
		t.compactions[data.CompactionID] = record
	}
	if data.SourceCommandID != "" {
		record.SourceCommandID = data.SourceCommandID
	}
	var text strings.Builder
	for _, block := range data.Summary {
		var blockData struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(block, &blockData) == nil && blockData.Type == "text" {
			text.WriteString(blockData.Text)
		}
	}
	record.Summary = text.String()
	if len(data.ShadowedSeqs) > 0 {
		count := len(data.ShadowedSeqs)
		record.ShadowedCount = &count
	}
	if data.ShadowedTokenCount != nil && *data.ShadowedTokenCount > 0 {
		tokens := int(*data.ShadowedTokenCount)
		record.ShadowedTokens = &tokens
	}
	if event.Seq != nil {
		record.SummarySeq = *event.Seq
	}
}

// applyCompactionEnd settles one compaction transaction and reports the failure
// text when it had one.
func (t *transcript) applyCompactionEnd(event sessionEvent) {
	var data struct {
		CompactionID string `json:"compactionId"`
		Error        string `json:"error"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.CompactionID == "" {
		return
	}
	record := t.compactions[data.CompactionID]
	if record == nil {
		return
	}
	record.Status = "done"
	if data.Error != "" {
		record.Status, record.Error = "error", data.Error
	}
}

// applyCompactionCheckpoint commits one compaction: the checkpoint is the
// user/message the compaction wrote with surfaceOp replace, and it is where the
// compacted marker sits (checkpoint.ts:18-40, region.ts:497-515).
func (t *transcript) applyCompactionCheckpoint(event sessionEvent, msg wireMessage) {
	t.ensureCompactions()
	record := t.compactions[msg.Source.CompactionID]
	if record == nil {
		record = &compactionRecord{ID: msg.Source.CompactionID, Status: "done"}
		t.compactions[msg.Source.CompactionID] = record
	}
	if msg.Source.SourceCommandID != "" {
		record.SourceCommandID = msg.Source.SourceCommandID
	}
	if event.Seq != nil {
		record.CheckpointSeq = *event.Seq
	}
	if record.Status == "running" {
		record.Status = "done"
	}
	// A /compact command owns the row: the manual compaction merges into its
	// command row instead of drawing a second marker
	// (CompactionCommandCard.tsx:12-26, command.ts:165-207).
	if t.attachManualCompaction(record) {
		return
	}
	t.upsert(transcriptMessage{ID: "compaction:" + record.ID, Role: "event", Kind: "compaction", Compaction: record})
}

// attachManualCompaction turns the command that asked for this compaction into
// the manual-compaction row, replacing any standalone compaction marker.
func (t *transcript) attachManualCompaction(record *compactionRecord) bool {
	if record.SourceCommandID == "" || t.commands == nil {
		return false
	}
	command := t.commands[record.SourceCommandID]
	if command == nil {
		// A checkpoint whose command run is outside the loaded window still owns
		// its row (command.ts:125-147 fallback).
		command = &commandRecord{ID: record.SourceCommandID, Status: "success"}
		t.commands[record.SourceCommandID] = command
	}
	if _, ok := t.index["compaction:"+record.ID]; ok {
		t.removeRow("compaction:" + record.ID)
	}
	t.upsert(transcriptMessage{
		ID: "command:" + command.ID, Role: "event", Kind: "manual-compaction",
		Command: command, Compaction: record,
	})
	return true
}

func (t *transcript) ensureCompactions() {
	if t.compactions == nil {
		t.compactions = map[string]*compactionRecord{}
	}
}

// compactionView is ui-chat's CompactionItem (0.2.2): a 24px disclosure row with
// a context glyph, the title, and the summary counts; the body is the summary's
// Markdown (CompactionItem.tsx:37-74, MessageItem.module.css:33-189).
func (a *desktop) compactionView(c *ui.Context, m transcriptMessage) {
	record := m.Compaction
	if record == nil {
		return
	}
	key := "compaction:" + record.ID
	open := a.expanded[key] && record.Summary != ""
	header := ui.ButtonBase(c).Row().FillWidth().Height(24).Padding(0).Gap(6).
		AlignItems(ui.Center).Label(compactionTitle(c)).Cursor(ui.CursorPointer)
	hovered := header.Hovered()
	color := c.Theme().TextMuted
	if hovered {
		color = c.Theme().Text
	}
	header.TextColor(color)
	header.Children(func() {
		glyph(c, "api-outline-regular", 14).TextColor(color)
		appText(c, compactionTitle(c)).FontSize(13).FixedLineHeight(24).TextColor(color).Shrink(0)
		if summary := compactionSummaryText(c, record); summary != "" {
			ui.Box(c).Size(2, 2).Radius(1).Shrink(0).Margin(8, 0, 8, 0).Background(c.Theme().TextMuted)
			appText(c, summary).FontSize(13).FixedLineHeight(24).TextColor(color).
				SingleLine().Grow(1).MinWidth(0)
		}
		if record.Summary != "" {
			chevron := "chevron-down-outline-regular"
			if open {
				chevron = "chevron-up-outline-regular"
			}
			glyph(c, chevron, 14).TextColor(color).Shrink(0)
		}
	})
	if record.Summary != "" && header.Clicked() {
		a.setExpanded(key, !open)
	}
	if !open {
		return
	}
	ui.Column(c).FillWidth().Padding(4, 0, 4, 22).Children(func() {
		markdown.View(c, record.Summary, a.markdownStyle())
	})
}
