package app

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// contextBodyForms are the forms this client can present structurally. An
// absent, unknown, or unreadable declaration falls back to the opaque body.
var contextBodyForms = map[string]bool{
	"instructions": true, "catalog": true, "snapshot": true,
	"notice": true, "relay": true, "recall": true,
}

type contextBlockInfo struct {
	Type     string
	Text     string
	ToolName string
	Raw      json.RawMessage
}

type contextBlockRun struct {
	text  string
	block *contextBlockInfo
}

func contextRecordBlocks(record *contextMessageRecord) []contextBlockInfo {
	if len(record.Content) == 0 {
		if record.Text == "" {
			return nil
		}
		return []contextBlockInfo{{Type: "text", Text: record.Text, Raw: contextTextBlock(record.Text)}}
	}
	blocks := make([]contextBlockInfo, 0, len(record.Content))
	for _, raw := range record.Content {
		var meta struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ToolName string `json:"toolName"`
		}
		info := contextBlockInfo{Raw: raw}
		if json.Unmarshal(raw, &meta) == nil {
			info.Type, info.Text, info.ToolName = meta.Type, meta.Text, meta.ToolName
		}
		blocks = append(blocks, info)
	}
	return blocks
}

func contextTextBlock(text string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"type": "text", "text": text})
	return raw
}

// contextBlockRuns follows ContextBody contentRuns: adjacent text blocks join
// without a separator, and every unknown block keeps its own place between
// those runs.
func contextBlockRuns(blocks []contextBlockInfo) []contextBlockRun {
	runs := make([]contextBlockRun, 0, len(blocks))
	for i := range blocks {
		block := &blocks[i]
		if block.Type == "text" {
			if n := len(runs); n > 0 && runs[n-1].block == nil {
				runs[n-1].text += block.Text
				continue
			}
			runs = append(runs, contextBlockRun{text: block.Text})
			continue
		}
		runs = append(runs, contextBlockRun{block: block})
	}
	return runs
}

func contextToolChangeBlocks(blocks []contextBlockInfo) (added, removed []string, all bool, single *contextBlockInfo) {
	if len(blocks) == 0 {
		return nil, nil, false, nil
	}
	for i := range blocks {
		switch blocks[i].Type {
		case "tool-addition":
			added = append(added, blocks[i].ToolName)
		case "tool-removal":
			removed = append(removed, blocks[i].ToolName)
		default:
			return nil, nil, false, nil
		}
	}
	if len(blocks) == 1 {
		single = &blocks[0]
	}
	return added, removed, true, single
}

func contextJSONString(raw json.RawMessage) (string, bool) {
	var value *string
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return "", false
	}
	return *value, true
}

func contextJSONBool(raw json.RawMessage) (bool, bool) {
	var value *bool
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return false, false
	}
	return *value, true
}

func contextJSONNumber(raw json.RawMessage) (float64, bool) {
	var value *float64
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return 0, false
	}
	return *value, true
}

func contextJSONArray(raw json.RawMessage) ([]json.RawMessage, bool) {
	var list *[]json.RawMessage
	if json.Unmarshal(raw, &list) != nil || list == nil {
		return nil, false
	}
	return *list, true
}

func contextJSONObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var record map[string]json.RawMessage
	if json.Unmarshal(raw, &record) != nil || record == nil {
		return nil, false
	}
	return record, true
}

func contextSourceOf(record *contextMessageRecord) map[string]json.RawMessage {
	if record == nil || len(record.Source) == 0 {
		return nil
	}
	object, _ := contextJSONObject(record.Source)
	return object
}

type contextInstructionChange struct {
	action string
	path   string
	digest string
}

func contextInstructionChanges(object map[string]json.RawMessage) ([]contextInstructionChange, bool) {
	if object == nil {
		return nil, false
	}
	raw, ok := object["changes"]
	if !ok {
		return nil, false
	}
	list, ok := contextJSONArray(raw)
	if !ok {
		return nil, false
	}
	changes := make([]contextInstructionChange, 0, len(list))
	seen := make(map[string]bool)
	for _, entry := range list {
		change, ok := contextJSONObject(entry)
		if !ok {
			return nil, false
		}
		path, ok := contextJSONString(change["path"])
		if !ok || path == "" {
			return nil, false
		}
		action, ok := contextJSONString(change["action"])
		if !ok || (action != "set" && action != "replace" && action != "remove") {
			return nil, false
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		item := contextInstructionChange{action: action, path: path}
		if digest, ok := contextJSONString(change["digest"]); ok {
			item.digest = digest
		}
		changes = append(changes, item)
	}
	if len(changes) == 0 {
		return nil, false
	}
	return changes, true
}

type contextCatalogEntry struct {
	name        string
	description string
}

func contextCatalogEntries(object map[string]json.RawMessage) ([]contextCatalogEntry, bool) {
	if object == nil {
		return nil, false
	}
	raw, ok := object["entries"]
	if !ok {
		return nil, false
	}
	list, ok := contextJSONArray(raw)
	if !ok {
		return nil, false
	}
	entries := make([]contextCatalogEntry, 0, len(list))
	for _, item := range list {
		entry, ok := contextJSONObject(item)
		if !ok {
			return nil, false
		}
		name, ok := contextJSONString(entry["name"])
		if !ok || name == "" {
			return nil, false
		}
		description, ok := contextJSONString(entry["description"])
		if !ok {
			return nil, false
		}
		entries = append(entries, contextCatalogEntry{name: name, description: description})
	}
	return entries, true
}

type contextSnapshotSection struct {
	name string
	text string
}

func contextSnapshotSections(object map[string]json.RawMessage) ([]contextSnapshotSection, bool) {
	if object == nil {
		return nil, false
	}
	raw, ok := object["sections"]
	if !ok {
		return nil, false
	}
	list, ok := contextJSONArray(raw)
	if !ok {
		return nil, false
	}
	sections := make([]contextSnapshotSection, 0, len(list))
	for _, item := range list {
		section, ok := contextJSONObject(item)
		if !ok {
			return nil, false
		}
		name, ok := contextJSONString(section["name"])
		if !ok || name == "" {
			return nil, false
		}
		text, ok := contextJSONString(section["text"])
		if !ok {
			return nil, false
		}
		sections = append(sections, contextSnapshotSection{name: name, text: text})
	}
	if len(sections) == 0 {
		return nil, false
	}
	return sections, true
}

type contextRecalledSession struct {
	label     string
	retained  string
	omitted   string
	truncated bool
}

func contextRecalledSessions(object map[string]json.RawMessage) ([]contextRecalledSession, bool) {
	if object == nil {
		return nil, false
	}
	raw, ok := object["references"]
	if !ok {
		return nil, false
	}
	list, ok := contextJSONArray(raw)
	if !ok {
		return nil, false
	}
	sessions := make([]contextRecalledSession, 0, len(list))
	for _, item := range list {
		reference, ok := contextJSONObject(item)
		if !ok {
			return nil, false
		}
		label, ok := contextJSONString(reference["label"])
		if !ok || label == "" {
			return nil, false
		}
		retained, ok := contextJSONNumber(reference["retainedMessages"])
		if !ok {
			return nil, false
		}
		omitted, ok := contextJSONNumber(reference["omittedMessages"])
		if !ok {
			return nil, false
		}
		truncated, ok := contextJSONBool(reference["truncated"])
		if !ok {
			return nil, false
		}
		sessions = append(sessions, contextRecalledSession{
			label: label, retained: strconv.FormatFloat(retained, 'f', -1, 64),
			omitted: strconv.FormatFloat(omitted, 'f', -1, 64), truncated: truncated,
		})
	}
	if len(sessions) == 0 {
		return nil, false
	}
	return sessions, true
}

func contextNoticeSummary(object map[string]json.RawMessage) (string, bool) {
	if object == nil {
		return "", false
	}
	summary, ok := contextJSONString(object["summary"])
	if !ok || summary == "" {
		return "", false
	}
	return summary, true
}

func contextRelaySender(object map[string]json.RawMessage) (string, bool) {
	if object == nil {
		return "", false
	}
	sender, ok := contextJSONString(object["senderSessionId"])
	if !ok || sender == "" {
		return "", false
	}
	return sender, true
}

// contextFormRendered resolves a declared form to the shape this client can
// actually draw. The notice summary only rides the collapsed row when that
// form resolved.
func contextFormRendered(record *contextMessageRecord) (string, string) {
	if record == nil || !contextBodyForms[record.Form] {
		return "", ""
	}
	object := contextSourceOf(record)
	switch record.Form {
	case "instructions":
		if _, ok := contextInstructionChanges(object); ok {
			return "instructions", ""
		}
	case "catalog":
		if _, ok := contextCatalogEntries(object); ok {
			return "catalog", ""
		}
	case "snapshot":
		if _, ok := contextSnapshotSections(object); ok {
			return "snapshot", ""
		}
	case "notice":
		if summary, ok := contextNoticeSummary(object); ok {
			return "notice", summary
		}
	case "relay":
		if _, ok := contextRelaySender(object); ok {
			return "relay", ""
		}
	case "recall":
		if _, ok := contextRecalledSessions(object); ok {
			return "recall", ""
		}
	}
	return "", ""
}

func contextBoundedText(c *ui.Context, text string) string {
	if utf8.RuneCountInString(text) <= 20_000 {
		return text
	}
	runes := []rune(text)
	return string(runes[:20_000]) + "\n" +
		officialTemplate(c, "… 已截断，共 {total} 字符", "total", strconv.Itoa(len(runes)))
}

func contextPrettyJSON(raw json.RawMessage) string {
	var out bytes.Buffer
	if json.Indent(&out, raw, "", "  ") == nil {
		return out.String()
	}
	return string(raw)
}

type contextSourceField struct {
	key string
	raw json.RawMessage
}

// contextOrderedSourceFields reads a source object in declaration order, the
// same order the official body lists its fields. kind is omitted because the
// row header already names the producer.
func contextOrderedSourceFields(raw json.RawMessage) []contextSourceField {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil
	}
	var fields []contextSourceField
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return nil
		}
		if key == "kind" {
			continue
		}
		fields = append(fields, contextSourceField{key: key, raw: value})
	}
	return fields
}

func contextSourceFieldText(c *ui.Context, raw json.RawMessage) string {
	if text, ok := contextJSONString(raw); ok {
		return contextBoundedText(c, text)
	}
	switch string(bytes.TrimSpace(raw)) {
	case "null", "true", "false":
		return string(bytes.TrimSpace(raw))
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) == nil {
		return contextBoundedText(c, compact.String())
	}
	return contextBoundedText(c, string(raw))
}

// contextInjectionBody renders the expanded disclosure. It keeps the same
// bounded scrollport for every form and chooses a form body from the durable
// declaration, with tool additions/removals owning the row when they make up
// the entire content.
func (a *desktop) contextInjectionBody(c *ui.Context, contextID string, record *contextMessageRecord, blocks []contextBlockInfo, added, removed []string, toolChanges bool) {
	fonts := a.chatFonts()
	textColor := labelSecondary
	column := ui.Column(c).FillWidth().Gap(8)
	column.Children(func() {
		if toolChanges {
			if len(added) > 0 {
				appText(c, officialTemplate(c, "新增：{names}", "names", strings.Join(added, ", "))).
					Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).TextColor(textColor).Wrap().FillWidth()
			}
			if len(removed) > 0 {
				appText(c, officialTemplate(c, "移除：{names}", "names", strings.Join(removed, ", "))).
					Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).TextColor(textColor).Wrap().FillWidth()
			}
			return
		}
		rendered, _ := contextFormRendered(record)
		object := contextSourceOf(record)
		switch rendered {
		case "instructions":
			a.contextInstructionsBody(c, contextID, object, blocks, fonts)
		case "catalog":
			a.contextCatalogBody(c, contextID, object, blocks, fonts)
		case "snapshot":
			a.contextSnapshotBody(c, object, fonts)
		case "relay":
			a.contextRelayBody(c, contextID, object, blocks, fonts)
		case "recall":
			a.contextRecallBody(c, contextID, object, blocks, fonts)
		case "notice":
			a.contextModelContent(c, contextID, blocks, fonts)
		default:
			a.contextModelContent(c, contextID, blocks, fonts)
			a.contextSourceFieldsBody(c, record, fonts)
		}
	})
}

func (a *desktop) contextModelContent(c *ui.Context, contextID string, blocks []contextBlockInfo, fonts chatFontPreferences) {
	unknown := 0
	for _, run := range contextBlockRuns(blocks) {
		if run.block == nil {
			if run.text == "" {
				continue
			}
			appText(c, contextBoundedText(c, run.text)).Font(fonts.codeFamily).FontSize(11).
				FixedLineHeight(16).TextColor(labelSecondary).Wrap().Selectable().FillWidth()
			continue
		}
		a.contextUnknownBlockBody(c, contextID, unknown, run.block.Raw, fonts)
		unknown++
	}
}

func (a *desktop) contextUnknownBlockBody(c *ui.Context, contextID string, index int, raw json.RawMessage, fonts chatFontPreferences) {
	key := "json-block:" + contextID + ":" + strconv.Itoa(index)
	open := a.expanded[key]
	label := officialText(c, "未知内容块")
	toggleLabel := "▸ " + label
	if open {
		toggleLabel = "▾ " + label
	}
	dark := c.Theme().Dark
	box := ui.Column(c).FillWidth().Margin(4, 0, 4, 0)
	box.Children(func() {
		toggle := ui.ButtonBase(c).Row().AlignSelf(ui.Start).Height(22).Padding(2, 6).Radius(8).
			AlignItems(ui.Center).Label(toggleLabel).Cursor(ui.CursorPointer).
			TextColor(labelSecondary)
		if toggle.Hovered() {
			toggle.Background(c.Theme().SurfaceHover)
		}
		toggle.Children(func() {
			appText(c, toggleLabel).Font(fonts.codeFamily).FontSize(12).
				FixedLineHeight(18).TextColor(labelSecondary)
		})
		if toggle.Clicked() {
			open = a.toggleChatDetail(key, open)
		}
		if !open {
			return
		}
		ui.Scroll(c).FillWidth().MaxHeight(200).Margin(4, 0, 0, 0).Padding(8).
			Radius(16).Border(.5, officialBorderL1(dark)).
			Background(officialCodeBlockSurface(dark)).Children(func() {
			appText(c, contextBoundedText(c, contextPrettyJSON(raw))).Font(fonts.codeFamily).
				FontSize(11).FixedLineHeight(16).TextColor(c.Theme().Text).Wrap().
				Selectable().FillWidth()
		})
	})
}

func (a *desktop) contextSourceFieldsBody(c *ui.Context, record *contextMessageRecord, fonts chatFontPreferences) {
	fields := contextOrderedSourceFields(record.Source)
	if len(fields) == 0 {
		return
	}
	dark := c.Theme().Dark
	section := ui.Column(c).FillWidth().Margin(8, 0, 0, 0).Padding(8, 0, 0, 0).
		BorderWidth(.5, 0, 0, 0).BorderColor(officialBorderL2(dark)).Gap(2)
	section.Children(func() {
		for _, field := range fields {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
				appText(c, field.key).Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
					TextColor(labelCaption).Width(96).Shrink(0).Wrap()
				appText(c, contextSourceFieldText(c, field.raw)).Font(fonts.codeFamily).FontSize(11).
					FixedLineHeight(16).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).Wrap()
			})
		}
	})
}

func (a *desktop) contextInstructionsBody(c *ui.Context, contextID string, object map[string]json.RawMessage, blocks []contextBlockInfo, fonts chatFontPreferences) {
	changes, ok := contextInstructionChanges(object)
	if !ok {
		a.contextModelContent(c, contextID, blocks, fonts)
		return
	}
	baseline, _ := contextJSONBool(object["baseline"])
	files := ui.Row(c).FillWidth().Wrap().Gap(8)
	files.Margin(0, 0, 4, 0).Children(func() {
		for _, change := range changes {
			label := officialText(c, "已载入")
			switch {
			case change.action == "remove":
				label = officialText(c, "已移除")
			case !baseline && change.action == "set":
				label = officialText(c, "已新增")
			case !baseline:
				label = officialText(c, "已更新")
			}
			item := ui.Row(c).Gap(6).AlignItems(ui.Baseline)
			if change.digest != "" {
				item.Tooltip(change.digest)
			}
			item.Children(func() {
				appText(c, change.path).Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
					TextColor(labelSecondary).Wrap()
				appText(c, label).Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
					TextColor(labelCaption).Shrink(0)
			})
		}
	})
	a.contextModelContent(c, contextID, blocks, fonts)
}

func (a *desktop) contextCatalogBody(c *ui.Context, contextID string, object map[string]json.RawMessage, blocks []contextBlockInfo, fonts chatFontPreferences) {
	entries, ok := contextCatalogEntries(object)
	if !ok {
		a.contextModelContent(c, contextID, blocks, fonts)
		return
	}
	update, _ := contextJSONBool(object["update"])
	if update {
		appText(c, officialText(c, "替换目录")).Font(fonts.codeFamily).FontSize(11).
			FixedLineHeight(16).TextColor(labelCaption)
	}
	shown := entries
	if len(shown) > 200 {
		shown = shown[:200]
	}
	if len(shown) > 0 {
		list := ui.Column(c).FillWidth().Gap(4)
		list.Children(func() {
			for _, entry := range shown {
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					appText(c, entry.name).Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
						TextColor(labelSecondary).Shrink(0)
					appText(c, entry.description).Font(fonts.codeFamily).FontSize(11).
						FixedLineHeight(16).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).SingleLine()
				})
			}
		})
	}
	if len(shown) < len(entries) {
		appText(c, officialTemplate(c, "…还有 {count} 条", "count", strconv.Itoa(len(entries)-len(shown)))).
			Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).TextColor(labelCaption)
	}
	unknown := 0
	for _, run := range contextBlockRuns(blocks) {
		if run.block != nil {
			a.contextUnknownBlockBody(c, contextID, unknown, run.block.Raw, fonts)
			unknown++
		}
	}
}

func (a *desktop) contextSnapshotBody(c *ui.Context, object map[string]json.RawMessage, fonts chatFontPreferences) {
	sections, ok := contextSnapshotSections(object)
	if !ok {
		return
	}
	appText(c, officialText(c, "取代先前的快照")).Font(fonts.codeFamily).FontSize(11).
		FixedLineHeight(16).TextColor(labelCaption)
	list := ui.Column(c).FillWidth().Gap(8)
	list.Children(func() {
		for _, section := range sections {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				appText(c, section.name).Font(fonts.codeFamily).FontSize(11).
					FixedLineHeight(16).TextColor(labelCaption)
				appText(c, contextBoundedText(c, section.text)).Font(fonts.codeFamily).FontSize(11).
					FixedLineHeight(16).TextColor(labelSecondary).Wrap().FillWidth()
			})
		}
	})
}

func (a *desktop) contextRelayBody(c *ui.Context, contextID string, object map[string]json.RawMessage, blocks []contextBlockInfo, fonts chatFontPreferences) {
	sender, ok := contextRelaySender(object)
	if !ok {
		a.contextModelContent(c, contextID, blocks, fonts)
		return
	}
	appText(c, officialTemplate(c, "来自会话 {session}", "session", sender)).
		Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).TextColor(labelCaption).Wrap().FillWidth()
	a.contextModelContent(c, contextID, blocks, fonts)
}

func (a *desktop) contextRecallBody(c *ui.Context, contextID string, object map[string]json.RawMessage, blocks []contextBlockInfo, fonts chatFontPreferences) {
	sessions, ok := contextRecalledSessions(object)
	if !ok {
		a.contextModelContent(c, contextID, blocks, fonts)
		return
	}
	list := ui.Column(c).FillWidth().Gap(2)
	list.Margin(0, 0, 4, 0).Children(func() {
		for _, session := range sessions {
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				appText(c, session.label).Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
					TextColor(labelSecondary).Wrap()
				appText(c, officialTemplate(c, "保留 {retained} 条 · 省略 {omitted} 条",
					"retained", session.retained, "omitted", session.omitted)).
					Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
					TextColor(labelCaption).Shrink(0)
				if session.truncated {
					appText(c, officialText(c, "已截断")).Font(fonts.codeFamily).FontSize(11).
						FixedLineHeight(16).TextColor(labelCaption).Shrink(0)
				}
			})
		}
	})
	a.contextModelContent(c, contextID, blocks, fonts)
}
