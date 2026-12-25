package app

import (
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// settingsAgentPresetDetailState holds the official read-only composition viewer.
// The content is entry-list YAML supplied by agentPresets.read, not editable JSON.
type settingsAgentPresetDetailState struct {
	expanded, loading, loaded bool
	error                     string
	request                   uint64
	document                  settingsAgentPresetDocument
}

type settingsAgentPresetDocument struct {
	AgentPreset string `json:"agentPreset"`
	Content     string `json:"content"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// settingsAgentPresetNS is ui-agent-preset's settings namespace and the field
// the Registry resolves a new session's preset from
// (ui-agent-preset/src/client/settings-store.ts:17,30-37).
const settingsAgentPresetNS = "agent-preset-registry"

// settingsAgentPresetSelectedDefault names the preset a session created later
// runs: the settings document's selectedDefault is the official write target,
// so it wins over the roster's resolved default (the registry falls back to its
// static `default` while selectedDefault is unset, index.ts:81). Only the
// document's committed value counts; unsaved form drafts stay out of it.
func (a *desktop) settingsAgentPresetSelectedDefault() string {
	if entry, ok := a.settingsNamespace(settingsAgentPresetNS); ok {
		var value struct {
			SelectedDefault string `json:"selectedDefault"`
		}
		if json.Unmarshal(entry.Value, &value) == nil && value.SelectedDefault != "" {
			return value.SelectedDefault
		}
	}
	for _, p := range a.settings.presets {
		if p.IsDefault {
			return p.ID
		}
	}
	return ""
}

func settingsAgentPresetName(p agentPresetView) string {
	if p.Name != "" {
		return p.Name
	}
	name, _ := agentPresetCopy(p)
	return name
}

// The session's selected composition wins over later changes to the default.
// Keep the recorded ID visible even if the connected Host no longer serves it.
func (a *desktop) currentAgentPreset() agentPresetView {
	id := a.sessionMeta.AgentPreset
	for _, preset := range a.settings.presets {
		if id == preset.ID || id == "" && preset.IsDefault {
			return preset
		}
	}
	return agentPresetView{ID: id}
}

// An older installation may already have a user-defined chat preset. The
// built-in declaration leaves its display copy to the official UI dictionaries.
func (p agentPresetView) isBuiltinChat() bool {
	return p.ID == "chat" && p.Name == "" && p.Description == ""
}

func chatPresetCapabilities(c *ui.Context) string {
	return localizedText(c, "仅支持联网搜索和阅读链接，不读写文件，不运行命令。", "Web search and link reading only. No file access or commands.")
}

// agentPresetCopy returns the official built-in title and description for a
// preset id, falling back to host-provided metadata for custom presets.
func agentPresetCopy(p agentPresetView) (string, string) {
	switch p.ID {
	case "standard":
		return "标准模式", "处理代码、文件和资料，适合大多数任务。Agent 会按需使用检索、编辑和终端等工具。"
	case "chat":
		if p.isBuiltinChat() {
			return "聊天模式", "接近 DeepSeek 网页端的对话体验。按需联网搜索、阅读链接后作答。不读写文件，也不运行命令。"
		}
	case "ptc":
		return "PTC 模式", "包含标准模式的所有能力，更适合批量调用工具，并对结果进行筛选、整理、去重、统计或汇总的任务。"
	case "minimal":
		return "极简模式", "Agent 使用终端和图片读取工具，并支持上下文压缩，适合测试和对比其他基础表现。"
	case "cordis":
		return "创造模式", "用对话定制 DSH：让 Agent 编写插件，添加新功能或界面；也能组合工具和提示词，创建自己的模式。"
	}
	name := p.Name
	if name == "" {
		name = p.ID
	}
	return name, p.Description
}

func localizedAgentPresetCopy(c *ui.Context, p agentPresetView) (string, string) {
	name, description := agentPresetCopy(p)
	switch p.ID {
	case "standard", "ptc", "minimal", "cordis":
		return officialText(c, name), officialText(c, description)
	case "chat":
		if p.isBuiltinChat() {
			return localizedText(c, name, "Chat mode"), localizedText(c, description,
				"A conversation close to DeepSeek Chat on the web. It searches the web and reads links as needed, and does not read or change files or run commands.")
		}
	}
	return name, description
}

// agentPresetTag draws the card's capsule tag (Tag.module.css: 999px radius,
// 1px 8px padding, 11/17 weight 500; solid uses the primary label fill with the
// layer-3 surface as its text, outline uses the l4 edge and tertiary label).
func agentPresetTag(c *ui.Context, label string, solid bool) {
	tag := ui.Row(c).Height(19).Padding(1, 8).Radius(999).AlignItems(ui.Center).Label(label).Shrink(0)
	color := c.Theme().TextMuted
	if solid {
		tag.Background(c.Theme().Text)
		color = settingsDialogLayer(c)
	} else {
		if c.Theme().Dark {
			tag.Border(.5, ui.RGBA(255, 255, 255, 31.0/255.0))
		} else {
			tag.Border(.5, ui.RGBA(0, 0, 0, 41.0/255.0))
		}
	}
	tag.Children(func() {
		appText(c, label).FontSize(11).FontWeight(500).FixedLineHeight(17).TextColor(color)
	})
}

// agentPresetCard renders one official preset card (AgentPresetSection.tsx:
// 118-160 and AgentPresetSection.module.css): the head (name + capsule tag, mono
// id at the trailing edge) and the clamped description form the selection
// button, and a bordered foot carries the two ghost help buttons and the
// read-only 查看配置 icon.
func (a *desktop) agentPresetCard(c *ui.Context, p agentPresetView, isDefault bool) {
	name, description := localizedAgentPresetCopy(c, p)
	selectionAction := officialText(c, "设为新任务默认")
	if isDefault {
		selectionAction = officialText(c, "新任务默认")
	}
	// AgentPresetSection.tsx:124-127: the card is the selection control; it is
	// disabled while it is already the default, while the section saves, and a
	// broken preset's selection action is inert.
	disabled := isDefault || p.Broken != "" || a.settings.saving[settingsAgentPresetNS]
	card := ui.Column(c).Key("agent-preset-card-"+p.ID).Grow(1).MinWidth(0).Radius(16).Border(.5, c.Theme().Border).Clip()
	card.Children(func() {
		main := ui.ButtonBase(c).Column().FillWidth().Padding(14, 16, 12).Gap(12).AlignItems(ui.Stretch).
			Label(selectionAction + ": " + name).Tooltip(selectionAction).Cursor(ui.CursorPointer).
			Disabled(disabled)
		main.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
					appText(c, name).FontSize(15).FontWeight(600).FixedLineHeight(21).Grow(1).MinWidth(0).SingleLine()
					if isDefault {
						agentPresetTag(c, officialText(c, "默认"), true)
					} else {
						agentPresetTag(c, officialText(c, "内置"), false)
					}
				})
				// .cardId: 11/21 mono, tertiary, clamped to 35% of the head.
				small(c, p.ID).FontSize(11).FixedLineHeight(21).TextColor(c.Theme().TextMuted).Shrink(0)
			})
			if description != "" {
				small(c, description).FontSize(13).FixedLineHeight(20).FillWidth().MaxLines(4)
			}
		})
		if main.Clicked() {
			a.setAgentPresetDefault(p.ID)
		}
		// .cardFoot: 6/10 padding, 2px gap, 0.5px top rule, help buttons lead and
		// the icon action trails (AgentPresetSection.module.css:326-340).
		ui.Row(c).FillWidth().Padding(6, 10).Gap(2).AlignItems(ui.Center).
			BorderWidth(0.5, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
			ui.Row(c).Gap(4).Grow(1).Children(func() {
				if _, ok := agentPresetGuides[p.ID]; !ok || p.ID == "chat" && !p.isBuiltinChat() {
					return
				}
				agentPresetHelpButton(c, officialText(c, "模式说明"), name, func() { a.openAgentPresetGuide(p, "explanation") })
				agentPresetHelpButton(c, officialText(c, "如何使用"), name, func() { a.openAgentPresetGuide(p, "usage") })
			})
			// AgentPresetSection.tsx:150-156: the viewer trigger's accessible name
			// is 「查看配置: <name>」, not the bare label.
			if iconButton(c, "browse-outline-regular", officialText(c, "查看配置")+": "+name).Clicked() {
				a.openAgentPresetViewer(p)
			}
		})
	})
}

// agentPresetHelpButton is the card's ghost 12px help action.
func agentPresetHelpButton(c *ui.Context, label, name string, action func()) {
	button := ui.ButtonBase(c).Row().Height(28).Padding(5, 6).Radius(8).AlignItems(ui.Center).
		Label(label + ": " + name).Cursor(ui.CursorPointer)
	color := c.Theme().TextMuted
	if button.Hovered() {
		color = c.Theme().Text
	}
	button.Children(func() {
		appText(c, label).FontSize(12).FontWeight(400).FixedLineHeight(18).TextColor(color)
	})
	if button.Clicked() {
		action()
	}
}

// setAgentPresetDefault submits ui-agent-preset's makeDefault write: one
// path-addressed settings mutation of the registry's selectedDefault field
// (AgentPresetSection.tsx:126-127 → section-store.ts:77-79 →
// settings-store.ts:30-37, which calls settings.update on
// AGENT_PRESET_SETTINGS_NS). The revision the describe read returned fences the
// write when the document has a current one; the card action itself writes
// without a fence otherwise, exactly as writeDefaultPreset does when the
// section has no revision (settings-store.ts:35).
func (a *desktop) setAgentPresetDefault(id string) {
	ns := settingsAgentPresetNS
	if a.settings.saving == nil {
		a.settings.saving = map[string]bool{}
	}
	if a.settings.saving[ns] {
		// The section has a write in flight: keep the newest choice instead of
		// dropping it, and submit it once that write settles (last click wins).
		a.settings.pendingPresetDefault = id
		return
	}
	a.settings.saving[ns] = true
	a.settings.error = ""
	// Fence only on a current snapshot: settingsDocumentChanged clears `loaded`
	// while the document is re-read, and the namespace view still names the
	// revision before that read. A write during that window goes unfenced, as
	// the official card action always does (settings-store.ts:35).
	ops := []settingsPathOp{{Op: "set", Path: []string{"selectedDefault"}, Value: id}}
	args := []any{ns, ops}
	if entry, ok := a.settingsNamespace(ns); ok && a.settings.loaded && !a.settings.stale[ns] {
		args = append(args, entry.Revision)
	}
	// The SDK accepts undefined or a number. A nil positional argument is
	// transported as JSON null and fails gateway validation.
	a.adminCall("settings", "mutate", args, func(raw json.RawMessage, err error) {
		a.settings.saving[ns] = false
		failed := false
		switch {
		case err != nil:
			// A refused write stays visible: the card must never look selected
			// when the Host did not store it (section-store.ts:115). The next
			// click fences with the revision a fresh read returns, so a
			// conflict cannot repeat against the refused read.
			a.settings.error = err.Error()
			a.settingsPagesSaveFailed(ns)
			failed = true
		default:
			updated, value, decodeErr := settingsMutationResult(raw, ns)
			if decodeErr != nil {
				a.settings.error = "无法确认默认预设的保存结果：" + decodeErr.Error()
				a.settingsPagesSaveFailed(ns)
				failed = true
			} else {
				a.acceptAgentPresetDefault(updated, value)
			}
		}
		if failed {
			a.ensureSettingsLoaded(true)
		}
		if next := a.settings.pendingPresetDefault; next != "" && next != id {
			a.settings.pendingPresetDefault = ""
			a.setAgentPresetDefault(next)
		}
	})
}

// acceptAgentPresetDefault publishes a committed registry write: the namespace
// view, the draft the selection reads, and the roster the cards render
// (section-store.ts:107-111 reloads the roster after a successful save).
func (a *desktop) acceptAgentPresetDefault(updated settingsNamespaceView, value map[string]any) {
	ns := updated.NS
	if a.settings.drafts == nil {
		a.settings.drafts = map[string]map[string]any{}
	}
	replaced := false
	for i := range a.settings.namespaces {
		if a.settings.namespaces[i].NS == ns {
			a.settings.namespaces[i] = updated
			replaced = true
		}
	}
	if !replaced {
		// The write answered with the namespace's authoritative view; keeping it
		// lets the next card click fence on the revision it returned even when
		// the describe snapshot is mid-reload.
		a.settings.namespaces = append(a.settings.namespaces, updated)
	}
	if len(a.settings.edits[ns]) == 0 {
		a.settings.drafts[ns] = value
		delete(a.settings.stale, ns)
	}
	// A namespace form with unsaved edits keeps its own draft: its save is the
	// later, explicit decision about the same field.
	delete(a.settings.saveFailed, ns)
	a.settings.notice = "设置已保存。"
	a.reloadAgentPresets()
}

func (a *desktop) settingsAgentPresetDefault(c *ui.Context) {
	ns := settingsAgentPresetNS
	a.ensureSettingsLoaded(false)
	if !a.settings.loaded && len(a.settings.namespaces) == 0 {
		small(c, officialText(c, "正在读取默认预设…"))
		return
	}
	selected := a.settingsAgentPresetSelectedDefault()
	label := selected
	for _, p := range a.settings.presets {
		if p.ID == selected {
			label, _ = localizedAgentPresetCopy(c, p)
			break
		}
	}
	if label == "" {
		label = "选择默认预设"
	}
	disabled := a.settings.saving[ns]
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			appText(c, officialText(c, "新会话默认预设")).FontSize(14).Grow(1)
			button := ui.ButtonBase(c.Key("settings-agent-preset-default")).Row().Height(34).MinWidth(180).MaxWidth(320).Padding(0, 10).Gap(8).Radius(8).BorderWidth(1).BorderColor(c.Theme().Border).Label("新会话默认预设：" + label).Disabled(disabled).Cursor(ui.CursorPointer)
			button.Children(func() {
				appText(c, label).FontSize(13).Grow(1).MinWidth(0).MaxLines(1)
				glyph(c, "chevron-down-outline-regular", 12)
			})
			button.Menu(func(m *ui.Menu) {
				m.MaxWidth(380)
				for _, row := range a.settings.presets {
					p := row
					name, description := localizedAgentPresetCopy(c, p)
					if p.Broken != "" {
						description = p.Broken
					}
					item := m.Item(name).ID(p.ID).Subtitle(description).Checked(p.ID == selected).Disabled(p.Broken != "" || disabled)
					if item.Chosen() && p.ID != selected {
						a.setAgentPresetDefault(p.ID)
					}
				}
			})
		})
		small(c, officialText(c, "用于之后创建的会话；已有对话保留原预设。")).FontSize(12).FillWidth()
		if a.settings.saving[ns] {
			small(c, officialText(c, "正在保存默认预设…")).FontSize(12)
		} else if !a.settings.writable && a.settings.loaded {
			small(c, officialText(c, "当前 profile 为只读，无法修改默认预设。")).FontSize(12)
		}
	})
}

func (a *desktop) settingsAgentPresetDetails(c *ui.Context, p agentPresetView) {
	if a.settings.presetDetails == nil {
		a.settings.presetDetails = map[string]*settingsAgentPresetDetailState{}
	}
	state := a.settings.presetDetails[p.ID]
	if state == nil {
		state = &settingsAgentPresetDetailState{}
		a.settings.presetDetails[p.ID] = state
	}
	ui.Column(c.Key("settings-agent-preset-details-" + p.ID)).FillWidth().Gap(8).Children(func() {
		label := "查看预设内容"
		if state.expanded {
			label = "收起预设内容"
		}
		if ui.Button(c, label).Height(30).Label(label + "：" + settingsAgentPresetName(p)).Clicked() {
			state.expanded = !state.expanded
			if state.expanded && !state.loaded && !state.loading {
				a.loadSettingsAgentPresetDetails(p.ID, state)
			}
		}
		if !state.expanded {
			return
		}
		if state.loading {
			small(c, officialText(c, "正在读取预设内容…"))
			return
		}
		if state.error != "" {
			small(c, "预设内容读取失败："+state.error).TextColor(c.Theme().Danger).FillWidth()
			if ui.Button(c, officialText(c, "重试读取")).Height(30).Clicked() {
				a.loadSettingsAgentPresetDetails(p.ID, state)
			}
			return
		}
		if !state.loaded {
			return
		}
		name := state.document.Name
		if name == "" {
			name = settingsAgentPresetName(p)
		}
		if p.Broken != "" {
			small(c, p.Broken).TextColor(c.Theme().Warning).FillWidth()
		}
		small(c, officialText(c, "插件组成 · YAML · 只读")).FontSize(12)
		if state.document.Content == "" {
			small(c, officialText(c, "此预设未声明子插件。"))
			return
		}
		// .viewerCode (AgentPresetSection.module.css:363-374): 12px padding, a
		// 0.5px border-l4 edge on the layer-2 fill, lg radius, 12.5/1.5 mono.
		ui.TextAreaBase(c, &state.document.Content).ReadOnly(true).Label("预设插件组成：" + name).FillWidth().Height(320).
			Padding(12).Font("Consolas, Microsoft YaHei").FontSize(12.5).BorderWidth(.5).
			BorderColor(c.Theme().Border).Radius(16).Background(settingsDialogLayer(c))
	})
}

// agentPresetViewerTrigger is the ghost 查看配置 control that opens the
// read-only composition viewer (AgentPresetSection.tsx:150-156). It sits beside
// the card rather than inside it because the card itself is a button.
func (a *desktop) agentPresetViewerTrigger(c *ui.Context, p agentPresetView) {
	name, _ := localizedAgentPresetCopy(c, p)
	button := ui.ButtonBase(c).Row().Grow(1).Height(28).Padding(0, 10).Radius(8).
		AlignItems(ui.Center).Label("查看配置: " + name).Cursor(ui.CursorPointer)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() { small(c, officialText(c, "查看配置")).FontSize(12) })
	if button.Clicked() {
		a.openAgentPresetViewer(p)
	}
}

// openAgentPresetViewer opens the read-only composition viewer for one preset.
// AgentPresetSection.tsx:150-176 renders the declaration in a modal whose title
// is 查看配置 · <name> and whose footer closes it.
func (a *desktop) openAgentPresetViewer(p agentPresetView) {
	if a.settings.presetDetails == nil {
		a.settings.presetDetails = map[string]*settingsAgentPresetDetailState{}
	}
	state := a.settings.presetDetails[p.ID]
	if state == nil {
		state = &settingsAgentPresetDetailState{}
		a.settings.presetDetails[p.ID] = state
	}
	a.settings.presetViewer = p.ID
	if !state.loaded && !state.loading {
		a.loadSettingsAgentPresetDetails(p.ID, state)
	}
}

// settingsAgentPresetViewer renders the open composition viewer.
func (a *desktop) settingsAgentPresetViewer(c *ui.Context) {
	id := a.settings.presetViewer
	if id == "" {
		return
	}
	state := a.settings.presetDetails[id]
	viewportWidth, _ := c.Size()
	open := true
	// The official viewer titles itself with the preset's display name
	// (AgentPresetSection.tsx:81-83,171), not the raw preset id.
	name := id
	for _, preset := range a.settings.presets {
		if preset.ID == id {
			name, _ = localizedAgentPresetCopy(c, preset)
			break
		}
	}
	if name == id && state != nil && state.loaded && state.document.Name != "" {
		name = state.document.Name
	}
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .5))
		panel.Column().Width(min(float32(720), viewportWidth-96)).MaxHeight(600).Padding(20).Gap(12).
			Radius(16).Background(a.adaptiveSurface(c, "#2c2c2e")).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				appText(c, "查看配置 · "+name).FontSize(16).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
				if iconButton(c, "close-outline-regular", "关闭").Clicked() {
					open = false
				}
			})
			switch {
			case state == nil || state.loading:
				small(c, officialText(c, "正在读取预设内容…"))
			case state.error != "":
				small(c, "预设内容读取失败："+state.error).TextColor(c.Theme().Danger).FillWidth()
			case !state.loaded:
			case state.document.Content == "":
				small(c, officialText(c, "此预设未声明子插件。"))
			default:
				content := state.document.Content
				ui.TextAreaBase(c, &content).ReadOnly(true).Label("预设插件组成："+name).FillWidth().Height(380).
					Padding(10, 12).Font("Consolas, Microsoft YaHei").FontSize(12).
					BorderWidth(1).BorderColor(c.Theme().Border).Radius(8)
			}
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if accountButton(c, "关闭", false).Clicked() {
					open = false
				}
			})
		})
	})
	if !open {
		a.settings.presetViewer = ""
	}
}

func (a *desktop) loadSettingsAgentPresetDetails(id string, state *settingsAgentPresetDetailState) {
	if state.loading {
		return
	}
	state.loading, state.error = true, ""
	state.request++
	request := state.request
	client, sessionID := a.client, a.sessionID
	a.adminCall("agentPresets", "read", []any{id}, func(raw json.RawMessage, err error) {
		if a.settings.presetDetails[id] != state || state.request != request {
			return
		}
		state.loading = false
		if a.client != client || a.sessionID != sessionID {
			return
		}
		if err != nil {
			state.error = err.Error()
			return
		}
		var document settingsAgentPresetDocument
		if err := json.Unmarshal(raw, &document); err != nil {
			state.error = "返回的预设内容无法解析：" + err.Error()
			return
		}
		if document.AgentPreset != id {
			state.error = fmt.Sprintf("返回的预设标识不匹配（%s）。", document.AgentPreset)
			return
		}
		state.document, state.loaded = document, true
	})
}
