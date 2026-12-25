package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// contextMessageRecord is one logged non-user user/message: the context an append
// injected (a skill catalog, workspace instructions, a recalled session, a tool
// change) (ui-chat ContextInjectionRow.tsx, event-projection.ts:37-75).
type contextMessageRecord struct {
	Kind     string // the source kind: skill-invocation, agent-instructions, session-reference, ...
	Text     string
	Producer string // the source label derived by contextProducer (requested paths, skill name, cited sessions)
	Form     string // producer-declared form; only a readable "notice" carries a collapsed summary
	Summary  string // the notice's one-line account
	Recall   bool   // a recalled session uses its own title and glyph
	// Content keeps the durable blocks in model order so every form body can
	// render its own shape, including tool additions/removals and unknown blocks.
	Content []json.RawMessage
	// Source is the complete producer-declared object. Forms read it directly;
	// the opaque fallback lists its remaining fields under the content.
	Source json.RawMessage
}

func contextSourceText(raw json.RawMessage) string {
	var text string
	if len(raw) != 0 && json.Unmarshal(raw, &text) == nil {
		return text
	}
	return ""
}

func contextSourceMember(list []json.RawMessage, member string) []string {
	values := make([]string, 0, len(list))
	for _, entry := range list {
		var record map[string]json.RawMessage
		if json.Unmarshal(entry, &record) != nil {
			continue
		}
		var text string
		if raw := record[member]; len(raw) != 0 && json.Unmarshal(raw, &text) == nil && text != "" {
			values = append(values, text)
		}
	}
	return values
}

// contextProducer mirrors event-projection.ts contextProducer: the row keeps
// the producer's durable kind visible, with the exact names the model received.
func contextProducer(source wireMessageSource) (label string, recall bool) {
	kind := source.Kind
	if kind == "" {
		return "", false
	}
	distinct := func(values []string) string {
		seen := make(map[string]bool)
		kept := make([]string, 0, len(values))
		for _, value := range values {
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			kept = append(kept, value)
		}
		if len(kept) == 0 {
			return kind
		}
		return strings.Join(kept, ", ")
	}
	switch kind {
	case "session-reference":
		return distinct(contextSourceMember(source.References, "label")), true
	case "agent-instructions":
		return distinct(contextSourceMember(source.Changes, "path")), false
	case "skill-invocation":
		if name := contextSourceText(source.Name); name != "" {
			return name, false
		}
		return kind, false
	default:
		return kind, false
	}
}

// contextEvents are the event types this projection consumes.
var contextEvents = []string{"user/message (source.kind other than user)"}

func newContextMessageRecord(msg wireMessage, sourceRaw json.RawMessage) contextMessageRecord {
	producer, recall := contextProducer(msg.Source)
	return contextMessageRecord{
		Kind: msg.Source.Kind, Producer: producer, Form: contextSourceText(msg.Source.Form),
		Summary: contextSourceText(msg.Source.Summary), Recall: recall,
		Content: append([]json.RawMessage(nil), msg.Content...), Source: append(json.RawMessage(nil), sourceRaw...),
	}
}

// applyContextMessage projects a non-user user/message into a context row: the
// message is logged context the app appended, never a person's message.
func (t *transcript) applyContextMessage(event sessionEvent, msg wireMessage, sourceRaw json.RawMessage) {
	text, _ := combineContent(msg.Content, event.AttachmentPaths)
	if strings.TrimSpace(text) == "" && len(msg.Content) == 0 {
		return
	}
	id := "context"
	if event.Seq != nil {
		id = "context:" + strconv.FormatInt(*event.Seq, 10)
	}
	record := newContextMessageRecord(msg, sourceRaw)
	record.Text = text
	t.upsert(transcriptMessage{
		ID: id, Role: "event", Kind: "context", Context: &record,
	})
}

// applyDeveloperMessage projects a developer/message through the same context
// row the official client gives it (message.ts:161-172).
func (t *transcript) applyDeveloperMessage(event sessionEvent) {
	var data struct {
		Turn    int             `json:"turn"`
		Step    int             `json:"step"`
		Message json.RawMessage `json:"message"`
	}
	if json.Unmarshal(event.Data, &data) != nil || len(data.Message) == 0 {
		return
	}
	var msg wireMessage
	var source struct {
		Source json.RawMessage `json:"source"`
	}
	if json.Unmarshal(data.Message, &msg) != nil || json.Unmarshal(data.Message, &source) != nil {
		return
	}
	text := systemMessageText(msg)
	if strings.TrimSpace(text) == "" && len(msg.Content) == 0 {
		return
	}
	id := "context"
	if event.Seq != nil {
		id = "context:" + strconv.FormatInt(*event.Seq, 10)
	}
	record := newContextMessageRecord(msg, source.Source)
	record.Text = text
	t.upsert(transcriptMessage{
		ID: id, Role: "event", Kind: "context", Context: &record,
	})
}

// contextRowCopy names the row: the producer role decides the title, and a
// recalled session keeps its session glyph (ContextInjectionRow.tsx:50-57).
func contextRowCopy(c *ui.Context, kind string) (title, icon string) {
	if kind == "session-reference" {
		return localizedText(c, "跨会话召回", "Recalled session"), "queue-outline-regular"
	}
	return localizedText(c, "上下文注入", "Context injection"), "context-injection-outline-regular"
}

// contextInjectionView is ContextInjectionRow: a 24px disclosure row whose
// title is the context role, followed by the durable producer label and, for a
// notice, its summary. The expanded body is the bounded scrollport from
// ContextInjectionRow.module.css:1-64.
func (a *desktop) contextInjectionView(c *ui.Context, m transcriptMessage) {
	record := m.Context
	if record == nil {
		return
	}
	key := "context:" + m.ID
	open := a.expanded[key]
	blocks := contextRecordBlocks(record)
	added, removed, toolChanges, singleTool := contextToolChangeBlocks(blocks)
	title, icon := contextRowCopy(c, record.Kind)
	producer := record.Producer
	if producer == "" && record.Kind != "" {
		producer = record.Kind
	}
	_, summary := contextFormRendered(record)
	expandable := true
	if toolChanges {
		icon = "browse-outline-regular"
		producer, summary = "", ""
		if singleTool != nil {
			expandable = false
			pattern := "已添加工具：{name}"
			if singleTool.Type == "tool-removal" {
				pattern = "已移除工具：{name}"
			}
			title = officialTemplate(c, pattern, "name", singleTool.ToolName)
		} else {
			title = officialText(c, "工具已更新")
			switch {
			case len(added) > 0 && len(removed) > 0:
				summary = officialTemplate(c, "新增 {added} 个，移除 {removed} 个",
					"added", strconv.Itoa(len(added)), "removed", strconv.Itoa(len(removed)))
			case len(added) > 0:
				summary = officialTemplate(c, "新增 {count} 个", "count", strconv.Itoa(len(added)))
			case len(removed) > 0:
				summary = officialTemplate(c, "移除 {count} 个", "count", strconv.Itoa(len(removed)))
			}
		}
	}
	header := ui.ButtonBase(c).Row().Justify(ui.Start).FillWidth().Height(24).Padding(0).Gap(0).
		AlignItems(ui.Center).Label(title).TextColor(c.Theme().TextMuted)
	if expandable {
		header.Cursor(ui.CursorPointer)
	} else {
		header.Cursor(ui.CursorDefault)
	}
	hovered := header.Hovered()
	color := disclosureColor(c, hovered)
	header.TextColor(color)
	header.Children(func() {
		disclosureLeadingBox(c, icon, open, expandable && (hovered || header.FocusWithin()), color)
		appText(c, title).FontSize(13).FixedLineHeight(24).TextColor(color).Shrink(0)
		if producer != "" {
			disclosureDot(c)
			appText(c, producer).FontSize(13).FixedLineHeight(24).TextColor(c.Theme().TextMuted).
				SingleLine().Shrink(2).MinWidth(0)
		}
		if summary != "" {
			disclosureDot(c)
			appText(c, summary).FontSize(13).FixedLineHeight(24).TextColor(c.Theme().TextMuted).
				SingleLine().Grow(1).MinWidth(0)
		}
	})
	if expandable && header.Clicked() {
		a.setExpanded(key, !open)
	}
	if !open || !expandable {
		return
	}
	ui.Scroll(c).FillWidth().MaxHeight(141).Margin(4, 0, 0, 22).Padding(10, 16, 12, 12).Radius(12).
		Background(officialCodeBlockSurface(c.Theme().Dark)).Children(func() {
		a.contextInjectionBody(c, m.ID, record, blocks, added, removed, toolChanges)
	})
}
