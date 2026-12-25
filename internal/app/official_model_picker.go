package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Model picker card from the official desktop client
// (packages/client/ui-model-selection ModelSelect.tsx + ModelSelect.module.css):
// the trigger names the model and its reasoning effort, and the card is the
// MenuSurface dropdown whose root pane lists the 模型 / 推理等级 rows, each
// drilling into its own list — the provider-grouped model list with its search
// row, and the effort levels. Sizes come from ModelSelect.module.css:94-131
// (card: padding 4, max-width min(420px, 100vw-24px), max-height
// min(360px, 100dvh-96px)), :251-267 (rows: min-height 34, padding 5px 7px,
// gap 6, radius 12), :302-310 (names 13/18), :331-341 (trailing 14px check),
// :343-394 (root cells: 34px high, padding 0 8, value in label-tertiary),
// :175-194 (search row) and ui-primitives MenuGroup.module.css:19-29
// (provider headings 11/16 weight 500 label-tertiary).
type modelPickerState struct {
	open  bool
	pane  string // "", "model", "effort", "team"
	team  bool
	query string // model-pane search text
}

// modelEffortLevel is one reasoning-effort entry of the catalog.
type modelEffortLevel struct {
	ID   string
	Name string
}

// modelPickerModel is one selectable model of the catalog.
type modelPickerModel struct {
	provider, groupName, id, name, defaultEffort string
	efforts                                      []modelEffortLevel
}

const (
	// ModelSelect.module.css:112-114.
	modelPickerMinWidth  = float32(240)
	modelPickerMaxWidth  = float32(420)
	modelPickerMaxHeight = float32(360)
	// ModelSelect.tsx:127 — search appears above four models.
	modelPickerSearchThreshold = 4
	modelPickerSearchHeight    = float32(26)
)

// modelPickerModels flattens the catalog in provider order.
func (a *desktop) modelPickerModels() []modelPickerModel {
	var models []modelPickerModel
	for _, group := range a.settings.models.Groups {
		for _, model := range group.Models {
			name := model.Name
			if name == "" {
				name = model.ID
			}
			entry := modelPickerModel{
				provider: group.ID, groupName: group.Name, id: model.ID, name: name,
				defaultEffort: model.Reasoning.DefaultEffort,
			}
			for _, level := range model.Reasoning.Efforts {
				entry.efforts = append(entry.efforts, modelEffortLevel{ID: level.ID, Name: level.Name})
			}
			models = append(models, entry)
		}
	}
	return models
}

// modelQueryMatches filters a model row as the shared client search rule does
// (packages/client/AGENTS.md, Search and filter): the name matches as a
// case-insensitive substring or as an ordered subsequence, the opaque id only
// as a substring.
func modelQueryMatches(query string, model modelPickerModel) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	name := strings.ToLower(model.name)
	if strings.Contains(name, query) || strings.Contains(strings.ToLower(model.id), query) {
		return true
	}
	remaining := []rune(query)
	for _, r := range name {
		if len(remaining) == 0 {
			break
		}
		if r == remaining[0] {
			remaining = remaining[1:]
		}
	}
	return len(remaining) == 0
}

// modelPickerCard renders the trigger's dropdown card and returns whether it is
// open.
func (a *desktop) modelPickerCard(c *ui.Context, trigger ui.Element, open *bool, current sessionSelectedModel, effortLabel string) {
	viewportWidth, viewportHeight := c.Size()
	ui.PopoverBase(c, trigger, open, func(panel ui.Element) {
		// ModelSelect.module.css:95-108: the card sits above its trigger, right
		// aligned to it, 8px clear.
		panel.AttachTo(trigger, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0)
		card := settingsMenuCard(c, panel).
			MinWidth(min(modelPickerMinWidth, viewportWidth-24)).
			MaxWidth(min(modelPickerMaxWidth, viewportWidth-24)).
			MaxHeight(max(min(modelPickerMaxHeight, viewportHeight-96), settingsMenuRowMinHeight+2*settingsMenuCardPadding))
		if a.modelPicker.pane == "" {
			// ModelSelect.module.css:132-134: the root pane is a fixed 240px.
			card.Width(min(modelPickerMinWidth, viewportWidth-24))
		}
		card.Children(func() {
			switch a.modelPicker.pane {
			case "model":
				a.modelPickerModelPane(c, current)
			case "effort":
				a.modelPickerEffortPane(c, current)
			case "team":
				a.modelPickerTeamPane(c)
			default:
				a.modelPickerSummary(c, current, effortLabel)
			}
		})
	})
}

// modelPickerSummary is the root pane (ModelSelect.tsx:547-565): one cell per
// value the card can set, each with a right chevron; the plugin-owned
// 智能体团队协作 row follows.
func (a *desktop) modelPickerSummary(c *ui.Context, current sessionSelectedModel, effortLabel string) {
	if a.modelPickerCatalogFailure(c) {
		return
	}
	modelName := a.modelCatalogName(current)
	// Signing in supplies the DeepSeek account route, not the separate API-key
	// route. Surface that distinction before the first send and offer the safe
	// one-click route switch; never silently rewrite a session's explicit choice.
	if a.accountSignedIn() && current.Provider == "deepseek-official" && a.modelEditor.credentialsLoaded {
		if provider, _ := a.modelProviderEntry(current.Provider); provider.Provider == "deepseek-official" && !a.modelProviderUsable(provider) {
			ui.Row(c).FillWidth().Padding(7, 8).Gap(8).AlignItems(ui.Center).
				Background(c.Theme().Warning.Alpha(.10)).Radius(settingsMenuRowRadius).Children(func() {
				appText(c, officialText(c, "当前使用 DeepSeek API，需要 API Key；已登录账号不会自动用于此路由。")).FontSize(12).
					FixedLineHeight(18).TextColor(c.Theme().Text).Grow(1).MinWidth(0).Wrap()
				if ui.Button(c, officialText(c, "切换到 DeepSeek 账号")).Height(28).Padding(0, 8).Clicked() {
					a.pickSignedInAccountModel()
				}
			})
		}
	}
	settingsMenuCell(c, officialText(c, "模型"), modelName, func() {
		a.modelPicker.query = ""
		a.modelPicker.pane = "model"
	})
	if a.modelHasReasoning(current) {
		effort := effortLabel
		if effort == "" {
			// ui-model-selection locales.ts zh effort.providerDefault.
			effort = "Default"
		}
		settingsMenuCell(c, officialText(c, "推理等级"), effort, func() { a.modelPicker.pane = "effort" })
	}
	a.modelPickerTeamRow(c)
}

func (a *desktop) modelPickerCatalogFailure(c *ui.Context) bool {
	if a.settings.modelsError == "" {
		return false
	}
	settingsMenuNote(c, "模型目录不可用："+a.settings.modelsError)
	if ui.Button(c, officialText(c, "重试")).Clicked() {
		a.invalidateModelCatalog()
		a.loadModelCatalog()
	}
	return true
}

// selectedPickerModel resolves only the exact provider/model choice advertised
// by the Host catalog. Provider aliases can share a model ID while exposing
// different capabilities, so never borrow another provider's metadata.
func (a *desktop) selectedPickerModel(current sessionSelectedModel) (modelPickerModel, bool) {
	for _, model := range a.modelPickerModels() {
		if model.provider == current.Provider && model.id == current.Model {
			return model, true
		}
	}
	return modelPickerModel{}, false
}

// modelHasReasoning reports whether the exact selected route offers levels.
func (a *desktop) modelHasReasoning(current sessionSelectedModel) bool {
	model, ok := a.selectedPickerModel(current)
	return ok && len(model.efforts) > 0
}

// modelPickerModelPane is the drilled model list: the search row above four
// models (ModelSelect.tsx:127, 569-597), the provider groups, and the trailing
// check on the model in use.
func (a *desktop) modelPickerModelPane(c *ui.Context, current sessionSelectedModel) {
	if !a.settings.modelsLoaded {
		settingsMenuNote(c, "正在加载模型…")
		return
	}
	if a.modelPickerCatalogFailure(c) {
		return
	}
	models := a.modelPickerModels()
	if len(models) == 0 {
		settingsMenuNote(c, "暂无可用模型")
		return
	}
	showSearch := len(models) > modelPickerSearchThreshold
	if showSearch {
		// ModelSelect.module.css:175-243: a 12px search field with 5px 7px
		// padding inside the 4px card padding.
		search := ui.TextInputBase(c, &a.modelPicker.query).
			Label("搜索模型…").Placeholder(officialText(c, "搜索模型…")).
			Height(modelPickerSearchHeight).Padding(0, 7).Radius(settingsMenuRowRadius).
			FontSize(12)
		search.Changed()
	}
	visible := make([]modelPickerModel, 0, len(models))
	for _, model := range models {
		if !showSearch || modelQueryMatches(a.modelPicker.query, model) {
			visible = append(visible, model)
		}
	}
	if len(visible) == 0 {
		settingsMenuNote(c, "没有匹配的模型。")
		return
	}
	_, height := c.Size()
	maxHeight := max(min(modelPickerMaxHeight, height-96)-2*settingsMenuCardPadding-8, settingsMenuRowMinHeight)
	ui.Scroll(c).FillWidth().MaxHeight(maxHeight).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			group := ""
			for _, model := range visible {
				model := model
				if model.groupName != "" && model.groupName != group {
					group = model.groupName
					settingsMenuGroupHeading(c, group)
				}
				checked := current.Provider == model.provider && current.Model == model.id
				// The menu item's key is the SDK identity the harness selects by:
				// provider/model, and provider/model/effort for a drilled level.
				key := model.provider + "/" + model.id
				row := modelPickerOption(c, key, model.name, checked)
				if row.Clicked() {
					a.pickModel(model.provider, model.id, model.defaultEffort)
				}
			}
		})
	})
}

// modelPickerEffortPane is the drilled effort list (ModelSelect.tsx:670-705).
func (a *desktop) modelPickerEffortPane(c *ui.Context, current sessionSelectedModel) {
	if a.settings.modelsLoading {
		settingsMenuNote(c, "正在加载模型…")
		return
	}
	if a.modelPickerCatalogFailure(c) {
		return
	}
	if !a.settings.modelsLoaded {
		settingsMenuNote(c, "模型目录尚未加载。")
		return
	}
	model, ok := a.selectedPickerModel(current)
	if !ok {
		settingsMenuNote(c, "当前模型不在模型目录中。")
		return
	}
	efforts := model.efforts
	if len(efforts) == 0 {
		settingsMenuNote(c, "当前模型未提供推理等级。")
		return
	}
	provider, modelID := model.provider, model.id
	active := current.ReasoningEffort
	if active == "" {
		active = model.defaultEffort
	}
	_, height := c.Size()
	maxHeight := max(min(modelPickerMaxHeight, height-96)-2*settingsMenuCardPadding-8, settingsMenuRowMinHeight)
	ui.Scroll(c).FillWidth().MaxHeight(maxHeight).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for _, level := range efforts {
				level := level
				name := level.Name
				if name == "" {
					name = level.ID
				}
				row := modelPickerOption(c, provider+"/"+modelID+"/"+level.ID, name, active == level.ID)
				if row.Clicked() {
					a.pickEffort(provider, modelID, level.ID)
				}
			}
		})
	})
}

// modelPickerOption is one model or effort row: 13/18 name, trailing check.
// key is the menu item's SDK identity, which the acceptance harness selects by.
func modelPickerOption(c *ui.Context, key, label string, checked bool) ui.Element {
	row := ui.ButtonBase(c).Key(key).Row().MinHeight(settingsMenuRowMinHeight).
		Padding(5, 7).Gap(6).Radius(settingsMenuRowRadius).AlignItems(ui.Center).
		Role(ui.RoleMenuItemRadio).Checked(checked).Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(18).Grow(1).MinWidth(0).
			SingleLine().TextColor(c.Theme().Text)
		if checked {
			glyph(c, "check-outline-regular", settingsMenuCheckSize).TextColor(c.Theme().Text)
		}
	})
	return row
}

// modelPickerTeamRow follows ui-agent-team's TeamModeToggle.module.css: a 34px
// row with the label on the left and the Toggle primitive on the right, then
// the explanation paragraph at 12/18 tertiary with 4px 8px padding.
func (a *desktop) modelPickerTeamRow(c *ui.Context) {
	ui.Row(c).FillWidth().MinHeight(34).Padding(0, 8).Gap(16).AlignItems(ui.Center).Children(func() {
		appText(c, officialText(c, "开启智能体团队协作")).FontSize(13).FixedLineHeight(20).
			TextColor(c.Theme().Text).Grow(1).MinWidth(0)
		ui.Switch(c, &a.modelPicker.team).Label(officialText(c, "开启智能体团队协作"))
	})
}

// modelPickerTeamPane is the plugin-owned 智能体团队协作 detail pane: the same
// switch row plus its explanation.
func (a *desktop) modelPickerTeamPane(c *ui.Context) {
	a.modelPickerTeamRow(c)
	appText(c, officialText(c, "通过共享任务板协调多个智能体的分工与进度，复杂任务表现更佳，token 开销也相应更高。")).
		FontSize(12).FixedLineHeight(18).TextColor(settingsMenuTertiary(c)).Padding(4, 8).FillWidth()
}

// pickModel submits the model with its provider-default effort and closes.
func (a *desktop) pickModel(provider, modelID, defaultEffort string) {
	a.selectModel(provider, modelID, defaultEffort)
	a.modelPicker.pane, a.modelPicker.open, a.modelPicker.query = "", false, ""
}

// pickEffort submits the current model with one effort and closes.
func (a *desktop) pickSignedInAccountModel() {
	for _, group := range a.settings.models.Groups {
		if group.ID != "deepseek-account" || len(group.Models) == 0 {
			continue
		}
		model := group.Models[0]
		a.selectModel("deepseek-account", model.ID, model.Reasoning.DefaultEffort)
		a.modelPicker.pane, a.modelPicker.open, a.modelPicker.query = "", false, ""
		return
	}
	a.notice = "已登录账号暂无可用模型，请稍后重试。"
}

func (a *desktop) pickEffort(provider, modelID, effort string) {
	model := modelID
	if model == "" {
		model = a.currentSelectedModel().Model
	}
	a.selectModel(provider, model, effort)
	a.modelPicker.pane, a.modelPicker.open, a.modelPicker.query = "", false, ""
}

// modelCatalogName resolves the exact catalog display name for the current selection.
func (a *desktop) modelCatalogName(current sessionSelectedModel) string {
	model, ok := a.selectedPickerModel(current)
	if !ok {
		return current.Model
	}
	if model.name == "" {
		return model.id
	}
	return model.name
}
