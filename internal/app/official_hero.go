package app

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// HeroShell's headline, workspace row and input share the centered stack used
// by the official blank conversation. The workspace is real and stays selectable.
func (a *desktop) heroView(c *ui.Context) {
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Padding(24, 30, 56, 24).Center().Children(func() {
		ui.Column(c).Width(a.conversationWidth(c) + 32).MaxWidthPercent(100).Gap(12).Children(func() {
			ui.Row(c).FillWidth().Height(44).Gap(10).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				fishLogo(c, 34).TextColor(c.Theme().Text)
				appText(c, officialText(c, "探索未至之境")).FontSize(26).FontWeight(500).LineHeight(32.0 / 26.0)
				badgeBackground, badgeText := ui.Hex("#e4edfd"), ui.Hex("#0e3074")
				if c.Theme().Dark {
					badgeBackground, badgeText = ui.Hex("#34415b"), ui.Hex("#f9fafb")
				}
				ui.Box(c).Padding(1, 7, 0).Radius(10).Border(.5, c.Theme().SurfaceHover).Background(badgeBackground).TextColor(badgeText).AlignSelf(ui.Start).Margin(8, 0, 0).Children(func() {
					appText(c, officialText(c, "预览版")).Font("Consolas, Microsoft YaHei").FontSize(12).FontWeight(500).LineHeight(1.5)
				})
			})
			// ConversationRoot .heroWorkspaceRow: 28px high, 2px gap, 20px start
			// inset; the Agent-preset chip follows the workspace picker.
			ui.Row(c).FillWidth().Height(28).Padding(0, 16, 0, 20).Gap(2).AlignItems(ui.Center).Children(func() {
				project := ui.ButtonBase(c).Row().Height(28).Padding(0, 8).Gap(4).Radius(8).Justify(ui.Start).Label(officialText(c, "选择工作区")).Tooltip(a.project.Path).Cursor(ui.CursorPointer)
				if project.Hovered() {
					project.Background(c.Theme().SurfaceHover)
				}
				project.Children(func() {
					glyph(c, "folder-close-regular", 16)
					label := a.project.Name
					if label == "" {
						label = officialText(c, "选择工作区")
					}
					appText(c, label).FontSize(13).FontWeight(500).SingleLine().MaxWidth(320)
					glyph(c, "chevron-down-outline-regular", 12)
				})
				// The workspace row opens the official switcher: the known
				// workspaces with the current one marked, then adding a folder.
				// It never jumps straight into the folder picker.
				project.Menu(func(m *ui.Menu) {
					m.MaxWidth(320)
					for _, p := range a.projects {
						name := p.Name
						if name == "" {
							name = filepath.Base(p.Path)
						}
						item := m.Item(name).ID("workspace/" + p.Path).Tooltip(p.Path).Checked(p.Path == a.project.Path)
						if item.Chosen() && p.Path != a.project.Path {
							a.selectProject(p.Path)
						}
					}
					if len(a.projects) > 0 {
						m.Separator()
					}
					if m.Item(officialText(c, "添加工作区…")).ID("workspace/add").Chosen() {
						a.pickProject()
					}
				})
				a.heroAgentPreset(c)
			})
			if a.currentAgentPreset().isBuiltinChat() {
				ui.Row(c).FillWidth().Padding(0, 24, 0, 28).Children(func() {
					appText(c, chatPresetCapabilities(c)).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
				})
			}
			// The home uses InputBar's hero variant: the same card with the
			// two-line 52px draft floor (InputBar.module.css:255-259).
			a.composerCardHero(c)
		})
	})
}

// heroAgentPreset is ui-agent-preset's AgentPresetSeat on the new-session
// screen: the preset glyph, the current mode's name and a chevron, beside the
// workspace picker (AgentPresetSeat.module.css .seat). The session records its
// preset once a turn runs, so the seat reports the staged default before that
// and the recorded value afterwards; choosing sends agentPresets.select for
// the current empty Session.
func (a *desktop) heroAgentPreset(c *ui.Context) {
	a.loadAgentPresets()
	current := a.currentAgentPreset()
	label, description := localizedAgentPresetCopy(c, current)
	if label == "" {
		label = officialText(c, "标准模式")
	}
	button := ui.ButtonBase(c.Key("hero-agent-preset")).Row().Height(28).MaxWidth(240).
		Padding(0, 8).Gap(4).Radius(8).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	if description != "" {
		button.Tooltip(description)
	}
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		glyph(c, "agent-preset-outline-regular", 16).TextColor(c.Theme().Text)
		appText(c, label).FontSize(13).FontWeight(500).FixedLineHeight(20).SingleLine().MaxWidth(190)
		glyph(c, "chevron-down-outline-regular", 12).TextColor(c.Theme().TextMuted)
	})
	button.Menu(func(m *ui.Menu) {
		m.MaxWidth(340)
		if !a.settings.presetsLoaded {
			m.Item("正在读取 Agent 预设…").Disabled(true)
			return
		}
		if a.settings.presetsError != "" {
			m.Item("Agent 预设不可用：" + a.settings.presetsError).Disabled(true)
			return
		}
		for i := range a.settings.presets {
			preset := a.settings.presets[i]
			name, desc := localizedAgentPresetCopy(c, preset)
			if preset.isBuiltinChat() {
				desc = localizedText(c, "仅搜索和阅读网页，不能操作文件或终端", "Web only. No files or commands.")
			}
			if preset.Broken != "" {
				desc = preset.Broken
			}
			entry := m.Item(name).ID(preset.ID).Subtitle(desc).Tooltip(desc).Checked(preset.ID == current.ID).Disabled(preset.Broken != "")
			if entry.Chosen() {
				a.selectAgentPreset(preset.ID)
			}
		}
	})
}
