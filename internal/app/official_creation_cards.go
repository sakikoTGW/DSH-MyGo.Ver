package app

// 官方：packages/client/ui-creation-recommendations/src/client/Card.tsx:69-160 ——
// `create_personalized_page` 卡片正文：位置选择、创建说明、创建中的取消、撤销与
// 恢复，以及卡片字段读不了时交回框架的后备正文。
// 官方：.../Card.module.css:1-28 —— 尺寸。
// 官方：.../locales.ts:2-78 —— 文案（zh 为准，en 由 official_locale.go 提供）。
// 官方：.../mount.ts:24-27 —— 以 `create_personalized_page` 注册正文。
// Decisions and placement are read from actionCards/view; every button delegates
// to the registered Host kind and renders only its recorded outcome.

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	creationCardHeaderPadTop   = float32(12)
	creationCardHeaderFont     = float32(12)
	creationCardHeaderLine     = float32(18) // line-height 1.5
	creationCardInfoPad        = float32(12)
	creationCardInfoGap        = float32(4)
	creationCardInfoFont       = float32(13)
	creationCardInfoLine       = float32(22) // line-height 1.7
	creationCardControlsTop    = float32(16)
	creationCardControlsPad    = float32(16)
	creationCardLabelFont      = float32(12)
	creationCardLabelLine      = float32(19) // line-height 1.6
	creationCardPickerFont     = float32(13)
	creationCardCustomHeight   = float32(72)
	creationCardCustomPadX     = float32(10)
	creationCardCustomPadY     = float32(8)
	creationCardCustomRadius   = float32(12) // --dsw-radius-md
	creationCardCustomFont     = float32(13)
	creationCardCustomLine     = float32(22) // line-height 1.7
	creationCardCustomMaxLen   = 1000
	creationCardActionsGap     = float32(8)
	creationCardPlacementGap   = float32(12)
	creationCardInfoButtonSize = float32(28)
)

// creationCardSlotLabel is t(slot) (Card.tsx:57, :59, :153): the location's
// own copy, whose dictionary key is the slot id.
func creationCardSlotLabel(c *ui.Context, slot string) string {
	switch slot {
	case "sidebar-right":
		return creationCardText(c, "右侧栏")
	case "page":
		return creationCardText(c, "会话 Tab")
	case "sidebar-left":
		return creationCardText(c, "全局页面")
	default:
		return creationCardText(c, "自行撰写")
	}
}

// creationCardText resolves one string in the creationRecommendations dictionary
// (locales.ts:2-78).
func creationCardText(c *ui.Context, text string) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-creation-recommendations", text)
}

// creationCardDetails is Card.tsx:18-19's detailsSchema.
type creationCardDetails struct {
	Slot           string  `json:"slot"`
	InitialContent *string `json:"initialContent"`
}

// creationCardData is Card.tsx:20-23's dataSchema. Optional pointers preserve
// the distinction between an omitted custom location and an empty saved value.
type creationCardData struct {
	Slot           string  `json:"slot"`
	CustomLocation *string `json:"customLocation"`
	BundleName     *string `json:"bundleName"`
	Application    string  `json:"application"`
}

// creationCardSlots is slotSchema (Card.tsx:18) in menu order (Card.tsx:53).
var creationCardSlots = [...]string{"sidebar-right", "page", "sidebar-left"}

// creationCardDetailsOf validates a proposal's details, as the body does with
// safeParse before it renders anything (Card.tsx:70, :83).
func creationCardDetailsOf(card actionCard) (creationCardDetails, bool) {
	var details creationCardDetails
	var fields map[string]json.RawMessage
	if json.Unmarshal(card.Details, &details) != nil || json.Unmarshal(card.Details, &fields) != nil || string(fields["initialContent"]) == "null" {
		return creationCardDetails{}, false
	}
	for _, slot := range creationCardSlots {
		if details.Slot == slot {
			return details, true
		}
	}
	return creationCardDetails{}, false
}

// creationCardDataOf rejects unreadable kind data without hiding a valid proposal.
func creationCardDataOf(raw json.RawMessage) *creationCardData {
	var data creationCardData
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil || json.Unmarshal(raw, &fields) != nil || fields == nil || !creationCardValidSlot(data.Slot) {
		return nil
	}
	for _, key := range []string{"customLocation", "bundleName", "application"} {
		if value, found := fields[key]; found && string(value) == "null" {
			return nil
		}
	}
	switch data.Application {
	case "", "applied", "restart-required", "overridden", "failed", "cancelled":
		return &data
	default:
		return nil
	}
}

func creationCardValidSlot(slot string) bool {
	for _, known := range creationCardSlots {
		if slot == known {
			return true
		}
	}
	return false
}

func creationCardPhase(phase string) string {
	switch phase {
	case "dismissed", "creating", "installing", "cancelled", "installed", "kept", "removed", "failed", "interrupted", "unconfirmed":
		return phase
	}
	return ""
}

// Creation copy is from ui-creation-recommendations/locales.ts. These lifecycle
// keys extend the old generated dictionary without editing its shared owner.
var creationCardLifecycleCopy = map[string][2]string{
	"retry":                {"重新创建", "Create again"},
	"retryLookup":          {"重试", "Try again"},
	"undo":                 {"撤销", "Undo"},
	"restore":              {"恢复", "Restore"},
	"restoring":            {"恢复中…", "Restoring…"},
	"dismissed":            {"已忽略", "Dismissed"},
	"creating":             {"正在后台创建", "Creating in the background"},
	"cancel":               {"取消创建", "Cancel creation"},
	"cancelling":           {"正在取消…", "Cancelling…"},
	"installing":           {"正在安装…", "Installing…"},
	"sourceRetained":       {"撤销后，源码仍保留在原工作区的 .dsh-created-plugins/ 文件夹中", "Undo keeps the source files in the original workspace’s .dsh-created-plugins/ folder."},
	"installed":            {"已安装", "Installed"},
	"kept":                 {"已保留", "Kept"},
	"removed":              {"已移除", "Removed"},
	"failed":               {"创建失败，可重试", "Creation failed. Try again."},
	"interrupted":          {"创建中断，可重试", "Creation interrupted. Try again."},
	"unconfirmed":          {"结果待确认，请重试", "Result unconfirmed. Retry to check."},
	"invalid-location":     {"请选择位置，或填写不超过 1,000 字的位置说明", "Choose a location or describe it in up to 1,000 characters."},
	"restart-required":     {"变更已保存，重启 DSH 后生效", "The change is saved. Restart DSH to apply it."},
	"overridden":           {"其他配置覆盖了本次变更", "Another configuration overrides this change."},
	"cancelled":            {"已取消", "Cancelled"},
	"applicationFailed":    {"上一步更改未生效，请到插件页查看", "The last change did not apply. Check Plugins."},
	"applicationCancelled": {"上一步更改已取消", "The last change was cancelled."},
	"transport":            {"暂时无法确认结果，请重新连接并查看卡片状态后再重试", "Could not confirm the result. Reconnect and check the card before retrying."},
	"unknown":              {"这条推荐已不可用", "This recommendation is no longer available."},
	"unavailable":          {"暂时无法执行，请到插件页面查看", "This action is unavailable. Check the plugin in Plugins."},
	"access-denied":        {"当前连接没有修改插件的权限", "This connection cannot change plugins."},
	"not-live-root":        {"请打开原会话后使用这张卡片", "Open the original conversation to use this card."},
	"closing":              {"创建插件正在停止，请等待重新加载后再试", "The creation plugin is stopping. Try again after it reloads."},
	"read-only":            {"当前会话为只读模式，创建页面需要切换权限预设", "This Session is read-only. Switch permission presets to create a page."},
	"source-missing":       {"页面文件已不在，需要重新提案", "The page’s files are missing. Ask for a new proposal."},
}

func creationCardCopy(c *ui.Context, key string) string {
	copy, ok := creationCardLifecycleCopy[key]
	if !ok {
		copy = creationCardLifecycleCopy["unavailable"]
	}
	if c != nil && officialLanguageID(c.Locale()) == "en" {
		return copy[1]
	}
	return copy[0]
}

func creationCardPlacement(details creationCardDetails, data *creationCardData, draft *actionCardDraft) (slot, location, custom string) {
	slot = details.Slot
	if data != nil {
		slot = data.Slot
		if data.CustomLocation != nil {
			custom = *data.CustomLocation
			location = "custom"
		}
	}
	if creationCardValidSlot(draft.Location) {
		slot = draft.Location
	}
	if draft.Location != "" {
		location = draft.Location
	} else if location == "" {
		location = slot
	}
	if draft.CustomEdited {
		custom = draft.Custom
	}
	return
}

// creationNoticeDismissed is the shared info-store.ts acknowledgement. Detached
// renderers read the main desktop's preference, not their copied settings.
func (a *desktop) creationNoticeDismissed() bool {
	owner := a.rightbarWindowRoot()
	owner.loadClientPreferences()
	return owner.settings.creationInfoDismissed
}

// dismissCreationNotice matches Card.tsx:94,111: acknowledge before dispatching
// an action. A failed disk write leaves the shared in-memory value available.
func (a *desktop) dismissCreationNotice() {
	owner := a.rightbarWindowRoot()
	owner.loadClientPreferences()
	if owner.settings.creationInfoDismissed {
		return
	}
	owner.settings.creationInfoDismissed = true
	if owner.stateDir != "" {
		_ = owner.saveClientPreferences()
	}
	owner.invalidateRightbarNativeWindows()
}

// creationCardBody is PageCardBody (Card.tsx:69-160).
func creationCardBody(a *desktop, c *ui.Context, card actionCard, frame actionCardFrame) {
	details, ok := creationCardDetailsOf(card)
	if !ok {
		frame.Fallback()
		return
	}
	draft := frame.Draft
	if draft == nil {
		draft = &actionCardDraft{}
	}
	data := creationCardDataOf(draft.DecisionData)
	phase := creationCardPhase(draft.Decision)
	offer := draft.Decision == "" || phase == "cancelled" || phase == "failed" || phase == "interrupted" || phase == "unconfirmed"
	slot, location, custom := creationCardPlacement(details, data, draft)
	if !draft.CustomEdited {
		draft.Custom = custom
	}
	// Card.tsx:84, :103, :154-156 gates lifecycle controls only while act is
	// pending. Offers still require an admitted Host projection.
	busy := draft.Busy || offer && draft.HostView != nil && (draft.HostView.Loading || draft.HostView.Problem != "")
	infoOpen := offer && !a.creationNoticeDismissed()
	if draft.InfoSet {
		infoOpen = !draft.InfoClosed
	}
	dark := c.Theme().Dark
	run := func(verb string) {
		var payload map[string]any
		if verb == "create" || verb == "dismiss" {
			a.dismissCreationNotice()
			draft.InfoClosed, draft.InfoSet = true, true
			payload = map[string]any{"slot": slot}
			if location == "custom" {
				payload["customLocation"] = trimActionCardSpace(draft.Custom)
			}
		}
		a.runActionCardVerb(card, draft, verb, payload)
	}
	ui.Row(c).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(12).
		Padding(creationCardHeaderPadTop, actionCardBodyPadX, 0, actionCardBodyPadX).Wrap().Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			actionCardBareText(c, creationCardText(c, "个性化页面"), creationCardHeaderFont, creationCardHeaderLine, labelSecondary)
			info := ui.ButtonBase(c).Width(creationCardInfoButtonSize).Height(actionCardSmallHeight).Padding(0).
				Radius(actionCardSmallRadius).Label(creationCardText(c, "创建方式与 token 消耗")).Cursor(ui.CursorPointer)
			if info.Hovered() {
				info.Background(c.Theme().SurfaceHover)
			}
			info.Children(func() { glyph(c, "warning-triangle-outline-regular", 14).TextColor(labelSecondary) })
			if info.Clicked() {
				if infoOpen {
					a.dismissCreationNotice()
				}
				draft.InfoClosed, draft.InfoSet = infoOpen, true
				infoOpen = !infoOpen
			}
		})
		if phase != "" {
			actionCardBareText(c, creationCardCopy(c, phase), creationCardHeaderFont, creationCardHeaderLine, labelSecondary)
		}
	})
	if infoOpen {
		ui.Column(c).FillWidth().Margin(12, actionCardBodyPadX, 0, actionCardBodyPadX).
			Padding(creationCardInfoPad).Radius(actionCardSmallRadius + 4).
			Background(actionCardModulePlatform(dark)).Gap(creationCardInfoGap).Children(func() {
			infoLine := func(text string) {
				appText(c, text).FontSize(creationCardInfoFont).FixedLineHeight(creationCardInfoLine).TextColor(labelSecondary)
			}
			infoLine(creationCardText(c, "用创造模式制作新页面，可随时移除"))
			appText(c, creationCardText(c, "创建可能耗时较长，并消耗大量 token")).FontSize(creationCardInfoFont).
				FixedLineHeight(creationCardInfoLine).FontWeight(500).TextColor(labelSecondary)
			infoLine(creationCardText(c, "点击「创建」后在后台运行，你可以继续聊天"))
			if data != nil && data.BundleName != nil {
				infoLine(creationCardCopy(c, "sourceRetained"))
			}
		})
	}
	actionCardSectionBody(c, dark).Children(func() {
		frame.Summary()
		if details.InitialContent != nil {
			ui.Column(c).FillWidth().Margin(12, 0, 0, 0).Children(func() {
				actionCardBareText(c, creationCardText(c, "预填内容"), creationCardLabelFont, creationCardLabelLine, labelSecondary)
				frame.Folded(*details.InitialContent, creationCardText(c, "展开内容"), creationCardText(c, "收起内容"), &draft.ContentOpen)
			})
		}
		if data != nil && phase != "failed" {
			key := data.Application
			switch key {
			case "failed":
				key = "applicationFailed"
			case "cancelled":
				key = "applicationCancelled"
			}
			if key != "" && key != "applied" {
				actionCardStatus(c, creationCardCopy(c, key))
			}
		}
		if draft.Feedback != "" {
			actionCardStatus(c, creationCardCopy(c, draft.Feedback))
		} else if draft.HostView != nil && draft.HostView.Problem != "" {
			actionCardStatus(c, creationCardCopy(c, draft.HostView.Problem))
			if actionCardGhostButton(c, creationCardCopy(c, "retryLookup"), draft.Busy).Clicked() {
				a.loadActionCardDecision(card, draft)
			}
		}
		if !offer {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(creationCardPlacementGap).
				Margin(creationCardControlsTop, 0, 0, 0).Padding(creationCardControlsPad, 0, 0, 0).
				BorderWidth(0.5, 0, 0, 0).BorderColor(officialBorderL1(dark)).Children(func() {
				placement := details.Slot
				if data != nil {
					placement = data.Slot
				}
				label := creationCardSlotLabel(c, placement)
				if data != nil && data.CustomLocation != nil {
					label = *data.CustomLocation
				}
				actionCardBareText(c, creationCardText(c, "添加到")+" · "+label, creationCardLabelFont, creationCardLabelLine, labelSecondary).Shrink(1)
				switch phase {
				case "creating":
					key := "cancel"
					if draft.Pending == "cancel" {
						key = "cancelling"
					}
					if actionCardGhostButton(c, creationCardCopy(c, key), busy).Clicked() {
						run("cancel")
					}
				case "installed", "kept":
					if actionCardGhostButton(c, creationCardCopy(c, "undo"), busy).Clicked() {
						run("undo")
					}
				case "removed":
					key := "restore"
					if draft.Pending == "restore" {
						key = "restoring"
					}
					if actionCardPrimaryButton(c, creationCardCopy(c, key), busy).Clicked() {
						run("restore")
					}
				}
			})
			return
		}
		ui.Column(c).FillWidth().Gap(creationCardPlacementGap).Margin(creationCardControlsTop, 0, 0, 0).
			Padding(creationCardControlsPad, 0, 0, 0).BorderWidth(0.5, 0, 0, 0).BorderColor(officialBorderL1(dark)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				actionCardBareText(c, creationCardText(c, "添加到"), creationCardLabelFont, creationCardLabelLine, labelSecondary)
				picker := actionCardOutlineButton(c, creationCardSlotLabel(c, location), busy)
				picker.Label(creationCardText(c, "添加到") + ": " + creationCardSlotLabel(c, location))
				picker.Children(func() { glyph(c, "chevron-down-outline-regular", 14).TextColor(c.Theme().Text) })
				picker.Menu(func(m *ui.Menu) {
					for _, option := range creationCardSlots {
						if m.Item(creationCardSlotLabel(c, option)).ID(option).Disabled(busy).
							Subtitle(creationCardText(c, creationCardSlotHint(option))).Radio(option == location).Chosen() {
							draft.Location = option
						}
					}
					if m.Item(creationCardText(c, "自行撰写")).ID("custom").Disabled(busy).
						Subtitle(creationCardText(c, "描述你希望放在哪里")).Radio(location == "custom").Chosen() {
						draft.Location = "custom"
					}
				})
			})
			if location == "custom" {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					actionCardBareText(c, creationCardText(c, "你希望放在哪里？"), creationCardLabelFont, creationCardLabelLine, labelSecondary)
					area := ui.TextAreaBase(c, &draft.Custom).Lines(2, 40).FillWidth().Disabled(busy).
						MinHeight(creationCardCustomHeight).Padding(creationCardCustomPadY, creationCardCustomPadX).
						Radius(creationCardCustomRadius).Border(0.5, feedbackBorderL4(dark)).Background(officialCardLayer1(dark)).
						FontSize(creationCardCustomFont).FixedLineHeight(creationCardCustomLine).MaxLength(creationCardCustomMaxLen).
						Label(creationCardText(c, "你希望放在哪里？")).Placeholder(creationCardText(c, "例如：在左侧加一个入口，打开全屏日历"))
					area.TextColor(c.Theme().Text)
					if area.Changed() {
						draft.CustomEdited = true
					}
				})
			}
			ui.Row(c).FillWidth().Gap(creationCardActionsGap).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if actionCardGhostButton(c, creationCardText(c, "暂不需要"), busy).Clicked() {
					run("dismiss")
				}
				label := creationCardText(c, "创建")
				if draft.Decision != "" {
					label = creationCardCopy(c, "retry")
				}
				if draft.Pending == "create" {
					label = creationCardText(c, "开始创建…")
				}
				disabled := busy || location == "custom" && trimActionCardSpace(draft.Custom) == ""
				if actionCardPrimaryButton(c, label, disabled).Clicked() && !disabled {
					run("create")
				}
			})
		})
	})
}

// creationCardSlotHint is t(`${id}Hint`) (Card.tsx:54).
func creationCardSlotHint(slot string) string {
	switch slot {
	case "sidebar-right":
		return "在当前会话旁查看"
	case "page":
		return "与「对话」「轨迹」并列"
	default:
		return "从左侧入口打开"
	}
}

// trimActionCardSpace trims like the official `customLocation.trim()` guard
// (Card.tsx:95, :147).
func trimActionCardSpace(value string) string {
	return strings.TrimFunc(value, composerWhitespace)
}

func init() {
	registerOfficialActionCardBody(actionCardBody{
		Action: "create_personalized_page",
		Locale: "creationRecommendations",
		Render: creationCardBody,
	})
}
