package app

// The Files page's search-settings panel: the exclusion rules, the ignore-file
// choice and the restore-default action (FileNavigator.tsx:349-361,
// SearchSettings.tsx:73-151, README.zh.md:84-86).

import (
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// closeFilesSearchSettings commits only the rule draft. Immediate options may
// have changed in another occurrence while this panel was open.
func (a *desktop) closeFilesSearchSettings(files *sidebarFilesPane) {
	if files.searchSettingsInitialized && files.searchSettingsRulesDirty {
		preferences := a.sidebarFilesPrefs(files)
		preferences.Rules = files.searchSettingsRules
		a.setFilesSearchPrefs(files, preferences)
	}
	files.searchSettingsOpen = false
	files.searchSettingsInitialized = false
	files.searchSettingsRules = nil
	files.searchSettingsRulesDirty = false
	files.searchRuleDraft = ""
	files.searchRuleError = sidebarfiles.InvalidNone
	files.searchRuleFocus = false
}

// filesSearchSettingsOverlay keeps exclusion rules as a draft until dismissal.
// The ignore-file choice is saved immediately, independently of that draft.
func (a *desktop) filesSearchSettingsOverlay(c *ui.Context, files *sidebarFilesPane) {
	if files == nil {
		return
	}
	if !files.searchSettingsOpen {
		if files.searchSettingsInitialized {
			a.closeFilesSearchSettings(files)
		}
		return
	}
	preferences := a.sidebarFilesPrefs(files)
	if !files.searchSettingsInitialized {
		files.searchSettingsRules = append([]sidebarfiles.ExclusionRule(nil), preferences.Rules...)
		files.searchSettingsRulesDirty = false
		files.searchSettingsInitialized = true
		files.searchRuleDraft = ""
		files.searchRuleError = sidebarfiles.InvalidNone
		files.searchRuleFocus = true
	}
	open := true
	pageDialogBase(c.Key("files-search-settings"), &open, func(backdrop, panel ui.Element) {
		dark := c.Theme().Dark
		backdrop.Background(ui.RGBA(0, 0, 0, .35))
		panel.Column().Width(460).MaxWidthPercent(94).MaxHeightPercent(78).Radius(changedCardRadius).
			Background(c.Theme().Background).Border(0.5, officialBorderL1(dark)).Label(officialText(c, "搜索设置")).
			Children(func() {
				ui.Row(c).FillWidth().Height(48).Padding(0, 16).AlignItems(ui.Center).Gap(12).Children(func() {
					appText(c, officialText(c, "搜索设置")).FontSize(14).FontWeight(500).Grow(1).MinWidth(0)
					if iconButton(c, "close-outline-regular", officialText(c, "关闭")).Clicked() {
						open = false
					}
				})
				horizontalRule(c)
				ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
					ui.Column(c).FillWidth().Padding(14, 16).Gap(10).Children(func() {
						a.filesSearchIgnoreToggle(c, files, preferences)
						a.filesSearchRules(c, files)
						if !sidebarfiles.IsDefaultRules(files.searchSettingsRules) {
							ui.Row(c).Gap(8).Children(func() {
								if actionCardOutlineButton(c, officialText(c, "恢复默认"), false).Clicked() {
									files.searchSettingsRules = sidebarfiles.DefaultRules()
									files.searchSettingsRulesDirty = true
									files.searchRuleFocus = true
									c.Invalidate()
								}
							})
						}
					})
				})
			})
	})
	if !open {
		a.closeFilesSearchSettings(files)
		c.Invalidate()
	}
}

// filesSearchIgnoreToggle saves the ignore-file choice without publishing rules.
func (a *desktop) filesSearchIgnoreToggle(c *ui.Context, files *sidebarFilesPane, preferences sidebarfiles.SearchPreferences) {
	ui.Row(c).FillWidth().Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
		box := ui.ButtonBase(c).Size(18, 18).Center().Radius(4).
			Border(1, c.Theme().Border).Label(officialText(c, "忽略文件")).Role(ui.RoleCheckBox).Checked(preferences.RespectGitignore)
		if preferences.RespectGitignore {
			box.Background(c.Theme().Accent)
			box.Children(func() { glyph(c, "check-outline-regular", 12).TextColor(c.Theme().AccentText) })
		}
		if box.Clicked() {
			latest := a.sidebarFilesPrefs(files)
			latest.RespectGitignore = !latest.RespectGitignore
			a.setFilesSearchPrefs(files, latest)
			c.Invalidate()
		}
		appText(c, officialText(c, "忽略 .gitignore / .ignore 列出的文件")).FontSize(13).
			FixedLineHeight(20).TextColor(c.Theme().Text)
	})
}

// filesSearchRules edits the local exclusion-rule list plus the add field.
func (a *desktop) filesSearchRules(c *ui.Context, files *sidebarFilesPane) {
	appText(c, officialText(c, "排除规则")).FontSize(12).FixedLineHeight(17).TextColor(c.Theme().TextMuted)
	for _, rule := range files.searchSettingsRules {
		path, enabled := rule.Path, rule.Enabled
		ui.Row(c).Key(path).FillWidth().Height(30).Gap(8).AlignItems(ui.Center).Children(func() {
			box := ui.ButtonBase(c).Size(16, 16).Center().Radius(4).
				Border(1, c.Theme().Border).Label(path).Role(ui.RoleCheckBox).Checked(enabled)
			if enabled {
				box.Background(c.Theme().Accent)
				box.Children(func() { glyph(c, "check-outline-regular", 11).TextColor(c.Theme().AccentText) })
			}
			if box.Clicked() {
				files.searchSettingsRules = sidebarfiles.SetRuleEnabled(files.searchSettingsRules, path, !enabled)
				files.searchSettingsRulesDirty = true
				c.Invalidate()
			}
			appText(c, path).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Text).Grow(1).MinWidth(0).SingleLine()
			if iconButton(c, "close-outline-regular", officialText(c, "删除规则")).Clicked() {
				files.searchSettingsRules = sidebarfiles.RemoveRule(files.searchSettingsRules, path)
				files.searchSettingsRulesDirty = true
				files.searchRuleFocus = true
				c.Invalidate()
			}
		})
	}
	var field ui.Element
	ui.Row(c.Key("files-rule-add")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		field = ui.TextInput(c.Key("files-rule-input"), &files.searchRuleDraft).Label(officialText(c, "添加排除规则")).
			Placeholder(officialText(c, "例如 node_modules 或 build/output")).Height(28).Grow(1).MinWidth(0)
		if files.searchRuleFocus {
			field.Focus()
			files.searchRuleFocus = false
		}
		if field.Changed() {
			files.searchRuleError = sidebarfiles.InvalidNone
		}
		submitted := field.Submitted() && !field.Composing()
		clicked := actionCardOutlineButton(c, officialText(c, "添加"), false).Clicked()
		if submitted || clicked {
			rules, reason := sidebarfiles.AddRule(files.searchSettingsRules, files.searchRuleDraft)
			files.searchRuleError = reason
			if reason == sidebarfiles.InvalidNone {
				files.searchSettingsRules = rules
				files.searchSettingsRulesDirty = true
				files.searchRuleDraft = ""
			}
			c.Invalidate()
		}
		field.Invalid(files.searchRuleError != sidebarfiles.InvalidNone)
	})
	if files.searchRuleError != sidebarfiles.InvalidNone {
		message := officialTextFrom(c, "dsh-client-ui-sidebar-files", sidebarfiles.Zh(files.searchRuleError.Key()))
		errorLine := appText(c, message).FontSize(12).FixedLineHeight(17).TextColor(c.Theme().Danger).Role(ui.RoleAlert)
		field.DescribedBy(errorLine)
	}
}
